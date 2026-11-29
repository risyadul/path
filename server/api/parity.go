package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/risyadul/path/server/internal/parity"
)

const (
	defaultParityDays = 14
	maxParityDays     = 60
	// A run writes one row per (day, event): at most 60 days × ~1,500 names.
	maxParityRows          = 100_000
	parityMaxResponseBytes = 16 << 20
)

// parityStore reads rows the parity job (server/parity) wrote.
type parityStore interface {
	ParityRows(ctx context.Context, projectID string, days int) ([]parity.Row, error)
}

type clickHouseParity struct{ client rowReader }

// buildParityRowsSQL selects the days rows ending at the project's latest
// computed day. FINAL keeps the newest computation of each (day, event).
func buildParityRowsSQL(projectID string, days int) (string, map[string]string) {
	params := map[string]string{
		"project_id": projectID,
		"source":     parity.SourceMixpanel,
		"days":       strconv.Itoa(days),
	}
	// Aliases never reuse a column name: ClickHouse would resolve WHERE's
	// day to the String alias.
	sql := `SELECT toString(day) AS day_key, event, source_count, path_count,
	toUnixTimestamp64Milli(computed_at) AS computed_ms
FROM path.parity_daily FINAL
WHERE project_id = {project_id:UUID} AND source = {source:String}
  AND day > (SELECT max(day) FROM path.parity_daily
             WHERE project_id = {project_id:UUID} AND source = {source:String}) - {days:UInt16}
ORDER BY day, event
FORMAT JSONEachRow`
	return sql, params
}

func (s clickHouseParity) ParityRows(ctx context.Context, projectID string, days int) ([]parity.Row, error) {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	sql, params := buildParityRowsSQL(projectID, days)
	rows := []parity.Row{}
	err := s.client.ReadRows(ctx, readQuery(sql, params, maxParityRows, parityMaxResponseBytes), func(raw json.RawMessage) error {
		var row struct {
			Day         string `json:"day_key"`
			Event       string `json:"event"`
			SourceCount uint64 `json:"source_count"`
			PathCount   uint64 `json:"path_count"`
			ComputedMs  int64  `json:"computed_ms"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode parity row: %w", err)
		}
		rows = append(rows, parity.Row{Day: row.Day, Event: row.Event, SourceCount: row.SourceCount,
			PathCount: row.PathCount, ComputedAt: time.UnixMilli(row.ComputedMs).UTC()})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query parity rows: %w", err)
	}
	return rows, nil
}

func (a *api) parityReport(w http.ResponseWriter, r *http.Request, _ user, projectID string) {
	days := defaultParityDays
	if value := r.URL.Query().Get("days"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > maxParityDays {
			writeError(w, http.StatusBadRequest, "invalid_request", fmt.Sprintf("days must be an integer from 1 to %d.", maxParityDays))
			return
		}
		days = n
	}
	// The gate is never shorter than parity.MinGateDays, whatever days asks for.
	rows, err := a.parity.ParityRows(r.Context(), projectID, parity.GateDays(days))
	if err != nil {
		a.writeQueryError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, parity.Evaluate(rows, days, a.now()))
}
