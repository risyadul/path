package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/clickhouse"
)

// slowClickHouse accepts inserts but holds each one until release closes,
// recording peak concurrency and every connection opened.
type slowClickHouse struct {
	server      *httptest.Server
	release     chan struct{}
	active      atomic.Int32
	peak        atomic.Int32
	connections atomic.Int32
	// open and peakOpen track concurrently open connections.
	open     atomic.Int32
	peakOpen atomic.Int32
}

func newSlowClickHouse(t *testing.T) *slowClickHouse {
	t.Helper()
	slow := &slowClickHouse{release: make(chan struct{})}
	slow.server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		active := slow.active.Add(1)
		defer slow.active.Add(-1)
		for {
			peak := slow.peak.Load()
			if active <= peak || slow.peak.CompareAndSwap(peak, active) {
				break
			}
		}
		select {
		case <-slow.release:
		case <-r.Context().Done():
		}
	}))
	slow.server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			slow.connections.Add(1)
			open := slow.open.Add(1)
			for {
				peak := slow.peakOpen.Load()
				if open <= peak || slow.peakOpen.CompareAndSwap(peak, open) {
					break
				}
			}
		case http.StateClosed, http.StateHijacked:
			slow.open.Add(-1)
		}
	}
	slow.server.Start()
	t.Cleanup(slow.server.Close)
	return slow
}

func (s *slowClickHouse) client(t *testing.T, maxConns int) *clickhouse.Client {
	t.Helper()
	origin, err := clickhouse.ParseOrigin(s.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := clickhouse.NewClient(origin, "path_ingest", "fake-password", clickhouse.WithMaxConns(maxConns))
	t.Cleanup(client.Close)
	return client
}

func testRows(t *testing.T) batchRows {
	t.Helper()
	_, rows, _ := processEvents(batchContext{projectID: testProject, receivedAt: testNow}, []json.RawMessage{json.RawMessage(event(eventID))})
	if len(rows.events) != 1 {
		t.Fatal("fixture event was not valid")
	}
	rows.batchID = batchID
	return rows
}

func TestInsertGateBoundsConcurrentClickHouseInserts(t *testing.T) {
	const (
		slots   = 3
		batches = 40
		wait    = 200 * time.Millisecond
	)
	slow := newSlowClickHouse(t)
	store := clickHouseStore{client: slow.client(t, slots+clickHouseConnHeadroom)}
	gate := newInsertGate(store, slots, wait, newCircuitBreaker(time.Now, breakerThreshold, breakerCooldown))
	rows := testRows(t)

	errs := make(chan error, batches)
	started := time.Now()
	for range batches {
		go func() { errs <- gate.store(context.Background(), rows) }()
	}
	busy := 0
	for range batches - slots {
		if err := <-errs; !errors.Is(err, errInsertBusy) {
			t.Fatalf("waiting batch returned %v, want errInsertBusy", err)
		}
		busy++
	}
	if elapsed := time.Since(started); elapsed < wait || elapsed > wait+2*time.Second {
		t.Fatalf("waiting batches gave up after %v, want about %v", elapsed, wait)
	}
	close(slow.release)
	for range slots {
		if err := <-errs; err != nil {
			t.Fatalf("admitted insert failed: %v", err)
		}
	}
	if peak := slow.peak.Load(); peak != slots {
		t.Fatalf("ClickHouse saw %d concurrent inserts, want %d", peak, slots)
	}
	if connections := slow.connections.Load(); connections > slots {
		t.Fatalf("collector opened %d connections for %d slots", connections, slots)
	}
	t.Logf("%d of %d batches got retry after %v; peak %d inserts on %d connections",
		busy, batches, wait, slow.peak.Load(), slow.connections.Load())
}

func TestWithMaxConnsCapsConnectionsWithoutGate(t *testing.T) {
	const maxConns = 2
	slow := newSlowClickHouse(t)
	client := slow.client(t, maxConns)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	var inserts sync.WaitGroup
	for range 10 {
		inserts.Go(func() {
			client.InsertJSONEachRow(ctx, "path.events", url.Values{}, strings.NewReader("{}\n"))
		})
	}
	inserts.Wait()
	// When the deadline closes in-flight connections, queued requests may dial
	// replacements before they see the cancellation, so count connections
	// open at the same time rather than every connection ever opened.
	if open := slow.peakOpen.Load(); open > maxConns {
		t.Fatalf("client held %d connections open at once, cap %d", open, maxConns)
	}
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func TestCircuitBreakerOpensAndProbes(t *testing.T) {
	clock := &fakeClock{now: testNow}
	breaker := newCircuitBreaker(clock.Now, 3, 5*time.Second)
	fail := func() {
		t.Helper()
		admitted, probe := breaker.admit()
		if !admitted || probe {
			t.Fatalf("closed breaker admitted=%v probe=%v", admitted, probe)
		}
		breaker.record(false, false)
	}
	fail()
	fail()
	if _, open := breaker.unavailable(); open {
		t.Fatal("opened before the threshold")
	}
	breaker.record(false, true)
	fail()
	fail()
	if _, open := breaker.unavailable(); open {
		t.Fatal("a success did not reset the failure count")
	}
	fail()
	if wait, open := breaker.unavailable(); !open || wait != 5*time.Second {
		t.Fatalf("after the threshold: open=%v wait=%v", open, wait)
	}
	if admitted, _ := breaker.admit(); admitted {
		t.Fatal("open breaker admitted an insert")
	}
	clock.Advance(4500 * time.Millisecond)
	if wait, _ := breaker.unavailable(); wait != time.Second {
		t.Fatalf("Retry-After floor: got %v", wait)
	}

	clock.Advance(time.Second)
	if _, open := breaker.unavailable(); open {
		t.Fatal("half-open breaker refuses before the probe starts")
	}
	admitted, probe := breaker.admit()
	if !admitted || !probe {
		t.Fatalf("half-open breaker admitted=%v probe=%v", admitted, probe)
	}
	if again, _ := breaker.admit(); again {
		t.Fatal("a second insert ran during the probe")
	}
	if _, open := breaker.unavailable(); !open {
		t.Fatal("batches are not refused during the probe")
	}
	breaker.record(true, false)
	if wait, open := breaker.unavailable(); !open || wait != 5*time.Second {
		t.Fatalf("failed probe: open=%v wait=%v", open, wait)
	}

	clock.Advance(5 * time.Second)
	_, probe = breaker.admit()
	breaker.abandon(probe)
	admitted, probe = breaker.admit()
	if !admitted || !probe {
		t.Fatal("an abandoned probe was not returned")
	}
	breaker.record(true, true)
	if admitted, probe := breaker.admit(); !admitted || probe {
		t.Fatal("successful probe did not close the breaker")
	}
}

func TestCircuitBreakerIgnoresLateFailuresWhileOpen(t *testing.T) {
	clock := &fakeClock{now: testNow}
	breaker := newCircuitBreaker(clock.Now, 1, 5*time.Second)
	breaker.record(false, false)
	clock.Advance(4 * time.Second)
	// An insert that started before the circuit opened fails late.
	breaker.record(false, false)
	if wait, _ := breaker.unavailable(); wait != time.Second {
		t.Fatalf("late failure extended the cooldown to %v", wait)
	}
}

// switchStore fails until healthy is set.
type switchStore struct {
	healthy atomic.Bool
	calls   atomic.Int32
}

func (s *switchStore) store(context.Context, batchRows) error {
	s.calls.Add(1)
	if !s.healthy.Load() {
		return errors.New("ClickHouse insert timed out")
	}
	return nil
}

func TestBatchGets503WhileClickHouseInsertsFail(t *testing.T) {
	clock := &fakeClock{now: testNow}
	store := &switchStore{}
	deps := testDeps(nil, store)
	deps.now = clock.Now
	handler := newHandler(deps)
	post := func() *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/v1/batch", strings.NewReader(envelope(event(eventID))))
		request.Header.Set("Authorization", "Bearer "+testKey)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	for attempt := range breakerThreshold {
		response := post()
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"retry"`) {
			t.Fatalf("failure %d: HTTP %d %s", attempt+1, response.Code, response.Body.String())
		}
	}
	calls := store.calls.Load()
	response := post()
	if response.Code != http.StatusServiceUnavailable || response.Header().Get("Retry-After") != "5" ||
		checkErrorBody(t, response) != "unavailable" {
		t.Fatalf("open circuit: HTTP %d, Retry-After %q, %s", response.Code, response.Header().Get("Retry-After"), response.Body.String())
	}
	if store.calls.Load() != calls {
		t.Fatal("an open circuit still sent an insert")
	}

	store.healthy.Store(true)
	clock.Advance(breakerCooldown)
	if response := post(); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"accepted"`) {
		t.Fatalf("probe: HTTP %d %s", response.Code, response.Body.String())
	}
	if response := post(); response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"status":"accepted"`) {
		t.Fatalf("after recovery: HTTP %d %s", response.Code, response.Body.String())
	}
}

func TestFailedProbeDoesNotReopenAClosedCircuit(t *testing.T) {
	clock := &fakeClock{now: testNow}
	breaker := newCircuitBreaker(clock.Now, 3, 5*time.Second)
	for range 3 {
		breaker.record(false, false)
	}
	clock.Advance(5 * time.Second)
	_, probe := breaker.admit()
	// An insert that started before the circuit opened succeeds meanwhile.
	breaker.record(false, true)
	breaker.record(probe, false)
	if _, open := breaker.unavailable(); open {
		t.Fatal("a failed probe reopened a circuit another insert had closed")
	}
}

func TestQueuedBatchSkipsInsertWhenCircuitOpensWhileWaiting(t *testing.T) {
	release := make(chan struct{})
	blocking := storeFunc(func(context.Context, batchRows) error {
		<-release
		return errors.New("ClickHouse insert timed out")
	})
	breaker := newCircuitBreaker(time.Now, 1, time.Minute)
	gate := newInsertGate(blocking, 1, 5*time.Second, breaker)
	first := make(chan error, 1)
	go func() { first <- gate.store(context.Background(), batchRows{}) }()
	for len(gate.slots) == 0 {
		time.Sleep(time.Millisecond)
	}
	queued := make(chan error, 1)
	go func() { queued <- gate.store(context.Background(), batchRows{}) }()
	time.Sleep(20 * time.Millisecond)
	// The running insert fails and opens the circuit while the other waits.
	close(release)
	if err := <-first; err == nil {
		t.Fatal("the blocked insert succeeded")
	}
	if err := <-queued; !errors.Is(err, errCircuitOpen) {
		t.Fatalf("queued batch returned %v, want errCircuitOpen", err)
	}
}

func TestPanickingInsertReturnsTheProbe(t *testing.T) {
	clock := &fakeClock{now: testNow}
	breaker := newCircuitBreaker(clock.Now, 1, time.Second)
	breaker.record(false, false)
	clock.Advance(time.Second)
	gate := newInsertGate(storeFunc(func(context.Context, batchRows) error { panic("boom") }), 1, time.Second, breaker)
	func() {
		defer func() { recover() }()
		gate.store(context.Background(), batchRows{})
	}()
	clock.Advance(time.Second)
	if admitted, probe := breaker.admit(); !admitted || !probe {
		t.Fatal("a panicking probe left the circuit stuck half-open")
	}
}

func TestStorageUnavailableAlwaysSetsRetryAfter(t *testing.T) {
	for wait, want := range map[time.Duration]int{0: 1, time.Millisecond: 1, 1500 * time.Millisecond: 2, 5 * time.Second: 5} {
		if got := storageUnavailable(wait).retryAfter; got != want {
			t.Errorf("wait %v: Retry-After %d, want %d", wait, got, want)
		}
	}
}

type storeFunc func(context.Context, batchRows) error

func (f storeFunc) store(ctx context.Context, rows batchRows) error { return f(ctx, rows) }
