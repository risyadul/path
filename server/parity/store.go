package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/risyadul/path/server/internal/clickhouse"
)

const (
	pathQueryTimeout = 55 * time.Second
	pathMaxRows      = 200_000
	pathMaxBytes     = 32 << 20
	insertTimeout    = 30 * time.Second
)

type rowReader interface {
	ReadRows(ctx context.Context, q clickhouse.ReadQuery, row func(json.RawMessage) error) error
}

type rowInserter interface {
	InsertJSONEachRow(ctx context.Context, table string, settings url.Values, rows io.Reader) error
}

type clickHouseStore struct {
	reader   rowReader
	inserter rowInserter
}

// buildPathCountsSQL counts Path events per (local day, event) in
// [from, to). FINAL collapses retried copies of an event, as in the
// analytics queries. Every value is a bound parameter.
func buildPathCountsSQL(projectID string, from, to time.Time, timezone string, f filter) (string, map[string]string) {
	params := map[string]string{
		"project_id": projectID,
		"from":       from.UTC().Format("2006-01-02 15:04:05.000"),
		"to":         to.UTC().Format("2006-01-02 15:04:05.000"),
		"tz":         timezone,
	}
	var where strings.Builder
	if f.appID != "" {
		params["app_id"] = f.appID
		where.WriteString("\n  AND app_id = {app_id:String}")
	}
	if f.appVersionPrefix != "" {
		params["app_version_prefix"] = f.appVersionPrefix
		where.WriteString("\n  AND startsWith(app_version, {app_version_prefix:String})")
	}
	if f.sdkName != "" {
		params["sdk_name"] = f.sdkName
		where.WriteString("\n  AND sdk_name = {sdk_name:String}")
	}
	if f.propertyKey != "" {
		params["property_key"], params["property_value"] = f.propertyKey, f.propertyValue
		where.WriteString("\n  AND JSONExtractString(properties, {property_key:String}) = {property_value:String}")
	}
	sql := `SELECT toString(toDate(timestamp, {tz:String})) AS day, event, count() AS count
FROM path.events FINAL
WHERE project_id = {project_id:UUID}
  AND timestamp >= {from:DateTime64(3, 'UTC')}
  AND timestamp < {to:DateTime64(3, 'UTC')}
  AND NOT startsWith(event, '$')` + where.String() + `
GROUP BY day, event
ORDER BY day, event
FORMAT JSONEachRow`
	return sql, params
}

// PathCounts returns event → day → count.
func (s clickHouseStore) PathCounts(ctx context.Context, projectID string, from, to time.Time, timezone string, f filter) (map[string]map[string]uint64, error) {
	ctx, cancel := context.WithTimeout(ctx, pathQueryTimeout)
	defer cancel()
	sql, params := buildPathCountsSQL(projectID, from, to, timezone, f)
	counts := map[string]map[string]uint64{}
	err := s.reader.ReadRows(ctx, clickhouse.ReadQuery{
		SQL:    sql,
		Params: params,
		Settings: map[string]string{
			"max_result_rows":      strconv.Itoa(pathMaxRows),
			"result_overflow_mode": "throw",
			"max_execution_time":   "50",
			// Copies of an event share a partition, as in the API.
			"do_not_merge_across_partitions_select_final": "1",
			"output_format_json_quote_64bit_integers":     "0",
		},
		MaxResponseBytes: pathMaxBytes,
	}, func(raw json.RawMessage) error {
		var row struct {
			Day   string `json:"day"`
			Event string `json:"event"`
			Count uint64 `json:"count"`
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return fmt.Errorf("decode Path count: %w", err)
		}
		if counts[row.Event] == nil {
			counts[row.Event] = map[string]uint64{}
		}
		counts[row.Event][row.Day] = row.Count
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("query Path counts: %w", err)
	}
	return counts, nil
}

// storedRow is one parity_daily row in JSONEachRow form.
type storedRow struct {
	ProjectID   string   `json:"project_id"`
	Day         string   `json:"day"`
	Source      string   `json:"source"`
	Event       string   `json:"event"`
	SourceCount uint64   `json:"source_count"`
	PathCount   uint64   `json:"path_count"`
	DiffRatio   *float64 `json:"diff_ratio"`
	ComputedAt  string   `json:"computed_at"`
}

// WriteRows inserts rows in one synchronous insert.
func (s clickHouseStore) WriteRows(ctx context.Context, rows []storedRow) error {
	if len(rows) == 0 {
		return nil
	}
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	for _, row := range rows {
		if err := encoder.Encode(row); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, insertTimeout)
	defer cancel()
	if err := s.inserter.InsertJSONEachRow(ctx, "path.parity_daily", url.Values{}, &body); err != nil {
		return fmt.Errorf("write parity rows: %w", err)
	}
	return nil
}
