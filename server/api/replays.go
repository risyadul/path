package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/risyadul/path/server/internal/s3"
)

const (
	defaultReplaysLimit = 50
	maxReplaysLimit     = 200
	maxReplayRangeDays  = 366
	// The collector caps chunk_index at 1,000,000 (replaywire.MaxChunkIndex).
	maxReplayChunkIndex = 1_000_000
	chunkReadTimeout    = 30 * time.Second
)

// replaySummary describes one recorded session.
type replaySummary struct {
	SessionID        string   `json:"session_id"`
	StartedAt        string   `json:"started_at"`
	EndedAt          string   `json:"ended_at"`
	DurationMs       int64    `json:"duration_ms"`
	PersonID         string   `json:"person_id"`
	UserID           *string  `json:"user_id"`
	AnonymousID      string   `json:"anonymous_id"`
	ChunkCount       uint64   `json:"chunk_count"`
	Screens          []string `json:"screens"`
	FrameCount       uint64   `json:"frame_count"`
	SecureFrameCount uint64   `json:"secure_frame_count"`
	TouchCount       uint64   `json:"touch_count"`
	EventCount       uint64   `json:"event_count"`
	ByteSize         uint64   `json:"byte_size"`
	AppVersion       string   `json:"app_version"`
	OSName           string   `json:"os_name"`
	OSVersion        string   `json:"os_version"`
	DeviceModel      string   `json:"device_model"`
	SDKName          string   `json:"sdk_name"`
	SDKVersion       string   `json:"sdk_version"`

	startedMs int64
}

type replaysResponse struct {
	Replays    []replaySummary `json:"replays"`
	NextCursor *string         `json:"next_cursor"`
}

// replayChunkRef points the player at one stored chunk.
type replayChunkRef struct {
	Index     uint64 `json:"index"`
	StartedAt string `json:"started_at"`
	EndedAt   string `json:"ended_at"`
	ByteSize  uint64 `json:"byte_size"`
	URL       string `json:"url"`
}

// replayEvent is an analytics event of the session, for the timeline.
type replayEvent struct {
	EventID    string  `json:"event_id"`
	Event      string  `json:"event"`
	Type       string  `json:"type"`
	Timestamp  string  `json:"timestamp"`
	ScreenName *string `json:"screen_name"`
	Rage       bool    `json:"rage"`
	Dead       bool    `json:"dead"`
}

type replayManifest struct {
	Replay replaySummary    `json:"replay"`
	Chunks []replayChunkRef `json:"chunks"`
	Events []replayEvent    `json:"events"`
	// EventsTruncated is true when the session has more events than the manifest lists.
	EventsTruncated bool `json:"events_truncated"`
}

type replaysQuery struct {
	rng      dateRange
	personID string
	screen   string
	cursor   *keysetCursor
	limit    int
	// cutoff hides chunks older than the project's current replay retention.
	cutoff time.Time
}

// replayStore reads path.replay_index and the session's events.
type replayStore interface {
	Replays(ctx context.Context, projectID string, q replaysQuery) (replaysResponse, error)
	Replay(ctx context.Context, projectID, sessionID string, cutoff time.Time) (replayManifest, error)
	ChunkKey(ctx context.Context, projectID, sessionID string, index uint64, cutoff time.Time) (string, error)
}

// objectReader opens stored replay chunks; *s3.Client implements it.
type objectReader interface {
	Get(ctx context.Context, key string) (*s3.Object, error)
}

// retentionCutoff is the oldest chunk start the project's retention keeps.
func (a *api) retentionCutoff(ctx context.Context, projectID string) (time.Time, error) {
	settings, err := a.settings.ProjectSettings(ctx, projectID)
	if err != nil {
		return time.Time{}, err
	}
	return a.now().UTC().AddDate(0, 0, -settings.Replay.RetentionDays), nil
}

func (a *api) listReplays(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	query := r.URL.Query()
	q, err := parseReplaysQuery(query.Get("date_from"), query.Get("date_to"), query.Get("person_id"), query.Get("screen"))
	if err != nil {
		writeRequestError(w, err)
		return
	}
	if query.Has("cursor") {
		cursor, err := decodeCursorVersion(replayCursorVersion, query.Get("cursor"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_cursor", "The cursor is not valid.")
			return
		}
		q.cursor = &cursor
	}
	var ok bool
	if q.limit, ok = parseLimit(w, query.Get("limit"), defaultReplaysLimit, maxReplaysLimit); !ok {
		return
	}
	if q.cutoff, err = a.retentionCutoff(r.Context(), projectID); err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	result, err := a.replays.Replays(r.Context(), projectID, q)
	if err != nil {
		a.writeQueryError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func parseReplaysQuery(from, to, personID, screen string) (replaysQuery, error) {
	rng, err := parseDateRange(from, to, maxReplayRangeDays)
	if err != nil {
		return replaysQuery{}, err
	}
	q := replaysQuery{rng: rng, screen: screen}
	if personID != "" {
		id, ok := canonicalUUID(personID)
		if !ok {
			return replaysQuery{}, invalid("person_id must be a UUID.")
		}
		q.personID = id
	}
	if utf8.RuneCountInString(screen) > maxNameLength {
		return replaysQuery{}, invalid("screen must be at most %d characters.", maxNameLength)
	}
	return q, nil
}

func (a *api) replayManifest(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	sessionID, ok := canonicalUUID(r.PathValue("sessionId"))
	if !ok {
		writeNotFound(w)
		return
	}
	cutoff, err := a.retentionCutoff(r.Context(), projectID)
	if err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	manifest, err := a.replays.Replay(r.Context(), projectID, sessionID, cutoff)
	if err != nil {
		a.writeQueryError(w, r, err)
		return
	}
	for i := range manifest.Chunks {
		manifest.Chunks[i].URL = chunkURL(projectID, sessionID, manifest.Chunks[i].Index)
	}
	writeJSON(w, http.StatusOK, manifest)
}

func chunkURL(projectID, sessionID string, index uint64) string {
	return "/api/v1/projects/" + projectID + "/replays/" + sessionID + "/chunks/" + strconv.FormatUint(index, 10)
}

// replayChunk streams one stored chunk. The object key comes from the
// project's own index row, so a member of one project can never read
// another project's objects by guessing IDs.
func (a *api) replayChunk(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	sessionID, ok := canonicalUUID(r.PathValue("sessionId"))
	if !ok {
		writeNotFound(w)
		return
	}
	index, err := strconv.ParseUint(r.PathValue("chunkIndex"), 10, 64)
	if err != nil || index > maxReplayChunkIndex || strconv.FormatUint(index, 10) != r.PathValue("chunkIndex") {
		writeNotFound(w)
		return
	}
	if a.objects == nil {
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Replay storage is not configured.")
		return
	}
	cutoff, err := a.retentionCutoff(r.Context(), projectID)
	if err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	key, err := a.replays.ChunkKey(r.Context(), projectID, sessionID, index, cutoff)
	if err != nil {
		a.writeQueryError(w, r, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), chunkReadTimeout)
	defer cancel()
	object, err := a.objects.Get(ctx, key)
	if errors.Is(err, s3.ErrNotFound) {
		// Indexed but deleted by the retention job, or never written.
		writeNotFound(w)
		return
	}
	if err != nil {
		a.logger.Warn("replay chunk read failed", "error", err)
		writeError(w, http.StatusServiceUnavailable, "unavailable", "Replay storage is unavailable. Try again shortly.")
		return
	}
	defer object.Body.Close()
	header := w.Header()
	// Chunks are stored gzip-compressed; browsers decode the body before
	// the player reads the protobuf.
	header.Set("Content-Type", "application/x-protobuf")
	header.Set("Content-Encoding", "gzip")
	header.Set("Cache-Control", "private, max-age=300")
	header.Set("X-Content-Type-Options", "nosniff")
	if object.Size >= 0 {
		header.Set("Content-Length", strconv.FormatInt(object.Size, 10))
	}
	w.WriteHeader(http.StatusOK)
	if _, err := io.Copy(w, object.Body); err != nil {
		a.logger.Warn("replay chunk stream interrupted", "error", fmt.Errorf("copy chunk: %w", err))
	}
}
