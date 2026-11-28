package main

import (
	"math"
	"sync"
	"time"
)

// tokenBucket limits events per key in memory. Keys whose buckets have refilled
// are pruned when the table is full; if it is still full, new keys are refused.
type tokenBucket struct {
	mu        sync.Mutex
	burst     float64
	perSecond float64
	maxKeys   int
	now       func() time.Time
	buckets   map[string]*bucketState
}

type bucketState struct {
	tokens  float64
	updated time.Time
}

func newTokenBucket(burst int, every time.Duration, maxKeys int, now func() time.Time) *tokenBucket {
	return &tokenBucket{
		burst:     float64(burst),
		perSecond: 1 / every.Seconds(),
		maxKeys:   maxKeys,
		now:       now,
		buckets:   make(map[string]*bucketState),
	}
}

// take consumes one token. It returns false and the wait until a token is
// available when the bucket is empty.
func (b *tokenBucket) take(key string) (bool, time.Duration) {
	return b.use(key, true)
}

// check reports whether a token is available without consuming it.
func (b *tokenBucket) check(key string) (bool, time.Duration) {
	return b.use(key, false)
}

func (b *tokenBucket) use(key string, consume bool) (bool, time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	state, ok := b.buckets[key]
	if !ok {
		if !consume {
			return true, 0
		}
		if !b.makeRoom(now) {
			return false, b.wait(0)
		}
		state = &bucketState{tokens: b.burst, updated: now}
		b.buckets[key] = state
	}
	b.refill(state, now)
	if state.tokens < 1 {
		return false, b.wait(state.tokens)
	}
	if consume {
		state.tokens--
	}
	return true, 0
}

func (b *tokenBucket) refill(state *bucketState, now time.Time) {
	elapsed := now.Sub(state.updated).Seconds()
	if elapsed > 0 {
		state.tokens = math.Min(b.burst, state.tokens+elapsed*b.perSecond)
		state.updated = now
	}
}

func (b *tokenBucket) wait(tokens float64) time.Duration {
	// The epsilon keeps float error from rounding an exact wait up a second.
	seconds := math.Ceil((1-tokens)/b.perSecond - 1e-9)
	return time.Duration(seconds) * time.Second
}

func (b *tokenBucket) makeRoom(now time.Time) bool {
	if len(b.buckets) < b.maxKeys {
		return true
	}
	for key, state := range b.buckets {
		b.refill(state, now)
		if state.tokens >= b.burst {
			delete(b.buckets, key)
		}
	}
	return len(b.buckets) < b.maxKeys
}

// loginLimiter applies a per-IP limit to every attempt and a per-email limit
// to failed attempts only, so a correct password is not blocked by retries
// from other addresses until the account's failure budget is spent.
type loginLimiter struct {
	ip    *tokenBucket
	email *tokenBucket
}

const (
	loginIPBurst        = 10
	loginIPEvery        = 6 * time.Second
	loginEmailBurst     = 5
	loginEmailEvery     = time.Minute
	loginLimiterMaxKeys = 10_000
)

func newLoginLimiter(now func() time.Time) *loginLimiter {
	return &loginLimiter{
		ip:    newTokenBucket(loginIPBurst, loginIPEvery, loginLimiterMaxKeys, now),
		email: newTokenBucket(loginEmailBurst, loginEmailEvery, loginLimiterMaxKeys, now),
	}
}

func (l *loginLimiter) allow(ip, email string) (bool, time.Duration) {
	if ok, wait := l.ip.take(ip); !ok {
		return false, wait
	}
	return l.email.check(email)
}

func (l *loginLimiter) failed(email string) {
	l.email.take(email)
}
