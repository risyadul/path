package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"
)

const safeConfig = `{
  "kill_switch": false,
  "blocked_app_versions": [],
  "replay": {
    "enabled": false,
    "sample_rate": 0,
    "max_fps": 1,
    "quality_wifi": "medium",
    "quality_cellular": "low",
    "cellular_allowed": false
  },
  "masking_rules": []
}
`

const maxConfigParamChars = 255

type handlerDeps struct {
	logger       *slog.Logger
	clickHouse   func(context.Context) error
	keys         *writeKeyCache
	store        eventStore
	now          func() time.Time
	batchBudget  int64
	trustedProxy netip.Addr
	perIPLimit   int
	// maxInserts and insertWait default to defaultMaxInserts and insertSlotWait.
	maxInserts int
	insertWait time.Duration
}

func newHandler(deps handlerDeps) http.Handler {
	if deps.now == nil {
		deps.now = time.Now
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /readyz", readinessHandler(deps))
	mux.Handle("POST /v1/batch", newBatchIngest(deps, newBatchBudget(deps.batchBudget)))
	mux.HandleFunc("POST /v1/replay", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "replay ingestion is not implemented", http.StatusNotImplemented)
	})
	mux.HandleFunc("GET /v1/config", configHandler(deps.keys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody && (r.Method != http.MethodPost || r.URL.Path != "/v1/batch") {
			rejectUnreadBody(w)
		}
		mux.ServeHTTP(w, r)
	})
}

func readinessHandler(deps handlerDeps) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !deps.keys.loaded() {
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := deps.clickHouse(ctx); err != nil {
			deps.logger.Warn("readiness check failed", "dependency", "clickhouse", "error", err)
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, "ok\n")
	}
}

func configHandler(keys *writeKeyCache) http.HandlerFunc {
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256([]byte(safeConfig)))
	return func(w http.ResponseWriter, r *http.Request) {
		if _, failure := authorizeProject(r, keys); failure != nil {
			writeError(w, *failure)
			return
		}
		query := r.URL.Query()
		for _, name := range []string{"app_version", "sdk_name", "sdk_version"} {
			if !validConfigParam(query[name]) {
				writeError(w, errInvalidConfigQuery)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("ETag", etag)
		r.Header.Del("Range")
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(safeConfig))
	}
}

func validConfigParam(values []string) bool {
	return len(values) == 1 && strings.TrimSpace(values[0]) != "" &&
		utf8.RuneCountInString(values[0]) <= maxConfigParamChars
}
