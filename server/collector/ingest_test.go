package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type batchResponse struct {
	Results []eventResult `json:"results"`
}

func postBatch(t *testing.T, store *fakeStore, payload string) batchResponse {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/v1/batch", strings.NewReader(payload))
	request.Header.Set("Authorization", "Bearer "+testKey)
	recorder := httptest.NewRecorder()
	newHandler(testDeps(nil, store)).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("got HTTP %d: %s", recorder.Code, recorder.Body.String())
	}
	var response batchResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	return response
}

func TestBatchMixedResults(t *testing.T) {
	unknownType := strings.Replace(event(event2), `"type":"track"`, `"type":"future_type"`, 1)
	payload := envelope(strings.Join([]string{
		event(eventID), "null", "42", "[]", "{}", event("invalid"), unknownType,
		`{"event_id":123}`, event(event2),
	}, ","))
	store := &fakeStore{}
	response := postBatch(t, store, payload)
	want := []struct {
		status, eventID string
	}{
		{"accepted", eventID}, {"drop", ""}, {"drop", ""}, {"drop", ""}, {"drop", ""},
		{"drop", "invalid"}, {"drop", event2}, {"drop", ""}, {"accepted", event2},
	}
	if len(response.Results) != len(want) {
		t.Fatalf("got %d results, want %d", len(response.Results), len(want))
	}
	for index, result := range response.Results {
		if result.Index != index || result.Status != want[index].status || result.EventID != want[index].eventID {
			t.Fatalf("result %d = %+v, want %+v", index, result, want[index])
		}
		if result.Status == "drop" && (!strings.HasPrefix(result.Reason, "invalid_event") || len([]rune(result.Reason)) > maxReasonChars) {
			t.Fatalf("result %d has reason %q", index, result.Reason)
		}
	}
	if len(store.batches) != 1 || len(store.batches[0].events) != 2 {
		t.Fatalf("stored %+v, want one batch with two events", store.batches)
	}
	if store.batches[0].batchID != batchID || store.batches[0].projectID != testProject {
		t.Fatalf("stored batch %q for project %q", store.batches[0].batchID, store.batches[0].projectID)
	}
}

func TestBatchRetriesValidEventsWhenStoreFails(t *testing.T) {
	store := &fakeStore{err: errors.New("ClickHouse unavailable")}
	response := postBatch(t, store, envelope(event(eventID)+",{}"))
	if response.Results[0].Status != "retry" || response.Results[1].Status != "drop" {
		t.Fatalf("got %+v, want retry then drop", response.Results)
	}
}

func TestBatchSkipsStoreWithoutValidEvents(t *testing.T) {
	store := &fakeStore{err: errors.New("must not be called")}
	response := postBatch(t, store, envelope("{}"))
	if response.Results[0].Status != "drop" {
		t.Fatalf("got %+v", response.Results)
	}
}

func TestEventMapping(t *testing.T) {
	raw := strings.Replace(event(eventID), `"properties":{"plan":"pro"}`,
		`"properties":{"plan":"pro","html":"<b>&</b>"},"future_field":{"x":1}`, 1)
	raw = strings.Replace(raw, `"event":"Order Created"`, `"event":"`+strings.Repeat("é", 300)+`"`, 1)
	results, rows, stripped := processEvents(batchContext{projectID: testProject, receivedAt: testNow}, []json.RawMessage{json.RawMessage(raw)})
	if results[0].Status != "accepted" || stripped != 1 {
		t.Fatalf("got %+v with %d stripped fields", results[0], stripped)
	}
	row := rows.events[0]
	wantPerson, _ := anonymousPersonID(testProject, anonymousID)
	if row.PersonID != wantPerson || row.ProjectID != testProject || row.UserID != nil {
		t.Fatalf("unexpected identity columns %+v", row)
	}
	if len([]rune(row.Event)) != maxStringChars {
		t.Fatalf("event name has %d code points, want truncation to %d", len([]rune(row.Event)), maxStringChars)
	}
	if row.Timestamp != "2026-11-27 23:59:00.000" || row.ClientTimestamp != row.Timestamp || row.ReceivedAt != "2026-11-28 00:00:01.000" {
		t.Fatalf("unexpected times %q %q %q", row.Timestamp, row.ClientTimestamp, row.ReceivedAt)
	}
	if row.Properties != `{"html":"<b>&</b>","plan":"pro"}` {
		t.Fatalf("unexpected properties %s", row.Properties)
	}
	if row.ScreenSeq != 1 || row.ScreenWidth != 393.5 || row.SDKName != "path-android" || row.NetworkStatus != nil {
		t.Fatalf("unexpected context columns %+v", row)
	}
	if len(rows.distinctIDs) != 0 || len(rows.overrides) != 0 {
		t.Fatal("track events must not write identity rows")
	}
}

func TestAutocaptureElementColumns(t *testing.T) {
	element := `"element":{"selector":"[root]>CardView#pickup","path_id":null,"x_dp":4,"y_dp":5.5,` +
		`"bounds":{"x":10,"y":20,"w":100,"h":50,"z":9},"interaction":"tap","nodes":[` +
		`{"class":"CardView","res_id":"pickup","a11y_label":null,"text":"Book","index":0,"extra":1},` +
		`{"class":"LinearLayout","res_id":null,"a11y_label":null,"text":null,"index":2}]}`
	raw := eventWith(eventID, `"type":"autocapture","user_id":null,`+element, "2026-11-27T23:59:00Z")
	results, rows, stripped := processEvents(batchContext{projectID: testProject, receivedAt: testNow}, []json.RawMessage{json.RawMessage(raw)})
	if results[0].Status != "accepted" || stripped != 2 {
		t.Fatalf("got %+v with %d stripped fields", results[0], stripped)
	}
	columns := rows.events[0].elementColumns
	if columns.ElementSelector != "[root]>CardView#pickup" || columns.ElementPathID != nil ||
		columns.ElementInteraction != "tap" || *columns.ElementYDP != 5.5 || *columns.ElementBoundsW != 100 ||
		columns.ElementTargetClass != "CardView" || *columns.ElementTargetResID != "pickup" || *columns.ElementTargetText != "Book" {
		t.Fatalf("unexpected element columns %+v", columns)
	}
	if strings.Contains(columns.ElementNodes, "extra") || !strings.HasPrefix(columns.ElementNodes, `[{"a11y_label":null,"class":"CardView"`) {
		t.Fatalf("unexpected nodes JSON %s", columns.ElementNodes)
	}
}

func TestIdentifyWritesIdentityRows(t *testing.T) {
	raw := eventWith(eventID, `"type":"identify","user_id":"user-42"`, "2026-11-27T23:59:00Z")
	_, rows, _ := processEvents(batchContext{projectID: testProject, receivedAt: testNow}, []json.RawMessage{json.RawMessage(raw)})
	userPerson, _ := userPersonID(testProject, "user-42")
	anonPerson, _ := anonymousPersonID(testProject, anonymousID)
	if rows.events[0].PersonID != userPerson {
		t.Fatalf("identify person %s, want user person %s", rows.events[0].PersonID, userPerson)
	}
	if len(rows.distinctIDs) != 2 || len(rows.overrides) != 1 ||
		rows.overrides[0].PersonID != anonPerson || rows.overrides[0].CanonicalPersonID != userPerson ||
		rows.overrides[0].UpdatedAt != "2026-11-27 23:59:00.000" {
		t.Fatalf("unexpected identity rows %+v", rows.identityRows)
	}
}

func TestEventTimeHandling(t *testing.T) {
	tests := []struct {
		name, sentAt, timestamp, status, reason, stored string
	}{
		{"within tolerance", "2026-11-27T23:59:00Z", "2026-11-27T23:58:00Z", "accepted", "", "2026-11-27 23:58:00.000"},
		{"slow clock corrected", "2026-11-27T23:00:01Z", "2026-11-27T22:30:00Z", "accepted", "", "2026-11-27 23:30:00.000"},
		{"nanoseconds truncate to milliseconds", sentAt, "2026-11-27T23:59:00.123456789+07:00", "accepted", "", "2026-11-27 16:59:00.123"},
		{"future after correction", sentAt, "2026-11-28T01:00:02Z", "drop", "future_timestamp", ""},
		{"stale after correction", sentAt, "2026-11-20T23:59:00Z", "drop", "stale_timestamp", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			sent, _ := time.Parse(time.RFC3339Nano, test.sentAt)
			raw := eventWith(eventID, `"type":"track","user_id":null`, test.timestamp)
			ctx := batchContext{projectID: testProject, receivedAt: testNow, skew: clockSkew(testNow, sent)}
			results, rows, _ := processEvents(ctx, []json.RawMessage{json.RawMessage(raw)})
			if results[0].Status != test.status || results[0].Reason != test.reason {
				t.Fatalf("got %+v", results[0])
			}
			if test.stored != "" && rows.events[0].Timestamp != test.stored {
				t.Fatalf("stored %s, want %s", rows.events[0].Timestamp, test.stored)
			}
		})
	}
}

func TestOversizedEventDrops(t *testing.T) {
	raw := strings.Replace(event(eventID), `"plan":"pro"`, `"plan":"pro","pad":"`+strings.Repeat("x", maxEventBytes)+`"`, 1)
	results, _, _ := processEvents(batchContext{projectID: testProject, receivedAt: testNow}, []json.RawMessage{json.RawMessage(raw)})
	if results[0].Status != "drop" || results[0].Reason != "event_too_large" || results[0].EventID != eventID {
		t.Fatalf("got %+v", results[0])
	}
}

func TestPropertiesArePrecheckedBeforeSchemaValidation(t *testing.T) {
	withProperties := func(properties string) json.RawMessage {
		return json.RawMessage(strings.Replace(event(eventID), `"properties":{"plan":"pro"}`, `"properties":`+properties, 1))
	}
	var tooMany strings.Builder
	tooMany.WriteByte('{')
	for index := range maxEventProperties + 1 {
		if index > 0 {
			tooMany.WriteByte(',')
		}
		fmt.Fprintf(&tooMany, `"p%d":"v"`, index)
	}
	tooMany.WriteByte('}')
	for _, test := range []struct {
		name, properties, reason string
	}{
		{"first non-string value in key order", `{"z":1,"b":true,"a":"ok"}`, `invalid_event: property value at JSON Pointer "/properties/b" must be a string`},
		{"null value", `{"a":null}`, `invalid_event: property value at JSON Pointer "/properties/a" must be a string`},
		{"escaped key", `{"a/b~c":{}}`, `invalid_event: property value at JSON Pointer "/properties/a~1b~0c" must be a string`},
		{"too many keys", tooMany.String(), "invalid_event: properties has more than 254 keys"},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, _, _, _ := processEvent(batchContext{projectID: testProject, receivedAt: testNow}, withProperties(test.properties))
			if result.Status != "drop" || result.Reason != test.reason || result.EventID != eventID {
				t.Fatalf("got %+v, want drop %q", result, test.reason)
			}
		})
	}
	result, _, _, _ := processEvent(batchContext{projectID: testProject, receivedAt: testNow}, withProperties(`{"a":"1","b":""}`))
	if result.Status != "accepted" {
		t.Fatalf("string properties were rejected: %+v", result)
	}
}
