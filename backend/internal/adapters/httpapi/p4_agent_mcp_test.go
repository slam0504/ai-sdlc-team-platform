package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil/httpharness"
)

// @bdd-scenario S1MVP_S05_1
func TestS1MVP_S05_1_SwitchFiveAgentTypesAndRenderHandoffPackage(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S05_1",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_1_SwitchFiveAgentTypesAndRenderHandoffPackage",
		"fake",
		"本機測試 PostgreSQL 16 + HTTP API",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := httpharness.SetupAgentMCPServer(t)
	ctx := context.Background()

	promiseNode := env.SeedActivePromise(t, "bu-alpha", "grp-alpha-core", "ALPHA-PROMISE-HANDOFF", "99.95% SLA commitment for billing")
	specNode := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "ALPHA-BILLING-SPEC", "Implement idempotent billing retries", "usr-alpha-builder", identity.RoleBuilder)

	builderActor, _ := identity.NewActor("usr-alpha-builder", identity.RoleBuilder, identity.ViaWeb, "")
	if _, err := env.DecSvc.CreateImpactEdge(ctx, appdecision.CreateImpactEdgeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		SourceNodeID:    specNode.NodeID,
		TargetNodeID:    promiseNode.NodeID,
		EdgeType:        "implements",
		Actor:           builderActor,
	}); err != nil {
		t.Fatalf("create implements edge: %v", err)
	}
	gate1View := env.OpenAndApproveGate(t, "bu-alpha", gate.Gate1, specNode.NodeID, specNode.AggregateVersion, map[string]string{
		"spec_manifest": "sha256:spec-manifest-v1",
		"base_commit":   strings.Repeat("1", 40),
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	builderJWT := env.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")

	// Verify permitted BUs endpoint returns bu-alpha only
	stBU, _, buBody := httpharness.DoBearerJSON(t, http.MethodGet, env.Srv.URL+"/api/v1/business-units", builderJWT, nil, nil)
	if stBU != http.StatusOK {
		t.Fatalf("GET /api/v1/business-units status = %d, body=%s", stBU, string(buBody))
	}
	if !strings.Contains(string(buBody), "bu-alpha") || strings.Contains(string(buBody), "bu-beta") {
		t.Fatalf("GET /api/v1/business-units leaked or missed BU: %s", string(buBody))
	}

	cases := []struct {
		agentType       string
		wantFile        string
		wantSnippetMust []string
		wantCmdPrefix   string
		validateJSON    bool
	}{
		{
			agentType:       "claude_code",
			wantFile:        ".mcp.json",
			wantSnippetMust: []string{"mcpServers", "ai-sdlc-control-plane", "http", "/mcp", "SDLC_AGENT_PAT"},
			wantCmdPrefix:   "claude ",
			validateJSON:    true,
		},
		{
			agentType:       "codex",
			wantFile:        "config.toml",
			wantSnippetMust: []string{"[mcp_servers.ai_sdlc_control_plane]", "bearer_token_env_var = \"SDLC_AGENT_PAT\"", "/mcp"},
			wantCmdPrefix:   "codex ",
			validateJSON:    false,
		},
		{
			agentType:       "gemini_cli",
			wantFile:        "settings.json",
			wantSnippetMust: []string{"mcpServers", "httpUrl", "/mcp", "$SDLC_AGENT_PAT"},
			wantCmdPrefix:   "gemini ",
			validateJSON:    true,
		},
		{
			agentType:       "cursor",
			wantFile:        ".cursor/mcp.json",
			wantSnippetMust: []string{"mcpServers", "ai-sdlc-control-plane", "/mcp", "Bearer ${env:SDLC_AGENT_PAT}"},
			wantCmdPrefix:   "cursor ",
			validateJSON:    true,
		},
		{
			agentType:       "custom_mcp",
			wantFile:        "mcp-client-config.json",
			wantSnippetMust: []string{"streamable-http", "SDLC_AGENT_PAT", "enabled_tools", "/mcp"},
			wantCmdPrefix:   "mcp-client ",
			validateJSON:    true,
		},
	}

	for _, tc := range cases {
		// 1. Update agent profile
		stPut, _, putBody := httpharness.DoBearerJSON(t, http.MethodPut, env.Srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, map[string]any{
			"agent_type":              tc.agentType,
			"workspace_path_template": "~/workspace/{bu_id}",
			"output_format":           "markdown",
		})
		// AC-ASSERT: S1MVP_S05_1 更新 5 種支援 Agent 類型皆回傳 200
		if stPut != http.StatusOK {
			t.Fatalf("PUT /api/v1/me/agent-profile (%s) status = %d, want 200, body=%s", tc.agentType, stPut, string(putBody))
		}

		// 2. Verify persistence via GET /api/v1/me/agent-profile
		stGet, _, getBody := httpharness.DoBearerJSON(t, http.MethodGet, env.Srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, nil)
		if stGet != http.StatusOK {
			t.Fatalf("GET /api/v1/me/agent-profile (%s) status = %d, body=%s", tc.agentType, stGet, string(getBody))
		}
		var profResp map[string]any
		if err := json.Unmarshal(getBody, &profResp); err != nil {
			t.Fatalf("unmarshal profile response: %v", err)
		}
		if profResp["agent_type"] != tc.agentType {
			t.Fatalf("persisted agent_type = %v, want %s", profResp["agent_type"], tc.agentType)
		}

		// 3. Fetch handoff package
		stHandoff, _, handoffBody := httpharness.DoBearerJSON(t, http.MethodGet, fmt.Sprintf("%s/api/v1/business-units/bu-alpha/decision-nodes/%s/handoff", env.Srv.URL, specNode.NodeID), builderJWT, nil, nil)
		// AC-ASSERT: S1MVP_S05_1 取得對應設定格式與完整工作參數交接包
		if stHandoff != http.StatusOK {
			t.Fatalf("GET handoff (%s) status = %d, body=%s", tc.agentType, stHandoff, string(handoffBody))
		}

		var hp struct {
			AgentType        string   `json:"agent_type"`
			ConfigFileName   string   `json:"config_file_name"`
			ConfigSnippet    string   `json:"config_snippet"`
			CommandTemplate  string   `json:"command_template"`
			BUID             string   `json:"bu_id"`
			NodeID           string   `json:"node_id"`
			Title            string   `json:"title"`
			Summary          string   `json:"summary"`
			LifecycleState   string   `json:"lifecycle_state"`
			AggregateVersion int64    `json:"aggregate_version"`
			WhySummaries     []string `json:"why_summaries"`
			Rules            []string `json:"rules"`
			CornerCases      []string `json:"corner_cases"`
			RelatedEdges     []struct {
				Direction  string `json:"direction"`
				EdgeType   string `json:"edge_type"`
				PeerNodeID string `json:"peer_node_id"`
				PeerTitle  string `json:"peer_title"`
			} `json:"related_edges"`
			Gates []struct {
				GateDecisionID string `json:"gate_decision_id"`
				GateID         string `json:"gate_id"`
				State          string `json:"state"`
			} `json:"gates"`
			WorkBrief string `json:"work_brief"`
		}
		if err := json.Unmarshal(handoffBody, &hp); err != nil {
			t.Fatalf("unmarshal handoff (%s): %v", tc.agentType, err)
		}
		if hp.AgentType != tc.agentType {
			t.Fatalf("handoff agent_type = %q, want %q", hp.AgentType, tc.agentType)
		}
		if hp.ConfigFileName != tc.wantFile {
			t.Fatalf("handoff config_file_name = %q, want %q", hp.ConfigFileName, tc.wantFile)
		}
		for _, sub := range tc.wantSnippetMust {
			if !strings.Contains(hp.ConfigSnippet, sub) {
				t.Fatalf("handoff (%s) config_snippet missing %q: %s", tc.agentType, sub, hp.ConfigSnippet)
			}
		}
		if tc.validateJSON {
			var js any
			if err := json.Unmarshal([]byte(hp.ConfigSnippet), &js); err != nil {
				t.Fatalf("handoff (%s) config_snippet is not valid JSON: %v\n%s", tc.agentType, err, hp.ConfigSnippet)
			}
		}
		if tc.agentType == "cursor" {
			var cursorCfg struct {
				MCPServers map[string]struct {
					URL     string            `json:"url"`
					Headers map[string]string `json:"headers"`
				} `json:"mcpServers"`
			}
			if err := json.Unmarshal([]byte(hp.ConfigSnippet), &cursorCfg); err != nil {
				t.Fatalf("handoff (cursor) config_snippet structured unmarshal failed: %v\n%s", err, hp.ConfigSnippet)
			}
			srv, ok := cursorCfg.MCPServers["ai-sdlc-control-plane"]
			if !ok {
				t.Fatalf("handoff (cursor) missing mcpServers[\"ai-sdlc-control-plane\"]: %s", hp.ConfigSnippet)
			}
			if got := srv.Headers["Authorization"]; got != "Bearer ${env:SDLC_AGENT_PAT}" {
				t.Fatalf("handoff (cursor) mcpServers[\"ai-sdlc-control-plane\"].headers.Authorization = %q, want %q", got, "Bearer ${env:SDLC_AGENT_PAT}")
			}
		}
		if !strings.HasPrefix(hp.CommandTemplate, tc.wantCmdPrefix) {
			t.Fatalf("handoff (%s) command_template = %q, want prefix %q", tc.agentType, hp.CommandTemplate, tc.wantCmdPrefix)
		}
		if !strings.Contains(hp.CommandTemplate, string(specNode.NodeID)) {
			t.Fatalf("handoff (%s) command_template missing node_id %s: %q", tc.agentType, specNode.NodeID, hp.CommandTemplate)
		}
		if strings.Contains(hp.ConfigSnippet, "pat_") || strings.Contains(hp.WorkBrief, "pat_") {
			t.Fatalf("handoff (%s) leaked plaintext pat_ token!", tc.agentType)
		}
		if hp.Title != "ALPHA-BILLING-SPEC" || hp.AggregateVersion != specNode.AggregateVersion {
			t.Fatalf("handoff node metadata mismatch: title=%q ver=%d", hp.Title, hp.AggregateVersion)
		}
		if len(hp.WhySummaries) == 0 || len(hp.Rules) == 0 || len(hp.CornerCases) == 0 {
			t.Fatalf("handoff missing why/rules/corner_cases: %+v", hp)
		}
		if len(hp.RelatedEdges) == 0 || hp.RelatedEdges[0].PeerNodeID != string(promiseNode.NodeID) {
			t.Fatalf("handoff missing related edge to promise %s: %+v", promiseNode.NodeID, hp.RelatedEdges)
		}
		if len(hp.Gates) == 0 || hp.Gates[0].GateDecisionID != string(gate1View.GateDecisionID) || hp.Gates[0].State != "active" {
			t.Fatalf("handoff missing Gate1 active status: %+v", hp.Gates)
		}
		if !strings.Contains(hp.WorkBrief, "ALPHA-BILLING-SPEC") || !strings.Contains(hp.WorkBrief, "99.95%") && !strings.Contains(hp.WorkBrief, "Why:") {
			// Ensure work_brief renders Why, Rules, and CornerCases
			t.Fatalf("handoff work_brief missing expected details: %s", hp.WorkBrief)
		}
		if !strings.Contains(hp.WorkBrief, "Rule: fail closed on missing ACL") || !strings.Contains(hp.WorkBrief, "Corner: stale upstream invalidates task run") {
			t.Fatalf("handoff work_brief missing rules/corner_cases: %s", hp.WorkBrief)
		}
	}
}

// @bdd-scenario S1MVP_S05_2
func TestS1MVP_S05_2_InvalidAgentType422AndCrossBUHandoff403(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S05_2",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_2_InvalidAgentType422AndCrossBUHandoff403",
		"fake",
		"本機測試 PostgreSQL 16 + HTTP API",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := httpharness.SetupAgentMCPServer(t)
	alphaSpec := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "ALPHA-SPEC-S052", "Alpha spec summary", "usr-alpha-builder", identity.RoleBuilder)
	betaSecret := env.SeedNode(t, "bu-beta", "grp-beta-core", "spec", "BETA-SECRET-HANDOFF-999", "Beta top secret summary", "usr-beta-builder", identity.RoleBuilder)

	builderJWT := env.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")

	// 1. PUT invalid agent_type -> 422 application/problem+json
	stInvalidPut, hdrInvalidPut, bodyInvalidPut := httpharness.DoBearerJSON(t, http.MethodPut, env.Srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, map[string]any{
		"agent_type": "unknown_bot",
	})
	// AC-ASSERT: S1MVP_S05_2 非法 agent_type 回傳 HTTP 422 application/problem+json
	if stInvalidPut != http.StatusUnprocessableEntity {
		t.Fatalf("PUT invalid agent_type status = %d, want 422, body=%s", stInvalidPut, string(bodyInvalidPut))
	}
	if !strings.Contains(hdrInvalidPut.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("PUT invalid agent_type Content-Type = %q, want application/problem+json", hdrInvalidPut.Get("Content-Type"))
	}

	// 2. GET handoff with ?agent_type=unknown_bot -> 422 application/problem+json
	stInvalidQuery, hdrInvalidQuery, bodyInvalidQuery := httpharness.DoBearerJSON(t, http.MethodGet, fmt.Sprintf("%s/api/v1/business-units/bu-alpha/decision-nodes/%s/handoff?agent_type=unknown_bot", env.Srv.URL, alphaSpec.NodeID), builderJWT, nil, nil)
	if stInvalidQuery != http.StatusUnprocessableEntity {
		t.Fatalf("GET handoff invalid agent_type query status = %d, want 422, body=%s", stInvalidQuery, string(bodyInvalidQuery))
	}
	if !strings.Contains(hdrInvalidQuery.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("GET handoff invalid agent_type Content-Type = %q, want application/problem+json", hdrInvalidQuery.Get("Content-Type"))
	}

	// 3. Cross-BU handoff request (bu-alpha builder requests bu-beta node) -> 403 zero leak
	stCross, hdrCross, bodyCross := httpharness.DoBearerJSON(t, http.MethodGet, fmt.Sprintf("%s/api/v1/business-units/bu-beta/decision-nodes/%s/handoff", env.Srv.URL, betaSecret.NodeID), builderJWT, nil, nil)
	// AC-ASSERT: S1MVP_S05_2 跨 BU 請求交接包回傳 HTTP 403 且零洩漏他部機密
	if stCross != http.StatusForbidden {
		t.Fatalf("cross-BU handoff status = %d, want 403, body=%s", stCross, string(bodyCross))
	}
	if !strings.Contains(hdrCross.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("cross-BU handoff Content-Type = %q, want application/problem+json", hdrCross.Get("Content-Type"))
	}
	if strings.Contains(string(bodyCross), "BETA-SECRET-HANDOFF-999") {
		t.Fatalf("cross-BU handoff leaked beta secret: %s", string(bodyCross))
	}
}

// @bdd-scenario S1MVP_S06_1
func TestS1MVP_S06_1_MCPReadToolsAndSpecProposeWithOwnerAttribution(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S06_1",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_1_MCPReadToolsAndSpecProposeWithOwnerAttribution",
		"fake",
		"本機測試 PostgreSQL 16 + HTTP /mcp JSON-RPC 請求",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := httpharness.SetupAgentMCPServer(t)
	ctx := context.Background()

	promiseNode := env.SeedActivePromise(t, "bu-alpha", "grp-alpha-core", "ALPHA-CORE-PROMISE-S061", "Alpha promise for MCP S06_1")
	existingSpec := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "ALPHA-EXISTING-SPEC-S061", "Existing spec snapshot target", "usr-alpha-builder", identity.RoleBuilder)
	env.OpenAndApproveGate(t, "bu-alpha", gate.Gate1, existingSpec.NodeID, existingSpec.AggregateVersion, map[string]string{
		"spec_manifest": "sha256:existing-spec-v1",
		"base_commit":   strings.Repeat("2", 40),
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	builderJWT := env.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")
	pat := env.MintPAT(t, builderJWT, "local-codex-agent", []string{"mcp:read", "mcp:write"})

	// 1. promise.read
	st1, rpc1, raw1 := httpharness.DoMCP(t, env.Srv.URL, pat, "promise.read", map[string]any{
		"bu_id": "bu-alpha",
	})
	if st1 != http.StatusOK || rpc1.Error != nil || rpc1.Result == nil || rpc1.Result.IsError {
		t.Fatalf("promise.read failed: status=%d body=%s", st1, string(raw1))
	}
	var promiseOut appagent.PromiseReadResult
	if err := json.Unmarshal(rpc1.Result.StructuredContent, &promiseOut); err != nil {
		t.Fatalf("unmarshal promise.read structuredContent: %v", err)
	}
	if len(promiseOut.Promises) == 0 || promiseOut.Promises[0].NodeID != string(promiseNode.NodeID) || len(promiseOut.Promises[0].WhyRefs) == 0 {
		t.Fatalf("promise.read unexpected result: %+v", promiseOut)
	}

	// 2. goal.get_snapshot
	st2, rpc2, raw2 := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.get_snapshot", map[string]any{
		"bu_id":     "bu-alpha",
		"plan_link": fmt.Sprintf("bu://bu-alpha/nodes/%s", existingSpec.NodeID),
	})
	if st2 != http.StatusOK || rpc2.Error != nil || rpc2.Result == nil || rpc2.Result.IsError {
		t.Fatalf("goal.get_snapshot failed: status=%d body=%s", st2, string(raw2))
	}
	var snapOut appagent.NodeSnapshot
	if err := json.Unmarshal(rpc2.Result.StructuredContent, &snapOut); err != nil {
		t.Fatalf("unmarshal goal.get_snapshot structuredContent: %v", err)
	}
	if snapOut.NodeID != string(existingSpec.NodeID) || snapOut.AggregateVersion != 1 || len(snapOut.Rules) == 0 || len(snapOut.CornerCases) == 0 || len(snapOut.Gates) == 0 {
		t.Fatalf("goal.get_snapshot missing expected fields: %+v", snapOut)
	}

	// 3. spec.propose
	st3, rpc3, raw3 := httpharness.DoMCP(t, env.Srv.URL, pat, "spec.propose", map[string]any{
		"bu_id":             "bu-alpha",
		"target_promise_id": string(promiseNode.NodeID),
		"node_type":         "spec",
		"initial_state":     "Proposed",
		"title":             "MCP-PROPOSED-SPEC-S061",
		"summary":           "Proposed by local agent over MCP",
		"rules":             []string{"Must pass independent TCA before evidence"},
		"corner_cases":      []string{"Reject when upstream promise is stale"},
		"why_refs": []map[string]any{{
			"source_type":         "doc",
			"snapshot_cas_digest": "sha256:" + strings.Repeat("d", 64),
			"source_id":           "spec-why-01",
			"summary":             "Aligns with ALPHA-CORE-PROMISE-S061",
		}},
		"spec_digest":     "sha256:" + strings.Repeat("e", 64),
		"base_commit":     strings.Repeat("a", 40),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        `"0"`,
		"idempotency_key": uuid.NewString(),
	})
	// AC-ASSERT: S1MVP_S06_1 spec.propose 建立 Proposed 節點與 Gate1 pending
	if st3 != http.StatusOK || rpc3.Error != nil || rpc3.Result == nil || rpc3.Result.IsError {
		t.Fatalf("spec.propose failed: status=%d body=%s", st3, string(raw3))
	}
	var propOut appagent.SpecProposeResult
	if err := json.Unmarshal(rpc3.Result.StructuredContent, &propOut); err != nil {
		t.Fatalf("unmarshal spec.propose structuredContent: %v", err)
	}
	if propOut.Node.LifecycleState != "Proposed" || propOut.Node.NodeID == "" {
		t.Fatalf("spec.propose node = %+v, want Proposed with non-empty node_id", propOut.Node)
	}
	if propOut.Edge.EdgeType != "implements" || propOut.Edge.TargetNodeID != string(promiseNode.NodeID) {
		t.Fatalf("spec.propose edge = %+v, want implements -> %s", propOut.Edge, promiseNode.NodeID)
	}
	if propOut.Gate.GateID != "Gate1" || propOut.Gate.State != "pending" || propOut.Gate.AuthorUserID != "usr-alpha-builder" {
		t.Fatalf("spec.propose gate = %+v, want Gate1 pending authored by usr-alpha-builder", propOut.Gate)
	}

	// 4. Directly verify DB events have actor_role='agent', actor_via='mcp', actor_owner_user_id='usr-alpha-builder' & VALID hash chain
	for _, agg := range []struct {
		aggType string
		aggID   string
	}{
		{decision.AggregateTypeDecisionNode, propOut.Node.NodeID},
		{decision.AggregateTypeImpactEdge, propOut.Edge.EdgeID},
		{gate.AggregateTypeGateDecision, propOut.Gate.GateDecisionID},
	} {
		evts, err := env.ES.ListAggregateEvents(ctx, agg.aggType, agg.aggID)
		if err != nil || len(evts) == 0 {
			t.Fatalf("list events for %s/%s: len=%d err=%v", agg.aggType, agg.aggID, len(evts), err)
		}
		for _, ev := range evts {
			// AC-ASSERT: S1MVP_S06_1 events 紀錄 actor_role='agent', actor_via='mcp', actor_owner_user_id='usr-alpha-builder'
			if ev.Actor.Role != identity.RoleAgent || ev.Actor.Via != identity.ViaMCP || ev.Actor.OwnerUserID != "usr-alpha-builder" {
				t.Fatalf("event %s actor = %+v, want role=agent via=mcp owner=usr-alpha-builder", ev.EventID, ev.Actor)
			}
		}
	}

	chainRes, err := env.ES.VerifyHashChain(ctx)
	if err != nil || !chainRes.Valid {
		t.Fatalf("VerifyHashChain valid=%v err=%v note=%s", chainRes.Valid, err, chainRes.FailureNote)
	}
}

// @bdd-scenario S1MVP_S06_2
func TestS1MVP_S06_2_MCPFailClosedCrossBUApproveGateMissingGate2AndStaleEvidence(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S06_2",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_2_MCPFailClosedCrossBUApproveGateMissingGate2AndStaleEvidence",
		"fake",
		"本機測試 PostgreSQL 16 + HTTP /mcp JSON-RPC 請求",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := httpharness.SetupAgentMCPServer(t)
	ctx := context.Background()

	// Seed bu-beta secret
	betaPromise := env.SeedActivePromise(t, "bu-beta", "grp-beta-core", "BETA-SECRET-MCP-888", "Beta confidential promise")

	// Seed bu-alpha nodes
	// (a) Active spec WITHOUT Gate2
	specNoGate2 := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "SPEC-NO-GATE2", "No Gate2", "usr-alpha-builder", identity.RoleBuilder)
	specNoGate2 = env.ActivateNodeViaGate(t, "bu-alpha", specNoGate2.NodeID, specNoGate2.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:no-g2",
		"base_commit":   strings.Repeat("3", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)

	// (b) Active spec with Gate2 at v1, then revised to v2 -> Gate2 version mismatch!
	specStaleGate2 := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "SPEC-VERSION-DRIFT-GATE2", "Gate2 v1 only", "usr-alpha-builder", identity.RoleBuilder)
	specStaleGate2 = env.ActivateNodeViaGate(t, "bu-alpha", specStaleGate2.NodeID, specStaleGate2.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:drift-g2-1",
		"base_commit":   strings.Repeat("4", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	env.OpenAndApproveGate(t, "bu-alpha", gate.Gate2, specStaleGate2.NodeID, specStaleGate2.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:drift-g2-1",
		"plan":                "plan-v1",
		"base_commit":         strings.Repeat("4", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp-read-write",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)
	// Revise specStaleGate2 so its version increments past Gate2's TargetAggregateVersion
	builderActor, _ := identity.NewActor("usr-alpha-builder", identity.RoleBuilder, identity.ViaWeb, "")
	newSum := "Revised summary bumping version without re-approving Gate2"
	if _, err := env.DecSvc.ReviseNode(ctx, appdecision.ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          specStaleGate2.NodeID,
		ExpectedVersion: specStaleGate2.AggregateVersion,
		Summary:         &newSum,
		Actor:           builderActor,
	}); err != nil {
		t.Fatalf("revise specStaleGate2: %v", err)
	}

	// (c) Upstream node + downstream Active spec with Gate2 active & TCA active (will be marked Stale after goal.start)
	upstreamPlan := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "plan", "UPSTREAM-PLAN-FOR-STALE", "Upstream plan", "usr-alpha-builder", identity.RoleBuilder)
	specForStaleTest := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "SPEC-WILL-GO-STALE", "Spec with Gate2 and TCA", "usr-alpha-builder", identity.RoleBuilder)
	if _, err := env.DecSvc.CreateImpactEdge(ctx, appdecision.CreateImpactEdgeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		SourceNodeID:    specForStaleTest.NodeID,
		TargetNodeID:    upstreamPlan.NodeID,
		EdgeType:        "depends_on",
		Actor:           builderActor,
	}); err != nil {
		t.Fatalf("create depends_on edge: %v", err)
	}
	specForStaleTest = env.ActivateNodeViaGate(t, "bu-alpha", specForStaleTest.NodeID, specForStaleTest.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:stale-test",
		"base_commit":   strings.Repeat("5", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	g2ForStale := env.OpenAndApproveGate(t, "bu-alpha", gate.Gate2, specForStaleTest.NodeID, specForStaleTest.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:stale-test",
		"plan":                "plan-v1",
		"base_commit":         strings.Repeat("5", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp-read-write",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)
	env.OpenAndApproveGate(t, "bu-alpha", gate.GateTCA, specForStaleTest.NodeID, specForStaleTest.AggregateVersion, map[string]string{
		"gate2_approval":   string(g2ForStale.GateDecisionID),
		"base_commit":      strings.Repeat("5", 40),
		"oracle_surface":   "sha256:" + strings.Repeat("f", 64),
		"expected_red":     "sha256:" + strings.Repeat("1", 64),
		"negative_control": "sha256:" + strings.Repeat("2", 64),
		"mutation":         "sha256:" + strings.Repeat("3", 64),
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	// (d) Active spec with Gate2 active but NO TCA (for missing TCA check on submit_evidence & gate.request_approval)
	specMissingTCA := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "SPEC-NO-TCA", "Spec with Gate2 only", "usr-alpha-builder", identity.RoleBuilder)
	specMissingTCA = env.ActivateNodeViaGate(t, "bu-alpha", specMissingTCA.NodeID, specMissingTCA.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:no-tca",
		"base_commit":   strings.Repeat("6", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	env.OpenAndApproveGate(t, "bu-alpha", gate.Gate2, specMissingTCA.NodeID, specMissingTCA.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:no-tca",
		"plan":                "plan-v1",
		"base_commit":         strings.Repeat("6", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp-read-write",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	// Open a pending Gate1 for HTTP PAT approve rejection check
	pendingGate := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "SPEC-PENDING-GATE", "Pending gate target", "usr-alpha-builder-2", identity.RoleBuilder)
	var pendingG1 auditstore.GateDecisionView
	if err := env.TxManager.WithinTx(ctx, func(txCtx context.Context) error {
		b2Actor, _ := identity.NewActor("usr-alpha-builder-2", identity.RoleBuilder, identity.ViaWeb, "")
		var err error
		pendingG1, err = env.GateSvc.OpenGateTx(txCtx, appgate.OpenGateCommand{
			BUID:                   "bu-alpha",
			ExpectedVersion:        0,
			GateID:                 string(gate.Gate1),
			TargetAggregateType:    decision.AggregateTypeDecisionNode,
			TargetAggregateID:      string(pendingGate.NodeID),
			TargetAggregateVersion: pendingGate.AggregateVersion,
			Bindings: []gate.BindingEntry{
				{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: "sha256:pending"},
				{Key: "base_commit", Kind: gate.BindingKindString, StringValue: strings.Repeat("7", 40)},
			},
			AuthorUserID: "usr-alpha-builder-2",
			Actor:        b2Actor,
			Principal: identity.Principal{
				UserID: "usr-alpha-builder-2",
				Roles:  []identity.Role{identity.RoleBuilder},
				BUIDs:  []string{"bu-alpha"},
				Groups: []string{"grp-alpha-core"},
			},
		})
		return err
	}); err != nil {
		t.Fatalf("open pending Gate1: %v", err)
	}

	builderJWT := env.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")
	pat := env.MintPAT(t, builderJWT, "local-agent-s062", []string{"mcp:read", "mcp:write"})

	// 1. Cross-BU reads fail closed with zero leak
	stCross1, rpcCross1, rawCross1 := httpharness.DoMCP(t, env.Srv.URL, pat, "promise.read", map[string]any{"bu_id": "bu-beta"})
	if stCross1 != http.StatusOK || rpcCross1.Result == nil || !rpcCross1.Result.IsError {
		t.Fatalf("cross-BU promise.read should return tool error: status=%d body=%s", stCross1, string(rawCross1))
	}
	errTxt1 := httpharness.MCPErrorText(rpcCross1)
	if strings.Contains(errTxt1, "not implemented") || strings.Contains(string(rawCross1), "BETA-SECRET-MCP-888") {
		t.Fatalf("cross-BU promise.read invalid error or leak: %s", string(rawCross1))
	}

	stCross2, rpcCross2, rawCross2 := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.get_snapshot", map[string]any{
		"bu_id":     "bu-beta",
		"plan_link": fmt.Sprintf("bu://bu-beta/nodes/%s", betaPromise.NodeID),
	})
	if stCross2 != http.StatusOK || rpcCross2.Result == nil || !rpcCross2.Result.IsError {
		t.Fatalf("cross-BU goal.get_snapshot should return tool error: status=%d body=%s", stCross2, string(rawCross2))
	}
	if strings.Contains(httpharness.MCPErrorText(rpcCross2), "not implemented") || strings.Contains(string(rawCross2), "BETA-SECRET-MCP-888") {
		t.Fatalf("cross-BU goal.get_snapshot invalid error or leak: %s", string(rawCross2))
	}

	// 2. Attempting to approve Gate via MCP (unregistered gate.approve / gate.decide + invalid target_gate on gate.request_approval + HTTP PAT decide)
	beforeGateAttempt := env.CountEvents(t)
	_, rpcApprove, rawApprove := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.approve", map[string]any{
		"bu_id":            "bu-alpha",
		"gate_decision_id": string(pendingG1.GateDecisionID),
	})
	if rpcApprove.Error == nil && (rpcApprove.Result == nil || !rpcApprove.Result.IsError) {
		t.Fatalf("gate.approve must not succeed: %s", string(rawApprove))
	}

	_, rpcReqG2, rawReqG2 := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate2",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      string(specNoGate2.NodeID),
		"target_aggregate_version": specNoGate2.AggregateVersion,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings": map[string]string{
			"taskrun_snapshot":            "sha256:1",
			"implementation_evidence_set": "sha256:2",
			"required_check_manifest":     "sha256:3",
			"review_section":              "sha256:4",
			"oracle_surface":              "sha256:5",
		},
	})
	if rpcReqG2.Result == nil || !rpcReqG2.Result.IsError || strings.Contains(httpharness.MCPErrorText(rpcReqG2), "not implemented") {
		t.Fatalf("gate.request_approval with non-Gate3 must fail closed cleanly: %s", string(rawReqG2))
	}

	stHTTPDecide, _, bodyHTTPDecide := httpharness.DoBearerJSON(t, http.MethodPost, fmt.Sprintf("%s/api/v1/business-units/bu-alpha/gates/%s/decisions", env.Srv.URL, pendingG1.GateDecisionID), pat, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "agent PAT must be rejected",
	})
	if stHTTPDecide != http.StatusForbidden {
		t.Fatalf("PAT HTTP gate decide status = %d, want 403, body=%s", stHTTPDecide, string(bodyHTTPDecide))
	}
	if after := env.CountEvents(t); after != beforeGateAttempt {
		t.Fatalf("gate approval attempts mutated events table: before=%d after=%d", beforeGateAttempt, after)
	}

	// 3. goal.start without Gate2 active AND with stale-version Gate2 -> fail closed, 0 events
	beforeGoalStart := env.CountEvents(t)
	_, rpcNoG2, rawNoG2 := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(specNoGate2.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specNoGate2.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if rpcNoG2.Result == nil || !rpcNoG2.Result.IsError || strings.Contains(httpharness.MCPErrorText(rpcNoG2), "not implemented") {
		t.Fatalf("goal.start without Gate2 must fail closed cleanly: %s", string(rawNoG2))
	}

	_, rpcDriftG2, rawDriftG2 := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(specStaleGate2.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specStaleGate2.AggregateVersion+1),
		"idempotency_key": uuid.NewString(),
	})
	if rpcDriftG2.Result == nil || !rpcDriftG2.Result.IsError || strings.Contains(httpharness.MCPErrorText(rpcDriftG2), "not implemented") {
		t.Fatalf("goal.start with version-mismatched Gate2 must fail closed cleanly: %s", string(rawDriftG2))
	}
	if after := env.CountEvents(t); after != beforeGoalStart {
		t.Fatalf("rejected goal.start calls mutated events table: before=%d after=%d", beforeGoalStart, after)
	}

	// 4. Start valid task_run on specForStaleTest, then propagate Stale via upstream revision, then submit_evidence -> fail closed, 0 events
	stStartOK, rpcStartOK, rawStartOK := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       fmt.Sprintf("bu://bu-alpha/nodes/%s", specForStaleTest.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specForStaleTest.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if stStartOK != http.StatusOK || rpcStartOK.Error != nil || rpcStartOK.Result == nil || rpcStartOK.Result.IsError {
		t.Fatalf("goal.start setup for stale test failed: status=%d body=%s", stStartOK, string(rawStartOK))
	}
	var trStale appagent.TaskRunPayloadV1
	if err := json.Unmarshal(rpcStartOK.Result.StructuredContent, &trStale); err != nil {
		t.Fatalf("unmarshal TaskRunPayloadV1: %v", err)
	}

	// Revise upstreamPlan -> specForStaleTest becomes Stale
	upSummary := "Upstream plan changed, downstream must freeze"
	if _, err := env.DecSvc.ReviseNode(ctx, appdecision.ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          upstreamPlan.NodeID,
		ExpectedVersion: upstreamPlan.AggregateVersion,
		Summary:         &upSummary,
		Actor:           builderActor,
	}); err != nil {
		t.Fatalf("revise upstream plan: %v", err)
	}
	staleView, err := env.DecSvc.GetNode(ctx, "bu-alpha", specForStaleTest.NodeID)
	if err != nil || staleView.LifecycleState != decision.StateStale {
		t.Fatalf("expected specForStaleTest to be Stale, got state=%s err=%v", staleView.LifecycleState, err)
	}

	beforeStaleSubmit := env.CountEvents(t)
	_, rpcStaleEv, rawStaleEv := httpharness.DoMCP(t, env.Srv.URL, pat, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            trStale.TaskRunID,
		"target_node_id":        string(specForStaleTest.NodeID),
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("a", 40),
		"pr_ref":                "PR-101",
		"oracle_surface_digest": "sha256:" + strings.Repeat("b", 64),
	})
	if rpcStaleEv.Result == nil || !rpcStaleEv.Result.IsError || strings.Contains(httpharness.MCPErrorText(rpcStaleEv), "not implemented") {
		t.Fatalf("taskrun.submit_evidence on Stale node must fail closed cleanly: %s", string(rawStaleEv))
	}
	if after := env.CountEvents(t); after != beforeStaleSubmit {
		t.Fatalf("stale taskrun.submit_evidence mutated events table: before=%d after=%d", beforeStaleSubmit, after)
	}

	// Also verify Active node without TCA active cannot submit_evidence or request Gate3
	stStartNoTCA, rpcStartNoTCA, rawStartNoTCA := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(specMissingTCA.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specMissingTCA.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if stStartNoTCA != http.StatusOK || rpcStartNoTCA.Error != nil || rpcStartNoTCA.Result == nil || rpcStartNoTCA.Result.IsError {
		t.Fatalf("goal.start on specMissingTCA failed: status=%d body=%s", stStartNoTCA, string(rawStartNoTCA))
	}
	var trNoTCA appagent.TaskRunPayloadV1
	if err := json.Unmarshal(rpcStartNoTCA.Result.StructuredContent, &trNoTCA); err != nil {
		t.Fatalf("unmarshal trNoTCA: %v", err)
	}

	beforeNoTCA := env.CountEvents(t)
	_, rpcNoTCAEv, rawNoTCAEv := httpharness.DoMCP(t, env.Srv.URL, pat, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            trNoTCA.TaskRunID,
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("c", 40),
		"pr_ref":                "PR-102",
		"oracle_surface_digest": "sha256:" + strings.Repeat("d", 64),
	})
	if rpcNoTCAEv.Result == nil || !rpcNoTCAEv.Result.IsError || strings.Contains(httpharness.MCPErrorText(rpcNoTCAEv), "not implemented") {
		t.Fatalf("taskrun.submit_evidence without TCA must fail closed cleanly: %s", string(rawNoTCAEv))
	}

	_, rpcNoTCAG3, rawNoTCAG3 := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "task_run",
		"target_aggregate_id":      trNoTCA.TaskRunID,
		"target_aggregate_version": 1,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings": map[string]string{
			"taskrun_snapshot":            "sha256:1",
			"implementation_evidence_set": "sha256:2",
			"required_check_manifest":     "sha256:3",
			"review_section":              "sha256:4",
			"oracle_surface":              "sha256:5",
		},
	})
	if rpcNoTCAG3.Result == nil || !rpcNoTCAG3.Result.IsError || strings.Contains(httpharness.MCPErrorText(rpcNoTCAG3), "not implemented") {
		t.Fatalf("gate.request_approval without TCA must fail closed cleanly: %s", string(rawNoTCAG3))
	}
	if after := env.CountEvents(t); after != beforeNoTCA {
		t.Fatalf("missing TCA calls mutated events table: before=%d after=%d", beforeNoTCA, after)
	}
}
