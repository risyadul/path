package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/risyadul/path/spec"
)

var uuidV7 = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// checkErrorBody asserts that an error response follows error-response.json
// and returns its code.
func checkErrorBody(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(recorder.Body.Bytes()))
	decoder.UseNumber()
	var body any
	if err := decoder.Decode(&body); err != nil {
		t.Fatalf("error body is not JSON: %q", recorder.Body.String())
	}
	if err := spec.ValidateValue(spec.KindErrorResponse, body); err != nil {
		t.Fatalf("error body %q does not match the spec: %v", recorder.Body.String(), err)
	}
	return body.(map[string]any)["code"].(string)
}

const (
	testProject  = "0b9b7a46-8f0f-4f4e-9d3e-2f4c51b2b8a1"
	testProject2 = "6f1c0c55-4a64-4d8e-8c2c-6ad6f0c1d2e3"
	anonymousID  = "c2b9e07a-928f-4125-ab13-bc76f8051ac3"
	sessionID    = "019c9000-d000-7000-8000-000000000001"
	sentAt       = "2026-11-28T00:00:00Z"
)

// testNow is one second after the fixtures' sent_at, so no skew applies.
var testNow = time.Date(2026, 11, 28, 0, 0, 1, 0, time.UTC)

type fakeStore struct {
	mu      sync.Mutex
	batches []batchRows
	err     error
}

func (s *fakeStore) store(_ context.Context, rows batchRows) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.batches = append(s.batches, rows)
	return nil
}

func testKeys() *writeKeyCache {
	return staticWriteKeys(map[string]string{testKey: testProject, testKey2: testProject2})
}

func testDeps(check func(context.Context) error, store eventStore) handlerDeps {
	if store == nil {
		store = &fakeStore{}
	}
	return handlerDeps{
		logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		clickHouse:  check,
		keys:        testKeys(),
		store:       store,
		now:         func() time.Time { return testNow },
		batchBudget: defaultBatchBudget,
		perIPLimit:  defaultIPLimit,
	}
}

func testHandler(check func(context.Context) error) http.Handler {
	return newHandler(testDeps(check, nil))
}

func testHandlerWithBudget(budget int64, perIPLimit int) http.Handler {
	deps := testDeps(nil, nil)
	deps.batchBudget, deps.perIPLimit = budget, perIPLimit
	return newHandler(deps)
}

func testBatchHandler(budget batchBudget, proxy netip.Addr, perIPLimit int) http.Handler {
	deps := testDeps(nil, nil)
	deps.trustedProxy, deps.perIPLimit = proxy, perIPLimit
	return newBatchIngest(deps, budget)
}

func envelope(events string) string {
	return fmt.Sprintf(`{"schema_version":1,"batch_id":%q,"sent_at":%q,"events":[%s]}`, batchID, sentAt, events)
}

// event returns a valid track event that passes the live v1 schema.
func event(id string) string {
	return eventWith(id, `"type":"track","user_id":null`, "2026-11-27T23:59:00Z")
}

func eventWith(id, typeFields, timestamp string) string {
	return fmt.Sprintf(`{"event_id":%q,"event":"Order Created",%s,"timestamp":%q,`+
		`"anonymous_id":%q,"session_id":%q,"properties":{"plan":"pro"},`+
		`"screen":{"name":"Home","seq":1,"previous":null},"context":{`+
		`"app":{"id":"example.path","version":"1.2.0","build":"42"},`+
		`"device":{"model":"Phone","manufacturer":"Example","id":"d0b31259-5e22-4bc9-8c30-a11c4626aee5"},`+
		`"os":{"name":"Android","version":"16"},"screen":{"width":393.5,"height":852,"density":2.75},`+
		`"network":{"type":"wifi","carrier":""},"locale":"id-ID","sdk":{"name":"path-android","version":"1.0.0"}}}`,
		id, typeFields, timestamp, anonymousID, sessionID)
}

func sha256Hex(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}
