package clickhouse

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// ReadQuery describes a read-only query sent over HTTP. Values are bound
// server-side through {name:Type} placeholders and never interpolated into SQL.
type ReadQuery struct {
	// SQL must end with FORMAT JSONEachRow.
	SQL string
	// Params hold raw values; ReadRows escapes each one. ClickHouse reads an
	// Array parameter as a quoted literal instead, which that escaping would
	// corrupt, so an Array value the escaping would change is refused. Bind
	// such elements one by one, e.g. [{a:String}, {b:String}]; arrays of
	// UUIDs or numbers are unaffected.
	Params map[string]string
	// Settings are sent as URL parameters, e.g. max_result_rows.
	Settings map[string]string
	// MaxResponseBytes caps the body read from ClickHouse.
	MaxResponseBytes int64
}

// ErrResponseTooLarge reports a result body above ReadQuery.MaxResponseBytes.
var ErrResponseTooLarge = errors.New("ClickHouse response too large")

var paramName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*$`)

// reservedSettings may only be set by this package.
var reservedSettings = []string{"query", "database", "default_format", "user", "password"}

// ReadRows runs a JSONEachRow query and calls row once per result line, in order.
func (c *Client) ReadRows(ctx context.Context, q ReadQuery, row func(json.RawMessage) error) error {
	if !strings.HasSuffix(strings.TrimSpace(q.SQL), "FORMAT JSONEachRow") {
		return errors.New("read query must use FORMAT JSONEachRow")
	}
	if q.MaxResponseBytes <= 0 {
		return errors.New("read query needs a response size limit")
	}
	for _, match := range arrayParam.FindAllStringSubmatch(q.SQL, -1) {
		if value := q.Params[match[1]]; escapeParam(value) != value {
			return fmt.Errorf("Array parameter %q holds characters ClickHouse would read unescaped; bind its elements separately", match[1])
		}
	}
	values := url.Values{}
	for _, name := range slices.Sorted(maps.Keys(q.Settings)) {
		if !paramName.MatchString(name) || slices.Contains(reservedSettings, name) || strings.HasPrefix(name, "param_") {
			return fmt.Errorf("invalid ClickHouse setting name %q", name)
		}
		values.Set(name, q.Settings[name])
	}
	for _, name := range slices.Sorted(maps.Keys(q.Params)) {
		if !paramName.MatchString(name) {
			return fmt.Errorf("invalid ClickHouse parameter name %q", name)
		}
		values.Set("param_"+name, escapeParam(q.Params[name]))
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+"?"+values.Encode(), strings.NewReader(q.SQL))
	if err != nil {
		return err
	}
	request.SetBasicAuth(c.user, c.password)
	response, err := c.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()

	body := io.LimitReader(response.Body, q.MaxResponseBytes+1)
	if response.StatusCode != http.StatusOK {
		message, _ := io.ReadAll(io.LimitReader(body, 4<<10))
		return fmt.Errorf("ClickHouse returned HTTP %d: %s", response.StatusCode, strings.TrimSpace(string(message)))
	}
	return scanRows(body, q.MaxResponseBytes, row)
}

func scanRows(body io.Reader, limit int64, row func(json.RawMessage) error) error {
	counter := &countingReader{reader: body}
	reader := bufio.NewReaderSize(counter, 64<<10)
	for {
		line, err := reader.ReadBytes('\n')
		if counter.read > limit {
			return ErrResponseTooLarge
		}
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
			// ClickHouse reports errors that happen mid-stream as a trailing text line.
			if !json.Valid(trimmed) {
				return fmt.Errorf("ClickHouse returned a malformed row: %.200s", trimmed)
			}
			if rowErr := row(trimmed); rowErr != nil {
				return rowErr
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

type countingReader struct {
	reader io.Reader
	read   int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.reader.Read(p)
	c.read += int64(n)
	return n, err
}

// paramEscaper writes a value in ClickHouse's escaped text format, which is
// how the server parses query parameter values: without it a backslash
// starts an escape sequence (a trailing one fails the query and "\t"
// becomes a tab), and a raw tab or newline ends the value early.
// arrayParam matches a placeholder of an Array type, e.g. {ids:Array(UUID)},
// capturing its name.
var arrayParam = regexp.MustCompile(`\{([A-Za-z0-9_]+):\s*Array\(`)

var paramEscaper = strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`, "\x00", `\0`)

func escapeParam(value string) string { return paramEscaper.Replace(value) }
