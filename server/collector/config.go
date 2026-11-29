package main

import (
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/risyadul/path/server/internal/clickhouse"
	"github.com/risyadul/path/server/internal/postgres"
	"github.com/risyadul/path/server/internal/s3"
)

const (
	// Every client share (budget / clientBudgetDivisor) must hold the charge
	// for one maximum batch, so an over-limit batch gets a deterministic 413
	// instead of a 429 loop.
	minBatchBudget     = clientBudgetDivisor * heapBytesPerDecodedByte * maxBatchBytes
	defaultBatchBudget = minBatchBudget
	defaultIPLimit     = 64
	// The budget charges live heap, which leaves half of GOMEMLIMIT for the
	// rest of the process.
	gomemlimitBudgetDivisor = 2
)

var bearerToken = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

type config struct {
	address            string
	clickHouseURL      *url.URL
	clickHouseUser     string
	clickHousePassword string
	postgres           *pgx.ConnConfig
	batchBudget        int64
	trustedProxy       netip.Addr
	perIPLimit         int
	maxInserts         int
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

	batchBudget := int64(defaultBatchBudget)
	if value := getenv("PATH_BATCH_DECODE_BUDGET_BYTES"); value != "" {
		batchBudget, err = strconv.ParseInt(value, 10, 64)
		if err != nil || batchBudget < minBatchBudget {
			return config{}, fmt.Errorf("PATH_BATCH_DECODE_BUDGET_BYTES must be an integer of at least %d", minBatchBudget)
		}
	}

	var trustedProxy netip.Addr
	if value := getenv("PATH_CADDY_IP"); value != "" {
		trustedProxy, err = netip.ParseAddr(value)
		if err != nil || !trustedProxy.Is4() {
			return config{}, fmt.Errorf("PATH_CADDY_IP must be an IPv4 address")
		}
	}

	perIPLimit := defaultIPLimit
	if value := getenv("PATH_BATCH_MAX_IN_FLIGHT_PER_IP"); value != "" {
		perIPLimit, err = strconv.Atoi(value)
		if err != nil || perIPLimit < 1 {
			return config{}, fmt.Errorf("PATH_BATCH_MAX_IN_FLIGHT_PER_IP must be a positive integer")
		}
	}

	maxInserts := defaultMaxInserts
	if value := getenv("PATH_CLICKHOUSE_MAX_INSERTS"); value != "" {
		maxInserts, err = strconv.Atoi(value)
		if err != nil || maxInserts < 1 || maxInserts > maxMaxInserts {
			return config{}, fmt.Errorf("PATH_CLICKHOUSE_MAX_INSERTS must be an integer from 1 to %d", maxMaxInserts)
		}
	}

	pgConfig, err := postgres.Config(getenv)
	if err != nil {
		return config{}, err
	}
	objectStore, err := s3.LoadConfig(getenv)
	if err != nil {
		return config{}, err
	}

	return config{
		address:            ":" + port,
		clickHouseURL:      clickHouseURL,
		clickHouseUser:     user,
		clickHousePassword: password,
		postgres:           pgConfig,
		batchBudget:        batchBudget,
		trustedProxy:       trustedProxy,
		perIPLimit:         perIPLimit,
		maxInserts:         maxInserts,
		s3:                 objectStore,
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

func validateBatchMemory(budget, memoryLimit int64) error {
	if memoryLimit == math.MaxInt64 {
		return fmt.Errorf("GOMEMLIMIT must be set to a finite memory limit")
	}
	if budget > memoryLimit/gomemlimitBudgetDivisor {
		return fmt.Errorf("PATH_BATCH_DECODE_BUDGET_BYTES must be at most half of GOMEMLIMIT")
	}
	return nil
}
