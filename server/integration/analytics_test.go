//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The fixture: ten people using a shop app between 2026-11-01 and 2026-11-16,
// written straight into ClickHouse. Every expected number in
// TestComposeAnalyticsFixture is computed by hand from this list. Times are UTC.
//
//	P1  u1   11-02 10:00 App Opened{plan:pro}  10:05 Product Viewed  10:30 Order Created
//	P2  u2   11-02 09:00 App Opened{plan:free} 09:10 Product Viewed
//	P3  u3   11-03 12:00 App Opened{plan:free} 11-04 13:00 Product Viewed (25 h later: outside the 1-day window)
//	P4  u4   11-05 08:00 App Opened{plan:pro}  08:20 Order Created (before any view)  08:40 Product Viewed  09:00 Order Created
//	         (rows inserted newest first, received_at in reverse order)
//	P5  u5   11-06 14:00 App Opened{plan:free} stored twice with one event_id   14:02 Product Viewed
//	P6  u6   11-09 11:00 App Opened{plan:pro}  11:30 Product Viewed  11-10 12:00 Order Created (25 h after entry)
//	         11-10 12:10 App Opened{plan:pro}  12:20 Product Viewed  12:45 Order Created
//	P7  A7 (anonymous) 11-11 07:00 App Opened{plan:free}  07:03 Product Viewed
//	    U7 (u7, same device) 07:05 $identify{email_domain:example.com}  07:10 Order Created  11-12 09:00 Product Viewed
//	    person_overrides: A7 -> X (older row), then A7 -> U7 (latest row wins)
//	P8  anon 11-12 20:00 Product Viewed
//	P9  u9   11-15 23:30 App Opened{plan:pro}  11-16 00:10 Product Viewed   (os_name iOS; everyone else Android)
//	P10 anon 11-01 23:00 App Opened{plan:free} 11-02 00:30 Product Viewed
const (
	day          = 24 * time.Hour
	fixtureStart = "2026-11-02"
	fixtureEnd   = "2026-11-15"
)

var fixtureBase = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

func person(n int) string    { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
func anonymous(n int) string { return fmt.Sprintf("10000000-0000-4000-8000-%012d", n) }

// at returns the fixture time for day d of November at hh:mm.
func at(d, hh, mm int) time.Time {
	return fixtureBase.Add(time.Duration(d-1)*day + time.Duration(hh)*time.Hour + time.Duration(mm)*time.Minute)
}

type fixtureEvent struct {
	id        string
	person    int
	anon      int
	userID    string
	name      string
	typ       string
	ts        time.Time
	received  time.Time
	props     string
	osName    string
	insertOne bool // insert in its own INSERT, after the batch
}

func (e fixtureEvent) row(projectID string) map[string]any {
	row := map[string]any{
		"event_id": e.id, "project_id": projectID, "event": e.name, "type": e.typ,
		"timestamp": e.ts.Format("2006-01-02 15:04:05.000"), "client_timestamp": e.ts.Format("2006-01-02 15:04:05.000"),
		"received_at":  e.received.Format("2006-01-02 15:04:05.000"),
		"anonymous_id": anonymous(e.anon), "person_id": person(e.person), "session_id": anonymous(1000 + e.person),
		"properties": e.props, "screen_name": "Home", "os_name": e.osName, "sdk_name": "path-android", "app_version": "5.2.0",
	}
	if e.userID != "" {
		row["user_id"] = e.userID
	}
	return row
}

func fixtureEvents(t *testing.T) (events []fixtureEvent, duplicateID string) {
	ev := func(p int, user, name string, ts time.Time, props string) fixtureEvent {
		if props == "" {
			props = "{}"
		}
		return fixtureEvent{id: newUUID(t), person: p, anon: p, userID: user, name: name, typ: "track",
			ts: ts, received: ts.Add(time.Second), props: props, osName: "Android"}
	}
	const pro, free = `{"plan":"pro"}`, `{"plan":"free"}`
	events = []fixtureEvent{
		ev(1, "u1", "App Opened", at(2, 10, 0), pro),
		ev(1, "u1", "Product Viewed", at(2, 10, 5), ""),
		ev(1, "u1", "Order Created", at(2, 10, 30), ""),
		ev(2, "u2", "App Opened", at(2, 9, 0), free),
		ev(2, "u2", "Product Viewed", at(2, 9, 10), ""),
		ev(3, "u3", "App Opened", at(3, 12, 0), free),
		ev(3, "u3", "Product Viewed", at(4, 13, 0), ""),
	}
	// P4 arrives out of order: newest first, with received_at reversed too.
	p4 := []fixtureEvent{
		ev(4, "u4", "Order Created", at(5, 9, 0), ""),
		ev(4, "u4", "Product Viewed", at(5, 8, 40), ""),
		ev(4, "u4", "Order Created", at(5, 8, 20), ""),
		ev(4, "u4", "App Opened", at(5, 8, 0), pro),
	}
	for i := range p4 {
		p4[i].received = at(5, 10, i)
	}
	events = append(events, p4...)

	opened := ev(5, "u5", "App Opened", at(6, 14, 0), free)
	retry := opened
	retry.received = opened.received.Add(30 * time.Second)
	retry.insertOne = true
	events = append(events, opened, retry, ev(5, "u5", "Product Viewed", at(6, 14, 2), ""))

	events = append(events,
		ev(6, "u6", "App Opened", at(9, 11, 0), pro),
		ev(6, "u6", "Product Viewed", at(9, 11, 30), ""),
		ev(6, "u6", "Order Created", at(10, 12, 0), ""),
		ev(6, "u6", "App Opened", at(10, 12, 10), pro),
		ev(6, "u6", "Product Viewed", at(10, 12, 20), ""),
		ev(6, "u6", "Order Created", at(10, 12, 45), ""),
	)

	a7 := func(name string, ts time.Time, props string) fixtureEvent {
		e := ev(70, "", name, ts, props)
		e.anon = 7
		return e
	}
	u7 := func(name string, ts time.Time, props string) fixtureEvent {
		e := ev(7, "u7", name, ts, props)
		e.anon = 7
		return e
	}
	identify := u7("$identify", at(11, 7, 5), `{"email_domain":"example.com"}`)
	identify.typ = "identify"
	events = append(events,
		a7("App Opened", at(11, 7, 0), free),
		a7("Product Viewed", at(11, 7, 3), ""),
		identify,
		u7("Order Created", at(11, 7, 10), ""),
		u7("Product Viewed", at(12, 9, 0), ""),
		ev(8, "", "Product Viewed", at(12, 20, 0), ""),
	)

	p9 := []fixtureEvent{ev(9, "u9", "App Opened", at(15, 23, 30), pro), ev(9, "u9", "Product Viewed", at(16, 0, 10), "")}
	for i := range p9 {
		p9[i].osName = "iOS"
	}
	events = append(events, p9...)
	events = append(events, ev(10, "", "App Opened", at(1, 23, 0), free), ev(10, "", "Product Viewed", at(2, 0, 30), ""))
	return events, opened.id
}

func seedFixture(t *testing.T, projectID string) {
	t.Helper()
	events, duplicateID := fixtureEvents(t)
	var batch, separate []map[string]any
	for _, e := range events {
		if e.insertOne {
			separate = append(separate, e.row(projectID))
		} else {
			batch = append(batch, e.row(projectID))
		}
	}
	seedEvents(t, batch)
	for _, row := range separate {
		seedEvents(t, []map[string]any{row})
	}
	overrides := fmt.Sprintf(`{"project_id":"%[1]s","person_id":"%[2]s","canonical_person_id":"%[3]s","updated_at":"2026-11-11 07:05:00.000"}
{"project_id":"%[1]s","person_id":"%[2]s","canonical_person_id":"%[4]s","updated_at":"2026-11-11 07:05:01.000"}
`, projectID, person(70), person(99), person(7))
	clickHouseExec(t, "INSERT INTO path.person_overrides FORMAT JSONEachRow", overrides)
	t.Cleanup(func() {
		clickHouseExec(t, fmt.Sprintf("ALTER TABLE path.person_overrides DELETE WHERE project_id = '%s' SETTINGS mutations_sync = 1", projectID), "")
	})
	stored := clickHouseQuery(t, "SELECT count() FROM path.events WHERE project_id = {project:UUID} AND event_id = {event:UUID}",
		map[string]string{"project": projectID, "event": duplicateID})
	t.Logf("rows stored for the duplicated event before merges: %s", stored)
}

type analyticsClient struct {
	t      *testing.T
	client *http.Client
	base   string
	cookie string
}

func newAnalyticsClient(t *testing.T, projectID string) *analyticsClient {
	t.Helper()
	email, password := bootstrapAdmin(t)
	seedProject(t, projectID, email, true)
	client := &http.Client{Timeout: 20 * time.Second}
	origin := baseURL(t)
	status, headers, body := apiCall(t, client, "POST", origin+"/api/v1/auth/login", "", loginJSON(email, password), true)
	if status != http.StatusNoContent {
		t.Fatalf("login returned HTTP %d: %s", status, body)
	}
	return &analyticsClient{t: t, client: client, base: origin + "/api/v1/projects/" + projectID, cookie: sessionCookie(headers)}
}

func (c *analyticsClient) post(path string, body any, out any) {
	c.t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		c.t.Fatal(err)
	}
	c.expect("POST", path, string(raw), http.StatusOK, out)
}

func (c *analyticsClient) get(path string, out any) {
	c.t.Helper()
	c.expect("GET", path, "", http.StatusOK, out)
}

func (c *analyticsClient) expect(method, path, body string, want int, out any) {
	c.t.Helper()
	status, _, response := apiCall(c.t, c.client, method, c.base+path, c.cookie, body, method != "GET")
	if status != want {
		c.t.Fatalf("%s %s returned HTTP %d, want %d: %s", method, path, status, want, response)
	}
	if out != nil {
		if err := json.Unmarshal([]byte(response), out); err != nil {
			c.t.Fatalf("%s %s: %v: %s", method, path, err, response)
		}
	}
}

type insightsBody struct {
	Series []struct {
		SeriesIndex    int     `json:"series_index"`
		BreakdownValue *string `json:"breakdown_value"`
		IsOther        bool    `json:"is_other"`
		Total          float64 `json:"total"`
		Points         []struct {
			T string  `json:"t"`
			V float64 `json:"v"`
		} `json:"points"`
	} `json:"series"`
	Compare *[]struct {
		SeriesIndex    int     `json:"series_index"`
		BreakdownValue *string `json:"breakdown_value"`
		IsOther        bool    `json:"is_other"`
		Total          float64 `json:"total"`
	} `json:"compare"`
}

func values(series []struct {
	T string  `json:"t"`
	V float64 `json:"v"`
}) []float64 {
	out := make([]float64, len(series))
	for i, p := range series {
		out[i] = p.V
	}
	return out
}

func TestComposeAnalyticsFixture(t *testing.T) {
	projectID := newUUID(t)
	api := newAnalyticsClient(t, projectID)
	seedFixture(t, projectID)

	t.Run("insights", func(t *testing.T) {
		api.t = t
		var daily insightsBody
		api.post("/insights", map[string]any{"date_from": fixtureStart, "date_to": fixtureEnd, "granularity": "day", "compare": true,
			"series": []map[string]any{
				{"event": "App Opened", "measure": "total"},
				{"event": "App Opened", "measure": "uniques"},
				{"event": "App Opened", "measure": "per_user"},
				{"event": "Product Viewed", "measure": "uniques"},
			}}, &daily)
		if len(daily.Series) != 4 || daily.Compare == nil || len(*daily.Compare) != 4 {
			t.Fatalf("insights returned %+v", daily)
		}
		// App Opened in 11-02..11-15: P1, P2 (11-02), P3 (11-03), P4 (11-05), P5 (11-06, stored
		// twice, counted once), P6 (11-09 and 11-10), P7 via A7 (11-11), P9 (11-15). P10's 11-01 is
		// outside. Total 9 over 8 persons, so per user 9/8 = 1.125.
		wantDaily := []float64{2, 1, 0, 1, 1, 0, 0, 1, 1, 1, 0, 0, 0, 1}
		if got := values(daily.Series[0].Points); !reflect.DeepEqual(got, wantDaily) || daily.Series[0].Total != 9 {
			t.Fatalf("App Opened totals = %v (total %v), want %v (total 9)", got, daily.Series[0].Total, wantDaily)
		}
		if daily.Series[0].Points[0].T != "2026-11-02T00:00:00Z" || daily.Series[0].Points[13].T != "2026-11-15T00:00:00Z" {
			t.Fatalf("day buckets run %s..%s", daily.Series[0].Points[0].T, daily.Series[0].Points[13].T)
		}
		if daily.Series[1].Total != 8 || daily.Series[2].Total != 1.125 {
			t.Fatalf("uniques %v, per_user %v; want 8 and 1.125", daily.Series[1].Total, daily.Series[2].Total)
		}
		// Product Viewed in range: P1, P2, P10 (11-02), P3 (11-04), P4, P5, P6 twice, A7 (11-11),
		// U7 (11-12), P8 (11-12). A7 and U7 are one person, so 9 uniques, not 10.
		if daily.Series[3].Total != 9 {
			t.Fatalf("Product Viewed uniques = %v, want 9", daily.Series[3].Total)
		}
		// The previous 14 days (10-19..11-01) hold only P10's App Opened on 11-01.
		if (*daily.Compare)[0].Total != 1 {
			t.Fatalf("compare total = %v, want 1", (*daily.Compare)[0].Total)
		}

		var weekly insightsBody
		api.post("/insights", map[string]any{"date_from": fixtureStart, "date_to": fixtureEnd, "granularity": "week",
			"series": []map[string]any{{"event": "Product Viewed", "measure": "uniques"}}}, &weekly)
		// Week of 11-02: P1, P2, P3, P4, P5, P10. Week of 11-09: P6, P7 (A7 + U7), P8.
		if got := values(weekly.Series[0].Points); !reflect.DeepEqual(got, []float64{6, 3}) || weekly.Series[0].Total != 9 {
			t.Fatalf("weekly Product Viewed uniques = %v (total %v), want [6 3] (9)", got, weekly.Series[0].Total)
		}

		var byPlan insightsBody
		api.post("/insights", map[string]any{"date_from": fixtureStart, "date_to": fixtureEnd, "granularity": "day",
			"breakdown": map[string]any{"kind": "property", "key": "plan"},
			"series":    []map[string]any{{"event": "App Opened", "measure": "total"}}}, &byPlan)
		// pro: P1, P4, P6 x2, P9 = 5. free: P2, P3, P5, P7 = 4.
		if len(byPlan.Series) != 2 || *byPlan.Series[0].BreakdownValue != "pro" || byPlan.Series[0].Total != 5 ||
			*byPlan.Series[1].BreakdownValue != "free" || byPlan.Series[1].Total != 4 {
			t.Fatalf("App Opened by plan = %+v", byPlan.Series)
		}

		var viewsByPlan insightsBody
		api.post("/insights", map[string]any{"date_from": fixtureStart, "date_to": fixtureEnd, "granularity": "week", "compare": true,
			"breakdown": map[string]any{"kind": "property", "key": "plan"},
			"series":    []map[string]any{{"event": "Product Viewed", "measure": "total"}}}, &viewsByPlan)
		// No Product Viewed event has a plan: one series of the 11 views in range (P1, P2,
		// P10, P3, P4, P5, P6 twice, A7, U7, P8) without the key, and an
		// empty comparison (10-19..11-01 has no views), not null.
		if len(viewsByPlan.Series) != 1 || viewsByPlan.Series[0].BreakdownValue != nil || viewsByPlan.Series[0].IsOther ||
			viewsByPlan.Series[0].Total != 11 || viewsByPlan.Compare == nil || len(*viewsByPlan.Compare) != 0 {
			t.Fatalf("Product Viewed by plan = %+v, compare %v", viewsByPlan.Series, viewsByPlan.Compare)
		}

		var android insightsBody
		api.post("/insights", map[string]any{"date_from": fixtureStart, "date_to": fixtureEnd, "granularity": "hour",
			"filters": []map[string]any{{"kind": "context", "key": "os_name", "op": "eq", "value": "Android"}},
			"series":  []map[string]any{{"event": "App Opened", "measure": "total"}}}, &android)
		// P9 is the only iOS user: 9 - 1 = 8, over 14 x 24 hourly points.
		if android.Series[0].Total != 8 || len(android.Series[0].Points) != 14*24 {
			t.Fatalf("Android App Opened = %v over %d points", android.Series[0].Total, len(android.Series[0].Points))
		}
	})

	t.Run("funnel", func(t *testing.T) {
		api.t = t
		var funnel struct {
			Steps []struct {
				Count                  uint64   `json:"count"`
				ConversionFromFirst    float64  `json:"conversion_from_first"`
				ConversionFromPrevious float64  `json:"conversion_from_previous"`
				Median                 *float64 `json:"median_seconds_from_previous"`
			} `json:"steps"`
			Breakdowns []struct {
				Value   *string `json:"value"`
				IsOther bool    `json:"is_other"`
				Steps   []struct {
					Count uint64 `json:"count"`
				} `json:"steps"`
			} `json:"breakdowns"`
		}
		api.post("/funnels", map[string]any{"date_from": fixtureStart, "date_to": fixtureEnd, "window_seconds": 86400,
			"steps":     []map[string]any{{"event": "App Opened"}, {"event": "Product Viewed"}, {"event": "Order Created"}},
			"breakdown": map[string]any{"kind": "property", "key": "plan"}}, &funnel)
		// Entered (App Opened in range): P1-P7 and P9 = 8; P10 entered on 11-01, before the range.
		// Viewed within a day of entry: P1, P2, P4, P5, P6, P7 (A7 viewed, merged into U7), P9 (11-16
		// counts: only entry must be in range) = 7. P3 viewed 25 h later.
		// Ordered within a day: P1; P4 (the 08:20 order precedes the view and does not count, 09:00
		// does); P6 on its second entry (11-10 12:10); P7 (U7's order after A7's view) = 4.
		wantCounts := []uint64{8, 7, 4}
		for i, want := range wantCounts {
			if funnel.Steps[i].Count != want {
				t.Fatalf("step %d count = %d, want %d (%+v)", i+1, funnel.Steps[i].Count, want, funnel.Steps)
			}
		}
		if funnel.Steps[0].ConversionFromFirst != 1 || funnel.Steps[1].ConversionFromFirst != 0.875 ||
			funnel.Steps[2].ConversionFromFirst != 0.5 || math.Abs(funnel.Steps[2].ConversionFromPrevious-4.0/7) > 1e-12 {
			t.Fatalf("conversions %+v", funnel.Steps)
		}
		// View - open, seconds: P1 300, P2 600, P4 2400, P5 120, P6 600 (second entry), P7 180, P9 2400.
		// Sorted 120 180 300 [600] 600 2400 2400: median 600.
		// Order - view: P1 1500, P4 1200, P6 1500 (12:45 - 12:20), P7 420.
		// Sorted 420 [1200 1500] 1500: median (1200 + 1500) / 2 = 1350.
		if funnel.Steps[0].Median != nil || funnel.Steps[1].Median == nil || *funnel.Steps[1].Median != 600 ||
			funnel.Steps[2].Median == nil || *funnel.Steps[2].Median != 1350 {
			t.Fatalf("medians %v %v %v, want null 600 1350", funnel.Steps[0].Median, funnel.Steps[1].Median, funnel.Steps[2].Median)
		}
		// By the plan on each person's first entry. free: P2, P3, P5, P7 -> 4, 3 (P2, P5, P7), 1 (P7).
		// pro: P1, P4, P6, P9 -> 4, 4, 3 (P1, P4, P6). Equal entries sort by value.
		want := []struct {
			value  string
			counts []uint64
		}{{"free", []uint64{4, 3, 1}}, {"pro", []uint64{4, 4, 3}}}
		if len(funnel.Breakdowns) != len(want) {
			t.Fatalf("breakdowns %+v", funnel.Breakdowns)
		}
		for i, w := range want {
			got := funnel.Breakdowns[i]
			counts := []uint64{got.Steps[0].Count, got.Steps[1].Count, got.Steps[2].Count}
			if got.Value == nil || *got.Value != w.value || got.IsOther || !reflect.DeepEqual(counts, w.counts) {
				t.Fatalf("breakdown %d = %v %v, want %s %v", i, got.Value, counts, w.value, w.counts)
			}
		}

		// [App Opened, App Opened, Product Viewed]: each step needs its own event. With a
		// two-day window only P6 has a second App Opened (11-10 12:10, 25 h 10 min after
		// 11-09 11:00), then a view at 12:20. P5's App Opened is stored twice with one
		// event_id and still counts once. Everyone else opened the app once and stops at
		// step 1. Medians: 90600 s between the two opens, 600 s to the view.
		var repeated struct {
			Steps []struct {
				Count  uint64   `json:"count"`
				Median *float64 `json:"median_seconds_from_previous"`
			} `json:"steps"`
		}
		api.post("/funnels", map[string]any{"date_from": fixtureStart, "date_to": fixtureEnd, "window_seconds": 2 * 86400,
			"steps": []map[string]any{{"event": "App Opened"}, {"event": "App Opened"}, {"event": "Product Viewed"}}}, &repeated)
		if counts := []uint64{repeated.Steps[0].Count, repeated.Steps[1].Count, repeated.Steps[2].Count}; !reflect.DeepEqual(counts, []uint64{8, 1, 1}) ||
			repeated.Steps[1].Median == nil || *repeated.Steps[1].Median != 90600 || repeated.Steps[2].Median == nil || *repeated.Steps[2].Median != 600 {
			t.Fatalf("repeated-step funnel = %+v, want counts [8 1 1], medians 90600 and 600", repeated.Steps)
		}
	})

	t.Run("retention", func(t *testing.T) {
		api.t = t
		type cohort struct {
			Start  string   `json:"start"`
			Size   uint64   `json:"size"`
			Values []uint64 `json:"values"`
		}
		var daily struct {
			Cohorts []cohort `json:"cohorts"`
		}
		api.post("/retention", map[string]any{"date_from": fixtureStart, "date_to": "2026-11-11", "start_event": "App Opened",
			"return_event": "Product Viewed", "period": "day", "periods": 3}, &daily)
		// First App Opened per person in 11-02..11-11, with Product Viewed on day k after it:
		// 11-02 P1, P2 viewed the same day. 11-03 P3 viewed on 11-04 (k=1). 11-05 P4 and 11-06 P5 the
		// same day. 11-09 P6 on 11-09 and 11-10. 11-11 P7: A7 viewed on 11-11, U7 on 11-12 (k=1 only
		// through the merge). P6's 11-10 open is not a first occurrence.
		want := []cohort{
			{"2026-11-02", 2, []uint64{2, 0, 0}}, {"2026-11-03", 1, []uint64{0, 1, 0}}, {"2026-11-04", 0, []uint64{0, 0, 0}},
			{"2026-11-05", 1, []uint64{1, 0, 0}}, {"2026-11-06", 1, []uint64{1, 0, 0}}, {"2026-11-07", 0, []uint64{0, 0, 0}},
			{"2026-11-08", 0, []uint64{0, 0, 0}}, {"2026-11-09", 1, []uint64{1, 1, 0}}, {"2026-11-10", 0, []uint64{0, 0, 0}},
			{"2026-11-11", 1, []uint64{1, 1, 0}},
		}
		if !reflect.DeepEqual(daily.Cohorts, want) {
			t.Fatalf("daily retention\n got %+v\nwant %+v", daily.Cohorts, want)
		}

		var weekly struct {
			Cohorts []cohort `json:"cohorts"`
		}
		api.post("/retention", map[string]any{"date_from": fixtureStart, "date_to": fixtureEnd, "start_event": "App Opened",
			"return_event": "Product Viewed", "period": "week", "periods": 2}, &weekly)
		// Week of 11-02: P1-P5, all viewed that week. Week of 11-09: P6, P7, P9; all three viewed
		// that week except P9, whose view on 11-16 falls in the next week.
		wantWeekly := []cohort{{"2026-11-02", 5, []uint64{5, 0}}, {"2026-11-09", 3, []uint64{2, 1}}}
		if !reflect.DeepEqual(weekly.Cohorts, wantWeekly) {
			t.Fatalf("weekly retention\n got %+v\nwant %+v", weekly.Cohorts, wantWeekly)
		}
	})

	t.Run("persons", func(t *testing.T) {
		api.t = t
		type summary struct {
			PersonID   string  `json:"person_id"`
			UserID     *string `json:"user_id"`
			EventCount uint64  `json:"event_count"`
		}
		var order []summary
		cursor := ""
		for page := 0; page < 4; page++ {
			var body struct {
				Persons    []summary `json:"persons"`
				NextCursor *string   `json:"next_cursor"`
			}
			api.get("/persons?limit=4"+cursor, &body)
			order = append(order, body.Persons...)
			if body.NextCursor == nil {
				break
			}
			cursor = "&cursor=" + url.QueryEscape(*body.NextCursor)
		}
		// Newest last_seen first: P9 11-16 00:10, P8 11-12 20:00, P7 11-12 09:00, P6 11-10 12:45,
		// P5 11-06 14:02, P4 11-05 09:00, P3 11-04 13:00, P1 11-02 10:30, P2 11-02 09:10, P10 11-02 00:30.
		wantOrder := []int{9, 8, 7, 6, 5, 4, 3, 1, 2, 10}
		if len(order) != len(wantOrder) {
			t.Fatalf("persons = %+v", order)
		}
		for i, n := range wantOrder {
			if order[i].PersonID != person(n) {
				t.Fatalf("person %d = %s, want P%d", i, order[i].PersonID, n)
			}
		}
		// P7 holds A7's two events and U7's three; P5's duplicate counts once.
		if order[2].EventCount != 5 || order[2].UserID == nil || *order[2].UserID != "u7" || order[4].EventCount != 2 {
			t.Fatalf("P7 = %+v, P5 = %+v", order[2], order[4])
		}

		var search struct {
			Persons []summary `json:"persons"`
		}
		api.get("/persons?search="+anonymous(7), &search)
		if len(search.Persons) != 1 || search.Persons[0].PersonID != person(7) {
			t.Fatalf("search by A7's anonymous ID = %+v", search.Persons)
		}

		var detail struct {
			PersonID     string            `json:"person_id"`
			UserID       string            `json:"user_id"`
			AnonymousIDs []string          `json:"anonymous_ids"`
			EventCount   uint64            `json:"event_count"`
			FirstSeen    string            `json:"first_seen"`
			Properties   map[string]string `json:"properties"`
			LastContext  struct {
				OS struct {
					Name string `json:"name"`
				} `json:"os"`
			} `json:"last_context"`
		}
		// Asking for the merged anonymous person returns the canonical one.
		api.get("/persons/"+person(70), &detail)
		if detail.PersonID != person(7) || detail.UserID != "u7" || detail.EventCount != 5 || detail.FirstSeen != "2026-11-11T07:00:00.000Z" ||
			!reflect.DeepEqual(detail.AnonymousIDs, []string{anonymous(7)}) || detail.Properties["email_domain"] != "example.com" ||
			detail.LastContext.OS.Name != "Android" {
			t.Fatalf("person detail = %+v", detail)
		}

		var names []string
		before := ""
		for page := 0; page < 4; page++ {
			var body struct {
				Events []struct {
					Event    string `json:"event"`
					PersonID string `json:"person_id"`
				} `json:"events"`
				NextCursor *string `json:"next_cursor"`
			}
			api.get("/persons/"+person(7)+"/events?limit=2"+before, &body)
			for _, e := range body.Events {
				if e.PersonID != person(7) {
					t.Fatalf("event person %s, want the canonical person", e.PersonID)
				}
				names = append(names, e.Event)
			}
			if body.NextCursor == nil {
				break
			}
			before = "&before=" + url.QueryEscape(*body.NextCursor)
		}
		wantNames := []string{"Product Viewed", "Order Created", "$identify", "Product Viewed", "App Opened"}
		if !reflect.DeepEqual(names, wantNames) {
			t.Fatalf("P7 events newest first = %v, want %v", names, wantNames)
		}
		api.expect("GET", "/persons/"+person(555), "", http.StatusNotFound, nil)
	})

	t.Run("pickers", func(t *testing.T) {
		api.t = t
		// Picker counts cover the last 30 days, which do not include the 2026-11 fixture when
		// this runs later, so only the shape is checked here.
		var keys struct {
			Keys []struct{ Key, Kind string } `json:"keys"`
		}
		api.get("/property-keys?event="+url.QueryEscape("App Opened"), &keys)
		if len(keys.Keys) < 9 || keys.Keys[len(keys.Keys)-1].Key != "sdk_version" {
			t.Fatalf("property keys = %+v", keys.Keys)
		}
		var names struct {
			Names []json.RawMessage `json:"names"`
		}
		api.get("/event-names?search=opened&limit=5", &names)
		if names.Names == nil {
			t.Fatal("event-names returned no names array")
		}
	})

	t.Run("validation", func(t *testing.T) {
		api.t = t
		for _, body := range []string{
			`{"date_from":"2026-11-02","date_to":"2026-12-15","granularity":"hour","series":[{"event":"App Opened","measure":"total"}]}`,
			`{"date_from":"2025-01-01","date_to":"2026-11-15","granularity":"day","series":[{"event":"App Opened","measure":"total"}]}`,
			`{"date_from":"2026-11-02","date_to":"2026-11-15","granularity":"day","series":[{"event":"App Opened","measure":"total","filters":[{"kind":"context","key":"properties","op":"eq","value":"x"}]}]}`,
		} {
			var failure struct{ Code, Message string }
			api.expect("POST", "/insights", body, http.StatusBadRequest, &failure)
			if failure.Code != "invalid_request" || failure.Message == "" {
				t.Fatalf("error body %+v", failure)
			}
		}
	})
}

func TestComposeSavedReports(t *testing.T) {
	projectID, otherID := newUUID(t), newUUID(t)
	api := newAnalyticsClient(t, projectID)
	email, _ := bootstrapAdmin(t)
	seedProject(t, otherID, email, false)

	type report struct {
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Kind  string          `json:"kind"`
		Query json.RawMessage `json:"query"`
	}
	var created report
	api.expect("POST", "/reports", `{"name":" Weekly orders ","kind":"insights","query":{"granularity":"week"}}`, http.StatusCreated, &created)
	if created.Name != "Weekly orders" || created.Kind != "insights" || !strings.Contains(string(created.Query), `"week"`) {
		t.Fatalf("created %+v", created)
	}
	var updated report
	api.expect("PUT", "/reports/"+created.ID, `{"name":"Checkout funnel","kind":"funnels","query":{"steps":[]}}`, http.StatusOK, &updated)
	if updated.ID != created.ID || updated.Kind != "funnels" {
		t.Fatalf("updated %+v", updated)
	}
	var list struct {
		Reports []report `json:"reports"`
	}
	api.get("/reports", &list)
	if len(list.Reports) != 1 || list.Reports[0].Name != "Checkout funnel" {
		t.Fatalf("reports %+v", list.Reports)
	}
	api.expect("POST", "/reports", `{"name":"x","kind":"heatmaps","query":{}}`, http.StatusBadRequest, nil)

	status, _, _ := apiCall(t, api.client, "DELETE", strings.Replace(api.base, projectID, otherID, 1)+"/reports/"+created.ID, api.cookie, "", true)
	if status != http.StatusNotFound {
		t.Fatalf("delete through a project without membership returned HTTP %d", status)
	}
	// NUL characters are rejected before they reach Postgres.
	api.expect("POST", "/reports", `{"name":"x","kind":"insights","query":{"a":"\u0000"}}`, http.StatusBadRequest, nil)
	api.expect("DELETE", "/reports/"+created.ID, "", http.StatusNoContent, nil)
	api.expect("DELETE", "/reports/"+created.ID, "", http.StatusNotFound, nil)
}

// TestComposeAnalyticsEscaping round-trips values that ClickHouse's parameter
// format treats specially (backslashes, \N, tabs, quotes) and breakdown values
// that look like the old $other/$none placeholders.
func TestComposeAnalyticsEscaping(t *testing.T) {
	projectID := newUUID(t)
	api := newAnalyticsClient(t, projectID)
	const name, quoted = `Order\Created`, `it\'s`
	n := 0
	ev := func(eventName string, day int, props string, userID string) map[string]any {
		n++
		e := fixtureEvent{id: newUUID(t), person: 200 + n, anon: 200 + n, userID: userID, name: eventName, typ: "track",
			ts: at(day, 12, n), received: at(day, 12, n).Add(time.Second), props: props, osName: "Android"}
		return e.row(projectID)
	}
	note := func(value string) string {
		raw, _ := json.Marshal(map[string]string{"note": value})
		return string(raw)
	}
	// Current period 11-10..11-11, previous 11-08..11-09.
	seedEvents(t, []map[string]any{
		ev(name, 10, note(`\`), `u\1`), ev(name, 10, note(`\`), ""), ev(name, 11, note(`\`), ""),
		ev(name, 10, note(`\N`), ""), ev(name, 11, note(`\N`), ""),
		ev(name, 10, note("a\tb"), ""), ev(name, 11, note("$other"), ""), ev(name, 11, "{}", ""),
		ev(quoted, 10, "{}", ""),
		ev(name, 8, note(`\N`), ""), ev(name, 8, note(`\N`), ""), ev(name, 9, note(`\N`), ""), ev(name, 9, note(`\N`), ""),
		ev(name, 9, note("zzz"), ""),
	})

	type seriesBody = struct {
		SeriesIndex    int     `json:"series_index"`
		BreakdownValue *string `json:"breakdown_value"`
		IsOther        bool    `json:"is_other"`
		Total          float64 `json:"total"`
	}
	var body struct {
		Series  []seriesBody  `json:"series"`
		Compare *[]seriesBody `json:"compare"`
	}
	api.post("/insights", map[string]any{"date_from": "2026-11-10", "date_to": "2026-11-11", "granularity": "day", "compare": true,
		"breakdown": map[string]any{"kind": "property", "key": "note"},
		"series":    []map[string]any{{"event": name, "measure": "total"}, {"event": quoted, "measure": "total"}}}, &body)
	label := func(s seriesBody) string {
		switch {
		case s.IsOther:
			return fmt.Sprintf("%d:other=%v", s.SeriesIndex, s.Total)
		case s.BreakdownValue == nil:
			return fmt.Sprintf("%d:null=%v", s.SeriesIndex, s.Total)
		}
		return fmt.Sprintf("%d:%q=%v", s.SeriesIndex, *s.BreakdownValue, s.Total)
	}
	var got []string
	for _, s := range body.Series {
		got = append(got, label(s))
	}
	// Largest first; equal counts put set values before the missing one, by value.
	want := []string{`0:"\\"=3`, `0:"\\N"=2`, `0:"$other"=1`, `0:"a\tb"=1`, "0:null=1", "1:null=1"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("series\n got %v\nwant %v", got, want)
	}
	// The previous period is split by the current top values: "\N" keeps its own series,
	// "zzz" (not a current top value) lands in other values, and "\" has no events there.
	got = nil
	for _, s := range *body.Compare {
		got = append(got, label(s))
	}
	if want := []string{`0:"\\N"=4`, "0:other=1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("compare\n got %v\nwant %v", got, want)
	}

	var filtered insightsBody
	api.post("/insights", map[string]any{"date_from": "2026-11-10", "date_to": "2026-11-11", "granularity": "day",
		"filters": []map[string]any{{"kind": "property", "key": "note", "op": "contains", "value": `\`}},
		"series": []map[string]any{
			{"event": name, "measure": "total", "filters": []map[string]any{{"kind": "property", "key": "note", "op": "eq", "value": `\N`}}},
			{"event": name, "measure": "total"},
		}}, &filtered)
	// contains "\": the three "\" and two "\N" events; "a<tab>b" has no backslash.
	if filtered.Series[0].Total != 2 || filtered.Series[1].Total != 5 {
		t.Fatalf("filtered totals %v and %v, want 2 and 5", filtered.Series[0].Total, filtered.Series[1].Total)
	}

	var persons struct {
		Persons []struct {
			UserID *string `json:"user_id"`
		} `json:"persons"`
	}
	api.get("/persons?search="+url.QueryEscape(`u\`), &persons)
	if len(persons.Persons) != 1 || persons.Persons[0].UserID == nil || *persons.Persons[0].UserID != `u\1` {
		t.Fatalf("persons matching u\\ = %+v", persons.Persons)
	}
	var names struct {
		Names []json.RawMessage `json:"names"`
	}
	// A lone backslash used to fail with CANNOT_PARSE_ESCAPE_SEQUENCE.
	api.get("/event-names?search="+url.QueryEscape(`\`), &names)
	api.get("/property-keys?event="+url.QueryEscape(name), nil)
}
