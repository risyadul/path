package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxReportNameLength = 200
	maxReportQueryBytes = 32 << 10
	// maxReportsPerProject bounds the list endpoint, which returns every report.
	maxReportsPerProject = 1000
)

var reportKinds = []string{"insights", "funnels", "retention"}

var errReportLimit = errors.New("report limit reached")

type savedReport struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Kind      string          `json:"kind"`
	Query     json.RawMessage `json:"query"`
	CreatedAt string          `json:"created_at"`
	UpdatedAt string          `json:"updated_at"`
}

type reportInput struct {
	Name  string          `json:"name"`
	Kind  string          `json:"kind"`
	Query json.RawMessage `json:"query"`
}

// reportStore persists saved reports in Postgres saved_reports.
type reportStore interface {
	ListReports(ctx context.Context, projectID string) ([]savedReport, error)
	CreateReport(ctx context.Context, projectID, userID string, in reportInput) (savedReport, error)
	UpdateReport(ctx context.Context, projectID, reportID string, in reportInput) (savedReport, error)
	DeleteReport(ctx context.Context, projectID, reportID string) error
}

// validate trims the name and checks the kind and that query is a JSON object.
// The query is the dashboard's own state (it may use relative dates), so it
// is stored as given and validated when it runs.
func (in reportInput) validate() (reportInput, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > maxReportNameLength {
		return in, invalid("name must be 1 to %d characters.", maxReportNameLength)
	}
	if strings.ContainsRune(in.Name, 0) {
		return in, invalid("name must not contain NUL characters.")
	}
	if !slices.Contains(reportKinds, in.Kind) {
		return in, invalid("kind must be insights, funnels or retention.")
	}
	query := bytes.TrimSpace(in.Query)
	if len(query) == 0 || query[0] != '{' {
		return in, invalid("query must be a JSON object.")
	}
	if len(query) > maxReportQueryBytes {
		return in, invalid("query must be at most %d bytes.", maxReportQueryBytes)
	}
	// Postgres jsonb rejects both, which would otherwise surface as a 500.
	if !utf8.Valid(query) || jsonHasNUL(query) {
		return in, invalid("query must be valid UTF-8 without NUL characters.")
	}
	in.Query = query
	return in, nil
}

// jsonHasNUL reports whether any string or object key in a JSON value
// decodes to text containing U+0000.
func jsonHasNUL(raw []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	for {
		token, err := decoder.Token()
		if err != nil {
			return false
		}
		if text, ok := token.(string); ok && strings.ContainsRune(text, 0) {
			return true
		}
	}
}

const reportColumns = `id::text, name, kind, definition::text, created_at, updated_at`

func scanReport(row interface{ Scan(...any) error }) (savedReport, error) {
	var r savedReport
	var query string
	var created, updated time.Time
	if err := row.Scan(&r.ID, &r.Name, &r.Kind, &query, &created, &updated); err != nil {
		return savedReport{}, err
	}
	r.Query = json.RawMessage(query)
	r.CreatedAt = created.UTC().Format(time.RFC3339Nano)
	r.UpdatedAt = updated.UTC().Format(time.RFC3339Nano)
	return r, nil
}

func (s postgresStore) ListReports(ctx context.Context, projectID string) ([]savedReport, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+reportColumns+` FROM saved_reports
		WHERE project_id = $1 ORDER BY updated_at DESC, id LIMIT $2`, projectID, maxReportsPerProject)
	if err != nil {
		return nil, fmt.Errorf("list reports: %w", err)
	}
	defer rows.Close()
	reports := []savedReport{}
	for rows.Next() {
		r, err := scanReport(rows)
		if err != nil {
			return nil, fmt.Errorf("scan report: %w", err)
		}
		reports = append(reports, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list reports: %w", err)
	}
	return reports, nil
}

func (s postgresStore) CreateReport(ctx context.Context, projectID, userID string, in reportInput) (savedReport, error) {
	// The count check and insert run as one statement; concurrent creates can
	// overshoot the limit by a few rows, which only matters to the list cap.
	r, err := scanReport(s.db.QueryRowContext(ctx, `INSERT INTO saved_reports (project_id, name, kind, definition, created_by)
		SELECT $1, $2, $3, $4::jsonb, $5
		WHERE (SELECT count(*) FROM saved_reports WHERE project_id = $1) < $6
		RETURNING `+reportColumns, projectID, in.Name, in.Kind, string(in.Query), userID, maxReportsPerProject))
	if errors.Is(err, sql.ErrNoRows) {
		return savedReport{}, errReportLimit
	}
	if err != nil {
		return savedReport{}, fmt.Errorf("create report: %w", err)
	}
	return r, nil
}

func (s postgresStore) UpdateReport(ctx context.Context, projectID, reportID string, in reportInput) (savedReport, error) {
	r, err := scanReport(s.db.QueryRowContext(ctx, `UPDATE saved_reports SET name = $3, kind = $4, definition = $5::jsonb
		WHERE project_id = $1 AND id = $2 RETURNING `+reportColumns, projectID, reportID, in.Name, in.Kind, string(in.Query)))
	if errors.Is(err, sql.ErrNoRows) {
		return savedReport{}, errNotFound
	}
	if err != nil {
		return savedReport{}, fmt.Errorf("update report: %w", err)
	}
	return r, nil
}

func (s postgresStore) DeleteReport(ctx context.Context, projectID, reportID string) error {
	result, err := s.db.ExecContext(ctx, "DELETE FROM saved_reports WHERE project_id = $1 AND id = $2", projectID, reportID)
	if err != nil {
		return fmt.Errorf("delete report: %w", err)
	}
	deleted, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete report: %w", err)
	}
	if deleted == 0 {
		return errNotFound
	}
	return nil
}

func (a *api) listReports(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	reports, err := a.reports.ListReports(r.Context(), projectID)
	if err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reports": reports})
}

func decodeReport(w http.ResponseWriter, r *http.Request) (reportInput, bool) {
	var body reportInput
	err := decodeBody(w, r, &body)
	if err == nil {
		body, err = body.validate()
	}
	if err != nil {
		writeRequestError(w, err)
		return reportInput{}, false
	}
	return body, true
}

func (a *api) createReport(w http.ResponseWriter, r *http.Request, current user, projectID string) {
	body, ok := decodeReport(w, r)
	if !ok {
		return
	}
	report, err := a.reports.CreateReport(r.Context(), projectID, current.ID, body)
	if errors.Is(err, errReportLimit) {
		writeError(w, http.StatusConflict, "report_limit", fmt.Sprintf("A project can hold at most %d saved reports.", maxReportsPerProject))
		return
	}
	if err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, report)
}

func (a *api) updateReport(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	reportID, ok := canonicalUUID(r.PathValue("reportId"))
	if !ok {
		writeNotFound(w)
		return
	}
	body, ok := decodeReport(w, r)
	if !ok {
		return
	}
	report, err := a.reports.UpdateReport(r.Context(), projectID, reportID, body)
	if errors.Is(err, errNotFound) {
		writeNotFound(w)
		return
	}
	if err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (a *api) deleteReport(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	reportID, ok := canonicalUUID(r.PathValue("reportId"))
	if !ok {
		writeNotFound(w)
		return
	}
	err := a.reports.DeleteReport(r.Context(), projectID, reportID)
	if errors.Is(err, errNotFound) {
		writeNotFound(w)
		return
	}
	if err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	writeNoContent(w)
}
