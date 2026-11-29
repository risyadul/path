package main

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/golden files")

// checkGolden compares SQL and its bound parameters with testdata/golden/<name>.sql.
// Run go test ./api -run Golden -update after an intended change and review the diff.
func checkGolden(t *testing.T, name, sql string, params map[string]string) {
	t.Helper()
	encoded, err := json.MarshalIndent(params, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got := sql + "\n\n-- params:\n" + string(encoded) + "\n"
	path := filepath.Join("testdata", "golden", name+".sql")
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if got != string(want) {
		t.Fatalf("%s differs from the golden file; run with -update and review the diff\n got:\n%s", path, got)
	}
}

// Values that would break out of a string literal if they were interpolated.
const hostile = `x' OR 1=1 --\`

func hostileFilters() []filter {
	value := hostile
	return []filter{
		{Kind: filterKindProperty, Key: hostile, Op: opEq, Value: &value},
		{Kind: filterKindContext, Key: "os_name", Op: opContains, Value: &value},
		{Kind: filterKindProperty, Key: "plan", Op: opNotSet},
	}
}

func assertNoInterpolation(t *testing.T, sql string, params map[string]string) {
	t.Helper()
	if strings.Contains(sql, hostile) || strings.Contains(sql, testProjectID) {
		t.Fatalf("request values reached the SQL text:\n%s", sql)
	}
	for name := range params {
		if !strings.Contains(sql, "{"+name+":") {
			t.Errorf("parameter %s is bound but never used", name)
		}
	}
}

func mustValidate[Q any](t *testing.T, v validatable[Q]) Q {
	t.Helper()
	q, err := v.validate()
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestGoldenInsightsSQL(t *testing.T) {
	q := mustValidate[insightsQuery](t, insightsRequest{DateFrom: "2026-11-04", DateTo: "2026-11-17", Granularity: granularityWeek,
		Series:    []insightsSeries{{Event: "Order Created", Measure: measurePerUser, Filters: hostileFilters()[:1]}},
		Breakdown: &breakdown{Kind: filterKindProperty, Key: "plan"},
		Filters:   hostileFilters()[1:]})
	built := buildInsightsSQL(testProjectID, q, q.Series[0], q.rng, &topValues{values: []string{"pro", hostile}, unset: true})
	assertNoInterpolation(t, built.points+built.totals, built.params)
	checkGolden(t, "insights_points", built.points, built.params)
	checkGolden(t, "insights_totals", built.totals, built.params)
	if got := topValuesBound(built.points, built.params); got != "pro,"+hostile || built.params["top_unset"] != "1" {
		t.Fatalf("top values bound as %q, unset %q", got, built.params["top_unset"])
	}
	topSQL, topParams := buildTopValuesSQL(testProjectID, q, q.Series[0], q.rng)
	assertNoInterpolation(t, topSQL, topParams)
	checkGolden(t, "insights_top_values", topSQL, topParams)
	if built.params["fill_from"] != "2026-11-02 00:00:00" || built.params["fill_to"] != "2026-11-18 00:00:00" {
		t.Fatalf("weekly fill runs %s..%s, want the Monday before date_from to the day after date_to",
			built.params["fill_from"], built.params["fill_to"])
	}

	plain := mustValidate[insightsQuery](t, insightsRequest{DateFrom: "2026-11-01", DateTo: "2026-11-01", Granularity: granularityHour,
		Series: []insightsSeries{{Event: "App Opened", Measure: measureUniques}}})
	built = buildInsightsSQL(testProjectID, plain, plain.Series[0], plain.rng, nil)
	checkGolden(t, "insights_hourly_points", built.points, built.params)
}

func TestGoldenFunnelSQL(t *testing.T) {
	q := mustValidate[funnelQuery](t, funnelRequest{DateFrom: "2026-11-02", DateTo: "2026-11-15", WindowSeconds: 3600,
		Steps:     []funnelStep{{Event: "App Opened"}, {Event: "Product Viewed", Filters: hostileFilters()[:1]}, {Event: "Order Created"}},
		Breakdown: &breakdown{Kind: filterKindContext, Key: "app_version"}, Filters: hostileFilters()[1:2]})
	sql, params := buildFunnelSQL(testProjectID, q, true)
	assertNoInterpolation(t, sql, params)
	checkGolden(t, "funnel_breakdown", sql, params)
	if params["window_ms"] != "3600000" || params["p0"] != "2026-11-16 00:00:00.000" {
		t.Fatalf("window or entry end parameters: %v", params)
	}
	sql, params = buildFunnelSQL(testProjectID, q, false)
	checkGolden(t, "funnel_overall", sql, params)
}

func TestGoldenRetentionSQL(t *testing.T) {
	q := mustValidate[retentionQuery](t, retentionRequest{DateFrom: "2026-11-04", DateTo: "2026-11-10", StartEvent: namedEvent("Signed Up"),
		ReturnEvent: namedEvent("Order Created"), Period: periodWeek, Periods: 3, Filters: hostileFilters()})
	sql, params := buildRetentionSQL(testProjectID, q)
	assertNoInterpolation(t, sql, params)
	checkGolden(t, "retention_weekly", sql, params)
	// Cohorts start on the Mondays 11-02 and 11-09; returns run until three weeks after the last.
	if params["p8"] != "2026-11-02 00:00:00.000" || params["p9"] != "2026-11-30 00:00:00.000" {
		t.Fatalf("return range parameters: %v", params)
	}
}

func TestGoldenPersonsAndPickersSQL(t *testing.T) {
	sql, params := buildPersonsSQL(testProjectID, personsQuery{search: hostile, limit: 50,
		cursor: &keysetCursor{millis: 1_795_000_000_000, id: "019bc460-0000-7000-8000-0000000000aa"}})
	assertNoInterpolation(t, sql, params)
	checkGolden(t, "persons", sql, params)

	sql, params = buildEventNamesSQL(testProjectID, hostile, 25)
	assertNoInterpolation(t, sql, params)
	checkGolden(t, "event_names", sql, params)

	sql, params = buildPropertyKeysSQL(testProjectID, hostile)
	assertNoInterpolation(t, sql, params)
	checkGolden(t, "property_keys", sql, params)
	if !strings.Contains(sql, "ORDER BY received_at DESC\n\t\tLIMIT 10000") {
		t.Fatal("property keys sample is not the most recently received events")
	}

	checkGolden(t, "person_events", personEventsSQL(true), nil)
	checkGolden(t, "live_after", liveSQL(true), nil)
}

func TestFilterSQL(t *testing.T) {
	value := "pro"
	empty := ""
	tests := []struct {
		filter filter
		want   string
	}{
		{filter{Kind: filterKindProperty, Key: "plan", Op: opEq, Value: &value}, "JSONExtractString(properties, {p0:String}) = {p1:String}"},
		{filter{Kind: filterKindProperty, Key: "plan", Op: opNeq, Value: &empty}, "JSONExtractString(properties, {p0:String}) != {p1:String}"},
		{filter{Kind: filterKindContext, Key: "locale", Op: opContains, Value: &value}, "positionCaseInsensitiveUTF8(locale, {p0:String}) > 0"},
		{filter{Kind: filterKindContext, Key: "screen_name", Op: opNotContains, Value: &value}, "positionCaseInsensitiveUTF8(screen_name, {p0:String}) = 0"},
		{filter{Kind: filterKindProperty, Key: "plan", Op: opSet}, "JSONHas(properties, {p0:String})"},
		{filter{Kind: filterKindProperty, Key: "plan", Op: opNotSet}, "NOT JSONHas(properties, {p0:String})"},
		{filter{Kind: filterKindContext, Key: "app_version", Op: opSet}, "app_version != ''"},
		{filter{Kind: filterKindContext, Key: "app_version", Op: opNotSet}, "NOT app_version != ''"},
	}
	for _, test := range tests {
		p := newSQLParams(testProjectID)
		if got := p.filterSQL(test.filter); got != test.want {
			t.Errorf("%+v: got %s, want %s", test.filter, got, test.want)
		}
	}
	if got := newSQLParams(testProjectID).filtersSQL(nil); got != "1" {
		t.Fatalf("no filters = %q, want 1", got)
	}
}

func TestContextKeysMatchColumns(t *testing.T) {
	if len(contextKeys) != len(contextColumns) {
		t.Fatal("contextKeys and contextColumns disagree")
	}
	for _, key := range contextKeys {
		if contextColumns[key] != key {
			t.Errorf("context key %s maps to %q", key, contextColumns[key])
		}
	}
}

func TestFunnelChainFold(t *testing.T) {
	fold := funnelChainFold(3)
	for _, want := range []string{"notEmpty(acc[3]), acc", "arrayResize([emptyArrayUInt64()], 3)", "{window_ms:UInt64}", "r.3, acc"} {
		if !strings.Contains(fold, want) {
			t.Errorf("fold lacks %q:\n%s", want, fold)
		}
	}
	q := mustValidate[funnelQuery](t, funnelRequest{DateFrom: "2026-11-02", DateTo: "2026-11-15", WindowSeconds: 60,
		Steps: []funnelStep{{Event: "A"}, {Event: "A"}, {Event: "B"}}})
	sql, _ := buildFunnelSQL(testProjectID, q, false)
	// Matching steps are listed highest first so one event never fills two steps of a chain.
	if !strings.Contains(sql, "[if(c3 = 1, 3, 0), if(c2 = 1, 2, 0), if(c1 = 1, 1, 0)]") || strings.Contains(sql, "windowFunnel") {
		t.Fatalf("funnel SQL:\n%s", sql)
	}
}

// Values stay raw here: the ClickHouse client escapes every value once, when
// it sends the query, so escaping here too would double it.
func TestParamValuesAreRaw(t *testing.T) {
	p := newSQLParams(testProjectID)
	p.bind("String", `a\b`)
	array := p.stringArray([]string{"it's", "\\N\t"})
	if p.values["p0"] != `a\b` || p.values["p1"] != "it's" || p.values["p2"] != "\\N\t" ||
		array != "CAST([{p1:String}, {p2:String}] AS Array(String))" {
		t.Fatalf("params %q, array %s", p.values, array)
	}
	if empty := p.stringArray(nil); empty != "CAST([] AS Array(String))" {
		t.Fatalf("empty array %s", empty)
	}
}

var topValuesPattern = regexp.MustCompile(`NOT has\(CAST\(\[([^\]]*)\] AS Array\(String\)\)`)

// topValuesBound returns the top breakdown values an insights query binds, comma-separated.
func topValuesBound(sql string, params map[string]string) string {
	match := topValuesPattern.FindStringSubmatch(sql)
	if match == nil {
		return "<none>"
	}
	var values []string
	for _, placeholder := range strings.Split(match[1], ", ") {
		if placeholder == "" {
			continue
		}
		name, _, _ := strings.Cut(strings.TrimPrefix(placeholder, "{"), ":")
		values = append(values, params[name])
	}
	return strings.Join(values, ",")
}
