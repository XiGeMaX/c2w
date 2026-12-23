package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
	"github.com/zhenbo/duty-attendance/internal/schedule"
)

// PublishCycle creates a one-member group and its independent access code.
func (s *Store) PublishCycle(
	ctx context.Context,
	schedule domain.Schedule,
	codeHash string,
	codeLookup string,
) (domain.Schedule, error) {
	group, err := s.PublishTimeline(
		ctx,
		schedule.Title,
		schedule.Timezone,
		[]domain.TimelineSegmentPlan{{
			Schedule: schedule,
			StartDay: 1,
			EndDay:   domain.TotalMonthDays,
		}},
		codeHash,
		codeLookup,
	)
	if err != nil {
		return domain.Schedule{}, err
	}
	return group.Segments[0].Schedule, nil
}

func (s *Store) insertScheduleTx(
	ctx context.Context,
	tx *sql.Tx,
	schedule domain.Schedule,
) (domain.Schedule, error) {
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

	schedule.RevisionID = revisionID
	schedule.RevisionNo = revisionNo
	schedule.PublishedAt = publishedAt
	schedule.UpdatedAt = publishedAt
	return schedule, nil
}

// PublishTimeline creates date-segmented immutable cycles behind one access
// code. Segments must cover each month exactly once.
func (s *Store) PublishTimeline(
	ctx context.Context,
	title string,
	timezone string,
	plans []domain.TimelineSegmentPlan,
	codeHash string,
	codeLookup string,
) (domain.ScheduleTimeline, error) {
	if err := validateTimelinePlans(plans, timezone); err != nil {
		return domain.ScheduleTimeline{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("starting group transaction: %w", err)
	}
	defer rollback(tx)

	if err := ensureAccessCodeAvailable(ctx, tx, codeLookup, 0); err != nil {
		return domain.ScheduleTimeline{}, err
	}

	insertedSchedules := make([]domain.Schedule, 0, len(plans))
	for _, plan := range plans {
		inserted, err := s.insertScheduleTx(ctx, tx, plan.Schedule)
		if err != nil {
			return domain.ScheduleTimeline{}, err
		}
		insertedSchedules = append(insertedSchedules, inserted)
	}

	groupID := insertedSchedules[0].RevisionID
	now := s.now().Unix()
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO schedule_groups (
		   id, title, timezone, primary_revision_id, is_active, created_at, updated_at
		 ) VALUES (?, ?, ?, ?, 1, ?, ?)`,
		groupID,
		title,
		timezone,
		insertedSchedules[0].RevisionID,
		now,
		now,
	); err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("inserting schedule group: %w", err)
	}

	for sequence, current := range insertedSchedules {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO schedule_group_members (
			   group_id, revision_id, sequence, start_day, end_day
			 ) VALUES (?, ?, ?, ?, ?)`,
			groupID,
			current.RevisionID,
			sequence,
			plans[sequence].StartDay,
			plans[sequence].EndDay,
		); err != nil {
			return domain.ScheduleTimeline{}, fmt.Errorf(
				"inserting group member %d: %w",
				sequence,
				err,
			)
		}
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO access_codes (
		   group_id, code_hash, code_lookup, version, generation_count,
		   use_count, created_at, updated_at
		 ) VALUES (?, ?, ?, 1, 1, 0, ?, ?)`,
		groupID,
		codeHash,
		codeLookup,
		now,
		now,
	); err != nil {
		if isAccessCodeConflict(err) {
			return domain.ScheduleTimeline{}, ErrAccessCodeExists
		}
		return domain.ScheduleTimeline{}, fmt.Errorf("assigning group access code: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("committing group: %w", err)
	}
	return s.TimelineByOwnerRevision(ctx, groupID)
}

// UpdateTimeline replaces the group's ordered segments. Existing revision IDs
// are retained, new schedules are inserted, and omitted existing members are
// removed together with their schedule revisions.
func (s *Store) UpdateTimeline(
	ctx context.Context,
	groupID int64,
	plans []domain.TimelineSegmentPlan,
) (domain.ScheduleTimeline, error) {
	timezone := ""
	if len(plans) > 0 {
		timezone = plans[0].Schedule.Timezone
	}
	if err := validateTimelinePlans(plans, timezone); err != nil {
		return domain.ScheduleTimeline{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("starting group update: %w", err)
	}
	defer rollback(tx)

	var groupTimezone string
	err = tx.QueryRowContext(
		ctx,
		`SELECT timezone FROM schedule_groups WHERE id = ?`,
		groupID,
	).Scan(&groupTimezone)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ScheduleTimeline{}, ErrNotConfigured
	}
	if err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("querying group for update: %w", err)
	}
	if groupTimezone != timezone {
		return domain.ScheduleTimeline{}, errors.New(
			"new cycles must use the same timezone as the cycle group",
		)
	}

	rows, err := tx.QueryContext(
		ctx,
		`SELECT revision_id
		 FROM schedule_group_members
		 WHERE group_id = ?
		 ORDER BY sequence`,
		groupID,
	)
	if err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("querying group members: %w", err)
	}
	existingIDs := make(map[int64]struct{}, len(plans)+4)
	for rows.Next() {
		var revisionID int64
		if err := rows.Scan(&revisionID); err != nil {
			rows.Close()
			return domain.ScheduleTimeline{}, fmt.Errorf("scanning group member: %w", err)
		}
		existingIDs[revisionID] = struct{}{}
	}
	if err := rows.Close(); err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("closing group member rows: %w", err)
	}
	if err := rows.Err(); err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("iterating group members: %w", err)
	}
	if len(existingIDs) == 0 {
		return domain.ScheduleTimeline{}, ErrNotFound
	}

	retained := make(map[int64]struct{}, len(plans))
	resolved := make([]domain.Schedule, 0, len(plans))
	for index, plan := range plans {
		current := plan.Schedule
		if current.RevisionID > 0 {
			if _, ok := existingIDs[current.RevisionID]; !ok {
				return domain.ScheduleTimeline{}, fmt.Errorf(
					"cycle %d is not a member of the schedule group",
					index+1,
				)
			}
			if _, duplicate := retained[current.RevisionID]; duplicate {
				return domain.ScheduleTimeline{}, fmt.Errorf(
					"cycle %d is duplicated",
					index+1,
				)
			}
			retained[current.RevisionID] = struct{}{}
			current.Title = strings.TrimSpace(current.Title)
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE schedule_revisions
				 SET title = ?, updated_at = ?
				 WHERE id = ?`,
				current.Title,
				s.now().Unix(),
				current.RevisionID,
			); err != nil {
				return domain.ScheduleTimeline{}, fmt.Errorf(
					"updating cycle name: %w",
					err,
				)
			}
		} else {
			inserted, insertErr := s.insertScheduleTx(ctx, tx, current)
			if insertErr != nil {
				return domain.ScheduleTimeline{}, insertErr
			}
			// Learn the generated ID immediately so later validation and
			// membership writes use the same identity.
			current = inserted
			plans[index].Schedule = inserted
		}
		resolved = append(resolved, current)
	}

	if err := schedule.ValidateTimeline(domain.ScheduleTimeline{
		GroupID:  groupID,
		Timezone: groupTimezone,
		Segments: timelineSegmentsFromPlans(plans, resolved),
	}); err != nil {
		return domain.ScheduleTimeline{}, err
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM schedule_group_members WHERE group_id = ?`,
		groupID,
	); err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("clearing group members: %w", err)
	}
	for index, current := range resolved {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO schedule_group_members (
			   group_id, revision_id, sequence, start_day, end_day
			 ) VALUES (?, ?, ?, ?, ?)`,
			groupID,
			current.RevisionID,
			index,
			plans[index].StartDay,
			plans[index].EndDay,
		); err != nil {
			return domain.ScheduleTimeline{}, fmt.Errorf(
				"writing group segment %d: %w",
				index+1,
				err,
			)
		}
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE schedule_groups
		 SET primary_revision_id = ?, updated_at = ?
		 WHERE id = ?`,
		resolved[0].RevisionID,
		s.now().Unix(),
		groupID,
	); err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("updating group anchor cycle: %w", err)
	}

	for existingID := range existingIDs {
		if _, kept := retained[existingID]; kept {
			continue
		}
		if _, err := tx.ExecContext(
			ctx,
			`DELETE FROM schedule_revisions WHERE id = ?`,
			existingID,
		); err != nil {
			return domain.ScheduleTimeline{}, fmt.Errorf(
				"deleting replaced group cycle: %w",
				err,
			)
		}
	}

	if err := tx.Commit(); err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("committing group update: %w", err)
	}
	return s.TimelineByOwnerRevision(ctx, groupID)
}

func validateTimelinePlans(plans []domain.TimelineSegmentPlan, timezone string) error {
	if len(plans) == 0 {
		return errors.New("group requires at least one cycle")
	}
	if len(plans) > domain.MaxTimelineSegments {
		return fmt.Errorf(
			"schedule group supports at most %d cycles",
			domain.MaxTimelineSegments,
		)
	}
	segments := timelineSegmentsFromPlans(plans, nil)
	for index, plan := range plans {
		if strings.TrimSpace(plan.Schedule.Title) == "" {
			return fmt.Errorf("cycle %d title is required", index+1)
		}
	}
	return schedule.ValidateTimeline(domain.ScheduleTimeline{
		Timezone: timezone,
		Segments: segments,
	})
}

func timelineSegmentsFromPlans(
	plans []domain.TimelineSegmentPlan,
	resolved []domain.Schedule,
) []domain.TimelineSegment {
	segments := make([]domain.TimelineSegment, 0, len(plans))
	for index, plan := range plans {
		current := plan.Schedule
		if index < len(resolved) {
			current = resolved[index]
		}
		segments = append(segments, domain.TimelineSegment{
			RevisionID: current.RevisionID,
			Sequence:   index,
			Title:      current.Title,
			StartDay:   plan.StartDay,
			EndDay:     plan.EndDay,
			Schedule:   current,
		})
	}
	return segments
}

// TimelineByOwnerRevision resolves a group by its stable group ID. The method
// name is retained as a compatibility shim for older administrative URLs.
func (s *Store) TimelineByOwnerRevision(
	ctx context.Context,
	groupID int64,
) (domain.ScheduleTimeline, error) {
	var (
		group  domain.ScheduleTimeline
		active int
	)
	err := s.db.QueryRowContext(
		ctx,
		`SELECT id, title, timezone, is_active
		 FROM schedule_groups
		 WHERE id = ?`,
		groupID,
	).Scan(
		&group.GroupID,
		&group.Title,
		&group.Timezone,
		&active,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ScheduleTimeline{}, ErrNotFound
	}
	if err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("querying schedule group: %w", err)
	}
	group.Active = active == 1

	rows, err := s.db.QueryContext(
		ctx,
		`SELECT revision_id, sequence, start_day, end_day
		 FROM schedule_group_members
		 WHERE group_id = ?
		 ORDER BY sequence`,
		groupID,
	)
	if err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("querying group members: %w", err)
	}
	type memberMeta struct {
		revisionID int64
		sequence   int
		startDay   int
		endDay     int
	}
	metas := make([]memberMeta, 0, 4)
	for rows.Next() {
		var meta memberMeta
		if err := rows.Scan(
			&meta.revisionID,
			&meta.sequence,
			&meta.startDay,
			&meta.endDay,
		); err != nil {
			rows.Close()
			return domain.ScheduleTimeline{}, fmt.Errorf("scanning group member: %w", err)
		}
		metas = append(metas, meta)
	}
	if err := rows.Close(); err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("closing group member rows: %w", err)
	}
	if err := rows.Err(); err != nil {
		return domain.ScheduleTimeline{}, fmt.Errorf("iterating group members: %w", err)
	}
	if len(metas) == 0 {
		return domain.ScheduleTimeline{}, ErrNotFound
	}

	group.Segments = make([]domain.TimelineSegment, 0, len(metas))
	for _, meta := range metas {
		current, err := s.ScheduleByRevisionID(ctx, meta.revisionID)
		if err != nil {
			return domain.ScheduleTimeline{}, fmt.Errorf(
				"loading group member %d: %w",
				meta.revisionID,
				err,
			)
		}
		group.Segments = append(group.Segments, domain.TimelineSegment{
			RevisionID: current.RevisionID,
			Sequence:   meta.sequence,
			Title:      current.Title,
			StartDay:   meta.startDay,
			EndDay:     meta.endDay,
			Schedule:   current,
		})
	}
	return group, nil
}

// DeleteTimelineSegment removes one date segment. The gap is absorbed by the
// previous segment, or by the next segment when the first one is removed.
func (s *Store) DeleteTimelineSegment(
	ctx context.Context,
	groupID int64,
	revisionID int64,
) (domain.TimelineSegment, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.TimelineSegment{}, fmt.Errorf("starting member deletion: %w", err)
	}
	defer rollback(tx)

	rows, err := tx.QueryContext(
		ctx,
		`SELECT m.revision_id, m.sequence, m.start_day, m.end_day, r.title
		 FROM schedule_group_members m
		 JOIN schedule_revisions r ON r.id = m.revision_id
		 WHERE m.group_id = ?
		 ORDER BY m.sequence`,
		groupID,
	)
	if err != nil {
		return domain.TimelineSegment{}, fmt.Errorf("querying group members: %w", err)
	}
	type member struct {
		revisionID int64
		sequence   int
		startDay   int
		endDay     int
		title      string
	}
	members := make([]member, 0, 4)
	for rows.Next() {
		var item member
		if err := rows.Scan(
			&item.revisionID,
			&item.sequence,
			&item.startDay,
			&item.endDay,
			&item.title,
		); err != nil {
			rows.Close()
			return domain.TimelineSegment{}, fmt.Errorf("scanning group member: %w", err)
		}
		members = append(members, item)
	}
	if err := rows.Close(); err != nil {
		return domain.TimelineSegment{}, fmt.Errorf("closing group member rows: %w", err)
	}
	if err := rows.Err(); err != nil {
		return domain.TimelineSegment{}, fmt.Errorf("iterating group members: %w", err)
	}
	if len(members) == 0 {
		return domain.TimelineSegment{}, ErrNotFound
	}
	targetIndex := -1
	for index, item := range members {
		if item.revisionID == revisionID {
			targetIndex = index
			break
		}
	}
	if targetIndex < 0 {
		return domain.TimelineSegment{}, ErrNotFound
	}
	if len(members) <= 1 {
		return domain.TimelineSegment{}, ErrLastTimelineSegment
	}
	target := members[targetIndex]

	remaining := make([]member, 0, len(members)-1)
	for index, item := range members {
		if index == targetIndex {
			continue
		}
		remaining = append(remaining, item)
	}
	if targetIndex > 0 {
		previous := &remaining[targetIndex-1]
		previous.endDay = target.endDay
	} else {
		next := &remaining[0]
		next.startDay = target.startDay
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM schedule_group_members WHERE group_id = ?`,
		groupID,
	); err != nil {
		return domain.TimelineSegment{}, fmt.Errorf("clearing group members: %w", err)
	}
	for index, item := range remaining {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO schedule_group_members (
			   group_id, revision_id, sequence, start_day, end_day
			 ) VALUES (?, ?, ?, ?, ?)`,
			groupID,
			item.revisionID,
			index,
			item.startDay,
			item.endDay,
		); err != nil {
			return domain.TimelineSegment{}, fmt.Errorf("rewriting group segment: %w", err)
		}
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE schedule_groups
		 SET primary_revision_id = ?, updated_at = ?
		 WHERE id = ?`,
		remaining[0].revisionID,
		s.now().Unix(),
		groupID,
	); err != nil {
		return domain.TimelineSegment{}, fmt.Errorf("updating group anchor cycle: %w", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM schedule_revisions WHERE id = ?`,
		revisionID,
	); err != nil {
		return domain.TimelineSegment{}, fmt.Errorf("deleting member schedule: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return domain.TimelineSegment{}, fmt.Errorf("committing member deletion: %w", err)
	}
	return domain.TimelineSegment{
		RevisionID: revisionID,
		Sequence:   target.sequence,
		Title:      target.title,
		StartDay:   target.startDay,
		EndDay:     target.endDay,
	}, nil
}

// RenameCycle changes only the administrator-facing group title.
func (s *Store) RenameCycle(ctx context.Context, groupID int64, title string) error {
	result, err := s.db.ExecContext(
		ctx,
		`UPDATE schedule_groups SET title = ?, updated_at = ? WHERE id = ?`,
		title,
		s.now().Unix(),
		groupID,
	)
	if err != nil {
		return fmt.Errorf("renaming schedule group: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("reading group rename result: %w", err)
	}
	if affected != 1 {
		return ErrNotFound
	}
	return nil
}

// SetCycleActive pauses or restores one group and revokes its employee sessions.
func (s *Store) SetCycleActive(
	ctx context.Context,
	groupID int64,
	active bool,
) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("starting group status transaction: %w", err)
	}
	defer rollback(tx)

	var current int
	err = tx.QueryRowContext(
		ctx,
		`SELECT is_active FROM schedule_groups WHERE id = ?`,
		groupID,
	).Scan(&current)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("querying group status: %w", err)
	}
	currentActive := current == 1
	if currentActive == active {
		return false, nil
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE schedule_groups SET is_active = ?, updated_at = ? WHERE id = ?`,
		active,
		s.now().Unix(),
		groupID,
	); err != nil {
		return false, fmt.Errorf("updating group status: %w", err)
	}
	if !active {
		if _, err := tx.ExecContext(
			ctx,
			`DELETE FROM sessions
			 WHERE role = 'employee' AND schedule_revision_id = ?`,
			groupID,
		); err != nil {
			return false, fmt.Errorf("invalidating disabled group sessions: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("committing group status: %w", err)
	}
	return true, nil
}

// DeleteCycle permanently removes an entire group and all of its members.
func (s *Store) DeleteCycle(ctx context.Context, groupID int64) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("starting group deletion transaction: %w", err)
	}
	defer rollback(tx)

	var title string
	err = tx.QueryRowContext(
		ctx,
		`SELECT title FROM schedule_groups WHERE id = ?`,
		groupID,
	).Scan(&title)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("querying group for deletion: %w", err)
	}

	rows, err := tx.QueryContext(
		ctx,
		`SELECT revision_id FROM schedule_group_members
		 WHERE group_id = ? ORDER BY sequence`,
		groupID,
	)
	if err != nil {
		return "", fmt.Errorf("querying group members for deletion: %w", err)
	}
	revisionIDs := make([]int64, 0, 4)
	for rows.Next() {
		var revisionID int64
		if err := rows.Scan(&revisionID); err != nil {
			rows.Close()
			return "", fmt.Errorf("scanning group member for deletion: %w", err)
		}
		revisionIDs = append(revisionIDs, revisionID)
	}
	if err := rows.Close(); err != nil {
		return "", fmt.Errorf("closing group deletion rows: %w", err)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("iterating group deletion rows: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM sessions
		 WHERE role = 'employee' AND schedule_revision_id = ?`,
		groupID,
	); err != nil {
		return "", fmt.Errorf("deleting group sessions: %w", err)
	}
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM schedule_groups WHERE id = ?`,
		groupID,
	); err != nil {
		return "", fmt.Errorf("deleting schedule group: %w", err)
	}
	for _, revisionID := range revisionIDs {
		if _, err := tx.ExecContext(
			ctx,
			`DELETE FROM schedule_revisions WHERE id = ?`,
			revisionID,
		); err != nil {
			return "", fmt.Errorf("deleting group member revision: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("committing group deletion: %w", err)
	}
	return title, nil
}

// ScheduleByRevisionID returns one immutable cycle.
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

// AccessCodeCandidate resolves a code lookup digest to its group credential.
func (s *Store) AccessCodeCandidate(
	ctx context.Context,
	codeLookup string,
) (domain.AccessCodeRecord, error) {
	record, err := s.scanAccessCode(s.db.QueryRowContext(
		ctx,
		`SELECT a.group_id, g.is_active, a.code_hash, a.code_lookup,
		        a.version, a.generation_count, a.use_count, a.updated_at,
		        a.last_used_at
		 FROM access_codes a
		 JOIN schedule_groups g ON g.id = a.group_id
		 WHERE a.code_lookup = ? AND a.code_lookup <> ''`,
		codeLookup,
	))
	if err == nil {
		return record, nil
	}
	if !errors.Is(err, ErrNotConfigured) {
		return domain.AccessCodeRecord{}, err
	}

	return s.scanAccessCode(s.db.QueryRowContext(
		ctx,
		`SELECT a.group_id, g.is_active, a.code_hash, a.code_lookup,
		        a.version, a.generation_count, a.use_count, a.updated_at,
		        a.last_used_at
		 FROM access_codes a
		 JOIN schedule_groups g ON g.id = a.group_id
		 WHERE a.code_lookup = ''
		 ORDER BY a.updated_at DESC
		 LIMIT 1`,
	))
}

// AccessCodeForRevision resolves a group's access-code metadata. The parameter
// name is retained for compatibility with the former owner-revision API.
func (s *Store) AccessCodeForRevision(
	ctx context.Context,
	groupID int64,
) (domain.AccessCodeRecord, error) {
	return s.scanAccessCode(s.db.QueryRowContext(
		ctx,
		`SELECT a.group_id, g.is_active, a.code_hash, a.code_lookup,
		        a.version, a.generation_count, a.use_count, a.updated_at,
		        a.last_used_at
		 FROM access_codes a
		 JOIN schedule_groups g ON g.id = a.group_id
		 WHERE a.group_id = ?`,
		groupID,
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
		&record.GroupID,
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

// SetCycleAccessCode rotates one group code and revokes only its sessions.
func (s *Store) SetCycleAccessCode(
	ctx context.Context,
	groupID int64,
	codeHash string,
	codeLookup string,
) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("starting access code transaction: %w", err)
	}
	defer rollback(tx)

	current, err := s.accessCodeForGroupTx(ctx, tx, groupID)
	if err != nil {
		return 0, err
	}
	if current.CodeLookup == codeLookup {
		return 0, ErrAccessCodeExists
	}
	if err := ensureAccessCodeAvailable(ctx, tx, codeLookup, groupID); err != nil {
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
		 WHERE group_id = ?`,
		codeHash,
		codeLookup,
		s.now().Unix(),
		groupID,
	)
	if err != nil {
		if isAccessCodeConflict(err) {
			return 0, ErrAccessCodeExists
		}
		return 0, fmt.Errorf("updating group access code: %w", err)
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
		groupID,
	); err != nil {
		return 0, fmt.Errorf("invalidating group employee sessions: %w", err)
	}

	var version int64
	if err := tx.QueryRowContext(
		ctx,
		`SELECT version FROM access_codes WHERE group_id = ?`,
		groupID,
	).Scan(&version); err != nil {
		return 0, fmt.Errorf("reading updated access code version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("committing access code update: %w", err)
	}
	return version, nil
}

func (s *Store) accessCodeForGroupTx(
	ctx context.Context,
	tx *sql.Tx,
	groupID int64,
) (domain.AccessCodeRecord, error) {
	var (
		record     domain.AccessCodeRecord
		active     int
		updatedAt  int64
		lastUsedAt sql.NullInt64
	)
	err := tx.QueryRowContext(
		ctx,
		`SELECT a.group_id, g.is_active, a.code_hash, a.code_lookup,
		        a.version, a.generation_count, a.use_count, a.updated_at,
		        a.last_used_at
		 FROM access_codes a
		 JOIN schedule_groups g ON g.id = a.group_id
		 WHERE a.group_id = ?`,
		groupID,
	).Scan(
		&record.GroupID,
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
		return domain.AccessCodeRecord{}, fmt.Errorf("querying group access code: %w", err)
	}
	record.Active = active == 1
	record.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	if lastUsedAt.Valid {
		lastUsed := time.Unix(lastUsedAt.Int64, 0).UTC()
		record.LastUsedAt = &lastUsed
	}
	return record, nil
}

// RecordAccessCodeUse increments the successful-login group counter.
func (s *Store) RecordAccessCodeUse(ctx context.Context, groupID int64) error {
	result, err := s.db.ExecContext(
		ctx,
		`UPDATE access_codes
		 SET use_count = use_count + 1, last_used_at = ?
		 WHERE group_id = ?`,
		s.now().Unix(),
		groupID,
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

// ListCycleSummaries returns every group with access-code statistics.
func (s *Store) ListCycleSummaries(ctx context.Context) ([]domain.CycleSummary, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT g.id, g.title, g.timezone,
		        g.created_at, g.updated_at, g.is_active,
		        (SELECT COUNT(*) FROM schedule_entries e
		         WHERE e.revision_id = g.primary_revision_id),
		        a.version, a.generation_count, a.use_count, a.last_used_at,
		        (SELECT COUNT(*) FROM schedule_group_members m
		         WHERE m.group_id = g.id)
		 FROM schedule_groups g
		 JOIN access_codes a ON a.group_id = g.id
		 ORDER BY g.is_active DESC, g.updated_at DESC, g.id DESC`,
	)
	if err != nil {
		return nil, fmt.Errorf("listing groups: %w", err)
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
			&cycle.GroupID,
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
			return nil, fmt.Errorf("scanning group summary: %w", err)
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
		return nil, fmt.Errorf("iterating groups: %w", err)
	}
	return cycles, nil
}

func ensureAccessCodeAvailable(
	ctx context.Context,
	tx *sql.Tx,
	codeLookup string,
	exceptGroupID int64,
) error {
	var existing int
	err := tx.QueryRowContext(
		ctx,
		`SELECT COUNT(*)
		 FROM access_codes
		 WHERE code_lookup = ?
		   AND code_lookup <> ''
		   AND group_id <> ?`,
		codeLookup,
		exceptGroupID,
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
