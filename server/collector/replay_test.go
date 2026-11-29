package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/replaywire"
	"github.com/risyadul/path/server/internal/s3"
	"github.com/risyadul/path/server/internal/s3/s3test"
)

type fakeReplayIndex struct {
	mu   sync.Mutex
	rows []replayIndexRow
	err  error
	// extraBytes is added to every session's stored bytes.
	extraBytes uint64
}

func (f *fakeReplayIndex) storeReplay(_ context.Context, row replayIndexRow) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.rows = append(f.rows, row)
	return nil
}

// replaySession mirrors the ClickHouse lookup: the lowest stored chunk's
// anonymous ID, the session's stored bytes and this chunk's content hash.
func (f *fakeReplayIndex) replaySession(_ context.Context, projectID, sessionID string, chunkIndex uint64) (replaySession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return replaySession{}, f.err
	}
	session := replaySession{StoredBytes: f.extraBytes}
	lowest := uint64(0)
	for _, row := range f.rows {
		if row.ProjectID != projectID || row.SessionID != sessionID {
			continue
		}
		if session.FirstAnonymousID == "" || row.ChunkIndex < lowest {
			session.FirstAnonymousID, lowest = row.AnonymousID, row.ChunkIndex
		}
		session.StoredBytes += uint64(row.ByteSize)
		if row.ChunkIndex == chunkIndex {
			session.ChunkIndexed, session.ChunkSHA256 = true, row.ContentSHA256
		}
	}
	return session, nil
}

func (f *fakeReplayIndex) stored() []replayIndexRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]replayIndexRow(nil), f.rows...)
}

type replayFixture struct {
	handler http.Handler
	objects *s3test.Server
	index   *fakeReplayIndex
}

func newReplayFixture(t *testing.T, settings *settingsCache) replayFixture {
	t.Helper()
	objects := s3test.New(t)
	index := &fakeReplayIndex{}
	deps := testDeps(nil, nil)
	if settings == nil {
		settings = staticSettings(map[string]projectSettings{testProject: replayOn})
	}
	deps.settings, deps.objects, deps.replayIndex = settings, s3.New(objects.Config(), 4), index
	return replayFixture{handler: newHandler(deps), objects: objects, index: index}
}

// startMs is ten seconds before testNow.
var startMs = testNow.Add(-10 * time.Second).UnixMilli()

// replaySessionID started half an hour before testNow, on 2026-11-27.
var replaySessionID = sessionAt(testNow.Add(-30*time.Minute), 1)

// sessionAt returns a UUIDv7 whose timestamp is at; n fills the random bits.
func sessionAt(at time.Time, n int) string {
	ms := fmt.Sprintf("%012x", at.UnixMilli())
	return fmt.Sprintf("%s-%s-7000-8000-%012d", ms[:8], ms[8:], n)
}

func replayChunk(mutate func(*replaywire.Chunk)) *replaywire.Chunk {
	chunk := &replaywire.Chunk{
		SchemaVersion: 1, SessionID: replaySessionID, AnonymousID: anonymousID, ChunkIndex: 7,
		StartedAtMs: startMs, EndedAtMs: startMs + 2000,
		Context: replaywire.Context{AppVersion: "1.2.0", OSName: "Android", OSVersion: "16", DeviceModel: "Pixel 9", SDKName: "path-android", SDKVersion: "0.1.0"},
		Records: []replaywire.Record{
			{TMs: startMs, Kind: replaywire.KindViewport, Viewport: &replaywire.Viewport{WidthDp: 411, HeightDp: 914}},
			{TMs: startMs, Kind: replaywire.KindScreen, Screen: &replaywire.ScreenChange{Name: "Checkout", Seq: 3}},
			{TMs: startMs + 100, Kind: replaywire.KindFrame, Frame: &replaywire.Frame{Image: []byte("RIFF-webp"), Format: replaywire.ImageFormatWebP, WidthPx: 360, HeightPx: 800, PxPerDp: 0.876}},
			{TMs: startMs + 500, Kind: replaywire.KindTouch, Touch: replaywire.Touch{Phase: 1, XDp: 100, YDp: 200}},
			{TMs: startMs + 1500, Kind: replaywire.KindFrame, Frame: &replaywire.Frame{}},
			{TMs: startMs + 2000, Kind: replaywire.KindEvent, Event: &replaywire.EventMarker{EventID: eventID, Name: "$tap", Type: "autocapture"}},
		},
	}
	if mutate != nil {
		mutate(chunk)
	}
	return chunk
}

func gzipChunk(t testing.TB, raw []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	zip := gzip.NewWriter(&out)
	zip.Write(raw)
	if err := zip.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func replayRequest(body []byte, key string) *http.Request {
	request := httptest.NewRequest("POST", "/v1/replay", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/x-protobuf")
	request.Header.Set("Content-Encoding", "gzip")
	if key != "" {
		request.Header.Set("Authorization", "Bearer "+key)
	}
	return request
}

func TestReplayStoresChunkAndIndexRow(t *testing.T) {
	fixture := newReplayFixture(t, nil)
	raw := replaywire.Encode(replayChunk(func(c *replaywire.Chunk) { c.UserID = "user-42" }))
	wire := gzipChunk(t, raw)
	recorder := serve(fixture.handler, replayRequest(wire, testKey))
	if recorder.Code != 200 || recorder.Body.String() != `{"status":"accepted"}`+"\n" {
		t.Fatalf("got HTTP %d %q", recorder.Code, recorder.Body.String())
	}
	key := "replay/" + testProject + "/2026/11/27/" + replaySessionID + "/00000007.pb.gz"
	object, ok := fixture.objects.Object(key)
	if !ok || !bytes.Equal(object.Body, wire) || object.ContentEncoding != "gzip" || object.ContentType != "application/x-protobuf" ||
		object.Metadata["sha256"] != sha256Hex(string(raw)) {
		t.Fatalf("stored %v under %v", object.ContentType, fixture.objects.Keys())
	}
	rows := fixture.index.stored()
	if len(rows) != 1 {
		t.Fatalf("index rows %d", len(rows))
	}
	row := rows[0]
	wantPerson, _ := userPersonID(testProject, "user-42")
	if row.ObjectKey != key || row.ChunkIndex != 7 || row.PersonID != wantPerson || row.UserID == nil || *row.UserID != "user-42" ||
		row.StartedAt != "2026-11-27 23:59:51.000" || row.EndedAt != "2026-11-27 23:59:53.000" || row.ClockOffsetMs != 0 ||
		row.ExpiresAt != "2026-12-11 23:59:51" || row.FrameCount != 1 || row.SecureFrameCount != 1 || row.TouchCount != 1 ||
		row.EventCount != 1 || row.RecordCount != 6 || row.ByteSize != len(wire) || row.DeviceModel != "Pixel 9" ||
		strings.Join(row.ScreenNames, ",") != "Checkout" || strings.Join(row.FrameScreens, ",") != "Checkout" ||
		len(row.FrameRecords) != 1 || row.FrameRecords[0] != 2 || row.ContentSHA256 != sha256Hex(string(raw)) {
		t.Fatalf("row %+v", row)
	}
}

func TestReplayUploadIsIdempotent(t *testing.T) {
	fixture := newReplayFixture(t, nil)
	wire := gzipChunk(t, replaywire.Encode(replayChunk(nil)))
	for range 2 {
		if recorder := serve(fixture.handler, replayRequest(wire, testKey)); recorder.Code != 200 {
			t.Fatalf("got HTTP %d %s", recorder.Code, recorder.Body.String())
		}
	}
	rows := fixture.index.stored()
	// The resend finds its index row and stores nothing again.
	if keys := fixture.objects.Keys(); len(keys) != 1 || fixture.objects.Puts() != 1 || len(rows) != 1 {
		t.Fatalf("keys %v, puts %d, rows %d", keys, fixture.objects.Puts(), len(rows))
	}
	anonymousPerson, _ := anonymousPersonID(testProject, anonymousID)
	if rows[0].PersonID != anonymousPerson || rows[0].UserID != nil {
		t.Fatalf("anonymous identity %+v", rows[0])
	}
}

func TestReplayRejections(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	valid := gzipChunk(t, replaywire.Encode(replayChunk(nil)))
	oversized := gzipChunk(t, replaywire.Encode(replayChunk(func(c *replaywire.Chunk) {
		for range 3 {
			image := make([]byte, replaywire.MaxImageBytes)
			for i := range image {
				image[i] = byte(random.Uint32())
			}
			c.Records = append(c.Records, replaywire.Record{TMs: startMs, Kind: replaywire.KindFrame,
				Frame: &replaywire.Frame{Image: image, Format: replaywire.ImageFormatJPEG, WidthPx: 1, HeightPx: 1, PxPerDp: 1}})
		}
	})))
	// 70 KiB of zeros compresses to far less than 1/50 of its size.
	bomb := gzipChunk(t, make([]byte, 70<<10))
	sampled := sessionOutsideSample(t, 0.5)

	tests := []struct {
		name     string
		settings map[string]projectSettings
		request  func() *http.Request
		status   int
		code     string
	}{
		{"missing key", nil, func() *http.Request { return replayRequest(valid, "") }, 401, "unauthorized"},
		{"wrong key", nil, func() *http.Request { return replayRequest(valid, "wrong-key") }, 401, "unauthorized"},
		{"replay off by default", map[string]projectSettings{}, func() *http.Request { return replayRequest(valid, testKey) }, 403, "replay_disabled"},
		{"other project has replay off", nil, func() *http.Request { return replayRequest(valid, testKey2) }, 403, "replay_disabled"},
		{"kill switch", map[string]projectSettings{testProject: withSettings(func(s *projectSettings) { s.KillSwitch = true })},
			func() *http.Request { return replayRequest(valid, testKey) }, 403, "replay_disabled"},
		{"outside the sample", map[string]projectSettings{testProject: withSettings(func(s *projectSettings) { s.SampleRate = 0.5 })},
			func() *http.Request {
				return replayRequest(gzipChunk(t, replaywire.Encode(replayChunk(func(c *replaywire.Chunk) { c.SessionID = sampled }))), testKey)
			}, 403, "replay_not_sampled"},
		{"JSON content type", nil, func() *http.Request {
			r := replayRequest(valid, testKey)
			r.Header.Set("Content-Type", "application/json")
			return r
		}, 415, "unsupported_media_type"},
		{"not gzip", nil, func() *http.Request {
			r := replayRequest(replaywire.Encode(replayChunk(nil)), testKey)
			r.Header.Del("Content-Encoding")
			return r
		}, 415, "unsupported_media_type"},
		{"declared wire size too large", nil, func() *http.Request {
			r := replayRequest(valid, testKey)
			r.ContentLength = maxReplayWireBytes + 1
			return r
		}, 413, "chunk_too_large"},
		{"decoded size over 1 MiB", nil, func() *http.Request { return replayRequest(oversized, testKey) }, 413, "chunk_too_large"},
		{"gzip bomb", nil, func() *http.Request { return replayRequest(bomb, testKey) }, 413, "compression_ratio_exceeded"},
		{"not gzip bytes", nil, func() *http.Request { return replayRequest([]byte("plain"), testKey) }, 400, "invalid_body"},
		{"malformed protobuf", nil, func() *http.Request { return replayRequest(gzipChunk(t, []byte{0x12, 0x09, 0x01}), testKey) }, 400, "invalid_replay"},
		{"wrong schema version", nil, func() *http.Request {
			return replayRequest(gzipChunk(t, replaywire.Encode(replayChunk(func(c *replaywire.Chunk) { c.SchemaVersion = 2 }))), testKey)
		}, 400, "invalid_replay"},
		{"too many records", nil, func() *http.Request {
			return replayRequest(gzipChunk(t, replaywire.Encode(replayChunk(func(c *replaywire.Chunk) {
				for len(c.Records) <= replaywire.MaxRecords {
					c.Records = append(c.Records, replaywire.Record{TMs: startMs, Kind: replaywire.KindTouch,
						Touch: replaywire.Touch{Phase: 2, XDp: random.Float32() * 400, YDp: random.Float32() * 800, PointerID: random.Uint32()}})
				}
			}))), testKey)
		}, 400, "invalid_replay"},
		{"stale chunk", nil, func() *http.Request {
			return replayRequest(gzipChunk(t, replaywire.Encode(replayChunk(func(c *replaywire.Chunk) {
				shift := int64(8 * 24 * time.Hour / time.Millisecond)
				c.StartedAtMs -= shift
				c.EndedAtMs -= shift
				for i := range c.Records {
					c.Records[i].TMs -= shift
				}
			}))), testKey)
		}, 400, "stale_chunk"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var settings *settingsCache
			if test.settings != nil {
				settings = staticSettings(test.settings)
			}
			fixture := newReplayFixture(t, settings)
			recorder := serve(fixture.handler, test.request())
			if recorder.Code != test.status {
				t.Fatalf("got HTTP %d %s, want %d", recorder.Code, recorder.Body.String(), test.status)
			}
			if code := checkErrorBody(t, recorder); code != test.code {
				t.Fatalf("got code %s, want %s", code, test.code)
			}
			if len(fixture.objects.Keys()) != 0 || len(fixture.index.stored()) != 0 {
				t.Fatal("a rejected chunk was stored")
			}
		})
	}
}

func withSettings(mutate func(*projectSettings)) projectSettings {
	settings := replayOn
	mutate(&settings)
	return settings
}

// sessionOutsideSample finds a UUIDv7 whose sampling fraction is >= rate.
func sessionOutsideSample(t *testing.T, rate float64) string {
	for i := range 100 {
		id := sessionAt(testNow.Add(-time.Hour), i)
		if !replaySampled(id, rate) {
			return id
		}
	}
	t.Fatal("no unsampled session found")
	return ""
}

func TestReplaySampledMatchesContract(t *testing.T) {
	id := "019C9000-D000-7000-8000-000000000001"
	sum := sha256.Sum256([]byte(strings.ToLower(id)))
	fraction := float64(binary.BigEndian.Uint64(sum[:8])) / (1 << 64)
	if replaySampled(id, fraction) || !replaySampled(id, fraction+1e-9) || replaySampled(id, 0) || !replaySampled(id, 1) {
		t.Fatalf("sampling boundary around %v", fraction)
	}
}

func TestReplayClampsFutureClock(t *testing.T) {
	fixture := newReplayFixture(t, nil)
	hour := int64(time.Hour / time.Millisecond)
	chunk := replayChunk(func(c *replaywire.Chunk) {
		c.StartedAtMs += hour
		c.EndedAtMs += hour
		for i := range c.Records {
			c.Records[i].TMs += hour
		}
	})
	if recorder := serve(fixture.handler, replayRequest(gzipChunk(t, replaywire.Encode(chunk)), testKey)); recorder.Code != 200 {
		t.Fatalf("got HTTP %d %s", recorder.Code, recorder.Body.String())
	}
	row := fixture.index.stored()[0]
	if row.EndedAt != "2026-11-28 00:00:01.000" || row.StartedAt != "2026-11-27 23:59:59.000" || row.ClockOffsetMs != testNow.UnixMilli()-chunk.EndedAtMs {
		t.Fatalf("row %+v", row)
	}
}

func TestReplayStorageFailures(t *testing.T) {
	wire := gzipChunk(t, replaywire.Encode(replayChunk(nil)))
	t.Run("object store down", func(t *testing.T) {
		fixture := newReplayFixture(t, nil)
		fixture.objects.SetFailure(500)
		for attempt := range breakerThreshold + 1 {
			recorder := serve(fixture.handler, replayRequest(wire, testKey))
			if recorder.Code != 503 || recorder.Header().Get("Retry-After") == "" || checkErrorBody(t, recorder) != "unavailable" {
				t.Fatalf("attempt %d: HTTP %d %s", attempt, recorder.Code, recorder.Body.String())
			}
		}
		if len(fixture.index.stored()) != 0 {
			t.Fatal("index row written without an object")
		}
	})
	t.Run("index insert fails", func(t *testing.T) {
		fixture := newReplayFixture(t, nil)
		fixture.index.err = errors.New("ClickHouse offline")
		recorder := serve(fixture.handler, replayRequest(wire, testKey))
		if recorder.Code != 503 || recorder.Header().Get("Retry-After") == "" {
			t.Fatalf("HTTP %d %s", recorder.Code, recorder.Body.String())
		}
	})
	t.Run("settings not loaded", func(t *testing.T) {
		fixture := newReplayFixture(t, newSettingsCache())
		recorder := serve(fixture.handler, replayRequest(wire, testKey))
		if recorder.Code != 503 || checkErrorBody(t, recorder) != "unavailable" {
			t.Fatalf("HTTP %d %s", recorder.Code, recorder.Body.String())
		}
	})
}
