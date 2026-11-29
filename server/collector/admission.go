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
	// Replay uploads may hold at most this fraction of the large-upload budget.
	replayBudgetDivisor = 4
)

type batchBudget struct {
	clientBytes int64
	total       *semaphore.Weighted
	large       *semaphore.Weighted
	// replay caps what replay uploads hold, so replays waiting on slow
	// object storage cannot take the memory large event batches need.
	replay *semaphore.Weighted
}

func newBatchBudget(bytes int64) batchBudget {
	// Keep one fifth available for small uploads.
	large := bytes/5*4 + bytes%5*4/5
	return batchBudget{
		clientBytes: bytes / clientBudgetDivisor,
		total:       semaphore.NewWeighted(bytes),
		large:       semaphore.NewWeighted(large),
		replay:      semaphore.NewWeighted(large / replayBudgetDivisor),
	}
}

type batchReservation struct {
	budget        batchBudget
	client        *semaphore.Weighted
	declaredLarge bool
	// replay charges the budget's replay share as well.
	replay     bool
	decoded    int64
	bytes      int64 // Charged bytes: decoded * heapBytesPerDecodedByte, or the exact bytes after shrink.
	largeBytes int64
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
	if r.replay && !r.budget.replay.TryAcquire(delta) {
		r.budget.large.Release(largeDelta)
		r.client.Release(delta)
		return false
	}
	if !r.budget.total.TryAcquire(delta) {
		if r.replay {
			r.budget.replay.Release(delta)
		}
		r.budget.large.Release(largeDelta)
		r.client.Release(delta)
		return false
	}
	r.decoded, r.bytes, r.largeBytes = decoded, bytes, largeBytes
	return true
}

// shrink lowers the charge to bytes of live heap, for a request that has
// dropped its decoded data and keeps only a buffer of that size.
func (r *batchReservation) shrink(bytes int64) {
	if bytes >= r.bytes {
		return
	}
	delta := r.bytes - bytes
	largeBytes := min(r.largeBytes, bytes)
	r.budget.total.Release(delta)
	r.budget.large.Release(r.largeBytes - largeBytes)
	if r.replay {
		r.budget.replay.Release(delta)
	}
	r.client.Release(delta)
	r.bytes, r.largeBytes = bytes, largeBytes
	r.decoded = (bytes + heapBytesPerDecodedByte - 1) / heapBytesPerDecodedByte
}

func (r *batchReservation) release() {
	r.budget.total.Release(r.bytes)
	r.budget.large.Release(r.largeBytes)
	if r.replay {
		r.budget.replay.Release(r.bytes)
	}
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
