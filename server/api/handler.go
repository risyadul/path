package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"
)

func newHandler(logger *slog.Logger, clickHouse, postgres func(context.Context) error) http.Handler {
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
		if err := postgres(ctx); err != nil {
			logger.Warn("readiness check failed", "dependency", "postgres", "error", err)
			http.Error(w, "not ready", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, "ok\n")
	})
	return mux
}
