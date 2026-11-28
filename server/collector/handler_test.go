package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	testKey  = "path-fake-test-key-0123456789abcdef"
	testKey2 = "path-fake-second-test-key-0123456789"
	batchID  = "019bc460-d001-7000-8000-000000000000"
	eventID  = "019bc460-d002-7000-8000-000000000000"
	event2   = "019bc460-d002-7000-8000-000000000001"
)

func testHandler(check func(context.Context) error) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	keys := [][sha256.Size]byte{sha256.Sum256([]byte(testKey)), sha256.Sum256([]byte(testKey2))}
	return newHandler(logger, check, keys, defaultBatchBudget, netip.Addr{}, defaultIPLimit)
}

func TestEndpoints(t *testing.T) {
	unavailable := errors.New("ClickHouse offline")
	tests := []struct {
		name       string
		method     string
		path       string
		checkError error
		wantStatus int
		wantChecks int
		wantBody   string
	}{
		{"liveness is independent", "GET", "/healthz", unavailable, 200, 0, "ok\n"},
		{"ready", "GET", "/readyz", nil, 200, 1, "ok\n"},
		{"ClickHouse unavailable", "GET", "/readyz", unavailable, 503, 1, "not ready\n"},
		{"replay", "POST", "/v1/replay", nil, 501, 0, "replay ingestion is not implemented\n"},
		{"wrong method", "GET", "/v1/batch", nil, 405, 0, "Method Not Allowed\n"},
		{"unknown path", "GET", "/unknown", nil, 404, 0, "404 page not found\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			checks := 0
			handler := testHandler(func(ctx context.Context) error {
				checks++
				if _, ok := ctx.Deadline(); !ok {
					t.Error("readiness check has no deadline")
				}
				return test.checkError
			})
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(test.method, test.path, nil))
			if recorder.Code != test.wantStatus || checks != test.wantChecks || recorder.Body.String() != test.wantBody {
				t.Fatalf("got HTTP %d, %d checks, %q", recorder.Code, checks, recorder.Body.String())
			}
		})
	}
}

func TestConfigEndpoint(t *testing.T) {
	handler := testHandler(nil)
	first := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/v1/config?app_version=1.0.0", nil)
	request.Header.Set("Authorization", "Bearer "+testKey)
	handler.ServeHTTP(first, request)
	etag := first.Header().Get("ETag")
	if len(etag) < 3 || etag[0] != '"' || etag[len(etag)-1] != '"' {
		t.Fatalf("invalid ETag %q", etag)
	}

	const wantConfig = `{"kill_switch":false,"blocked_app_versions":[],"replay":{"enabled":false,"sample_rate":0,"max_fps":1,"quality_wifi":"medium","quality_cellular":"low","cellular_allowed":false},"masking_rules":[]}`
	tests := []struct {
		name        string
		query       string
		key         string
		ifNoneMatch string
		wantStatus  int
	}{
		{"first request", "?app_version=1.0.0", testKey, "", 200},
		{"strong match", "?app_version=1.0.0", testKey, etag, 304},
		{"weak match in list", "?app_version=1.0.0", testKey, `"stale", W/` + etag, 304},
		{"wildcard", "?app_version=1.0.0", testKey, "*", 304},
		{"stale config", "?app_version=1.0.0", testKey, `"stale"`, 200},
		{"missing version", "", testKey, "", 400},
		{"blank version", "?app_version=%20", testKey, "", 400},
		{"missing key", "?app_version=1.0.0", "", "", 401},
		{"wrong key cannot revalidate", "?app_version=1.0.0", "wrong", etag, 401},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest("GET", "/v1/config"+test.query, nil)
			request.Header.Set("If-None-Match", test.ifNoneMatch)
			request.Header.Set("Range", "bytes=0-0")
			if test.key != "" {
				request.Header.Set("Authorization", "Bearer "+test.key)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if recorder.Code != test.wantStatus {
				t.Fatalf("got HTTP %d, want %d", recorder.Code, test.wantStatus)
			}
			if test.wantStatus >= 400 {
				if recorder.Header().Get("ETag") != "" ||
					(test.wantStatus == 401 && recorder.Header().Get("WWW-Authenticate") != "Bearer") {
					t.Fatalf("unexpected config error headers %v", recorder.Header())
				}
				return
			}
			if recorder.Header().Get("ETag") != etag ||
				recorder.Header().Get("Cache-Control") != "private, no-cache" {
				t.Fatalf("got HTTP %d with headers %v", recorder.Code, recorder.Header())
			}
			if test.wantStatus == 304 {
				if recorder.Body.Len() != 0 {
					t.Fatal("304 response contained a body")
				}
				return
			}
			var compact bytes.Buffer
			if err := json.Compact(&compact, recorder.Body.Bytes()); err != nil {
				t.Fatal(err)
			}
			if compact.String() != wantConfig || recorder.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("unexpected config response %q", compact.String())
			}
		})
	}
}

func TestBatchAuth(t *testing.T) {
	tests := []struct {
		name    string
		headers []string
		want    int
	}{
		{"no credentials", nil, 401},
		{"wrong key", []string{"Bearer wrong"}, 401},
		{"wrong scheme", []string{"Basic " + testKey}, 401},
		{"no token", []string{"Bearer"}, 401},
		{"extra token", []string{"Bearer " + testKey + " extra"}, 401},
		{"duplicate authorization headers", []string{"Bearer " + testKey, "Bearer wrong"}, 401},
		{"canonical credentials", []string{"Bearer " + testKey}, 200},
		{"case-insensitive scheme and second key", []string{"bEaReR  " + testKey2}, 200},
	}
	handler := testHandler(nil)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest("POST", "/v1/batch", strings.NewReader(envelope(event(eventID))))
			for _, header := range test.headers {
				request.Header.Add("Authorization", header)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if recorder.Code != test.want {
				t.Fatalf("got HTTP %d, want %d", recorder.Code, test.want)
			}
			if test.want == 401 && (recorder.Header().Get("WWW-Authenticate") != "Bearer" ||
				recorder.Header().Get("X-Path-Ingest") != "") {
				t.Fatalf("unexpected unauthorized headers %v", recorder.Header())
			}
		})
	}
}

func TestBatchRequest(t *testing.T) {
	single := envelope(event(eventID))
	validGzip := gzipBytes(t, single)
	corruptGzip := slices.Clone(validGzip)
	corruptGzip[len(corruptGzip)-8] ^= 1
	exactLimit := single + strings.Repeat(" ", maxBatchBytes-len(single))
	atEventLimit := envelope(strings.TrimSuffix(strings.Repeat(event(eventID)+",", maxEvents), ","))
	aboveEventLimit := envelope(strings.TrimSuffix(strings.Repeat(event(eventID)+",", maxEvents+1), ","))
	tests := []struct {
		name     string
		encoding string
		body     []byte
		want     int
		count    int
	}{
		{"JSON preserves event order", "", []byte(envelope(event(eventID) + "," + event(event2))), 200, 2},
		{"identity encoding", "identity", []byte(single), 200, 1},
		{"gzip", "GZip", validGzip, 200, 1},
		{"invalid gzip header", "gzip", []byte(single), 400, 0},
		{"truncated gzip", "gzip", validGzip[:len(validGzip)-1], 400, 0},
		{"invalid gzip checksum", "gzip", corruptGzip, 400, 0},
		{"unsupported encoding", "br", []byte(single), 415, 0},
		{"stacked encoding", "gzip, identity", validGzip, 415, 0},
		{"empty body", "", nil, 400, 0},
		{"invalid JSON", "", []byte("{"), 400, 0},
		{"JSON trailing data", "", []byte(single + " {}"), 400, 0},
		{"wrong schema version", "", []byte(strings.Replace(single, `"schema_version":1`, `"schema_version":2`, 1)), 400, 0},
		{"missing batch ID", "", []byte(strings.Replace(single, `"batch_id":"`+batchID+`",`, "", 1)), 400, 0},
		{"invalid batch ID", "", []byte(strings.Replace(single, batchID, "no-batch-id", 1)), 400, 0},
		{"missing sent_at", "", []byte(strings.Replace(single, `"sent_at":"2026-11-28T00:00:00Z",`, "", 1)), 400, 0},
		{"invalid sent_at", "", []byte(strings.Replace(single, "2026-11-28T00:00:00Z", "yesterday", 1)), 400, 0},
		{"missing events", "", []byte(strings.Replace(single, `,"events":[`+event(eventID)+`]`, "", 1)), 400, 0},
		{"null events", "", []byte(strings.Replace(single, "["+event(eventID)+"]", "null", 1)), 400, 0},
		{"empty events", "", []byte(envelope("")), 400, 0},
		{"non-array events", "", []byte(strings.Replace(single, "["+event(eventID)+"]", "{}", 1)), 400, 0},
		{"uppercase event ID", "", []byte(envelope(event("019BC460-D002-7000-A000-000000000000"))), 200, 1},
		{"exact byte limit", "", []byte(exactLimit), 200, 1},
		{"above byte limit", "", []byte(exactLimit + " "), 413, 0},
		{"gzip at uncompressed limit", "gzip", gzipWithLevel(t, exactLimit, gzip.NoCompression), 200, 1},
		{"gzip above uncompressed limit", "gzip", gzipWithLevel(t, exactLimit+" ", gzip.NoCompression), 413, 0},
		{"gzip above transport limit", "gzip", oversizedGzip(t), 413, 0},
		{"exact event limit", "", []byte(atEventLimit), 200, maxEvents},
		{"above event limit", "", []byte(aboveEventLimit), 400, 0},
	}

	// Give the wire and decoded sizes room below admission limits to test framing.
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	keys := [][sha256.Size]byte{sha256.Sum256([]byte(testKey))}
	handler := newHandler(logger, nil, keys, (maxBatchBytes+maxGzipBytes)*clientBudgetDivisor, netip.Addr{}, defaultIPLimit)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest("POST", "/v1/batch", bytes.NewReader(test.body))
			request.Header.Set("Authorization", "Bearer "+testKey)
			if len(test.body) == 0 {
				request.Header.Set("Content-Length", "0")
			}
			if test.encoding != "" {
				request.Header.Set("Content-Encoding", test.encoding)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, request)
			if recorder.Code != test.want {
				t.Fatalf("got HTTP %d, want %d: %s", recorder.Code, test.want, recorder.Body.String())
			}
			if test.want != 200 {
				if recorder.Header().Get("X-Path-Ingest") != "" {
					t.Fatal("rejected request advertised dry-run acceptance")
				}
				return
			}
			if recorder.Header().Get("X-Path-Ingest") != "dry-run" ||
				recorder.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("unexpected batch headers %v", recorder.Header())
			}

			var response struct {
				Results []eventResult `json:"results"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if len(response.Results) != test.count {
				t.Fatalf("got %d results, want %d", len(response.Results), test.count)
			}
			for index, item := range response.Results {
				if item.Index != index || item.Reason != "" || item.Status != "accepted" || !uuidV7.MatchString(item.EventID) {
					t.Fatalf("invalid result %+v", item)
				}
			}
			if test.count == 2 && (response.Results[0].EventID != eventID || response.Results[1].EventID != event2) {
				t.Fatalf("unexpected result order %v", response.Results)
			}
		})
	}
}

func TestBatchMixedResults(t *testing.T) {
	payload := envelope(strings.Join([]string{
		event(eventID), "null", "42", "[]", "{}", event("invalid"), `{"event_id":123}`,
		`{"event_id":null}`, event(event2),
	}, ","))
	payload = strings.Replace(payload, "{", `{"future_batch_field":{"nested":true},`, 1)
	request := httptest.NewRequest("POST", "/v1/batch", strings.NewReader(payload))
	request.Header.Set("Authorization", "Bearer "+testKey)
	response := httptest.NewRecorder()
	testHandler(nil).ServeHTTP(response, request)
	if response.Code != http.StatusOK || response.Header().Get("X-Path-Ingest") != "dry-run" {
		t.Fatalf("got HTTP %d and headers %v", response.Code, response.Header())
	}
	var parsed struct {
		Results []eventResult `json:"results"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &parsed); err != nil {
		t.Fatal(err)
	}
	want := []eventResult{
		{Index: 0, EventID: eventID, Status: "accepted"},
		{Index: 1, Status: "drop", Reason: "invalid_event"},
		{Index: 2, Status: "drop", Reason: "invalid_event"},
		{Index: 3, Status: "drop", Reason: "invalid_event"},
		{Index: 4, Status: "drop", Reason: "invalid_event_id"},
		{Index: 5, Status: "drop", Reason: "invalid_event_id"},
		{Index: 6, Status: "drop", Reason: "invalid_event_id"},
		{Index: 7, Status: "drop", Reason: "invalid_event_id"},
		{Index: 8, EventID: event2, Status: "accepted"},
	}
	if !slices.Equal(parsed.Results, want) {
		t.Fatalf("got %+v, want %+v", parsed.Results, want)
	}
}

type blockedBody struct {
	reader  io.Reader
	started chan struct{}
	release chan struct{}
}

func (b *blockedBody) Read(p []byte) (int, error) {
	if b.started != nil {
		close(b.started)
		b.started = nil
		<-b.release
	}
	return b.reader.Read(p)
}

type unreadBody struct {
	t *testing.T
}

func (b unreadBody) Read([]byte) (int, error) {
	b.t.Error("overloaded request body was read")
	return 0, io.EOF
}

func TestBatchBackpressure(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	keys := [][sha256.Size]byte{sha256.Sum256([]byte(testKey))}
	payload := envelope(event(eventID))
	handler := newHandler(logger, nil, keys, defaultBatchBudget, netip.Addr{}, 1)
	started := make(chan struct{})
	release := make(chan struct{})
	first := httptest.NewRequest("POST", "/v1/batch", &blockedBody{
		reader: strings.NewReader(payload), started: started, release: release,
	})
	first.ContentLength = int64(len(payload))
	first.Header.Set("Authorization", "Bearer "+testKey)
	firstResponse := httptest.NewRecorder()
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		handler.ServeHTTP(firstResponse, first)
	}()
	t.Cleanup(func() {
		close(release)
		<-finished
		if firstResponse.Code != http.StatusOK {
			t.Errorf("admitted request returned HTTP %d", firstResponse.Code)
		}
	})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("admitted request did not start reading")
	}

	overloaded := httptest.NewRequest("POST", "/v1/batch", unreadBody{t})
	overloaded.ContentLength = 2
	overloaded.Header.Set("Authorization", "Bearer "+testKey)
	overloadResponse := httptest.NewRecorder()
	handler.ServeHTTP(overloadResponse, overloaded)
	if overloadResponse.Code != http.StatusTooManyRequests || overloadResponse.Header().Get("Retry-After") != "1" {
		t.Fatalf("got HTTP %d with headers %v", overloadResponse.Code, overloadResponse.Header())
	}
}

func envelope(events string) string {
	return fmt.Sprintf(`{"schema_version":1,"batch_id":%q,"sent_at":"2026-11-28T00:00:00Z","events":[%s]}`, batchID, events)
}

func event(id string) string {
	return fmt.Sprintf(`{"event_id":%q,"properties":{"optional":"ignored in dry-run"}}`, id)
}

func gzipBytes(t *testing.T, value string) []byte {
	t.Helper()
	return gzipWithLevel(t, value, gzip.DefaultCompression)
}

func gzipWithLevel(t *testing.T, value string, level int) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer, err := gzip.NewWriterLevel(&buffer, level)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(writer, value); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func oversizedGzip(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	writer.Extra = make([]byte, 65535)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	member := bytes.Clone(buffer.Bytes())
	return bytes.Repeat(member, maxGzipBytes/len(member)+1)
}

func TestBatchRequiresAccurateLength(t *testing.T) {
	payload := envelope(event(eventID))
	tests := []struct {
		name   string
		length int64
		want   int
	}{
		{"missing length", 0, http.StatusLengthRequired},
		{"unknown length", -1, http.StatusLengthRequired},
		{"over declared length", int64(len(payload) - 1), http.StatusRequestEntityTooLarge},
		{"under declared length", int64(len(payload) + 1), http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/v1/batch", strings.NewReader(payload))
			request.ContentLength = tt.length
			request.Header.Set("Authorization", "Bearer "+testKey)
			response := httptest.NewRecorder()
			testHandler(nil).ServeHTTP(response, request)
			if response.Code != tt.want {
				t.Fatalf("got HTTP %d, want %d", response.Code, tt.want)
			}
		})
	}
}

func TestGzipReleasesPartialReservationOnOverload(t *testing.T) {
	payload := envelope(event(eventID)) + strings.Repeat(" ", 2048)
	compressed := gzipBytes(t, payload)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	keys := [][sha256.Size]byte{sha256.Sum256([]byte(testKey))}
	handler := newHandler(logger, nil, keys, int64(len(compressed)+len(payload)-1)*clientBudgetDivisor, netip.Addr{}, defaultIPLimit)

	send := func(body []byte, encoding string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/v1/batch", bytes.NewReader(body))
		request.Header.Set("Authorization", "Bearer "+testKey)
		request.Header.Set("Content-Encoding", encoding)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		return response
	}

	response := send(compressed, "gzip")
	if response.Code != http.StatusTooManyRequests || response.Header().Get("Retry-After") != "1" {
		t.Fatalf("gzip overload returned HTTP %d with headers %v", response.Code, response.Header())
	}
	if response := send([]byte(payload), "identity"); response.Code != http.StatusOK {
		t.Fatalf("next request returned HTTP %d after gzip overload", response.Code)
	}
}
