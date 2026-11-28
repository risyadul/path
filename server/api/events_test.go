package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

const (
	liveEventA = "019bc460-d00a-7000-8000-000000000000"
	liveEventB = "019bc460-d00b-7000-8000-000000000000"
)

func sampleEvent(id string, receivedAtMs int64) event {
	return event{EventID: id, Event: "Checkout", Type: "track", Properties: json.RawMessage(`{}`), receivedAtMs: receivedAtMs,
		ReceivedAt: formatMillis(receivedAtMs), Timestamp: formatMillis(receivedAtMs)}
}

func afterCursorEvent(id string, receivedAtMs int64) event {
	e := sampleEvent(id, receivedAtMs)
	e.afterCursor = true
	return e
}

func TestLiveEvents(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	livePath := "/api/v1/projects/" + testProjectID + "/events/live"
	incoming := liveCursor{receivedAtMs: 1_795_000_000_000, eventID: liveEventA}.encode()

	tests := []struct {
		name       string
		query      string
		live       []event
		status     int
		wantLimit  int
		wantAfter  *liveCursor
		wantCursor *string
	}{
		{"defaults", "", []event{sampleEvent(liveEventB, 1_795_000_000_500), sampleEvent(liveEventA, 1_795_000_000_000)}, 200, 100, nil,
			new(liveCursor{receivedAtMs: 1_795_000_000_500, eventID: liveEventB}.encode())},
		{"no events and no cursor", "?limit=200", nil, 200, 200, nil, nil},
		{"no new events keeps the cursor", "?limit=1&after=" + incoming, nil, 200, 1,
			&liveCursor{receivedAtMs: 1_795_000_000_000, eventID: liveEventA}, &incoming},
		// Ascending with a cursor: overlap events never move the cursor back.
		{"only overlap events keep the cursor", "?after=" + incoming, []event{sampleEvent(liveEventB, 1_794_999_998_000)}, 200, 100,
			&liveCursor{receivedAtMs: 1_795_000_000_000, eventID: liveEventA}, &incoming},
		{"newest new event moves the cursor", "?after=" + incoming,
			[]event{sampleEvent(liveEventA, 1_795_000_000_000), afterCursorEvent(liveEventB, 1_795_000_000_900)}, 200, 100,
			&liveCursor{receivedAtMs: 1_795_000_000_000, eventID: liveEventA},
			new(liveCursor{receivedAtMs: 1_795_000_000_900, eventID: liveEventB}.encode())},
		{"limit zero", "?limit=0", nil, 400, 0, nil, nil},
		{"limit too large", "?limit=201", nil, 400, 0, nil, nil},
		{"limit not a number", "?limit=ten", nil, 400, 0, nil, nil},
		{"bad cursor", "?after=bad!", nil, 400, 0, nil, nil},
		{"empty cursor", "?after=", nil, 400, 0, nil, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server.events.calls = nil
			server.events.live = test.live
			response := server.do(request{method: "GET", path: livePath + test.query, cookie: cookie})
			if response.Code != test.status {
				t.Fatalf("got HTTP %d, want %d: %s", response.Code, test.status, response.Body)
			}
			if test.status != 200 {
				if len(server.events.calls) != 0 {
					t.Fatal("invalid request reached the event store")
				}
				return
			}
			call := server.events.calls[0]
			if call.projectID != testProjectID || call.limit != test.wantLimit ||
				(call.after == nil) != (test.wantAfter == nil) || (call.after != nil && *call.after != *test.wantAfter) {
				t.Fatalf("store called with %+v", call)
			}
			var body struct {
				Events     []map[string]any `json:"events"`
				NextCursor *string          `json:"next_cursor"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Events == nil || len(body.Events) != len(test.live) {
				t.Fatalf("got events %v", body.Events)
			}
			if (body.NextCursor == nil) != (test.wantCursor == nil) || (body.NextCursor != nil && *body.NextCursor != *test.wantCursor) {
				t.Fatalf("next_cursor = %v, want %v", body.NextCursor, test.wantCursor)
			}
			if !strings.Contains(response.Body.String(), `"next_cursor":`) {
				t.Fatal("next_cursor must be present, even when null")
			}
		})
	}
}

func TestProjectAccess(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	server.events.detail[liveEventA] = sampleEvent(liveEventA, 1)
	tests := []struct {
		name   string
		path   string
		cookie *http.Cookie
		status int
	}{
		{"anonymous live", "/api/v1/projects/" + testProjectID + "/events/live", nil, 401},
		{"anonymous detail", "/api/v1/projects/" + testProjectID + "/events/" + liveEventA, nil, 401},
		{"non-member live", "/api/v1/projects/" + otherProject + "/events/live", cookie, 404},
		{"non-member detail", "/api/v1/projects/" + otherProject + "/events/" + liveEventA, cookie, 404},
		{"invalid project ID", "/api/v1/projects/not-a-uuid/events/live", cookie, 404},
		{"invalid event ID", "/api/v1/projects/" + testProjectID + "/events/1", cookie, 404},
		{"unknown event", "/api/v1/projects/" + testProjectID + "/events/" + liveEventB, cookie, 404},
		{"member detail", "/api/v1/projects/" + testProjectID + "/events/" + strings.ToUpper(liveEventA), cookie, 200},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := server.do(request{method: "GET", path: test.path, cookie: test.cookie})
			if response.Code != test.status {
				t.Fatalf("got HTTP %d, want %d: %s", response.Code, test.status, response.Body)
			}
			if test.status == 404 && response.Body.String() != "{\"code\":\"not_found\",\"message\":\"Not found.\"}\n" {
				t.Fatalf("404 body %s reveals more than not_found", response.Body)
			}
		})
	}
}

func TestEventStoreFailure(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	server.events.failErr = errors.New("ClickHouse returned HTTP 500: secret detail")
	for _, path := range []string{"/events/live", "/events/" + liveEventA} {
		response := server.do(request{method: "GET", path: "/api/v1/projects/" + testProjectID + path, cookie: cookie})
		if response.Code != 503 || strings.Contains(response.Body.String(), "secret") {
			t.Fatalf("%s: got HTTP %d, body %s", path, response.Code, response.Body)
		}
	}
}
