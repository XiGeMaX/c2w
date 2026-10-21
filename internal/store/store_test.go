package store

import (
	"context"
	"errors"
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
		if summary.RevisionID == first.RevisionID {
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
	if candidate.RevisionID != second.RevisionID {
		t.Fatalf("candidate revision = %d, want %d", candidate.RevisionID, second.RevisionID)
	}

	schedule, err := persistence.ScheduleByRevisionID(ctx, first.RevisionID)
	if err != nil {
		t.Fatalf("ScheduleByRevisionID() error = %v", err)
	}
	if schedule.Title != "周期一" || len(schedule.Entries) != 2 {
		t.Fatalf("schedule = %#v", schedule)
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
	renamed, err := persistence.ScheduleByRevisionID(ctx, first.RevisionID)
	if err != nil {
		t.Fatalf("ScheduleByRevisionID() error = %v", err)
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
	if len(summaries) != 1 || summaries[0].RevisionID != first.RevisionID {
		t.Fatalf("remaining cycles = %#v", summaries)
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

func employeeSession(token string, revisionID int64, version int64) domain.Session {
	return domain.Session{
		TokenHash:          token,
		Role:               domain.RoleEmployee,
		CSRFToken:          "csrf-" + token,
		ScheduleRevisionID: revisionID,
		AccessCodeVersion:  version,
		CreatedAt:          time.Now().UTC(),
		ExpiresAt:          time.Now().Add(time.Hour).UTC(),
	}
}
