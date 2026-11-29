package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var errNotFound = errors.New("not found")

type user struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}

type project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Role is the signed-in user's role: owner, admin, editor or viewer.
	Role string `json:"role"`
}

// Project roles (Postgres members.role). Viewers read; the others also write
// saved reports and defined events.
const (
	roleOwner  = "owner"
	roleAdmin  = "admin"
	roleEditor = "editor"
	roleViewer = "viewer"
)

func canWrite(role string) bool {
	return role == roleOwner || role == roleAdmin || role == roleEditor
}

// canAdminister reports whether role may change project settings.
func canAdminister(role string) bool {
	return role == roleOwner || role == roleAdmin
}

type session struct {
	user       user
	expiresAt  time.Time
	lastSeenAt time.Time
}

// authStore holds users and hashed session tokens.
type authStore interface {
	UserCredentials(ctx context.Context, email string) (user, string, error)
	CreateSession(ctx context.Context, tokenHash []byte, userID string, expiresAt time.Time) error
	LookupSession(ctx context.Context, tokenHash []byte) (session, error)
	ExtendSession(ctx context.Context, tokenHash []byte, expiresAt time.Time) error
	DeleteSession(ctx context.Context, tokenHash []byte) error
}

// projectStore answers membership questions for project-scoped endpoints.
type projectStore interface {
	ProjectsForUser(ctx context.Context, userID string) ([]project, error)
	// MemberRole returns the user's role in the project, or "" without membership.
	MemberRole(ctx context.Context, userID, projectID string) (string, error)
}

type postgresStore struct{ db *sql.DB }

func (s postgresStore) UserCredentials(ctx context.Context, email string) (user, string, error) {
	var u user
	var hash string
	err := s.db.QueryRowContext(ctx, "SELECT id::text, email, password_hash FROM users WHERE email = $1", email).
		Scan(&u.ID, &u.Email, &hash)
	if errors.Is(err, sql.ErrNoRows) {
		return user{}, "", errNotFound
	}
	if err != nil {
		return user{}, "", fmt.Errorf("load user: %w", err)
	}
	return u, hash, nil
}

func (s postgresStore) CreateSession(ctx context.Context, tokenHash []byte, userID string, expiresAt time.Time) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE user_id = $1 AND expires_at <= now()", userID); err != nil {
		return fmt.Errorf("prune sessions: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, "INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3)",
		tokenHash, userID, expiresAt); err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

func (s postgresStore) LookupSession(ctx context.Context, tokenHash []byte) (session, error) {
	var found session
	err := s.db.QueryRowContext(ctx, `SELECT u.id::text, u.email, s.expires_at, s.last_seen_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, tokenHash).
		Scan(&found.user.ID, &found.user.Email, &found.expiresAt, &found.lastSeenAt)
	if errors.Is(err, sql.ErrNoRows) {
		return session{}, errNotFound
	}
	if err != nil {
		return session{}, fmt.Errorf("load session: %w", err)
	}
	return found, nil
}

func (s postgresStore) ExtendSession(ctx context.Context, tokenHash []byte, expiresAt time.Time) error {
	if _, err := s.db.ExecContext(ctx, "UPDATE sessions SET last_seen_at = now(), expires_at = $2 WHERE token_hash = $1 AND expires_at > now()",
		tokenHash, expiresAt); err != nil {
		return fmt.Errorf("extend session: %w", err)
	}
	return nil
}

func (s postgresStore) DeleteSession(ctx context.Context, tokenHash []byte) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM sessions WHERE token_hash = $1", tokenHash); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

func (s postgresStore) ProjectsForUser(ctx context.Context, userID string) ([]project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p.id::text, p.name, m.role FROM projects p
		JOIN members m ON m.project_id = p.id
		WHERE m.user_id = $1 ORDER BY p.name, p.id`, userID)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()
	projects := []project{}
	for rows.Next() {
		var p project
		if err := rows.Scan(&p.ID, &p.Name, &p.Role); err != nil {
			return nil, fmt.Errorf("scan project: %w", err)
		}
		projects = append(projects, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	return projects, nil
}

func (s postgresStore) MemberRole(ctx context.Context, userID, projectID string) (string, error) {
	var role string
	err := s.db.QueryRowContext(ctx, "SELECT role FROM members WHERE project_id = $1 AND user_id = $2",
		projectID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("check membership: %w", err)
	}
	return role, nil
}
