package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type funnelStepResult struct {
	Event                     string   `json:"event"`
	DefinedEventID            *string  `json:"defined_event_id,omitempty"`
	Count                     uint64   `json:"count"`
	ConversionFromFirst       float64  `json:"conversion_from_first"`
	ConversionFromPrevious    float64  `json:"conversion_from_previous"`
	MedianSecondsFromPrevious *float64 `json:"median_seconds_from_previous"`
}

type funnelBreakdown struct {
	Value string             `json:"value"`
	Steps []funnelStepResult `json:"steps"`
}

type funnelResponse struct {
	Steps      []funnelStepResult `json:"steps"`
	Breakdowns *[]funnelBreakdown `json:"breakdowns"`
}

// funnelChainFold replays windowFunnel's default mode over a person's sorted
// (ms, step) pairs to recover the timestamps of the chain that reached each
// level: slot k holds the step times of the latest chain at level k. A step
// k > 1 extends slot k-1 when it falls within the window of that chain's
// first step; step 1 always starts a new chain; the fold stops once the last
// step is reached, as windowFunnel does. Counts come from windowFunnel itself.
func funnelChainFold(steps int) string {
	n := strconv.Itoa(steps)
	return `arrayFold((acc, e) -> if(length(acc[` + n + `]) > 0, acc,
		if(e.2 = 1, arrayMap((slot, i) -> if(i = 1, [e.1], slot), acc, arrayEnumerate(acc)),
		if(length(acc[e.2 - 1]) > 0 AND e.1 <= acc[e.2 - 1][1] + {window_ms:UInt64},
			arrayMap((slot, i) -> if(i = e.2, arrayPushBack(acc[e.2 - 1], e.1), slot), acc, arrayEnumerate(acc)),
			acc))),
		step_events, arrayResize([emptyArrayUInt64()], ` + n + `))`
}

// buildFunnelSQL returns one row per breakdown value (or one row without a
// breakdown) with counts[k] = persons reaching step k+1 and medians[k] = the
// median seconds from step k to step k+1 (NULL for the first step).
func buildFunnelSQL(projectID string, q funnelQuery, withBreakdown bool) (string, map[string]string) {
	p := newSQLParams(projectID)
	window := q.WindowSeconds * 1000
	p.named("window_ms", "UInt64", strconv.FormatInt(window, 10))
	entryEnd := p.bind("DateTime64(3, 'UTC')", chTime(q.rng.end))

	var eventMatch []string
	var extra []sourceColumn
	var conditions, stepFlags []string
	for i, step := range q.Steps {
		k := strconv.Itoa(i + 1)
		condition := step.ref.sql(p)
		eventMatch = append(eventMatch, condition)
		if len(step.Filters) > 0 {
			condition += " AND " + p.filtersSQL(step.Filters)
		}
		if i == 0 {
			// Persons enter the funnel only within the date range.
			condition += " AND timestamp < " + entryEnd
		}
		extra = append(extra, sourceColumn{"c" + k, "toUInt8(" + condition + ")"})
		conditions = append(conditions, "c"+k+" = 1")
		stepFlags = append(stepFlags, "if(c"+k+" = 1, "+k+", 0)")
	}
	if withBreakdown {
		extra = append(extra, sourceColumn{"bd_raw", p.valueExpr(q.Breakdown.Kind, q.Breakdown.Key)})
	}
	where := []string{"(" + strings.Join(eventMatch, " OR ") + ")", p.filtersSQL(q.Filters)}
	source := p.resolvedEvents(q.rng.from, q.rng.end.Add(time.Duration(window)*time.Millisecond), where, extra)

	columns := []string{"pid", "toUInt64(toUnixTimestamp64Milli(ts)) AS ms"}
	for i := range q.Steps {
		columns = append(columns, "c"+strconv.Itoa(i+1))
	}
	// A person's breakdown value is the one on their first entry into the funnel.
	bdFirst := "'' AS bd_first"
	if withBreakdown {
		columns = append(columns, "bd_raw")
		bdFirst = "argMinIf(bd_raw, ms, c1 = 1) AS bd_first"
	}
	persons := `SELECT pid, ` + bdFirst + `,
		windowFunnel({window_ms:UInt64})(ms, ` + strings.Join(conditions, ", ") + `) AS level,
		arraySort(arrayFlatten(groupArray(arrayMap(s -> (ms, s), arrayFilter(s -> s > 0, [` + strings.Join(stepFlags, ", ") + `]))))) AS step_events
	FROM (SELECT ` + strings.Join(columns, ", ") + ` FROM (` + source + `))
	GROUP BY pid
	HAVING level > 0`

	bd := "bd_first"
	if withBreakdown {
		bd = "if(bd_first IN (SELECT bd_first FROM (" + persons + ") GROUP BY bd_first ORDER BY count() DESC, bd_first ASC LIMIT " +
			strconv.Itoa(maxBreakdownValues) + "), bd_first, '" + otherBreakdownValue + "')"
	}
	counts := make([]string, len(q.Steps))
	medians := make([]string, len(q.Steps))
	medians[0] = "NULL"
	for i := range q.Steps {
		k := strconv.Itoa(i + 1)
		counts[i] = "countIf(level >= " + k + ")"
		if i > 0 {
			medians[i] = "if(countIf(level >= " + k + ") = 0, NULL, quantileExactInclusiveIf(0.5)(toFloat64(chain[" + k +
				"] - chain[" + strconv.Itoa(i) + "]) / 1000, level >= " + k + "))"
		}
	}
	sql := `SELECT bd, [` + strings.Join(counts, ", ") + `] AS counts,
	[` + strings.Join(medians, ", ") + `] AS medians
FROM (SELECT ` + bd + ` AS bd, level, ` + funnelChainFold(len(q.Steps)) + `[level] AS chain
	FROM (` + persons + `))
GROUP BY bd
ORDER BY counts[1] DESC, bd ASC
FORMAT JSONEachRow`
	return sql, p.values
}

type funnelRow struct {
	BD      string     `json:"bd"`
	Counts  []uint64   `json:"counts"`
	Medians []*float64 `json:"medians"`
}

func (s clickHouseAnalytics) Funnel(ctx context.Context, projectID string, q funnelQuery) (funnelResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	overall, err := s.funnelRows(ctx, projectID, q, false)
	if err != nil {
		return funnelResponse{}, err
	}
	response := funnelResponse{Steps: funnelSteps(q.Steps, funnelRow{})}
	if len(overall) > 0 {
		response.Steps = funnelSteps(q.Steps, overall[0])
	}
	if q.Breakdown == nil {
		return response, nil
	}
	rows, err := s.funnelRows(ctx, projectID, q, true)
	if err != nil {
		return funnelResponse{}, err
	}
	breakdowns := make([]funnelBreakdown, 0, len(rows))
	for _, row := range rows {
		value := row.BD
		if value == "" {
			value = noneBreakdownValue
		}
		breakdowns = append(breakdowns, funnelBreakdown{Value: value, Steps: funnelSteps(q.Steps, row)})
	}
	response.Breakdowns = &breakdowns
	return response, nil
}

func (s clickHouseAnalytics) funnelRows(ctx context.Context, projectID string, q funnelQuery, withBreakdown bool) ([]funnelRow, error) {
	sql, params := buildFunnelSQL(projectID, q, withBreakdown)
	var rows []funnelRow
	err := s.read(ctx, sql, params, maxBreakdownValues+1, func(raw json.RawMessage) error {
		var row funnelRow
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode funnel row: %w", err)
		}
		if len(row.Counts) != len(q.Steps) || len(row.Medians) != len(q.Steps) {
			return fmt.Errorf("funnel row has %d counts for %d steps", len(row.Counts), len(q.Steps))
		}
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query funnel: %w", err)
	}
	return rows, nil
}

// funnelSteps derives conversion rates (0..1) from per-step person counts.
func funnelSteps(steps []funnelStep, row funnelRow) []funnelStepResult {
	results := make([]funnelStepResult, len(steps))
	for i, step := range steps {
		var count uint64
		var median *float64
		if i < len(row.Counts) {
			count, median = row.Counts[i], row.Medians[i]
		}
		result := funnelStepResult{Event: step.ref.name(), DefinedEventID: step.ref.definedEventID(), Count: count,
			MedianSecondsFromPrevious: median}
		if i == 0 {
			result.ConversionFromFirst = ratio(count, count)
			result.ConversionFromPrevious = result.ConversionFromFirst
		} else {
			result.ConversionFromFirst = ratio(count, results[0].Count)
			result.ConversionFromPrevious = ratio(count, results[i-1].Count)
		}
		results[i] = result
	}
	return results
}

func ratio(part, whole uint64) float64 {
	if whole == 0 {
		return 0
	}
	return float64(part) / float64(whole)
}
