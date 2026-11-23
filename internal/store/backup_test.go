package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBackupRestoreRoundTrip(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	root := t.TempDir()
	persistence, err := Open(ctx, filepath.Join(root, "data", "attendance.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer persistence.Close()

	if _, err := persistence.BootstrapAdmin(ctx, "operator", "admin-hash"); err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}
	first, err := persistence.PublishCycle(
		ctx,
		testSchedule("备份周期一", "北闸"),
		"backup-code-one",
		"backup-lookup-one",
	)
	if err != nil {
		t.Fatalf("PublishCycle(first) error = %v", err)
	}
	second, err := persistence.PublishCycle(
		ctx,
		testSchedule("备份周期二", "南门"),
		"backup-code-two",
		"backup-lookup-two",
	)
	if err != nil {
		t.Fatalf("PublishCycle(second) error = %v", err)
	}

	backupPath := filepath.Join(root, "snapshots", "snapshot.db")
	if err := persistence.Backup(ctx, backupPath); err != nil {
		t.Fatalf("Backup() error = %v", err)
	}
	if info, err := os.Stat(backupPath); err != nil || info.Size() == 0 {
		t.Fatalf("backup file = %v, %v", info, err)
	}

	if _, err := persistence.DeleteCycle(ctx, second.RevisionID); err != nil {
		t.Fatalf("DeleteCycle() error = %v", err)
	}
	if summaries, err := persistence.ListCycleSummaries(ctx); err != nil {
		t.Fatalf("ListCycleSummaries(after delete) error = %v", err)
	} else if len(summaries) != 1 {
		t.Fatalf("cycle count after delete = %d, want 1", len(summaries))
	}

	if err := persistence.Restore(ctx, backupPath); err != nil {
		t.Fatalf("Restore() error = %v", err)
	}

	summaries, err := persistence.ListCycleSummaries(ctx)
	if err != nil {
		t.Fatalf("ListCycleSummaries(restored) error = %v", err)
	}
	if len(summaries) != 2 {
		t.Fatalf("restored cycle count = %d, want 2", len(summaries))
	}
	foundFirst := false
	for _, summary := range summaries {
		if summary.GroupID == first.RevisionID {
			foundFirst = true
		}
	}
	if !foundFirst {
		t.Fatal("restored snapshot is missing the first cycle")
	}

	var restoreAuditCount int
	if err := persistence.db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM audit_log WHERE event = 'admin.data_restored'`,
	).Scan(&restoreAuditCount); err != nil {
		t.Fatalf("reading restore audit count: %v", err)
	}
	if restoreAuditCount != 1 {
		t.Fatalf("restore audit count = %d, want 1", restoreAuditCount)
	}
}

func TestRestoreRejectsInvalidSnapshotWithoutChangingData(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	root := t.TempDir()
	persistence, err := Open(ctx, filepath.Join(root, "attendance.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer persistence.Close()

	if _, err := persistence.PublishCycle(
		ctx,
		testSchedule("保留周期", "北闸"),
		"keep-code",
		"keep-lookup",
	); err != nil {
		t.Fatalf("PublishCycle() error = %v", err)
	}

	invalidPath := filepath.Join(root, "invalid.db")
	if err := os.WriteFile(invalidPath, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}
	if err := persistence.Restore(ctx, invalidPath); err == nil {
		t.Fatal("Restore() accepted an invalid database")
	}

	summaries, err := persistence.ListCycleSummaries(ctx)
	if err != nil {
		t.Fatalf("ListCycleSummaries() error = %v", err)
	}
	if len(summaries) != 1 || summaries[0].Title != "保留周期" {
		t.Fatalf("data changed after rejected restore: %#v", summaries)
	}
}
