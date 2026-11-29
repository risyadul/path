package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	defaultEventNamesLimit = 50
	maxEventNamesLimit     = 500
	maxPropertyKeys        = 500
	// Property keys are sampled from at most this many recent events.
	propertyKeySampleRows = 10_000
)

// Picker entries are stored event names (kind "event") or defined events
// (kind "defined", type "defined", with defined_event_id).
const (
	eventNameKindEvent   = "event"
	eventNameKindDefined = "defined"
)

type eventName struct {
	Event          string  `json:"event"`
	Type           string  `json:"type"`
	Kind           string  `json:"kind"`
	DefinedEventID *string `json:"defined_event_id,omitempty"`
	Count30d       uint64  `json:"count_30d"`
	// LastSeen is null for a defined event that matched nothing in 90 days.
	LastSeen *string `json:"last_seen"`
}

type propertyKey struct {
	Key  string `json:"key"`
	Kind string `json:"kind"`
}

// buildEventNamesSQL lists event names seen in the last 90 days, most
// frequent in the last 30 days first. count_30d counts distinct event IDs
// with uniq, which is approximate for large counts.
func buildEventNamesSQL(projectID, search string, limit int) (string, map[string]string) {
	p := newSQLParams(projectID)
	searchFilter := ""
	if search != "" {
		searchFilter = "\n  AND positionCaseInsensitiveUTF8(event, " + p.bind("String", search) + ") > 0"
	}
	sql := `SELECT event, argMax(type, timestamp) AS event_type,
	uniqIf(event_id, timestamp >= now64(3) - INTERVAL 30 DAY) AS count_30d,
	toUnixTimestamp64Milli(max(timestamp)) AS last_seen_ms
FROM path.events
WHERE project_id = {project_id:UUID}
  AND timestamp >= now64(3) - INTERVAL 90 DAY` + searchFilter + `
GROUP BY event
ORDER BY count_30d DESC, event ASC
LIMIT ` + p.bind("UInt16", strconv.Itoa(limit)) + `
FORMAT JSONEachRow`
	return sql, p.values
}

// buildPropertyKeysSQL samples the most recently received events of the
// last 30 days (optionally of one name) for top-level property keys, so new
// keys show up as soon as apps send them.
func buildPropertyKeysSQL(projectID, event string) (string, map[string]string) {
	p := newSQLParams(projectID)
	eventFilter := ""
	if event != "" {
		eventFilter = " AND event = " + p.bind("String", event)
	}
	sql := `SELECT key
FROM (SELECT arrayJoin(JSONExtractKeys(properties)) AS key
	FROM (SELECT properties FROM path.events
		WHERE project_id = {project_id:UUID} AND timestamp >= now64(3) - INTERVAL 30 DAY` + eventFilter + `
		ORDER BY received_at DESC
		LIMIT ` + strconv.Itoa(propertyKeySampleRows) + `))
GROUP BY key
ORDER BY count() DESC, key ASC
LIMIT ` + strconv.Itoa(maxPropertyKeys) + `
FORMAT JSONEachRow`
	return sql, p.values
}

func (s clickHouseAnalytics) EventNames(ctx context.Context, projectID, search string, limit int) ([]eventName, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	sql, params := buildEventNamesSQL(projectID, search, limit)
	names := []eventName{}
	err := s.read(ctx, sql, params, limit, func(raw json.RawMessage) error {
		var row struct {
			Event    string `json:"event"`
			Type     string `json:"event_type"`
			Count    uint64 `json:"count_30d"`
			LastSeen int64  `json:"last_seen_ms"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode event name: %w", err)
		}
		seen := formatMillis(row.LastSeen)
		names = append(names, eventName{Event: row.Event, Type: row.Type, Kind: eventNameKindEvent, Count30d: row.Count, LastSeen: &seen})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query event names: %w", err)
	}
	return names, nil
}

func (s clickHouseAnalytics) PropertyKeys(ctx context.Context, projectID, event string) ([]propertyKey, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	sql, params := buildPropertyKeysSQL(projectID, event)
	keys := []propertyKey{}
	err := s.read(ctx, sql, params, maxPropertyKeys, func(raw json.RawMessage) error {
		var row struct {
			Key string `json:"key"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode property key: %w", err)
		}
		keys = append(keys, propertyKey{Key: row.Key, Kind: filterKindProperty})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query property keys: %w", err)
	}
	for _, key := range contextKeys {
		keys = append(keys, propertyKey{Key: key, Kind: filterKindContext})
	}
	return keys, nil
}

func (a *api) eventNames(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	query := r.URL.Query()
	search := query.Get("search")
	if utf8.RuneCountInString(search) > maxNameLength {
		writeError(w, http.StatusBadRequest, "invalid_request", "search must be at most 255 characters.")
		return
	}
	limit, ok := parseLimit(w, query.Get("limit"), defaultEventNamesLimit, maxEventNamesLimit)
	if !ok {
		return
	}
	kind := query.Get("kind")
	if kind != "" && kind != eventNameKindEvent && kind != eventNameKindDefined {
		writeError(w, http.StatusBadRequest, "invalid_request", "kind must be event or defined.")
		return
	}
	names := []eventName{}
	if kind != eventNameKindEvent {
		defined, err := a.matchingDefinedEvents(r.Context(), projectID, search, limit)
		if err != nil {
			writeInternal(w, a.logger, r, err)
			return
		}
		if len(defined) > 0 {
			stats, err := a.analytics.DefinedEventStats(r.Context(), projectID, defined)
			if err != nil {
				a.writeQueryError(w, r, err)
				return
			}
			names = append(names, stats...)
		}
	}
	if kind != eventNameKindDefined {
		raw, err := a.analytics.EventNames(r.Context(), projectID, search, limit)
		if err != nil {
			a.writeQueryError(w, r, err)
			return
		}
		names = append(names, raw...)
	}
	writeJSON(w, http.StatusOK, map[string]any{"names": names})
}

// matchingDefinedEvents returns up to limit defined events whose name
// contains search (ignoring case), in name order.
func (a *api) matchingDefinedEvents(ctx context.Context, projectID, search string, limit int) ([]definedEvent, error) {
	all, err := a.definedEvents.ListDefinedEvents(ctx, projectID)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(search)
	matched := []definedEvent{}
	for _, d := range all {
		if len(matched) == limit {
			break
		}
		if strings.Contains(strings.ToLower(d.Name), needle) {
			matched = append(matched, d)
		}
	}
	return matched, nil
}

func (a *api) propertyKeys(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	event := r.URL.Query().Get("event")
	if utf8.RuneCountInString(event) > maxNameLength {
		writeError(w, http.StatusBadRequest, "invalid_request", "event must be at most 255 characters.")
		return
	}
	keys, err := a.analytics.PropertyKeys(r.Context(), projectID, event)
	if err != nil {
		a.writeQueryError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

// parseLimit reads an optional limit query parameter and writes a 400 when invalid.
func parseLimit(w http.ResponseWriter, value string, fallback, maximum int) (int, bool) {
	if value == "" {
		return fallback, true
	}
	limit, err := strconv.Atoi(value)
	if err != nil || limit < 1 || limit > maximum {
		writeError(w, http.StatusBadRequest, "invalid_request", fmt.Sprintf("limit must be an integer from 1 to %d.", maximum))
		return 0, false
	}
	return limit, true
}
