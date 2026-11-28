package main

import (
	"crypto/sha256"
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/risyadul/path/server/internal/clickhouse"
)

const (
	defaultBatchBudget = 8 * maxBatchBytes
	minBatchBudget     = (maxBatchBytes + maxGzipBytes) * 5 / 4
	defaultIPLimit     = 64
)

var bearerToken = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

type config struct {
	address            string
	clickHouseURL      *url.URL
	clickHouseUser     string
	clickHousePassword string
	writeKeys          [][sha256.Size]byte
	batchBudget        int64
	trustedProxy       netip.Addr
	perIPLimit         int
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

	var writeKeys [][sha256.Size]byte
	seen := make(map[[sha256.Size]byte]struct{})
	for _, value := range strings.Split(getenv("PATH_WRITE_KEYS"), ",") {
		key := strings.TrimSpace(value)
		if len(key) < 32 || !bearerToken.MatchString(key) {
			return config{}, fmt.Errorf("PATH_WRITE_KEYS must contain comma-separated Bearer tokens of at least 32 characters")
		}
		digest := sha256.Sum256([]byte(key))
		if _, duplicate := seen[digest]; duplicate {
			return config{}, fmt.Errorf("PATH_WRITE_KEYS contains a duplicate token")
		}
		seen[digest] = struct{}{}
		writeKeys = append(writeKeys, digest)
	}

	return config{
		address:            ":" + port,
		clickHouseURL:      clickHouseURL,
		clickHouseUser:     user,
		clickHousePassword: password,
		writeKeys:          writeKeys,
		batchBudget:        batchBudget,
		trustedProxy:       trustedProxy,
		perIPLimit:         perIPLimit,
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
	if budget > memoryLimit/4 {
		return fmt.Errorf("PATH_BATCH_DECODE_BUDGET_BYTES must be at most one quarter of GOMEMLIMIT")
	}
	return nil
}
