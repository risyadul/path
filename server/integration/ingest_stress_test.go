//go:build integration

package integration

import (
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

// TestComposeRetriesLeadingAFlushKeepOtherBatches checks that accepted means
// stored when a resent batch is the first insert of a shared async flush, as
// an SDK retry can be. ClickHouse 25.8 deduplicates a flush into a
// non-replicated MergeTree with the insert_deduplication_token of its first
// insert, so while the collector sent tokens, such a resend got the whole
// flush dropped as a duplicate: every other batch in it was answered accepted
// and never stored.
//
// After an idle gap of more than async_insert_busy_timeout_max_ms (200 ms),
// ClickHouse flushes an insert on its own at once. Each round therefore sends
// a new batch after a pause, so its flush holds only that batch, and later
// resends it unchanged a moment after another insert, so the resend opens a
// regular flush window that a crowd of distinct batches then joins. Against
// the token settings this test lost every crowd in every round (4 of 4 runs).
func TestComposeRetriesLeadingAFlushKeepOtherBatches(t *testing.T) {
	const (
		rounds         = 8
		crowd          = 15
		eventsPerBatch = 20
		// Long enough for the collector to hand one batch to ClickHouse before
		// the next arrives, short enough to stay inside the 50 ms minimum
		// flush window the resend opens.
		lead = 10 * time.Millisecond
		// Longer than the 200 ms busy timeout, and 17 batches per pause stay
		// within 20 batch starts per second per client.
		pause = 900 * time.Millisecond
	)
	waitOutUTCMidnight(t)
	project := composeEnv(t, "migrate", "PATH_BOOTSTRAP_PROJECT_ID")
	// Resolved once: each lookup runs docker compose, which would blur the lead.
	origin, key := baseURL(t), writeKey(t)
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: crowd + 2}, Timeout: 30 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	anonymous := randomUUID(4)

	unique := 0
	// newBatch returns a batch of new events with a sent_at placeholder.
	newBatch := func() string {
		unique += eventsPerBatch
		now := time.Now().UTC()
		events := make([]string, eventsPerBatch)
		for index := range events {
			events[index] = integrationEvent(uuidV7(), anonymous, `"type":"track","user_id":null`, now.Add(-time.Duration(index)*time.Second))
		}
		return fmt.Sprintf(`{"schema_version":1,"batch_id":%q,"sent_at":%q,"events":[%s]}`, uuidV7(), sentAtPlaceholder, strings.Join(events, ","))
	}
	// Every attempt sends a fresh sent_at, as the spec requires.
	post := func(template string) string {
		for attempt := 0; ; attempt++ {
			body := strings.Replace(template, sentAtPlaceholder, time.Now().UTC().Format(time.RFC3339Nano), 1)
			status, response := postWithClient(t, client, origin, key, body)
			if status == http.StatusTooManyRequests && attempt < 5 {
				time.Sleep(time.Second)
				continue
			}
			return acceptedProblem(status, response, eventsPerBatch)
		}
	}

	for round := range rounds {
		if round > 0 {
			time.Sleep(pause)
		}
		retried := newBatch()
		if problem := post(retried); problem != "" {
			t.Fatalf("round %d, first attempt: %s", round+1, problem)
		}
		time.Sleep(pause)

		failures := make(chan string, crowd+2)
		var wg sync.WaitGroup
		send := func(label, template string) {
			wg.Go(func() {
				if problem := post(template); problem != "" {
					failures <- label + ": " + problem
				}
			})
		}
		// The warm-up insert keeps ClickHouse from flushing the resend alone.
		send("warm-up", newBatch())
		time.Sleep(lead)
		send("resend", retried)
		time.Sleep(lead)
		for index := range crowd {
			send(fmt.Sprintf("batch %d", index+1), newBatch())
		}
		wg.Wait()
		close(failures)
		for problem := range failures {
			t.Errorf("round %d: %s", round+1, problem)
		}
		if t.Failed() {
			t.FailNow()
		}
	}

	params := map[string]string{"project": project, "anonymous": anonymous}
	where := " WHERE project_id = {project:UUID} AND anonymous_id = {anonymous:UUID}"
	distinct := clickHouseQuery(t, "SELECT uniqExact(event_id) FROM path.events"+where, params)
	final := clickHouseQuery(t, "SELECT count() FROM path.events FINAL"+where, params)
	raw := clickHouseQuery(t, "SELECT count() FROM path.events"+where, params)
	want := strconv.Itoa(unique)
	if distinct != want || final != want {
		t.Fatalf("accepted %s events; stored %s distinct event IDs and %s rows after FINAL (%s raw)", want, distinct, final, raw)
	}
	t.Logf("%d rounds: accepted %s events, %s raw rows, %s after FINAL", rounds, want, raw, final)
}

const sentAtPlaceholder = "SENT_AT"

// postWithClient posts a batch without failing the test, so goroutines can use it.
func postWithClient(t *testing.T, client *http.Client, origin, key, body string) (int, []byte) {
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, origin+"/v1/batch", strings.NewReader(body))
	if err != nil {
		return 0, []byte(err.Error())
	}
	request.Header.Set("Authorization", "Bearer "+key)
	response, err := client.Do(request)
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

// acceptedProblem describes why a batch response is not HTTP 200 with one
// accepted result per event, or returns "".
func acceptedProblem(status int, response []byte, events int) string {
	var parsed struct {
		Results []integrationResult `json:"results"`
	}
	if status != http.StatusOK || json.Unmarshal(response, &parsed) != nil {
		return fmt.Sprintf("HTTP %d %s", status, response)
	}
	if len(parsed.Results) != events {
		return fmt.Sprintf("%d results for %d events", len(parsed.Results), events)
	}
	for _, result := range parsed.Results {
		if result.Status != "accepted" {
			return fmt.Sprintf("result %+v", result)
		}
	}
	return ""
}
