package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"
)

const (
	maxDefinedNameLength        = 200
	maxDefinedDescriptionLength = 1000
	// maxDefinedEventsPerProject bounds the list endpoint, which returns every definition.
	maxDefinedEventsPerProject = 1000
)

var (
	errDefinedEventLimit     = errors.New("defined event limit reached")
	errDefinedEventNameTaken = errors.New("defined event name taken")
)

type definedEvent struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Rule        json.RawMessage `json:"rule"`
	CreatedAt   string          `json:"created_at"`
	UpdatedAt   string          `json:"updated_at"`

	rule definedRule
}

type definedEventInput struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Rule        json.RawMessage `json:"rule"`

	rule definedRule
}

// definedEventStore persists defined events in Postgres defined_events.
type definedEventStore interface {
	ListDefinedEvents(ctx context.Context, projectID string) ([]definedEvent, error)
	DefinedEventsByID(ctx context.Context, projectID string, ids []string) ([]definedEvent, error)
	CreateDefinedEvent(ctx context.Context, projectID, userID string, in definedEventInput) (definedEvent, error)
	UpdateDefinedEvent(ctx context.Context, projectID, id string, in definedEventInput) (definedEvent, error)
	DeleteDefinedEvent(ctx context.Context, projectID, id string) error
}

// validate trims the name, checks the description and parses the rule. The
// stored rule is re-encoded from the parsed one, so it holds no whitespace
// or key-order differences.
func (in definedEventInput) validate() (definedEventInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > maxDefinedNameLength {
		return in, invalid("name must be 1 to %d characters.", maxDefinedNameLength)
	}
	in.Description = strings.TrimSpace(in.Description)
	if utf8.RuneCountInString(in.Description) > maxDefinedDescriptionLength {
		return in, invalid("description must be at most %d characters.", maxDefinedDescriptionLength)
	}
	rule, err := parseRule(in.Rule)
	if err != nil {
		return in, err
	}
	// Selectors hold ">", which json.Marshal would store as \u003e.
	var normalized bytes.Buffer
	encoder := json.NewEncoder(&normalized)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(rule); err != nil {
		return in, fmt.Errorf("encode rule: %w", err)
	}
	in.rule, in.Rule = rule, bytes.TrimSpace(normalized.Bytes())
	return in, nil
}

const definedEventColumns = `id::text, name, description, rule::text, created_at, updated_at`

func scanDefinedEvent(row interface{ Scan(...any) error }) (definedEvent, error) {
	var d definedEvent
	var rule string
	var created, updated time.Time
	if err := row.Scan(&d.ID, &d.Name, &d.Description, &rule, &created, &updated); err != nil {
		return definedEvent{}, err
	}
	d.Rule = json.RawMessage(rule)
	d.CreatedAt = created.UTC().Format(time.RFC3339Nano)
	d.UpdatedAt = updated.UTC().Format(time.RFC3339Nano)
	parsed, err := parseRule(d.Rule)
	if err != nil {
		return definedEvent{}, fmt.Errorf("stored rule of defined event %s: %w", d.ID, err)
	}
	d.rule = parsed
	return d, nil
}

func (s postgresStore) queryDefinedEvents(ctx context.Context, query string, args ...any) ([]definedEvent, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list defined events: %w", err)
	}
	defer rows.Close()
	found := []definedEvent{}
	for rows.Next() {
		d, err := scanDefinedEvent(rows)
		if err != nil {
			return nil, fmt.Errorf("scan defined event: %w", err)
		}
		found = append(found, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list defined events: %w", err)
	}
	return found, nil
}

func (s postgresStore) ListDefinedEvents(ctx context.Context, projectID string) ([]definedEvent, error) {
	return s.queryDefinedEvents(ctx, `SELECT `+definedEventColumns+` FROM defined_events
		WHERE project_id = $1 ORDER BY lower(name), id LIMIT $2`, projectID, maxDefinedEventsPerProject)
}

func (s postgresStore) DefinedEventsByID(ctx context.Context, projectID string, ids []string) ([]definedEvent, error) {
	// ids are canonical UUIDs (canonicalUUID), so the array literal needs no quoting.
	return s.queryDefinedEvents(ctx, `SELECT `+definedEventColumns+` FROM defined_events
		WHERE project_id = $1 AND id = ANY($2::uuid[])`, projectID, "{"+strings.Join(ids, ",")+"}")
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (s postgresStore) CreateDefinedEvent(ctx context.Context, projectID, userID string, in definedEventInput) (definedEvent, error) {
	d, err := scanDefinedEvent(s.db.QueryRowContext(ctx, `INSERT INTO defined_events (project_id, name, description, rule, created_by)
		SELECT $1, $2, $3, $4::jsonb, $5
		WHERE (SELECT count(*) FROM defined_events WHERE project_id = $1) < $6
		RETURNING `+definedEventColumns, projectID, in.Name, in.Description, string(in.Rule), userID, maxDefinedEventsPerProject))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return definedEvent{}, errDefinedEventLimit
	case isUniqueViolation(err):
		return definedEvent{}, errDefinedEventNameTaken
	case err != nil:
		return definedEvent{}, fmt.Errorf("create defined event: %w", err)
	}
	return d, nil
}

func (s postgresStore) UpdateDefinedEvent(ctx context.Context, projectID, id string, in definedEventInput) (definedEvent, error) {
	d, err := scanDefinedEvent(s.db.QueryRowContext(ctx, `UPDATE defined_events SET name = $3, description = $4, rule = $5::jsonb
		WHERE project_id = $1 AND id = $2 RETURNING `+definedEventColumns, projectID, id, in.Name, in.Description, string(in.Rule)))
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return definedEvent{}, errNotFound
	case isUniqueViolation(err):
		return definedEvent{}, errDefinedEventNameTaken
	case err != nil:
		return definedEvent{}, fmt.Errorf("update defined event: %w", err)
	}
	return d, nil
}

func (s postgresStore) DeleteDefinedEvent(ctx context.Context, projectID, id string) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM defined_events WHERE project_id = $1 AND id = $2", projectID, id)
	if err != nil {
		return fmt.Errorf("delete defined event: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete defined event: %w", err)
	}
	if deleted == 0 {
		return errNotFound
	}
	return nil
}

// Handlers

func (a *api) listDefinedEvents(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	found, err := a.definedEvents.ListDefinedEvents(r.Context(), projectID)
	if err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"defined_events": found})
}

func decodeDefinedEvent(w http.ResponseWriter, r *http.Request) (definedEventInput, bool) {
	var body definedEventInput
	err := decodeBody(w, r, &body)
	if err == nil {
		body, err = body.validate()
	}
	if err != nil {
		writeRequestError(w, err)
		return definedEventInput{}, false
	}
	return body, true
}

func (a *api) writeDefinedEventError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errNotFound):
		writeNotFound(w)
	case errors.Is(err, errDefinedEventNameTaken):
		writeError(w, http.StatusConflict, "name_taken", "Another defined event in this project already has that name.")
	case errors.Is(err, errDefinedEventLimit):
		writeError(w, http.StatusConflict, "defined_event_limit",
			fmt.Sprintf("A project can hold at most %d defined events.", maxDefinedEventsPerProject))
	default:
		writeInternal(w, a.logger, r, err)
	}
}

func (a *api) createDefinedEvent(w http.ResponseWriter, r *http.Request, current user, projectID string) {
	body, ok := decodeDefinedEvent(w, r)
	if !ok {
		return
	}
	created, err := a.definedEvents.CreateDefinedEvent(r.Context(), projectID, current.ID, body)
	if err != nil {
		a.writeDefinedEventError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (a *api) updateDefinedEvent(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	id, ok := canonicalUUID(r.PathValue("definedEventId"))
	if !ok {
		writeNotFound(w)
		return
	}
	body, ok := decodeDefinedEvent(w, r)
	if !ok {
		return
	}
	updated, err := a.definedEvents.UpdateDefinedEvent(r.Context(), projectID, id, body)
	if err != nil {
		a.writeDefinedEventError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (a *api) deleteDefinedEvent(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	id, ok := canonicalUUID(r.PathValue("definedEventId"))
	if !ok {
		writeNotFound(w)
		return
	}
	if err := a.definedEvents.DeleteDefinedEvent(r.Context(), projectID, id); err != nil {
		a.writeDefinedEventError(w, r, err)
		return
	}
	writeNoContent(w)
}

// previewDays is the window the preview counts: today (UTC) and the 29 days before.
const previewDays = 30

type previewRequest struct {
	Rule json.RawMessage `json:"rule"`
}

func (a *api) previewDefinedEvent(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	var body previewRequest
	if err := decodeBody(w, r, &body); err != nil {
		writeRequestError(w, err)
		return
	}
	rule, err := parseRule(body.Rule)
	if err != nil {
		writeRequestError(w, err)
		return
	}
	now := a.now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	rng := dateRange{from: today.AddDate(0, 0, 1-previewDays), end: today.AddDate(0, 0, 1)}
	preview, err := a.analytics.PreviewDefinedEvent(r.Context(), projectID, rule, rng)
	if err != nil {
		a.writeQueryError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, preview)
}
