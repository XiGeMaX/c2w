package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var backupTables = []string{
	"admin_account",
	"schedule_revisions",
	"schedule_entries",
	"schedule_groups",
	"schedule_group_members",
	"access_codes",
	"mcp_settings",
	"sessions",
	"audit_log",
	"idempotency_keys",
}

// Backup creates a consistent SQLite snapshot at destination.
func (s *Store) Backup(ctx context.Context, destination string) error {
	if strings.TrimSpace(destination) == "" {
		return errors.New("backup destination must not be empty")
	}
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return fmt.Errorf("creating backup directory: %w", err)
	}
	if _, err := os.Stat(destination); err == nil {
		return fmt.Errorf("backup destination already exists: %s", destination)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("checking backup destination: %w", err)
	}

	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, destination); err != nil {
		_ = os.Remove(destination)
		return fmt.Errorf("creating sqlite snapshot: %w", err)
	}

	return nil
}

// Restore replaces all application data from a validated SQLite snapshot.
// The replacement runs in one transaction, so a failed restore leaves the
// current database unchanged.
func (s *Store) Restore(ctx context.Context, sourcePath string) error {
	if err := validateBackup(ctx, sourcePath); err != nil {
		return err
	}

	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("reserving restore connection: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys = OFF`); err != nil {
		return fmt.Errorf("disabling foreign keys for restore: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), `PRAGMA foreign_keys = ON`)
	}()

	if _, err := conn.ExecContext(ctx, `ATTACH DATABASE ? AS restore`, sourcePath); err != nil {
		return fmt.Errorf("attaching restore snapshot: %w", err)
	}
	defer func() {
		_, _ = conn.ExecContext(context.Background(), `DETACH DATABASE restore`)
	}()

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting restore transaction: %w", err)
	}
	defer rollback(tx)

	for index := len(backupTables) - 1; index >= 0; index-- {
		table := backupTables[index]
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table); err != nil {
			return fmt.Errorf("clearing %s: %w", table, err)
		}
	}

	for _, table := range backupTables {
		if _, err := tx.ExecContext(
			ctx,
			fmt.Sprintf(`INSERT INTO %s SELECT * FROM restore.%s`, table, table),
		); err != nil {
			return fmt.Errorf("restoring %s: %w", table, err)
		}
	}

	if err := checkForeignKeyIntegrity(ctx, tx); err != nil {
		return err
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO audit_log (event, detail_json, created_at)
		 VALUES ('admin.data_restored', '{"source":"admin_upload"}', ?)`,
		s.now().Unix(),
	); err != nil {
		return fmt.Errorf("recording restore audit event: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing restore: %w", err)
	}

	return nil
}

func validateBackup(ctx context.Context, path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("backup file must not be empty")
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("reading backup file: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("backup file is empty or invalid")
	}

	db, err := sql.Open(driverName, path)
	if err != nil {
		return fmt.Errorf("opening backup file: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	var integrity string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		return fmt.Errorf("checking backup integrity: %w", err)
	}
	if integrity != "ok" {
		return errors.New("backup file failed SQLite integrity check")
	}

	var version int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("reading backup schema version: %w", err)
	}
	if version != schemaVersion {
		return fmt.Errorf(
			"backup schema version is %d, expected %d",
			version,
			schemaVersion,
		)
	}

	for _, table := range backupTables {
		var count int
		if err := db.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
			table,
		).Scan(&count); err != nil {
			return fmt.Errorf("checking backup table %s: %w", table, err)
		}
		if count != 1 {
			return fmt.Errorf("backup is missing table %s", table)
		}
	}

	return nil
}

func checkForeignKeyIntegrity(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("checking restored foreign keys: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("backup contains invalid foreign key references")
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading restored foreign key check: %w", err)
	}
	return nil
}
