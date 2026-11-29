package main

import (
	"math"
	"strings"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		value   string
		wantErr string
	}{
		{name: "defaults"},
		{"custom listen port", "PORT", "8081", ""},
		{"invalid listen port", "PORT", "65536", "PORT"},
		{"invalid URL", "CLICKHOUSE_URL", "tcp://clickhouse:9000", "CLICKHOUSE_URL"},
		{"invalid ClickHouse port", "CLICKHOUSE_URL", "http://clickhouse:0", "CLICKHOUSE_URL port"},
		{"missing ClickHouse user", "CLICKHOUSE_USER", "", "CLICKHOUSE_USER"},
		{"missing ClickHouse password", "CLICKHOUSE_PASSWORD", "", "CLICKHOUSE_PASSWORD"},
		{"missing Postgres host", "POSTGRES_HOST", "", "POSTGRES_HOST"},
		{"missing Postgres password", "POSTGRES_PASSWORD", "", "POSTGRES_PASSWORD"},
		{"invalid Postgres port", "POSTGRES_PORT", "0", "POSTGRES_PORT"},
		{"custom decode budget", "PATH_BATCH_DECODE_BUDGET_BYTES", "160000001", ""},
		{"decode budget below one maximum batch per client", "PATH_BATCH_DECODE_BUDGET_BYTES", "159999999", "PATH_BATCH_DECODE_BUDGET_BYTES"},
		{"custom insert cap", "PATH_CLICKHOUSE_MAX_INSERTS", "8", ""},
		{"zero insert cap", "PATH_CLICKHOUSE_MAX_INSERTS", "0", "PATH_CLICKHOUSE_MAX_INSERTS"},
		{"insert cap above maximum", "PATH_CLICKHOUSE_MAX_INSERTS", "257", "PATH_CLICKHOUSE_MAX_INSERTS"},
		{"custom per-IP cap", "PATH_BATCH_MAX_IN_FLIGHT_PER_IP", "7", ""},
		{"zero per-IP cap", "PATH_BATCH_MAX_IN_FLIGHT_PER_IP", "0", "PATH_BATCH_MAX_IN_FLIGHT_PER_IP"},
		{"custom trusted proxy", "PATH_CADDY_IP", "172.31.242.13", ""},
		{"invalid trusted proxy", "PATH_CADDY_IP", "0.0.0.0/0", "PATH_CADDY_IP"},
		{"malformed decode budget", "PATH_BATCH_DECODE_BUDGET_BYTES", "-1", "PATH_BATCH_DECODE_BUDGET_BYTES"},
		{"missing S3 endpoint", "PATH_S3_ENDPOINT", "", "PATH_S3_ENDPOINT"},
		{"missing S3 secret", "PATH_S3_SECRET_KEY", "", "PATH_S3_SECRET_KEY"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			env := map[string]string{
				"CLICKHOUSE_URL":      "http://clickhouse:8123",
				"CLICKHOUSE_USER":     "path_test",
				"CLICKHOUSE_PASSWORD": "fake-clickhouse-password",
				"POSTGRES_HOST":       "postgres",
				"POSTGRES_DB":         "path",
				"POSTGRES_USER":       "path_collector",
				"POSTGRES_PASSWORD":   "fake-collector-password",
				"POSTGRES_SSLMODE":    "disable",
				"PATH_S3_ENDPOINT":    "http://seaweedfs:8333",
				"PATH_S3_BUCKET":      "path-replay",
				"PATH_S3_ACCESS_KEY":  "fake-access",
				"PATH_S3_SECRET_KEY":  "fake-s3-secret",
			}
			env[test.key] = test.value
			cfg, err := loadConfig(func(key string) string { return env[key] })
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) ||
					(test.value != "" && strings.Contains(err.Error(), test.value)) {
					t.Fatalf("want redacted %s validation error, got %v", test.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			wantAddress := ":8080"
			if test.key == "PORT" {
				wantAddress = ":" + test.value
			}
			wantBudget := int64(defaultBatchBudget)
			if test.key == "PATH_BATCH_DECODE_BUDGET_BYTES" {
				wantBudget = 160_000_001
			}
			if cfg.batchBudget != wantBudget {
				t.Fatalf("got %d decode bytes, want %d", cfg.batchBudget, wantBudget)
			}
			wantLimit := defaultIPLimit
			if test.key == "PATH_BATCH_MAX_IN_FLIGHT_PER_IP" {
				wantLimit = 7
			}
			wantProxy := "invalid IP"
			if test.key == "PATH_CADDY_IP" {
				wantProxy = test.value
			}
			wantInserts := defaultMaxInserts
			if test.key == "PATH_CLICKHOUSE_MAX_INSERTS" {
				wantInserts = 8
			}
			if cfg.maxInserts != wantInserts {
				t.Fatalf("got %d insert slots, want %d", cfg.maxInserts, wantInserts)
			}
			if cfg.perIPLimit != wantLimit || cfg.trustedProxy.String() != wantProxy {
				t.Fatalf("got per-IP limit %d and trusted proxy %v, want %d and %s", cfg.perIPLimit, cfg.trustedProxy, wantLimit, wantProxy)
			}
			if cfg.address != wantAddress || cfg.postgres == nil || cfg.postgres.User != "path_collector" {
				t.Fatalf("unexpected address or Postgres settings for valid config")
			}
		})
	}
}

func TestValidateBatchMemory(t *testing.T) {
	if err := validateBatchMemory(160_000_000, 320_000_000); err != nil {
		t.Fatal(err)
	}
	if err := validateBatchMemory(160_000_000, 319_999_999); err == nil {
		t.Fatal("accepted a budget above half of the Go memory limit")
	}
	// Compose runs the default budget under GOMEMLIMIT=384MiB.
	if err := validateBatchMemory(defaultBatchBudget, 384<<20); err != nil {
		t.Fatal(err)
	}
}

func TestValidateBatchMemoryRequiresFiniteLimit(t *testing.T) {
	if err := validateBatchMemory(defaultBatchBudget, math.MaxInt64); err == nil || !strings.Contains(err.Error(), "GOMEMLIMIT must be set") {
		t.Fatalf("got %v, want missing GOMEMLIMIT error", err)
	}
}
