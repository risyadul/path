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
		{"missing keys", "PATH_WRITE_KEYS", "", "PATH_WRITE_KEYS"},
		{"minimum key length", "PATH_WRITE_KEYS", "abcdefghijklmnopqrstuvwxyz012345," + testKey2, ""},
		{"blank key", "PATH_WRITE_KEYS", testKey + ",," + testKey2, "PATH_WRITE_KEYS"},
		{"short key", "PATH_WRITE_KEYS", "abcdefghijklmnopqrstuvwxyz01234", "PATH_WRITE_KEYS"},
		{"duplicate key", "PATH_WRITE_KEYS", testKey + ", " + testKey, "PATH_WRITE_KEYS"},
		{"custom decode budget", "PATH_BATCH_DECODE_BUDGET_BYTES", "29999999", ""},
		{"decode budget below largest gzip reservation", "PATH_BATCH_DECODE_BUDGET_BYTES", "26249999", "PATH_BATCH_DECODE_BUDGET_BYTES"},
		{"custom per-IP cap", "PATH_BATCH_MAX_IN_FLIGHT_PER_IP", "7", ""},
		{"zero per-IP cap", "PATH_BATCH_MAX_IN_FLIGHT_PER_IP", "0", "PATH_BATCH_MAX_IN_FLIGHT_PER_IP"},
		{"custom trusted proxy", "PATH_CADDY_IP", "172.31.242.13", ""},
		{"invalid trusted proxy", "PATH_CADDY_IP", "0.0.0.0/0", "PATH_CADDY_IP"},
		{"malformed decode budget", "PATH_BATCH_DECODE_BUDGET_BYTES", "-1", "PATH_BATCH_DECODE_BUDGET_BYTES"},
		{"invalid token", "PATH_WRITE_KEYS", testKey + " would leak key", "PATH_WRITE_KEYS"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			env := map[string]string{
				"CLICKHOUSE_URL":      "http://clickhouse:8123",
				"CLICKHOUSE_USER":     "path_test",
				"CLICKHOUSE_PASSWORD": "fake-clickhouse-password",
				"PATH_WRITE_KEYS":     testKey + ", " + testKey2,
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
				wantBudget = 29_999_999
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
			if cfg.perIPLimit != wantLimit || cfg.trustedProxy.String() != wantProxy {
				t.Fatalf("got per-IP limit %d and trusted proxy %v, want %d and %s", cfg.perIPLimit, cfg.trustedProxy, wantLimit, wantProxy)
			}
			if cfg.address != wantAddress || len(cfg.writeKeys) != 2 ||
				!authorized([]string{"Bearer " + testKey2}, cfg.writeKeys) {
				t.Fatalf("unexpected address or keys for valid config")
			}
		})
	}
}

func TestValidateBatchMemory(t *testing.T) {
	if err := validateBatchMemory(80_000_000, 320_000_000); err != nil {
		t.Fatal(err)
	}
	if err := validateBatchMemory(80_000_000, 319_999_999); err == nil {
		t.Fatal("accepted a budget above one quarter of the Go memory limit")
	}
}

func TestValidateBatchMemoryRequiresFiniteLimit(t *testing.T) {
	if err := validateBatchMemory(defaultBatchBudget, math.MaxInt64); err == nil || !strings.Contains(err.Error(), "GOMEMLIMIT must be set") {
		t.Fatalf("got %v, want missing GOMEMLIMIT error", err)
	}
}
