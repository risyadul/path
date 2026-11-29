package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/replaywire"
	"github.com/risyadul/path/server/internal/s3/s3test"
)

func TestReplayResendWithDifferentBytesConflicts(t *testing.T) {
	fixture := newReplayFixture(t, nil)
	first := gzipChunk(t, replaywire.Encode(replayChunk(nil)))
	if recorder := serve(fixture.handler, replayRequest(first, testKey)); recorder.Code != 200 {
		t.Fatalf("first upload: HTTP %d %s", recorder.Code, recorder.Body.String())
	}
	changed := gzipChunk(t, replaywire.Encode(replayChunk(func(c *replaywire.Chunk) { c.Context.AppBuild = "43" })))
	recorder := serve(fixture.handler, replayRequest(changed, testKey))
	if recorder.Code != 409 || checkErrorBody(t, recorder) != "chunk_conflict" {
		t.Fatalf("changed resend: HTTP %d %s", recorder.Code, recorder.Body.String())
	}
	key := fixture.index.stored()[0].ObjectKey
	if object, _ := fixture.objects.Object(key); !bytes.Equal(object.Body, first) || len(fixture.index.stored()) != 1 {
		t.Fatal("the conflicting resend replaced the first chunk")
	}
}

// The content hash covers the decoded chunk, so a resend that the SDK
// compressed again with another gzip header is the same chunk.
func TestReplayResendCompressedAgainIsTheSameChunk(t *testing.T) {
	fixture := newReplayFixture(t, nil)
	raw := replaywire.Encode(replayChunk(nil))
	if recorder := serve(fixture.handler, replayRequest(gzipChunk(t, raw), testKey)); recorder.Code != 200 {
		t.Fatalf("first upload: HTTP %d %s", recorder.Code, recorder.Body.String())
	}
	var again bytes.Buffer
	zip, _ := gzip.NewWriterLevel(&again, gzip.BestCompression)
	zip.ModTime, zip.Name = time.Unix(1_700_000_000, 0), "chunk.pb"
	zip.Write(raw)
	if err := zip.Close(); err != nil {
		t.Fatal(err)
	}
	if recorder := serve(fixture.handler, replayRequest(again.Bytes(), testKey)); recorder.Code != 200 {
		t.Fatalf("recompressed resend: HTTP %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestReplayRejectsAnotherAnonymousIDInTheSession(t *testing.T) {
	fixture := newReplayFixture(t, nil)
	upload := func(index uint64, anonymous string) (int, string) {
		wire := gzipChunk(t, replaywire.Encode(replayChunk(func(c *replaywire.Chunk) {
			c.ChunkIndex, c.AnonymousID = index, anonymous
		})))
		recorder := serve(fixture.handler, replayRequest(wire, testKey))
		if recorder.Code == 200 {
			return 200, ""
		}
		return recorder.Code, checkErrorBody(t, recorder)
	}
	if status, code := upload(3, anonymousID); status != 200 {
		t.Fatalf("chunk 3: %d %s", status, code)
	}
	// Chunk 0 is compared with the lowest stored chunk, here chunk 3.
	if status, code := upload(0, "5e1b2f3c-0d4e-4f5a-8b6c-7d8e9f0a1b2c"); status != 409 || code != "session_conflict" {
		t.Fatalf("chunk 0 with another anonymous ID: %d %s", status, code)
	}
	if status, code := upload(4, strings.ToUpper(anonymousID)); status != 200 {
		t.Fatalf("chunk 4 with the same anonymous ID in upper case: %d %s", status, code)
	}
}

func TestReplayObjectKeyUsesTheSessionStartDate(t *testing.T) {
	fixture := newReplayFixture(t, nil)
	// The session started the day before its chunk.
	session := sessionAt(time.Date(2026, 11, 26, 23, 0, 0, 0, time.UTC), 9)
	hour := int64(time.Hour / time.Millisecond)
	future := replayChunk(func(c *replaywire.Chunk) {
		c.SessionID = session
		// A device clock an hour ahead is shifted back to arrival time.
		c.StartedAtMs += hour
		c.EndedAtMs += hour
		for i := range c.Records {
			c.Records[i].TMs += hour
		}
	})
	if recorder := serve(fixture.handler, replayRequest(gzipChunk(t, replaywire.Encode(future)), testKey)); recorder.Code != 200 {
		t.Fatalf("HTTP %d %s", recorder.Code, recorder.Body.String())
	}
	want := "replay/" + testProject + "/2026/11/26/" + session + "/00000007.pb.gz"
	if rows := fixture.index.stored(); len(rows) != 1 || rows[0].ObjectKey != want {
		t.Fatalf("rows %+v, want key %s", rows, want)
	}
}

func TestReplaySessionTimestampBounds(t *testing.T) {
	tests := []struct {
		name    string
		session string
		status  int
		code    string
	}{
		{"more than a day ahead", sessionAt(testNow.Add(25*time.Hour), 1), 400, "invalid_replay"},
		{"older than the replay window", sessionAt(testNow.Add(-9*24*time.Hour), 1), 400, "stale_chunk"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newReplayFixture(t, nil)
			wire := gzipChunk(t, replaywire.Encode(replayChunk(func(c *replaywire.Chunk) { c.SessionID = test.session })))
			recorder := serve(fixture.handler, replayRequest(wire, testKey))
			if recorder.Code != test.status || checkErrorBody(t, recorder) != test.code {
				t.Fatalf("HTTP %d %s", recorder.Code, recorder.Body.String())
			}
			if len(fixture.objects.Keys()) != 0 {
				t.Fatal("a rejected chunk was stored")
			}
		})
	}
}

// An object written before a failed index insert decides a later resend.
func TestReplayResendAfterIndexFailure(t *testing.T) {
	raw := replaywire.Encode(replayChunk(nil))
	wire := gzipChunk(t, raw)
	key := "replay/" + testProject + "/2026/11/27/" + replaySessionID + "/00000007.pb.gz"
	tests := []struct {
		name   string
		stored s3test.Object
		status int
	}{
		{"same chunk", s3test.Object{Body: wire, Metadata: map[string]string{"sha256": sha256Hex(string(raw))}}, 200},
		{"different chunk", s3test.Object{Body: []byte("other"), Metadata: map[string]string{"sha256": sha256Hex("other")}}, 409},
		{"no content hash", s3test.Object{Body: wire}, 409},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fixture := newReplayFixture(t, nil)
			fixture.objects.PutObject(key, test.stored)
			recorder := serve(fixture.handler, replayRequest(wire, testKey))
			if recorder.Code != test.status {
				t.Fatalf("HTTP %d %s", recorder.Code, recorder.Body.String())
			}
			rows := fixture.index.stored()
			if test.status == 200 && (len(rows) != 1 || rows[0].ObjectKey != key) {
				t.Fatalf("index rows %+v", rows)
			}
			if test.status == 409 && (len(rows) != 0 || checkErrorBody(t, recorder) != "chunk_conflict") {
				t.Fatalf("conflict stored rows %+v: %s", rows, recorder.Body.String())
			}
		})
	}
}

func TestReplaySessionByteCap(t *testing.T) {
	fixture := newReplayFixture(t, nil)
	wire := gzipChunk(t, replaywire.Encode(replayChunk(nil)))
	fixture.index.extraBytes = maxReplaySessionBytes - uint64(len(wire)) + 1
	recorder := serve(fixture.handler, replayRequest(wire, testKey))
	if recorder.Code != 413 || checkErrorBody(t, recorder) != "session_too_large" {
		t.Fatalf("HTTP %d %s", recorder.Code, recorder.Body.String())
	}
	fixture.index.extraBytes = maxReplaySessionBytes - uint64(len(wire))
	if recorder := serve(fixture.handler, replayRequest(wire, testKey)); recorder.Code != 200 {
		t.Fatalf("at the cap: HTTP %d %s", recorder.Code, recorder.Body.String())
	}
}

func TestReplaySessionLookupFailureIsUnavailable(t *testing.T) {
	fixture := newReplayFixture(t, nil)
	fixture.index.err = context.DeadlineExceeded
	recorder := serve(fixture.handler, replayRequest(gzipChunk(t, replaywire.Encode(replayChunk(nil))), testKey))
	if recorder.Code != 503 || recorder.Header().Get("Retry-After") == "" || len(fixture.objects.Keys()) != 0 {
		t.Fatalf("HTTP %d %s", recorder.Code, recorder.Body.String())
	}
}
