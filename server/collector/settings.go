package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/risyadul/path/spec"
)

// Bounds the settings snapshot like the write key snapshot.
const maxProjectSettings = 100_000

// projectSettings mirrors one Postgres project_settings row. A project
// without a row uses defaultProjectSettings.
type projectSettings struct {
	ReplayEnabled      bool
	SampleRate         float64
	MaxFPS             int
	QualityWifi        string
	QualityCellular    string
	CellularAllowed    bool
	MaskingRules       json.RawMessage
	BlockedAppVersions []string
	KillSwitch         bool
	RetentionDays      int
}

// defaultMaxFPS matches project_settings.max_fps's column default (migration 0007).
const defaultMaxFPS = 5

func defaultProjectSettings() projectSettings {
	return projectSettings{
		MaxFPS: defaultMaxFPS, QualityWifi: "medium", QualityCellular: "low",
		MaskingRules: json.RawMessage("[]"), BlockedAppVersions: []string{}, RetentionDays: defaultRetentionDays,
	}
}

const defaultRetentionDays = 30

// acceptsReplay reports whether a chunk of sessionID may be stored. The
// sampling rule matches the SDKs (spec/replay/v1/replay.proto).
func (s projectSettings) acceptsReplay(sessionID string) bool {
	return s.ReplayEnabled && !s.KillSwitch && replaySampled(sessionID, s.SampleRate)
}

// replaySampled reads the first 8 bytes of SHA-256(lowercase session_id) as
// a big-endian fraction of 2^64 and compares it with rate.
func replaySampled(sessionID string, rate float64) bool {
	switch {
	case rate <= 0:
		return false
	case rate >= 1:
		return true
	}
	sum := sha256.Sum256([]byte(strings.ToLower(sessionID)))
	var value uint64
	for _, b := range sum[:8] {
		value = value<<8 | uint64(b)
	}
	return float64(value)/18446744073709551616.0 < rate
}

// projectConfig is a project's settings and its rendered /v1/config body.
type projectConfig struct {
	settings projectSettings
	body     []byte
	etag     string
}

type configBody struct {
	KillSwitch         bool            `json:"kill_switch"`
	BlockedAppVersions []string        `json:"blocked_app_versions"`
	Replay             configReplay    `json:"replay"`
	MaskingRules       json.RawMessage `json:"masking_rules"`
}

type configReplay struct {
	Enabled         bool    `json:"enabled"`
	SampleRate      float64 `json:"sample_rate"`
	MaxFPS          int     `json:"max_fps"`
	QualityWifi     string  `json:"quality_wifi"`
	QualityCellular string  `json:"quality_cellular"`
	CellularAllowed bool    `json:"cellular_allowed"`
}

// renderConfig builds the config response and checks it against the
// config-response schema. A row that does not validate is served as the
// safe default (replay off) so a bad row can never weaken masking.
func renderConfig(projectID string, s projectSettings) (projectConfig, error) {
	body, err := json.MarshalIndent(configBody{
		KillSwitch:         s.KillSwitch,
		BlockedAppVersions: s.BlockedAppVersions,
		Replay: configReplay{
			Enabled: s.ReplayEnabled, SampleRate: s.SampleRate, MaxFPS: s.MaxFPS,
			QualityWifi: s.QualityWifi, QualityCellular: s.QualityCellular, CellularAllowed: s.CellularAllowed,
		},
		MaskingRules: s.MaskingRules,
	}, "", "  ")
	if err != nil {
		return projectConfig{}, fmt.Errorf("encode config: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return projectConfig{}, fmt.Errorf("decode config: %w", err)
	}
	if err := spec.ValidateValue(spec.KindConfigResponse, value); err != nil {
		return projectConfig{}, err
	}
	body = append(body, '\n')
	return projectConfig{settings: s, body: body, etag: configETag(projectID, body)}, nil
}

// configETag covers the project too, so caches never share one across projects.
func configETag(projectID string, body []byte) string {
	digest := sha256.New()
	digest.Write([]byte(projectID + "\n"))
	digest.Write(body)
	return fmt.Sprintf(`"%x"`, digest.Sum(nil))
}

// defaultConfig is the body served to projects without settings, and to
// every project until settings load.
var defaultConfig = func() projectConfig {
	config, err := renderConfig("", defaultProjectSettings())
	if err != nil {
		panic(err)
	}
	return config
}()

func defaultConfigFor(projectID string) projectConfig {
	return projectConfig{settings: defaultConfig.settings, body: defaultConfig.body, etag: configETag(projectID, defaultConfig.body)}
}

// renderFallbackConfig serves a row that failed validation. Each step swaps
// one more part for its safe default, in order: replay (off), masking rules,
// blocked app versions. The kill switch is a plain boolean and always kept,
// so a bad masking rule can neither weaken masking nor lift a kill switch.
func renderFallbackConfig(projectID string, s projectSettings) projectConfig {
	defaults := defaultProjectSettings()
	safe := s
	steps := []func(){
		func() {
			safe.ReplayEnabled, safe.SampleRate, safe.MaxFPS = false, defaults.SampleRate, defaults.MaxFPS
			safe.QualityWifi, safe.QualityCellular, safe.CellularAllowed = defaults.QualityWifi, defaults.QualityCellular, false
		},
		func() { safe.MaskingRules = defaults.MaskingRules },
		func() { safe.BlockedAppVersions = defaults.BlockedAppVersions },
	}
	for _, step := range steps {
		step()
		if config, err := renderConfig(projectID, safe); err == nil {
			return config
		}
	}
	// Not reached: after the last step only defaults and the kill switch remain.
	return defaultConfigFor(projectID)
}

type settingsSnapshot struct {
	projects map[string]projectConfig
	loadedAt time.Time
}

// settingsCache holds every project's settings, refreshed like write keys.
type settingsCache struct {
	snapshot atomic.Pointer[settingsSnapshot]
	now      func() time.Time
}

func newSettingsCache() *settingsCache {
	return &settingsCache{now: time.Now}
}

// staticSettings returns a loaded cache for tests and local tools.
func staticSettings(rows map[string]projectSettings) *settingsCache {
	cache := newSettingsCache()
	projects := make(map[string]projectConfig, len(rows))
	for projectID, settings := range rows {
		config, err := renderConfig(projectID, settings)
		if err != nil {
			panic(err)
		}
		projects[projectID] = config
	}
	cache.snapshot.Store(&settingsSnapshot{projects: projects, loadedAt: cache.now()})
	return cache
}

func (c *settingsCache) current() *settingsSnapshot {
	snapshot := c.snapshot.Load()
	if snapshot == nil || c.now().Sub(snapshot.loadedAt) > maxKeySnapshotAge {
		return nil
	}
	return snapshot
}

// config returns a project's config. loaded is false until settings load and
// after they go stale; callers then fall back to the safe default.
func (c *settingsCache) config(projectID string) (projectConfig, bool) {
	snapshot := c.current()
	if snapshot != nil {
		if config, ok := snapshot.projects[projectID]; ok {
			return config, true
		}
	}
	return defaultConfigFor(projectID), snapshot != nil
}

type settingsLoader func(context.Context) (map[string]projectSettings, error)

func (c *settingsCache) refresh(ctx context.Context, logger *slog.Logger, load settingsLoader) {
	for {
		wait := c.refreshOnce(ctx, logger, load)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

func (c *settingsCache) refreshOnce(ctx context.Context, logger *slog.Logger, load settingsLoader) time.Duration {
	loadCtx, cancel := context.WithTimeout(ctx, keyLoadTimeout)
	defer cancel()
	rows, err := load(loadCtx)
	if err != nil {
		if c.current() != nil {
			logger.Warn("project settings refresh failed; keeping the last snapshot", "error", err)
			return keyRefreshInterval
		}
		logger.Warn("project settings are not loaded; replay uploads get 503 and config serves replay off", "error", err)
		return keyRetryInterval
	}
	projects := make(map[string]projectConfig, len(rows))
	for projectID, settings := range rows {
		config, err := renderConfig(projectID, settings)
		if err != nil {
			logger.Error("project settings do not validate; serving safe defaults for the invalid parts", "project_id", projectID, "error", err)
			config = renderFallbackConfig(projectID, settings)
		}
		projects[projectID] = config
	}
	c.snapshot.Store(&settingsSnapshot{projects: projects, loadedAt: c.now()})
	return keyRefreshInterval
}

// postgresSettingsLoader reads project_settings with the collector's role.
func postgresSettingsLoader(cfg *pgx.ConnConfig) settingsLoader {
	return func(ctx context.Context) (map[string]projectSettings, error) {
		conn, err := pgx.ConnectConfig(ctx, cfg)
		if err != nil {
			return nil, fmt.Errorf("connect to Postgres: %w", err)
		}
		defer conn.Close(context.Background())
		rows, err := conn.Query(ctx, `SELECT project_id::text, replay_enabled, sample_rate, max_fps, quality_wifi,
			quality_cellular, cellular_allowed, masking_rules::text, blocked_app_versions, kill_switch, retention_days
			FROM project_settings LIMIT $1`, maxProjectSettings+1)
		if err != nil {
			return nil, fmt.Errorf("query project settings: %w", err)
		}
		defer rows.Close()
		settings := map[string]projectSettings{}
		for rows.Next() {
			var projectID, masking string
			var s projectSettings
			if err := rows.Scan(&projectID, &s.ReplayEnabled, &s.SampleRate, &s.MaxFPS, &s.QualityWifi, &s.QualityCellular,
				&s.CellularAllowed, &masking, &s.BlockedAppVersions, &s.KillSwitch, &s.RetentionDays); err != nil {
				return nil, fmt.Errorf("scan project settings: %w", err)
			}
			if len(settings) == maxProjectSettings {
				return nil, fmt.Errorf("more than %d project settings rows", maxProjectSettings)
			}
			if s.BlockedAppVersions == nil {
				s.BlockedAppVersions = []string{}
			}
			s.MaskingRules = json.RawMessage(masking)
			settings[strings.ToLower(projectID)] = s
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("read project settings: %w", err)
		}
		return settings, nil
	}
}
