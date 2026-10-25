package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zhenbo/duty-attendance/internal/auth"
	"github.com/zhenbo/duty-attendance/internal/store"
)

func TestRunArgsRejectsUnknownCommandBeforeStartingServer(t *testing.T) {
	t.Setenv("LISTEN_ADDR", "invalid")

	err := runArgs([]string{"reset-admin-password"}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "accepts no arguments") {
		t.Fatalf("runArgs() error = %v, want no-arguments error", err)
	}
}

func TestRunArgsHelpDoesNotLoadConfigurationOrStartServer(t *testing.T) {
	t.Setenv("LISTEN_ADDR", "invalid")

	var output bytes.Buffer
	if err := runArgs([]string{"--help"}, &output); err != nil {
		t.Fatalf("runArgs(--help) error = %v", err)
	}
	if !strings.Contains(output.String(), "duty-attendance\n") {
		t.Fatalf("help output = %q", output.String())
	}
}

func TestBootstrapAdminUsesDefaultCredentials(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	persistence, err := store.Open(ctx, filepath.Join(t.TempDir(), "attendance.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer persistence.Close()

	if err := bootstrapAdmin(ctx, persistence); err != nil {
		t.Fatalf("bootstrapAdmin() error = %v", err)
	}

	account, err := persistence.AdminByUsername(ctx, auth.DefaultAdminUsername)
	if err != nil {
		t.Fatalf("AdminByUsername() error = %v", err)
	}

	valid, err := auth.VerifyPassword(auth.DefaultAdminPassword, account.PasswordHash)
	if err != nil {
		t.Fatalf("VerifyPassword() error = %v", err)
	}
	if !valid {
		t.Fatal("default administrator password does not match the stored hash")
	}
}
