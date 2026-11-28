package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"
)

// eventStore durably writes a batch. It returns nil only after every table
// acknowledged its rows.
type eventStore interface {
	store(ctx context.Context, rows batchRows) error
}

type rowInserter interface {
	InsertJSONEachRow(ctx context.Context, table string, settings url.Values, rows io.Reader) error
}

type clickHouseStore struct {
	client rowInserter
}

// store inserts events first. A retried batch reuses its deduplication token,
// so rows that were already written are not stored twice.
func (s clickHouseStore) store(ctx context.Context, rows batchRows) error {
	settings := insertSettings(rows.projectID, rows.batchID)
	inserts := []struct {
		table  string
		encode func() (*bytes.Buffer, error)
	}{
		{"path.events", func() (*bytes.Buffer, error) { return encodeRows(rows.events) }},
		{"path.person_distinct_ids", func() (*bytes.Buffer, error) { return encodeRows(rows.distinctIDs) }},
		{"path.person_overrides", func() (*bytes.Buffer, error) { return encodeRows(rows.overrides) }},
	}
	for _, insert := range inserts {
		body, err := insert.encode()
		if err != nil {
			return fmt.Errorf("encode %s rows: %w", insert.table, err)
		}
		if body.Len() == 0 {
			continue
		}
		if err := s.client.InsertJSONEachRow(ctx, insert.table, settings, body); err != nil {
			return err
		}
	}
	return nil
}

func insertSettings(projectID, batchID string) url.Values {
	return url.Values{
		"async_insert":               {"1"},
		"wait_for_async_insert":      {"1"},
		"async_insert_deduplicate":   {"1"},
		"insert_deduplicate":         {"1"},
		"insert_deduplication_token": {projectID + ":" + strings.ToLower(batchID)},
	}
}

// encodeRows writes one JSON object per line. HTML escaping stays off so
// stored strings match what the SDK sent.
func encodeRows[T any](rows []T) (*bytes.Buffer, error) {
	var body bytes.Buffer
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false)
	for _, row := range rows {
		if err := encoder.Encode(row); err != nil {
			return nil, err
		}
	}
	return &body, nil
}
