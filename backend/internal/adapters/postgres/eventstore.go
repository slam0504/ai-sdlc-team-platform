package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

const globalStreamID = "global"
const genesisPrevHash = "sha256:genesis"

// EventStore implements auditstore.EventStore backed by PostgreSQL 16.
type EventStore struct {
	pool *pgxpool.Pool
}

// NewEventStore constructs a PostgreSQL EventStore.
func NewEventStore(pool *pgxpool.Pool) *EventStore {
	return &EventStore{pool: pool}
}

// Append executes the 5-step gapless hash-chained append protocol.
func (s *EventStore) Append(ctx context.Context, in auditstore.AppendInput) (auditstore.EventEnvelope, error) {
	if err := validateAppendInput(&in); err != nil {
		return auditstore.EventEnvelope{}, err
	}

	canonPayload, err := canonicalJSON(in.Payload)
	if err != nil {
		return auditstore.EventEnvelope{}, errorsx.Wrap(errorsx.CodeInvalidArgument, "invalid event payload json", err)
	}

	var localTx pgx.Tx
	exec := pgxdb.Executor(ctx, s.pool)
	if _, hasTx := pgxdb.TxFromContext(ctx); !hasTx {
		tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
		if err != nil {
			return auditstore.EventEnvelope{}, fmt.Errorf("postgres eventstore begin tx: %w", err)
		}
		localTx = tx
		exec = tx
		defer func() {
			if localTx != nil {
				_ = localTx.Rollback(context.Background())
			}
		}()
	}

	// Step 1: Lock audit_chain_head FOR UPDATE
	var lastSeq int64
	var lastHash string
	if err := exec.QueryRow(
		ctx,
		`SELECT last_event_seq, last_hash FROM audit_chain_head WHERE stream_id = $1 FOR UPDATE`,
		globalStreamID,
	).Scan(&lastSeq, &lastHash); err != nil {
		return auditstore.EventEnvelope{}, fmt.Errorf("postgres eventstore lock chain head: %w", err)
	}

	// Step 2: Check current aggregate version; return ConcurrencyConflictError WITHOUT updating head
	var currentVersion int64
	if err := exec.QueryRow(
		ctx,
		`SELECT COALESCE(MAX(aggregate_version), 0) FROM events WHERE aggregate_id = $1`,
		in.AggregateID,
	).Scan(&currentVersion); err != nil {
		return auditstore.EventEnvelope{}, fmt.Errorf("postgres eventstore query aggregate version: %w", err)
	}
	if currentVersion != in.ExpectedVersion {
		return auditstore.EventEnvelope{}, &auditstore.ConcurrencyConflictError{
			AggregateID:     in.AggregateID,
			ExpectedVersion: in.ExpectedVersion,
			CurrentVersion:  currentVersion,
		}
	}

	// Step 3: Compute nextSeq, nextVer, eventID, deterministic canonical SHA-256 hash
	nextSeq := lastSeq + 1
	nextVer := currentVersion + 1
	occurredAt := normalizeEventTime(in.OccurredAt)
	eventID := strings.TrimSpace(in.EventID)
	if eventID == "" {
		eventID = platform.NewULID(occurredAt)
	}
	hash := computeEventHash(
		nextSeq,
		eventID,
		in.BUID,
		in.AggregateType,
		in.AggregateID,
		nextVer,
		in.EventType,
		in.SchemaVersion,
		occurredAt,
		in.Actor,
		in.CausationID,
		in.CorrelationID,
		in.PIIClass,
		lastHash,
		canonPayload,
	)

	var ownerPtr *string
	if in.Actor.OwnerUserID != "" {
		v := in.Actor.OwnerUserID
		ownerPtr = &v
	}

	// Step 4: INSERT INTO events (map unique violation 23505 to ConcurrencyConflictError)
	if _, err := exec.Exec(
		ctx,
		`INSERT INTO events (
			event_seq, event_id, bu_id, aggregate_type, aggregate_id, aggregate_version,
			event_type, schema_version, occurred_at, actor_user_id, actor_role, actor_via,
			actor_owner_user_id, causation_id, correlation_id, pii_class, prev_hash, hash, payload
		) VALUES (
			$1, $2, $3, $4, $5, $6,
			$7, $8, $9, $10, $11, $12,
			$13, $14, $15, $16, $17, $18, $19::jsonb
		)`,
		nextSeq, eventID, in.BUID, in.AggregateType, in.AggregateID, nextVer,
		in.EventType, in.SchemaVersion, occurredAt, in.Actor.UserID, string(in.Actor.Role), string(in.Actor.Via),
		ownerPtr, in.CausationID, in.CorrelationID, in.PIIClass, lastHash, hash, string(canonPayload),
	); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return auditstore.EventEnvelope{}, &auditstore.ConcurrencyConflictError{
				AggregateID:     in.AggregateID,
				ExpectedVersion: in.ExpectedVersion,
				CurrentVersion:  currentVersion,
			}
		}
		return auditstore.EventEnvelope{}, fmt.Errorf("postgres eventstore insert event: %w", err)
	}

	// Step 5: UPDATE audit_chain_head
	if _, err := exec.Exec(
		ctx,
		`UPDATE audit_chain_head SET last_event_seq = $1, last_hash = $2, updated_at = NOW() WHERE stream_id = $3`,
		nextSeq, hash, globalStreamID,
	); err != nil {
		return auditstore.EventEnvelope{}, fmt.Errorf("postgres eventstore update chain head: %w", err)
	}

	if localTx != nil {
		if err := localTx.Commit(ctx); err != nil {
			return auditstore.EventEnvelope{}, fmt.Errorf("postgres eventstore commit tx: %w", err)
		}
		localTx = nil
	}

	return auditstore.EventEnvelope{
		EventSeq:         nextSeq,
		EventID:          eventID,
		BUID:             in.BUID,
		AggregateType:    in.AggregateType,
		AggregateID:      in.AggregateID,
		AggregateVersion: nextVer,
		EventType:        in.EventType,
		SchemaVersion:    in.SchemaVersion,
		OccurredAt:       occurredAt,
		Actor:            in.Actor,
		CausationID:      in.CausationID,
		CorrelationID:    in.CorrelationID,
		PIIClass:         in.PIIClass,
		PrevHash:         lastHash,
		Hash:             hash,
		Payload:          canonPayload,
	}, nil
}

func (s *EventStore) ListEvents(ctx context.Context, buID string, limit int) ([]auditstore.EventEnvelope, error) {
	exec := pgxdb.Executor(ctx, s.pool)

	var query strings.Builder
	query.WriteString(`SELECT event_seq, event_id, bu_id, aggregate_type, aggregate_id, aggregate_version,
		event_type, schema_version, occurred_at, actor_user_id, actor_role, actor_via,
		COALESCE(actor_owner_user_id, ''), causation_id, correlation_id, pii_class, prev_hash, hash, payload
		FROM events`)

	args := make([]any, 0, 2)
	if strings.TrimSpace(buID) != "" {
		args = append(args, buID)
		query.WriteString(fmt.Sprintf(" WHERE bu_id = $%d", len(args)))
	}
	query.WriteString(" ORDER BY event_seq ASC")
	if limit > 0 {
		args = append(args, limit)
		query.WriteString(fmt.Sprintf(" LIMIT $%d", len(args)))
	}

	rows, err := exec.Query(ctx, query.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("postgres eventstore list events: %w", err)
	}
	defer rows.Close()

	return scanEventRows(rows)
}

func (s *EventStore) ListAggregateEvents(ctx context.Context, aggregateType, aggregateID string) ([]auditstore.EventEnvelope, error) {
	exec := pgxdb.Executor(ctx, s.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT event_seq, event_id, bu_id, aggregate_type, aggregate_id, aggregate_version,
			event_type, schema_version, occurred_at, actor_user_id, actor_role, actor_via,
			COALESCE(actor_owner_user_id, ''), causation_id, correlation_id, pii_class, prev_hash, hash, payload
		FROM events
		WHERE aggregate_type = $1 AND aggregate_id = $2
		ORDER BY aggregate_version ASC`,
		aggregateType, aggregateID,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres eventstore list aggregate events: %w", err)
	}
	defer rows.Close()

	return scanEventRows(rows)
}

func (s *EventStore) ReadChainHead(ctx context.Context) (auditstore.ChainHead, error) {
	exec := pgxdb.Executor(ctx, s.pool)
	var head auditstore.ChainHead
	if err := exec.QueryRow(
		ctx,
		`SELECT stream_id, last_event_seq, last_hash, updated_at FROM audit_chain_head WHERE stream_id = $1`,
		globalStreamID,
	).Scan(&head.StreamID, &head.LastEventSeq, &head.LastHash, &head.UpdatedAt); err != nil {
		return auditstore.ChainHead{}, fmt.Errorf("postgres eventstore read chain head: %w", err)
	}
	head.UpdatedAt = head.UpdatedAt.UTC()
	return head, nil
}

func (s *EventStore) VerifyHashChain(ctx context.Context) (auditstore.ChainVerificationResult, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel:   pgx.RepeatableRead,
		AccessMode: pgx.ReadOnly,
	})
	if err != nil {
		return auditstore.ChainVerificationResult{}, fmt.Errorf("postgres eventstore verify begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(context.Background())
	}()

	txCtx := pgxdb.WithTx(ctx, tx)
	head, err := s.ReadChainHead(txCtx)
	if err != nil {
		return auditstore.ChainVerificationResult{}, err
	}
	events, err := s.ListEvents(txCtx, "", 0)
	if err != nil {
		return auditstore.ChainVerificationResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return auditstore.ChainVerificationResult{}, fmt.Errorf("postgres eventstore verify commit tx: %w", err)
	}

	expectedSeq := int64(1)
	expectedPrevHash := genesisPrevHash
	var total int64

	for _, ev := range events {
		total++
		if ev.EventSeq != expectedSeq {
			return auditstore.ChainVerificationResult{
				Valid:        false,
				TotalEvents:  total,
				LastEventSeq: head.LastEventSeq,
				LastHash:     head.LastHash,
				BrokenAtSeq:  ev.EventSeq,
				FailureNote:  fmt.Sprintf("gap or sequence mismatch: expected seq %d, got %d", expectedSeq, ev.EventSeq),
			}, nil
		}
		if ev.PrevHash != expectedPrevHash {
			return auditstore.ChainVerificationResult{
				Valid:        false,
				TotalEvents:  total,
				LastEventSeq: head.LastEventSeq,
				LastHash:     head.LastHash,
				BrokenAtSeq:  ev.EventSeq,
				FailureNote:  fmt.Sprintf("prev_hash mismatch at seq %d", ev.EventSeq),
			}, nil
		}
		canonPayload, err := canonicalJSON(ev.Payload)
		if err != nil {
			return auditstore.ChainVerificationResult{
				Valid:        false,
				TotalEvents:  total,
				LastEventSeq: head.LastEventSeq,
				LastHash:     head.LastHash,
				BrokenAtSeq:  ev.EventSeq,
				FailureNote:  fmt.Sprintf("invalid payload json at seq %d: %v", ev.EventSeq, err),
			}, nil
		}
		recomputed := computeEventHash(
			ev.EventSeq,
			ev.EventID,
			ev.BUID,
			ev.AggregateType,
			ev.AggregateID,
			ev.AggregateVersion,
			ev.EventType,
			ev.SchemaVersion,
			ev.OccurredAt,
			ev.Actor,
			ev.CausationID,
			ev.CorrelationID,
			ev.PIIClass,
			ev.PrevHash,
			canonPayload,
		)
		if ev.Hash != recomputed {
			return auditstore.ChainVerificationResult{
				Valid:        false,
				TotalEvents:  total,
				LastEventSeq: head.LastEventSeq,
				LastHash:     head.LastHash,
				BrokenAtSeq:  ev.EventSeq,
				FailureNote:  fmt.Sprintf("hash mismatch at seq %d", ev.EventSeq),
			}, nil
		}
		expectedSeq++
		expectedPrevHash = ev.Hash
	}

	if total != head.LastEventSeq || expectedPrevHash != head.LastHash {
		return auditstore.ChainVerificationResult{
			Valid:        false,
			TotalEvents:  total,
			LastEventSeq: head.LastEventSeq,
			LastHash:     head.LastHash,
			BrokenAtSeq:  head.LastEventSeq,
			FailureNote:  fmt.Sprintf("chain head mismatch: events=%d head_seq=%d", total, head.LastEventSeq),
		}, nil
	}

	return auditstore.ChainVerificationResult{
		Valid:        true,
		TotalEvents:  total,
		LastEventSeq: head.LastEventSeq,
		LastHash:     head.LastHash,
	}, nil
}

func validateAppendInput(in *auditstore.AppendInput) error {
	if strings.TrimSpace(in.AggregateType) == "" {
		return errorsx.New(errorsx.CodeInvalidArgument, "aggregate_type is required")
	}
	if strings.TrimSpace(in.AggregateID) == "" {
		return errorsx.New(errorsx.CodeInvalidArgument, "aggregate_id is required")
	}
	if strings.TrimSpace(in.EventType) == "" {
		return errorsx.New(errorsx.CodeInvalidArgument, "event_type is required")
	}
	if strings.TrimSpace(in.BUID) == "" {
		in.BUID = "default"
	}
	if in.SchemaVersion <= 0 {
		in.SchemaVersion = 1
	}
	if strings.TrimSpace(in.PIIClass) == "" {
		in.PIIClass = "none"
	}
	if in.OccurredAt.IsZero() {
		in.OccurredAt = normalizeEventTime(time.Now())
	} else {
		in.OccurredAt = normalizeEventTime(in.OccurredAt)
	}
	if strings.TrimSpace(in.CausationID) == "" {
		in.CausationID = "cmd-" + platform.NewUUID()
	}
	if strings.TrimSpace(in.CorrelationID) == "" {
		in.CorrelationID = "corr-" + platform.NewUUID()
	}
	actor, err := identity.NewActor(in.Actor.UserID, in.Actor.Role, in.Actor.Via, in.Actor.OwnerUserID)
	if err != nil {
		return err
	}
	in.Actor = actor
	return nil
}

func scanEventRows(rows pgx.Rows) ([]auditstore.EventEnvelope, error) {
	var out []auditstore.EventEnvelope
	for rows.Next() {
		var (
			ev      auditstore.EventEnvelope
			roleStr string
			viaStr  string
			payload []byte
		)
		if err := rows.Scan(
			&ev.EventSeq,
			&ev.EventID,
			&ev.BUID,
			&ev.AggregateType,
			&ev.AggregateID,
			&ev.AggregateVersion,
			&ev.EventType,
			&ev.SchemaVersion,
			&ev.OccurredAt,
			&ev.Actor.UserID,
			&roleStr,
			&viaStr,
			&ev.Actor.OwnerUserID,
			&ev.CausationID,
			&ev.CorrelationID,
			&ev.PIIClass,
			&ev.PrevHash,
			&ev.Hash,
			&payload,
		); err != nil {
			return nil, fmt.Errorf("postgres eventstore scan row: %w", err)
		}
		ev.Actor.Role = identity.Role(roleStr)
		ev.Actor.Via = identity.ActorVia(viaStr)
		ev.OccurredAt = normalizeEventTime(ev.OccurredAt)
		ev.Payload = json.RawMessage(payload)
		out = append(out, ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres eventstore rows err: %w", err)
	}
	return out, nil
}

func canonicalJSON(raw []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return []byte("{}"), nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, errors.New("trailing tokens after JSON value")
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

const eventHashTimeLayout = "2006-01-02T15:04:05.000000Z"

func normalizeEventTime(t time.Time) time.Time {
	return t.UTC().Truncate(time.Microsecond)
}

func computeEventHash(
	eventSeq int64,
	eventID string,
	buID string,
	aggregateType string,
	aggregateID string,
	aggregateVersion int64,
	eventType string,
	schemaVersion int,
	occurredAt time.Time,
	actor identity.Actor,
	causationID string,
	correlationID string,
	piiClass string,
	prevHash string,
	canonicalPayload []byte,
) string {
	material := strings.Join([]string{
		strconv.FormatInt(eventSeq, 10),
		eventID,
		buID,
		aggregateType,
		aggregateID,
		strconv.FormatInt(aggregateVersion, 10),
		eventType,
		strconv.Itoa(schemaVersion),
		normalizeEventTime(occurredAt).Format(eventHashTimeLayout),
		actor.UserID,
		string(actor.Role),
		string(actor.Via),
		actor.OwnerUserID,
		causationID,
		correlationID,
		piiClass,
		prevHash,
		string(canonicalPayload),
	}, "|")
	sum := sha256.Sum256([]byte(material))
	return "sha256:" + hex.EncodeToString(sum[:])
}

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

var (
	_ auditstore.EventStore       = (*EventStore)(nil)
	_ auditstore.IdempotencyStore = (*IdempotencyStore)(nil)
)
