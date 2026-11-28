package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/risyadul/path/server/internal/clickhouse"
	"github.com/risyadul/path/server/internal/postgres"

	"github.com/jackc/pgx/v5"
)

type config struct {
	address            string
	clickHouseURL      *url.URL
	clickHouseUser     string
	clickHousePassword string
	postgres           *pgx.ConnConfig
}

func loadConfig(getenv func(string) string) (config, error) {
	port, err := parsePort(getenv("PORT"), "8080")
	if err != nil {
		return config{}, fmt.Errorf("PORT: %w", err)
	}

	clickHouseURL, err := clickhouse.ParseOrigin(getenv("CLICKHOUSE_URL"))
	if err != nil {
		return config{}, err
	}
	user := getenv("CLICKHOUSE_USER")
	password := getenv("CLICKHOUSE_PASSWORD")
	if strings.TrimSpace(user) == "" || password == "" {
		return config{}, fmt.Errorf("CLICKHOUSE_USER and CLICKHOUSE_PASSWORD are required")
	}

	postgresConfig, err := postgres.Config(getenv)
	if err != nil {
		return config{}, err
	}

	return config{
		address:            ":" + port,
		clickHouseURL:      clickHouseURL,
		clickHouseUser:     user,
		clickHousePassword: password,
		postgres:           postgresConfig,
	}, nil
}

func parsePort(value, fallback string) (string, error) {
	if value == "" {
		value = fallback
	}
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil || port == 0 {
		return "", fmt.Errorf("must be a port between 1 and 65535")
	}
	return strconv.FormatUint(port, 10), nil
}
