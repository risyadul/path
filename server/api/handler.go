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
	logger        *slog.Logger
	auth          authStore
	projects      projectStore
	events        eventStore
	analytics     analyticsStore
	reports       reportStore
	definedEvents definedEventStore
	settings      settingsStore
	replays       replayStore
	heatmaps      heatmapStore
	// objects reads replay chunks; nil when object storage is not configured.
	objects      objectReader
	parity       parityStore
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

	project := "/api/v1/projects/{projectId}"
	mux.HandleFunc("GET "+project+"/event-names", a.requireMember(a.eventNames))
	mux.HandleFunc("GET "+project+"/property-keys", a.requireMember(a.propertyKeys))
	mux.HandleFunc("POST "+project+"/insights", a.requireMember(queryHandler[insightsRequest](a, a.analyticsInsights)))
	mux.HandleFunc("POST "+project+"/funnels", a.requireMember(queryHandler[funnelRequest](a, a.analyticsFunnel)))
	mux.HandleFunc("POST "+project+"/retention", a.requireMember(queryHandler[retentionRequest](a, a.analyticsRetention)))
	mux.HandleFunc("GET "+project+"/persons", a.requireMember(a.persons))
	mux.HandleFunc("GET "+project+"/persons/{personId}", a.requireMember(a.person))
	mux.HandleFunc("GET "+project+"/persons/{personId}/events", a.requireMember(a.personEvents))
	mux.HandleFunc("GET "+project+"/reports", a.requireMember(a.listReports))
	mux.HandleFunc("POST "+project+"/reports", a.requireWriter(a.createReport))
	mux.HandleFunc("PUT "+project+"/reports/{reportId}", a.requireWriter(a.updateReport))
	mux.HandleFunc("DELETE "+project+"/reports/{reportId}", a.requireWriter(a.deleteReport))
	mux.HandleFunc("GET "+project+"/defined-events", a.requireMember(a.listDefinedEvents))
	mux.HandleFunc("POST "+project+"/defined-events", a.requireWriter(a.createDefinedEvent))
	mux.HandleFunc("POST "+project+"/defined-events/preview", a.requireMember(a.previewDefinedEvent))
	mux.HandleFunc("PUT "+project+"/defined-events/{definedEventId}", a.requireWriter(a.updateDefinedEvent))
	mux.HandleFunc("DELETE "+project+"/defined-events/{definedEventId}", a.requireWriter(a.deleteDefinedEvent))
	mux.HandleFunc("GET "+project+"/settings", a.requireMember(a.getSettings))
	mux.HandleFunc("PUT "+project+"/settings", a.requireAdmin(a.putSettings))
	mux.HandleFunc("GET "+project+"/replays", a.requireMember(a.listReplays))
	mux.HandleFunc("GET "+project+"/replays/{sessionId}", a.requireMember(a.replayManifest))
	mux.HandleFunc("GET "+project+"/replays/{sessionId}/chunks/{chunkIndex}", a.requireMember(a.replayChunk))
	mux.HandleFunc("GET "+project+"/heatmaps/screens", a.requireMember(a.heatmapScreens))
	mux.HandleFunc("GET "+project+"/heatmaps", a.requireMember(a.heatmap))
	mux.HandleFunc("GET "+project+"/parity", a.requireMember(a.parityReport))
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
