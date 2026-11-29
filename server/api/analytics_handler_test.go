package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

const projectPath = "/api/v1/projects/" + testProjectID

func TestAnalyticsEndpoints(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	insights := `{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day","series":[{"event":"Order Created","measure":"uniques"}],"compare":true}`
	funnel := `{"date_from":"2026-11-01","date_to":"2026-11-29","steps":[{"event":"a"},{"event":"b"}],"window_seconds":60}`
	retention := `{"date_from":"2026-11-01","date_to":"2026-11-29","start_event":"a","return_event":"b","period":"week","periods":4}`
	persons := encodeCursor(personCursorVersion, 7, testPersonID)
	before := encodeCursor(personEventCursorVersion, 9, testPersonID)
	tests := []struct {
		name     string
		method   string
		path     string
		body     string
		status   int
		wantCall string
		wantBody string
	}{
		{"insights", "POST", "/insights", insights, 200, "Insights", `"compare":null`},
		{"funnels", "POST", "/funnels", funnel, 200, "Funnel", `"breakdowns":null`},
		{"retention", "POST", "/retention", retention, 200, "Retention", `"cohorts":[]`},
		{"invalid insights", "POST", "/insights", `{"granularity":"day"}`, 400, "", `"code":"invalid_request"`},
		{"malformed body", "POST", "/funnels", `{"steps":`, 400, "", `"code":"invalid_request"`},
		{"two objects", "POST", "/retention", retention + retention, 400, "", "single JSON object"},
		{"oversized body", "POST", "/insights", `{"filters":"` + strings.Repeat("x", 70<<10) + `"}`, 400, "", "at most 65536 bytes"},
		{"event names", "GET", "/event-names?search=order&limit=5", "", 200, "EventNames", `"names":[{"event":"Order Created"`},
		{"event names limit", "GET", "/event-names?limit=501", "", 400, "", "1 to 500"},
		{"event names search", "GET", "/event-names?search=" + strings.Repeat("s", 256), "", 400, "", "search"},
		{"property keys", "GET", "/property-keys?event=Order+Created", "", 200, "PropertyKeys", `"keys":[{"key":"plan","kind":"property"}]`},
		{"persons", "GET", "/persons?search=u-1&limit=10&cursor=" + persons, "", 200, "Persons", `"next_cursor":null`},
		{"persons cursor", "GET", "/persons?cursor=" + before, "", 400, "", "invalid_cursor"},
		{"persons limit", "GET", "/persons?limit=0", "", 400, "", "1 to 200"},
		{"person", "GET", "/persons/" + strings.ToUpper(testPersonID), "", 200, "Person", `"person_id":"` + testPersonID + `"`},
		{"unknown person", "GET", "/persons/" + otherProject, "", 404, "", "not_found"},
		{"invalid person ID", "GET", "/persons/42", "", 404, "", "not_found"},
		{"person events", "GET", "/persons/" + testPersonID + "/events?limit=3&before=" + before, "", 200, "PersonEvents", `"events":[]`},
		{"person events cursor", "GET", "/persons/" + testPersonID + "/events?before=" + persons, "", 400, "", "invalid_cursor"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server.analytics.lastCall = ""
			response := server.do(request{method: test.method, path: projectPath + test.path, body: test.body, cookie: cookie,
				csrf: test.method != "GET"})
			if response.Code != test.status || !strings.Contains(response.Body.String(), test.wantBody) {
				t.Fatalf("got HTTP %d %s, want %d containing %s", response.Code, response.Body, test.status, test.wantBody)
			}
			if server.analytics.lastCall != test.wantCall {
				t.Fatalf("store call %q, want %q", server.analytics.lastCall, test.wantCall)
			}
		})
	}

	server.do(request{method: "POST", path: projectPath + "/insights", body: insights, cookie: cookie, csrf: true})
	q := server.analytics.last.(insightsQuery)
	if !q.Compare || q.rng.days() != 29 || q.Series[0].Measure != measureUniques {
		t.Fatalf("insights query reached the store as %+v", q)
	}
	server.do(request{method: "GET", path: projectPath + "/persons?search=u-1&limit=10&cursor=" + persons, cookie: cookie})
	if p := server.analytics.last.(personsQuery); p.search != "u-1" || p.limit != 10 || p.cursor == nil || p.cursor.millis != 7 {
		t.Fatalf("persons query reached the store as %+v", p)
	}
}

func TestAnalyticsAccess(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	body := `{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day","series":[{"event":"a","measure":"total"}]}`
	if response := server.do(request{method: "POST", path: projectPath + "/insights", body: body, cookie: cookie}); response.Code != 403 {
		t.Fatalf("POST without the CSRF header returned HTTP %d", response.Code)
	}
	if response := server.do(request{method: "POST", path: projectPath + "/insights", body: body, csrf: true}); response.Code != 401 {
		t.Fatalf("anonymous POST returned HTTP %d", response.Code)
	}
	for _, path := range []string{"/insights", "/funnels", "/retention"} {
		response := server.do(request{method: "POST", path: "/api/v1/projects/" + otherProject + path, body: body, cookie: cookie, csrf: true})
		if response.Code != 404 || server.analytics.lastCall != "" {
			t.Fatalf("%s for a non-member returned HTTP %d and reached %q", path, response.Code, server.analytics.lastCall)
		}
	}
	for _, path := range []string{"/event-names", "/property-keys", "/persons", "/persons/" + testPersonID, "/reports"} {
		response := server.do(request{method: "GET", path: "/api/v1/projects/" + otherProject + path, cookie: cookie})
		if response.Code != 404 {
			t.Fatalf("%s for a non-member returned HTTP %d", path, response.Code)
		}
	}
}

func TestAnalyticsQueryErrors(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	body := `{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day","series":[{"event":"a","measure":"total"}]}`
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{errors.New("ClickHouse returned HTTP 500: Code: 159. DB::Exception: Timeout exceeded: elapsed 10 s"), 422, "query_too_expensive"},
		{errors.New("ClickHouse returned HTTP 500: Code: 241. DB::Exception: Memory limit exceeded"), 422, "query_too_expensive"},
		{errors.New("ClickHouse returned HTTP 500: Code: 396. DB::Exception: Limit for result exceeded"), 422, "query_too_expensive"},
		{errors.New("ClickHouse returned HTTP 500: Code: 60. DB::Exception: Unknown table secret_table"), 503, "unavailable"},
	}
	for _, test := range tests {
		server.analytics.failErr = test.err
		response := server.do(request{method: "POST", path: projectPath + "/insights", body: body, cookie: cookie, csrf: true})
		var failure apiError
		if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || response.Code != test.status ||
			failure.Code != test.code || strings.Contains(response.Body.String(), "DB::Exception") {
			t.Fatalf("%v: got HTTP %d %s", test.err, response.Code, response.Body)
		}
	}
}

func TestPersonsTooExpensiveMessage(t *testing.T) {
	server := newTestServer(t)
	server.analytics.failErr = errors.New("ClickHouse returned HTTP 500: Code: 241. DB::Exception: Memory limit exceeded")
	response := server.do(request{method: "GET", path: projectPath + "/persons", cookie: server.login(t)})
	var failure apiError
	if err := json.Unmarshal(response.Body.Bytes(), &failure); err != nil || response.Code != http.StatusUnprocessableEntity ||
		failure.Code != "query_too_expensive" || !strings.Contains(failure.Message, "too many people") ||
		strings.Contains(failure.Message, "date range") {
		t.Fatalf("got HTTP %d %s", response.Code, response.Body)
	}
}

func TestSavedReportsEndpoints(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	reports := projectPath + "/reports"

	created := server.do(request{method: "POST", path: reports, cookie: cookie, csrf: true,
		body: `{"name":"Orders","kind":"insights","query":{"granularity":"day"}}`})
	var report savedReport
	if created.Code != http.StatusCreated || json.Unmarshal(created.Body.Bytes(), &report) != nil || report.Name != "Orders" {
		t.Fatalf("create returned HTTP %d %s", created.Code, created.Body)
	}
	tests := []struct {
		name   string
		method string
		path   string
		body   string
		csrf   bool
		status int
	}{
		{"list", "GET", reports, "", false, 200},
		{"invalid kind", "POST", reports, `{"name":"x","kind":"heatmaps","query":{}}`, true, 400},
		{"query not an object", "POST", reports, `{"name":"x","kind":"insights","query":"day"}`, true, 400},
		{"create without CSRF", "POST", reports, `{"name":"x","kind":"insights","query":{}}`, false, 403},
		// Postgres text and jsonb cannot hold NUL or invalid UTF-8.
		{"NUL in name", "POST", reports, `{"name":"a\u0000b","kind":"insights","query":{}}`, true, 400},
		{"NUL in query value", "POST", reports, `{"name":"x","kind":"insights","query":{"a":["\u0000"]}}`, true, 400},
		{"NUL in query key", "POST", reports, `{"name":"x","kind":"insights","query":{"\u0000":1}}`, true, 400},
		{"invalid UTF-8 in query", "POST", reports, "{\"name\":\"x\",\"kind\":\"insights\",\"query\":{\"a\":\"\xff\"}}", true, 400},
		{"escaped backslash before u0000", "POST", reports, `{"name":"x","kind":"insights","query":{"a":"\\u0000"}}`, true, 201},
		{"NUL in update", "PUT", reports + "/" + report.ID, `{"name":"x","kind":"insights","query":{"a":"\u0000"}}`, true, 400},
		{"update", "PUT", reports + "/" + report.ID, `{"name":"Renamed","kind":"funnels","query":{}}`, true, 200},
		{"update unknown", "PUT", reports + "/" + testPersonID, `{"name":"x","kind":"funnels","query":{}}`, true, 404},
		{"update invalid ID", "PUT", reports + "/nope", `{"name":"x","kind":"funnels","query":{}}`, true, 404},
		{"update other project", "PUT", "/api/v1/projects/" + otherProject + "/reports/" + report.ID, `{"name":"x","kind":"funnels","query":{}}`, true, 404},
		{"delete without CSRF", "DELETE", reports + "/" + report.ID, "", false, 403},
		{"delete", "DELETE", reports + "/" + report.ID, "", true, 204},
		{"delete again", "DELETE", reports + "/" + report.ID, "", true, 404},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := server.do(request{method: test.method, path: test.path, body: test.body, cookie: cookie, csrf: test.csrf})
			if response.Code != test.status {
				t.Fatalf("got HTTP %d %s, want %d", response.Code, response.Body, test.status)
			}
		})
	}
}
