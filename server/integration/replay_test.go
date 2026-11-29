//go:build integration

package integration

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/risyadul/path/server/internal/replaywire"
)

// The M4 replay path end to end: settings turn replay on through the API,
// the collector stores uploaded chunks in SeaweedFS and indexes them, and
// the API lists, describes and streams them and uses a stored frame as the
// heatmap background.
func TestComposeReplayRoundTrip(t *testing.T) {
	projectID := composeEnv(t, "migrate", "PATH_BOOTSTRAP_PROJECT_ID")
	email, password := bootstrapAdmin(t)
	client := &http.Client{Timeout: 20 * time.Second}
	origin := baseURL(t)
	status, headers, body := apiCall(t, client, "POST", origin+"/api/v1/auth/login", "", loginJSON(email, password), true)
	if status != http.StatusNoContent {
		t.Fatalf("login returned HTTP %d: %s", status, body)
	}
	cookie := sessionCookie(headers)
	base := origin + "/api/v1/projects/" + projectID

	status, headers, previous := apiCall(t, client, "GET", base+"/settings", cookie, "", false)
	if status != http.StatusOK || headers.Get("ETag") == "" {
		t.Fatalf("settings returned HTTP %d, ETag %q: %s", status, headers.Get("ETag"), previous)
	}
	etag := headers.Get("ETag")
	t.Cleanup(func() {
		var restore map[string]any
		if err := json.Unmarshal([]byte(previous), &restore); err != nil {
			t.Error(err)
			return
		}
		delete(restore, "updated_at")
		raw, _ := json.Marshal(restore)
		// t.Context is already canceled while cleanups run.
		ctx := context.Background()
		current, err := settingsRequest(ctx, client, http.MethodGet, base, cookie, "", nil)
		if err != nil {
			t.Error(err)
			return
		}
		response, err := settingsRequest(ctx, client, http.MethodPut, base, cookie, current.Header.Get("ETag"), raw)
		if err != nil {
			t.Error(err)
			return
		}
		if response.StatusCode != http.StatusOK {
			t.Errorf("restore settings returned HTTP %d", response.StatusCode)
		}
	})
	settings := `{"replay":{"enabled":true,"sample_rate":1,"max_fps":1,"quality_wifi":"medium","quality_cellular":"low",` +
		`"cellular_allowed":false,"retention_days":30},"masking_rules":[],"blocked_app_versions":[],"kill_switch":false}`
	response, err := settingsRequest(t.Context(), client, http.MethodPut, base, cookie, etag, []byte(settings))
	if err != nil || response.StatusCode != http.StatusOK || response.Header.Get("ETag") == etag {
		t.Fatalf("enable replay: %v, %+v", err, response)
	}
	// A second editor still holding the old ETag cannot overwrite the change.
	if response, err := settingsRequest(t.Context(), client, http.MethodPut, base, cookie, etag, []byte(settings)); err != nil || response.StatusCode != http.StatusConflict {
		t.Fatalf("stale If-Match: %v, %+v", err, response)
	}

	sessionID, anonymousID := uuidV7(), uuidV7()
	screen := "ReplayIT-" + sessionID[24:]
	start := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Millisecond)
	chunks := []*replaywire.Chunk{replayFixtureChunk(sessionID, anonymousID, screen, 0, start), replayFixtureChunk(sessionID, anonymousID, screen, 1, start.Add(30*time.Second))}
	t.Cleanup(func() {
		clickHouseExec(t, fmt.Sprintf("ALTER TABLE path.replay_index DELETE WHERE session_id = '%s' SETTINGS mutations_sync = 1", sessionID), "")
		clickHouseExec(t, fmt.Sprintf("ALTER TABLE path.events DELETE WHERE session_id = '%s' SETTINGS mutations_sync = 1", sessionID), "")
	})

	// The collector picks up settings within its 30 s refresh.
	deadline := time.Now().Add(45 * time.Second)
	for {
		status, body := uploadReplay(t, chunks[0])
		if status == http.StatusOK {
			break
		}
		if status != http.StatusForbidden || time.Now().After(deadline) {
			t.Fatalf("first upload returned HTTP %d: %s", status, body)
		}
		time.Sleep(2 * time.Second)
	}
	for _, chunk := range []*replaywire.Chunk{chunks[1], chunks[0]} {
		if status, body := uploadReplay(t, chunk); status != http.StatusOK || !strings.Contains(body, `"accepted"`) {
			t.Fatalf("upload of chunk %d returned HTTP %d: %s", chunk.ChunkIndex, status, body)
		}
	}
	// The first stored copy wins, and a session keeps one anonymous ID.
	changed := replayFixtureChunk(sessionID, anonymousID, screen, 1, start.Add(31*time.Second))
	if status, body := uploadReplay(t, changed); status != http.StatusConflict || !strings.Contains(body, `"chunk_conflict"`) {
		t.Fatalf("changed resend of chunk 1 returned HTTP %d: %s", status, body)
	}
	if status, body := uploadReplay(t, replayFixtureChunk(sessionID, uuidV7(), screen, 2, start.Add(60*time.Second))); status != http.StatusConflict ||
		!strings.Contains(body, `"session_conflict"`) {
		t.Fatalf("chunk 2 with another anonymous ID returned HTTP %d: %s", status, body)
	}

	// Taps on the same screen for the heatmap.
	var taps []map[string]any
	for i, x := range []float64{10, 12, 200} {
		taps = append(taps, eventRow(projectID, newUUID(t), "$tap", start.Add(time.Duration(i)*time.Second), map[string]any{
			"session_id": sessionID, "anonymous_id": anonymousID, "person_id": anonymousID, "screen_name": screen,
			"element_selector": "LinearLayout:eq(0)>Button:eq(0)#pay", "element_interaction": "tap", "element_target_class": "Button",
			"element_bounds_x": 0, "element_bounds_y": 100, "element_bounds_w": 360, "element_bounds_h": 48,
			"element_x_dp": x, "element_y_dp": 20, "screen_width": 360, "screen_height": 800,
			"properties": fmt.Sprintf(`{"$rage_tap":"%t","$dead_tap":"false"}`, i < 2),
		}))
	}
	seedEvents(t, taps)

	day := time.Now().UTC().Format(time.DateOnly)
	var list struct {
		Replays []struct {
			SessionID  string   `json:"session_id"`
			ChunkCount int      `json:"chunk_count"`
			Screens    []string `json:"screens"`
			FrameCount int      `json:"frame_count"`
			TouchCount int      `json:"touch_count"`
			PersonID   string   `json:"person_id"`
		} `json:"replays"`
	}
	getJSON(t, client, base+"/replays?date_from="+day+"&date_to="+day+"&screen="+screen, cookie, http.StatusOK, &list)
	if len(list.Replays) != 1 || list.Replays[0].SessionID != sessionID || list.Replays[0].ChunkCount != 2 ||
		list.Replays[0].FrameCount != 2 || list.Replays[0].TouchCount != 4 || strings.Join(list.Replays[0].Screens, ",") != screen {
		t.Fatalf("replays %+v", list.Replays)
	}

	var manifest struct {
		Chunks []struct {
			Index int    `json:"index"`
			URL   string `json:"url"`
		} `json:"chunks"`
		Events []struct {
			Event string `json:"event"`
			Rage  bool   `json:"rage"`
		} `json:"events"`
	}
	getJSON(t, client, base+"/replays/"+sessionID, cookie, http.StatusOK, &manifest)
	if len(manifest.Chunks) != 2 || manifest.Chunks[1].Index != 1 || len(manifest.Events) != 3 || !manifest.Events[0].Rage {
		t.Fatalf("manifest %+v", manifest)
	}

	// Go's transport decompresses the gzip body like a browser does.
	status, headers, chunkBody := apiCall(t, client, "GET", origin+manifest.Chunks[1].URL, cookie, "", false)
	if status != http.StatusOK || headers.Get("Content-Type") != "application/x-protobuf" {
		t.Fatalf("chunk returned HTTP %d %v", status, headers)
	}
	if !bytes.Equal([]byte(chunkBody), replaywire.Encode(chunks[1])) {
		t.Fatal("streamed chunk differs from the uploaded chunk")
	}

	var heatmap struct {
		Taps     int `json:"taps"`
		RageTaps int `json:"rage_taps"`
		Elements []struct {
			Selector string `json:"selector"`
			Taps     int    `json:"taps"`
		} `json:"elements"`
		Points []struct {
			X     float64 `json:"x_dp"`
			Y     float64 `json:"y_dp"`
			Count int     `json:"count"`
		} `json:"points"`
		Frame *struct {
			SessionID   string `json:"session_id"`
			ChunkIndex  int    `json:"chunk_index"`
			RecordIndex int    `json:"record_index"`
			ChunkURL    string `json:"chunk_url"`
		} `json:"frame"`
	}
	getJSON(t, client, base+"/heatmaps?date_from="+day+"&date_to="+day+"&screen="+screen+"&kind=rage", cookie, http.StatusOK, &heatmap)
	if heatmap.Taps != 3 || heatmap.RageTaps != 2 || len(heatmap.Elements) != 1 || heatmap.Elements[0].Taps != 3 {
		t.Fatalf("heatmap %+v", heatmap)
	}
	// The two rage taps land at x 10 and 12, y 120: the 8–12 and 12–16 dp bins.
	if len(heatmap.Points) != 2 || heatmap.Points[0].Count != 1 || heatmap.Points[1].Count != 1 ||
		heatmap.Points[0].X != 10 || heatmap.Points[1].X != 14 || heatmap.Points[0].Y != 122 {
		t.Fatalf("points %+v", heatmap.Points)
	}
	if heatmap.Frame == nil || heatmap.Frame.SessionID != sessionID || heatmap.Frame.ChunkIndex != 1 || heatmap.Frame.RecordIndex != 2 {
		t.Fatalf("frame %+v", heatmap.Frame)
	}

	// Another project's members cannot reach the chunk.
	otherProject := newUUID(t)
	seedProject(t, otherProject, email, true)
	if status, _, _ := apiCall(t, client, "GET", strings.Replace(origin+manifest.Chunks[1].URL, projectID, otherProject, 1), cookie, "", false); status != http.StatusNotFound {
		t.Fatalf("chunk through another project returned HTTP %d", status)
	}
}

// replayFixtureChunk holds a viewport, a screen change, a frame, a touch
// trail and a secure-window placeholder.
func replayFixtureChunk(sessionID, anonymousID, screen string, index uint64, start time.Time) *replaywire.Chunk {
	t0 := start.UnixMilli()
	return &replaywire.Chunk{
		SchemaVersion: 1, SessionID: sessionID, AnonymousID: anonymousID, ChunkIndex: index,
		StartedAtMs: t0, EndedAtMs: t0 + 2000,
		Context: replaywire.Context{AppVersion: "1.0.0", OSName: "Android", OSVersion: "16", DeviceModel: "Pixel 9",
			SDKName: "path-android", SDKVersion: "0.1.0"},
		Records: []replaywire.Record{
			{TMs: t0, Kind: replaywire.KindViewport, Viewport: &replaywire.Viewport{WidthDp: 360, HeightDp: 800}},
			{TMs: t0, Kind: replaywire.KindScreen, Screen: &replaywire.ScreenChange{Name: screen, Seq: index}},
			{TMs: t0 + 100, Kind: replaywire.KindFrame, Frame: &replaywire.Frame{Image: []byte("RIFF....WEBP"), Format: replaywire.ImageFormatWebP,
				WidthPx: 720, HeightPx: 1600, PxPerDp: 2}},
			{TMs: t0 + 500, Kind: replaywire.KindTouch, Touch: replaywire.Touch{Phase: 1, XDp: 20, YDp: 120}},
			{TMs: t0 + 600, Kind: replaywire.KindTouch, Touch: replaywire.Touch{Phase: 3, XDp: 20, YDp: 120}},
			{TMs: t0 + 1500, Kind: replaywire.KindFrame, Frame: &replaywire.Frame{}},
		},
	}
}

func uploadReplay(t *testing.T, chunk *replaywire.Chunk) (int, string) {
	t.Helper()
	var wire bytes.Buffer
	zip := gzip.NewWriter(&wire)
	zip.Write(replaywire.Encode(chunk))
	if err := zip.Close(); err != nil {
		t.Fatal(err)
	}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL(t)+"/v1/replay", &wire)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+writeKey(t))
	request.Header.Set("Content-Type", "application/x-protobuf")
	request.Header.Set("Content-Encoding", "gzip")
	response, err := (&http.Client{Timeout: 20 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(body)
}

// settingsRequest reads or saves project settings with If-Match.
func settingsRequest(ctx context.Context, client *http.Client, method, base, cookie, ifMatch string, body []byte) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, base+"/settings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Cookie", cookie)
	if method != http.MethodGet {
		request.Header.Set("X-Path-CSRF", "1")
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("If-Match", ifMatch)
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(io.Discard, response.Body)
	return response, errors.Join(err, response.Body.Close())
}
