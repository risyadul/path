package main

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/replaywire"
	"github.com/risyadul/path/server/internal/s3"
)

// blockingObjects is an object store whose PUTs hang until release closes,
// like SeaweedFS under load.
type blockingObjects struct {
	inPut   atomic.Int32
	release chan struct{}
}

func (b *blockingObjects) PutIfAbsent(ctx context.Context, _ string, _ []byte, _, _ string, _ map[string]string) error {
	b.inPut.Add(1)
	select {
	case <-b.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (b *blockingObjects) Head(context.Context, string) (map[string]string, error) {
	return nil, s3.ErrNotFound
}

// largeReplayChunk decodes to almost 1 MiB of incompressible frames.
func largeReplayChunk(t testing.TB, seed uint64) []byte {
	random := rand.New(rand.NewPCG(seed, 7))
	return gzipChunk(t, replaywire.Encode(replayChunk(func(c *replaywire.Chunk) {
		for range 2 {
			image := make([]byte, replaywire.MaxImageBytes-8<<10)
			for i := range image {
				image[i] = byte(random.Uint32())
			}
			c.Records = append(c.Records, replaywire.Record{TMs: startMs, Kind: replaywire.KindFrame,
				Frame: &replaywire.Frame{Image: image, Format: replaywire.ImageFormatJPEG, WidthPx: 1, HeightPx: 1, PxPerDp: 1}})
		}
	})))
}

func fromIP(r *http.Request, n int) *http.Request {
	r.RemoteAddr = fmt.Sprintf("10.1.%d.%d:40000", n/250, n%250+1)
	return r
}

// Replays waiting on slow object storage must not hold the memory large
// event batches need (review finding: 10 of 12 large batches got 429).
func TestSlowReplayStorageDoesNotStarveLargeBatches(t *testing.T) {
	objects := &blockingObjects{release: make(chan struct{})}
	deps := testDeps(nil, nil)
	deps.settings = staticSettings(map[string]projectSettings{testProject: replayOn})
	deps.objects, deps.replayIndex = objects, &fakeReplayIndex{}
	handler := newHandler(deps)

	const replays = 20
	var done atomic.Int32
	var wg sync.WaitGroup
	statuses := make([]int, replays)
	for i := range replays {
		wire := largeReplayChunk(t, uint64(i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer done.Add(1)
			statuses[i] = serve(handler, fromIP(replayRequest(wire, testKey), i)).Code
		}()
	}
	defer func() {
		close(objects.release)
		wg.Wait()
	}()
	// Wait until every replay is either stuck in a PUT or has its answer.
	deadline := time.Now().Add(10 * time.Second)
	for int(objects.inPut.Load()+done.Load()) < replays {
		if time.Now().After(deadline) {
			t.Fatalf("replays did not settle: %d in PUT, %d done", objects.inPut.Load(), done.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}

	payload := envelope(event(eventID))
	body := payload + strings.Repeat(" ", maxBatchBytes-100_000-len(payload))
	const batches = 6
	codes := make([]int, batches)
	var batchGroup sync.WaitGroup
	for i := range batches {
		batchGroup.Add(1)
		go func() {
			defer batchGroup.Done()
			request := fromIP(batchRequest(body), 500+i)
			codes[i] = serve(handler, request).Code
		}()
	}
	batchGroup.Wait()
	for i, code := range codes {
		if code != http.StatusOK {
			t.Fatalf("large batch %d got HTTP %d while %d replays waited on storage (replay statuses %v)",
				i, code, objects.inPut.Load(), statuses)
		}
	}
}

// A replay that cannot get a PUT slot is turned away before its body is read.
func TestReplayWaitsForAPutSlotBeforeReadingTheBody(t *testing.T) {
	objects := &blockingObjects{release: make(chan struct{})}
	deps := testDeps(nil, nil)
	deps.settings = staticSettings(map[string]projectSettings{testProject: replayOn})
	deps.objects, deps.replayIndex = objects, &fakeReplayIndex{}
	handler := newHandler(deps)
	wire := gzipChunk(t, replaywire.Encode(replayChunk(nil)))

	var wg sync.WaitGroup
	defer func() {
		close(objects.release)
		wg.Wait()
	}()
	for i := range defaultMaxReplayPuts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			serve(handler, fromIP(replayRequest(wire, testKey), i))
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for objects.inPut.Load() < defaultMaxReplayPuts {
		if time.Now().After(deadline) {
			t.Fatalf("only %d PUTs started", objects.inPut.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}

	body := &readTracker{data: wire}
	request := fromIP(replayRequest(wire, testKey), 300)
	request.Body = body
	start := time.Now()
	recorder := serve(handler, request)
	if recorder.Code != http.StatusServiceUnavailable || recorder.Header().Get("Retry-After") == "" || checkErrorBody(t, recorder) != "unavailable" {
		t.Fatalf("HTTP %d %s", recorder.Code, recorder.Body.String())
	}
	if body.reads.Load() != 0 {
		t.Fatal("the body was read while no PUT slot was free")
	}
	if elapsed := time.Since(start); elapsed > 2*replaySlotWait {
		t.Fatalf("waited %s for a slot", elapsed)
	}
}

type readTracker struct {
	data  []byte
	reads atomic.Int32
}

func (r *readTracker) Read(p []byte) (int, error) {
	r.reads.Add(1)
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func (r *readTracker) Close() error { return nil }

func batchRequest(body string) *http.Request {
	request := httptest.NewRequest("POST", "/v1/batch", strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+testKey)
	return request
}
