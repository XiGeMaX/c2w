// Package store implements the application's SQLite persistence.
package store

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
	_ "modernc.org/sqlite"
)

const (
	schemaVersion = 8
	driverName    = "sqlite"
)

var (
	// ErrNotFound means the requested persistent object does not exist.
	ErrNotFound = errors.New("store: not found")
	// ErrNotConfigured means an administrator or access code is missing.
	ErrNotConfigured = errors.New("store: not configured")
	// ErrAccessCodeExists means an access code is already assigned.
	ErrAccessCodeExists = errors.New("store: access code already exists")
	// ErrLastTimelineSegment means a group must retain at least one cycle.
	ErrLastTimelineSegment = errors.New("store: schedule group must retain one cycle")
	// ErrTimelineOwnerSegment is retained for older callers.
	ErrTimelineOwnerSegment = ErrLastTimelineSegment
	// ErrIdempotencyConflict means a key was reused with different arguments.
	ErrIdempotencyConflict = errors.New("store: idempotency key reused with different request")
	// ErrIdempotencyPending means an identical request is still in progress.
	ErrIdempotencyPending = errors.New("store: idempotency request is still pending")
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Store owns the SQLite connection and persistence operations.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open creates or opens the SQLite database and applies embedded migrations.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := ensureParentDirectory(path); err != nil {
		return nil, err
	}

	db, err := sql.Open(driverName, path)
	if err != nil {
		return nil, fmt.Errorf("opening sqlite database: %w", err)
	}

	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)

	s := &Store{
		db:  db,
		now: time.Now,
	}

	if err := s.initialize(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("initializing sqlite database %q: %w", path, err)
	}

	return s, nil
}

// Close releases the database connection pool.
func (s *Store) Close() error {
	return s.db.Close()
}

// Ping verifies that SQLite is reachable.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.db.PingContext(ctx); err != nil {
		return fmt.Errorf("pinging sqlite: %w", err)
	}

	return nil
}

// BootstrapAdmin creates the single admin account only when none exists.
func (s *Store) BootstrapAdmin(
	ctx context.Context,
	username string,
	passwordHash string,
) (bool, error) {
	result, err := s.db.ExecContext(
		ctx,
		`INSERT INTO admin_account (id, username, password_hash, updated_at)
		 VALUES (1, ?, ?, ?)
		 ON CONFLICT (id) DO NOTHING`,
		username,
		passwordHash,
		s.now().Unix(),
	)
	if err != nil {
		return false, fmt.Errorf("bootstrapping admin: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("reading bootstrap result: %w", err)
	}

	return affected == 1, nil
}

// AdminAccount returns the configured administrator account.
func (s *Store) AdminAccount(ctx context.Context) (domain.AdminAccount, error) {
	return s.scanAdmin(s.db.QueryRowContext(
		ctx,
		`SELECT id, username, password_hash, updated_at
		 FROM admin_account WHERE id = 1`,
	))
}

// AdminByUsername returns one administrator by its canonical username.
func (s *Store) AdminByUsername(
	ctx context.Context,
	username string,
) (domain.AdminAccount, error) {
	return s.scanAdmin(s.db.QueryRowContext(
		ctx,
		`SELECT id, username, password_hash, updated_at
		 FROM admin_account
		 WHERE username = ? COLLATE NOCASE`,
		username,
	))
}

type rowScanner interface {
	Scan(dest ...any) error
}

func (s *Store) scanAdmin(row rowScanner) (domain.AdminAccount, error) {
	var (
		account   domain.AdminAccount
		updatedAt int64
	)
	err := row.Scan(
		&account.ID,
		&account.Username,
		&account.PasswordHash,
		&updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.AdminAccount{}, ErrNotConfigured
	}
	if err != nil {
		return domain.AdminAccount{}, fmt.Errorf("querying administrator: %w", err)
	}

	account.UpdatedAt = time.Unix(updatedAt, 0).UTC()

	return account, nil
}

// UpdateAdminPassword replaces the single admin password hash.
func (s *Store) UpdateAdminPassword(ctx context.Context, passwordHash string) error {
	result, err := s.db.ExecContext(
		ctx,
		`UPDATE admin_account SET password_hash = ?, updated_at = ? WHERE id = 1`,
		passwordHash,
		s.now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("updating admin password: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("reading password update result: %w", err)
	}
	if affected != 1 {
		return ErrNotConfigured
	}

	return nil
}

// ResetAdminPassword replaces the administrator password outside the web UI,
// revokes every administrator session, and records the reset atomically.
func (s *Store) ResetAdminPassword(
	ctx context.Context,
	passwordHash string,
) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("starting administrator password reset: %w", err)
	}
	defer rollback(tx)

	var username string
	if err := tx.QueryRowContext(
		ctx,
		`SELECT username FROM admin_account WHERE id = 1`,
	).Scan(&username); errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotConfigured
	} else if err != nil {
		return "", fmt.Errorf("reading administrator for password reset: %w", err)
	}

	now := s.now().Unix()
	result, err := tx.ExecContext(
		ctx,
		`UPDATE admin_account SET password_hash = ?, updated_at = ? WHERE id = 1`,
		passwordHash,
		now,
	)
	if err != nil {
		return "", fmt.Errorf("resetting administrator password: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return "", fmt.Errorf("reading administrator password reset result: %w", err)
	}
	if affected != 1 {
		return "", ErrNotConfigured
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM sessions WHERE role = ?`,
		domain.RoleAdmin,
	); err != nil {
		return "", fmt.Errorf("revoking administrator sessions: %w", err)
	}

	detail, err := json.Marshal(map[string]any{
		"username": username,
		"source":   "local_cli",
	})
	if err != nil {
		return "", fmt.Errorf("encoding administrator password reset audit: %w", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO audit_log (event, detail_json, created_at) VALUES (?, ?, ?)`,
		"admin.password_reset",
		string(detail),
		now,
	); err != nil {
		return "", fmt.Errorf("recording administrator password reset audit: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("committing administrator password reset: %w", err)
	}

	return username, nil
}

// UpdateAdminUsername changes the single administrator login name.
func (s *Store) UpdateAdminUsername(ctx context.Context, username string) error {
	result, err := s.db.ExecContext(
		ctx,
		`UPDATE admin_account SET username = ?, updated_at = ? WHERE id = 1`,
		username,
		s.now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("updating administrator username: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("reading username update result: %w", err)
	}
	if affected != 1 {
		return ErrNotConfigured
	}

	return nil
}

// CreateSession persists a hashed browser session.
func (s *Store) CreateSession(ctx context.Context, session domain.Session) error {
	_, err := s.db.ExecContext(
		ctx,
		`INSERT INTO sessions (
		   token_hash, role, csrf_token, schedule_revision_id,
		   access_code_version, created_at, expires_at
		 ) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		session.TokenHash,
		session.Role,
		session.CSRFToken,
		session.ScheduleGroupID,
		session.AccessCodeVersion,
		session.CreatedAt.Unix(),
		session.ExpiresAt.Unix(),
	)
	if err != nil {
		return fmt.Errorf("creating session: %w", err)
	}

	return nil
}

// Session returns a non-expired session by its token hash.
func (s *Store) Session(ctx context.Context, tokenHash string) (domain.Session, error) {
	var (
		session   domain.Session
		createdAt int64
		expiresAt int64
	)

	err := s.db.QueryRowContext(
		ctx,
		`SELECT role, csrf_token, schedule_revision_id,
		        access_code_version, created_at, expires_at
		 FROM sessions
		 WHERE token_hash = ? AND expires_at > ?`,
		tokenHash,
		s.now().Unix(),
	).Scan(
		&session.Role,
		&session.CSRFToken,
		&session.ScheduleGroupID,
		&session.AccessCodeVersion,
		&createdAt,
		&expiresAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Session{}, ErrNotFound
	}
	if err != nil {
		return domain.Session{}, fmt.Errorf("querying session: %w", err)
	}

	session.TokenHash = tokenHash
	session.CreatedAt = time.Unix(createdAt, 0)
	session.ExpiresAt = time.Unix(expiresAt, 0)

	return session, nil
}

// DeleteSession removes one browser session.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE token_hash = ?`, tokenHash); err != nil {
		return fmt.Errorf("deleting session: %w", err)
	}

	return nil
}

// DeleteOtherSessions removes every session for a role except the supplied one.
func (s *Store) DeleteOtherSessions(
	ctx context.Context,
	role domain.Role,
	keepTokenHash string,
) error {
	_, err := s.db.ExecContext(
		ctx,
		`DELETE FROM sessions WHERE role = ? AND token_hash <> ?`,
		role,
		keepTokenHash,
	)
	if err != nil {
		return fmt.Errorf("deleting other %s sessions: %w", role, err)
	}

	return nil
}

// AppendAudit records an administrative action without storing credentials.
func (s *Store) AppendAudit(ctx context.Context, event string, detail map[string]any) error {
	encoded, err := json.Marshal(detail)
	if err != nil {
		return fmt.Errorf("encoding audit detail: %w", err)
	}

	_, err = s.db.ExecContext(
		ctx,
		`INSERT INTO audit_log (event, detail_json, created_at) VALUES (?, ?, ?)`,
		event,
		string(encoded),
		s.now().Unix(),
	)
	if err != nil {
		return fmt.Errorf("appending audit event: %w", err)
	}

	return nil
}

func (s *Store) initialize(ctx context.Context) error {
	pragmas := []string{
		`PRAGMA journal_mode = WAL`,
		`PRAGMA foreign_keys = ON`,
		`PRAGMA busy_timeout = 5000`,
		`PRAGMA synchronous = NORMAL`,
	}
	for _, pragma := range pragmas {
		if _, err := s.db.ExecContext(ctx, pragma); err != nil {
			return fmt.Errorf("applying sqlite pragma %q: %w", pragma, err)
		}
	}

	var version int
	if err := s.db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("reading schema version: %w", err)
	}
	if version > schemaVersion {
		return fmt.Errorf("database schema version %d is newer than supported version %d", version, schemaVersion)
	}
	if version == schemaVersion {
		return nil
	}

	migrations := []string{
		"migrations/001_init.sql",
		"migrations/002_cycles.sql",
		"migrations/003_cycle_management.sql",
		"migrations/004_duplicate_posts.sql",
		"migrations/005_timelines.sql",
		"migrations/006_parallel_groups.sql",
		"migrations/007_mcp.sql",
		"migrations/008_segmented_cycles.sql",
	}
	for targetVersion := version + 1; targetVersion <= schemaVersion; targetVersion++ {
		sqlBytes, err := fs.ReadFile(migrationFS, migrations[targetVersion-1])
		if err != nil {
			return fmt.Errorf("reading embedded migration %d: %w", targetVersion, err)
		}

		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("starting schema migration %d: %w", targetVersion, err)
		}

		if _, err := tx.ExecContext(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("applying schema migration %d: %w", targetVersion, err)
		}
		if _, err := tx.ExecContext(
			ctx,
			fmt.Sprintf(`PRAGMA user_version = %d`, targetVersion),
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("recording schema version %d: %w", targetVersion, err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("committing schema migration %d: %w", targetVersion, err)
		}
	}

	return nil
}

func ensureParentDirectory(path string) error {
	if path == ":memory:" {
		return nil
	}

	parent := filepath.Dir(path)
	if parent == "." {
		return nil
	}

	if err := os.MkdirAll(parent, 0o700); err != nil {
		return fmt.Errorf("creating database directory: %w", err)
	}

	return nil
}

func rollback(tx *sql.Tx) {
	_ = tx.Rollback()
}
