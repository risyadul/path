package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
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
	Label          string          `json:"label"`
	Event          string          `json:"event"`
	DefinedEventID *string         `json:"defined_event_id,omitempty"`
	Measure        string          `json:"measure"`
	BreakdownValue *string         `json:"breakdown_value"`
	Total          float64         `json:"total"`
	Points         []insightsPoint `json:"points"`
}

type insightsResponse struct {
	Series  []insightsSeriesResult  `json:"series"`
	Compare *[]insightsSeriesResult `json:"compare"`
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

// buildInsightsSQL returns the dense time series and the per-breakdown totals
// for one series over rng. Totals are computed separately because uniques over
// the range are not the sum of per-bucket uniques.
func buildInsightsSQL(projectID string, q insightsQuery, series insightsSeries, rng dateRange) insightsSQL {
	p := newSQLParams(projectID)
	where := []string{series.ref.sql(p), p.filtersSQL(q.Filters), p.filtersSQL(series.Filters)}
	var extra []sourceColumn
	bd := "''"
	if q.Breakdown != nil {
		extra = append(extra, sourceColumn{"bd_raw", p.valueExpr(q.Breakdown.Kind, q.Breakdown.Key)})
	}
	source := p.resolvedEvents(rng.from, rng.end, where, extra)
	if q.Breakdown != nil {
		bd = topValuesSQL(source)
	}
	bucket := insightsBuckets[q.Granularity]
	measure := insightsMeasures[series.Measure]
	fillFrom := p.named("fill_from", "String", chTime(bucket.first(rng.from))[:19])
	fillTo := p.named("fill_to", "String", chTime(rng.end)[:19])

	points := `SELECT bd, bucket, ` + measure + ` AS value
FROM (SELECT ` + bd + ` AS bd, ` + bucket.expr + ` AS bucket, pid
	FROM (` + source + `))
GROUP BY bd, bucket
ORDER BY bd ASC, bucket ASC WITH FILL FROM toDateTime(` + fillFrom + `, 'UTC') TO toDateTime(` + fillTo + `, 'UTC') STEP ` + bucket.step + `
FORMAT JSONEachRow`
	totals := `SELECT bd, ` + measure + ` AS value, count() AS events
FROM (SELECT ` + bd + ` AS bd, pid
	FROM (` + source + `))
GROUP BY bd
FORMAT JSONEachRow`
	return insightsSQL{points: points, totals: totals, params: p.values}
}

func (s clickHouseAnalytics) Insights(ctx context.Context, projectID string, q insightsQuery) (insightsResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	ranges := []dateRange{q.rng}
	if q.Compare {
		ranges = append(ranges, q.rng.previous())
	}
	results := make([][]insightsSeriesResult, len(ranges)*len(q.Series))
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(insightsConcurrency)
	for r, rng := range ranges {
		for i, series := range q.Series {
			group.Go(func() error {
				result, err := s.insightsSeries(groupCtx, projectID, q, series, rng)
				results[r*len(q.Series)+i] = result
				return err
			})
		}
	}
	if err := group.Wait(); err != nil {
		return insightsResponse{}, err
	}
	response := insightsResponse{Series: slices.Concat(results[:len(q.Series)]...)}
	if q.Compare {
		compare := slices.Concat(results[len(q.Series):]...)
		response.Compare = &compare
	}
	return response, nil
}

func (s clickHouseAnalytics) insightsSeries(ctx context.Context, projectID string, q insightsQuery, series insightsSeries, rng dateRange) ([]insightsSeriesResult, error) {
	built := buildInsightsSQL(projectID, q, series, rng)
	type totalRow struct {
		BD     string  `json:"bd"`
		Value  float64 `json:"value"`
		Events uint64  `json:"events"`
	}
	var totals []totalRow
	err := s.read(ctx, built.totals, built.params, maxBreakdownValues+1, func(raw json.RawMessage) error {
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
	points := map[string]map[string]float64{}
	err = s.read(ctx, built.points, built.params, insightsMaxRows, func(raw json.RawMessage) error {
		var row struct {
			BD     string  `json:"bd"`
			Bucket string  `json:"bucket"`
			Value  float64 `json:"value"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode insights point: %w", err)
		}
		if points[row.BD] == nil {
			points[row.BD] = map[string]float64{}
		}
		points[row.BD][row.Bucket] = row.Value
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query insights points: %w", err)
	}

	if q.Breakdown == nil && len(totals) == 0 {
		totals = []totalRow{{}}
	}
	// Largest breakdown values first; $other always last.
	slices.SortFunc(totals, func(a, b totalRow) int {
		if (a.BD == otherBreakdownValue) != (b.BD == otherBreakdownValue) {
			if a.BD == otherBreakdownValue {
				return 1
			}
			return -1
		}
		return cmp.Or(cmp.Compare(b.Events, a.Events), cmp.Compare(a.BD, b.BD))
	})
	results := make([]insightsSeriesResult, 0, len(totals))
	for _, total := range totals {
		name := series.ref.name()
		result := insightsSeriesResult{Label: name, Event: name, DefinedEventID: series.ref.definedEventID(),
			Measure: series.Measure, Total: total.Value, Points: make([]insightsPoint, len(grid))}
		if q.Breakdown != nil {
			value := total.BD
			if value == "" {
				value = noneBreakdownValue
			}
			result.BreakdownValue = &value
			result.Label = name + " · " + value
		}
		for i, t := range grid {
			result.Points[i] = insightsPoint{T: t, V: points[total.BD][t]}
		}
		results = append(results, result)
	}
	return results, nil
}
