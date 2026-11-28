package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/url"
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

func TestClickHouseStoreInsertsEveryTableWithBatchToken(t *testing.T) {
	raw := eventWith(eventID, `"type":"identify","user_id":"u<1>"`, "2026-11-27T23:59:00Z")
	_, rows, _ := processEvents(batchContext{projectID: testProject, receivedAt: testNow}, []json.RawMessage{json.RawMessage(raw)})
	rows.batchID = strings.ToUpper(batchID)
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
		for key, want := range map[string]string{
			"async_insert": "1", "wait_for_async_insert": "1", "async_insert_deduplicate": "1",
			"insert_deduplication_token": testProject + ":" + batchID,
		} {
			if insert.settings.Get(key) != want {
				t.Fatalf("%s %s = %q, want %q", insert.table, key, insert.settings.Get(key), want)
			}
		}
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
