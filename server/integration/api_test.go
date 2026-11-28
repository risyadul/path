//go:build integration

package integration

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

type liveResponse struct {
	Events []struct {
		EventID  string          `json:"event_id"`
		Event    string          `json:"event"`
		Element  json.RawMessage `json:"element"`
		Network  json.RawMessage `json:"network"`
		PersonID string          `json:"person_id"`
	} `json:"events"`
	NextCursor *string `json:"next_cursor"`
}

// TestComposeDashboardLiveEvents signs in through the edge and reads events
// seeded directly into ClickHouse.
func TestComposeDashboardLiveEvents(t *testing.T) {
	origin := baseURL(t)
	email, password := bootstrapAdmin(t)
	projectID, hiddenProject := newUUID(t), newUUID(t)
	seedProject(t, projectID, email, true)
	seedProject(t, hiddenProject, email, false)

	older, newer, duplicate := newUUID(t), newUUID(t), newUUID(t)
	now := time.Now().UTC()
	seedEvents(t, []map[string]any{
		eventRow(projectID, older, "Opened app", now.Add(-3*time.Second), nil),
		// A retried copy of the same event lands as a second row until merges run.
		eventRow(projectID, older, "Opened app", now.Add(-3*time.Second), nil),
		eventRow(projectID, newer, "$autocapture", now.Add(-2*time.Second), map[string]any{
			"element_selector": "Button#pay", "element_path_id": "p1", "element_interaction": "tap",
			"element_nodes": `[{"class":"android.widget.Button","text":"Pay"}]`, "element_target_text": "Pay",
		}),
		eventRow(hiddenProject, duplicate, "Hidden", now.Add(-time.Second), nil),
	})

	client := &http.Client{Timeout: 10 * time.Second}
	if status, _, _ := apiCall(t, client, "POST", origin+"/api/v1/auth/login", "", loginJSON(email, password), false); status != http.StatusForbidden {
		t.Fatalf("login without CSRF header returned HTTP %d", status)
	}
	if status, _, _ := apiCall(t, client, "POST", origin+"/api/v1/auth/login", "", loginJSON(email, "wrong-password-123"), true); status != http.StatusUnauthorized {
		t.Fatalf("wrong password returned HTTP %d", status)
	}
	status, headers, _ := apiCall(t, client, "POST", origin+"/api/v1/auth/login", "", loginJSON(email, password), true)
	cookie := sessionCookie(headers)
	if status != http.StatusNoContent || cookie == "" {
		t.Fatalf("login returned HTTP %d, cookie set %t", status, cookie != "")
	}
	if !strings.Contains(headers.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Fatalf("API response lacks the CSP header: %v", headers)
	}

	var me struct {
		Projects []struct{ ID string } `json:"projects"`
	}
	getJSON(t, client, origin+"/api/v1/me", cookie, http.StatusOK, &me)
	if !hasProject(me.Projects, projectID) || hasProject(me.Projects, hiddenProject) {
		t.Fatalf("/me projects = %v", me.Projects)
	}

	livePath := origin + "/api/v1/projects/" + projectID + "/events/live"
	var first liveResponse
	getJSON(t, client, livePath, cookie, http.StatusOK, &first)
	if len(first.Events) != 2 || first.Events[0].EventID != newer || first.Events[1].EventID != older || first.NextCursor == nil {
		t.Fatalf("live events = %+v", first)
	}
	if !strings.Contains(string(first.Events[0].Element), `"selector":"Button#pay"`) || string(first.Events[1].Element) != "null" {
		t.Fatalf("element mapping: %s / %s", first.Events[0].Element, first.Events[1].Element)
	}

	// With a cursor, events from the 5 s before it come back again (ascending) and the
	// cursor stays put until something newer arrives. Clients dedupe by event_id.
	var overlap liveResponse
	getJSON(t, client, livePath+"?after="+*first.NextCursor, cookie, http.StatusOK, &overlap)
	if len(overlap.Events) != 2 || overlap.Events[0].EventID != older || overlap.Events[1].EventID != newer ||
		overlap.NextCursor == nil || *overlap.NextCursor != *first.NextCursor {
		t.Fatalf("poll without new events = %+v", overlap)
	}

	latest := newUUID(t)
	seedEvents(t, []map[string]any{eventRow(projectID, latest, "Paid", time.Now().UTC(), nil)})
	var next liveResponse
	getJSON(t, client, livePath+"?limit=10&after="+*first.NextCursor, cookie, http.StatusOK, &next)
	if len(next.Events) != 3 || next.Events[2].EventID != latest || *next.NextCursor == *first.NextCursor {
		t.Fatalf("poll after a new event = %+v", next)
	}
	// A limit smaller than the overlap still returns the new event first.
	var progress liveResponse
	getJSON(t, client, livePath+"?limit=1&after="+*first.NextCursor, cookie, http.StatusOK, &progress)
	if len(progress.Events) != 1 || progress.Events[0].EventID != latest || *progress.NextCursor != *next.NextCursor {
		t.Fatalf("poll with limit 1 = %+v", progress)
	}

	var detail struct {
		EventID string `json:"event_id"`
		Element struct {
			Nodes []map[string]any `json:"nodes"`
		} `json:"element"`
	}
	getJSON(t, client, origin+"/api/v1/projects/"+projectID+"/events/"+newer, cookie, http.StatusOK, &detail)
	if detail.EventID != newer || len(detail.Element.Nodes) != 1 {
		t.Fatalf("event detail = %+v", detail)
	}

	for _, path := range []string{
		"/api/v1/projects/" + hiddenProject + "/events/live",
		"/api/v1/projects/" + hiddenProject + "/events/" + duplicate,
		"/api/v1/projects/" + projectID + "/events/" + duplicate,
	} {
		if status, _, _ := apiCall(t, client, "GET", origin+path, cookie, "", false); status != http.StatusNotFound {
			t.Fatalf("%s returned HTTP %d, want 404", path, status)
		}
	}
	if status, _, _ := apiCall(t, client, "GET", livePath, "", "", false); status != http.StatusUnauthorized {
		t.Fatalf("anonymous live request returned HTTP %d", status)
	}

	if status, _, _ := apiCall(t, client, "POST", origin+"/api/v1/auth/logout", cookie, "", true); status != http.StatusNoContent {
		t.Fatalf("logout returned HTTP %d", status)
	}
	if status, _, _ := apiCall(t, client, "GET", origin+"/api/v1/me", cookie, "", false); status != http.StatusUnauthorized {
		t.Fatalf("/me after logout returned HTTP %d", status)
	}
}

func TestComposeDashboardServing(t *testing.T) {
	origin := baseURL(t)
	client := &http.Client{Timeout: 5 * time.Second}
	for _, path := range []string{"/", "/live", "/users/someone"} {
		status, headers, body := apiCall(t, client, "GET", origin+path, "", "", false)
		if status != http.StatusOK || !strings.Contains(body, `<div id="root">`) || headers.Get("Cache-Control") != "no-cache" ||
			!strings.Contains(headers.Get("Content-Security-Policy"), "default-src 'self'") || headers.Get("X-Frame-Options") != "DENY" {
			t.Fatalf("%s returned HTTP %d, headers %v", path, status, headers)
		}
	}
	status, headers, body := apiCall(t, client, "GET", origin+"/", "", "", false)
	asset := between(body, `src="`, `"`)
	if status != http.StatusOK || !strings.HasPrefix(asset, "/assets/") {
		t.Fatalf("index.html references no hashed entry script: %q", asset)
	}
	status, headers, _ = apiCall(t, client, "GET", origin+asset, "", "", false)
	if status != http.StatusOK || headers.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("%s returned HTTP %d, Cache-Control %q", asset, status, headers.Get("Cache-Control"))
	}
	if status, _, body := apiCall(t, client, "GET", origin+"/assets/missing-0000.js", "", "", false); status != http.StatusNotFound || strings.Contains(body, "<html") {
		t.Fatalf("missing asset returned HTTP %d", status)
	}
}

func apiCall(t *testing.T, client *http.Client, method, url, cookie, body string, csrf bool) (int, http.Header, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if cookie != "" {
		request.Header.Set("Cookie", cookie)
	}
	if csrf {
		request.Header.Set("X-Path-CSRF", "1")
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, response.Header, string(raw)
}

func getJSON(t *testing.T, client *http.Client, url, cookie string, want int, out any) {
	t.Helper()
	status, _, body := apiCall(t, client, "GET", url, cookie, "", false)
	if status != want {
		t.Fatalf("GET %s returned HTTP %d: %s", url, status, body)
	}
	if err := json.Unmarshal([]byte(body), out); err != nil {
		t.Fatalf("GET %s: %v: %s", url, err, body)
	}
}

// sessionCookie returns the name=value pair. The cookie may be Secure, which a
// cookie jar would withhold over the plain-HTTP test listener.
func sessionCookie(headers http.Header) string {
	for _, cookie := range (&http.Response{Header: headers}).Cookies() {
		if cookie.Name == "__Host-path_session" || cookie.Name == "path_session" {
			return cookie.Name + "=" + cookie.Value
		}
	}
	return ""
}

func loginJSON(email, password string) string {
	raw, _ := json.Marshal(map[string]string{"email": email, "password": password})
	return string(raw)
}

func hasProject(projects []struct{ ID string }, id string) bool {
	for _, p := range projects {
		if p.ID == id {
			return true
		}
	}
	return false
}

func between(s, start, end string) string {
	_, after, ok := strings.Cut(s, start)
	if !ok {
		return ""
	}
	value, _, _ := strings.Cut(after, end)
	return value
}

func newUUID(t *testing.T) string {
	t.Helper()
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func bootstrapAdmin(t *testing.T) (string, string) {
	t.Helper()
	var resolved struct {
		Services map[string]struct {
			Environment map[string]string `json:"environment"`
		} `json:"services"`
	}
	if err := json.Unmarshal([]byte(compose(t, "config", "--format", "json")), &resolved); err != nil {
		t.Fatal(err)
	}
	env := resolved.Services["migrate"].Environment
	email, password := strings.ToLower(env["PATH_BOOTSTRAP_ADMIN_EMAIL"]), env["PATH_BOOTSTRAP_ADMIN_PASSWORD"]
	if email == "" || password == "" {
		t.Fatal("set PATH_BOOTSTRAP_ADMIN_EMAIL and PATH_BOOTSTRAP_ADMIN_PASSWORD in deploy/.env (see .env.example)")
	}
	return email, password
}

func seedProject(t *testing.T, projectID, email string, member bool) {
	t.Helper()
	sql := fmt.Sprintf("INSERT INTO projects (id, name) VALUES ('%s', 'integration %s');", projectID, projectID[:8])
	if member {
		sql += fmt.Sprintf(" INSERT INTO members (project_id, email, role, user_id) SELECT '%s', email, 'owner', id FROM users WHERE email = '%s';",
			projectID, strings.ReplaceAll(email, "'", "''"))
	}
	composeInput(t, sql, "exec", "-T", "postgres", "sh", "-c", `psql -v ON_ERROR_STOP=1 -q -U "$POSTGRES_USER" -d path`)
	t.Cleanup(func() {
		composeInput(t, fmt.Sprintf("DELETE FROM projects WHERE id = '%s';", projectID),
			"exec", "-T", "postgres", "sh", "-c", `psql -v ON_ERROR_STOP=1 -q -U "$POSTGRES_USER" -d path`)
		// Heavyweight mutation: lightweight DELETE is disabled on tables with projections.
		clickHouseExec(t, fmt.Sprintf("ALTER TABLE path.events DELETE WHERE project_id = '%s' SETTINGS mutations_sync = 1", projectID), "")
	})
}

func eventRow(projectID, eventID, name string, receivedAt time.Time, extra map[string]any) map[string]any {
	row := map[string]any{
		"event_id": eventID, "project_id": projectID, "event": name, "type": "track",
		"timestamp": receivedAt.Add(-time.Second).Format("2006-01-02 15:04:05.000"), "received_at": receivedAt.Format("2006-01-02 15:04:05.000"),
		"anonymous_id": "019bc460-0000-7000-8000-00000000000a", "person_id": "019bc460-0000-7000-8000-0000000000aa",
		"session_id": "019bc460-0000-7000-8000-0000000000bb", "properties": `{"source":"integration"}`,
		"screen_name": "Checkout", "os_name": "Android", "sdk_name": "path-android",
	}
	for key, value := range extra {
		row[key] = value
	}
	if extra != nil {
		row["type"] = "autocapture"
	}
	return row
}

func seedEvents(t *testing.T, rows []map[string]any) {
	t.Helper()
	var input strings.Builder
	for _, row := range rows {
		raw, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		input.Write(raw)
		input.WriteByte('\n')
	}
	clickHouseExec(t, "INSERT INTO path.events FORMAT JSONEachRow", input.String())
}

func clickHouseExec(t *testing.T, query, input string) {
	t.Helper()
	composeInput(t, input, "exec", "-T", "-e", "PATH_QUERY="+query, "clickhouse", "sh", "-c",
		`clickhouse-client --user "$CLICKHOUSE_USER" --password "$CLICKHOUSE_PASSWORD" --query "$PATH_QUERY"`)
}

func composeInput(t *testing.T, input string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "docker", append([]string{"compose", "-f", "../../deploy/docker-compose.yml"}, args...)...)
	command.Stdin = strings.NewReader(input)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("docker compose %s: %v\n%s", strings.Join(args[:min(len(args), 4)], " "), err, output)
	}
}
