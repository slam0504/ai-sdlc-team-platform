package plan_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/idgen"

	adapteragent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/agentbridge"
	appplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

type advancerFaultRepo struct {
	plandelegation.Repository
	onUpdate func(ctx context.Context, d *domain.PlanDelegation, expectedVersion int64) error
}

func (r *advancerFaultRepo) UpdateWithVersion(ctx context.Context, d *domain.PlanDelegation, expectedVersion int64) error {
	if r.onUpdate != nil {
		if err := r.onUpdate(ctx, d, expectedVersion); err != nil {
			return err
		}
	}
	return r.Repository.UpdateWithVersion(ctx, d, expectedVersion)
}

type advancerFaultEventStore struct {
	auditstore.EventStore
	onAppend func(ctx context.Context, in auditstore.AppendInput) error
}

func (s *advancerFaultEventStore) Append(ctx context.Context, in auditstore.AppendInput) (auditstore.EventEnvelope, error) {
	if s.onAppend != nil {
		if err := s.onAppend(ctx, in); err != nil {
			return auditstore.EventEnvelope{}, err
		}
	}
	return s.EventStore.Append(ctx, in)
}

type advancerHarness struct {
	delRepo  *testutil.MemPlanDelegationRepo
	faultDel *advancerFaultRepo
	es       *testutil.MemEventStore
	faultES  *advancerFaultEventStore
	advancer *appplan.DelegationAdvancer
	svc      *appplan.DelegationService
	now      time.Time
	builder1 identity.Principal
}

func newAdvancerHarness(t *testing.T) *advancerHarness {
	t.Helper()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	ctx := context.Background()

	delRepo := testutil.NewMemPlanDelegationRepo()
	es := testutil.NewMemEventStore()
	planRepo := newMemPlanRepo()
	decRepo := testutil.NewMemDecisionRepo()
	gateRepo := testutil.NewMemGateRepo()
	profiles := testutil.NewMemProfileStore()
	tokens := newMemTokenStore()
	txMgr := testutil.NewMemTxManager(delRepo, es)

	faultDel := &advancerFaultRepo{Repository: delRepo}
	faultES := &advancerFaultEventStore{EventStore: es}

	seq := 0
	gen := idgen.GeneratorFunc(func() string {
		seq++
		return "01JADVTEST000000000000000" + string(rune('A'+seq))
	})

	advancer := appplan.NewDelegationAdvancer(appplan.DelegationAdvancerConfig{
		TxManager:      txMgr,
		DelegationRepo: faultDel,
		SnapshotStore:  delRepo,
		EventStore:     faultES,
		IDGen:          gen,
	}).WithNow(func() time.Time { return now })

	svc := appplan.NewDelegationService(appplan.DelegationServiceConfig{
		TxManager:      txMgr,
		PlanRepo:       planRepo,
		DelegationRepo: faultDel,
		SnapshotStore:  delRepo,
		GateReader:     delRepo,
		DecisionRepo:   decRepo,
		EventStore:     faultES,
		ProfileStore:   profiles,
		TokenStore:     tokens,
		PlanRenderer:   rendererBridge{inner: adapteragent.NewRenderer()},
		IDGen:          gen,
		MCPEndpoint:    "https://mcp.example.internal/mcp",
		Reconciler:     advancer,
		GateRepo:       gateRepo,
	}).WithNow(func() time.Time { return now })

	_ = planRepo.Create(ctx, domain.RehydratePlan(domain.RehydratePlanParams{
		ID:              "plan-1",
		BUID:            "bu-alpha",
		Title:           "Plan 1",
		Goal:            "Goal 1",
		DomainPack:      domain.DomainPackSoftwareSaaS,
		Status:          domain.StatusApplied,
		Layer:           domain.LayerTechnical,
		VisibilityGroup: "grp-alpha",
		SourceGroups:    []string{"grp-alpha"},
		Version:         1,
		CreatedAt:       now,
		UpdatedAt:       now,
	}))

	for _, uid := range []string{"usr-builder-1", "usr-builder-2"} {
		p := agent.DefaultProfile(uid, now)
		p.AgentType = agent.AgentCodex
		_ = profiles.Upsert(ctx, p)
		_ = tokens.Create(ctx, identity.AgentTokenMeta{
			TokenID: "tok-" + uid, OwnerUserID: uid, Name: "tok",
			Scopes: []string{"mcp:read", "mcp:write"}, ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now,
		}, "hash-"+uid)
	}
	delRepo.SetPlanGateStates("bu-alpha", "plan-1", []gate.State{gate.StateActive})

	return &advancerHarness{
		delRepo:  delRepo,
		faultDel: faultDel,
		es:       es,
		faultES:  faultES,
		advancer: advancer,
		svc:      svc,
		now:      now,
		builder1: identity.Principal{
			UserID: "usr-builder-1",
			Roles:  []identity.Role{identity.RoleBuilder},
			BUIDs:  []string{"bu-alpha"},
			Groups: []string{"grp-alpha"},
			Via:    identity.ViaWeb,
		},
	}
}

func (h *advancerHarness) seedDelegation(
	t *testing.T,
	id, planID, ownerUserID string,
	status domain.DelegationStatus,
	snapVer int,
	appliedNodes []string,
	snapCreatedAt time.Time,
) *domain.PlanDelegation {
	t.Helper()
	ctx := context.Background()
	d, err := domain.NewPlanDelegation(domain.NewPlanDelegationParams{
		ID:             id,
		PlanID:         planID,
		BUID:           "bu-alpha",
		OwnerUserID:    ownerUserID,
		AppliedNodeIDs: appliedNodes,
		Now:            snapCreatedAt,
	})
	if err != nil {
		t.Fatalf("NewPlanDelegation: %v", err)
	}
	d.SnapshotVersion = snapVer
	d.Status = status
	if err := h.delRepo.Create(ctx, d); err != nil {
		t.Fatalf("Create delegation: %v", err)
	}
	if !snapCreatedAt.IsZero() {
		if err := h.delRepo.SaveSnapshot(ctx, plandelegation.SpecSnapshot{
			PlanID:          planID,
			DelegationID:    id,
			SnapshotVersion: snapVer,
			BUID:            "bu-alpha",
			Title:           "Plan " + planID,
			Goal:            "Deliver",
			AppliedNodeIDs:  slices.Clone(appliedNodes),
			CreatedAt:       snapCreatedAt,
		}); err != nil {
			t.Fatalf("SaveSnapshot: %v", err)
		}
	}
	return d
}

func (h *advancerHarness) appendTaskRunEvent(t *testing.T, taskRunID, eventType, buID, nodeID, ownerUserID string, ts time.Time, extra map[string]any) {
	t.Helper()
	ctx := context.Background()
	payloadMap := map[string]any{
		"taskrun_id":    taskRunID,
		"bu_id":         buID,
		"node_id":       nodeID,
		"owner_user_id": ownerUserID,
	}
	if eventType == "GoalTaskRunStarted" {
		payloadMap["started_at"] = ts
	} else {
		payloadMap["submitted_at"] = ts
	}
	for k, v := range extra {
		payloadMap[k] = v
	}
	raw, _ := json.Marshal(payloadMap)

	existing, _ := h.es.ListAggregateEvents(ctx, "task_run", taskRunID)
	var expectedVer int64
	for _, ev := range existing {
		if ev.AggregateVersion > expectedVer {
			expectedVer = ev.AggregateVersion
		}
	}
	actor, _ := identity.NewActor("agent:"+ownerUserID, identity.RoleAgent, identity.ViaMCP, ownerUserID)
	if _, err := h.es.Append(ctx, auditstore.AppendInput{
		EventID:         "ev-" + taskRunID + "-" + eventType + "-" + ts.Format("150405.000000"),
		BUID:            buID,
		AggregateType:   "task_run",
		AggregateID:     taskRunID,
		ExpectedVersion: expectedVer,
		EventType:       eventType,
		SchemaVersion:   1,
		OccurredAt:      ts,
		Actor:           actor,
		PIIClass:        "none",
		Payload:         raw,
	}); err != nil {
		t.Fatalf("appendTaskRunEvent: %v", err)
	}
}

// @bdd-scenario:PAH_UC4_1
// @bdd-scenario:PAH_UC5_1
func TestDelegationAdvancer_MultiNodeLifecycleAndOwnerIsolation(t *testing.T) {
	ctx := context.Background()
	h := newAdvancerHarness(t)

	dA := h.seedDelegation(t, "pdel-a", "plan-1", "usr-builder-1", domain.DelegationStatusDelegated, 1, []string{"node-a", "node-b"}, h.now)
	dB := h.seedDelegation(t, "pdel-b", "plan-1", "usr-builder-2", domain.DelegationStatusDelegated, 1, []string{"node-a", "node-b"}, h.now)

	// 1. Owner A starts node-a -> Owner A becomes building, Owner B untouched.
	if err := h.advancer.OnGoalStarted(ctx, "bu-alpha", "node-a", "usr-builder-1", h.now.Add(time.Minute)); err != nil {
		t.Fatalf("OnGoalStarted node-a: %v", err)
	}
	gotA, _ := h.delRepo.GetByID(ctx, "bu-alpha", dA.ID)
	gotB, _ := h.delRepo.GetByID(ctx, "bu-alpha", dB.ID)
	if gotA.Status != domain.DelegationStatusBuilding || !slices.Equal(gotA.StartedNodeIDs, []string{"node-a"}) {
		t.Fatalf("unexpected Owner A after start node-a: %+v", gotA)
	}
	if gotB.Status != domain.DelegationStatusDelegated || len(gotB.StartedNodeIDs) != 0 {
		t.Fatalf("Owner B must stay isolated at delegated: %+v", gotB)
	}

	// Duplicate start on same node is idempotent (no version bump, no extra event).
	verBeforeDup := gotA.Version
	if err := h.advancer.OnGoalStarted(ctx, "bu-alpha", "node-a", "usr-builder-1", h.now.Add(2*time.Minute)); err != nil {
		t.Fatalf("duplicate OnGoalStarted: %v", err)
	}
	gotA, _ = h.delRepo.GetByID(ctx, "bu-alpha", dA.ID)
	if gotA.Version != verBeforeDup {
		t.Fatalf("duplicate OnGoalStarted mutated version: got %d want %d", gotA.Version, verBeforeDup)
	}

	// 2. Owner A submits evidence for node-a -> stays building.
	if err := h.advancer.OnEvidenceSubmitted(ctx, "bu-alpha", "node-a", "usr-builder-1", h.now.Add(3*time.Minute)); err != nil {
		t.Fatalf("OnEvidenceSubmitted node-a: %v", err)
	}
	gotA, _ = h.delRepo.GetByID(ctx, "bu-alpha", dA.ID)
	if gotA.Status != domain.DelegationStatusBuilding || !slices.Equal(gotA.CompletedNodeIDs, []string{"node-a"}) {
		t.Fatalf("partial evidence must keep building: %+v", gotA)
	}

	// 3. Owner A submits evidence for node-b (without prior OnGoalStarted for node-b) ->
	// backfills StartedNodeIDs & PlanDelegationBuildStarted for node-b and transitions to delivered!
	if err := h.advancer.OnEvidenceSubmitted(ctx, "bu-alpha", "node-b", "usr-builder-1", h.now.Add(4*time.Minute)); err != nil {
		t.Fatalf("OnEvidenceSubmitted node-b: %v", err)
	}
	gotA, _ = h.delRepo.GetByID(ctx, "bu-alpha", dA.ID)
	if gotA.Status != domain.DelegationStatusDelivered ||
		!slices.Equal(gotA.StartedNodeIDs, []string{"node-a", "node-b"}) ||
		!slices.Equal(gotA.CompletedNodeIDs, []string{"node-a", "node-b"}) {
		t.Fatalf("expected delivered after all nodes complete: %+v", gotA)
	}

	// Verify audit events & actor invariants.
	evs, _ := h.es.ListAggregateEvents(ctx, domain.AggregateTypePlanDelegation, dA.ID)
	if len(evs) != 5 {
		t.Fatalf("expected 5 audit events (BuildStarted(a), NodeCompleted(a), BuildStarted(b), NodeCompleted(b), Delivered), got %d: %+v", len(evs), evs)
	}
	wantTypes := []string{
		domain.EventPlanDelegationBuildStarted,
		domain.EventPlanDelegationNodeCompleted,
		domain.EventPlanDelegationBuildStarted,
		domain.EventPlanDelegationNodeCompleted,
		domain.EventPlanDelegationDelivered,
	}
	for i, ev := range evs {
		if ev.EventType != wantTypes[i] {
			t.Fatalf("event[%d] type=%s want %s", i, ev.EventType, wantTypes[i])
		}
		if ev.Actor.Role != identity.RoleAgent || ev.Actor.OwnerUserID != "usr-builder-1" {
			t.Fatalf("event[%d] invalid agent actor: %+v", i, ev.Actor)
		}
	}

	// Subsequent calls on delivered delegation are silent no-ops without sync_error.
	if err := h.advancer.OnGoalStarted(ctx, "bu-alpha", "node-a", "usr-builder-1", h.now.Add(5*time.Minute)); err != nil {
		t.Fatalf("OnGoalStarted on delivered should return nil, got %v", err)
	}
	gotA, _ = h.delRepo.GetByID(ctx, "bu-alpha", dA.ID)
	if gotA.SyncError != "" {
		t.Fatalf("delivered delegation must not get sync_error: %q", gotA.SyncError)
	}
}

func TestDelegationAdvancer_SnapshotCutoffAndLegitimateNoOps(t *testing.T) {
	ctx := context.Background()
	h := newAdvancerHarness(t)

	snapTime := h.now.Add(10 * time.Minute)
	dActive := h.seedDelegation(t, "pdel-snap2", "plan-1", "usr-builder-1", domain.DelegationStatusDelegated, 2, []string{"node-new"}, snapTime)
	dStale := h.seedDelegation(t, "pdel-stale", "plan-2", "usr-builder-1", domain.DelegationStatusStale, 1, []string{"node-stale"}, h.now)
	dRevoked := h.seedDelegation(t, "pdel-revoked", "plan-3", "usr-builder-1", domain.DelegationStatusRevoked, 1, []string{"node-revoked"}, h.now)

	// Pre-snapshot timestamps must be ignored (no advancement, no sync_error).
	if err := h.advancer.OnGoalStarted(ctx, "bu-alpha", "node-new", "usr-builder-1", snapTime.Add(-time.Second)); err != nil {
		t.Fatalf("pre-snapshot OnGoalStarted: %v", err)
	}
	if err := h.advancer.OnEvidenceSubmitted(ctx, "bu-alpha", "node-new", "usr-builder-1", snapTime.Add(-time.Second)); err != nil {
		t.Fatalf("pre-snapshot OnEvidenceSubmitted: %v", err)
	}
	got, _ := h.delRepo.GetByID(ctx, "bu-alpha", dActive.ID)
	if got.Status != domain.DelegationStatusDelegated || got.SyncError != "" {
		t.Fatalf("pre-snapshot event should not advance delegation: %+v", got)
	}

	// Stale, revoked, and unrelated node calls are all legitimate no-ops.
	for _, tc := range []string{"node-stale", "node-revoked", "node-unknown"} {
		if err := h.advancer.OnGoalStarted(ctx, "bu-alpha", tc, "usr-builder-1", snapTime.Add(time.Minute)); err != nil {
			t.Fatalf("legitimate no-op %s failed: %v", tc, err)
		}
		if err := h.advancer.OnEvidenceSubmitted(ctx, "bu-alpha", tc, "usr-builder-1", snapTime.Add(time.Minute)); err != nil {
			t.Fatalf("legitimate no-op evidence %s failed: %v", tc, err)
		}
	}
	gotStale, _ := h.delRepo.GetByID(ctx, "bu-alpha", dStale.ID)
	gotRevoked, _ := h.delRepo.GetByID(ctx, "bu-alpha", dRevoked.ID)
	if gotStale.Status != domain.DelegationStatusStale || gotStale.SyncError != "" ||
		gotRevoked.Status != domain.DelegationStatusRevoked || gotRevoked.SyncError != "" {
		t.Fatalf("stale/revoked mutated unexpectedly: stale=%+v revoked=%+v", gotStale, gotRevoked)
	}

	// Timestamp >= snapshot.CreatedAt advances cleanly.
	if err := h.advancer.OnGoalStarted(ctx, "bu-alpha", "node-new", "usr-builder-1", snapTime); err != nil {
		t.Fatalf("at-snapshot OnGoalStarted: %v", err)
	}
	got, _ = h.delRepo.GetByID(ctx, "bu-alpha", dActive.ID)
	if got.Status != domain.DelegationStatusBuilding {
		t.Fatalf("expected building at >= snapshot.CreatedAt, got %+v", got)
	}
}

// @bdd-scenario:PAH_UC4_2
func TestDelegationAdvancer_OptimisticLockRetryAndExhaustionSyncError(t *testing.T) {
	ctx := context.Background()
	h := newAdvancerHarness(t)

	d1 := h.seedDelegation(t, "pdel-retry-ok", "plan-1", "usr-builder-1", domain.DelegationStatusDelegated, 1, []string{"node-retry"}, h.now)

	// Case 1: 1st UpdateWithVersion returns ErrConflict, 2nd succeeds.
	var calls atomic.Int32
	h.faultDel.onUpdate = func(_ context.Context, d *domain.PlanDelegation, expectedVersion int64) error {
		if calls.Add(1) == 1 {
			return &plandelegation.VersionConflictError{
				DelegationID:    d.ID,
				ExpectedVersion: expectedVersion,
				CurrentVersion:  expectedVersion + 1,
			}
		}
		return nil
	}
	if err := h.advancer.OnGoalStarted(ctx, "bu-alpha", "node-retry", "usr-builder-1", h.now.Add(time.Minute)); err != nil {
		t.Fatalf("single ErrConflict retry should succeed, got %v", err)
	}
	got1, _ := h.delRepo.GetByID(ctx, "bu-alpha", d1.ID)
	if got1.Status != domain.DelegationStatusBuilding || got1.SyncError != "" || calls.Load() != 2 {
		t.Fatalf("unexpected state after retry success: got=%+v calls=%d", got1, calls.Load())
	}

	// Case 2: Both transition attempts return ErrConflict -> best-effort sync_error is persisted.
	d2 := h.seedDelegation(t, "pdel-retry-fail", "plan-2", "usr-builder-1", domain.DelegationStatusDelegated, 1, []string{"node-fail"}, h.now)
	h.faultDel.onUpdate = func(_ context.Context, d *domain.PlanDelegation, expectedVersion int64) error {
		// Fail status transitions, allow best-effort sync_error write when status stays delegated.
		if d.Status != domain.DelegationStatusDelegated {
			return &plandelegation.VersionConflictError{
				DelegationID:    d.ID,
				ExpectedVersion: expectedVersion,
				CurrentVersion:  expectedVersion + 1,
			}
		}
		return nil
	}
	err := h.advancer.OnGoalStarted(ctx, "bu-alpha", "node-fail", "usr-builder-1", h.now.Add(time.Minute))
	if !errors.Is(err, plandelegation.ErrConflict) {
		t.Fatalf("expected ErrConflict after retry exhaustion, got %v", err)
	}
	got2, _ := h.delRepo.GetByID(ctx, "bu-alpha", d2.ID)
	if got2.Status != domain.DelegationStatusDelegated || !strings.Contains(got2.SyncError, "optimistic locking conflict") {
		t.Fatalf("expected delegated with sync_error recorded, got %+v", got2)
	}
}

// @bdd-scenario:PAH_UC4_2
func TestDelegationAdvancer_ReadTimeReconciliationRecoveryAndDegradedFallback(t *testing.T) {
	ctx := context.Background()
	h := newAdvancerHarness(t)

	snapTime := h.now.Add(5 * time.Minute)
	d := h.seedDelegation(t, "pdel-reconcile", "plan-1", "usr-builder-1", domain.DelegationStatusDelegated, 1, []string{"node-1", "node-2"}, snapTime)
	// Also seed another owner's delegation + a stale delegation to prove reconciliation isolates owners & ignores stale.
	dOther := h.seedDelegation(t, "pdel-other-owner", "plan-1", "usr-builder-2", domain.DelegationStatusDelegated, 1, []string{"node-1", "node-2"}, snapTime)
	dStale := h.seedDelegation(t, "pdel-stale-rec", "plan-2", "usr-builder-1", domain.DelegationStatusStale, 1, []string{"node-1"}, snapTime)

	// Record an old pre-snapshot event (must be ignored by reconciler) and another owner's event (must be ignored).
	h.appendTaskRunEvent(t, "tr-old", "GoalTaskRunStarted", "bu-alpha", "node-1", "usr-builder-1", snapTime.Add(-time.Minute), nil)
	h.appendTaskRunEvent(t, "tr-old", "TaskRunEvidenceSubmitted", "bu-alpha", "node-1", "usr-builder-1", snapTime.Add(-30*time.Second), map[string]any{
		"commit_sha": strings.Repeat("0", 40), "pr_ref": "PR-OLD",
	})
	h.appendTaskRunEvent(t, "tr-other", "GoalTaskRunStarted", "bu-alpha", "node-1", "usr-builder-2", snapTime.Add(time.Minute), nil)

	// Simulate missed advancement for usr-builder-1 on node-1 and node-2 when EventStore.Append failed for plan_delegation.
	h.appendTaskRunEvent(t, "tr-1", "GoalTaskRunStarted", "bu-alpha", "node-1", "usr-builder-1", snapTime.Add(2*time.Minute), nil)
	h.appendTaskRunEvent(t, "tr-1", "TaskRunEvidenceSubmitted", "bu-alpha", "node-1", "usr-builder-1", snapTime.Add(3*time.Minute), map[string]any{
		"commit_sha": strings.Repeat("a", 40), "pr_ref": "PR-11", "summary": "node 1 done",
	})
	h.appendTaskRunEvent(t, "tr-2", "GoalTaskRunStarted", "bu-alpha", "node-2", "usr-builder-1", snapTime.Add(4*time.Minute), nil)
	h.appendTaskRunEvent(t, "tr-2", "TaskRunEvidenceSubmitted", "bu-alpha", "node-2", "usr-builder-1", snapTime.Add(5*time.Minute), map[string]any{
		"commit_sha": strings.Repeat("b", 40), "pr_ref": "PR-12", "summary": "node 2 done",
	})

	h.faultES.onAppend = func(_ context.Context, in auditstore.AppendInput) error {
		if in.AggregateType == domain.AggregateTypePlanDelegation {
			return errors.New("simulated event store outage")
		}
		return nil
	}
	if err := h.advancer.OnEvidenceSubmitted(ctx, "bu-alpha", "node-2", "usr-builder-1", snapTime.Add(5*time.Minute)); err == nil {
		t.Fatal("expected OnEvidenceSubmitted error during EventStore outage")
	}
	gotDuringOutage, _ := h.delRepo.GetByID(ctx, "bu-alpha", d.ID)
	if gotDuringOutage.Status != domain.DelegationStatusDelegated || !strings.Contains(gotDuringOutage.SyncError, "simulated event store outage") {
		t.Fatalf("expected tx rollback to delegated + best-effort sync_error, got %+v", gotDuringOutage)
	}

	// While fault persists, ListDelegations surfaces sync_degraded=true without failing the read.
	degradedViews, err := h.svc.ListDelegations(ctx, h.builder1, "bu-alpha", "plan-1")
	if err != nil {
		t.Fatalf("ListDelegations during outage err = %v", err)
	}
	if len(degradedViews) != 1 || !degradedViews[0].SyncDegraded || degradedViews[0].Delegation.Status != domain.DelegationStatusDelegated {
		t.Fatalf("expected SyncDegraded=true while reconciler fails, got %+v", degradedViews)
	}

	// Clear fault -> ListDelegations triggers ReconcileDelegation and recovers to delivered!
	h.faultES.onAppend = nil
	recoveredViews, err := h.svc.ListDelegations(ctx, h.builder1, "bu-alpha", "plan-1")
	if err != nil {
		t.Fatalf("ListDelegations recovered err = %v", err)
	}
	if len(recoveredViews) != 1 || recoveredViews[0].SyncDegraded || recoveredViews[0].Delegation.Status != domain.DelegationStatusDelivered ||
		recoveredViews[0].Delegation.SyncError != "" || !slices.Equal(recoveredViews[0].Delegation.CompletedNodeIDs, []string{"node-1", "node-2"}) {
		t.Fatalf("expected reconciled delivered delegation without sync_error, got %+v", recoveredViews)
	}

	// Verify audit events written by reconciliation include CommitSHA/PRRef and valid agent actor.
	evs, _ := h.es.ListAggregateEvents(ctx, domain.AggregateTypePlanDelegation, d.ID)
	if len(evs) != 5 {
		t.Fatalf("expected 5 reconciled events (Start x2, NodeCompleted x2, Delivered), got %d: %+v", len(evs), evs)
	}
	var nc domain.PlanDelegationNodeCompletedPayload
	if err := json.Unmarshal(evs[1].Payload, &nc); err != nil {
		t.Fatalf("unmarshal NodeCompleted payload: %v", err)
	}
	if nc.CommitSHA != strings.Repeat("a", 40) || nc.PRRef != "PR-11" {
		t.Fatalf("reconciled NodeCompleted missing evidence metadata: %+v", nc)
	}

	// Verify stale delegation was not reconciled even though node-1 had matching owner events.
	gotStale, _ := h.delRepo.GetByID(ctx, "bu-alpha", dStale.ID)
	if gotStale.Status != domain.DelegationStatusStale {
		t.Fatalf("stale delegation must not be reconciled: %+v", gotStale)
	}
	// Verify other owner's delegation only reflects other owner's start (not usr-builder-1's delivery).
	if err := h.advancer.ReconcileDelegation(ctx, dOther); err != nil {
		t.Fatalf("ReconcileDelegation dOther: %v", err)
	}
	if dOther.Status != domain.DelegationStatusBuilding || len(dOther.CompletedNodeIDs) != 0 {
		t.Fatalf("dOther should only reflect tr-other start, got %+v", dOther)
	}

	// Verify ReconcileDelegation clears lingering SyncError even when no state transitions are missing.
	dSyncOnly := h.seedDelegation(t, "pdel-sync-only", "plan-4", "usr-builder-1", domain.DelegationStatusDelegated, 1, []string{"node-z"}, snapTime)
	dSyncOnly.SyncError = "transient error"
	if err := h.delRepo.UpdateWithVersion(ctx, dSyncOnly, dSyncOnly.Version); err != nil {
		t.Fatalf("seed sync error: %v", err)
	}
	if err := h.advancer.ReconcileDelegation(ctx, dSyncOnly); err != nil {
		t.Fatalf("ReconcileDelegation sync-only: %v", err)
	}
	freshSyncOnly, _ := h.delRepo.GetByID(ctx, "bu-alpha", dSyncOnly.ID)
	if freshSyncOnly.SyncError != "" || freshSyncOnly.Status != domain.DelegationStatusDelegated {
		t.Fatalf("expected SyncError cleared without changing status, got %+v", freshSyncOnly)
	}
}

// @bdd-scenario:PAH_UC4_1
// @bdd-scenario:PAH_UC4_2
func TestDelegationAdvancer_OnEvidenceSubmittedBackfillsMissedStart(t *testing.T) {
	ctx := context.Background()
	h := newAdvancerHarness(t)

	// Case 1: Single-node delegation where OnGoalStarted fails (recording sync_error),
	// fault clears, and OnEvidenceSubmitted runs directly without prior read reconciliation.
	dSingle := h.seedDelegation(t, "pdel-single-backfill", "plan-1", "usr-builder-1", domain.DelegationStatusDelegated, 1, []string{"node-single"}, h.now)
	h.faultDel.onUpdate = func(_ context.Context, d *domain.PlanDelegation, _ int64) error {
		if d.Status == domain.DelegationStatusBuilding {
			return errors.New("simulated start sync write failure")
		}
		return nil
	}
	if err := h.advancer.OnGoalStarted(ctx, "bu-alpha", "node-single", "usr-builder-1", h.now.Add(time.Minute)); err == nil {
		t.Fatal("expected OnGoalStarted to fail while fault is injected")
	}
	duringFault, _ := h.delRepo.GetByID(ctx, "bu-alpha", dSingle.ID)
	if duringFault.Status != domain.DelegationStatusDelegated || len(duringFault.StartedNodeIDs) != 0 ||
		!strings.Contains(duringFault.SyncError, "simulated start sync write failure") {
		t.Fatalf("expected delegated with sync_error after failed OnGoalStarted, got %+v", duringFault)
	}

	// Clear fault and call OnEvidenceSubmitted directly (NO ListDelegations / ReconcileDelegation first).
	h.faultDel.onUpdate = nil
	if err := h.advancer.OnEvidenceSubmitted(ctx, "bu-alpha", "node-single", "usr-builder-1", h.now.Add(2*time.Minute)); err != nil {
		t.Fatalf("OnEvidenceSubmitted after fault clear failed: %v", err)
	}

	gotSingle, _ := h.delRepo.GetByID(ctx, "bu-alpha", dSingle.ID)
	if gotSingle.Status != domain.DelegationStatusDelivered ||
		!slices.Equal(gotSingle.StartedNodeIDs, []string{"node-single"}) ||
		!slices.Equal(gotSingle.CompletedNodeIDs, []string{"node-single"}) ||
		gotSingle.SyncError != "" {
		t.Fatalf("expected delivered with backfilled StartedNodeIDs and cleared SyncError, got %+v", gotSingle)
	}

	evsSingle, _ := h.es.ListAggregateEvents(ctx, domain.AggregateTypePlanDelegation, dSingle.ID)
	wantTypes := []string{
		domain.EventPlanDelegationBuildStarted,
		domain.EventPlanDelegationNodeCompleted,
		domain.EventPlanDelegationDelivered,
	}
	if len(evsSingle) != len(wantTypes) {
		t.Fatalf("expected %d events, got %d: %+v", len(wantTypes), len(evsSingle), evsSingle)
	}
	for i, wantType := range wantTypes {
		if evsSingle[i].EventType != wantType {
			t.Fatalf("event[%d] = %s, want %s", i, evsSingle[i].EventType, wantType)
		}
	}
	var startPayload domain.PlanDelegationBuildStartedPayload
	if err := json.Unmarshal(evsSingle[0].Payload, &startPayload); err != nil {
		t.Fatalf("unmarshal backfilled BuildStarted payload: %v", err)
	}
	if startPayload.NodeID != "node-single" || !slices.Equal(startPayload.StartedNodeIDs, []string{"node-single"}) ||
		startPayload.Status != domain.DelegationStatusBuilding {
		t.Fatalf("unexpected backfilled BuildStarted payload: %+v", startPayload)
	}

	// Case 2: Multi-node delegation where node-1 start failed and node-1 evidence arrives directly -> building with node-1 started & completed.
	dMulti := h.seedDelegation(t, "pdel-multi-backfill", "plan-2", "usr-builder-1", domain.DelegationStatusDelegated, 1, []string{"node-1", "node-2"}, h.now)
	dMulti.SyncError = "prior start error"
	if err := h.delRepo.UpdateWithVersion(ctx, dMulti, dMulti.Version); err != nil {
		t.Fatalf("seed sync error on dMulti: %v", err)
	}
	if err := h.advancer.OnEvidenceSubmitted(ctx, "bu-alpha", "node-1", "usr-builder-1", h.now.Add(3*time.Minute)); err != nil {
		t.Fatalf("OnEvidenceSubmitted multi node-1: %v", err)
	}
	gotMulti, _ := h.delRepo.GetByID(ctx, "bu-alpha", dMulti.ID)
	if gotMulti.Status != domain.DelegationStatusBuilding ||
		!slices.Equal(gotMulti.StartedNodeIDs, []string{"node-1"}) ||
		!slices.Equal(gotMulti.CompletedNodeIDs, []string{"node-1"}) ||
		gotMulti.SyncError != "" {
		t.Fatalf("expected building with node-1 started & completed and cleared SyncError, got %+v", gotMulti)
	}
	evsMulti, _ := h.es.ListAggregateEvents(ctx, domain.AggregateTypePlanDelegation, dMulti.ID)
	if len(evsMulti) != 2 || evsMulti[0].EventType != domain.EventPlanDelegationBuildStarted ||
		evsMulti[1].EventType != domain.EventPlanDelegationNodeCompleted {
		t.Fatalf("expected [BuildStarted, NodeCompleted] for partial multi-node backfill, got %+v", evsMulti)
	}
}
