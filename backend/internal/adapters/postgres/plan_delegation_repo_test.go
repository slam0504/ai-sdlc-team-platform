package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
	"github.com/slam0504/ai-sdlc-team-platform/backend/migrations"
)

func seedDelegationPlan(t *testing.T, ctx context.Context, pool *pgxpool.Pool, buID, planID string) {
	t.Helper()
	now := time.Date(2026, 12, 28, 6, 0, 0, 0, time.UTC)
	p := plan.RehydratePlan(plan.RehydratePlanParams{
		ID:              planID,
		BUID:            buID,
		Title:           "Delegation Test Plan " + planID,
		Goal:            "Verify M2 delegation persistence",
		Status:          plan.StatusApplied,
		Layer:           plan.LayerTechnical,
		VisibilityGroup: "grp-alpha-core",
		SourceGroups:    []string{"grp-alpha-core"},
		Version:         1,
		CreatedBy:       "usr-builder-1",
		UpdatedBy:       "usr-builder-1",
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	if err := postgres.NewPlanRepository(pool).Create(ctx, p); err != nil {
		t.Fatalf("seed plan %s: %v", planID, err)
	}
}

func TestPlanDelegationMigration_007UpAndDownIdempotent(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()

	// Verify 007 tables and partial unique index exist after NewTestDB -> ApplyAll.
	for _, table := range []string{"plan_delegations", "plan_spec_snapshots"} {
		var exists bool
		if err := pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.tables
				WHERE table_schema = current_schema() AND table_name = $1
			)
		`, table).Scan(&exists); err != nil {
			t.Fatalf("check table %s: %v", table, err)
		}
		if !exists {
			t.Fatalf("expected table %s to exist after ApplyAll", table)
		}
	}

	var idxExists bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pg_indexes
			WHERE schemaname = current_schema() AND indexname = 'uq_plan_delegations_active_owner'
		)
	`).Scan(&idxExists); err != nil {
		t.Fatalf("check unique index: %v", err)
	}
	if !idxExists {
		t.Fatalf("expected uq_plan_delegations_active_owner partial unique index to exist")
	}

	// Verify idempotent re-run of 007_plan_delegation.up.sql.
	upSQL, err := migrations.FS.ReadFile("007_plan_delegation.up.sql")
	if err != nil {
		t.Fatalf("read 007 up sql: %v", err)
	}
	if _, err := pool.Exec(ctx, string(upSQL)); err != nil {
		t.Fatalf("re-run 007 up sql idempotently: %v", err)
	}

	// Verify 007_plan_delegation.down.sql cleanly rolls back and 007 up can be re-applied.
	downSQL, err := migrations.FS.ReadFile("007_plan_delegation.down.sql")
	if err != nil {
		t.Fatalf("read 007 down sql: %v", err)
	}
	if _, err := pool.Exec(ctx, string(downSQL)); err != nil {
		t.Fatalf("run 007 down sql: %v", err)
	}
	for _, table := range []string{"plan_delegations", "plan_spec_snapshots"} {
		var exists bool
		if err := pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM information_schema.tables
				WHERE table_schema = current_schema() AND table_name = $1
			)
		`, table).Scan(&exists); err != nil {
			t.Fatalf("check dropped table %s: %v", table, err)
		}
		if exists {
			t.Fatalf("expected table %s to be dropped after 007 down", table)
		}
	}

	if _, err := pool.Exec(ctx, string(upSQL)); err != nil {
		t.Fatalf("re-apply 007 up sql after down: %v", err)
	}
}

func TestPlanDelegationRepository_CRUD_OptimisticLock_And_TxEventChain(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedPlanTestBUs(t, ctx, pool)
	seedDelegationPlan(t, ctx, pool, "bu-alpha", "plan-del-1")
	seedDelegationPlan(t, ctx, pool, "bu-alpha", "plan-del-2")

	repo := postgres.NewPlanDelegationRepository(pool)
	eventStore := postgres.NewEventStore(pool)
	txMgr := pgxdb.NewTxManager(pool)
	now := time.Date(2026, 12, 28, 7, 0, 0, 0, time.UTC)

	d1, err := plan.NewPlanDelegation(plan.NewPlanDelegationParams{
		ID:             "del-pg-1",
		PlanID:         "plan-del-1",
		BUID:           "bu-alpha",
		OwnerUserID:    "usr-builder-1",
		AppliedNodeIDs: []string{"node-b", "node-a"},
		Now:            now,
	})
	if err != nil {
		t.Fatalf("NewPlanDelegation: %v", err)
	}

	// Atomically create delegation, save v1 snapshot, and append PlanDelegated event inside a transaction.
	payloadBytes, err := json.Marshal(plan.PlanDelegatedPayload{
		DelegationID:    d1.ID,
		PlanID:          d1.PlanID,
		BUID:            d1.BUID,
		OwnerUserID:     d1.OwnerUserID,
		Status:          d1.Status,
		SnapshotVersion: d1.SnapshotVersion,
		AppliedNodeIDs:  d1.AppliedNodeIDs,
		DelegatedAt:     d1.DelegatedAt,
	})
	if err != nil {
		t.Fatalf("marshal PlanDelegatedPayload: %v", err)
	}

	if err := txMgr.WithinTx(ctx, func(txCtx context.Context) error {
		if err := repo.Create(txCtx, d1); err != nil {
			return err
		}
		if err := repo.SaveSnapshot(txCtx, plandelegation.SpecSnapshot{
			PlanID:          d1.PlanID,
			DelegationID:    d1.ID,
			SnapshotVersion: 1,
			BUID:            d1.BUID,
			Title:           "Delegation Test Plan",
			Goal:            "Goal v1",
			AppliedNodeIDs:  d1.AppliedNodeIDs,
			Nodes: []plandelegation.SpecNodeSnapshot{
				{
					NodeID:         "node-a",
					NodeType:       "spec",
					Title:          "Spec A",
					Summary:        "Summary A",
					LifecycleState: "Active",
					Version:        1,
					Rules:          []string{"rule-1"},
					CornerCases:    []string{"cc-1"},
					WhyRefs:        []decision.WhyReference{{SourceType: "plan", SourceID: d1.PlanID, Summary: "Why A", CapturedAt: now}},
					Gates:          []agent.GateStatusSummary{{GateDecisionID: "gd-1", GateID: "Gate1", State: "active"}},
				},
			},
			CreatedAt: now,
		}); err != nil {
			return err
		}
		_, err := eventStore.Append(txCtx, auditstore.AppendInput{
			BUID:            d1.BUID,
			AggregateType:   plan.AggregateTypePlanDelegation,
			AggregateID:     d1.ID,
			ExpectedVersion: 0,
			EventType:       plan.EventPlanDelegated,
			SchemaVersion:   1,
			OccurredAt:      now,
			Actor: identity.Actor{
				UserID: "usr-builder-1",
				Role:   identity.RoleBuilder,
				Via:    identity.ViaWeb,
			},
			CorrelationID: "corr-del-1",
			PIIClass:      "internal",
			Payload:       payloadBytes,
		})
		return err
	}); err != nil {
		t.Fatalf("WithinTx create delegation + snapshot + event: %v", err)
	}

	// Verify hash chain remains valid.
	chainRes, err := eventStore.VerifyHashChain(ctx)
	if err != nil || !chainRes.Valid {
		t.Fatalf("VerifyHashChain = (%+v, %v), want valid", chainRes, err)
	}

	// Verify GetByID & cross-BU isolation.
	got, err := repo.GetByID(ctx, "bu-alpha", "del-pg-1")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Status != plan.DelegationStatusDelegated || got.Version != 1 || !slices.Equal(got.AppliedNodeIDs, []string{"node-a", "node-b"}) {
		t.Fatalf("unexpected GetByID result: %+v", got)
	}
	if _, err := repo.GetByID(ctx, "bu-beta", "del-pg-1"); !errors.Is(err, plandelegation.ErrNotFound) {
		t.Fatalf("cross-BU GetByID err = %v, want ErrNotFound", err)
	}

	// Cross-BU UpdateWithVersion (both matching and mismatched expectedVersion) must fail with ErrNotFound and leave original BU intact.
	crossBUUpdate := plan.RehydratePlanDelegation(plan.RehydratePlanDelegationParams{
		ID:             got.ID,
		PlanID:         got.PlanID,
		BUID:           "bu-beta",
		OwnerUserID:    got.OwnerUserID,
		Status:         plan.DelegationStatusRevoked,
		AppliedNodeIDs: []string{"node-tampered"},
		Version:        2,
		SyncError:      "cross-bu-tamper",
		DelegatedAt:    got.DelegatedAt,
		UpdatedAt:      now.Add(10 * time.Minute),
	})
	if err := repo.UpdateWithVersion(ctx, crossBUUpdate, 1); !errors.Is(err, plandelegation.ErrNotFound) {
		t.Fatalf("cross-BU UpdateWithVersion(v1) err = %v, want ErrNotFound", err)
	}
	if err := repo.UpdateWithVersion(ctx, crossBUUpdate, 99); !errors.Is(err, plandelegation.ErrNotFound) {
		t.Fatalf("cross-BU UpdateWithVersion(v99) err = %v, want ErrNotFound", err)
	}
	unchanged, err := repo.GetByID(ctx, "bu-alpha", got.ID)
	if err != nil {
		t.Fatalf("GetByID after cross-BU update attempt: %v", err)
	}
	if unchanged.Status != plan.DelegationStatusDelegated || unchanged.Version != 1 || unchanged.SyncError != "" || !slices.Equal(unchanged.AppliedNodeIDs, []string{"node-a", "node-b"}) {
		t.Fatalf("cross-BU UpdateWithVersion modified original BU record: %+v", unchanged)
	}

	// Verify GetActiveByPlanAndOwner & List queries.
	active, err := repo.GetActiveByPlanAndOwner(ctx, "bu-alpha", "plan-del-1", "usr-builder-1")
	if err != nil || active.ID != "del-pg-1" {
		t.Fatalf("GetActiveByPlanAndOwner = (%+v, %v)", active, err)
	}
	byNode, err := repo.ListNonTerminalByAppliedNode(ctx, "bu-alpha", "node-a", "usr-builder-1")
	if err != nil || len(byNode) != 1 || byNode[0].ID != "del-pg-1" {
		t.Fatalf("ListNonTerminalByAppliedNode = (%+v, %v)", byNode, err)
	}
	byNodeAllOwners, err := repo.ListNonTerminalByAppliedNode(ctx, "bu-alpha", "node-b", "")
	if err != nil || len(byNodeAllOwners) != 1 {
		t.Fatalf("ListNonTerminalByAppliedNode(all owners) = (%+v, %v)", byNodeAllOwners, err)
	}

	// Advance building -> UpdateWithVersion succeeds (v1 -> v2).
	if err := got.MarkBuilding("node-a", now.Add(time.Minute)); err != nil {
		t.Fatalf("MarkBuilding: %v", err)
	}
	got.SyncError = "transient note"
	if err := repo.UpdateWithVersion(ctx, got, 1); err != nil {
		t.Fatalf("UpdateWithVersion(v1): %v", err)
	}
	if got.Version != 2 {
		t.Fatalf("got.Version = %d, want 2", got.Version)
	}

	// Stale expectedVersion fails with ErrConflict and auditstore.ConcurrencyConflictError.
	err = repo.UpdateWithVersion(ctx, got, 1)
	if !errors.Is(err, plandelegation.ErrConflict) {
		t.Fatalf("stale UpdateWithVersion err = %v, want ErrConflict", err)
	}
	var concErr *auditstore.ConcurrencyConflictError
	if !errors.As(err, &concErr) || concErr.ExpectedVersion != 1 || concErr.CurrentVersion != 2 {
		t.Fatalf("expected ConcurrencyConflictError(1->2), got %v", err)
	}

	// Non-existent delegation UpdateWithVersion returns ErrNotFound.
	missing, _ := plan.NewPlanDelegation(plan.NewPlanDelegationParams{
		ID: "del-missing", PlanID: "plan-del-1", BUID: "bu-alpha", OwnerUserID: "usr-builder-1", AppliedNodeIDs: []string{"node-a"}, Now: now,
	})
	if err := repo.UpdateWithVersion(ctx, missing, 1); !errors.Is(err, plandelegation.ErrNotFound) {
		t.Fatalf("missing UpdateWithVersion err = %v, want ErrNotFound", err)
	}

	// Complete all nodes -> delivered (terminal). After terminal, same owner can create a new delegation on the same plan!
	if _, err := got.RecordNodeCompleted("node-a", now.Add(2*time.Minute)); err != nil {
		t.Fatalf("RecordNodeCompleted node-a: %v", err)
	}
	if err := repo.UpdateWithVersion(ctx, got, 2); err != nil {
		t.Fatalf("UpdateWithVersion(v2): %v", err)
	}
	delivered, err := got.RecordNodeCompleted("node-b", now.Add(3*time.Minute))
	if err != nil || !delivered {
		t.Fatalf("RecordNodeCompleted node-b = (%v, %v), want (true, nil)", delivered, err)
	}
	got.SyncError = ""
	if err := repo.UpdateWithVersion(ctx, got, 3); err != nil {
		t.Fatalf("UpdateWithVersion(v3): %v", err)
	}

	if _, err := repo.GetActiveByPlanAndOwner(ctx, "bu-alpha", "plan-del-1", "usr-builder-1"); !errors.Is(err, plandelegation.ErrNotFound) {
		t.Fatalf("GetActiveByPlanAndOwner after delivered = %v, want ErrNotFound", err)
	}
	if nonTerm, err := repo.ListNonTerminalByPlan(ctx, "bu-alpha", "plan-del-1"); err != nil || len(nonTerm) != 0 {
		t.Fatalf("ListNonTerminalByPlan after delivered = (%+v, %v), want empty", nonTerm, err)
	}

	// Creating another delegation for the same (plan_id, owner_user_id) after delivered succeeds.
	d2, err := plan.NewPlanDelegation(plan.NewPlanDelegationParams{
		ID:             "del-pg-2",
		PlanID:         "plan-del-1",
		BUID:           "bu-alpha",
		OwnerUserID:    "usr-builder-1",
		AppliedNodeIDs: []string{"node-c"},
		Now:            now.Add(4 * time.Minute),
	})
	if err != nil {
		t.Fatalf("NewPlanDelegation d2: %v", err)
	}
	if err := repo.Create(ctx, d2); err != nil {
		t.Fatalf("Create d2 after delivered: %v", err)
	}

	// List queries return both historical & active records in expected scope.
	byPlanOwner, err := repo.ListByPlanAndOwner(ctx, "bu-alpha", "plan-del-1", "usr-builder-1")
	if err != nil || len(byPlanOwner) != 2 {
		t.Fatalf("ListByPlanAndOwner = (%d, %v), want 2", len(byPlanOwner), err)
	}
	byPlan, err := repo.ListByPlan(ctx, "bu-alpha", "plan-del-1")
	if err != nil || len(byPlan) != 2 {
		t.Fatalf("ListByPlan = (%d, %v), want 2", len(byPlan), err)
	}
	byBUOwner, err := repo.ListByBUAndOwner(ctx, "bu-alpha", "usr-builder-1")
	if err != nil || len(byBUOwner) != 2 {
		t.Fatalf("ListByBUAndOwner = (%d, %v), want 2", len(byBUOwner), err)
	}
}

func TestPlanDelegationRepository_TxRollbackAtomicity(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedPlanTestBUs(t, ctx, pool)
	seedDelegationPlan(t, ctx, pool, "bu-alpha", "plan-rollback")

	repo := postgres.NewPlanDelegationRepository(pool)
	eventStore := postgres.NewEventStore(pool)
	txMgr := pgxdb.NewTxManager(pool)
	now := time.Date(2026, 12, 28, 7, 30, 0, 0, time.UTC)

	d, err := plan.NewPlanDelegation(plan.NewPlanDelegationParams{
		ID:             "del-rollback-1",
		PlanID:         "plan-rollback",
		BUID:           "bu-alpha",
		OwnerUserID:    "usr-builder-1",
		AppliedNodeIDs: []string{"node-1"},
		Now:            now,
	})
	if err != nil {
		t.Fatalf("NewPlanDelegation: %v", err)
	}
	payloadBytes, err := json.Marshal(plan.PlanDelegatedPayload{
		DelegationID:    d.ID,
		PlanID:          d.PlanID,
		BUID:            d.BUID,
		OwnerUserID:     d.OwnerUserID,
		Status:          d.Status,
		SnapshotVersion: d.SnapshotVersion,
		AppliedNodeIDs:  d.AppliedNodeIDs,
		DelegatedAt:     d.DelegatedAt,
	})
	if err != nil {
		t.Fatalf("marshal PlanDelegatedPayload: %v", err)
	}

	sentinelErr := errors.New("intentional rollback")
	err = txMgr.WithinTx(ctx, func(txCtx context.Context) error {
		if err := repo.Create(txCtx, d); err != nil {
			return err
		}
		if err := repo.SaveSnapshot(txCtx, plandelegation.SpecSnapshot{
			PlanID:          d.PlanID,
			DelegationID:    d.ID,
			SnapshotVersion: 1,
			BUID:            d.BUID,
			Title:           "Rollback Plan",
			Goal:            "Should roll back",
			AppliedNodeIDs:  d.AppliedNodeIDs,
			CreatedAt:       now,
		}); err != nil {
			return err
		}
		if _, err := eventStore.Append(txCtx, auditstore.AppendInput{
			BUID:            d.BUID,
			AggregateType:   plan.AggregateTypePlanDelegation,
			AggregateID:     d.ID,
			ExpectedVersion: 0,
			EventType:       plan.EventPlanDelegated,
			SchemaVersion:   1,
			OccurredAt:      now,
			Actor: identity.Actor{
				UserID: "usr-builder-1",
				Role:   identity.RoleBuilder,
				Via:    identity.ViaWeb,
			},
			CorrelationID: "corr-del-rollback",
			PIIClass:      "internal",
			Payload:       payloadBytes,
		}); err != nil {
			return err
		}
		return sentinelErr
	})
	if !errors.Is(err, sentinelErr) {
		t.Fatalf("WithinTx err = %v, want sentinelErr", err)
	}

	if _, err := repo.GetByID(ctx, "bu-alpha", d.ID); !errors.Is(err, plandelegation.ErrNotFound) {
		t.Fatalf("GetByID after rollback err = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetSnapshot(ctx, d.ID, 1); !errors.Is(err, plandelegation.ErrNotFound) {
		t.Fatalf("GetSnapshot after rollback err = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetLatestSnapshot(ctx, d.ID); !errors.Is(err, plandelegation.ErrNotFound) {
		t.Fatalf("GetLatestSnapshot after rollback err = %v, want ErrNotFound", err)
	}
	events, err := eventStore.ListAggregateEvents(ctx, plan.AggregateTypePlanDelegation, d.ID)
	if err != nil {
		t.Fatalf("ListAggregateEvents after rollback: %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("expected 0 events after rollback, got %d", len(events))
	}
	chainRes, err := eventStore.VerifyHashChain(ctx)
	if err != nil || !chainRes.Valid {
		t.Fatalf("VerifyHashChain after rollback = (%+v, %v), want valid", chainRes, err)
	}
}

func TestPlanDelegationRepository_Snapshots_V1AndV2(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedPlanTestBUs(t, ctx, pool)
	seedDelegationPlan(t, ctx, pool, "bu-alpha", "plan-snap-del")

	repo := postgres.NewPlanDelegationRepository(pool)
	now := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)

	d, err := plan.NewPlanDelegation(plan.NewPlanDelegationParams{
		ID: "del-snap-1", PlanID: "plan-snap-del", BUID: "bu-alpha", OwnerUserID: "usr-builder-1", AppliedNodeIDs: []string{"node-1"}, Now: now,
	})
	if err != nil {
		t.Fatalf("NewPlanDelegation: %v", err)
	}
	if err := repo.Create(ctx, d); err != nil {
		t.Fatalf("Create: %v", err)
	}

	snap1 := plandelegation.SpecSnapshot{
		PlanID: "plan-snap-del", DelegationID: d.ID, SnapshotVersion: 1, BUID: "bu-alpha",
		Title: "Title v1", Goal: "Goal v1", AppliedNodeIDs: []string{"node-1"},
		Nodes: []plandelegation.SpecNodeSnapshot{
			{NodeID: "node-1", NodeType: "spec", Title: "Node 1", Summary: "S1", LifecycleState: "Active", Version: 1, Rules: []string{"r1"}, CornerCases: []string{"c1"}},
		},
		CreatedAt: now,
	}
	snap2 := plandelegation.SpecSnapshot{
		PlanID: "plan-snap-del", DelegationID: d.ID, SnapshotVersion: 2, BUID: "bu-alpha",
		Title: "Title v2", Goal: "Goal v2", AppliedNodeIDs: []string{"node-1", "node-2"},
		Nodes: []plandelegation.SpecNodeSnapshot{
			{NodeID: "node-1", NodeType: "spec", Title: "Node 1 updated", Summary: "S1b", LifecycleState: "Active", Version: 2},
			{NodeID: "node-2", NodeType: "api", Title: "Node 2", Summary: "S2", LifecycleState: "Active", Version: 1},
		},
		CreatedAt: now.Add(5 * time.Minute),
	}

	if err := repo.SaveSnapshot(ctx, snap1); err != nil {
		t.Fatalf("SaveSnapshot v1: %v", err)
	}
	if err := repo.SaveSnapshot(ctx, snap2); err != nil {
		t.Fatalf("SaveSnapshot v2: %v", err)
	}

	got1, err := repo.GetSnapshot(ctx, d.ID, 1)
	if err != nil {
		t.Fatalf("GetSnapshot v1: %v", err)
	}
	if got1.Title != "Title v1" || len(got1.Nodes) != 1 || !slices.Equal(got1.Nodes[0].Rules, []string{"r1"}) {
		t.Fatalf("unexpected v1 snapshot: %+v", got1)
	}

	got2, err := repo.GetSnapshot(ctx, d.ID, 2)
	if err != nil {
		t.Fatalf("GetSnapshot v2: %v", err)
	}
	if got2.Title != "Title v2" || len(got2.Nodes) != 2 || !slices.Equal(got2.AppliedNodeIDs, []string{"node-1", "node-2"}) {
		t.Fatalf("unexpected v2 snapshot: %+v", got2)
	}

	latest, err := repo.GetLatestSnapshot(ctx, d.ID)
	if err != nil {
		t.Fatalf("GetLatestSnapshot: %v", err)
	}
	if latest.SnapshotVersion != 2 || latest.Title != "Title v2" {
		t.Fatalf("unexpected latest snapshot: %+v", latest)
	}

	if _, err := repo.GetSnapshot(ctx, d.ID, 99); !errors.Is(err, plandelegation.ErrNotFound) {
		t.Fatalf("missing version err = %v, want ErrNotFound", err)
	}
	if _, err := repo.GetLatestSnapshot(ctx, "del-missing"); !errors.Is(err, plandelegation.ErrNotFound) {
		t.Fatalf("missing delegation snapshot err = %v, want ErrNotFound", err)
	}
}

func TestPlanDelegationRepository_ListAllGateStatesForPlan_ReturnsAllStates(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedPlanTestBUs(t, ctx, pool)

	eventStore := postgres.NewEventStore(pool)
	decRepo := postgres.NewDecisionRepository(pool)
	gateRepo := postgres.NewGateRepository(pool)
	repo := postgres.NewPlanDelegationRepository(pool)
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)

	env, err := eventStore.Append(ctx, auditstore.AppendInput{
		BUID: "bu-alpha", AggregateType: decision.AggregateTypeDecisionNode, AggregateID: "node-gate-seed",
		ExpectedVersion: 0, EventType: "DecisionNodeProposed", SchemaVersion: 1, OccurredAt: now,
		Actor:         identity.Actor{UserID: "usr-owner", Role: identity.RoleBUOwner, Via: identity.ViaWeb},
		CorrelationID: "corr-gate-seed", PIIClass: "internal", Payload: json.RawMessage(`{}`),
	})
	if err != nil {
		t.Fatalf("append seed event: %v", err)
	}

	// Node linked via WhyRefs (legacy/without gate bindings plan_id).
	if err := decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID: "node-plan-whyref", BUID: "bu-alpha", NodeType: decision.NodeSpec,
		LifecycleState: decision.StateProposed, RiskTier: decision.RiskHigh, AggregateVersion: 1,
		Title: "WhyRef Linked Node", Summary: "Linked via plan:plan-target",
		OwnerUserID: "usr-owner", OwnerRole: identity.RoleBUOwner, VisibilityGroup: "grp-alpha-core",
		WhyRefs:      []decision.WhyReference{{SourceType: "plan", SourceID: "plan:plan-target", Summary: "Why", CapturedAt: now}},
		LastEventSeq: env.EventSeq, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("UpsertNode: %v", err)
	}

	allStates := []gate.State{
		gate.StatePending,
		gate.StateActive,
		gate.StateRejected,
		gate.StateExpired,
		gate.StateStale,
		gate.StateSuperseded,
	}
	for i, st := range allStates {
		gd := auditstore.GateDecisionView{
			GateDecisionID:         gate.GateDecisionID(fmt.Sprintf("gd-plan-%d", i)),
			BUID:                   "bu-alpha",
			GateID:                 gate.Gate1,
			State:                  st,
			TargetAggregateType:    decision.AggregateTypeDecisionNode,
			TargetAggregateID:      "node-plan-whyref",
			TargetAggregateVersion: 1,
			AuthorUserID:           "usr-builder-1",
			ForbidAuthorApproval:   true,
			MinApprovers:           1,
			RequiredRoles:          []identity.Role{identity.RoleBUOwner},
			ExpiresAt:              now.Add(24 * time.Hour),
			AggregateVersion:       1,
			LastEventSeq:           env.EventSeq,
			CreatedAt:              now.Add(time.Duration(i) * time.Second),
			UpdatedAt:              now.Add(time.Duration(i) * time.Second),
		}
		// Mix bindings->>'plan_id' and empty bindings (resolved via node why_refs).
		if i < 4 {
			gd.Bindings = map[string]any{"plan_id": "plan-target"}
		}
		if err := gateRepo.UpsertGate(ctx, gd); err != nil {
			t.Fatalf("UpsertGate %s: %v", st, err)
		}
	}

	// Unrelated gate belonging to another plan must NOT be returned.
	if err := gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID: "gd-other-plan", BUID: "bu-alpha", GateID: gate.Gate1, State: gate.StateRejected,
		TargetAggregateType: decision.AggregateTypeDecisionNode, TargetAggregateID: "node-plan-whyref", TargetAggregateVersion: 1,
		AuthorUserID: "usr-builder-1", ForbidAuthorApproval: true, MinApprovers: 1,
		RequiredRoles: []identity.Role{identity.RoleBUOwner}, Bindings: map[string]any{"plan_id": "plan-other"},
		ExpiresAt: now.Add(24 * time.Hour), AggregateVersion: 1, LastEventSeq: env.EventSeq, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("UpsertGate other plan: %v", err)
	}

	gotStates, err := repo.ListAllGateStatesForPlan(ctx, "bu-alpha", "plan-target")
	if err != nil {
		t.Fatalf("ListAllGateStatesForPlan: %v", err)
	}
	if !slices.Equal(gotStates, allStates) {
		t.Fatalf("ListAllGateStatesForPlan = %v, want %v", gotStates, allStates)
	}
}

func TestPlanDelegationRepository_ConcurrentCreate_PartialUniqueIndex(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedPlanTestBUs(t, ctx, pool)
	seedDelegationPlan(t, ctx, pool, "bu-alpha", "plan-concurrent")

	repo := postgres.NewPlanDelegationRepository(pool)
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

	// 1. Multiple goroutines competing for the same (plan_id, owner_user_id): exactly 1 succeeds, rest get ErrDuplicateActiveDelegation.
	const contenders = 12
	var okCount atomic.Int32
	var dupCount atomic.Int32
	var otherErrCount atomic.Int32

	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < contenders; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			d, err := plan.NewPlanDelegation(plan.NewPlanDelegationParams{
				ID:             fmt.Sprintf("del-race-%d", idx),
				PlanID:         "plan-concurrent",
				BUID:           "bu-alpha",
				OwnerUserID:    "usr-same-owner",
				AppliedNodeIDs: []string{"node-1"},
				Now:            now,
			})
			if err != nil {
				otherErrCount.Add(1)
				return
			}
			err = repo.Create(ctx, d)
			switch {
			case err == nil:
				okCount.Add(1)
			case errors.Is(err, plandelegation.ErrDuplicateActiveDelegation):
				dupCount.Add(1)
			default:
				otherErrCount.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if okCount.Load() != 1 || dupCount.Load() != contenders-1 || otherErrCount.Load() != 0 {
		t.Fatalf("same-owner race: ok=%d dup=%d other=%d, want ok=1 dup=%d other=0",
			okCount.Load(), dupCount.Load(), otherErrCount.Load(), contenders-1)
	}

	// 2. Multiple distinct owners concurrently creating delegations on the same Plan: ALL succeed.
	const distinctOwners = 6
	var multiOK atomic.Int32
	var multiErr atomic.Int32
	start2 := make(chan struct{})
	var wg2 sync.WaitGroup
	for i := 0; i < distinctOwners; i++ {
		wg2.Add(1)
		go func(idx int) {
			defer wg2.Done()
			<-start2
			d, err := plan.NewPlanDelegation(plan.NewPlanDelegationParams{
				ID:             fmt.Sprintf("del-owner-%d", idx),
				PlanID:         "plan-concurrent",
				BUID:           "bu-alpha",
				OwnerUserID:    fmt.Sprintf("usr-owner-%d", idx),
				AppliedNodeIDs: []string{"node-1"},
				Now:            now,
			})
			if err != nil {
				multiErr.Add(1)
				return
			}
			if err := repo.Create(ctx, d); err != nil {
				multiErr.Add(1)
				return
			}
			multiOK.Add(1)
		}(i)
	}
	close(start2)
	wg2.Wait()

	if multiOK.Load() != distinctOwners || multiErr.Load() != 0 {
		t.Fatalf("distinct-owners race: ok=%d err=%d, want ok=%d err=0",
			multiOK.Load(), multiErr.Load(), distinctOwners)
	}
}

func TestMemPlanDelegationRepo_ParityWithPostgresContracts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	gateRepo := testutil.NewMemGateRepo()
	decRepo := testutil.NewMemDecisionRepo()
	mem := testutil.NewMemPlanDelegationRepo().WithGateSources(gateRepo, decRepo)
	now := time.Date(2026, 12, 28, 11, 0, 0, 0, time.UTC)

	d1, _ := plan.NewPlanDelegation(plan.NewPlanDelegationParams{
		ID: "del-mem-1", PlanID: "plan-m", BUID: "bu-alpha", OwnerUserID: "usr-a", AppliedNodeIDs: []string{"node-1"}, Now: now,
	})
	dDup, _ := plan.NewPlanDelegation(plan.NewPlanDelegationParams{
		ID: "del-mem-dup", PlanID: "plan-m", BUID: "bu-alpha", OwnerUserID: "usr-a", AppliedNodeIDs: []string{"node-1"}, Now: now,
	})
	dOther, _ := plan.NewPlanDelegation(plan.NewPlanDelegationParams{
		ID: "del-mem-other", PlanID: "plan-m", BUID: "bu-alpha", OwnerUserID: "usr-b", AppliedNodeIDs: []string{"node-1"}, Now: now,
	})

	if err := mem.Create(ctx, d1); err != nil {
		t.Fatalf("mem.Create d1: %v", err)
	}
	if err := mem.Create(ctx, dDup); !errors.Is(err, plandelegation.ErrDuplicateActiveDelegation) {
		t.Fatalf("mem.Create duplicate err = %v, want ErrDuplicateActiveDelegation", err)
	}
	if err := mem.Create(ctx, dOther); err != nil {
		t.Fatalf("mem.Create other owner: %v", err)
	}

	_ = d1.MarkBuilding("node-1", now.Add(time.Minute))
	if err := mem.UpdateWithVersion(ctx, d1, 1); err != nil {
		t.Fatalf("mem.UpdateWithVersion(1): %v", err)
	}
	if err := mem.UpdateWithVersion(ctx, d1, 1); !errors.Is(err, plandelegation.ErrConflict) {
		t.Fatalf("mem stale UpdateWithVersion err = %v, want ErrConflict", err)
	}

	crossBUMem := plan.RehydratePlanDelegation(plan.RehydratePlanDelegationParams{
		ID:             d1.ID,
		PlanID:         d1.PlanID,
		BUID:           "bu-beta",
		OwnerUserID:    d1.OwnerUserID,
		Status:         plan.DelegationStatusRevoked,
		AppliedNodeIDs: []string{"node-tampered"},
		Version:        3,
		SyncError:      "cross-bu-tamper",
		DelegatedAt:    d1.DelegatedAt,
		UpdatedAt:      now.Add(2 * time.Minute),
	})
	if err := mem.UpdateWithVersion(ctx, crossBUMem, 2); !errors.Is(err, plandelegation.ErrNotFound) {
		t.Fatalf("mem cross-BU UpdateWithVersion(v2) err = %v, want ErrNotFound", err)
	}
	if err := mem.UpdateWithVersion(ctx, crossBUMem, 99); !errors.Is(err, plandelegation.ErrNotFound) {
		t.Fatalf("mem cross-BU UpdateWithVersion(v99) err = %v, want ErrNotFound", err)
	}
	stillAlpha, err := mem.GetByID(ctx, "bu-alpha", d1.ID)
	if err != nil {
		t.Fatalf("mem.GetByID after cross-BU update attempt: %v", err)
	}
	if stillAlpha.Status != plan.DelegationStatusBuilding || stillAlpha.Version != 2 || stillAlpha.SyncError != "" || !slices.Equal(stillAlpha.AppliedNodeIDs, []string{"node-1"}) {
		t.Fatalf("mem cross-BU UpdateWithVersion modified original BU record: %+v", stillAlpha)
	}

	if err := mem.SaveSnapshot(ctx, plandelegation.SpecSnapshot{
		PlanID: "plan-m", DelegationID: d1.ID, SnapshotVersion: 1, BUID: "bu-alpha", Title: "Snap1", AppliedNodeIDs: []string{"node-1"}, CreatedAt: now,
	}); err != nil {
		t.Fatalf("mem.SaveSnapshot: %v", err)
	}
	snap, err := mem.GetLatestSnapshot(ctx, d1.ID)
	if err != nil || snap.SnapshotVersion != 1 || snap.Title != "Snap1" {
		t.Fatalf("mem.GetLatestSnapshot = (%+v, %v)", snap, err)
	}

	_ = decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID: "node-1", BUID: "bu-alpha", NodeType: decision.NodeSpec, LifecycleState: decision.StateProposed,
		WhyRefs: []decision.WhyReference{{SourceType: "plan", SourceID: "plan-m"}},
	})
	_ = gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID: "gd-m-1", BUID: "bu-alpha", GateID: gate.Gate1, State: gate.StateActive,
		Bindings: map[string]any{"plan_id": "plan-m"},
	})
	_ = gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID: "gd-m-2", BUID: "bu-alpha", GateID: gate.Gate1, State: gate.StateExpired,
		TargetAggregateType: decision.AggregateTypeDecisionNode, TargetAggregateID: "node-1",
	})
	states, err := mem.ListAllGateStatesForPlan(ctx, "bu-alpha", "plan-m")
	if err != nil || !slices.Equal(states, []gate.State{gate.StateActive, gate.StateExpired}) {
		t.Fatalf("mem.ListAllGateStatesForPlan = (%v, %v)", states, err)
	}
}
