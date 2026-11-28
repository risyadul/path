package clickhouse

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
)

var tableName = regexp.MustCompile(`^[a-z_][a-z0-9_]*\.[a-z_][a-z0-9_]*$`)

// InsertError reports a rejected insert without the response body, which can
// echo row data back to the caller.
type InsertError struct {
	Table         string
	StatusCode    int
	ExceptionCode string
}

func (e *InsertError) Error() string {
	if e.ExceptionCode == "" {
		return fmt.Sprintf("ClickHouse insert into %s returned HTTP %d", e.Table, e.StatusCode)
	}
	return fmt.Sprintf("ClickHouse insert into %s returned HTTP %d, exception code %s", e.Table, e.StatusCode, e.ExceptionCode)
}

// InsertJSONEachRow streams newline-delimited JSON rows into table with the
// given query settings, for example async_insert and insert_deduplication_token.
func (c *Client) InsertJSONEachRow(ctx context.Context, table string, settings url.Values, rows io.Reader) error {
	if !tableName.MatchString(table) {
		return fmt.Errorf("invalid ClickHouse table name %q", table)
	}
	endpoint, err := url.Parse(c.origin)
	if err != nil {
		return err
	}
	query := url.Values{}
	for key, values := range settings {
		query[key] = values
	}
	query.Set("query", "INSERT INTO "+table+" FORMAT JSONEachRow")
	endpoint.RawQuery = query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), rows)
	if err != nil {
		return err
	}
	request.SetBasicAuth(c.user, c.password)
	request.Header.Set("Content-Type", "application/x-ndjson")

	response, err := c.http.Do(request)
	if err != nil {
		// Drop the request URL, which carries the query and settings, from logs.
		var urlError *url.Error
		if errors.As(err, &urlError) {
			err = urlError.Err
		}
		return fmt.Errorf("ClickHouse insert into %s: %w", table, err)
	}
	defer response.Body.Close()
	// Drain a bounded amount so the connection can be reused, but never surface it.
	io.Copy(io.Discard, io.LimitReader(response.Body, 64<<10))
	if response.StatusCode != http.StatusOK {
		return &InsertError{
			Table:         table,
			StatusCode:    response.StatusCode,
			ExceptionCode: response.Header.Get("X-ClickHouse-Exception-Code"),
		}
	}
	return nil
}
