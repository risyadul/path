package main

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/risyadul/path/server/internal/clickhouse"
)

// parityUserName is the ClickHouse account of the optional parity job
// (server/parity). It reads events and writes parity_daily, nothing else.
const parityUserName = "path_parity"

var parityGrants = []string{"SELECT ON path.events", "INSERT ON path.parity_daily"}

type parityUser struct {
	password string
	ip       netip.Addr
}

// loadParityUser reads CLICKHOUSE_PARITY_PASSWORD and PATH_PARITY_IP. Both are
// optional: without a password the parity account is removed.
func loadParityUser(getenv func(string) string, subnet netip.Prefix, otherPasswords []string, otherIPs []netip.Addr) (*parityUser, error) {
	password := getenv("CLICKHOUSE_PARITY_PASSWORD")
	if password == "" {
		return nil, nil
	}
	for _, other := range otherPasswords {
		if password == other {
			return nil, errors.New("CLICKHOUSE_PARITY_PASSWORD must differ from the other ClickHouse passwords")
		}
	}
	ip, err := serviceIP(getenv, "PATH_PARITY_IP", subnet)
	if err != nil {
		return nil, err
	}
	for _, other := range otherIPs {
		if ip == other {
			return nil, errors.New("PATH_PARITY_IP must differ from the other ClickHouse client IPs")
		}
	}
	return &parityUser{password: password, ip: ip}, nil
}

func provisionParityUser(ctx context.Context, client *clickhouse.Client, user *parityUser) error {
	if user == nil {
		if _, err := client.Query(ctx, "DROP USER IF EXISTS "+parityUserName); err != nil {
			return fmt.Errorf("remove ClickHouse user %s: %w", parityUserName, err)
		}
		return nil
	}
	return provisionClickHouseUser(ctx, client, parityUserName, user.password, user.ip, parityGrants, " SETTINGS PROFILE 'path_parity_limits'")
}
