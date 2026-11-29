package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite golden files")

const testProjectID = "0b9b7a46-8f0f-4f4e-9d3e-2f4c51b2b8a1"

func mustLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestCompleteDays(t *testing.T) {
	tests := []struct {
		name     string
		now      string
		zone     string
		lookback int
		settle   time.Duration
		days     string
		from, to string
	}{
		{
			name: "UTC after the settle delay", now: "2026-11-29T03:00:00Z", zone: "UTC", lookback: 3, settle: 2 * time.Hour,
			days: "2026-11-26,2026-11-27,2026-11-28", from: "2026-11-26T00:00:00Z", to: "2026-11-29T00:00:00Z",
		},
		{
			name: "UTC inside the settle delay keeps yesterday out", now: "2026-11-29T01:00:00Z", zone: "UTC", lookback: 2, settle: 2 * time.Hour,
			days: "2026-11-26,2026-11-27", from: "2026-11-26T00:00:00Z", to: "2026-11-28T00:00:00Z",
		},
		{
			// 2026-11-28 20:00 UTC is already 11-29 03:00 in Jakarta (UTC+7).
			name: "project timezone ahead of UTC", now: "2026-11-28T20:00:00Z", zone: "Asia/Jakarta", lookback: 2, settle: 2 * time.Hour,
			days: "2026-11-27,2026-11-28", from: "2026-11-26T17:00:00Z", to: "2026-11-28T17:00:00Z",
		},
		{
			name: "project timezone behind UTC", now: "2026-11-29T03:00:00Z", zone: "America/Los_Angeles", lookback: 1, settle: 0,
			days: "2026-11-27", from: "2026-11-27T08:00:00Z", to: "2026-11-28T08:00:00Z",
		},
		{
			// US clocks fall back on 2026-11-01: that day is 25 hours long.
			name: "DST day", now: "2026-11-02T12:00:00Z", zone: "America/New_York", lookback: 2, settle: 2 * time.Hour,
			days: "2026-10-31,2026-11-01", from: "2026-10-31T04:00:00Z", to: "2026-11-02T05:00:00Z",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now, _ := time.Parse(time.RFC3339, tt.now)
			w := completeDays(now, mustLocation(t, tt.zone), tt.lookback, tt.settle)
			if strings.Join(w.days, ",") != tt.days || w.from.UTC().Format(time.RFC3339) != tt.from || w.to.UTC().Format(time.RFC3339) != tt.to {
				t.Fatalf("days %v from %s to %s", w.days, w.from.UTC().Format(time.RFC3339), w.to.UTC().Format(time.RFC3339))
			}
		})
	}
}

type fakeSource struct {
	names        []string
	counts       map[string]map[string]uint64
	askedEvents  []string
	askedDays    []string
	namesErr     error
	countsCalled int
}

func (f *fakeSource) EventNames(context.Context, int) ([]string, error) { return f.names, f.namesErr }

func (f *fakeSource) Counts(_ context.Context, events, days []string) (map[string]map[string]uint64, error) {
	f.countsCalled++
	f.askedEvents, f.askedDays = events, days
	return f.counts, nil
}

type fakeStore struct {
	counts   map[string]map[string]uint64
	from, to time.Time
	timezone string
	filter   filter
	written  []storedRow
	writeErr error
}

func (f *fakeStore) PathCounts(_ context.Context, _ string, from, to time.Time, timezone string, fl filter) (map[string]map[string]uint64, error) {
	f.from, f.to, f.timezone, f.filter = from, to, timezone, fl
	return f.counts, nil
}

func (f *fakeStore) WriteRows(_ context.Context, rows []storedRow) error {
	f.written = rows
	return f.writeErr
}

func testJob(t *testing.T, source *fakeSource, store *fakeStore) *job {
	t.Helper()
	return &job{
		cfg: config{
			projectID:    testProjectID,
			location:     mustLocation(t, "Asia/Jakarta"),
			lookbackDays: 3,
			settle:       2 * time.Hour,
			maxEvents:    255,
			filter:       filter{excludeEvents: map[string]bool{"Debug Ping": true}},
		},
		source: source,
		store:  store,
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// TestRunGolden pins every row for a small fixture: matching counts, a 3%
// day, a Mixpanel-only name, a Path-only name, reserved and excluded names.
func TestRunGolden(t *testing.T) {
	source := &fakeSource{
		names: []string{"Order Created", "App Opened", "Order Placed", "$identify", "Debug Ping"},
		counts: map[string]map[string]uint64{
			"Order Created": {"2026-11-26": 100, "2026-11-27": 200, "2026-11-28": 300},
			"App Opened":    {"2026-11-26": 1000, "2026-11-27": 1000, "2026-11-28": 1000},
			"Order Placed":  {"2026-11-28": 40},
		},
	}
	store := &fakeStore{counts: map[string]map[string]uint64{
		"Order Created": {"2026-11-26": 100, "2026-11-27": 199, "2026-11-28": 300},
		"App Opened":    {"2026-11-26": 1000, "2026-11-27": 1030, "2026-11-28": 995},
		"order_created": {"2026-11-27": 12},
		"Debug Ping":    {"2026-11-27": 5},
	}}
	now := time.Date(2026, 11, 28, 20, 30, 0, 0, time.UTC) // 03:30 in Jakarta
	result, err := testJob(t, source, store).run(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}
	if result.String() != "3 days × 4 events = 12 rows" {
		t.Fatalf("result %s", result)
	}
	if store.timezone != "Asia/Jakarta" || !store.from.Equal(time.Date(2026, 11, 25, 17, 0, 0, 0, time.UTC)) ||
		!store.to.Equal(time.Date(2026, 11, 28, 17, 0, 0, 0, time.UTC)) {
		t.Fatalf("Path window %s – %s in %s", store.from, store.to, store.timezone)
	}
	if strings.Join(source.askedEvents, ",") != "App Opened,Order Created,Order Placed,order_created" ||
		strings.Join(source.askedDays, ",") != "2026-11-26,2026-11-27,2026-11-28" {
		t.Fatalf("asked Mixpanel for %v on %v", source.askedEvents, source.askedDays)
	}
	assertGolden(t, "run_rows.json", store.written)
}

func TestRunStopsOnErrors(t *testing.T) {
	source := &fakeSource{namesErr: errors.New("HTTP 401")}
	store := &fakeStore{}
	if _, err := testJob(t, source, store).run(t.Context(), time.Now()); err == nil || store.written != nil || source.countsCalled != 0 {
		t.Fatalf("err %v, wrote %d rows", err, len(store.written))
	}
	source = &fakeSource{names: []string{"A"}, counts: map[string]map[string]uint64{}}
	store = &fakeStore{writeErr: errors.New("insert failed")}
	if _, err := testJob(t, source, store).run(t.Context(), time.Now()); err == nil {
		t.Fatal("write error was ignored")
	}
}

func TestEventSetCapsPathNamesInSegmentationMode(t *testing.T) {
	j := testJob(t, &fakeSource{}, &fakeStore{})
	j.cfg.mixpanelWhere = `properties["x"] == "y"`
	j.cfg.maxEvents = 2
	path := map[string]map[string]uint64{
		"p1": {"d": 10}, "p2": {"d": 30}, "p3": {"d": 20}, "m1": {"d": 99}, "$tap": {"d": 1000},
	}
	got := j.eventSet([]string{"m1", "m2", "m3"}, path)
	// Mixpanel's first two names, then the two busiest Path-only names.
	if strings.Join(got, ",") != "m1,m2,p2,p3" {
		t.Fatalf("event set %v", got)
	}
}

func TestNextRun(t *testing.T) {
	jakarta := mustLocation(t, "Asia/Jakarta")
	tests := []struct{ now, want string }{
		{"2026-11-28T19:59:00Z", "2026-11-28T20:00:00Z"}, // 02:59 → 03:00 same local day
		{"2026-11-28T20:00:00Z", "2026-11-29T20:00:00Z"}, // exactly 03:00 → tomorrow
		{"2026-11-28T21:00:00Z", "2026-11-29T20:00:00Z"},
	}
	for _, tt := range tests {
		now, _ := time.Parse(time.RFC3339, tt.now)
		if got := nextRun(now, jakarta, 3, 0).UTC().Format(time.RFC3339); got != tt.want {
			t.Errorf("nextRun(%s) = %s, want %s", tt.now, got, tt.want)
		}
	}
}

func TestLoopRetriesFailedRunsHourly(t *testing.T) {
	source := &fakeSource{namesErr: errors.New("HTTP 503")}
	j := testJob(t, source, &fakeStore{})
	j.cfg.runAtHour = 3
	clock := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC) // 19:00 Jakarta
	var waits []time.Duration
	ctx, cancel := context.WithCancel(t.Context())
	sleep := func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		clock = clock.Add(d)
		if len(waits) == 2 {
			source.namesErr = nil
			source.names = []string{}
		}
		if len(waits) == 3 {
			cancel()
			return context.Canceled
		}
		return nil
	}
	if err := j.loop(ctx, func() time.Time { return clock }, sleep); err != nil {
		t.Fatal(err)
	}
	// Failed at 19:00 and 20:00 → retry after an hour; succeeded at 21:00 →
	// wait for 03:00 Jakarta.
	want := []time.Duration{time.Hour, time.Hour, 6 * time.Hour}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits %v, want %v", waits, want)
		}
	}
}

func TestRunLoggedNeverLogsSecrets(t *testing.T) {
	var logs bytes.Buffer
	j := testJob(t, &fakeSource{namesErr: errors.New("HTTP 401: Invalid credentials")}, &fakeStore{})
	j.cfg.mixpanelSecret = testMixpanelSecret
	j.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	j.logger.Info("parity configured", "config", j.cfg.String())
	_ = j.runLogged(t.Context(), time.Now())
	if strings.Contains(logs.String(), testMixpanelSecret) || !strings.Contains(logs.String(), "parity run failed") {
		t.Fatalf("logs: %s", logs.String())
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
