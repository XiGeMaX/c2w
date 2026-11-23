package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

const idempotencyRetention = 30 * 24 * time.Hour

// MCPSettings returns the singleton MCP configuration.
func (s *Store) MCPSettings(ctx context.Context) (domain.MCPSettings, error) {
	var (
		settings   domain.MCPSettings
		enabled    int
		updatedAt  int64
		lastUsedAt sql.NullInt64
	)
	err := s.db.QueryRowContext(
		ctx,
		`SELECT enabled, permission_tier, token_hash, token_version,
		        updated_at, last_used_at
		 FROM mcp_settings WHERE id = 1`,
	).Scan(
		&enabled,
		&settings.Permission,
		&settings.TokenHash,
		&settings.TokenVersion,
		&updatedAt,
		&lastUsedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.MCPSettings{}, ErrNotConfigured
	}
	if err != nil {
		return domain.MCPSettings{}, fmt.Errorf("querying MCP settings: %w", err)
	}

	settings.Enabled = enabled == 1
	settings.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	if lastUsedAt.Valid {
		lastUsed := time.Unix(lastUsedAt.Int64, 0).UTC()
		settings.LastUsedAt = &lastUsed
	}
	return settings, nil
}

// UpdateMCPSettings updates the access tier and optionally installs a new
// token digest. Raw MCP tokens are never passed to persistence.
func (s *Store) UpdateMCPSettings(
	ctx context.Context,
	enabled bool,
	tier domain.MCPPermissionTier,
	tokenHash *string,
) (domain.MCPSettings, error) {
	if tier != domain.MCPPermissionBasic &&
		tier != domain.MCPPermissionAdvanced &&
		tier != domain.MCPPermissionFull {
		return domain.MCPSettings{}, errors.New("invalid MCP permission tier")
	}
	if enabled && tokenHash == nil {
		current, err := s.MCPSettings(ctx)
		if err != nil {
			return domain.MCPSettings{}, err
		}
		if current.TokenHash == "" {
			return domain.MCPSettings{}, errors.New("MCP token is required before enabling")
		}
	}

	now := s.now().Unix()
	if tokenHash == nil {
		result, err := s.db.ExecContext(
			ctx,
			`UPDATE mcp_settings
			 SET enabled = ?, permission_tier = ?, updated_at = ?
			 WHERE id = 1`,
			enabled,
			tier,
			now,
		)
		if err != nil {
			return domain.MCPSettings{}, fmt.Errorf("updating MCP settings: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return domain.MCPSettings{}, fmt.Errorf("reading MCP settings update result: %w", err)
		}
		if affected != 1 {
			return domain.MCPSettings{}, ErrNotConfigured
		}
	} else {
		if *tokenHash == "" {
			return domain.MCPSettings{}, errors.New("MCP token hash must not be empty")
		}
		result, err := s.db.ExecContext(
			ctx,
			`UPDATE mcp_settings
			 SET enabled = ?, permission_tier = ?, token_hash = ?,
			     token_version = token_version + 1, updated_at = ?,
			     last_used_at = NULL
			 WHERE id = 1`,
			enabled,
			tier,
			*tokenHash,
			now,
		)
		if err != nil {
			return domain.MCPSettings{}, fmt.Errorf("rotating MCP token: %w", err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return domain.MCPSettings{}, fmt.Errorf("reading MCP token rotation result: %w", err)
		}
		if affected != 1 {
			return domain.MCPSettings{}, ErrNotConfigured
		}
	}

	return s.MCPSettings(ctx)
}

// AuthenticateMCPToken returns settings for one enabled token and records its
// last successful use.
func (s *Store) AuthenticateMCPToken(
	ctx context.Context,
	tokenHash string,
) (domain.MCPSettings, error) {
	if tokenHash == "" {
		return domain.MCPSettings{}, ErrNotFound
	}

	var (
		settings  domain.MCPSettings
		updatedAt int64
	)
	err := s.db.QueryRowContext(
		ctx,
		`SELECT enabled, permission_tier, token_hash, token_version,
		        updated_at
		 FROM mcp_settings
		 WHERE id = 1 AND enabled = 1 AND token_hash = ?`,
		tokenHash,
	).Scan(
		&settings.Enabled,
		&settings.Permission,
		&settings.TokenHash,
		&settings.TokenVersion,
		&updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.MCPSettings{}, ErrNotFound
	}
	if err != nil {
		return domain.MCPSettings{}, fmt.Errorf("authenticating MCP token: %w", err)
	}

	now := s.now().UTC()
	if _, err := s.db.ExecContext(
		ctx,
		`UPDATE mcp_settings SET last_used_at = ? WHERE id = 1 AND token_hash = ?`,
		now.Unix(),
		tokenHash,
	); err != nil {
		return domain.MCPSettings{}, fmt.Errorf("recording MCP token use: %w", err)
	}

	settings.Enabled = true
	settings.UpdatedAt = time.Unix(updatedAt, 0).UTC()
	settings.LastUsedAt = &now
	return settings, nil
}

// IdempotencyRecord is the persisted state for one mutating MCP request.
type IdempotencyRecord struct {
	RequestHash  string
	Pending      bool
	ResponseJSON string
}

// ClaimIdempotency atomically reserves a key. A completed identical request
// is returned for replay; a pending duplicate is rejected.
func (s *Store) ClaimIdempotency(
	ctx context.Context,
	scope string,
	key string,
	requestHash string,
) (IdempotencyRecord, error) {
	if scope == "" || key == "" || requestHash == "" {
		return IdempotencyRecord{}, errors.New("idempotency fields must not be empty")
	}

	now := s.now().UTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return IdempotencyRecord{}, fmt.Errorf("starting idempotency claim: %w", err)
	}
	defer rollback(tx)

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM idempotency_keys WHERE created_at < ?`,
		now.Add(-idempotencyRetention).Unix(),
	); err != nil {
		return IdempotencyRecord{}, fmt.Errorf("pruning idempotency keys: %w", err)
	}

	result, err := tx.ExecContext(
		ctx,
		`INSERT INTO idempotency_keys (
		   scope, idempotency_key, request_hash, state,
		   response_json, created_at, updated_at
		 ) VALUES (?, ?, ?, 'pending', '', ?, ?)
		 ON CONFLICT (scope, idempotency_key) DO NOTHING`,
		scope,
		key,
		requestHash,
		now.Unix(),
		now.Unix(),
	)
	if err != nil {
		return IdempotencyRecord{}, fmt.Errorf("claiming idempotency key: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return IdempotencyRecord{}, fmt.Errorf("reading idempotency claim result: %w", err)
	}
	if affected == 1 {
		if err := tx.Commit(); err != nil {
			return IdempotencyRecord{}, fmt.Errorf("committing idempotency claim: %w", err)
		}
		return IdempotencyRecord{RequestHash: requestHash, Pending: true}, nil
	}

	var record IdempotencyRecord
	var state string
	if err := tx.QueryRowContext(
		ctx,
		`SELECT request_hash, state, response_json
		 FROM idempotency_keys
		 WHERE scope = ? AND idempotency_key = ?`,
		scope,
		key,
	).Scan(&record.RequestHash, &state, &record.ResponseJSON); err != nil {
		return IdempotencyRecord{}, fmt.Errorf("reading existing idempotency key: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return IdempotencyRecord{}, fmt.Errorf("committing idempotency lookup: %w", err)
	}

	if record.RequestHash != requestHash {
		return IdempotencyRecord{}, ErrIdempotencyConflict
	}
	if state == "pending" {
		return IdempotencyRecord{}, ErrIdempotencyPending
	}
	record.Pending = false
	return record, nil
}

// CompleteIdempotency stores the final response for a claimed key.
func (s *Store) CompleteIdempotency(
	ctx context.Context,
	scope string,
	key string,
	requestHash string,
	responseJSON string,
) error {
	result, err := s.db.ExecContext(
		ctx,
		`UPDATE idempotency_keys
		 SET state = 'completed', response_json = ?, updated_at = ?
		 WHERE scope = ? AND idempotency_key = ?
		   AND request_hash = ? AND state = 'pending'`,
		responseJSON,
		s.now().Unix(),
		scope,
		key,
		requestHash,
	)
	if err != nil {
		return fmt.Errorf("completing idempotency request: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("reading idempotency completion result: %w", err)
	}
	if affected != 1 {
		return ErrIdempotencyPending
	}
	return nil
}

// AbandonIdempotency removes a claim after a failed operation.
func (s *Store) AbandonIdempotency(
	ctx context.Context,
	scope string,
	key string,
	requestHash string,
) {
	_, _ = s.db.ExecContext(
		ctx,
		`DELETE FROM idempotency_keys
		 WHERE scope = ? AND idempotency_key = ?
		   AND request_hash = ? AND state = 'pending'`,
		scope,
		key,
		requestHash,
	)
}
