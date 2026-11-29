package main

import (
	"context"
	"encoding/json"
	"io"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/clickhouse"
)

func validEnv() map[string]string {
	return map[string]string{
		"CLICKHOUSE_URL":                       "http://clickhouse:8123",
		"CLICKHOUSE_PASSWORD":                  "clickhouse-parity-test",
		"PATH_PARITY_PROJECT_ID":               "0B9B7A46-8F0F-4F4E-9D3E-2F4C51B2B8A1",
		"PATH_MIXPANEL_PROJECT_ID":             "424242",
		"PATH_MIXPANEL_SERVICE_ACCOUNT_USER":   testMixpanelUser,
		"PATH_MIXPANEL_SERVICE_ACCOUNT_SECRET": testMixpanelSecret,
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	env := validEnv()
	cfg, err := loadConfig(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.clickHouseUser != "path_parity" || cfg.projectID != testProjectID || cfg.mixpanelBase != "https://mixpanel.com/api/query" ||
		cfg.location.String() != "UTC" || cfg.lookbackDays != 16 || cfg.settle != 2*time.Hour || cfg.queriesPerHour != 50 ||
		cfg.maxEvents != 255 || cfg.runAtHour != 3 || cfg.runAtMinute != 0 {
		t.Fatalf("defaults: %+v", cfg)
	}
	if strings.Contains(cfg.String(), testMixpanelSecret) || strings.Contains(cfg.String(), "clickhouse-parity-test") {
		t.Fatalf("String() leaks a secret: %s", cfg)
	}
}

func TestLoadConfigSettings(t *testing.T) {
	env := validEnv()
	for key, value := range map[string]string{
		"PATH_MIXPANEL_REGION":           "eu",
		"PATH_MIXPANEL_TIMEZONE":         "Asia/Jakarta",
		"PATH_MIXPANEL_WORKSPACE_ID":     "77",
		"PATH_MIXPANEL_WHERE":            `properties["$app_version_string"] == "3.9.0"`,
		"PATH_PARITY_RUN_AT":             "04:30",
		"PATH_PARITY_APP_ID":             "com.example.app.dev",
		"PATH_PARITY_APP_VERSION_PREFIX": "3.9.",
		"PATH_PARITY_PROPERTY":           "$source=dual_write",
		"PATH_PARITY_EXCLUDE_EVENTS":     " Debug Ping , Test Event,,",
	} {
		env[key] = value
	}
	cfg, err := loadConfig(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.mixpanelBase != "https://eu.mixpanel.com/api/query" || cfg.location.String() != "Asia/Jakarta" ||
		cfg.maxEvents != defaultSegmentationEvents || cfg.runAtHour != 4 || cfg.runAtMinute != 30 {
		t.Fatalf("settings: %+v", cfg)
	}
	f := cfg.filter
	if f.appID != "com.example.app.dev" || f.appVersionPrefix != "3.9." || f.propertyKey != "$source" || f.propertyValue != "dual_write" ||
		!f.excludeEvents["Debug Ping"] || !f.excludeEvents["Test Event"] || len(f.excludeEvents) != 2 {
		t.Fatalf("filter: %+v", f)
	}
	for name, want := range map[string]bool{"Order Created": true, "$identify": false, "Debug Ping": false, "": false} {
		if f.compared(name) != want {
			t.Errorf("compared(%q) = %v", name, !want)
		}
	}
}

func TestLoadConfigErrors(t *testing.T) {
	tests := []struct{ key, value, wantErr string }{
		{"CLICKHOUSE_URL", "clickhouse:8123", "CLICKHOUSE_URL"},
		{"CLICKHOUSE_PASSWORD", "", "CLICKHOUSE_PASSWORD"},
		{"PATH_PARITY_PROJECT_ID", "", "PATH_PARITY_PROJECT_ID"},
		{"PATH_PARITY_PROJECT_ID", "not-a-uuid", "PATH_PARITY_PROJECT_ID"},
		{"PATH_MIXPANEL_PROJECT_ID", "abc", "PATH_MIXPANEL_PROJECT_ID"},
		{"PATH_MIXPANEL_WORKSPACE_ID", "x", "PATH_MIXPANEL_WORKSPACE_ID"},
		{"PATH_MIXPANEL_SERVICE_ACCOUNT_SECRET", "", "SERVICE_ACCOUNT"},
		{"PATH_MIXPANEL_REGION", "apac", "PATH_MIXPANEL_REGION"},
		{"PATH_MIXPANEL_TIMEZONE", "Mars/Olympus", "PATH_MIXPANEL_TIMEZONE"},
		{"PATH_MIXPANEL_API_URL", "http://fake-mixpanel:8080", "PATH_MIXPANEL_API_URL"},
		{"PATH_MIXPANEL_API_URL", "https://user:pw@fake", "PATH_MIXPANEL_API_URL"},
		{"PATH_MIXPANEL_MAX_QUERIES_PER_HOUR", "61", "PATH_MIXPANEL_MAX_QUERIES_PER_HOUR"},
		{"PATH_PARITY_LOOKBACK_DAYS", "0", "PATH_PARITY_LOOKBACK_DAYS"},
		{"PATH_PARITY_SETTLE_HOURS", "49", "PATH_PARITY_SETTLE_HOURS"},
		{"PATH_PARITY_RUN_AT", "25:00", "PATH_PARITY_RUN_AT"},
		{"PATH_PARITY_PROPERTY", "no-equals", "PATH_PARITY_PROPERTY"},
		{"PATH_PARITY_MAX_EVENTS", "1001", "PATH_PARITY_MAX_EVENTS"},
	}
	for _, tt := range tests {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			env := validEnv()
			env[tt.key] = tt.value
			_, err := loadConfig(func(key string) string { return env[key] })
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("got %v, want error containing %q", err, tt.wantErr)
			}
			if err != nil && strings.Contains(err.Error(), testMixpanelSecret) {
				t.Fatal("error contains the secret")
			}
		})
	}
}

func TestInsecureMixpanelURLNeedsOptIn(t *testing.T) {
	env := validEnv()
	env["PATH_MIXPANEL_API_URL"] = "http://fake-mixpanel:8080/api/query/"
	env["PATH_MIXPANEL_ALLOW_INSECURE_URL"] = "1"
	cfg, err := loadConfig(func(key string) string { return env[key] })
	if err != nil || cfg.mixpanelBase != "http://fake-mixpanel:8080/api/query" {
		t.Fatalf("base %q, err %v", cfg.mixpanelBase, err)
	}
}

type fakeReader struct {
	query clickhouse.ReadQuery
	rows  []string
}

func (f *fakeReader) ReadRows(_ context.Context, q clickhouse.ReadQuery, row func(json.RawMessage) error) error {
	f.query = q
	for _, r := range f.rows {
		if err := row(json.RawMessage(r)); err != nil {
			return err
		}
	}
	return nil
}

type fakeInserter struct {
	table string
	body  string
}

func (f *fakeInserter) InsertJSONEachRow(_ context.Context, table string, _ url.Values, rows io.Reader) error {
	raw, err := io.ReadAll(rows)
	f.table, f.body = table, string(raw)
	return err
}

func TestPathCountsQuery(t *testing.T) {
	reader := &fakeReader{rows: []string{
		`{"day":"2026-11-27","event":"Order Created","count":10}`,
		`{"day":"2026-11-28","event":"Order Created","count":12}`,
	}}
	store := clickHouseStore{reader: reader}
	from := time.Date(2026, 11, 26, 17, 0, 0, 0, time.UTC)
	f := filter{appID: "com.x' OR 1=1", appVersionPrefix: "3.9.", sdkName: "path-android", propertyKey: "$source", propertyValue: "dual_write"}
	counts, err := store.PathCounts(t.Context(), testProjectID, from, from.Add(48*time.Hour), "Asia/Jakarta", f)
	if err != nil {
		t.Fatal(err)
	}
	if counts["Order Created"]["2026-11-28"] != 12 || len(counts["Order Created"]) != 2 {
		t.Fatalf("counts %v", counts)
	}
	q := reader.query
	for _, want := range []string{
		"FROM path.events FINAL", "toDate(timestamp, {tz:String})", "app_id = {app_id:String}",
		"startsWith(app_version, {app_version_prefix:String})", "sdk_name = {sdk_name:String}",
		"JSONExtractString(properties, {property_key:String}) = {property_value:String}", "NOT startsWith(event, '$')",
	} {
		if !strings.Contains(q.SQL, want) {
			t.Errorf("SQL lacks %q:\n%s", want, q.SQL)
		}
	}
	if strings.Contains(q.SQL, "OR 1=1") || q.Params["app_id"] != f.appID || q.Params["tz"] != "Asia/Jakarta" ||
		q.Params["from"] != "2026-11-26 17:00:00.000" || q.Params["to"] != "2026-11-28 17:00:00.000" {
		t.Fatalf("params %v", q.Params)
	}
	unfiltered, _ := buildPathCountsSQL(testProjectID, from, from, "UTC", filter{})
	if strings.Contains(unfiltered, "app_id") || strings.Contains(unfiltered, "JSONExtractString") {
		t.Fatalf("unfiltered SQL has filters:\n%s", unfiltered)
	}
}

func TestWriteRows(t *testing.T) {
	inserter := &fakeInserter{}
	store := clickHouseStore{inserter: inserter}
	ratio := -0.5
	rows := []storedRow{
		{ProjectID: testProjectID, Day: "2026-11-28", Source: "mixpanel", Event: "A", SourceCount: 2, PathCount: 1, DiffRatio: &ratio, ComputedAt: "2026-11-29 03:00:00.000"},
		{ProjectID: testProjectID, Day: "2026-11-28", Source: "mixpanel", Event: "B", PathCount: 3, ComputedAt: "2026-11-29 03:00:00.000"},
	}
	if err := store.WriteRows(t.Context(), rows); err != nil {
		t.Fatal(err)
	}
	want := `{"project_id":"` + testProjectID + `","day":"2026-11-28","source":"mixpanel","event":"A","source_count":2,"path_count":1,"diff_ratio":-0.5,"computed_at":"2026-11-29 03:00:00.000"}` + "\n" +
		`{"project_id":"` + testProjectID + `","day":"2026-11-28","source":"mixpanel","event":"B","source_count":0,"path_count":3,"diff_ratio":null,"computed_at":"2026-11-29 03:00:00.000"}` + "\n"
	if inserter.table != "path.parity_daily" || inserter.body != want {
		t.Fatalf("insert into %s:\n%s", inserter.table, inserter.body)
	}
	inserter.table = ""
	if err := store.WriteRows(t.Context(), nil); err != nil || inserter.table != "" {
		t.Fatal("empty write reached ClickHouse")
	}
}
