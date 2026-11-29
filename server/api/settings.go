package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/risyadul/path/spec"
)

const (
	maxSettingsBody      = 64 << 10
	minRetentionDays     = 1
	maxRetentionDays     = 365
	defaultRetentionDays = 30
)

// replaySettings are the replay fields of a project's settings. Everything
// except retention_days reaches SDKs through the collector's /v1/config.
type replaySettings struct {
	Enabled         bool    `json:"enabled"`
	SampleRate      float64 `json:"sample_rate"`
	MaxFPS          int     `json:"max_fps"`
	QualityWifi     string  `json:"quality_wifi"`
	QualityCellular string  `json:"quality_cellular"`
	CellularAllowed bool    `json:"cellular_allowed"`
	RetentionDays   int     `json:"retention_days"`
}

// projectSettings is one Postgres project_settings row, the body of
// PUT /settings and, with UpdatedAt, the GET response.
type projectSettings struct {
	Replay             replaySettings  `json:"replay"`
	MaskingRules       json.RawMessage `json:"masking_rules"`
	BlockedAppVersions []string        `json:"blocked_app_versions"`
	KillSwitch         bool            `json:"kill_switch"`
	// UpdatedAt is null until someone saves the project's settings.
	UpdatedAt *string `json:"updated_at"`
}

// defaultSettings matches the column defaults of project_settings and the
// collector's defaults for a project without a row: replay off.
func defaultSettings() projectSettings {
	return projectSettings{
		Replay: replaySettings{MaxFPS: 1, QualityWifi: "medium", QualityCellular: "low",
			RetentionDays: defaultRetentionDays},
		MaskingRules:       json.RawMessage("[]"),
		BlockedAppVersions: []string{},
	}
}

// settingsStore persists Postgres project_settings.
type settingsStore interface {
	// ProjectSettings returns defaultSettings for a project without a row.
	ProjectSettings(ctx context.Context, projectID string) (projectSettings, error)
	SaveProjectSettings(ctx context.Context, projectID, userID string, s projectSettings) (projectSettings, error)
	// ReplayRetentions lists every project with its replay retention in days.
	ReplayRetentions(ctx context.Context) (map[string]int, error)
}

// validate checks s against the /v1/config contract (the collector serves a
// row that fails it as the replay-off default, so it must never be stored)
// and compacts the masking rules.
func (s projectSettings) validate() (projectSettings, error) {
	if s.MaskingRules == nil {
		return s, invalid("masking_rules must be an array.")
	}
	if s.BlockedAppVersions == nil {
		return s, invalid("blocked_app_versions must be an array.")
	}
	if s.Replay.RetentionDays < minRetentionDays || s.Replay.RetentionDays > maxRetentionDays {
		return s, invalid("replay.retention_days must be from %d to %d.", minRetentionDays, maxRetentionDays)
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, s.MaskingRules); err != nil {
		return s, invalid("masking_rules must be an array.")
	}
	s.MaskingRules = json.RawMessage(compact.Bytes())
	config, err := json.Marshal(map[string]any{
		"kill_switch":          s.KillSwitch,
		"blocked_app_versions": s.BlockedAppVersions,
		"masking_rules":        s.MaskingRules,
		"replay": map[string]any{
			"enabled": s.Replay.Enabled, "sample_rate": s.Replay.SampleRate, "max_fps": s.Replay.MaxFPS,
			"quality_wifi": s.Replay.QualityWifi, "quality_cellular": s.Replay.QualityCellular,
			"cellular_allowed": s.Replay.CellularAllowed,
		},
	})
	if err != nil {
		return s, fmt.Errorf("encode settings: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(config))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return s, fmt.Errorf("decode settings: %w", err)
	}
	if err := spec.ValidateValue(spec.KindConfigResponse, value); err != nil {
		return s, invalid("The settings are not valid: %s", truncateMessage(err.Error(), 300))
	}
	s.UpdatedAt = nil
	return s, nil
}

func truncateMessage(message string, limit int) string {
	runes := []rune(message)
	if len(runes) <= limit {
		return message
	}
	return string(runes[:limit]) + "…"
}

func (a *api) getSettings(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	settings, err := a.settings.ProjectSettings(r.Context(), projectID)
	if err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (a *api) putSettings(w http.ResponseWriter, r *http.Request, current user, projectID string) {
	var body projectSettings
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSettingsBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "The settings body may be at most 64 KiB.")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", "Send the project settings as one JSON object.")
		return
	}
	valid, err := body.validate()
	if err != nil {
		writeRequestError(w, err)
		return
	}
	saved, err := a.settings.SaveProjectSettings(r.Context(), projectID, current.ID, valid)
	if err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

const settingsColumns = `replay_enabled, sample_rate, max_fps, quality_wifi, quality_cellular, cellular_allowed,
	masking_rules::text, to_json(blocked_app_versions)::text, kill_switch, retention_days, updated_at`

func scanSettings(row interface{ Scan(...any) error }) (projectSettings, error) {
	var s projectSettings
	var masking, blocked string
	var updated time.Time
	err := row.Scan(&s.Replay.Enabled, &s.Replay.SampleRate, &s.Replay.MaxFPS, &s.Replay.QualityWifi,
		&s.Replay.QualityCellular, &s.Replay.CellularAllowed, &masking, &blocked, &s.KillSwitch,
		&s.Replay.RetentionDays, &updated)
	if err != nil {
		return projectSettings{}, err
	}
	s.MaskingRules = json.RawMessage(masking)
	if err := json.Unmarshal([]byte(blocked), &s.BlockedAppVersions); err != nil {
		return projectSettings{}, fmt.Errorf("decode blocked_app_versions: %w", err)
	}
	if s.BlockedAppVersions == nil {
		s.BlockedAppVersions = []string{}
	}
	stamp := updated.UTC().Format(time.RFC3339Nano)
	s.UpdatedAt = &stamp
	return s, nil
}

func (s postgresStore) ProjectSettings(ctx context.Context, projectID string) (projectSettings, error) {
	found, err := scanSettings(s.db.QueryRowContext(ctx,
		"SELECT "+settingsColumns+" FROM project_settings WHERE project_id = $1", projectID))
	if errors.Is(err, sql.ErrNoRows) {
		return defaultSettings(), nil
	}
	if err != nil {
		return projectSettings{}, fmt.Errorf("load project settings: %w", err)
	}
	return found, nil
}

func (s postgresStore) SaveProjectSettings(ctx context.Context, projectID, userID string, in projectSettings) (projectSettings, error) {
	blocked, err := json.Marshal(in.BlockedAppVersions)
	if err != nil {
		return projectSettings{}, fmt.Errorf("encode blocked_app_versions: %w", err)
	}
	saved, err := scanSettings(s.db.QueryRowContext(ctx, `INSERT INTO project_settings AS s (project_id,
		replay_enabled, sample_rate, max_fps, quality_wifi, quality_cellular, cellular_allowed,
		masking_rules, blocked_app_versions, kill_switch, retention_days, updated_by)
	VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, ARRAY(SELECT jsonb_array_elements_text($9::jsonb)), $10, $11, $12)
	ON CONFLICT (project_id) DO UPDATE SET
		replay_enabled = EXCLUDED.replay_enabled, sample_rate = EXCLUDED.sample_rate, max_fps = EXCLUDED.max_fps,
		quality_wifi = EXCLUDED.quality_wifi, quality_cellular = EXCLUDED.quality_cellular,
		cellular_allowed = EXCLUDED.cellular_allowed, masking_rules = EXCLUDED.masking_rules,
		blocked_app_versions = EXCLUDED.blocked_app_versions, kill_switch = EXCLUDED.kill_switch,
		retention_days = EXCLUDED.retention_days, updated_by = EXCLUDED.updated_by
	RETURNING `+settingsColumns,
		projectID, in.Replay.Enabled, in.Replay.SampleRate, in.Replay.MaxFPS, in.Replay.QualityWifi,
		in.Replay.QualityCellular, in.Replay.CellularAllowed, string(in.MaskingRules), string(blocked),
		in.KillSwitch, in.Replay.RetentionDays, userID))
	if err != nil {
		return projectSettings{}, fmt.Errorf("save project settings: %w", err)
	}
	return saved, nil
}

func (s postgresStore) ReplayRetentions(ctx context.Context) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id::text, coalesce(s.retention_days, $1)
		FROM projects p LEFT JOIN project_settings s ON s.project_id = p.id`, defaultRetentionDays)
	if err != nil {
		return nil, fmt.Errorf("list replay retention: %w", err)
	}
	defer rows.Close()
	retentions := map[string]int{}
	for rows.Next() {
		var id string
		var days int
		if err := rows.Scan(&id, &days); err != nil {
			return nil, fmt.Errorf("scan replay retention: %w", err)
		}
		retentions[id] = days
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list replay retention: %w", err)
	}
	return retentions, nil
}
