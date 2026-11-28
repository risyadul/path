package main

import (
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/semaphore"
)

const (
	clientBudgetDivisor = 16
	// Measured live heap per decoded byte, including the body, decoded JSON
	// values and rows (3.9x); the budget charges this multiple.
	heapBytesPerDecodedByte = 4
	clientStartRate         = 20
	clientStartBurst        = 40
	clientRetention         = 10 * time.Second
	maxTrackedClients       = 16_384
)

type batchBudget struct {
	clientBytes int64
	total       *semaphore.Weighted
	large       *semaphore.Weighted
}

func newBatchBudget(bytes int64) batchBudget {
	return batchBudget{
		clientBytes: bytes / clientBudgetDivisor,
		total:       semaphore.NewWeighted(bytes),
		// Keep one fifth available for small uploads.
		large: semaphore.NewWeighted(bytes/5*4 + bytes%5*4/5),
	}
}

type batchReservation struct {
	budget        batchBudget
	client        *semaphore.Weighted
	declaredLarge bool
	decoded       int64
	bytes         int64 // Charged bytes: decoded * heapBytesPerDecodedByte.
	largeBytes    int64
}

// grow raises the reservation to cover decoded body bytes, charged at their
// live heap cost.
func (r *batchReservation) grow(decoded int64) bool {
	decoded = max(decoded, r.decoded)
	bytes := decoded * heapBytesPerDecodedByte
	var largeBytes int64
	if r.declaredLarge || decoded > smallUploadLimit {
		largeBytes = bytes
	}
	delta := bytes - r.bytes
	if !r.client.TryAcquire(delta) {
		return false
	}
	largeDelta := largeBytes - r.largeBytes
	if !r.budget.large.TryAcquire(largeDelta) {
		r.client.Release(delta)
		return false
	}
	if !r.budget.total.TryAcquire(delta) {
		r.budget.large.Release(largeDelta)
		r.client.Release(delta)
		return false
	}
	r.decoded, r.bytes, r.largeBytes = decoded, bytes, largeBytes
	return true
}

func (r *batchReservation) release() {
	r.budget.total.Release(r.bytes)
	r.budget.large.Release(r.largeBytes)
	r.client.Release(r.bytes)
}

type uploadClient struct {
	bytes    *semaphore.Weighted
	inFlight int
	tokens   float64
	updated  time.Time
}

type clientUploads struct {
	mu          sync.Mutex
	clients     map[netip.Addr]*uploadClient
	nextSweep   time.Time
	inFlightMax int
	clientBytes int64
}

func (u *clientUploads) tryAcquire(ip netip.Addr, now time.Time) *uploadClient {
	u.mu.Lock()
	defer u.mu.Unlock()

	if !now.Before(u.nextSweep) {
		for key, client := range u.clients {
			if client.inFlight == 0 && now.Sub(client.updated) >= clientRetention {
				delete(u.clients, key)
			}
		}
		u.nextSweep = now.Add(clientRetention)
	}

	client := u.clients[ip]
	if client == nil {
		if len(u.clients) >= maxTrackedClients {
			return nil
		}
		client = &uploadClient{
			bytes: semaphore.NewWeighted(u.clientBytes), tokens: clientStartBurst, updated: now,
		}
		u.clients[ip] = client
	}
	if elapsed := now.Sub(client.updated); elapsed > 0 {
		client.tokens = min(clientStartBurst, client.tokens+elapsed.Seconds()*clientStartRate)
		client.updated = now
	}
	if client.inFlight >= u.inFlightMax || client.tokens < 1 {
		return nil
	}
	client.tokens--
	client.inFlight++
	return client
}

func (u *clientUploads) release(client *uploadClient) {
	u.mu.Lock()
	defer u.mu.Unlock()
	client.inFlight--
}

func clientKey(ip netip.Addr) netip.Addr {
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().Addr()
	}
	return ip
}

func clientIP(r *http.Request, trustedProxy netip.Addr) netip.Addr {
	peer, _ := netip.ParseAddrPort(r.RemoteAddr)
	ip := peer.Addr().Unmap()
	if trustedProxy.IsValid() && ip == trustedProxy {
		values := r.Header.Values("X-Forwarded-For")
		if len(values) > 0 {
			// The last address comes from the proxy hop closest to the collector.
			value := values[len(values)-1]
			value = value[strings.LastIndexByte(value, ',')+1:]
			if forwarded, err := netip.ParseAddr(strings.TrimSpace(value)); err == nil && forwarded.Zone() == "" {
				return forwarded.Unmap()
			}
		}
	}
	return ip
}
