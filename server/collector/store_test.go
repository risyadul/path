package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

type recordedInsert struct {
	table    string
	settings url.Values
	lines    []string
}

type fakeInserter struct {
	inserts []recordedInsert
	failOn  string
}

func (f *fakeInserter) InsertJSONEachRow(_ context.Context, table string, settings url.Values, rows io.Reader) error {
	body, err := io.ReadAll(rows)
	if err != nil {
		return err
	}
	f.inserts = append(f.inserts, recordedInsert{table, settings, strings.Split(strings.TrimSuffix(string(body), "\n"), "\n")})
	if table == f.failOn {
		return errors.New("insert failed")
	}
	return nil
}

func TestClickHouseStoreInsertsEveryTableWithoutDeduplication(t *testing.T) {
	raw := eventWith(eventID, `"type":"identify","user_id":"u<1>"`, "2026-11-27T23:59:00Z")
	_, rows, _ := processEvents(batchContext{projectID: testProject, receivedAt: testNow}, []json.RawMessage{json.RawMessage(raw)})
	inserter := &fakeInserter{}
	if err := (clickHouseStore{client: inserter}).store(context.Background(), rows); err != nil {
		t.Fatal(err)
	}
	wantTables := []string{"path.events", "path.person_distinct_ids", "path.person_overrides"}
	if len(inserter.inserts) != len(wantTables) {
		t.Fatalf("got %d inserts", len(inserter.inserts))
	}
	for index, insert := range inserter.inserts {
		if insert.table != wantTables[index] {
			t.Fatalf("insert %d into %s, want %s", index, insert.table, wantTables[index])
		}
		assertNoDeduplication(t, insert.table, insert.settings)
	}
	events := inserter.inserts[0].lines
	if len(events) != 1 || !strings.Contains(events[0], `"user_id":"u<1>"`) || !strings.Contains(events[0], `"element_path_id":null`) {
		t.Fatalf("unexpected event rows %v", events)
	}
	if len(inserter.inserts[1].lines) != 2 || len(inserter.inserts[2].lines) != 1 {
		t.Fatal("unexpected identity row counts")
	}
}

func TestClickHouseStoreStopsOnFailureAndSkipsEmptyTables(t *testing.T) {
	_, rows, _ := processEvents(batchContext{projectID: testProject, receivedAt: testNow}, []json.RawMessage{json.RawMessage(event(eventID))})
	inserter := &fakeInserter{failOn: "path.events"}
	if err := (clickHouseStore{client: inserter}).store(context.Background(), rows); err == nil {
		t.Fatal("store reported success after a failed insert")
	}
	inserter = &fakeInserter{}
	if err := (clickHouseStore{client: inserter}).store(context.Background(), rows); err != nil || len(inserter.inserts) != 1 {
		t.Fatalf("got %d inserts, error %v; want only path.events", len(inserter.inserts), err)
	}
}

func TestClickHouseStoreInsertsReplayIndexWithoutDeduplication(t *testing.T) {
	inserter := &fakeInserter{}
	row := replayIndexRow{ProjectID: testProject, SessionID: replaySessionID, ChunkIndex: 7}
	if err := (clickHouseStore{client: inserter}).storeReplay(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	if len(inserter.inserts) != 1 || inserter.inserts[0].table != "path.replay_index" || len(inserter.inserts[0].lines) != 1 {
		t.Fatalf("got inserts %+v, want one path.replay_index row", inserter.inserts)
	}
	assertNoDeduplication(t, "path.replay_index", inserter.inserts[0].settings)
}

// assertNoDeduplication checks that an insert is async, waits for its flush,
// and turns deduplication off: with it on, ClickHouse 25.8 can drop a whole
// async flush, other batches included, as a duplicate of one resent batch.
func assertNoDeduplication(t *testing.T, table string, settings url.Values) {
	t.Helper()
	want := url.Values{
		"async_insert": {"1"}, "wait_for_async_insert": {"1"},
		"async_insert_deduplicate": {"0"}, "insert_deduplicate": {"0"},
	}
	if !reflect.DeepEqual(settings, want) {
		t.Fatalf("%s insert settings %v, want exactly %v", table, settings, want)
	}
}

// abandoningInserter fails without reading the body, like a refused connection.
type abandoningInserter struct {
	body io.Reader
}

func (a *abandoningInserter) InsertJSONEachRow(_ context.Context, _ string, _ url.Values, rows io.Reader) error {
	a.body = rows
	return errors.New("connection refused")
}

func TestClickHouseStoreStopsEncoderWhenInsertEndsEarly(t *testing.T) {
	_, rows, _ := processEvents(batchContext{projectID: testProject, receivedAt: testNow}, []json.RawMessage{json.RawMessage(event(eventID))})
	inserter := &abandoningInserter{}
	if err := (clickHouseStore{client: inserter}).store(context.Background(), rows); err == nil {
		t.Fatal("store reported success after a failed insert")
	}
	// A closed pipe unblocks the encoder goroutine, which would otherwise leak.
	if _, err := inserter.body.Read(make([]byte, 1)); !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("read after a failed insert returned %v, want a closed pipe", err)
	}
}
