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

func newHandler(logger *slog.Logger, clickHouse func(context.Context) error, writeKeys [][sha256.Size]byte, batchBudget int64, trustedProxy netip.Addr, perIPLimit int) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := clickHouse(ctx); err != nil {
			logger.Warn("readiness check failed", "dependency", "clickhouse", "error", err)
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("POST /v1/batch", batchHandler(writeKeys, newBatchBudget(batchBudget), trustedProxy, perIPLimit))
	mux.HandleFunc("POST /v1/replay", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "replay ingestion is not implemented", http.StatusNotImplemented)
	})

	etag := fmt.Sprintf(`"%x"`, sha256.Sum256([]byte(safeConfig)))
	mux.HandleFunc("GET /v1/config", func(w http.ResponseWriter, r *http.Request) {
		if !authorizeWriteKey(w, r, writeKeys) {
			return
		}
		if strings.TrimSpace(r.URL.Query().Get("app_version")) == "" {
			http.Error(w, "app_version is required", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, no-cache")
		w.Header().Set("ETag", etag)
		r.Header.Del("Range")
		http.ServeContent(w, r, "", time.Time{}, strings.NewReader(safeConfig))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil && r.Body != http.NoBody && (r.Method != http.MethodPost || r.URL.Path != "/v1/batch") {
			rejectUnreadBody(w)
		}
		mux.ServeHTTP(w, r)
	})
}
