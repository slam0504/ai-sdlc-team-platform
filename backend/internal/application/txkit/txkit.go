package txkit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

var (
	ifMatchPattern    = regexp.MustCompile(`^"([0-9]+)"$`)
	strictUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// TypedActionResult captures a strongly-typed business write output to persist in IdempotencyStore.
type TypedActionResult[T any] struct {
	Status           int
	Response         T
	AggregateID      string
	ResultingVersion int64
}

// TypedReplayResult captures the executed or replayed typed result from ExecuteIdempotent.
type TypedReplayResult[T any] struct {
	Status           int
	Response         T
	ResultingVersion int64
	Replayed         bool
}

// IdempotentActionResult captures the business write output to persist in IdempotencyStore.
type IdempotentActionResult struct {
	Status           int
	ResponseBody     json.RawMessage
	AggregateID      string
	ResultingVersion int64
}

// IdempotentReplayResult captures the executed or replayed result from ExecuteIdempotent.
type IdempotentReplayResult struct {
	Status           int
	ResponseBody     json.RawMessage
	ResultingVersion int64
	Replayed         bool
}

// IdempotentExecutor wraps a TxManager to execute idempotent write operations.
// Callers MUST perform authorization and ACL checks BEFORE invoking ExecuteIdempotent.
type IdempotentExecutor struct {
	txManager database.TxManager
}

// NewIdempotentExecutor constructs an IdempotentExecutor bound to txManager.
func NewIdempotentExecutor(txManager database.TxManager) IdempotentExecutor {
	return IdempotentExecutor{txManager: txManager}
}

// ExecuteIdempotent runs LockScope -> Get -> fingerprint check -> fn -> Save inside a single transaction,
// delegating directly to the generic ExecuteIdempotent[json.RawMessage] implementation.
func (e IdempotentExecutor) ExecuteIdempotent(
	ctx context.Context,
	idem auditstore.IdempotencyStore,
	key auditstore.IdempotencyKey,
	requestFingerprint string,
	expiresAt time.Time,
	fn func(txCtx context.Context) (IdempotentActionResult, error),
) (IdempotentReplayResult, error) {
	if fn == nil {
		return IdempotentReplayResult{}, errors.New("txkit: action function must not be nil")
	}
	res, err := ExecuteIdempotent[json.RawMessage](ctx, e.txManager, idem, key, requestFingerprint, expiresAt, func(txCtx context.Context) (TypedActionResult[json.RawMessage], error) {
		actionRes, err := fn(txCtx)
		if err != nil {
			return TypedActionResult[json.RawMessage]{}, err
		}
		return TypedActionResult[json.RawMessage]{
			Status:           actionRes.Status,
			Response:         actionRes.ResponseBody,
			AggregateID:      actionRes.AggregateID,
			ResultingVersion: actionRes.ResultingVersion,
		}, nil
	})
	if err != nil {
		return IdempotentReplayResult{}, err
	}
	return IdempotentReplayResult{
		Status:           res.Status,
		ResponseBody:     res.Response,
		ResultingVersion: res.ResultingVersion,
		Replayed:         res.Replayed,
	}, nil
}

// ExecuteIdempotent runs LockScope -> Get -> fingerprint check -> fn -> Save inside a single database transaction.
// Authorization and ACL checks MUST happen before calling ExecuteIdempotent so cached responses are never leaked.
func ExecuteIdempotent[T any](
	ctx context.Context,
	tx database.TxManager,
	idem auditstore.IdempotencyStore,
	key auditstore.IdempotencyKey,
	requestFingerprint string,
	expiresAt time.Time,
	fn func(context.Context) (TypedActionResult[T], error),
) (TypedReplayResult[T], error) {
	if tx == nil {
		return TypedReplayResult[T]{}, errors.New("txkit: txManager must not be nil")
	}
	if fn == nil {
		return TypedReplayResult[T]{}, errors.New("txkit: action function must not be nil")
	}
	return WithinTxValue(ctx, tx, func(txCtx context.Context) (TypedReplayResult[T], error) {
		if idem != nil {
			if err := idem.LockScope(txCtx, key); err != nil {
				return TypedReplayResult[T]{}, err
			}
			rec, found, err := idem.Get(txCtx, key)
			if err != nil {
				return TypedReplayResult[T]{}, err
			}
			if found {
				if rec.RequestFingerprint != requestFingerprint {
					return TypedReplayResult[T]{}, ddd.NewRuleViolation(
						"IDEMPOTENCY_PAYLOAD_MISMATCH",
						"idempotency key reused with a different request payload",
					)
				}
				replayedResp, err := decodeIdempotentResponse[T](rec.ResponseBody)
				if err != nil {
					return TypedReplayResult[T]{}, err
				}
				return TypedReplayResult[T]{
					Status:           rec.ResponseStatus,
					Response:         replayedResp,
					ResultingVersion: rec.ResultingVersion,
					Replayed:         true,
				}, nil
			}
		}

		actionRes, err := fn(txCtx)
		if err != nil {
			return TypedReplayResult[T]{}, err
		}

		if idem != nil {
			body, err := encodeIdempotentResponse(actionRes.Response)
			if err != nil {
				return TypedReplayResult[T]{}, err
			}
			if err := idem.Save(txCtx, auditstore.IdempotencyRecord{
				Scope:              key,
				RequestFingerprint: requestFingerprint,
				ResponseStatus:     actionRes.Status,
				ResponseBody:       body,
				AggregateID:        actionRes.AggregateID,
				ResultingVersion:   actionRes.ResultingVersion,
				ExpiresAt:          expiresAt,
			}); err != nil {
				return TypedReplayResult[T]{}, err
			}
		}

		return TypedReplayResult[T]{
			Status:           actionRes.Status,
			Response:         actionRes.Response,
			ResultingVersion: actionRes.ResultingVersion,
			Replayed:         false,
		}, nil
	})
}

func encodeIdempotentResponse[T any](v T) (json.RawMessage, error) {
	if raw, ok := any(v).(json.RawMessage); ok {
		return slices.Clone(raw), nil
	}
	encoded, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(encoded), nil
}

func decodeIdempotentResponse[T any](raw json.RawMessage) (T, error) {
	var zero T
	if _, isRaw := any(zero).(json.RawMessage); isRaw {
		return any(json.RawMessage(slices.Clone(raw))).(T), nil
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return zero, nil
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		return zero, err
	}
	return out, nil
}

// WithinTxValue runs fn inside txManager.WithinTx and returns its typed value.
func WithinTxValue[T any](
	ctx context.Context,
	txManager database.TxManager,
	fn func(txCtx context.Context) (T, error),
) (T, error) {
	var out T
	if txManager == nil {
		return out, errors.New("txkit: txManager must not be nil")
	}
	if err := txManager.WithinTx(ctx, func(txCtx context.Context) error {
		v, err := fn(txCtx)
		if err != nil {
			return err
		}
		out = v
		return nil
	}); err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}

// WrapConflict converts ConcurrencyConflictError into an errorsx.CodeConflict error with standard details.
func WrapConflict(err error) error {
	var conflict *auditstore.ConcurrencyConflictError
	if errors.As(err, &conflict) {
		return errorsx.Wrap(errorsx.CodeConflict, "optimistic locking conflict", conflict).
			WithDetail("current_version", conflict.CurrentVersion).
			WithDetail("expected_version", conflict.ExpectedVersion).
			WithDetail("aggregate_id", conflict.AggregateID)
	}
	return err
}

// ParseIfMatchVersion parses a strong ETag version header matching ^"([0-9]+)"$.
func ParseIfMatchVersion(raw string) (int64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == `"*"` || trimmed == "*" {
		return 0, errorsx.New(errorsx.CodeInvalidArgument, "If-Match is required and cannot be '*'")
	}
	matches := ifMatchPattern.FindStringSubmatch(trimmed)
	if len(matches) != 2 {
		return 0, errorsx.New(errorsx.CodeInvalidArgument, `If-Match must be a strong ETag matching ^"[0-9]+"$`)
	}
	ver, err := strconv.ParseInt(matches[1], 10, 64)
	if err != nil || ver < 0 {
		return 0, errorsx.New(errorsx.CodeInvalidArgument, "If-Match version is invalid")
	}
	return ver, nil
}

// ParseIdempotencyUUID validates and normalizes a UUID idempotency key using uuid.Parse (HTTP contract).
func ParseIdempotencyUUID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errorsx.New(errorsx.CodeInvalidArgument, "Idempotency-Key is required")
	}
	parsed, err := uuid.Parse(trimmed)
	if err != nil {
		return "", errorsx.New(errorsx.CodeInvalidArgument, "Idempotency-Key must be a valid UUID")
	}
	return parsed.String(), nil
}

// ParseStrictUUID validates and lowercases a strict 36-character hyphenated UUID (MCP contract).
func ParseStrictUUID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if !strictUUIDPattern.MatchString(trimmed) {
		return "", errorsx.New(errorsx.CodeInvalidArgument, "idempotency_key must be a valid UUID")
	}
	return strings.ToLower(trimmed), nil
}

// EventSource represents an aggregate that records and clears uncommitted domain events.
type EventSource interface {
	DomainEvents() []ddd.DomainEvent
	ClearEvents()
}

// AppendEventsParams configures appending uncommitted aggregate events to an EventStore.
type AppendEventsParams struct {
	Events              auditstore.EventStore
	Aggregate           EventSource
	Base                auditstore.AppendInput
	ExpectedBaseVersion int64
	Now                 time.Time
	EventIDGen          idgen.Generator
	EntityIDGen         idgen.Generator
}

// AppendAggregateEvents marshals and appends each uncommitted domain event with optimistic locking,
// clearing the aggregate's pending events on success.
func AppendAggregateEvents(ctx context.Context, params AppendEventsParams) (int64, error) {
	if params.Events == nil {
		return 0, errors.New("txkit: EventStore must not be nil")
	}
	if params.Aggregate == nil {
		return 0, errors.New("txkit: Aggregate must not be nil")
	}
	entityGen := params.EntityIDGen
	if entityGen == nil {
		entityGen = idgen.UUIDv4()
	}
	eventGen := params.EventIDGen
	if eventGen == nil {
		eventGen = idgen.UUIDv4()
	}

	causationID := params.Base.CausationID
	if causationID == "" {
		causationID = "cmd-" + entityGen.New()
	}
	correlationID := params.Base.CorrelationID
	if correlationID == "" {
		correlationID = "corr-" + entityGen.New()
	}
	schemaVersion := params.Base.SchemaVersion
	if schemaVersion == 0 {
		schemaVersion = 1
	}
	piiClass := params.Base.PIIClass
	if piiClass == "" {
		piiClass = "none"
	}

	var lastSeq int64
	expVer := params.ExpectedBaseVersion
	for _, evt := range params.Aggregate.DomainEvents() {
		eventID := evt.EventID()
		if eventID == "" {
			eventID = eventGen.New()
		}
		occurredAt := evt.OccurredAt()
		if occurredAt.IsZero() {
			occurredAt = params.Now
		}
		occurredAt = occurredAt.UTC().Truncate(time.Microsecond)

		payload, err := json.Marshal(evt)
		if err != nil {
			return 0, err
		}
		env, err := params.Events.Append(ctx, auditstore.AppendInput{
			EventID:         eventID,
			BUID:            params.Base.BUID,
			AggregateType:   params.Base.AggregateType,
			AggregateID:     params.Base.AggregateID,
			ExpectedVersion: expVer,
			EventType:       evt.EventName(),
			SchemaVersion:   schemaVersion,
			OccurredAt:      occurredAt,
			Actor:           params.Base.Actor,
			CausationID:     causationID,
			CorrelationID:   correlationID,
			PIIClass:        piiClass,
			Payload:         payload,
		})
		if err != nil {
			return 0, WrapConflict(err)
		}
		lastSeq = env.EventSeq
		expVer = env.AggregateVersion
	}
	params.Aggregate.ClearEvents()
	return lastSeq, nil
}

// CanonicalJSON normalizes raw JSON deterministically for hash-chain computation.
// It matches postgres.canonicalJSON byte-for-byte (sorted keys, preserved numbers, no HTML escaping).
func CanonicalJSON(raw json.RawMessage) ([]byte, error) {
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
