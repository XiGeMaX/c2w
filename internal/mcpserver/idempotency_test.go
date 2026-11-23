package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/zhenbo/duty-attendance/internal/store"
)

func TestRunIdempotentCompletesAfterParentCancellation(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	persistence, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "idempotency.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	defer persistence.Close()

	const (
		scope = "test_write"
		key   = "intent-after-cancel"
	)
	input := struct {
		Value string `json:"value"`
	}{Value: "stable"}
	requestHash := testRequestHash(t, input)
	output, err := runIdempotent(
		ctx,
		persistence,
		scope,
		key,
		input,
		func() (string, error) {
			cancel()
			return "completed", nil
		},
	)
	if err != nil {
		t.Fatalf("runIdempotent() error = %v", err)
	}
	if output != "completed" {
		t.Fatalf("runIdempotent() output = %q, want completed", output)
	}

	replay, err := persistence.ClaimIdempotency(
		context.Background(),
		scope,
		key,
		requestHash,
	)
	if err != nil {
		t.Fatalf("ClaimIdempotency(replay) error = %v", err)
	}
	if replay.Pending || replay.ResponseJSON != `"completed"` {
		t.Fatalf("replayed record = %#v, want completed response", replay)
	}
}

func TestRunIdempotentAbandonsClaimAfterCancelledFailure(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	persistence, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "idempotency-failure.db"))
	if err != nil {
		t.Fatalf("store.Open() error = %v", err)
	}
	defer persistence.Close()

	const (
		scope = "test_write"
		key   = "failed-intent"
	)
	input := struct {
		Value string `json:"value"`
	}{Value: "retryable"}
	requestHash := testRequestHash(t, input)
	_, err = runIdempotent(
		ctx,
		persistence,
		scope,
		key,
		input,
		func() (string, error) {
			cancel()
			return "", errors.New("operation failed")
		},
	)
	if err == nil {
		t.Fatal("runIdempotent() error = nil, want operation failure")
	}

	reclaimed, err := persistence.ClaimIdempotency(
		context.Background(),
		scope,
		key,
		requestHash,
	)
	if err != nil {
		t.Fatalf("ClaimIdempotency(reclaim) error = %v", err)
	}
	if !reclaimed.Pending {
		t.Fatalf("reclaimed record = %#v, want pending", reclaimed)
	}
}

func testRequestHash(t *testing.T, input any) string {
	t.Helper()

	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}
