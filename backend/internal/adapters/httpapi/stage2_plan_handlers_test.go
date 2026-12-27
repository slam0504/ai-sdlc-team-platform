package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	adapterai "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/planai"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	appops "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/ops"
	appplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domainops "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/opsfeedback"
	domainplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	portsops "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/opsfeedback"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

type memStage2PlanRepo struct {
	mu    sync.Mutex
	plans map[string]*domainplan.Plan
}

func newMemStage2PlanRepo() *memStage2PlanRepo {
	return &memStage2PlanRepo{plans: make(map[string]*domainplan.Plan)}
}

func cloneStage2Plan(p *domainplan.Plan) *domainplan.Plan {
	return domainplan.RehydratePlan(domainplan.RehydratePlanParams{
		ID: p.ID, BUID: p.BUID, Title: p.Title, Goal: p.Goal, DomainPack: p.DomainPack,
		Status: p.Status, Layer: p.Layer, VisibilityGroup: p.VisibilityGroup,
		SourceGroups: p.SourceGroups, Version: p.Version, CreatedBy: p.CreatedBy,
		UpdatedBy: p.UpdatedBy, SourceFeedbackID: p.SourceFeedbackID,
		Questions: p.Questions, Answers: p.Answers, NodeDrafts: p.NodeDrafts,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	})
}

func (r *memStage2PlanRepo) Create(_ context.Context, p *domainplan.Plan) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.plans[p.ID] = cloneStage2Plan(p)
	return nil
}

func (r *memStage2PlanRepo) GetByID(_ context.Context, buID, planID string) (*domainplan.Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.plans[planID]
	if !ok || p.BUID != buID {
		return nil, planstore.ErrNotFound
	}
	return cloneStage2Plan(p), nil
}

func (r *memStage2PlanRepo) ListByBU(_ context.Context, buID string) ([]*domainplan.Plan, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*domainplan.Plan
	for _, p := range r.plans {
		if p.BUID == buID {
			out = append(out, cloneStage2Plan(p))
		}
	}
	return out, nil
}

func (r *memStage2PlanRepo) UpdateWithVersion(_ context.Context, p *domainplan.Plan, expectedVersion int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cur, ok := r.plans[p.ID]
	if !ok || cur.BUID != p.BUID {
		return planstore.ErrNotFound
	}
	if cur.Version != expectedVersion {
		return &planstore.VersionConflictError{
			PlanID: p.ID, ExpectedVersion: expectedVersion, CurrentVersion: cur.Version,
		}
	}
	r.plans[p.ID] = cloneStage2Plan(p)
	return nil
}

func (r *memStage2PlanRepo) ListPendingQuestions(_ context.Context, buID string) ([]planstore.PendingQuestionItem, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []planstore.PendingQuestionItem
	for _, p := range r.plans {
		if p.BUID != buID || p.Status != domainplan.StatusClarifying {
			continue
		}
		for _, q := range p.Questions {
			if q.Status == domainplan.QuestionPending {
				out = append(out, planstore.PendingQuestionItem{
					PlanID: p.ID, BUID: p.BUID, PlanTitle: p.Title, PlanStatus: p.Status, PlanLayer: p.Layer,
					VisibilityGroup: p.VisibilityGroup, SourceGroups: slices.Clone(p.SourceGroups), Question: q,
				})
			}
		}
	}
	return out, nil
}

type stubStage2SnapshotReader struct {
	buVis map[string]string
}

func (s *stubStage2SnapshotReader) GetBusinessUnitVisibilityGroup(_ context.Context, buID string) (string, error) {
	v, ok := s.buVis[buID]
	if !ok {
		return "", planstore.ErrNotFound
	}
	return v, nil
}

func (s *stubStage2SnapshotReader) ListDecisionNodes(_ context.Context, _ string) ([]planstore.DecisionNodeSnapshot, error) {
	return nil, nil
}

func (s *stubStage2SnapshotReader) ListImpactEdges(_ context.Context, _ string) ([]decision.ImpactEdge, error) {
	return nil, nil
}

type stubStage2KnowledgeIndex struct{}

func (stubStage2KnowledgeIndex) SearchPermitted(_ context.Context, _ collab.ACLScope, _ string, _ int) ([]collab.KnowledgeChunk, error) {
	return nil, nil
}

type stubStage2OpsRepo struct{}

func (stubStage2OpsRepo) ListWeeklyReports(_ context.Context, _ string) ([]domainops.WeeklyReport, error) {
	return nil, nil
}

func (stubStage2OpsRepo) GetFeedbackItem(_ context.Context, _, _ string) (domainops.FeedbackItem, error) {
	return domainops.FeedbackItem{}, portsops.ErrNotFound
}

func (stubStage2OpsRepo) UpsertWeeklyReport(_ context.Context, _ domainops.WeeklyReport) error {
	return nil
}

func (stubStage2OpsRepo) MarkFeedbackLinkedToPlan(_ context.Context, _, _, _ string) error {
	return nil
}

type stubStage2PlanCreator struct{}

func (stubStage2PlanCreator) CreatePlan(_ context.Context, _ portsops.CreatePlanInput) (*domainplan.Plan, error) {
	return nil, nil
}

type stubStage2GateRepo struct{}

func (stubStage2GateRepo) LockTargetForDecision(_ context.Context, _, _ string) error { return nil }
func (stubStage2GateRepo) UpsertGate(_ context.Context, _ auditstore.GateDecisionView) error {
	return nil
}
func (stubStage2GateRepo) GetGate(_ context.Context, _ string, _ gate.GateDecisionID) (auditstore.GateDecisionView, error) {
	return auditstore.GateDecisionView{}, auditstore.ErrNotFound
}
func (stubStage2GateRepo) ListGates(_ context.Context, _ string) ([]auditstore.GateDecisionView, error) {
	return nil, nil
}
func (stubStage2GateRepo) FindLatestActiveGate(_ context.Context, _, _ string, _ gate.GateID) (auditstore.GateDecisionView, bool, error) {
	return auditstore.GateDecisionView{}, false, nil
}
func (stubStage2GateRepo) ListGatesForTarget(_ context.Context, _, _ string) ([]auditstore.GateDecisionView, error) {
	return nil, nil
}

func newTestStage2PlanMux(t *testing.T) (*http.ServeMux, *memStage2PlanRepo) {
	t.Helper()
	repo := newMemStage2PlanRepo()
	snaps := &stubStage2SnapshotReader{buVis: map[string]string{"bu-alpha": "grp-alpha-core"}}
	reg := adapterai.NewRegistry()
	_ = reg.Register("mock", adapterai.NewMockConsultant(""))
	planSvc := appplan.NewService(noopTxManager{}, repo, snaps, stubStage2KnowledgeIndex{}, reg, "mock", idgen.UUIDv4())
	opsSvc := appops.NewService(stubStage2OpsRepo{}, stubStage2PlanCreator{})
	gateSvc := appgate.NewService(noopTxManager{}, nil, stubStage2GateRepo{}, nil, nil, gate.PolicyMatrix{}, idgen.UUIDv4(), idgen.UUIDv4())

	h := NewStage2Handler(Stage2HandlerConfig{
		TxManager:  noopTxManager{},
		PlanSvc:    planSvc,
		OpsSvc:     opsSvc,
		GateSvc:    gateSvc,
		Snapshots:  snaps,
		IdemStore:  newMemIdempotencyStore(),
		Authorizer: authz.NewAuthorizer(gate.PolicyMatrix{}),
		Resolver:   ContextPrincipalResolver{},
	})
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	return mux, repo
}

func TestStage2PlanHandlers_SkipAdvanceReopen_And_OverviewCounts(t *testing.T) {
	t.Parallel()
	mux, _ := newTestStage2PlanMux(t)

	seller := identity.Principal{
		UserID: "usr-seller",
		Roles:  []identity.Role{identity.RoleSeller},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
	}
	restrictedSeller := identity.Principal{
		UserID: "usr-seller-exec",
		Roles:  []identity.Role{identity.RoleSeller},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core", "grp-exec"},
	}
	auditor := identity.Principal{
		UserID: "usr-auditor",
		Roles:  []identity.Role{identity.RoleAuditor},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core", "grp-exec"},
	}

	doReq := func(method, path string, p identity.Principal, ifMatch, idemKey string, body []byte) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		req = req.WithContext(WithPrincipal(req.Context(), p))
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		if idemKey != "" {
			req.Header.Set("Idempotency-Key", idemKey)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. Create a restricted plan (visibility_group=grp-exec).
	createBody, _ := json.Marshal(map[string]any{
		"title":            "HTTP Skip & Advance Plan",
		"goal":             "Verify skip, reopen, manual advance, and overview counts",
		"visibility_group": "grp-exec",
	})
	recCreate := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/plans", restrictedSeller, `"0"`, uuid.NewString(), createBody)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("create plan: status=%d body=%s", recCreate.Code, recCreate.Body.String())
	}
	var p planResponse
	if err := json.Unmarshal(recCreate.Body.Bytes(), &p); err != nil {
		t.Fatalf("decode created plan: %v", err)
	}

	var requiredBizID, optionalBizID string
	for _, q := range p.Questions {
		if q.Layer == "business" && q.Required {
			requiredBizID = q.ID
		} else if q.Layer == "business" && !q.Required {
			optionalBizID = q.ID
		}
	}
	if requiredBizID == "" || optionalBizID == "" {
		t.Fatalf("expected required and optional business questions, got %+v", p.Questions)
	}

	skipURL := "/api/v1/business-units/bu-alpha/plans/" + p.PlanID + "/questions/" + optionalBizID + "/skip"
	advURL := "/api/v1/business-units/bu-alpha/plans/" + p.PlanID + "/advance-layer"

	// 2. 403 Forbidden: role without write permission & Group ACL violation on skip and advance-layer.
	if rec := doReq(http.MethodPost, skipURL, auditor, `"1"`, uuid.NewString(), []byte("{}")); rec.Code != http.StatusForbidden {
		t.Fatalf("auditor skip: got %d want 403 body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, skipURL, seller, `"1"`, uuid.NewString(), []byte("{}")); rec.Code != http.StatusForbidden {
		t.Fatalf("group ACL skip: got %d want 403 body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, advURL, auditor, `"1"`, uuid.NewString(), []byte("{}")); rec.Code != http.StatusForbidden {
		t.Fatalf("auditor advance-layer: got %d want 403 body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, advURL, seller, `"1"`, uuid.NewString(), []byte("{}")); rec.Code != http.StatusForbidden {
		t.Fatalf("group ACL advance-layer: got %d want 403 body=%s", rec.Code, rec.Body.String())
	}

	// 3. 409 Conflict: If-Match "0" or stale ETag on skip and advance-layer.
	if rec := doReq(http.MethodPost, skipURL, restrictedSeller, `"0"`, uuid.NewString(), []byte("{}")); rec.Code != http.StatusConflict {
		t.Fatalf("skip If-Match 0: got %d want 409 body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, skipURL, restrictedSeller, `"99"`, uuid.NewString(), []byte("{}")); rec.Code != http.StatusConflict {
		t.Fatalf("skip stale If-Match: got %d want 409 body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, advURL, restrictedSeller, `"0"`, uuid.NewString(), nil); rec.Code != http.StatusConflict {
		t.Fatalf("advance If-Match 0: got %d want 409 body=%s", rec.Code, rec.Body.String())
	}
	if rec := doReq(http.MethodPost, advURL, restrictedSeller, `"99"`, uuid.NewString(), nil); rec.Code != http.StatusConflict {
		t.Fatalf("advance stale If-Match: got %d want 409 body=%s", rec.Code, rec.Body.String())
	}

	// 4. 422 Unprocessable Entity: advance-layer while required business question pending, and skip required question.
	if rec := doReq(http.MethodPost, advURL, restrictedSeller, p.ETag, uuid.NewString(), nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("advance before required answered: got %d want 422 body=%s", rec.Code, rec.Body.String())
	}
	reqSkipURL := "/api/v1/business-units/bu-alpha/plans/" + p.PlanID + "/questions/" + requiredBizID + "/skip"
	if rec := doReq(http.MethodPost, reqSkipURL, restrictedSeller, p.ETag, uuid.NewString(), []byte("{}")); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("skip required question: got %d want 422 body=%s", rec.Code, rec.Body.String())
	}

	// 5. 200 OK: skip optional question with empty body + Idempotency-Key replay.
	skipIdem := uuid.NewString()
	recSkip := doReq(http.MethodPost, skipURL, restrictedSeller, p.ETag, skipIdem, nil)
	if recSkip.Code != http.StatusOK {
		t.Fatalf("skip optional: got %d want 200 body=%s", recSkip.Code, recSkip.Body.String())
	}
	var afterSkip planResponse
	if err := json.Unmarshal(recSkip.Body.Bytes(), &afterSkip); err != nil {
		t.Fatalf("decode skip response: %v", err)
	}
	if recSkip.Header().Get("ETag") != afterSkip.ETag || afterSkip.Version <= p.Version || afterSkip.Status != "clarifying" {
		t.Fatalf("unexpected skip response headers/version: header=%q resp=%+v", recSkip.Header().Get("ETag"), afterSkip)
	}
	// Replay with {} (canonical match to empty body) returns same 200 and ETag.
	recSkipReplay := doReq(http.MethodPost, skipURL, restrictedSeller, p.ETag, skipIdem, []byte("{}"))
	if recSkipReplay.Code != http.StatusOK || recSkipReplay.Header().Get("ETag") != afterSkip.ETag {
		t.Fatalf("skip idempotent replay: code=%d etag=%q body=%s", recSkipReplay.Code, recSkipReplay.Header().Get("ETag"), recSkipReplay.Body.String())
	}

	// 6. Overview counts: pending_questions excludes skipped, answered_questions=0, skipped_questions=1.
	recOv := doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/workspace/overview", restrictedSeller, "", "", nil)
	if recOv.Code != http.StatusOK {
		t.Fatalf("overview: got %d want 200 body=%s", recOv.Code, recOv.Body.String())
	}
	var ov struct {
		PlansSummary struct {
			PendingQuestions int `json:"pending_questions"`
			Items            []struct {
				PlanID            string `json:"plan_id"`
				PendingQuestions  int    `json:"pending_questions"`
				AnsweredQuestions int    `json:"answered_questions"`
				SkippedQuestions  int    `json:"skipped_questions"`
				TotalQuestions    int    `json:"total_questions"`
			} `json:"items"`
		} `json:"plans_summary"`
	}
	if err := json.Unmarshal(recOv.Body.Bytes(), &ov); err != nil || len(ov.PlansSummary.Items) != 1 {
		t.Fatalf("decode overview: err=%v body=%s", err, recOv.Body.String())
	}
	item := ov.PlansSummary.Items[0]
	if item.PendingQuestions != 1 || item.AnsweredQuestions != 0 || item.SkippedQuestions != 1 || item.TotalQuestions != 2 || ov.PlansSummary.PendingQuestions != 1 {
		t.Fatalf("unexpected overview question counts: summary=%d item=%+v", ov.PlansSummary.PendingQuestions, item)
	}

	// 7. Complete all three layers -> ready, reopen via AnswerQuestion -> clarifying/business, then advance-layer -> product -> technical -> ready.
	p = afterSkip
	for _, layer := range []string{"business", "product", "technical"} {
		var qid string
		for _, q := range p.Questions {
			if q.Layer == layer && q.Required {
				qid = q.ID
				break
			}
		}
		ansBody, _ := json.Marshal(map[string]any{"question_id": qid, "other_text": "ans-" + layer, "answered_role": "seller"})
		recAns := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/answers", restrictedSeller, p.ETag, uuid.NewString(), ansBody)
		if recAns.Code != http.StatusOK || json.Unmarshal(recAns.Body.Bytes(), &p) != nil {
			t.Fatalf("answer %s: code=%d body=%s", layer, recAns.Code, recAns.Body.String())
		}
	}
	if p.Status != "ready" {
		t.Fatalf("expected ready after 3 required answers, got %s", p.Status)
	}

	reopenBody, _ := json.Marshal(map[string]any{"question_id": requiredBizID, "other_text": "reopened-biz", "answered_role": "seller"})
	recReopen := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/answers", restrictedSeller, p.ETag, uuid.NewString(), reopenBody)
	if recReopen.Code != http.StatusOK || json.Unmarshal(recReopen.Body.Bytes(), &p) != nil {
		t.Fatalf("reopen answer: code=%d body=%s", recReopen.Code, recReopen.Body.String())
	}
	if p.Status != "clarifying" || p.Layer != "business" {
		t.Fatalf("expected clarifying/business after reopen, got %s/%s", p.Status, p.Layer)
	}

	for _, want := range []struct{ status, layer string }{
		{"clarifying", "product"},
		{"clarifying", "technical"},
		{"ready", "technical"},
	} {
		advIdem := uuid.NewString()
		recAdv := doReq(http.MethodPost, advURL, restrictedSeller, p.ETag, advIdem, []byte("{}"))
		if recAdv.Code != http.StatusOK {
			t.Fatalf("advance-layer to %s/%s: code=%d body=%s", want.status, want.layer, recAdv.Code, recAdv.Body.String())
		}
		var advanced planResponse
		if err := json.Unmarshal(recAdv.Body.Bytes(), &advanced); err != nil {
			t.Fatalf("decode advance-layer response: %v", err)
		}
		if recAdv.Header().Get("ETag") != advanced.ETag || advanced.Status != want.status || advanced.Layer != want.layer {
			t.Fatalf("advance-layer got (%s,%s) etag=%q, want (%s,%s)", advanced.Status, advanced.Layer, recAdv.Header().Get("ETag"), want.status, want.layer)
		}
		// Idempotent replay of advance-layer returns exact same response.
		recAdvReplay := doReq(http.MethodPost, advURL, restrictedSeller, p.ETag, advIdem, nil)
		if recAdvReplay.Code != http.StatusOK || recAdvReplay.Header().Get("ETag") != advanced.ETag {
			t.Fatalf("advance-layer replay: code=%d etag=%q", recAdvReplay.Code, recAdvReplay.Header().Get("ETag"))
		}
		p = advanced
	}
}
