package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Mixpanel Query API client (https://docs.mixpanel.com/reference/overview).
//
// Endpoints used:
//   - GET /events/names: the most common event names of the last 31 days.
//   - GET /events: daily totals for a JSON array of event names.
//   - GET /segmentation: daily totals for one event with a `where`
//     expression; used only when PATH_MIXPANEL_WHERE is set because it costs
//     one query per event (and the endpoint is in maintenance mode).
//
// Dates are calendar days in the Mixpanel project's timezone (project
// settings control output; storage is UTC). Requests are sequential (the API
// allows 5 concurrent queries) and paced below 60 queries per hour. 429 and
// 5xx responses are retried, honoring Retry-After when present.

const (
	mixpanelTimeout     = 2 * time.Minute
	mixpanelMaxAttempts = 6
	mixpanelBaseBackoff = 5 * time.Second
	mixpanelMaxBackoff  = 5 * time.Minute
	mixpanelMaxBody     = 32 << 20
	// /events takes the names in the query string; keep URLs well under
	// common 8 KiB limits.
	maxEventsPerRequest    = 50
	maxEventParamBytes     = 4000
	mixpanelDateLayout     = "2006-01-02"
	mixpanelErrorBodyBytes = 512
)

type mixpanelClient struct {
	base        string
	projectID   string
	workspaceID string
	user        string
	secret      string
	where       string
	http        *http.Client
	limiter     *hourlyLimiter
	sleep       func(context.Context, time.Duration) error
	logger      *slog.Logger
}

func newMixpanelClient(cfg config, logger *slog.Logger) *mixpanelClient {
	return &mixpanelClient{
		base:        cfg.mixpanelBase,
		projectID:   cfg.mixpanelProjectID,
		workspaceID: cfg.mixpanelWorkspaceID,
		user:        cfg.mixpanelUser,
		secret:      cfg.mixpanelSecret,
		where:       cfg.mixpanelWhere,
		http: &http.Client{
			Timeout: mixpanelTimeout,
			// Never forward the Authorization header to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		limiter: newHourlyLimiter(cfg.queriesPerHour, time.Now),
		sleep:   sleepContext,
		logger:  logger,
	}
}

// EventNames returns up to limit event names from the last 31 days.
func (c *mixpanelClient) EventNames(ctx context.Context, limit int) ([]string, error) {
	params := url.Values{"type": {"general"}, "limit": {strconv.Itoa(limit)}}
	var names []string
	if err := c.get(ctx, "/events/names", params, &names); err != nil {
		return nil, fmt.Errorf("Mixpanel event names: %w", err)
	}
	return names, nil
}

// Counts returns event → day → total for days (ascending, YYYY-MM-DD).
// Events without data get no entry; callers treat that as zero.
func (c *mixpanelClient) Counts(ctx context.Context, events, days []string) (map[string]map[string]uint64, error) {
	if len(events) == 0 || len(days) == 0 {
		return map[string]map[string]uint64{}, nil
	}
	if c.where != "" {
		return c.segmentationCounts(ctx, events, days)
	}
	counts := map[string]map[string]uint64{}
	for _, chunk := range chunkEvents(events) {
		encoded, err := json.Marshal(chunk)
		if err != nil {
			return nil, err
		}
		params := url.Values{
			"event":     {string(encoded)},
			"type":      {"general"},
			"unit":      {"day"},
			"from_date": {days[0]},
			"to_date":   {days[len(days)-1]},
		}
		var response seriesResponse
		if err := c.get(ctx, "/events", params, &response); err != nil {
			return nil, fmt.Errorf("Mixpanel event counts: %w", err)
		}
		if err := response.merge(counts, days); err != nil {
			return nil, fmt.Errorf("Mixpanel event counts: %w", err)
		}
	}
	return counts, nil
}

func (c *mixpanelClient) segmentationCounts(ctx context.Context, events, days []string) (map[string]map[string]uint64, error) {
	counts := map[string]map[string]uint64{}
	for _, event := range events {
		params := url.Values{
			"event":     {event},
			"type":      {"general"},
			"unit":      {"day"},
			"from_date": {days[0]},
			"to_date":   {days[len(days)-1]},
			"where":     {c.where},
		}
		var response seriesResponse
		if err := c.get(ctx, "/segmentation", params, &response); err != nil {
			return nil, fmt.Errorf("Mixpanel segmentation for one event: %w", err)
		}
		if err := response.merge(counts, days); err != nil {
			return nil, fmt.Errorf("Mixpanel segmentation: %w", err)
		}
	}
	return counts, nil
}

// seriesResponse is the shape shared by /events and /segmentation:
// {"data":{"series":[days…],"values":{event:{day:count}}}}.
type seriesResponse struct {
	Data struct {
		Series []string                      `json:"series"`
		Values map[string]map[string]float64 `json:"values"`
	} `json:"data"`
}

func (r seriesResponse) merge(into map[string]map[string]uint64, days []string) error {
	wanted := make(map[string]bool, len(days))
	for _, day := range days {
		wanted[day] = true
	}
	for event, byDay := range r.Data.Values {
		for day, value := range byDay {
			// A day outside the request means Mixpanel bucketed differently
			// than requested, so no count from this response can be trusted.
			if !wanted[day] {
				return fmt.Errorf("unexpected day %q in the response", day)
			}
			if value < 0 || value != float64(uint64(value)) {
				return fmt.Errorf("count %v is not a whole number", value)
			}
			if into[event] == nil {
				into[event] = map[string]uint64{}
			}
			into[event][day] += uint64(value)
		}
	}
	return nil
}

// chunkEvents splits names so each /events request stays small.
func chunkEvents(events []string) [][]string {
	var chunks [][]string
	var current []string
	size := 0
	for _, event := range events {
		encoded := len(url.QueryEscape(event)) + 6 // quotes and comma, escaped
		if len(current) > 0 && (len(current) == maxEventsPerRequest || size+encoded > maxEventParamBytes) {
			chunks = append(chunks, current)
			current, size = nil, 0
		}
		current = append(current, event)
		size += encoded
	}
	if len(current) > 0 {
		chunks = append(chunks, current)
	}
	return chunks
}

// statusError is a non-200 response.
type statusError struct {
	status     int
	retryAfter time.Duration
	message    string
}

func (e *statusError) Error() string {
	if e.message == "" {
		return fmt.Sprintf("HTTP %d", e.status)
	}
	return fmt.Sprintf("HTTP %d: %s", e.status, e.message)
}

func (e *statusError) retryable() bool {
	return e.status == http.StatusTooManyRequests || e.status >= 500
}

func (c *mixpanelClient) get(ctx context.Context, path string, params url.Values, out any) error {
	params.Set("project_id", c.projectID)
	if c.workspaceID != "" {
		params.Set("workspace_id", c.workspaceID)
	}
	endpoint := c.base + path + "?" + params.Encode()
	var lastErr error
	for attempt := range mixpanelMaxAttempts {
		if err := c.limiter.wait(ctx, c.sleep); err != nil {
			return err
		}
		err := c.attempt(ctx, endpoint, out)
		if err == nil {
			return nil
		}
		lastErr = err
		var status *statusError
		retryable := errors.As(err, &status) && status.retryable()
		if !retryable && !isTransportError(err) {
			return err
		}
		if attempt == mixpanelMaxAttempts-1 {
			break
		}
		delay := min(mixpanelBaseBackoff<<attempt, mixpanelMaxBackoff)
		if status != nil && status.retryAfter > 0 {
			delay = min(status.retryAfter, mixpanelMaxBackoff)
		}
		c.logger.Warn("Mixpanel request failed; retrying", "path", path, "attempt", attempt+1, "delay", delay.String(), "error", err)
		if err := c.sleep(ctx, delay); err != nil {
			return err
		}
	}
	return fmt.Errorf("gave up after %d attempts: %w", mixpanelMaxAttempts, lastErr)
}

func (c *mixpanelClient) attempt(ctx context.Context, endpoint string, out any) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	request.SetBasicAuth(c.user, c.secret)
	request.Header.Set("Accept", "application/json")
	response, err := c.http.Do(request)
	if err != nil {
		return transportError{err}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(response.Body, mixpanelErrorBodyBytes))
		return &statusError{
			status:     response.StatusCode,
			retryAfter: parseRetryAfter(response.Header.Get("Retry-After"), time.Now()),
			message:    errorMessage(body),
		}
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, mixpanelMaxBody+1))
	if err != nil {
		return transportError{err}
	}
	if len(body) > mixpanelMaxBody {
		return errors.New("response too large")
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

// errorMessage keeps Mixpanel's {"error": "..."} text, which describes the
// request, never the credentials. Other bodies are dropped.
func errorMessage(body []byte) string {
	var parsed struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		return strings.TrimSpace(parsed.Error)
	}
	return ""
}

// transportError wraps network failures without the request URL.
type transportError struct{ err error }

func (e transportError) Error() string {
	var urlErr *url.Error
	if errors.As(e.err, &urlErr) {
		return "request failed: " + urlErr.Err.Error()
	}
	return "request failed: " + e.err.Error()
}

func (e transportError) Unwrap() error { return e.err }

func isTransportError(err error) bool {
	var t transportError
	return errors.As(err, &t) && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded)
}

// parseRetryAfter reads delay-seconds or an HTTP date.
func parseRetryAfter(value string, now time.Time) time.Duration {
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil && at.After(now) {
		return at.Sub(now)
	}
	return 0
}

// hourlyLimiter allows at most limit calls in any rolling hour.
type hourlyLimiter struct {
	mu    sync.Mutex
	limit int
	now   func() time.Time
	calls []time.Time
}

func newHourlyLimiter(limit int, now func() time.Time) *hourlyLimiter {
	return &hourlyLimiter{limit: limit, now: now}
}

func (l *hourlyLimiter) wait(ctx context.Context, sleep func(context.Context, time.Duration) error) error {
	for {
		l.mu.Lock()
		now := l.now()
		kept := l.calls[:0]
		for _, call := range l.calls {
			if now.Sub(call) < time.Hour {
				kept = append(kept, call)
			}
		}
		l.calls = kept
		if len(l.calls) < l.limit {
			l.calls = append(l.calls, now)
			l.mu.Unlock()
			return nil
		}
		delay := l.calls[0].Add(time.Hour).Sub(now)
		l.mu.Unlock()
		if err := sleep(ctx, delay); err != nil {
			return err
		}
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
