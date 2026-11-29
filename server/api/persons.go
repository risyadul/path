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
	defaultPersonsLimit      = 50
	maxPersonsLimit          = 200
	defaultPersonEventsLimit = 100
	maxPersonEventsLimit     = 200
	maxAnonymousIDs          = 100
	// A person merges at most this many source persons in API reads.
	maxMergedPersons = 1000
)

type personSummary struct {
	PersonID   string  `json:"person_id"`
	UserID     *string `json:"user_id"`
	FirstSeen  string  `json:"first_seen"`
	LastSeen   string  `json:"last_seen"`
	EventCount uint64  `json:"event_count"`
}

type personsResponse struct {
	Persons    []personSummary `json:"persons"`
	NextCursor *string         `json:"next_cursor"`
}

type personDetail struct {
	PersonID     string          `json:"person_id"`
	UserID       *string         `json:"user_id"`
	AnonymousIDs []string        `json:"anonymous_ids"`
	FirstSeen    string          `json:"first_seen"`
	LastSeen     string          `json:"last_seen"`
	EventCount   uint64          `json:"event_count"`
	Properties   json.RawMessage `json:"properties"`
	LastContext  eventContext    `json:"last_context"`
}

type personEventsResponse struct {
	Events     []event `json:"events"`
	NextCursor *string `json:"next_cursor"`
}

type personsQuery struct {
	search string
	cursor *keysetCursor
	limit  int
}

// buildPersonsSQL lists resolved persons by last activity, newest first. It
// reads one more row than limit to tell whether another page exists.
func buildPersonsSQL(projectID string, q personsQuery) (string, map[string]string) {
	p := newSQLParams(projectID)
	source := p.resolvedEvents(minQueryDate, maxQueryDate, nil,
		[]sourceColumn{{"uid", "user_id"}, {"anon", "anonymous_id"}})
	having := "1"
	if q.search != "" {
		search := p.named("search", "String", q.search)
		having += "\n  AND countIf(startsWith(ifNull(uid, ''), " + search + ") OR anon = toUUIDOrZero(" + search + ")) > 0"
	}
	if q.cursor != nil {
		having += "\n  AND (max(ts), pid) < (fromUnixTimestamp64Milli(" + p.bind("Int64", strconv.FormatInt(q.cursor.millis, 10)) +
			", 'UTC'), " + p.bind("UUID", q.cursor.id) + ")"
	}
	sql := `SELECT toString(pid) AS person_id, argMaxIf(uid, ts, isNotNull(uid)) AS user_id_latest,
	toUnixTimestamp64Milli(min(ts)) AS first_seen_ms, toUnixTimestamp64Milli(max(ts)) AS last_seen_ms,
	count() AS event_count
FROM (` + source + `)
GROUP BY pid
HAVING ` + having + `
ORDER BY max(ts) DESC, pid DESC
LIMIT ` + p.bind("UInt16", strconv.Itoa(q.limit+1)) + `
FORMAT JSONEachRow`
	return sql, p.values
}

func (s clickHouseAnalytics) Persons(ctx context.Context, projectID string, q personsQuery) (personsResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	sql, params := buildPersonsSQL(projectID, q)
	persons := []personSummary{}
	var lastSeenMs []int64
	err := s.read(ctx, sql, params, q.limit+1, func(raw json.RawMessage) error {
		var row struct {
			PersonID    string  `json:"person_id"`
			UserID      *string `json:"user_id_latest"`
			FirstSeenMs int64   `json:"first_seen_ms"`
			LastSeenMs  int64   `json:"last_seen_ms"`
			EventCount  uint64  `json:"event_count"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode person: %w", err)
		}
		persons = append(persons, personSummary{PersonID: row.PersonID, UserID: row.UserID,
			FirstSeen: formatMillis(row.FirstSeenMs), LastSeen: formatMillis(row.LastSeenMs), EventCount: row.EventCount})
		lastSeenMs = append(lastSeenMs, row.LastSeenMs)
		return nil
	})
	if err != nil {
		return personsResponse{}, fmt.Errorf("query persons: %w", err)
	}
	response := personsResponse{Persons: persons}
	if len(persons) > q.limit {
		response.Persons = persons[:q.limit]
		last := q.limit - 1
		next := encodeCursor(personCursorVersion, lastSeenMs[last], persons[last].PersonID)
		response.NextCursor = &next
	}
	return response, nil
}

const personOverridesSQL = `SELECT toString(person_id) AS source_id, toString(canonical) AS canonical_id
FROM (` + latestOverridesSQL + `)
WHERE person_id = {person_id:UUID} OR canonical = {person_id:UUID}
FORMAT JSONEachRow`

// mergedPersons resolves personID to its canonical person and lists every
// stored person_id that resolves to it, canonical first. Merges are one hop:
// an anonymous person points at the user person it was identified as.
func (s clickHouseAnalytics) mergedPersons(ctx context.Context, projectID, personID string) (string, []string, error) {
	canonical := personID
	redirect, sources, err := s.personOverrides(ctx, projectID, canonical)
	if err != nil {
		return "", nil, err
	}
	if redirect != "" {
		// personID was merged into another person; read that person instead.
		canonical = redirect
		if _, sources, err = s.personOverrides(ctx, projectID, canonical); err != nil {
			return "", nil, err
		}
	}
	return canonical, append([]string{canonical}, sources...), nil
}

// personOverrides returns the person personID was merged into (empty when
// none) and the persons merged into personID.
func (s clickHouseAnalytics) personOverrides(ctx context.Context, projectID, personID string) (string, []string, error) {
	var redirect string
	var sources []string
	err := s.read(ctx, personOverridesSQL, map[string]string{"project_id": projectID, "person_id": personID},
		maxMergedPersons, func(raw json.RawMessage) error {
			var row struct {
				Source    string `json:"source_id"`
				Canonical string `json:"canonical_id"`
			}
			if err := json.Unmarshal(raw, &row); err != nil {
				return fmt.Errorf("decode person override: %w", err)
			}
			switch {
			case row.Source == personID && row.Canonical != personID:
				redirect = row.Canonical
			case row.Canonical == personID && row.Source != personID:
				sources = append(sources, row.Source)
			}
			return nil
		})
	if err != nil {
		return "", nil, fmt.Errorf("query person overrides: %w", err)
	}
	return redirect, sources, nil
}

// uuidArray renders validated UUIDs as a ClickHouse Array(UUID) parameter value.
func uuidArray(ids []string) string {
	quoted := make([]string, len(ids))
	for i, id := range ids {
		quoted[i] = "'" + id + "'"
	}
	return "[" + strings.Join(quoted, ",") + "]"
}

// Person-scoped reads skip FINAL so they can use the by_person projection, and
// count distinct event IDs instead, which is cheap for one person.
var personDetailSQL = `SELECT argMaxIf(user_id, timestamp, isNotNull(user_id)) AS user_id_latest,
	groupUniqArray(` + strconv.Itoa(maxAnonymousIDs) + `)(toString(anonymous_id)) AS anonymous_ids,
	toUnixTimestamp64Milli(min(timestamp)) AS first_seen_ms, toUnixTimestamp64Milli(max(timestamp)) AS last_seen_ms,
	uniqExact(event_id) AS event_count,
	argMaxIf(properties, timestamp, type = 'identify') AS identify_properties,
	argMax(app_version, timestamp) AS app_version, argMax(app_build, timestamp) AS app_build,
	argMax(os_name, timestamp) AS os_name, argMax(os_version, timestamp) AS os_version,
	argMax(device_model, timestamp) AS device_model, argMax(device_manufacturer, timestamp) AS device_manufacturer,
	argMax(network_type, timestamp) AS network_type, argMax(network_carrier, timestamp) AS network_carrier,
	argMax(locale, timestamp) AS locale, argMax(sdk_name, timestamp) AS sdk_name, argMax(sdk_version, timestamp) AS sdk_version
FROM path.events
WHERE project_id = {project_id:UUID} AND person_id IN {person_ids:Array(UUID)}
FORMAT JSONEachRow`

func (s clickHouseAnalytics) Person(ctx context.Context, projectID, personID string) (personDetail, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	canonical, ids, err := s.mergedPersons(ctx, projectID, personID)
	if err != nil {
		return personDetail{}, err
	}
	var detail *personDetail
	err = s.read(ctx, personDetailSQL, map[string]string{"project_id": projectID, "person_ids": uuidArray(ids)}, 1,
		func(raw json.RawMessage) error {
			var row struct {
				UserID       *string  `json:"user_id_latest"`
				AnonymousIDs []string `json:"anonymous_ids"`
				FirstSeenMs  int64    `json:"first_seen_ms"`
				LastSeenMs   int64    `json:"last_seen_ms"`
				EventCount   uint64   `json:"event_count"`
				Properties   string   `json:"identify_properties"`
				eventRow
			}
			if err := json.Unmarshal(raw, &row); err != nil {
				return fmt.Errorf("decode person detail: %w", err)
			}
			if row.EventCount == 0 {
				return nil
			}
			properties := json.RawMessage(row.Properties)
			if !json.Valid(properties) {
				properties = json.RawMessage("{}")
			}
			detail = &personDetail{PersonID: canonical, UserID: row.UserID, AnonymousIDs: row.AnonymousIDs,
				FirstSeen: formatMillis(row.FirstSeenMs), LastSeen: formatMillis(row.LastSeenMs), EventCount: row.EventCount,
				Properties: properties, LastContext: row.eventRow.toEvent(false).Context}
			return nil
		})
	if err != nil {
		return personDetail{}, fmt.Errorf("query person: %w", err)
	}
	if detail == nil {
		return personDetail{}, errNotFound
	}
	if detail.AnonymousIDs == nil {
		detail.AnonymousIDs = []string{}
	}
	return *detail, nil
}

func personEventsSQL(withCursor bool) string {
	cursorFilter := ""
	if withCursor {
		cursorFilter = "\n  AND (timestamp, event_id) < (fromUnixTimestamp64Milli({before_ms:Int64}, 'UTC'), {before_event_id:UUID})"
	}
	return `SELECT ` + liveColumns + `
FROM path.events
WHERE project_id = {project_id:UUID} AND person_id IN {person_ids:Array(UUID)}` + cursorFilter + `
ORDER BY timestamp DESC, event_id DESC
LIMIT 1 BY event_id
LIMIT {limit:UInt16}
FORMAT JSONEachRow`
}

func (s clickHouseAnalytics) PersonEvents(ctx context.Context, projectID, personID string, before *keysetCursor, limit int) (personEventsResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	canonical, ids, err := s.mergedPersons(ctx, projectID, personID)
	if err != nil {
		return personEventsResponse{}, err
	}
	params := map[string]string{
		"project_id":     projectID,
		"person_ids":     uuidArray(ids),
		"limit":          strconv.Itoa(limit + 1),
		"max_properties": strconv.Itoa(liveMaxPropertiesBytes),
	}
	if before != nil {
		params["before_ms"] = strconv.FormatInt(before.millis, 10)
		params["before_event_id"] = before.id
	}
	events := make([]event, 0, limit+1)
	err = s.client.ReadRows(ctx, readQuery(personEventsSQL(before != nil), params, limit+1, liveMaxResponseBytes),
		func(raw json.RawMessage) error {
			var row eventRow
			if err := json.Unmarshal(raw, &row); err != nil {
				return fmt.Errorf("decode event row: %w", err)
			}
			e := row.toEvent(false)
			e.PersonID = canonical
			events = append(events, e)
			return nil
		})
	if err != nil {
		return personEventsResponse{}, fmt.Errorf("query person events: %w", err)
	}
	response := personEventsResponse{Events: events}
	if len(events) > limit {
		response.Events = events[:limit]
		last := events[limit-1]
		next := encodeCursor(personEventCursorVersion, last.timestampMs, last.EventID)
		response.NextCursor = &next
	}
	return response, nil
}

func (a *api) persons(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	query := r.URL.Query()
	q := personsQuery{search: query.Get("search")}
	if utf8.RuneCountInString(q.search) > maxNameLength {
		writeError(w, http.StatusBadRequest, "invalid_request", "search must be at most 255 characters.")
		return
	}
	if query.Has("cursor") {
		cursor, err := decodeCursorVersion(personCursorVersion, query.Get("cursor"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_cursor", "The cursor is not valid.")
			return
		}
		q.cursor = &cursor
	}
	var ok bool
	if q.limit, ok = parseLimit(w, query.Get("limit"), defaultPersonsLimit, maxPersonsLimit); !ok {
		return
	}
	result, err := a.analytics.Persons(r.Context(), projectID, q)
	if err != nil {
		// The list scans every event of the project and has no date range to narrow.
		a.writeQueryErrorMessage(w, r, err,
			"This project has too many people to list them all yet. Search for a user ID or device ID instead.")
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *api) person(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	personID, ok := canonicalUUID(r.PathValue("personId"))
	if !ok {
		writeNotFound(w)
		return
	}
	result, err := a.analytics.Person(r.Context(), projectID, personID)
	if err != nil {
		a.writeQueryError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *api) personEvents(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	personID, ok := canonicalUUID(r.PathValue("personId"))
	if !ok {
		writeNotFound(w)
		return
	}
	query := r.URL.Query()
	var before *keysetCursor
	if query.Has("before") {
		cursor, err := decodeCursorVersion(personEventCursorVersion, query.Get("before"))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_cursor", "The before cursor is not valid.")
			return
		}
		before = &cursor
	}
	limit, ok := parseLimit(w, query.Get("limit"), defaultPersonEventsLimit, maxPersonEventsLimit)
	if !ok {
		return
	}
	result, err := a.analytics.PersonEvents(r.Context(), projectID, personID, before, limit)
	if err != nil {
		a.writeQueryError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
