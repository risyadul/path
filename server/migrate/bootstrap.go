package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/mail"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/risyadul/path/server/internal/password"
)

const minAdminPasswordLength = 12

type bootstrapAdmin struct {
	email    string
	password string
}

// loadBootstrapAdmin reads the optional first dashboard account. Both
// variables must be set together; neither is ever logged.
func loadBootstrapAdmin(getenv func(string) string) (*bootstrapAdmin, error) {
	email := strings.ToLower(strings.TrimSpace(getenv("PATH_BOOTSTRAP_ADMIN_EMAIL")))
	plain := getenv("PATH_BOOTSTRAP_ADMIN_PASSWORD")
	if email == "" && plain == "" {
		return nil, nil
	}
	if email == "" || plain == "" {
		return nil, errors.New("set both PATH_BOOTSTRAP_ADMIN_EMAIL and PATH_BOOTSTRAP_ADMIN_PASSWORD, or neither")
	}
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || address.Name != "" || len(email) > 254 {
		return nil, errors.New("PATH_BOOTSTRAP_ADMIN_EMAIL must be a plain email address")
	}
	if len([]rune(plain)) < minAdminPasswordLength || len(plain) > password.MaxLength {
		return nil, fmt.Errorf("PATH_BOOTSTRAP_ADMIN_PASSWORD must have %d to %d characters", minAdminPasswordLength, password.MaxLength)
	}
	return &bootstrapAdmin{email: email, password: plain}, nil
}

// ensureBootstrapAdmin creates the admin account if it is missing and makes it
// an owner of every project, so the first sign-in can see bootstrap projects.
// An existing account keeps its password: rotate it by deleting the user row
// or through a future account screen, not by editing the environment.
func ensureBootstrapAdmin(ctx context.Context, tx pgx.Tx, admin *bootstrapAdmin) error {
	if admin == nil {
		return nil
	}
	var userID string
	err := tx.QueryRow(ctx, "SELECT id::text FROM users WHERE email = $1", admin.email).Scan(&userID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		hash, err := password.Hash(admin.password, password.DefaultParams)
		if err != nil {
			return fmt.Errorf("hash bootstrap admin password: %w", err)
		}
		if err := tx.QueryRow(ctx, "INSERT INTO users (email, password_hash) VALUES ($1, $2) RETURNING id::text",
			admin.email, hash).Scan(&userID); err != nil {
			return fmt.Errorf("create bootstrap admin: %w", err)
		}
		log.Printf("created bootstrap admin account")
	case err != nil:
		return fmt.Errorf("look up bootstrap admin: %w", err)
	}

	tag, err := tx.Exec(ctx, `INSERT INTO members (project_id, email, role, user_id)
		SELECT id, $1, 'owner', $2::uuid FROM projects
		ON CONFLICT (project_id, email) DO UPDATE SET role = 'owner', user_id = EXCLUDED.user_id
		WHERE members.user_id IS DISTINCT FROM EXCLUDED.user_id OR members.role <> 'owner'`, admin.email, userID)
	if err != nil {
		return fmt.Errorf("grant bootstrap admin project ownership: %w", err)
	}
	if tag.RowsAffected() > 0 {
		log.Printf("granted bootstrap admin ownership of %d project(s)", tag.RowsAffected())
	}
	return nil
}

// grantBootstrapAdmin applies ensureBootstrapAdmin in its own transaction.
func grantBootstrapAdmin(ctx context.Context, conn *pgx.Conn, admin *bootstrapAdmin) error {
	if admin == nil {
		return nil
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err := ensureBootstrapAdmin(ctx, tx, admin); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
