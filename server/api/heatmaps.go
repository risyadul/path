package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"
)

const (
	maxHeatmapRangeDays = 92
	maxHeatmapScreens   = 200
	maxHeatmapElements  = 50
	maxHeatmapPoints    = 5000
	// Tap positions are binned to this many dp so dense screens stay small.
	heatmapBinDp = 4
	// tapEvent is the Android and iOS autocapture tap (docs: M3 autocapture).
	tapEvent = "$tap"
)

// heatmapKind selects which taps the density points count.
type heatmapKind string

const (
	heatmapAll  heatmapKind = "all"
	heatmapRage heatmapKind = "rage"
	heatmapDead heatmapKind = "dead"
)

type heatmapScreen struct {
	ScreenName string `json:"screen_name"`
	Taps       uint64 `json:"taps"`
	RageTaps   uint64 `json:"rage_taps"`
	DeadTaps   uint64 `json:"dead_taps"`
}

type heatmapBounds struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	W float64 `json:"w"`
	H float64 `json:"h"`
}

// heatmapElement is one tapped element, ranked by taps.
type heatmapElement struct {
	Selector    string         `json:"selector"`
	PathID      *string        `json:"path_id"`
	TargetClass string         `json:"target_class"`
	TargetText  *string        `json:"target_text"`
	Taps        uint64         `json:"taps"`
	RageTaps    uint64         `json:"rage_taps"`
	DeadTaps    uint64         `json:"dead_taps"`
	Persons     uint64         `json:"persons"`
	Bounds      *heatmapBounds `json:"bounds"`
}

// heatmapPoint counts taps in one heatmapBinDp square, by its center in dp.
type heatmapPoint struct {
	X     float64 `json:"x_dp"`
	Y     float64 `json:"y_dp"`
	Count uint64  `json:"count"`
}

// heatmapFrame references the newest captured replay frame of the screen.
type heatmapFrame struct {
	SessionID   string `json:"session_id"`
	ChunkIndex  uint64 `json:"chunk_index"`
	RecordIndex uint32 `json:"record_index"`
	CapturedAt  string `json:"captured_at"`
	ChunkURL    string `json:"chunk_url"`
}

type heatmapViewport struct {
	WidthDp  float64 `json:"width_dp"`
	HeightDp float64 `json:"height_dp"`
}

type heatmapResponse struct {
	ScreenName string           `json:"screen_name"`
	Kind       heatmapKind      `json:"kind"`
	Taps       uint64           `json:"taps"`
	RageTaps   uint64           `json:"rage_taps"`
	DeadTaps   uint64           `json:"dead_taps"`
	Persons    uint64           `json:"persons"`
	Viewport   *heatmapViewport `json:"viewport"`
	Elements   []heatmapElement `json:"elements"`
	Points     []heatmapPoint   `json:"points"`
	Frame      *heatmapFrame    `json:"frame"`
}

type heatmapQuery struct {
	rng    dateRange
	screen string
	kind   heatmapKind
	// cutoff limits the background frame to chunks inside replay retention.
	cutoff time.Time
}

type heatmapStore interface {
	HeatmapScreens(ctx context.Context, projectID string, rng dateRange) ([]heatmapScreen, error)
	Heatmap(ctx context.Context, projectID string, q heatmapQuery) (heatmapResponse, error)
}

func (a *api) heatmapScreens(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	query := r.URL.Query()
	rng, err := parseDateRange(query.Get("date_from"), query.Get("date_to"), maxHeatmapRangeDays)
	if err != nil {
		writeRequestError(w, err)
		return
	}
	screens, err := a.heatmaps.HeatmapScreens(r.Context(), projectID, rng)
	if err != nil {
		a.writeQueryError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"screens": screens})
}

func (a *api) heatmap(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	query := r.URL.Query()
	q, err := parseHeatmapQuery(query.Get("date_from"), query.Get("date_to"), query.Get("screen"), query.Get("kind"))
	if err != nil {
		writeRequestError(w, err)
		return
	}
	if q.cutoff, err = a.retentionCutoff(r.Context(), projectID); err != nil {
		writeInternal(w, a.logger, r, err)
		return
	}
	result, err := a.heatmaps.Heatmap(r.Context(), projectID, q)
	if err != nil {
		a.writeQueryError(w, r, err)
		return
	}
	if result.Frame != nil {
		result.Frame.ChunkURL = chunkURL(projectID, result.Frame.SessionID, result.Frame.ChunkIndex)
	}
	writeJSON(w, http.StatusOK, result)
}

func parseHeatmapQuery(from, to, screen, kind string) (heatmapQuery, error) {
	rng, err := parseDateRange(from, to, maxHeatmapRangeDays)
	if err != nil {
		return heatmapQuery{}, err
	}
	if screen == "" || utf8.RuneCountInString(screen) > maxNameLength {
		return heatmapQuery{}, invalid("screen must be 1 to %d characters.", maxNameLength)
	}
	q := heatmapQuery{rng: rng, screen: screen, kind: heatmapKind(kind)}
	switch q.kind {
	case "":
		q.kind = heatmapAll
	case heatmapAll, heatmapRage, heatmapDead:
	default:
		return heatmapQuery{}, invalid("kind must be all, rage or dead.")
	}
	return q, nil
}

type clickHouseHeatmaps struct{ client rowReader }

func (s clickHouseHeatmaps) read(ctx context.Context, sql string, params map[string]string, maxRows int, row func(json.RawMessage) error) error {
	return clickHouseAnalytics(s).read(ctx, sql, params, maxRows, row)
}

const (
	rageExpr = "JSONExtractString(properties, '$rage_tap') = 'true'"
	deadExpr = "JSONExtractString(properties, '$dead_tap') = 'true'"
)

// tapsWhere restricts path.events to the project's taps in the range.
// FINAL collapses retried copies like the other analytics reads.
func (p *sqlParams) tapsWhere(rng dateRange) string {
	return `FROM path.events FINAL
WHERE project_id = {project_id:UUID} AND event = ` + p.named("tap_event", "String", tapEvent) + `
	AND timestamp >= ` + p.bind("DateTime64(3, 'UTC')", chTime(rng.from)) + `
	AND timestamp < ` + p.bind("DateTime64(3, 'UTC')", chTime(rng.end))
}

func buildHeatmapScreensSQL(projectID string, rng dateRange) (string, map[string]string) {
	p := newSQLParams(projectID)
	sql := `SELECT screen_name, count() AS taps, countIf(` + rageExpr + `) AS rage_taps, countIf(` + deadExpr + `) AS dead_taps
` + p.tapsWhere(rng) + `
	AND screen_name != ''
GROUP BY screen_name
ORDER BY taps DESC, screen_name ASC
LIMIT ` + strconv.Itoa(maxHeatmapScreens) + `
FORMAT JSONEachRow`
	return sql, p.values
}

func (s clickHouseHeatmaps) HeatmapScreens(ctx context.Context, projectID string, rng dateRange) ([]heatmapScreen, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	sql, params := buildHeatmapScreensSQL(projectID, rng)
	screens := []heatmapScreen{}
	err := s.read(ctx, sql, params, maxHeatmapScreens, func(raw json.RawMessage) error {
		var row heatmapScreen
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode heatmap screen: %w", err)
		}
		screens = append(screens, row)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query heatmap screens: %w", err)
	}
	return screens, nil
}

// buildHeatmapSummarySQL totals the screen's taps and picks its most
// common viewport size.
func buildHeatmapSummarySQL(projectID string, q heatmapQuery) (string, map[string]string) {
	p := newSQLParams(projectID)
	sql := `SELECT count() AS taps, countIf(` + rageExpr + `) AS rage_taps, countIf(` + deadExpr + `) AS dead_taps,
	uniqExact(person_id) AS persons,
	topKIf(1)((screen_width, screen_height), isNotNull(screen_width) AND isNotNull(screen_height)) AS viewports
` + p.tapsWhere(q.rng) + `
	AND screen_name = ` + p.named("screen", "String", q.screen) + `
FORMAT JSONEachRow`
	return sql, p.values
}

// buildHeatmapElementsSQL ranks tapped elements by selector and path_id.
// Bounds are the median so one odd layout does not move the outline.
func buildHeatmapElementsSQL(projectID string, q heatmapQuery) (string, map[string]string) {
	p := newSQLParams(projectID)
	sql := `SELECT element_selector AS selector, element_path_id AS path_id,
	any(element_target_class) AS target_class, anyIf(element_target_text, isNotNull(element_target_text)) AS target_text,
	count() AS taps, countIf(` + rageExpr + `) AS rage_taps, countIf(` + deadExpr + `) AS dead_taps,
	uniqExact(person_id) AS persons,
	countIf(isNotNull(element_bounds_w)) AS bounded,
	medianIf(element_bounds_x, isNotNull(element_bounds_x)) AS bounds_x, medianIf(element_bounds_y, isNotNull(element_bounds_y)) AS bounds_y,
	medianIf(element_bounds_w, isNotNull(element_bounds_w)) AS bounds_w, medianIf(element_bounds_h, isNotNull(element_bounds_h)) AS bounds_h
` + p.tapsWhere(q.rng) + `
	AND screen_name = ` + p.named("screen", "String", q.screen) + `
GROUP BY selector, path_id
ORDER BY taps DESC, selector ASC
LIMIT ` + strconv.Itoa(maxHeatmapElements) + `
FORMAT JSONEachRow`
	return sql, p.values
}

// buildHeatmapPointsSQL bins absolute tap positions (target bounds plus the
// offset inside the target) into heatmapBinDp squares.
func buildHeatmapPointsSQL(projectID string, q heatmapQuery) (string, map[string]string) {
	p := newSQLParams(projectID)
	kind := ""
	switch q.kind {
	case heatmapRage:
		kind = "\n\tAND " + rageExpr
	case heatmapDead:
		kind = "\n\tAND " + deadExpr
	}
	bin := strconv.Itoa(heatmapBinDp)
	sql := `SELECT (floor((element_bounds_x + element_x_dp) / ` + bin + `) + 0.5) * ` + bin + ` AS x,
	(floor((element_bounds_y + element_y_dp) / ` + bin + `) + 0.5) * ` + bin + ` AS y, count() AS hits
` + p.tapsWhere(q.rng) + `
	AND screen_name = ` + p.named("screen", "String", q.screen) + `
	AND isNotNull(element_bounds_x) AND isNotNull(element_bounds_y) AND isNotNull(element_x_dp) AND isNotNull(element_y_dp)` + kind + `
GROUP BY x, y
ORDER BY hits DESC, x ASC, y ASC
LIMIT ` + strconv.Itoa(maxHeatmapPoints) + `
FORMAT JSONEachRow`
	return sql, p.values
}

// buildHeatmapFrameSQL finds the newest replay chunk with a frame of the
// screen (replay_index.frame_screens) inside replay retention.
func buildHeatmapFrameSQL(projectID string, q heatmapQuery) (string, map[string]string) {
	p := newSQLParams(projectID)
	screen := p.named("screen", "String", q.screen)
	sql := `SELECT toString(session_id) AS session_id, chunk_index,
	frame_records[indexOf(frame_screens, ` + screen + `)] AS record_index,
	toUnixTimestamp64Milli(started_at) AS started_ms
FROM path.replay_index FINAL
WHERE project_id = {project_id:UUID} AND has(frame_screens, ` + screen + `)
	AND started_at >= ` + p.bind("DateTime64(3, 'UTC')", chTime(q.cutoff)) + `
ORDER BY started_at DESC, session_id DESC, chunk_index DESC
LIMIT 1
FORMAT JSONEachRow`
	return sql, p.values
}

func (s clickHouseHeatmaps) Heatmap(ctx context.Context, projectID string, q heatmapQuery) (heatmapResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	result := heatmapResponse{ScreenName: q.screen, Kind: q.kind, Elements: []heatmapElement{}, Points: []heatmapPoint{}}

	sql, params := buildHeatmapSummarySQL(projectID, q)
	err := s.read(ctx, sql, params, 1, func(raw json.RawMessage) error {
		var row struct {
			Taps      uint64       `json:"taps"`
			RageTaps  uint64       `json:"rage_taps"`
			DeadTaps  uint64       `json:"dead_taps"`
			Persons   uint64       `json:"persons"`
			Viewports [][2]float64 `json:"viewports"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode heatmap summary: %w", err)
		}
		result.Taps, result.RageTaps, result.DeadTaps, result.Persons = row.Taps, row.RageTaps, row.DeadTaps, row.Persons
		if len(row.Viewports) > 0 {
			result.Viewport = &heatmapViewport{WidthDp: row.Viewports[0][0], HeightDp: row.Viewports[0][1]}
		}
		return nil
	})
	if err != nil {
		return heatmapResponse{}, fmt.Errorf("query heatmap summary: %w", err)
	}

	sql, params = buildHeatmapElementsSQL(projectID, q)
	err = s.read(ctx, sql, params, maxHeatmapElements, func(raw json.RawMessage) error {
		var row struct {
			heatmapElement
			Bounded uint64  `json:"bounded"`
			X       float64 `json:"bounds_x"`
			Y       float64 `json:"bounds_y"`
			W       float64 `json:"bounds_w"`
			H       float64 `json:"bounds_h"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode heatmap element: %w", err)
		}
		element := row.heatmapElement
		if row.Bounded > 0 {
			element.Bounds = &heatmapBounds{X: row.X, Y: row.Y, W: row.W, H: row.H}
		}
		result.Elements = append(result.Elements, element)
		return nil
	})
	if err != nil {
		return heatmapResponse{}, fmt.Errorf("query heatmap elements: %w", err)
	}

	sql, params = buildHeatmapPointsSQL(projectID, q)
	err = s.read(ctx, sql, params, maxHeatmapPoints, func(raw json.RawMessage) error {
		var row struct {
			X    float64 `json:"x"`
			Y    float64 `json:"y"`
			Hits uint64  `json:"hits"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode heatmap point: %w", err)
		}
		result.Points = append(result.Points, heatmapPoint{X: row.X, Y: row.Y, Count: row.Hits})
		return nil
	})
	if err != nil {
		return heatmapResponse{}, fmt.Errorf("query heatmap points: %w", err)
	}

	sql, params = buildHeatmapFrameSQL(projectID, q)
	err = s.read(ctx, sql, params, 1, func(raw json.RawMessage) error {
		var row struct {
			SessionID   string `json:"session_id"`
			ChunkIndex  uint64 `json:"chunk_index"`
			RecordIndex uint32 `json:"record_index"`
			StartedMs   int64  `json:"started_ms"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode heatmap frame: %w", err)
		}
		result.Frame = &heatmapFrame{SessionID: row.SessionID, ChunkIndex: row.ChunkIndex, RecordIndex: row.RecordIndex,
			CapturedAt: formatMillis(row.StartedMs)}
		return nil
	})
	if err != nil {
		return heatmapResponse{}, fmt.Errorf("query heatmap frame: %w", err)
	}
	return result, nil
}
