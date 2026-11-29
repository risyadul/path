package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/risyadul/path/server/internal/clickhouse"
)

const (
	replayCursorVersion = "r1" // (started_at, session_id) of the replays list
	// A manifest lists at most this many chunks (about 40 hours at 30 s each).
	maxManifestChunks = 5000
	// and this many analytics events for the timeline.
	maxManifestEvents = 2000
	// Session events are read this far around the replay's time span.
	manifestEventSlack = 5 * time.Minute
	// Sessions whose first chunk starts in range are listed; chunks are read
	// this far outside the range so a session's later chunks still count.
	replayListSlack     = 24 * time.Hour
	maxListedScreens    = 50
	replayMaxResponse   = 8 << 20
	replayMaxReadRows   = 5_000_000
	replayIndexColumnsQ = `argMax(app_version, chunk_index) AS s_app_version, argMax(os_name, chunk_index) AS s_os_name,
		argMax(os_version, chunk_index) AS s_os_version, argMax(device_model, chunk_index) AS s_device_model,
		argMax(sdk_name, chunk_index) AS s_sdk_name, argMax(sdk_version, chunk_index) AS s_sdk_version`
)

type clickHouseReplays struct{ client rowReader }

func (s clickHouseReplays) read(ctx context.Context, sql string, params map[string]string, maxRows int, row func(json.RawMessage) error) error {
	settings := querySettings(maxRows, replayMaxResponse)
	settings["max_rows_to_read"] = strconv.Itoa(replayMaxReadRows)
	return s.client.ReadRows(ctx, clickhouse.ReadQuery{SQL: sql, Params: params, Settings: settings, MaxResponseBytes: replayMaxResponse}, row)
}

// sessionSummarySQL aggregates replay_index rows into one row per session.
// FINAL keeps the newest copy of a re-uploaded chunk. The person is the
// latest chunk's person, resolved through person_overrides like events.
// Aliases carry an s_ prefix so none shadows a replay_index column.
var sessionSummarySQL = `SELECT session_id,
		min(started_at) AS started, max(ended_at) AS ended,
		argMax(person_id, chunk_index) AS raw_pid,
		argMaxIf(user_id, chunk_index, isNotNull(user_id)) AS s_user_id,
		argMin(anonymous_id, chunk_index) AS s_anonymous_id,
		count() AS s_chunk_count,
		arraySlice(arrayDistinct(arrayFlatten(arrayMap(x -> x.2, arraySort(x -> x.1,
			groupArray((chunk_index, screen_names)))))), 1, ` + strconv.Itoa(maxListedScreens) + `) AS s_screens,
		sum(frame_count) AS s_frame_count, sum(secure_frame_count) AS s_secure_frame_count,
		sum(touch_count) AS s_touch_count, sum(event_count) AS s_event_count, sum(byte_size) AS s_byte_size,
		` + replayIndexColumnsQ

const resolvedSessionColumns = `toString(r.session_id) AS session_id,
	toUnixTimestamp64Milli(r.started) AS started_ms, toUnixTimestamp64Milli(r.ended) AS ended_ms,
	toString(if(o.canonical = ` + zeroUUID + `, r.raw_pid, o.canonical)) AS person_id,
	r.s_user_id AS user_id, toString(r.s_anonymous_id) AS anonymous_id, r.s_chunk_count AS chunk_count,
	r.s_screens AS screens, r.s_frame_count AS frame_count, r.s_secure_frame_count AS secure_frame_count,
	r.s_touch_count AS touch_count, r.s_event_count AS event_count, r.s_byte_size AS byte_size,
	r.s_app_version AS app_version, r.s_os_name AS os_name, r.s_os_version AS os_version,
	r.s_device_model AS device_model, r.s_sdk_name AS sdk_name, r.s_sdk_version AS sdk_version`

// buildReplaysSQL lists sessions whose first chunk starts in the range,
// newest first, reading one row more than the limit to detect another page.
func buildReplaysSQL(projectID string, q replaysQuery) (string, map[string]string) {
	p := newSQLParams(projectID)
	lower := q.rng.from.Add(-replayListSlack)
	if q.cutoff.After(lower) {
		lower = q.cutoff
	}
	having := "started >= " + p.bind("DateTime64(3, 'UTC')", chTime(q.rng.from)) +
		" AND started < " + p.bind("DateTime64(3, 'UTC')", chTime(q.rng.end))
	if q.screen != "" {
		having += " AND has(groupUniqArrayArray(screen_names), " + p.bind("String", q.screen) + ")"
	}
	if q.cursor != nil {
		having += "\n\t\tAND (started, session_id) < (fromUnixTimestamp64Milli(" + p.bind("Int64", strconv.FormatInt(q.cursor.millis, 10)) +
			", 'UTC'), " + p.bind("UUID", q.cursor.id) + ")"
	}
	where := "1"
	if q.personID != "" {
		where = "person_id = " + p.bind("UUID", q.personID)
	}
	sql := `SELECT * FROM (SELECT ` + resolvedSessionColumns + `
FROM (` + sessionSummarySQL + `
	FROM path.replay_index FINAL
	WHERE project_id = {project_id:UUID}
		AND started_at >= ` + p.bind("DateTime64(3, 'UTC')", chTime(lower)) + `
		AND started_at < ` + p.bind("DateTime64(3, 'UTC')", chTime(q.rng.end.Add(replayListSlack))) + `
	GROUP BY session_id
	HAVING ` + having + `
) AS r
LEFT JOIN (` + latestOverridesSQL + `) AS o ON r.raw_pid = o.person_id)
WHERE ` + where + `
ORDER BY started_ms DESC, session_id DESC
LIMIT ` + p.bind("UInt16", strconv.Itoa(q.limit+1)) + `
FORMAT JSONEachRow`
	return sql, p.values
}

type sessionRow struct {
	SessionID        string   `json:"session_id"`
	StartedMs        int64    `json:"started_ms"`
	EndedMs          int64    `json:"ended_ms"`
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
}

func (row sessionRow) summary() replaySummary {
	screens := row.Screens
	if screens == nil {
		screens = []string{}
	}
	return replaySummary{
		SessionID: row.SessionID, StartedAt: formatMillis(row.StartedMs), EndedAt: formatMillis(row.EndedMs),
		DurationMs: max(row.EndedMs-row.StartedMs, 0), PersonID: row.PersonID, UserID: row.UserID,
		AnonymousID: row.AnonymousID, ChunkCount: row.ChunkCount, Screens: screens,
		FrameCount: row.FrameCount, SecureFrameCount: row.SecureFrameCount, TouchCount: row.TouchCount,
		EventCount: row.EventCount, ByteSize: row.ByteSize, AppVersion: row.AppVersion, OSName: row.OSName,
		OSVersion: row.OSVersion, DeviceModel: row.DeviceModel, SDKName: row.SDKName, SDKVersion: row.SDKVersion,
		startedMs: row.StartedMs,
	}
}

func (s clickHouseReplays) Replays(ctx context.Context, projectID string, q replaysQuery) (replaysResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	sql, params := buildReplaysSQL(projectID, q)
	replays := []replaySummary{}
	err := s.read(ctx, sql, params, q.limit+1, func(raw json.RawMessage) error {
		var row sessionRow
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode replay: %w", err)
		}
		replays = append(replays, row.summary())
		return nil
	})
	if err != nil {
		return replaysResponse{}, fmt.Errorf("query replays: %w", err)
	}
	response := replaysResponse{Replays: replays}
	if len(replays) > q.limit {
		response.Replays = replays[:q.limit]
		last := replays[q.limit-1]
		next := encodeCursor(replayCursorVersion, last.startedMs, last.SessionID)
		response.NextCursor = &next
	}
	return response, nil
}

// buildReplaySessionSQL summarizes one session.
func buildReplaySessionSQL(projectID, sessionID string, cutoff time.Time) (string, map[string]string) {
	p := newSQLParams(projectID)
	sql := `SELECT ` + resolvedSessionColumns + `
FROM (` + sessionSummarySQL + `
	FROM path.replay_index FINAL
	WHERE project_id = {project_id:UUID} AND session_id = ` + p.named("session_id", "UUID", sessionID) + `
		AND started_at >= ` + p.bind("DateTime64(3, 'UTC')", chTime(cutoff)) + `
	GROUP BY session_id
) AS r
LEFT JOIN (` + latestOverridesSQL + `) AS o ON r.raw_pid = o.person_id
FORMAT JSONEachRow`
	return sql, p.values
}

func buildReplayChunksSQL(projectID, sessionID string, cutoff time.Time) (string, map[string]string) {
	p := newSQLParams(projectID)
	sql := `SELECT chunk_index, toUnixTimestamp64Milli(started_at) AS started_ms,
	toUnixTimestamp64Milli(ended_at) AS ended_ms, byte_size
FROM path.replay_index FINAL
WHERE project_id = {project_id:UUID} AND session_id = ` + p.named("session_id", "UUID", sessionID) + `
	AND started_at >= ` + p.bind("DateTime64(3, 'UTC')", chTime(cutoff)) + `
ORDER BY chunk_index
LIMIT ` + strconv.Itoa(maxManifestChunks) + `
FORMAT JSONEachRow`
	return sql, p.values
}

// buildSessionEventsSQL reads the session's events for the replay timeline.
// The session_id bloom filter and the time bounds keep the scan small;
// LIMIT 1 BY event_id drops retried copies without FINAL.
func buildSessionEventsSQL(projectID, sessionID string, from, to time.Time) (string, map[string]string) {
	p := newSQLParams(projectID)
	sql := `SELECT toString(event_id) AS event_id, event, type,
	toUnixTimestamp64Milli(timestamp) AS ts_ms, screen_name,
	toBool(JSONExtractString(properties, '$rage_tap') = 'true') AS rage,
	toBool(JSONExtractString(properties, '$dead_tap') = 'true') AS dead
FROM path.events
WHERE project_id = {project_id:UUID} AND session_id = ` + p.named("session_id", "UUID", sessionID) + `
	AND timestamp >= ` + p.bind("DateTime64(3, 'UTC')", chTime(from)) + `
	AND timestamp <= ` + p.bind("DateTime64(3, 'UTC')", chTime(to)) + `
ORDER BY timestamp, event_id
LIMIT 1 BY event_id
LIMIT ` + strconv.Itoa(maxManifestEvents+1) + `
FORMAT JSONEachRow`
	return sql, p.values
}

func (s clickHouseReplays) Replay(ctx context.Context, projectID, sessionID string, cutoff time.Time) (replayManifest, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	sql, params := buildReplaySessionSQL(projectID, sessionID, cutoff)
	var summary *replaySummary
	err := s.read(ctx, sql, params, 1, func(raw json.RawMessage) error {
		var row sessionRow
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode replay: %w", err)
		}
		found := row.summary()
		summary = &found
		return nil
	})
	if err != nil {
		return replayManifest{}, fmt.Errorf("query replay: %w", err)
	}
	if summary == nil {
		return replayManifest{}, errNotFound
	}
	manifest := replayManifest{Replay: *summary, Chunks: []replayChunkRef{}, Events: []replayEvent{}}

	sql, params = buildReplayChunksSQL(projectID, sessionID, cutoff)
	err = s.read(ctx, sql, params, maxManifestChunks, func(raw json.RawMessage) error {
		var row struct {
			Index     uint64 `json:"chunk_index"`
			StartedMs int64  `json:"started_ms"`
			EndedMs   int64  `json:"ended_ms"`
			ByteSize  uint64 `json:"byte_size"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode replay chunk: %w", err)
		}
		manifest.Chunks = append(manifest.Chunks, replayChunkRef{Index: row.Index, StartedAt: formatMillis(row.StartedMs),
			EndedAt: formatMillis(row.EndedMs), ByteSize: row.ByteSize})
		return nil
	})
	if err != nil {
		return replayManifest{}, fmt.Errorf("query replay chunks: %w", err)
	}

	start := time.UnixMilli(summary.startedMs).Add(-manifestEventSlack)
	end := time.UnixMilli(summary.startedMs + summary.DurationMs).Add(manifestEventSlack)
	sql, params = buildSessionEventsSQL(projectID, sessionID, start, end)
	err = s.read(ctx, sql, params, maxManifestEvents+1, func(raw json.RawMessage) error {
		var row struct {
			EventID string `json:"event_id"`
			Event   string `json:"event"`
			Type    string `json:"type"`
			TsMs    int64  `json:"ts_ms"`
			Screen  string `json:"screen_name"`
			Rage    bool   `json:"rage"`
			Dead    bool   `json:"dead"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode replay event: %w", err)
		}
		manifest.Events = append(manifest.Events, replayEvent{EventID: row.EventID, Event: row.Event, Type: row.Type,
			Timestamp: formatMillis(row.TsMs), ScreenName: nonEmpty(row.Screen), Rage: row.Rage, Dead: row.Dead})
		return nil
	})
	if err != nil {
		return replayManifest{}, fmt.Errorf("query replay events: %w", err)
	}
	if len(manifest.Events) > maxManifestEvents {
		manifest.Events = manifest.Events[:maxManifestEvents]
		manifest.EventsTruncated = true
	}
	return manifest, nil
}

func buildChunkKeySQL(projectID, sessionID string, index uint64, cutoff time.Time) (string, map[string]string) {
	p := newSQLParams(projectID)
	sql := `SELECT object_key
FROM path.replay_index FINAL
WHERE project_id = {project_id:UUID} AND session_id = ` + p.named("session_id", "UUID", sessionID) + `
	AND chunk_index = ` + p.bind("UInt64", strconv.FormatUint(index, 10)) + `
	AND started_at >= ` + p.bind("DateTime64(3, 'UTC')", chTime(cutoff)) + `
LIMIT 1
FORMAT JSONEachRow`
	return sql, p.values
}

func (s clickHouseReplays) ChunkKey(ctx context.Context, projectID, sessionID string, index uint64, cutoff time.Time) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	sql, params := buildChunkKeySQL(projectID, sessionID, index, cutoff)
	key := ""
	err := s.read(ctx, sql, params, 1, func(raw json.RawMessage) error {
		var row struct {
			Key string `json:"object_key"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode chunk key: %w", err)
		}
		key = row.Key
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("query chunk key: %w", err)
	}
	if key == "" {
		return "", errNotFound
	}
	return key, nil
}
