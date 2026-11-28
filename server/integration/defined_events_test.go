//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The M3 gate: a defined event over autocapture taps must count exactly what
// a manual track call fired from the same click handler counts.
//
// Each "pickup" interaction stores an autocapture $tap on Home and a track
// "Pickup Tapped" with the same timestamp. Days are relative to today (UTC)
// so the preview's last-30-days window covers them. dN = base + N days.
//
//	P1 d1 09:55 App Opened, 10:00 pickup, 10:05 pickup, 10:10 tap #cvSend (distractor), 10:30 Order Created
//	P2 d1 10:55 App Opened, 11:00 pickup in another layout (FrameLayout>LinearLayout>CardView:eq(0)#cvPickup)
//	   d3 12:00 long press on pickup (distractor: not $tap)
//	P3 d3 08:55 App Opened, 09:00 pickup from a cut selector ("…>LinearLayout:eq(0)>CardView:eq(2)#cvPickup"),
//	   09:30 pickup selector on Orders (distractor: other screen), 09:40 Order Created
//	P4 d5 17:55 App Opened, 18:00 pickup (the tap stored twice under one event_id: a retried batch),
//	   18:05 tap #cvPickupInfo (distractor: longer entry name)
//	P5 d8 07:55 App Opened, 08:00 pickup, 08:02 tap on a TextView inside the card (distractor: not the target),
//	   d9 09:00 Order Created (25 h later: outside a one-day window)
//	P6 d9 12:00 App Opened, no pickup
const (
	pickupSelector   = "[root]>LinearLayout:eq(0)>CardView:eq(2)#cvPickup"
	pickupDefinition = `{"version":1,"match":"all","conditions":[{"field":"event","op":"eq","value":"$tap"},` +
		`{"field":"screen_name","op":"eq","value":"Home"},` +
		`{"field":"element_selector","op":"matches_selector","value":"LinearLayout>CardView#cvPickup"}]}`
)

type tapFixture struct {
	rows []map[string]any
	dup  map[string]any
}

func seedPickupFixture(t *testing.T, projectID string, base time.Time) {
	t.Helper()
	at := func(d, hh, mm int) time.Time {
		return base.Add(time.Duration(d)*day + time.Duration(hh)*time.Hour + time.Duration(mm)*time.Minute)
	}
	row := func(p int, name, typ, screen string, ts time.Time) map[string]any {
		stamp := ts.Format("2006-01-02 15:04:05.000")
		return map[string]any{
			"event_id": newUUID(t), "project_id": projectID, "event": name, "type": typ,
			"timestamp": stamp, "client_timestamp": stamp, "received_at": ts.Add(time.Second).Format("2006-01-02 15:04:05.000"),
			"anonymous_id": anonymous(p), "person_id": person(p), "session_id": anonymous(2000 + p),
			"properties": "{}", "screen_name": screen, "os_name": "Android", "sdk_name": "path-android", "app_version": "5.3.0",
		}
	}
	track := func(p int, name string, ts time.Time) map[string]any { return row(p, name, "track", "Home", ts) }
	tap := func(p int, name, screen, selector string, ts time.Time) map[string]any {
		r := row(p, name, "autocapture", screen, ts)
		segments := strings.Split(selector, ">")
		target := segments[len(segments)-1]
		class, _, _ := strings.Cut(target, ":eq(")
		_, entry, _ := strings.Cut(target, "#")
		r["element_selector"] = selector
		r["element_interaction"] = "tap"
		r["element_target_class"] = class
		r["element_target_text"] = "Book pickup"
		if entry != "" {
			r["element_target_res_id"] = entry
		}
		if name == "$long_press" {
			r["element_interaction"] = "long_press"
		}
		return r
	}
	// pickup returns the tap and the manual track call for one interaction.
	pickup := func(p int, selector string, ts time.Time) []map[string]any {
		return []map[string]any{tap(p, "$tap", "Home", selector, ts), track(p, "Pickup Tapped", ts)}
	}

	var rows []map[string]any
	rows = append(rows, track(1, "App Opened", at(1, 9, 55)))
	rows = append(rows, pickup(1, pickupSelector, at(1, 10, 0))...)
	rows = append(rows, pickup(1, pickupSelector, at(1, 10, 5))...)
	rows = append(rows, tap(1, "$tap", "Home", "[root]>LinearLayout:eq(0)>CardView:eq(3)#cvSend", at(1, 10, 10)))
	rows = append(rows, track(1, "Order Created", at(1, 10, 30)))

	rows = append(rows, track(2, "App Opened", at(1, 10, 55)))
	rows = append(rows, pickup(2, "[root]>FrameLayout:eq(1)>LinearLayout:eq(0)>CardView:eq(0)#cvPickup", at(1, 11, 0))...)
	rows = append(rows, tap(2, "$long_press", "Home", pickupSelector, at(3, 12, 0)))

	rows = append(rows, track(3, "App Opened", at(3, 8, 55)))
	rows = append(rows, pickup(3, "…>LinearLayout:eq(0)>CardView:eq(2)#cvPickup", at(3, 9, 0))...)
	rows = append(rows, tap(3, "$tap", "Orders", pickupSelector, at(3, 9, 30)))
	rows = append(rows, track(3, "Order Created", at(3, 9, 40)))

	rows = append(rows, track(4, "App Opened", at(5, 17, 55)))
	p4 := pickup(4, pickupSelector, at(5, 18, 0))
	rows = append(rows, p4...)
	rows = append(rows, tap(4, "$tap", "Home", "[root]>LinearLayout:eq(0)>CardView:eq(2)#cvPickupInfo", at(5, 18, 5)))

	rows = append(rows, track(5, "App Opened", at(8, 7, 55)))
	rows = append(rows, pickup(5, pickupSelector, at(8, 8, 0))...)
	rows = append(rows, tap(5, "$tap", "Home", pickupSelector+">TextView:eq(0)", at(8, 8, 2)))
	rows = append(rows, track(5, "Order Created", at(9, 9, 0)))

	rows = append(rows, track(6, "App Opened", at(9, 12, 0)))

	seedEvents(t, rows)
	// The retried copy of P4's tap arrives in its own insert with a later received_at.
	retry := map[string]any{}
	for key, value := range p4[0] {
		retry[key] = value
	}
	retry["received_at"] = at(5, 18, 1).Format("2006-01-02 15:04:05.000")
	seedEvents(t, []map[string]any{retry})
}

func TestComposeDefinedEventsMatchManualTracking(t *testing.T) {
	projectID := newUUID(t)
	api := newAnalyticsClient(t, projectID)
	now := time.Now().UTC()
	base := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).Add(-12 * day)
	seedPickupFixture(t, projectID, base)
	dateFrom, dateTo := base.Add(day).Format(time.DateOnly), base.Add(9*day).Format(time.DateOnly)

	// Created after the data: defined events apply retroactively.
	var created struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	api.expect("POST", "/defined-events", `{"name":"Pickup tapped","rule":`+pickupDefinition+`}`, http.StatusCreated, &created)
	defined := map[string]any{"defined_event_id": created.ID}
	manual := map[string]any{"event": "Pickup Tapped"}

	t.Run("insights", func(t *testing.T) {
		api.t = t
		for _, measure := range []string{"total", "uniques"} {
			var body insightsBody
			api.post("/insights", map[string]any{"date_from": dateFrom, "date_to": dateTo, "granularity": "day",
				"series": []map[string]any{with(defined, "measure", measure), with(manual, "measure", measure)}}, &body)
			if len(body.Series) != 2 {
				t.Fatalf("insights returned %+v", body)
			}
			tapped, tracked := body.Series[0], body.Series[1]
			if !reflect.DeepEqual(values(tapped.Points), values(tracked.Points)) || tapped.Total != tracked.Total {
				t.Fatalf("%s: defined %v (total %v) != manual %v (total %v)", measure,
					values(tapped.Points), tapped.Total, values(tracked.Points), tracked.Total)
			}
			// Six pickups (P4's retried tap counts once) by five people.
			want := map[string]float64{"total": 6, "uniques": 5}[measure]
			if tapped.Total != want {
				t.Fatalf("%s total = %v, want %v", measure, tapped.Total, want)
			}
		}
		var labelled struct {
			Series []struct {
				Event          string `json:"event"`
				DefinedEventID string `json:"defined_event_id"`
			} `json:"series"`
		}
		api.post("/insights", map[string]any{"date_from": dateFrom, "date_to": dateTo, "granularity": "week",
			"series": []map[string]any{with(defined, "measure", "total")}}, &labelled)
		if labelled.Series[0].Event != "Pickup tapped" || labelled.Series[0].DefinedEventID != created.ID {
			t.Fatalf("defined series labelled %+v", labelled.Series)
		}
	})

	t.Run("funnels", func(t *testing.T) {
		api.t = t
		type funnelBody struct {
			Steps []struct {
				Event  string   `json:"event"`
				Count  uint64   `json:"count"`
				Median *float64 `json:"median_seconds_from_previous"`
			} `json:"steps"`
		}
		run := func(steps ...map[string]any) funnelBody {
			var body funnelBody
			api.post("/funnels", map[string]any{"date_from": dateFrom, "date_to": dateTo, "window_seconds": 86400, "steps": steps}, &body)
			return body
		}
		counts := func(body funnelBody) []uint64 {
			out := make([]uint64, len(body.Steps))
			for i, s := range body.Steps {
				out[i] = s.Count
			}
			return out
		}
		opened, ordered := map[string]any{"event": "App Opened"}, map[string]any{"event": "Order Created"}
		for _, tc := range []struct {
			name           string
			defined, track funnelBody
			want           []uint64
		}{
			// P1-P6 opened; all but P6 picked up within a day.
			{"opened then pickup", run(opened, defined), run(opened, manual), []uint64{6, 5}},
			// P1-P5 picked up; P1 and P3 ordered within a day, P5 25 h later.
			{"pickup then order", run(defined, ordered), run(manual, ordered), []uint64{5, 2}},
		} {
			if got := counts(tc.defined); !reflect.DeepEqual(got, tc.want) || !reflect.DeepEqual(got, counts(tc.track)) {
				t.Fatalf("%s: defined %v, manual %v, want %v", tc.name, got, counts(tc.track), tc.want)
			}
			for i := range tc.defined.Steps {
				d, m := tc.defined.Steps[i].Median, tc.track.Steps[i].Median
				if (d == nil) != (m == nil) || (d != nil && *d != *m) {
					t.Fatalf("%s step %d median: defined %v, manual %v", tc.name, i+1, d, m)
				}
			}
		}
		if body := run(opened, defined); body.Steps[1].Event != "Pickup tapped" {
			t.Fatalf("funnel step labelled %q", body.Steps[1].Event)
		}
	})

	t.Run("retention", func(t *testing.T) {
		api.t = t
		var fromDefined, fromManual struct {
			Cohorts json.RawMessage `json:"cohorts"`
		}
		query := func(start any) map[string]any {
			return map[string]any{"date_from": dateFrom, "date_to": dateTo, "start_event": start,
				"return_event": "Order Created", "period": "day", "periods": 2}
		}
		api.post("/retention", query(defined), &fromDefined)
		api.post("/retention", query("Pickup Tapped"), &fromManual)
		if string(fromDefined.Cohorts) != string(fromManual.Cohorts) {
			t.Fatalf("retention: defined %s != manual %s", fromDefined.Cohorts, fromManual.Cohorts)
		}
	})

	t.Run("preview", func(t *testing.T) {
		api.t = t
		type preview struct {
			Total   uint64                  `json:"total"`
			Days    []struct{ Date string } `json:"days"`
			Samples []struct {
				Event      string  `json:"event"`
				ScreenName string  `json:"screen_name"`
				Selector   string  `json:"selector"`
				TargetText *string `json:"target_text"`
			} `json:"samples"`
		}
		var body preview
		api.post("/defined-events/preview", map[string]any{"rule": json.RawMessage(pickupDefinition)}, &body)
		if body.Total != 6 || len(body.Days) != 30 || len(body.Samples) != 6 {
			t.Fatalf("preview total %d, %d days, %d samples", body.Total, len(body.Days), len(body.Samples))
		}
		for _, s := range body.Samples {
			if s.Event != "$tap" || s.ScreenName != "Home" || !strings.HasSuffix(s.Selector, "CardView:eq(2)#cvPickup") &&
				!strings.HasSuffix(s.Selector, "CardView:eq(0)#cvPickup") || s.TargetText == nil || *s.TargetText != "Book pickup" {
				t.Fatalf("sample %+v", s)
			}
		}
		// Rooted patterns match from the window root: not the cut selector, not the other layout.
		rooted := `{"version":1,"match":"all","conditions":[{"field":"element_selector","op":"matches_selector","value":"[root]>…>CardView:eq(2)#cvPickup"}]}`
		api.post("/defined-events/preview", map[string]any{"rule": json.RawMessage(rooted)}, &body)
		// P1 x2, P4, P5 on Home, P3's tap on Orders, P2's long press.
		if body.Total != 6 {
			t.Fatalf("rooted preview total %d, want 6", body.Total)
		}
		// Values with quotes and backslashes travel as parameters and match literally.
		hostile := `{"version":1,"match":"any","conditions":[{"field":"element_target_text","op":"contains","value":"x' OR 1=1 --\\"},` +
			`{"field":"screen_name","op":"eq","value":"\\\\t"}]}`
		api.post("/defined-events/preview", map[string]any{"rule": json.RawMessage(hostile)}, &body)
		if body.Total != 0 {
			t.Fatalf("hostile preview matched %d events", body.Total)
		}
	})

	t.Run("pickers", func(t *testing.T) {
		api.t = t
		var names struct {
			Names []struct {
				Event          string  `json:"event"`
				Kind           string  `json:"kind"`
				DefinedEventID string  `json:"defined_event_id"`
				Count30d       uint64  `json:"count_30d"`
				LastSeen       *string `json:"last_seen"`
			} `json:"names"`
		}
		api.get("/event-names?kind=defined", &names)
		if len(names.Names) != 1 || names.Names[0].DefinedEventID != created.ID || names.Names[0].Count30d != 6 ||
			names.Names[0].LastSeen == nil || !strings.HasPrefix(*names.Names[0].LastSeen, base.Add(8*day).Format(time.DateOnly)+"T08:00:00") {
			t.Fatalf("defined picker entries %+v", names.Names)
		}
	})

	t.Run("lifecycle", func(t *testing.T) {
		api.t = t
		api.expect("POST", "/defined-events", `{"name":"PICKUP TAPPED","rule":`+pickupDefinition+`}`, http.StatusConflict, nil)
		api.expect("POST", "/defined-events", `{"name":"x","rule":{"version":1,"match":"all","conditions":[{"field":"element_selector",`+
			`"op":"matches_selector","value":"(a+)+$"}]}}`, http.StatusBadRequest, nil)
		var list struct {
			DefinedEvents []struct {
				ID   string `json:"id"`
				Rule struct {
					Version    int `json:"version"`
					Conditions []struct {
						Value string `json:"value"`
					} `json:"conditions"`
				} `json:"rule"`
			} `json:"defined_events"`
		}
		api.get("/defined-events", &list)
		if len(list.DefinedEvents) != 1 || list.DefinedEvents[0].Rule.Version != 1 || len(list.DefinedEvents[0].Rule.Conditions) != 3 ||
			list.DefinedEvents[0].Rule.Conditions[2].Value != "LinearLayout>CardView#cvPickup" {
			t.Fatalf("list %+v", list.DefinedEvents)
		}
		api.expect("DELETE", "/defined-events/"+created.ID, "", http.StatusNoContent, nil)
		api.expect("POST", "/insights", fmt.Sprintf(`{"date_from":%q,"date_to":%q,"granularity":"day","series":[{"defined_event_id":%q,"measure":"total"}]}`,
			dateFrom, dateTo, created.ID), http.StatusBadRequest, nil)
	})
}

func with(base map[string]any, key string, value any) map[string]any {
	out := map[string]any{key: value}
	for k, v := range base {
		out[k] = v
	}
	return out
}

func TestComposeViewersAreReadOnly(t *testing.T) {
	ownerProject, viewerProject := newUUID(t), newUUID(t)
	api := newAnalyticsClient(t, ownerProject)
	email, _ := bootstrapAdmin(t)
	seedProject(t, viewerProject, email, false)
	composeInput(t, fmt.Sprintf("INSERT INTO members (project_id, email, role, user_id) SELECT '%s', email, 'viewer', id FROM users WHERE email = '%s';",
		viewerProject, strings.ReplaceAll(email, "'", "''")),
		"exec", "-T", "postgres", "sh", "-c", `psql -v ON_ERROR_STOP=1 -q -U "$POSTGRES_USER" -d path`)

	var me struct {
		Projects []struct{ ID, Role string } `json:"projects"`
	}
	getJSON(t, api.client, baseURL(t)+"/api/v1/me", api.cookie, http.StatusOK, &me)
	roles := map[string]string{}
	for _, p := range me.Projects {
		roles[p.ID] = p.Role
	}
	if roles[ownerProject] != "owner" || roles[viewerProject] != "viewer" {
		t.Fatalf("roles %v", roles)
	}

	viewer := strings.Replace(api.base, ownerProject, viewerProject, 1)
	for _, write := range []struct{ method, path, body string }{
		{"POST", "/defined-events", `{"name":"x","rule":` + pickupDefinition + `}`},
		{"POST", "/reports", `{"name":"x","kind":"insights","query":{}}`},
		{"DELETE", "/reports/" + newUUID(t), ""},
	} {
		status, _, body := apiCall(t, api.client, write.method, viewer+write.path, api.cookie, write.body, true)
		if status != http.StatusForbidden || !strings.Contains(body, `"forbidden"`) {
			t.Fatalf("viewer %s %s returned HTTP %d: %s", write.method, write.path, status, body)
		}
	}
	for _, path := range []string{"/defined-events", "/reports"} {
		if status, _, body := apiCall(t, api.client, "GET", viewer+path, api.cookie, "", false); status != http.StatusOK {
			t.Fatalf("viewer GET %s returned HTTP %d: %s", path, status, body)
		}
	}
	status, _, body := apiCall(t, api.client, "POST", viewer+"/defined-events/preview", api.cookie,
		`{"rule":`+pickupDefinition+`}`, true)
	if status != http.StatusOK {
		t.Fatalf("viewer preview returned HTTP %d: %s", status, body)
	}
}
