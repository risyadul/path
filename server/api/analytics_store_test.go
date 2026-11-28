package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/clickhouse"
)

type sqlResult struct {
	fragment string
	rows     []string
}

// lockedReader serves the rows of the first result whose fragment the SQL
// contains, for stores that query concurrently.
type lockedReader struct {
	mu      sync.Mutex
	results []sqlResult
	queries []string
}

func (r *lockedReader) ReadRows(ctx context.Context, q clickhouse.ReadQuery, row func(json.RawMessage) error) error {
	r.mu.Lock()
	r.queries = append(r.queries, q.SQL)
	var rows []string
	for _, result := range r.results {
		if strings.Contains(q.SQL, result.fragment) {
			rows = result.rows
			break
		}
	}
	r.mu.Unlock()
	if q.Settings["max_execution_time"] != "10" || q.Settings["readonly"] != "2" ||
		q.Settings["do_not_merge_across_partitions_select_final"] != "1" {
		return errors.New("analytics read without the query safety settings")
	}
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("analytics read without a deadline")
	}
	for _, line := range rows {
		if err := row(json.RawMessage(line)); err != nil {
			return err
		}
	}
	return nil
}

func TestInsightsStoreDensifiesAndOrders(t *testing.T) {
	reader := &lockedReader{results: []sqlResult{
		{"GROUP BY bd, bucket", []string{
			`{"bd":"free","bucket":"2026-11-03T00:00:00Z","value":2}`,
			`{"bd":"$other","bucket":"2026-11-02T00:00:00Z","value":1}`,
			`{"bd":"","bucket":"2026-11-02T00:00:00Z","value":4}`,
			`{"bd":"pro","bucket":"2026-11-02T00:00:00Z","value":5}`,
		}},
		{"GROUP BY bd\nFORMAT", []string{
			`{"bd":"free","value":2,"events":2}`, `{"bd":"$other","value":1,"events":9}`,
			`{"bd":"pro","value":5,"events":5}`, `{"bd":"","value":4,"events":4}`,
		}},
	}}
	q, err := insightsRequest{DateFrom: "2026-11-02", DateTo: "2026-11-04", Granularity: granularityDay, Compare: true,
		Series:    []insightsSeries{{Event: "Order Created", Measure: measureTotal}},
		Breakdown: &breakdown{Kind: filterKindProperty, Key: "plan"}}.validate()
	if err != nil {
		t.Fatal(err)
	}
	result, err := clickHouseAnalytics{client: reader}.Insights(t.Context(), testProjectID, q)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, s := range result.Series {
		order = append(order, *s.BreakdownValue)
	}
	if strings.Join(order, ",") != "pro,$none,free,$other" {
		t.Fatalf("breakdown order %v: want largest first, $other last, empty as $none", order)
	}
	pro := result.Series[0]
	if pro.Label != "Order Created · pro" || pro.Total != 5 || len(pro.Points) != 3 ||
		pro.Points[0] != (insightsPoint{"2026-11-02T00:00:00Z", 5}) || pro.Points[2] != (insightsPoint{"2026-11-04T00:00:00Z", 0}) {
		t.Fatalf("pro series %+v", pro)
	}
	if result.Compare == nil || len(*result.Compare) != 4 || (*result.Compare)[0].Points[0].T != "2026-10-30T00:00:00Z" {
		t.Fatalf("compare %+v", result.Compare)
	}
	if len(reader.queries) != 4 {
		t.Fatalf("ran %d queries, want points and totals for each period", len(reader.queries))
	}
}

func TestInsightsStoreWithoutData(t *testing.T) {
	q, _ := insightsRequest{DateFrom: "2026-11-02", DateTo: "2026-11-15", Granularity: granularityWeek,
		Series: []insightsSeries{{Event: "Order Created", Measure: measureUniques}}}.validate()
	result, err := clickHouseAnalytics{client: &lockedReader{}}.Insights(t.Context(), testProjectID, q)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(result)
	want := `{"series":[{"label":"Order Created","event":"Order Created","measure":"uniques","breakdown_value":null,"total":0,` +
		`"points":[{"t":"2026-11-02T00:00:00Z","v":0},{"t":"2026-11-09T00:00:00Z","v":0}]}],"compare":null}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestFunnelStore(t *testing.T) {
	reader := &lockedReader{results: []sqlResult{
		// The breakdown query also contains the overall query's tail, so it is matched first.
		{"bd_first IN (SELECT", []string{`{"bd":"pro","counts":[5,4,3],"medians":[null,60,1350]}`, `{"bd":"","counts":[3,2,0],"medians":[null,120,null]}`}},
		{"GROUP BY bd\nORDER BY counts[1] DESC", []string{`{"bd":"","counts":[8,6,3],"medians":[null,90.5,1350]}`}},
	}}
	q, err := funnelRequest{DateFrom: "2026-11-02", DateTo: "2026-11-15", WindowSeconds: 86400,
		Steps:     []funnelStep{{Event: "App Opened"}, {Event: "Product Viewed"}, {Event: "Order Created"}},
		Breakdown: &breakdown{Kind: filterKindProperty, Key: "plan"}}.validate()
	if err != nil {
		t.Fatal(err)
	}
	result, err := clickHouseAnalytics{client: reader}.Funnel(t.Context(), testProjectID, q)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(result.Steps)
	want := `[{"event":"App Opened","count":8,"conversion_from_first":1,"conversion_from_previous":1,"median_seconds_from_previous":null},` +
		`{"event":"Product Viewed","count":6,"conversion_from_first":0.75,"conversion_from_previous":0.75,"median_seconds_from_previous":90.5},` +
		`{"event":"Order Created","count":3,"conversion_from_first":0.375,"conversion_from_previous":0.5,"median_seconds_from_previous":1350}]`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	if result.Breakdowns == nil || len(*result.Breakdowns) != 2 || (*result.Breakdowns)[1].Value != noneBreakdownValue ||
		(*result.Breakdowns)[1].Steps[2].ConversionFromPrevious != 0 {
		t.Fatalf("breakdowns %+v", result.Breakdowns)
	}

	empty, err := clickHouseAnalytics{client: &lockedReader{}}.Funnel(t.Context(), testProjectID, funnelQuery{funnelRequest: funnelRequest{
		Steps: q.Steps, WindowSeconds: 60}, rng: q.rng})
	if err != nil || len(empty.Steps) != 3 || empty.Steps[0].Count != 0 || empty.Steps[1].ConversionFromFirst != 0 || empty.Breakdowns != nil {
		t.Fatalf("empty funnel %+v, %v", empty, err)
	}
}

func TestRetentionStoreListsEveryCohort(t *testing.T) {
	reader := &lockedReader{results: []sqlResult{
		{"sumForEach", []string{`{"cohort_start":"2026-11-09","size":3,"vals":[2,1]}`}},
	}}
	q, err := retentionRequest{DateFrom: "2026-11-04", DateTo: "2026-11-17", StartEvent: "a", ReturnEvent: "b",
		Period: periodWeek, Periods: 2}.validate()
	if err != nil {
		t.Fatal(err)
	}
	result, err := clickHouseAnalytics{client: reader}.Retention(t.Context(), testProjectID, q)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(result)
	want := `{"cohorts":[{"start":"2026-11-02","size":0,"values":[0,0]},{"start":"2026-11-09","size":3,"values":[2,1]},` +
		`{"start":"2026-11-16","size":0,"values":[0,0]}]}`
	if string(got) != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}

	bad := &lockedReader{results: []sqlResult{{"sumForEach", []string{`{"cohort_start":"2026-11-09","size":3,"vals":[2]}`}}}}
	if _, err := (clickHouseAnalytics{client: bad}).Retention(t.Context(), testProjectID, q); err == nil {
		t.Fatal("a row with the wrong number of periods was accepted")
	}
}

func TestPickerStores(t *testing.T) {
	reader := &lockedReader{results: []sqlResult{
		{"GROUP BY event", []string{`{"event":"Order Created","event_type":"track","count_30d":12,"last_seen_ms":1795000000000}`}},
		{"JSONExtractKeys", []string{`{"key":"plan"}`}},
	}}
	names, err := clickHouseAnalytics{client: reader}.EventNames(t.Context(), testProjectID, "", 50)
	if err != nil || len(names) != 1 || names[0] != (eventName{"Order Created", "track", 12, "2026-11-18T11:06:40.000Z"}) {
		t.Fatalf("names %+v, %v", names, err)
	}
	keys, err := clickHouseAnalytics{client: reader}.PropertyKeys(t.Context(), testProjectID, "")
	if err != nil || len(keys) != 1+len(contextKeys) || keys[0] != (propertyKey{"plan", "property"}) ||
		keys[1] != (propertyKey{"app_version", "context"}) {
		t.Fatalf("keys %+v, %v", keys, err)
	}
	if strings.Contains(reader.queries[1], "event = {") {
		t.Fatal("property keys filtered by event without one")
	}
}

func TestAnalyticsQueryDeadline(t *testing.T) {
	reader := &scriptedReader{results: [][]string{{}}}
	_, _ = clickHouseAnalytics{client: reader}.EventNames(t.Context(), testProjectID, "", 1)
	if len(reader.deadlines) != 1 || reader.deadlines[0] > queryTimeout || reader.deadlines[0] < queryTimeout-time.Second {
		t.Fatalf("deadlines %v", reader.deadlines)
	}
}
