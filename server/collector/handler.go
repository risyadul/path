package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"
	"unicode/utf8"
)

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
	// settings defaults to a loaded cache where every project uses the
	// default settings (replay off).
	settings *settingsCache
	// objects and replayIndex store replay chunks; without them replay
	// uploads get 503.
	objects     objectStore
	replayIndex replayIndexStore
}

func newHandler(deps handlerDeps) http.Handler {
	if deps.now == nil {
		deps.now = time.Now
	}
	if deps.settings == nil {
		deps.settings = staticSettings(nil)
	}
	batches := newBatchIngest(deps, newBatchBudget(deps.batchBudget))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /readyz", readinessHandler(deps))
	mux.Handle("POST /v1/batch", batches)
	mux.Handle("POST /v1/replay", newReplayIngest(deps, batches))
	mux.HandleFunc("GET /v1/config", configHandler(deps.keys, deps.settings))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody && (r.Method != http.MethodPost || (r.URL.Path != "/v1/batch" && r.URL.Path != "/v1/replay")) {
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

// newReplayIngest shares the batch handler's byte budget, per-client
// admission and ClickHouse insert gate, so replay uploads and batches compete
// for the same memory and insert slots.
func newReplayIngest(deps handlerDeps, batches *batchIngest) *replayIngest {
	index := deps.replayIndex
	if index == nil {
		index, _ = deps.store.(replayIndexStore)
	}
	return &replayIngest{
		logger:       deps.logger,
		keys:         deps.keys,
		settings:     deps.settings,
		objects:      deps.objects,
		index:        index,
		inserts:      batches.inserts,
		puts:         make(chan struct{}, defaultMaxReplayPuts),
		putBreaker:   newCircuitBreaker(deps.now, breakerThreshold, breakerCooldown),
		now:          deps.now,
		budget:       batches.budget,
		clients:      batches.clients,
		trustedProxy: deps.trustedProxy,
	}
}

// configHandler serves each project's settings with a per-project ETag. Until
// settings load it serves the safe default, which keeps replay off.
func configHandler(keys *writeKeyCache, settings *settingsCache) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		projectID, failure := authorizeProject(r, keys)
		if failure != nil {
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
		config, _ := settings.config(projectID)
		w.Header().Set("ETag", config.etag)
		r.Header.Del("Range")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(config.body))
	}
}

func validConfigParam(values []string) bool {
	return len(values) == 1 && strings.TrimSpace(values[0]) != "" &&
		utf8.RuneCountInString(values[0]) <= maxConfigParamChars
}
