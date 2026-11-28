package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	filterKindProperty = "property"
	filterKindContext  = "context"

	opEq          = "eq"
	opNeq         = "neq"
	opContains    = "contains"
	opNotContains = "not_contains"
	opSet         = "set"
	opNotSet      = "not_set"

	maxBreakdownValues  = 10
	otherBreakdownValue = "$other"
	// Events without the breakdown key are grouped under this value.
	noneBreakdownValue = "$none"

	maxRangeDays     = 366
	maxHourRangeDays = 31
	maxFilters       = 20
	maxNameLength    = 255 // event names and property keys (spec/schema/v1/event.json)
	maxValueLength   = 1024
	maxQueryBody     = 64 << 10

	maxSeries         = 5
	minFunnelSteps    = 2
	maxFunnelSteps    = 10
	maxFunnelWindow   = 90 * 24 * 60 * 60
	maxRetentionDay   = 90
	maxRetentionWeeks = 52
)

// requestError is a validation failure reported as HTTP 400 invalid_request.
type requestError struct{ message string }

func (e requestError) Error() string { return e.message }

func invalid(format string, args ...any) error {
	return requestError{message: fmt.Sprintf(format, args...)}
}

// decodeBody reads one JSON object of at most maxQueryBody bytes into out.
func decodeBody(w http.ResponseWriter, r *http.Request, out any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxQueryBody))
	if err := decoder.Decode(out); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return invalid("The request body must be at most %d bytes.", maxQueryBody)
		}
		return invalid("Send a JSON object matching the endpoint's request schema.")
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return invalid("The request body must contain a single JSON object.")
	}
	return nil
}

type filter struct {
	Kind  string  `json:"kind"`
	Key   string  `json:"key"`
	Op    string  `json:"op"`
	Value *string `json:"value,omitempty"`
}

type breakdown struct {
	Kind string `json:"kind"`
	Key  string `json:"key"`
}

func validateKey(kind, key, field string) error {
	switch kind {
	case filterKindContext:
		if _, ok := contextColumns[key]; !ok {
			return invalid("%s.key must be one of the context keys: %s.", field, strings.Join(contextKeys, ", "))
		}
	case filterKindProperty:
		if key == "" || utf8.RuneCountInString(key) > maxNameLength {
			return invalid("%s.key must be 1 to %d characters.", field, maxNameLength)
		}
	default:
		return invalid("%s.kind must be property or context.", field)
	}
	return nil
}

func validateFilters(filters []filter, field string) error {
	if len(filters) > maxFilters {
		return invalid("%s may hold at most %d filters.", field, maxFilters)
	}
	for i, f := range filters {
		name := fmt.Sprintf("%s[%d]", field, i)
		if err := validateKey(f.Kind, f.Key, name); err != nil {
			return err
		}
		switch f.Op {
		case opSet, opNotSet:
			if f.Value != nil {
				return invalid("%s.value must be omitted for op %s.", name, f.Op)
			}
		case opEq, opNeq, opContains, opNotContains:
			if f.Value == nil {
				return invalid("%s.value is required for op %s.", name, f.Op)
			}
			if utf8.RuneCountInString(*f.Value) > maxValueLength {
				return invalid("%s.value must be at most %d characters.", name, maxValueLength)
			}
			if (f.Op == opContains || f.Op == opNotContains) && *f.Value == "" {
				return invalid("%s.value must not be empty for op %s.", name, f.Op)
			}
		default:
			return invalid("%s.op must be one of eq, neq, contains, not_contains, set, not_set.", name)
		}
	}
	return nil
}

func validateEvent(event, field string) error {
	if event == "" || utf8.RuneCountInString(event) > maxNameLength {
		return invalid("%s must be 1 to %d characters.", field, maxNameLength)
	}
	return nil
}

func validateBreakdown(b *breakdown) error {
	if b == nil {
		return nil
	}
	return validateKey(b.Kind, b.Key, "breakdown")
}

// dateRange is a UTC range of whole days: [from, end).
type dateRange struct {
	from time.Time
	end  time.Time
}

func (r dateRange) days() int { return int(r.end.Sub(r.from) / (24 * time.Hour)) }

// previous returns the range of equal length that ends where r starts.
func (r dateRange) previous() dateRange {
	return dateRange{from: r.from.Add(-r.end.Sub(r.from)), end: r.from}
}

var (
	minQueryDate = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	maxQueryDate = time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
)

// parseDateRange reads inclusive YYYY-MM-DD dates (project timezone UTC).
func parseDateRange(from, to string, maxDays int) (dateRange, error) {
	start, err := parseDate(from, "date_from")
	if err != nil {
		return dateRange{}, err
	}
	last, err := parseDate(to, "date_to")
	if err != nil {
		return dateRange{}, err
	}
	if last.Before(start) {
		return dateRange{}, invalid("date_to must not be before date_from.")
	}
	r := dateRange{from: start, end: last.AddDate(0, 0, 1)}
	if r.days() > maxDays {
		return dateRange{}, invalid("The date range may span at most %d days.", maxDays)
	}
	return r, nil
}

func parseDate(value, field string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, value)
	if err != nil || t.Format(time.DateOnly) != value {
		return time.Time{}, invalid("%s must be a date in YYYY-MM-DD format.", field)
	}
	if t.Before(minQueryDate) || !t.Before(maxQueryDate) {
		return time.Time{}, invalid("%s must be between 2000-01-01 and 2099-12-31.", field)
	}
	return t, nil
}

// Insights

const (
	granularityHour = "hour"
	granularityDay  = "day"
	granularityWeek = "week"

	measureTotal   = "total"
	measureUniques = "uniques"
	measurePerUser = "per_user"
)

type insightsSeries struct {
	Event          string   `json:"event"`
	DefinedEventID string   `json:"defined_event_id"`
	Measure        string   `json:"measure"`
	Filters        []filter `json:"filters"`

	ref eventRef
}

type insightsRequest struct {
	DateFrom    string           `json:"date_from"`
	DateTo      string           `json:"date_to"`
	Granularity string           `json:"granularity"`
	Series      []insightsSeries `json:"series"`
	Breakdown   *breakdown       `json:"breakdown"`
	Filters     []filter         `json:"filters"`
	Compare     bool             `json:"compare"`
}

type insightsQuery struct {
	insightsRequest
	rng dateRange
}

func (r insightsRequest) validate() (insightsQuery, error) {
	switch r.Granularity {
	case granularityHour, granularityDay, granularityWeek:
	default:
		return insightsQuery{}, invalid("granularity must be hour, day or week.")
	}
	rng, err := parseDateRange(r.DateFrom, r.DateTo, maxRangeDays)
	if err != nil {
		return insightsQuery{}, err
	}
	if r.Granularity == granularityHour && rng.days() > maxHourRangeDays {
		return insightsQuery{}, invalid("Hourly insights may span at most %d days.", maxHourRangeDays)
	}
	if len(r.Series) < 1 || len(r.Series) > maxSeries {
		return insightsQuery{}, invalid("series must hold 1 to %d items.", maxSeries)
	}
	r.Series = slices.Clone(r.Series)
	for i, s := range r.Series {
		ref, err := newEventRef(s.Event, s.DefinedEventID, fmt.Sprintf("series[%d]", i), fmt.Sprintf("series[%d].event", i))
		if err != nil {
			return insightsQuery{}, err
		}
		r.Series[i].ref = ref
		switch s.Measure {
		case measureTotal, measureUniques, measurePerUser:
		default:
			return insightsQuery{}, invalid("series[%d].measure must be total, uniques or per_user.", i)
		}
		if err := validateFilters(s.Filters, fmt.Sprintf("series[%d].filters", i)); err != nil {
			return insightsQuery{}, err
		}
	}
	if err := validateBreakdown(r.Breakdown); err != nil {
		return insightsQuery{}, err
	}
	if err := validateFilters(r.Filters, "filters"); err != nil {
		return insightsQuery{}, err
	}
	return insightsQuery{insightsRequest: r, rng: rng}, nil
}

func (q *insightsQuery) eventRefs() []*eventRef {
	refs := make([]*eventRef, len(q.Series))
	for i := range q.Series {
		refs[i] = &q.Series[i].ref
	}
	return refs
}

// Funnels

type funnelStep struct {
	Event          string   `json:"event"`
	DefinedEventID string   `json:"defined_event_id"`
	Filters        []filter `json:"filters"`

	ref eventRef
}

type funnelRequest struct {
	DateFrom      string       `json:"date_from"`
	DateTo        string       `json:"date_to"`
	Steps         []funnelStep `json:"steps"`
	WindowSeconds int64        `json:"window_seconds"`
	Breakdown     *breakdown   `json:"breakdown"`
	Filters       []filter     `json:"filters"`
}

type funnelQuery struct {
	funnelRequest
	rng dateRange
}

func (r funnelRequest) validate() (funnelQuery, error) {
	rng, err := parseDateRange(r.DateFrom, r.DateTo, maxRangeDays)
	if err != nil {
		return funnelQuery{}, err
	}
	if len(r.Steps) < minFunnelSteps || len(r.Steps) > maxFunnelSteps {
		return funnelQuery{}, invalid("steps must hold %d to %d items.", minFunnelSteps, maxFunnelSteps)
	}
	r.Steps = slices.Clone(r.Steps)
	for i, s := range r.Steps {
		ref, err := newEventRef(s.Event, s.DefinedEventID, fmt.Sprintf("steps[%d]", i), fmt.Sprintf("steps[%d].event", i))
		if err != nil {
			return funnelQuery{}, err
		}
		r.Steps[i].ref = ref
		if err := validateFilters(s.Filters, fmt.Sprintf("steps[%d].filters", i)); err != nil {
			return funnelQuery{}, err
		}
	}
	if r.WindowSeconds < 1 || r.WindowSeconds > maxFunnelWindow {
		return funnelQuery{}, invalid("window_seconds must be from 1 to %d.", maxFunnelWindow)
	}
	if err := validateBreakdown(r.Breakdown); err != nil {
		return funnelQuery{}, err
	}
	if err := validateFilters(r.Filters, "filters"); err != nil {
		return funnelQuery{}, err
	}
	return funnelQuery{funnelRequest: r, rng: rng}, nil
}

func (q *funnelQuery) eventRefs() []*eventRef {
	refs := make([]*eventRef, len(q.Steps))
	for i := range q.Steps {
		refs[i] = &q.Steps[i].ref
	}
	return refs
}

// Retention

const (
	periodDay  = "day"
	periodWeek = "week"
)

type retentionRequest struct {
	DateFrom    string     `json:"date_from"`
	DateTo      string     `json:"date_to"`
	StartEvent  eventField `json:"start_event"`
	ReturnEvent eventField `json:"return_event"`
	Period      string     `json:"period"`
	Periods     int        `json:"periods"`
	Filters     []filter   `json:"filters"`
}

type retentionQuery struct {
	retentionRequest
	rng         dateRange
	start, back eventRef
}

func (r retentionRequest) validate() (retentionQuery, error) {
	rng, err := parseDateRange(r.DateFrom, r.DateTo, maxRangeDays)
	if err != nil {
		return retentionQuery{}, err
	}
	start, err := r.StartEvent.validate("start_event")
	if err != nil {
		return retentionQuery{}, err
	}
	back, err := r.ReturnEvent.validate("return_event")
	if err != nil {
		return retentionQuery{}, err
	}
	switch r.Period {
	case periodDay:
		if r.Periods < 1 || r.Periods > maxRetentionDay {
			return retentionQuery{}, invalid("periods must be from 1 to %d for daily retention.", maxRetentionDay)
		}
	case periodWeek:
		if r.Periods < 1 || r.Periods > maxRetentionWeeks {
			return retentionQuery{}, invalid("periods must be from 1 to %d for weekly retention.", maxRetentionWeeks)
		}
	default:
		return retentionQuery{}, invalid("period must be day or week.")
	}
	if err := validateFilters(r.Filters, "filters"); err != nil {
		return retentionQuery{}, err
	}
	return retentionQuery{retentionRequest: r, rng: rng, start: start, back: back}, nil
}

func (q *retentionQuery) eventRefs() []*eventRef { return []*eventRef{&q.start, &q.back} }
