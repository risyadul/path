package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestEndpoints(t *testing.T) {
	unavailable := errors.New("database offline")
	tests := []struct {
		name       string
		method     string
		path       string
		clickHouse error
		postgres   error
		status     int
		body       string
		checks     []string
	}{
		{"liveness is independent", "GET", "/healthz", unavailable, unavailable, 200, "ok\n", nil},
		{"ready", "GET", "/readyz", nil, nil, 200, "ok\n", []string{"clickhouse", "postgres"}},
		{"ClickHouse unavailable", "GET", "/readyz", unavailable, nil, 503, "not ready\n", []string{"clickhouse"}},
		{"Postgres unavailable", "GET", "/readyz", nil, unavailable, 503, "not ready\n", []string{"clickhouse", "postgres"}},
		{"wrong method", "POST", "/readyz", nil, nil, 405, "Method Not Allowed\n", nil},
		{"unknown path", "GET", "/v1/config", nil, nil, 404, "404 page not found\n", nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var checks []string
			dependency := func(name string, err error) func(context.Context) error {
				return func(ctx context.Context) error {
					checks = append(checks, name)
					if _, ok := ctx.Deadline(); !ok {
						t.Error("readiness check has no deadline")
					}
					return err
				}
			}

			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			handler := newHandler(logger, dependency("clickhouse", test.clickHouse), dependency("postgres", test.postgres))
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(test.method, test.path, nil))
			if recorder.Code != test.status || recorder.Body.String() != test.body || !slices.Equal(checks, test.checks) {
				t.Fatalf("got HTTP %d, body %q, checks %v", recorder.Code, recorder.Body.String(), checks)
			}
		})
	}
}
