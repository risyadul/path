package clickhouse

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	origin, err := ParseOrigin(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(origin, "reader", "fake-password")
	t.Cleanup(client.Close)
	return client
}

func TestReadRowsBindsParametersAndSettings(t *testing.T) {
	var gotQuery url.Values
	var gotSQL string
	client := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		body, _ := io.ReadAll(r.Body)
		gotSQL = string(body)
		if user, password, ok := r.BasicAuth(); !ok || user != "reader" || password != "fake-password" {
			t.Error("missing basic auth")
		}
		io.WriteString(w, "{\"n\":1}\n{\"n\":2}\n")
	})

	const sql = "SELECT number AS n FROM numbers({count:UInt8}) WHERE {project:UUID} != '' AND notEmpty({ids:Array(UUID)}) FORMAT JSONEachRow"
	var rows []string
	err := client.ReadRows(t.Context(), ReadQuery{
		SQL:              sql,
		Params:           map[string]string{"count": "2", "project": "x' OR 1=1 --", "ids": "['00000000-0000-4000-8000-000000000001']"},
		Settings:         map[string]string{"readonly": "2", "max_result_rows": "10"},
		MaxResponseBytes: 1 << 10,
	}, func(row json.RawMessage) error {
		rows = append(rows, string(row))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(rows, ",") != `{"n":1},{"n":2}` {
		t.Fatalf("rows = %v", rows)
	}
	if gotSQL != sql {
		t.Fatalf("SQL was rewritten: %q", gotSQL)
	}
	if gotQuery.Get("param_project") != "x' OR 1=1 --" || gotQuery.Get("param_count") != "2" ||
		gotQuery.Get("param_ids") != "['00000000-0000-4000-8000-000000000001']" ||
		gotQuery.Get("readonly") != "2" || gotQuery.Get("max_result_rows") != "10" {
		t.Fatalf("unexpected URL parameters %v", gotQuery)
	}
}

func TestReadRowsRejectsUnsafeInput(t *testing.T) {
	client := newTestClient(t, func(http.ResponseWriter, *http.Request) { t.Error("request sent") })
	tests := []ReadQuery{
		{SQL: "SELECT 1", MaxResponseBytes: 10},
		{SQL: "SELECT 1 FORMAT JSONEachRow"},
		{SQL: "SELECT 1 FORMAT JSONEachRow", MaxResponseBytes: 10, Params: map[string]string{"a&b": "1"}},
		{SQL: "SELECT 1 FORMAT JSONEachRow", MaxResponseBytes: 10, Settings: map[string]string{"query": "DROP TABLE x"}},
		{SQL: "SELECT 1 FORMAT JSONEachRow", MaxResponseBytes: 10, Settings: map[string]string{"param_x": "1"}},
		{SQL: "SELECT has({v: Array(String)}, 'a') FORMAT JSONEachRow", MaxResponseBytes: 10, Params: map[string]string{"v": `['it\'s']`}},
	}
	for _, q := range tests {
		if err := client.ReadRows(t.Context(), q, func(json.RawMessage) error { return nil }); err == nil {
			t.Errorf("query %+v was accepted", q)
		}
	}
}

func TestReadRowsErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		limit  int64
		want   string
	}{
		{"HTTP error", 500, "Code: 60. DB::Exception: Unknown table", 1 << 10, "HTTP 500"},
		{"mid-stream exception", 200, "{\"n\":1}\nCode: 159. Timeout exceeded\n", 1 << 10, "malformed row"},
		{"too large", 200, strings.Repeat("{\"n\":1}\n", 100), 64, "too large"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.status)
				io.WriteString(w, test.body)
			})
			err := client.ReadRows(t.Context(), ReadQuery{SQL: "SELECT 1 FORMAT JSONEachRow", MaxResponseBytes: test.limit},
				func(json.RawMessage) error { return nil })
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want error containing %q", err, test.want)
			}
			if test.want == "too large" && !errors.Is(err, ErrResponseTooLarge) {
				t.Fatalf("got %v, want ErrResponseTooLarge", err)
			}
		})
	}
}

func TestEscapeParam(t *testing.T) {
	tests := map[string]string{
		"x' OR 1=1 --":          "x' OR 1=1 --",
		`trailing\`:             `trailing\\`,
		`a\tb`:                  `a\\tb`,
		"tab\tnewline\nnul\x00": `tab\tnewline\nnul\0`,
		"cr\r":                  `cr\r`,
		`\N`:                    `\\N`,
		`>CardView(?::eq[(][0-9]+[)])?#cvPickup$`: `>CardView(?::eq[(][0-9]+[)])?#cvPickup$`,
	}
	for in, want := range tests {
		if got := escapeParam(in); got != want {
			t.Errorf("escapeParam(%q) = %q, want %q", in, got, want)
		}
	}
}
