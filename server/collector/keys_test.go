package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWriteKeyCacheFailsClosedUntilLoaded(t *testing.T) {
	deps := testDeps(func(context.Context) error { return nil }, nil)
	deps.keys = newWriteKeyCache()
	handler := newHandler(deps)

	request := httptest.NewRequest(http.MethodPost, "/v1/batch", strings.NewReader(envelope(event(eventID))))
	request.Header.Set("Authorization", "Bearer "+testKey)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable || recorder.Header().Get("Retry-After") == "" ||
		checkErrorBody(t, recorder) != "unavailable" {
		t.Fatalf("got HTTP %d %s", recorder.Code, recorder.Body.String())
	}
	ready := httptest.NewRecorder()
	handler.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if ready.Code != http.StatusServiceUnavailable {
		t.Fatalf("readiness returned HTTP %d before keys loaded", ready.Code)
	}

	deps.keys.store(map[keyDigest]string{sha256.Sum256([]byte(testKey)): testProject})
	ready = httptest.NewRecorder()
	handler.ServeHTTP(ready, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if ready.Code != http.StatusOK {
		t.Fatalf("readiness returned HTTP %d after keys loaded", ready.Code)
	}
}

func TestWriteKeyRefreshKeepsLastGoodSnapshot(t *testing.T) {
	cache := newWriteKeyCache()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	fail := func(context.Context) (map[keyDigest]string, error) { return nil, errors.New("Postgres down") }
	load := func(ctx context.Context) (map[keyDigest]string, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("key load has no deadline")
		}
		return map[keyDigest]string{sha256.Sum256([]byte(testKey)): testProject}, nil
	}

	if wait := cache.refreshOnce(context.Background(), logger, fail); wait != keyRetryInterval || cache.loaded() {
		t.Fatalf("first failure waited %v, loaded %v", wait, cache.loaded())
	}
	if wait := cache.refreshOnce(context.Background(), logger, load); wait != keyRefreshInterval {
		t.Fatalf("successful load waited %v", wait)
	}
	if wait := cache.refreshOnce(context.Background(), logger, fail); wait != keyRefreshInterval {
		t.Fatalf("failure after load waited %v", wait)
	}
	if project, ok, loaded := cache.project(testKey); !ok || !loaded || project != testProject {
		t.Fatalf("got %q, %v, %v after a failed refresh", project, ok, loaded)
	}
	if _, ok, _ := cache.project(testKey2); ok {
		t.Fatal("unknown key was accepted")
	}
}

func TestWriteKeyRefreshStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		newWriteKeyCache().refresh(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), func(context.Context) (map[keyDigest]string, error) {
			return map[keyDigest]string{}, nil
		})
	}()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("refresh loop ignored cancellation")
	}
}

func TestStaticKeysRevocationTakesEffectOnStore(t *testing.T) {
	cache := testKeys()
	cache.store(map[keyDigest]string{sha256.Sum256([]byte(testKey2)): testProject2})
	if _, ok, _ := cache.project(testKey); ok {
		t.Fatal("revoked key still authorized after refresh")
	}
	if project, ok, _ := cache.project(testKey2); !ok || project != testProject2 {
		t.Fatal("remaining key lost")
	}
}

func TestStaleWriteKeysFailClosed(t *testing.T) {
	clock := &fakeClock{now: testNow}
	cache := newWriteKeyCache()
	cache.now = clock.Now
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	load := func(context.Context) (map[keyDigest]string, error) {
		return map[keyDigest]string{sha256.Sum256([]byte(testKey)): testProject}, nil
	}
	fail := func(context.Context) (map[keyDigest]string, error) { return nil, errors.New("Postgres down") }
	cache.refreshOnce(context.Background(), logger, load)

	clock.Advance(maxKeySnapshotAge - 20*time.Second)
	if wait := cache.refreshOnce(context.Background(), logger, fail); wait != 20*time.Second {
		t.Fatalf("refresh 20s before the age limit waited %v, want 20s", wait)
	}
	clock.Advance(20 * time.Second)
	if wait := cache.refreshOnce(context.Background(), logger, fail); wait != keyRetryInterval {
		t.Fatalf("refresh at the age limit waited %v, want %v", wait, keyRetryInterval)
	}
	if project, ok, loaded := cache.project(testKey); !loaded || !ok || project != testProject {
		t.Fatal("a snapshot at the age limit stopped authorizing")
	}

	clock.Advance(time.Millisecond)
	if wait := cache.refreshOnce(context.Background(), logger, fail); wait != keyRetryInterval {
		t.Fatalf("stale snapshot retried after %v, want %v", wait, keyRetryInterval)
	}
	if _, _, loaded := cache.project(testKey); loaded || cache.loaded() {
		t.Fatal("a stale snapshot still authorizes requests")
	}
	deps := testDeps(func(context.Context) error { return nil }, nil)
	deps.keys = cache
	request := httptest.NewRequest(http.MethodPost, "/v1/batch", strings.NewReader(envelope(event(eventID))))
	request.Header.Set("Authorization", "Bearer "+testKey)
	recorder := httptest.NewRecorder()
	newHandler(deps).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable || checkErrorBody(t, recorder) != "unavailable" {
		t.Fatalf("stale keys: HTTP %d %s", recorder.Code, recorder.Body.String())
	}

	cache.refreshOnce(context.Background(), logger, load)
	if _, ok, loaded := cache.project(testKey); !loaded || !ok {
		t.Fatal("a fresh load did not restore authorization")
	}
}
