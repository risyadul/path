package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	previewSampleLimit = 20
	// Picker statistics evaluate this many rules per ClickHouse query.
	definedStatsBatch = 50
)

type previewDay struct {
	Date  string `json:"date"`
	Count uint64 `json:"count"`
}

type previewSample struct {
	EventID     string  `json:"event_id"`
	Event       string  `json:"event"`
	Type        string  `json:"type"`
	Timestamp   string  `json:"timestamp"`
	ScreenName  string  `json:"screen_name"`
	Selector    string  `json:"selector"`
	PathID      *string `json:"path_id"`
	TargetText  *string `json:"target_text"`
	TargetClass string  `json:"target_class"`
	TargetResID *string `json:"target_res_id"`
}

type definedPreview struct {
	Total   uint64          `json:"total"`
	Days    []previewDay    `json:"days"`
	Samples []previewSample `json:"samples"`
}

// buildPreviewSQL counts distinct matching events per UTC day of rng and
// lists the newest matches. Retried copies share an event_id, so counting
// distinct IDs and LIMIT 1 BY event_id deduplicate without FINAL.
func buildPreviewSQL(projectID string, rule definedRule, rng dateRange) (days, samples string, params map[string]string) {
	p := newSQLParams(projectID)
	where := `WHERE project_id = {project_id:UUID}
	AND timestamp >= ` + p.named("from", "DateTime64(3, 'UTC')", chTime(rng.from)) + `
	AND timestamp < ` + p.named("to", "DateTime64(3, 'UTC')", chTime(rng.end)) + `
	AND ` + rule.sql(p)
	days = `SELECT toString(toDate(timestamp)) AS day, uniqExact(event_id) AS matches
FROM path.events
` + where + `
GROUP BY day
ORDER BY day ASC
FORMAT JSONEachRow`
	samples = `SELECT event_id, event, type, toUnixTimestamp64Milli(timestamp) AS timestamp_ms, screen_name,
	element_selector, element_path_id, element_target_text, element_target_class, element_target_res_id
FROM path.events
` + where + `
ORDER BY timestamp DESC, event_id ASC
LIMIT 1 BY event_id
LIMIT ` + strconv.Itoa(previewSampleLimit) + `
FORMAT JSONEachRow`
	return days, samples, p.values
}

func (s clickHouseAnalytics) PreviewDefinedEvent(ctx context.Context, projectID string, rule definedRule, rng dateRange) (definedPreview, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	daysSQL, samplesSQL, params := buildPreviewSQL(projectID, rule, rng)
	counts := map[string]uint64{}
	err := s.read(ctx, daysSQL, params, previewDays+1, func(raw json.RawMessage) error {
		var row struct {
			Day     string `json:"day"`
			Matches uint64 `json:"matches"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode preview day: %w", err)
		}
		counts[row.Day] = row.Matches
		return nil
	})
	if err != nil {
		return definedPreview{}, fmt.Errorf("query preview counts: %w", err)
	}
	preview := definedPreview{Days: []previewDay{}, Samples: []previewSample{}}
	for t := rng.from; t.Before(rng.end); t = t.AddDate(0, 0, 1) {
		day := t.Format(time.DateOnly)
		preview.Days = append(preview.Days, previewDay{Date: day, Count: counts[day]})
		preview.Total += counts[day]
	}
	err = s.read(ctx, samplesSQL, params, previewSampleLimit, func(raw json.RawMessage) error {
		var row struct {
			EventID     string  `json:"event_id"`
			Event       string  `json:"event"`
			Type        string  `json:"type"`
			TimestampMS int64   `json:"timestamp_ms"`
			ScreenName  string  `json:"screen_name"`
			Selector    string  `json:"element_selector"`
			PathID      *string `json:"element_path_id"`
			TargetText  *string `json:"element_target_text"`
			TargetClass string  `json:"element_target_class"`
			TargetResID *string `json:"element_target_res_id"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode preview sample: %w", err)
		}
		preview.Samples = append(preview.Samples, previewSample{EventID: row.EventID, Event: row.Event, Type: row.Type,
			Timestamp: formatMillis(row.TimestampMS), ScreenName: row.ScreenName, Selector: row.Selector, PathID: row.PathID,
			TargetText: row.TargetText, TargetClass: row.TargetClass, TargetResID: row.TargetResID})
		return nil
	})
	if err != nil {
		return definedPreview{}, fmt.Errorf("query preview samples: %w", err)
	}
	return preview, nil
}

// buildDefinedStatsSQL returns, for each rule in order, the distinct matching
// events of the last 30 days and the newest match in the last 90 days (0
// when none), like the raw event-names picker.
func buildDefinedStatsSQL(projectID string, events []definedEvent) (string, map[string]string) {
	p := newSQLParams(projectID)
	counts := make([]string, len(events))
	last := make([]string, len(events))
	for i, d := range events {
		condition := d.rule.sql(p)
		counts[i] = "uniqIf(event_id, timestamp >= now64(3) - INTERVAL 30 DAY AND " + condition + ")"
		last[i] = "toUnixTimestamp64Milli(maxIf(timestamp, " + condition + "))"
	}
	sql := `SELECT [` + strings.Join(counts, ", ") + `] AS counts,
	[` + strings.Join(last, ", ") + `] AS last_seen_ms
FROM path.events
WHERE project_id = {project_id:UUID}
  AND timestamp >= now64(3) - INTERVAL 90 DAY
FORMAT JSONEachRow`
	return sql, p.values
}

func (s clickHouseAnalytics) DefinedEventStats(ctx context.Context, projectID string, events []definedEvent) ([]eventName, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	names := make([]eventName, 0, len(events))
	for start := 0; start < len(events); start += definedStatsBatch {
		batch := events[start:min(start+definedStatsBatch, len(events))]
		sql, params := buildDefinedStatsSQL(projectID, batch)
		var row struct {
			Counts   []uint64 `json:"counts"`
			LastSeen []int64  `json:"last_seen_ms"`
		}
		err := s.read(ctx, sql, params, 1, func(raw json.RawMessage) error {
			return json.Unmarshal(raw, &row)
		})
		if err != nil {
			return nil, fmt.Errorf("query defined event stats: %w", err)
		}
		for i, d := range batch {
			entry := definedEventName(d)
			if i < len(row.Counts) {
				entry.Count30d = row.Counts[i]
			}
			if i < len(row.LastSeen) && row.LastSeen[i] > 0 {
				seen := formatMillis(row.LastSeen[i])
				entry.LastSeen = &seen
			}
			names = append(names, entry)
		}
	}
	return names, nil
}

func definedEventName(d definedEvent) eventName {
	id := d.ID
	return eventName{Event: d.Name, Type: eventNameKindDefined, Kind: eventNameKindDefined, DefinedEventID: &id}
}
