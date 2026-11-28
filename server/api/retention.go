package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

type retentionCohort struct {
	Start  string   `json:"start"`
	Size   uint64   `json:"size"`
	Values []uint64 `json:"values"`
}

type retentionResponse struct {
	Cohorts []retentionCohort `json:"cohorts"`
}

type retentionPeriod struct {
	start string // period start of ts, as a Date
	add   string // adds k periods to a Date
	first func(time.Time) time.Time
	next  func(time.Time) time.Time
}

var retentionPeriods = map[string]retentionPeriod{
	periodDay: {"toDate(%s)", "addDays", func(t time.Time) time.Time { return t },
		func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }},
	periodWeek: {"toMonday(%s)", "addWeeks", mondayOf,
		func(t time.Time) time.Time { return t.AddDate(0, 0, 7) }},
}

// cohortStarts lists every period start that holds a day of rng.
func (p retentionPeriod) cohortStarts(rng dateRange) []time.Time {
	var starts []time.Time
	for t := p.first(rng.from); t.Before(rng.end); t = p.next(t) {
		starts = append(starts, t)
	}
	return starts
}

// buildRetentionSQL puts each resolved person in the period of their first
// start_event within the range, then marks the periods k = 0..periods-1 after
// it in which they did return_event.
func buildRetentionSQL(projectID string, q retentionQuery) (string, map[string]string) {
	p := newSQLParams(projectID)
	period := retentionPeriods[q.Period]
	filters := p.filtersSQL(q.Filters)
	starts := period.cohortStarts(q.rng)
	returnEnd := starts[len(starts)-1]
	for range q.Periods {
		returnEnd = period.next(returnEnd)
	}
	startSource := p.resolvedEvents(q.rng.from, q.rng.end, []string{"event = " + p.bind("String", q.StartEvent), filters}, nil)
	returnSource := p.resolvedEvents(starts[0], returnEnd, []string{"event = " + p.bind("String", q.ReturnEvent), filters}, nil)
	periods := p.named("periods", "UInt8", strconv.Itoa(q.Periods))

	sql := `SELECT toString(s.cohort) AS cohort_start, count() AS size,
	sumForEach(arrayMap(k -> toUInt64(has(r.buckets, ` + period.add + `(s.cohort, k))), range(` + periods + `))) AS vals
FROM (SELECT pid, ` + fmt.Sprintf(period.start, "min(ts)") + ` AS cohort
	FROM (` + startSource + `)
	GROUP BY pid) AS s
LEFT JOIN (SELECT pid, groupUniqArray(` + fmt.Sprintf(period.start, "ts") + `) AS buckets
	FROM (` + returnSource + `)
	GROUP BY pid) AS r ON s.pid = r.pid
GROUP BY s.cohort
ORDER BY s.cohort ASC
FORMAT JSONEachRow`
	return sql, p.values
}

func (s clickHouseAnalytics) Retention(ctx context.Context, projectID string, q retentionQuery) (retentionResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	sql, params := buildRetentionSQL(projectID, q)
	found := map[string]retentionCohort{}
	err := s.read(ctx, sql, params, maxRangeDays+1, func(raw json.RawMessage) error {
		var row struct {
			Start  string   `json:"cohort_start"`
			Size   uint64   `json:"size"`
			Values []uint64 `json:"vals"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode retention row: %w", err)
		}
		if len(row.Values) != q.Periods {
			return fmt.Errorf("retention row has %d values for %d periods", len(row.Values), q.Periods)
		}
		found[row.Start] = retentionCohort{Start: row.Start, Size: row.Size, Values: row.Values}
		return nil
	})
	if err != nil {
		return retentionResponse{}, fmt.Errorf("query retention: %w", err)
	}
	// Every period in the range is listed, empty cohorts included.
	starts := retentionPeriods[q.Period].cohortStarts(q.rng)
	cohorts := make([]retentionCohort, len(starts))
	for i, start := range starts {
		key := start.Format(time.DateOnly)
		cohort, ok := found[key]
		if !ok {
			cohort = retentionCohort{Start: key, Values: make([]uint64, q.Periods)}
		}
		cohorts[i] = cohort
	}
	return retentionResponse{Cohorts: cohorts}, nil
}
