package parity

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite golden files")

var (
	computedAt = time.Date(2026, 11, 29, 3, 0, 4, 0, time.UTC)
	now        = computedAt.Add(time.Hour)
)

// day returns 2026-11-dd.
func day(dd int) string { return fmt.Sprintf("2026-11-%02d", dd) }

// span writes one row per day in [from, to] with counts from f.
func span(event string, from, to int, f func(d int) (uint64, uint64)) []Row {
	var rows []Row
	for d := from; d <= to; d++ {
		source, path := f(d)
		rows = append(rows, Row{Day: day(d), Event: event, SourceCount: source, PathCount: path, ComputedAt: computedAt})
	}
	return rows
}

func constant(source, path uint64) func(int) (uint64, uint64) {
	return func(int) (uint64, uint64) { return source, path }
}

func TestWithin(t *testing.T) {
	tests := []struct {
		source, path uint64
		want         bool
	}{
		{100, 100, true},
		{100, 102, true}, // exactly +2%
		{100, 98, true},  // exactly −2%
		{100, 103, false},
		{100, 97, false},
		{1000, 1021, false},
		{0, 0, true},
		{0, 1, false},
		{5, 0, false},
		{1, 2, false},
	}
	for _, tt := range tests {
		if got := Within(tt.source, tt.path); got != tt.want {
			t.Errorf("Within(%d, %d) = %v, want %v", tt.source, tt.path, got, tt.want)
		}
	}
}

func TestDiffRatio(t *testing.T) {
	if _, ok := DiffRatio(0, 10); ok {
		t.Fatal("DiffRatio(0, 10) reported a ratio")
	}
	if ratio, ok := DiffRatio(200, 190); !ok || ratio != -0.05 {
		t.Fatalf("DiffRatio(200, 190) = %v, %v", ratio, ok)
	}
}

// TestEvaluateGolden pins the whole report for a mixed fixture: a passing
// event, one 3% day, a Mixpanel-only and a Path-only name, and a new event.
func TestEvaluateGolden(t *testing.T) {
	var rows []Row
	rows = append(rows, span("Order Created", 1, 14, constant(1000, 1005))...)
	rows = append(rows, span("App Opened", 1, 14, func(d int) (uint64, uint64) {
		if d == 10 {
			return 2000, 2060 // +3%
		}
		return 2000, 1990
	})...)
	rows = append(rows, span("Order Placed", 1, 14, constant(40, 0))...)
	rows = append(rows, span("order_created", 1, 14, constant(0, 12))...)
	// Started being tracked on day 12; earlier rows are zero on both sides.
	rows = append(rows, span("Voucher Applied", 1, 14, func(d int) (uint64, uint64) {
		if d < 12 {
			return 0, 0
		}
		return 50, 50
	})...)

	got := Evaluate(rows, 14, now)
	assertGolden(t, "evaluate_mixed.json", got)
	// "Order Placed" is a top event with no Path counts, so no day passes.
	if got.Status != StatusFail || got.PassingStreakDays != 0 || got.DaysCollected != 14 {
		t.Fatalf("status %s, streak %d, collected %d", got.Status, got.PassingStreakDays, got.DaysCollected)
	}
}

func TestEvaluateEdges(t *testing.T) {
	tests := []struct {
		name          string
		rows          []Row
		days          int
		status        Status
		collected     int
		streak        int
		window        *Window
		topEvents     int
		withinOfFirst bool
	}{
		{
			name:   "no rows",
			days:   14,
			status: StatusInsufficientData,
		},
		{
			name:          "fourteen clean days pass",
			rows:          span("A", 1, 14, constant(100, 101)),
			days:          14,
			status:        StatusPass,
			collected:     14,
			streak:        14,
			window:        &Window{From: day(1), To: day(14)},
			topEvents:     1,
			withinOfFirst: true,
		},
		{
			name:      "thirteen clean days are not enough",
			rows:      span("A", 2, 14, constant(100, 100)),
			days:      14,
			status:    StatusInsufficientData,
			collected: 13,
			streak:    13,
			window:    &Window{From: day(1), To: day(14)},
			topEvents: 1,
		},
		{
			name:      "a missing day breaks the run",
			rows:      append(span("A", 1, 6, constant(100, 100)), span("A", 8, 15, constant(100, 100))...),
			days:      14,
			status:    StatusInsufficientData,
			collected: 8,
			streak:    8,
			window:    &Window{From: day(2), To: day(15)},
			topEvents: 1,
		},
		{
			name:          "rows older than the window are ignored",
			rows:          append(span("A", 1, 3, constant(100, 50)), span("A", 4, 17, constant(100, 100))...),
			days:          14,
			status:        StatusPass,
			collected:     14,
			streak:        14,
			window:        &Window{From: day(4), To: day(17)},
			topEvents:     1,
			withinOfFirst: true,
		},
		{
			name:      "early failure inside the window fails the gate",
			rows:      append(span("A", 1, 1, constant(100, 90)), span("A", 2, 14, constant(100, 100))...),
			days:      14,
			status:    StatusFail,
			collected: 14,
			streak:    13,
			window:    &Window{From: day(1), To: day(14)},
			topEvents: 1,
		},
		{
			name:      "failure before enough days is already a fail",
			rows:      span("A", 10, 14, func(d int) (uint64, uint64) { return 100, uint64(114 - d) }),
			days:      14,
			status:    StatusFail,
			collected: 5,
			streak:    3,
			window:    &Window{From: day(1), To: day(14)},
			topEvents: 1,
		},
		{
			name: "top event missing a row on a computed day fails",
			rows: append(span("A", 1, 14, constant(100, 100)),
				append(span("B", 1, 6, constant(90, 90)), span("B", 8, 14, constant(90, 90))...)...),
			days:          14,
			status:        StatusFail,
			collected:     14,
			streak:        7,
			window:        &Window{From: day(1), To: day(14)},
			topEvents:     2,
			withinOfFirst: true,
		},
		{
			name:      "Path events on a zero Mixpanel day fail",
			rows:      append(span("A", 1, 13, constant(100, 100)), span("A", 14, 14, constant(0, 3))...),
			days:      14,
			status:    StatusFail,
			collected: 14,
			streak:    0,
			window:    &Window{From: day(1), To: day(14)},
			topEvents: 1,
		},
		{
			name:          "zero on both sides is within",
			rows:          append(span("A", 1, 7, constant(0, 0)), span("A", 8, 14, constant(10, 10))...),
			days:          14,
			status:        StatusPass,
			collected:     14,
			streak:        14,
			window:        &Window{From: day(1), To: day(14)},
			topEvents:     1,
			withinOfFirst: true,
		},
		{
			name:      "only Path-only events leave no top events",
			rows:      span("p", 1, 14, constant(0, 5)),
			days:      14,
			status:    StatusInsufficientData,
			collected: 14,
			window:    &Window{From: day(1), To: day(14)},
		},
		{
			// A shorter request still evaluates the 14-day gate.
			name:          "shorter requested window",
			rows:          append(span("A", 1, 10, constant(100, 50)), span("A", 11, 14, constant(100, 100))...),
			days:          3,
			status:        StatusFail,
			collected:     14,
			streak:        4,
			window:        &Window{From: day(1), To: day(14)},
			topEvents:     1,
			withinOfFirst: false,
		},
		{
			name: "month boundary",
			rows: []Row{
				{Day: "2026-10-31", Event: "A", SourceCount: 10, PathCount: 10, ComputedAt: computedAt},
				{Day: "2026-11-01", Event: "A", SourceCount: 10, PathCount: 10, ComputedAt: computedAt},
			},
			days:      2,
			status:    StatusInsufficientData,
			collected: 2,
			streak:    2,
			window:    &Window{From: "2026-10-19", To: "2026-11-01"},
			topEvents: 1,
			// Within tolerance needs every day of the window.
			withinOfFirst: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Evaluate(tt.rows, tt.days, now)
			if got.Status != tt.status || got.DaysCollected != tt.collected || got.PassingStreakDays != tt.streak {
				t.Fatalf("status %s collected %d streak %d, want %s %d %d",
					got.Status, got.DaysCollected, got.PassingStreakDays, tt.status, tt.collected, tt.streak)
			}
			if (got.Window == nil) != (tt.window == nil) || (got.Window != nil && *got.Window != *tt.window) {
				t.Fatalf("window %+v, want %+v", got.Window, tt.window)
			}
			if len(got.Events) != tt.topEvents {
				t.Fatalf("%d top events, want %d", len(got.Events), tt.topEvents)
			}
			if tt.topEvents > 0 && got.Events[0].WithinTolerance != tt.withinOfFirst {
				t.Fatalf("first event within_tolerance = %v", got.Events[0].WithinTolerance)
			}
		})
	}
}

func TestEvaluateTopNAndLists(t *testing.T) {
	var rows []Row
	// Event 55 is outside the top 50, so its mismatch does not affect the gate.
	for i := range 60 {
		source := uint64(1000 - i)
		path := source
		if i == 55 {
			path = source * 2
		}
		rows = append(rows, span(fmt.Sprintf("e%02d", i), 1, 14, constant(source, path))...)
	}
	for i := range 250 {
		rows = append(rows, Row{Day: day(14), Event: fmt.Sprintf("path_%03d", i), PathCount: uint64(i + 1), ComputedAt: computedAt})
	}
	got := Evaluate(rows, 14, now)
	if got.Status != StatusPass || len(got.Events) != TopN {
		t.Fatalf("status %s with %d events", got.Status, len(got.Events))
	}
	if got.Events[0].Event != "e00" || got.Events[49].Event != "e49" || got.Events[49].Rank != 50 {
		t.Fatalf("ranking %s … %s", got.Events[0].Event, got.Events[49].Event)
	}
	if len(got.PathOnly) != MaxNames || got.PathOnly[0].Event != "path_249" || got.PathOnly[0].Count != 250 {
		t.Fatalf("path_only has %d names, first %+v", len(got.PathOnly), got.PathOnly[0])
	}
	if len(got.SourceOnly) != 0 {
		t.Fatalf("source_only = %+v", got.SourceOnly)
	}
}

func TestEvaluateStale(t *testing.T) {
	rows := span("A", 1, 14, constant(10, 10))
	if got := Evaluate(rows, 14, computedAt.Add(StaleAfter-time.Minute)); got.Stale || got.Status != StatusPass {
		t.Fatalf("before 36 hours: stale %v, status %s", got.Stale, got.Status)
	}
	got := Evaluate(rows, 14, computedAt.Add(StaleAfter+time.Minute))
	if !got.Stale || got.LastComputedAt == nil || !got.LastComputedAt.Equal(computedAt) {
		t.Fatalf("stale %v, last computed %v", got.Stale, got.LastComputedAt)
	}
	// Old passing data must not open the gate.
	if got.Status != StatusStale {
		t.Fatalf("stale passing report has status %s", got.Status)
	}
	// A failure stays a failure however old it is.
	failing := span("A", 1, 14, constant(10, 20))
	if got := Evaluate(failing, 14, computedAt.Add(StaleAfter+time.Minute)); got.Status != StatusFail || !got.Stale {
		t.Fatalf("stale failing report: status %s, stale %v", got.Status, got.Stale)
	}
}

// A shorter window can show recent days but never shortens the gate.
func TestEvaluateGateIsAtLeastFourteenDays(t *testing.T) {
	rows := span("A", 1, 14, constant(10, 10))
	for _, days := range []int{1, 7, 13} {
		got := Evaluate(rows[7:], days, now)
		if got.RequiredDays != MinGateDays || got.Status != StatusInsufficientData || got.PassingStreakDays != 7 {
			t.Fatalf("days=%d: required %d, status %s, streak %d", days, got.RequiredDays, got.Status, got.PassingStreakDays)
		}
	}
	if got := Evaluate(rows, 7, now); got.Status != StatusPass || got.RequiredDays != 14 || got.Window.From != day(1) {
		t.Fatalf("14 passing days with days=7: %+v", got)
	}
	if got := Evaluate(rows, 20, now); got.RequiredDays != 20 || got.Status != StatusInsufficientData {
		t.Fatalf("days=20: required %d, status %s", got.RequiredDays, got.Status)
	}
	if GateDays(3) != 14 || GateDays(30) != 30 {
		t.Fatal("GateDays")
	}
}

func assertGolden(t *testing.T, name string, value any) {
	t.Helper()
	got, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if string(got) != string(want) {
		t.Fatalf("%s differs from golden file:\n%s", name, got)
	}
}
