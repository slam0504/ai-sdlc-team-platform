package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

const (
	genesisPrevHash     = "sha256:genesis"
	eventHashTimeLayout = "2006-01-02T15:04:05.000000Z"
)

// VerifyHashChain reads the chain head and full event stream in a repeatable-read snapshot
// and validates sequence continuity, prev_hash linkage, and deterministic SHA-256 digests.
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
		canonPayload, err := txkit.CanonicalJSON(ev.Payload)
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
