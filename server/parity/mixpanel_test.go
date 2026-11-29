package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	testMixpanelUser   = "parity-sa.123.mp-service-account"
	testMixpanelSecret = "s3cr3t-never-logged-9f8e7d"
)

// fakeMixpanel records requests and answers from handler.
type fakeMixpanel struct {
	mu       sync.Mutex
	requests []*http.Request
	handler  func(w http.ResponseWriter, r *http.Request, n int)
}

func (f *fakeMixpanel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests = append(f.requests, r)
	n := len(f.requests)
	f.mu.Unlock()
	f.handler(w, r, n)
}

type recordedSleeps struct {
	mu     sync.Mutex
	delays []time.Duration
}

func (s *recordedSleeps) sleep(_ context.Context, d time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.delays = append(s.delays, d)
	return nil
}

func newTestClient(t *testing.T, fake *fakeMixpanel, where string) (*mixpanelClient, *recordedSleeps, *bytes.Buffer) {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	var logs bytes.Buffer
	sleeps := &recordedSleeps{}
	cfg := config{
		mixpanelBase:        server.URL + "/api/query",
		mixpanelProjectID:   "424242",
		mixpanelWorkspaceID: "77",
		mixpanelUser:        testMixpanelUser,
		mixpanelSecret:      testMixpanelSecret,
		mixpanelWhere:       where,
		queriesPerHour:      60,
	}
	client := newMixpanelClient(cfg, slog.New(slog.NewTextHandler(&logs, nil)))
	client.sleep = sleeps.sleep
	return client, sleeps, &logs
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(value)
}

func eventsBody(values map[string]map[string]int, days []string) map[string]any {
	return map[string]any{"data": map[string]any{"series": days, "values": values}, "legend_size": len(values)}
}

func TestMixpanelAuthAndEventNames(t *testing.T) {
	fake := &fakeMixpanel{handler: func(w http.ResponseWriter, r *http.Request, _ int) {
		writeJSON(w, []string{"Order Created", "App Opened"})
	}}
	client, _, _ := newTestClient(t, fake, "")
	names, err := client.EventNames(t.Context(), 255)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "Order Created,App Opened" {
		t.Fatalf("names = %v", names)
	}
	r := fake.requests[0]
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte(testMixpanelUser+":"+testMixpanelSecret))
	if got := r.Header.Get("Authorization"); got != wantAuth {
		t.Fatalf("Authorization = %q", got)
	}
	q := r.URL.Query()
	if r.URL.Path != "/api/query/events/names" || q.Get("project_id") != "424242" || q.Get("workspace_id") != "77" ||
		q.Get("type") != "general" || q.Get("limit") != "255" {
		t.Fatalf("request %s?%s", r.URL.Path, r.URL.RawQuery)
	}
	if strings.Contains(r.URL.RawQuery, testMixpanelSecret) {
		t.Fatal("secret in the query string")
	}
}

func TestMixpanelCountsChunksEvents(t *testing.T) {
	days := []string{"2026-11-27", "2026-11-28"}
	var events []string
	for i := range 120 {
		events = append(events, fmt.Sprintf("event %03d", i))
	}
	fake := &fakeMixpanel{handler: func(w http.ResponseWriter, r *http.Request, _ int) {
		var asked []string
		if err := json.Unmarshal([]byte(r.URL.Query().Get("event")), &asked); err != nil {
			http.Error(w, `{"error":"bad event"}`, http.StatusBadRequest)
			return
		}
		values := map[string]map[string]int{}
		for i, name := range asked {
			if i%10 == 9 {
				continue // Mixpanel leaves out events without data.
			}
			values[name] = map[string]int{"2026-11-27": len(name), "2026-11-28": 2 * len(name)}
		}
		writeJSON(w, eventsBody(values, days))
	}}
	client, _, _ := newTestClient(t, fake, "")
	counts, err := client.Counts(t.Context(), events, days)
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.requests) != 3 {
		t.Fatalf("%d requests, want 3 chunks of at most %d", len(fake.requests), maxEventsPerRequest)
	}
	for _, r := range fake.requests {
		q := r.URL.Query()
		if r.URL.Path != "/api/query/events" || q.Get("type") != "general" || q.Get("unit") != "day" ||
			q.Get("from_date") != "2026-11-27" || q.Get("to_date") != "2026-11-28" {
			t.Fatalf("request %s?%s", r.URL.Path, r.URL.RawQuery)
		}
	}
	if got := counts["event 000"]["2026-11-28"]; got != 18 {
		t.Fatalf("event 000 on 11-28 = %d", got)
	}
	if _, ok := counts["event 009"]; ok {
		t.Fatal("event without data got counts")
	}
	if len(counts) != 108 {
		t.Fatalf("%d events with counts, want 108", len(counts))
	}
}

func TestChunkEventsBoundsURLSize(t *testing.T) {
	long := strings.Repeat("é", 200) // 1,200 escaped bytes each
	chunks := chunkEvents([]string{long, long, long, long, "short"})
	if len(chunks) != 2 || len(chunks[0]) != 3 || len(chunks[1]) != 2 {
		t.Fatalf("chunk sizes %d", len(chunks))
	}
	if chunkEvents(nil) != nil {
		t.Fatal("empty input made chunks")
	}
}

func TestMixpanelRetriesRateLimit(t *testing.T) {
	retryAt := time.Now().Add(90 * time.Second).UTC().Format(http.TimeFormat)
	fake := &fakeMixpanel{handler: func(w http.ResponseWriter, r *http.Request, n int) {
		switch n {
		case 1:
			w.Header().Set("Retry-After", "7")
			http.Error(w, `{"error":"rate limited"}`, http.StatusTooManyRequests)
		case 2:
			http.Error(w, `{"error":"rate limited"}`, http.StatusTooManyRequests) // no Retry-After
		case 3:
			w.Header().Set("Retry-After", retryAt)
			http.Error(w, "upstream", http.StatusBadGateway)
		default:
			writeJSON(w, []string{"ok"})
		}
	}}
	client, sleeps, logs := newTestClient(t, fake, "")
	names, err := client.EventNames(t.Context(), 10)
	if err != nil || len(names) != 1 {
		t.Fatalf("names %v, err %v", names, err)
	}
	if len(sleeps.delays) != 3 || sleeps.delays[0] != 7*time.Second || sleeps.delays[1] != 10*time.Second ||
		sleeps.delays[2] < 80*time.Second || sleeps.delays[2] > 90*time.Second {
		t.Fatalf("delays %v, want 7s (Retry-After), 10s (backoff), ~90s (HTTP date)", sleeps.delays)
	}
	if strings.Contains(logs.String(), testMixpanelSecret) || strings.Contains(logs.String(), base64.StdEncoding.EncodeToString([]byte(testMixpanelUser+":"+testMixpanelSecret))) {
		t.Fatal("logs contain the service account secret")
	}
	if !strings.Contains(logs.String(), "HTTP 429: rate limited") {
		t.Fatalf("logs do not explain the retry: %s", logs.String())
	}
}

func TestMixpanelGivesUp(t *testing.T) {
	fake := &fakeMixpanel{handler: func(w http.ResponseWriter, _ *http.Request, _ int) {
		http.Error(w, `{"error":"slow down"}`, http.StatusTooManyRequests)
	}}
	client, sleeps, _ := newTestClient(t, fake, "")
	_, err := client.EventNames(t.Context(), 10)
	if err == nil || !strings.Contains(err.Error(), "gave up after 6 attempts") || len(fake.requests) != mixpanelMaxAttempts {
		t.Fatalf("err %v after %d requests", err, len(fake.requests))
	}
	want := []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second}
	if fmt.Sprint(sleeps.delays) != fmt.Sprint(want) {
		t.Fatalf("delays %v, want %v", sleeps.delays, want)
	}
}

func TestMixpanelDoesNotRetryClientErrors(t *testing.T) {
	fake := &fakeMixpanel{handler: func(w http.ResponseWriter, _ *http.Request, _ int) {
		http.Error(w, `{"error":"Invalid credentials `+testMixpanelUser+`"}`, http.StatusUnauthorized)
	}}
	client, sleeps, _ := newTestClient(t, fake, "")
	_, err := client.EventNames(t.Context(), 10)
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") || len(fake.requests) != 1 || len(sleeps.delays) != 0 {
		t.Fatalf("err %v after %d requests", err, len(fake.requests))
	}
	if strings.Contains(err.Error(), testMixpanelSecret) {
		t.Fatal("error contains the secret")
	}
}

func TestMixpanelDoesNotFollowRedirects(t *testing.T) {
	var followed bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { followed = true }))
	defer other.Close()
	fake := &fakeMixpanel{handler: func(w http.ResponseWriter, r *http.Request, _ int) {
		http.Redirect(w, r, other.URL, http.StatusFound)
	}}
	client, _, _ := newTestClient(t, fake, "")
	if _, err := client.EventNames(t.Context(), 10); err == nil || followed {
		t.Fatalf("err %v, followed %v", err, followed)
	}
}

func TestMixpanelRejectsUnexpectedDays(t *testing.T) {
	// A response bucketed in another timezone or granularity has day keys
	// that were not requested.
	fake := &fakeMixpanel{handler: func(w http.ResponseWriter, _ *http.Request, _ int) {
		writeJSON(w, eventsBody(map[string]map[string]int{"A": {"2026-11-26": 3, "2026-11-27": 4}}, nil))
	}}
	client, _, _ := newTestClient(t, fake, "")
	_, err := client.Counts(t.Context(), []string{"A"}, []string{"2026-11-27"})
	if err == nil || !strings.Contains(err.Error(), `unexpected day "2026-11-26"`) {
		t.Fatalf("err = %v", err)
	}
}

func TestMixpanelSegmentationMode(t *testing.T) {
	const where = `properties["$app_version_string"] == "3.9.0"`
	days := []string{"2026-11-28"}
	fake := &fakeMixpanel{handler: func(w http.ResponseWriter, r *http.Request, _ int) {
		event := r.URL.Query().Get("event")
		writeJSON(w, eventsBody(map[string]map[string]int{event: {"2026-11-28": len(event)}}, days))
	}}
	client, _, _ := newTestClient(t, fake, where)
	counts, err := client.Counts(t.Context(), []string{"A", "BB"}, days)
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.requests) != 2 || counts["BB"]["2026-11-28"] != 2 {
		t.Fatalf("%d requests, counts %v", len(fake.requests), counts)
	}
	q := fake.requests[0].URL.Query()
	if fake.requests[0].URL.Path != "/api/query/segmentation" || q.Get("where") != where || q.Get("event") != "A" {
		t.Fatalf("request %s?%s", fake.requests[0].URL.Path, fake.requests[0].URL.RawQuery)
	}
}

func TestHourlyLimiter(t *testing.T) {
	clock := time.Date(2026, 11, 29, 3, 0, 0, 0, time.UTC)
	limiter := newHourlyLimiter(3, func() time.Time { return clock })
	var waited []time.Duration
	sleep := func(_ context.Context, d time.Duration) error {
		waited = append(waited, d)
		clock = clock.Add(d)
		return nil
	}
	for i := range 3 {
		if err := limiter.wait(t.Context(), sleep); err != nil {
			t.Fatal(err)
		}
		clock = clock.Add(time.Duration(i+1) * time.Minute)
	}
	// Calls at 0, 1 and 3 minutes; now is 6 minutes. The fourth waits until
	// the first call is an hour old.
	if err := limiter.wait(t.Context(), sleep); err != nil {
		t.Fatal(err)
	}
	if len(waited) != 1 || waited[0] != 54*time.Minute {
		t.Fatalf("waited %v, want [54m]", waited)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := limiter.wait(ctx, sleepContext); err == nil {
		t.Fatal("wait ignored a cancelled context")
	}
}

func TestParseRetryAfter(t *testing.T) {
	now := time.Date(2026, 11, 29, 3, 0, 0, 0, time.UTC)
	tests := map[string]time.Duration{
		"":                              0,
		"12":                            12 * time.Second,
		"-1":                            0,
		"soon":                          0,
		"Sun, 29 Nov 2026 03:00:30 GMT": 30 * time.Second,
		"Sun, 29 Nov 2026 02:00:00 GMT": 0,
	}
	for value, want := range tests {
		if got := parseRetryAfter(value, now); got != want {
			t.Errorf("parseRetryAfter(%q) = %v, want %v", value, got, want)
		}
	}
}
