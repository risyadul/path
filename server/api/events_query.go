package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/risyadul/path/server/internal/clickhouse"
)

type eventStore interface {
	LiveEvents(ctx context.Context, projectID string, after *liveCursor, limit int) ([]event, error)
	Event(ctx context.Context, projectID, eventID string) (event, error)
}

type rowReader interface {
	ReadRows(ctx context.Context, q clickhouse.ReadQuery, row func(json.RawMessage) error) error
}

type clickHouseEvents struct{ client rowReader }

const (
	// Live rows carry properties up to this size; larger ones are cut and
	// flagged, and the detail endpoint returns them whole.
	liveMaxPropertiesBytes = 32 << 10
	liveMaxResponseBytes   = 16 << 20
	detailMaxResponseBytes = 4 << 20
	// Ingest drops events older than 7 days, so this bound only prunes partitions.
	liveTimestampWindow = "INTERVAL 8 DAY"
)

// queryTimeout bounds each API read. ClickHouse stops a query at
// max_execution_time; the 15 s profile maximum (migration 0004) is a
// server-side cap, and the API's deadline cancels the HTTP request, which
// cancels the query, in case ClickHouse does not stop in time.
const queryTimeout = 10 * time.Second

// liveOverlapMillis re-reads events received shortly before the cursor, which
// async inserts can make visible after newer rows were already returned.
const liveOverlapMillis = 5000

// querySettings apply to every API read. The settings profile also pins
// readonly and caps memory.
func querySettings(maxRows int, maxBytes int64) map[string]string {
	return map[string]string{
		"readonly": "2",
		"cancel_http_readonly_queries_on_client_close": "1",
		"max_execution_time":                           strconv.Itoa(int(queryTimeout / time.Second)),
		"timeout_overflow_mode":                        "throw",
		"max_result_rows":                              strconv.Itoa(maxRows),
		"max_result_bytes":                             strconv.FormatInt(maxBytes, 10),
		"result_overflow_mode":                         "throw",
		"output_format_json_quote_64bit_integers":      "0",
	}
}

func readQuery(sql string, params map[string]string, maxRows int, maxBytes int64) clickhouse.ReadQuery {
	return clickhouse.ReadQuery{SQL: sql, Params: params, Settings: querySettings(maxRows, maxBytes), MaxResponseBytes: maxBytes}
}

// JSONEachRow prints UUIDs as strings. Aliases never reuse a column name:
// ClickHouse resolves aliases everywhere in the query, so shadowing event_id
// or properties would change WHERE, ORDER BY and LIMIT BY.
const baseEventColumns = `event_id, event, type,
	toUnixTimestamp64Milli(timestamp) AS timestamp_ms,
	toUnixTimestamp64Milli(received_at) AS received_at_ms,
	anonymous_id, user_id, person_id, session_id,
	screen_name, screen_seq, previous_screen,
	app_version, app_build, os_name, os_version, device_model, device_manufacturer,
	network_type, network_carrier, locale, sdk_name, sdk_version,
	network_method, network_path, network_status, network_duration_ms`

const liveColumns = baseEventColumns + `,
	if(length(properties) > {max_properties:UInt32}, '', properties) AS properties_json,
	toBool(length(properties) > {max_properties:UInt32}) AS properties_truncated,
	` + elementColumns

const detailColumns = baseEventColumns + `, properties AS properties_json,
	toUnixTimestamp64Milli(client_timestamp) AS client_timestamp_ms,
	app_id, device_id, screen_width, screen_height, screen_density,
	` + elementDetailColumns

// ReplacingMergeTree may hold duplicate rows until merges run, so every query
// keeps one copy of each event_id with LIMIT 1 BY.
//
// Without a cursor the newest events come first. With a cursor the query
// re-reads a 5 s overlap before it and returns the oldest events ascending,
// but events after the cursor take every slot they need first, so a poll
// always moves forward even when the overlap alone exceeds the limit.
func liveSQL(withCursor bool) string {
	const where = `
FROM path.events
WHERE project_id = {project_id:UUID}
  AND timestamp >= now64(3) - ` + liveTimestampWindow + `
  AND received_at >= now64(3) - INTERVAL 24 HOUR`
	if !withCursor {
		return `SELECT ` + liveColumns + where + `
ORDER BY received_at DESC, event_id DESC
LIMIT 1 BY event_id
LIMIT {limit:UInt16}
FORMAT JSONEachRow`
	}
	return `SELECT * FROM (SELECT ` + liveColumns + `,
	toBool((received_at, event_id) > (fromUnixTimestamp64Milli({after_ms:Int64}, 'UTC'), {after_event_id:UUID})) AS after_cursor` + where + `
  AND received_at > fromUnixTimestamp64Milli({overlap_ms:Int64}, 'UTC')
ORDER BY after_cursor DESC, received_at ASC, event_id ASC
LIMIT 1 BY event_id
LIMIT {limit:UInt16})
ORDER BY received_at_ms ASC, event_id ASC
FORMAT JSONEachRow`
}

const detailSQL = `SELECT ` + detailColumns + `
FROM path.events
WHERE project_id = {project_id:UUID} AND event_id = {event_id:UUID}
ORDER BY received_at DESC
LIMIT 1
FORMAT JSONEachRow`

const overridesSQL = `SELECT person_id AS source_person_id,
	argMax(canonical_person_id, updated_at) AS canonical_person_id
FROM path.person_overrides
WHERE project_id = {project_id:UUID} AND has({person_ids:Array(UUID)}, person_id)
GROUP BY person_id
FORMAT JSONEachRow`

func (s clickHouseEvents) LiveEvents(ctx context.Context, projectID string, after *liveCursor, limit int) ([]event, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	params := map[string]string{
		"project_id":     projectID,
		"limit":          strconv.Itoa(limit),
		"max_properties": strconv.Itoa(liveMaxPropertiesBytes),
	}
	if after != nil {
		params["after_ms"] = strconv.FormatInt(after.receivedAtMs, 10)
		params["after_event_id"] = after.eventID
		params["overlap_ms"] = strconv.FormatInt(max(after.receivedAtMs-liveOverlapMillis, 0), 10)
	}
	events := make([]event, 0, limit)
	err := s.client.ReadRows(ctx, readQuery(liveSQL(after != nil), params, maxLiveLimit, liveMaxResponseBytes), func(raw json.RawMessage) error {
		var row eventRow
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode event row: %w", err)
		}
		events = append(events, row.toEvent(false))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query live events: %w", err)
	}
	if err := s.resolvePersons(ctx, projectID, events); err != nil {
		return nil, err
	}
	return events, nil
}

func (s clickHouseEvents) Event(ctx context.Context, projectID, eventID string) (event, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	var found *event
	err := s.client.ReadRows(ctx, readQuery(detailSQL, map[string]string{"project_id": projectID, "event_id": eventID}, 1, detailMaxResponseBytes), func(raw json.RawMessage) error {
		var row eventRow
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode event row: %w", err)
		}
		e := row.toEvent(true)
		found = &e
		return nil
	})
	if err != nil {
		return event{}, fmt.Errorf("query event: %w", err)
	}
	if found == nil {
		return event{}, errNotFound
	}
	events := []event{*found}
	if err := s.resolvePersons(ctx, projectID, events); err != nil {
		return event{}, err
	}
	return events[0], nil
}

// resolvePersons replaces person_id with the canonical person from identity
// merges (PLAN §10: coalesce(override.canonical_person_id, events.person_id)).
func (s clickHouseEvents) resolvePersons(ctx context.Context, projectID string, events []event) error {
	if len(events) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(events))
	quoted := make([]string, 0, len(events))
	for _, e := range events {
		if _, ok := canonicalUUID(e.PersonID); !ok || seen[e.PersonID] {
			continue
		}
		seen[e.PersonID] = true
		quoted = append(quoted, "'"+e.PersonID+"'")
	}
	if len(quoted) == 0 {
		return nil
	}
	canonical := make(map[string]string, len(quoted))
	// Array parameters use ClickHouse literal syntax; every element was checked as a UUID above.
	err := s.client.ReadRows(ctx, readQuery(overridesSQL,
		map[string]string{"project_id": projectID, "person_ids": "[" + strings.Join(quoted, ",") + "]"}, len(quoted), 1<<20), func(raw json.RawMessage) error {
		var row struct {
			PersonID  string `json:"source_person_id"`
			Canonical string `json:"canonical_person_id"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode person override: %w", err)
		}
		canonical[row.PersonID] = row.Canonical
		return nil
	})
	if err != nil {
		return fmt.Errorf("query person overrides: %w", err)
	}
	for i := range events {
		if id, ok := canonical[events[i].PersonID]; ok {
			events[i].PersonID = id
		}
	}
	return nil
}
