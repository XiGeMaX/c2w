package mcpserver

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/zhenbo/duty-attendance/internal/store"
)

const maximumIdempotencyKeyLength = 128

func runIdempotent[In, Out any](
	ctx context.Context,
	persistence *store.Store,
	scope string,
	key string,
	input In,
	operation func() (Out, error),
) (Out, error) {
	var zero Out

	key = strings.TrimSpace(key)
	if key == "" {
		return zero, toolError(
			"INVALID_ARGUMENT",
			"idempotency_key is required for every write operation",
		)
	}
	if len(key) > maximumIdempotencyKeyLength {
		return zero, toolError(
			"INVALID_ARGUMENT",
			"idempotency_key must not exceed 128 bytes",
		)
	}

	encoded, err := json.Marshal(input)
	if err != nil {
		return zero, toolError("INTERNAL", "failed to encode the request for idempotency")
	}
	digest := sha256.Sum256(encoded)
	requestHash := hex.EncodeToString(digest[:])

	record, err := persistence.ClaimIdempotency(ctx, scope, key, requestHash)
	if err != nil {
		return zero, mapStoreError(err, "claiming idempotency key")
	}
	if !record.Pending {
		if record.ResponseJSON == "" {
			return zero, toolError("INTERNAL", "stored idempotent response is empty")
		}
		var output Out
		if err := json.Unmarshal([]byte(record.ResponseJSON), &output); err != nil {
			return zero, toolError("INTERNAL", "failed to replay the stored idempotent response")
		}
		return output, nil
	}

	output, operationErr := operation()
	if operationErr != nil {
		cleanupCtx, cancel := idempotencyCleanupContext(ctx)
		defer cancel()
		persistence.AbandonIdempotency(cleanupCtx, scope, key, requestHash)
		return zero, operationErr
	}

	response, err := json.Marshal(output)
	if err != nil {
		cleanupCtx, cancel := idempotencyCleanupContext(ctx)
		defer cancel()
		persistence.AbandonIdempotency(cleanupCtx, scope, key, requestHash)
		return zero, toolError("INTERNAL", "failed to encode the idempotent response")
	}
	cleanupCtx, cancel := idempotencyCleanupContext(ctx)
	defer cancel()
	if err := persistence.CompleteIdempotency(
		cleanupCtx,
		scope,
		key,
		requestHash,
		string(response),
	); err != nil {
		return zero, mapStoreError(err, "completing idempotent request")
	}
	return output, nil
}

func idempotencyCleanupContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
}
