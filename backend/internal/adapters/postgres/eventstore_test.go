package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestComputeEventHash_DetectsOccurredAtChangeAndNormalizesUTCMicroseconds(t *testing.T) {
	actor := identity.Actor{
		UserID: "u-builder-1",
		Role:   identity.RoleBuilder,
		Via:    identity.ViaWeb,
	}
	payload := []byte(`{"title":"Check occurred_at"}`)
	utcTime := time.Date(2026, 12, 23, 3, 7, 56, 123456789, time.UTC)
	taipeiLoc := time.FixedZone("UTC+8", 8*3600)
	taipeiSameMicro := time.Date(2026, 12, 23, 11, 7, 56, 123456000, taipeiLoc)
	laterByOneMicro := utcTime.Add(time.Microsecond)

	hUTC := computeEventHash(1, "01JD0000000000000000000001", "bu-alpha", "decision_node", "node-1", 1, "DecisionNodeProposed", 1, utcTime, actor, "cmd-1", "corr-1", "none", genesisPrevHash, payload)
	hTaipei := computeEventHash(1, "01JD0000000000000000000001", "bu-alpha", "decision_node", "node-1", 1, "DecisionNodeProposed", 1, taipeiSameMicro, actor, "cmd-1", "corr-1", "none", genesisPrevHash, payload)
	hChanged := computeEventHash(1, "01JD0000000000000000000001", "bu-alpha", "decision_node", "node-1", 1, "DecisionNodeProposed", 1, laterByOneMicro, actor, "cmd-1", "corr-1", "none", genesisPrevHash, payload)

	if hUTC != hTaipei {
		t.Fatalf("expected UTC and UTC+8 normalized to microsecond to produce identical hash: %s != %s", hUTC, hTaipei)
	}
	if hUTC == hChanged {
		t.Fatalf("expected changing occurred_at by 1 microsecond to change hash, got identical %s", hUTC)
	}
}

func TestEventStore_VerifyHashChainDetectsTamperedOccurredAt(t *testing.T) {
	pool := testutil.NewTestDB(t)
	es := NewEventStore(pool)
	ctx := context.Background()

	taipeiLoc := time.FixedZone("UTC+8", 8*3600)
	occurredAt := time.Date(2026, 12, 23, 11, 7, 56, 654321987, taipeiLoc)
	eventID := platform.NewULID(occurredAt)

	env, err := es.Append(ctx, auditstore.AppendInput{
		EventID:         eventID,
		BUID:            "bu-alpha",
		AggregateType:   "decision_node",
		AggregateID:     "node-time-1",
		ExpectedVersion: 0,
		EventType:       "DecisionNodeProposed",
		SchemaVersion:   1,
		OccurredAt:      occurredAt,
		Actor: identity.Actor{
			UserID: "u-builder-1",
			Role:   identity.RoleBuilder,
			Via:    identity.ViaWeb,
		},
		CausationID:   "cmd-1",
		CorrelationID: "corr-1",
		PIIClass:      "none",
		Payload:       json.RawMessage(`{"event_id":"` + eventID + `","title":"Time Test"}`),
	})
	if err != nil {
		t.Fatalf("append event: %v", err)
	}
	if env.EventID != eventID {
		t.Fatalf("envelope EventID=%q, want %q", env.EventID, eventID)
	}

	res, err := es.VerifyHashChain(ctx)
	if err != nil {
		t.Fatalf("verify initial chain: %v", err)
	}
	if !res.Valid || res.TotalEvents != 1 {
		t.Fatalf("expected valid chain with 1 event, got %+v", res)
	}

	// Simulate out-of-band tampering of ONLY occurred_at while keeping payload unchanged.
	if _, err := pool.Exec(ctx, `ALTER TABLE events DISABLE TRIGGER trg_events_prevent_mutation`); err != nil {
		t.Fatalf("disable trigger: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE events SET occurred_at = occurred_at + interval '1 microsecond' WHERE event_seq = 1`); err != nil {
		t.Fatalf("tamper occurred_at: %v", err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE events ENABLE TRIGGER trg_events_prevent_mutation`); err != nil {
		t.Fatalf("enable trigger: %v", err)
	}

	resAfter, err := es.VerifyHashChain(ctx)
	if err != nil {
		t.Fatalf("verify tampered chain: %v", err)
	}
	if resAfter.Valid || resAfter.BrokenAtSeq != 1 {
		t.Fatalf("expected tampered occurred_at to fail verification at seq 1, got %+v", resAfter)
	}
}

func TestEventStore_VerifyHashChainConcurrentSnapshotConsistency(t *testing.T) {
	pool := testutil.NewTestDB(t)
	es := NewEventStore(pool)
	ctx := context.Background()

	const numWriters = 16
	const numReaders = 16
	var wg sync.WaitGroup
	errCh := make(chan error, numWriters+numReaders*4)

	for w := 0; w < numWriters; w++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			now := time.Now().UTC()
			eventID := platform.NewULID(now)
			_, err := es.Append(ctx, auditstore.AppendInput{
				EventID:         eventID,
				BUID:            "bu-alpha",
				AggregateType:   "decision_node",
				AggregateID:     fmt.Sprintf("node-snap-%d", idx),
				ExpectedVersion: 0,
				EventType:       "DecisionNodeProposed",
				SchemaVersion:   1,
				OccurredAt:      now,
				Actor: identity.Actor{
					UserID: "u-builder-1",
					Role:   identity.RoleBuilder,
					Via:    identity.ViaWeb,
				},
				Payload: json.RawMessage(fmt.Sprintf(`{"event_id":%q,"idx":%d}`, eventID, idx)),
			})
			if err != nil {
				errCh <- fmt.Errorf("writer %d append: %w", idx, err)
			}
		}(w)
	}

	for r := 0; r < numReaders; r++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 4; j++ {
				res, err := es.VerifyHashChain(ctx)
				if err != nil {
					errCh <- fmt.Errorf("reader %d verify: %w", idx, err)
					return
				}
				if !res.Valid {
					errCh <- fmt.Errorf("reader %d got invalid snapshot result: %+v", idx, res)
					return
				}
				if res.TotalEvents != res.LastEventSeq {
					errCh <- fmt.Errorf("reader %d snapshot skew: total=%d head=%d", idx, res.TotalEvents, res.LastEventSeq)
					return
				}
			}
		}(r)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	finalRes, err := es.VerifyHashChain(ctx)
	if err != nil {
		t.Fatalf("final verify: %v", err)
	}
	if !finalRes.Valid || finalRes.TotalEvents != numWriters {
		t.Fatalf("expected valid chain with %d events, got %+v", numWriters, finalRes)
	}
}

func TestEventStore_VerifyHashChainWithOuterDefaultTxUsesConsistentSnapshot(t *testing.T) {
	pool := testutil.NewTestDB(t)
	es := NewEventStore(pool)
	ctx := context.Background()

	outerTx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		t.Fatalf("begin outer default tx: %v", err)
	}
	defer func() {
		_ = outerTx.Rollback(context.Background())
	}()
	outerCtx := pgxdb.WithTx(ctx, outerTx)

	const numWriters = 12
	const numReaders = 8
	var wg sync.WaitGroup
	errCh := make(chan error, numWriters+numReaders*4)

	for w := 0; w < numWriters; w++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			now := time.Now().UTC()
			eventID := platform.NewULID(now)
			_, err := es.Append(ctx, auditstore.AppendInput{
				EventID:         eventID,
				BUID:            "bu-alpha",
				AggregateType:   "decision_node",
				AggregateID:     fmt.Sprintf("node-outertx-%d", idx),
				ExpectedVersion: 0,
				EventType:       "DecisionNodeProposed",
				SchemaVersion:   1,
				OccurredAt:      now,
				Actor: identity.Actor{
					UserID: "u-builder-1",
					Role:   identity.RoleBuilder,
					Via:    identity.ViaWeb,
				},
				Payload: json.RawMessage(fmt.Sprintf(`{"event_id":%q,"idx":%d}`, eventID, idx)),
			})
			if err != nil {
				errCh <- fmt.Errorf("writer %d append: %w", idx, err)
			}
		}(w)
	}

	for r := 0; r < numReaders; r++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 4; j++ {
				res, err := es.VerifyHashChain(outerCtx)
				if err != nil {
					errCh <- fmt.Errorf("reader %d verify: %w", idx, err)
					return
				}
				if !res.Valid || res.TotalEvents != res.LastEventSeq {
					errCh <- fmt.Errorf("reader %d snapshot skew with outer tx: %+v", idx, res)
					return
				}
			}
		}(r)
	}

	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	finalRes, err := es.VerifyHashChain(outerCtx)
	if err != nil {
		t.Fatalf("final verify with outer tx: %v", err)
	}
	if !finalRes.Valid || finalRes.TotalEvents != numWriters {
		t.Fatalf("expected valid chain with %d events, got %+v", numWriters, finalRes)
	}
}

func TestIdempotencyStore_ReusesExpiredKeyWithoutOverwritingUnexpired(t *testing.T) {
	pool := testutil.NewTestDB(t)
	store := NewIdempotencyStore(pool)
	ctx := context.Background()

	scope := auditstore.IdempotencyKey{
		PrincipalUserID: "u-builder-s7",
		BUID:            "bu-alpha",
		Operation:       "create_decision_node",
		Key:             "11111111-1111-4111-8111-111111111111",
	}

	oldFP := "sha256:" + strings.Repeat("a", 64)
	newFP := "sha256:" + strings.Repeat("b", 64)
	overwriteFP := "sha256:" + strings.Repeat("c", 64)

	// 1. Insert an already-expired record
	if err := store.Save(ctx, auditstore.IdempotencyRecord{
		Scope:              scope,
		RequestFingerprint: oldFP,
		ResponseStatus:     201,
		ResponseBody:       json.RawMessage(`{"node_id":"old-node"}`),
		AggregateID:        "old-node",
		ResultingVersion:   1,
		ExpiresAt:          time.Now().UTC().Add(-time.Minute),
	}); err != nil {
		t.Fatalf("save expired record: %v", err)
	}

	if _, found, err := store.Get(ctx, scope); err != nil {
		t.Fatalf("get expired record: %v", err)
	} else if found {
		t.Fatalf("expected expired record not to be returned by Get")
	}

	// 2. Reuse the same key inside LockScope -> Get -> Save after expiry
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	txCtx := pgxdb.WithTx(ctx, tx)
	if err := store.LockScope(txCtx, scope); err != nil {
		t.Fatalf("lock scope: %v", err)
	}
	if _, found, err := store.Get(txCtx, scope); err != nil {
		t.Fatalf("get in tx: %v", err)
	} else if found {
		t.Fatalf("expected expired record not found in tx")
	}
	if err := store.Save(txCtx, auditstore.IdempotencyRecord{
		Scope:              scope,
		RequestFingerprint: newFP,
		ResponseStatus:     201,
		ResponseBody:       json.RawMessage(`{"node_id":"new-node"}`),
		AggregateID:        "new-node",
		ResultingVersion:   1,
		ExpiresAt:          time.Now().UTC().Add(time.Hour),
	}); err != nil {
		t.Fatalf("save after expiry reuse: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit tx: %v", err)
	}

	rec, found, err := store.Get(ctx, scope)
	if err != nil || !found {
		t.Fatalf("expected new record to be found after expiry reuse, found=%v err=%v", found, err)
	}
	if rec.RequestFingerprint != newFP || rec.AggregateID != "new-node" {
		t.Fatalf("unexpected reused record: %+v", rec)
	}

	// 3. Unexpired record MUST NOT be overwritten by a duplicate Save
	if err := store.Save(ctx, auditstore.IdempotencyRecord{
		Scope:              scope,
		RequestFingerprint: overwriteFP,
		ResponseStatus:     201,
		ResponseBody:       json.RawMessage(`{"node_id":"overwrite-node"}`),
		AggregateID:        "overwrite-node",
		ResultingVersion:   1,
		ExpiresAt:          time.Now().UTC().Add(time.Hour),
	}); err == nil {
		t.Fatalf("expected duplicate Save of unexpired record to fail, but it succeeded")
	}

	recAfter, foundAfter, err := store.Get(ctx, scope)
	if err != nil || !foundAfter {
		t.Fatalf("get after failed overwrite: found=%v err=%v", foundAfter, err)
	}
	if recAfter.RequestFingerprint != newFP || recAfter.AggregateID != "new-node" {
		t.Fatalf("unexpired record was unexpectedly overwritten: %+v", recAfter)
	}
}
