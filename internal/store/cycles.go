package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

// PublishCycle atomically creates a schedule and its independent access code.
func (s *Store) PublishCycle(
	ctx context.Context,
	schedule domain.Schedule,
	codeHash string,
	codeLookup string,
) (domain.Schedule, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Schedule{}, fmt.Errorf("starting cycle transaction: %w", err)
	}
	defer rollback(tx)

	if err := ensureAccessCodeAvailable(ctx, tx, codeLookup, 0); err != nil {
		return domain.Schedule{}, err
	}

	var revisionNo int64
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COALESCE(MAX(revision_no), 0) + 1 FROM schedule_revisions`,
	).Scan(&revisionNo); err != nil {
		return domain.Schedule{}, fmt.Errorf("allocating schedule revision: %w", err)
	}

	publishedAt := s.now().UTC()
	result, err := tx.ExecContext(
		ctx,
		`INSERT INTO schedule_revisions (
		   revision_no, title, timezone, source_sha256, published_at, updated_at
		 ) VALUES (?, ?, ?, ?, ?, ?)`,
		revisionNo,
		schedule.Title,
		schedule.Timezone,
		schedule.SourceSHA256,
		publishedAt.Unix(),
		publishedAt.Unix(),
	)
	if err != nil {
		return domain.Schedule{}, fmt.Errorf("inserting schedule revision: %w", err)
	}

	revisionID, err := result.LastInsertId()
	if err != nil {
		return domain.Schedule{}, fmt.Errorf("reading schedule revision id: %w", err)
	}

	statement, err := tx.PrepareContext(
		ctx,
		`INSERT INTO schedule_entries (
		   revision_id, phase, kind, raw_name, export_label, post_text,
		   start_time, end_time, end_day_offset
		 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
	)
	if err != nil {
		return domain.Schedule{}, fmt.Errorf("preparing schedule entry insert: %w", err)
	}
	defer statement.Close()

	for _, entry := range schedule.Entries {
		_, err := statement.ExecContext(
			ctx,
			revisionID,
			entry.Phase,
			entry.Kind,
			entry.RawName,
			entry.ExportLabel,
			entry.PostText,
			entry.StartTime,
			entry.EndTime,
			entry.EndDayOffset,
		)
		if err != nil {
			return domain.Schedule{}, fmt.Errorf(
				"inserting schedule phase %d: %w",
				entry.Phase,
				err,
			)
		}
	}

	now := publishedAt.Unix()
	_, err = tx.ExecContext(
		ctx,
		`INSERT INTO access_codes (
		   revision_id, code_hash, code_lookup, version, generation_count,
		   use_count, created_at, updated_at
		 ) VALUES (?, ?, ?, 1, 1, 0, ?, ?)`,
		revisionID,
		codeHash,
		codeLookup,
		now,
		now,
	)
	if err != nil {
		if isAccessCodeConflict(err) {
			return domain.Schedule{}, ErrAccessCodeExists
		}
		return domain.Schedule{}, fmt.Errorf("assigning cycle access code: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return domain.Schedule{}, fmt.Errorf("committing cycle: %w", err)
	}

	schedule.RevisionID = revisionID
	schedule.RevisionNo = revisionNo
	schedule.PublishedAt = publishedAt

	return schedule, nil
}

// RenameCycle changes only the administrator-facing cycle title.
func (s *Store) RenameCycle(ctx context.Context, revisionID int64, title string) error {
	result, err := s.db.ExecContext(
		ctx,
		`UPDATE schedule_revisions
		 SET title = ?, updated_at = ?
		 WHERE id = ?`,
		title,
		s.now().Unix(),
		revisionID,
	)
	if err != nil {
		return fmt.Errorf("renaming cycle: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("reading cycle rename result: %w", err)
	}
	if affected != 1 {
		return ErrNotFound
	}

	return nil
}

// SetCycleActive pauses or restores one cycle and revokes its employee sessions
// whenever it is paused.
func (s *Store) SetCycleActive(
	ctx context.Context,
	revisionID int64,
	active bool,
) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("starting cycle status transaction: %w", err)
	}
	defer rollback(tx)

	var current int
	err = tx.QueryRowContext(
		ctx,
		`SELECT is_active FROM schedule_revisions WHERE id = ?`,
		revisionID,
	).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("querying cycle status: %w", err)
	}
	currentActive := current == 1
	if currentActive == active {
		return false, nil
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE schedule_revisions
		 SET is_active = ?, updated_at = ?
		 WHERE id = ?`,
		active,
		s.now().Unix(),
		revisionID,
	); err != nil {
		return false, fmt.Errorf("updating cycle status: %w", err)
	}

	if !active {
		if _, err := tx.ExecContext(
			ctx,
			`DELETE FROM sessions
			 WHERE role = 'employee' AND schedule_revision_id = ?`,
			revisionID,
		); err != nil {
			return false, fmt.Errorf("invalidating disabled cycle sessions: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("committing cycle status: %w", err)
	}

	return true, nil
}

// DeleteCycle permanently removes one cycle and every credential or session
// attached to it.
func (s *Store) DeleteCycle(ctx context.Context, revisionID int64) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("starting cycle deletion transaction: %w", err)
	}
	defer rollback(tx)

	var title string
	err = tx.QueryRowContext(
		ctx,
		`SELECT title FROM schedule_revisions WHERE id = ?`,
		revisionID,
	).Scan(&title)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("querying cycle for deletion: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM sessions
		 WHERE role = 'employee' AND schedule_revision_id = ?`,
		revisionID,
	); err != nil {
		return "", fmt.Errorf("deleting cycle sessions: %w", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM schedule_revisions WHERE id = ?`,
		revisionID,
	); err != nil {
		return "", fmt.Errorf("deleting cycle: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("committing cycle deletion: %w", err)
	}

	return title, nil
}

// ScheduleByRevisionID returns one published cycle.
func (s *Store) ScheduleByRevisionID(
	ctx context.Context,
	revisionID int64,
) (domain.Schedule, error) {
	var (
		schedule    domain.Schedule
		publishedAt int64
		updatedAt   int64
	)

	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, revision_no, title, timezone, source_sha256, published_at, updated_at
		 FROM schedule_revisions
		 WHERE id = ?`,
		revisionID,
	).Scan(
		&schedule.RevisionID,
		&schedule.RevisionNo,
		&schedule.Title,
		&schedule.Timezone,
		&schedule.SourceSHA256,
		&publishedAt,
		&updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Schedule{}, ErrNotFound
	}
	if err != nil {
		return domain.Schedule{}, fmt.Errorf("querying schedule revision: %w", err)
	}

	schedule.PublishedAt = time.Unix(publishedAt, 0).UTC()
	schedule.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT phase, kind, raw_name, export_label, post_text,
		        start_time, end_time, end_day_offset
		 FROM schedule_entries
		 WHERE revision_id = ?
		 ORDER BY phase`,
		schedule.RevisionID,
	)
	if err != nil {
		return domain.Schedule{}, fmt.Errorf("querying schedule entries: %w", err)
	}
	defer rows.Close()

	schedule.Entries = make([]domain.Entry, 0, 64)
	for rows.Next() {
		var entry domain.Entry
		if err := rows.Scan(
			&entry.Phase,
			&entry.Kind,
			&entry.RawName,
			&entry.ExportLabel,
			&entry.PostText,
			&entry.StartTime,
			&entry.EndTime,
			&entry.EndDayOffset,
		); err != nil {
			return domain.Schedule{}, fmt.Errorf("scanning schedule entry: %w", err)
		}

		schedule.Entries = append(schedule.Entries, entry)
	}
	if err := rows.Err(); err != nil {
		return domain.Schedule{}, fmt.Errorf("iterating schedule entries: %w", err)
	}

	return schedule, nil
}

// AccessCodeCandidate resolves a code lookup digest to its cycle credential.
func (s *Store) AccessCodeCandidate(
	ctx context.Context,
	codeLookup string,
) (domain.AccessCodeRecord, error) {
	record, err := s.scanAccessCode(s.db.QueryRowContext(
		ctx,
		`SELECT a.revision_id, r.is_active, a.code_hash, a.code_lookup,
		        a.version, a.generation_count, a.use_count, a.updated_at,
		        a.last_used_at
		 FROM access_codes a
		 JOIN schedule_revisions r ON r.id = a.revision_id
		 WHERE a.code_lookup = ? AND a.code_lookup <> ''`,
		codeLookup,
	))
	if err == nil {
		return record, nil
	}
	if !errors.Is(err, ErrNotConfigured) {
		return domain.AccessCodeRecord{}, err
	}

	// Databases migrated from the single-cycle schema have no lookup digest.
	return s.scanAccessCode(s.db.QueryRowContext(
		ctx,
		`SELECT a.revision_id, r.is_active, a.code_hash, a.code_lookup,
		        a.version, a.generation_count, a.use_count, a.updated_at,
		        a.last_used_at
		 FROM access_codes a
		 JOIN schedule_revisions r ON r.id = a.revision_id
		 WHERE a.code_lookup = ''
		 ORDER BY a.updated_at DESC
		 LIMIT 1`,
	))
}

// AccessCodeForRevision returns one cycle's current access-code metadata.
func (s *Store) AccessCodeForRevision(
	ctx context.Context,
	revisionID int64,
) (domain.AccessCodeRecord, error) {
	return s.scanAccessCode(s.db.QueryRowContext(
		ctx,
		`SELECT a.revision_id, r.is_active, a.code_hash, a.code_lookup,
		        a.version, a.generation_count, a.use_count, a.updated_at,
		        a.last_used_at
		 FROM access_codes a
		 JOIN schedule_revisions r ON r.id = a.revision_id
		 WHERE a.revision_id = ?`,
		revisionID,
	))
}

func (s *Store) scanAccessCode(row rowScanner) (domain.AccessCodeRecord, error) {
	var (
		record     domain.AccessCodeRecord
		active     int
		updatedAt  int64
		lastUsedAt sql.NullInt64
	)
	err := row.Scan(
		&record.RevisionID,
		&active,
		&record.CodeHash,
		&record.CodeLookup,
		&record.Version,
		&record.GenerationCount,
		&record.UseCount,
		&updatedAt,
		&lastUsedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.AccessCodeRecord{}, ErrNotConfigured
	}
	if err != nil {
		return domain.AccessCodeRecord{}, fmt.Errorf("querying access code: %w", err)
	}

	record.Active = active == 1
	record.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	if lastUsedAt.Valid {
		lastUsed := time.Unix(lastUsedAt.Int64, 0).UTC()
		record.LastUsedAt = &lastUsed
	}

	return record, nil
}

// SetCycleAccessCode rotates one cycle code and revokes only its employee sessions.
func (s *Store) SetCycleAccessCode(
	ctx context.Context,
	revisionID int64,
	codeHash string,
	codeLookup string,
) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("starting access code transaction: %w", err)
	}
	defer rollback(tx)

	current, err := s.accessCodeForRevisionTx(ctx, tx, revisionID)
	if err != nil {
		return 0, err
	}
	if current.CodeLookup == codeLookup {
		return 0, ErrAccessCodeExists
	}
	if err := ensureAccessCodeAvailable(ctx, tx, codeLookup, revisionID); err != nil {
		return 0, err
	}

	result, err := tx.ExecContext(
		ctx,
		`UPDATE access_codes
		 SET code_hash = ?,
		     code_lookup = ?,
		     version = version + 1,
		     generation_count = generation_count + 1,
		     updated_at = ?
		 WHERE revision_id = ?`,
		codeHash,
		codeLookup,
		s.now().Unix(),
		revisionID,
	)
	if err != nil {
		if isAccessCodeConflict(err) {
			return 0, ErrAccessCodeExists
		}
		return 0, fmt.Errorf("updating cycle access code: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("reading access code update result: %w", err)
	}
	if affected != 1 {
		return 0, ErrNotConfigured
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM sessions
		 WHERE role = 'employee' AND schedule_revision_id = ?`,
		revisionID,
	); err != nil {
		return 0, fmt.Errorf("invalidating cycle employee sessions: %w", err)
	}

	var version int64
	if err := tx.QueryRowContext(
		ctx,
		`SELECT version FROM access_codes WHERE revision_id = ?`,
		revisionID,
	).Scan(&version); err != nil {
		return 0, fmt.Errorf("reading updated access code version: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("committing access code update: %w", err)
	}

	return version, nil
}

func (s *Store) accessCodeForRevisionTx(
	ctx context.Context,
	tx *sql.Tx,
	revisionID int64,
) (domain.AccessCodeRecord, error) {
	var (
		record     domain.AccessCodeRecord
		active     int
		updatedAt  int64
		lastUsedAt sql.NullInt64
	)
	err := tx.QueryRowContext(
		ctx,
		`SELECT a.revision_id, r.is_active, a.code_hash, a.code_lookup,
		        a.version, a.generation_count, a.use_count, a.updated_at,
		        a.last_used_at
		 FROM access_codes a
		 JOIN schedule_revisions r ON r.id = a.revision_id
		 WHERE a.revision_id = ?`,
		revisionID,
	).Scan(
		&record.RevisionID,
		&active,
		&record.CodeHash,
		&record.CodeLookup,
		&record.Version,
		&record.GenerationCount,
		&record.UseCount,
		&updatedAt,
		&lastUsedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.AccessCodeRecord{}, ErrNotConfigured
	}
	if err != nil {
		return domain.AccessCodeRecord{}, fmt.Errorf("querying cycle access code: %w", err)
	}

	record.Active = active == 1
	record.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	if lastUsedAt.Valid {
		lastUsed := time.Unix(lastUsedAt.Int64, 0).UTC()
		record.LastUsedAt = &lastUsed
	}

	return record, nil
}

// RecordAccessCodeUse increments the successful-login counter for one cycle.
func (s *Store) RecordAccessCodeUse(ctx context.Context, revisionID int64) error {
	result, err := s.db.ExecContext(
		ctx,
		`UPDATE access_codes
		 SET use_count = use_count + 1, last_used_at = ?
		 WHERE revision_id = ?`,
		s.now().Unix(),
		revisionID,
	)
	if err != nil {
		return fmt.Errorf("recording access code use: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("reading access code use result: %w", err)
	}
	if affected != 1 {
		return ErrNotConfigured
	}

	return nil
}

// ListCycleSummaries returns every published cycle with access-code statistics.
func (s *Store) ListCycleSummaries(ctx context.Context) ([]domain.CycleSummary, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT r.id, r.revision_no, r.title, r.timezone, r.published_at,
		        r.updated_at, r.is_active,
		        (SELECT COUNT(*) FROM schedule_entries e WHERE e.revision_id = r.id),
		        a.version, a.generation_count, a.use_count, a.last_used_at
		 FROM schedule_revisions r
		 JOIN access_codes a ON a.revision_id = r.id
		 ORDER BY r.is_active DESC, r.published_at DESC, r.id DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("listing cycles: %w", err)
	}
	defer rows.Close()

	cycles := make([]domain.CycleSummary, 0, 8)
	for rows.Next() {
		var (
			cycle      domain.CycleSummary
			published  int64
			updated    int64
			active     int
			lastUsedAt sql.NullInt64
		)
		if err := rows.Scan(
			&cycle.RevisionID,
			&cycle.RevisionNo,
			&cycle.Title,
			&cycle.Timezone,
			&published,
			&updated,
			&active,
			&cycle.PhaseCount,
			&cycle.CodeVersion,
			&cycle.GenerationCount,
			&cycle.UseCount,
			&lastUsedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning cycle summary: %w", err)
		}
		cycle.PublishedAt = time.Unix(published, 0).UTC()
		cycle.UpdatedAt = time.Unix(updated, 0).UTC()
		cycle.Active = active == 1
		if lastUsedAt.Valid {
			lastUsed := time.Unix(lastUsedAt.Int64, 0).UTC()
			cycle.LastUsedAt = &lastUsed
		}
		cycles = append(cycles, cycle)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating cycles: %w", err)
	}

	return cycles, nil
}

func ensureAccessCodeAvailable(
	ctx context.Context,
	tx *sql.Tx,
	codeLookup string,
	exceptRevisionID int64,
) error {
	var existing int
	err := tx.QueryRowContext(
		ctx,
		`SELECT COUNT(*)
		 FROM access_codes
		 WHERE code_lookup = ?
		   AND code_lookup <> ''
		   AND revision_id <> ?`,
		codeLookup,
		exceptRevisionID,
	).Scan(&existing)
	if err != nil {
		return fmt.Errorf("checking access code uniqueness: %w", err)
	}
	if existing > 0 {
		return ErrAccessCodeExists
	}

	return nil
}

func isAccessCodeConflict(err error) bool {
	return strings.Contains(err.Error(), "UNIQUE constraint failed: access_codes.code_lookup")
}
