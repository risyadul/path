package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"slices"
	"strings"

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

// store inserts events first. Storage is at-least-once: the deduplication
// token drops a retry only when ClickHouse flushes it on its own, so readers
// deduplicate by (project_id, event_id).
func (s clickHouseStore) store(ctx context.Context, rows batchRows) error {
	settings := insertSettings(rows.projectID, rows.batchID, rows.events)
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
		err := s.client.InsertJSONEachRow(ctx, insert.table, settings, body)
		// Closing the reader stops the encoder if the insert ended early.
		body.Close()
		if err != nil {
			return fmt.Errorf("insert %s rows: %w", insert.table, err)
		}
	}
	return nil
}

// insertSettings derives the deduplication token from the batch and its exact
// event set, so a different batch that reuses a batch_id is never dropped as
// a duplicate.
func insertSettings(projectID, batchID string, events []eventRow) url.Values {
	return url.Values{
		"async_insert":               {"1"},
		"wait_for_async_insert":      {"1"},
		"async_insert_deduplicate":   {"1"},
		"insert_deduplicate":         {"1"},
		"insert_deduplication_token": {deduplicationToken(projectID, batchID, events)},
	}
}

func deduplicationToken(projectID, batchID string, events []eventRow) string {
	ids := make([]string, len(events))
	for index, event := range events {
		ids[index] = strings.ToLower(event.EventID)
	}
	slices.Sort(ids)
	digest := sha256.New()
	for _, id := range ids {
		// Event IDs are UUIDs, so a newline cannot occur inside one.
		io.WriteString(digest, id)
		io.WriteString(digest, "\n")
	}
	return projectID + ":" + strings.ToLower(batchID) + ":" + hex.EncodeToString(digest.Sum(nil))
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
