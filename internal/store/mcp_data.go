package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

// CycleGroupStatistics returns aggregate counts without loading every group.
func (s *Store) CycleGroupStatistics(
	ctx context.Context,
) (domain.CycleGroupStatistics, error) {
	var stats domain.CycleGroupStatistics
	err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*),
		        COALESCE(SUM(CASE WHEN g.is_active = 1 THEN 1 ELSE 0 END), 0),
		        COALESCE(SUM(a.use_count), 0),
		        COALESCE(SUM(a.generation_count), 0),
		        (SELECT COUNT(*) FROM schedule_group_members),
		        (SELECT COUNT(*)
		         FROM schedule_group_members m
		         JOIN schedule_groups sg ON sg.id = m.group_id
		         WHERE sg.is_active = 1)
		 FROM schedule_groups g
		 JOIN access_codes a ON a.group_id = g.id`,
	).Scan(
		&stats.GroupCount,
		&stats.ActiveGroupCount,
		&stats.TotalAccessUses,
		&stats.TotalGenerations,
		&stats.TotalMembers,
		&stats.TotalActiveMembers,
	)
	if err != nil {
		return domain.CycleGroupStatistics{}, fmt.Errorf("querying cycle statistics: %w", err)
	}
	return stats, nil
}

// ListCycleSummariesPage returns one page of group summaries and the total
// group count.
func (s *Store) ListCycleSummariesPage(
	ctx context.Context,
	limit int,
	offset int,
) ([]domain.CycleSummary, int, error) {
	var total int
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM schedule_groups`,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting cycle groups: %w", err)
	}

	rows, err := s.db.QueryContext(
		ctx,
		`SELECT g.id, g.primary_revision_id, g.title, g.timezone,
		        g.created_at, g.updated_at, g.is_active,
		        (SELECT COUNT(*) FROM schedule_entries e
		         WHERE e.revision_id = g.primary_revision_id),
		        a.version, a.generation_count, a.use_count, a.last_used_at,
		        (SELECT COUNT(*) FROM schedule_group_members m
		         WHERE m.group_id = g.id)
		 FROM schedule_groups g
		 JOIN access_codes a ON a.group_id = g.id
		 ORDER BY g.is_active DESC, g.updated_at DESC, g.id DESC
		 LIMIT ? OFFSET ?`,
		limit,
		offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("listing cycle groups page: %w", err)
	}
	defer rows.Close()

	cycles := make([]domain.CycleSummary, 0, limit)
	for rows.Next() {
		var (
			cycle      domain.CycleSummary
			published  int64
			updated    int64
			active     int
			lastUsedAt sql.NullInt64
		)
		if err := rows.Scan(
			&cycle.GroupID,
			&cycle.PrimaryRevisionID,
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
			&cycle.MemberCount,
		); err != nil {
			return nil, 0, fmt.Errorf("scanning cycle group page: %w", err)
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
		return nil, 0, fmt.Errorf("iterating cycle group page: %w", err)
	}
	return cycles, total, nil
}

// ListAuditLogPage returns newest audit entries with decoded detail objects.
func (s *Store) ListAuditLogPage(
	ctx context.Context,
	limit int,
	offset int,
) ([]domain.AuditEntry, int, error) {
	var total int
	if err := s.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM audit_log`,
	).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("counting audit entries: %w", err)
	}

	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, event, detail_json, created_at
		 FROM audit_log
		 ORDER BY id DESC
		 LIMIT ? OFFSET ?`,
		limit,
		offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf("listing audit entries: %w", err)
	}
	defer rows.Close()

	entries := make([]domain.AuditEntry, 0, limit)
	for rows.Next() {
		var (
			entry     domain.AuditEntry
			detailRaw string
			createdAt int64
		)
		if err := rows.Scan(&entry.ID, &entry.Event, &detailRaw, &createdAt); err != nil {
			return nil, 0, fmt.Errorf("scanning audit entry: %w", err)
		}
		if err := json.Unmarshal([]byte(detailRaw), &entry.Detail); err != nil {
			return nil, 0, fmt.Errorf("decoding audit detail %d: %w", entry.ID, err)
		}
		entry.CreatedAt = time.Unix(createdAt, 0).UTC()
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterating audit entries: %w", err)
	}
	return entries, total, nil
}
