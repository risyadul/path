// Package parity compares daily event counts from a source tool (Mixpanel)
// with Path's own counts and evaluates the M5 cutover gate.
package parity

import (
	"cmp"
	"math"
	"slices"
	"time"
)

const (
	// Tolerance is the largest allowed |path − source| / source on a day.
	Tolerance = 0.02
	// TopN is how many events, by source volume, the gate evaluates.
	TopN = 50
	// MaxNames caps the path-only and source-only lists.
	MaxNames = 200
	// StaleAfter marks a report stale when its newest row is older than this.
	StaleAfter = 36 * time.Hour
	// MinGateDays is the shortest gate: a passing streak of at least this
	// many computed days.
	MinGateDays = 14

	// SourceMixpanel is the only source today.
	SourceMixpanel = "mixpanel"

	dayLayout = "2006-01-02"
)

// Status of the cutover gate.
type Status string

const (
	StatusPass             Status = "pass"
	StatusFail             Status = "fail"
	StatusInsufficientData Status = "insufficient_data"
	// StatusStale replaces pass and insufficient_data when the newest
	// computation is older than StaleAfter: the job is not running, so the
	// gate cannot be called met.
	StatusStale Status = "stale"
)

// GateDays is the gate length for a requested window of days.
func GateDays(days int) int {
	return max(MinGateDays, days)
}

// DiffRatio returns (path − source) / source, and false when source is zero.
func DiffRatio(source, path uint64) (float64, bool) {
	if source == 0 {
		return 0, false
	}
	return (float64(path) - float64(source)) / float64(source), true
}

// Within reports whether one day's counts are within Tolerance. Both zero is
// within; a zero source with Path events is not.
func Within(source, path uint64) bool {
	ratio, ok := DiffRatio(source, path)
	if !ok {
		return path == 0
	}
	// Round to 12 decimals so 2% computed in floating point (e.g. 102/100)
	// is not rejected by representation error.
	return math.Round(math.Abs(ratio)*1e12) <= Tolerance*1e12
}

// Row is one stored parity_daily row.
type Row struct {
	Day         string // YYYY-MM-DD in the source project's timezone
	Event       string
	SourceCount uint64
	PathCount   uint64
	ComputedAt  time.Time
}

// Day is one evaluated day of an event.
type Day struct {
	Day         string   `json:"day"`
	SourceCount uint64   `json:"source_count"`
	PathCount   uint64   `json:"path_count"`
	DiffRatio   *float64 `json:"diff_ratio"`
	Within      bool     `json:"within"`
}

// Event is one top event over the window.
type Event struct {
	Event           string   `json:"event"`
	Rank            int      `json:"rank"`
	SourceTotal     uint64   `json:"source_total"`
	PathTotal       uint64   `json:"path_total"`
	MaxAbsDiffRatio *float64 `json:"max_abs_diff_ratio"`
	DaysWithin      int      `json:"days_within"`
	DaysEvaluated   int      `json:"days_evaluated"`
	WithinTolerance bool     `json:"within_tolerance"`
	Daily           []Day    `json:"daily"`
}

// Name is an event seen on only one side.
type Name struct {
	Event string `json:"event"`
	Count uint64 `json:"count"`
}

// Window is an inclusive day range.
type Window struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Report is the API view of the gate.
type Report struct {
	Source            string     `json:"source"`
	Status            Status     `json:"status"`
	RequiredDays      int        `json:"required_days"`
	DaysCollected     int        `json:"days_collected"`
	PassingStreakDays int        `json:"passing_streak_days"`
	Tolerance         float64    `json:"tolerance"`
	TopN              int        `json:"top_n"`
	Window            *Window    `json:"window"`
	LastComputedAt    *time.Time `json:"last_computed_at"`
	Stale             bool       `json:"stale"`
	Events            []Event    `json:"events"`
	PathOnly          []Name     `json:"path_only"`
	SourceOnly        []Name     `json:"source_only"`
}

type totals struct {
	source, path uint64
	days         map[string]Row
}

// Evaluate builds the report for GateDays(windowDays) from rows. The window ends
// at the latest day present in rows; rows outside it are ignored. Rows must
// hold at most one entry per (day, event).
func Evaluate(rows []Row, windowDays int, now time.Time) Report {
	requiredDays := GateDays(windowDays)
	report := Report{
		Source:       SourceMixpanel,
		Status:       StatusInsufficientData,
		RequiredDays: requiredDays,
		Tolerance:    Tolerance,
		TopN:         TopN,
		Events:       []Event{},
		PathOnly:     []Name{},
		SourceOnly:   []Name{},
	}
	if len(rows) == 0 {
		return report
	}

	latest := slices.MaxFunc(rows, func(a, b Row) int { return cmp.Compare(a.Day, b.Day) }).Day
	to, err := time.Parse(dayLayout, latest)
	if err != nil {
		return report
	}
	days := make([]string, requiredDays)
	for i := range days {
		days[i] = to.AddDate(0, 0, i-requiredDays+1).Format(dayLayout)
	}
	report.Window = &Window{From: days[0], To: days[len(days)-1]}

	computedDays := map[string]bool{}
	byEvent := map[string]*totals{}
	var lastComputed time.Time
	for _, row := range rows {
		if row.Day < days[0] || row.Day > latest {
			continue
		}
		computedDays[row.Day] = true
		if row.ComputedAt.After(lastComputed) {
			lastComputed = row.ComputedAt
		}
		t := byEvent[row.Event]
		if t == nil {
			t = &totals{days: map[string]Row{}}
			byEvent[row.Event] = t
		}
		t.source += row.SourceCount
		t.path += row.PathCount
		t.days[row.Day] = row
	}
	if !lastComputed.IsZero() {
		computed := lastComputed.UTC()
		report.LastComputedAt = &computed
		report.Stale = now.Sub(lastComputed) > StaleAfter
	}
	for i := len(days) - 1; i >= 0 && computedDays[days[i]]; i-- {
		report.DaysCollected++
	}

	report.Events = topEvents(byEvent, days)
	report.PathOnly, report.SourceOnly = oneSided(byEvent)

	// A day passes when every top event has a row that is within tolerance.
	dayPasses := func(day string) bool {
		for _, e := range report.Events {
			row, ok := byEvent[e.Event].days[day]
			if !ok || !Within(row.SourceCount, row.PathCount) {
				return false
			}
		}
		return true
	}
	failed := false
	for _, day := range days {
		if computedDays[day] && len(report.Events) > 0 && !dayPasses(day) {
			failed = true
		}
	}
	if len(report.Events) > 0 {
		for i := len(days) - 1; i >= 0 && computedDays[days[i]] && dayPasses(days[i]); i-- {
			report.PassingStreakDays++
		}
	}
	switch {
	case len(report.Events) > 0 && report.PassingStreakDays >= requiredDays:
		report.Status = StatusPass
	case failed:
		report.Status = StatusFail
	}
	if report.Stale && report.Status != StatusFail {
		report.Status = StatusStale
	}
	return report
}

func topEvents(byEvent map[string]*totals, days []string) []Event {
	var names []string
	for name, t := range byEvent {
		if t.source > 0 {
			names = append(names, name)
		}
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(byEvent[b].source, byEvent[a].source), cmp.Compare(a, b))
	})
	names = names[:min(len(names), TopN)]

	events := make([]Event, 0, len(names))
	for i, name := range names {
		t := byEvent[name]
		e := Event{Event: name, Rank: i + 1, SourceTotal: t.source, PathTotal: t.path, Daily: []Day{}}
		var maxDiff float64
		hasRatio := false
		for _, day := range days {
			row, ok := t.days[day]
			if !ok {
				continue
			}
			d := Day{Day: day, SourceCount: row.SourceCount, PathCount: row.PathCount, Within: Within(row.SourceCount, row.PathCount)}
			if ratio, ok := DiffRatio(row.SourceCount, row.PathCount); ok {
				d.DiffRatio = &ratio
				maxDiff = max(maxDiff, math.Abs(ratio))
				hasRatio = true
			}
			e.DaysEvaluated++
			if d.Within {
				e.DaysWithin++
			}
			e.Daily = append(e.Daily, d)
		}
		if hasRatio {
			e.MaxAbsDiffRatio = &maxDiff
		}
		e.WithinTolerance = e.DaysEvaluated == len(days) && e.DaysWithin == len(days)
		events = append(events, e)
	}
	return events
}

func oneSided(byEvent map[string]*totals) (pathOnly, sourceOnly []Name) {
	pathOnly, sourceOnly = []Name{}, []Name{}
	for name, t := range byEvent {
		switch {
		case t.source == 0 && t.path > 0:
			pathOnly = append(pathOnly, Name{Event: name, Count: t.path})
		case t.path == 0 && t.source > 0:
			sourceOnly = append(sourceOnly, Name{Event: name, Count: t.source})
		}
	}
	byCount := func(a, b Name) int { return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Event, b.Event)) }
	slices.SortFunc(pathOnly, byCount)
	slices.SortFunc(sourceOnly, byCount)
	return pathOnly[:min(len(pathOnly), MaxNames)], sourceOnly[:min(len(sourceOnly), MaxNames)]
}
