package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/s3"
	"github.com/risyadul/path/server/internal/s3/s3test"
)

const (
	testSessionID = "019bc460-d001-7000-8000-000000000001"
	testChunkKey  = "replay/" + testProjectID + "/2026/11/28/" + testSessionID + "/00000000.pb.gz"
)

// fakeSettings keeps project settings in memory.
type fakeSettings struct {
	mu    sync.Mutex
	saved map[string]projectSettings
	by    string
	saves int
}

func (f *fakeSettings) ProjectSettings(_ context.Context, projectID string) (projectSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s, ok := f.saved[projectID]; ok {
		return s, nil
	}
	return defaultSettings(), nil
}

func (f *fakeSettings) SaveProjectSettings(_ context.Context, projectID, userID string, expected *string, s projectSettings) (projectSettings, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	current, exists := f.saved[projectID]
	switch {
	case expected == nil && exists, expected != nil && !exists,
		expected != nil && exists && *current.UpdatedAt != *expected:
		return projectSettings{}, errSettingsConflict
	}
	f.saves++
	stamp := fmt.Sprintf("2026-11-29T12:00:%02dZ", f.saves)
	s.UpdatedAt = &stamp
	f.saved[projectID] = s
	f.by = userID
	return s, nil
}

func (f *fakeSettings) ReplayRetentions(context.Context) (map[string]int, error) {
	return map[string]int{testProjectID: defaultRetentionDays}, nil
}

// fakeReplays serves one session of testProjectID and records queries.
type fakeReplays struct {
	mu        sync.Mutex
	lastQuery replaysQuery
	keyCalls  []string
}

func (f *fakeReplays) Replays(_ context.Context, projectID string, q replaysQuery) (replaysResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastQuery = q
	if projectID != testProjectID {
		return replaysResponse{Replays: []replaySummary{}}, nil
	}
	return replaysResponse{Replays: []replaySummary{{SessionID: testSessionID, Screens: []string{"Home"}}}}, nil
}

func (f *fakeReplays) Replay(_ context.Context, projectID, sessionID string, _ time.Time) (replayManifest, error) {
	if projectID != testProjectID || sessionID != testSessionID {
		return replayManifest{}, errNotFound
	}
	return replayManifest{Replay: replaySummary{SessionID: sessionID, Screens: []string{}},
		Chunks: []replayChunkRef{{Index: 0}, {Index: 1}}, Events: []replayEvent{}}, nil
}

func (f *fakeReplays) ChunkKey(_ context.Context, projectID, sessionID string, index uint64, cutoff time.Time) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keyCalls = append(f.keyCalls, projectID+"/"+sessionID)
	if projectID != testProjectID || sessionID != testSessionID || index > 1 {
		return "", errNotFound
	}
	return strings.Replace(testChunkKey, "00000000", "0000000"+string(rune('0'+index)), 1), nil
}

type fakeHeatmaps struct{ last heatmapQuery }

func (f *fakeHeatmaps) HeatmapScreens(context.Context, string, dateRange) ([]heatmapScreen, error) {
	return []heatmapScreen{{ScreenName: "Home", Taps: 3}}, nil
}

func (f *fakeHeatmaps) Heatmap(_ context.Context, _ string, q heatmapQuery) (heatmapResponse, error) {
	f.last = q
	return heatmapResponse{ScreenName: q.screen, Kind: q.kind, Elements: []heatmapElement{}, Points: []heatmapPoint{},
		Frame: &heatmapFrame{SessionID: testSessionID, ChunkIndex: 1, RecordIndex: 4}}, nil
}

func TestReplaysRequireMembership(t *testing.T) {
	ts := newTestServer(t)
	cookie := ts.login(t)
	paths := []string{
		"/replays?date_from=2026-11-01&date_to=2026-11-29",
		"/replays/" + testSessionID,
		"/replays/" + testSessionID + "/chunks/0",
		"/heatmaps/screens?date_from=2026-11-01&date_to=2026-11-29",
		"/heatmaps?date_from=2026-11-01&date_to=2026-11-29&screen=Home",
		"/settings",
	}
	for _, path := range paths {
		if response := ts.do(request{method: "GET", path: "/api/v1/projects/" + otherProject + path, cookie: cookie}); response.Code != 404 {
			t.Errorf("%s in another project: HTTP %d %s", path, response.Code, response.Body)
		}
		if response := ts.do(request{method: "GET", path: "/api/v1/projects/" + testProjectID + path}); response.Code != 401 {
			t.Errorf("%s without a session: HTTP %d", path, response.Code)
		}
	}
	if len(ts.replays.keyCalls) != 0 {
		t.Fatal("a chunk key was read for a project the user cannot see")
	}
}

func TestReplayList(t *testing.T) {
	ts := newTestServer(t)
	cookie := ts.login(t)
	base := "/api/v1/projects/" + testProjectID + "/replays"
	response := ts.do(request{method: "GET", cookie: cookie,
		path: base + "?date_from=2026-11-01&date_to=2026-11-29&person_id=" + strings.ToUpper(testPersonID) + "&screen=Home&limit=10"})
	if response.Code != 200 {
		t.Fatalf("HTTP %d %s", response.Code, response.Body)
	}
	q := ts.replays.lastQuery
	if q.personID != testPersonID || q.screen != "Home" || q.limit != 10 || !q.cutoff.Equal(ts.clock.now().AddDate(0, 0, -30)) {
		t.Fatalf("query %+v", q)
	}
	// A viewer reads replays of a project they can see.
	if response := ts.do(request{method: "GET", cookie: cookie,
		path: "/api/v1/projects/" + viewerProject + "/replays?date_from=2026-11-01&date_to=2026-11-29"}); response.Code != 200 {
		t.Fatalf("viewer: HTTP %d", response.Code)
	}
	for _, query := range []string{"", "?date_from=2026-11-29&date_to=2026-11-01", "?date_from=2025-01-01&date_to=2026-11-29",
		"?date_from=2026-11-01&date_to=2026-11-29&person_id=nope", "?date_from=2026-11-01&date_to=2026-11-29&limit=500",
		"?date_from=2026-11-01&date_to=2026-11-29&cursor=" + encodeCursor(personCursorVersion, 1, testPersonID)} {
		if response := ts.do(request{method: "GET", cookie: cookie, path: base + query}); response.Code != 400 {
			t.Errorf("%q: HTTP %d %s", query, response.Code, response.Body)
		}
	}
}

func TestReplayManifestLinksChunks(t *testing.T) {
	ts := newTestServer(t)
	cookie := ts.login(t)
	response := ts.do(request{method: "GET", cookie: cookie, path: "/api/v1/projects/" + testProjectID + "/replays/" + strings.ToUpper(testSessionID)})
	if response.Code != 200 {
		t.Fatalf("HTTP %d %s", response.Code, response.Body)
	}
	var manifest replayManifest
	if err := json.Unmarshal(response.Body.Bytes(), &manifest); err != nil {
		t.Fatal(err)
	}
	want := "/api/v1/projects/" + testProjectID + "/replays/" + testSessionID + "/chunks/1"
	if len(manifest.Chunks) != 2 || manifest.Chunks[1].URL != want {
		t.Fatalf("chunks %+v", manifest.Chunks)
	}
	for _, path := range []string{"/replays/not-a-uuid", "/replays/" + otherProject} {
		if response := ts.do(request{method: "GET", cookie: cookie, path: "/api/v1/projects/" + testProjectID + path}); response.Code != 404 {
			t.Errorf("%s: HTTP %d", path, response.Code)
		}
	}
}

func TestReplayChunkStreamsStoredObject(t *testing.T) {
	ts := newTestServer(t)
	cookie := ts.login(t)
	store := s3test.New(t)
	ts.api.objects = s3.New(store.Config(), 2)
	body := []byte("\x1f\x8bfake-gzip-chunk")
	store.PutObject(testChunkKey, s3test.Object{Body: body, ContentType: "application/x-protobuf", ContentEncoding: "gzip"})
	// The same session ID in another project's prefix must never be served.
	store.PutObject(strings.Replace(testChunkKey, testProjectID, otherProject, 1), s3test.Object{Body: []byte("other")})

	base := "/api/v1/projects/" + testProjectID + "/replays/" + testSessionID + "/chunks/"
	response := ts.do(request{method: "GET", cookie: cookie, path: base + "0"})
	if response.Code != 200 || response.Body.String() != string(body) {
		t.Fatalf("HTTP %d %q", response.Code, response.Body)
	}
	header := response.Header()
	if header.Get("Content-Encoding") != "gzip" || header.Get("Content-Type") != "application/x-protobuf" ||
		!strings.HasPrefix(header.Get("Cache-Control"), "private") || header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers %v", header)
	}

	tests := []struct {
		path   string
		status int
	}{
		{base + "1", 404},  // indexed, object gone (retention)
		{base + "2", 404},  // not indexed
		{base + "01", 404}, // non-canonical index
		{base + "-1", 404},
		{base + "1000001", 404},
		{"/api/v1/projects/" + otherProject + "/replays/" + testSessionID + "/chunks/0", 404},
	}
	for _, test := range tests {
		if response := ts.do(request{method: "GET", cookie: cookie, path: test.path}); response.Code != test.status {
			t.Errorf("%s: HTTP %d, want %d", test.path, response.Code, test.status)
		}
	}

	store.SetFailure(http.StatusInternalServerError)
	if response := ts.do(request{method: "GET", cookie: cookie, path: base + "0"}); response.Code != 503 {
		t.Fatalf("store down: HTTP %d", response.Code)
	}
	ts.api.objects = nil
	if response := ts.do(request{method: "GET", cookie: cookie, path: base + "0"}); response.Code != 503 {
		t.Fatalf("store not configured: HTTP %d", response.Code)
	}
}

func TestHeatmapHandlers(t *testing.T) {
	ts := newTestServer(t)
	cookie := ts.login(t)
	base := "/api/v1/projects/" + testProjectID + "/heatmaps"
	response := ts.do(request{method: "GET", cookie: cookie, path: base + "?date_from=2026-11-01&date_to=2026-11-29&screen=Home&kind=rage"})
	if response.Code != 200 {
		t.Fatalf("HTTP %d %s", response.Code, response.Body)
	}
	var result heatmapResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Kind != heatmapRage || result.Frame == nil ||
		result.Frame.ChunkURL != "/api/v1/projects/"+testProjectID+"/replays/"+testSessionID+"/chunks/1" {
		t.Fatalf("heatmap %+v", result)
	}
	if ts.heatmaps.last.kind != heatmapRage || !ts.heatmaps.last.cutoff.Equal(ts.clock.now().AddDate(0, 0, -30)) {
		t.Fatalf("query %+v", ts.heatmaps.last)
	}
	for _, query := range []string{"?date_from=2026-11-01&date_to=2026-11-29", "?date_from=2026-11-01&date_to=2026-11-29&screen=Home&kind=hot",
		"?date_from=2026-01-01&date_to=2026-11-29&screen=Home"} {
		if response := ts.do(request{method: "GET", cookie: cookie, path: base + query}); response.Code != 400 {
			t.Errorf("%q: HTTP %d", query, response.Code)
		}
	}
	if response := ts.do(request{method: "GET", cookie: cookie, path: base + "/screens?date_from=2026-11-01&date_to=2026-11-29"}); response.Code != 200 ||
		!strings.Contains(response.Body.String(), `"screen_name":"Home"`) {
		t.Fatalf("screens: HTTP %d %s", response.Code, response.Body)
	}
}

func TestSettingsRoles(t *testing.T) {
	ts := newTestServer(t)
	cookie := ts.login(t)
	path := "/api/v1/projects/" + testProjectID + "/settings"
	response := ts.do(request{method: "GET", cookie: cookie, path: path})
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"enabled":false`) || !strings.Contains(response.Body.String(), `"updated_at":null`) {
		t.Fatalf("defaults: HTTP %d %s", response.Code, response.Body)
	}
	valid := `{"replay":{"enabled":true,"sample_rate":0.25,"max_fps":2,"quality_wifi":"high","quality_cellular":"low",
		"cellular_allowed":false,"retention_days":14},"masking_rules":[ {"match":{"path_id":"promo"}, "action":"unmask"} ],
		"blocked_app_versions":["1.0.0"],"kill_switch":false}`
	etag := response.Header().Get("ETag")
	response = ts.do(request{method: "PUT", cookie: cookie, csrf: true, path: path, body: valid, headers: map[string]string{"If-Match": etag}})
	if response.Code != 200 || ts.settings.by != testUserID {
		t.Fatalf("save: HTTP %d %s", response.Code, response.Body)
	}
	saved := ts.settings.saved[testProjectID]
	if string(saved.MaskingRules) != `[{"match":{"path_id":"promo"},"action":"unmask"}]` || saved.Replay.RetentionDays != 14 {
		t.Fatalf("saved %+v", saved)
	}
	// Retention changes what the replay endpoints show.
	ts.do(request{method: "GET", cookie: cookie, path: "/api/v1/projects/" + testProjectID + "/replays?date_from=2026-11-01&date_to=2026-11-29"})
	if !ts.replays.lastQuery.cutoff.Equal(ts.clock.now().AddDate(0, 0, -14)) {
		t.Fatalf("cutoff %v", ts.replays.lastQuery.cutoff)
	}

	etag = response.Header().Get("ETag")
	if response := ts.do(request{method: "PUT", cookie: cookie, csrf: true, path: "/api/v1/projects/" + viewerProject + "/settings", body: valid,
		headers: map[string]string{"If-Match": `"none"`}}); response.Code != 403 {
		t.Fatalf("viewer: HTTP %d", response.Code)
	}
	if response := ts.do(request{method: "GET", cookie: cookie, path: "/api/v1/projects/" + viewerProject + "/settings"}); response.Code != 200 {
		t.Fatalf("viewer read: HTTP %d", response.Code)
	}
	if response := ts.do(request{method: "PUT", cookie: cookie, path: path, body: valid}); response.Code != 403 {
		t.Fatalf("without CSRF header: HTTP %d", response.Code)
	}

	invalidBodies := map[string]string{
		"sample rate above 1":   strings.Replace(valid, `0.25`, `1.5`, 1),
		"fps above 5":           strings.Replace(valid, `"max_fps":2`, `"max_fps":9`, 1),
		"unknown quality":       strings.Replace(valid, `"high"`, `"ultra"`, 1),
		"retention 0":           strings.Replace(valid, `"retention_days":14`, `"retention_days":0`, 1),
		"retention above 365":   strings.Replace(valid, `"retention_days":14`, `"retention_days":400`, 1),
		"rule without match":    strings.Replace(valid, `{"path_id":"promo"}`, `{}`, 1),
		"unknown rule match":    strings.Replace(valid, `"path_id"`, `"text"`, 1),
		"unknown action":        strings.Replace(valid, `"unmask"`, `"blur"`, 1),
		"masking rules missing": `{"replay":{"enabled":false,"sample_rate":0,"max_fps":1,"quality_wifi":"low","quality_cellular":"low","cellular_allowed":false,"retention_days":30},"blocked_app_versions":[],"kill_switch":false}`,
		"unknown field":         strings.Replace(valid, `"kill_switch"`, `"surprise":1,"kill_switch"`, 1),
		"duplicate versions":    strings.Replace(valid, `["1.0.0"]`, `["1.0.0","1.0.0"]`, 1),
		"not JSON":              `{`,
	}
	for name, body := range invalidBodies {
		if response := ts.do(request{method: "PUT", cookie: cookie, csrf: true, path: path, body: body, headers: map[string]string{"If-Match": etag}}); response.Code != 400 {
			t.Errorf("%s: HTTP %d %s", name, response.Code, response.Body)
		}
	}
}

// Concurrent editors cannot overwrite each other's settings.
func TestSettingsRequireIfMatch(t *testing.T) {
	ts := newTestServer(t)
	cookie := ts.login(t)
	path := "/api/v1/projects/" + testProjectID + "/settings"
	body := `{"replay":{"enabled":false,"sample_rate":0,"max_fps":1,"quality_wifi":"medium","quality_cellular":"low",
		"cellular_allowed":false,"retention_days":30},"masking_rules":[],"blocked_app_versions":[],"kill_switch":true}`
	put := func(ifMatch string) *httptest.ResponseRecorder {
		headers := map[string]string{}
		if ifMatch != "" {
			headers["If-Match"] = ifMatch
		}
		return ts.do(request{method: "PUT", cookie: cookie, csrf: true, path: path, body: body, headers: headers})
	}
	get := ts.do(request{method: "GET", cookie: cookie, path: path})
	if get.Header().Get("ETag") != `"none"` {
		t.Fatalf("ETag of unsaved settings %q", get.Header().Get("ETag"))
	}
	if response := put(""); response.Code != 428 || !strings.Contains(response.Body.String(), `"precondition_required"`) {
		t.Fatalf("without If-Match: HTTP %d %s", response.Code, response.Body)
	}
	first := put(`"none"`)
	if first.Code != 200 || first.Header().Get("ETag") != `"2026-11-29T12:00:01Z"` {
		t.Fatalf("first save: HTTP %d, ETag %q", first.Code, first.Header().Get("ETag"))
	}
	for _, stale := range []string{`"none"`, `"2026-11-29T11:00:00Z"`, `W/"2026-11-29T12:00:01Z"`, `*`, `garbage`} {
		if response := put(stale); response.Code != 409 || !strings.Contains(response.Body.String(), `"settings_conflict"`) {
			t.Fatalf("If-Match %s: HTTP %d %s", stale, response.Code, response.Body)
		}
	}
	if response := put(first.Header().Get("ETag")); response.Code != 200 || response.Header().Get("ETag") != `"2026-11-29T12:00:02Z"` {
		t.Fatalf("second save: HTTP %d %s", response.Code, response.Body)
	}
	if get := ts.do(request{method: "GET", cookie: cookie, path: path}); get.Header().Get("ETag") != `"2026-11-29T12:00:02Z"` {
		t.Fatalf("ETag after saves %q", get.Header().Get("ETag"))
	}
}

func TestSettingsAdminRoles(t *testing.T) {
	for role, allowed := range map[string]bool{roleOwner: true, roleAdmin: true, roleEditor: false, roleViewer: false} {
		if canAdminister(role) != allowed {
			t.Errorf("canAdminister(%s) = %v", role, !allowed)
		}
	}
}
