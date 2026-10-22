package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/zhenbo/duty-attendance/internal/auth"
	"github.com/zhenbo/duty-attendance/internal/store"
)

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
