package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const postgresCollectorRole = "path_collector"

var (
	projectUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	// Matches the collector's accepted Bearer token alphabet.
	writeKeyToken = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)
)

const (
	minWriteKeyChars     = 32
	maxWriteKeyChars     = 512
	maxProjectNameChars  = 255
	defaultProjectName   = "Default project"
	writeKeyPrefixLength = 8
)

type collectorConfig struct {
	password  string
	bootstrap *bootstrapProject
}

type bootstrapProject struct {
	id   string
	name string
	key  string
}

func loadCollectorConfig(getenv func(string) string, otherPasswords ...string) (collectorConfig, error) {
	password := getenv("POSTGRES_COLLECTOR_PASSWORD")
	if password == "" {
		return collectorConfig{}, errors.New("POSTGRES_COLLECTOR_PASSWORD is required")
	}
	for _, other := range otherPasswords {
		if password == other {
			return collectorConfig{}, errors.New("POSTGRES_COLLECTOR_PASSWORD must differ from the other Postgres passwords")
		}
	}
	bootstrap, err := loadBootstrapProject(getenv)
	if err != nil {
		return collectorConfig{}, err
	}
	return collectorConfig{password: password, bootstrap: bootstrap}, nil
}

// loadBootstrapProject reads the optional first project. The ID and write key
// are set together; the name defaults when omitted. Errors never echo the key.
func loadBootstrapProject(getenv func(string) string) (*bootstrapProject, error) {
	id := strings.TrimSpace(getenv("PATH_BOOTSTRAP_PROJECT_ID"))
	name := strings.TrimSpace(getenv("PATH_BOOTSTRAP_PROJECT_NAME"))
	key := getenv("PATH_BOOTSTRAP_WRITE_KEY")
	if id == "" && key == "" && name == "" {
		return nil, nil
	}
	if id == "" || key == "" {
		return nil, errors.New("set PATH_BOOTSTRAP_PROJECT_ID and PATH_BOOTSTRAP_WRITE_KEY together")
	}
	if !projectUUID.MatchString(id) {
		return nil, errors.New("PATH_BOOTSTRAP_PROJECT_ID must be a UUID")
	}
	if name == "" {
		name = defaultProjectName
	}
	if utf8.RuneCountInString(name) > maxProjectNameChars {
		return nil, fmt.Errorf("PATH_BOOTSTRAP_PROJECT_NAME must be at most %d characters", maxProjectNameChars)
	}
	if len(key) < minWriteKeyChars || len(key) > maxWriteKeyChars || !writeKeyToken.MatchString(key) {
		return nil, fmt.Errorf("PATH_BOOTSTRAP_WRITE_KEY must be a Bearer token of %d to %d characters", minWriteKeyChars, maxWriteKeyChars)
	}
	return &bootstrapProject{id: strings.ToLower(id), name: name, key: key}, nil
}

// setupCollector provisions the collector's read-only role and the optional
// bootstrap project in one transaction. Both steps are idempotent.
func setupCollector(ctx context.Context, conn *pgx.Conn, cfg collectorConfig) error {
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := provisionCollectorRole(ctx, tx, conn.Config().Database, cfg.password); err != nil {
		return fmt.Errorf("configure Postgres role %s: %w", postgresCollectorRole, err)
	}
	if cfg.bootstrap != nil {
		if err := upsertBootstrapProject(ctx, tx, *cfg.bootstrap); err != nil {
			return fmt.Errorf("bootstrap project: %w", err)
		}
	}
	return tx.Commit(ctx)
}

// provisionCollectorRole leaves the role able to read write_keys and
// project_settings and nothing else.
func provisionCollectorRole(ctx context.Context, tx pgx.Tx, database, password string) error {
	if _, err := tx.Exec(ctx, `DO $$
	BEGIN
		IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'path_collector') THEN
			CREATE ROLE path_collector;
		END IF;
	END $$`); err != nil {
		return err
	}
	var literal string
	if err := tx.QueryRow(ctx, "SELECT quote_literal($1::text)", password).Scan(&literal); err != nil {
		return errors.New("could not quote the collector password")
	}
	if _, err := tx.Exec(ctx, "SET LOCAL password_encryption = 'scram-sha-256'"); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "ALTER ROLE path_collector LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOREPLICATION NOBYPASSRLS CONNECTION LIMIT 4 PASSWORD "+literal); err != nil {
		return errors.New("could not set collector role attributes and password")
	}
	db := pgx.Identifier{database}.Sanitize()
	queries := []string{
		"REVOKE ALL ON DATABASE " + db + " FROM path_collector",
		"GRANT CONNECT ON DATABASE " + db + " TO path_collector",
		"REVOKE ALL ON SCHEMA public FROM path_collector",
		"GRANT USAGE ON SCHEMA public TO path_collector",
		"REVOKE ALL ON ALL TABLES IN SCHEMA public FROM path_collector",
		"REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM path_collector",
		"GRANT SELECT ON TABLE public.write_keys TO path_collector",
		"GRANT SELECT ON TABLE public.project_settings TO path_collector",
	}
	for _, query := range queries {
		if _, err := tx.Exec(ctx, query); err != nil {
			return err
		}
	}
	return nil
}

// upsertBootstrapProject creates or renames the project and adds its key. A
// key that was revoked stays revoked: an operator's revocation wins over env.
func upsertBootstrapProject(ctx context.Context, tx pgx.Tx, project bootstrapProject) error {
	if _, err := tx.Exec(ctx, `INSERT INTO projects (id, name) VALUES ($1, $2)
		ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name`, project.id, project.name); err != nil {
		return err
	}
	hash := sha256.Sum256([]byte(project.key))
	if _, err := tx.Exec(ctx, `INSERT INTO write_keys (project_id, key_prefix, key_hash) VALUES ($1, $2, $3)
		ON CONFLICT (key_hash) DO NOTHING`, project.id, project.key[:writeKeyPrefixLength], hash[:]); err != nil {
		return err
	}
	var owner string
	var revoked bool
	if err := tx.QueryRow(ctx, "SELECT project_id::text, revoked_at IS NOT NULL FROM write_keys WHERE key_hash = $1", hash[:]).Scan(&owner, &revoked); err != nil {
		return err
	}
	if owner != project.id {
		return errors.New("PATH_BOOTSTRAP_WRITE_KEY already belongs to another project")
	}
	if revoked {
		log.Printf("bootstrap write key for project %s is revoked; leaving it revoked", project.id)
	}
	return nil
}
