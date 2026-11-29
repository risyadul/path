package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var replayOn = projectSettings{
	ReplayEnabled: true, SampleRate: 1, MaxFPS: 2, QualityWifi: "high", QualityCellular: "low",
	MaskingRules: json.RawMessage(`[{"match":{"class":"EditText"},"action":"mask"}]`), BlockedAppVersions: []string{"0.9.0"},
	RetentionDays: 14,
}

// A row that fails validation in one part keeps its valid parts: the kill
// switch and blocked versions still reach SDKs while replay stays off.
func TestInvalidSettingsKeepKillSwitchAndBlockedVersions(t *testing.T) {
	invalidMasking := withSettings(func(s *projectSettings) {
		s.KillSwitch, s.BlockedAppVersions = true, []string{"1.0.0", "1.0.1"}
		s.MaskingRules = json.RawMessage(`[{"match":{},"action":"unmask"}]`)
	})
	invalidReplay := withSettings(func(s *projectSettings) {
		s.BlockedAppVersions = []string{"2.0.0"}
		s.QualityWifi = "ultra"
	})
	invalidBlocked := withSettings(func(s *projectSettings) {
		s.KillSwitch, s.BlockedAppVersions = true, []string{"1.0.0", "1.0.0"}
	})
	tests := []struct {
		name    string
		row     projectSettings
		want    string
		masking string
	}{
		{"masking rules invalid", invalidMasking, `"kill_switch":true,"blocked_app_versions":["1.0.0","1.0.1"]`, `"masking_rules":[]`},
		{"replay invalid", invalidReplay, `"kill_switch":false,"blocked_app_versions":["2.0.0"]`, `"masking_rules":[{"match":{"class":"EditText"},"action":"mask"}]`},
		{"blocked versions invalid", invalidBlocked, `"kill_switch":true,"blocked_app_versions":[]`, `"masking_rules":[]`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cache := newSettingsCache()
			cache.refreshOnce(t.Context(), testDeps(nil, nil).logger, func(context.Context) (map[string]projectSettings, error) {
				return map[string]projectSettings{testProject: test.row}, nil
			})
			config, loaded := cache.config(testProject)
			var compact bytes.Buffer
			json.Compact(&compact, config.body)
			body := compact.String()
			if !loaded || config.settings.ReplayEnabled || !strings.Contains(body, `"enabled":false`) ||
				!strings.Contains(body, test.want) || !strings.Contains(body, test.masking) {
				t.Fatalf("served %s", body)
			}
			if config.settings.KillSwitch != test.row.KillSwitch {
				t.Fatal("kill switch not enforced on uploads")
			}
		})
	}
}

func serve(handler http.Handler, request *http.Request) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func TestConfigServesProjectSettings(t *testing.T) {
	settings := staticSettings(map[string]projectSettings{testProject: replayOn})
	deps := testDeps(nil, nil)
	deps.settings = settings
	handler := newHandler(deps)
	get := func(key string) *httptest.ResponseRecorder {
		request := httptest.NewRequest("GET", "/v1/config"+configQuery, nil)
		request.Header.Set("Authorization", "Bearer "+key)
		return serve(handler, request)
	}
	enabled, other := get(testKey), get(testKey2)
	var compact bytes.Buffer
	json.Compact(&compact, enabled.Body.Bytes())
	const want = `{"kill_switch":false,"blocked_app_versions":["0.9.0"],"replay":{"enabled":true,"sample_rate":1,"max_fps":2,"quality_wifi":"high","quality_cellular":"low","cellular_allowed":false},"masking_rules":[{"match":{"class":"EditText"},"action":"mask"}]}`
	if enabled.Code != 200 || compact.String() != want {
		t.Fatalf("got HTTP %d %s", enabled.Code, compact.String())
	}
	if other.Code != 200 || strings.Contains(other.Body.String(), `"enabled": true`) {
		t.Fatalf("project without settings got %s", other.Body.String())
	}
	if enabled.Header().Get("ETag") == other.Header().Get("ETag") || enabled.Header().Get("ETag") == "" {
		t.Fatal("ETags are not scoped per project")
	}
}

func TestSettingsRefreshFallsBackToSafeConfig(t *testing.T) {
	cache := newSettingsCache()
	bad := replayOn
	bad.MaskingRules = json.RawMessage(`[{"match":{},"action":"unmask"}]`)
	logger := testDeps(nil, nil).logger
	if wait := cache.refreshOnce(t.Context(), logger, func(context.Context) (map[string]projectSettings, error) {
		return map[string]projectSettings{testProject: bad, testProject2: replayOn}, nil
	}); wait != keyRefreshInterval {
		t.Fatalf("wait %v", wait)
	}
	config, loaded := cache.config(testProject)
	if !loaded || config.settings.ReplayEnabled {
		t.Fatal("an invalid row was served")
	}
	if config, _ := cache.config(testProject2); !config.settings.ReplayEnabled {
		t.Fatal("a valid row was not served")
	}
	// A failed refresh keeps the snapshot.
	cache.refreshOnce(t.Context(), logger, func(context.Context) (map[string]projectSettings, error) {
		return nil, errors.New("Postgres offline")
	})
	if config, loaded := cache.config(testProject2); !loaded || !config.settings.ReplayEnabled {
		t.Fatal("snapshot lost after a failed refresh")
	}
	// A snapshot older than the key age limit no longer counts as loaded.
	cache.now = func() time.Time { return time.Now().Add(maxKeySnapshotAge + time.Minute) }
	if _, loaded := cache.config(testProject2); loaded {
		t.Fatal("stale settings still count as loaded")
	}
}
