package main

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	defaultMaxInserts = 32
	maxMaxInserts     = 256
	// Connections beyond the insert slots, for readiness pings.
	clickHouseConnHeadroom = 4
	// A batch waits this long for an insert slot before its events get retry.
	insertSlotWait = 2 * time.Second
	// This many consecutive failed or timed-out inserts open the circuit.
	breakerThreshold = 5
	// While open, batches get 503 for this long; then one probe insert runs.
	breakerCooldown = 5 * time.Second
)

var (
	errInsertBusy  = errors.New("all ClickHouse insert slots are busy")
	errCircuitOpen = errors.New("ClickHouse inserts are failing; circuit open")
)

// insertGate bounds concurrent ClickHouse inserts across all requests and
// stops sending inserts while they keep failing, so a stalled ClickHouse sees
// a fixed number of connections instead of one per waiting batch.
type insertGate struct {
	next    eventStore
	slots   chan struct{}
	wait    time.Duration
	breaker *circuitBreaker
}

func newInsertGate(next eventStore, slots int, wait time.Duration, breaker *circuitBreaker) *insertGate {
	return &insertGate{next: next, slots: make(chan struct{}, slots), wait: wait, breaker: breaker}
}

func (g *insertGate) store(ctx context.Context, rows batchRows) error {
	return g.run(ctx, func(ctx context.Context) error { return g.next.store(ctx, rows) })
}

// run executes one ClickHouse insert under the slot limit and circuit
// breaker. Event batches and replay index rows share both.
func (g *insertGate) run(ctx context.Context, insert func(context.Context) error) error {
	admitted, probe := g.breaker.admit()
	if !admitted {
		return errCircuitOpen
	}
	timer := time.NewTimer(g.wait)
	defer timer.Stop()
	select {
	case g.slots <- struct{}{}:
	case <-timer.C:
		g.breaker.abandon(probe)
		return errInsertBusy
	case <-ctx.Done():
		g.breaker.abandon(probe)
		return ctx.Err()
	}
	defer func() { <-g.slots }()
	// The circuit may have opened while this batch waited for a slot.
	if !probe && g.breaker.open() {
		return errCircuitOpen
	}
	ok := false
	// Deferred so a panicking insert still returns the probe.
	defer func() { g.breaker.record(probe, ok) }()
	err := insert(ctx)
	ok = err == nil
	return err
}

// circuitBreaker opens after consecutive insert failures. After the cooldown
// it admits a single probe; success closes it and failure reopens it.
type circuitBreaker struct {
	mu        sync.Mutex
	now       func() time.Time
	threshold int
	cooldown  time.Duration
	failures  int
	openUntil time.Time // Zero while closed.
	probing   bool
}

func newCircuitBreaker(now func() time.Time, threshold int, cooldown time.Duration) *circuitBreaker {
	return &circuitBreaker{now: now, threshold: threshold, cooldown: cooldown}
}

// admit reports whether an insert may run and whether it is the probe.
func (b *circuitBreaker) admit() (admitted, probe bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.openUntil.IsZero() {
		return true, false
	}
	if b.probing || b.now().Before(b.openUntil) {
		return false, false
	}
	b.probing = true
	return true, true
}

// unavailable reports, without taking the probe, whether a batch arriving now
// would be refused, and how long the client should wait.
func (b *circuitBreaker) unavailable() (time.Duration, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.openUntil.IsZero() {
		return 0, false
	}
	remaining := b.openUntil.Sub(b.now())
	if remaining <= 0 && !b.probing {
		return 0, false
	}
	return max(remaining, time.Second), true
}

// open reports whether the circuit is open or half-open.
func (b *circuitBreaker) open() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.openUntil.IsZero()
}

// abandon returns the probe when it never reached ClickHouse.
func (b *circuitBreaker) abandon(probe bool) {
	if !probe {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.probing = false
}

func (b *circuitBreaker) record(probe, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if probe {
		b.probing = false
	}
	if ok {
		b.failures, b.openUntil = 0, time.Time{}
		return
	}
	b.failures++
	// Failures of inserts that started before the circuit opened do not
	// extend the cooldown; a failed probe does, unless another insert closed
	// the circuit while the probe ran.
	if (probe && !b.openUntil.IsZero()) || (b.openUntil.IsZero() && b.failures >= b.threshold) {
		b.openUntil = b.now().Add(b.cooldown)
	}
}
