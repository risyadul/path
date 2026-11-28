package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestBatchClientLimit(t *testing.T) {
	const inFlightMax = 2
	proxy := netip.MustParseAddr("172.31.242.13")
	ip := "198.51.100.10"
	payload := envelope(event(eventID))
	handler := batchHandler([][sha256.Size]byte{sha256.Sum256([]byte(testKey))},
		newBatchBudget(defaultBatchBudget), proxy, inFlightMax)

	release := make(chan struct{})
	defer func() {
		if release != nil {
			close(release)
		}
	}()
	finished := make([]chan int, 0, inFlightMax)
	for i := range inFlightMax {
		started := make(chan struct{})
		request := httptest.NewRequest(http.MethodPost, "/v1/batch", &blockedBody{
			reader: strings.NewReader(payload), started: started, release: release,
		})
		request.ContentLength = int64(len(payload))
		request.RemoteAddr = fmt.Sprintf("%s:%d", ip, 8000+i)
		request.Header.Set("Authorization", "Bearer "+testKey)
		done := make(chan int, 1)
		finished = append(finished, done)
		go func() {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			done <- response.Code
		}()
		select {
		case <-started:
		case status := <-done:
			t.Fatalf("upload %d rejected with HTTP %d", i, status)
		case <-time.After(5 * time.Second):
			t.Fatal("request did not start reading")
		}
	}

	send := func(peer, forwarded string, want int) {
		t.Helper()
		request := httptest.NewRequest(http.MethodPost, "/v1/batch", strings.NewReader(payload))
		request.RemoteAddr = peer
		request.Header.Set("X-Forwarded-For", forwarded)
		request.Header.Set("Authorization", "Bearer "+testKey)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != want || (want == 429 && response.Header().Get("Retry-After") != "1") {
			t.Fatalf("peer %s forwarded %q: got HTTP %d with headers %v, want %d",
				peer, forwarded, response.Code, response.Header(), want)
		}
	}

	send(ip+":9000", "198.51.100.11", http.StatusTooManyRequests)
	send("[::ffff:"+ip+"]:9000", "198.51.100.11", http.StatusTooManyRequests)
	send(proxy.String()+":9000", "198.51.100.11, "+ip, http.StatusTooManyRequests)
	send(proxy.String()+":9000", "198.51.100.11", http.StatusOK)
	close(release)
	release = nil
	for _, done := range finished {
		select {
		case code := <-done:
			if code != http.StatusOK {
				t.Fatalf("admitted upload returned HTTP %d", code)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("admitted upload did not finish")
		}
	}
	send(ip+":9000", "", http.StatusOK)
}

func TestBatchAdmissionUnderSimulatedPressure(t *testing.T) {
	const attempts = 40
	payload := envelope(event(eventID))
	phone := payload + strings.Repeat(" ", (48<<10)-len(payload))
	for _, profile := range []struct {
		name           string
		waitingUploads int
		largeUploads   int
		gzipRejections int
	}{
		{name: "baseline"},
		{name: "waiting bodies", waitingUploads: 80},
		{name: "waiting bodies and large reservations", waitingUploads: 80, largeUploads: 6},
		{name: "waiting bodies, large reservations and rejected gzip", waitingUploads: 80, largeUploads: 6, gzipRejections: 4},
	} {
		t.Run(profile.name, func(t *testing.T) {
			budget := newBatchBudget(defaultBatchBudget)
			handler := batchHandler([][sha256.Size]byte{sha256.Sum256([]byte(testKey))}, budget, netip.Addr{}, defaultIPLimit)
			release := make(chan struct{})
			var requests sync.WaitGroup
			t.Cleanup(func() {
				close(release)
				requests.Wait()
			})
			nextIP := 1
			hold := func(declared, received int64) {
				t.Helper()
				started := make(chan struct{})
				tail := &blockedBody{reader: strings.NewReader(""), started: started, release: release}
				body := io.MultiReader(io.LimitReader(readFunc(func(p []byte) (int, error) {
					clear(p)
					return len(p), nil
				}), received), tail)
				request := httptest.NewRequest(http.MethodPost, "/v1/batch", body)
				request.RemoteAddr = fmt.Sprintf("192.0.2.%d:8000", nextIP)
				request.ContentLength = declared
				request.Header.Set("Authorization", "Bearer "+testKey)
				nextIP++
				done := make(chan int, 1)
				requests.Go(func() {
					response := httptest.NewRecorder()
					handler.ServeHTTP(response, request)
					done <- response.Code
				})
				select {
				case <-started:
				case status := <-done:
					t.Fatalf("fixture with %d of %d wire bytes returned HTTP %d before stalling", received, declared, status)
				case <-time.After(5 * time.Second):
					t.Fatal("fixture did not reach its pause")
				}
			}
			for range profile.largeUploads {
				hold(maxBatchBytes, budget.clientBytes)
			}
			for range profile.waitingUploads {
				hold(smallUploadLimit, 0)
			}

			unused := int64(defaultBatchBudget) - int64(profile.largeUploads)*budget.clientBytes
			if !budget.total.TryAcquire(unused) {
				t.Fatal("headers-only requests consumed body budget")
			}
			budget.total.Release(unused)

			send := func(body, encoding string, index int) *httptest.ResponseRecorder {
				request := httptest.NewRequest(http.MethodPost, "/v1/batch", strings.NewReader(body))
				request.Header.Set("Authorization", "Bearer "+testKey)
				request.Header.Set("Content-Encoding", encoding)
				request.RemoteAddr = fmt.Sprintf("203.0.113.%d:9000", index+1)
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, request)
				return response
			}
			fixture := payload + strings.Repeat(" ", gzipRatioFloor+1-len(payload))
			compressed := string(gzipBytes(t, fixture))
			rejected := 0
			for i := range attempts {
				if i < profile.gzipRejections {
					if response := send(compressed, "gzip", i); response.Code != http.StatusRequestEntityTooLarge {
						t.Fatalf("gzip limit returned HTTP %d: %s", response.Code, response.Body.String())
					}
				}
				switch response := send(phone, "identity", i); response.Code {
				case http.StatusOK:
				case http.StatusTooManyRequests:
					rejected++
				default:
					t.Fatalf("phone upload returned HTTP %d: %s", response.Code, response.Body.String())
				}
			}
			rate := float64(rejected) * 100 / attempts
			t.Logf("HTTP 429 for %d/%d simulated phone uploads (%.1f%%)", rejected, attempts, rate)
			if rate > 5 {
				t.Fatal("HTTP 429 rate exceeded 5%")
			}
		})
	}
}

func TestBatchStartRateSharesIPv6Prefix(t *testing.T) {
	clients := clientUploads{
		clients:     make(map[netip.Addr]*uploadClient),
		inFlightMax: defaultIPLimit,
		clientBytes: defaultBatchBudget / clientBudgetDivisor,
	}
	now := time.Now()
	key := clientKey(netip.MustParseAddr("2001:db8:1:2::1"))
	for i := range clientStartBurst {
		client := clients.tryAcquire(key, now)
		if client == nil {
			t.Fatalf("start %d rejected before the burst was exhausted", i+1)
		}
		clients.release(client)
	}
	samePrefix := clientKey(netip.MustParseAddr("2001:db8:1:2::2"))
	if clients.tryAcquire(samePrefix, now) != nil {
		t.Fatal("another address in the prefix bypassed the start rate")
	}
	otherPrefix := clientKey(netip.MustParseAddr("2001:db8:1:3::1"))
	client := clients.tryAcquire(otherPrefix, now)
	if client == nil {
		t.Fatal("another prefix lost capacity")
	}
	clients.release(client)
	client = clients.tryAcquire(samePrefix, now.Add(time.Second/clientStartRate))
	if client == nil {
		t.Fatal("the bucket did not refill")
	}
	clients.release(client)
}

func TestBatchClientShare(t *testing.T) {
	budget := newBatchBudget(defaultBatchBudget)
	clients := clientUploads{
		clients:     make(map[netip.Addr]*uploadClient),
		inFlightMax: defaultIPLimit,
		clientBytes: budget.clientBytes,
	}
	now := time.Now()
	key := netip.MustParseAddr("192.0.2.1")
	client := clients.tryAcquire(key, now)
	first := batchReservation{budget: budget, client: client.bytes}
	second := batchReservation{budget: budget, client: clients.tryAcquire(key, now).bytes}
	other := clients.tryAcquire(netip.MustParseAddr("192.0.2.2"), now)
	independent := batchReservation{budget: budget, client: other.bytes}
	if !first.grow(budget.clientBytes) || second.grow(1) || !independent.grow(1) {
		t.Fatal("the byte share was neither enforced nor isolated as expected")
	}
	first.release()
	if !second.grow(budget.clientBytes) {
		t.Fatal("the first request leaked the client's byte share")
	}
	second.release()
	independent.release()
}
