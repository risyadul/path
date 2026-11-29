//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestComposeParityJob seeds 14 days of Path events, uploads matching
// Mixpanel counts to the fake Mixpanel, runs the parity job once in its own
// container (fixed IP, path_parity ClickHouse user) and reads the gate back
// through the API.
//
// Days are calendar days in Asia/Jakarta (UTC+7). Per day i (0 = oldest):
//
//	Order Created  Path 100+i (one at 00:30 and one at 23:30 local, one row
//	               stored twice), Mixpanel 100+i; plus 7 events from another
//	               app that the app_id filter must drop
//	App Opened     Path 200, Mixpanel 200; on the newest day Path 210 (+5%)
//	Order Placed   Mixpanel only, 20 per day
//	order_created  Path only, 3 per day
//	$tap           Path only, reserved name, never compared
func TestComposeParityJob(t *testing.T) {
	projectID := newUUID(t)
	api := newAnalyticsClient(t, projectID)
	t.Cleanup(func() {
		clickHouseExec(t, fmt.Sprintf("ALTER TABLE path.parity_daily DELETE WHERE project_id = '%s' SETTINGS mutations_sync = 1", projectID), "")
	})

	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Fatal(err)
	}
	local := time.Now().In(jakarta)
	yesterday := time.Date(local.Year(), local.Month(), local.Day()-1, 0, 0, 0, 0, jakarta)
	var days []time.Time
	for i := 13; i >= 0; i-- {
		days = append(days, yesterday.AddDate(0, 0, -i))
	}

	var rows []map[string]any
	counts := map[string]map[string]uint64{"Order Created": {}, "App Opened": {}, "Order Placed": {}}
	add := func(name string, at time.Time, appID string, n int) {
		for range n {
			row := eventRow(projectID, newUUID(t), name, at.Add(time.Second), nil)
			row["timestamp"] = at.UTC().Format("2006-01-02 15:04:05.000")
			row["app_id"] = appID
			rows = append(rows, row)
		}
	}
	const app = "com.example.consumer.dev"
	for i, d := range days {
		key := d.Format("2006-01-02")
		orders := 100 + i
		add("Order Created", d.Add(30*time.Minute), app, 1)              // 00:30 local
		add("Order Created", d.Add(23*time.Hour+30*time.Minute), app, 1) // 23:30 local
		add("Order Created", d.Add(12*time.Hour), app, orders-3)         // midday
		duplicate := eventRow(projectID, newUUID(t), "Order Created", d.Add(13*time.Hour), nil)
		duplicate["timestamp"] = d.Add(13 * time.Hour).UTC().Format("2006-01-02 15:04:05.000")
		duplicate["app_id"] = app
		rows = append(rows, duplicate, duplicate) // stored twice, counted once
		add("Order Created", d.Add(12*time.Hour), "com.example.other", 7)
		counts["Order Created"][key] = uint64(orders)

		opened := 200
		if i == len(days)-1 {
			opened = 210
		}
		add("App Opened", d.Add(9*time.Hour), app, opened)
		counts["App Opened"][key] = 200
		counts["Order Placed"][key] = 20
		add("order_created", d.Add(10*time.Hour), app, 3)
		add("$tap", d.Add(10*time.Hour), app, 5)
	}
	seedEvents(t, rows)

	fixture, err := json.Marshal(map[string]any{"names": []string{"App Opened", "Order Created", "Order Placed", "$ae_session"}, "counts": counts})
	if err != nil {
		t.Fatal(err)
	}
	parityCompose(t, "up", "-d", "--wait", "fake-mixpanel")
	parityComposeInput(t, string(fixture), "exec", "-T", "fake-mixpanel", "wget", "-q", "-O-",
		"--post-file=/dev/stdin", "http://127.0.0.1:8080/__fixture")

	output := parityCompose(t, "run", "--rm", "-e", "PATH_PARITY_PROJECT_ID="+projectID, "parity", "-once")
	if !strings.Contains(output, "parity run finished") || !strings.Contains(output, "14 days × 4 events = 56 rows") {
		t.Fatalf("parity output:\n%s", output)
	}
	if strings.Contains(output, "parity-integration-secret") {
		t.Fatal("parity logged the Mixpanel secret")
	}

	var stats struct {
		Requests     map[string]int `json:"requests"`
		AuthFailures int            `json:"auth_failures"`
		RateLimited  bool           `json:"rate_limited"`
	}
	if err := json.Unmarshal([]byte(parityCompose(t, "exec", "-T", "fake-mixpanel", "wget", "-q", "-O-", "http://127.0.0.1:8080/__requests")), &stats); err != nil {
		t.Fatal(err)
	}
	// One 429 (Retry-After: 1) and one retried success.
	if stats.AuthFailures != 0 || !stats.RateLimited || stats.Requests["/api/query/events"] != 2 || stats.Requests["/api/query/events/names"] != 1 {
		t.Fatalf("fake Mixpanel saw %+v", stats)
	}

	var report struct {
		Status            string `json:"status"`
		DaysCollected     int    `json:"days_collected"`
		PassingStreakDays int    `json:"passing_streak_days"`
		Window            struct{ From, To string }
		LastComputedAt    *time.Time `json:"last_computed_at"`
		Events            []struct {
			Event           string   `json:"event"`
			SourceTotal     uint64   `json:"source_total"`
			PathTotal       uint64   `json:"path_total"`
			MaxAbsDiffRatio *float64 `json:"max_abs_diff_ratio"`
			DaysWithin      int      `json:"days_within"`
			DaysEvaluated   int      `json:"days_evaluated"`
			WithinTolerance bool     `json:"within_tolerance"`
			Daily           []struct {
				Day         string `json:"day"`
				SourceCount uint64 `json:"source_count"`
				PathCount   uint64 `json:"path_count"`
			} `json:"daily"`
		} `json:"events"`
		PathOnly   []struct{ Event string } `json:"path_only"`
		SourceOnly []struct{ Event string } `json:"source_only"`
	}
	api.get("/parity?days=14", &report)
	first, last := days[0].Format("2006-01-02"), days[len(days)-1].Format("2006-01-02")
	if report.Status != "fail" || report.DaysCollected != 14 || report.PassingStreakDays != 0 ||
		report.Window.From != first || report.Window.To != last || report.LastComputedAt == nil {
		t.Fatalf("report status %s collected %d streak %d window %+v", report.Status, report.DaysCollected, report.PassingStreakDays, report.Window)
	}
	byName := map[string]int{}
	for i, e := range report.Events {
		byName[e.Event] = i
	}
	if len(report.Events) != 3 || report.Events[0].Event != "App Opened" || report.Events[1].Event != "Order Created" {
		t.Fatalf("top events %+v", report.Events)
	}
	orders := report.Events[byName["Order Created"]]
	// Exact per-day match proves the Jakarta day boundaries, the app filter and FINAL dedupe.
	if !orders.WithinTolerance || orders.DaysEvaluated != 14 || orders.PathTotal != orders.SourceTotal || orders.SourceTotal != 1491 {
		t.Fatalf("Order Created %+v", orders)
	}
	for i, d := range orders.Daily {
		if d.Day != days[i].Format("2006-01-02") || d.PathCount != uint64(100+i) || d.SourceCount != uint64(100+i) {
			t.Fatalf("Order Created day %d: %+v", i, d)
		}
	}
	opened := report.Events[byName["App Opened"]]
	if opened.WithinTolerance || opened.DaysWithin != 13 || opened.MaxAbsDiffRatio == nil || *opened.MaxAbsDiffRatio != 0.05 {
		t.Fatalf("App Opened %+v", opened)
	}
	if len(report.PathOnly) != 1 || report.PathOnly[0].Event != "order_created" ||
		len(report.SourceOnly) != 1 || report.SourceOnly[0].Event != "Order Placed" {
		t.Fatalf("path_only %+v source_only %+v", report.PathOnly, report.SourceOnly)
	}

	grants := parityClickHouse(t, "SHOW GRANTS FOR path_parity")
	if !strings.Contains(grants, "GRANT SELECT ON path.events TO path_parity") ||
		!strings.Contains(grants, "GRANT INSERT ON path.parity_daily TO path_parity") || strings.Count(grants, "GRANT") != 2 {
		t.Fatalf("path_parity grants:\n%s", grants)
	}
}

func parityCompose(t *testing.T, args ...string) string {
	t.Helper()
	return runParityCompose(t, "", args...)
}

func parityComposeInput(t *testing.T, input string, args ...string) string {
	t.Helper()
	return runParityCompose(t, input, args...)
}

func runParityCompose(t *testing.T, input string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	base := []string{"compose", "-f", "../../deploy/docker-compose.yml", "-f", "testdata/parity.compose.yml", "--profile", "parity"}
	command := exec.CommandContext(ctx, "docker", append(base, args...)...)
	command.Stdin = strings.NewReader(input)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("docker compose %s: %v\n%s", strings.Join(args[:min(len(args), 3)], " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

func parityClickHouse(t *testing.T, query string) string {
	t.Helper()
	return parityCompose(t, "exec", "-T", "-e", "PATH_QUERY="+query, "clickhouse", "sh", "-c",
		`clickhouse-client --user "$CLICKHOUSE_USER" --password "$CLICKHOUSE_PASSWORD" --query "$PATH_QUERY"`)
}
