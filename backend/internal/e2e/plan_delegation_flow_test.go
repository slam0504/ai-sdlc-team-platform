package e2e_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	pgadapter "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	domainplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil/httpharness"
)

type e2eApplyResponse struct {
	Plan         s2PlanResp `json:"plan"`
	AppliedNodes []struct {
		DraftID string `json:"draft_id"`
		Node    struct {
			NodeID           string `json:"node_id"`
			NodeType         string `json:"node_type"`
			Title            string `json:"title"`
			AggregateVersion int64  `json:"aggregate_version"`
		} `json:"node"`
	} `json:"applied_nodes"`
	OpenedGates []struct {
		GateDecisionID    string `json:"gate_decision_id"`
		GateID            string `json:"gate_id"`
		TargetAggregateID string `json:"target_aggregate_id"`
		AggregateVersion  int64  `json:"aggregate_version"`
	} `json:"opened_gates"`
}

type e2eDelegationDTO struct {
	DelegationID     string   `json:"delegation_id"`
	PlanID           string   `json:"plan_id"`
	BUID             string   `json:"bu_id"`
	OwnerUserID      string   `json:"owner_user_id"`
	Status           string   `json:"status"`
	SnapshotVersion  int      `json:"snapshot_version"`
	AppliedNodeIDs   []string `json:"applied_node_ids"`
	StartedNodeIDs   []string `json:"started_node_ids"`
	CompletedNodeIDs []string `json:"completed_node_ids"`
	Version          int64    `json:"version"`
	SyncError        string   `json:"sync_error"`
	SyncDegraded     bool     `json:"sync_degraded"`
}

type e2eCreateDelegationResp struct {
	Delegation e2eDelegationDTO `json:"delegation"`
	Handoff    struct {
		AgentType       string `json:"agent_type"`
		ConfigSnippet   string `json:"config_snippet"`
		CommandTemplate string `json:"command_template"`
	} `json:"handoff"`
	Refreshed bool `json:"refreshed"`
}

type e2eListDelegationsResp struct {
	Items        []e2eDelegationDTO `json:"items"`
	SyncDegraded bool               `json:"sync_degraded"`
}

func setupAgentProfileAndPAT(t *testing.T, env *s2Env, jwt, agentType, patName string) string {
	t.Helper()
	stProf, _, bodyProf := env.doJSON(t, http.MethodPut, "/api/v1/me/agent-profile", jwt, nil, map[string]any{
		"agent_type":              agentType,
		"workspace_path_template": "~/workspace/{bu_id}",
		"output_format":           "markdown",
	})
	if stProf != http.StatusOK {
		t.Fatalf("PUT /api/v1/me/agent-profile failed: status=%d body=%s", stProf, string(bodyProf))
	}
	stPAT, _, bodyPAT := env.doJSON(t, http.MethodPost, "/api/v1/me/tokens", jwt, nil, map[string]any{
		"name":   patName,
		"scopes": []string{"mcp:read", "mcp:write"},
	})
	if stPAT != http.StatusCreated {
		t.Fatalf("POST /api/v1/me/tokens failed: status=%d body=%s", stPAT, string(bodyPAT))
	}
	var patOut struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(bodyPAT, &patOut); err != nil || !strings.HasPrefix(patOut.Token, "pat_") {
		t.Fatalf("invalid minted PAT response: err=%v body=%s", err, string(bodyPAT))
	}
	return patOut.Token
}

func createAppliedNodesPlan(
	t *testing.T,
	env *s2Env,
	sellerJWT, ownerJWT string,
	title string,
	nodeType string,
	nodeTitles []string,
) (s2PlanResp, []string) {
	t.Helper()
	p := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{
		"title": title,
		"goal":  "Deliver " + title,
	})
	p = env.advanceAllLayers(t, sellerJWT, "seller", "bu-alpha", p)

	env.mustExec(t, `DELETE FROM plan_node_drafts WHERE plan_id = $1`, p.PlanID)
	for i, nt := range nodeTitles {
		env.mustExec(
			t,
			`INSERT INTO plan_node_drafts (draft_id, plan_id, title, node_type, summary, why_context, operation, active_paying_customers, impact_edges, sort_order)
			 VALUES ($1, $2, $3, $4, $5, 'e2e node', 'upsert', 0, '[]'::jsonb, $6)`,
			fmt.Sprintf("%s-node-%d", p.PlanID, i+1),
			p.PlanID,
			nt,
			nodeType,
			"Summary for "+nt,
			i+1,
		)
	}

	app := applyAndApprovePlanGates(t, env, sellerJWT, ownerJWT, p)
	nodeIDs := make([]string, 0, len(app.AppliedNodes))
	for _, an := range app.AppliedNodes {
		nodeIDs = append(nodeIDs, an.Node.NodeID)
	}
	slices.Sort(nodeIDs)
	return app.Plan, nodeIDs
}

func applyAndApprovePlanGates(t *testing.T, env *s2Env, sellerJWT, ownerJWT string, p s2PlanResp) e2eApplyResponse {
	t.Helper()
	stApply, _, bodyApply := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/apply",
		sellerJWT,
		writeHeaders(p.Version, ""),
		defaultGateBindings(),
	)
	var app e2eApplyResponse
	if stApply != http.StatusOK || json.Unmarshal(bodyApply, &app) != nil || app.Plan.Status != "applied" {
		t.Fatalf("apply plan %s failed: status=%d body=%s", p.PlanID, stApply, string(bodyApply))
	}
	for _, g := range app.OpenedGates {
		stDec, bodyDec := env.decideGate(t, ownerJWT, "bu-alpha", g.GateDecisionID, g.AggregateVersion, "bu_owner", "approved for delegation")
		if stDec != http.StatusOK {
			t.Fatalf("approve gate %s (%s) failed: status=%d body=%s", g.GateDecisionID, g.GateID, stDec, string(bodyDec))
		}
	}
	return app
}

func openAndApproveGate2AndTCA(t *testing.T, env *s2Env, authorJWT, approverJWT, buID, nodeID, oracleDigest string) {
	t.Helper()
	nodeVer := queryOne[int64](t, env.pool, `SELECT aggregate_version FROM decision_nodes_projection WHERE bu_id = $1 AND node_id = $2`, buID, nodeID)

	stG2, _, bodyG2 := env.doJSON(t, http.MethodPost, "/api/v1/business-units/"+buID+"/gates", authorJWT, writeHeaders(0, ""), map[string]any{
		"gate_id":                  "Gate2",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      nodeID,
		"target_aggregate_version": nodeVer,
		"bindings": map[string]any{
			"spec_manifest":       shaDigest("a"),
			"plan":                "plan-v1",
			"base_commit":         strings.Repeat("1", 40),
			"risk_policy":         "high",
			"permission_manifest": "mcp-read-write",
		},
	})
	var g2 struct {
		GateDecisionID   string `json:"gate_decision_id"`
		AggregateVersion int64  `json:"aggregate_version"`
	}
	if stG2 != http.StatusCreated || json.Unmarshal(bodyG2, &g2) != nil {
		t.Fatalf("open Gate2 for %s failed: status=%d body=%s", nodeID, stG2, string(bodyG2))
	}
	if st, b := env.decideGate(t, approverJWT, buID, g2.GateDecisionID, g2.AggregateVersion, "builder", "approve gate2"); st != http.StatusOK {
		t.Fatalf("approve Gate2 for %s failed: status=%d body=%s", nodeID, st, string(b))
	}

	stTCA, _, bodyTCA := env.doJSON(t, http.MethodPost, "/api/v1/business-units/"+buID+"/gates", authorJWT, writeHeaders(0, ""), map[string]any{
		"gate_id":                  "TCA",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      nodeID,
		"target_aggregate_version": nodeVer,
		"bindings": map[string]any{
			"gate2_approval":   g2.GateDecisionID,
			"base_commit":      strings.Repeat("1", 40),
			"oracle_surface":   oracleDigest,
			"expected_red":     shaDigest("c"),
			"negative_control": shaDigest("d"),
			"mutation":         shaDigest("e"),
		},
	})
	var tca struct {
		GateDecisionID   string `json:"gate_decision_id"`
		AggregateVersion int64  `json:"aggregate_version"`
	}
	if stTCA != http.StatusCreated || json.Unmarshal(bodyTCA, &tca) != nil {
		t.Fatalf("open TCA for %s failed: status=%d body=%s", nodeID, stTCA, string(bodyTCA))
	}
	if st, b := env.decideGate(t, approverJWT, buID, tca.GateDecisionID, tca.AggregateVersion, "builder", "approve tca"); st != http.StatusOK {
		t.Fatalf("approve TCA for %s failed: status=%d body=%s", nodeID, st, string(b))
	}
}

func delegatePlanHTTP(t *testing.T, env *s2Env, jwt, buID, planID string, wantStatus int) e2eCreateDelegationResp {
	t.Helper()
	st, _, body := env.doJSON(t, http.MethodPost, "/api/v1/business-units/"+buID+"/plans/"+planID+"/delegations", jwt, nil, nil)
	if st != wantStatus {
		t.Fatalf("POST delegations for %s failed: status=%d want=%d body=%s", planID, st, wantStatus, string(body))
	}
	var out e2eCreateDelegationResp
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("unmarshal delegation response: %v body=%s", err, string(body))
	}
	if strings.Contains(out.Handoff.ConfigSnippet, "pat_") || strings.Contains(out.Handoff.CommandTemplate, "pat_") {
		t.Fatalf("handoff leaked plaintext PAT: %+v", out.Handoff)
	}
	return out
}

func listDelegationsHTTP(t *testing.T, env *s2Env, jwt, buID, planID string) e2eListDelegationsResp {
	t.Helper()
	st, _, body := env.doJSON(t, http.MethodGet, "/api/v1/business-units/"+buID+"/plans/"+planID+"/delegations", jwt, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("GET delegations for %s failed: status=%d body=%s", planID, st, string(body))
	}
	var out e2eListDelegationsResp
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("unmarshal list delegations: %v body=%s", err, string(body))
	}
	return out
}

func mustMCPCall(t *testing.T, baseURL, pat, tool string, args map[string]any) map[string]any {
	t.Helper()
	st, rpc, raw := httpharness.DoMCP(t, baseURL, pat, tool, args)
	if st != http.StatusOK || rpc.Error != nil || rpc.Result == nil || rpc.Result.IsError {
		t.Fatalf("MCP %s failed: status=%d raw=%s", tool, st, string(raw))
	}
	if len(rpc.Result.Content) == 0 {
		t.Fatalf("MCP %s returned empty content: %s", tool, string(raw))
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(rpc.Result.Content[0].Text), &out); err != nil {
		t.Fatalf("unmarshal MCP %s text %q: %v", tool, rpc.Result.Content[0].Text, err)
	}
	return out
}

func assertHashChainValidHTTP(t *testing.T, env *s2Env, jwt string) {
	t.Helper()
	st, _, body := env.doJSON(t, http.MethodGet, "/api/v1/audit/verify-chain", jwt, nil, nil)
	var res struct {
		Valid       bool   `json:"valid"`
		TotalEvents int64  `json:"total_events"`
		FailureNote string `json:"failure_note"`
	}
	if st != http.StatusOK || json.Unmarshal(body, &res) != nil || !res.Valid || res.TotalEvents == 0 {
		t.Fatalf("verify-chain failed: status=%d res=%+v body=%s", st, res, string(body))
	}
}

func assertOverviewDelegationStatus(t *testing.T, env *s2Env, jwt, buID, planID, wantStatus string, wantSyncDegraded bool, wantCompleted, wantTotal int) {
	t.Helper()
	st, _, body := env.doJSON(t, http.MethodGet, "/api/v1/business-units/"+buID+"/workspace/overview", jwt, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("GET workspace/overview status=%d body=%s", st, string(body))
	}
	var ov struct {
		PlansSummary struct {
			Items []struct {
				PlanID                   string `json:"plan_id"`
				DelegationStatus         string `json:"delegation_status"`
				DelegationSyncDegraded   bool   `json:"delegation_sync_degraded"`
				DelegationCompletedNodes int    `json:"delegation_completed_nodes"`
				DelegationTotalNodes     int    `json:"delegation_total_nodes"`
			} `json:"items"`
		} `json:"plans_summary"`
	}
	if err := json.Unmarshal(body, &ov); err != nil {
		t.Fatalf("decode overview: %v body=%s", err, string(body))
	}
	for _, it := range ov.PlansSummary.Items {
		if it.PlanID == planID {
			if it.DelegationStatus != wantStatus || it.DelegationSyncDegraded != wantSyncDegraded ||
				it.DelegationCompletedNodes != wantCompleted || it.DelegationTotalNodes != wantTotal {
				t.Fatalf("overview plan %s delegation mismatch: got=%+v want=(status=%s degraded=%v %d/%d)",
					planID, it, wantStatus, wantSyncDegraded, wantCompleted, wantTotal)
			}
			return
		}
	}
	t.Fatalf("plan %s missing from workspace/overview items: %s", planID, string(body))
}

// @bdd-scenario:PAH_UC2_2
// @bdd-scenario:PAH_UC3_1
// @bdd-scenario:PAH_UC4_1
// @bdd-scenario:PAH_UC5_1
func TestPlanDelegationFlow_SingleAndMultiNodeMCPAndTaskRunLifecycle(t *testing.T) {
	recordS2Source(t, "PAH_E2E_1", "TestPlanDelegationFlow_SingleAndMultiNodeMCPAndTaskRunLifecycle", "本機測試 PostgreSQL 16 + 真實 cmd/server + HTTP/MCP API")
	env := startStage2Server(t)

	sellerJWT := env.devLogin(t, "eason.seller@example.com")
	ownerJWT := env.devLogin(t, "uria.buowner@example.com")
	builder1JWT := env.devLogin(t, "dev.builder@example.com")
	builder2JWT := env.devLogin(t, "dev2.builder@example.com")

	pat1 := setupAgentProfileAndPAT(t, env, builder1JWT, "codex", "builder1-pat")
	_ = setupAgentProfileAndPAT(t, env, builder2JWT, "claude_code", "builder2-pat")

	// 1. Single-node Plan delegation via plan.read_spec -> plan.start_build -> plan.submit_evidence -> delivered.
	singlePlan, singleNodes := createAppliedNodesPlan(t, env, sellerJWT, ownerJWT, "Single Node Plan", "spec", []string{"Single Spec"})
	if len(singleNodes) != 1 {
		t.Fatalf("expected 1 node for singlePlan, got %v", singleNodes)
	}
	delSingle := delegatePlanHTTP(t, env, builder1JWT, "bu-alpha", singlePlan.PlanID, http.StatusCreated)
	if delSingle.Delegation.Status != "delegated" {
		t.Fatalf("single delegation initial status = %s, want delegated", delSingle.Delegation.Status)
	}
	specOut := mustMCPCall(t, env.baseURL, pat1, "plan.read_spec", map[string]any{
		"bu_id": "bu-alpha", "plan_id": singlePlan.PlanID,
	})
	if specOut["delegation_status"] != "delegated" {
		t.Fatalf("plan.read_spec unexpected status: %+v", specOut)
	}
	mustMCPCall(t, env.baseURL, pat1, "plan.start_build", map[string]any{
		"bu_id": "bu-alpha", "plan_id": singlePlan.PlanID, "owner_user_id": "usr-alpha-builder",
		"idempotency_key": uuid.NewString(),
	})
	singleEv := mustMCPCall(t, env.baseURL, pat1, "plan.submit_evidence", map[string]any{
		"bu_id": "bu-alpha", "plan_id": singlePlan.PlanID, "node_id": singleNodes[0],
		"owner_user_id": "usr-alpha-builder", "idempotency_key": uuid.NewString(),
		"commit_sha": strings.Repeat("a", 40), "pr_ref": "PR-SINGLE-1",
	})
	if singleEv["status"] != "delivered" || singleEv["became_delivered"] != true {
		t.Fatalf("single-node plan.submit_evidence expected delivered: %+v", singleEv)
	}

	// 2. Multi-node Plan delegation via plan.start_build + partial/complete plan.submit_evidence + multi-owner isolation.
	multiPlanA, multiNodesA := createAppliedNodesPlan(t, env, sellerJWT, ownerJWT, "Multi Node Plan MCP", "spec", []string{"Spec A1", "Spec A2"})
	delegatePlanHTTP(t, env, builder1JWT, "bu-alpha", multiPlanA.PlanID, http.StatusCreated)
	delegatePlanHTTP(t, env, builder2JWT, "bu-alpha", multiPlanA.PlanID, http.StatusCreated)

	changesInit := mustMCPCall(t, env.baseURL, pat1, "plan.read_changes", map[string]any{
		"bu_id": "bu-alpha", "plan_id": multiPlanA.PlanID,
	})
	if changesInit["base_snapshot_version"] != float64(0) || changesInit["is_stale"] != false {
		t.Fatalf("unexpected initial plan.read_changes: %+v", changesInit)
	}
	mustMCPCall(t, env.baseURL, pat1, "plan.start_build", map[string]any{
		"bu_id": "bu-alpha", "plan_id": multiPlanA.PlanID, "owner_user_id": "usr-alpha-builder",
		"idempotency_key": uuid.NewString(),
	})
	partEv := mustMCPCall(t, env.baseURL, pat1, "plan.submit_evidence", map[string]any{
		"bu_id": "bu-alpha", "plan_id": multiPlanA.PlanID, "node_id": multiNodesA[0],
		"owner_user_id": "usr-alpha-builder", "idempotency_key": uuid.NewString(),
		"commit_sha": strings.Repeat("b", 40), "pr_ref": "PR-MULTI-1",
	})
	if partEv["status"] != "building" || partEv["became_delivered"] != false {
		t.Fatalf("partial submit_evidence must stay building: %+v", partEv)
	}
	fullEv := mustMCPCall(t, env.baseURL, pat1, "plan.submit_evidence", map[string]any{
		"bu_id": "bu-alpha", "plan_id": multiPlanA.PlanID, "node_id": multiNodesA[1],
		"owner_user_id": "usr-alpha-builder", "idempotency_key": uuid.NewString(),
		"commit_sha": strings.Repeat("c", 40), "pr_ref": "PR-MULTI-2",
	})
	if fullEv["status"] != "delivered" || fullEv["became_delivered"] != true {
		t.Fatalf("full submit_evidence must become delivered: %+v", fullEv)
	}
	// Owner B stays isolated at delegated.
	listB := listDelegationsHTTP(t, env, builder2JWT, "bu-alpha", multiPlanA.PlanID)
	if len(listB.Items) != 1 || listB.Items[0].Status != "delegated" {
		t.Fatalf("builder2 delegation must stay isolated at delegated: %+v", listB)
	}

	// 3. Multi-node Plan delegation advanced automatically by goal.start + taskrun.submit_evidence hooks + owner isolation.
	ctx := context.Background()
	delegationRepo := pgadapter.NewPlanDelegationRepository(env.pool)
	eventStore := pgadapter.NewEventStore(env.pool)

	multiPlanB, multiNodesB := createAppliedNodesPlan(t, env, sellerJWT, ownerJWT, "Multi Node Plan TaskRun", "goal", []string{"Goal B1", "Goal B2"})
	oracleDigest := shaDigest("9")
	for _, nid := range multiNodesB {
		openAndApproveGate2AndTCA(t, env, builder1JWT, builder2JWT, "bu-alpha", nid, oracleDigest)
	}
	delMultiB1 := delegatePlanHTTP(t, env, builder1JWT, "bu-alpha", multiPlanB.PlanID, http.StatusCreated)
	delMultiB2 := delegatePlanHTTP(t, env, builder2JWT, "bu-alpha", multiPlanB.PlanID, http.StatusCreated)

	// Start node 0 via goal.start -> verify write hook directly in DB BEFORE any ListDelegations/overview read reconciliation.
	ver0 := queryOne[int64](t, env.pool, `SELECT aggregate_version FROM decision_nodes_projection WHERE bu_id = 'bu-alpha' AND node_id = $1`, multiNodesB[0])
	gs0IdemKey := uuid.NewString()
	gs0 := mustMCPCall(t, env.baseURL, pat1, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       "bu://bu-alpha/specs/" + multiNodesB[0],
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, ver0),
		"idempotency_key": gs0IdemKey,
	})
	dbB1AfterStart, err := delegationRepo.GetByID(ctx, "bu-alpha", delMultiB1.Delegation.DelegationID)
	if err != nil {
		t.Fatalf("delegationRepo.GetByID after goal.start: %v", err)
	}
	if dbB1AfterStart.Status != domainplan.DelegationStatusBuilding || !slices.Contains(dbB1AfterStart.StartedNodeIDs, multiNodesB[0]) || dbB1AfterStart.SyncError != "" {
		t.Fatalf("write hook did not advance builder1 delegation in DB on goal.start: %+v", dbB1AfterStart)
	}
	dbB2AfterStart, err := delegationRepo.GetByID(ctx, "bu-alpha", delMultiB2.Delegation.DelegationID)
	if err != nil {
		t.Fatalf("delegationRepo.GetByID builder2 after goal.start: %v", err)
	}
	if dbB2AfterStart.Status != domainplan.DelegationStatusDelegated || len(dbB2AfterStart.StartedNodeIDs) != 0 {
		t.Fatalf("builder2 delegation leaked goal.start in DB: %+v", dbB2AfterStart)
	}
	evsAfterStart, err := eventStore.ListAggregateEvents(ctx, domainplan.AggregateTypePlanDelegation, delMultiB1.Delegation.DelegationID)
	if err != nil || len(evsAfterStart) != 2 || evsAfterStart[0].EventType != domainplan.EventPlanDelegated ||
		evsAfterStart[1].EventType != domainplan.EventPlanDelegationBuildStarted {
		t.Fatalf("expected [PlanDelegated, PlanDelegationBuildStarted] after goal.start hook, err=%v evs=%+v", err, evsAfterStart)
	}

	// Idempotent replay of goal.start must NOT advance version again or append duplicate events.
	_ = mustMCPCall(t, env.baseURL, pat1, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       "bu://bu-alpha/specs/" + multiNodesB[0],
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, ver0),
		"idempotency_key": gs0IdemKey,
	})
	dbB1AfterReplay, _ := delegationRepo.GetByID(ctx, "bu-alpha", delMultiB1.Delegation.DelegationID)
	evsAfterStartReplay, _ := eventStore.ListAggregateEvents(ctx, domainplan.AggregateTypePlanDelegation, delMultiB1.Delegation.DelegationID)
	if dbB1AfterReplay.Version != dbB1AfterStart.Version || len(evsAfterStartReplay) != 2 {
		t.Fatalf("idempotent goal.start replay mutated delegation: ver %d->%d events=%d", dbB1AfterStart.Version, dbB1AfterReplay.Version, len(evsAfterStartReplay))
	}

	list1AfterStart := listDelegationsHTTP(t, env, builder1JWT, "bu-alpha", multiPlanB.PlanID)
	list2AfterStart := listDelegationsHTTP(t, env, builder2JWT, "bu-alpha", multiPlanB.PlanID)
	if list1AfterStart.Items[0].Status != "building" || !slices.Contains(list1AfterStart.Items[0].StartedNodeIDs, multiNodesB[0]) {
		t.Fatalf("builder1 delegation did not advance to building on goal.start: %+v", list1AfterStart)
	}
	if list2AfterStart.Items[0].Status != "delegated" || len(list2AfterStart.Items[0].StartedNodeIDs) != 0 {
		t.Fatalf("builder2 delegation leaked goal.start from builder1: %+v", list2AfterStart)
	}

	// Submit evidence for node 0 -> verify DB state & event BEFORE overview read; verify idempotent replay.
	ev0IdemKey := uuid.NewString()
	mustMCPCall(t, env.baseURL, pat1, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            gs0["taskrun_id"],
		"target_node_id":        multiNodesB[0],
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       ev0IdemKey,
		"commit_sha":            strings.Repeat("d", 40),
		"pr_ref":                "PR-TR-1",
		"oracle_surface_digest": oracleDigest,
	})
	dbB1AfterEv0, err := delegationRepo.GetByID(ctx, "bu-alpha", delMultiB1.Delegation.DelegationID)
	if err != nil {
		t.Fatalf("delegationRepo.GetByID after submit_evidence 0: %v", err)
	}
	if dbB1AfterEv0.Status != domainplan.DelegationStatusBuilding || !slices.Equal(dbB1AfterEv0.CompletedNodeIDs, []string{multiNodesB[0]}) || dbB1AfterEv0.SyncError != "" {
		t.Fatalf("write hook did not record node 0 completion in DB: %+v", dbB1AfterEv0)
	}
	evsAfterEv0, err := eventStore.ListAggregateEvents(ctx, domainplan.AggregateTypePlanDelegation, delMultiB1.Delegation.DelegationID)
	if err != nil || len(evsAfterEv0) != 3 || evsAfterEv0[2].EventType != domainplan.EventPlanDelegationNodeCompleted {
		t.Fatalf("expected 3 events ending in PlanDelegationNodeCompleted, err=%v evs=%+v", err, evsAfterEv0)
	}

	// Idempotent replay of taskrun.submit_evidence must NOT append duplicate events.
	mustMCPCall(t, env.baseURL, pat1, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            gs0["taskrun_id"],
		"target_node_id":        multiNodesB[0],
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       ev0IdemKey,
		"commit_sha":            strings.Repeat("d", 40),
		"pr_ref":                "PR-TR-1",
		"oracle_surface_digest": oracleDigest,
	})
	dbB1AfterEv0Replay, _ := delegationRepo.GetByID(ctx, "bu-alpha", delMultiB1.Delegation.DelegationID)
	evsAfterEv0Replay, _ := eventStore.ListAggregateEvents(ctx, domainplan.AggregateTypePlanDelegation, delMultiB1.Delegation.DelegationID)
	if dbB1AfterEv0Replay.Version != dbB1AfterEv0.Version || len(evsAfterEv0Replay) != 3 {
		t.Fatalf("idempotent taskrun.submit_evidence replay mutated delegation: ver %d->%d events=%d", dbB1AfterEv0.Version, dbB1AfterEv0Replay.Version, len(evsAfterEv0Replay))
	}
	assertOverviewDelegationStatus(t, env, builder1JWT, "bu-alpha", multiPlanB.PlanID, "building", false, 1, 2)

	// Start & submit evidence for node 1 -> verify DB delivered BEFORE overview read.
	ver1 := queryOne[int64](t, env.pool, `SELECT aggregate_version FROM decision_nodes_projection WHERE bu_id = 'bu-alpha' AND node_id = $1`, multiNodesB[1])
	gs1 := mustMCPCall(t, env.baseURL, pat1, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       "bu://bu-alpha/specs/" + multiNodesB[1],
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, ver1),
		"idempotency_key": uuid.NewString(),
	})
	mustMCPCall(t, env.baseURL, pat1, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            gs1["taskrun_id"],
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("e", 40),
		"pr_ref":                "PR-TR-2",
		"oracle_surface_digest": oracleDigest,
	})
	dbB1Delivered, err := delegationRepo.GetByID(ctx, "bu-alpha", delMultiB1.Delegation.DelegationID)
	if err != nil {
		t.Fatalf("delegationRepo.GetByID after final submit_evidence: %v", err)
	}
	if dbB1Delivered.Status != domainplan.DelegationStatusDelivered || !slices.Equal(dbB1Delivered.CompletedNodeIDs, multiNodesB) || dbB1Delivered.SyncError != "" {
		t.Fatalf("write hook did not deliver builder1 delegation in DB: %+v", dbB1Delivered)
	}
	evsDelivered, err := eventStore.ListAggregateEvents(ctx, domainplan.AggregateTypePlanDelegation, delMultiB1.Delegation.DelegationID)
	if err != nil || len(evsDelivered) != 6 || evsDelivered[5].EventType != domainplan.EventPlanDelegationDelivered {
		t.Fatalf("expected 6 events ending in PlanDelegationDelivered, err=%v evs=%+v", err, evsDelivered)
	}
	assertOverviewDelegationStatus(t, env, builder1JWT, "bu-alpha", multiPlanB.PlanID, "delivered", false, 2, 2)
	assertOverviewDelegationStatus(t, env, builder2JWT, "bu-alpha", multiPlanB.PlanID, "delegated", false, 0, 2)
	assertHashChainValidHTTP(t, env, builder1JWT)
}

// @bdd-scenario:PAH_UC2_3
// @bdd-scenario:PAH_UC3_1
// @bdd-scenario:PAH_UC4_2
// @bdd-scenario:PAH_UC5_2
func TestPlanDelegationFlow_FaultInjectionReadReconcileAndReopenRefresh(t *testing.T) {
	recordS2Source(t, "PAH_E2E_2", "TestPlanDelegationFlow_FaultInjectionReadReconcileAndReopenRefresh", "本機測試 PostgreSQL 16 + 真實 cmd/server + 觸發器故障注入")
	env := startStage2Server(t)

	sellerJWT := env.devLogin(t, "eason.seller@example.com")
	ownerJWT := env.devLogin(t, "uria.buowner@example.com")
	builder1JWT := env.devLogin(t, "dev.builder@example.com")
	builder2JWT := env.devLogin(t, "dev2.builder@example.com")
	pat1 := setupAgentProfileAndPAT(t, env, builder1JWT, "codex", "builder1-fault-pat")

	// Part A: Fault injection during goal.start + taskrun.submit_evidence -> read-time reconciliation recovery.
	faultPlan, faultNodes := createAppliedNodesPlan(t, env, sellerJWT, ownerJWT, "Fault Recovery Plan", "goal", []string{"Fault Goal 1", "Fault Goal 2"})
	oracleDigest := shaDigest("8")
	for _, nid := range faultNodes {
		openAndApproveGate2AndTCA(t, env, builder1JWT, builder2JWT, "bu-alpha", nid, oracleDigest)
	}
	delFault := delegatePlanHTTP(t, env, builder1JWT, "bu-alpha", faultPlan.PlanID, http.StatusCreated)

	// Inject Postgres trigger blocking delegation status transitions to building/delivered while permitting sync_error writes.
	env.mustExec(t, `CREATE OR REPLACE FUNCTION fail_delegation_advance_trg() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.status IN ('building', 'delivered') AND OLD.status <> NEW.status THEN
				RAISE EXCEPTION 'simulated delegation advancer write failure';
			END IF;
			RETURN NEW;
		END; $$;
		CREATE TRIGGER trg_fail_delegation_advance BEFORE UPDATE ON plan_delegations FOR EACH ROW EXECUTE FUNCTION fail_delegation_advance_trg();`)

	ver0 := queryOne[int64](t, env.pool, `SELECT aggregate_version FROM decision_nodes_projection WHERE bu_id = 'bu-alpha' AND node_id = $1`, faultNodes[0])
	gs0 := mustMCPCall(t, env.baseURL, pat1, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       "bu://bu-alpha/specs/" + faultNodes[0],
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, ver0),
		"idempotency_key": uuid.NewString(),
	})

	// While trigger is active: original goal.start succeeded, sync_error is recorded, and ListDelegations degrades gracefully (sync_degraded=true).
	degradedList := listDelegationsHTTP(t, env, builder1JWT, "bu-alpha", faultPlan.PlanID)
	if !degradedList.SyncDegraded || len(degradedList.Items) != 1 || degradedList.Items[0].Status != "delegated" || degradedList.Items[0].SyncError == "" {
		t.Fatalf("expected sync_degraded=true with sync_error while fault active, got %+v", degradedList)
	}

	// Complete remaining TaskRun calls while fault is still active.
	mustMCPCall(t, env.baseURL, pat1, "taskrun.submit_evidence", map[string]any{
		"bu_id": "bu-alpha", "taskrun_id": gs0["taskrun_id"], "owner_user_id": "usr-alpha-builder",
		"if_match": `"1"`, "idempotency_key": uuid.NewString(),
		"commit_sha": strings.Repeat("1", 40), "pr_ref": "PR-F1", "oracle_surface_digest": oracleDigest,
	})
	ver1 := queryOne[int64](t, env.pool, `SELECT aggregate_version FROM decision_nodes_projection WHERE bu_id = 'bu-alpha' AND node_id = $1`, faultNodes[1])
	gs1 := mustMCPCall(t, env.baseURL, pat1, "goal.start", map[string]any{
		"bu_id": "bu-alpha", "plan_link": "bu://bu-alpha/specs/" + faultNodes[1],
		"owner_user_id": "usr-alpha-builder", "if_match": fmt.Sprintf(`"%d"`, ver1), "idempotency_key": uuid.NewString(),
	})
	mustMCPCall(t, env.baseURL, pat1, "taskrun.submit_evidence", map[string]any{
		"bu_id": "bu-alpha", "taskrun_id": gs1["taskrun_id"], "owner_user_id": "usr-alpha-builder",
		"if_match": `"1"`, "idempotency_key": uuid.NewString(),
		"commit_sha": strings.Repeat("2", 40), "pr_ref": "PR-F2", "oracle_surface_digest": oracleDigest,
	})

	// Clear fault -> ListDelegations triggers ReconcileDelegation and recovers state + clears sync_error.
	env.mustExec(t, `DROP TRIGGER IF EXISTS trg_fail_delegation_advance ON plan_delegations; DROP FUNCTION IF EXISTS fail_delegation_advance_trg();`)

	recoveredList := listDelegationsHTTP(t, env, builder1JWT, "bu-alpha", faultPlan.PlanID)
	if recoveredList.SyncDegraded || len(recoveredList.Items) != 1 || recoveredList.Items[0].Status != "delivered" ||
		recoveredList.Items[0].SyncError != "" || !slices.Equal(recoveredList.Items[0].CompletedNodeIDs, faultNodes) {
		t.Fatalf("expected reconciled delivered delegation without sync_error, got %+v", recoveredList)
	}
	if _, err := env.pool.Exec(context.Background(), `SELECT 1`); err != nil {
		t.Fatalf("db health check: %v", err)
	}
	assertOverviewDelegationStatus(t, env, builder1JWT, "bu-alpha", faultPlan.PlanID, "delivered", false, 2, 2)
	assertHashChainValidHTTP(t, env, builder1JWT)
	_ = delFault

	// Part B: Reopen marks stale (blocks advance), re-apply + approve gates, refresh SnapshotVersion=2 (clears completed nodes), plan.read_changes diffs.
	reopenPlan, reopenNodes := createAppliedNodesPlan(t, env, sellerJWT, ownerJWT, "Reopen Refresh Plan", "goal", []string{"Reopen Goal 1", "Reopen Goal 2"})
	for _, nid := range reopenNodes {
		openAndApproveGate2AndTCA(t, env, builder1JWT, builder2JWT, "bu-alpha", nid, oracleDigest)
	}
	delegatePlanHTTP(t, env, builder1JWT, "bu-alpha", reopenPlan.PlanID, http.StatusCreated)
	mustMCPCall(t, env.baseURL, pat1, "plan.start_build", map[string]any{
		"bu_id": "bu-alpha", "plan_id": reopenPlan.PlanID, "owner_user_id": "usr-alpha-builder",
		"idempotency_key": uuid.NewString(),
	})
	mustMCPCall(t, env.baseURL, pat1, "plan.submit_evidence", map[string]any{
		"bu_id": "bu-alpha", "plan_id": reopenPlan.PlanID, "node_id": reopenNodes[0],
		"owner_user_id": "usr-alpha-builder", "idempotency_key": uuid.NewString(),
		"commit_sha": strings.Repeat("3", 40), "pr_ref": "PR-R1",
	})

	// Reopen via optional technical question -> Plan clarifying, delegation stale.
	techOptID, techOptOpts := findOptionalQuestion(t, reopenPlan, "technical")
	reopened := env.answerAndDecode(t, sellerJWT, "bu-alpha", reopenPlan.PlanID, reopenPlan.Version, map[string]any{
		"question_id":      techOptID,
		"selected_options": techOptOpts[:1],
		"answered_role":    "seller",
	})
	if reopened.Status != "clarifying" {
		t.Fatalf("expected clarifying after reopen, got %s", reopened.Status)
	}
	staleList := listDelegationsHTTP(t, env, builder1JWT, "bu-alpha", reopenPlan.PlanID)
	if len(staleList.Items) != 1 || staleList.Items[0].Status != "stale" {
		t.Fatalf("expected stale delegation after reopen, got %+v", staleList)
	}
	staleChanges := mustMCPCall(t, env.baseURL, pat1, "plan.read_changes", map[string]any{
		"bu_id": "bu-alpha", "plan_id": reopenPlan.PlanID,
	})
	if staleChanges["is_stale"] != true {
		t.Fatalf("expected plan.read_changes is_stale=true, got %+v", staleChanges)
	}

	// While stale, goal.start succeeds on the active node without advancing the stale delegation or setting sync_error.
	staleNodeVer := queryOne[int64](t, env.pool, `SELECT aggregate_version FROM decision_nodes_projection WHERE bu_id = 'bu-alpha' AND node_id = $1`, reopenNodes[1])
	mustMCPCall(t, env.baseURL, pat1, "goal.start", map[string]any{
		"bu_id": "bu-alpha", "plan_link": "bu://bu-alpha/specs/" + reopenNodes[1],
		"owner_user_id": "usr-alpha-builder", "if_match": fmt.Sprintf(`"%d"`, staleNodeVer), "idempotency_key": uuid.NewString(),
	})
	stillStale := listDelegationsHTTP(t, env, builder1JWT, "bu-alpha", reopenPlan.PlanID)
	if stillStale.Items[0].Status != "stale" || stillStale.Items[0].SyncError != "" || stillStale.SyncDegraded {
		t.Fatalf("stale delegation must not advance or set sync_error: %+v", stillStale)
	}

	// Advance back to ready, add a 3rd spec draft, re-apply, approve gates, and refresh delegation.
	readyPlan := advanceLayerAndDecode(t, env, sellerJWT, "bu-alpha", reopened.PlanID, reopened.Version)
	env.mustExec(
		t,
		`INSERT INTO plan_node_drafts (draft_id, plan_id, title, node_type, summary, why_context, operation, active_paying_customers, impact_edges, sort_order)
		 VALUES ($1, $2, 'Reopen Spec 3', 'spec', 'Added after reopen', 'e2e reopen', 'upsert', 0, '[]'::jsonb, 99)`,
		readyPlan.PlanID+"-spec-3", readyPlan.PlanID,
	)
	applyAndApprovePlanGates(t, env, sellerJWT, ownerJWT, readyPlan)

	refreshed := delegatePlanHTTP(t, env, builder1JWT, "bu-alpha", reopenPlan.PlanID, http.StatusOK)
	if !refreshed.Refreshed || refreshed.Delegation.SnapshotVersion != 2 || refreshed.Delegation.Status != "delegated" ||
		len(refreshed.Delegation.StartedNodeIDs) != 0 || len(refreshed.Delegation.CompletedNodeIDs) != 0 ||
		len(refreshed.Delegation.AppliedNodeIDs) < 3 {
		t.Fatalf("unexpected refreshed delegation: %+v", refreshed)
	}

	// Read-time list after refresh must NOT pick up the pre-refresh goal.start from before SnapshotVersion=2!
	postRefreshList := listDelegationsHTTP(t, env, builder1JWT, "bu-alpha", reopenPlan.PlanID)
	if postRefreshList.Items[0].Status != "delegated" || len(postRefreshList.Items[0].StartedNodeIDs) != 0 {
		t.Fatalf("pre-refresh goal.start leaked into snapshot v2 delegation: %+v", postRefreshList)
	}

	diffResp := mustMCPCall(t, env.baseURL, pat1, "plan.read_changes", map[string]any{
		"bu_id": "bu-alpha", "plan_id": reopenPlan.PlanID,
	})
	addedSlice, _ := diffResp["added_nodes"].([]any)
	if diffResp["base_snapshot_version"] != float64(1) || diffResp["current_snapshot_version"] != float64(2) ||
		diffResp["is_stale"] != false || len(addedSlice) == 0 {
		t.Fatalf("unexpected plan.read_changes diff after refresh: %+v", diffResp)
	}
	assertHashChainValidHTTP(t, env, builder1JWT)

	// Part C: Single-node delegation where goal.start sync fails (recording sync_error), fault clears,
	// and taskrun.submit_evidence runs directly WITHOUT calling read reconciliation first ->
	// must backfill started_node_ids and PlanDelegationBuildStarted before PlanDelegationNodeCompleted -> PlanDelegationDelivered.
	ctx := context.Background()
	delegationRepo := pgadapter.NewPlanDelegationRepository(env.pool)
	eventStore := pgadapter.NewEventStore(env.pool)

	singleFaultPlan, singleFaultNodes := createAppliedNodesPlan(t, env, sellerJWT, ownerJWT, "Single Fault Direct Evidence Plan", "goal", []string{"Single Fault Goal"})
	if len(singleFaultNodes) != 1 {
		t.Fatalf("expected 1 node for singleFaultPlan, got %v", singleFaultNodes)
	}
	openAndApproveGate2AndTCA(t, env, builder1JWT, builder2JWT, "bu-alpha", singleFaultNodes[0], oracleDigest)
	delSingleFault := delegatePlanHTTP(t, env, builder1JWT, "bu-alpha", singleFaultPlan.PlanID, http.StatusCreated)

	env.mustExec(t, `CREATE OR REPLACE FUNCTION fail_delegation_advance_trg() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.status IN ('building', 'delivered') AND OLD.status <> NEW.status THEN
				RAISE EXCEPTION 'simulated delegation advancer write failure';
			END IF;
			RETURN NEW;
		END; $$;
		CREATE TRIGGER trg_fail_delegation_advance BEFORE UPDATE ON plan_delegations FOR EACH ROW EXECUTE FUNCTION fail_delegation_advance_trg();`)

	singleVer := queryOne[int64](t, env.pool, `SELECT aggregate_version FROM decision_nodes_projection WHERE bu_id = 'bu-alpha' AND node_id = $1`, singleFaultNodes[0])
	gsSingle := mustMCPCall(t, env.baseURL, pat1, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       "bu://bu-alpha/specs/" + singleFaultNodes[0],
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, singleVer),
		"idempotency_key": uuid.NewString(),
	})

	dbDuringFault, err := delegationRepo.GetByID(ctx, "bu-alpha", delSingleFault.Delegation.DelegationID)
	if err != nil {
		t.Fatalf("delegationRepo.GetByID during fault: %v", err)
	}
	if dbDuringFault.Status != domainplan.DelegationStatusDelegated || len(dbDuringFault.StartedNodeIDs) != 0 || dbDuringFault.SyncError == "" {
		t.Fatalf("expected delegated with sync_error after failed goal.start sync, got %+v", dbDuringFault)
	}

	// Clear fault and call taskrun.submit_evidence directly (NO ListDelegations/overview before!).
	env.mustExec(t, `DROP TRIGGER IF EXISTS trg_fail_delegation_advance ON plan_delegations; DROP FUNCTION IF EXISTS fail_delegation_advance_trg();`)
	mustMCPCall(t, env.baseURL, pat1, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            gsSingle["taskrun_id"],
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("f", 40),
		"pr_ref":                "PR-SINGLE-BACKFILL",
		"oracle_surface_digest": oracleDigest,
	})

	dbBackfilled, err := delegationRepo.GetByID(ctx, "bu-alpha", delSingleFault.Delegation.DelegationID)
	if err != nil {
		t.Fatalf("delegationRepo.GetByID after direct submit_evidence: %v", err)
	}
	if dbBackfilled.Status != domainplan.DelegationStatusDelivered ||
		!slices.Equal(dbBackfilled.StartedNodeIDs, singleFaultNodes) ||
		!slices.Equal(dbBackfilled.CompletedNodeIDs, singleFaultNodes) ||
		dbBackfilled.SyncError != "" {
		t.Fatalf("expected delivered with backfilled StartedNodeIDs and cleared SyncError, got %+v", dbBackfilled)
	}
	evsBackfilled, err := eventStore.ListAggregateEvents(ctx, domainplan.AggregateTypePlanDelegation, delSingleFault.Delegation.DelegationID)
	if err != nil {
		t.Fatalf("ListAggregateEvents after direct submit_evidence: %v", err)
	}
	wantOrder := []string{
		domainplan.EventPlanDelegated,
		domainplan.EventPlanDelegationBuildStarted,
		domainplan.EventPlanDelegationNodeCompleted,
		domainplan.EventPlanDelegationDelivered,
	}
	if len(evsBackfilled) != len(wantOrder) {
		t.Fatalf("expected %d events, got %d: %+v", len(wantOrder), len(evsBackfilled), evsBackfilled)
	}
	for i, wantType := range wantOrder {
		if evsBackfilled[i].EventType != wantType {
			t.Fatalf("backfilled event[%d] = %s, want %s", i, evsBackfilled[i].EventType, wantType)
		}
	}

	assertOverviewDelegationStatus(t, env, builder1JWT, "bu-alpha", singleFaultPlan.PlanID, "delivered", false, 1, 1)

	// -----------------------------------------------------------------------
	// Part D: Legacy goal.start sync failure -> fault clears -> plan.submit_evidence
	// directly delivers, backfills start event, and clears sync_error / sync_degraded.
	// -----------------------------------------------------------------------
	planToolRecoveryPlan, planRecoveryNodes := createAppliedNodesPlan(t, env, sellerJWT, ownerJWT, "Plan Tool Recovery Plan", "goal", []string{"Plan Tool Recovery Goal"})
	if len(planRecoveryNodes) != 1 {
		t.Fatalf("expected 1 applied node for plan-tool recovery test, got %v", planRecoveryNodes)
	}
	openAndApproveGate2AndTCA(t, env, builder1JWT, builder2JWT, "bu-alpha", planRecoveryNodes[0], oracleDigest)
	delPlanRecovery := delegatePlanHTTP(t, env, builder1JWT, "bu-alpha", planToolRecoveryPlan.PlanID, http.StatusCreated)

	env.mustExec(t, `
		CREATE OR REPLACE FUNCTION fail_delegation_advance_trg() RETURNS trigger AS $$
		BEGIN
			IF NEW.status IN ('building', 'delivered') AND NEW.sync_error = '' THEN
				RAISE EXCEPTION 'simulated_delegation_write_failure';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql;
		DROP TRIGGER IF EXISTS trg_fail_delegation_advance ON plan_delegations;
		CREATE TRIGGER trg_fail_delegation_advance
		BEFORE UPDATE ON plan_delegations
		FOR EACH ROW EXECUTE FUNCTION fail_delegation_advance_trg();
	`)
	recVer := queryOne[int64](t, env.pool, `SELECT aggregate_version FROM decision_nodes_projection WHERE bu_id = 'bu-alpha' AND node_id = $1`, planRecoveryNodes[0])
	mustMCPCall(t, env.baseURL, pat1, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       "bu://bu-alpha/specs/" + planRecoveryNodes[0],
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, recVer),
		"idempotency_key": uuid.NewString(),
	})

	dbRecFault, err := delegationRepo.GetByID(ctx, "bu-alpha", delPlanRecovery.Delegation.DelegationID)
	if err != nil {
		t.Fatalf("delegationRepo.GetByID during plan-tool fault: %v", err)
	}
	if dbRecFault.Status != domainplan.DelegationStatusDelegated || dbRecFault.SyncError == "" {
		t.Fatalf("expected delegated with sync_error after failed goal.start sync, got %+v", dbRecFault)
	}

	// Clear fault and complete delivery via plan.submit_evidence without prior read reconciliation.
	env.mustExec(t, `DROP TRIGGER IF EXISTS trg_fail_delegation_advance ON plan_delegations; DROP FUNCTION IF EXISTS fail_delegation_advance_trg();`)
	mustMCPCall(t, env.baseURL, pat1, "plan.submit_evidence", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_id":         planToolRecoveryPlan.PlanID,
		"node_id":         planRecoveryNodes[0],
		"owner_user_id":   "usr-alpha-builder",
		"idempotency_key": uuid.NewString(),
		"commit_sha":      strings.Repeat("e", 40),
		"pr_ref":          "PR-PLAN-TOOL-RECOVERY",
		"summary":         "Delivered via plan.submit_evidence after legacy sync fault",
	})

	dbRecCleared, err := delegationRepo.GetByID(ctx, "bu-alpha", delPlanRecovery.Delegation.DelegationID)
	if err != nil {
		t.Fatalf("delegationRepo.GetByID after plan.submit_evidence: %v", err)
	}
	if dbRecCleared.Status != domainplan.DelegationStatusDelivered ||
		!slices.Equal(dbRecCleared.StartedNodeIDs, planRecoveryNodes) ||
		!slices.Equal(dbRecCleared.CompletedNodeIDs, planRecoveryNodes) ||
		dbRecCleared.SyncError != "" {
		t.Fatalf("expected delivered with backfilled StartedNodeIDs and cleared SyncError, got %+v", dbRecCleared)
	}
	evsRec, err := eventStore.ListAggregateEvents(ctx, domainplan.AggregateTypePlanDelegation, delPlanRecovery.Delegation.DelegationID)
	if err != nil {
		t.Fatalf("ListAggregateEvents after plan.submit_evidence recovery: %v", err)
	}
	if len(evsRec) != len(wantOrder) {
		t.Fatalf("expected %d events, got %d: %+v", len(wantOrder), len(evsRec), evsRec)
	}
	for i, wantType := range wantOrder {
		if evsRec[i].EventType != wantType {
			t.Fatalf("plan-tool recovery event[%d] = %s, want %s", i, evsRec[i].EventType, wantType)
		}
	}
	listRec := listDelegationsHTTP(t, env, builder1JWT, "bu-alpha", planToolRecoveryPlan.PlanID)
	if len(listRec.Items) != 1 || listRec.Items[0].Status != "delivered" || listRec.Items[0].SyncDegraded || listRec.Items[0].SyncError != "" {
		t.Fatalf("expected ListDelegations delivered with sync_degraded=false, got %+v", listRec.Items)
	}
	assertOverviewDelegationStatus(t, env, builder1JWT, "bu-alpha", planToolRecoveryPlan.PlanID, "delivered", false, 1, 1)
	assertHashChainValidHTTP(t, env, builder1JWT)
}
