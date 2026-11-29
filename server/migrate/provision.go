package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"

	"github.com/jackc/pgx/v5"
	"github.com/risyadul/path/server/internal/clickhouse"
)

func provisionPostgresRole(ctx context.Context, tx pgx.Tx, database, password string) error {
	if _, err := tx.Exec(ctx, `DO $$
	BEGIN
		IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'path_api') THEN
			CREATE ROLE path_api;
		END IF;
	END $$`); err != nil {
		return err
	}

	var literal string
	if err := tx.QueryRow(ctx, "SELECT quote_literal($1::text)", password).Scan(&literal); err != nil {
		return errors.New("could not quote the API password")
	}
	if _, err := tx.Exec(ctx, "SET LOCAL password_encryption = 'scram-sha-256'"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "ALTER ROLE path_api LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS PASSWORD "+literal); err != nil {
		return errors.New("could not set API role attributes and password")
	}

	db := pgx.Identifier{database}.Sanitize()
	queries := []string{
		"REVOKE ALL ON DATABASE " + db + " FROM path_api",
		"REVOKE CREATE, TEMPORARY ON DATABASE " + db + " FROM PUBLIC",
		"GRANT CONNECT ON DATABASE " + db + " TO path_api",
		"REVOKE CREATE ON SCHEMA public FROM PUBLIC",
		"REVOKE ALL ON SCHEMA public FROM path_api",
		"REVOKE ALL ON ALL TABLES IN SCHEMA public FROM path_api",
		// Dashboard auth and membership checks. The API never writes users,
		// projects or members, and has no access to write keys.
		"GRANT USAGE ON SCHEMA public TO path_api",
		"GRANT SELECT ON users, projects, members TO path_api",
		"GRANT SELECT, INSERT, UPDATE, DELETE ON sessions TO path_api",
		// Saved reports and defined events are the dashboard's only analytics writes.
		"GRANT SELECT, INSERT, UPDATE, DELETE ON saved_reports, defined_events TO path_api",
		// Owners and admins edit replay and remote-config settings.
		"GRANT SELECT, INSERT, UPDATE ON project_settings TO path_api",
		// The replay retention job tracks deleted projects' objects.
		"GRANT SELECT, INSERT, DELETE ON replay_orphan_projects TO path_api",
	}
	for _, query := range queries {
		if _, err := tx.Exec(ctx, query); err != nil {
			return err
		}
	}
	return nil
}

func provisionClickHouseUser(ctx context.Context, client *clickhouse.Client, user, password string, ip netip.Addr, grants []string, settings string) error {
	salt := rand.Text()
	hash := sha256.Sum256([]byte(password + salt))
	auth := fmt.Sprintf(" IDENTIFIED WITH sha256_hash BY '%x' SALT '%s' HOST IP '%s'", hash, salt, netip.PrefixFrom(ip, 32))
	queries := []string{
		"CREATE USER IF NOT EXISTS " + user + auth + " DEFAULT DATABASE path" + settings,
		"ALTER USER " + user + auth + " DEFAULT DATABASE path" + settings,
		"REVOKE ALL ON *.* FROM " + user,
	}
	for _, grant := range grants {
		queries = append(queries, "GRANT "+grant+" TO "+user)
	}
	for i, query := range queries {
		if _, err := client.Query(ctx, query); err != nil {
			return fmt.Errorf("configure ClickHouse user %s, step %d: %w", user, i+1, err)
		}
	}
	return nil
}
