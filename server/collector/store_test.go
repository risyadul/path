package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
			"insert_deduplication_token": testProject + ":" + batchID + ":" + sha256Hex(strings.ToLower(eventID)+"\n"),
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

func sha256Hex(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func TestDeduplicationTokenCoversTheExactEventSet(t *testing.T) {
	const (
		first  = "019bc460-d002-7000-8000-00000000000a"
		second = "019bc460-d002-7000-8000-00000000000b"
	)
	rows := func(ids ...string) []eventRow {
		events := make([]eventRow, len(ids))
		for index, id := range ids {
			events[index] = eventRow{EventID: id}
		}
		return events
	}
	token := deduplicationToken(testProject, batchID, rows(first, second))
	if want := testProject + ":" + batchID + ":" + sha256Hex(first+"\n"+second+"\n"); token != want {
		t.Fatalf("token %q, want %q", token, want)
	}
	// A retry resends the same events, in any order or letter case.
	if retry := deduplicationToken(testProject, strings.ToUpper(batchID), rows(strings.ToUpper(second), first)); retry != token {
		t.Fatalf("retry token %q differs from %q", retry, token)
	}
	// A different event set under a reused batch_id must not be dropped.
	for _, other := range [][]eventRow{rows(first), rows(first, second, "019bc460-d002-7000-8000-00000000000c")} {
		if deduplicationToken(testProject, batchID, other) == token {
			t.Fatalf("event set %v reuses the token of a different set", other)
		}
	}
	if deduplicationToken(testProject2, batchID, rows(first, second)) == token {
		t.Fatal("projects share a token")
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
