package clickhouse

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestInsertJSONEachRow(t *testing.T) {
	var gotQuery url.Values
	var gotBody, gotUser string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		gotUser, _, _ = r.BasicAuth()
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
	}))
	defer server.Close()
	origin, err := ParseOrigin(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient(origin, "path_ingest", "secret")
	defer client.Close()

	settings := url.Values{"async_insert": {"1"}, "insert_deduplication_token": {"p:b"}}
	if err := client.InsertJSONEachRow(context.Background(), "path.events", settings, strings.NewReader("{}\n")); err != nil {
		t.Fatal(err)
	}
	if gotQuery.Get("query") != "INSERT INTO path.events FORMAT JSONEachRow" ||
		gotQuery.Get("async_insert") != "1" || gotQuery.Get("insert_deduplication_token") != "p:b" ||
		gotUser != "path_ingest" || gotBody != "{}\n" {
		t.Fatalf("query %v, user %q, body %q", gotQuery, gotUser, gotBody)
	}
	if settings.Get("query") != "" {
		t.Fatal("caller settings were modified")
	}
}

func TestInsertErrorOmitsResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-ClickHouse-Exception-Code", "27")
		w.WriteHeader(http.StatusBadRequest)
		io.WriteString(w, `Cannot parse input: {"user_id":"secret-user"}`)
	}))
	defer server.Close()
	origin, _ := ParseOrigin(server.URL)
	client := NewClient(origin, "path_ingest", "secret")
	defer client.Close()

	err := client.InsertJSONEachRow(context.Background(), "path.events", nil, strings.NewReader("{}\n"))
	var insertError *InsertError
	if !errors.As(err, &insertError) || insertError.ExceptionCode != "27" || insertError.StatusCode != 400 {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "secret-user") {
		t.Fatal("insert error leaked row data")
	}
	server.Close()
	err = client.InsertJSONEachRow(context.Background(), "path.events", url.Values{"insert_deduplication_token": {"p:b"}}, strings.NewReader("{}\n"))
	if err == nil || strings.Contains(err.Error(), "insert_deduplication_token") {
		t.Fatalf("transport error %v leaked the request URL", err)
	}
	if err := client.InsertJSONEachRow(context.Background(), "path.events; DROP", nil, strings.NewReader("")); err == nil {
		t.Fatal("accepted an invalid table name")
	}
}
