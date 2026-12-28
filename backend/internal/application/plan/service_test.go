package plan_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	adapterai "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/planai"
	appplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planai"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

type memPlanRepo struct {
	mu    sync.Mutex
	plans map[string]*domain.Plan
}

func newMemPlanRepo() *memPlanRepo {
	return &memPlanRepo{plans: make(map[string]*domain.Plan)}
}

func clonePlanForMem(p *domain.Plan) *domain.Plan {
	return domain.RehydratePlan(domain.RehydratePlanParams{
		ID: p.ID, BUID: p.BUID, Title: p.Title, Goal: p.Goal,
		Status: p.Status, Layer: p.Layer, VisibilityGroup: p.VisibilityGroup,
		SourceGroups: p.SourceGroups, Version: p.Version,
		CreatedBy: p.CreatedBy, UpdatedBy: p.UpdatedBy,
		SourceFeedbackID: p.SourceFeedbackID, Questions: p.Questions,
		Answers: p.Answers, NodeDrafts: p.NodeDrafts,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	})
}

func (r *memPlanRepo) Create(_ context.Context, p *domain.Plan) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plans[p.ID] = clonePlanForMem(p)
	return nil
}

func (r *memPlanRepo) GetByID(_ context.Context, buID, planID string) (*domain.Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.plans[planID]
	if !ok || p.BUID != buID {
		return nil, planstore.ErrNotFound
	}
	return clonePlanForMem(p), nil
}

func (r *memPlanRepo) ListByBU(_ context.Context, buID string) ([]*domain.Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*domain.Plan
	for _, p := range r.plans {
		if p.BUID == buID {
			out = append(out, clonePlanForMem(p))
		}
	}
	return out, nil
}

func (r *memPlanRepo) UpdateWithVersion(_ context.Context, p *domain.Plan, expectedVersion int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur, ok := r.plans[p.ID]
	if !ok || cur.BUID != p.BUID {
		return planstore.ErrNotFound
	}
	if cur.Version != expectedVersion {
		return &planstore.VersionConflictError{PlanID: p.ID, ExpectedVersion: expectedVersion, CurrentVersion: cur.Version}
	}
	r.plans[p.ID] = clonePlanForMem(p)
	return nil
}

func (r *memPlanRepo) ListPendingQuestions(_ context.Context, buID string) ([]planstore.PendingQuestionItem, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []planstore.PendingQuestionItem
	for _, p := range r.plans {
		if p.BUID != buID || p.Status != domain.StatusClarifying {
			continue
		}
		for _, q := range p.Questions {
			if q.Status == domain.QuestionPending {
				out = append(out, planstore.PendingQuestionItem{
					PlanID: p.ID, BUID: p.BUID, PlanTitle: p.Title,
					PlanStatus: p.Status, PlanLayer: p.Layer,
					VisibilityGroup: p.VisibilityGroup, SourceGroups: slices.Clone(p.SourceGroups),
					Question: q,
				})
			}
		}
	}
	return out, nil
}

type memSnapshotReader struct {
	buVis map[string]string
	nodes map[string][]planstore.DecisionNodeSnapshot
	edges map[string][]decision.ImpactEdge
}

func (s *memSnapshotReader) GetBusinessUnitVisibilityGroup(_ context.Context, buID string) (string, error) {
	v, ok := s.buVis[buID]
	if !ok {
		return "", planstore.ErrNotFound
	}
	return v, nil
}

func (s *memSnapshotReader) ListDecisionNodes(_ context.Context, buID string) ([]planstore.DecisionNodeSnapshot, error) {
	return slices.Clone(s.nodes[buID]), nil
}

func (s *memSnapshotReader) ListImpactEdges(_ context.Context, buID string) ([]decision.ImpactEdge, error) {
	return slices.Clone(s.edges[buID]), nil
}

type stubKnowledgeIndex struct {
	chunks []collab.KnowledgeChunk
}

func (idx *stubKnowledgeIndex) SearchPermitted(_ context.Context, scope collab.ACLScope, _ string, _ int) ([]collab.KnowledgeChunk, error) {
	var out []collab.KnowledgeChunk
	for _, c := range idx.chunks {
		if collab.ChunkAllowedByScope(c, scope) {
			out = append(out, c)
		}
	}
	return out, nil
}

type stubConsultantFunc func(ctx context.Context, req planai.GenerateRequest) (planai.GenerateResult, error)

func (f stubConsultantFunc) Generate(ctx context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
	return f(ctx, req)
}

func buildTestEnv(t *testing.T, customConsultant planai.Consultant) (*appplan.Service, *memPlanRepo, *memSnapshotReader, *stubKnowledgeIndex) {
	t.Helper()
	repo := newMemPlanRepo()
	snaps := &memSnapshotReader{
		buVis: map[string]string{"bu-alpha": "grp-alpha-core", "bu-beta": "grp-beta-core"},
		nodes: map[string][]planstore.DecisionNodeSnapshot{
			"bu-alpha": {
				{
					NodeID: "node-alpha-promise", BUID: "bu-alpha", NodeType: decision.NodePromise,
					LifecycleState: decision.StateActive, Version: 2, Title: "Current SLA",
					Summary: "99.9% SLA", VisibilityGroup: "grp-alpha-core", ActivePayingCustomers: 5,
				},
				{
					NodeID: "node-alpha-spec", BUID: "bu-alpha", NodeType: decision.NodeSpec,
					LifecycleState: decision.StateActive, Version: 1, Title: "API Spec v1",
					Summary: "Implements SLA", VisibilityGroup: "grp-alpha-core",
				},
				{
					NodeID: "node-exec-secret-spec", BUID: "bu-alpha", NodeType: decision.NodeSpec,
					LifecycleState: decision.StateActive, Version: 1, Title: "Exec Secret Spec",
					Summary: "Restricted downstream spec", VisibilityGroup: "grp-exec",
				},
			},
			"bu-beta": {
				{
					NodeID: "node-beta-secret", BUID: "bu-beta", NodeType: decision.NodePromise,
					LifecycleState: decision.StateActive, Version: 1, Title: "Beta Secret",
					Summary: "Beta only", VisibilityGroup: "grp-beta-core",
				},
			},
		},
		edges: map[string][]decision.ImpactEdge{
			"bu-alpha": {
				{
					ID: "edge-impl", BUID: "bu-alpha",
					SourceNodeID: "node-alpha-spec", TargetNodeID: "node-alpha-promise",
					EdgeType: decision.EdgeImplements, IsActive: true, UpdatedAt: time.Now().UTC(),
				},
				{
					ID: "edge-exec-impl", BUID: "bu-alpha",
					SourceNodeID: "node-exec-secret-spec", TargetNodeID: "node-alpha-promise",
					EdgeType: decision.EdgeImplements, IsActive: true, UpdatedAt: time.Now().UTC(),
				},
			},
		},
	}
	idx := &stubKnowledgeIndex{
		chunks: []collab.KnowledgeChunk{
			{NodeID: "node-alpha-promise", BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core", Title: "Current SLA"},
			{NodeID: "node-alpha-exec", BUID: "bu-alpha", VisibilityGroup: "grp-exec", Title: "Exec Pricing Plan"},
			{NodeID: "node-beta-secret", BUID: "bu-beta", VisibilityGroup: "grp-beta-core", Title: "Beta Secret"},
		},
	}
	reg := adapterai.NewRegistry()
	if customConsultant != nil {
		_ = reg.Register("mock", customConsultant)
	} else {
		_ = reg.Register("mock", adapterai.NewMockConsultant(""))
	}
	svc := appplan.NewService(nil, repo, snaps, idx, reg, "mock", idgen.UUIDv4())
	return svc, repo, snaps, idx
}

func TestService_ThreeTierInterview_MultiSelectOtherHandoff_And_GroupACL(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _ := buildTestEnv(t, nil)

	sellerWithExec := identity.Principal{UserID: "usr-seller", Roles: []identity.Role{identity.RoleSeller}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core", "grp-exec"}}
	ownerWithExec := identity.Principal{UserID: "usr-owner", Roles: []identity.Role{identity.RoleBUOwner}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core", "grp-exec"}}
	builderWithExec := identity.Principal{UserID: "usr-builder", Roles: []identity.Role{identity.RoleBuilder}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core", "grp-exec"}}
	coreOnlyUser := identity.Principal{UserID: "usr-core-only", Roles: []identity.Role{identity.RoleBuilder}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}

	p, err := svc.CreatePlan(ctx, appplan.CreatePlanCommand{
		Principal: sellerWithExec,
		PlanID:    "plan-e2e-1",
		BUID:      "bu-alpha",
		Title:     "Q1 Enterprise SLA",
		Goal:      "Align business promise and technical spec",
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	if p.Layer != domain.LayerBusiness || p.Status != domain.StatusClarifying {
		t.Fatalf("unexpected initial plan state: %s/%s", p.Status, p.Layer)
	}
	if !slices.Contains(p.SourceGroups, "grp-exec") {
		t.Fatalf("expected source_groups to accumulate grp-exec from retrieved context, got %v", p.SourceGroups)
	}

	// Core-only user cannot read, list, see pending questions, answer, or preview impact
	if _, err := svc.GetPlan(ctx, coreOnlyUser, "bu-alpha", p.ID); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("GetPlan coreOnlyUser err = %v, want Forbidden", err)
	}
	if listed, err := svc.ListPlans(ctx, coreOnlyUser, "bu-alpha"); err != nil || len(listed) != 0 {
		t.Fatalf("ListPlans coreOnlyUser = (%d, %v), want (0, nil)", len(listed), err)
	}
	if pending, err := svc.ListPendingQuestions(ctx, coreOnlyUser, "bu-alpha", ""); err != nil || len(pending) != 0 {
		t.Fatalf("ListPendingQuestions coreOnlyUser = (%d, %v), want (0, nil)", len(pending), err)
	}
	if _, err := svc.PreviewImpact(ctx, coreOnlyUser, "bu-alpha", p.ID); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("PreviewImpact coreOnlyUser err = %v, want Forbidden", err)
	}

	// Business -> Product via multi-select + Other
	p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal:       sellerWithExec,
		BUID:            "bu-alpha",
		PlanID:          p.ID,
		QuestionID:      "plan-e2e-1-q-biz-1",
		SelectedOptions: []string{"smb", "ent"},
		OtherText:       "Custom strategic SLA",
		AnsweredRole:    "seller",
	})
	if err != nil {
		t.Fatalf("AnswerQuestion business: %v", err)
	}
	if p.Layer != domain.LayerProduct || p.Status != domain.StatusClarifying {
		t.Fatalf("after business answer: status=%s layer=%s, want clarifying/product", p.Status, p.Layer)
	}

	// Revoking grp-exec mid-interview immediately blocks AnswerQuestion without mutating Plan
	revokedCreator := sellerWithExec
	revokedCreator.Groups = []string{"grp-alpha-core"}
	verBeforeRevokedAnswer, statusBeforeRevokedAnswer := p.Version, p.Status
	if _, err := svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: revokedCreator, BUID: "bu-alpha", PlanID: p.ID,
		QuestionID: "plan-e2e-1-q-prod-1", SelectedOptions: []string{"canary"},
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("AnswerQuestion after revocation err = %v, want Forbidden", err)
	}
	if checkP, err := svc.GetPlan(ctx, ownerWithExec, "bu-alpha", p.ID); err != nil || checkP.Version != verBeforeRevokedAnswer || checkP.Status != statusBeforeRevokedAnswer {
		t.Fatalf("revoked AnswerQuestion mutated plan: ver=%d/%d status=%s/%s err=%v", checkP.Version, verBeforeRevokedAnswer, checkP.Status, statusBeforeRevokedAnswer, err)
	}

	// Product -> Technical via cross-role handoff (bu_owner)
	p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal:       ownerWithExec,
		BUID:            "bu-alpha",
		PlanID:          p.ID,
		QuestionID:      "plan-e2e-1-q-prod-1",
		SelectedOptions: []string{"canary", "runbook"},
		AnsweredRole:    "bu_owner",
	})
	if err != nil {
		t.Fatalf("AnswerQuestion product: %v", err)
	}
	if p.Layer != domain.LayerTechnical || p.Status != domain.StatusClarifying {
		t.Fatalf("after product answer: status=%s layer=%s, want clarifying/technical", p.Status, p.Layer)
	}

	// Technical -> Ready via cross-role handoff (builder)
	p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal:    builderWithExec,
		BUID:         "bu-alpha",
		PlanID:       p.ID,
		QuestionID:   "plan-e2e-1-q-tech-1",
		OtherText:    "Versioned REST endpoint and schema migration",
		AnsweredRole: "builder",
	})
	if err != nil {
		t.Fatalf("AnswerQuestion technical: %v", err)
	}
	if p.Status != domain.StatusReady || len(p.NodeDrafts) < 3 {
		t.Fatalf("after technical answer: status=%s drafts=%d", p.Status, len(p.NodeDrafts))
	}

	// Revoking grp-exec from creator immediately blocks replay GetPlan & AnswerQuestion on Ready plan
	if _, err := svc.GetPlan(ctx, revokedCreator, "bu-alpha", p.ID); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("GetPlan after revocation err = %v, want Forbidden", err)
	}
	if _, err := svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: revokedCreator, BUID: "bu-alpha", PlanID: p.ID,
		QuestionID: "plan-e2e-1-q-tech-2", SelectedOptions: []string{"contract_test"},
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("AnswerQuestion on Ready plan after revocation err = %v, want Forbidden", err)
	}
	if checkP, err := svc.GetPlan(ctx, builderWithExec, "bu-alpha", p.ID); err != nil || checkP.Version != p.Version || checkP.Status != domain.StatusReady {
		t.Fatalf("revoked AnswerQuestion mutated Ready plan: ver=%d/%d status=%s err=%v", checkP.Version, p.Version, checkP.Status, err)
	}

	// PreviewImpact succeeds for authorized caller
	preview, err := svc.PreviewImpact(ctx, builderWithExec, "bu-alpha", p.ID)
	if err != nil {
		t.Fatalf("PreviewImpact: %v", err)
	}
	if preview.Summary.New == 0 || len(preview.Edges) == 0 {
		t.Fatalf("expected non-empty New nodes and ImpactEdges in preview: %+v", preview)
	}
	assertPreviewEdgeEndpointsPresent(t, preview)
}

func TestService_PreviewImpact_NewStaleUnchanged_And_CrossBUFailClosed(t *testing.T) {
	ctx := context.Background()
	svc, repo, snaps, _ := buildTestEnv(t, nil)
	caller := identity.Principal{UserID: "usr-owner", Roles: []identity.Role{identity.RoleBUOwner}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}
	now := time.Now().UTC()
	p, err := domain.NewPlan(domain.NewPlanParams{ID: "plan-impact-1", BUID: "bu-alpha", Title: "Impact Graph Check", VisibilityGroup: "grp-alpha-core", CallerGroups: []string{"grp-alpha-core"}, CreatedBy: caller.UserID, Now: now})
	if err != nil {
		t.Fatalf("NewPlan: %v", err)
	}
	// 1. Modified existing promise (Stale) -> propagates Stale to node-alpha-spec via edge-impl!
	// 2. Brand new feature (New)
	// 3. Also test unchanged existing node when not upstream-impacted
	if err := p.SetNodeDrafts([]domain.NodeDraft{
		{
			ID: "d-stale", Title: "Current SLA v2", NodeType: decision.NodePromise,
			Summary: "99.99% SLA", Operation: domain.OperationUpsert,
			TargetNodeID: "node-alpha-promise", TargetVersion: 2, ActivePayingCustomers: 5,
		},
		{
			ID: "d-new", Title: "Status Dashboard", NodeType: decision.NodeFeature,
			Summary: "Live uptime view", Operation: domain.OperationUpsert,
			ImpactEdges: []domain.DraftEdge{{TargetNodeID: "node-alpha-promise", EdgeType: decision.EdgeSupports}},
		},
	}, caller.UserID, now); err != nil {
		t.Fatalf("SetNodeDrafts: %v", err)
	}
	if err := repo.Create(ctx, p); err != nil {
		t.Fatalf("repo.Create: %v", err)
	}

	preview, err := svc.PreviewImpact(ctx, caller, "bu-alpha", p.ID)
	if err != nil {
		t.Fatalf("PreviewImpact: %v", err)
	}
	assertPreviewEdgeEndpointsPresent(t, preview)
	if preview.Summary.New != 1 || preview.Summary.Stale != 2 || preview.Summary.Unchanged != 0 {
		t.Fatalf("unexpected impact summary %+v, nodes=%+v", preview.Summary, preview.Nodes)
	}
	for _, n := range preview.Nodes {
		if n.NodeID == "node-exec-secret-spec" {
			t.Fatalf("restricted downstream node leaked into preview.Nodes: %+v", n)
		}
	}
	for _, e := range preview.Edges {
		if e.SourceNodeID == "node-exec-secret-spec" || e.TargetNodeID == "node-exec-secret-spec" {
			t.Fatalf("restricted downstream edge leaked into preview.Edges: %+v", e)
		}
	}

	// Now replace drafts with an exact-match Unchanged draft
	unchangedDraft := domain.NodeDraft{
		ID: "d-unchanged", Title: "API Spec v1", NodeType: decision.NodeSpec,
		Summary: "Implements SLA", Operation: domain.OperationUpsert,
		TargetNodeID: "node-alpha-spec", TargetVersion: 1,
	}
	if err := p.SetNodeDrafts([]domain.NodeDraft{unchangedDraft}, caller.UserID, now); err != nil {
		t.Fatalf("SetNodeDrafts unchanged: %v", err)
	}
	_ = repo.UpdateWithVersion(ctx, p, p.Version-1)
	previewUnchanged, err := svc.PreviewImpact(ctx, caller, "bu-alpha", p.ID)
	if err != nil {
		t.Fatalf("PreviewImpact unchanged: %v", err)
	}
	assertPreviewEdgeEndpointsPresent(t, previewUnchanged)
	if previewUnchanged.Summary.Unchanged != 1 || previewUnchanged.Summary.Stale != 0 || previewUnchanged.Summary.New != 0 {
		t.Fatalf("unexpected unchanged summary: %+v", previewUnchanged.Summary)
	}

	// Sibling draft referencing an existing-node draft's DraftID must resolve edge endpoint to TargetNodeID
	siblingNewDraft := domain.NodeDraft{
		ID: "d-new", Title: "Sibling Feature", NodeType: decision.NodeFeature,
		Summary: "Implements existing spec draft", Operation: domain.OperationUpsert,
		ImpactEdges: []domain.DraftEdge{{TargetNodeID: "d-unchanged", EdgeType: decision.EdgeImplements}},
	}
	if err := p.SetNodeDrafts([]domain.NodeDraft{unchangedDraft, siblingNewDraft}, caller.UserID, now); err != nil {
		t.Fatalf("SetNodeDrafts sibling draft ref: %v", err)
	}
	_ = repo.UpdateWithVersion(ctx, p, p.Version-1)
	previewSiblingRef, err := svc.PreviewImpact(ctx, caller, "bu-alpha", p.ID)
	if err != nil {
		t.Fatalf("PreviewImpact sibling draft ref: %v", err)
	}
	assertPreviewEdgeEndpointsPresent(t, previewSiblingRef)
	expectedEdge := domain.ImpactPreviewEdge{SourceNodeID: "d-new", TargetNodeID: "node-alpha-spec", EdgeType: decision.EdgeImplements, Classification: domain.ImpactNew}
	if !slices.Contains(previewSiblingRef.Edges, expectedEdge) {
		t.Fatalf("expected resolved edge %+v, got %+v", expectedEdge, previewSiblingRef.Edges)
	}
	for _, e := range previewSiblingRef.Edges {
		if e.SourceNodeID == "d-unchanged" || e.TargetNodeID == "d-unchanged" {
			t.Fatalf("dangling draft ID endpoint leaked in preview edges: %+v", e)
		}
	}

	// New draft directly referencing an existing readable node must include that node as Unchanged
	_ = p.SetNodeDrafts([]domain.NodeDraft{{ID: "d-new-ref", Title: "Direct Ref Feature", NodeType: decision.NodeFeature, Summary: "Supports SLA", Operation: domain.OperationUpsert, ImpactEdges: []domain.DraftEdge{{TargetNodeID: "node-alpha-promise", EdgeType: decision.EdgeSupports}}}}, caller.UserID, now)
	_ = repo.UpdateWithVersion(ctx, p, p.Version-1)
	previewDirectRef, err := svc.PreviewImpact(ctx, caller, "bu-alpha", p.ID)
	if err != nil || previewDirectRef.Summary.New != 1 || previewDirectRef.Summary.Unchanged != 1 {
		t.Fatalf("PreviewImpact direct ref: preview=%+v err=%v", previewDirectRef, err)
	}
	assertPreviewEdgeEndpointsPresent(t, previewDirectRef)

	// New draft directly referencing existing stale/likely_overturned nodes must classify them as Stale
	snaps.nodes["bu-alpha"] = append(snaps.nodes["bu-alpha"],
		planstore.DecisionNodeSnapshot{NodeID: "node-alpha-stale", BUID: "bu-alpha", NodeType: decision.NodeSpec, LifecycleState: decision.StateStale, Version: 1, Title: "Stale Spec", Summary: "Old", VisibilityGroup: "grp-alpha-core"},
		planstore.DecisionNodeSnapshot{NodeID: "node-alpha-overturned", BUID: "bu-alpha", NodeType: decision.NodeSpec, LifecycleState: decision.StateLikelyOverturned, Version: 1, Title: "Overturned Spec", Summary: "Bad", VisibilityGroup: "grp-alpha-core"},
	)
	_ = p.SetNodeDrafts([]domain.NodeDraft{{
		ID: "d-new-stale-ref", Title: "New Ref To Stale", NodeType: decision.NodeFeature, Summary: "Depends on stale nodes", Operation: domain.OperationUpsert,
		ImpactEdges: []domain.DraftEdge{{TargetNodeID: "node-alpha-stale", EdgeType: decision.EdgeSupports}, {TargetNodeID: "node-alpha-overturned", EdgeType: decision.EdgeImplements}},
	}}, caller.UserID, now)
	_ = repo.UpdateWithVersion(ctx, p, p.Version-1)
	previewStaleRef, err := svc.PreviewImpact(ctx, caller, "bu-alpha", p.ID)
	if err != nil || previewStaleRef.Summary.New != 1 || previewStaleRef.Summary.Stale != 2 || previewStaleRef.Summary.Unchanged != 0 {
		t.Fatalf("PreviewImpact direct stale/overturned ref: preview=%+v err=%v", previewStaleRef, err)
	}
	assertPreviewEdgeEndpointsPresent(t, previewStaleRef)
	for _, id := range []string{"node-alpha-stale", "node-alpha-overturned"} {
		if !slices.ContainsFunc(previewStaleRef.Nodes, func(n domain.ImpactPreviewNode) bool { return n.NodeID == id && n.Classification == domain.ImpactStale }) {
			t.Fatalf("expected %s to be ImpactStale, got %+v", id, previewStaleRef.Nodes)
		}
	}

	// Cross-BU TargetNodeID or ImpactEdge endpoint MUST be rejected Fail-Closed
	if err := p.SetNodeDrafts([]domain.NodeDraft{{
		ID: "d-cross-edge", Title: "Bad Cross Ref", NodeType: decision.NodeGoal,
		Summary: "Points to bu-beta node", Operation: domain.OperationUpsert,
		ImpactEdges: []domain.DraftEdge{{TargetNodeID: "node-beta-secret", EdgeType: decision.EdgeSupports}},
	}}, caller.UserID, now); err != nil {
		t.Fatalf("SetNodeDrafts cross-edge: %v", err)
	}
	_ = repo.UpdateWithVersion(ctx, p, p.Version-1)
	if _, err := svc.PreviewImpact(ctx, caller, "bu-alpha", p.ID); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("expected CodeForbidden for cross-BU ImpactEdge endpoint, got %v", err)
	}
}

func TestService_FailClosed_AICrossBU_AIFailure_And_SecurityGuards(t *testing.T) {
	ctx := context.Background()
	seller := identity.Principal{UserID: "usr-seller", Roles: []identity.Role{identity.RoleSeller}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}

	// 1. AI returning cross-BU TargetNodeID is rejected Fail-Closed on CreatePlan
	svcCross, repoCross, _, _ := buildTestEnv(t, stubConsultantFunc(func(_ context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
		return planai.GenerateResult{
			Questions: []domain.Question{{
				ID: req.PlanID + "-q1", Layer: req.Layer, Prompt: "Cross BU?",
				AllowOther: true, TargetRole: "seller", Required: true, Status: domain.QuestionPending,
			}},
			NodeDrafts: []domain.NodeDraft{{
				ID: "draft-cross", Title: "Cross BU Ref", NodeType: decision.NodePromise,
				Summary: "Attempts to target bu-beta node", Operation: domain.OperationUpsert, TargetNodeID: "node-beta-secret",
			}},
		}, nil
	}))
	_, err := svcCross.CreatePlan(ctx, appplan.CreatePlanCommand{Principal: seller, PlanID: "plan-cross-ai", BUID: "bu-alpha", Title: "Cross AI"})
	if errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("CreatePlan with cross-BU AI draft err = %v, want Forbidden", err)
	}
	if _, getErr := repoCross.GetByID(ctx, "bu-alpha", "plan-cross-ai"); !errors.Is(getErr, planstore.ErrNotFound) {
		t.Fatalf("rejected CreatePlan must not persist anything, got err=%v", getErr)
	}

	// 2. AI failure fails closed (CodeUnavailable)
	svcFail, _, _, _ := buildTestEnv(t, stubConsultantFunc(func(_ context.Context, _ planai.GenerateRequest) (planai.GenerateResult, error) {
		return planai.GenerateResult{}, errors.New("upstream 500")
	}))
	if _, err := svcFail.CreatePlan(ctx, appplan.CreatePlanCommand{Principal: seller, PlanID: "plan-ai-fail", BUID: "bu-alpha", Title: "Fail AI"}); errorsx.CodeOf(err) != errorsx.CodeUnavailable {
		t.Fatalf("CreatePlan AI error = %v, want CodeUnavailable", err)
	}

	// 2b. Zero questions + valid draft is rejected Fail-Closed on CreatePlan and layer advance
	svcNoQ, repoNoQ, _, _ := buildTestEnv(t, stubConsultantFunc(func(_ context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
		draft := domain.NodeDraft{ID: "d-only", Title: "Draft Only", NodeType: decision.NodeGoal, Summary: "No questions", Operation: domain.OperationUpsert}
		if req.Layer == domain.LayerBusiness {
			return planai.GenerateResult{
				Questions:  []domain.Question{{ID: req.PlanID + "-q-biz", Layer: domain.LayerBusiness, Prompt: "Biz?", AllowOther: true, TargetRole: "seller", Required: true, Status: domain.QuestionPending}},
				NodeDrafts: []domain.NodeDraft{draft},
			}, nil
		}
		return planai.GenerateResult{Questions: nil, NodeDrafts: []domain.NodeDraft{draft}}, nil
	}))
	svcZeroOnCreate, repoZeroOnCreate, _, _ := buildTestEnv(t, stubConsultantFunc(func(_ context.Context, _ planai.GenerateRequest) (planai.GenerateResult, error) {
		return planai.GenerateResult{NodeDrafts: []domain.NodeDraft{{ID: "d-only", Title: "Draft Only", NodeType: decision.NodeGoal, Summary: "No questions", Operation: domain.OperationUpsert}}}, nil
	}))
	if _, err := svcZeroOnCreate.CreatePlan(ctx, appplan.CreatePlanCommand{Principal: seller, PlanID: "plan-zero-q-create", BUID: "bu-alpha", Title: "Zero Q Create"}); errorsx.CodeOf(err) != errorsx.CodeUnavailable {
		t.Fatalf("CreatePlan with 0 questions + 1 draft err = %v, want CodeUnavailable", err)
	}
	if _, err := repoZeroOnCreate.GetByID(ctx, "bu-alpha", "plan-zero-q-create"); !errors.Is(err, planstore.ErrNotFound) {
		t.Fatalf("CreatePlan with 0 questions must not persist plan, got err=%v", err)
	}
	pAdv, err := svcNoQ.CreatePlan(ctx, appplan.CreatePlanCommand{Principal: seller, PlanID: "plan-zero-q-adv", BUID: "bu-alpha", Title: "Zero Q Advance"})
	if err != nil {
		t.Fatalf("CreatePlan for advance zero-q test: %v", err)
	}
	if _, err := svcNoQ.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{Principal: seller, BUID: "bu-alpha", PlanID: pAdv.ID, QuestionID: "plan-zero-q-adv-q-biz", OtherText: "Enterprise"}); errorsx.CodeOf(err) != errorsx.CodeUnavailable {
		t.Fatalf("AnswerQuestion advancing to layer with 0 AI questions err = %v, want CodeUnavailable", err)
	}
	if checkAdv, err := repoNoQ.GetByID(ctx, "bu-alpha", pAdv.ID); err != nil || checkAdv.Layer != domain.LayerBusiness || checkAdv.Version != pAdv.Version {
		t.Fatalf("rejected layer advance mutated plan: layer=%v ver=%d/%d err=%v", checkAdv.Layer, checkAdv.Version, pAdv.Version, err)
	}

	// 3. Role spoofing, auditor write, agent write, and platform_admin read are rejected Forbidden
	svc, _, _, _ := buildTestEnv(t, nil)
	if _, err := svc.CreatePlan(ctx, appplan.CreatePlanCommand{
		Principal: identity.Principal{UserID: "usr-aud", Roles: []identity.Role{identity.RoleAuditor}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}},
		BUID:      "bu-alpha", Title: "Auditor Try",
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("auditor CreatePlan err = %v, want Forbidden", err)
	}
	if _, err := svc.CreatePlan(ctx, appplan.CreatePlanCommand{
		Principal: identity.Principal{UserID: "agt-1", OwnerUserID: "usr-seller", IsAgent: true, Roles: []identity.Role{identity.RoleSeller}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}},
		BUID:      "bu-alpha", Title: "Agent Try",
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("agent CreatePlan err = %v, want Forbidden", err)
	}
	if _, err := svc.ListPlans(ctx, identity.Principal{UserID: "usr-admin", Roles: []identity.Role{identity.RolePlatformAdmin}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}, "bu-alpha"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("platform_admin ListPlans err = %v, want Forbidden", err)
	}

	// 4. Role spoofing, version conflict, and out-of-order optional answer guard
	p, err := svc.CreatePlan(ctx, appplan.CreatePlanCommand{Principal: seller, PlanID: "plan-guard-1", BUID: "bu-alpha", Title: "Guard Test"})
	if err != nil {
		t.Fatalf("CreatePlan guard: %v", err)
	}
	if _, err := svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-guard-1-q-biz-1", SelectedOptions: []string{"smb"}, AnsweredRole: "builder"}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("role spoof err = %v, want Forbidden", err)
	}
	if _, err := svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-guard-1-q-biz-1", SelectedOptions: []string{"smb"}, ExpectedVersion: p.Version + 99}); !errors.As(err, new(*planstore.VersionConflictError)) {
		t.Fatalf("version conflict err = %v, want VersionConflictError", err)
	}
	// Advance to product while leaving optional business q-biz-2 pending; answering q-biz-2 must not advance product
	p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-guard-1-q-biz-1", SelectedOptions: []string{"smb"}})
	if err != nil || p.Layer != domain.LayerProduct {
		t.Fatalf("advance to product failed: layer=%v err=%v", p.Layer, err)
	}
	p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-guard-1-q-biz-2", SelectedOptions: []string{"retention"}})
	if err != nil || p.Layer != domain.LayerProduct {
		t.Fatalf("answering earlier-layer optional question should keep layer=product, got %v (err=%v)", p.Layer, err)
	}
}

func TestService_CustomQuestionsLayerGuard_EmptyDraftsReadyGuard_And_FinalizeHTTP(t *testing.T) {
	ctx := context.Background()
	seller := identity.Principal{UserID: "usr-seller", Roles: []identity.Role{identity.RoleSeller}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}

	// 1. Custom cmd.Questions with only product or technical layer must be rejected and not saved.
	svc, repo, _, _ := buildTestEnv(t, nil)
	for _, layer := range []domain.Layer{domain.LayerProduct, domain.LayerTechnical} {
		pid := "plan-custom-" + string(layer)
		if _, err := svc.CreatePlan(ctx, appplan.CreatePlanCommand{
			Principal: seller, PlanID: pid, BUID: "bu-alpha", Title: "Bad Custom Layer",
			Questions: []domain.Question{{ID: pid + "-q1", Layer: layer, Prompt: "Wrong tier?", AllowOther: true, Required: true, Status: domain.QuestionPending}},
		}); err == nil {
			t.Fatalf("CreatePlan with custom %s-only questions expected error, got nil", layer)
		}
		if _, err := repo.GetByID(ctx, "bu-alpha", pid); !errors.Is(err, planstore.ErrNotFound) {
			t.Fatalf("rejected custom-question plan %s must not persist, got err=%v", pid, err)
		}
	}

	// 2. AI returning questions only (no drafts across all layers) must fail closed before saving StatusReady.
	svcNoDrafts, repoNoDrafts, _, _ := buildTestEnv(t, stubConsultantFunc(func(_ context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
		if req.FinalizeOnly {
			return planai.GenerateResult{}, nil
		}
		return planai.GenerateResult{Questions: []domain.Question{{
			ID: req.PlanID + "-q-" + string(req.Layer), Layer: req.Layer, Prompt: "Q " + string(req.Layer),
			AllowOther: true, TargetRole: "seller", Required: true, Status: domain.QuestionPending,
		}}}, nil
	}))
	pNoDraft, err := svcNoDrafts.CreatePlan(ctx, appplan.CreatePlanCommand{Principal: seller, PlanID: "plan-nodraft", BUID: "bu-alpha", Title: "No Drafts"})
	if err != nil {
		t.Fatalf("CreatePlan no-drafts: %v", err)
	}
	for _, qID := range []string{"plan-nodraft-q-business", "plan-nodraft-q-product"} {
		if pNoDraft, err = svcNoDrafts.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
			Principal: seller, BUID: "bu-alpha", PlanID: pNoDraft.ID, QuestionID: qID, OtherText: "ok",
		}); err != nil {
			t.Fatalf("AnswerQuestion(%s): %v", qID, err)
		}
	}
	verBeforeReady := pNoDraft.Version
	if _, err := svcNoDrafts.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: pNoDraft.ID, QuestionID: "plan-nodraft-q-technical", OtherText: "done",
	}); errorsx.CodeOf(err) != errorsx.CodeUnavailable {
		t.Fatalf("finalizing plan with 0 drafts err = %v, want CodeUnavailable", err)
	}
	if checkP, err := repoNoDrafts.GetByID(ctx, "bu-alpha", pNoDraft.ID); err != nil || checkP.Status != domain.StatusClarifying || checkP.Version != verBeforeReady {
		t.Fatalf("empty-draft Ready plan was persisted: status=%s ver=%d/%d err=%v", checkP.Status, checkP.Version, verBeforeReady, err)
	}

	// 3. Real OpenAICompatibleConsultant completes technical -> ready with FinalizeOnly=true and questions=[].
	var sawFinalize bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		var reqMeta struct {
			Layer        string `json:"layer"`
			FinalizeOnly bool   `json:"finalize_only"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.Unmarshal([]byte(body.Messages[1].Content), &reqMeta)
		content := `{"questions":[{"id":"q-oai-biz","layer":"business","prompt":"Biz?","allow_other":true,"required":true}],"node_drafts":[]}`
		if reqMeta.FinalizeOnly {
			sawFinalize = true
			content = `{"questions":[],"node_drafts":[{"id":"d-final","title":"Final Spec","node_type":"spec","summary":"Ready","operation":"upsert"}]}`
		} else if reqMeta.Layer == "product" {
			content = `{"questions":[{"id":"q-oai-prod","layer":"product","prompt":"Prod?","allow_other":true,"required":true}],"node_drafts":[]}`
		} else if reqMeta.Layer == "technical" {
			content = `{"questions":[{"id":"q-oai-tech","layer":"technical","prompt":"Tech?","allow_other":true,"required":true}],"node_drafts":[]}`
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]any{"content": content}}}})
	}))
	defer srv.Close()
	oai, err := adapterai.NewOpenAICompatibleConsultant(adapterai.OpenAIConfig{BaseURL: srv.URL, Model: "test-m", Timeout: time.Second})
	if err != nil {
		t.Fatalf("NewOpenAICompatibleConsultant: %v", err)
	}
	svcOAI, _, _, _ := buildTestEnv(t, oai)
	pOAI, err := svcOAI.CreatePlan(ctx, appplan.CreatePlanCommand{Principal: seller, PlanID: "plan-oai-fin", BUID: "bu-alpha", Title: "OAI Finalize"})
	if err != nil {
		t.Fatalf("CreatePlan OAI: %v", err)
	}
	for _, qID := range []string{"q-oai-biz", "q-oai-prod", "q-oai-tech"} {
		if pOAI, err = svcOAI.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
			Principal: seller, BUID: "bu-alpha", PlanID: pOAI.ID, QuestionID: qID, OtherText: "ans",
		}); err != nil {
			t.Fatalf("AnswerQuestion OAI(%s): %v", qID, err)
		}
	}
	if !sawFinalize || pOAI.Status != domain.StatusReady || len(pOAI.NodeDrafts) != 1 || pOAI.NodeDrafts[0].ID != "d-final" {
		t.Fatalf("OAI finalize mismatch: sawFinalize=%v status=%s drafts=%+v", sawFinalize, pOAI.Status, pOAI.NodeDrafts)
	}
}

func assertPreviewEdgeEndpointsPresent(t *testing.T, preview domain.ImpactPreview) {
	t.Helper()
	nodeIDs := make(map[string]bool, len(preview.Nodes))
	for _, n := range preview.Nodes {
		nodeIDs[n.NodeID] = true
	}
	for _, e := range preview.Edges {
		if !nodeIDs[e.SourceNodeID] || !nodeIDs[e.TargetNodeID] {
			t.Fatalf("dangling preview edge %+v: nodes=%+v", e, preview.Nodes)
		}
	}
}

func TestService_SkipQuestion_ClarifyingReadyApplied_And_Guards(t *testing.T) {
	ctx := context.Background()
	var aiCalls int
	delegate := adapterai.NewMockConsultant("")
	svc, repo, _, _ := buildTestEnv(t, stubConsultantFunc(func(ctx context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
		aiCalls++
		return delegate.Generate(ctx, req)
	}))

	seller := identity.Principal{UserID: "usr-seller", Roles: []identity.Role{identity.RoleSeller}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core", "grp-exec"}}
	coreOnly := identity.Principal{UserID: "usr-core", Roles: []identity.Role{identity.RoleBuilder}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}
	auditor := identity.Principal{UserID: "usr-auditor", Roles: []identity.Role{identity.RoleAuditor}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core", "grp-exec"}}

	p, err := svc.CreatePlan(ctx, appplan.CreatePlanCommand{
		Principal: seller, PlanID: "plan-skip-1", BUID: "bu-alpha", Title: "Skip Flow",
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	callsAfterCreate := aiCalls

	// Unauthorized role or group ACL rejected before any mutation.
	if _, err := svc.SkipQuestion(ctx, appplan.SkipQuestionCommand{
		Principal: auditor, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-skip-1-q-biz-2", ExpectedVersion: p.Version,
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("auditor SkipQuestion err=%v, want Forbidden", err)
	}
	if _, err := svc.SkipQuestion(ctx, appplan.SkipQuestionCommand{
		Principal: coreOnly, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-skip-1-q-biz-2", ExpectedVersion: p.Version,
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("coreOnly SkipQuestion err=%v, want Forbidden", err)
	}

	// Version conflict rejected.
	if _, err := svc.SkipQuestion(ctx, appplan.SkipQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-skip-1-q-biz-2", ExpectedVersion: p.Version + 10,
	}); !errors.As(err, new(*planstore.VersionConflictError)) {
		t.Fatalf("stale version SkipQuestion err=%v, want VersionConflictError", err)
	}

	// Required question cannot be skipped.
	var rv *ddd.RuleViolation
	if _, err := svc.SkipQuestion(ctx, appplan.SkipQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-skip-1-q-biz-1", ExpectedVersion: p.Version,
	}); !errors.As(err, &rv) || rv.Code != "REQUIRED_QUESTION_CANNOT_SKIP" {
		t.Fatalf("skip required err=%v, want REQUIRED_QUESTION_CANNOT_SKIP", err)
	}

	// Skip optional q-biz-2 in clarifying status -> no AI call, status/layer unchanged, excluded from pending count.
	p, err = svc.SkipQuestion(ctx, appplan.SkipQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-skip-1-q-biz-2", ExpectedVersion: p.Version,
	})
	if err != nil {
		t.Fatalf("SkipQuestion q-biz-2: %v", err)
	}
	if aiCalls != callsAfterCreate {
		t.Fatalf("SkipQuestion must not call AI: before=%d after=%d", callsAfterCreate, aiCalls)
	}
	if p.Status != domain.StatusClarifying || p.Layer != domain.LayerBusiness || p.PendingQuestionCount() != 1 || p.SkippedQuestionCount() != 1 {
		t.Fatalf("unexpected state after skip: status=%s layer=%s pending=%d skipped=%d", p.Status, p.Layer, p.PendingQuestionCount(), p.SkippedQuestionCount())
	}

	// Re-skip or answer skipped question fails with QUESTION_ALREADY_SKIPPED.
	if _, err := svc.SkipQuestion(ctx, appplan.SkipQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-skip-1-q-biz-2", ExpectedVersion: p.Version,
	}); !errors.As(err, &rv) || rv.Code != "QUESTION_ALREADY_SKIPPED" {
		t.Fatalf("re-skip err=%v, want QUESTION_ALREADY_SKIPPED", err)
	}
	if _, err := svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-skip-1-q-biz-2", SelectedOptions: []string{"retention"}, ExpectedVersion: p.Version,
	}); !errors.As(err, &rv) || rv.Code != "QUESTION_ALREADY_SKIPPED" {
		t.Fatalf("answer skipped err=%v, want QUESTION_ALREADY_SKIPPED", err)
	}

	// Complete required questions to reach StatusReady.
	for _, qid := range []string{"plan-skip-1-q-biz-1", "plan-skip-1-q-prod-1", "plan-skip-1-q-tech-1"} {
		p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
			Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: qid, OtherText: "done", ExpectedVersion: p.Version,
		})
		if err != nil {
			t.Fatalf("AnswerQuestion(%s): %v", qid, err)
		}
	}
	if p.Status != domain.StatusReady {
		t.Fatalf("expected StatusReady, got %s", p.Status)
	}

	// Skip optional q-prod-2 while in StatusReady -> stays StatusReady without AI call.
	callsBeforeReadySkip := aiCalls
	p, err = svc.SkipQuestion(ctx, appplan.SkipQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-skip-1-q-prod-2", ExpectedVersion: p.Version,
	})
	if err != nil {
		t.Fatalf("SkipQuestion in ready: %v", err)
	}
	if p.Status != domain.StatusReady || aiCalls != callsBeforeReadySkip {
		t.Fatalf("ready skip mismatch: status=%s aiCalls=%d/%d", p.Status, aiCalls, callsBeforeReadySkip)
	}

	// Skip optional q-tech-2 while in StatusApplied -> stays StatusApplied without AI call.
	applied := domain.RehydratePlan(domain.RehydratePlanParams{
		ID: p.ID, BUID: p.BUID, Title: p.Title, Goal: p.Goal, DomainPack: p.DomainPack,
		Status: domain.StatusApplied, Layer: domain.LayerTechnical, VisibilityGroup: "grp-alpha-core",
		SourceGroups: []string{"grp-alpha-core"}, Version: p.Version, CreatedBy: p.CreatedBy, UpdatedBy: p.UpdatedBy,
		Questions: p.Questions, Answers: p.Answers, NodeDrafts: p.NodeDrafts, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	})
	if err := repo.UpdateWithVersion(ctx, applied, p.Version); err != nil {
		t.Fatalf("seed applied plan: %v", err)
	}
	p, err = svc.SkipQuestion(ctx, appplan.SkipQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-skip-1-q-tech-2", ExpectedVersion: applied.Version,
	})
	if err != nil {
		t.Fatalf("SkipQuestion in applied: %v", err)
	}
	if p.Status != domain.StatusApplied || aiCalls != callsBeforeReadySkip {
		t.Fatalf("applied skip mismatch: status=%s aiCalls=%d/%d", p.Status, aiCalls, callsBeforeReadySkip)
	}

	// Archived plan rejects SkipQuestion.
	_ = p.Archive(seller.UserID, time.Now().UTC())
	_ = repo.UpdateWithVersion(ctx, p, p.Version-1)
	if _, err := svc.SkipQuestion(ctx, appplan.SkipQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-skip-1-q-tech-2", ExpectedVersion: p.Version,
	}); !errors.As(err, &rv) || rv.Code != "PLAN_ARCHIVED" {
		t.Fatalf("archived skip err=%v, want PLAN_ARCHIVED", err)
	}
}

func TestService_AnswerQuestion_ReopenFromReadyAndApplied_And_ManualAdvance(t *testing.T) {
	ctx := context.Background()
	delegate := adapterai.NewMockConsultant("")
	var capturedReqs []planai.GenerateRequest
	svc, repo, _, _ := buildTestEnv(t, stubConsultantFunc(func(ctx context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
		reqCopy := req
		reqCopy.ExistingAnswers = make([]domain.Answer, len(req.ExistingAnswers))
		for i, a := range req.ExistingAnswers {
			a.SelectedOptions = slices.Clone(a.SelectedOptions)
			reqCopy.ExistingAnswers[i] = a
		}
		capturedReqs = append(capturedReqs, reqCopy)
		res, err := delegate.Generate(ctx, req)
		if err != nil {
			return res, err
		}
		if req.FinalizeOnly && len(res.NodeDrafts) > 0 {
			res.NodeDrafts[0].Summary = fmt.Sprintf("Regenerated(%s,answers=%d)", req.Layer, len(req.ExistingAnswers))
		}
		return res, nil
	}))
	assertCapturedAnswer := func(answers []domain.Answer, qID string, wantOpts []string, wantOther string) {
		t.Helper()
		for _, a := range answers {
			if a.QuestionID == qID && slices.Equal(a.SelectedOptions, wantOpts) && a.OtherText == wantOther {
				return
			}
		}
		t.Fatalf("ExistingAnswers %+v missing latest answer (q=%s opts=%v other=%q)", answers, qID, wantOpts, wantOther)
	}

	seller := identity.Principal{UserID: "usr-seller", Roles: []identity.Role{identity.RoleSeller}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}
	p, err := svc.CreatePlan(ctx, appplan.CreatePlanCommand{
		Principal: seller, PlanID: "plan-reopen-1", BUID: "bu-alpha", Title: "Reopen Flow",
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	for _, qid := range []string{"plan-reopen-1-q-biz-1", "plan-reopen-1-q-prod-1", "plan-reopen-1-q-tech-1"} {
		p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
			Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: qid, OtherText: "initial", ExpectedVersion: p.Version,
		})
		if err != nil {
			t.Fatalf("initial AnswerQuestion(%s): %v", qid, err)
		}
	}
	if p.Status != domain.StatusReady {
		t.Fatalf("expected StatusReady, got %s", p.Status)
	}

	// Reopen from StatusReady by editing business question q-biz-1:
	// must reopen to clarifying/business, invoke AI with FinalizeOnly=true, update drafts, and NOT auto-advance!
	capturedReqs = nil
	p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-reopen-1-q-biz-1",
		SelectedOptions: []string{"ent"}, OtherText: "Revised enterprise scope", ExpectedVersion: p.Version,
	})
	if err != nil {
		t.Fatalf("reopen AnswerQuestion from ready: %v", err)
	}
	if p.Status != domain.StatusClarifying || p.Layer != domain.LayerBusiness {
		t.Fatalf("reopened plan must stay clarifying/business, got %s/%s", p.Status, p.Layer)
	}
	if len(capturedReqs) != 1 || !capturedReqs[0].FinalizeOnly || capturedReqs[0].Layer != domain.LayerBusiness || len(capturedReqs[0].ExistingDrafts) == 0 {
		t.Fatalf("unexpected reopen AI request: %+v", capturedReqs)
	}
	assertCapturedAnswer(capturedReqs[0].ExistingAnswers, "plan-reopen-1-q-biz-1", []string{"ent"}, "Revised enterprise scope")
	if !strings.Contains(p.NodeDrafts[0].Summary, "Regenerated(business") {
		t.Fatalf("expected regenerated draft summary, got %q", p.NodeDrafts[0].Summary)
	}

	// Answering optional q-biz-2 while reopened in clarifying/business must NOT auto-advance.
	p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-reopen-1-q-biz-2",
		SelectedOptions: []string{"retention"}, ExpectedVersion: p.Version,
	})
	if err != nil || p.Status != domain.StatusClarifying || p.Layer != domain.LayerBusiness {
		t.Fatalf("answering optional in reopened clarifying must stay business: status=%s layer=%s err=%v", p.Status, p.Layer, err)
	}

	// Re-answering required q-biz-1 while reopened in clarifying/business must NOT auto-advance because product already has questions.
	p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-reopen-1-q-biz-1",
		SelectedOptions: []string{"smb"}, ExpectedVersion: p.Version,
	})
	if err != nil || p.Status != domain.StatusClarifying || p.Layer != domain.LayerBusiness {
		t.Fatalf("re-answering required in reopened clarifying must stay business: status=%s layer=%s err=%v", p.Status, p.Layer, err)
	}

	// Manually advance step-by-step via AdvancePlanLayer: business -> product -> technical -> ready.
	p, err = svc.AdvancePlanLayer(ctx, appplan.AdvancePlanLayerCommand{Principal: seller, BUID: "bu-alpha", PlanID: p.ID, ExpectedVersion: p.Version})
	if err != nil || p.Status != domain.StatusClarifying || p.Layer != domain.LayerProduct {
		t.Fatalf("AdvancePlanLayer 1 got %s/%s err=%v", p.Status, p.Layer, err)
	}
	p, err = svc.AdvancePlanLayer(ctx, appplan.AdvancePlanLayerCommand{Principal: seller, BUID: "bu-alpha", PlanID: p.ID, ExpectedVersion: p.Version})
	if err != nil || p.Status != domain.StatusClarifying || p.Layer != domain.LayerTechnical {
		t.Fatalf("AdvancePlanLayer 2 got %s/%s err=%v", p.Status, p.Layer, err)
	}
	p, err = svc.AdvancePlanLayer(ctx, appplan.AdvancePlanLayerCommand{Principal: seller, BUID: "bu-alpha", PlanID: p.ID, ExpectedVersion: p.Version})
	if err != nil || p.Status != domain.StatusReady || len(p.NodeDrafts) == 0 {
		t.Fatalf("AdvancePlanLayer 3 got %s/%s drafts=%d err=%v", p.Status, p.Layer, len(p.NodeDrafts), err)
	}

	// Reopen from StatusApplied at technical layer: must stay clarifying/technical and not jump back to ready.
	applied := domain.RehydratePlan(domain.RehydratePlanParams{
		ID: p.ID, BUID: p.BUID, Title: p.Title, Goal: p.Goal, DomainPack: p.DomainPack,
		Status: domain.StatusApplied, Layer: domain.LayerTechnical, VisibilityGroup: "grp-alpha-core",
		SourceGroups: []string{"grp-alpha-core"}, Version: p.Version, CreatedBy: p.CreatedBy, UpdatedBy: p.UpdatedBy,
		Questions: p.Questions, Answers: p.Answers, NodeDrafts: p.NodeDrafts, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	})
	if err := repo.UpdateWithVersion(ctx, applied, p.Version); err != nil {
		t.Fatalf("seed applied plan: %v", err)
	}
	capturedReqs = nil
	p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-reopen-1-q-tech-1",
		SelectedOptions: []string{"api"}, OtherText: "Updated technical spec", ExpectedVersion: applied.Version,
	})
	if err != nil || p.Status != domain.StatusClarifying || p.Layer != domain.LayerTechnical {
		t.Fatalf("reopen from applied at technical got %s/%s err=%v", p.Status, p.Layer, err)
	}
	if len(capturedReqs) != 1 || !capturedReqs[0].FinalizeOnly || capturedReqs[0].Layer != domain.LayerTechnical {
		t.Fatalf("unexpected applied reopen AI request: %+v", capturedReqs)
	}
	assertCapturedAnswer(capturedReqs[0].ExistingAnswers, "plan-reopen-1-q-tech-1", []string{"api"}, "Updated technical spec")
	// Re-answering q-tech-1 (already answered) while clarifying/technical must NOT auto-advance to ready!
	p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-reopen-1-q-tech-1",
		OtherText: "Updated technical spec v2", ExpectedVersion: p.Version,
	})
	if err != nil || p.Status != domain.StatusClarifying || p.Layer != domain.LayerTechnical {
		t.Fatalf("re-answering q-tech-1 while clarifying must stay clarifying/technical, got %s/%s err=%v", p.Status, p.Layer, err)
	}
	// Answering optional q-tech-2 while clarifying/technical must NOT auto-advance to ready!
	p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-reopen-1-q-tech-2",
		SelectedOptions: []string{"contract_test"}, ExpectedVersion: p.Version,
	})
	if err != nil || p.Status != domain.StatusClarifying || p.Layer != domain.LayerTechnical {
		t.Fatalf("answering optional q-tech-2 while clarifying must stay clarifying/technical, got %s/%s err=%v", p.Status, p.Layer, err)
	}
	// Final manual AdvancePlanLayer returns plan to StatusReady.
	p, err = svc.AdvancePlanLayer(ctx, appplan.AdvancePlanLayerCommand{Principal: seller, BUID: "bu-alpha", PlanID: p.ID, ExpectedVersion: p.Version})
	if err != nil || p.Status != domain.StatusReady {
		t.Fatalf("final AdvancePlanLayer got %s err=%v", p.Status, err)
	}
}

func TestService_AdvancePlanLayer_Guards(t *testing.T) {
	ctx := context.Background()
	svc, _, _, _ := buildTestEnv(t, nil)
	seller := identity.Principal{UserID: "usr-seller", Roles: []identity.Role{identity.RoleSeller}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}
	auditor := identity.Principal{UserID: "usr-aud", Roles: []identity.Role{identity.RoleAuditor}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}

	p, err := svc.CreatePlan(ctx, appplan.CreatePlanCommand{
		Principal: seller, PlanID: "plan-adv-guard", BUID: "bu-alpha", Title: "Advance Guard",
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}

	var rv *ddd.RuleViolation
	if _, err := svc.AdvancePlanLayer(ctx, appplan.AdvancePlanLayerCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, ExpectedVersion: p.Version,
	}); !errors.As(err, &rv) || rv.Code != "REQUIRED_QUESTIONS_PENDING" {
		t.Fatalf("advance with pending required err=%v, want REQUIRED_QUESTIONS_PENDING", err)
	}
	if _, err := svc.AdvancePlanLayer(ctx, appplan.AdvancePlanLayerCommand{
		Principal: auditor, BUID: "bu-alpha", PlanID: p.ID, ExpectedVersion: p.Version,
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("auditor AdvancePlanLayer err=%v, want Forbidden", err)
	}
	if _, err := svc.AdvancePlanLayer(ctx, appplan.AdvancePlanLayerCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, ExpectedVersion: p.Version + 99,
	}); !errors.As(err, new(*planstore.VersionConflictError)) {
		t.Fatalf("stale AdvancePlanLayer err=%v, want VersionConflictError", err)
	}

	// Complete plan to ready, then verify AdvancePlanLayer rejects non-clarifying.
	for _, qid := range []string{"plan-adv-guard-q-biz-1", "plan-adv-guard-q-prod-1", "plan-adv-guard-q-tech-1"} {
		p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
			Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: qid, OtherText: "ok", ExpectedVersion: p.Version,
		})
		if err != nil {
			t.Fatalf("AnswerQuestion(%s): %v", qid, err)
		}
	}
	if _, err := svc.AdvancePlanLayer(ctx, appplan.AdvancePlanLayerCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, ExpectedVersion: p.Version,
	}); !errors.As(err, &rv) || rv.Code != "INVALID_LAYER_TRANSITION" {
		t.Fatalf("advance on ready plan err=%v, want INVALID_LAYER_TRANSITION", err)
	}

	// Reopen AI returning cross-BU draft fails closed without persisting reopened answer.
	triggerCrossReopen := false
	svcCrossReopen, repoCrossReopen, _, _ := buildTestEnv(t, stubConsultantFunc(func(ctx context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
		if triggerCrossReopen && req.FinalizeOnly {
			return planai.GenerateResult{
				NodeDrafts: []domain.NodeDraft{{
					ID: "bad-cross", Title: "Cross BU", NodeType: decision.NodePromise,
					Summary: "Cross BU ref", Operation: domain.OperationUpsert, TargetNodeID: "node-beta-secret",
				}},
			}, nil
		}
		return adapterai.NewMockConsultant("").Generate(ctx, req)
	}))
	pr, err := svcCrossReopen.CreatePlan(ctx, appplan.CreatePlanCommand{Principal: seller, PlanID: "plan-reopen-cross", BUID: "bu-alpha", Title: "Cross Reopen"})
	if err != nil {
		t.Fatalf("CreatePlan cross reopen: %v", err)
	}
	for _, qid := range []string{"plan-reopen-cross-q-biz-1", "plan-reopen-cross-q-prod-1", "plan-reopen-cross-q-tech-1"} {
		pr, err = svcCrossReopen.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{Principal: seller, BUID: "bu-alpha", PlanID: pr.ID, QuestionID: qid, OtherText: "ok"})
		if err != nil {
			t.Fatalf("AnswerQuestion(%s): %v", qid, err)
		}
	}
	triggerCrossReopen = true
	if _, err := svcCrossReopen.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: pr.ID, QuestionID: "plan-reopen-cross-q-biz-1", OtherText: "reopen", ExpectedVersion: pr.Version,
	}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("reopen with cross-BU AI draft err=%v, want Forbidden", err)
	}
	if checkP, err := repoCrossReopen.GetByID(ctx, "bu-alpha", pr.ID); err != nil || checkP.Status != domain.StatusReady || checkP.Version != pr.Version {
		t.Fatalf("failed reopen mutated plan: status=%s ver=%d/%d err=%v", checkP.Status, checkP.Version, pr.Version, err)
	}
}

func TestService_AnswerQuestion_ReopenEmptyDraftsFailClosed(t *testing.T) {
	ctx := context.Background()
	seller := identity.Principal{UserID: "usr-seller", Roles: []identity.Role{identity.RoleSeller}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}

	returnEmptyDraftsOnReopen := false
	svc, repo, _, _ := buildTestEnv(t, stubConsultantFunc(func(ctx context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
		if returnEmptyDraftsOnReopen && req.FinalizeOnly {
			return planai.GenerateResult{
				Questions: []domain.Question{{
					ID: req.PlanID + "-q-followup", Layer: req.Layer, Prompt: "Follow-up?",
					AllowOther: true, TargetRole: "seller", Required: true, Status: domain.QuestionPending,
				}},
				NodeDrafts: []domain.NodeDraft{},
			}, nil
		}
		return adapterai.NewMockConsultant("").Generate(ctx, req)
	}))

	p, err := svc.CreatePlan(ctx, appplan.CreatePlanCommand{
		Principal: seller, PlanID: "plan-reopen-empty", BUID: "bu-alpha", Title: "Reopen Empty Drafts",
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	for _, qid := range []string{"plan-reopen-empty-q-biz-1", "plan-reopen-empty-q-prod-1", "plan-reopen-empty-q-tech-1"} {
		p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
			Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: qid, OtherText: "initial", ExpectedVersion: p.Version,
		})
		if err != nil {
			t.Fatalf("AnswerQuestion(%s): %v", qid, err)
		}
	}
	if p.Status != domain.StatusReady {
		t.Fatalf("expected StatusReady, got %s", p.Status)
	}

	assertRepoUnchanged := func(label string, before *domain.Plan) {
		t.Helper()
		got, getErr := repo.GetByID(ctx, "bu-alpha", before.ID)
		if getErr != nil {
			t.Fatalf("%s GetByID: %v", label, getErr)
		}
		if got.Status != before.Status || got.Layer != before.Layer || got.Version != before.Version ||
			!reflect.DeepEqual(got.Answers, before.Answers) || !reflect.DeepEqual(got.NodeDrafts, before.NodeDrafts) {
			t.Fatalf("%s mutated repo state:\ngot:  status=%s layer=%s ver=%d answers=%+v drafts=%+v\nwant: status=%s layer=%s ver=%d answers=%+v drafts=%+v",
				label, got.Status, got.Layer, got.Version, got.Answers, got.NodeDrafts,
				before.Status, before.Layer, before.Version, before.Answers, before.NodeDrafts)
		}
	}

	// 1. Reopen from StatusReady when AI returns Questions + empty NodeDrafts -> CodeUnavailable, repo unchanged.
	beforeReady, err := repo.GetByID(ctx, "bu-alpha", p.ID)
	if err != nil {
		t.Fatalf("GetByID before ready reopen: %v", err)
	}
	returnEmptyDraftsOnReopen = true
	if _, err := svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-reopen-empty-q-biz-1",
		SelectedOptions: []string{"ent"}, OtherText: "reopen ready", ExpectedVersion: beforeReady.Version,
	}); errorsx.CodeOf(err) != errorsx.CodeUnavailable {
		t.Fatalf("ready reopen with empty NodeDrafts err=%v, want CodeUnavailable", err)
	}
	assertRepoUnchanged("ready reopen empty drafts", beforeReady)

	// 2. Reopen from StatusApplied when AI returns Questions + empty NodeDrafts -> CodeUnavailable, repo unchanged.
	applied := domain.RehydratePlan(domain.RehydratePlanParams{
		ID: beforeReady.ID, BUID: beforeReady.BUID, Title: beforeReady.Title, Goal: beforeReady.Goal, DomainPack: beforeReady.DomainPack,
		Status: domain.StatusApplied, Layer: domain.LayerTechnical, VisibilityGroup: beforeReady.VisibilityGroup,
		SourceGroups: beforeReady.SourceGroups, Version: beforeReady.Version, CreatedBy: beforeReady.CreatedBy, UpdatedBy: beforeReady.UpdatedBy,
		Questions: beforeReady.Questions, Answers: beforeReady.Answers, NodeDrafts: beforeReady.NodeDrafts,
		CreatedAt: beforeReady.CreatedAt, UpdatedAt: beforeReady.UpdatedAt,
	})
	if err := repo.UpdateWithVersion(ctx, applied, beforeReady.Version); err != nil {
		t.Fatalf("seed applied plan: %v", err)
	}
	beforeApplied, err := repo.GetByID(ctx, "bu-alpha", p.ID)
	if err != nil {
		t.Fatalf("GetByID before applied reopen: %v", err)
	}
	if _, err := svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-reopen-empty-q-tech-1",
		SelectedOptions: []string{"api"}, OtherText: "reopen applied", ExpectedVersion: beforeApplied.Version,
	}); errorsx.CodeOf(err) != errorsx.CodeUnavailable {
		t.Fatalf("applied reopen with empty NodeDrafts err=%v, want CodeUnavailable", err)
	}
	assertRepoUnchanged("applied reopen empty drafts", beforeApplied)
}

func TestService_AnswerQuestion_PreGeneratedFutureQuestionsAutoAdvance_Vs_ReopenManualAdvance(t *testing.T) {
	ctx := context.Background()
	seller := identity.Principal{UserID: "usr-seller", Roles: []identity.Role{identity.RoleSeller}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}

	var capturedReqs []planai.GenerateRequest
	svc, _, _, _ := buildTestEnv(t, stubConsultantFunc(func(_ context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
		capturedReqs = append(capturedReqs, req)
		if len(req.ExistingQuestions) == 0 {
			return planai.GenerateResult{
				Questions: []domain.Question{
					{ID: req.PlanID + "-q-biz-req", Layer: domain.LayerBusiness, Prompt: "Biz req?", AllowOther: true, TargetRole: "seller", Required: true, Status: domain.QuestionPending},
					{ID: req.PlanID + "-q-biz-opt-1", Layer: domain.LayerBusiness, Prompt: "Biz opt 1?", AllowOther: true, TargetRole: "seller", Required: false, Status: domain.QuestionPending},
					{ID: req.PlanID + "-q-biz-opt-2", Layer: domain.LayerBusiness, Prompt: "Biz opt 2?", AllowOther: true, TargetRole: "seller", Required: false, Status: domain.QuestionPending},
					{ID: req.PlanID + "-q-prod-req", Layer: domain.LayerProduct, Prompt: "Prod req?", AllowOther: true, TargetRole: "bu_owner", Required: true, Status: domain.QuestionPending},
					{ID: req.PlanID + "-q-tech-req", Layer: domain.LayerTechnical, Prompt: "Tech req?", AllowOther: true, TargetRole: "builder", Required: true, Status: domain.QuestionPending},
				},
				NodeDrafts: []domain.NodeDraft{{
					ID: "d-pregen-init", Title: "Initial PreGen Draft", NodeType: decision.NodePromise,
					Summary: "Initial", Operation: domain.OperationUpsert,
				}},
			}, nil
		}
		if !req.FinalizeOnly {
			return planai.GenerateResult{}, fmt.Errorf("expected FinalizeOnly=true when layer %s already has questions", req.Layer)
		}
		return planai.GenerateResult{
			NodeDrafts: []domain.NodeDraft{{
				ID: "d-pregen-updated", Title: "Updated PreGen Draft", NodeType: decision.NodeSpec,
				Summary:   fmt.Sprintf("Draft(%s,answers=%d)", req.Layer, len(req.ExistingAnswers)),
				Operation: domain.OperationUpsert,
			}},
		}, nil
	}))

	// 1. Initial Plan with all 3 layers pre-generated on CreatePlan: answering required questions auto-advances every layer.
	p, err := svc.CreatePlan(ctx, appplan.CreatePlanCommand{
		Principal: seller, PlanID: "plan-pregen-1", BUID: "bu-alpha", Title: "Pre-generated Questions Plan",
	})
	if err != nil {
		t.Fatalf("CreatePlan: %v", err)
	}
	if p.Status != domain.StatusClarifying || p.Layer != domain.LayerBusiness || len(p.Questions) != 5 {
		t.Fatalf("unexpected initial pre-gen plan: status=%s layer=%s questions=%d", p.Status, p.Layer, len(p.Questions))
	}

	steps := []struct {
		qID        string
		wantStatus domain.Status
		wantLayer  domain.Layer
	}{
		{qID: "plan-pregen-1-q-biz-req", wantStatus: domain.StatusClarifying, wantLayer: domain.LayerProduct},
		{qID: "plan-pregen-1-q-prod-req", wantStatus: domain.StatusClarifying, wantLayer: domain.LayerTechnical},
		{qID: "plan-pregen-1-q-tech-req", wantStatus: domain.StatusReady, wantLayer: domain.LayerTechnical},
	}
	for _, step := range steps {
		capturedReqs = nil
		p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
			Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: step.qID,
			OtherText: "answered " + step.qID, ExpectedVersion: p.Version,
		})
		if err != nil {
			t.Fatalf("AnswerQuestion(%s): %v", step.qID, err)
		}
		if p.Status != step.wantStatus || p.Layer != step.wantLayer {
			t.Fatalf("after %s: got status=%s layer=%s, want status=%s layer=%s", step.qID, p.Status, p.Layer, step.wantStatus, step.wantLayer)
		}
		if len(capturedReqs) != 1 || !capturedReqs[0].FinalizeOnly || capturedReqs[0].Layer != step.wantLayer {
			t.Fatalf("after %s: expected 1 AI call with FinalizeOnly=true layer=%s, got %+v", step.qID, step.wantLayer, capturedReqs)
		}
	}

	// 1b. Pre-answering a future-layer question while on business must not advance early,
	// and subsequently completing the pending required business question MUST still auto-advance to product.
	pOutOfOrder, err := svc.CreatePlan(ctx, appplan.CreatePlanCommand{
		Principal: seller, PlanID: "plan-pregen-2", BUID: "bu-alpha", Title: "Pre-gen Out-of-Order Plan", Goal: "Verify early future-layer answer does not block auto-advance",
	})
	if err != nil {
		t.Fatalf("CreatePlan out-of-order: %v", err)
	}
	capturedReqs = nil
	pOutOfOrder, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: pOutOfOrder.ID, QuestionID: pOutOfOrder.ID + "-q-prod-req",
		OtherText: "pre-answered product required before business", ExpectedVersion: pOutOfOrder.Version,
	})
	if err != nil {
		t.Fatalf("AnswerQuestion(pre-answer prod): %v", err)
	}
	if pOutOfOrder.Status != domain.StatusClarifying || pOutOfOrder.Layer != domain.LayerBusiness {
		t.Fatalf("pre-answering future layer must keep clarifying/business, got %s/%s", pOutOfOrder.Status, pOutOfOrder.Layer)
	}
	if len(capturedReqs) != 0 {
		t.Fatalf("pre-answering future layer must not invoke AI advance, got %+v", capturedReqs)
	}
	pOutOfOrder, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: pOutOfOrder.ID, QuestionID: pOutOfOrder.ID + "-q-biz-req",
		OtherText: "answered business required after future-layer answer", ExpectedVersion: pOutOfOrder.Version,
	})
	if err != nil {
		t.Fatalf("AnswerQuestion(biz after pre-answer prod): %v", err)
	}
	if pOutOfOrder.Status != domain.StatusClarifying || pOutOfOrder.Layer != domain.LayerProduct {
		t.Fatalf("answering pending business required must auto-advance to product even when future-layer question was already answered, got %s/%s", pOutOfOrder.Status, pOutOfOrder.Layer)
	}
	if len(capturedReqs) != 1 || !capturedReqs[0].FinalizeOnly || capturedReqs[0].Layer != domain.LayerProduct {
		t.Fatalf("expected 1 AI call with FinalizeOnly=true layer=product, got %+v", capturedReqs)
	}

	// 2. Contrast: answer optional business question on Ready plan -> reopens to clarifying/business without auto-advancing.
	capturedReqs = nil
	p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
		Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: "plan-pregen-1-q-biz-opt-1",
		OtherText: "reopen via optional business", ExpectedVersion: p.Version,
	})
	if err != nil {
		t.Fatalf("reopen AnswerQuestion(q-biz-opt-1): %v", err)
	}
	if p.Status != domain.StatusClarifying || p.Layer != domain.LayerBusiness {
		t.Fatalf("expected clarifying/business after reopen, got %s/%s", p.Status, p.Layer)
	}
	if len(capturedReqs) != 1 || !capturedReqs[0].FinalizeOnly || capturedReqs[0].Layer != domain.LayerBusiness {
		t.Fatalf("unexpected reopen AI request: %+v", capturedReqs)
	}

	// Answering another optional business question or re-answering already-answered required business question must NOT auto-advance.
	for _, qID := range []string{"plan-pregen-1-q-biz-opt-2", "plan-pregen-1-q-biz-req"} {
		capturedReqs = nil
		p, err = svc.AnswerQuestion(ctx, appplan.AnswerQuestionCommand{
			Principal: seller, BUID: "bu-alpha", PlanID: p.ID, QuestionID: qID,
			OtherText: "reopened edit " + qID, ExpectedVersion: p.Version,
		})
		if err != nil {
			t.Fatalf("AnswerQuestion(%s) after reopen: %v", qID, err)
		}
		if p.Status != domain.StatusClarifying || p.Layer != domain.LayerBusiness {
			t.Fatalf("AnswerQuestion(%s) after reopen must stay clarifying/business, got %s/%s", qID, p.Status, p.Layer)
		}
		if len(capturedReqs) != 0 {
			t.Fatalf("AnswerQuestion(%s) after reopen must not trigger AI advance, got %+v", qID, capturedReqs)
		}
	}

	// Must use AdvancePlanLayer manually step-by-step to return to StatusReady.
	advances := []struct {
		wantStatus domain.Status
		wantLayer  domain.Layer
	}{
		{wantStatus: domain.StatusClarifying, wantLayer: domain.LayerProduct},
		{wantStatus: domain.StatusClarifying, wantLayer: domain.LayerTechnical},
		{wantStatus: domain.StatusReady, wantLayer: domain.LayerTechnical},
	}
	for i, adv := range advances {
		capturedReqs = nil
		p, err = svc.AdvancePlanLayer(ctx, appplan.AdvancePlanLayerCommand{
			Principal: seller, BUID: "bu-alpha", PlanID: p.ID, ExpectedVersion: p.Version,
		})
		if err != nil {
			t.Fatalf("AdvancePlanLayer[%d]: %v", i, err)
		}
		if p.Status != adv.wantStatus || p.Layer != adv.wantLayer {
			t.Fatalf("AdvancePlanLayer[%d]: got %s/%s, want %s/%s", i, p.Status, p.Layer, adv.wantStatus, adv.wantLayer)
		}
		if len(capturedReqs) != 1 || !capturedReqs[0].FinalizeOnly || capturedReqs[0].Layer != adv.wantLayer {
			t.Fatalf("AdvancePlanLayer[%d]: expected FinalizeOnly=true layer=%s, got %+v", i, adv.wantLayer, capturedReqs)
		}
	}
}
