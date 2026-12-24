package postgres

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// IdempotencyStore implements auditstore.IdempotencyStore backed by PostgreSQL 16.
type IdempotencyStore struct {
	pool *pgxpool.Pool
}

// NewIdempotencyStore constructs a PostgreSQL IdempotencyStore.
func NewIdempotencyStore(pool *pgxpool.Pool) *IdempotencyStore {
	return &IdempotencyStore{pool: pool}
}

// LockScope acquires a transaction-scoped PostgreSQL advisory lock for the idempotency scope.
func (s *IdempotencyStore) LockScope(ctx context.Context, key auditstore.IdempotencyKey) error {
	exec := pgxdb.Executor(ctx, s.pool)
	lockKey := key.PrincipalUserID + "|" + key.BUID + "|" + key.Operation + "|" + key.Key
	if _, err := exec.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, lockKey); err != nil {
		return fmt.Errorf("postgres idempotency lock scope: %w", err)
	}
	return nil
}

func (s *IdempotencyStore) Get(ctx context.Context, key auditstore.IdempotencyKey) (auditstore.IdempotencyRecord, bool, error) {
	exec := pgxdb.Executor(ctx, s.pool)
	var (
		rec              auditstore.IdempotencyRecord
		bodyBytes        []byte
		aggID            sql.NullString
		resultingVersion sql.NullInt64
	)
	err := exec.QueryRow(
		ctx,
		`SELECT request_fingerprint, response_status, response_body, aggregate_id, resulting_version, expires_at
		FROM idempotency_records
		WHERE principal_user_id = $1 AND bu_id = $2 AND operation = $3 AND idempotency_key = $4
		  AND expires_at > NOW()`,
		key.PrincipalUserID, key.BUID, key.Operation, key.Key,
	).Scan(&rec.RequestFingerprint, &rec.ResponseStatus, &bodyBytes, &aggID, &resultingVersion, &rec.ExpiresAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return auditstore.IdempotencyRecord{}, false, nil
		}
		return auditstore.IdempotencyRecord{}, false, fmt.Errorf("postgres idempotency get: %w", err)
	}
	rec.Scope = key
	rec.ResponseBody = json.RawMessage(bodyBytes)
	rec.AggregateID = aggID.String
	if resultingVersion.Valid {
		rec.ResultingVersion = resultingVersion.Int64
	}
	rec.ExpiresAt = rec.ExpiresAt.UTC()
	return rec, true, nil
}

func (s *IdempotencyStore) Save(ctx context.Context, rec auditstore.IdempotencyRecord) error {
	exec := pgxdb.Executor(ctx, s.pool)
	var aggIDPtr *string
	if rec.AggregateID != "" {
		v := rec.AggregateID
		aggIDPtr = &v
	}
	var verPtr *int64
	if rec.ResultingVersion > 0 {
		v := rec.ResultingVersion
		verPtr = &v
	}
	body := rec.ResponseBody
	if len(bytes.TrimSpace(body)) == 0 {
		body = json.RawMessage("{}")
	}
	expiresAt := rec.ExpiresAt
	if expiresAt.IsZero() {
		expiresAt = time.Now().UTC().Add(24 * time.Hour)
	}
	if _, err := exec.Exec(
		ctx,
		`DELETE FROM idempotency_records
		WHERE principal_user_id = $1 AND bu_id = $2 AND operation = $3 AND idempotency_key = $4
		  AND expires_at <= NOW()`,
		rec.Scope.PrincipalUserID,
		rec.Scope.BUID,
		rec.Scope.Operation,
		rec.Scope.Key,
	); err != nil {
		return fmt.Errorf("postgres idempotency purge expired: %w", err)
	}
	if _, err := exec.Exec(
		ctx,
		`INSERT INTO idempotency_records (
			principal_user_id, bu_id, operation, idempotency_key,
			request_fingerprint, response_status, response_body,
			aggregate_id, resulting_version, expires_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9, $10)`,
		rec.Scope.PrincipalUserID,
		rec.Scope.BUID,
		rec.Scope.Operation,
		rec.Scope.Key,
		rec.RequestFingerprint,
		rec.ResponseStatus,
		string(body),
		aggIDPtr,
		verPtr,
		expiresAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres idempotency save: %w", err)
	}
	return nil
}

var _ auditstore.IdempotencyStore = (*IdempotencyStore)(nil)
