package main

import (
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/risyadul/path/server/internal/clickhouse"
	"github.com/risyadul/path/server/internal/postgres"
	"github.com/risyadul/path/server/internal/s3"

	"github.com/jackc/pgx/v5"
)

type config struct {
	address            string
	clickHouseURL      *url.URL
	clickHouseUser     string
	clickHousePassword string
	postgres           *pgx.ConnConfig
	insecureCookies    bool
	trustedProxy       netip.Addr
	s3                 s3.Config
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

	insecureCookies, err := parseInsecureCookies(getenv("PATH_INSECURE_COOKIES"))
	if err != nil {
		return config{}, err
	}
	var trustedProxy netip.Addr
	if value := getenv("PATH_CADDY_IP"); value != "" {
		trustedProxy, err = netip.ParseAddr(value)
		if err != nil || !trustedProxy.Is4() {
			return config{}, fmt.Errorf("PATH_CADDY_IP must be an IPv4 address")
		}
	}

	objectStore, err := s3.LoadConfig(getenv)
	if err != nil {
		return config{}, err
	}

	return config{
		s3:                 objectStore,
		address:            ":" + port,
		clickHouseURL:      clickHouseURL,
		clickHouseUser:     user,
		clickHousePassword: password,
		postgres:           postgresConfig,
		insecureCookies:    insecureCookies,
		trustedProxy:       trustedProxy,
	}, nil
}

// parseInsecureCookies accepts 1 to drop the Secure cookie attribute for
// plain-HTTP localhost development. Production keeps the default.
func parseInsecureCookies(value string) (bool, error) {
	switch value {
	case "", "0":
		return false, nil
	case "1":
		return true, nil
	default:
		return false, fmt.Errorf("PATH_INSECURE_COOKIES must be 0 or 1")
	}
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
