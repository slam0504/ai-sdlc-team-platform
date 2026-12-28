package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	adapteragent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	adapterai "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/planai"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	appops "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/ops"
	appplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domainplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

type memHTTPDelegationTokenStore struct {
	mu     sync.Mutex
	tokens map[string][]identity.AgentTokenMeta
}

func newMemHTTPDelegationTokenStore() *memHTTPDelegationTokenStore {
	return &memHTTPDelegationTokenStore{tokens: make(map[string][]identity.AgentTokenMeta)}
}

func (s *memHTTPDelegationTokenStore) Create(_ context.Context, meta identity.AgentTokenMeta, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[meta.OwnerUserID] = append(s.tokens[meta.OwnerUserID], meta)
	return nil
}

func (s *memHTTPDelegationTokenStore) LookupByHash(context.Context, string) (identity.AgentTokenMeta, error) {
	return identity.AgentTokenMeta{}, portsagent.ErrNotFound
}

func (s *memHTTPDelegationTokenStore) ListByOwner(_ context.Context, ownerUserID string) ([]identity.AgentTokenMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.tokens[ownerUserID]), nil
}

func (s *memHTTPDelegationTokenStore) Revoke(context.Context, string, string, time.Time) error {
	return nil
}

func (s *memHTTPDelegationTokenStore) RevokeAllByOwner(context.Context, string, time.Time) error {
	return nil
}

type httpPlanRendererBridge struct {
	inner *adapteragent.Renderer
}

func (b httpPlanRendererBridge) RenderPlanHandoff(profile agent.Profile, in appplan.PlanHandoffInput, mcpEndpoint string, now time.Time) (appplan.PlanHandoffPackage, error) {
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

type stubHTTPReconciler struct {
	fn func(ctx context.Context, d *domainplan.PlanDelegation) error
}

func (r stubHTTPReconciler) ReconcileDelegation(ctx context.Context, d *domainplan.PlanDelegation) error {
	return r.fn(ctx, d)
}

type memReentrantTxKey struct{}

type reentrantMemTxManager struct {
	base database.TxManager
}

func (m reentrantMemTxManager) WithinTx(ctx context.Context, fn database.TxFunc) error {
	if active, _ := ctx.Value(memReentrantTxKey{}).(bool); active {
		return fn(ctx)
	}
	return m.base.WithinTx(context.WithValue(ctx, memReentrantTxKey{}, true), fn)
}

// @bdd-scenario:PAH_UC1_3
// @bdd-scenario:PAH_UC1_4
// @bdd-scenario:PAH_UC2_1
// @bdd-scenario:PAH_UC2_2
// @bdd-scenario:PAH_UC2_3
// @bdd-scenario:PAH_UC4_2
// @bdd-scenario:PAH_UC5_2
func TestStage2DelegationHandlers_EndToEndContract(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	planRepo := newMemStage2PlanRepo()
	delRepo := testutil.NewMemPlanDelegationRepo()
	decRepo := testutil.NewMemDecisionRepo()
	gateRepo := testutil.NewMemGateRepo()
	es := testutil.NewMemEventStore()
	profiles := testutil.NewMemProfileStore()
	tokens := newMemHTTPDelegationTokenStore()
	txMgr := reentrantMemTxManager{base: testutil.NewMemTxManager(delRepo, es)}
	delRepo.WithGateSources(gateRepo, decRepo)

	snapReader := &stubStage2SnapshotReader{buVis: map[string]string{"bu-alpha": "grp-alpha"}}
	planReg, activeAI, err := adapterai.BuildRegistry(adapterai.Config{})
	if err != nil {
		t.Fatalf("BuildRegistry: %v", err)
	}
	delegationSvc := appplan.NewDelegationService(appplan.DelegationServiceConfig{
		TxManager:      txMgr,
		PlanRepo:       planRepo,
		DelegationRepo: delRepo,
		SnapshotStore:  delRepo,
		GateReader:     delRepo,
		DecisionRepo:   decRepo,
		EventStore:     es,
		ProfileStore:   profiles,
		TokenStore:     tokens,
		PlanRenderer:   httpPlanRendererBridge{inner: adapteragent.NewRenderer()},
		IDGen:          idgen.UUIDv4(),
		MCPEndpoint:    "https://mcp.example.internal/mcp",
		GateRepo:       gateRepo,
	}).WithNow(func() time.Time { return now })

	planSvc := appplan.NewService(
		txMgr, planRepo, snapReader, stubStage2KnowledgeIndex{}, planReg, activeAI, idgen.UUIDv4(),
	).WithPlanReopenHook(delegationSvc.MarkStaleOnPlanReopen)

	opsSvc := appops.NewService(stubStage2OpsRepo{}, appops.NewPlanServiceCreator(planSvc))
	gateSvc := appgate.NewService(txMgr, es, gateRepo, decRepo, testutil.NewMemDirectoryStore(), gate.PolicyMatrix{AuditorReadOnly: true}, idgen.UUIDv4(), idgen.UUIDv4())
	h := NewStage2Handler(Stage2HandlerConfig{
		TxManager:     txMgr,
		PlanSvc:       planSvc,
		OpsSvc:        opsSvc,
		GateSvc:       gateSvc,
		DelegationSvc: delegationSvc,
		Snapshots:     snapReader,
		IdemStore:     testutil.NewMemIdemStore(),
		Authorizer:    authz.NewAuthorizer(gate.PolicyMatrix{AuditorReadOnly: true}),
	})
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)

	_ = decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID: "node-spec-10", BUID: "bu-alpha", NodeType: decision.NodeSpec,
		LifecycleState: decision.StateActive, AggregateVersion: 1,
		Title: "Billing Spec", Summary: "Spec summary", VisibilityGroup: "grp-alpha",
		WhyRefs: []decision.WhyReference{{SourceType: "plan", SourceID: "plan-1", Summary: "Billing"}},
	})
	appliedPlan := domainplan.RehydratePlan(domainplan.RehydratePlanParams{
		ID: "plan-1", BUID: "bu-alpha", Title: "Billing Plan", Goal: "Automate billing",
		DomainPack: domainplan.DomainPackSoftwareSaaS, Status: domainplan.StatusApplied, Layer: domainplan.LayerTechnical,
		VisibilityGroup: "grp-alpha", SourceGroups: []string{"grp-alpha"}, Version: 3,
		CreatedBy: "usr-builder-1", UpdatedBy: "usr-builder-1",
		Questions: []domainplan.Question{
			{ID: "q-biz", Layer: domainplan.LayerBusiness, Prompt: "Goal?", AllowOther: true, Required: true, Status: domainplan.QuestionAnswered},
			{ID: "q-prod", Layer: domainplan.LayerProduct, Prompt: "Flow?", AllowOther: true, Required: true, Status: domainplan.QuestionAnswered},
			{ID: "q-tech", Layer: domainplan.LayerTechnical, Prompt: "Stack?", AllowOther: true, Required: true, Status: domainplan.QuestionAnswered},
		},
		Answers: []domainplan.Answer{
			{QuestionID: "q-biz", OtherText: "Scale", AnsweredBy: "usr-builder-1", AnsweredRole: "builder", AnsweredAt: now},
			{QuestionID: "q-prod", OtherText: "Auto", AnsweredBy: "usr-builder-1", AnsweredRole: "builder", AnsweredAt: now},
			{QuestionID: "q-tech", OtherText: "Go", AnsweredBy: "usr-builder-1", AnsweredRole: "builder", AnsweredAt: now},
		},
		NodeDrafts: []domainplan.NodeDraft{
			{ID: "d1", Title: "Billing Spec", NodeType: decision.NodeSpec, Summary: "Spec", Operation: domainplan.OperationUpsert},
		},
		CreatedAt: now, UpdatedAt: now,
	})
	_ = planRepo.Create(ctx, appliedPlan)

	builder1 := identity.Principal{UserID: "usr-builder-1", Roles: []identity.Role{identity.RoleBuilder}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha"}, Via: identity.ViaWeb}
	builder2 := identity.Principal{UserID: "usr-builder-2", Roles: []identity.Role{identity.RoleBuilder}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha"}, Via: identity.ViaWeb}
	auditor := identity.Principal{UserID: "usr-auditor-1", Roles: []identity.Role{identity.RoleAuditor}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha"}, Via: identity.ViaWeb}
	admin := identity.Principal{UserID: "usr-admin-1", Roles: []identity.Role{identity.RolePlatformAdmin}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha"}, Via: identity.ViaWeb}
	agentUser := identity.Principal{UserID: "usr-agent-1", OwnerUserID: "usr-builder-1", IsAgent: true, Roles: []identity.Role{identity.RoleBuilder}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha"}, Via: identity.ViaMCP}
	otherBU := identity.Principal{UserID: "usr-builder-beta", Roles: []identity.Role{identity.RoleBuilder}, BUIDs: []string{"bu-beta"}, Groups: []string{"grp-alpha"}, Via: identity.ViaWeb}

	for _, uid := range []string{"usr-builder-1", "usr-builder-2"} {
		prof := agent.DefaultProfile(uid, now)
		prof.AgentType = agent.AgentCodex
		_ = profiles.Upsert(ctx, prof)
		_ = tokens.Create(ctx, identity.AgentTokenMeta{
			TokenID: "tok-" + uid, OwnerUserID: uid, Name: "codex",
			Scopes: []string{"mcp:read", "mcp:write"}, ExpiresAt: now.Add(24 * time.Hour), CreatedAt: now,
		}, "hash")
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
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	eligPath := "/api/v1/business-units/bu-alpha/plans/plan-1/delegation-eligibility"
	delPath := "/api/v1/business-units/bu-alpha/plans/plan-1/delegations"

	// 1. 403 for platform_admin and agent on all 3 endpoints; 403 for auditor on GET eligibility and POST delegation (PAH_UC1_4).
	for _, p := range []identity.Principal{admin, agentUser} {
		if rec := doReq(http.MethodGet, eligPath, p, "", "", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("GET eligibility for %s: got %d want 403", p.UserID, rec.Code)
		}
		if rec := doReq(http.MethodPost, delPath, p, "", "", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("POST delegation for %s: got %d want 403", p.UserID, rec.Code)
		}
		if rec := doReq(http.MethodGet, delPath, p, "", "", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("GET delegations for %s: got %d want 403", p.UserID, rec.Code)
		}
	}
	if rec := doReq(http.MethodPost, delPath, auditor, "", "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("POST delegation for auditor: got %d want 403", rec.Code)
	}
	if rec := doReq(http.MethodGet, eligPath, auditor, "", "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("GET eligibility for auditor: got %d want 403 body=%s", rec.Code, rec.Body.String())
	}

	// 2. Cross-BU and missing-group -> 404 (no existence leak).
	noGroup := identity.Principal{UserID: "usr-builder-nogrp", Roles: []identity.Role{identity.RoleBuilder}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-other"}, Via: identity.ViaWeb}
	for _, p := range []identity.Principal{otherBU, noGroup} {
		for _, ep := range []struct{ m, p string }{{http.MethodGet, eligPath}, {http.MethodPost, delPath}, {http.MethodGet, delPath}} {
			if rec := doReq(ep.m, ep.p, p, "", "", nil); rec.Code != http.StatusNotFound {
				t.Fatalf("isolated %s %s %s: got %d want 404 body=%s", p.UserID, ep.m, ep.p, rec.Code, rec.Body.String())
			}
		}
	}

	// 3. Gate expired -> eligibility false with gate_not_passed, POST -> 422 with reasons.
	delRepo.SetPlanGateStates("bu-alpha", "plan-1", []gate.State{gate.StateExpired})
	recElig := doReq(http.MethodGet, eligPath, builder1, "", "", nil)
	if recElig.Code != http.StatusOK {
		t.Fatalf("GET eligibility: got %d want 200 body=%s", recElig.Code, recElig.Body.String())
	}
	var eligResp struct {
		Eligible bool     `json:"eligible"`
		Reasons  []string `json:"reasons"`
	}
	_ = json.Unmarshal(recElig.Body.Bytes(), &eligResp)
	if eligResp.Eligible || !slices.Contains(eligResp.Reasons, "gate_not_passed") {
		t.Fatalf("expected gate_not_passed, got %+v", eligResp)
	}
	rec422 := doReq(http.MethodPost, delPath, builder1, "", "", nil)
	if rec422.Code != http.StatusUnprocessableEntity {
		t.Fatalf("POST delegation with expired gate: got %d want 422 body=%s", rec422.Code, rec422.Body.String())
	}
	var err422 struct {
		Reasons []string `json:"reasons"`
	}
	_ = json.Unmarshal(rec422.Body.Bytes(), &err422)
	if !slices.Contains(err422.Reasons, "gate_not_passed") {
		t.Fatalf("422 body missing reasons: %s", rec422.Body.String())
	}

	// 4. All gates active -> POST 201 Created with zero-PAT Codex handoff; duplicate POST -> 409; builder2 -> 201.
	delRepo.SetPlanGateStates("bu-alpha", "plan-1", []gate.State{gate.StateActive})
	recCreate := doReq(http.MethodPost, delPath, builder1, "", "", nil)
	if recCreate.Code != http.StatusCreated {
		t.Fatalf("POST delegation: got %d want 201 body=%s", recCreate.Code, recCreate.Body.String())
	}
	var createResp struct {
		Delegation struct {
			DelegationID    string   `json:"delegation_id"`
			Status          string   `json:"status"`
			SnapshotVersion int      `json:"snapshot_version"`
			AppliedNodeIDs  []string `json:"applied_node_ids"`
		} `json:"delegation"`
		Handoff struct {
			AgentType       string `json:"agent_type"`
			ConfigFileName  string `json:"config_file_name"`
			ConfigSnippet   string `json:"config_snippet"`
			CommandTemplate string `json:"command_template"`
		} `json:"handoff"`
		Refreshed bool `json:"refreshed"`
	}
	if err := json.Unmarshal(recCreate.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if createResp.Refreshed || createResp.Delegation.Status != "delegated" || createResp.Delegation.SnapshotVersion != 1 {
		t.Fatalf("unexpected createResp: %+v", createResp)
	}
	if createResp.Handoff.AgentType != "codex" || createResp.Handoff.ConfigFileName != "config.toml" ||
		strings.Contains(createResp.Handoff.ConfigSnippet, "pat_") {
		t.Fatalf("unexpected handoff snippet: %+v", createResp.Handoff)
	}

	if recDup := doReq(http.MethodPost, delPath, builder1, "", "", nil); recDup.Code != http.StatusConflict {
		t.Fatalf("duplicate POST delegation: got %d want 409 body=%s", recDup.Code, recDup.Body.String())
	}
	if recB2 := doReq(http.MethodPost, delPath, builder2, "", "", nil); recB2.Code != http.StatusCreated {
		t.Fatalf("builder2 POST delegation: got %d want 201 body=%s", recB2.Code, recB2.Body.String())
	}

	// 5. Reopen plan via HTTP AnswerQuestion -> marks delegations stale & reflected in workspace/overview.
	reopenBody, _ := json.Marshal(map[string]any{
		"question_id": "q-biz", "other_text": "Reopen scope", "answered_role": "builder",
	})
	recAns := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/plans/plan-1/answers", builder1, `"3"`, uuid.NewString(), reopenBody)
	if recAns.Code != http.StatusOK {
		t.Fatalf("reopen AnswerQuestion: got %d want 200 body=%s", recAns.Code, recAns.Body.String())
	}

	// Re-apply status and verify stale delegation refresh returns 200 with snapshot_version=2.
	recList := doReq(http.MethodGet, delPath, builder1, "", "", nil)
	if recList.Code != http.StatusOK {
		t.Fatalf("GET delegations: got %d want 200", recList.Code)
	}
	var listResp struct {
		Items        []map[string]any `json:"items"`
		SyncDegraded bool             `json:"sync_degraded"`
	}
	_ = json.Unmarshal(recList.Body.Bytes(), &listResp)
	if len(listResp.Items) != 1 || listResp.Items[0]["status"] != "stale" {
		t.Fatalf("expected 1 stale delegation, got %+v", listResp)
	}

	// Inject reconciler failure and check workspace/overview surfaces delegation_status=stale and delegation_sync_degraded=true.
	delegationSvc.WithReconciler(stubHTTPReconciler{
		fn: func(context.Context, *domainplan.PlanDelegation) error {
			return errors.New("reconcile failure")
		},
	})
	recOv := doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/workspace/overview", builder1, "", "", nil)
	if recOv.Code != http.StatusOK {
		t.Fatalf("GET workspace/overview: got %d want 200 body=%s", recOv.Code, recOv.Body.String())
	}
	var ov struct {
		PlansSummary struct {
			Items []WorkspacePlanSummaryItem `json:"items"`
		} `json:"plans_summary"`
	}
	if err := json.Unmarshal(recOv.Body.Bytes(), &ov); err != nil || len(ov.PlansSummary.Items) != 1 {
		t.Fatalf("decode overview: err=%v body=%s", err, recOv.Body.String())
	}
	if ov.PlansSummary.Items[0].DelegationStatus != "stale" || !ov.PlansSummary.Items[0].DelegationSyncDegraded || ov.PlansSummary.Items[0].DelegationTotalNodes != 1 {
		t.Fatalf("unexpected overview item delegation fields: %+v", ov.PlansSummary.Items[0])
	}

	// Clear reconciler, mark plan applied again, refresh stale delegation -> 200 OK refreshed=true.
	delegationSvc.WithReconciler(nil)
	pNow, _ := planRepo.GetByID(ctx, "bu-alpha", "plan-1")
	pNow.Status = domainplan.StatusApplied
	_ = planRepo.UpdateWithVersion(ctx, pNow, pNow.Version)
	recRefresh := doReq(http.MethodPost, delPath, builder1, "", "", nil)
	if recRefresh.Code != http.StatusOK {
		t.Fatalf("POST refresh stale delegation: got %d want 200 body=%s", recRefresh.Code, recRefresh.Body.String())
	}
	var refreshResp struct {
		Delegation struct {
			Status          string `json:"status"`
			SnapshotVersion int    `json:"snapshot_version"`
		} `json:"delegation"`
		Refreshed bool `json:"refreshed"`
	}
	_ = json.Unmarshal(recRefresh.Body.Bytes(), &refreshResp)
	if !refreshResp.Refreshed || refreshResp.Delegation.Status != "delegated" || refreshResp.Delegation.SnapshotVersion != 2 {
		t.Fatalf("unexpected refreshResp: %+v", refreshResp)
	}
}
