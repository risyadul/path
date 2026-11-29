package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	pickupRule = `{"version":1,"match":"all","conditions":[{"field":"event","op":"eq","value":"$tap"},` +
		`{"field":"screen_name","op":"eq","value":"Home"},{"field":"element_selector","op":"matches_selector","value":"CardView#cvPickup"}]}`
	viewerPath = "/api/v1/projects/" + viewerProject
)

func createDefined(t *testing.T, server *testServer, cookie *http.Cookie, name string) definedEvent {
	t.Helper()
	response := server.do(request{method: "POST", path: projectPath + "/defined-events", cookie: cookie, csrf: true,
		body: `{"name":"` + name + `","description":"Pickup card on Home","rule":` + pickupRule + `}`})
	if response.Code != http.StatusCreated {
		t.Fatalf("create returned HTTP %d: %s", response.Code, response.Body)
	}
	var created definedEvent
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	return created
}

func TestDefinedEventsCRUD(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	created := createDefined(t, server, cookie, " Pickup tapped ")
	if created.Name != "Pickup tapped" || !strings.Contains(string(created.Rule), `"matches_selector"`) {
		t.Fatalf("created %+v", created)
	}

	tests := []struct {
		name, method, path, body string
		status                   int
		want                     string
	}{
		{"list", "GET", "/defined-events", "", 200, `"defined_events":[{"id":"` + created.ID + `","name":"Pickup tapped"`},
		{"duplicate name", "POST", "/defined-events", `{"name":"pickup TAPPED","rule":` + pickupRule + `}`, 409, `"code":"name_taken"`},
		{"invalid rule", "POST", "/defined-events", `{"name":"x","rule":{"version":1,"match":"all","conditions":[{"field":"sql","op":"eq","value":"1"}]}}`,
			400, "rule.conditions[0].field"},
		{"missing rule", "POST", "/defined-events", `{"name":"x"}`, 400, "rule is required"},
		// Unknown top-level fields are ignored, as on every other endpoint; the rule itself is strict.
		{"unknown body field", "POST", "/defined-events", `{"name":"x","rule":` + pickupRule + `,"extra":1}`, 201, `"name":"x"`},
		{"update", "PUT", "/defined-events/" + strings.ToUpper(created.ID), `{"name":"Pickup card","rule":` + pickupRule + `}`, 200,
			`"name":"Pickup card"`},
		{"update unknown", "PUT", "/defined-events/" + otherProject, `{"name":"y","rule":` + pickupRule + `}`, 404, "not_found"},
		{"update bad id", "PUT", "/defined-events/42", `{"name":"y","rule":` + pickupRule + `}`, 404, "not_found"},
		{"delete", "DELETE", "/defined-events/" + created.ID, "", 204, ""},
		{"delete again", "DELETE", "/defined-events/" + created.ID, "", 404, "not_found"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			response := server.do(request{method: test.method, path: projectPath + test.path, body: test.body, cookie: cookie,
				csrf: test.method != "GET"})
			if response.Code != test.status || !strings.Contains(response.Body.String(), test.want) {
				t.Fatalf("got HTTP %d %s, want %d containing %s", response.Code, response.Body, test.status, test.want)
			}
		})
	}
}

func TestViewersCannotWrite(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	writes := []struct{ method, path, body string }{
		{"POST", "/defined-events", `{"name":"x","rule":` + pickupRule + `}`},
		{"PUT", "/defined-events/" + otherProject, `{"name":"x","rule":` + pickupRule + `}`},
		{"DELETE", "/defined-events/" + otherProject, ""},
		{"POST", "/reports", `{"name":"x","kind":"insights","query":{}}`},
		{"PUT", "/reports/" + otherProject, `{"name":"x","kind":"insights","query":{}}`},
		{"DELETE", "/reports/" + otherProject, ""},
	}
	for _, write := range writes {
		response := server.do(request{method: write.method, path: viewerPath + write.path, body: write.body, cookie: cookie, csrf: true})
		if response.Code != http.StatusForbidden || !strings.Contains(response.Body.String(), `"code":"forbidden"`) {
			t.Errorf("viewer %s %s returned HTTP %d %s", write.method, write.path, response.Code, response.Body)
		}
	}
	if len(server.defined.events) != 0 || len(server.reports.reports) != 0 {
		t.Fatal("a viewer write reached the store")
	}
	reads := []struct{ method, path, body string }{
		{"GET", "/defined-events", ""},
		{"GET", "/reports", ""},
		{"GET", "/event-names", ""},
		{"POST", "/defined-events/preview", `{"rule":` + pickupRule + `}`},
	}
	for _, read := range reads {
		response := server.do(request{method: read.method, path: viewerPath + read.path, body: read.body, cookie: cookie,
			csrf: read.method != "GET"})
		if response.Code != http.StatusOK {
			t.Errorf("viewer %s %s returned HTTP %d %s", read.method, read.path, response.Code, response.Body)
		}
	}
	// Non-members still get 404 before any role check.
	response := server.do(request{method: "POST", path: "/api/v1/projects/" + otherProject + "/defined-events", cookie: cookie, csrf: true,
		body: `{"name":"x","rule":` + pickupRule + `}`})
	if response.Code != http.StatusNotFound {
		t.Fatalf("non-member write returned HTTP %d", response.Code)
	}
}

func TestDefinedEventPreview(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	response := server.do(request{method: "POST", path: projectPath + "/defined-events/preview", cookie: cookie, csrf: true,
		body: `{"rule":` + pickupRule + `}`})
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"total":2`) {
		t.Fatalf("preview returned HTTP %d %s", response.Code, response.Body)
	}
	args := server.analytics.last.([2]any)
	rng := args[1].(dateRange)
	// The clock reads 2026-11-29 12:00 UTC: 30 whole days ending today.
	if !rng.from.Equal(time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)) || !rng.end.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("preview range %v..%v", rng.from, rng.end)
	}
	bad := server.do(request{method: "POST", path: projectPath + "/defined-events/preview", cookie: cookie, csrf: true,
		body: `{"rule":{"version":1,"match":"all","conditions":[{"field":"element_selector","op":"matches_selector","value":"(a+)+"}]}}`})
	if bad.Code != http.StatusBadRequest || !strings.Contains(bad.Body.String(), "not a valid selector") {
		t.Fatalf("hostile preview returned HTTP %d %s", bad.Code, bad.Body)
	}
}

func TestEventNamesIncludeDefinedEvents(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	created := createDefined(t, server, cookie, "Pickup tapped")
	createDefined(t, server, cookie, "Voucher applied")

	var body struct {
		Names []struct {
			Event          string  `json:"event"`
			Kind           string  `json:"kind"`
			Type           string  `json:"type"`
			DefinedEventID *string `json:"defined_event_id"`
			Count30d       uint64  `json:"count_30d"`
		} `json:"names"`
	}
	get := func(query string) {
		t.Helper()
		response := server.do(request{method: "GET", path: projectPath + "/event-names" + query, cookie: cookie})
		if response.Code != http.StatusOK {
			t.Fatalf("event-names%s returned HTTP %d %s", query, response.Code, response.Body)
		}
		body.Names = nil
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
	}
	get("?search=PICKUP")
	if len(body.Names) != 2 || body.Names[0].Kind != "defined" || body.Names[0].Type != "defined" || body.Names[0].Event != "Pickup tapped" ||
		*body.Names[0].DefinedEventID != created.ID || body.Names[0].Count30d != 7 || body.Names[1].Kind != "event" {
		t.Fatalf("mixed names %+v", body.Names)
	}
	get("?kind=defined&limit=1")
	if len(body.Names) != 1 || body.Names[0].Kind != "defined" {
		t.Fatalf("defined names %+v", body.Names)
	}
	get("?kind=event")
	if len(body.Names) != 1 || body.Names[0].Kind != "event" || body.Names[0].DefinedEventID != nil {
		t.Fatalf("raw names %+v", body.Names)
	}
	response := server.do(request{method: "GET", path: projectPath + "/event-names?kind=screens", cookie: cookie})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("unknown kind returned HTTP %d", response.Code)
	}
}

func TestQueriesResolveDefinedEvents(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	created := createDefined(t, server, cookie, "Pickup tapped")
	ref := `{"defined_event_id":"` + strings.ToUpper(created.ID) + `"}`

	post := func(path, body string, status int) string {
		t.Helper()
		response := server.do(request{method: "POST", path: projectPath + path, body: body, cookie: cookie, csrf: true})
		if response.Code != status {
			t.Fatalf("%s returned HTTP %d %s, want %d", path, response.Code, response.Body, status)
		}
		return response.Body.String()
	}
	post("/insights", `{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day","series":[`+
		`{"defined_event_id":"`+created.ID+`","measure":"total"},{"event":"Order Created","measure":"total"}]}`, 200)
	insights := server.analytics.last.(insightsQuery)
	if insights.Series[0].ref.defined == nil || insights.Series[0].ref.name() != "Pickup tapped" || insights.Series[1].ref.defined != nil {
		t.Fatalf("insights refs %+v", insights.Series)
	}

	post("/funnels", `{"date_from":"2026-11-01","date_to":"2026-11-29","window_seconds":60,"steps":[{"event":"App Opened"},`+ref+`]}`, 200)
	funnel := server.analytics.last.(funnelQuery)
	if funnel.Steps[1].ref.defined == nil || funnel.Steps[0].ref.defined != nil {
		t.Fatalf("funnel refs %+v", funnel.Steps)
	}

	post("/retention", `{"date_from":"2026-11-01","date_to":"2026-11-29","start_event":`+ref+`,"return_event":"Order Created","period":"day","periods":3}`, 200)
	retention := server.analytics.last.(retentionQuery)
	if retention.start.defined == nil || retention.back.name() != "Order Created" {
		t.Fatalf("retention refs %+v %+v", retention.start, retention.back)
	}

	for name, body := range map[string]string{
		"unknown id": `{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day","series":[{"defined_event_id":"` +
			otherProject + `","measure":"total"}]}`,
		"both": `{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day","series":[{"event":"a","defined_event_id":"` +
			created.ID + `","measure":"total"}]}`,
		"bad id": `{"date_from":"2026-11-01","date_to":"2026-11-29","granularity":"day","series":[{"defined_event_id":"x","measure":"total"}]}`,
	} {
		if got := post("/insights", body, 400); !strings.Contains(got, "invalid_request") {
			t.Errorf("%s: %s", name, got)
		}
	}
	got := post("/retention", `{"date_from":"2026-11-01","date_to":"2026-11-29","start_event":{"defined_event_id":"`+created.ID+`","sql":"1"},`+
		`"return_event":"b","period":"day","periods":3}`, 400)
	if !strings.Contains(got, "invalid_request") {
		t.Fatalf("retention object with an unknown key: %s", got)
	}
	// A defined event from another project is unknown here.
	server.defined.events[viewerProject+"/"+otherProject] = definedEvent{ID: otherProject, Name: "Elsewhere"}
	post("/funnels", `{"date_from":"2026-11-01","date_to":"2026-11-29","window_seconds":60,"steps":[{"event":"a"},{"defined_event_id":"`+
		otherProject+`"}]}`, 400)
}

func definedRef(t *testing.T, id string) eventRef {
	t.Helper()
	return eventRef{definedID: id, defined: &definedEvent{ID: id, Name: "Pickup tapped", rule: mustRule(t, pickupRule)}}
}

func TestGoldenDefinedEventSQL(t *testing.T) {
	const id = "77777777-7777-4777-8777-000000000001"
	insights := mustValidate[insightsQuery](t, insightsRequest{DateFrom: "2026-11-02", DateTo: "2026-11-15", Granularity: granularityDay,
		Series: []insightsSeries{{DefinedEventID: id, Measure: measureTotal, Filters: hostileFilters()[:1]}}})
	insights.Series[0].ref = definedRef(t, id)
	built := buildInsightsSQL(testProjectID, insights, insights.Series[0], insights.rng, nil)
	assertNoInterpolation(t, built.points+built.totals, built.params)
	checkGolden(t, "defined_insights_totals", built.totals, built.params)

	funnel := mustValidate[funnelQuery](t, funnelRequest{DateFrom: "2026-11-02", DateTo: "2026-11-15", WindowSeconds: 3600,
		Steps: []funnelStep{{Event: "App Opened"}, {DefinedEventID: id}}})
	funnel.Steps[1].ref = definedRef(t, id)
	sql, params := buildFunnelSQL(testProjectID, funnel, false)
	assertNoInterpolation(t, sql, params)
	checkGolden(t, "defined_funnel", sql, params)

	retention := mustValidate[retentionQuery](t, retentionRequest{DateFrom: "2026-11-02", DateTo: "2026-11-08",
		StartEvent: namedEvent("App Opened"), ReturnEvent: namedEvent("x"), Period: periodDay, Periods: 2})
	retention.back = definedRef(t, id)
	sql, params = buildRetentionSQL(testProjectID, retention)
	assertNoInterpolation(t, sql, params)
	checkGolden(t, "defined_retention", sql, params)

	rule := mustRule(t, pickupRule)
	days, samples, params := buildPreviewSQL(testProjectID, rule, dateRange{from: time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC),
		end: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)})
	assertNoInterpolation(t, days+samples, params)
	checkGolden(t, "defined_preview_days", days, params)
	checkGolden(t, "defined_preview_samples", samples, params)

	sql, params = buildDefinedStatsSQL(testProjectID, []definedEvent{{rule: rule}, {rule: mustRule(t,
		`{"version":1,"match":"any","conditions":[{"field":"element_target_text","op":"contains","value":"`+strings.ReplaceAll(hostile, `\`, `\\`)+`"}]}`)}})
	assertNoInterpolation(t, sql, params)
	checkGolden(t, "defined_stats", sql, params)
}

func TestDefinedStatsStore(t *testing.T) {
	reader := &lockedReader{results: []sqlResult{{"AS counts", []string{`{"counts":[4,0],"last_seen_ms":[1795000000000,0]}`}}}}
	events := []definedEvent{{ID: "a", Name: "A", rule: mustRule(t, pickupRule)}, {ID: "b", Name: "B", rule: mustRule(t, pickupRule)}}
	names, err := clickHouseAnalytics{client: reader}.DefinedEventStats(t.Context(), testProjectID, events)
	if err != nil || len(names) != 2 || names[0].Count30d != 4 || *names[0].LastSeen != "2026-11-18T11:06:40.000Z" ||
		names[1].LastSeen != nil || *names[1].DefinedEventID != "b" || names[1].Kind != "defined" {
		t.Fatalf("stats %+v, %v", names, err)
	}
	many := make([]definedEvent, definedStatsBatch+1)
	for i := range many {
		many[i] = events[0]
	}
	reader.queries = nil
	if _, err := (clickHouseAnalytics{client: reader}).DefinedEventStats(t.Context(), testProjectID, many); err != nil || len(reader.queries) != 2 {
		t.Fatalf("batched %d queries, %v", len(reader.queries), err)
	}
}

func TestPreviewStoreDensifies(t *testing.T) {
	reader := &lockedReader{results: []sqlResult{
		{"GROUP BY day", []string{`{"day":"2026-11-28","matches":3}`, `{"day":"2026-11-29","matches":1}`}},
		{"LIMIT 1 BY event_id", []string{`{"event_id":"e1","event":"$tap","type":"autocapture","timestamp_ms":1795000000000,` +
			`"screen_name":"Home","element_selector":"[root]>CardView:eq(0)#cvPickup","element_path_id":null,"element_target_text":"Book",` +
			`"element_target_class":"CardView","element_target_res_id":"cvPickup"}`}},
	}}
	rng := dateRange{from: time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC), end: time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)}
	preview, err := clickHouseAnalytics{client: reader}.PreviewDefinedEvent(t.Context(), testProjectID, mustRule(t, pickupRule), rng)
	if err != nil || preview.Total != 4 || len(preview.Days) != 30 || preview.Days[0].Date != "2026-10-31" || preview.Days[28].Count != 3 ||
		preview.Days[29].Count != 1 || len(preview.Samples) != 1 || *preview.Samples[0].TargetText != "Book" || preview.Samples[0].PathID != nil {
		t.Fatalf("preview %+v, %v", preview, err)
	}
}
