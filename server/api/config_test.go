package main

import (
	"strings"
	"testing"
)

func TestLoadConfig(t *testing.T) {
	const password = "fake@pg:/?#password"
	tests := []struct {
		name    string
		key     string
		value   string
		wantErr string
	}{
		{name: "defaults"},
		{"local Postgres SSL mode", "POSTGRES_SSLMODE", "disable", ""},
		{"invalid listen port", "PORT", "0", "PORT"},
		{"ClickHouse URL with credentials", "CLICKHOUSE_URL", "http://user:fake-pass@clickhouse", "CLICKHOUSE_URL"},
		{"missing ClickHouse password", "CLICKHOUSE_PASSWORD", "", "CLICKHOUSE_PASSWORD"},
		{"missing Postgres host", "POSTGRES_HOST", "", "POSTGRES_HOST"},
		{"missing Postgres database", "POSTGRES_DB", "", "POSTGRES_DB"},
		{"missing Postgres user", "POSTGRES_USER", "", "POSTGRES_USER"},
		{"missing Postgres password", "POSTGRES_PASSWORD", "", "POSTGRES_PASSWORD"},
		{"invalid Postgres port", "POSTGRES_PORT", "65536", "POSTGRES_PORT"},
		{"invalid Postgres SSL mode", "POSTGRES_SSLMODE", "unknown", "invalid Postgres configuration"},
		{"insecure cookies for localhost", "PATH_INSECURE_COOKIES", "1", ""},
		{"invalid insecure cookie flag", "PATH_INSECURE_COOKIES", "yes", "PATH_INSECURE_COOKIES"},
		{"trusted proxy", "PATH_CADDY_IP", "172.31.242.13", ""},
		{"invalid trusted proxy", "PATH_CADDY_IP", "caddy", "PATH_CADDY_IP"},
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
				"POSTGRES_USER":       "pg_test",
				"POSTGRES_PASSWORD":   password,
				"PATH_S3_ENDPOINT":    "http://seaweedfs:8333",
				"PATH_S3_BUCKET":      "path-replay",
				"PATH_S3_ACCESS_KEY":  "fake-access",
				"PATH_S3_SECRET_KEY":  "fake-s3-secret",
			}
			env[test.key] = test.value
			cfg, err := loadConfig(func(key string) string { return env[key] })
			if test.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErr) || strings.Contains(err.Error(), password) ||
					strings.Contains(err.Error(), "fake-pass") {
					t.Fatalf("want redacted %s validation error, got %v", test.wantErr, err)
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}
			if cfg.address != ":8080" || cfg.postgres.Database != "path" || cfg.postgres.Port != 5432 ||
				cfg.postgres.Host != "postgres" || cfg.postgres.User != "pg_test" || cfg.postgres.Password != password {
				t.Fatal("unexpected defaults or Postgres connection settings")
			}
			if (cfg.postgres.TLSConfig == nil) != (test.value == "disable") {
				t.Fatal("unexpected Postgres TLS setting")
			}
			if cfg.insecureCookies != (test.key == "PATH_INSECURE_COOKIES") || cfg.trustedProxy.IsValid() != (test.key == "PATH_CADDY_IP") {
				t.Fatal("unexpected cookie or proxy setting")
			}
		})
	}
}
