package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"

	"github.com/risyadul/path/server/internal/clickhouse"
)

// eventStore durably writes a batch. It returns nil only after every table
// acknowledged its rows.
type eventStore interface {
	store(ctx context.Context, rows batchRows) error
}

type rowInserter interface {
	InsertJSONEachRow(ctx context.Context, table string, settings url.Values, rows io.Reader) error
}

// rowReader runs read queries; the collector reads only path.replay_index.
type rowReader interface {
	ReadRows(ctx context.Context, q clickhouse.ReadQuery, row func(json.RawMessage) error) error
}

type clickHouseStore struct {
	client rowInserter
	reader rowReader
}

// store inserts events first. Storage is at-least-once: a resent batch is
// stored again, and readers deduplicate by (project_id, event_id).
func (s clickHouseStore) store(ctx context.Context, rows batchRows) error {
	inserts := []struct {
		table string
		count int
		write func(io.Writer) error
	}{
		{"path.events", len(rows.events), func(w io.Writer) error { return encodeRows(w, rows.events) }},
		{"path.person_distinct_ids", len(rows.distinctIDs), func(w io.Writer) error { return encodeRows(w, rows.distinctIDs) }},
		{"path.person_overrides", len(rows.overrides), func(w io.Writer) error { return encodeRows(w, rows.overrides) }},
	}
	for _, insert := range inserts {
		if insert.count == 0 {
			continue
		}
		body := streamRows(insert.write)
		err := s.client.InsertJSONEachRow(ctx, insert.table, asyncInsertSettings(), body)
		// Closing the reader stops the encoder if the insert ended early.
		body.Close()
		if err != nil {
			return fmt.Errorf("insert %s rows: %w", insert.table, err)
		}
	}
	return nil
}

// asyncInsertSettings returns the settings of every collector insert. The
// insert is acknowledged only after ClickHouse flushed it to a part.
//
// Insert deduplication stays off. ClickHouse 25.8 merges concurrent async
// inserts into one flush and, for a non-replicated MergeTree with a
// deduplication window (path.events has one), deduplicates the whole flush by
// the first insert's insert_deduplication_token. A resent batch that led a
// flush therefore got every other batch in it dropped as a duplicate, after
// each had been acknowledged. Without a token ClickHouse hashes the whole
// flushed block, which does not identify a batch either.
func asyncInsertSettings() url.Values {
	return url.Values{
		"async_insert":             {"1"},
		"wait_for_async_insert":    {"1"},
		"async_insert_deduplicate": {"0"},
		"insert_deduplicate":       {"0"},
	}
}

// streamRows encodes rows while the insert request sends them, so a batch is
// never held a second time as one encoded buffer.
func streamRows(write func(io.Writer) error) *io.PipeReader {
	reader, writer := io.Pipe()
	go func() {
		writer.CloseWithError(write(writer))
	}()
	return reader
}

// encodeRows writes one JSON object per line. HTML escaping stays off so
// stored strings match what the SDK sent.
func encodeRows[T any](w io.Writer, rows []T) error {
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	for _, row := range rows {
		if err := encoder.Encode(row); err != nil {
			return fmt.Errorf("encode row: %w", err)
		}
	}
	return nil
}
