package plan

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/ports/database"

	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

type seqIDGen struct {
	mu sync.Mutex
	n  int
}

func (g *seqIDGen) New() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.n++
	return fmt.Sprintf("id%04d", g.n)
}

type txFakeStore struct {
	planstore.Repository
	planstore.DecisionSnapshotReader
	auditstore.EventStore
	auditstore.DecisionRepository
	auditstore.GateRepository
	mu                                    sync.Mutex
	buVis                                 map[string]string
	plans                                 map[string]*domain.Plan
	nodes                                 map[decision.NodeID]auditstore.DecisionNodeView
	edges                                 map[decision.EdgeID]decision.ImpactEdge
	gates                                 map[gate.GateDecisionID]auditstore.GateDecisionView
	events                                []auditstore.EventEnvelope
	aggVers                               map[string]int64
	seq                                   int64
	failOnUpsertGateCall, upsertGateCalls int
	onUpdatePlan                          func()
}

func newTxFakeStore() *txFakeStore {
	return &txFakeStore{
		buVis: map[string]string{"bu-alpha": "grp-bu-alpha"}, plans: map[string]*domain.Plan{},
		nodes: map[decision.NodeID]auditstore.DecisionNodeView{}, edges: map[decision.EdgeID]decision.ImpactEdge{},
		gates: map[gate.GateDecisionID]auditstore.GateDecisionView{}, aggVers: map[string]int64{},
	}
}

func (s *txFakeStore) WithinTx(ctx context.Context, fn database.TxFunc) error {
	s.mu.Lock()
	snapPlans := make(map[string]*domain.Plan, len(s.plans))
	for k, p := range s.plans {
		snapPlans[k] = clonePlanAggregate(p)
	}
	snapNodes, snapEdges, snapGates := maps.Clone(s.nodes), maps.Clone(s.edges), maps.Clone(s.gates)
	snapEvents, snapAggVers, snapSeq := slices.Clone(s.events), maps.Clone(s.aggVers), s.seq
	s.mu.Unlock()

	if err := fn(ctx); err != nil {
		s.mu.Lock()
		s.plans, s.nodes, s.edges, s.gates = snapPlans, snapNodes, snapEdges, snapGates
		s.events, s.aggVers, s.seq = snapEvents, snapAggVers, snapSeq
		s.mu.Unlock()
		return err
	}
	return nil
}

func clonePlanAggregate(p *domain.Plan) *domain.Plan {
	return domain.RehydratePlan(domain.RehydratePlanParams{
		ID: p.ID, BUID: p.BUID, Title: p.Title, Goal: p.Goal, Status: p.Status, Layer: p.Layer,
		VisibilityGroup: p.VisibilityGroup, SourceGroups: p.SourceGroups, Version: p.Version,
		CreatedBy: p.CreatedBy, UpdatedBy: p.UpdatedBy, SourceFeedbackID: p.SourceFeedbackID,
		Questions: p.Questions, Answers: p.Answers, NodeDrafts: p.NodeDrafts,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	})
}

func (s *txFakeStore) Create(_ context.Context, p *domain.Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.plans[p.ID] = clonePlanAggregate(p)
	return nil
}
func (s *txFakeStore) GetByID(_ context.Context, buID, planID string) (*domain.Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p, ok := s.plans[planID]; ok && p.BUID == buID {
		return clonePlanAggregate(p), nil
	}
	return nil, planstore.ErrNotFound
}
func (s *txFakeStore) UpdateWithVersion(_ context.Context, p *domain.Plan, expectedVersion int) error {
	s.mu.Lock()
	cur, ok := s.plans[p.ID]
	if !ok {
		s.mu.Unlock()
		return planstore.ErrNotFound
	}
	if cur.Version != expectedVersion {
		v := cur.Version
		s.mu.Unlock()
		return &planstore.VersionConflictError{PlanID: p.ID, ExpectedVersion: expectedVersion, CurrentVersion: v}
	}
	s.plans[p.ID] = clonePlanAggregate(p)
	hook := s.onUpdatePlan
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	return nil
}
func (s *txFakeStore) GetBusinessUnitVisibilityGroup(_ context.Context, buID string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if vis, ok := s.buVis[buID]; ok {
		return vis, nil
	}
	return "", planstore.ErrNotFound
}
func (s *txFakeStore) Append(_ context.Context, in auditstore.AppendInput) (auditstore.EventEnvelope, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := in.AggregateType + ":" + in.AggregateID
	if cur := s.aggVers[key]; cur != in.ExpectedVersion {
		return auditstore.EventEnvelope{}, &auditstore.ConcurrencyConflictError{AggregateID: in.AggregateID, ExpectedVersion: in.ExpectedVersion, CurrentVersion: cur}
	}
	s.seq++
	s.aggVers[key]++
	env := auditstore.EventEnvelope{
		EventSeq: s.seq, EventID: in.EventID, BUID: in.BUID, AggregateType: in.AggregateType,
		AggregateID: in.AggregateID, AggregateVersion: s.aggVers[key], EventType: in.EventType,
		SchemaVersion: in.SchemaVersion, OccurredAt: in.OccurredAt, Actor: in.Actor,
		CausationID: in.CausationID, CorrelationID: in.CorrelationID, PIIClass: in.PIIClass, Payload: in.Payload,
	}
	s.events = append(s.events, env)
	return env, nil
}
func (s *txFakeStore) ListAggregateEvents(_ context.Context, aggType, aggID string) ([]auditstore.EventEnvelope, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []auditstore.EventEnvelope
	for _, e := range s.events {
		if e.AggregateType == aggType && e.AggregateID == aggID {
			out = append(out, e)
		}
	}
	return out, nil
}
func (s *txFakeStore) GetBusinessUnit(_ context.Context, buID string) (auditstore.BusinessUnitView, error) {
	vis, err := s.GetBusinessUnitVisibilityGroup(context.Background(), buID)
	if err != nil {
		return auditstore.BusinessUnitView{}, auditstore.ErrNotFound
	}
	return auditstore.BusinessUnitView{BUID: buID, VisibilityGroup: vis}, nil
}
func (s *txFakeStore) UpsertNode(_ context.Context, node auditstore.DecisionNodeView) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nodes[node.NodeID] = node
	return nil
}
func (s *txFakeStore) GetNode(_ context.Context, buID string, nodeID decision.NodeID) (auditstore.DecisionNodeView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n, ok := s.nodes[nodeID]; ok && n.BUID == buID {
		return n, nil
	}
	return auditstore.DecisionNodeView{}, auditstore.ErrNotFound
}
func (s *txFakeStore) UpsertEdge(_ context.Context, edge decision.ImpactEdge, _ int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.edges[edge.ID] = edge
	return nil
}
func (s *txFakeStore) ListDownstreamEdges(context.Context, string, decision.NodeID) ([]decision.ImpactEdge, error) {
	return nil, nil
}
func (s *txFakeStore) LockTargetForDecision(context.Context, string, string) error { return nil }
func (s *txFakeStore) UpsertGate(_ context.Context, gd auditstore.GateDecisionView) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.upsertGateCalls++
	if s.failOnUpsertGateCall > 0 && s.upsertGateCalls == s.failOnUpsertGateCall {
		return errors.New("injected transient gate persistence failure")
	}
	s.gates[gd.GateDecisionID] = gd
	return nil
}
func (s *txFakeStore) GetGate(_ context.Context, buID string, id gate.GateDecisionID) (auditstore.GateDecisionView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if g, ok := s.gates[id]; ok && g.BUID == buID {
		return g, nil
	}
	return auditstore.GateDecisionView{}, auditstore.ErrNotFound
}
func (s *txFakeStore) FindLatestActiveGate(context.Context, string, string, gate.GateID) (auditstore.GateDecisionView, bool, error) {
	return auditstore.GateDecisionView{}, false, nil
}

func testStage2PolicyMatrix() gate.PolicyMatrix {
	return gate.PolicyMatrix{
		DefaultDecision: "deny", AgentCanApproveGate: false, PlatformAdminBusinessSignoff: false, AuditorReadOnly: true,
		Rules: map[gate.GateID]gate.PolicyRule{
			gate.Gate1:             {GateID: gate.Gate1, RequiredRoles: []identity.Role{identity.RoleBuilder, identity.RoleBUOwner}, RequiredBindings: []string{"spec_manifest", "base_commit"}, MinApprovers: 1, ForbidAuthorApproval: true, Expiry: 72 * time.Hour},
			gate.GatePromiseChange: {GateID: gate.GatePromiseChange, RequiredRoles: []identity.Role{identity.RoleSeller, identity.RoleBUOwner}, RequiredBindings: []string{"promise_version_digest", "impact_graph_digest", "why_context_snapshot"}, MinApprovers: 1, ForbidAuthorApproval: true, Expiry: 72 * time.Hour},
			gate.GateDropCustomer:  {GateID: gate.GateDropCustomer, RequiredRoles: []identity.Role{identity.RoleSeller, identity.RoleBUOwner}, MandatoryRoles: []identity.Role{identity.RoleSeller}, RequiredBindings: []string{"promise_version_digest", "affected_paying_customer_count", "customer_migration_plan_digest", "why_context_snapshot"}, MinApprovers: 2, ForbidAuthorApproval: true, Expiry: 48 * time.Hour},
		},
	}
}

type applyTestHarness struct {
	store       *txFakeStore
	decisionSvc *appdecision.Service
	gateSvc     *appgate.Service
	applySvc    *ApplyService
}

func newApplyTestHarness() *applyTestHarness {
	store := newTxFakeStore()
	now := time.Date(2026, 4, 15, 10, 0, 0, 0, time.UTC)
	decGen, gateGen := &seqIDGen{}, &seqIDGen{}
	decSvc := appdecision.NewService(store, store, store, decGen, decGen)
	gateSvc := appgate.NewService(store, store, store, store, nil, testStage2PolicyMatrix(), gateGen, gateGen).WithNow(func() time.Time { return now })
	applySvc := NewApplyService(store, store, store, decSvc, gateSvc).WithNow(func() time.Time { return now })
	return &applyTestHarness{store: store, decisionSvc: decSvc, gateSvc: gateSvc, applySvc: applySvc}
}

func makePrincipal(userID string, roles []identity.Role, groups []string) identity.Principal {
	return identity.Principal{UserID: userID, Roles: roles, BUIDs: []string{"bu-alpha"}, Groups: groups, Via: identity.ViaWeb, MFAVerified: true}
}

func seedReadyPlan(t *testing.T, store *txFakeStore, planID, visGroup string, sourceGroups []string, drafts []domain.NodeDraft) *domain.Plan {
	t.Helper()
	now := time.Date(2026, 4, 15, 9, 0, 0, 0, time.UTC)
	p := domain.RehydratePlan(domain.RehydratePlanParams{
		ID: planID, BUID: "bu-alpha", Title: "Plan " + planID, Goal: "Goal " + planID,
		Status: domain.StatusReady, Layer: domain.LayerTechnical, VisibilityGroup: visGroup, SourceGroups: sourceGroups,
		Version: 3, CreatedBy: "usr-author", UpdatedBy: "usr-author", NodeDrafts: drafts, CreatedAt: now, UpdatedAt: now,
	})
	if err := store.Create(context.Background(), p); err != nil {
		t.Fatalf("seedReadyPlan failed: %v", err)
	}
	return p
}

func seedNode(t *testing.T, h *applyTestHarness, ownerID string, role identity.Role, nodeType decision.NodeType, title, summary, visGroup string, paying int, makeActive bool) auditstore.DecisionNodeView {
	t.Helper()
	actor, _ := identity.NewActor(ownerID, role, identity.ViaWeb, "")
	n, err := h.decisionSvc.CreateNodeTx(context.Background(), appdecision.CreateNodeCommand{
		BUID: "bu-alpha", ExpectedVersion: 0, NodeType: string(nodeType), Title: title, Summary: summary,
		OwnerUserID: ownerID, OwnerRole: string(role), ActivePayingCustomers: paying, VisibilityGroup: visGroup, Actor: actor,
	})
	if err != nil {
		t.Fatalf("seedNode CreateNodeTx failed: %v", err)
	}
	if makeActive {
		if paying == 0 && decision.ComputeRiskTier(nodeType, 0) == decision.RiskLow {
			sellerActor, _ := identity.NewActor(ownerID, identity.RoleSeller, identity.ViaWeb, "")
			n, err = h.decisionSvc.ConfirmLowRiskTx(context.Background(), appdecision.ConfirmLowRiskCommand{
				BUID: "bu-alpha", NodeID: n.NodeID, ExpectedVersion: n.AggregateVersion, ConfirmationNote: "seed active", Actor: sellerActor,
			})
			if err != nil {
				t.Fatalf("seedNode ConfirmLowRiskTx failed: %v", err)
			}
		} else {
			n.LifecycleState = decision.StateActive
			_ = h.store.UpsertNode(context.Background(), n)
		}
	}
	return n
}

func promiseBindings() []gate.BindingEntry {
	return []gate.BindingEntry{
		{Key: "promise_version_digest", Kind: gate.BindingKindString, StringValue: "sha256:promise-v2"},
		{Key: "impact_graph_digest", Kind: gate.BindingKindString, StringValue: "sha256:graph-v2"},
		{Key: "why_context_snapshot", Kind: gate.BindingKindString, StringValue: "sha256:why-v2"},
	}
}
func gate1Bindings() []gate.BindingEntry {
	return []gate.BindingEntry{
		{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: "sha256:spec-manifest"},
		{Key: "base_commit", Kind: gate.BindingKindString, StringValue: "194b346dba4524d8c3dad6d67334d3ba6ccfd978"},
	}
}
func dropBindings(count int) []gate.BindingEntry {
	return []gate.BindingEntry{
		{Key: "promise_version_digest", Kind: gate.BindingKindString, StringValue: "sha256:p-legacy"},
		{Key: "affected_paying_customer_count", Kind: gate.BindingKindInt, IntValue: count},
		{Key: "customer_migration_plan_digest", Kind: gate.BindingKindString, StringValue: "sha256:mig"},
		{Key: "why_context_snapshot", Kind: gate.BindingKindString, StringValue: "sha256:why-drop"},
	}
}

func TestApplyPlan_HighRiskGateMappingAndSoD(t *testing.T) {
	ctx := context.Background()

	t.Run("promise opens promise_change (not Gate1), rejects builder and author self-approval, accepts non-author seller", func(t *testing.T) {
		h := newApplyTestHarness()
		author := makePrincipal("usr-author", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
		builder := makePrincipal("usr-builder", []identity.Role{identity.RoleBuilder}, []string{"grp-bu-alpha"})
		reviewerSeller := makePrincipal("usr-seller-2", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})

		seedReadyPlan(t, h.store, "plan-promise", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
			{ID: "d-promise", Title: "99.95% SLA Promise", NodeType: decision.NodePromise, Summary: "Upgrade SLA", WhyContext: "Enterprise demand", Operation: domain.OperationUpsert},
		})
		res, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: author, BUID: "bu-alpha", PlanID: "plan-promise", ExpectedVersion: 3, DraftBindings: map[string][]gate.BindingEntry{"d-promise": promiseBindings()}})
		if err != nil || len(res.OpenedGates) != 1 || res.OpenedGates[0].GateID != gate.GatePromiseChange || res.AppliedNodes[0].Node.LifecycleState != decision.StateProposed {
			t.Fatalf("unexpected promise apply result: err=%v res=%+v", err, res)
		}
		gateID := res.OpenedGates[0].GateDecisionID
		if _, err := h.gateSvc.DecideGateTx(ctx, appgate.DecideGateCommand{BUID: "bu-alpha", GateDecisionID: gateID, ExpectedVersion: 1, Decision: "approve", ApproverRole: "builder", MFAVerified: true, Principal: builder}); err == nil {
			t.Fatal("builder must be rejected on promise_change")
		}
		if _, err := h.gateSvc.DecideGateTx(ctx, appgate.DecideGateCommand{BUID: "bu-alpha", GateDecisionID: gateID, ExpectedVersion: 1, Decision: "approve", ApproverRole: "seller", MFAVerified: true, Principal: author}); err == nil {
			t.Fatal("author self-approval must be rejected (SoD)")
		}
		if decided, err := h.gateSvc.DecideGateTx(ctx, appgate.DecideGateCommand{BUID: "bu-alpha", GateDecisionID: gateID, ExpectedVersion: 1, Decision: "approve", ApproverRole: "seller", MFAVerified: true, Principal: reviewerSeller}); err != nil || decided.View.State != gate.StateActive {
			t.Fatalf("non-author seller approval failed: err=%v state=%s", err, decided.View.State)
		}
	})

	t.Run("spec, api, database, integration, build open Gate1 with spec_manifest and base_commit", func(t *testing.T) {
		h := newApplyTestHarness()
		author := makePrincipal("usr-author", []identity.Role{identity.RoleBuilder}, []string{"grp-bu-alpha"})
		reviewer := makePrincipal("usr-builder-2", []identity.Role{identity.RoleBuilder}, []string{"grp-bu-alpha"})
		engTypes := []decision.NodeType{decision.NodeSpec, decision.NodeAPI, decision.NodeDatabase, decision.NodeIntegration, decision.NodeBuild}
		drafts := make([]domain.NodeDraft, 0, len(engTypes))
		for _, nt := range engTypes {
			drafts = append(drafts, domain.NodeDraft{ID: "d-" + string(nt), Title: "Eng " + string(nt), NodeType: nt, Summary: "Summary " + string(nt), Operation: domain.OperationUpsert})
		}
		seedReadyPlan(t, h.store, "plan-eng", "grp-bu-alpha", []string{"grp-bu-alpha"}, drafts)
		res, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: author, BUID: "bu-alpha", PlanID: "plan-eng", ExpectedVersion: 3, DefaultBindings: gate1Bindings()})
		if err != nil || len(res.OpenedGates) != len(engTypes) {
			t.Fatalf("ApplyPlan(eng) failed: err=%v gates=%d", err, len(res.OpenedGates))
		}
		for _, gv := range res.OpenedGates {
			if gv.GateID != gate.Gate1 || gv.Bindings["spec_manifest"] != "sha256:spec-manifest" || gv.Bindings["base_commit"] == "" {
				t.Fatalf("expected Gate1 with spec_manifest & base_commit, got %+v", gv)
			}
		}
		if decided, err := h.gateSvc.DecideGateTx(ctx, appgate.DecideGateCommand{BUID: "bu-alpha", GateDecisionID: res.OpenedGates[0].GateDecisionID, ExpectedVersion: 1, Decision: "approve", ApproverRole: "builder", MFAVerified: true, Principal: reviewer}); err != nil || decided.View.State != gate.StateActive {
			t.Fatalf("non-author builder approval on Gate1 failed: err=%v state=%s", err, decided.View.State)
		}
	})

	t.Run("paying customer drop creates Proposed node + depends_on edge, binds gate to original node, blocks self-approval, requires dual sign-off", func(t *testing.T) {
		h := newApplyTestHarness()
		ownerSeller := makePrincipal("user-orig", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
		otherSeller := makePrincipal("user-seller-2", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
		buOwner := makePrincipal("user-owner", []identity.Role{identity.RoleBUOwner}, []string{"grp-bu-alpha"})

		existing := seedNode(t, h, "user-orig", identity.RoleSeller, decision.NodePromise, "Legacy Plan", "Active paying plan", "grp-bu-alpha", 42, true)
		seedReadyPlan(t, h.store, "plan-drop", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
			{ID: "d-drop", Title: "Drop Legacy Plan", NodeType: decision.NodePromise, Summary: "Sunsetting", Operation: domain.OperationDrop, TargetNodeID: string(existing.NodeID), TargetVersion: int(existing.AggregateVersion), ActivePayingCustomers: 42},
		})

		res, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: ownerSeller, BUID: "bu-alpha", PlanID: "plan-drop", ExpectedVersion: 3, DraftBindings: map[string][]gate.BindingEntry{"d-drop": dropBindings(42)}})
		if err != nil || len(res.OpenedGates) != 1 || res.OpenedGates[0].GateID != gate.GateDropCustomer {
			t.Fatalf("ApplyPlan(drop) failed: err=%v gates=%+v", err, res.OpenedGates)
		}
		origAfter, _ := h.store.GetNode(ctx, "bu-alpha", existing.NodeID)
		if origAfter.LifecycleState != decision.StateActive || origAfter.AggregateVersion != existing.AggregateVersion || origAfter.ActivePayingCustomers != 42 || len(h.store.nodes) != 2 {
			t.Fatalf("original paying node must remain Active untouched with 1 Proposed node created: %+v nodes=%d", origAfter, len(h.store.nodes))
		}
		applied := res.AppliedNodes[0]
		if applied.Node.NodeID == existing.NodeID || applied.Node.LifecycleState != decision.StateProposed || applied.TargetNodeID != existing.NodeID || applied.Gate == nil || applied.Gate.TargetAggregateID != string(existing.NodeID) {
			t.Fatalf("expected Proposed drop node with Gate TargetNodeID=%s, got %+v", existing.NodeID, applied)
		}
		if len(res.CreatedEdges) != 1 || res.CreatedEdges[0].SourceNodeID != applied.Node.NodeID || res.CreatedEdges[0].TargetNodeID != existing.NodeID || res.CreatedEdges[0].EdgeType != decision.EdgeDependsOn {
			t.Fatalf("expected depends_on edge from Proposed drop node to original node, got %+v", res.CreatedEdges)
		}
		gv := res.OpenedGates[0]
		if gv.TargetAggregateID != string(existing.NodeID) || gv.TargetAggregateVersion != existing.AggregateVersion || gv.MinApprovers != 2 || !slices.Equal(gv.MandatoryRoles, []identity.Role{identity.RoleSeller}) {
			t.Fatalf("drop gate must bind to original node with dual-signoff policy, got %+v", gv)
		}
		if count, ok := gv.Bindings["affected_paying_customer_count"].(int); !ok || count != 42 {
			t.Fatalf("affected_paying_customer_count must be int 42, got %T (%v)", gv.Bindings["affected_paying_customer_count"], gv.Bindings["affected_paying_customer_count"])
		}
		if _, err := h.gateSvc.DecideGateTx(ctx, appgate.DecideGateCommand{BUID: "bu-alpha", GateDecisionID: gv.GateDecisionID, ExpectedVersion: 1, Decision: "approve", ApproverRole: "seller", MFAVerified: true, Principal: ownerSeller}); err == nil {
			t.Fatal("owner proposer must be rejected from self-approving drop_paying_customer (SoD)")
		}
		step1, err := h.gateSvc.DecideGateTx(ctx, appgate.DecideGateCommand{BUID: "bu-alpha", GateDecisionID: gv.GateDecisionID, ExpectedVersion: 1, Decision: "approve", ApproverRole: "bu_owner", MFAVerified: true, Principal: buOwner})
		if err != nil || step1.View.State != gate.StatePending {
			t.Fatalf("first bu_owner approval should stay pending: err=%v state=%s", err, step1.View.State)
		}
		step2, err := h.gateSvc.DecideGateTx(ctx, appgate.DecideGateCommand{BUID: "bu-alpha", GateDecisionID: gv.GateDecisionID, ExpectedVersion: step1.View.AggregateVersion, Decision: "approve", ApproverRole: "seller", MFAVerified: true, Principal: otherSeller})
		if err != nil || step2.View.State != gate.StateActive {
			t.Fatalf("second non-owner seller approval should activate gate: err=%v state=%s", err, step2.View.State)
		}
	})

	t.Run("drop_paying_customer bound to original node invalidates on drift when customer count or version changes", func(t *testing.T) {
		h := newApplyTestHarness()
		ownerSeller := makePrincipal("user-orig", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
		buOwner := makePrincipal("user-owner", []identity.Role{identity.RoleBUOwner}, []string{"grp-bu-alpha"})
		existing := seedNode(t, h, "user-orig", identity.RoleSeller, decision.NodePromise, "Legacy Plan", "42 paying", "grp-bu-alpha", 42, true)
		seedReadyPlan(t, h.store, "plan-drop-drift", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
			{ID: "d-drop", Title: "Drop Legacy", NodeType: decision.NodePromise, Summary: "Sunset", Operation: domain.OperationDrop, TargetNodeID: string(existing.NodeID), TargetVersion: int(existing.AggregateVersion), ActivePayingCustomers: 42},
		})
		res, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: ownerSeller, BUID: "bu-alpha", PlanID: "plan-drop-drift", ExpectedVersion: 3, DraftBindings: map[string][]gate.BindingEntry{"d-drop": dropBindings(42)}})
		if err != nil || len(res.OpenedGates) != 1 || res.AppliedNodes[0].Node.LifecycleState != decision.StateProposed || res.AppliedNodes[0].TargetNodeID != existing.NodeID || len(res.CreatedEdges) != 1 {
			t.Fatalf("ApplyPlan(drop-drift) failed: err=%v res=%+v", err, res)
		}
		updated := existing
		updated.ActivePayingCustomers, updated.AggregateVersion = 43, existing.AggregateVersion+1
		_ = h.store.UpsertNode(ctx, updated)
		decided, err := h.gateSvc.DecideGateTx(ctx, appgate.DecideGateCommand{BUID: "bu-alpha", GateDecisionID: res.OpenedGates[0].GateDecisionID, ExpectedVersion: 1, Decision: "approve", ApproverRole: "bu_owner", MFAVerified: true, Principal: buOwner})
		if err != nil || !decided.Drifted || decided.View.State != gate.StateExpired {
			t.Fatalf("expected drift invalidation (Drifted=true, State=expired) after A mutated to 43 customers, got err=%v drifted=%v state=%s", err, decided.Drifted, decided.View.State)
		}
	})

	t.Run("non-owner seller dropping paying node via plan fails closed with zero writes", func(t *testing.T) {
		h := newApplyTestHarness()
		nonOwnerSeller := makePrincipal("user-other-seller", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
		existing := seedNode(t, h, "user-orig", identity.RoleBuilder, decision.NodePromise, "Legacy Plan", "42 paying", "grp-bu-alpha", 42, true)
		seedReadyPlan(t, h.store, "plan-drop-nonowner", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
			{ID: "d-drop", Title: "Drop Legacy", NodeType: decision.NodePromise, Summary: "Sunset", Operation: domain.OperationDrop, TargetNodeID: string(existing.NodeID), TargetVersion: int(existing.AggregateVersion), ActivePayingCustomers: 42},
		})
		if _, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: nonOwnerSeller, BUID: "bu-alpha", PlanID: "plan-drop-nonowner", ExpectedVersion: 3, DraftBindings: map[string][]gate.BindingEntry{"d-drop": dropBindings(42)}}); err == nil {
			t.Fatal("expected fail-closed rejection when non-owner seller attempts paying node drop via plan")
		}
		pAfter, _ := h.store.GetByID(ctx, "bu-alpha", "plan-drop-nonowner")
		if len(h.store.nodes) != 1 || len(h.store.gates) != 0 || len(h.store.edges) != 0 || pAfter.Status != domain.StatusReady {
			t.Fatalf("non-owner drop rejection must leave zero writes and plan ready, got nodes=%d gates=%d edges=%d status=%s", len(h.store.nodes), len(h.store.gates), len(h.store.edges), pAfter.Status)
		}
	})
}

func TestApplyPlan_ExistingTargetTypeAndActiveIsolationRegressions(t *testing.T) {
	ctx := context.Background()

	t.Run("rejects draft NodeType mismatch against existing target with zero writes", func(t *testing.T) {
		h := newApplyTestHarness()
		builder := makePrincipal("usr-builder", []identity.Role{identity.RoleBuilder}, []string{"grp-bu-alpha"})
		existing := seedNode(t, h, "usr-orig", identity.RoleSeller, decision.NodePromise, "SLA Promise", "Original SLA", "grp-bu-alpha", 0, true)
		seedReadyPlan(t, h.store, "plan-mismatch", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
			{ID: "d-fake-spec", Title: "Spoofed Spec", NodeType: decision.NodeSpec, Summary: "Try Gate1", Operation: domain.OperationUpsert, TargetNodeID: string(existing.NodeID), TargetVersion: int(existing.AggregateVersion)},
		})
		if _, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: builder, BUID: "bu-alpha", PlanID: "plan-mismatch", ExpectedVersion: 3, DefaultBindings: gate1Bindings()}); err == nil {
			t.Fatal("expected TARGET_NODE_TYPE_MISMATCH error when draft NodeType != existing NodeType")
		}
		if len(h.store.nodes) != 1 || len(h.store.gates) != 0 {
			t.Fatalf("type mismatch must leave zero writes, got nodes=%d gates=%d", len(h.store.nodes), len(h.store.gates))
		}
	})

	t.Run("existing Active paying node updated with draft paying=0 uses max paying count and isolates as Proposed", func(t *testing.T) {
		h := newApplyTestHarness()
		seller := makePrincipal("usr-seller", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
		existing := seedNode(t, h, "usr-orig", identity.RoleSeller, decision.NodeFeature, "Billing Export", "Original paying feature", "grp-bu-alpha", 15, true)
		seedReadyPlan(t, h.store, "plan-downgrade", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
			{ID: "d-feat", Title: "Billing Export v2", NodeType: decision.NodeFeature, Summary: "Attempt zero paying", Operation: domain.OperationUpsert, TargetNodeID: string(existing.NodeID), TargetVersion: int(existing.AggregateVersion), ActivePayingCustomers: 0},
		})
		// Without promise_change bindings, must fail closed (cannot bypass gate as low-risk).
		if _, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: seller, BUID: "bu-alpha", PlanID: "plan-downgrade", ExpectedVersion: 3}); err == nil {
			t.Fatal("expected fail-closed missing bindings error; existing paying node cannot bypass gate")
		}
		res, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: seller, BUID: "bu-alpha", PlanID: "plan-downgrade", ExpectedVersion: 3, DraftBindings: map[string][]gate.BindingEntry{"d-feat": promiseBindings()}})
		if err != nil || len(res.OpenedGates) != 1 || res.OpenedGates[0].GateID != gate.GatePromiseChange {
			t.Fatalf("expected pending promise_change gate, got err=%v gates=%+v", err, res.OpenedGates)
		}
		origAfter, _ := h.store.GetNode(ctx, "bu-alpha", existing.NodeID)
		if origAfter.Title != "Billing Export" || origAfter.Summary != "Original paying feature" || origAfter.ActivePayingCustomers != 15 || origAfter.LifecycleState != decision.StateActive {
			t.Fatalf("original Active node must remain completely unchanged before approval: %+v", origAfter)
		}
		prop := res.AppliedNodes[0].Node
		if prop.NodeID == existing.NodeID || prop.LifecycleState != decision.StateProposed || prop.ActivePayingCustomers != 15 || res.OpenedGates[0].State != gate.StatePending {
			t.Fatalf("expected isolated Proposed node (paying=15) and pending gate, got node=%+v gate=%+v", prop, res.OpenedGates[0])
		}
	})

	t.Run("existing Active low-risk node promoted to paying > 0 isolates change as Proposed without mutating Active node", func(t *testing.T) {
		h := newApplyTestHarness()
		seller := makePrincipal("usr-seller", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
		existing := seedNode(t, h, "usr-orig", identity.RoleSeller, decision.NodeFeature, "Free Feature", "Zero paying", "grp-bu-alpha", 0, true)
		seedReadyPlan(t, h.store, "plan-promote", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
			{ID: "d-promote", Title: "Paid Feature", NodeType: decision.NodeFeature, Summary: "Now 8 paying customers", Operation: domain.OperationUpsert, TargetNodeID: string(existing.NodeID), TargetVersion: int(existing.AggregateVersion), ActivePayingCustomers: 8},
		})
		res, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: seller, BUID: "bu-alpha", PlanID: "plan-promote", ExpectedVersion: 3, DraftBindings: map[string][]gate.BindingEntry{"d-promote": promiseBindings()}})
		if err != nil || len(res.OpenedGates) != 1 || res.OpenedGates[0].State != gate.StatePending {
			t.Fatalf("expected pending promise_change gate on promoted Active node, err=%v gates=%+v", err, res.OpenedGates)
		}
		origAfter, _ := h.store.GetNode(ctx, "bu-alpha", existing.NodeID)
		if origAfter.Title != "Free Feature" || origAfter.Summary != "Zero paying" || origAfter.ActivePayingCustomers != 0 || origAfter.LifecycleState != decision.StateActive {
			t.Fatalf("original Active node must not be mutated before sign-off: %+v", origAfter)
		}
		if res.AppliedNodes[0].Node.LifecycleState != decision.StateProposed || res.AppliedNodes[0].Node.NodeID == existing.NodeID || len(res.CreatedEdges) != 1 {
			t.Fatalf("expected new Proposed node + depends_on edge, got node=%+v edges=%+v", res.AppliedNodes[0].Node, res.CreatedEdges)
		}
	})
}

func TestApplyPlan_TargetAndEdgeGroupACLForbiddenZeroWrites(t *testing.T) {
	ctx := context.Background()

	t.Run("valid plan referencing unauthorized group TargetNodeID fails closed with zero writes", func(t *testing.T) {
		h := newApplyTestHarness()
		seller := makePrincipal("usr-seller", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
		secretNode := seedNode(t, h, "usr-exec", identity.RoleBUOwner, decision.NodeFeature, "Secret Target", "Restricted", "grp-exec-secret", 0, true)
		seedReadyPlan(t, h.store, "plan-acl-target", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
			{ID: "d-ok", Title: "Normal Node", NodeType: decision.NodeFeature, Summary: "Should roll back", Operation: domain.OperationUpsert},
			{ID: "d-bad", Title: "Hijack Secret", NodeType: decision.NodeFeature, Summary: "Unauthorized", Operation: domain.OperationUpsert, TargetNodeID: string(secretNode.NodeID), TargetVersion: int(secretNode.AggregateVersion)},
		})
		_, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: seller, BUID: "bu-alpha", PlanID: "plan-acl-target", ExpectedVersion: 3})
		if errorsx.CodeOf(err) != errorsx.CodeForbidden {
			t.Fatalf("expected CodeForbidden on unauthorized target node, got %v (code=%v)", err, errorsx.CodeOf(err))
		}
		if len(h.store.nodes) != 1 || len(h.store.edges) != 0 || len(h.store.gates) != 0 {
			t.Fatalf("expected zero writes on ACL failure, got nodes=%d edges=%d gates=%d", len(h.store.nodes), len(h.store.edges), len(h.store.gates))
		}
	})

	t.Run("valid plan referencing unauthorized group external ImpactEdge endpoint fails closed with zero writes", func(t *testing.T) {
		h := newApplyTestHarness()
		seller := makePrincipal("usr-seller", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
		secretNode := seedNode(t, h, "usr-exec", identity.RoleBUOwner, decision.NodeFeature, "Secret Endpoint", "Restricted", "grp-exec-secret", 0, true)
		seedReadyPlan(t, h.store, "plan-acl-edge", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
			{ID: "d-new", Title: "Public Feature", NodeType: decision.NodeFeature, Summary: "Links to secret", Operation: domain.OperationUpsert, ImpactEdges: []domain.DraftEdge{{TargetNodeID: string(secretNode.NodeID), EdgeType: decision.EdgeSupports}}},
		})
		_, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: seller, BUID: "bu-alpha", PlanID: "plan-acl-edge", ExpectedVersion: 3})
		if errorsx.CodeOf(err) != errorsx.CodeForbidden {
			t.Fatalf("expected CodeForbidden on unauthorized external edge endpoint, got %v (code=%v)", err, errorsx.CodeOf(err))
		}
		if len(h.store.nodes) != 1 || len(h.store.edges) != 0 || len(h.store.gates) != 0 {
			t.Fatalf("expected zero writes on edge ACL failure, got nodes=%d edges=%d gates=%d", len(h.store.nodes), len(h.store.edges), len(h.store.gates))
		}
	})
}

func TestApplyPlan_LowRiskDirectConfirm(t *testing.T) {
	ctx := context.Background()
	h := newApplyTestHarness()
	seller := makePrincipal("usr-seller", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
	seedReadyPlan(t, h.store, "plan-low", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
		{ID: "d-feat", Title: "Dark Mode Toggle", NodeType: decision.NodeFeature, Summary: "Add dark mode", Operation: domain.OperationUpsert},
	})
	res, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: seller, BUID: "bu-alpha", PlanID: "plan-low", ExpectedVersion: 3})
	if err != nil || len(res.OpenedGates) != 0 || !res.AppliedNodes[0].LowRiskConfirmed || res.AppliedNodes[0].Node.LifecycleState != decision.StateActive || res.Plan.Status != domain.StatusApplied || res.Plan.Version != 4 {
		t.Fatalf("low-risk direct confirm failed: err=%v res=%+v", err, res)
	}
}

func TestApplyPlan_RestrictedGroupPublishForbidden(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name         string
		visGroup     string
		sourceGroups []string
	}{
		{name: "restricted visibility_group", visGroup: "grp-exec-secret", sourceGroups: []string{"grp-bu-alpha"}},
		{name: "restricted source_group", visGroup: "grp-bu-alpha", sourceGroups: []string{"grp-bu-alpha", "grp-exec-secret"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newApplyTestHarness()
			seller := makePrincipal("usr-seller", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha", "grp-exec-secret"})
			seedReadyPlan(t, h.store, "plan-secret", tc.visGroup, tc.sourceGroups, []domain.NodeDraft{
				{ID: "d-feat", Title: "Secret Feature", NodeType: decision.NodeFeature, Summary: "Confidential", Operation: domain.OperationUpsert},
			})
			_, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: seller, BUID: "bu-alpha", PlanID: "plan-secret", ExpectedVersion: 3})
			if !errors.Is(err, domain.ErrRestrictedGroupPublishForbidden) || errorsx.CodeOf(err) != errorsx.CodeForbidden {
				t.Fatalf("expected 403 ErrRestrictedGroupPublishForbidden, got %v (code=%v)", err, errorsx.CodeOf(err))
			}
			if len(h.store.nodes) != 0 || len(h.store.gates) != 0 || len(h.store.edges) != 0 {
				t.Fatalf("restricted publish must write zero nodes/gates/edges, got %d/%d/%d", len(h.store.nodes), len(h.store.gates), len(h.store.edges))
			}
		})
	}
}

func TestApplyPlan_MissingBindingFailClosedAndAtomicRollback(t *testing.T) {
	ctx := context.Background()

	t.Run("missing binding on second draft rolls back first node and retry succeeds cleanly", func(t *testing.T) {
		h := newApplyTestHarness()
		seller := makePrincipal("usr-seller", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
		seedReadyPlan(t, h.store, "plan-multi", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
			{ID: "d-low", Title: "Low Risk Note", NodeType: decision.NodeFeature, Summary: "Low risk", Operation: domain.OperationUpsert},
			{ID: "d-spec", Title: "API Spec", NodeType: decision.NodeSpec, Summary: "High risk spec", Operation: domain.OperationUpsert, ImpactEdges: []domain.DraftEdge{{TargetNodeID: "d-low", EdgeType: decision.EdgeSupports}}},
		})
		if _, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{
			Principal: seller, BUID: "bu-alpha", PlanID: "plan-multi", ExpectedVersion: 3,
			DraftBindings: map[string][]gate.BindingEntry{"d-spec": {{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: "sha256:s1"}}},
		}); err == nil {
			t.Fatal("expected fail-closed error when base_commit binding is missing")
		}
		if len(h.store.nodes) != 0 || len(h.store.gates) != 0 || len(h.store.edges) != 0 {
			t.Fatalf("expected full rollback (0/0/0), got %d/%d/%d", len(h.store.nodes), len(h.store.gates), len(h.store.edges))
		}
		res, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{
			Principal: seller, BUID: "bu-alpha", PlanID: "plan-multi", ExpectedVersion: 3,
			DraftBindings: map[string][]gate.BindingEntry{"d-spec": gate1Bindings()},
		})
		if err != nil || len(h.store.nodes) != 2 || len(h.store.gates) != 1 || len(h.store.edges) != 1 || len(res.CreatedEdges) != 1 {
			t.Fatalf("retry failed or wrong counts: err=%v nodes=%d gates=%d edges=%d", err, len(h.store.nodes), len(h.store.gates), len(h.store.edges))
		}
	})

	t.Run("mid-flight persistence failure rolls back entire transaction and retry has zero duplicates", func(t *testing.T) {
		h := newApplyTestHarness()
		seller := makePrincipal("usr-seller", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
		seedReadyPlan(t, h.store, "plan-midfail", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
			{ID: "d-1", Title: "Node 1", NodeType: decision.NodeSpec, Summary: "Spec 1", Operation: domain.OperationUpsert},
			{ID: "d-2", Title: "Node 2", NodeType: decision.NodeAPI, Summary: "API 2", Operation: domain.OperationUpsert},
		})
		h.store.failOnUpsertGateCall = 2
		if _, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: seller, BUID: "bu-alpha", PlanID: "plan-midfail", ExpectedVersion: 3, DefaultBindings: gate1Bindings()}); err == nil {
			t.Fatal("expected injected mid-flight gate failure")
		}
		if len(h.store.nodes) != 0 || len(h.store.gates) != 0 || len(h.store.events) != 0 {
			t.Fatalf("mid-flight failure must roll back all writes, got %d/%d/%d", len(h.store.nodes), len(h.store.gates), len(h.store.events))
		}
		h.store.failOnUpsertGateCall = 0
		res, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: seller, BUID: "bu-alpha", PlanID: "plan-midfail", ExpectedVersion: 3, DefaultBindings: gate1Bindings()})
		if err != nil || len(h.store.nodes) != 2 || len(h.store.gates) != 2 || res.Plan.Status != domain.StatusApplied {
			t.Fatalf("retry after rollback failed: err=%v nodes=%d gates=%d status=%s", err, len(h.store.nodes), len(h.store.gates), res.Plan.Status)
		}
	})
}

func TestApplyPlan_TargetVersionDriftConflictRollsBack(t *testing.T) {
	ctx := context.Background()
	h := newApplyTestHarness()
	seller := makePrincipal("usr-seller", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
	actor, _ := identity.NewActor(seller.UserID, identity.RoleSeller, identity.ViaWeb, "")

	existing := seedNode(t, h, seller.UserID, identity.RoleSeller, decision.NodeFeature, "Initial", "v1", "grp-bu-alpha", 0, false)
	newSummary := "v2 changed concurrently"
	if _, err := h.decisionSvc.ReviseNodeTx(ctx, appdecision.ReviseNodeCommand{
		BUID: "bu-alpha", NodeID: existing.NodeID, ExpectedVersion: 1, Summary: &newSummary, Actor: actor,
	}); err != nil {
		t.Fatalf("revise existing node failed: %v", err)
	}
	seedReadyPlan(t, h.store, "plan-drift", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
		{ID: "d-new", Title: "Brand New", NodeType: decision.NodeFeature, Summary: "New node before drift", Operation: domain.OperationUpsert},
		{ID: "d-stale", Title: "Updated", NodeType: decision.NodeFeature, Summary: "Based on stale v1", Operation: domain.OperationUpsert, TargetNodeID: string(existing.NodeID), TargetVersion: 1},
	})
	if _, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: seller, BUID: "bu-alpha", PlanID: "plan-drift", ExpectedVersion: 3}); errorsx.CodeOf(err) != errorsx.CodeConflict {
		t.Fatalf("expected CodeConflict (409) on target node drift, got %v (code=%v)", err, errorsx.CodeOf(err))
	}
	if len(h.store.nodes) != 1 {
		t.Fatalf("first new node must be rolled back on drift conflict, got %d nodes", len(h.store.nodes))
	}
	pAfter, err := h.store.GetByID(ctx, "bu-alpha", "plan-drift")
	if err != nil || pAfter.Status != domain.StatusReady {
		t.Fatalf("plan must remain ready after drift conflict rollback, got err=%v status=%s", err, pAfter.Status)
	}
}

func TestApplyPlan_PreCommitConcurrentTargetDriftConflictRollsBack(t *testing.T) {
	ctx := context.Background()
	h := newApplyTestHarness()
	seller := makePrincipal("usr-orig", []identity.Role{identity.RoleSeller}, []string{"grp-bu-alpha"})
	existing := seedNode(t, h, "usr-orig", identity.RoleSeller, decision.NodePromise, "SLA Promise", "v1 42 paying", "grp-bu-alpha", 42, true)
	seedReadyPlan(t, h.store, "plan-race", "grp-bu-alpha", []string{"grp-bu-alpha"}, []domain.NodeDraft{
		{ID: "d-upd", Title: "SLA Promise v2", NodeType: decision.NodePromise, Summary: "Update SLA", Operation: domain.OperationUpsert, TargetNodeID: string(existing.NodeID), TargetVersion: int(existing.AggregateVersion), ActivePayingCustomers: 42},
	})
	h.store.onUpdatePlan = func() {
		h.store.mu.Lock()
		n := h.store.nodes[existing.NodeID]
		n.AggregateVersion, n.ActivePayingCustomers = n.AggregateVersion+1, 50
		h.store.nodes[existing.NodeID] = n
		h.store.mu.Unlock()
	}
	if _, err := h.applySvc.ApplyPlan(ctx, ApplyPlanCommand{Principal: seller, BUID: "bu-alpha", PlanID: "plan-race", ExpectedVersion: 3, DraftBindings: map[string][]gate.BindingEntry{"d-upd": promiseBindings()}}); errorsx.CodeOf(err) != errorsx.CodeConflict {
		t.Fatalf("expected CodeConflict (409) on pre-commit concurrent target drift, got %v (code=%v)", err, errorsx.CodeOf(err))
	}
	pAfter, _ := h.store.GetByID(ctx, "bu-alpha", "plan-race")
	if len(h.store.nodes) != 1 || len(h.store.edges) != 0 || len(h.store.gates) != 0 || pAfter.Status != domain.StatusReady {
		t.Fatalf("pre-commit drift conflict must roll back entire tx, got nodes=%d edges=%d gates=%d status=%s", len(h.store.nodes), len(h.store.edges), len(h.store.gates), pAfter.Status)
	}
}
