package main

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/risyadul/path/server/internal/parity"
)

// maxPathEvents caps the Path-side names added to the comparison, so a
// project with many custom names cannot exhaust the Mixpanel query budget.
const maxPathEvents = 500

type sourceCounter interface {
	EventNames(ctx context.Context, limit int) ([]string, error)
	Counts(ctx context.Context, events, days []string) (map[string]map[string]uint64, error)
}

type pathStore interface {
	PathCounts(ctx context.Context, projectID string, from, to time.Time, timezone string, f filter) (map[string]map[string]uint64, error)
	WriteRows(ctx context.Context, rows []storedRow) error
}

type job struct {
	cfg    config
	source sourceCounter
	store  pathStore
	logger *slog.Logger
}

// window is the run's complete days in the Mixpanel project's timezone and
// the matching UTC instants [from, to).
type window struct {
	days     []string
	from, to time.Time
}

// completeDays returns the lookback days ending at the latest day that ended
// at least settle ago in loc. Day boundaries come from time.Date in loc, so
// DST days are 23 or 25 hours long, as in Mixpanel.
func completeDays(now time.Time, loc *time.Location, lookback int, settle time.Duration) window {
	local := now.In(loc)
	last := time.Date(local.Year(), local.Month(), local.Day()-1, 0, 0, 0, 0, loc)
	// Step back while the candidate day ended less than settle ago.
	for time.Date(last.Year(), last.Month(), last.Day()+1, 0, 0, 0, 0, loc).Add(settle).After(now) {
		last = time.Date(last.Year(), last.Month(), last.Day()-1, 0, 0, 0, 0, loc)
	}
	w := window{
		from: time.Date(last.Year(), last.Month(), last.Day()-lookback+1, 0, 0, 0, 0, loc),
		to:   time.Date(last.Year(), last.Month(), last.Day()+1, 0, 0, 0, 0, loc),
	}
	for d := range lookback {
		w.days = append(w.days, time.Date(w.from.Year(), w.from.Month(), w.from.Day()+d, 0, 0, 0, 0, loc).Format(mixpanelDateLayout))
	}
	return w
}

type runResult struct {
	days, events, rows int
}

// run compares the complete days of the lookback window and writes one row
// per (day, event), zeros included, so a missing row always means "not
// computed" rather than "no events".
func (j *job) run(ctx context.Context, now time.Time) (runResult, error) {
	w := completeDays(now, j.cfg.location, j.cfg.lookbackDays, j.cfg.settle)
	pathCounts, err := j.store.PathCounts(ctx, j.cfg.projectID, w.from, w.to, j.cfg.location.String(), j.cfg.filter)
	if err != nil {
		return runResult{}, err
	}
	mixpanelNames, err := j.source.EventNames(ctx, j.cfg.maxEvents)
	if err != nil {
		return runResult{}, err
	}
	events := j.eventSet(mixpanelNames, pathCounts)
	sourceCounts, err := j.source.Counts(ctx, events, w.days)
	if err != nil {
		return runResult{}, err
	}
	computedAt := now.UTC().Format("2006-01-02 15:04:05.000")
	rows := make([]storedRow, 0, len(events)*len(w.days))
	for _, event := range events {
		for _, day := range w.days {
			row := storedRow{
				ProjectID:   j.cfg.projectID,
				Day:         day,
				Source:      parity.SourceMixpanel,
				Event:       event,
				SourceCount: sourceCounts[event][day],
				PathCount:   pathCounts[event][day],
				ComputedAt:  computedAt,
			}
			if ratio, ok := parity.DiffRatio(row.SourceCount, row.PathCount); ok {
				row.DiffRatio = &ratio
			}
			rows = append(rows, row)
		}
	}
	if err := j.store.WriteRows(ctx, rows); err != nil {
		return runResult{}, err
	}
	return runResult{days: len(w.days), events: len(events), rows: len(rows)}, nil
}

// eventSet is the Mixpanel names (in Mixpanel's order, capped at maxEvents)
// plus the most frequent Path names, without excluded or reserved names.
// Asking Mixpanel for Path-only names finds names Mixpanel has but did not
// list among its top names.
func (j *job) eventSet(mixpanelNames []string, pathCounts map[string]map[string]uint64) []string {
	seen := map[string]bool{}
	var events []string
	add := func(name string) {
		if j.cfg.filter.compared(name) && !seen[name] {
			seen[name] = true
			events = append(events, name)
		}
	}
	for _, name := range mixpanelNames[:min(len(mixpanelNames), j.cfg.maxEvents)] {
		add(name)
	}
	total := func(name string) (sum uint64) {
		for _, count := range pathCounts[name] {
			sum += count
		}
		return sum
	}
	pathNames := slices.SortedFunc(maps.Keys(pathCounts), func(a, b string) int {
		return cmp.Or(cmp.Compare(total(b), total(a)), cmp.Compare(a, b))
	})
	limit := maxPathEvents
	if j.cfg.mixpanelWhere != "" {
		// Segmentation costs a query per event.
		limit = j.cfg.maxEvents
	}
	added := 0
	for _, name := range pathNames {
		if added == limit {
			break
		}
		if !seen[name] && j.cfg.filter.compared(name) {
			add(name)
			added++
		}
	}
	slices.Sort(events)
	return events
}

func (r runResult) String() string {
	return fmt.Sprintf("%d days × %d events = %d rows", r.days, r.events, r.rows)
}
