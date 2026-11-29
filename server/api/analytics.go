package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/risyadul/path/server/internal/clickhouse"
)

// analyticsStore answers the M2 dashboard queries (docs: M2 API contract).
type analyticsStore interface {
	EventNames(ctx context.Context, projectID, search string, limit int) ([]eventName, error)
	PropertyKeys(ctx context.Context, projectID, event string) ([]propertyKey, error)
	Insights(ctx context.Context, projectID string, q insightsQuery) (insightsResponse, error)
	Funnel(ctx context.Context, projectID string, q funnelQuery) (funnelResponse, error)
	Retention(ctx context.Context, projectID string, q retentionQuery) (retentionResponse, error)
	Persons(ctx context.Context, projectID string, q personsQuery) (personsResponse, error)
	Person(ctx context.Context, projectID, personID string) (personDetail, error)
	PersonEvents(ctx context.Context, projectID, personID string, before *keysetCursor, limit int) (personEventsResponse, error)
	PreviewDefinedEvent(ctx context.Context, projectID string, rule definedRule, rng dateRange) (definedPreview, error)
	DefinedEventStats(ctx context.Context, projectID string, events []definedEvent) ([]eventName, error)
}

type clickHouseAnalytics struct{ client rowReader }

const analyticsMaxResponseBytes = 8 << 20

func (s clickHouseAnalytics) read(ctx context.Context, sql string, params map[string]string, maxRows int, row func(json.RawMessage) error) error {
	return s.client.ReadRows(ctx, clickhouse.ReadQuery{
		SQL:              sql,
		Params:           params,
		Settings:         analyticsSettings(maxRows, analyticsMaxResponseBytes),
		MaxResponseBytes: analyticsMaxResponseBytes,
	}, row)
}

// The store is read through these methods so tests can swap a.analytics after
// the routes are built.
func (a *api) analyticsInsights(ctx context.Context, projectID string, q insightsQuery) (insightsResponse, error) {
	return a.analytics.Insights(ctx, projectID, q)
}

func (a *api) analyticsFunnel(ctx context.Context, projectID string, q funnelQuery) (funnelResponse, error) {
	return a.analytics.Funnel(ctx, projectID, q)
}

func (a *api) analyticsRetention(ctx context.Context, projectID string, q retentionQuery) (retentionResponse, error) {
	return a.analytics.Retention(ctx, projectID, q)
}

// validatable is a request body that turns itself into a checked query.
type validatable[Q any] interface {
	validate() (Q, error)
}

// queryHandler decodes and validates a JSON body R, then runs it.
func queryHandler[R validatable[Q], Q any, Out any](a *api, run func(context.Context, string, Q) (Out, error)) projectHandler {
	return func(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
		var body R
		if err := decodeBody(w, r, &body); err != nil {
			writeRequestError(w, err)
			return
		}
		q, err := body.validate()
		if err != nil {
			writeRequestError(w, err)
			return
		}
		if withRefs, ok := any(&q).(eventRefQuery); ok {
			if err := a.resolveEventRefs(r.Context(), projectID, withRefs.eventRefs()); err != nil {
				var invalidRequest requestError
				if errors.As(err, &invalidRequest) {
					writeRequestError(w, err)
				} else {
					writeInternal(w, a.logger, r, err)
				}
				return
			}
		}
		result, err := run(r.Context(), projectID, q)
		if err != nil {
			a.writeQueryError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	}
}

func writeRequestError(w http.ResponseWriter, err error) {
	var invalidRequest requestError
	if errors.As(err, &invalidRequest) {
		writeError(w, http.StatusBadRequest, "invalid_request", invalidRequest.message)
		return
	}
	writeError(w, http.StatusBadRequest, "invalid_request", "The request is not valid.")
}

// ClickHouse error codes for queries stopped by the API's resource caps:
// TIMEOUT_EXCEEDED, MEMORY_LIMIT_EXCEEDED, TOO_MANY_ROWS_OR_BYTES.
var resourceErrorCodes = []string{"Code: 159.", "Code: 241.", "Code: 396."}

const tooExpensiveMessage = "The query needed too much time or memory. Narrow the date range, filters or breakdown."

// writeQueryError reports queries that hit a resource cap as 422 so the user
// can narrow them, and every other storage failure as 503.
func (a *api) writeQueryError(w http.ResponseWriter, r *http.Request, err error) {
	a.writeQueryErrorMessage(w, r, err, tooExpensiveMessage)
}

// writeQueryErrorMessage is writeQueryError with the 422 message for routes
// whose users cannot narrow the query by date, filters or breakdown.
func (a *api) writeQueryErrorMessage(w http.ResponseWriter, r *http.Request, err error, tooExpensive string) {
	if errors.Is(err, errNotFound) {
		writeNotFound(w)
		return
	}
	exceeded := errors.Is(err, context.DeadlineExceeded) || errors.Is(err, clickhouse.ErrResponseTooLarge)
	for _, code := range resourceErrorCodes {
		exceeded = exceeded || strings.Contains(err.Error(), code)
	}
	if exceeded && r.Context().Err() == nil {
		a.logger.Warn("query exceeded limits", "route", r.Pattern, "error", err)
		writeError(w, http.StatusUnprocessableEntity, "query_too_expensive", tooExpensive)
		return
	}
	writeUnavailable(w, a.logger, r, err)
}
