package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
)

func (s *AuthStore) Create(ctx context.Context, meta identity.AgentTokenMeta, tokenHash string) error {
	exec := pgxdb.Executor(ctx, s.pool)
	scopesJSON, err := marshalJSONOrEmptyArray(meta.Scopes)
	if err != nil {
		return err
	}
	createdAt := meta.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	if _, err := exec.Exec(
		ctx,
		`INSERT INTO agent_tokens (
			token_id, owner_user_id, name, token_hash, scopes, revoked_at, expires_at, created_at
		) VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8)`,
		meta.TokenID,
		meta.OwnerUserID,
		meta.Name,
		tokenHash,
		scopesJSON,
		meta.RevokedAt,
		meta.ExpiresAt.UTC(),
		createdAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres create agent token: %w", err)
	}
	return nil
}

func (s *AuthStore) LookupByHash(ctx context.Context, tokenHash string) (identity.AgentTokenMeta, error) {
	exec := pgxdb.Executor(ctx, s.pool)
	row := exec.QueryRow(
		ctx,
		`SELECT token_id, owner_user_id, name, scopes, revoked_at, expires_at, created_at
		FROM agent_tokens
		WHERE token_hash = $1`,
		tokenHash,
	)
	meta, err := scanAgentTokenMeta(row)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return identity.AgentTokenMeta{}, agentbridge.ErrNotFound
		}
		return identity.AgentTokenMeta{}, fmt.Errorf("postgres lookup agent token by hash: %w", err)
	}
	return meta, nil
}

func (s *AuthStore) ListByOwner(ctx context.Context, ownerUserID string) ([]identity.AgentTokenMeta, error) {
	exec := pgxdb.Executor(ctx, s.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT token_id, owner_user_id, name, scopes, revoked_at, expires_at, created_at
		FROM agent_tokens
		WHERE owner_user_id = $1
		ORDER BY created_at DESC, token_id ASC`,
		ownerUserID,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list agent tokens: %w", err)
	}
	defer rows.Close()

	var out []identity.AgentTokenMeta
	for rows.Next() {
		meta, err := scanAgentTokenMeta(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres scan agent token: %w", err)
		}
		out = append(out, meta)
	}
	return out, rows.Err()
}

func (s *AuthStore) Revoke(ctx context.Context, ownerUserID, tokenID string, revokedAt time.Time) error {
	exec := pgxdb.Executor(ctx, s.pool)
	if revokedAt.IsZero() {
		revokedAt = time.Now().UTC()
	}
	tag, err := exec.Exec(
		ctx,
		`UPDATE agent_tokens
		SET revoked_at = COALESCE(revoked_at, $3)
		WHERE token_id = $1 AND owner_user_id = $2`,
		tokenID,
		ownerUserID,
		revokedAt.UTC(),
	)
	if err != nil {
		return fmt.Errorf("postgres revoke agent token: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return agentbridge.ErrNotFound
	}
	return nil
}

func (s *AuthStore) RevokeAllByOwner(ctx context.Context, ownerUserID string, revokedAt time.Time) error {
	exec := pgxdb.Executor(ctx, s.pool)
	if revokedAt.IsZero() {
		revokedAt = time.Now().UTC()
	}
	if _, err := exec.Exec(
		ctx,
		`UPDATE agent_tokens
		SET revoked_at = $2
		WHERE owner_user_id = $1 AND revoked_at IS NULL`,
		strings.TrimSpace(ownerUserID),
		revokedAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres revoke all agent tokens by owner: %w", err)
	}
	return nil
}

func scanAgentTokenMeta(row rowScanner) (identity.AgentTokenMeta, error) {
	var (
		m           identity.AgentTokenMeta
		scopesBytes []byte
		revokedAt   sql.NullTime
	)
	if err := row.Scan(
		&m.TokenID,
		&m.OwnerUserID,
		&m.Name,
		&scopesBytes,
		&revokedAt,
		&m.ExpiresAt,
		&m.CreatedAt,
	); err != nil {
		return identity.AgentTokenMeta{}, err
	}
	if len(scopesBytes) > 0 {
		if err := json.Unmarshal(scopesBytes, &m.Scopes); err != nil {
			return identity.AgentTokenMeta{}, fmt.Errorf("unmarshal token scopes: %w", err)
		}
	}
	if revokedAt.Valid {
		t := revokedAt.Time.UTC()
		m.RevokedAt = &t
	}
	m.ExpiresAt = m.ExpiresAt.UTC()
	m.CreatedAt = m.CreatedAt.UTC()
	return m, nil
}

var _ agentbridge.TokenStore = (*AuthStore)(nil)
