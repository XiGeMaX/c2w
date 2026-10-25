package adminreset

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

func TestRunGeneratesAndAppliesRandomPassword(t *testing.T) {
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
	if err := Run(config.Config{DatabasePath: databasePath}, nil, &output); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	password := passwordFromOutput(t, output.String())
	if len(password) != generatedPasswordLength {
		t.Fatalf("generated password length = %d, want %d", len(password), generatedPasswordLength)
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
	valid, err := auth.VerifyPassword(password, account.PasswordHash)
	if err != nil || !valid {
		t.Fatalf("generated password verification = %v, %v", valid, err)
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

func TestGeneratePasswordUsesShortUnambiguousAlphabet(t *testing.T) {
	t.Parallel()

	password, err := generatePassword()
	if err != nil {
		t.Fatalf("generatePassword() error = %v", err)
	}
	if len(password) != generatedPasswordLength {
		t.Fatalf("generated password length = %d, want %d", len(password), generatedPasswordLength)
	}
	for _, character := range password {
		if !strings.ContainsRune(passwordAlphabet, character) {
			t.Fatalf("generated password contains unsupported character %q", character)
		}
	}
}

func TestRunWhileStoreIsOpen(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "attendance.db")
	runningStore, err := store.Open(ctx, databasePath)
	if err != nil {
		t.Fatalf("opening running store: %v", err)
	}
	defer runningStore.Close()

	oldHash, err := auth.HashPassword("old-password")
	if err != nil {
		t.Fatalf("HashPassword(old) error = %v", err)
	}
	if _, err := runningStore.BootstrapAdmin(ctx, "operator", oldHash); err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}

	var output bytes.Buffer
	if err := Run(config.Config{DatabasePath: databasePath}, nil, &output); err != nil {
		t.Fatalf("Run() while store is open error = %v", err)
	}
	password := passwordFromOutput(t, output.String())

	account, err := runningStore.AdminAccount(ctx)
	if err != nil {
		t.Fatalf("AdminAccount() error = %v", err)
	}
	valid, err := auth.VerifyPassword(password, account.PasswordHash)
	if err != nil || !valid {
		t.Fatalf("generated password verification = %v, %v", valid, err)
	}
}

func TestRunRejectsArgumentsWithoutChangingHash(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	databasePath := filepath.Join(t.TempDir(), "attendance.db")
	persistence, err := store.Open(ctx, databasePath)
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	defer persistence.Close()

	oldHash, err := auth.HashPassword("old-password")
	if err != nil {
		t.Fatalf("HashPassword(old) error = %v", err)
	}
	if _, err := persistence.BootstrapAdmin(ctx, "operator", oldHash); err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}

	err = Run(
		config.Config{DatabasePath: databasePath},
		[]string{"--password-stdin"},
		&bytes.Buffer{},
	)
	if err == nil || !strings.Contains(err.Error(), "usage: reset-admin-password") {
		t.Fatalf("Run() error = %v, want usage error", err)
	}

	account, err := persistence.AdminAccount(ctx)
	if err != nil {
		t.Fatalf("AdminAccount() error = %v", err)
	}
	if account.PasswordHash != oldHash {
		t.Fatal("reset arguments changed the stored administrator hash")
	}
}

func TestRunDoesNotCreateMissingDatabase(t *testing.T) {
	t.Parallel()

	databasePath := filepath.Join(t.TempDir(), "missing", "attendance.db")
	err := Run(
		config.Config{DatabasePath: databasePath},
		nil,
		&bytes.Buffer{},
	)
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("Run() error = %v, want missing database error", err)
	}
	if _, statErr := os.Stat(databasePath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("missing database was created: %v", statErr)
	}
}

func passwordFromOutput(t *testing.T, output string) string {
	t.Helper()

	const marker = "新密码："
	start := strings.Index(output, marker)
	if start < 0 {
		t.Fatalf("reset output does not contain password marker: %q", output)
	}
	start += len(marker)
	end := strings.IndexByte(output[start:], '\n')
	if end < 0 {
		t.Fatalf("reset output password is not newline terminated: %q", output)
	}

	return output[start : start+end]
}
