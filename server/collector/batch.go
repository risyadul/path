package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

const storeTimeout = 10 * time.Second

type batchIngest struct {
	logger       *slog.Logger
	keys         *writeKeyCache
	inserts      *insertGate
	now          func() time.Time
	budget       batchBudget
	clients      *clientUploads
	trustedProxy netip.Addr
}

func newBatchIngest(deps handlerDeps, budget batchBudget) *batchIngest {
	slots, wait := deps.maxInserts, deps.insertWait
	if slots <= 0 {
		slots = defaultMaxInserts
	}
	if wait <= 0 {
		wait = insertSlotWait
	}
	breaker := newCircuitBreaker(deps.now, breakerThreshold, breakerCooldown)
	return &batchIngest{
		logger:  deps.logger,
		keys:    deps.keys,
		inserts: newInsertGate(deps.store, slots, wait, breaker),
		now:     deps.now,
		budget:  budget,
		clients: &clientUploads{
			clients:     make(map[netip.Addr]*uploadClient),
			inFlightMax: deps.perIPLimit,
			clientBytes: budget.clientBytes,
		},
		trustedProxy: deps.trustedProxy,
	}
}

func (b *batchIngest) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Skew correction compares sent_at with arrival, not with the end of a slow upload.
	receivedAt := b.now().UTC()
	projectID, failure := authorizeProject(r, b.keys)
	if failure != nil {
		rejectBatch(w, *failure)
		return
	}
	if wait, open := b.inserts.breaker.unavailable(); open {
		rejectBatch(w, storageUnavailable(wait))
		return
	}
	compressed, failure := checkBatchFraming(r)
	if failure != nil {
		rejectBatch(w, *failure)
		return
	}
	client := b.clients.tryAcquire(clientKey(clientIP(r, b.trustedProxy)), time.Now())
	if client == nil {
		rejectBatch(w, errRateLimited)
		return
	}
	defer b.clients.release(client)

	reservation := batchReservation{
		budget: b.budget, client: client.bytes, declaredLarge: r.ContentLength > smallUploadLimit,
	}
	defer reservation.release()

	body, err := readBatchBody(w, r, compressed, &reservation)
	if err != nil {
		rejectBatch(w, bodyError(err))
		return
	}
	batch, err := parseEnvelope(body)
	if err != nil {
		writeError(w, envelopeError(err))
		return
	}
	results, err := b.ingest(r.Context(), projectID, receivedAt, batch)
	if errors.Is(err, errCircuitOpen) {
		wait, _ := b.inserts.breaker.unavailable()
		writeError(w, storageUnavailable(wait))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		Results []eventResult `json:"results"`
	}{Results: results})
}

// ingest stores the valid events. It returns errCircuitOpen, with no results,
// when ClickHouse inserts are failing and the batch was not attempted.
func (b *batchIngest) ingest(ctx context.Context, projectID string, receivedAt time.Time, batch batchEnvelope) ([]eventResult, error) {
	results, rows, stripped := processEvents(batchContext{
		projectID:  projectID,
		receivedAt: receivedAt,
		skew:       clockSkew(receivedAt, batch.sentAt),
	}, batch.events)
	if stripped > 0 {
		b.logger.Info("stripped unknown event fields", "project_id", projectID, "count", stripped)
	}
	if len(rows.events) == 0 {
		return results, nil
	}
	// Finish an insert the client stopped waiting for, so a disconnect cannot
	// leave events stored without their identity rows. A retry stores the
	// events again; readers deduplicate by event_id.
	storeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), storeTimeout)
	defer cancel()
	err := b.inserts.store(storeCtx, rows)
	switch {
	case err == nil:
		return results, nil
	case errors.Is(err, errCircuitOpen):
		return nil, err
	}
	b.logger.Warn("batch insert failed; valid events get retry", "project_id", projectID, "events", len(rows.events), "error", err)
	for index := range results {
		if results[index].Status == "accepted" {
			results[index].Status = "retry"
		}
	}
	return results, nil
}

func authorizeProject(r *http.Request, keys *writeKeyCache) (string, *apiError) {
	token, ok := bearer(r.Header.Values("Authorization"))
	if !ok {
		return "", &errUnauthorized
	}
	projectID, ok, loaded := keys.project(token)
	switch {
	case !loaded:
		return "", &errKeysUnavailable
	case !ok:
		return "", &errUnauthorized
	default:
		return projectID, nil
	}
}

func bearer(headers []string) (string, bool) {
	if len(headers) != 1 {
		return "", false
	}
	scheme, token, _ := strings.Cut(headers[0], " ")
	token = strings.TrimLeft(token, " ")
	if !strings.EqualFold(scheme, "Bearer") || !bearerToken.MatchString(token) {
		return "", false
	}
	return token, true
}

func rejectUnreadBody(w http.ResponseWriter) {
	// Prevent net/http from draining unfinished request bodies on early responses.
	w.Header().Set("Connection", "close")
	http.NewResponseController(w).SetReadDeadline(time.Now())
}
