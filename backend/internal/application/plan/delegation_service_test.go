package plan_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	adapteragent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/agentbridge"
	adapterai "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/planai"
	appplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

type memTokenStore struct {
	mu     sync.Mutex
	tokens map[string][]identity.AgentTokenMeta
}

func newMemTokenStore() *memTokenStore {
	return &memTokenStore{tokens: make(map[string][]identity.AgentTokenMeta)}
}

func (s *memTokenStore) Create(_ context.Context, meta identity.AgentTokenMeta, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[meta.OwnerUserID] = append(s.tokens[meta.OwnerUserID], meta)
	return nil
}

func (s *memTokenStore) LookupByHash(context.Context, string) (identity.AgentTokenMeta, error) {
	return identity.AgentTokenMeta{}, portsagent.ErrNotFound
}

func (s *memTokenStore) ListByOwner(_ context.Context, ownerUserID string) ([]identity.AgentTokenMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.tokens[ownerUserID]), nil
}

func (s *memTokenStore) Revoke(_ context.Context, ownerUserID, tokenID string, revokedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.tokens[ownerUserID]
	for i := range list {
		if list[i].TokenID == tokenID {
			ts := revokedAt.UTC()
			list[i].RevokedAt = &ts
		}
	}
	s.tokens[ownerUserID] = list
	return nil
}

func (s *memTokenStore) RevokeAllByOwner(_ context.Context, ownerUserID string, revokedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.tokens[ownerUserID]
	ts := revokedAt.UTC()
	for i := range list {
		list[i].RevokedAt = &ts
	}
	s.tokens[ownerUserID] = list
	return nil
}

type rendererBridge struct {
	inner *adapteragent.Renderer
}

func (b rendererBridge) RenderPlanHandoff(profile agent.Profile, in appplan.PlanHandoffInput, mcpEndpoint string, now time.Time) (appplan.PlanHandoffPackage, error) {
	pkg, err := b.inner.RenderPlanHandoff(profile, adapteragent.PlanHandoffInput{
		BUID:            in.BUID,
		PlanID:          in.PlanID,
		DelegationID:    in.DelegationID,
		SnapshotVersion: in.SnapshotVersion,
		Title:           in.Title,
		Goal:            in.Goal,
		AppliedNodeIDs:  in.AppliedNodeIDs,
		Nodes:           in.Nodes,
	}, mcpEndpoint, now)
	if err != nil {
		return appplan.PlanHandoffPackage{}, err
	}
	return appplan.PlanHandoffPackage{
		AgentType:       pkg.AgentType,
		ConfigFileName:  pkg.ConfigFileName,
		ConfigSnippet:   pkg.ConfigSnippet,
		CommandTemplate: pkg.CommandTemplate,
		BUID:            pkg.BUID,
		PlanID:          pkg.PlanID,
		DelegationID:    pkg.DelegationID,
		SnapshotVersion: pkg.SnapshotVersion,
		Title:           pkg.Title,
		Goal:            pkg.Goal,
		AppliedNodeIDs:  pkg.AppliedNodeIDs,
		MCPEndpoint:     pkg.MCPEndpoint,
		OutputFormat:    pkg.OutputFormat,
		WorkBrief:       pkg.WorkBrief,
		GeneratedAt:     pkg.GeneratedAt,
	}, nil
}

type stubReconciler struct {
	fn func(ctx context.Context, d *domain.PlanDelegation) error
}

func (r stubReconciler) ReconcileDelegation(ctx context.Context, d *domain.PlanDelegation) error {
	return r.fn(ctx, d)
}

type rollbackPlanRepo struct {
	*memPlanRepo
}

func (r *rollbackPlanRepo) Snapshot() func() {
	r.mu.Lock()
	snap := make(map[string]*domain.Plan, len(r.plans))
	for k, v := range r.plans {
		snap[k] = clonePlanForMem(v)
	}
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		r.plans = snap
		r.mu.Unlock()
	}
}

type hookTxManager struct {
	base     database.TxManager
	beforeTx func()
}

func (m *hookTxManager) WithinTx(ctx context.Context, fn database.TxFunc) error {
	if m.beforeTx != nil {
		m.beforeTx()
	}
	return m.base.WithinTx(ctx, fn)
}

type toggleFailRenderer struct {
	fail bool
	err  error
	next appplan.PlanHandoffRenderer
}

func (r *toggleFailRenderer) RenderPlanHandoff(profile agent.Profile, in appplan.PlanHandoffInput, mcpEndpoint string, now time.Time) (appplan.PlanHandoffPackage, error) {
	if r.fail {
		return appplan.PlanHandoffPackage{}, r.err
	}
	return r.next.RenderPlanHandoff(profile, in, mcpEndpoint, now)
}

type failNthUpdateDelegationRepo struct {
	plandelegation.Repository
	failOnUpdate int
	updates      int
	err          error
}

func (r *failNthUpdateDelegationRepo) UpdateWithVersion(ctx context.Context, d *domain.PlanDelegation, expectedVersion int64) error {
	r.updates++
	if r.failOnUpdate > 0 && r.updates == r.failOnUpdate {
		return r.err
	}
	return r.Repository.UpdateWithVersion(ctx, d, expectedVersion)
}

type failAppendEventStore struct {
	auditstore.EventStore
	err error
}

func (s *failAppendEventStore) Append(context.Context, auditstore.AppendInput) (auditstore.EventEnvelope, error) {
	return auditstore.EventEnvelope{}, s.err
}

type delegationTestEnv struct {
	now      time.Time
	planRepo *memPlanRepo
	delRepo  *testutil.MemPlanDelegationRepo
	decRepo  *testutil.MemDecisionRepo
	gateRepo *testutil.MemGateRepo
	es       *testutil.MemEventStore
	profiles *testutil.MemProfileStore
	tokens   *memTokenStore
	txMgr    *testutil.MemTxManager
	svc      *appplan.DelegationService
	planSvc  *appplan.Service
	builder1 identity.Principal
	builder2 identity.Principal
	auditor  identity.Principal
	admin    identity.Principal
	otherBU  identity.Principal
	noGroup  identity.Principal
	appliedP *domain.Plan
}

func newDelegationTestEnv(t *testing.T) *delegationTestEnv {
	t.Helper()
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	planRepo := newMemPlanRepo()
	delRepo := testutil.NewMemPlanDelegationRepo()
	decRepo := testutil.NewMemDecisionRepo()
	gateRepo := testutil.NewMemGateRepo()
	es := testutil.NewMemEventStore()
	profiles := testutil.NewMemProfileStore()
	tokens := newMemTokenStore()
	txMgr := testutil.NewMemTxManager(&rollbackPlanRepo{memPlanRepo: planRepo}, delRepo, es)

	delRepo.WithGateSources(gateRepo, decRepo)

	svc := appplan.NewDelegationService(appplan.DelegationServiceConfig{
		TxManager:      txMgr,
		PlanRepo:       planRepo,
		DelegationRepo: delRepo,
		SnapshotStore:  delRepo,
		GateReader:     delRepo,
		DecisionRepo:   decRepo,
		EventStore:     es,
		ProfileStore:   profiles,
		TokenStore:     tokens,
		PlanRenderer:   rendererBridge{inner: adapteragent.NewRenderer()},
		IDGen:          idgen.UUIDv4(),
		MCPEndpoint:    "https://mcp.example.internal/mcp",
		GateRepo:       gateRepo,
	}).WithNow(func() time.Time { return now })

	snapReader := &memSnapshotReader{buVis: map[string]string{"bu-alpha": "grp-alpha"}}
	aiReg := adapterai.NewRegistry()
	_ = aiReg.Register("mock", adapterai.NewMockConsultant(""))
	planSvc := appplan.NewService(
		txMgr,
		planRepo,
		snapReader,
		testutil.NoopKnowledgeIndex{},
		aiReg,
		"mock",
		idgen.UUIDv4(),
	).WithPlanReopenHook(svc.MarkStaleOnPlanReopen)

	ctx := context.Background()
	_ = decRepo.UpsertBusinessUnit(ctx, auditstore.BusinessUnitView{
		BUID: "bu-alpha", Name: "Alpha", VisibilityGroup: "grp-alpha", CreatedAt: now,
	})
	_ = decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID: "node-spec-1", BUID: "bu-alpha", NodeType: decision.NodeSpec,
		LifecycleState: decision.StateActive, AggregateVersion: 1,
		Title: "Checkout API Spec", Summary: "Spec summary", VisibilityGroup: "grp-alpha",
		Rules: []string{"Validate currency"}, CornerCases: []string{"Empty cart"},
		WhyRefs: []decision.WhyReference{{SourceType: "plan", SourceID: "plan-applied-1", Summary: "Checkout"}},
	})
	_ = decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID: "node-api-2", BUID: "bu-alpha", NodeType: decision.NodeAPI,
		LifecycleState: decision.StateActive, AggregateVersion: 1,
		Title: "POST /checkout", Summary: "Endpoint summary", VisibilityGroup: "grp-alpha",
		WhyRefs: []decision.WhyReference{{SourceType: "plan", SourceID: "plan-applied-1", Summary: "Checkout"}},
	})

	p := domain.RehydratePlan(domain.RehydratePlanParams{
		ID:              "plan-applied-1",
		BUID:            "bu-alpha",
		Title:           "Checkout Flow",
		Goal:            "Deliver checkout endpoints",
		DomainPack:      domain.DomainPackSoftwareSaaS,
		Status:          domain.StatusApplied,
		Layer:           domain.LayerTechnical,
		VisibilityGroup: "grp-alpha",
		SourceGroups:    []string{"grp-alpha"},
		Version:         4,
		CreatedBy:       "usr-builder-1",
		UpdatedBy:       "usr-builder-1",
		Questions: []domain.Question{
			{
				ID: "q-biz-1", Layer: domain.LayerBusiness, Prompt: "Target market?",
				AllowOther: true, Required: true, Status: domain.QuestionAnswered,
			},
			{
				ID: "q-prod-1", Layer: domain.LayerProduct, Prompt: "Flow?",
				AllowOther: true, Required: true, Status: domain.QuestionAnswered,
			},
			{
				ID: "q-tech-1", Layer: domain.LayerTechnical, Prompt: "Auth?",
				AllowOther: true, Required: true, Status: domain.QuestionAnswered,
			},
		},
		Answers: []domain.Answer{
			{QuestionID: "q-biz-1", OtherText: "TW", AnsweredBy: "usr-builder-1", AnsweredRole: "builder", AnsweredAt: now},
			{QuestionID: "q-prod-1", OtherText: "One-click", AnsweredBy: "usr-builder-1", AnsweredRole: "builder", AnsweredAt: now},
			{QuestionID: "q-tech-1", OtherText: "OAuth", AnsweredBy: "usr-builder-1", AnsweredRole: "builder", AnsweredAt: now},
		},
		NodeDrafts: []domain.NodeDraft{
			{ID: "draft-1", Title: "Checkout API Spec", NodeType: decision.NodeSpec, Summary: "Spec", Operation: domain.OperationUpsert},
		},
		CreatedAt: now,
		UpdatedAt: now,
	})
	_ = planRepo.Create(ctx, p)

	builder1 := identity.Principal{
		UserID: "usr-builder-1", Roles: []identity.Role{identity.RoleBuilder},
		BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha"}, Via: identity.ViaWeb,
	}
	builder2 := identity.Principal{
		UserID: "usr-builder-2", Roles: []identity.Role{identity.RoleBuilder},
		BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha"}, Via: identity.ViaWeb,
	}
	auditor := identity.Principal{
		UserID: "usr-auditor-1", Roles: []identity.Role{identity.RoleAuditor},
		BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha"}, Via: identity.ViaWeb,
	}
	admin := identity.Principal{
		UserID: "usr-admin-1", Roles: []identity.Role{identity.RolePlatformAdmin},
		BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha"}, Via: identity.ViaWeb,
	}
	otherBU := identity.Principal{
		UserID: "usr-builder-beta", Roles: []identity.Role{identity.RoleBuilder},
		BUIDs: []string{"bu-beta"}, Groups: []string{"grp-alpha"}, Via: identity.ViaWeb,
	}
	noGroup := identity.Principal{
		UserID: "usr-builder-nogrp", Roles: []identity.Role{identity.RoleBuilder},
		BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-other"}, Via: identity.ViaWeb,
	}

	for _, uid := range []string{"usr-builder-1", "usr-builder-2"} {
		prof := agent.DefaultProfile(uid, now)
		prof.AgentType = agent.AgentClaudeCode
		_ = profiles.Upsert(ctx, prof)
		_ = tokens.Create(ctx, identity.AgentTokenMeta{
			TokenID: "pat-" + uid, OwnerUserID: uid, Name: "dev",
			Scopes: []string{"mcp:read", "mcp:write"}, ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now,
		}, "hash")
	}

	delRepo.SetPlanGateStates("bu-alpha", "plan-applied-1", []gate.State{gate.StateActive})

	return &delegationTestEnv{
		now: now, planRepo: planRepo, delRepo: delRepo, decRepo: decRepo, gateRepo: gateRepo,
		es: es, profiles: profiles, tokens: tokens, txMgr: txMgr, svc: svc, planSvc: planSvc,
		builder1: builder1, builder2: builder2, auditor: auditor, admin: admin,
		otherBU: otherBU, noGroup: noGroup, appliedP: p,
	}
}

// @bdd-scenario:PAH_UC1_1
// @bdd-scenario:PAH_UC1_2
// @bdd-scenario:PAH_UC1_3
// @bdd-scenario:PAH_UC1_4
// @bdd-scenario:PAH_UC1_5
func TestDelegationService_CheckEligibility_StrictGatesAndAccess(t *testing.T) {
	ctx := context.Background()
	env := newDelegationTestEnv(t)

	// UC1_1: eligible when applied, all gates active, profile + active PAT ready.
	res, err := env.svc.CheckEligibility(ctx, env.builder1, "bu-alpha", "plan-applied-1")
	if err != nil {
		t.Fatalf("CheckEligibility happy path err = %v", err)
	}
	if !res.Eligible || len(res.Reasons) != 0 || !res.HasAgentProfile || !res.HasActivePAT {
		t.Fatalf("unexpected eligibility: %+v", res)
	}

	// Cross-BU and missing group ACL MUST return 404 without leaking existence.
	for _, tc := range []struct {
		name      string
		principal identity.Principal
	}{
		{"cross_bu", env.otherBU},
		{"restricted_group", env.noGroup},
	} {
		_, err := env.svc.CheckEligibility(ctx, tc.principal, "bu-alpha", "plan-applied-1")
		if errorsx.CodeOf(err) != errorsx.CodeNotFound {
			t.Fatalf("%s: expected CodeNotFound (404), got err=%v", tc.name, err)
		}
	}

	// platform_admin and auditor MUST both get 403 Forbidden (PAH_UC1_4).
	for _, tc := range []struct {
		name      string
		principal identity.Principal
	}{
		{"platform_admin", env.admin},
		{"auditor", env.auditor},
	} {
		if _, err := env.svc.CheckEligibility(ctx, tc.principal, "bu-alpha", "plan-applied-1"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
			t.Fatalf("%s: expected CodeForbidden (403), got err=%v", tc.name, err)
		}
	}

	// UC1_2: non-applied plans (clarifying / ready) report plan_not_applied.
	for _, st := range []domain.Status{domain.StatusClarifying, domain.StatusReady} {
		pid := "plan-status-" + string(st)
		_ = env.planRepo.Create(ctx, domain.RehydratePlan(domain.RehydratePlanParams{
			ID: pid, BUID: "bu-alpha", Title: "Unapplied", Goal: "Test",
			DomainPack: domain.DomainPackSoftwareSaaS, Status: st, Layer: domain.LayerBusiness,
			VisibilityGroup: "grp-alpha", SourceGroups: []string{"grp-alpha"}, Version: 1,
			CreatedBy: "usr-builder-1", UpdatedBy: "usr-builder-1", CreatedAt: env.now, UpdatedAt: env.now,
		}))
		out, err := env.svc.CheckEligibility(ctx, env.builder1, "bu-alpha", pid)
		if err != nil {
			t.Fatalf("status %s err = %v", st, err)
		}
		if out.Eligible || !slices.Contains(out.Reasons, domain.ReasonPlanNotApplied) {
			t.Fatalf("status %s out = %+v, want plan_not_applied", st, out)
		}
	}

	// UC1_3: non-active gate states (pending/rejected/expired/stale) block delegation.
	for _, tc := range []struct {
		name       string
		states     []gate.State
		wantReason domain.EligibilityReason
	}{
		{"pending", []gate.State{gate.StateActive, gate.StatePending}, domain.ReasonGatePending},
		{"rejected", []gate.State{gate.StateRejected}, domain.ReasonGateNotPassed},
		{"expired", []gate.State{gate.StateExpired}, domain.ReasonGateNotPassed},
		{"stale", []gate.State{gate.StateStale}, domain.ReasonGateNotPassed},
	} {
		env.delRepo.SetPlanGateStates("bu-alpha", "plan-applied-1", tc.states)
		out, err := env.svc.CheckEligibility(ctx, env.builder1, "bu-alpha", "plan-applied-1")
		if err != nil {
			t.Fatalf("gate %s err = %v", tc.name, err)
		}
		if out.Eligible || !slices.Contains(out.Reasons, tc.wantReason) {
			t.Fatalf("gate %s out = %+v, want %s", tc.name, out, tc.wantReason)
		}
	}
	env.delRepo.SetPlanGateStates("bu-alpha", "plan-applied-1", []gate.State{gate.StateActive})

	// UC1_5: missing profile and revoked PAT report exact reasons.
	noSetupBuilder := identity.Principal{
		UserID: "usr-builder-new", Roles: []identity.Role{identity.RoleBuilder},
		BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha"}, Via: identity.ViaWeb,
	}
	_ = env.tokens.Create(ctx, identity.AgentTokenMeta{
		TokenID: "pat-exp", OwnerUserID: "usr-builder-new", Name: "expired",
		ExpiresAt: env.now.Add(-time.Hour), CreatedAt: env.now.Add(-2 * time.Hour),
	}, "hash")
	out, err := env.svc.CheckEligibility(ctx, noSetupBuilder, "bu-alpha", "plan-applied-1")
	if err != nil {
		t.Fatalf("new builder err = %v", err)
	}
	if out.Eligible || out.HasAgentProfile || out.HasActivePAT ||
		!slices.Contains(out.Reasons, domain.ReasonNoAgentProfile) ||
		!slices.Contains(out.Reasons, domain.ReasonNoActivePAT) {
		t.Fatalf("expected no_agent_profile + no_active_pat, got %+v", out)
	}
}

// @bdd-scenario:PAH_UC2_1
// @bdd-scenario:PAH_UC2_2
func TestDelegationService_CreateOrRefreshAndMultiOwner(t *testing.T) {
	ctx := context.Background()
	env := newDelegationTestEnv(t)

	// platform_admin and auditor forbidden (403).
	for _, p := range []identity.Principal{env.admin, env.auditor} {
		if _, err := env.svc.CreateOrRefreshDelegation(ctx, p, "bu-alpha", "plan-applied-1"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
			t.Fatalf("forbidden principal %s: got err=%v", p.UserID, err)
		}
	}

	// Gate rejected -> 422 DelegationIneligibleError with reasons.
	env.delRepo.SetPlanGateStates("bu-alpha", "plan-applied-1", []gate.State{gate.StateRejected})
	_, err := env.svc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1")
	var inelig *appplan.DelegationIneligibleError
	if !errors.As(err, &inelig) || !slices.Contains(inelig.Reasons, domain.ReasonGateNotPassed) {
		t.Fatalf("expected DelegationIneligibleError(gate_not_passed), got %v", err)
	}
	env.delRepo.SetPlanGateStates("bu-alpha", "plan-applied-1", []gate.State{gate.StateActive})

	// Happy create for builder1.
	res1, err := env.svc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1")
	if err != nil {
		t.Fatalf("CreateOrRefreshDelegation builder1 err = %v", err)
	}
	if res1.Refreshed || res1.Delegation.Status != domain.DelegationStatusDelegated || res1.Delegation.SnapshotVersion != 1 {
		t.Fatalf("unexpected delegation result: %+v", res1)
	}
	if !slices.Equal(res1.Delegation.AppliedNodeIDs, []string{"node-api-2", "node-spec-1"}) {
		t.Fatalf("AppliedNodeIDs = %v, want sorted [node-api-2 node-spec-1]", res1.Delegation.AppliedNodeIDs)
	}
	if agent.ContainsPlaintextPAT(res1.Handoff.ConfigSnippet) || strings.Contains(res1.Handoff.ConfigSnippet, "pat_") {
		t.Fatalf("plaintext PAT leaked in handoff: %s", res1.Handoff.ConfigSnippet)
	}

	snap, err := env.delRepo.GetLatestSnapshot(ctx, res1.Delegation.ID)
	if err != nil || snap.SnapshotVersion != 1 || len(snap.Nodes) != 2 {
		t.Fatalf("snapshot mismatch: snap=%+v err=%v", snap, err)
	}
	events, err := env.es.ListAggregateEvents(ctx, domain.AggregateTypePlanDelegation, res1.Delegation.ID)
	if err != nil || len(events) != 1 || events[0].EventType != domain.EventPlanDelegated {
		t.Fatalf("expected 1 PlanDelegated event, got %+v err=%v", events, err)
	}

	// Duplicate active delegation by builder1 -> 409 Conflict.
	_, dupErr := env.svc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1")
	if errorsx.CodeOf(dupErr) != errorsx.CodeConflict {
		t.Fatalf("duplicate delegation err = %v, want CodeConflict", dupErr)
	}

	// Independent delegation by builder2 on same Plan -> succeeds.
	res2, err := env.svc.CreateOrRefreshDelegation(ctx, env.builder2, "bu-alpha", "plan-applied-1")
	if err != nil {
		t.Fatalf("builder2 CreateOrRefreshDelegation err = %v", err)
	}
	if res2.Delegation.ID == res1.Delegation.ID || res2.Delegation.OwnerUserID != "usr-builder-2" {
		t.Fatalf("expected separate delegation for builder2, got %+v", res2.Delegation)
	}
}

// @bdd-scenario:PAH_UC5_2
// @bdd-scenario:PAH_UC2_3
func TestDelegationService_ReopenMarksStaleAndRefreshSnapshot(t *testing.T) {
	ctx := context.Background()
	env := newDelegationTestEnv(t)

	// Builder1 creates delegated; builder2 creates and starts building; builder3 is delivered.
	r1, err := env.svc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1")
	if err != nil {
		t.Fatalf("create r1: %v", err)
	}
	r2, err := env.svc.CreateOrRefreshDelegation(ctx, env.builder2, "bu-alpha", "plan-applied-1")
	if err != nil {
		t.Fatalf("create r2: %v", err)
	}
	_ = r2.Delegation.MarkBuilding("node-api-2", env.now)
	if err := env.delRepo.UpdateWithVersion(ctx, r2.Delegation, 1); err != nil {
		t.Fatalf("update r2 building: %v", err)
	}
	d3, err := domain.NewPlanDelegation(domain.NewPlanDelegationParams{
		ID: "pdel-delivered-3", PlanID: "plan-applied-1", BUID: "bu-alpha",
		OwnerUserID: "usr-seller-3", AppliedNodeIDs: []string{"node-spec-1"}, Now: env.now,
	})
	if err != nil {
		t.Fatalf("new d3: %v", err)
	}
	_, _ = d3.RecordNodeCompleted("node-spec-1", env.now)
	_ = env.delRepo.Create(ctx, d3)

	// Reopen applied Plan via AnswerQuestion -> must mark r1 & r2 stale, leave d3 delivered.
	reopenedPlan, err := env.planSvc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: env.builder1, BUID: "bu-alpha", PlanID: "plan-applied-1",
		QuestionID: "q-biz-1", OtherText: "Updated market", AnsweredRole: "builder",
		ExpectedVersion: env.appliedP.Version,
	})
	if err != nil {
		t.Fatalf("AnswerQuestion reopen err = %v", err)
	}
	if reopenedPlan.Status != domain.StatusClarifying {
		t.Fatalf("expected clarifying after reopen, got %s", reopenedPlan.Status)
	}

	got1, _ := env.delRepo.GetByID(ctx, "bu-alpha", r1.Delegation.ID)
	got2, _ := env.delRepo.GetByID(ctx, "bu-alpha", r2.Delegation.ID)
	got3, _ := env.delRepo.GetByID(ctx, "bu-alpha", d3.ID)
	if got1.Status != domain.DelegationStatusStale || got2.Status != domain.DelegationStatusStale {
		t.Fatalf("expected stale delegations, got r1=%s r2=%s", got1.Status, got2.Status)
	}
	if got3.Status != domain.DelegationStatusDelivered {
		t.Fatalf("delivered delegation must remain delivered, got %s", got3.Status)
	}

	// Verify PlanDelegationMarkedStale audit event recorded on r1.
	evs1, _ := env.es.ListAggregateEvents(ctx, domain.AggregateTypePlanDelegation, r1.Delegation.ID)
	if len(evs1) != 2 || evs1[1].EventType != domain.EventPlanDelegationMarkedStale {
		t.Fatalf("expected PlanDelegationMarkedStale event on r1, got %+v", evs1)
	}

	// Simulate re-apply of plan-applied-1 and refresh stale r1 -> SnapshotVersion 2, status delegated.
	reopenedPlan.Status = domain.StatusApplied
	_ = env.planRepo.UpdateWithVersion(ctx, reopenedPlan, reopenedPlan.Version)
	refreshed, err := env.svc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1")
	if err != nil {
		t.Fatalf("refresh stale delegation err = %v", err)
	}
	if !refreshed.Refreshed || refreshed.Delegation.SnapshotVersion != 2 || refreshed.Delegation.Status != domain.DelegationStatusDelegated {
		t.Fatalf("unexpected refreshed delegation: %+v", refreshed.Delegation)
	}
	evsAfter, _ := env.es.ListAggregateEvents(ctx, domain.AggregateTypePlanDelegation, r1.Delegation.ID)
	if len(evsAfter) != 3 || evsAfter[2].EventType != domain.EventPlanDelegationRefreshed {
		t.Fatalf("expected PlanDelegationRefreshed event, got %+v", evsAfter)
	}
}

// @bdd-scenario:PAH_UC4_2
func TestDelegationService_ListAndOverviewProjectionAndReconciler(t *testing.T) {
	ctx := context.Background()
	env := newDelegationTestEnv(t)

	// Plan 1: has both delivered (older) and active building (newer) -> overview MUST project building.
	dOld, _ := domain.NewPlanDelegation(domain.NewPlanDelegationParams{
		ID: "pdel-old", PlanID: "plan-applied-1", BUID: "bu-alpha",
		OwnerUserID: "usr-builder-1", AppliedNodeIDs: []string{"node-spec-1"}, Now: env.now.Add(-2 * time.Hour),
	})
	_, _ = dOld.RecordNodeCompleted("node-spec-1", env.now.Add(-time.Hour))
	_ = env.delRepo.Create(ctx, dOld)

	dActive, _ := domain.NewPlanDelegation(domain.NewPlanDelegationParams{
		ID: "pdel-active", PlanID: "plan-applied-1", BUID: "bu-alpha",
		OwnerUserID: "usr-builder-1", AppliedNodeIDs: []string{"node-api-2", "node-spec-1"}, Now: env.now,
	})
	_ = dActive.MarkBuilding("node-api-2", env.now)
	_ = env.delRepo.Create(ctx, dActive)

	// Plan 2: revoked-only -> overview omits (projects "none").
	dRevoked, _ := domain.NewPlanDelegation(domain.NewPlanDelegationParams{
		ID: "pdel-revoked", PlanID: "plan-revoked-only", BUID: "bu-alpha",
		OwnerUserID: "usr-builder-1", AppliedNodeIDs: []string{"node-spec-1"}, Now: env.now,
	})
	_ = dRevoked.Revoke(env.now)
	_ = env.delRepo.Create(ctx, dRevoked)

	// Reconciler fails -> read succeeds with SyncDegraded=true.
	env.svc.WithReconciler(stubReconciler{
		fn: func(context.Context, *domain.PlanDelegation) error {
			return errors.New("db hiccup")
		},
	})

	list, err := env.svc.ListDelegations(ctx, env.builder1, "bu-alpha", "plan-applied-1")
	if err != nil {
		t.Fatalf("ListDelegations err = %v", err)
	}
	if len(list) != 2 || !list[0].SyncDegraded {
		t.Fatalf("expected active item SyncDegraded=true, got %+v", list)
	}

	ov, err := env.svc.GetOverviewDelegationSummary(ctx, env.builder1, "bu-alpha")
	if err != nil {
		t.Fatalf("GetOverviewDelegationSummary err = %v", err)
	}
	s1, ok := ov["plan-applied-1"]
	if !ok || s1.DelegationStatus != "building" || !s1.DelegationSyncDegraded || s1.DelegationTotalNodes != 2 {
		t.Fatalf("unexpected overview summary for plan-applied-1: %+v ok=%v", s1, ok)
	}
	if _, hasRevoked := ov["plan-revoked-only"]; hasRevoked {
		t.Fatalf("revoked-only plan should not project into overview summary: %+v", ov)
	}

	// Reconciler recovers and advances to delivered -> SyncDegraded=false.
	env.svc.WithReconciler(stubReconciler{
		fn: func(_ context.Context, d *domain.PlanDelegation) error {
			if d.ID == "pdel-active" {
				_, _ = d.RecordNodeCompleted("node-api-2", env.now.Add(time.Minute))
				_, _ = d.RecordNodeCompleted("node-spec-1", env.now.Add(time.Minute))
				d.SyncError = ""
				return env.delRepo.UpdateWithVersion(ctx, d, 2)
			}
			return nil
		},
	})
	ov2, err := env.svc.GetOverviewDelegationSummary(ctx, env.builder1, "bu-alpha")
	if err != nil {
		t.Fatalf("GetOverviewDelegationSummary recovered err = %v", err)
	}
	s2 := ov2["plan-applied-1"]
	if s2.DelegationStatus != "delivered" || s2.DelegationSyncDegraded || s2.DelegationCompletedNodes != 2 {
		t.Fatalf("expected reconciled delivered summary, got %+v", s2)
	}
}

// @bdd-scenario:PAH_UC1_2
// @bdd-scenario:PAH_UC5_2
func TestDelegationService_CreateOrRefresh_RejectsReopenedPlanInsideTx(t *testing.T) {
	ctx := context.Background()
	env := newDelegationTestEnv(t)

	// Simulate Plan being "applied" before CreateOrRefreshDelegation starts,
	// then reopened to "clarifying" by a concurrent Reopen right before WithinTx acquires the tx.
	reopened := false
	txWithRace := &hookTxManager{
		base: env.txMgr,
		beforeTx: func() {
			if reopened {
				return
			}
			reopened = true
			p, err := env.planRepo.GetByID(ctx, "bu-alpha", "plan-applied-1")
			if err != nil {
				t.Fatalf("GetByID in beforeTx: %v", err)
			}
			if err := p.RecordAnswer(domain.RecordAnswerParams{
				QuestionID: "q-biz-1", OtherText: "Concurrent reopen",
				AnsweredBy: "usr-builder-2", AnsweredRole: "builder", AnsweredAt: env.now.Add(time.Second),
			}); err != nil {
				t.Fatalf("RecordAnswer in beforeTx: %v", err)
			}
			if err := env.planRepo.UpdateWithVersion(ctx, p, p.Version-1); err != nil {
				t.Fatalf("UpdateWithVersion in beforeTx: %v", err)
			}
		},
	}

	raceSvc := appplan.NewDelegationService(appplan.DelegationServiceConfig{
		TxManager:      txWithRace,
		PlanRepo:       env.planRepo,
		DelegationRepo: env.delRepo,
		SnapshotStore:  env.delRepo,
		GateReader:     env.delRepo,
		DecisionRepo:   env.decRepo,
		EventStore:     env.es,
		ProfileStore:   env.profiles,
		TokenStore:     env.tokens,
		PlanRenderer:   rendererBridge{inner: adapteragent.NewRenderer()},
		IDGen:          idgen.UUIDv4(),
		MCPEndpoint:    "https://mcp.example.internal/mcp",
		GateRepo:       env.gateRepo,
	}).WithNow(func() time.Time { return env.now })

	_, err := raceSvc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1")
	var inelig *appplan.DelegationIneligibleError
	if !errors.As(err, &inelig) || !slices.Contains(inelig.Reasons, domain.ReasonPlanNotApplied) {
		t.Fatalf("expected DelegationIneligibleError(plan_not_applied), got %v", err)
	}
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) || rv.Code != "DELEGATION_INELIGIBLE" {
		t.Fatalf("expected ddd.RuleViolation(DELEGATION_INELIGIBLE) for 422 mapping, got %v", err)
	}

	list, listErr := env.delRepo.ListByPlan(ctx, "bu-alpha", "plan-applied-1")
	if listErr != nil || len(list) != 0 {
		t.Fatalf("expected 0 delegations after rejected race, got %+v err=%v", list, listErr)
	}
}

// @bdd-scenario:PAH_UC2_1
// @bdd-scenario:PAH_UC2_3
func TestDelegationService_CreateOrRefresh_RendererFailureRollsBackAndAllowsRetry(t *testing.T) {
	ctx := context.Background()

	t.Run("plaintext_pat_endpoint_rolls_back", func(t *testing.T) {
		env := newDelegationTestEnv(t)
		badSvc := appplan.NewDelegationService(appplan.DelegationServiceConfig{
			TxManager:      env.txMgr,
			PlanRepo:       env.planRepo,
			DelegationRepo: env.delRepo,
			SnapshotStore:  env.delRepo,
			GateReader:     env.delRepo,
			DecisionRepo:   env.decRepo,
			EventStore:     env.es,
			ProfileStore:   env.profiles,
			TokenStore:     env.tokens,
			PlanRenderer:   rendererBridge{inner: adapteragent.NewRenderer()},
			IDGen:          idgen.UUIDv4(),
			MCPEndpoint:    "https://mcp.example.internal/mcp?token=pat_0123456789abcdef0123456789abcdef",
			GateRepo:       env.gateRepo,
		}).WithNow(func() time.Time { return env.now })

		if _, err := badSvc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1"); err == nil {
			t.Fatal("expected renderer error for plaintext PAT endpoint")
		}
		items, err := env.delRepo.ListByPlan(ctx, "bu-alpha", "plan-applied-1")
		if err != nil || len(items) != 0 {
			t.Fatalf("expected 0 delegations after rollback, got %+v err=%v", items, err)
		}
	})

	t.Run("injected_renderer_failure_rolls_back_and_retry_succeeds", func(t *testing.T) {
		env := newDelegationTestEnv(t)
		rend := &toggleFailRenderer{
			fail: true,
			err:  errors.New("renderer failure"),
			next: rendererBridge{inner: adapteragent.NewRenderer()},
		}
		svc := appplan.NewDelegationService(appplan.DelegationServiceConfig{
			TxManager:      env.txMgr,
			PlanRepo:       env.planRepo,
			DelegationRepo: env.delRepo,
			SnapshotStore:  env.delRepo,
			GateReader:     env.delRepo,
			DecisionRepo:   env.decRepo,
			EventStore:     env.es,
			ProfileStore:   env.profiles,
			TokenStore:     env.tokens,
			PlanRenderer:   rend,
			IDGen:          idgen.UUIDv4(),
			MCPEndpoint:    "https://mcp.example.internal/mcp",
			GateRepo:       env.gateRepo,
		}).WithNow(func() time.Time { return env.now })

		if _, err := svc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1"); err == nil {
			t.Fatal("expected first CreateOrRefreshDelegation attempt to fail")
		}
		if items, err := env.delRepo.ListByPlan(ctx, "bu-alpha", "plan-applied-1"); err != nil || len(items) != 0 {
			t.Fatalf("expected 0 delegations persisted on renderer failure, got %+v err=%v", items, err)
		}

		// Retry after renderer recovers must create cleanly instead of returning 409 Conflict.
		rend.fail = false
		res, err := svc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1")
		if err != nil {
			t.Fatalf("retry CreateOrRefreshDelegation err = %v (must not be 409)", err)
		}
		if res.Refreshed || res.Delegation.Status != domain.DelegationStatusDelegated || res.Delegation.SnapshotVersion != 1 {
			t.Fatalf("unexpected retry delegation: %+v", res.Delegation)
		}

		// Also verify refresh of stale delegation rolls back cleanly on renderer failure.
		reopenedPlan, err := env.planSvc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
			Principal: env.builder1, BUID: "bu-alpha", PlanID: "plan-applied-1",
			QuestionID: "q-biz-1", OtherText: "Reopen", AnsweredRole: "builder",
			ExpectedVersion: env.appliedP.Version,
		})
		if err != nil {
			t.Fatalf("AnswerQuestion reopen err = %v", err)
		}
		reopenedPlan.Status = domain.StatusApplied
		if err := env.planRepo.UpdateWithVersion(ctx, reopenedPlan, reopenedPlan.Version); err != nil {
			t.Fatalf("re-apply plan err = %v", err)
		}

		rend.fail = true
		if _, err := svc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1"); err == nil {
			t.Fatal("expected refresh attempt to fail when renderer fails")
		}
		staleGot, err := env.delRepo.GetByID(ctx, "bu-alpha", res.Delegation.ID)
		if err != nil || staleGot.Status != domain.DelegationStatusStale || staleGot.SnapshotVersion != 1 {
			t.Fatalf("expected stale delegation rolled back to v1, got %+v err=%v", staleGot, err)
		}
		rend.fail = false
		refreshed, err := svc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1")
		if err != nil {
			t.Fatalf("retry refresh err = %v", err)
		}
		if !refreshed.Refreshed || refreshed.Delegation.Status != domain.DelegationStatusDelegated || refreshed.Delegation.SnapshotVersion != 2 {
			t.Fatalf("unexpected refreshed delegation after retry: %+v", refreshed.Delegation)
		}
	})
}

// @bdd-scenario:PAH_UC5_2
func TestDelegationService_ReopenRollbackOnFailure(t *testing.T) {
	ctx := context.Background()
	env := newDelegationTestEnv(t)

	r1, err := env.svc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1")
	if err != nil {
		t.Fatalf("create r1: %v", err)
	}
	r2, err := env.svc.CreateOrRefreshDelegation(ctx, env.builder2, "bu-alpha", "plan-applied-1")
	if err != nil {
		t.Fatalf("create r2: %v", err)
	}

	// Inject failure on the 2nd delegation UpdateWithVersion inside MarkStaleOnPlanReopen:
	// Plan update and the 1st delegation stale transition + event must all roll back atomically.
	failingDelRepo := &failNthUpdateDelegationRepo{
		Repository:   env.delRepo,
		failOnUpdate: 2,
		err:          errors.New("simulated delegation update failure"),
	}
	failingDelSvc := appplan.NewDelegationService(appplan.DelegationServiceConfig{
		TxManager:      env.txMgr,
		PlanRepo:       env.planRepo,
		DelegationRepo: failingDelRepo,
		SnapshotStore:  env.delRepo,
		GateReader:     env.delRepo,
		DecisionRepo:   env.decRepo,
		EventStore:     env.es,
		ProfileStore:   env.profiles,
		TokenStore:     env.tokens,
		PlanRenderer:   rendererBridge{inner: adapteragent.NewRenderer()},
		IDGen:          idgen.UUIDv4(),
		MCPEndpoint:    "https://mcp.example.internal/mcp",
		GateRepo:       env.gateRepo,
	}).WithNow(func() time.Time { return env.now })

	env.planSvc.WithPlanReopenHook(failingDelSvc.MarkStaleOnPlanReopen)

	_, reopenErr := env.planSvc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: env.builder1, BUID: "bu-alpha", PlanID: "plan-applied-1",
		QuestionID: "q-biz-1", OtherText: "Failed reopen", AnsweredRole: "builder",
		ExpectedVersion: env.appliedP.Version,
	})
	if reopenErr == nil {
		t.Fatal("expected AnswerQuestion reopen to fail when MarkStaleOnPlanReopen fails")
	}

	planAfter, err := env.planRepo.GetByID(ctx, "bu-alpha", "plan-applied-1")
	if err != nil {
		t.Fatalf("GetByID after rollback: %v", err)
	}
	if planAfter.Status != domain.StatusApplied || planAfter.Version != env.appliedP.Version {
		t.Fatalf("plan not rolled back: status=%s version=%d (want applied v%d)", planAfter.Status, planAfter.Version, env.appliedP.Version)
	}

	got1, _ := env.delRepo.GetByID(ctx, "bu-alpha", r1.Delegation.ID)
	got2, _ := env.delRepo.GetByID(ctx, "bu-alpha", r2.Delegation.ID)
	if got1.Status != domain.DelegationStatusDelegated || got1.Version != 1 {
		t.Fatalf("r1 not rolled back: %+v", got1)
	}
	if got2.Status != domain.DelegationStatusDelegated || got2.Version != 1 {
		t.Fatalf("r2 not rolled back: %+v", got2)
	}

	evs1, _ := env.es.ListAggregateEvents(ctx, domain.AggregateTypePlanDelegation, r1.Delegation.ID)
	if len(evs1) != 1 || evs1[0].EventType != domain.EventPlanDelegated {
		t.Fatalf("r1 events not rolled back: %+v", evs1)
	}

	// Also verify event store append failure rolls back both Plan and Delegation updates.
	failingESSvc := appplan.NewDelegationService(appplan.DelegationServiceConfig{
		TxManager:      env.txMgr,
		PlanRepo:       env.planRepo,
		DelegationRepo: env.delRepo,
		SnapshotStore:  env.delRepo,
		GateReader:     env.delRepo,
		DecisionRepo:   env.decRepo,
		EventStore:     &failAppendEventStore{EventStore: env.es, err: errors.New("simulated event append failure")},
		ProfileStore:   env.profiles,
		TokenStore:     env.tokens,
		PlanRenderer:   rendererBridge{inner: adapteragent.NewRenderer()},
		IDGen:          idgen.UUIDv4(),
		MCPEndpoint:    "https://mcp.example.internal/mcp",
		GateRepo:       env.gateRepo,
	}).WithNow(func() time.Time { return env.now })
	env.planSvc.WithPlanReopenHook(failingESSvc.MarkStaleOnPlanReopen)

	if _, esErr := env.planSvc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: env.builder1, BUID: "bu-alpha", PlanID: "plan-applied-1",
		QuestionID: "q-biz-1", OtherText: "Failed reopen on event", AnsweredRole: "builder",
		ExpectedVersion: env.appliedP.Version,
	}); esErr == nil {
		t.Fatal("expected AnswerQuestion reopen to fail when EventStore.Append fails")
	}

	planAfterES, _ := env.planRepo.GetByID(ctx, "bu-alpha", "plan-applied-1")
	if planAfterES.Status != domain.StatusApplied || planAfterES.Version != env.appliedP.Version {
		t.Fatalf("plan not rolled back after event failure: status=%s version=%d", planAfterES.Status, planAfterES.Version)
	}
	got1AfterES, _ := env.delRepo.GetByID(ctx, "bu-alpha", r1.Delegation.ID)
	if got1AfterES.Status != domain.DelegationStatusDelegated || got1AfterES.Version != 1 {
		t.Fatalf("r1 not rolled back after event failure: %+v", got1AfterES)
	}
}

type txLockScopeKey struct{}

type txLockScope struct {
	mu       sync.Mutex
	releases []func()
}

func (s *txLockScope) add(fn func()) {
	s.mu.Lock()
	s.releases = append(s.releases, fn)
	s.mu.Unlock()
}

func (s *txLockScope) releaseAll() {
	s.mu.Lock()
	rels := s.releases
	s.releases = nil
	s.mu.Unlock()
	for i := len(rels) - 1; i >= 0; i-- {
		rels[i]()
	}
}

// concurrentTxManager simulates PostgreSQL READ COMMITTED transactions that can enter WithinTx
// concurrently without a global mutex, releasing transaction-scoped locks only when WithinTx returns.
type concurrentTxManager struct{}

func (concurrentTxManager) WithinTx(ctx context.Context, fn database.TxFunc) error {
	scope := &txLockScope{}
	txCtx := context.WithValue(ctx, txLockScopeKey{}, scope)
	defer scope.releaseAll()
	return fn(txCtx)
}

type memPlanTxLocker struct {
	mu    sync.Mutex
	locks map[string]chan struct{}
}

func newMemPlanTxLocker() *memPlanTxLocker {
	return &memPlanTxLocker{locks: make(map[string]chan struct{})}
}

func (l *memPlanTxLocker) lockForKey(key string) chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	ch, ok := l.locks[key]
	if !ok {
		ch = make(chan struct{}, 1)
		l.locks[key] = ch
	}
	return ch
}

func (l *memPlanTxLocker) Lock(ctx context.Context, buID, planID string) error {
	key := "plan:" + buID + ":" + planID
	ch := l.lockForKey(key)
	select {
	case ch <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	if scope, ok := ctx.Value(txLockScopeKey{}).(*txLockScope); ok && scope != nil {
		scope.add(func() { <-ch })
		return nil
	}
	<-ch
	return errors.New("memPlanTxLocker.Lock called outside concurrentTxManager transaction")
}

func trackCriticalSection(ctx context.Context, active *atomic.Int32, overlap *atomic.Bool) {
	if active.Add(1) > 1 {
		overlap.Store(true)
	}
	if scope, ok := ctx.Value(txLockScopeKey{}).(*txLockScope); ok && scope != nil {
		scope.add(func() { active.Add(-1) })
	}
}

// @bdd-scenario:PAH_UC1_2
// @bdd-scenario:PAH_UC5_2
func TestDelegationService_ConcurrentCreateAndReopen_SerializedByPlanTxLocker(t *testing.T) {
	t.Run("reopen_acquires_lock_first_blocks_create_and_returns_422", func(t *testing.T) {
		ctx := context.Background()
		env := newDelegationTestEnv(t)
		txMgr := concurrentTxManager{}
		locker := newMemPlanTxLocker()

		reopenLocked := make(chan struct{})
		releaseReopen := make(chan struct{})
		createWaiting := make(chan struct{})
		var active atomic.Int32
		var overlap atomic.Bool

		delSvc := appplan.NewDelegationService(appplan.DelegationServiceConfig{
			TxManager:      txMgr,
			PlanRepo:       env.planRepo,
			DelegationRepo: env.delRepo,
			SnapshotStore:  env.delRepo,
			GateReader:     env.delRepo,
			DecisionRepo:   env.decRepo,
			EventStore:     env.es,
			ProfileStore:   env.profiles,
			TokenStore:     env.tokens,
			PlanRenderer:   rendererBridge{inner: adapteragent.NewRenderer()},
			IDGen:          idgen.UUIDv4(),
			MCPEndpoint:    "https://mcp.example.internal/mcp",
			GateRepo:       env.gateRepo,
		}).WithNow(func() time.Time { return env.now }).WithPlanTxLocker(func(txCtx context.Context, buID, planID string) error {
			close(createWaiting)
			if err := locker.Lock(txCtx, buID, planID); err != nil {
				return err
			}
			trackCriticalSection(txCtx, &active, &overlap)
			return nil
		})

		snapReader := &memSnapshotReader{buVis: map[string]string{"bu-alpha": "grp-alpha"}}
		aiReg := adapterai.NewRegistry()
		_ = aiReg.Register("mock", adapterai.NewMockConsultant(""))
		planSvc := appplan.NewService(
			txMgr,
			env.planRepo,
			snapReader,
			testutil.NoopKnowledgeIndex{},
			aiReg,
			"mock",
			idgen.UUIDv4(),
		).WithPlanReopenHook(delSvc.MarkStaleOnPlanReopen).WithPlanTxLocker(func(txCtx context.Context, buID, planID string) error {
			if err := locker.Lock(txCtx, buID, planID); err != nil {
				return err
			}
			trackCriticalSection(txCtx, &active, &overlap)
			close(reopenLocked)
			<-releaseReopen
			return nil
		})

		type reopenResult struct {
			p   *domain.Plan
			err error
		}
		type createResult struct {
			res appplan.DelegationWithHandoff
			err error
		}
		reopenDone := make(chan reopenResult, 1)
		createDone := make(chan createResult, 1)

		go func() {
			p, err := planSvc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
				Principal:       env.builder1,
				BUID:            "bu-alpha",
				PlanID:          "plan-applied-1",
				QuestionID:      "q-biz-1",
				OtherText:       "Reopen before delegation",
				AnsweredRole:    "builder",
				ExpectedVersion: env.appliedP.Version,
			})
			reopenDone <- reopenResult{p: p, err: err}
		}()

		select {
		case <-reopenLocked:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for Reopen to acquire PlanTxLocker")
		}

		go func() {
			res, err := delSvc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1")
			createDone <- createResult{res: res, err: err}
		}()

		select {
		case <-createWaiting:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for CreateOrRefreshDelegation to enter WithinTx and block on PlanTxLocker")
		}

		select {
		case res := <-createDone:
			t.Fatalf("CreateOrRefreshDelegation finished while Reopen still held PlanTxLocker: %+v", res)
		default:
		}

		close(releaseReopen)

		rr := <-reopenDone
		cr := <-createDone

		if overlap.Load() {
			t.Fatal("critical sections overlapped; PlanTxLocker did not serialize transactions")
		}
		if rr.err != nil {
			t.Fatalf("Reopen AnswerQuestion err = %v", rr.err)
		}
		if rr.p.Status != domain.StatusClarifying {
			t.Fatalf("expected reopened plan status clarifying, got %s", rr.p.Status)
		}
		var inelig *appplan.DelegationIneligibleError
		if !errors.As(cr.err, &inelig) || !slices.Contains(inelig.Reasons, domain.ReasonPlanNotApplied) {
			t.Fatalf("expected DelegationIneligibleError(plan_not_applied), got %v", cr.err)
		}
		var rv *ddd.RuleViolation
		if !errors.As(cr.err, &rv) || rv.Code != "DELEGATION_INELIGIBLE" {
			t.Fatalf("expected ddd.RuleViolation(DELEGATION_INELIGIBLE) for 422 mapping, got %v", cr.err)
		}
		list, listErr := env.delRepo.ListByPlan(ctx, "bu-alpha", "plan-applied-1")
		if listErr != nil || len(list) != 0 {
			t.Fatalf("expected 0 delegations after serialized Reopen->Create, got %+v err=%v", list, listErr)
		}
	})

	t.Run("create_acquires_lock_first_blocks_reopen_and_marks_new_delegation_stale", func(t *testing.T) {
		ctx := context.Background()
		env := newDelegationTestEnv(t)
		txMgr := concurrentTxManager{}
		locker := newMemPlanTxLocker()

		createLocked := make(chan struct{})
		releaseCreate := make(chan struct{})
		reopenWaiting := make(chan struct{})
		var active atomic.Int32
		var overlap atomic.Bool

		delSvc := appplan.NewDelegationService(appplan.DelegationServiceConfig{
			TxManager:      txMgr,
			PlanRepo:       env.planRepo,
			DelegationRepo: env.delRepo,
			SnapshotStore:  env.delRepo,
			GateReader:     env.delRepo,
			DecisionRepo:   env.decRepo,
			EventStore:     env.es,
			ProfileStore:   env.profiles,
			TokenStore:     env.tokens,
			PlanRenderer:   rendererBridge{inner: adapteragent.NewRenderer()},
			IDGen:          idgen.UUIDv4(),
			MCPEndpoint:    "https://mcp.example.internal/mcp",
			GateRepo:       env.gateRepo,
		}).WithNow(func() time.Time { return env.now }).WithPlanTxLocker(func(txCtx context.Context, buID, planID string) error {
			if err := locker.Lock(txCtx, buID, planID); err != nil {
				return err
			}
			trackCriticalSection(txCtx, &active, &overlap)
			close(createLocked)
			<-releaseCreate
			return nil
		})

		snapReader := &memSnapshotReader{buVis: map[string]string{"bu-alpha": "grp-alpha"}}
		aiReg := adapterai.NewRegistry()
		_ = aiReg.Register("mock", adapterai.NewMockConsultant(""))
		planSvc := appplan.NewService(
			txMgr,
			env.planRepo,
			snapReader,
			testutil.NoopKnowledgeIndex{},
			aiReg,
			"mock",
			idgen.UUIDv4(),
		).WithPlanReopenHook(delSvc.MarkStaleOnPlanReopen).WithPlanTxLocker(func(txCtx context.Context, buID, planID string) error {
			close(reopenWaiting)
			if err := locker.Lock(txCtx, buID, planID); err != nil {
				return err
			}
			trackCriticalSection(txCtx, &active, &overlap)
			return nil
		})

		type reopenResult struct {
			p   *domain.Plan
			err error
		}
		type createResult struct {
			res appplan.DelegationWithHandoff
			err error
		}
		createDone := make(chan createResult, 1)
		reopenDone := make(chan reopenResult, 1)

		go func() {
			res, err := delSvc.CreateOrRefreshDelegation(ctx, env.builder1, "bu-alpha", "plan-applied-1")
			createDone <- createResult{res: res, err: err}
		}()

		select {
		case <-createLocked:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for CreateOrRefreshDelegation to acquire PlanTxLocker")
		}

		go func() {
			p, err := planSvc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
				Principal:       env.builder1,
				BUID:            "bu-alpha",
				PlanID:          "plan-applied-1",
				QuestionID:      "q-biz-1",
				OtherText:       "Concurrent reopen while delegation in flight",
				AnsweredRole:    "builder",
				ExpectedVersion: env.appliedP.Version,
			})
			reopenDone <- reopenResult{p: p, err: err}
		}()

		select {
		case <-reopenWaiting:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for Reopen to enter WithinTx and block on PlanTxLocker")
		}

		select {
		case res := <-reopenDone:
			t.Fatalf("Reopen finished while CreateOrRefreshDelegation still held PlanTxLocker: %+v", res)
		default:
		}

		close(releaseCreate)

		cr := <-createDone
		rr := <-reopenDone

		if overlap.Load() {
			t.Fatal("critical sections overlapped; PlanTxLocker did not serialize transactions")
		}
		if cr.err != nil {
			t.Fatalf("CreateOrRefreshDelegation err = %v", cr.err)
		}
		if rr.err != nil {
			t.Fatalf("Reopen AnswerQuestion err = %v", rr.err)
		}
		if rr.p.Status != domain.StatusClarifying {
			t.Fatalf("expected reopened plan status clarifying, got %s", rr.p.Status)
		}

		planAfter, err := env.planRepo.GetByID(ctx, "bu-alpha", "plan-applied-1")
		if err != nil || planAfter.Status != domain.StatusClarifying {
			t.Fatalf("expected persisted plan status clarifying, got %+v err=%v", planAfter, err)
		}
		delAfter, err := env.delRepo.GetByID(ctx, "bu-alpha", cr.res.Delegation.ID)
		if err != nil {
			t.Fatalf("GetByID newly created delegation err = %v", err)
		}
		if delAfter.Status != domain.DelegationStatusStale {
			t.Fatalf("expected newly created delegation %s to be marked stale by serialized Reopen, got %s", delAfter.ID, delAfter.Status)
		}
		evs, err := env.es.ListAggregateEvents(ctx, domain.AggregateTypePlanDelegation, delAfter.ID)
		if err != nil {
			t.Fatalf("ListAggregateEvents err = %v", err)
		}
		if len(evs) != 2 || evs[0].EventType != domain.EventPlanDelegated || evs[1].EventType != domain.EventPlanDelegationMarkedStale {
			t.Fatalf("expected [PlanDelegated, PlanDelegationMarkedStale], got %+v", evs)
		}
	})
}
