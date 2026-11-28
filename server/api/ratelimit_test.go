package main

import (
	"fmt"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func TestTokenBucketRefills(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	bucket := newTokenBucket(3, 10*time.Second, 100, clock.now)
	for i := range 3 {
		if ok, _ := bucket.take("a"); !ok {
			t.Fatalf("attempt %d refused inside the burst", i+1)
		}
	}
	ok, wait := bucket.take("a")
	if ok || wait != 10*time.Second {
		t.Fatalf("over the burst: ok %t, wait %v", ok, wait)
	}
	if ok, _ := bucket.take("b"); !ok {
		t.Fatal("another key shares the bucket")
	}
	clock.advance(4 * time.Second)
	if ok, wait := bucket.take("a"); ok || wait != 6*time.Second {
		t.Fatalf("partial refill: ok %t, wait %v", ok, wait)
	}
	clock.advance(6 * time.Second)
	if ok, _ := bucket.take("a"); !ok {
		t.Fatal("token did not refill")
	}
}

func TestTokenBucketCheckDoesNotConsume(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	bucket := newTokenBucket(1, time.Minute, 100, clock.now)
	for range 5 {
		if ok, _ := bucket.check("a"); !ok {
			t.Fatal("check consumed a token")
		}
	}
	bucket.take("a")
	if ok, _ := bucket.check("a"); ok {
		t.Fatal("check passed on an empty bucket")
	}
}

func TestTokenBucketBoundsKeys(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	bucket := newTokenBucket(2, time.Minute, 3, clock.now)
	for i := range 3 {
		bucket.take(fmt.Sprint(i))
	}
	if ok, _ := bucket.take("new"); ok {
		t.Fatal("a fourth key was admitted while every bucket is in use")
	}
	clock.advance(time.Minute)
	if ok, _ := bucket.take("new"); !ok {
		t.Fatal("refilled buckets were not pruned")
	}
	if len(bucket.buckets) != 1 {
		t.Fatalf("got %d buckets after pruning, want 1", len(bucket.buckets))
	}
}

func TestLoginLimiter(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	limiter := newLoginLimiter(clock.now)

	t.Run("per IP", func(t *testing.T) {
		for i := range loginIPBurst {
			if ok, _ := limiter.allow("192.0.2.1", fmt.Sprintf("user%d@example.com", i)); !ok {
				t.Fatalf("attempt %d refused", i+1)
			}
		}
		if ok, wait := limiter.allow("192.0.2.1", "other@example.com"); ok || wait <= 0 {
			t.Fatalf("IP over its limit: ok %t, wait %v", ok, wait)
		}
	})

	t.Run("per email counts failures only", func(t *testing.T) {
		const email = "owner@example.com"
		for i := range loginEmailBurst {
			if ok, _ := limiter.allow(fmt.Sprintf("198.51.100.%d", i), email); !ok {
				t.Fatalf("attempt %d refused", i+1)
			}
			limiter.failed(email)
		}
		if ok, _ := limiter.allow("203.0.113.9", email); ok {
			t.Fatal("email over its failure budget was allowed from a fresh IP")
		}
		clock.advance(loginEmailEvery)
		if ok, _ := limiter.allow("203.0.113.9", email); !ok {
			t.Fatal("email budget did not refill")
		}
	})
}
