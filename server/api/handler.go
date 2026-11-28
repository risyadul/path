package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"time"
)

type api struct {
	logger       *slog.Logger
	auth         authStore
	projects     projectStore
	events       eventStore
	passwords    *passwordChecker
	limiter      *loginLimiter
	cookie       cookieConfig
	trustedProxy netip.Addr
	now          func() time.Time
	clickHouse   func(context.Context) error
	postgres     func(context.Context) error
}

func newHandler(a *api) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /readyz", a.ready)

	mux.HandleFunc("POST /api/v1/auth/login", a.login)
	mux.HandleFunc("POST /api/v1/auth/logout", a.logout)
	mux.HandleFunc("GET /api/v1/me", a.requireSession(a.me))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/events/live", a.requireMember(a.liveEvents))
	mux.HandleFunc("GET /api/v1/projects/{projectId}/events/{eventId}", a.requireMember(a.eventDetail))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeNotFound(w)
	})
	return requireCSRFHeader(mux)
}

func (a *api) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	if err := a.clickHouse(ctx); err != nil {
		a.logger.Warn("readiness check failed", "dependency", "clickhouse", "error", err)
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}
	if err := a.postgres(ctx); err != nil {
		a.logger.Warn("readiness check failed", "dependency", "postgres", "error", err)
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}
	io.WriteString(w, "ok\n")
}
