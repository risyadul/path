//go:build integration

package integration

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestComposeBatchRetryCollapses posts a batch through the edge, checks that
// ClickHouse holds every accepted event and identity row, and that resending
// the batch leaves one row per event after FINAL. The device clock runs ten
// minutes slow, so each attempt gets a different corrected timestamp; the
// sorting key ends in event_id without timestamp, so the copies still collapse.
func TestComposeBatchRetryCollapses(t *testing.T) {
	waitOutUTCMidnight(t)
	project := composeEnv(t, "migrate", "PATH_BOOTSTRAP_PROJECT_ID")
	anonymous := randomUUID(4)
	trackID, identifyID, tapID := uuidV7(), uuidV7(), uuidV7()
	now := time.Now().UTC().Add(-10 * time.Minute)
	element := `"element":{"selector":"[root]>Button#buy","path_id":"buy","x_dp":3,"y_dp":4,` +
		`"bounds":{"x":0,"y":0,"w":120,"h":48},"interaction":"tap","nodes":[` +
		`{"class":"Button","res_id":"buy","a11y_label":null,"text":"Buy","index":0,"future":true}]}`
	events := []string{
		integrationEvent(trackID, anonymous, `"type":"track","user_id":null`, now.Add(-time.Minute)),
		integrationEvent(identifyID, anonymous, `"type":"identify","user_id":"integration-user"`, now.Add(-30*time.Second)),
		integrationEvent(tapID, anonymous, `"type":"autocapture","user_id":"integration-user",`+element, now),
		`{"event_id":"not-valid"}`,
	}
	body := fmt.Sprintf(`{"schema_version":1,"batch_id":%q,"sent_at":%q,"events":[%s]}`,
		uuidV7(), now.Format(time.RFC3339Nano), strings.Join(events, ","))

	for attempt := range 2 {
		if attempt > 0 {
			time.Sleep(1100 * time.Millisecond)
		}
		results := postIntegrationBatch(t, body)
		want := []string{"accepted", "accepted", "accepted", "drop"}
		for index, result := range results {
			if result.Index != index || result.Status != want[index] {
				t.Fatalf("attempt %d result %d = %+v", attempt+1, index, result)
			}
		}
	}

	ids := fmt.Sprintf("['%s','%s','%s']", trackID, identifyID, tapID)
	params := map[string]string{"project": project}
	final := clickHouseQuery(t, "SELECT count() FROM path.events FINAL WHERE project_id = {project:UUID} AND event_id IN "+ids, params)
	raw := clickHouseQuery(t, "SELECT count() FROM path.events WHERE project_id = {project:UUID} AND event_id IN "+ids, params)
	if final != "3" {
		t.Fatalf("stored %s rows, %s after FINAL; want 3 after FINAL", raw, final)
	}
	t.Logf("resent batch: %s raw rows, %s after FINAL", raw, final)

	element = clickHouseQuery(t, "SELECT element_selector, element_target_class, element_target_text, element_bounds_w, "+
		"round(dateDiff('second', client_timestamp, timestamp) / 60) FROM path.events WHERE event_id = '"+tapID+"' FORMAT TSV", nil)
	if element != "[root]>Button#buy\tButton\tBuy\t120\t10" {
		t.Fatalf("unexpected element columns %q", element)
	}

	merged := clickHouseQuery(t, "SELECT count() FROM path.person_overrides FINAL WHERE project_id = {project:UUID}"+
		" AND person_id IN (SELECT person_id FROM path.events WHERE event_id = '"+trackID+"')"+
		" AND canonical_person_id IN (SELECT person_id FROM path.events WHERE event_id = '"+identifyID+"')", params)
	distinct := clickHouseQuery(t, "SELECT count() FROM path.person_distinct_ids FINAL WHERE project_id = {project:UUID}"+
		" AND distinct_id IN ('"+anonymous+"', 'integration-user')", params)
	if merged != "1" || distinct != "2" {
		t.Fatalf("got %s overrides and %s distinct IDs, want 1 and 2", merged, distinct)
	}
}

// TestComposeOverLimitBatchesGet413 sends each over-limit batch between two
// valid batches on one keep-alive client. The collector rejects a large batch
// before reading its body, so the edge must announce that it closes the
// connection; otherwise the next batch is written into a closing socket.
func TestComposeOverLimitBatchesGet413(t *testing.T) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tooMany := fmt.Sprintf(`{"schema_version":1,"batch_id":%q,"sent_at":%q,"events":[%s]}`,
		uuidV7(), now, strings.TrimSuffix(strings.Repeat("0,", 2001), ","))
	tooLarge := batchFixture + strings.Repeat(" ", 2_500_001-len(batchFixture))
	for name, test := range map[string]struct{ body, code string }{
		"2,001 events":  {tooMany, "too_many_events"},
		"2.5 MB plus 1": {tooLarge, "batch_too_large"},
	} {
		t.Run(name, func(t *testing.T) {
			client := &http.Client{Transport: &http.Transport{}, Timeout: 30 * time.Second}
			t.Cleanup(client.CloseIdleConnections)
			if status, _, body := sendIntegrationBatch(t, client, batchFixture); status != http.StatusOK {
				t.Fatalf("valid batch before the over-limit batch got HTTP %d %s", status, body)
			}
			status, closing, body := sendIntegrationBatch(t, client, test.body)
			var parsed struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}
			if status != http.StatusRequestEntityTooLarge || json.Unmarshal(body, &parsed) != nil ||
				parsed.Code != test.code || parsed.Message == "" {
				t.Fatalf("got HTTP %d %s", status, body)
			}
			if !closing {
				t.Fatal("HTTP 413 did not send Connection: close")
			}
			if status, _, body := sendIntegrationBatch(t, client, batchFixture); status != http.StatusOK {
				t.Fatalf("valid batch after the over-limit batch got HTTP %d %s", status, body)
			}
		})
	}
}

type integrationResult struct {
	Index  int    `json:"index"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

func postIntegrationBatch(t *testing.T, body string) []integrationResult {
	t.Helper()
	status, _, response := sendIntegrationBatch(t, &http.Client{Timeout: 30 * time.Second}, body)
	var parsed struct {
		Results []integrationResult `json:"results"`
	}
	if status != http.StatusOK || json.Unmarshal(response, &parsed) != nil {
		t.Fatalf("got HTTP %d %s", status, response)
	}
	return parsed.Results
}

// sendIntegrationBatch reports the status, whether the response closes the
// connection, and the body.
func sendIntegrationBatch(t *testing.T, client *http.Client, body string) (int, bool, []byte) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL(t)+"/v1/batch", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+writeKey(t))
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, response.Close, payload
}

// clickHouseQuery runs a query as the migration admin inside the ClickHouse
// container, so credentials stay in its environment.
func clickHouseQuery(t *testing.T, query string, params map[string]string) string {
	t.Helper()
	args := []string{"exec", "-T", "clickhouse", "sh", "-c",
		`exec clickhouse-client --user "$CLICKHOUSE_USER" --password "$CLICKHOUSE_PASSWORD" "$@"`, "sh"}
	for name, value := range params {
		args = append(args, "--param_"+name+"="+value)
	}
	return compose(t, append(args, "--query", query)...)
}

func composeEnv(t *testing.T, service, name string) string {
	t.Helper()
	var config struct {
		Services map[string]struct {
			Environment map[string]string `json:"environment"`
		} `json:"services"`
	}
	if err := json.Unmarshal([]byte(compose(t, "config", "--format", "json")), &config); err != nil {
		t.Fatal(err)
	}
	value := config.Services[service].Environment[name]
	if value == "" {
		t.Fatalf("%s is not set for %s", name, service)
	}
	return value
}

func integrationEvent(id, anonymous, typeFields string, at time.Time) string {
	return fmt.Sprintf(`{"event_id":%q,"event":"Integration","timestamp":%q,%s,"anonymous_id":%q,`+
		`"session_id":%q,"properties":{"source":"integration"},"screen":{"name":"Home","seq":0,"previous":null},`+
		`"context":{"app":{"id":"path.integration","version":"1.0.0","build":"1"},`+
		`"device":{"model":"Test","manufacturer":"Path","id":%q},"os":{"name":"Android","version":"16"},`+
		`"screen":{"width":360,"height":800,"density":2},"network":{"type":"wifi","carrier":""},`+
		`"locale":"en-US","sdk":{"name":"path-android","version":"1.0.0"}}}`,
		id, at.Format(time.RFC3339Nano), typeFields, anonymous, uuidV7(), randomUUID(4))
}

func randomUUID(version byte) string {
	var id [16]byte
	rand.Read(id[:])
	id[6] = id[6]&0x0f | version<<4
	id[8] = id[8]&0x3f | 0x80
	text := hex.EncodeToString(id[:])
	return text[:8] + "-" + text[8:12] + "-" + text[12:16] + "-" + text[16:20] + "-" + text[20:]
}

func uuidV7() string {
	id := randomUUID(7)
	var millis [8]byte
	binary.BigEndian.PutUint64(millis[:], uint64(time.Now().UnixMilli()))
	stamp := hex.EncodeToString(millis[2:])
	return stamp[:8] + "-" + stamp[8:] + id[13:]
}

// TestComposeRetryAmidConcurrentBatches resends a batch while dozens of other
// batches insert at the same time, so the retry shares an async insert flush
// and can be stored twice. Readers deduplicate by event_id, and FINAL must
// collapse the copies even though the ten-minute clock skew gives each attempt
// a different corrected timestamp.
func TestComposeRetryAmidConcurrentBatches(t *testing.T) {
	const (
		concurrent      = 35
		eventsPerBatch  = 20
		rounds          = 2
		retriedBatchLen = 20
	)
	waitOutUTCMidnight(t)
	project := composeEnv(t, "migrate", "PATH_BOOTSTRAP_PROJECT_ID")
	anonymous := randomUUID(4)
	skew := -10 * time.Minute

	// Events keep their device timestamps across attempts; sent_at is fresh on
	// every attempt, as the spec requires.
	batch := func(batchID string, ids []string) func() string {
		created := time.Now().UTC().Add(skew)
		events := make([]string, len(ids))
		for index, id := range ids {
			events[index] = integrationEvent(id, anonymous, `"type":"track","user_id":null`, created.Add(-time.Duration(index)*time.Second))
		}
		joined := strings.Join(events, ",")
		return func() string {
			sentAt := time.Now().UTC().Add(skew)
			return fmt.Sprintf(`{"schema_version":1,"batch_id":%q,"sent_at":%q,"events":[%s]}`,
				batchID, sentAt.Format(time.RFC3339Nano), joined)
		}
	}
	newIDs := func(count int) []string {
		ids := make([]string, count)
		for index := range ids {
			ids[index] = uuidV7()
		}
		return ids
	}

	retried := batch(uuidV7(), newIDs(retriedBatchLen))
	unique := retriedBatchLen
	for round := range rounds {
		if round > 0 {
			// Let the per-client start allowance refill.
			time.Sleep(2500 * time.Millisecond)
		}
		bodies := []func() string{retried}
		for range concurrent {
			bodies = append(bodies, batch(uuidV7(), newIDs(eventsPerBatch)))
			unique += eventsPerBatch
		}
		var wg sync.WaitGroup
		failures := make(chan string, len(bodies))
		for _, body := range bodies {
			wg.Go(func() {
				if problem := postAccepted(t, body); problem != "" {
					failures <- problem
				}
			})
		}
		wg.Wait()
		close(failures)
		for problem := range failures {
			t.Fatalf("round %d: %s", round+1, problem)
		}
	}

	params := map[string]string{"project": project, "anonymous": anonymous}
	where := " WHERE project_id = {project:UUID} AND anonymous_id = {anonymous:UUID}"
	distinct := clickHouseQuery(t, "SELECT count() FROM (SELECT event_id FROM path.events"+where+" GROUP BY event_id)", params)
	final := clickHouseQuery(t, "SELECT count() FROM path.events FINAL"+where, params)
	raw := clickHouseQuery(t, "SELECT count() FROM path.events"+where, params)
	want := strconv.Itoa(unique)
	if distinct != want || final != want {
		t.Fatalf("got %s distinct event IDs and %s rows after FINAL (%s raw), want %s", distinct, final, raw, want)
	}
	t.Logf("%d batches per round: %s raw rows, %s distinct event IDs, %s after FINAL", concurrent+1, raw, distinct, final)
}

// TestComposeFinalCollapsesSkewedCopies stores two copies of one event whose
// corrected timestamps differ by ten minutes on the same UTC day, as a retry
// stored twice under clock skew would, and checks that FINAL keeps one copy:
// the one received last.
func TestComposeFinalCollapsesSkewedCopies(t *testing.T) {
	project := composeEnv(t, "migrate", "PATH_BOOTSTRAP_PROJECT_ID")
	params := map[string]string{"project": project, "event": uuidV7(), "person": randomUUID(4)}
	// Each copy is its own insert and part; pause merges so both stay visible.
	clickHouseQuery(t, "SYSTEM STOP MERGES path.events", nil)
	// Deferred rather than t.Cleanup, whose t.Context is already canceled.
	defer clickHouseQuery(t, "SYSTEM START MERGES path.events", nil)
	for _, minutes := range []string{"0", "10"} {
		params["minutes"] = minutes
		clickHouseQuery(t, "INSERT INTO path.events (event_id, project_id, event, type, timestamp, client_timestamp, received_at, person_id) "+
			"SELECT {event:UUID}, {project:UUID}, 'Skewed', 'track', day + toIntervalMinute({minutes:UInt8}), day, "+
			"day + toIntervalMinute({minutes:UInt8} + 1), {person:UUID} "+
			"FROM (SELECT toDateTime64(toStartOfDay(now('UTC')), 3, 'UTC') + toIntervalHour(12) AS day)", params)
	}
	where := " WHERE project_id = {project:UUID} AND event_id = {event:UUID}"
	if raw := clickHouseQuery(t, "SELECT count() FROM path.events"+where, params); raw != "2" {
		t.Fatalf("stored %s copies before FINAL, want 2", raw)
	}
	kept := clickHouseQuery(t, "SELECT count(), max(dateDiff('minute', client_timestamp, timestamp)) FROM path.events FINAL"+where+" FORMAT TSV", params)
	if kept != "1\t10" {
		t.Fatalf("FINAL kept %q (count, minutes of skew), want one copy, the later one", kept)
	}
}

// TestComposeReusedBatchIDStoresBothEventSets checks that a different batch
// sent under an already used batch_id is stored rather than dropped as a
// duplicate of the first.
func TestComposeReusedBatchIDStoresBothEventSets(t *testing.T) {
	project := composeEnv(t, "migrate", "PATH_BOOTSTRAP_PROJECT_ID")
	anonymous := randomUUID(4)
	batchID := uuidV7()
	first, second := []string{uuidV7(), uuidV7()}, []string{uuidV7()}
	for _, ids := range [][]string{first, second} {
		now := time.Now().UTC()
		events := make([]string, len(ids))
		for index, id := range ids {
			events[index] = integrationEvent(id, anonymous, `"type":"track","user_id":null`, now)
		}
		body := fmt.Sprintf(`{"schema_version":1,"batch_id":%q,"sent_at":%q,"events":[%s]}`,
			batchID, now.Format(time.RFC3339Nano), strings.Join(events, ","))
		for _, result := range postIntegrationBatch(t, body) {
			if result.Status != "accepted" {
				t.Fatalf("result %+v", result)
			}
		}
	}
	stored := clickHouseQuery(t, "SELECT count() FROM path.events FINAL WHERE project_id = {project:UUID} AND anonymous_id = {anonymous:UUID}",
		map[string]string{"project": project, "anonymous": anonymous})
	if stored != "3" {
		t.Fatalf("stored %s events from two event sets under one batch_id, want 3", stored)
	}
}

// TestComposeClickHouseOutageOpensCircuit pauses ClickHouse so inserts hang.
// Batches get retry after the store timeout, then the collector answers 503
// with Retry-After without sending inserts, and recovers once ClickHouse is
// back.
func TestComposeClickHouseOutageOpensCircuit(t *testing.T) {
	const stalled = 6 // More than the breaker threshold of five.
	body := func() string {
		now := time.Now().UTC()
		return fmt.Sprintf(`{"schema_version":1,"batch_id":%q,"sent_at":%q,"events":[%s]}`, uuidV7(),
			now.Format(time.RFC3339Nano), integrationEvent(uuidV7(), randomUUID(4), `"type":"track","user_id":null`, now))
	}
	compose(t, "pause", "clickhouse")
	paused := true
	// Deferred rather than t.Cleanup, whose t.Context is already canceled.
	defer func() {
		if paused {
			compose(t, "unpause", "clickhouse")
		}
	}()

	started := time.Now()
	var wg sync.WaitGroup
	statuses := make(chan string, stalled)
	for range stalled {
		wg.Go(func() {
			status, response := sendBatch(t, body())
			statuses <- fmt.Sprintf("%d %s", status, response)
		})
	}
	wg.Wait()
	close(statuses)
	for status := range statuses {
		if !strings.HasPrefix(status, "200 ") || !strings.Contains(status, `"status":"retry"`) {
			t.Fatalf("stalled insert returned %s", status)
		}
	}
	t.Logf("%d stalled batches got retry after %s", stalled, time.Since(started).Round(time.Millisecond))

	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL(t)+"/v1/batch", strings.NewReader(body()))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+writeKey(t))
	started = time.Now()
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := io.ReadAll(response.Body)
	response.Body.Close()
	retryAfter, _ := strconv.Atoi(response.Header.Get("Retry-After"))
	if response.StatusCode != http.StatusServiceUnavailable || retryAfter < 1 || !strings.Contains(string(payload), `"code":"unavailable"`) {
		t.Fatalf("open circuit returned HTTP %d, Retry-After %q: %s", response.StatusCode, response.Header.Get("Retry-After"), payload)
	}
	t.Logf("open circuit answered HTTP 503 with Retry-After %d in %s", retryAfter, time.Since(started).Round(time.Millisecond))

	compose(t, "unpause", "clickhouse")
	paused = false
	deadline := time.Now().Add(60 * time.Second)
	for {
		time.Sleep(time.Duration(max(retryAfter, 1)) * time.Second)
		status, response := sendBatch(t, body())
		if status == http.StatusOK && strings.Contains(string(response), `"status":"accepted"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("collector did not recover after ClickHouse resumed: HTTP %d %s", status, response)
		}
	}
}

// postAccepted sends a batch, resending after HTTP 429, and reports a problem
// unless every event is accepted. It is safe to call from any goroutine.
func postAccepted(t *testing.T, body func() string) string {
	for attempt := 0; ; attempt++ {
		status, response := sendBatch(t, body())
		if status == http.StatusTooManyRequests && attempt < 5 {
			time.Sleep(time.Second)
			continue
		}
		var parsed struct {
			Results []integrationResult `json:"results"`
		}
		if status != http.StatusOK || json.Unmarshal(response, &parsed) != nil {
			return fmt.Sprintf("HTTP %d %s", status, response)
		}
		for _, result := range parsed.Results {
			if result.Status != "accepted" {
				return fmt.Sprintf("result %+v", result)
			}
		}
		return ""
	}
}

// sendBatch posts a batch without failing the test, so goroutines can use it.
func sendBatch(t *testing.T, body string) (int, []byte) {
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL(t)+"/v1/batch", strings.NewReader(body))
	if err != nil {
		return 0, []byte(err.Error())
	}
	request.Header.Set("Authorization", "Bearer "+writeKey(t))
	response, err := (&http.Client{Timeout: 30 * time.Second}).Do(request)
	if err != nil {
		return 0, []byte(err.Error())
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		return 0, []byte(err.Error())
	}
	return response.StatusCode, payload
}

// waitOutUTCMidnight keeps a test's attempts on one UTC day, because copies
// of an event collapse only when their corrected timestamps share a date.
func waitOutUTCMidnight(t *testing.T) {
	t.Helper()
	now := time.Now().UTC()
	midnight := now.Truncate(24 * time.Hour).Add(24 * time.Hour)
	if until := midnight.Sub(now); until < 2*time.Minute {
		t.Logf("waiting %s for UTC midnight to pass", (until + 2*time.Minute).Round(time.Second))
		time.Sleep(until + 2*time.Minute)
	} else if since := now.Sub(midnight.Add(-24 * time.Hour)); since < 2*time.Minute {
		time.Sleep(2*time.Minute - since)
	}
}
