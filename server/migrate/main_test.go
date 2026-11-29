package main

import (
	"net/netip"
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
		{name: "reserved collector user", key: "POSTGRES_USER", value: "path_collector", wantErr: "path_collector is reserved"},
		{name: "missing collector password", key: "POSTGRES_COLLECTOR_PASSWORD", wantErr: "POSTGRES_COLLECTOR_PASSWORD"},
		{name: "collector reuses API password", key: "POSTGRES_COLLECTOR_PASSWORD", value: "postgres-api-test", wantErr: "must differ"},
		{name: "collector reuses admin password", key: "POSTGRES_COLLECTOR_PASSWORD", value: "postgres-admin-test", wantErr: "must differ"},
		{name: "parity user as admin", key: "CLICKHOUSE_USER", value: "path_parity", wantErr: "separate admin"},
		{name: "parity reuses query password", key: "CLICKHOUSE_PARITY_PASSWORD", value: "clickhouse-query-test", wantErr: "CLICKHOUSE_PARITY_PASSWORD"},
		{name: "parity IP outside network", key: "PATH_PARITY_IP", value: "172.31.243.15", wantErr: "PATH_PARITY_IP"},
		{name: "parity IP reused", key: "PATH_PARITY_IP", value: "172.31.242.11", wantErr: "PATH_PARITY_IP must differ"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{
				"CLICKHOUSE_URL":              "http://clickhouse:8123",
				"CLICKHOUSE_USER":             "path_ch_admin",
				"CLICKHOUSE_PASSWORD":         "clickhouse-admin-test",
				"CLICKHOUSE_INGEST_PASSWORD":  "clickhouse-ingest-test",
				"CLICKHOUSE_QUERY_PASSWORD":   "clickhouse-query-test",
				"PATH_NETWORK_SUBNET":         "172.31.242.0/24",
				"PATH_COLLECTOR_IP":           "172.31.242.10",
				"PATH_API_IP":                 "172.31.242.11",
				"PATH_MIGRATE_IP":             "172.31.242.12",
				"POSTGRES_HOST":               "postgres",
				"POSTGRES_DB":                 "path",
				"POSTGRES_USER":               "path_pg_admin",
				"POSTGRES_PASSWORD":           "postgres-admin-test",
				"POSTGRES_API_PASSWORD":       "postgres-api-test",
				"POSTGRES_COLLECTOR_PASSWORD": "postgres-collector-test",
				"CLICKHOUSE_PARITY_PASSWORD":  "clickhouse-parity-test",
				"PATH_PARITY_IP":              "172.31.242.15",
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
				cfg.postgres.User != env["POSTGRES_USER"] || cfg.postgresAPIPassword != env["POSTGRES_API_PASSWORD"] ||
				cfg.collector.password != env["POSTGRES_COLLECTOR_PASSWORD"] || cfg.collector.bootstrap != nil ||
				cfg.parity == nil || cfg.parity.password != env["CLICKHOUSE_PARITY_PASSWORD"] || cfg.parity.ip.String() != env["PATH_PARITY_IP"] {
				t.Fatal("migration config did not preserve service endpoints and credentials")
			}
		})
	}
}

func TestLoadParityUserIsOptional(t *testing.T) {
	env := map[string]string{"PATH_PARITY_IP": "not an address"}
	user, err := loadParityUser(func(key string) string { return env[key] }, netip.MustParsePrefix("172.31.242.0/24"), nil, nil)
	if err != nil || user != nil {
		t.Fatalf("without a password got %+v, %v; want no parity user", user, err)
	}
}

func TestLoadBootstrapProject(t *testing.T) {
	const key = "path-fake-bootstrap-write-key-0123456789"
	const id = "0B9B7A46-8F0F-4F4E-9D3E-2F4C51B2B8A1"
	tests := []struct {
		name          string
		env           map[string]string
		wantErr       string
		wantName      string
		wantBootstrap bool
	}{
		{name: "unset"},
		{name: "default name", env: map[string]string{"PATH_BOOTSTRAP_PROJECT_ID": id, "PATH_BOOTSTRAP_WRITE_KEY": key}, wantName: defaultProjectName, wantBootstrap: true},
		{name: "custom name", env: map[string]string{"PATH_BOOTSTRAP_PROJECT_ID": id, "PATH_BOOTSTRAP_PROJECT_NAME": "Demo", "PATH_BOOTSTRAP_WRITE_KEY": key}, wantName: "Demo", wantBootstrap: true},
		{name: "key without ID", env: map[string]string{"PATH_BOOTSTRAP_WRITE_KEY": key}, wantErr: "together"},
		{name: "name only", env: map[string]string{"PATH_BOOTSTRAP_PROJECT_NAME": "Demo"}, wantErr: "together"},
		{name: "invalid ID", env: map[string]string{"PATH_BOOTSTRAP_PROJECT_ID": "project-1", "PATH_BOOTSTRAP_WRITE_KEY": key}, wantErr: "UUID"},
		{name: "short key", env: map[string]string{"PATH_BOOTSTRAP_PROJECT_ID": id, "PATH_BOOTSTRAP_WRITE_KEY": "short"}, wantErr: "PATH_BOOTSTRAP_WRITE_KEY"},
		{name: "key with spaces", env: map[string]string{"PATH_BOOTSTRAP_PROJECT_ID": id, "PATH_BOOTSTRAP_WRITE_KEY": key + " leaked"}, wantErr: "PATH_BOOTSTRAP_WRITE_KEY"},
		{name: "long name", env: map[string]string{"PATH_BOOTSTRAP_PROJECT_ID": id, "PATH_BOOTSTRAP_PROJECT_NAME": strings.Repeat("n", 256), "PATH_BOOTSTRAP_WRITE_KEY": key}, wantErr: "NAME"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			project, err := loadBootstrapProject(func(name string) string { return tt.env[name] })
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || strings.Contains(err.Error(), key) {
					t.Fatalf("got %v, want redacted error containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || (project != nil) != tt.wantBootstrap {
				t.Fatalf("got %+v, %v", project, err)
			}
			if project != nil && (project.name != tt.wantName || project.id != strings.ToLower(id) || project.key != key) {
				t.Fatalf("unexpected project %+v", project)
			}
		})
	}
}
