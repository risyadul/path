package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/risyadul/path/server/internal/clickhouse"
	"github.com/risyadul/path/server/internal/postgres"
)

const postgresAPIRole = "path_api"

var clickHouseUserName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*$`)

type config struct {
	origin         *url.URL
	admin          string
	adminPassword  string
	ingestPassword string
	queryPassword  string
	collectorIP    netip.Addr
	apiIP          netip.Addr
	// parity is nil unless CLICKHOUSE_PARITY_PASSWORD is set.
	parity              *parityUser
	postgres            *pgx.ConnConfig
	postgresAPIPassword string
	collector           collectorConfig
	bootstrapAdmin      *bootstrapAdmin
}

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cfg, err := loadConfig(os.Args[1:], os.Getenv)
	if err == nil {
		err = run(ctx, cfg)
	}
	if err != nil {
		log.Printf("migrate: %v", err)
		os.Exit(1)
	}
}

func loadConfig(args []string, getenv func(string) string) (config, error) {
	if len(args) != 0 {
		return config{}, errors.New("migrate takes no arguments; configure it through environment variables")
	}
	origin, err := clickhouse.ParseOrigin(getenv("CLICKHOUSE_URL"))
	if err != nil {
		return config{}, err
	}
	admin := getenv("CLICKHOUSE_USER")
	adminPassword := getenv("CLICKHOUSE_PASSWORD")
	ingestPassword := getenv("CLICKHOUSE_INGEST_PASSWORD")
	queryPassword := getenv("CLICKHOUSE_QUERY_PASSWORD")
	if !clickHouseUserName.MatchString(admin) || admin == "default" || admin == "path_ingest" || admin == "path_query" || admin == parityUserName ||
		adminPassword == "" || ingestPassword == "" || queryPassword == "" ||
		adminPassword == ingestPassword || adminPassword == queryPassword || ingestPassword == queryPassword {
		return config{}, errors.New("ClickHouse requires a separate admin user and three distinct, nonempty passwords")
	}
	subnet, err := netip.ParsePrefix(getenv("PATH_NETWORK_SUBNET"))
	if err != nil || !subnet.Addr().Is4() || subnet != subnet.Masked() || subnet.Bits() < 1 || subnet.Bits() > 29 {
		return config{}, errors.New("PATH_NETWORK_SUBNET must be an IPv4 network with a /1 to /29 prefix")
	}
	collectorIP, err := serviceIP(getenv, "PATH_COLLECTOR_IP", subnet)
	if err != nil {
		return config{}, err
	}
	apiIP, err := serviceIP(getenv, "PATH_API_IP", subnet)
	if err != nil {
		return config{}, err
	}
	migrateIP, err := serviceIP(getenv, "PATH_MIGRATE_IP", subnet)
	if err != nil {
		return config{}, err
	}
	if collectorIP == apiIP || collectorIP == migrateIP || apiIP == migrateIP {
		return config{}, errors.New("ClickHouse client IPs must be distinct")
	}
	parity, err := loadParityUser(getenv, subnet, []string{adminPassword, ingestPassword, queryPassword},
		[]netip.Addr{collectorIP, apiIP, migrateIP})
	if err != nil {
		return config{}, err
	}

	pgConfig, err := postgres.Config(getenv)
	if err != nil {
		return config{}, err
	}
	apiPassword := getenv("POSTGRES_API_PASSWORD")
	if pgConfig.User == postgresAPIRole || apiPassword == "" || apiPassword == pgConfig.Password {
		return config{}, errors.New("POSTGRES_API_PASSWORD must be nonempty and distinct from the Postgres admin password; path_api is reserved")
	}
	if pgConfig.User == postgresCollectorRole {
		return config{}, errors.New("path_collector is reserved for the collector")
	}
	collector, err := loadCollectorConfig(getenv, pgConfig.Password, apiPassword)
	if err != nil {
		return config{}, err
	}
	bootstrap, err := loadBootstrapAdmin(getenv)
	if err != nil {
		return config{}, err
	}
	return config{
		origin:              origin,
		admin:               admin,
		adminPassword:       adminPassword,
		ingestPassword:      ingestPassword,
		queryPassword:       queryPassword,
		collectorIP:         collectorIP,
		apiIP:               apiIP,
		parity:              parity,
		postgres:            pgConfig,
		postgresAPIPassword: apiPassword,
		collector:           collector,
		bootstrapAdmin:      bootstrap,
	}, nil
}

func serviceIP(getenv func(string) string, key string, subnet netip.Prefix) (netip.Addr, error) {
	ip, err := netip.ParseAddr(getenv(key))
	if err != nil || !subnet.Contains(ip) || !subnet.Contains(ip.Next()) ||
		ip == subnet.Addr() || ip == subnet.Addr().Next() {
		return netip.Addr{}, fmt.Errorf("%s must be a usable IPv4 address in PATH_NETWORK_SUBNET, excluding its gateway", key)
	}
	return ip, nil
}

func run(ctx context.Context, cfg config) error {
	pgMigrations, err := loadMigrations("/migrations/postgres")
	if err != nil {
		return fmt.Errorf("Postgres: %w", err)
	}
	chMigrations, err := loadMigrations("/migrations/clickhouse")
	if err != nil {
		return fmt.Errorf("ClickHouse: %w", err)
	}

	pg, err := pgx.ConnectConfig(ctx, cfg.postgres)
	if err != nil {
		return fmt.Errorf("connect to Postgres: %w", err)
	}
	defer pg.Close(context.Background())

	// Serialize the one-shot runner across both databases. Closing the session releases the lock.
	if _, err := pg.Exec(ctx, "SELECT pg_advisory_lock(5456271441216322183)"); err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}
	ch := clickhouse.NewClient(cfg.origin, cfg.admin, cfg.adminPassword)
	defer ch.Close()
	if err := prepareClickHouseLedger(ctx, ch, chMigrations); err != nil {
		return fmt.Errorf("ClickHouse: %w", err)
	}
	if err := migratePostgres(ctx, pg, cfg.postgresAPIPassword, cfg.bootstrapAdmin, pgMigrations); err != nil {
		return fmt.Errorf("Postgres: %w", err)
	}
	if err := setupCollector(ctx, pg, cfg.collector); err != nil {
		return fmt.Errorf("Postgres: %w", err)
	}
	// Run again after the bootstrap project exists so the admin owns it on the first run too.
	if err := grantBootstrapAdmin(ctx, pg, cfg.bootstrapAdmin); err != nil {
		return fmt.Errorf("Postgres: %w", err)
	}
	if err := migrateClickHouse(ctx, ch, chMigrations); err != nil {
		return fmt.Errorf("ClickHouse: %w", err)
	}
	if err := provisionClickHouseUser(ctx, ch, "path_ingest", cfg.ingestPassword, cfg.collectorIP,
		// The collector reads a session's stored chunks before writing a replay chunk.
		[]string{"INSERT ON path.*", "SELECT ON path.replay_index"}, ""); err != nil {
		return err
	}
	if err := provisionClickHouseUser(ctx, ch, "path_query", cfg.queryPassword, cfg.apiIP, []string{"SELECT ON path.*"}, " SETTINGS PROFILE 'path_query_limits'"); err != nil {
		return err
	}
	return provisionParityUser(ctx, ch, cfg.parity)
}
