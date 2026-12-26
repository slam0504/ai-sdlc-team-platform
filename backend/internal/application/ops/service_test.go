package ops_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	appops "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/ops"
	planapp "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/opsfeedback"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	ports "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/opsfeedback"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planai"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

type memOpsRepo struct {
	mu          sync.Mutex
	reports     map[string]domain.WeeklyReport
	linkedPlans map[string]string
	listCalls   int
	getCalls    int
	markCalls   int
	forceLeakBU string
	markFailErr error
}

func newMemOpsRepo() *memOpsRepo {
	return &memOpsRepo{
		reports:     make(map[string]domain.WeeklyReport),
		linkedPlans: make(map[string]string),
	}
}

func (r *memOpsRepo) ListWeeklyReports(_ context.Context, buID string) ([]domain.WeeklyReport, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.listCalls++
	var out []domain.WeeklyReport
	for _, rep := range r.reports {
		if rep.BUID == buID || (r.forceLeakBU != "" && rep.BUID == r.forceLeakBU) {
			cp := rep
			cp.Metrics = slices.Clone(rep.Metrics)
			cp.Items = slices.Clone(rep.Items)
			out = append(out, cp)
		}
	}
	return out, nil
}

func (r *memOpsRepo) GetFeedbackItem(_ context.Context, buID, itemID string) (domain.FeedbackItem, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.getCalls++
	for _, rep := range r.reports {
		if rep.BUID != buID && (r.forceLeakBU == "" || rep.BUID != r.forceLeakBU) {
			continue
		}
		for _, it := range rep.Items {
			if it.ID == itemID {
				return it, nil
			}
		}
	}
	return domain.FeedbackItem{}, ports.ErrNotFound
}

func (r *memOpsRepo) UpsertWeeklyReport(_ context.Context, report domain.WeeklyReport) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := report
	cp.Metrics = slices.Clone(report.Metrics)
	cp.Items = slices.Clone(report.Items)
	r.reports[report.ID] = cp
	return nil
}

func (r *memOpsRepo) MarkFeedbackLinkedToPlan(_ context.Context, buID, itemID, planID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.markCalls++
	if r.markFailErr != nil {
		return r.markFailErr
	}
	for repID, rep := range r.reports {
		if rep.BUID != buID {
			continue
		}
		for i, it := range rep.Items {
			if it.ID == itemID {
				planned, err := it.MarkPlanned()
				if err != nil {
					return err
				}
				rep.Items[i] = planned
				r.reports[repID] = rep
				r.linkedPlans[itemID] = planID
				return nil
			}
		}
	}
	return ports.ErrNotFound
}

type fakePlanCreator struct {
	mu      sync.Mutex
	calls   []ports.CreatePlanInput
	failErr error
	nextSeq int
}

func (f *fakePlanCreator) CreatePlan(_ context.Context, in ports.CreatePlanInput) (*plan.Plan, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, in)
	if f.failErr != nil {
		return nil, f.failErr
	}
	f.nextSeq++
	visGroup := in.VisibilityGroup
	if visGroup == "" {
		visGroup = "grp-alpha-core"
	}
	return plan.NewPlan(plan.NewPlanParams{
		ID:               "plan-from-ops-1",
		BUID:             in.BUID,
		Title:            in.Title,
		Goal:             in.Goal,
		VisibilityGroup:  visGroup,
		CallerGroups:     in.Principal.Groups,
		CreatedBy:        in.Principal.UserID,
		SourceFeedbackID: in.SourceFeedbackID,
		Questions: []plan.Question{{
			ID: "q-1", Layer: plan.LayerBusiness, Prompt: "Confirm SLA impact",
			AllowOther: true, TargetRole: "seller", Required: true, Status: plan.QuestionPending,
		}},
		Now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC),
	})
}

func seedFakeRepo(t *testing.T, repo *memOpsRepo) {
	t.Helper()
	week := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)

	alphaOpen, err := domain.NewFeedbackItem(domain.NewFeedbackItemParams{
		ID:            "fb-alpha-1",
		BUID:          "bu-alpha",
		WeekStart:     week,
		Source:        "support_ticket",
		Category:      "onboarding_friction",
		Severity:      domain.SeverityHigh,
		Title:         "Enterprise SAML friction",
		Summary:       "14% of trials drop on certificate step.",
		MetricDelta:   "-14% trial-to-paid",
		SuggestedGoal: "Add pre-flight SAML validation",
		Status:        domain.StatusOpen,
	})
	if err != nil {
		t.Fatalf("alphaOpen: %v", err)
	}
	alphaClosed, err := domain.NewFeedbackItem(domain.NewFeedbackItemParams{
		ID:        "fb-alpha-closed",
		BUID:      "bu-alpha",
		WeekStart: week,
		Source:    "telemetry_alert",
		Category:  "latency",
		Severity:  domain.SeverityLow,
		Title:     "Old latency spike",
		Summary:   "Already mitigated",
		Status:    domain.StatusResolved,
	})
	if err != nil {
		t.Fatalf("alphaClosed: %v", err)
	}
	alphaRep, err := domain.NewWeeklyReport(domain.NewWeeklyReportParams{
		ID:        "rep-alpha-w52",
		BUID:      "bu-alpha",
		WeekStart: week,
		Title:     "Alpha Ops Pulse",
		Summary:   "SAML friction detected",
		Metrics:   []domain.MetricSnapshot{{Name: "Trial Activation", Value: "62%", Delta: "-14%"}},
		Items:     []domain.FeedbackItem{alphaOpen, alphaClosed},
	})
	if err != nil {
		t.Fatalf("alphaRep: %v", err)
	}
	_ = repo.UpsertWeeklyReport(context.Background(), alphaRep)

	betaOpen, err := domain.NewFeedbackItem(domain.NewFeedbackItemParams{
		ID:        "fb-beta-1",
		BUID:      "bu-beta",
		WeekStart: week,
		Source:    "customer_interview",
		Category:  "pilot",
		Severity:  domain.SeverityMedium,
		Title:     "Beta sandbox reset UX",
		Summary:   "Need dry-run preview",
		Status:    domain.StatusOpen,
	})
	if err != nil {
		t.Fatalf("betaOpen: %v", err)
	}
	betaRep, err := domain.NewWeeklyReport(domain.NewWeeklyReportParams{
		ID:        "rep-beta-w52",
		BUID:      "bu-beta",
		WeekStart: week,
		Title:     "Beta Ops Pulse",
		Summary:   "Pilot reset feedback",
		Items:     []domain.FeedbackItem{betaOpen},
	})
	if err != nil {
		t.Fatalf("betaRep: %v", err)
	}
	_ = repo.UpsertWeeklyReport(context.Background(), betaRep)
}

func TestService_AC3_SwappablePort_WeeklyReportAndOneClickPlan(t *testing.T) {
	ctx := context.Background()
	repo := newMemOpsRepo()
	seedFakeRepo(t, repo)
	plans := &fakePlanCreator{}
	svc := appops.NewService(repo, plans)

	opsUser := identity.Principal{
		UserID: "usr-ops-1",
		Roles:  []identity.Role{identity.RoleOperations},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-ops", "grp-alpha-core"},
	}

	reports, err := svc.ListWeeklyReports(ctx, opsUser, "bu-alpha")
	if err != nil {
		t.Fatalf("ListWeeklyReports: %v", err)
	}
	if len(reports) != 1 || reports[0].ID != "rep-alpha-w52" || len(reports[0].Items) != 2 {
		t.Fatalf("unexpected reports: %+v", reports)
	}

	created, err := svc.StartPlanFromFeedback(ctx, opsUser, "bu-alpha", "fb-alpha-1", "grp-alpha-core")
	if err != nil {
		t.Fatalf("StartPlanFromFeedback: %v", err)
	}
	if created.ID != "plan-from-ops-1" || created.BUID != "bu-alpha" || created.SourceFeedbackID != "fb-alpha-1" {
		t.Fatalf("created plan mismatch: %+v", created)
	}
	if len(plans.calls) != 1 {
		t.Fatalf("PlanCreator calls = %d, want 1", len(plans.calls))
	}
	if plans.calls[0].Goal != "Add pre-flight SAML validation" || plans.calls[0].WhyContext == "" {
		t.Fatalf("PlanCreator seed context missing: %+v", plans.calls[0])
	}
	if repo.linkedPlans["fb-alpha-1"] != created.ID {
		t.Fatalf("linkedPlans[fb-alpha-1] = %q, want %q", repo.linkedPlans["fb-alpha-1"], created.ID)
	}
	updatedItem, err := repo.GetFeedbackItem(ctx, "bu-alpha", "fb-alpha-1")
	if err != nil || updatedItem.Status != domain.StatusPlanned {
		t.Fatalf("feedback item status = %s (err=%v), want planned", updatedItem.Status, err)
	}
}

func TestService_CrossBUForbidden_And_NoWrites(t *testing.T) {
	ctx := context.Background()
	repo := newMemOpsRepo()
	seedFakeRepo(t, repo)
	plans := &fakePlanCreator{}
	svc := appops.NewService(repo, plans)

	alphaOnly := identity.Principal{
		UserID: "usr-alpha-seller",
		Roles:  []identity.Role{identity.RoleSeller},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
	}

	// Cross-BU ListWeeklyReports -> Forbidden (403), zero repo calls
	if _, err := svc.ListWeeklyReports(ctx, alphaOnly, "bu-beta"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("cross-BU ListWeeklyReports err = %v, want CodeForbidden", err)
	}
	if repo.listCalls != 0 {
		t.Fatalf("cross-BU ListWeeklyReports touched repository (%d calls)", repo.listCalls)
	}

	// Cross-BU StartPlanFromFeedback -> Forbidden (403), zero reads & zero writes
	if _, err := svc.StartPlanFromFeedback(ctx, alphaOnly, "bu-beta", "fb-beta-1", ""); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("cross-BU StartPlanFromFeedback err = %v, want CodeForbidden", err)
	}
	if repo.getCalls != 0 || repo.markCalls != 0 || len(plans.calls) != 0 {
		t.Fatalf("cross-BU StartPlanFromFeedback leaked side effects: get=%d mark=%d planCalls=%d", repo.getCalls, repo.markCalls, len(plans.calls))
	}

	// Requesting a bu-beta feedback_id under authorized bu-alpha -> NotFound (404), zero writes
	if _, err := svc.StartPlanFromFeedback(ctx, alphaOnly, "bu-alpha", "fb-beta-1", ""); errorsx.CodeOf(err) != errorsx.CodeNotFound {
		t.Fatalf("wrong-BU item lookup err = %v, want CodeNotFound", err)
	}
	if repo.markCalls != 0 || len(plans.calls) != 0 {
		t.Fatalf("wrong-BU item triggered writes: mark=%d planCalls=%d", repo.markCalls, len(plans.calls))
	}

	// Defense-in-depth: faulty repo leaking bu-beta item on bu-alpha query -> Forbidden (403), zero writes
	repo.forceLeakBU = "bu-beta"
	if _, err := svc.ListWeeklyReports(ctx, alphaOnly, "bu-alpha"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("leaked report in ListWeeklyReports err = %v, want CodeForbidden", err)
	}
	if _, err := svc.StartPlanFromFeedback(ctx, alphaOnly, "bu-alpha", "fb-beta-1", ""); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("leaked item in StartPlanFromFeedback err = %v, want CodeForbidden", err)
	}
	if repo.markCalls != 0 || len(plans.calls) != 0 {
		t.Fatalf("defense-in-depth failed to block writes: mark=%d planCalls=%d", repo.markCalls, len(plans.calls))
	}
}

func TestService_AuditorAndSecurityBoundaries(t *testing.T) {
	ctx := context.Background()
	repo := newMemOpsRepo()
	seedFakeRepo(t, repo)
	plans := &fakePlanCreator{}
	svc := appops.NewService(repo, plans)

	auditor := identity.Principal{
		UserID: "usr-audit-1",
		Roles:  []identity.Role{identity.RoleAuditor},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
	}

	// Auditor CAN read authorized BU reports, CANNOT read unauthorized BU
	if reps, err := svc.ListWeeklyReports(ctx, auditor, "bu-alpha"); err != nil || len(reps) != 1 {
		t.Fatalf("auditor ListWeeklyReports(bu-alpha) = (%d, %v), want (1, nil)", len(reps), err)
	}
	if _, err := svc.ListWeeklyReports(ctx, auditor, "bu-beta"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("auditor cross-BU ListWeeklyReports err = %v, want CodeForbidden", err)
	}

	// Auditor CANNOT start Plan from feedback
	if _, err := svc.StartPlanFromFeedback(ctx, auditor, "bu-alpha", "fb-alpha-1", "grp-alpha-core"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("auditor StartPlanFromFeedback err = %v, want CodeForbidden", err)
	}

	// platform_admin & agent rejected Forbidden
	admin := identity.Principal{UserID: "usr-admin", Roles: []identity.Role{identity.RolePlatformAdmin}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}
	if _, err := svc.ListWeeklyReports(ctx, admin, "bu-alpha"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("platform_admin ListWeeklyReports err = %v, want CodeForbidden", err)
	}
	if _, err := svc.StartPlanFromFeedback(ctx, admin, "bu-alpha", "fb-alpha-1", "grp-alpha-core"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("platform_admin StartPlanFromFeedback err = %v, want CodeForbidden", err)
	}

	agent := identity.Principal{UserID: "agt-1", OwnerUserID: "usr-ops-1", IsAgent: true, Roles: []identity.Role{identity.RoleOperations}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}
	if _, err := svc.ListWeeklyReports(ctx, agent, "bu-alpha"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("agent ListWeeklyReports err = %v, want CodeForbidden", err)
	}
	if _, err := svc.StartPlanFromFeedback(ctx, agent, "bu-alpha", "fb-alpha-1", "grp-alpha-core"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("agent StartPlanFromFeedback err = %v, want CodeForbidden", err)
	}

	// Closed feedback & unauthorized visibilityGroup rejected before PlanCreator
	opsUser := identity.Principal{UserID: "usr-ops-1", Roles: []identity.Role{identity.RoleOperations}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}}
	if _, err := svc.StartPlanFromFeedback(ctx, opsUser, "bu-alpha", "fb-alpha-1", "grp-exec"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("unauthorized visibilityGroup err = %v, want CodeForbidden", err)
	}
	var rv *ddd.RuleViolation
	if _, err := svc.StartPlanFromFeedback(ctx, opsUser, "bu-alpha", "fb-alpha-closed", "grp-alpha-core"); !errors.As(err, &rv) || rv.Code != "FEEDBACK_CLOSED" {
		t.Fatalf("closed feedback err = %v, want FEEDBACK_CLOSED", err)
	}
	if len(plans.calls) != 0 || repo.markCalls != 0 {
		t.Fatalf("rejected calls triggered writes: planCalls=%d mark=%d", len(plans.calls), repo.markCalls)
	}

	// PlanCreator failure does not mark feedback linked
	plans.failErr = errorsx.New(errorsx.CodeUnavailable, "ai unavailable")
	if _, err := svc.StartPlanFromFeedback(ctx, opsUser, "bu-alpha", "fb-alpha-1", "grp-alpha-core"); errorsx.CodeOf(err) != errorsx.CodeUnavailable {
		t.Fatalf("PlanCreator failure err = %v, want CodeUnavailable", err)
	}
	if repo.markCalls != 0 {
		t.Fatalf("failed PlanCreator still called MarkFeedbackLinkedToPlan (%d times)", repo.markCalls)
	}
}

func TestService_MarkFeedbackLinkedToPlanFailure(t *testing.T) {
	ctx := context.Background()
	repo := newMemOpsRepo()
	seedFakeRepo(t, repo)
	plans := &fakePlanCreator{}
	svc := appops.NewService(repo, plans)

	opsUser := identity.Principal{
		UserID: "usr-ops-1",
		Roles:  []identity.Role{identity.RoleOperations},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
	}

	repo.markFailErr = errorsx.New(errorsx.CodeInternal, "db write conflict")
	created, err := svc.StartPlanFromFeedback(ctx, opsUser, "bu-alpha", "fb-alpha-1", "grp-alpha-core")
	if errorsx.CodeOf(err) != errorsx.CodeInternal {
		t.Fatalf("StartPlanFromFeedback err = %v, want CodeInternal", err)
	}
	if created != nil {
		t.Fatalf("expected nil plan on MarkFeedbackLinkedToPlan failure, got %+v", created)
	}
	if repo.markCalls != 1 {
		t.Fatalf("markCalls = %d, want 1", repo.markCalls)
	}
	item, err := repo.GetFeedbackItem(ctx, "bu-alpha", "fb-alpha-1")
	if err != nil || item.Status != domain.StatusOpen {
		t.Fatalf("feedback item status = %s (err=%v), want open", item.Status, err)
	}
}

type memPlanRepoForOps struct {
	mu    sync.Mutex
	plans map[string]*plan.Plan
}

func (r *memPlanRepoForOps) Create(_ context.Context, p *plan.Plan) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plans[p.ID] = clonePlanForTest(p)
	return nil
}

func (r *memPlanRepoForOps) GetByID(_ context.Context, buID, planID string) (*plan.Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.plans[planID]
	if !ok || p.BUID != buID {
		return nil, planstore.ErrNotFound
	}
	return clonePlanForTest(p), nil
}

func (r *memPlanRepoForOps) ListByBU(_ context.Context, buID string) ([]*plan.Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*plan.Plan
	for _, p := range r.plans {
		if p.BUID == buID {
			out = append(out, clonePlanForTest(p))
		}
	}
	return out, nil
}

func (r *memPlanRepoForOps) UpdateWithVersion(_ context.Context, p *plan.Plan, expectedVersion int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur, ok := r.plans[p.ID]
	if !ok || cur.BUID != p.BUID {
		return planstore.ErrNotFound
	}
	if cur.Version != expectedVersion {
		return &planstore.VersionConflictError{PlanID: p.ID, ExpectedVersion: expectedVersion, CurrentVersion: cur.Version}
	}
	r.plans[p.ID] = clonePlanForTest(p)
	return nil
}

func (r *memPlanRepoForOps) ListPendingQuestions(_ context.Context, _ string) ([]planstore.PendingQuestionItem, error) {
	return nil, nil
}

func clonePlanForTest(p *plan.Plan) *plan.Plan {
	return plan.RehydratePlan(plan.RehydratePlanParams{
		ID: p.ID, BUID: p.BUID, Title: p.Title, Goal: p.Goal,
		Status: p.Status, Layer: p.Layer, VisibilityGroup: p.VisibilityGroup,
		SourceGroups: p.SourceGroups, Version: p.Version,
		CreatedBy: p.CreatedBy, UpdatedBy: p.UpdatedBy,
		SourceFeedbackID: p.SourceFeedbackID, Questions: p.Questions,
		Answers: p.Answers, NodeDrafts: p.NodeDrafts,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	})
}

type memSnapshotReaderForOps struct {
	buVis map[string]string
}

func (s *memSnapshotReaderForOps) GetBusinessUnitVisibilityGroup(_ context.Context, buID string) (string, error) {
	v, ok := s.buVis[buID]
	if !ok {
		return "", planstore.ErrNotFound
	}
	return v, nil
}

func (s *memSnapshotReaderForOps) ListDecisionNodes(_ context.Context, _ string) ([]planstore.DecisionNodeSnapshot, error) {
	return nil, nil
}

func (s *memSnapshotReaderForOps) ListImpactEdges(_ context.Context, _ string) ([]decision.ImpactEdge, error) {
	return nil, nil
}

type stubKnowledgeIndexForOps struct {
	chunks []collab.KnowledgeChunk
}

func (idx *stubKnowledgeIndexForOps) SearchPermitted(_ context.Context, scope collab.ACLScope, _ string, _ int) ([]collab.KnowledgeChunk, error) {
	var out []collab.KnowledgeChunk
	for _, ch := range idx.chunks {
		if collab.ChunkAllowedByScope(ch, scope) {
			out = append(out, ch)
		}
	}
	return out, nil
}

type deterministicPlanConsultant struct {
	requests []planai.GenerateRequest
}

func (c *deterministicPlanConsultant) Generate(_ context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
	c.requests = append(c.requests, req)
	return planai.GenerateResult{
		Provider: "mock",
		Model:    "deterministic-ops-test",
		Questions: []plan.Question{{
			ID:               fmt.Sprintf("%s-q-biz-1", req.PlanID),
			Layer:            plan.LayerBusiness,
			Prompt:           fmt.Sprintf("Confirm enterprise SLA scope for %s", req.Title),
			Options:          []plan.Option{{ID: "ent", Label: "Enterprise", Description: "Enterprise tier"}},
			AllowMultiSelect: true,
			AllowOther:       true,
			TargetRole:       "seller",
			Required:         true,
			Status:           plan.QuestionPending,
		}},
		NodeDrafts: []plan.NodeDraft{{
			ID:         fmt.Sprintf("%s-draft-goal", req.PlanID),
			Title:      req.Title,
			NodeType:   decision.NodeGoal,
			Summary:    req.Goal,
			WhyContext: req.SourceFeedbackID,
			Operation:  plan.OperationUpsert,
		}},
	}, nil
}

type stubPlanRegistry struct {
	consultants map[string]planai.Consultant
}

func (r *stubPlanRegistry) Register(name string, consultant planai.Consultant) error {
	r.consultants[name] = consultant
	return nil
}

func (r *stubPlanRegistry) Resolve(name string) (planai.Consultant, error) {
	c, ok := r.consultants[name]
	if !ok {
		return nil, fmt.Errorf("consultant %q not registered", name)
	}
	return c, nil
}

func (r *stubPlanRegistry) Names() []string {
	out := make([]string, 0, len(r.consultants))
	for k := range r.consultants {
		out = append(out, k)
	}
	return out
}

func TestService_IntegrationWithPlanService(t *testing.T) {
	ctx := context.Background()
	opsRepo := newMemOpsRepo()
	seedFakeRepo(t, opsRepo)

	planRepo := &memPlanRepoForOps{plans: make(map[string]*plan.Plan)}
	snaps := &memSnapshotReaderForOps{buVis: map[string]string{"bu-alpha": "grp-alpha-core"}}
	idx := &stubKnowledgeIndexForOps{
		chunks: []collab.KnowledgeChunk{
			{NodeID: "node-alpha-sla", BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core", Title: "Enterprise SLA"},
		},
	}
	consultant := &deterministicPlanConsultant{}
	reg := &stubPlanRegistry{consultants: map[string]planai.Consultant{"mock": consultant}}

	planSvc := planapp.NewService(nil, planRepo, snaps, idx, reg, "mock", idgen.UUIDv4())
	planCreator := appops.NewPlanServiceCreator(planSvc)
	opsSvc := appops.NewService(opsRepo, planCreator)

	opsUser := identity.Principal{
		UserID: "usr-ops-1",
		Roles:  []identity.Role{identity.RoleOperations},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-ops", "grp-alpha-core"},
	}

	created, err := opsSvc.StartPlanFromFeedback(ctx, opsUser, "bu-alpha", "fb-alpha-1", "grp-alpha-core")
	if err != nil {
		t.Fatalf("StartPlanFromFeedback via real plan.Service: %v", err)
	}
	if created.BUID != "bu-alpha" || created.SourceFeedbackID != "fb-alpha-1" || created.VisibilityGroup != "grp-alpha-core" {
		t.Fatalf("created plan metadata mismatch: %+v", created)
	}
	if created.Status != plan.StatusClarifying || created.Layer != plan.LayerBusiness {
		t.Fatalf("created plan status/layer = %s/%s, want clarifying/business", created.Status, created.Layer)
	}
	if !strings.Contains(created.Goal, "Add pre-flight SAML validation") || !strings.Contains(created.Goal, "OpsFeedback[fb-alpha-1]") {
		t.Fatalf("created plan goal missing seed goal or why context: %q", created.Goal)
	}
	if len(created.Questions) != 1 || created.Questions[0].Layer != plan.LayerBusiness {
		t.Fatalf("expected business-layer interview question, got %+v", created.Questions)
	}
	if len(consultant.requests) != 1 || consultant.requests[0].SourceFeedbackID != "fb-alpha-1" {
		t.Fatalf("consultant did not receive SourceFeedbackID: %+v", consultant.requests)
	}

	persistedPlan, err := planSvc.GetPlan(ctx, opsUser, "bu-alpha", created.ID)
	if err != nil {
		t.Fatalf("planSvc.GetPlan: %v", err)
	}
	if persistedPlan.SourceFeedbackID != "fb-alpha-1" || len(persistedPlan.Questions) != 1 {
		t.Fatalf("persisted plan mismatch: %+v", persistedPlan)
	}

	updatedItem, err := opsRepo.GetFeedbackItem(ctx, "bu-alpha", "fb-alpha-1")
	if err != nil || updatedItem.Status != domain.StatusPlanned {
		t.Fatalf("feedback status = %s (err=%v), want planned", updatedItem.Status, err)
	}
	if opsRepo.linkedPlans["fb-alpha-1"] != created.ID {
		t.Fatalf("linkedPlans[fb-alpha-1] = %q, want %q", opsRepo.linkedPlans["fb-alpha-1"], created.ID)
	}
}
