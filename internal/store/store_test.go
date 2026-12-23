package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

func TestAdminAndCycleAccessCodeLifecycle(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	persistence, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer persistence.Close()

	created, err := persistence.BootstrapAdmin(ctx, "operator", "admin-hash")
	if err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}
	if !created {
		t.Fatal("BootstrapAdmin() did not create the first account")
	}

	created, err = persistence.BootstrapAdmin(ctx, "replacement", "replacement")
	if err != nil {
		t.Fatalf("second BootstrapAdmin() error = %v", err)
	}
	if created {
		t.Fatal("BootstrapAdmin() overwrote the existing account")
	}

	account, err := persistence.AdminByUsername(ctx, "operator")
	if err != nil {
		t.Fatalf("AdminByUsername() error = %v", err)
	}
	if account.Username != "operator" || account.PasswordHash != "admin-hash" {
		t.Fatalf("administrator = %#v", account)
	}

	first, err := persistence.PublishCycle(
		ctx,
		testSchedule("周期一", "北闸"),
		"code-one-hash",
		"lookup-one",
	)
	if err != nil {
		t.Fatalf("PublishCycle(first) error = %v", err)
	}
	second, err := persistence.PublishCycle(
		ctx,
		testSchedule("周期二", "南门"),
		"code-two-hash",
		"lookup-two",
	)
	if err != nil {
		t.Fatalf("PublishCycle(second) error = %v", err)
	}

	_, err = persistence.PublishCycle(
		ctx,
		testSchedule("重复访问码", "东门"),
		"duplicate-hash",
		"lookup-one",
	)
	if !errors.Is(err, ErrAccessCodeExists) {
		t.Fatalf("duplicate PublishCycle() error = %v, want ErrAccessCodeExists", err)
	}

	firstSession := employeeSession("first-token", first.RevisionID, 1)
	secondSession := employeeSession("second-token", second.RevisionID, 1)
	if err := persistence.CreateSession(ctx, firstSession); err != nil {
		t.Fatalf("CreateSession(first) error = %v", err)
	}
	if err := persistence.CreateSession(ctx, secondSession); err != nil {
		t.Fatalf("CreateSession(second) error = %v", err)
	}

	if err := persistence.RecordAccessCodeUse(ctx, first.RevisionID); err != nil {
		t.Fatalf("RecordAccessCodeUse() error = %v", err)
	}
	if err := persistence.RecordAccessCodeUse(ctx, first.RevisionID); err != nil {
		t.Fatalf("second RecordAccessCodeUse() error = %v", err)
	}

	summaries, err := persistence.ListCycleSummaries(ctx)
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	if len(summaries) != 2 {
		t.Fatalf("cycle count = %d, want 2", len(summaries))
	}
	var firstSummary domain.CycleSummary
	for _, summary := range summaries {
		if summary.GroupID == first.RevisionID {
			firstSummary = summary
		}
	}
	if firstSummary.UseCount != 2 || firstSummary.GenerationCount != 1 {
		t.Fatalf("first cycle summary = %#v", firstSummary)
	}

	version, err := persistence.SetCycleAccessCode(
		ctx,
		second.RevisionID,
		"code-two-new-hash",
		"lookup-two-new",
	)
	if err != nil {
		t.Fatalf("SetCycleAccessCode() error = %v", err)
	}
	if version != 2 {
		t.Fatalf("access code version = %d, want 2", version)
	}

	if _, err := persistence.Session(ctx, firstSession.TokenHash); err != nil {
		t.Fatalf("first cycle session was unexpectedly removed: %v", err)
	}
	if _, err := persistence.Session(ctx, secondSession.TokenHash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second cycle session error = %v, want ErrNotFound", err)
	}

	record, err := persistence.AccessCodeForRevision(ctx, second.RevisionID)
	if err != nil {
		t.Fatalf("AccessCodeForRevision() error = %v", err)
	}
	if record.Version != 2 || record.GenerationCount != 2 || record.CodeLookup != "lookup-two-new" {
		t.Fatalf("rotated access code = %#v", record)
	}

	candidate, err := persistence.AccessCodeCandidate(ctx, "lookup-two-new")
	if err != nil {
		t.Fatalf("AccessCodeCandidate() error = %v", err)
	}
	if candidate.GroupID != second.RevisionID {
		t.Fatalf("candidate group = %d, want %d", candidate.GroupID, second.RevisionID)
	}

	schedule, err := persistence.ScheduleByRevisionID(ctx, first.RevisionID)
	if err != nil {
		t.Fatalf("ScheduleByRevisionID() error = %v", err)
	}
	if schedule.Title != "周期一" || len(schedule.Entries) != 2 {
		t.Fatalf("schedule = %#v", schedule)
	}
}

func TestResetAdminPasswordRevokesAdminSessionsAtomically(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	persistence, err := Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer persistence.Close()

	created, err := persistence.BootstrapAdmin(ctx, "operator", "old-hash")
	if err != nil || !created {
		t.Fatalf("BootstrapAdmin() = %v, %v", created, err)
	}

	adminSession := domain.Session{
		TokenHash: "admin-session",
		Role:      domain.RoleAdmin,
		CSRFToken: "admin-csrf",
		CreatedAt: time.Now().UTC(),
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}
	employeeSession := employeeSession("employee-session", 1, 1)
	for _, session := range []domain.Session{adminSession, employeeSession} {
		if err := persistence.CreateSession(ctx, session); err != nil {
			t.Fatalf("CreateSession(%s) error = %v", session.TokenHash, err)
		}
	}

	username, err := persistence.ResetAdminPassword(ctx, "new-hash")
	if err != nil {
		t.Fatalf("ResetAdminPassword() error = %v", err)
	}
	if username != "operator" {
		t.Fatalf("ResetAdminPassword() username = %q, want operator", username)
	}

	account, err := persistence.AdminAccount(ctx)
	if err != nil {
		t.Fatalf("AdminAccount() error = %v", err)
	}
	if account.PasswordHash != "new-hash" {
		t.Fatalf("administrator hash = %q, want new-hash", account.PasswordHash)
	}

	if _, err := persistence.Session(ctx, adminSession.TokenHash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("admin session lookup error = %v, want ErrNotFound", err)
	}
	if _, err := persistence.Session(ctx, employeeSession.TokenHash); err != nil {
		t.Fatalf("employee session was removed: %v", err)
	}

	var (
		event      string
		detailJSON string
	)
	if err := persistence.db.QueryRowContext(
		ctx,
		`SELECT event, detail_json
		 FROM audit_log
		 WHERE event = 'admin.password_reset'
		 ORDER BY id DESC LIMIT 1`,
	).Scan(&event, &detailJSON); err != nil {
		t.Fatalf("reading reset audit event: %v", err)
	}
	var detail map[string]any
	if err := json.Unmarshal([]byte(detailJSON), &detail); err != nil {
		t.Fatalf("decoding reset audit detail: %v", err)
	}
	if event != "admin.password_reset" ||
		detail["username"] != "operator" ||
		detail["source"] != "local_cli" {
		t.Fatalf("reset audit = event %q detail %#v", event, detail)
	}
}

func TestCycleRenameDisableAndDelete(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	persistence, err := Open(ctx, filepath.Join(t.TempDir(), "cycle-management.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer persistence.Close()

	first, err := persistence.PublishCycle(
		ctx,
		testSchedule("周期一", "北闸"),
		"code-one-hash",
		"lookup-one",
	)
	if err != nil {
		t.Fatalf("PublishCycle(first) error = %v", err)
	}
	second, err := persistence.PublishCycle(
		ctx,
		testSchedule("周期二", "南门"),
		"code-two-hash",
		"lookup-two",
	)
	if err != nil {
		t.Fatalf("PublishCycle(second) error = %v", err)
	}

	firstSession := employeeSession("first-management-token", first.RevisionID, 1)
	secondSession := employeeSession("second-management-token", second.RevisionID, 1)
	for _, session := range []domain.Session{firstSession, secondSession} {
		if err := persistence.CreateSession(ctx, session); err != nil {
			t.Fatalf("CreateSession() error = %v", err)
		}
	}

	if err := persistence.RenameCycle(ctx, first.RevisionID, "春节值班"); err != nil {
		t.Fatalf("RenameCycle() error = %v", err)
	}
	renamed, err := persistence.TimelineByOwnerRevision(ctx, first.RevisionID)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() error = %v", err)
	}
	if renamed.Title != "春节值班" {
		t.Fatalf("renamed title = %q", renamed.Title)
	}

	changed, err := persistence.SetCycleActive(ctx, first.RevisionID, false)
	if err != nil {
		t.Fatalf("SetCycleActive(disable) error = %v", err)
	}
	if !changed {
		t.Fatal("SetCycleActive(disable) reported no change")
	}
	if _, err := persistence.Session(ctx, firstSession.TokenHash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disabled cycle session error = %v, want ErrNotFound", err)
	}
	if _, err := persistence.Session(ctx, secondSession.TokenHash); err != nil {
		t.Fatalf("other cycle session was removed: %v", err)
	}

	disabledCode, err := persistence.AccessCodeCandidate(ctx, "lookup-one")
	if err != nil {
		t.Fatalf("AccessCodeCandidate(disabled) error = %v", err)
	}
	if disabledCode.Active {
		t.Fatal("disabled access code is active")
	}

	changed, err = persistence.SetCycleActive(ctx, first.RevisionID, true)
	if err != nil {
		t.Fatalf("SetCycleActive(enable) error = %v", err)
	}
	if !changed {
		t.Fatal("SetCycleActive(enable) reported no change")
	}
	enabledCode, err := persistence.AccessCodeCandidate(ctx, "lookup-one")
	if err != nil {
		t.Fatalf("AccessCodeCandidate(enabled) error = %v", err)
	}
	if !enabledCode.Active {
		t.Fatal("enabled access code is inactive")
	}

	deletedTitle, err := persistence.DeleteCycle(ctx, second.RevisionID)
	if err != nil {
		t.Fatalf("DeleteCycle() error = %v", err)
	}
	if deletedTitle != "周期二" {
		t.Fatalf("deleted title = %q", deletedTitle)
	}
	if _, err := persistence.ScheduleByRevisionID(ctx, second.RevisionID); !errors.Is(
		err,
		ErrNotFound,
	) {
		t.Fatalf("deleted schedule error = %v, want ErrNotFound", err)
	}
	if _, err := persistence.AccessCodeForRevision(ctx, second.RevisionID); !errors.Is(
		err,
		ErrNotConfigured,
	) {
		t.Fatalf("deleted access code error = %v, want ErrNotConfigured", err)
	}
	if _, err := persistence.Session(ctx, secondSession.TokenHash); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted cycle session error = %v, want ErrNotFound", err)
	}

	summaries, err := persistence.ListCycleSummaries(ctx)
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	if len(summaries) != 1 || summaries[0].GroupID != first.RevisionID {
		t.Fatalf("remaining cycles = %#v", summaries)
	}
}

func TestPublishTimelineAppendPreservesExistingSchedule(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	persistence, err := Open(ctx, filepath.Join(t.TempDir(), "timeline.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer persistence.Close()

	firstSchedule := testSchedule("旧周期", "北闸")
	secondSchedule := testSchedule("新周期", "南门")
	timeline, err := persistence.PublishTimeline(
		ctx,
		"合并时间线",
		"Asia/Shanghai",
		[]domain.TimelineSegmentPlan{
			{Schedule: firstSchedule, StartDay: 1, EndDay: 10},
			{Schedule: secondSchedule, StartDay: 11, EndDay: 31},
		},
		"timeline-code-hash",
		"timeline-code-lookup",
	)
	if err != nil {
		t.Fatalf("PublishTimeline() error = %v", err)
	}
	if len(timeline.Segments) != 2 || timeline.GroupID == 0 {
		t.Fatalf("timeline = %#v", timeline)
	}

	thirdSchedule := testSchedule("追加周期", "东门")
	updated, err := persistence.UpdateTimeline(
		ctx,
		timeline.GroupID,
		[]domain.TimelineSegmentPlan{
			{
				Schedule: timeline.Segments[0].Schedule,
				StartDay: 1,
				EndDay:   10,
			},
			{
				Schedule: timeline.Segments[1].Schedule,
				StartDay: 11,
				EndDay:   20,
			},
			{Schedule: thirdSchedule, StartDay: 21, EndDay: 31},
		},
	)
	if err != nil {
		t.Fatalf("UpdateTimeline() error = %v", err)
	}
	if len(updated.Segments) != 3 {
		t.Fatalf("segment count = %d, want 3", len(updated.Segments))
	}
	if updated.Segments[0].Schedule.Entries[0].PostText != "北闸" {
		t.Fatalf("existing schedule was overwritten: %#v", updated.Segments[0].Schedule)
	}
	if updated.Segments[2].StartDay != 21 || updated.Segments[2].EndDay != 31 {
		t.Fatalf("appended segment range = %#v", updated.Segments[2])
	}
	if updated.Segments[0].RevisionID != timeline.Segments[0].RevisionID {
		t.Fatalf("existing revision id changed: %d", updated.Segments[0].RevisionID)
	}

	summaries, err := persistence.ListCycleSummaries(ctx)
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	if len(summaries) != 1 || summaries[0].MemberCount != 3 {
		t.Fatalf("timeline summaries = %#v", summaries)
	}
}

func TestDeleteTimelineSegmentOnlyRemovesSelectedMember(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	persistence, err := Open(ctx, filepath.Join(t.TempDir(), "delete-timeline.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer persistence.Close()

	timeline, err := persistence.PublishTimeline(
		ctx,
		"可删除时间线",
		"Asia/Shanghai",
		[]domain.TimelineSegmentPlan{
			{Schedule: testSchedule("首周期", "北闸"), StartDay: 1, EndDay: 10},
			{Schedule: testSchedule("中间周期", "南门"), StartDay: 11, EndDay: 20},
			{Schedule: testSchedule("末尾周期", "东门"), StartDay: 21, EndDay: 31},
		},
		"timeline-delete-hash",
		"timeline-delete-lookup",
	)
	if err != nil {
		t.Fatalf("PublishTimeline() error = %v", err)
	}

	session := employeeSession("timeline-owner-session", timeline.GroupID, 1)
	if err := persistence.CreateSession(ctx, session); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}

	deleted, err := persistence.DeleteTimelineSegment(
		ctx,
		timeline.GroupID,
		timeline.Segments[1].RevisionID,
	)
	if err != nil {
		t.Fatalf("DeleteTimelineSegment(middle) error = %v", err)
	}
	if deleted.Title != "中间周期" || deleted.Sequence != 1 {
		t.Fatalf("deleted segment = %#v", deleted)
	}

	updated, err := persistence.TimelineByOwnerRevision(ctx, timeline.GroupID)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() error = %v", err)
	}
	if len(updated.Segments) != 2 {
		t.Fatalf("segment count = %d, want 2", len(updated.Segments))
	}
	if updated.Segments[0].Schedule.Entries[0].PostText != "北闸" ||
		updated.Segments[1].Schedule.Entries[0].PostText != "东门" ||
		updated.Segments[1].Sequence != 1 {
		t.Fatalf("remaining segments were modified: %#v", updated.Segments)
	}
	if updated.Segments[0].StartDay != 1 || updated.Segments[0].EndDay != 20 ||
		updated.Segments[1].StartDay != 21 || updated.Segments[1].EndDay != 31 {
		t.Fatalf("gap was not absorbed by the previous segment: %#v", updated.Segments)
	}
	if _, err := persistence.ScheduleByRevisionID(
		ctx,
		timeline.Segments[1].RevisionID,
	); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted schedule error = %v, want ErrNotFound", err)
	}
	if _, err := persistence.Session(ctx, session.TokenHash); err != nil {
		t.Fatalf("owner session was removed: %v", err)
	}
	if _, err := persistence.AccessCodeForRevision(
		ctx,
		timeline.GroupID,
	); err != nil {
		t.Fatalf("owner access code was removed: %v", err)
	}

	if _, err := persistence.DeleteTimelineSegment(
		ctx,
		timeline.GroupID,
		updated.Segments[0].RevisionID,
	); err != nil {
		t.Fatalf("DeleteTimelineSegment(primary) error = %v", err)
	}
	updated, err = persistence.TimelineByOwnerRevision(ctx, timeline.GroupID)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() after primary delete error = %v", err)
	}
	if len(updated.Segments) != 1 ||
		updated.Segments[0].Sequence != 0 ||
		updated.Segments[0].StartDay != 1 ||
		updated.Segments[0].EndDay != 31 {
		t.Fatalf("group after primary delete = %#v", updated)
	}

	if _, err := persistence.DeleteTimelineSegment(
		ctx,
		timeline.GroupID,
		updated.Segments[0].RevisionID,
	); !errors.Is(err, ErrLastTimelineSegment) {
		t.Fatalf("last member deletion error = %v, want ErrLastTimelineSegment", err)
	}
}

func TestMigrationFromTimelineSchemaCreatesParallelGroup(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v5.db")
	db, err := sql.Open(driverName, path)
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}

	for version := 1; version <= 5; version++ {
		name := fmt.Sprintf("migrations/%03d_%s.sql", version, map[int]string{
			1: "init",
			2: "cycles",
			3: "cycle_management",
			4: "duplicate_posts",
			5: "timelines",
		}[version])
		migration, readErr := fs.ReadFile(migrationFS, name)
		if readErr != nil {
			db.Close()
			t.Fatalf("reading migration %d: %v", version, readErr)
		}
		if _, execErr := db.ExecContext(ctx, string(migration)); execErr != nil {
			db.Close()
			t.Fatalf("applying migration %d: %v", version, execErr)
		}
	}

	now := time.Now().Unix()
	for revisionID, title := range map[int]string{1: "主周期", 2: "并行周期"} {
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO schedule_revisions (
			   id, revision_no, title, timezone, source_sha256,
			   published_at, is_active, updated_at
			 ) VALUES (?, ?, ?, 'Asia/Shanghai', ?, ?, 1, ?)`,
			revisionID,
			revisionID,
			title,
			fmt.Sprintf("source-%d", revisionID),
			now,
			now,
		); err != nil {
			db.Close()
			t.Fatalf("inserting revision %d: %v", revisionID, err)
		}
		if _, err := db.ExecContext(
			ctx,
			`INSERT INTO schedule_entries (
			   revision_id, phase, kind, raw_name, export_label, post_text,
			   start_time, end_time, end_day_offset
			 ) VALUES (?, 0, 'work', '白班', '白班', ?, '08:00', '20:00', 0)`,
			revisionID,
			fmt.Sprintf("岗位%d", revisionID),
		); err != nil {
			db.Close()
			t.Fatalf("inserting entry %d: %v", revisionID, err)
		}
	}
	if _, err := db.ExecContext(
		ctx,
		`INSERT INTO access_codes (
		   revision_id, code_hash, code_lookup, version, generation_count,
		   use_count, created_at, updated_at
		 ) VALUES (1, 'hash', 'lookup', 1, 1, 0, ?, ?)`,
		now,
		now,
	); err != nil {
		db.Close()
		t.Fatalf("inserting access code: %v", err)
	}
	if _, err := db.ExecContext(
		ctx,
		`DELETE FROM schedule_timeline_segments;
		 INSERT INTO schedule_timeline_segments (
		   owner_revision_id, revision_id, sequence, start_date, end_date
		 ) VALUES
		   (1, 1, 0, '2026-10-01', '2026-10-15'),
		   (1, 2, 1, '2026-10-16', '2026-10-31')`,
	); err != nil {
		db.Close()
		t.Fatalf("building v5 timeline: %v", err)
	}
	if _, err := db.ExecContext(ctx, `PRAGMA user_version = 5`); err != nil {
		db.Close()
		t.Fatalf("setting schema version: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("closing v5 database: %v", err)
	}

	persistence, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open(v5) error = %v", err)
	}
	defer persistence.Close()

	group, err := persistence.TimelineByOwnerRevision(ctx, 1)
	if err != nil {
		t.Fatalf("TimelineByOwnerRevision() error = %v", err)
	}
	if group.GroupID != 1 || len(group.Segments) != 2 {
		t.Fatalf("migrated group = %#v", group)
	}
	if group.Segments[0].StartDay != 1 || group.Segments[0].EndDay != 15 ||
		group.Segments[1].StartDay != 16 || group.Segments[1].EndDay != 31 {
		t.Fatalf("migrated ranges = %#v", group.Segments)
	}
	access, err := persistence.AccessCodeForRevision(ctx, group.GroupID)
	if err != nil {
		t.Fatalf("AccessCodeForRevision() error = %v", err)
	}
	if access.GroupID != group.GroupID {
		t.Fatalf("migrated access group = %d, want %d", access.GroupID, group.GroupID)
	}
}

func testSchedule(title string, post string) domain.Schedule {
	return domain.Schedule{
		Title:        title,
		Timezone:     "Asia/Shanghai",
		SourceSHA256: "source-" + title,
		Entries: []domain.Entry{
			{
				Phase:        0,
				Kind:         domain.ShiftWork,
				RawName:      "白班",
				ExportLabel:  domain.ExportDay,
				PostText:     post,
				StartTime:    "08:00",
				EndTime:      "20:00",
				EndDayOffset: 0,
			},
			{
				Phase:        1,
				Kind:         domain.ShiftOff,
				RawName:      "休息",
				ExportLabel:  domain.ExportBlank,
				StartTime:    "00:00",
				EndTime:      "00:00",
				EndDayOffset: 0,
			},
		},
	}
}

func employeeSession(token string, groupID int64, version int64) domain.Session {
	return domain.Session{
		TokenHash:         token,
		Role:              domain.RoleEmployee,
		CSRFToken:         "csrf-" + token,
		ScheduleGroupID:   groupID,
		AccessCodeVersion: version,
		CreatedAt:         time.Now().UTC(),
		ExpiresAt:         time.Now().Add(time.Hour).UTC(),
	}
}
