package main

import (
	"strings"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		key     string
		value   string
		wantErr string
	}{
		{name: "valid"},
		{name: "positional argument", args: []string{"unexpected"}, wantErr: "takes no arguments"},
		{name: "unknown flag", args: []string{"--force"}, wantErr: "takes no arguments"},
		{name: "invalid ClickHouse username", key: "CLICKHOUSE_USER", value: "bad<name", wantErr: "separate admin"},
		{name: "unrestricted ClickHouse default", key: "CLICKHOUSE_USER", value: "default", wantErr: "separate admin"},
		{name: "duplicate ClickHouse password", key: "CLICKHOUSE_INGEST_PASSWORD", value: "clickhouse-admin-test", wantErr: "distinct"},
		{name: "invalid subnet", key: "PATH_NETWORK_SUBNET", value: "172.31.242.10/24", wantErr: "PATH_NETWORK_SUBNET"},
		{name: "gateway", key: "PATH_COLLECTOR_IP", value: "172.31.242.1", wantErr: "PATH_COLLECTOR_IP"},
		{name: "broadcast", key: "PATH_API_IP", value: "172.31.242.255", wantErr: "PATH_API_IP"},
		{name: "outside network", key: "PATH_MIGRATE_IP", value: "172.31.243.12", wantErr: "PATH_MIGRATE_IP"},
		{name: "duplicate IP", key: "PATH_MIGRATE_IP", value: "172.31.242.10", wantErr: "must be distinct"},
		{name: "missing API password", key: "POSTGRES_API_PASSWORD", wantErr: "POSTGRES_API_PASSWORD"},
		{name: "duplicate Postgres password", key: "POSTGRES_API_PASSWORD", value: "postgres-admin-test", wantErr: "POSTGRES_API_PASSWORD"},
		{name: "reserved Postgres user", key: "POSTGRES_USER", value: "path_api", wantErr: "path_api is reserved"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{
				"CLICKHOUSE_URL":             "http://clickhouse:8123",
				"CLICKHOUSE_USER":            "path_ch_admin",
				"CLICKHOUSE_PASSWORD":        "clickhouse-admin-test",
				"CLICKHOUSE_INGEST_PASSWORD": "clickhouse-ingest-test",
				"CLICKHOUSE_QUERY_PASSWORD":  "clickhouse-query-test",
				"PATH_NETWORK_SUBNET":        "172.31.242.0/24",
				"PATH_COLLECTOR_IP":          "172.31.242.10",
				"PATH_API_IP":                "172.31.242.11",
				"PATH_MIGRATE_IP":            "172.31.242.12",
				"POSTGRES_HOST":              "postgres",
				"POSTGRES_DB":                "path",
				"POSTGRES_USER":              "path_pg_admin",
				"POSTGRES_PASSWORD":          "postgres-admin-test",
				"POSTGRES_API_PASSWORD":      "postgres-api-test",
			}
			if tt.key != "" {
				env[tt.key] = tt.value
			}
			cfg, err := loadConfig(tt.args, func(key string) string { return env[key] })
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("got %v, want error containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if cfg.collectorIP.String() != env["PATH_COLLECTOR_IP"] || cfg.apiIP.String() != env["PATH_API_IP"] ||
				cfg.postgres.User != env["POSTGRES_USER"] || cfg.postgresAPIPassword != env["POSTGRES_API_PASSWORD"] {
				t.Fatal("migration config did not preserve service endpoints and credentials")
			}
		})
	}
}
