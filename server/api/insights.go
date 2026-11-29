package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"golang.org/x/sync/errgroup"
)

const (
	// 11 breakdown values x 745 hourly points stays below this.
	insightsMaxRows = 10_000
	// Series queries one request runs against ClickHouse at the same time.
	insightsConcurrency = 4
	isoSecond           = "2006-01-02T15:04:05Z"
)

type insightsPoint struct {
	T string  `json:"t"`
	V float64 `json:"v"`
}

type insightsSeriesResult struct {
	// SeriesIndex is the position of the requested series this result answers.
	SeriesIndex    int     `json:"series_index"`
	Label          string  `json:"label"`
	Event          string  `json:"event"`
	DefinedEventID *string `json:"defined_event_id,omitempty"`
	Measure        string  `json:"measure"`
	// BreakdownValue is null without a breakdown, for events without the
	// key, and for the bucket of values outside the top ten (IsOther).
	BreakdownValue *string         `json:"breakdown_value"`
	IsOther        bool            `json:"is_other,omitempty"`
	Total          float64         `json:"total"`
	Points         []insightsPoint `json:"points"`
}

type insightsResponse struct {
	Series  []insightsSeriesResult  `json:"series"`
	Compare *[]insightsSeriesResult `json:"compare"`
}

// topValues are the breakdown values that get their own series; every other
// value, and events without the key unless unset is true, fall into one
// "other values" series.
type topValues struct {
	values []string
	unset  bool
}

// breakdownKey identifies one series of a breakdown.
type breakdownKey struct {
	Set   uint8  `json:"k_set"`
	Val   string `json:"k_val"`
	Other uint8  `json:"k_other"`
}

func (k breakdownKey) less(o breakdownKey) int {
	return cmp.Or(cmp.Compare(k.Other, o.Other), cmp.Compare(o.Set, k.Set), cmp.Compare(k.Val, o.Val))
}

type insightsBucket struct {
	expr string
	step string
	// first returns the first bucket start for a range starting at t.
	first func(time.Time) time.Time
	next  func(time.Time) time.Time
}

var insightsBuckets = map[string]insightsBucket{
	granularityHour: {"toDateTime(toStartOfHour(ts), 'UTC')", "INTERVAL 1 HOUR",
		func(t time.Time) time.Time { return t }, func(t time.Time) time.Time { return t.Add(time.Hour) }},
	granularityDay: {"toDateTime(toStartOfDay(ts), 'UTC')", "INTERVAL 1 DAY",
		func(t time.Time) time.Time { return t }, func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }},
	granularityWeek: {"toDateTime(toMonday(ts), 'UTC')", "INTERVAL 1 WEEK",
		mondayOf, func(t time.Time) time.Time { return t.AddDate(0, 0, 7) }},
}

// mondayOf returns the start of the ISO week (Monday, UTC) containing t.
func mondayOf(t time.Time) time.Time {
	offset := (int(t.Weekday()) + 6) % 7
	return time.Date(t.Year(), t.Month(), t.Day()-offset, 0, 0, 0, 0, time.UTC)
}

var insightsMeasures = map[string]string{
	measureTotal:   "toFloat64(count())",
	measureUniques: "toFloat64(uniqExact(pid))",
	measurePerUser: "count() / uniqExact(pid)",
}

type insightsSQL struct {
	points string
	totals string
	params map[string]string
}

// buildTopValuesSQL lists the most frequent breakdown keys of one series
// over rng, which is always the current range: the previous range of a
// comparison reuses them so both periods split events the same way.
func buildTopValuesSQL(projectID string, q insightsQuery, series insightsSeries, rng dateRange) (string, map[string]string) {
	p := newSQLParams(projectID)
	where := []string{series.ref.sql(p), p.filtersSQL(q.Filters), p.filtersSQL(series.Filters)}
	source := p.resolvedEvents(rng.from, rng.end, where, p.breakdownColumns(q.Breakdown))
	sql := `SELECT bd_set, bd_val
FROM (` + source + `)
GROUP BY bd_set, bd_val
ORDER BY count() DESC, bd_set DESC, bd_val ASC
LIMIT ` + strconv.Itoa(maxBreakdownValues) + `
FORMAT JSONEachRow`
	return sql, p.values
}

// buildInsightsSQL returns the dense time series and the per-breakdown totals
// for one series over rng. Totals are computed separately because uniques over
// the range are not the sum of per-bucket uniques. top is nil without a breakdown.
func buildInsightsSQL(projectID string, q insightsQuery, series insightsSeries, rng dateRange, top *topValues) insightsSQL {
	p := newSQLParams(projectID)
	where := []string{series.ref.sql(p), p.filtersSQL(q.Filters), p.filtersSQL(series.Filters)}
	var extra []sourceColumn
	key := "toUInt8(0) AS k_other, toUInt8(0) AS k_set, '' AS k_val"
	if top != nil {
		extra = p.breakdownColumns(q.Breakdown)
		unset := "0"
		if top.unset {
			unset = "1"
		}
		key = "toUInt8(if(bd_set = 1, NOT has(" + p.stringArray(top.values) + ", bd_val), " +
			p.named("top_unset", "UInt8", unset) + " = 0)) AS k_other, if(k_other = 1, 0, bd_set) AS k_set, if(k_other = 1, '', bd_val) AS k_val"
	}
	source := p.resolvedEvents(rng.from, rng.end, where, extra)
	bucket := insightsBuckets[q.Granularity]
	measure := insightsMeasures[series.Measure]
	fillFrom := p.named("fill_from", "String", chTime(bucket.first(rng.from))[:19])
	fillTo := p.named("fill_to", "String", chTime(rng.end)[:19])

	points := `SELECT k_set, k_val, k_other, bucket, ` + measure + ` AS value
FROM (SELECT ` + key + `, ` + bucket.expr + ` AS bucket, pid
	FROM (` + source + `))
GROUP BY k_set, k_val, k_other, bucket
ORDER BY k_set ASC, k_val ASC, k_other ASC, bucket ASC WITH FILL FROM toDateTime(` + fillFrom + `, 'UTC') TO toDateTime(` + fillTo + `, 'UTC') STEP ` + bucket.step + `
FORMAT JSONEachRow`
	totals := `SELECT k_set, k_val, k_other, ` + measure + ` AS value, count() AS events
FROM (SELECT ` + key + `, pid
	FROM (` + source + `))
GROUP BY k_set, k_val, k_other
FORMAT JSONEachRow`
	return insightsSQL{points: points, totals: totals, params: p.values}
}

func (s clickHouseAnalytics) Insights(ctx context.Context, projectID string, q insightsQuery) (insightsResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	tops := make([]*topValues, len(q.Series))
	if q.Breakdown != nil {
		group, groupCtx := errgroup.WithContext(ctx)
		group.SetLimit(insightsConcurrency)
		for i, series := range q.Series {
			group.Go(func() error {
				top, err := s.insightsTopValues(groupCtx, projectID, q, series)
				tops[i] = top
				return err
			})
		}
		if err := group.Wait(); err != nil {
			return insightsResponse{}, err
		}
	}

	ranges := []dateRange{q.rng}
	if q.Compare {
		ranges = append(ranges, q.rng.previous())
	}
	results := make([][]insightsSeriesResult, len(ranges)*len(q.Series))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(insightsConcurrency)
	for r, rng := range ranges {
		for i := range q.Series {
			group.Go(func() error {
				result, err := s.insightsSeries(groupCtx, projectID, q, i, rng, tops[i])
				results[r*len(q.Series)+i] = result
				return err
			})
		}
	}
	if err := group.Wait(); err != nil {
		return insightsResponse{}, err
	}
	response := insightsResponse{Series: concatSeries(results[:len(q.Series)])}
	if q.Compare {
		compare := concatSeries(results[len(q.Series):])
		response.Compare = &compare
	}
	return response, nil
}

// concatSeries joins per-series results into a JSON array, [] rather than
// null when a breakdown left no series with events.
func concatSeries(results [][]insightsSeriesResult) []insightsSeriesResult {
	return append([]insightsSeriesResult{}, slices.Concat(results...)...)
}

func (s clickHouseAnalytics) insightsTopValues(ctx context.Context, projectID string, q insightsQuery, series insightsSeries) (*topValues, error) {
	sql, params := buildTopValuesSQL(projectID, q, series, q.rng)
	top := &topValues{values: []string{}}
	err := s.read(ctx, sql, params, maxBreakdownValues, func(raw json.RawMessage) error {
		var row struct {
			Set   uint8  `json:"bd_set"`
			Value string `json:"bd_val"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode breakdown value: %w", err)
		}
		if row.Set == 0 {
			top.unset = true
		} else {
			top.values = append(top.values, row.Value)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query breakdown values: %w", err)
	}
	return top, nil
}

func (s clickHouseAnalytics) insightsSeries(ctx context.Context, projectID string, q insightsQuery, index int,
	rng dateRange, top *topValues) ([]insightsSeriesResult, error) {
	series := q.Series[index]
	built := buildInsightsSQL(projectID, q, series, rng, top)
	type totalRow struct {
		breakdownKey
		Value  float64 `json:"value"`
		Events uint64  `json:"events"`
	}
	var totals []totalRow
	err := s.read(ctx, built.totals, built.params, maxBreakdownValues+2, func(raw json.RawMessage) error {
		var row totalRow
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode insights total: %w", err)
		}
		totals = append(totals, row)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query insights totals: %w", err)
	}

	bucket := insightsBuckets[q.Granularity]
	var grid []string
	for t := bucket.first(rng.from); t.Before(rng.end); t = bucket.next(t) {
		grid = append(grid, t.Format(isoSecond))
	}
	points := map[breakdownKey]map[string]float64{}
	err = s.read(ctx, built.points, built.params, insightsMaxRows, func(raw json.RawMessage) error {
		var row struct {
			breakdownKey
			Bucket string  `json:"bucket"`
			Value  float64 `json:"value"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode insights point: %w", err)
		}
		if points[row.breakdownKey] == nil {
			points[row.breakdownKey] = map[string]float64{}
		}
		points[row.breakdownKey][row.Bucket] = row.Value
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query insights points: %w", err)
	}

	// Without a breakdown every series answers, even without events; with
	// one, only keys that had events in rng do.
	if top == nil && len(totals) == 0 {
		totals = []totalRow{{}}
	}
	// Largest breakdown values first; other values always last.
	slices.SortFunc(totals, func(a, b totalRow) int {
		return cmp.Or(cmp.Compare(a.Other, b.Other), cmp.Compare(b.Events, a.Events), a.less(b.breakdownKey))
	})
	results := make([]insightsSeriesResult, 0, len(totals))
	for _, total := range totals {
		name := series.ref.name()
		result := insightsSeriesResult{SeriesIndex: index, Label: name, Event: name, DefinedEventID: series.ref.definedEventID(),
			Measure: series.Measure, Total: total.Value, Points: make([]insightsPoint, len(grid))}
		if top != nil {
			result.Label = name + " · " + breakdownLabel(total.breakdownKey)
			switch {
			case total.Other == 1:
				result.IsOther = true
			case total.Set == 1:
				value := total.Val
				result.BreakdownValue = &value
			}
		}
		for i, t := range grid {
			result.Points[i] = insightsPoint{T: t, V: points[total.breakdownKey][t]}
		}
		results = append(results, result)
	}
	return results, nil
}

// breakdownLabel names a breakdown series for humans.
func breakdownLabel(k breakdownKey) string {
	switch {
	case k.Other == 1:
		return "Other values"
	case k.Set == 0:
		return "(not set)"
	default:
		return k.Val
	}
}
