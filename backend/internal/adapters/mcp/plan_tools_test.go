package mcp_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	adapteragent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/directory"
	mcpadapter "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/mcp"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/authsvc"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domainplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil/httpharness"
)

type planMCPTestEnv struct {
	srv      *httptest.Server
	es       *postgres.EventStore
	auth     *postgres.AuthStore
	decRepo  *postgres.DecisionRepository
	decSvc   *appdecision.Service
	planRepo *postgres.PlanRepository
	delRepo  *postgres.PlanDelegationRepository
	now      time.Time
}

func setupPlanMCPTestEnv(t *testing.T) *planMCPTestEnv {
	t.Helper()
	pool := testutil.NewTestDB(t)
	ctx := context.Background()

	txMgr := pgxdb.NewTxManager(pool)
	es := postgres.NewEventStore(pool)
	idem := postgres.NewIdempotencyStore(pool)
	decRepo := postgres.NewDecisionRepository(pool)
	gateRepo := postgres.NewGateRepository(pool)
	authStore := postgres.NewAuthStore(pool)
	profileStore := postgres.NewAgentProfileStore(pool)
	planRepo := postgres.NewPlanRepository(pool)
	delRepo := postgres.NewPlanDelegationRepository(pool)

	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve caller path")
	}
	repoRoot, err := filepath.Abs(filepath.Join(filepath.Dir(file), "..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	if err := directory.LoadMockDirectory(ctx, filepath.Join(repoRoot, "seed", "mock_directory.yaml"), authStore, decRepo); err != nil {
		t.Fatalf("load mock directory: %v", err)
	}

	jwtSecret := []byte(strings.Repeat("k", 32))
	jwtVerifier, err := platform.NewHMACJWTVerifier(jwtSecret, "test-iss")
	if err != nil {
		t.Fatalf("NewHMACJWTVerifier: %v", err)
	}
	ulidGen := platform.NewULIDGenerator()
	authSvc := authsvc.NewService(authsvc.Config{
		TxManager:     txMgr,
		Directory:     authStore,
		Tokens:        authStore,
		JWTVerifier:   jwtVerifier,
		SessionSigner: platform.NewHMACSessionSigner(jwtSecret, "test-iss"),
		Issuer:        "test-iss",
		IDGen:         ulidGen,
	})

	matrix := gate.PolicyMatrix{DefaultDecision: "deny", Rules: map[gate.GateID]gate.PolicyRule{}}
	decSvc := appdecision.NewService(txMgr, es, decRepo, ulidGen, idgen.UUIDv4())
	gateSvc := appgate.NewService(txMgr, es, gateRepo, decRepo, authStore, matrix, ulidGen, idgen.UUIDv4())
	agentSvc := appagent.NewService(
		profileStore,
		adapteragent.NewRenderer(),
		txMgr,
		es,
		idem,
		decRepo,
		gateRepo,
		decSvc,
		gateSvc,
		ulidGen,
		"http://localhost/mcp",
	).WithPlanDelegation(planRepo, delRepo, delRepo)

	srv := httptest.NewServer(mcpadapter.NewHTTPHandler(authSvc, agentSvc))
	t.Cleanup(srv.Close)

	return &planMCPTestEnv{
		srv:      srv,
		es:       es,
		auth:     authStore,
		decRepo:  decRepo,
		decSvc:   decSvc,
		planRepo: planRepo,
		delRepo:  delRepo,
		now:      time.Now().UTC().Truncate(time.Microsecond),
	}
}

func (e *planMCPTestEnv) createPAT(t *testing.T, tokenID, ownerUserID string, scopes []string) string {
	t.Helper()
	raw := "pat_" + strings.ReplaceAll(uuid.NewString(), "-", "") + strings.Repeat("a", 8)
	sum := sha256.Sum256([]byte(raw))
	if err := e.auth.Create(context.Background(), identity.AgentTokenMeta{
		TokenID:     tokenID,
		OwnerUserID: ownerUserID,
		Name:        "test-" + tokenID,
		Scopes:      scopes,
		ExpiresAt:   e.now.Add(24 * time.Hour),
		CreatedAt:   e.now,
	}, hex.EncodeToString(sum[:])); err != nil {
		t.Fatalf("create PAT %s: %v", tokenID, err)
	}
	return raw
}

func (e *planMCPTestEnv) seedPlanAndDelegation(
	t *testing.T,
	buID, planID, visGroup string,
	sourceGroups []string,
	ownerUserID, delegationID string,
	nodeIDs []string,
) *domainplan.PlanDelegation {
	t.Helper()
	ctx := context.Background()

	p := domainplan.RehydratePlan(domainplan.RehydratePlanParams{
		ID:              planID,
		BUID:            buID,
		Title:           "Plan " + planID,
		Goal:            "Goal for " + planID,
		DomainPack:      domainplan.DomainPackSoftwareSaaS,
		Status:          domainplan.StatusApplied,
		Layer:           domainplan.LayerTechnical,
		VisibilityGroup: visGroup,
		SourceGroups:    sourceGroups,
		Version:         1,
		CreatedBy:       ownerUserID,
		UpdatedBy:       ownerUserID,
		CreatedAt:       e.now,
		UpdatedAt:       e.now,
	})
	if err := e.planRepo.Create(ctx, p); err != nil {
		t.Fatalf("create plan %s: %v", planID, err)
	}

	del, err := domainplan.NewPlanDelegation(domainplan.NewPlanDelegationParams{
		ID:             delegationID,
		PlanID:         planID,
		BUID:           buID,
		OwnerUserID:    ownerUserID,
		AppliedNodeIDs: nodeIDs,
		Now:            e.now,
	})
	if err != nil {
		t.Fatalf("new delegation: %v", err)
	}
	if err := e.delRepo.Create(ctx, del); err != nil {
		t.Fatalf("create delegation %s: %v", delegationID, err)
	}

	nodes := make([]plandelegation.SpecNodeSnapshot, 0, len(nodeIDs))
	for _, nid := range nodeIDs {
		nodes = append(nodes, plandelegation.SpecNodeSnapshot{
			NodeID:         nid,
			NodeType:       "spec",
			Title:          "Spec " + nid,
			Summary:        "Summary " + nid,
			LifecycleState: "Active",
			Version:        1,
			Rules:          []string{"R1-" + nid},
			CornerCases:    []string{"C1-" + nid},
			WhyRefs:        []decision.WhyReference{{SourceType: "plan", SourceID: planID, Summary: "Why " + nid}},
			Gates:          []agent.GateStatusSummary{{GateDecisionID: "gd-" + nid, GateID: "Gate1", State: "active"}},
		})
	}
	if err := e.delRepo.SaveSnapshot(ctx, plandelegation.SpecSnapshot{
		PlanID:          planID,
		DelegationID:    delegationID,
		SnapshotVersion: 1,
		BUID:            buID,
		Title:           p.Title,
		Goal:            p.Goal,
		AppliedNodeIDs:  slices.Clone(del.AppliedNodeIDs),
		Nodes:           nodes,
		CreatedAt:       e.now,
	}); err != nil {
		t.Fatalf("save snapshot v1: %v", err)
	}
	return del
}

// @bdd-scenario:PAH_UC3_1
// @bdd-scenario:PAH_UC4_1
// @bdd-scenario:PAH_UC5_1
func TestPlanMCP_PostgresIntegrationEndToEnd(t *testing.T) {
	env := setupPlanMCPTestEnv(t)
	ctx := context.Background()

	builderPAT := env.createPAT(t, "tok-builder-pg", "usr-alpha-builder", []string{"mcp:read", "mcp:write"})

	// 1. Verify tools/list exposes all 10 canonical tools (6 existing + 4 plan tools)
	reqList, _ := http.NewRequest(http.MethodPost, env.srv.URL+"/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	reqList.Header.Set("Authorization", "Bearer "+builderPAT)
	reqList.Header.Set("Content-Type", "application/json")
	reqList.Header.Set("Accept", "application/json, text/event-stream")
	respList, err := http.DefaultClient.Do(reqList)
	if err != nil {
		t.Fatalf("tools/list: %v", err)
	}
	defer respList.Body.Close()
	if respList.StatusCode != http.StatusOK {
		t.Fatalf("tools/list status = %d", respList.StatusCode)
	}
	var listOut struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.NewDecoder(respList.Body).Decode(&listOut); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	toolNames := make([]string, 0, len(listOut.Result.Tools))
	for _, tl := range listOut.Result.Tools {
		toolNames = append(toolNames, tl.Name)
	}
	for _, want := range agent.ValidToolNames() {
		if !slices.Contains(toolNames, want) {
			t.Fatalf("tools/list missing %q: got %v", want, toolNames)
		}
	}

	// 2. Seed applied Plan & Delegation with 2 nodes
	del := env.seedPlanAndDelegation(
		t, "bu-alpha", "plan-pg-1", "grp-alpha-core", []string{"grp-alpha-core"},
		"usr-alpha-builder", "pdel-pg-1", []string{"node-pg-a", "node-pg-b"},
	)

	// 3. plan.read_spec
	stSpec, rpcSpec, rawSpec := httpharness.DoMCP(t, env.srv.URL, builderPAT, agent.ToolPlanReadSpec, map[string]any{
		"bu_id":   "bu-alpha",
		"plan_id": "plan-pg-1",
	})
	if stSpec != http.StatusOK || rpcSpec.Result == nil || rpcSpec.Result.IsError {
		t.Fatalf("plan.read_spec failed: st=%d body=%s", stSpec, string(rawSpec))
	}
	var specOut appagent.PlanReadSpecResult
	if err := json.Unmarshal(rpcSpec.Result.StructuredContent, &specOut); err != nil {
		t.Fatalf("unmarshal plan.read_spec: %v", err)
	}
	if specOut.DelegationID != del.ID || specOut.SnapshotVersion != 1 || len(specOut.Nodes) != 2 {
		t.Fatalf("unexpected plan.read_spec: %+v", specOut)
	}

	// 4. plan.read_changes v1 -> base_snapshot_version=0, all nodes added
	stChg1, rpcChg1, rawChg1 := httpharness.DoMCP(t, env.srv.URL, builderPAT, agent.ToolPlanReadChanges, map[string]any{
		"bu_id":   "bu-alpha",
		"plan_id": "plan-pg-1",
	})
	if stChg1 != http.StatusOK || rpcChg1.Result == nil || rpcChg1.Result.IsError {
		t.Fatalf("plan.read_changes v1 failed: st=%d body=%s", stChg1, string(rawChg1))
	}
	var chg1Out appagent.PlanReadChangesResult
	_ = json.Unmarshal(rpcChg1.Result.StructuredContent, &chg1Out)
	if chg1Out.BaseSnapshotVersion != 0 || chg1Out.CurrentSnapshotVersion != 1 || len(chg1Out.AddedNodes) != 2 || chg1Out.IsStale {
		t.Fatalf("unexpected plan.read_changes v1: %+v", chg1Out)
	}

	// 5. plan.start_build -> building (and idempotent replay)
	startKey := uuid.NewString()
	stStart, rpcStart, rawStart := httpharness.DoMCP(t, env.srv.URL, builderPAT, agent.ToolPlanStartBuild, map[string]any{
		"bu_id":           "bu-alpha",
		"plan_id":         "plan-pg-1",
		"owner_user_id":   "usr-alpha-builder",
		"idempotency_key": startKey,
	})
	if stStart != http.StatusOK || rpcStart.Result == nil || rpcStart.Result.IsError {
		t.Fatalf("plan.start_build failed: st=%d body=%s", stStart, string(rawStart))
	}
	var startOut appagent.PlanStartBuildResult
	_ = json.Unmarshal(rpcStart.Result.StructuredContent, &startOut)
	if startOut.Status != "building" {
		t.Fatalf("plan.start_build status = %q, want building", startOut.Status)
	}
	stStartRep, rpcStartRep, _ := httpharness.DoMCP(t, env.srv.URL, builderPAT, agent.ToolPlanStartBuild, map[string]any{
		"bu_id":           "bu-alpha",
		"plan_id":         "plan-pg-1",
		"owner_user_id":   "usr-alpha-builder",
		"idempotency_key": startKey,
	})
	if stStartRep != http.StatusOK || rpcStartRep.Result == nil || rpcStartRep.Result.IsError {
		t.Fatalf("plan.start_build replay failed: st=%d", stStartRep)
	}

	// 6. plan.submit_evidence for node-pg-a -> stays building; node-pg-b -> delivered
	stEv1, rpcEv1, rawEv1 := httpharness.DoMCP(t, env.srv.URL, builderPAT, agent.ToolPlanSubmitEvidence, map[string]any{
		"bu_id":           "bu-alpha",
		"plan_id":         "plan-pg-1",
		"node_id":         "node-pg-a",
		"owner_user_id":   "usr-alpha-builder",
		"idempotency_key": uuid.NewString(),
		"commit_sha":      strings.Repeat("a", 40),
		"pr_ref":          "PR#10",
		"summary":         "First node done",
	})
	if stEv1 != http.StatusOK || rpcEv1.Result == nil || rpcEv1.Result.IsError {
		t.Fatalf("plan.submit_evidence(node-pg-a) failed: st=%d body=%s", stEv1, string(rawEv1))
	}
	var ev1Out appagent.PlanSubmitEvidenceResult
	_ = json.Unmarshal(rpcEv1.Result.StructuredContent, &ev1Out)
	if ev1Out.Status != "building" || ev1Out.BecameDelivered {
		t.Fatalf("after 1/2 nodes expected building & !became_delivered: %+v", ev1Out)
	}

	stEv2, rpcEv2, rawEv2 := httpharness.DoMCP(t, env.srv.URL, builderPAT, agent.ToolPlanSubmitEvidence, map[string]any{
		"bu_id":           "bu-alpha",
		"plan_id":         "plan-pg-1",
		"node_id":         "node-pg-b",
		"owner_user_id":   "usr-alpha-builder",
		"idempotency_key": uuid.NewString(),
		"commit_sha":      strings.Repeat("b", 40),
		"pr_ref":          "PR#11",
		"summary":         "Second node done",
	})
	if stEv2 != http.StatusOK || rpcEv2.Result == nil || rpcEv2.Result.IsError {
		t.Fatalf("plan.submit_evidence(node-pg-b) failed: st=%d body=%s", stEv2, string(rawEv2))
	}
	var ev2Out appagent.PlanSubmitEvidenceResult
	_ = json.Unmarshal(rpcEv2.Result.StructuredContent, &ev2Out)
	if ev2Out.Status != "delivered" || !ev2Out.BecameDelivered || !slices.Equal(ev2Out.CompletedNodeIDs, []string{"node-pg-a", "node-pg-b"}) {
		t.Fatalf("after 2/2 nodes expected delivered: %+v", ev2Out)
	}

	// Verify audit events & hash chain integrity
	evts, err := env.es.ListAggregateEvents(ctx, domainplan.AggregateTypePlanDelegation, del.ID)
	if err != nil || len(evts) != 4 {
		t.Fatalf("expected 4 delegation events (BuildStarted, 2x NodeCompleted, Delivered), got %d err=%v", len(evts), err)
	}
	for _, ev := range evts {
		if ev.Actor.Role != identity.RoleAgent || ev.Actor.Via != identity.ViaMCP || ev.Actor.OwnerUserID != "usr-alpha-builder" {
			t.Fatalf("event %s actor = %+v, want role=agent via=mcp owner=usr-alpha-builder", ev.EventType, ev.Actor)
		}
	}
	chainRes, err := env.es.VerifyHashChain(ctx)
	if err != nil || !chainRes.Valid {
		t.Fatalf("VerifyHashChain valid=%v err=%v note=%s", chainRes.Valid, err, chainRes.FailureNote)
	}

	// 7. Reopen stale & v2 snapshot diff via Postgres SnapshotStore
	del2 := env.seedPlanAndDelegation(
		t, "bu-alpha", "plan-pg-2", "grp-alpha-core", []string{"grp-alpha-core"},
		"usr-alpha-builder", "pdel-pg-2", []string{"node-r1"},
	)
	expVer := del2.Version
	_ = del2.MarkStale(env.now.Add(time.Minute))
	_ = env.delRepo.UpdateWithVersion(ctx, del2, expVer)

	stStale, rpcStale, _ := httpharness.DoMCP(t, env.srv.URL, builderPAT, agent.ToolPlanReadChanges, map[string]any{
		"bu_id":   "bu-alpha",
		"plan_id": "plan-pg-2",
	})
	if stStale != http.StatusOK || rpcStale.Result == nil || rpcStale.Result.IsError {
		t.Fatalf("plan.read_changes(stale) failed: st=%d", stStale)
	}
	var staleOut appagent.PlanReadChangesResult
	_ = json.Unmarshal(rpcStale.Result.StructuredContent, &staleOut)
	if !staleOut.IsStale {
		t.Fatalf("expected IsStale=true, got %+v", staleOut)
	}

	expVer = del2.Version
	_ = del2.RefreshSnapshot([]string{"node-r1", "node-r2"}, env.now.Add(2*time.Minute))
	_ = env.delRepo.UpdateWithVersion(ctx, del2, expVer)
	_ = env.delRepo.SaveSnapshot(ctx, plandelegation.SpecSnapshot{
		PlanID:          "plan-pg-2",
		DelegationID:    del2.ID,
		SnapshotVersion: 2,
		BUID:            "bu-alpha",
		Title:           "Plan plan-pg-2 v2",
		Goal:            "Goal v2",
		AppliedNodeIDs:  []string{"node-r1", "node-r2"},
		Nodes: []plandelegation.SpecNodeSnapshot{
			{
				NodeID: "node-r1", NodeType: "spec", Title: "Spec node-r1", Summary: "Updated summary",
				LifecycleState: "Active", Version: 2, Rules: []string{"R1-node-r1"}, CornerCases: []string{"C1-node-r1"},
				WhyRefs: []decision.WhyReference{{SourceType: "plan", SourceID: "plan-pg-2", Summary: "Why node-r1"}},
				Gates:   []agent.GateStatusSummary{{GateDecisionID: "gd-node-r1", GateID: "Gate1", State: "active"}},
			},
			{
				NodeID: "node-r2", NodeType: "spec", Title: "Spec node-r2", Summary: "New node",
				LifecycleState: "Active", Version: 1, Rules: []string{}, CornerCases: []string{},
			},
		},
		CreatedAt: env.now.Add(2 * time.Minute),
	})
	stV2, rpcV2, _ := httpharness.DoMCP(t, env.srv.URL, builderPAT, agent.ToolPlanReadChanges, map[string]any{
		"bu_id":   "bu-alpha",
		"plan_id": "plan-pg-2",
	})
	if stV2 != http.StatusOK || rpcV2.Result == nil || rpcV2.Result.IsError {
		t.Fatalf("plan.read_changes(v2) failed: st=%d", stV2)
	}
	var v2Out appagent.PlanReadChangesResult
	_ = json.Unmarshal(rpcV2.Result.StructuredContent, &v2Out)
	if v2Out.BaseSnapshotVersion != 1 || v2Out.CurrentSnapshotVersion != 2 || len(v2Out.AddedNodes) != 1 || len(v2Out.ModifiedNodes) != 1 {
		t.Fatalf("unexpected v2 diff: %+v", v2Out)
	}
	if !slices.Equal(v2Out.ModifiedNodes[0].ChangedFields, []string{"summary", "version"}) {
		t.Fatalf("unexpected v2 changed_fields: %v", v2Out.ModifiedNodes[0].ChangedFields)
	}
}

// @bdd-scenario:PAH_UC3_2
func TestPlanMCP_PostgresNegativeACLsAndAuditorCompatibility(t *testing.T) {
	env := setupPlanMCPTestEnv(t)
	ctx := context.Background()

	// Seed a promise for auditor promise.read & goal.get_snapshot regressions
	sellerActor, err := identity.NewActor("usr-eason-seller", identity.RoleSeller, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}
	promiseNode, err := env.decSvc.CreateNode(ctx, appdecision.CreateNodeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		NodeType:        "promise",
		Title:           "Regression Promise",
		Summary:         "Auditor read regression",
		OwnerUserID:     sellerActor.UserID,
		OwnerRole:       string(sellerActor.Role),
		VisibilityGroup: "grp-alpha-core",
		WhyRefs: []decision.WhyReference{{
			SourceType:        "meeting",
			SnapshotCASDigest: "sha256:" + strings.Repeat("a", 64),
			SourceID:          "meet-reg-1",
			Summary:           "Why regression",
			CapturedAt:        env.now,
		}},
		Rules:       []string{"Rule 1"},
		CornerCases: []string{"Corner 1"},
		Actor:       sellerActor,
	})
	if err != nil {
		t.Fatalf("create promise node: %v", err)
	}

	env.seedPlanAndDelegation(
		t, "bu-alpha", "plan-acl-open", "grp-alpha-core", []string{"grp-alpha-core"},
		"usr-alpha-builder", "pdel-acl-open", []string{"node-acl-1"},
	)
	env.seedPlanAndDelegation(
		t, "bu-alpha", "plan-acl-vis", "grp-exec", []string{"grp-alpha-core"},
		"usr-alpha-builder", "pdel-acl-vis", []string{"node-acl-1"},
	)
	env.seedPlanAndDelegation(
		t, "bu-alpha", "plan-acl-src", "grp-alpha-core", []string{"grp-alpha-core", "grp-finance"},
		"usr-alpha-builder", "pdel-acl-src", []string{"node-acl-1"},
	)
	revDel := env.seedPlanAndDelegation(
		t, "bu-alpha", "plan-acl-revoked", "grp-alpha-core", []string{"grp-alpha-core"},
		"usr-alpha-builder", "pdel-acl-revoked", []string{"node-acl-1"},
	)
	expVer := revDel.Version
	_ = revDel.Revoke(env.now)
	_ = env.delRepo.UpdateWithVersion(ctx, revDel, expVer)

	env.seedPlanAndDelegation(
		t, "bu-beta", "plan-acl-beta", "grp-beta-core", []string{"grp-beta-core"},
		"usr-beta-builder", "pdel-acl-beta", []string{"node-acl-b"},
	)

	builder1PAT := env.createPAT(t, "tok-b1-acl", "usr-alpha-builder", []string{"mcp:read", "mcp:write"})
	builder2PAT := env.createPAT(t, "tok-b2-acl", "usr-alpha-builder-2", []string{"mcp:read", "mcp:write"})
	adminPAT := env.createPAT(t, "tok-adm-acl", "usr-platform-admin", []string{"mcp:read", "mcp:write"})
	auditorPAT := env.createPAT(t, "tok-aud-acl", "usr-audit-viewer", []string{"mcp:read", "mcp:write"})

	// 1. platform_admin PAT -> HTTP 403
	stAdmin, _, _ := httpharness.DoMCP(t, env.srv.URL, adminPAT, agent.ToolPlanReadSpec, map[string]any{
		"bu_id":   "bu-alpha",
		"plan_id": "plan-acl-open",
	})
	if stAdmin != http.StatusForbidden {
		t.Fatalf("platform_admin status = %d, want 403", stAdmin)
	}

	// 2. auditor PAT: promise.read & goal.get_snapshot work, plan writes fail, plan reads fail without leaking existence
	stProm, rpcProm, rawProm := httpharness.DoMCP(t, env.srv.URL, auditorPAT, agent.ToolPromiseRead, map[string]any{"bu_id": "bu-alpha"})
	if stProm != http.StatusOK || rpcProm.Result == nil || rpcProm.Result.IsError {
		t.Fatalf("auditor promise.read regression failed: st=%d body=%s", stProm, string(rawProm))
	}
	stSnap, rpcSnap, rawSnap := httpharness.DoMCP(t, env.srv.URL, builder1PAT, agent.ToolGoalGetSnapshot, map[string]any{
		"bu_id":     "bu-alpha",
		"plan_link": "bu://bu-alpha/nodes/" + string(promiseNode.NodeID),
	})
	if stSnap != http.StatusOK || rpcSnap.Result == nil || rpcSnap.Result.IsError {
		t.Fatalf("builder goal.get_snapshot regression failed: st=%d body=%s", stSnap, string(rawSnap))
	}
	stAudStart, rpcAudStart, _ := httpharness.DoMCP(t, env.srv.URL, auditorPAT, agent.ToolPlanStartBuild, map[string]any{
		"bu_id":           "bu-alpha",
		"plan_id":         "plan-acl-open",
		"owner_user_id":   "usr-audit-viewer",
		"idempotency_key": uuid.NewString(),
	})
	if stAudStart != http.StatusOK || rpcAudStart.Result == nil || !rpcAudStart.Result.IsError {
		t.Fatalf("auditor plan.start_build must fail")
	}
	stAudEv, rpcAudEv, _ := httpharness.DoMCP(t, env.srv.URL, auditorPAT, agent.ToolPlanSubmitEvidence, map[string]any{
		"bu_id":           "bu-alpha",
		"plan_id":         "plan-acl-open",
		"node_id":         "node-acl-1",
		"owner_user_id":   "usr-audit-viewer",
		"idempotency_key": uuid.NewString(),
		"commit_sha":      strings.Repeat("a", 40),
		"pr_ref":          "PR#99",
	})
	if stAudEv != http.StatusOK || rpcAudEv.Result == nil || !rpcAudEv.Result.IsError {
		t.Fatalf("auditor plan.submit_evidence must fail")
	}

	// 3. Baseline missing plan error text (must match unauthorized cases to prevent Plan existence leak)
	_, rpcMissing, _ := httpharness.DoMCP(t, env.srv.URL, builder1PAT, agent.ToolPlanReadSpec, map[string]any{
		"bu_id":   "bu-alpha",
		"plan_id": "plan-never-existed",
	})
	if rpcMissing.Result == nil || !rpcMissing.Result.IsError {
		t.Fatalf("missing plan must return error")
	}
	wantErrText := httpharness.MCPErrorText(rpcMissing)

	for _, tc := range []struct {
		name   string
		pat    string
		buID   string
		planID string
	}{
		{"non-owner builder2", builder2PAT, "bu-alpha", "plan-acl-open"},
		{"revoked delegation", builder1PAT, "bu-alpha", "plan-acl-revoked"},
		{"visibility_group mismatch", builder1PAT, "bu-alpha", "plan-acl-vis"},
		{"source_groups mismatch", builder1PAT, "bu-alpha", "plan-acl-src"},
		{"auditor read plan", auditorPAT, "bu-alpha", "plan-acl-open"},
	} {
		_, rpc, _ := httpharness.DoMCP(t, env.srv.URL, tc.pat, agent.ToolPlanReadSpec, map[string]any{
			"bu_id":   tc.buID,
			"plan_id": tc.planID,
		})
		if rpc.Result == nil || !rpc.Result.IsError {
			t.Fatalf("%s unexpectedly succeeded", tc.name)
		}
		if got := httpharness.MCPErrorText(rpc); got != wantErrText {
			t.Fatalf("%s error leaked info: got %q, want %q", tc.name, got, wantErrText)
		}
	}

	// 4. Cross-BU denied
	_, rpcCross, _ := httpharness.DoMCP(t, env.srv.URL, builder1PAT, agent.ToolPlanReadSpec, map[string]any{
		"bu_id":   "bu-beta",
		"plan_id": "plan-acl-beta",
	})
	if rpcCross.Result == nil || !rpcCross.Result.IsError {
		t.Fatalf("cross-BU plan.read_spec must fail")
	}
	if strings.Contains(httpharness.MCPErrorText(rpcCross), "plan-acl-beta") {
		t.Fatalf("cross-BU error leaked plan_id: %s", httpharness.MCPErrorText(rpcCross))
	}
}
