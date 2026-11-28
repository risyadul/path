package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/risyadul/path/server/internal/clickhouse"
)

type migration struct {
	version int
	name    string
	sql     string
	sha256  string
}

var migrationName = regexp.MustCompile(`^([0-9]{4})_[a-z0-9_]+\.sql$`)

func loadMigrations(dir string) ([]migration, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var migrations []migration
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".sql") {
			continue
		}
		match := migrationName.FindStringSubmatch(file.Name())
		if match == nil {
			return nil, fmt.Errorf("invalid migration filename %s", file.Name())
		}
		version, _ := strconv.Atoi(match[1])
		if version != len(migrations)+1 {
			return nil, fmt.Errorf("expected migration version %04d, got %s", len(migrations)+1, file.Name())
		}
		contents, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			return nil, err
		}
		migrations = append(migrations, migration{version, file.Name(), string(contents), fmt.Sprintf("%x", sha256.Sum256(contents))})
	}
	if len(migrations) == 0 {
		return nil, errors.New("no migrations found")
	}
	return migrations, nil
}

func checkLedgerVersion(migrations []migration, highestApplied int64) error {
	highestFile := migrations[len(migrations)-1].version
	if highestApplied > int64(highestFile) {
		return fmt.Errorf("migration ledger is ahead: applied version %04d exceeds highest file version %04d", highestApplied, highestFile)
	}
	return nil
}

func checkChecksum(m migration, stored string) error {
	if stored == "" {
		return fmt.Errorf("%s is already applied but has no recorded SHA-256; verify the original migration before repairing the ledger", m.name)
	}
	if stored != m.sha256 {
		return fmt.Errorf("%s SHA-256 mismatch: recorded %s, file %s", m.name, stored, m.sha256)
	}
	return nil
}

func splitStatements(sql string) ([]string, error) {
	var statements []string
	lines := strings.Split(sql, "\n")
	start := 0
	for i, line := range lines {
		if strings.TrimSpace(line) != "-- path:statement" {
			continue
		}
		statement := strings.TrimSpace(strings.Join(lines[start:i], "\n"))
		if statement == "" {
			return nil, fmt.Errorf("empty statement at line %d", i+1)
		}
		statements = append(statements, statement)
		start = i + 1
	}
	statement := strings.TrimSpace(strings.Join(lines[start:], "\n"))
	if statement == "" {
		return nil, errors.New("empty final statement")
	}
	return append(statements, statement), nil
}

func migratePostgres(ctx context.Context, conn *pgx.Conn, apiPassword string, admin *bootstrapAdmin, migrations []migration) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS public.path_schema_migrations (
		version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now(), sha256 text NOT NULL
	)`); err != nil {
		return err
	}
	var highestApplied int64
	if err := tx.QueryRow(ctx, "SELECT coalesce(max(version), 0) FROM public.path_schema_migrations").Scan(&highestApplied); err != nil {
		return err
	}
	if err := checkLedgerVersion(migrations, highestApplied); err != nil {
		return err
	}
	// Existing ledgers without checksums must be verified manually before reuse.
	if _, err := tx.Exec(ctx, "ALTER TABLE public.path_schema_migrations ADD COLUMN IF NOT EXISTS sha256 text"); err != nil {
		return err
	}
	var appliedMigrations []string
	for _, m := range migrations {
		var checksum string
		err := tx.QueryRow(ctx, "SELECT coalesce(sha256, '') FROM public.path_schema_migrations WHERE version = $1", m.version).Scan(&checksum)
		switch {
		case err == nil:
			if err := checkChecksum(m, checksum); err != nil {
				return err
			}
			continue
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if _, err := tx.Exec(ctx, m.sql); err != nil {
			return fmt.Errorf("%s: %w", m.name, err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO public.path_schema_migrations (version, sha256) VALUES ($1, $2)", m.version, m.sha256); err != nil {
			return err
		}
		appliedMigrations = append(appliedMigrations, m.name)
	}
	if _, err := tx.Exec(ctx, "ALTER TABLE public.path_schema_migrations ALTER COLUMN sha256 SET NOT NULL"); err != nil {
		return err
	}
	if err := ensureBootstrapAdmin(ctx, tx, admin); err != nil {
		return err
	}
	if err := provisionPostgresRole(ctx, tx, conn.Config().Database, apiPassword); err != nil {
		return fmt.Errorf("configure Postgres role %s: %w", postgresAPIRole, err)
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	for _, name := range appliedMigrations {
		log.Printf("applied Postgres migration %s", name)
	}
	return nil
}

func prepareClickHouseLedger(ctx context.Context, client *clickhouse.Client, migrations []migration) error {
	if _, err := client.Query(ctx, "CREATE DATABASE IF NOT EXISTS path_migrations"); err != nil {
		return err
	}
	if _, err := client.Query(ctx, `CREATE TABLE IF NOT EXISTS path_migrations.versions (
		version UInt32, applied_at DateTime DEFAULT now(), sha256 String
	) ENGINE = ReplacingMergeTree ORDER BY version`); err != nil {
		return err
	}
	result, err := client.Query(ctx, "SELECT coalesce(maxOrNull(version), 0) FROM path_migrations.versions")
	if err != nil {
		return err
	}
	highestApplied, err := strconv.ParseInt(strings.TrimSpace(result), 10, 64)
	if err != nil {
		return fmt.Errorf("read highest applied migration version: %w", err)
	}
	return checkLedgerVersion(migrations, highestApplied)
}

func migrateClickHouse(ctx context.Context, client *clickhouse.Client, migrations []migration) error {
	if _, err := client.Query(ctx, "ALTER TABLE path_migrations.versions ADD COLUMN IF NOT EXISTS sha256 String"); err != nil {
		return err
	}
	var pending []migration
	for _, m := range migrations {
		result, err := client.Query(ctx, fmt.Sprintf("SELECT DISTINCT sha256 FROM path_migrations.versions WHERE version = %d", m.version))
		if err != nil {
			return err
		}
		if result == "" {
			pending = append(pending, m)
			continue
		}
		for _, checksum := range strings.Split(strings.TrimSuffix(result, "\n"), "\n") {
			if err := checkChecksum(m, checksum); err != nil {
				return err
			}
		}
	}
	for _, m := range pending {
		statements, err := splitStatements(m.sql)
		if err != nil {
			return fmt.Errorf("%s: %w", m.name, err)
		}
		// ClickHouse commits DDL separately. Statements must be safe to replay.
		for index, statement := range statements {
			if _, err := client.Query(ctx, statement); err != nil {
				return fmt.Errorf("%s statement %d: %w", m.name, index+1, err)
			}
		}
		if _, err := client.Query(ctx, fmt.Sprintf("INSERT INTO path_migrations.versions (version, sha256) VALUES (%d, '%s')", m.version, m.sha256)); err != nil {
			return err
		}
		log.Printf("applied ClickHouse migration %s", m.name)
	}
	return nil
}
