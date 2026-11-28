package postgres

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

func Config(getenv func(string) string) (*pgx.ConnConfig, error) {
	host := getenv("POSTGRES_HOST")
	database := getenv("POSTGRES_DB")
	user := getenv("POSTGRES_USER")
	password := getenv("POSTGRES_PASSWORD")
	if strings.TrimSpace(host) == "" || strings.TrimSpace(database) == "" ||
		strings.TrimSpace(user) == "" || password == "" {
		return nil, fmt.Errorf("POSTGRES_HOST, POSTGRES_DB, POSTGRES_USER and POSTGRES_PASSWORD are required")
	}

	port := getenv("POSTGRES_PORT")
	if port == "" {
		port = "5432"
	}
	portNumber, err := strconv.ParseUint(port, 10, 16)
	if err != nil || portNumber == 0 {
		return nil, fmt.Errorf("POSTGRES_PORT must be a port between 1 and 65535")
	}

	sslMode := getenv("POSTGRES_SSLMODE")
	if sslMode == "" {
		sslMode = "verify-full"
	}
	dsn := url.URL{
		Scheme:   "postgres",
		Host:     net.JoinHostPort(host, port),
		User:     url.UserPassword(user, password),
		RawQuery: url.Values{"dbname": {database}, "sslmode": {sslMode}}.Encode(),
	}
	cfg, err := pgx.ParseConfig(dsn.String())
	if err != nil {
		return nil, fmt.Errorf("invalid Postgres configuration")
	}
	return cfg, nil
}
