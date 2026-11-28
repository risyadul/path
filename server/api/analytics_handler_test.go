package main

import (
	"encoding/json"
	"errors"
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
	for _, path := range []string{"/event-names", "/property-keys"} {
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
