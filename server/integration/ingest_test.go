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
	"strings"
	"testing"
	"time"
)

// TestComposeBatchIsStoredOnce posts a batch through the edge, checks that
// ClickHouse holds every accepted event and identity row, and that resending
// the same batch_id does not store the events twice. The device clock runs ten
// minutes slow, so each attempt gets a different corrected timestamp and sort
// key; only the insert deduplication token can drop the retry.
func TestComposeBatchIsStoredOnce(t *testing.T) {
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
	if final != "3" || raw != "3" {
		t.Fatalf("stored %s rows (%s after FINAL), want 3 after a duplicate batch", raw, final)
	}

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
			status, body := sendIntegrationBatch(t, test.body)
			var parsed struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			}
			if status != http.StatusRequestEntityTooLarge || json.Unmarshal(body, &parsed) != nil ||
				parsed.Code != test.code || parsed.Message == "" {
				t.Fatalf("got HTTP %d %s", status, body)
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
	status, response := sendIntegrationBatch(t, body)
	var parsed struct {
		Results []integrationResult `json:"results"`
	}
	if status != http.StatusOK || json.Unmarshal(response, &parsed) != nil {
		t.Fatalf("got HTTP %d %s", status, response)
	}
	return parsed.Results
}

func sendIntegrationBatch(t *testing.T, body string) (int, []byte) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL(t)+"/v1/batch", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+writeKey(t))
	response, err := (&http.Client{Timeout: 30 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	payload, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, payload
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
