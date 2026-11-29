package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/clickhouse"
	"github.com/risyadul/path/server/internal/parity"
)

type fakeParity struct {
	rows      []parity.Row
	projectID string
	days      int
	failErr   error
}

func (f *fakeParity) ParityRows(_ context.Context, projectID string, days int) ([]parity.Row, error) {
	f.projectID, f.days = projectID, days
	return f.rows, f.failErr
}

func parityRows(event string, from, to int, source, path uint64, computedAt time.Time) []parity.Row {
	var rows []parity.Row
	for d := from; d <= to; d++ {
		rows = append(rows, parity.Row{Day: time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC).Format("2006-01-02"),
			Event: event, SourceCount: source, PathCount: path, ComputedAt: computedAt})
	}
	return rows
}

func TestParityEndpoint(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	computed := server.clock.t.Add(-2 * time.Hour)
	server.parity.rows = append(parityRows("Order Created", 15, 28, 1000, 1010, computed),
		append(parityRows("Order Placed", 15, 28, 0, 7, computed), parityRows("Order Viewed", 28, 28, 30, 0, computed)...)...)

	response := server.do(request{method: "GET", path: projectPath + "/parity", cookie: cookie})
	if response.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", response.Code, response.Body)
	}
	if server.parity.projectID != testProjectID || server.parity.days != 14 {
		t.Fatalf("store asked for %s, %d days", server.parity.projectID, server.parity.days)
	}
	var report parity.Report
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	// Order Viewed (Mixpanel only, one day) is a top event without Path
	// counts, so 11-28 fails; the earlier 13 days pass.
	if report.Status != parity.StatusFail || report.DaysCollected != 14 || report.PassingStreakDays != 0 ||
		report.Window == nil || report.Window.From != "2026-11-15" || report.Window.To != "2026-11-28" || report.Stale {
		t.Fatalf("report %+v", report)
	}
	if len(report.Events) != 2 || report.Events[0].Event != "Order Created" || !report.Events[0].WithinTolerance ||
		len(report.PathOnly) != 1 || report.PathOnly[0].Count != 98 || len(report.SourceOnly) != 1 {
		t.Fatalf("events %+v path_only %+v source_only %+v", report.Events, report.PathOnly, report.SourceOnly)
	}
	if !strings.Contains(response.Body.String(), `"last_computed_at":"2026-11-29T10:00:00Z"`) {
		t.Fatalf("body %s", response.Body)
	}
}

func TestParityEndpointRequests(t *testing.T) {
	server := newTestServer(t)
	cookie := server.login(t)
	tests := []struct {
		name, path string
		status     int
		want       string
	}{
		{"empty", "/parity", 200, `"status":"insufficient_data","required_days":14,"days_collected":0`},
		{"window null when empty", "/parity?days=7", 200, `"window":null`},
		{"a shorter window keeps the 14-day gate", "/parity?days=7", 200, `"required_days":14`},
		{"days zero", "/parity?days=0", 400, "1 to 60"},
		{"days too large", "/parity?days=61", 400, "1 to 60"},
		{"days not a number", "/parity?days=two", 400, "1 to 60"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response := server.do(request{method: "GET", path: projectPath + tt.path, cookie: cookie})
			if response.Code != tt.status || !strings.Contains(response.Body.String(), tt.want) {
				t.Fatalf("HTTP %d %s, want %d with %s", response.Code, response.Body, tt.status, tt.want)
			}
		})
	}
	server.do(request{method: "GET", path: projectPath + "/parity?days=3", cookie: cookie})
	if server.parity.days != 14 {
		t.Fatalf("days=3 read %d days of rows", server.parity.days)
	}
	if response := server.do(request{method: "GET", path: projectPath + "/parity"}); response.Code != http.StatusUnauthorized {
		t.Fatalf("signed out: HTTP %d", response.Code)
	}
	if response := server.do(request{method: "GET", path: "/api/v1/projects/" + otherProject + "/parity", cookie: cookie}); response.Code != http.StatusNotFound {
		t.Fatalf("other project: HTTP %d", response.Code)
	}
	server.parity.failErr = errors.New("connection refused")
	if response := server.do(request{method: "GET", path: projectPath + "/parity", cookie: cookie}); response.Code != http.StatusServiceUnavailable {
		t.Fatalf("store failure: HTTP %d", response.Code)
	}
	server.parity.failErr = errors.New("Code: 159. DB::Exception: Timeout exceeded")
	if response := server.do(request{method: "GET", path: projectPath + "/parity", cookie: cookie}); response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("timeout: HTTP %d", response.Code)
	}
}

type recordingReader struct {
	query clickhouse.ReadQuery
	rows  []string
}

func (r *recordingReader) ReadRows(_ context.Context, q clickhouse.ReadQuery, row func(json.RawMessage) error) error {
	r.query = q
	for _, raw := range r.rows {
		if err := row(json.RawMessage(raw)); err != nil {
			return err
		}
	}
	return nil
}

func TestClickHouseParityRows(t *testing.T) {
	reader := &recordingReader{rows: []string{
		`{"day_key":"2026-11-28","event":"Order Created","source_count":1000,"path_count":1010,"computed_ms":1795924804120}`,
	}}
	rows, err := clickHouseParity{client: reader}.ParityRows(t.Context(), testProjectID, 14)
	if err != nil {
		t.Fatal(err)
	}
	want := parity.Row{Day: "2026-11-28", Event: "Order Created", SourceCount: 1000, PathCount: 1010,
		ComputedAt: time.UnixMilli(1795924804120).UTC()}
	if len(rows) != 1 || rows[0] != want {
		t.Fatalf("rows %+v", rows)
	}
	q := reader.query
	if !strings.Contains(q.SQL, "FROM path.parity_daily FINAL") || !strings.Contains(q.SQL, "- {days:UInt16}") ||
		q.Params["days"] != "14" || q.Params["project_id"] != testProjectID || q.Params["source"] != "mixpanel" ||
		q.Settings["readonly"] != "2" || q.Settings["max_result_rows"] != "100000" {
		t.Fatalf("query %+v", q)
	}
}
