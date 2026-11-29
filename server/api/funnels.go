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
	// Value is null for persons without the key and for the bucket of values
	// outside the top ten (IsOther).
	Value   *string            `json:"value"`
	IsOther bool               `json:"is_other,omitempty"`
	Steps   []funnelStepResult `json:"steps"`
}

type funnelResponse struct {
	Steps      []funnelStepResult `json:"steps"`
	Breakdowns *[]funnelBreakdown `json:"breakdowns"`
}

// funnelChainFold walks a person's matching events in time order and returns
// slot k = the step times of the latest chain that reached level k (empty if
// none did). rows hold (ms, lowest matching step, matching steps in
// descending order). An event that matches several steps updates the slots
// from the highest step down, so it extends existing chains before it can
// start a new one and never fills two steps of the same chain: [A, A, B]
// needs two A events. Step 1 always starts a new chain; a later step extends
// the chain one level below when it falls within the window of that chain's
// first step. The walk stops once the last step is reached.
func funnelChainFold(steps int) string {
	n := strconv.Itoa(steps)
	return `arrayFold((acc, r) -> if(notEmpty(acc[` + n + `]), acc,
		arrayFold((a, s) -> if(s = 1, arrayMap((slot, i) -> if(i = 1, [r.1], slot), a, arrayEnumerate(a)),
			if(notEmpty(a[s - 1]) AND r.1 <= a[s - 1][1] + {window_ms:UInt64},
				arrayMap((slot, i) -> if(i = s, arrayPushBack(a[s - 1], r.1), slot), a, arrayEnumerate(a)),
				a)),
			r.3, acc)),
		rows, arrayResize([emptyArrayUInt64()], ` + n + `))`
}

// buildFunnelSQL returns one row per breakdown key (or one row without a
// breakdown) with counts[k] = persons reaching step k+1 and medians[k] = the
// median seconds from step k to step k+1 (NULL for the first step).
func buildFunnelSQL(projectID string, q funnelQuery, withBreakdown bool) (string, map[string]string) {
	p := newSQLParams(projectID)
	window := q.WindowSeconds * 1000
	p.named("window_ms", "UInt64", strconv.FormatInt(window, 10))
	entryEnd := p.bind("DateTime64(3, 'UTC')", chTime(q.rng.end))

	var eventMatch []string
	var extra []sourceColumn
	stepFlags := make([]string, len(q.Steps))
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
		// Highest step first, as funnelChainFold expects.
		stepFlags[len(q.Steps)-1-i] = "if(c" + k + " = 1, " + k + ", 0)"
	}
	if withBreakdown {
		extra = append(extra, p.breakdownColumns(q.Breakdown)...)
	}
	where := []string{"(" + strings.Join(eventMatch, " OR ") + ")", p.filtersSQL(q.Filters)}
	source := p.resolvedEvents(q.rng.from, q.rng.end.Add(time.Duration(window)*time.Millisecond), where, extra)

	columns := []string{"pid", "toUInt64(toUnixTimestamp64Milli(ts)) AS ms", "c1",
		"arrayFilter(s -> s > 0, [" + strings.Join(stepFlags, ", ") + "]) AS step_list"}
	// A person's breakdown key is the one on their first entry into the funnel.
	bdFirst := "(toUInt8(0), '') AS bd_first"
	if withBreakdown {
		columns = append(columns, "bd_set", "bd_val")
		bdFirst = "argMinIf((bd_set, bd_val), ms, c1 = 1) AS bd_first"
	}
	persons := `SELECT pid, ` + bdFirst + `,
		arraySort(groupArrayIf((ms, arrayMin(step_list), step_list), notEmpty(step_list))) AS rows
	FROM (SELECT ` + strings.Join(columns, ", ") + ` FROM (` + source + `))
	GROUP BY pid
	HAVING max(c1) = 1`

	key := "toUInt8(0) AS k_other, toUInt8(0) AS k_set, '' AS k_val"
	if withBreakdown {
		key = "toUInt8(bd_first NOT IN (SELECT bd_first FROM (" + persons + ") GROUP BY bd_first ORDER BY count() DESC, bd_first.1 DESC, bd_first.2 ASC LIMIT " +
			strconv.Itoa(maxBreakdownValues) + ")) AS k_other, if(k_other = 1, 0, bd_first.1) AS k_set, if(k_other = 1, '', bd_first.2) AS k_val"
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
	sql := `SELECT k_set, k_val, k_other, [` + strings.Join(counts, ", ") + `] AS counts,
	[` + strings.Join(medians, ", ") + `] AS medians
FROM (SELECT ` + key + `, level, chains[level] AS chain
	FROM (SELECT bd_first, chains, arrayCount(c -> notEmpty(c), chains) AS level
		FROM (SELECT bd_first, ` + funnelChainFold(len(q.Steps)) + ` AS chains
			FROM (` + persons + `))))
GROUP BY k_set, k_val, k_other
ORDER BY k_other ASC, counts[1] DESC, k_set DESC, k_val ASC
FORMAT JSONEachRow`
	return sql, p.values
}

type funnelRow struct {
	breakdownKey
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
		b := funnelBreakdown{IsOther: row.Other == 1, Steps: funnelSteps(q.Steps, row)}
		if row.Other == 0 && row.Set == 1 {
			value := row.Val
			b.Value = &value
		}
		breakdowns = append(breakdowns, b)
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
