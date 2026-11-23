package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

func TestMCPSettingsLifecycle(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	persistence, err := Open(ctx, filepath.Join(t.TempDir(), "mcp-settings.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer persistence.Close()

	fixedNow := time.Date(2026, 11, 23, 10, 30, 0, 0, time.UTC)
	persistence.now = func() time.Time { return fixedNow }

	initial, err := persistence.MCPSettings(ctx)
	if err != nil {
		t.Fatalf("MCPSettings(initial) error = %v", err)
	}
	if initial.Enabled || initial.Permission != domain.MCPPermissionBasic ||
		initial.TokenHash != "" || initial.TokenVersion != 0 {
		t.Fatalf("initial MCP settings = %#v", initial)
	}

	if _, err := persistence.UpdateMCPSettings(
		ctx,
		true,
		domain.MCPPermissionBasic,
		nil,
	); err == nil {
		t.Fatal("UpdateMCPSettings() enabled MCP without a token")
	}

	firstHash := "first-token-hash"
	settings, err := persistence.UpdateMCPSettings(
		ctx,
		true,
		domain.MCPPermissionBasic,
		&firstHash,
	)
	if err != nil {
		t.Fatalf("UpdateMCPSettings(first token) error = %v", err)
	}
	if !settings.Enabled || settings.Permission != domain.MCPPermissionBasic ||
		settings.TokenHash != firstHash || settings.TokenVersion != 1 {
		t.Fatalf("first MCP settings = %#v", settings)
	}
	if !settings.UpdatedAt.Equal(fixedNow) {
		t.Fatalf("updated time = %v, want %v", settings.UpdatedAt, fixedNow)
	}

	if _, err := persistence.AuthenticateMCPToken(ctx, "wrong-hash"); !errors.Is(
		err,
		ErrNotFound,
	) {
		t.Fatalf("AuthenticateMCPToken(wrong) error = %v, want ErrNotFound", err)
	}
	authenticated, err := persistence.AuthenticateMCPToken(ctx, firstHash)
	if err != nil {
		t.Fatalf("AuthenticateMCPToken() error = %v", err)
	}
	if authenticated.LastUsedAt == nil || !authenticated.LastUsedAt.Equal(fixedNow) {
		t.Fatalf("last used time = %v, want %v", authenticated.LastUsedAt, fixedNow)
	}

	advanced, err := persistence.UpdateMCPSettings(
		ctx,
		true,
		domain.MCPPermissionAdvanced,
		nil,
	)
	if err != nil {
		t.Fatalf("UpdateMCPSettings(advanced) error = %v", err)
	}
	if advanced.Permission != domain.MCPPermissionAdvanced ||
		advanced.TokenVersion != 1 || advanced.LastUsedAt == nil {
		t.Fatalf("advanced MCP settings = %#v", advanced)
	}

	secondHash := "second-token-hash"
	rotated, err := persistence.UpdateMCPSettings(
		ctx,
		true,
		domain.MCPPermissionFull,
		&secondHash,
	)
	if err != nil {
		t.Fatalf("UpdateMCPSettings(rotate) error = %v", err)
	}
	if rotated.TokenHash != secondHash || rotated.TokenVersion != 2 ||
		rotated.LastUsedAt != nil {
		t.Fatalf("rotated MCP settings = %#v", rotated)
	}
	if _, err := persistence.AuthenticateMCPToken(ctx, firstHash); !errors.Is(
		err,
		ErrNotFound,
	) {
		t.Fatalf("old token authentication error = %v, want ErrNotFound", err)
	}
	if _, err := persistence.AuthenticateMCPToken(ctx, secondHash); err != nil {
		t.Fatalf("new token authentication error = %v", err)
	}

	disabled, err := persistence.UpdateMCPSettings(
		ctx,
		false,
		domain.MCPPermissionFull,
		nil,
	)
	if err != nil {
		t.Fatalf("UpdateMCPSettings(disable) error = %v", err)
	}
	if disabled.Enabled {
		t.Fatal("MCP remained enabled")
	}
	if _, err := persistence.AuthenticateMCPToken(ctx, secondHash); !errors.Is(
		err,
		ErrNotFound,
	) {
		t.Fatalf("disabled token authentication error = %v, want ErrNotFound", err)
	}

	if _, err := persistence.UpdateMCPSettings(
		ctx,
		false,
		domain.MCPPermissionTier("owner"),
		nil,
	); err == nil {
		t.Fatal("UpdateMCPSettings() accepted an invalid permission tier")
	}
}

func TestMCPIdempotencyLifecycle(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	persistence, err := Open(ctx, filepath.Join(t.TempDir(), "mcp-idempotency.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer persistence.Close()

	record, err := persistence.ClaimIdempotency(ctx, "test_write", "intent-1", "hash-a")
	if err != nil {
		t.Fatalf("ClaimIdempotency(first) error = %v", err)
	}
	if !record.Pending {
		t.Fatalf("first claim = %#v, want pending", record)
	}

	if _, err := persistence.ClaimIdempotency(
		ctx,
		"test_write",
		"intent-1",
		"hash-a",
	); !errors.Is(err, ErrIdempotencyPending) {
		t.Fatalf("same pending claim error = %v, want ErrIdempotencyPending", err)
	}
	if _, err := persistence.ClaimIdempotency(
		ctx,
		"test_write",
		"intent-1",
		"hash-b",
	); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("different payload claim error = %v, want ErrIdempotencyConflict", err)
	}

	if err := persistence.CompleteIdempotency(
		ctx,
		"test_write",
		"intent-1",
		"hash-a",
		`{"ok":true}`,
	); err != nil {
		t.Fatalf("CompleteIdempotency() error = %v", err)
	}
	replay, err := persistence.ClaimIdempotency(ctx, "test_write", "intent-1", "hash-a")
	if err != nil {
		t.Fatalf("ClaimIdempotency(replay) error = %v", err)
	}
	if replay.Pending || replay.ResponseJSON != `{"ok":true}` {
		t.Fatalf("replay = %#v", replay)
	}

	if _, err := persistence.ClaimIdempotency(
		ctx,
		"test_write",
		"intent-2",
		"hash-c",
	); err != nil {
		t.Fatalf("ClaimIdempotency(second intent) error = %v", err)
	}
	persistence.AbandonIdempotency(ctx, "test_write", "intent-2", "hash-c")
	reclaimed, err := persistence.ClaimIdempotency(
		ctx,
		"test_write",
		"intent-2",
		"hash-c",
	)
	if err != nil {
		t.Fatalf("ClaimIdempotency(reclaim) error = %v", err)
	}
	if !reclaimed.Pending {
		t.Fatalf("reclaimed record = %#v, want pending", reclaimed)
	}
}
