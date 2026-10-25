package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zhenbo/duty-attendance/internal/auth"
	"github.com/zhenbo/duty-attendance/internal/config"
	"github.com/zhenbo/duty-attendance/internal/domain"
	"github.com/zhenbo/duty-attendance/internal/store"
)

func TestResetAdminPasswordFromStdin(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "attendance.db")
	persistence, err := store.Open(ctx, databasePath)
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	oldHash, err := auth.HashPassword("old-password")
	if err != nil {
		t.Fatalf("HashPassword(old) error = %v", err)
	}
	if _, err := persistence.BootstrapAdmin(ctx, "operator", oldHash); err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}
	adminSession := domain.Session{
		TokenHash: "existing-admin-session",
		Role:      domain.RoleAdmin,
		CSRFToken: "csrf",
		CreatedAt: time.Now().UTC(),
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}
	if err := persistence.CreateSession(ctx, adminSession); err != nil {
		t.Fatalf("CreateSession() error = %v", err)
	}
	if err := persistence.Close(); err != nil {
		t.Fatalf("closing initial store: %v", err)
	}

	var output bytes.Buffer
	err = resetAdminPassword(
		config.Config{DatabasePath: databasePath},
		[]string{"--password-stdin"},
		strings.NewReader("new-password\n"),
		&output,
		-1,
	)
	if err != nil {
		t.Fatalf("resetAdminPassword() error = %v", err)
	}
	if !strings.Contains(output.String(), "管理员 operator 的密码已重置") ||
		!strings.Contains(output.String(), "全部管理员会话已失效") {
		t.Fatalf("reset output = %q", output.String())
	}

	persistence, err = store.Open(ctx, databasePath)
	if err != nil {
		t.Fatalf("reopening store: %v", err)
	}
	defer persistence.Close()

	account, err := persistence.AdminAccount(ctx)
	if err != nil {
		t.Fatalf("AdminAccount() error = %v", err)
	}
	valid, err := auth.VerifyPassword("new-password", account.PasswordHash)
	if err != nil || !valid {
		t.Fatalf("new password verification = %v, %v", valid, err)
	}
	valid, err = auth.VerifyPassword("old-password", account.PasswordHash)
	if err != nil {
		t.Fatalf("old password verification error = %v", err)
	}
	if valid {
		t.Fatal("old administrator password still matches")
	}
	if _, err := persistence.Session(ctx, adminSession.TokenHash); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("admin session lookup error = %v, want ErrNotFound", err)
	}
}

func TestResetAdminPasswordRejectsShortInputWithoutChangingHash(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "attendance.db")
	persistence, err := store.Open(ctx, databasePath)
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	oldHash, err := auth.HashPassword("old-password")
	if err != nil {
		t.Fatalf("HashPassword() error = %v", err)
	}
	if _, err := persistence.BootstrapAdmin(ctx, "operator", oldHash); err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}

	err = resetAdminPassword(
		config.Config{DatabasePath: databasePath},
		[]string{"--password-stdin"},
		strings.NewReader("short\n"),
		&bytes.Buffer{},
		-1,
	)
	if err == nil || !strings.Contains(err.Error(), "at least 6 characters") {
		t.Fatalf("resetAdminPassword() error = %v, want minimum length error", err)
	}

	account, err := persistence.AdminAccount(ctx)
	if err != nil {
		t.Fatalf("AdminAccount() error = %v", err)
	}
	if account.PasswordHash != oldHash {
		t.Fatal("short password changed the stored administrator hash")
	}
	if err := persistence.Close(); err != nil {
		t.Fatalf("closing store: %v", err)
	}
}

func TestResetAdminPasswordDoesNotCreateMissingDatabase(t *testing.T) {
	t.Parallel()

	databasePath := filepath.Join(t.TempDir(), "missing", "attendance.db")
	err := resetAdminPassword(
		config.Config{DatabasePath: databasePath},
		[]string{"--password-stdin"},
		strings.NewReader("new-password\n"),
		&bytes.Buffer{},
		-1,
	)
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("resetAdminPassword() error = %v, want missing database error", err)
	}
	if _, statErr := os.Stat(databasePath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("missing database was created: %v", statErr)
	}
}

func TestReadResetPasswordRequiresTerminalOrStdinFlag(t *testing.T) {
	t.Parallel()

	_, err := readResetPassword(
		nil,
		strings.NewReader("new-password\n"),
		&bytes.Buffer{},
		-1,
	)
	if err == nil || !strings.Contains(err.Error(), "--password-stdin") {
		t.Fatalf("readResetPassword() error = %v, want stdin guidance", err)
	}
}
