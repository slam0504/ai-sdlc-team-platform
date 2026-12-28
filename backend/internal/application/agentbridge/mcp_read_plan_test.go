package agentbridge_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domainplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

type memAgentPlanRepo struct {
	mu    sync.Mutex
	plans map[string]*domainplan.Plan
}

func newMemAgentPlanRepo() *memAgentPlanRepo {
	return &memAgentPlanRepo{plans: make(map[string]*domainplan.Plan)}
}

func (r *memAgentPlanRepo) Create(_ context.Context, p *domainplan.Plan) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plans[p.BUID+":"+p.ID] = p
	return nil
}

func (r *memAgentPlanRepo) GetByID(_ context.Context, buID, planID string) (*domainplan.Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.plans[buID+":"+planID]
	if !ok {
		return nil, planstore.ErrNotFound
	}
	return p, nil
}

func (r *memAgentPlanRepo) ListByBU(_ context.Context, buID string) ([]*domainplan.Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*domainplan.Plan, 0)
	for _, p := range r.plans {
		if p.BUID == buID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (r *memAgentPlanRepo) UpdateWithVersion(_ context.Context, p *domainplan.Plan, _ int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plans[p.BUID+":"+p.ID] = p
	return nil
}

func (r *memAgentPlanRepo) ListPendingQuestions(context.Context, string) ([]planstore.PendingQuestionItem, error) {
	return nil, nil
}

type planMCPHarness struct {
	svc      *appagent.Service
	es       *testutil.MemEventStore
	planRepo *memAgentPlanRepo
	delRepo  *testutil.MemPlanDelegationRepo
	now      time.Time
}

func newPlanMCPHarness() *planMCPHarness {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	seq := 0
	gen := idgen.GeneratorFunc(func() string {
		seq++
		return "01JPLANMCP00000000000000" + string(rune('A'+seq))
	})
	es := testutil.NewMemEventStore()
	idem := testutil.NewMemIdemStore()
	decRepo := testutil.NewMemDecisionRepo()
	gateRepo := testutil.NewMemGateRepo()
	dirStore := testutil.NewMemDirectoryStore()
	planRepo := newMemAgentPlanRepo()
	delRepo := testutil.NewMemPlanDelegationRepo()
	txMgr := testutil.NewMemTxManager(delRepo, es, idem)

	ctx := context.Background()
	_ = decRepo.UpsertBusinessUnit(ctx, auditstore.BusinessUnitView{BUID: "bu-alpha", Name: "Alpha", VisibilityGroup: "grp-alpha-core"})
	_ = decRepo.UpsertBusinessUnit(ctx, auditstore.BusinessUnitView{BUID: "bu-beta", Name: "Beta", VisibilityGroup: "grp-beta-core"})

	decSvc := appdecision.NewService(txMgr, es, decRepo, gen, gen)
	gateSvc := appgate.NewService(txMgr, es, gateRepo, decRepo, dirStore, gate.PolicyMatrix{DefaultDecision: "deny"}, gen, gen)
	svc := appagent.NewService(
		testutil.NewMemProfileStore(),
		stubRenderer{},
		txMgr,
		es,
		idem,
		decRepo,
		gateRepo,
		decSvc,
		gateSvc,
		gen,
		"http://localhost:8080/mcp",
	).WithNow(func() time.Time { return now }).WithPlanDelegation(planRepo, delRepo, delRepo)

	return &planMCPHarness{
		svc:      svc,
		es:       es,
		planRepo: planRepo,
		delRepo:  delRepo,
		now:      now,
	}
}

func seedAppliedPlanAndDelegation(
	t *testing.T,
	h *planMCPHarness,
	buID, planID, visGroup string,
	sourceGroups []string,
	ownerUserID string,
	delegationID string,
	nodeIDs []string,
) (*domainplan.Plan, *domainplan.PlanDelegation) {
	t.Helper()
	ctx := context.Background()

	p := domainplan.RehydratePlan(domainplan.RehydratePlanParams{
		ID:              planID,
		BUID:            buID,
		Title:           "Plan " + planID,
		Goal:            "Deliver " + planID,
		DomainPack:      domainplan.DomainPackSoftwareSaaS,
		Status:          domainplan.StatusApplied,
		Layer:           domainplan.LayerTechnical,
		VisibilityGroup: visGroup,
		SourceGroups:    sourceGroups,
		Version:         1,
		CreatedBy:       ownerUserID,
		UpdatedBy:       ownerUserID,
		CreatedAt:       h.now,
		UpdatedAt:       h.now,
	})
	if err := h.planRepo.Create(ctx, p); err != nil {
		t.Fatalf("create plan: %v", err)
	}

	del, err := domainplan.NewPlanDelegation(domainplan.NewPlanDelegationParams{
		ID:             delegationID,
		PlanID:         planID,
		BUID:           buID,
		OwnerUserID:    ownerUserID,
		AppliedNodeIDs: nodeIDs,
		Now:            h.now,
	})
	if err != nil {
		t.Fatalf("new delegation: %v", err)
	}
	if err := h.delRepo.Create(ctx, del); err != nil {
		t.Fatalf("save delegation: %v", err)
	}

	nodes := make([]plandelegation.SpecNodeSnapshot, 0, len(nodeIDs))
	for _, nid := range nodeIDs {
		nodes = append(nodes, plandelegation.SpecNodeSnapshot{
			NodeID:         nid,
			NodeType:       "spec",
			Title:          "Title " + nid,
			Summary:        "Summary " + nid,
			LifecycleState: "Active",
			Version:        1,
			Rules:          []string{"rule-" + nid},
			CornerCases:    []string{"corner-" + nid},
			WhyRefs: []decision.WhyReference{{
				SourceType: "plan",
				SourceID:   planID,
				Summary:    "Why " + nid,
			}},
			Gates: []agent.GateStatusSummary{{
				GateDecisionID: "g-" + nid,
				GateID:         "Gate1",
				State:          "active",
			}},
		})
	}
	if err := h.delRepo.SaveSnapshot(ctx, plandelegation.SpecSnapshot{
		PlanID:          planID,
		DelegationID:    delegationID,
		SnapshotVersion: 1,
		BUID:            buID,
		Title:           p.Title,
		Goal:            p.Goal,
		AppliedNodeIDs:  slices.Clone(del.AppliedNodeIDs),
		Nodes:           nodes,
		CreatedAt:       h.now,
	}); err != nil {
		t.Fatalf("save snapshot v1: %v", err)
	}
	return p, del
}

// @bdd-scenario:PAH_UC3_1
func TestPlanMCP_ReadSpecAndReadChangesLifecycle(t *testing.T) {
	h := newPlanMCPHarness()
	ctx := context.Background()
	p := mcpBuilder()

	_, del := seedAppliedPlanAndDelegation(
		t, h, "bu-alpha", "plan-100", "grp-alpha-core", []string{"grp-alpha-core"},
		"usr-alpha-builder", "pdel-100", []string{"node-a", "node-b"},
	)

	// 1. plan.read_spec returns frozen v1 snapshot
	specRes, err := h.svc.PlanReadSpec(ctx, p, appagent.PlanReadSpecCommand{
		BUID:   "bu-alpha",
		PlanID: "plan-100",
	})
	if err != nil {
		t.Fatalf("PlanReadSpec v1: %v", err)
	}
	if specRes.PlanID != "plan-100" || specRes.DelegationID != "pdel-100" || specRes.DelegationStatus != "delegated" || specRes.SnapshotVersion != 1 {
		t.Fatalf("unexpected PlanReadSpec metadata: %+v", specRes)
	}
	if !slices.Equal(specRes.AppliedNodeIDs, []string{"node-a", "node-b"}) || len(specRes.Nodes) != 2 {
		t.Fatalf("unexpected PlanReadSpec nodes: %+v", specRes)
	}

	// 2. First delegation plan.read_changes (omitted base_snapshot_version) -> base_snapshot_version=0, all nodes in added_nodes
	chgV1, err := h.svc.PlanReadChanges(ctx, p, appagent.PlanReadChangesCommand{
		BUID:   "bu-alpha",
		PlanID: "plan-100",
	})
	if err != nil {
		t.Fatalf("PlanReadChanges v1: %v", err)
	}
	if chgV1.BaseSnapshotVersion != 0 || chgV1.CurrentSnapshotVersion != 1 || chgV1.IsStale {
		t.Fatalf("unexpected PlanReadChanges v1 header: %+v", chgV1)
	}
	if len(chgV1.AddedNodes) != 2 || len(chgV1.ModifiedNodes) != 0 || len(chgV1.RemovedNodeIDs) != 0 {
		t.Fatalf("unexpected PlanReadChanges v1 diff: %+v", chgV1)
	}

	// 3. Plan reopen marks delegation stale -> is_stale=true
	expectedVer := del.Version
	if err := del.MarkStale(h.now.Add(time.Minute)); err != nil {
		t.Fatalf("MarkStale: %v", err)
	}
	if err := h.delRepo.UpdateWithVersion(ctx, del, expectedVer); err != nil {
		t.Fatalf("UpdateWithVersion stale: %v", err)
	}
	chgStale, err := h.svc.PlanReadChanges(ctx, p, appagent.PlanReadChangesCommand{
		BUID:   "bu-alpha",
		PlanID: "plan-100",
	})
	if err != nil {
		t.Fatalf("PlanReadChanges stale: %v", err)
	}
	if !chgStale.IsStale {
		t.Fatalf("expected IsStale=true on stale delegation, got %+v", chgStale)
	}

	// 4. Refresh snapshot to v2: node-a modified (title, rules, version), node-b removed, node-c added
	expectedVer = del.Version
	if err := del.RefreshSnapshot([]string{"node-a", "node-c"}, h.now.Add(2*time.Minute)); err != nil {
		t.Fatalf("RefreshSnapshot: %v", err)
	}
	if err := h.delRepo.UpdateWithVersion(ctx, del, expectedVer); err != nil {
		t.Fatalf("UpdateWithVersion refreshed: %v", err)
	}
	if err := h.delRepo.SaveSnapshot(ctx, plandelegation.SpecSnapshot{
		PlanID:          "plan-100",
		DelegationID:    "pdel-100",
		SnapshotVersion: 2,
		BUID:            "bu-alpha",
		Title:           "Plan plan-100 v2",
		Goal:            "Deliver plan-100 v2",
		AppliedNodeIDs:  []string{"node-a", "node-c"},
		Nodes: []plandelegation.SpecNodeSnapshot{
			{
				NodeID:         "node-a",
				NodeType:       "spec",
				Title:          "Title node-a updated",
				Summary:        "Summary node-a",
				LifecycleState: "Active",
				Version:        2,
				Rules:          []string{"rule-node-a", "rule-node-a-extra"},
				CornerCases:    []string{"corner-node-a"},
				WhyRefs: []decision.WhyReference{{
					SourceType: "plan",
					SourceID:   "plan-100",
					Summary:    "Why node-a",
				}},
				Gates: []agent.GateStatusSummary{{
					GateDecisionID: "g-node-a",
					GateID:         "Gate1",
					State:          "active",
				}},
			},
			{
				NodeID:         "node-c",
				NodeType:       "spec",
				Title:          "Title node-c",
				Summary:        "Summary node-c",
				LifecycleState: "Active",
				Version:        1,
				Rules:          []string{"rule-node-c"},
				CornerCases:    []string{},
				WhyRefs:        []decision.WhyReference{},
				Gates:          []agent.GateStatusSummary{},
			},
		},
		CreatedAt: h.now.Add(2 * time.Minute),
	}); err != nil {
		t.Fatalf("save snapshot v2: %v", err)
	}

	chgV2, err := h.svc.PlanReadChanges(ctx, p, appagent.PlanReadChangesCommand{
		BUID:   "bu-alpha",
		PlanID: "plan-100",
	})
	if err != nil {
		t.Fatalf("PlanReadChanges v2: %v", err)
	}
	if chgV2.BaseSnapshotVersion != 1 || chgV2.CurrentSnapshotVersion != 2 || chgV2.IsStale {
		t.Fatalf("unexpected PlanReadChanges v2 header: %+v", chgV2)
	}
	if len(chgV2.AddedNodes) != 1 || chgV2.AddedNodes[0].NodeID != "node-c" {
		t.Fatalf("unexpected AddedNodes: %+v", chgV2.AddedNodes)
	}
	if len(chgV2.RemovedNodeIDs) != 1 || chgV2.RemovedNodeIDs[0] != "node-b" {
		t.Fatalf("unexpected RemovedNodeIDs: %+v", chgV2.RemovedNodeIDs)
	}
	if len(chgV2.ModifiedNodes) != 1 || chgV2.ModifiedNodes[0].NodeID != "node-a" {
		t.Fatalf("unexpected ModifiedNodes: %+v", chgV2.ModifiedNodes)
	}
	wantFields := []string{"title", "version", "rules"}
	if !slices.Equal(chgV2.ModifiedNodes[0].ChangedFields, wantFields) {
		t.Fatalf("changed_fields = %v, want %v", chgV2.ModifiedNodes[0].ChangedFields, wantFields)
	}

	// Explicit base_snapshot_version=0 returns full snapshot as added
	zero := 0
	chgFull, err := h.svc.PlanReadChanges(ctx, p, appagent.PlanReadChangesCommand{
		BUID:                "bu-alpha",
		PlanID:              "plan-100",
		BaseSnapshotVersion: &zero,
	})
	if err != nil {
		t.Fatalf("PlanReadChanges base=0: %v", err)
	}
	if chgFull.BaseSnapshotVersion != 0 || len(chgFull.AddedNodes) != 2 || len(chgFull.ModifiedNodes) != 0 || len(chgFull.RemovedNodeIDs) != 0 {
		t.Fatalf("unexpected PlanReadChanges base=0: %+v", chgFull)
	}
}

// @bdd-scenario:PAH_UC3_1
func TestPlanMCP_ReadChangesIndividualDiffFields(t *testing.T) {
	baseNode := func(id string) plandelegation.SpecNodeSnapshot {
		return plandelegation.SpecNodeSnapshot{
			NodeID:         id,
			NodeType:       "spec",
			Title:          "Title " + id,
			Summary:        "Summary " + id,
			LifecycleState: "Active",
			Version:        1,
			Rules:          []string{"rule-" + id},
			CornerCases:    []string{"corner-" + id},
			WhyRefs: []decision.WhyReference{{
				SourceType: "plan",
				SourceID:   "plan-diff",
				Summary:    "Why " + id,
			}},
			Gates: []agent.GateStatusSummary{{
				GateDecisionID: "g-" + id,
				GateID:         "Gate1",
				State:          "active",
			}},
		}
	}

	cases := []struct {
		name      string
		wantField string
		mutate    func(*plandelegation.SpecNodeSnapshot)
	}{
		{
			name:      "lifecycle_state",
			wantField: "lifecycle_state",
			mutate: func(n *plandelegation.SpecNodeSnapshot) {
				n.LifecycleState = "Deprecated"
			},
		},
		{
			name:      "corner_cases",
			wantField: "corner_cases",
			mutate: func(n *plandelegation.SpecNodeSnapshot) {
				n.CornerCases = []string{"corner-node-a", "corner-node-a-extra"}
			},
		},
		{
			name:      "why_refs",
			wantField: "why_refs",
			mutate: func(n *plandelegation.SpecNodeSnapshot) {
				n.WhyRefs = []decision.WhyReference{{
					SourceType: "plan",
					SourceID:   "plan-diff",
					Summary:    "Why node-a updated",
				}}
			},
		},
		{
			name:      "gates",
			wantField: "gates",
			mutate: func(n *plandelegation.SpecNodeSnapshot) {
				n.Gates = []agent.GateStatusSummary{{
					GateDecisionID: "g-node-a",
					GateID:         "Gate1",
					State:          "archived",
				}}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newPlanMCPHarness()
			ctx := context.Background()
			p := mcpBuilder()

			_, del := seedAppliedPlanAndDelegation(
				t, h, "bu-alpha", "plan-diff", "grp-alpha-core", []string{"grp-alpha-core"},
				"usr-alpha-builder", "pdel-diff", []string{"node-a"},
			)

			expectedVer := del.Version
			if err := del.MarkStale(h.now.Add(30 * time.Second)); err != nil {
				t.Fatalf("MarkStale: %v", err)
			}
			if err := h.delRepo.UpdateWithVersion(ctx, del, expectedVer); err != nil {
				t.Fatalf("UpdateWithVersion stale: %v", err)
			}
			expectedVer = del.Version
			if err := del.RefreshSnapshot([]string{"node-a"}, h.now.Add(time.Minute)); err != nil {
				t.Fatalf("RefreshSnapshot: %v", err)
			}
			if err := h.delRepo.UpdateWithVersion(ctx, del, expectedVer); err != nil {
				t.Fatalf("UpdateWithVersion: %v", err)
			}

			mutated := baseNode("node-a")
			tc.mutate(&mutated)
			if err := h.delRepo.SaveSnapshot(ctx, plandelegation.SpecSnapshot{
				PlanID:          "plan-diff",
				DelegationID:    "pdel-diff",
				SnapshotVersion: 2,
				BUID:            "bu-alpha",
				Title:           "Plan plan-diff",
				Goal:            "Deliver plan-diff",
				AppliedNodeIDs:  []string{"node-a"},
				Nodes:           []plandelegation.SpecNodeSnapshot{mutated},
				CreatedAt:       h.now.Add(time.Minute),
			}); err != nil {
				t.Fatalf("save snapshot v2: %v", err)
			}

			chg, err := h.svc.PlanReadChanges(ctx, p, appagent.PlanReadChangesCommand{
				BUID:   "bu-alpha",
				PlanID: "plan-diff",
			})
			if err != nil {
				t.Fatalf("PlanReadChanges: %v", err)
			}
			if len(chg.ModifiedNodes) != 1 || chg.ModifiedNodes[0].NodeID != "node-a" {
				t.Fatalf("unexpected ModifiedNodes: %+v", chg.ModifiedNodes)
			}
			if !slices.Equal(chg.ModifiedNodes[0].ChangedFields, []string{tc.wantField}) {
				t.Fatalf("changed_fields = %v, want [%s]", chg.ModifiedNodes[0].ChangedFields, tc.wantField)
			}
		})
	}
}

// @bdd-scenario:PAH_UC3_2
func TestPlanMCP_StrictACLsAndZeroExistenceLeak(t *testing.T) {
	h := newPlanMCPHarness()
	ctx := context.Background()

	seedAppliedPlanAndDelegation(
		t, h, "bu-alpha", "plan-open", "grp-alpha-core", []string{"grp-alpha-core"},
		"usr-alpha-builder", "pdel-open", []string{"node-a"},
	)
	seedAppliedPlanAndDelegation(
		t, h, "bu-alpha", "plan-restricted-vis", "grp-exec", []string{"grp-alpha-core"},
		"usr-alpha-builder", "pdel-vis", []string{"node-a"},
	)
	seedAppliedPlanAndDelegation(
		t, h, "bu-alpha", "plan-restricted-src", "grp-alpha-core", []string{"grp-alpha-core", "grp-finance"},
		"usr-alpha-builder", "pdel-src", []string{"node-a"},
	)
	_, revokedDel := seedAppliedPlanAndDelegation(
		t, h, "bu-alpha", "plan-revoked", "grp-alpha-core", []string{"grp-alpha-core"},
		"usr-alpha-builder", "pdel-revoked", []string{"node-a"},
	)
	expVer := revokedDel.Version
	_ = revokedDel.Revoke(h.now)
	_ = h.delRepo.UpdateWithVersion(ctx, revokedDel, expVer)

	seedAppliedPlanAndDelegation(
		t, h, "bu-beta", "plan-beta-secret", "grp-beta-core", []string{"grp-beta-core"},
		"usr-beta-builder", "pdel-beta", []string{"node-b"},
	)

	builderAlpha := mcpBuilder()
	otherAlphaBuilder := identity.Principal{
		UserID:      "tok-other",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha-core"},
		IsAgent:     true,
		OwnerUserID: "usr-alpha-builder-2",
		Via:         identity.ViaMCP,
		TokenID:     "tok-other",
		Scopes:      []string{"mcp:read", "mcp:write"},
	}
	adminPAT := identity.Principal{
		UserID:      "tok-admin",
		Roles:       []identity.Role{identity.RolePlatformAdmin},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha-core"},
		IsAgent:     true,
		OwnerUserID: "usr-admin",
		Via:         identity.ViaMCP,
		TokenID:     "tok-admin",
		Scopes:      []string{"mcp:read", "mcp:write"},
	}
	auditorPAT := identity.Principal{
		UserID:      "tok-auditor",
		Roles:       []identity.Role{identity.RoleAuditor},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha-core"},
		IsAgent:     true,
		OwnerUserID: "usr-auditor",
		Via:         identity.ViaMCP,
		TokenID:     "tok-auditor",
		Scopes:      []string{"mcp:read", "mcp:write"},
	}
	readOnlyPAT := identity.Principal{
		UserID:      "tok-ro",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha-core"},
		IsAgent:     true,
		OwnerUserID: "usr-alpha-builder",
		Via:         identity.ViaMCP,
		TokenID:     "tok-ro",
		Scopes:      []string{"mcp:read"},
	}
	writeOnlyPAT := identity.Principal{
		UserID:      "tok-wo",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha-core"},
		IsAgent:     true,
		OwnerUserID: "usr-alpha-builder",
		Via:         identity.ViaMCP,
		TokenID:     "tok-wo",
		Scopes:      []string{"mcp:write"},
	}

	// platform_admin PAT -> 403 on all 4 tools
	if _, err := h.svc.PlanReadSpec(ctx, adminPAT, appagent.PlanReadSpecCommand{BUID: "bu-alpha", PlanID: "plan-open"}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("admin PlanReadSpec code=%v, want forbidden", errorsx.CodeOf(err))
	}
	if _, err := h.svc.PlanStartBuild(ctx, adminPAT, appagent.PlanStartBuildCommand{
		BUID: "bu-alpha", PlanID: "plan-open", OwnerUserID: "usr-admin", IdempotencyKey: uuid.NewString(),
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("admin PlanStartBuild code=%v, want forbidden", errorsx.CodeOf(err))
	}

	// Scope checks
	if _, err := h.svc.PlanReadSpec(ctx, writeOnlyPAT, appagent.PlanReadSpecCommand{BUID: "bu-alpha", PlanID: "plan-open"}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("write-only PlanReadSpec code=%v, want forbidden", errorsx.CodeOf(err))
	}
	if _, err := h.svc.PlanStartBuild(ctx, readOnlyPAT, appagent.PlanStartBuildCommand{
		BUID: "bu-alpha", PlanID: "plan-open", OwnerUserID: "usr-alpha-builder", IdempotencyKey: uuid.NewString(),
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("read-only PlanStartBuild code=%v, want forbidden", errorsx.CodeOf(err))
	}

	// auditor write -> 403; auditor read -> CodeNotFound (no delegation, zero leak); auditor promise.read -> succeeds
	if _, err := h.svc.PlanStartBuild(ctx, auditorPAT, appagent.PlanStartBuildCommand{
		BUID: "bu-alpha", PlanID: "plan-open", OwnerUserID: "usr-auditor", IdempotencyKey: uuid.NewString(),
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("auditor PlanStartBuild code=%v, want forbidden", errorsx.CodeOf(err))
	}
	if _, err := h.svc.PlanSubmitEvidence(ctx, auditorPAT, appagent.PlanSubmitEvidenceCommand{
		BUID: "bu-alpha", PlanID: "plan-open", NodeID: "node-a", OwnerUserID: "usr-auditor",
		IdempotencyKey: uuid.NewString(), CommitSHA: strings.Repeat("a", 40), PRRef: "PR-1",
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("auditor PlanSubmitEvidence code=%v, want forbidden", errorsx.CodeOf(err))
	}
	if _, err := h.svc.PlanReadSpec(ctx, auditorPAT, appagent.PlanReadSpecCommand{BUID: "bu-alpha", PlanID: "plan-open"}); errorsx.CodeOf(err) != errorsx.CodeNotFound {
		t.Fatalf("auditor PlanReadSpec code=%v, want not_found", errorsx.CodeOf(err))
	}
	if _, err := h.svc.PromiseRead(ctx, auditorPAT, appagent.PromiseReadCommand{BUID: "bu-alpha"}); err != nil {
		t.Fatalf("auditor PromiseRead regression failed: %v", err)
	}

	// Owner spoofing -> 403
	if _, err := h.svc.PlanStartBuild(ctx, builderAlpha, appagent.PlanStartBuildCommand{
		BUID: "bu-alpha", PlanID: "plan-open", OwnerUserID: "usr-alpha-builder-2", IdempotencyKey: uuid.NewString(),
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("spoofed PlanStartBuild code=%v, want forbidden", errorsx.CodeOf(err))
	}

	// Cross-BU -> 403 without leaking beta plan
	if _, err := h.svc.PlanReadSpec(ctx, builderAlpha, appagent.PlanReadSpecCommand{BUID: "bu-beta", PlanID: "plan-beta-secret"}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("cross-BU PlanReadSpec code=%v, want forbidden", errorsx.CodeOf(err))
	}

	// Non-owner, revoked, visibility_group mismatch, source_groups mismatch, missing plan -> identical CodeNotFound message
	_, missingErr := h.svc.PlanReadSpec(ctx, builderAlpha, appagent.PlanReadSpecCommand{BUID: "bu-alpha", PlanID: "plan-does-not-exist"})
	if errorsx.CodeOf(missingErr) != errorsx.CodeNotFound {
		t.Fatalf("missing plan code=%v, want not_found", errorsx.CodeOf(missingErr))
	}
	for _, tc := range []struct {
		name      string
		principal identity.Principal
		planID    string
	}{
		{"non-owner", otherAlphaBuilder, "plan-open"},
		{"revoked", builderAlpha, "plan-revoked"},
		{"visibility_group mismatch", builderAlpha, "plan-restricted-vis"},
		{"source_groups mismatch", builderAlpha, "plan-restricted-src"},
	} {
		_, err := h.svc.PlanReadSpec(ctx, tc.principal, appagent.PlanReadSpecCommand{BUID: "bu-alpha", PlanID: tc.planID})
		if errorsx.CodeOf(err) != errorsx.CodeNotFound || err.Error() != missingErr.Error() {
			t.Fatalf("%s leaked existence: got (%v, %q), want (%v, %q)", tc.name, errorsx.CodeOf(err), err.Error(), errorsx.CodeNotFound, missingErr.Error())
		}
		_, chgErr := h.svc.PlanReadChanges(ctx, tc.principal, appagent.PlanReadChangesCommand{BUID: "bu-alpha", PlanID: tc.planID})
		if errorsx.CodeOf(chgErr) != errorsx.CodeNotFound || chgErr.Error() != missingErr.Error() {
			t.Fatalf("%s PlanReadChanges leaked existence: got (%v, %q)", tc.name, errorsx.CodeOf(chgErr), chgErr.Error())
		}
	}
}

// @bdd-scenario:PAH_UC4_1
// @bdd-scenario:PAH_UC5_1
func TestPlanMCP_StartBuildAndMultiNodeSubmitEvidence(t *testing.T) {
	h := newPlanMCPHarness()
	ctx := context.Background()
	p := mcpBuilder()

	_, del := seedAppliedPlanAndDelegation(
		t, h, "bu-alpha", "plan-build-1", "grp-alpha-core", []string{"grp-alpha-core"},
		"usr-alpha-builder", "pdel-build-1", []string{"node-a", "node-b"},
	)

	// 1. plan.start_build transitions delegated -> building and supports idempotent replay
	startKey := uuid.NewString()
	startRes, err := h.svc.PlanStartBuild(ctx, p, appagent.PlanStartBuildCommand{
		BUID:           "bu-alpha",
		PlanID:         "plan-build-1",
		OwnerUserID:    "usr-alpha-builder",
		IdempotencyKey: startKey,
	})
	if err != nil {
		t.Fatalf("PlanStartBuild: %v", err)
	}
	if startRes.Status != "building" || startRes.DelegationID != del.ID {
		t.Fatalf("unexpected PlanStartBuild result: %+v", startRes)
	}

	evtsBefore, _ := h.es.ListAggregateEvents(ctx, domainplan.AggregateTypePlanDelegation, del.ID)
	if len(evtsBefore) != 1 || evtsBefore[0].EventType != domainplan.EventPlanDelegationBuildStarted {
		t.Fatalf("expected 1 BuildStarted event, got %+v", evtsBefore)
	}
	if evtsBefore[0].Actor.Role != identity.RoleAgent || evtsBefore[0].Actor.Via != identity.ViaMCP || evtsBefore[0].Actor.OwnerUserID != "usr-alpha-builder" {
		t.Fatalf("unexpected actor attribution: %+v", evtsBefore[0].Actor)
	}

	// Idempotent replay with same key
	replayRes, err := h.svc.PlanStartBuild(ctx, p, appagent.PlanStartBuildCommand{
		BUID:           "bu-alpha",
		PlanID:         "plan-build-1",
		OwnerUserID:    "usr-alpha-builder",
		IdempotencyKey: startKey,
	})
	if err != nil || replayRes.Version != startRes.Version {
		t.Fatalf("PlanStartBuild replay = %+v err=%v", replayRes, err)
	}

	// Second call with node_id in applied_node_ids records started_node_ids
	startNodeRes, err := h.svc.PlanStartBuild(ctx, p, appagent.PlanStartBuildCommand{
		BUID:           "bu-alpha",
		PlanID:         "plan-build-1",
		NodeID:         "node-a",
		OwnerUserID:    "usr-alpha-builder",
		IdempotencyKey: uuid.NewString(),
	})
	if err != nil || !slices.Equal(startNodeRes.StartedNodeIDs, []string{"node-a"}) {
		t.Fatalf("PlanStartBuild(node-a) = %+v err=%v", startNodeRes, err)
	}

	// Node outside applied_node_ids rejected
	_, outErr := h.svc.PlanStartBuild(ctx, p, appagent.PlanStartBuildCommand{
		BUID:           "bu-alpha",
		PlanID:         "plan-build-1",
		NodeID:         "node-outsider",
		OwnerUserID:    "usr-alpha-builder",
		IdempotencyKey: uuid.NewString(),
	})
	var rv *ddd.RuleViolation
	if !errors.As(outErr, &rv) || rv.Code != "NODE_NOT_IN_DELEGATION" {
		t.Fatalf("outsider node PlanStartBuild err = %v, want NODE_NOT_IN_DELEGATION", outErr)
	}

	// 2. plan.submit_evidence: node-a only -> remains building (became_delivered=false)
	ev1, err := h.svc.PlanSubmitEvidence(ctx, p, appagent.PlanSubmitEvidenceCommand{
		BUID:           "bu-alpha",
		PlanID:         "plan-build-1",
		NodeID:         "node-a",
		OwnerUserID:    "usr-alpha-builder",
		IdempotencyKey: uuid.NewString(),
		CommitSHA:      strings.Repeat("a", 40),
		PRRef:          "https://git.internal/pr/101",
		Summary:        "Implemented node-a",
	})
	if err != nil {
		t.Fatalf("PlanSubmitEvidence(node-a): %v", err)
	}
	if ev1.Status != "building" || ev1.BecameDelivered || !slices.Equal(ev1.CompletedNodeIDs, []string{"node-a"}) {
		t.Fatalf("unexpected node-a evidence result: %+v", ev1)
	}

	// 3. plan.submit_evidence: node-b -> transitions to delivered (became_delivered=true)
	ev2, err := h.svc.PlanSubmitEvidence(ctx, p, appagent.PlanSubmitEvidenceCommand{
		BUID:           "bu-alpha",
		PlanID:         "plan-build-1",
		NodeID:         "node-b",
		OwnerUserID:    "usr-alpha-builder",
		IdempotencyKey: uuid.NewString(),
		CommitSHA:      strings.Repeat("b", 40),
		PRRef:          "https://git.internal/pr/102",
		Summary:        "Implemented node-b",
	})
	if err != nil {
		t.Fatalf("PlanSubmitEvidence(node-b): %v", err)
	}
	if ev2.Status != "delivered" || !ev2.BecameDelivered || !slices.Equal(ev2.CompletedNodeIDs, []string{"node-a", "node-b"}) {
		t.Fatalf("unexpected node-b evidence result: %+v", ev2)
	}

	evtsAfter, _ := h.es.ListAggregateEvents(ctx, domainplan.AggregateTypePlanDelegation, del.ID)
	types := make([]string, 0, len(evtsAfter))
	for _, e := range evtsAfter {
		types = append(types, e.EventType)
	}
	if !slices.Contains(types, domainplan.EventPlanDelegationNodeCompleted) || !slices.Contains(types, domainplan.EventPlanDelegationDelivered) {
		t.Fatalf("missing expected audit events: %v", types)
	}

	// 4. Subsequent start_build / submit_evidence on delivered delegation rejected as DELEGATION_TERMINAL
	_, termErr := h.svc.PlanStartBuild(ctx, p, appagent.PlanStartBuildCommand{
		BUID:           "bu-alpha",
		PlanID:         "plan-build-1",
		OwnerUserID:    "usr-alpha-builder",
		IdempotencyKey: uuid.NewString(),
	})
	if !errors.As(termErr, &rv) || rv.Code != "DELEGATION_TERMINAL" {
		t.Fatalf("delivered PlanStartBuild err = %v, want DELEGATION_TERMINAL", termErr)
	}

	// 5. Stale delegation rejects plan.start_build & plan.submit_evidence with DELEGATION_STALE
	_, staleDel := seedAppliedPlanAndDelegation(
		t, h, "bu-alpha", "plan-stale-1", "grp-alpha-core", []string{"grp-alpha-core"},
		"usr-alpha-builder", "pdel-stale-1", []string{"node-s1"},
	)
	expVer := staleDel.Version
	_ = staleDel.MarkStale(h.now)
	_ = h.delRepo.UpdateWithVersion(ctx, staleDel, expVer)
	_, staleErr := h.svc.PlanStartBuild(ctx, p, appagent.PlanStartBuildCommand{
		BUID:           "bu-alpha",
		PlanID:         "plan-stale-1",
		OwnerUserID:    "usr-alpha-builder",
		IdempotencyKey: uuid.NewString(),
	})
	if !errors.As(staleErr, &rv) || rv.Code != "DELEGATION_STALE" {
		t.Fatalf("stale PlanStartBuild err = %v, want DELEGATION_STALE", staleErr)
	}
}
