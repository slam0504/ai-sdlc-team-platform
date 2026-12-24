package httpapi_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil/httpharness"
)

func TestP4_MCPAuthScopesRevocationAndSpoofing(t *testing.T) {
	env := httpharness.SetupAgentMCPServer(t)
	ctx := context.Background()

	promiseNode := env.SeedActivePromise(t, "bu-alpha", "grp-alpha-core", "ALPHA-PROMISE-REG", "Alpha promise")

	builderJWT := env.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")
	adminJWT := env.LoginAs(t, "sys.admin@example.com", "sub-platform-admin", "Taylor")
	auditorJWT := env.LoginAs(t, "audit.viewer@example.com", "sub-auditor", "Riley")

	// 1. Human JWT on /mcp -> 401 + WWW-Authenticate
	stJWT, rpcJWT, bodyJWT := httpharness.DoMCP(t, env.Srv.URL, builderJWT, "promise.read", map[string]any{"bu_id": "bu-alpha"})
	if stJWT != http.StatusUnauthorized {
		t.Fatalf("human JWT on /mcp status = %d, want 401, body=%s, rpc=%+v", stJWT, string(bodyJWT), rpcJWT)
	}

	// 2. Missing Authorization header -> 401
	stNoAuth, _, bodyNoAuth := httpharness.DoMCP(t, env.Srv.URL, "", "promise.read", map[string]any{"bu_id": "bu-alpha"})
	if stNoAuth != http.StatusUnauthorized {
		t.Fatalf("missing auth on /mcp status = %d, want 401, body=%s", stNoAuth, string(bodyNoAuth))
	}

	// 3. platform_admin PAT on /mcp & HTTP -> 403 everywhere
	adminPAT := env.MintPAT(t, adminJWT, "admin-pat", []string{"mcp:read", "mcp:write"})
	stAdminMCP, _, bodyAdminMCP := httpharness.DoMCP(t, env.Srv.URL, adminPAT, "promise.read", map[string]any{"bu_id": "bu-alpha"})
	if stAdminMCP != http.StatusForbidden {
		t.Fatalf("platform_admin PAT on /mcp status = %d, want 403, body=%s", stAdminMCP, string(bodyAdminMCP))
	}
	for _, ep := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, "/api/v1/business-units", nil},
		{http.MethodGet, "/api/v1/me/agent-profile", nil},
		{http.MethodPut, "/api/v1/me/agent-profile", map[string]any{"agent_type": "codex"}},
		{http.MethodGet, fmt.Sprintf("/api/v1/business-units/bu-alpha/decision-nodes/%s/handoff", promiseNode.NodeID), nil},
	} {
		st, _, b := httpharness.DoBearerJSON(t, ep.method, env.Srv.URL+ep.path, adminJWT, nil, ep.body)
		if st != http.StatusForbidden {
			t.Fatalf("platform_admin %s %s status = %d, want 403, body=%s", ep.method, ep.path, st, string(b))
		}
	}

	// 4. PAT Scopes Matrix: [] (default-deny), ["mcp:read"], ["mcp:write"]
	emptyScopePAT := env.MintPAT(t, builderJWT, "empty-scope", []string{})
	readOnlyPAT := env.MintPAT(t, builderJWT, "read-only", []string{"mcp:read"})
	writeOnlyPAT := env.MintPAT(t, builderJWT, "write-only", []string{"mcp:write"})

	if st, rpc, raw := httpharness.DoMCP(t, env.Srv.URL, emptyScopePAT, "promise.read", map[string]any{"bu_id": "bu-alpha"}); st != http.StatusOK || rpc.Result == nil || !rpc.Result.IsError {
		t.Fatalf("empty scope PAT promise.read must fail: st=%d body=%s", st, string(raw))
	}
	if st, rpc, raw := httpharness.DoMCP(t, env.Srv.URL, writeOnlyPAT, "promise.read", map[string]any{"bu_id": "bu-alpha"}); st != http.StatusOK || rpc.Result == nil || !rpc.Result.IsError {
		t.Fatalf("write-only PAT promise.read must fail: st=%d body=%s", st, string(raw))
	}
	if st, rpc, raw := httpharness.DoMCP(t, env.Srv.URL, readOnlyPAT, "promise.read", map[string]any{"bu_id": "bu-alpha"}); st != http.StatusOK || rpc.Result == nil || rpc.Result.IsError {
		t.Fatalf("read-only PAT promise.read should succeed: st=%d body=%s", st, string(raw))
	}
	specArgs := func(owner string) map[string]any {
		return map[string]any{
			"bu_id":             "bu-alpha",
			"target_promise_id": string(promiseNode.NodeID),
			"initial_state":     "Proposed",
			"title":             "Scope Check Spec",
			"summary":           "Check scope & owner spoofing",
			"rules":             []string{"R1"},
			"corner_cases":      []string{"C1"},
			"why_refs":          []map[string]any{{"source_type": "doc", "snapshot_cas_digest": "sha256:" + strings.Repeat("1", 64), "summary": "Why"}},
			"owner_user_id":     owner,
			"if_match":          `"0"`,
			"idempotency_key":   uuid.NewString(),
		}
	}
	if st, rpc, raw := httpharness.DoMCP(t, env.Srv.URL, readOnlyPAT, "spec.propose", specArgs("usr-alpha-builder")); st != http.StatusOK || rpc.Result == nil || !rpc.Result.IsError {
		t.Fatalf("read-only PAT spec.propose must fail: st=%d body=%s", st, string(raw))
	}

	// 5. owner_user_id spoofing rejected with 0 events
	beforeSpoof := env.CountEvents(t)
	if st, rpc, raw := httpharness.DoMCP(t, env.Srv.URL, writeOnlyPAT, "spec.propose", specArgs("usr-uria-owner")); st != http.StatusOK || rpc.Result == nil || !rpc.Result.IsError {
		t.Fatalf("owner_user_id spoofing must fail: st=%d body=%s", st, string(raw))
	}
	if after := env.CountEvents(t); after != beforeSpoof {
		t.Fatalf("spoofing mutated events: before=%d after=%d", beforeSpoof, after)
	}

	// 6. auditor PUT /agent-profile -> 403; auditor PAT read succeeds, write fails
	stAudPut, _, _ := httpharness.DoBearerJSON(t, http.MethodPut, env.Srv.URL+"/api/v1/me/agent-profile", auditorJWT, nil, map[string]any{"agent_type": "codex"})
	if stAudPut != http.StatusForbidden {
		t.Fatalf("auditor PUT /agent-profile status = %d, want 403", stAudPut)
	}
	// Seed an auditor-owned PAT directly via AuthStore to verify defense-in-depth
	auditorPAT := "pat_auditor_test_" + strings.Repeat("a", 32)
	if err := env.AuthStore.Create(ctx, identity.AgentTokenMeta{
		TokenID:     "tok-auditor-reg",
		OwnerUserID: "usr-audit-viewer",
		Name:        "auditor-ro",
		Scopes:      []string{"mcp:read", "mcp:write"},
		ExpiresAt:   promiseNode.CreatedAt.Add(365 * 24 * time.Hour),
	}, httpharness.SHA256Hex(auditorPAT)); err != nil {
		t.Fatalf("create auditor PAT: %v", err)
	}
	if st, rpc, raw := httpharness.DoMCP(t, env.Srv.URL, auditorPAT, "promise.read", map[string]any{"bu_id": "bu-alpha"}); st != http.StatusOK || rpc.Result == nil || rpc.Result.IsError {
		t.Fatalf("auditor PAT promise.read should succeed: st=%d body=%s", st, string(raw))
	}
	if st, rpc, raw := httpharness.DoMCP(t, env.Srv.URL, auditorPAT, "spec.propose", specArgs("usr-audit-viewer")); st != http.StatusOK || rpc.Result == nil || !rpc.Result.IsError {
		t.Fatalf("auditor PAT spec.propose must fail: st=%d body=%s", st, string(raw))
	}

	// 7. Revoked PAT and disabled owner immediately return 401 on /mcp
	stList, _, listBody := httpharness.DoBearerJSON(t, http.MethodGet, env.Srv.URL+"/api/v1/me/tokens", builderJWT, nil, nil)
	if stList != http.StatusOK {
		t.Fatalf("list tokens status = %d", stList)
	}
	var listOut struct {
		Items []struct {
			TokenID string `json:"token_id"`
			Name    string `json:"name"`
		} `json:"items"`
	}
	_ = json.Unmarshal(listBody, &listOut)
	var readOnlyTokID string
	for _, it := range listOut.Items {
		if it.Name == "read-only" {
			readOnlyTokID = it.TokenID
		}
	}
	stRev, _, _ := httpharness.DoBearerJSON(t, http.MethodDelete, env.Srv.URL+"/api/v1/me/tokens/"+readOnlyTokID, builderJWT, nil, nil)
	if stRev != http.StatusOK && stRev != http.StatusNoContent {
		t.Fatalf("revoke token status = %d", stRev)
	}
	stRevMCP, _, _ := httpharness.DoMCP(t, env.Srv.URL, readOnlyPAT, "promise.read", map[string]any{"bu_id": "bu-alpha"})
	if stRevMCP != http.StatusUnauthorized {
		t.Fatalf("revoked PAT on /mcp status = %d, want 401", stRevMCP)
	}

	// 8. Happy path: goal.start -> taskrun.submit_evidence -> gate.request_approval (Gate3 pending)
	fullPAT := env.MintPAT(t, builderJWT, "full-happy", []string{"mcp:read", "mcp:write"})
	specHappy := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "HAPPY-SPEC-P4", "Happy path spec", "usr-alpha-builder", identity.RoleBuilder)
	specHappy = env.ActivateNodeViaGate(t, "bu-alpha", specHappy.NodeID, specHappy.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:happy-1",
		"base_commit":   strings.Repeat("1", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	g2Happy := env.OpenAndApproveGate(t, "bu-alpha", gate.Gate2, specHappy.NodeID, specHappy.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:happy-1",
		"plan":                "plan-happy",
		"base_commit":         strings.Repeat("1", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)
	env.OpenAndApproveGate(t, "bu-alpha", gate.GateTCA, specHappy.NodeID, specHappy.AggregateVersion, map[string]string{
		"gate2_approval":   string(g2Happy.GateDecisionID),
		"base_commit":      strings.Repeat("1", 40),
		"oracle_surface":   "sha256:" + strings.Repeat("a", 64),
		"expected_red":     "sha256:" + strings.Repeat("b", 64),
		"negative_control": "sha256:" + strings.Repeat("c", 64),
		"mutation":         "sha256:" + strings.Repeat("d", 64),
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	stStart, rpcStart, rawStart := httpharness.DoMCP(t, env.Srv.URL, fullPAT, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       "bu://bu-alpha/nodes/" + string(specHappy.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specHappy.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if stStart != http.StatusOK || rpcStart.Result == nil || rpcStart.Result.IsError {
		t.Fatalf("happy goal.start failed: st=%d body=%s", stStart, string(rawStart))
	}
	var tr appagent.TaskRunPayloadV1
	_ = json.Unmarshal(rpcStart.Result.StructuredContent, &tr)

	stEv, rpcEv, rawEv := httpharness.DoMCP(t, env.Srv.URL, fullPAT, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            tr.TaskRunID,
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("9", 40),
		"pr_ref":                "PR-404",
		"oracle_surface_digest": "sha256:" + strings.Repeat("a", 64),
	})
	if stEv != http.StatusOK || rpcEv.Result == nil || rpcEv.Result.IsError {
		t.Fatalf("happy taskrun.submit_evidence failed: st=%d body=%s", stEv, string(rawEv))
	}
	var evOut appagent.SubmitEvidenceResult
	_ = json.Unmarshal(rpcEv.Result.StructuredContent, &evOut)

	stG3, rpcG3, rawG3 := httpharness.DoMCP(t, env.Srv.URL, fullPAT, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "task_run",
		"target_aggregate_id":      tr.TaskRunID,
		"target_aggregate_version": evOut.TaskRunVersion,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings": map[string]string{
			"taskrun_snapshot":            "sha256:snap",
			"implementation_evidence_set": "sha256:ies",
			"required_check_manifest":     "sha256:rcm",
			"review_section":              "sha256:rev",
			"oracle_surface":              "sha256:" + strings.Repeat("a", 64),
		},
	})
	if stG3 != http.StatusOK || rpcG3.Result == nil || rpcG3.Result.IsError {
		t.Fatalf("happy gate.request_approval failed: st=%d body=%s", stG3, string(rawG3))
	}
	var g3Out appagent.GateSnapshot
	_ = json.Unmarshal(rpcG3.Result.StructuredContent, &g3Out)
	if g3Out.GateID != "Gate3" || g3Out.State != "pending" {
		t.Fatalf("happy Gate3 = %+v, want Gate3 pending", g3Out)
	}

	// Verify task_run and Gate3 events have agent+mcp+owner_user_id
	for _, agg := range []struct{ t, id string }{
		{"task_run", tr.TaskRunID},
		{gate.AggregateTypeGateDecision, g3Out.GateDecisionID},
	} {
		evts, err := env.ES.ListAggregateEvents(ctx, agg.t, agg.id)
		if err != nil || len(evts) == 0 {
			t.Fatalf("list events %s/%s: len=%d err=%v", agg.t, agg.id, len(evts), err)
		}
		for _, ev := range evts {
			if ev.Actor.Role != identity.RoleAgent || ev.Actor.Via != identity.ViaMCP || ev.Actor.OwnerUserID != "usr-alpha-builder" {
				t.Fatalf("event %s actor = %+v, want agent/mcp/usr-alpha-builder", ev.EventID, ev.Actor)
			}
		}
	}

	// 9. Disable owner -> fullPAT on /mcp immediately returns 401
	stDis, _, disBody := httpharness.DoBearerJSON(t, http.MethodPost, env.Srv.URL+"/api/v1/admin/users/usr-alpha-builder/disable", adminJWT, nil, map[string]any{"reason": "offboarding"})
	if stDis != http.StatusOK {
		t.Fatalf("disable user status = %d body=%s", stDis, string(disBody))
	}
	stDisMCP, _, _ := httpharness.DoMCP(t, env.Srv.URL, fullPAT, "promise.read", map[string]any{"bu_id": "bu-alpha"})
	if stDisMCP != http.StatusUnauthorized {
		t.Fatalf("disabled owner PAT on /mcp status = %d, want 401", stDisMCP)
	}

	// 10. Visibility group isolation & padded BU/Group protection
	execNode, err := env.DecSvc.CreateNode(ctx, appdecision.CreateNodeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		NodeType:        "promise",
		Title:           "EXEC-ONLY-PROMISE",
		Summary:         "Hidden from non-exec",
		OwnerUserID:     "usr-uria-owner",
		OwnerRole:       string(identity.RoleBUOwner),
		VisibilityGroup: "grp-exec",
		Actor:           httpharness.MustActor(t, "usr-uria-owner", identity.RoleBUOwner),
	})
	if err != nil {
		t.Fatalf("create grp-exec promise: %v", err)
	}
	builder2JWT := env.LoginAs(t, "dev2.builder@example.com", "sub-alpha-builder-2", "Blair")
	builder2PAT := env.MintPAT(t, builder2JWT, "b2-pat", []string{"mcp:read"})
	if st, rpc, raw := httpharness.DoMCP(t, env.Srv.URL, builder2PAT, "promise.read", map[string]any{
		"bu_id":      "bu-alpha",
		"promise_id": string(execNode.NodeID),
	}); st != http.StatusOK || rpc.Result == nil || !rpc.Result.IsError {
		t.Fatalf("non-exec PAT reading grp-exec promise must fail: st=%d body=%s", st, string(raw))
	}
}

func TestP4_B1_MCPWriteIdempotencyReplayDeniedAfterGroupRevocation(t *testing.T) {
	env := httpharness.SetupAgentMCPServer(t)
	ctx := context.Background()

	promiseNode := env.SeedActivePromise(t, "bu-alpha", "grp-alpha-core", "ALPHA-PROMISE-B1", "Restricted promise")
	specNode := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "ALPHA-SPEC-B1-SECRET", "Restricted spec", "usr-alpha-builder", identity.RoleBuilder)
	specNode = env.ActivateNodeViaGate(t, "bu-alpha", specNode.NodeID, specNode.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:b1-spec-1",
		"base_commit":   strings.Repeat("1", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	g2 := env.OpenAndApproveGate(t, "bu-alpha", gate.Gate2, specNode.NodeID, specNode.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:b1-spec-1",
		"plan":                "plan-b1",
		"base_commit":         strings.Repeat("1", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)
	env.OpenAndApproveGate(t, "bu-alpha", gate.GateTCA, specNode.NodeID, specNode.AggregateVersion, map[string]string{
		"gate2_approval":   string(g2.GateDecisionID),
		"base_commit":      strings.Repeat("1", 40),
		"oracle_surface":   "sha256:" + strings.Repeat("a", 64),
		"expected_red":     "sha256:" + strings.Repeat("b", 64),
		"negative_control": "sha256:" + strings.Repeat("c", 64),
		"mutation":         "sha256:" + strings.Repeat("d", 64),
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	builderJWT := env.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")
	pat := env.MintPAT(t, builderJWT, "b1-pat", []string{"mcp:read", "mcp:write"})

	// 1. Call all 4 write tools with grp-alpha-core intact + verify normal idempotent replay
	specArgs := map[string]any{
		"bu_id":             "bu-alpha",
		"target_promise_id": string(promiseNode.NodeID),
		"initial_state":     "Proposed",
		"title":             "B1-PROPOSED-SPEC-TITLE",
		"summary":           "B1 spec summary",
		"rules":             []string{"R1"},
		"corner_cases":      []string{"C1"},
		"why_refs":          []map[string]any{{"source_type": "doc", "snapshot_cas_digest": "sha256:" + strings.Repeat("1", 64), "summary": "Why"}},
		"owner_user_id":     "usr-alpha-builder",
		"if_match":          `"0"`,
		"idempotency_key":   uuid.NewString(),
	}
	stSpec, rpcSpec, rawSpec := httpharness.DoMCP(t, env.Srv.URL, pat, "spec.propose", specArgs)
	if stSpec != http.StatusOK || rpcSpec.Result == nil || rpcSpec.Result.IsError {
		t.Fatalf("initial spec.propose failed: st=%d body=%s", stSpec, string(rawSpec))
	}
	var specOut appagent.SpecProposeResult
	_ = json.Unmarshal(rpcSpec.Result.StructuredContent, &specOut)

	evCountAfterSpec := env.CountEvents(t)
	stSpecReplay, rpcSpecReplay, rawSpecReplay := httpharness.DoMCP(t, env.Srv.URL, pat, "spec.propose", specArgs)
	if stSpecReplay != http.StatusOK || rpcSpecReplay.Result == nil || rpcSpecReplay.Result.IsError {
		t.Fatalf("authorized idempotent spec.propose replay failed: st=%d body=%s", stSpecReplay, string(rawSpecReplay))
	}
	if env.CountEvents(t) != evCountAfterSpec {
		t.Fatalf("authorized idempotent spec.propose replay must not add events")
	}

	goalArgs := map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       "bu://bu-alpha/nodes/" + string(specNode.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specNode.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	}
	stGoal, rpcGoal, rawGoal := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", goalArgs)
	if stGoal != http.StatusOK || rpcGoal.Result == nil || rpcGoal.Result.IsError {
		t.Fatalf("initial goal.start failed: st=%d body=%s", stGoal, string(rawGoal))
	}
	var tr appagent.TaskRunPayloadV1
	_ = json.Unmarshal(rpcGoal.Result.StructuredContent, &tr)

	evCountAfterGoal := env.CountEvents(t)
	stGoalReplay, rpcGoalReplay, rawGoalReplay := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", goalArgs)
	if stGoalReplay != http.StatusOK || rpcGoalReplay.Result == nil || rpcGoalReplay.Result.IsError {
		t.Fatalf("authorized idempotent goal.start replay failed: st=%d body=%s", stGoalReplay, string(rawGoalReplay))
	}
	if env.CountEvents(t) != evCountAfterGoal {
		t.Fatalf("authorized idempotent goal.start replay must not add events")
	}

	evArgs := map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            tr.TaskRunID,
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("9", 40),
		"pr_ref":                "PR-B1-404",
		"oracle_surface_digest": "sha256:" + strings.Repeat("a", 64),
	}
	stEv, rpcEv, rawEv := httpharness.DoMCP(t, env.Srv.URL, pat, "taskrun.submit_evidence", evArgs)
	if stEv != http.StatusOK || rpcEv.Result == nil || rpcEv.Result.IsError {
		t.Fatalf("initial taskrun.submit_evidence failed: st=%d body=%s", stEv, string(rawEv))
	}
	var evOut appagent.SubmitEvidenceResult
	_ = json.Unmarshal(rpcEv.Result.StructuredContent, &evOut)

	evCountAfterEv := env.CountEvents(t)
	stEvReplay, rpcEvReplay, rawEvReplay := httpharness.DoMCP(t, env.Srv.URL, pat, "taskrun.submit_evidence", evArgs)
	if stEvReplay != http.StatusOK || rpcEvReplay.Result == nil || rpcEvReplay.Result.IsError {
		t.Fatalf("authorized idempotent taskrun.submit_evidence replay failed: st=%d body=%s", stEvReplay, string(rawEvReplay))
	}
	if env.CountEvents(t) != evCountAfterEv {
		t.Fatalf("authorized idempotent taskrun.submit_evidence replay must not add events")
	}

	g3Args := map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "task_run",
		"target_aggregate_id":      tr.TaskRunID,
		"target_aggregate_version": evOut.TaskRunVersion,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings": map[string]string{
			"taskrun_snapshot":            "sha256:b1-snap",
			"implementation_evidence_set": "sha256:b1-ies",
			"required_check_manifest":     "sha256:b1-rcm",
			"review_section":              "sha256:b1-rev",
			"oracle_surface":              "sha256:" + strings.Repeat("a", 64),
		},
	}
	stG3, rpcG3, rawG3 := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", g3Args)
	if stG3 != http.StatusOK || rpcG3.Result == nil || rpcG3.Result.IsError {
		t.Fatalf("initial gate.request_approval failed: st=%d body=%s", stG3, string(rawG3))
	}
	var g3Out appagent.GateSnapshot
	_ = json.Unmarshal(rpcG3.Result.StructuredContent, &g3Out)

	evCountAfterG3 := env.CountEvents(t)
	stG3Replay, rpcG3Replay, rawG3Replay := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", g3Args)
	if stG3Replay != http.StatusOK || rpcG3Replay.Result == nil || rpcG3Replay.Result.IsError {
		t.Fatalf("authorized idempotent gate.request_approval replay failed: st=%d body=%s", stG3Replay, string(rawG3Replay))
	}
	if env.CountEvents(t) != evCountAfterG3 {
		t.Fatalf("authorized idempotent gate.request_approval replay must not add events")
	}

	// 2. Remove grp-alpha-core from directory_users while keeping bu-alpha and builder role
	if _, err := env.Pool.Exec(ctx, `UPDATE directory_users SET groups = '[]'::jsonb WHERE user_id = 'usr-alpha-builder'`); err != nil {
		t.Fatalf("remove group from directory_users: %v", err)
	}

	// 3. Resend all 4 write requests with SAME PAT, SAME idempotency_key, SAME payload -> all must be forbidden with zero leak & zero new events
	beforeDenied := env.CountEvents(t)
	deniedChecks := []struct {
		tool      string
		args      map[string]any
		forbidden []string
	}{
		{
			tool:      "spec.propose",
			args:      specArgs,
			forbidden: []string{"B1-PROPOSED-SPEC-TITLE", string(specOut.Node.NodeID), string(specOut.Gate.GateDecisionID)},
		},
		{
			tool:      "goal.start",
			args:      goalArgs,
			forbidden: []string{tr.TaskRunID, tr.Gate2DecisionID},
		},
		{
			tool:      "taskrun.submit_evidence",
			args:      evArgs,
			forbidden: []string{tr.TaskRunID, "PR-B1-404", evOut.TCADecisionID},
		},
		{
			tool:      "gate.request_approval",
			args:      g3Args,
			forbidden: []string{g3Out.GateDecisionID},
		},
	}

	for _, dc := range deniedChecks {
		st, rpc, raw := httpharness.DoMCP(t, env.Srv.URL, pat, dc.tool, dc.args)
		if st != http.StatusOK || rpc.Result == nil || !rpc.Result.IsError {
			t.Fatalf("%s replay after group revocation must return tool error: st=%d body=%s", dc.tool, st, string(raw))
		}
		errTxt := strings.ToLower(httpharness.MCPErrorText(rpc))
		if !strings.Contains(errTxt, "forbidden") && !strings.Contains(errTxt, "access denied") {
			t.Fatalf("%s replay after group revocation error = %q, want forbidden", dc.tool, httpharness.MCPErrorText(rpc))
		}
		for _, secret := range dc.forbidden {
			if secret != "" && strings.Contains(string(raw), secret) {
				t.Fatalf("%s replay after group revocation leaked %q in response: %s", dc.tool, secret, string(raw))
			}
		}
	}

	if after := env.CountEvents(t); after != beforeDenied {
		t.Fatalf("denied replays mutated events table: before=%d after=%d", beforeDenied, after)
	}
}

func TestP4_B2_AgentProfileRejectsPlaintextPATInAllFields(t *testing.T) {
	env := httpharness.SetupAgentMCPServer(t)
	ctx := context.Background()
	builderJWT := env.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")

	// 1. Save a clean valid profile first
	stClean, _, cleanBody := httpharness.DoBearerJSON(t, http.MethodPut, env.Srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, map[string]any{
		"agent_type":              "codex",
		"workspace_path_template": "~/clean-ws/{bu_id}",
		"output_format":           "markdown",
		"custom_config": map[string]string{
			"env_ref":     "SDLC_AGENT_PAT",
			"compat_mode": "compat_mode",
		},
	})
	if stClean != http.StatusOK {
		t.Fatalf("clean PUT /api/v1/me/agent-profile status = %d, want 200, body=%s", stClean, string(cleanBody))
	}

	assertDBUnchanged := func(label string) {
		t.Helper()
		var ws string
		var cfgRaw []byte
		if err := env.Pool.QueryRow(ctx, `SELECT workspace_path_template, custom_config FROM agent_profiles WHERE user_id = 'usr-alpha-builder'`).Scan(&ws, &cfgRaw); err != nil {
			t.Fatalf("%s query agent_profiles: %v", label, err)
		}
		if ws != "~/clean-ws/{bu_id}" {
			t.Fatalf("%s workspace_path_template overwritten to %q", label, ws)
		}
		var cfg map[string]string
		if err := json.Unmarshal(cfgRaw, &cfg); err != nil {
			t.Fatalf("%s unmarshal custom_config: %v", label, err)
		}
		if cfg["env_ref"] != "SDLC_AGENT_PAT" || cfg["compat_mode"] != "compat_mode" || len(cfg) != 2 {
			t.Fatalf("%s custom_config mutated to %+v", label, cfg)
		}
	}

	// 2. Reject plaintext PAT in workspace_path_template
	wsSecret := "pat_SECRET_WS_999"
	stWS, hdrWS, bodyWS := httpharness.DoBearerJSON(t, http.MethodPut, env.Srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, map[string]any{
		"agent_type":              "codex",
		"workspace_path_template": "~/work/" + wsSecret,
		"output_format":           "markdown",
	})
	if stWS != http.StatusUnprocessableEntity {
		t.Fatalf("workspace PAT status = %d, want 422, body=%s", stWS, string(bodyWS))
	}
	if !strings.Contains(hdrWS.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("workspace PAT Content-Type = %q, want application/problem+json", hdrWS.Get("Content-Type"))
	}
	if !strings.Contains(string(bodyWS), "SECRET_IN_PROFILE") {
		t.Fatalf("workspace PAT response missing SECRET_IN_PROFILE: %s", string(bodyWS))
	}
	if strings.Contains(string(bodyWS), wsSecret) {
		t.Fatalf("workspace PAT response echoed raw secret: %s", string(bodyWS))
	}
	assertDBUnchanged("after-workspace-pat")

	// 3. Reject plaintext PAT in custom_config value with '=' delimiter
	cfgValSecret := "pat_TEST_ONLY_888"
	stCfg, hdrCfg, bodyCfg := httpharness.DoBearerJSON(t, http.MethodPut, env.Srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, map[string]any{
		"agent_type":              "codex",
		"workspace_path_template": "~/clean-ws/{bu_id}",
		"output_format":           "markdown",
		"custom_config": map[string]string{
			"auth": "token=" + cfgValSecret,
		},
	})
	if stCfg != http.StatusUnprocessableEntity {
		t.Fatalf("custom_config value PAT status = %d, want 422, body=%s", stCfg, string(bodyCfg))
	}
	if !strings.Contains(hdrCfg.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("custom_config PAT Content-Type = %q, want application/problem+json", hdrCfg.Get("Content-Type"))
	}
	if !strings.Contains(string(bodyCfg), "SECRET_IN_PROFILE") {
		t.Fatalf("custom_config PAT response missing SECRET_IN_PROFILE: %s", string(bodyCfg))
	}
	if strings.Contains(string(bodyCfg), cfgValSecret) {
		t.Fatalf("custom_config PAT response echoed raw secret: %s", string(bodyCfg))
	}
	assertDBUnchanged("after-custom-config-value-pat")

	// 4. Reject plaintext PAT in custom_config key
	cfgKeySecret := "pat_KEY_SECRET_777"
	stKey, _, bodyKey := httpharness.DoBearerJSON(t, http.MethodPut, env.Srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, map[string]any{
		"agent_type":              "codex",
		"workspace_path_template": "~/clean-ws/{bu_id}",
		"output_format":           "markdown",
		"custom_config": map[string]string{
			cfgKeySecret: "some-value",
		},
	})
	if stKey != http.StatusUnprocessableEntity || strings.Contains(string(bodyKey), cfgKeySecret) {
		t.Fatalf("custom_config key PAT status=%d body=%s", stKey, string(bodyKey))
	}
	assertDBUnchanged("after-custom-config-key-pat")

	// 5. Reject alphanumeric-prefixed full issued PAT (prefixpat_ + 64 hex) in workspace_path_template, custom_config key, and custom_config value
	prefixedFullWS := "prefixpat_" + strings.Repeat("a", 64)
	prefixedFullKey := "prefixpat_" + strings.Repeat("b", 64)
	prefixedFullVal := "prefixpat_" + strings.Repeat("c", 64)
	for _, tc := range []struct {
		name   string
		secret string
		body   map[string]any
	}{
		{
			name:   "prefixed-full-pat-workspace",
			secret: prefixedFullWS,
			body: map[string]any{
				"agent_type":              "codex",
				"workspace_path_template": prefixedFullWS,
				"output_format":           "markdown",
			},
		},
		{
			name:   "prefixed-full-pat-custom-config-key",
			secret: prefixedFullKey,
			body: map[string]any{
				"agent_type":              "codex",
				"workspace_path_template": "~/clean-ws/{bu_id}",
				"output_format":           "markdown",
				"custom_config":           map[string]string{prefixedFullKey: "v"},
			},
		},
		{
			name:   "prefixed-full-pat-custom-config-value",
			secret: prefixedFullVal,
			body: map[string]any{
				"agent_type":              "codex",
				"workspace_path_template": "~/clean-ws/{bu_id}",
				"output_format":           "markdown",
				"custom_config":           map[string]string{"auth": prefixedFullVal},
			},
		},
	} {
		st, hdr, b := httpharness.DoBearerJSON(t, http.MethodPut, env.Srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, tc.body)
		if st != http.StatusUnprocessableEntity {
			t.Fatalf("%s status = %d, want 422, body=%s", tc.name, st, string(b))
		}
		if !strings.Contains(hdr.Get("Content-Type"), "application/problem+json") {
			t.Fatalf("%s Content-Type = %q, want application/problem+json", tc.name, hdr.Get("Content-Type"))
		}
		if !strings.Contains(string(b), "SECRET_IN_PROFILE") {
			t.Fatalf("%s response missing SECRET_IN_PROFILE: %s", tc.name, string(b))
		}
		if strings.Contains(string(b), tc.secret) {
			t.Fatalf("%s response echoed raw secret: %s", tc.name, string(b))
		}
		assertDBUnchanged(tc.name)
	}

	// 6. Reject plaintext PAT placed in agent_type, enabled_tools, or handoff query parameter without echoing raw input
	agentTypeSecret := "pat_" + strings.Repeat("d", 64)
	stAT, hdrAT, bodyAT := httpharness.DoBearerJSON(t, http.MethodPut, env.Srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, map[string]any{
		"agent_type":              agentTypeSecret,
		"workspace_path_template": "~/clean-ws/{bu_id}",
		"output_format":           "markdown",
	})
	if stAT != http.StatusUnprocessableEntity {
		t.Fatalf("agent_type PAT status = %d, want 422, body=%s", stAT, string(bodyAT))
	}
	if !strings.Contains(hdrAT.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("agent_type PAT Content-Type = %q, want application/problem+json", hdrAT.Get("Content-Type"))
	}
	if !strings.Contains(string(bodyAT), "INVALID_AGENT_TYPE") {
		t.Fatalf("agent_type PAT response missing INVALID_AGENT_TYPE: %s", string(bodyAT))
	}
	if strings.Contains(string(bodyAT), agentTypeSecret) {
		t.Fatalf("agent_type PAT response echoed raw secret: %s", string(bodyAT))
	}
	assertDBUnchanged("after-agent-type-pat")

	toolSecret := "pat_" + strings.Repeat("e", 64)
	stTool, hdrTool, bodyTool := httpharness.DoBearerJSON(t, http.MethodPut, env.Srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, map[string]any{
		"agent_type":              "codex",
		"workspace_path_template": "~/clean-ws/{bu_id}",
		"output_format":           "markdown",
		"enabled_tools":           []string{toolSecret},
	})
	if stTool != http.StatusUnprocessableEntity {
		t.Fatalf("enabled_tools PAT status = %d, want 422, body=%s", stTool, string(bodyTool))
	}
	if !strings.Contains(hdrTool.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("enabled_tools PAT Content-Type = %q, want application/problem+json", hdrTool.Get("Content-Type"))
	}
	if !strings.Contains(string(bodyTool), "INVALID_MCP_TOOL") {
		t.Fatalf("enabled_tools PAT response missing INVALID_MCP_TOOL: %s", string(bodyTool))
	}
	if strings.Contains(string(bodyTool), toolSecret) {
		t.Fatalf("enabled_tools PAT response echoed raw secret: %s", string(bodyTool))
	}
	assertDBUnchanged("after-enabled-tools-pat")

	promiseNode := env.SeedActivePromise(t, "bu-alpha", "grp-alpha-core", "B2-HANDOFF-NODE", "Handoff PAT echo check")
	handoffSecret := "pat_" + strings.Repeat("f", 64)
	stHO, hdrHO, bodyHO := httpharness.DoBearerJSON(
		t,
		http.MethodGet,
		fmt.Sprintf("%s/api/v1/business-units/bu-alpha/decision-nodes/%s/handoff?agent_type=%s", env.Srv.URL, promiseNode.NodeID, handoffSecret),
		builderJWT,
		nil,
		nil,
	)
	if stHO != http.StatusUnprocessableEntity {
		t.Fatalf("handoff agent_type PAT status = %d, want 422, body=%s", stHO, string(bodyHO))
	}
	if !strings.Contains(hdrHO.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("handoff agent_type PAT Content-Type = %q, want application/problem+json", hdrHO.Get("Content-Type"))
	}
	if !strings.Contains(string(bodyHO), "INVALID_AGENT_TYPE") {
		t.Fatalf("handoff agent_type PAT response missing INVALID_AGENT_TYPE: %s", string(bodyHO))
	}
	if strings.Contains(string(bodyHO), handoffSecret) {
		t.Fatalf("handoff agent_type PAT response echoed raw secret: %s", string(bodyHO))
	}

	// 7. Reject raw JSON parse failures (duplicate PAT key in custom_config and unknown top-level PAT key) without echoing raw field names
	doBearerRawJSON := func(rawJSON string) (int, http.Header, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPut, env.Srv.URL+"/api/v1/me/agent-profile", strings.NewReader(rawJSON))
		if err != nil {
			t.Fatalf("new raw request: %v", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+builderJWT)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("do raw PUT /api/v1/me/agent-profile: %v", err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read raw response: %v", err)
		}
		return resp.StatusCode, resp.Header, b
	}

	dupKeyPAT := "pat_" + strings.Repeat("1", 64)
	unknownKeyPAT := "pat_" + strings.Repeat("2", 64)
	for _, tc := range []struct {
		name    string
		secret  string
		rawJSON string
	}{
		{
			name:    "duplicate-pat-key-in-custom-config",
			secret:  dupKeyPAT,
			rawJSON: fmt.Sprintf(`{"agent_type":"codex","custom_config":{"%s":"a","%s":"b"}}`, dupKeyPAT, dupKeyPAT),
		},
		{
			name:    "unknown-top-level-pat-key",
			secret:  unknownKeyPAT,
			rawJSON: fmt.Sprintf(`{"agent_type":"codex","%s":"x"}`, unknownKeyPAT),
		},
	} {
		st, hdr, b := doBearerRawJSON(tc.rawJSON)
		if st != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400, body=%s", tc.name, st, string(b))
		}
		if !strings.Contains(hdr.Get("Content-Type"), "application/problem+json") {
			t.Fatalf("%s Content-Type = %q, want application/problem+json", tc.name, hdr.Get("Content-Type"))
		}
		var pd struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(b, &pd); err != nil {
			t.Fatalf("%s unmarshal problem json: %v, body=%s", tc.name, err, string(b))
		}
		if pd.Code != "invalid_argument" {
			t.Fatalf("%s problem code = %q, want invalid_argument, body=%s", tc.name, pd.Code, string(b))
		}
		if strings.Contains(string(b), tc.secret) {
			t.Fatalf("%s response echoed raw PAT key: %s", tc.name, string(b))
		}
		assertDBUnchanged(tc.name)
	}
}

func TestP4_B3_Gate3RequestRejectsMismatchedBindingsAndSetsServerAuthoritativeFields(t *testing.T) {
	env := httpharness.SetupAgentMCPServer(t)
	ctx := context.Background()

	specNode := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "ALPHA-SPEC-B3", "Gate3 bindings check", "usr-alpha-builder", identity.RoleBuilder)
	specNode = env.ActivateNodeViaGate(t, "bu-alpha", specNode.NodeID, specNode.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:b3-spec",
		"base_commit":   strings.Repeat("2", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	g2 := env.OpenAndApproveGate(t, "bu-alpha", gate.Gate2, specNode.NodeID, specNode.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:b3-spec",
		"plan":                "plan-b3",
		"base_commit":         strings.Repeat("2", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)
	env.OpenAndApproveGate(t, "bu-alpha", gate.GateTCA, specNode.NodeID, specNode.AggregateVersion, map[string]string{
		"gate2_approval":   string(g2.GateDecisionID),
		"base_commit":      strings.Repeat("2", 40),
		"oracle_surface":   "sha256:" + strings.Repeat("a", 64),
		"expected_red":     "sha256:" + strings.Repeat("b", 64),
		"negative_control": "sha256:" + strings.Repeat("c", 64),
		"mutation":         "sha256:" + strings.Repeat("d", 64),
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	builderJWT := env.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")
	pat := env.MintPAT(t, builderJWT, "b3-pat", []string{"mcp:read", "mcp:write"})

	stStart, rpcStart, rawStart := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(specNode.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specNode.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if stStart != http.StatusOK || rpcStart.Result == nil || rpcStart.Result.IsError {
		t.Fatalf("goal.start setup failed: st=%d body=%s", stStart, string(rawStart))
	}
	var tr appagent.TaskRunPayloadV1
	_ = json.Unmarshal(rpcStart.Result.StructuredContent, &tr)

	stEv, rpcEv, rawEv := httpharness.DoMCP(t, env.Srv.URL, pat, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            tr.TaskRunID,
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("3", 40),
		"pr_ref":                "PR-B3-1",
		"oracle_surface_digest": "sha256:" + strings.Repeat("a", 64),
	})
	if stEv != http.StatusOK || rpcEv.Result == nil || rpcEv.Result.IsError {
		t.Fatalf("taskrun.submit_evidence setup failed: st=%d body=%s", stEv, string(rawEv))
	}
	var evOut appagent.SubmitEvidenceResult
	_ = json.Unmarshal(rpcEv.Result.StructuredContent, &evOut)

	countGates := func() int64 {
		t.Helper()
		var n int64
		if err := env.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM gate_decisions_projection`).Scan(&n); err != nil {
			t.Fatalf("count gates: %v", err)
		}
		return n
	}

	beforeEvents := env.CountEvents(t)
	beforeGates := countGates()

	baseBindings := func(extra map[string]string) map[string]string {
		m := map[string]string{
			"taskrun_snapshot":            "sha256:b3-snap",
			"implementation_evidence_set": "sha256:b3-ies",
			"required_check_manifest":     "sha256:b3-rcm",
			"review_section":              "sha256:b3-rev",
			"oracle_surface":              "sha256:" + strings.Repeat("a", 64),
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}

	// 1. Spoofed taskrun_id rejected
	_, rpcSpoofTR, rawSpoofTR := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "task_run",
		"target_aggregate_id":      tr.TaskRunID,
		"target_aggregate_version": evOut.TaskRunVersion,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings":                 baseBindings(map[string]string{"taskrun_id": "tr-spoofed-other"}),
	})
	if rpcSpoofTR.Result == nil || !rpcSpoofTR.Result.IsError || !strings.Contains(httpharness.MCPErrorText(rpcSpoofTR), "BINDING_TARGET_MISMATCH") {
		t.Fatalf("spoofed taskrun_id must fail with BINDING_TARGET_MISMATCH: %s", string(rawSpoofTR))
	}

	// 2. Contradictory requested_target_type rejected
	_, rpcSpoofType, rawSpoofType := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "task_run",
		"target_aggregate_id":      tr.TaskRunID,
		"target_aggregate_version": evOut.TaskRunVersion,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings":                 baseBindings(map[string]string{"requested_target_type": "decision_node"}),
	})
	if rpcSpoofType.Result == nil || !rpcSpoofType.Result.IsError || !strings.Contains(httpharness.MCPErrorText(rpcSpoofType), "BINDING_TARGET_MISMATCH") {
		t.Fatalf("contradictory requested_target_type must fail with BINDING_TARGET_MISMATCH: %s", string(rawSpoofType))
	}

	// 3. Spoofed taskrun_id when target_aggregate_type is decision_node rejected
	_, rpcNodeSpoof, rawNodeSpoof := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      string(specNode.NodeID),
		"target_aggregate_version": specNode.AggregateVersion,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings":                 baseBindings(map[string]string{"taskrun_id": "tr-spoofed-on-node"}),
	})
	if rpcNodeSpoof.Result == nil || !rpcNodeSpoof.Result.IsError || !strings.Contains(httpharness.MCPErrorText(rpcNodeSpoof), "BINDING_TARGET_MISMATCH") {
		t.Fatalf("taskrun_id on decision_node target must fail with BINDING_TARGET_MISMATCH: %s", string(rawNodeSpoof))
	}

	if env.CountEvents(t) != beforeEvents || countGates() != beforeGates {
		t.Fatalf("rejected Gate3 requests mutated DB: events %d->%d gates %d->%d", beforeEvents, env.CountEvents(t), beforeGates, countGates())
	}

	// 4. Clean bindings -> succeeds & server populates authoritative requested_target_type and taskrun_id in DB
	stOK, rpcOK, rawOK := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "task_run",
		"target_aggregate_id":      tr.TaskRunID,
		"target_aggregate_version": evOut.TaskRunVersion,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings":                 baseBindings(nil),
	})
	if stOK != http.StatusOK || rpcOK.Result == nil || rpcOK.Result.IsError {
		t.Fatalf("clean gate.request_approval failed: st=%d body=%s", stOK, string(rawOK))
	}
	var g3Out appagent.GateSnapshot
	_ = json.Unmarshal(rpcOK.Result.StructuredContent, &g3Out)
	if g3Out.GateID != "Gate3" || g3Out.State != "pending" {
		t.Fatalf("Gate3 output = %+v, want Gate3 pending", g3Out)
	}

	var storedBindingsRaw []byte
	if err := env.Pool.QueryRow(ctx, `SELECT bindings FROM gate_decisions_projection WHERE gate_decision_id = $1`, g3Out.GateDecisionID).Scan(&storedBindingsRaw); err != nil {
		t.Fatalf("query stored Gate3 bindings: %v", err)
	}
	var kv map[string]any
	if err := json.Unmarshal(storedBindingsRaw, &kv); err != nil {
		t.Fatalf("unmarshal stored bindings (%s): %v", string(storedBindingsRaw), err)
	}
	if kv["requested_target_type"] != "task_run" || kv["taskrun_id"] != tr.TaskRunID {
		t.Fatalf("DB Gate3 bindings missing authoritative target info: %+v", kv)
	}
}

func TestP4_S3_MCPGateAndStateRejectionSpecificReasons(t *testing.T) {
	env := httpharness.SetupAgentMCPServer(t)
	ctx := context.Background()
	builderActor := httpharness.MustActor(t, "usr-alpha-builder", identity.RoleBuilder)

	// 1. Active spec missing Gate2
	specNoG2 := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "S3-NO-G2", "Missing Gate2", "usr-alpha-builder", identity.RoleBuilder)
	specNoG2 = env.ActivateNodeViaGate(t, "bu-alpha", specNoG2.NodeID, specNoG2.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:s3-1",
		"base_commit":   strings.Repeat("1", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)

	// 2. Active spec with Gate2 at prior version (revised node version bump)
	specDriftG2 := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "S3-DRIFT-G2", "Version drift Gate2", "usr-alpha-builder", identity.RoleBuilder)
	specDriftG2 = env.ActivateNodeViaGate(t, "bu-alpha", specDriftG2.NodeID, specDriftG2.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:s3-2",
		"base_commit":   strings.Repeat("2", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	env.OpenAndApproveGate(t, "bu-alpha", gate.Gate2, specDriftG2.NodeID, specDriftG2.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:s3-2",
		"plan":                "plan-s3",
		"base_commit":         strings.Repeat("2", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)
	revSum := "Bumped version after Gate2"
	bumpedSpec, err := env.DecSvc.ReviseNode(ctx, appdecision.ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          specDriftG2.NodeID,
		ExpectedVersion: specDriftG2.AggregateVersion,
		Summary:         &revSum,
		Actor:           builderActor,
	})
	if err != nil {
		t.Fatalf("revise specDriftG2: %v", err)
	}

	// 3. Downstream spec with Gate2+TCA active -> taskrun started -> upstream revised -> Stale
	upstream := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "plan", "S3-UPSTREAM", "Upstream plan", "usr-alpha-builder", identity.RoleBuilder)
	specStale := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "S3-STALE", "Will become stale", "usr-alpha-builder", identity.RoleBuilder)
	if _, err := env.DecSvc.CreateImpactEdge(ctx, appdecision.CreateImpactEdgeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		SourceNodeID:    specStale.NodeID,
		TargetNodeID:    upstream.NodeID,
		EdgeType:        "depends_on",
		Actor:           builderActor,
	}); err != nil {
		t.Fatalf("create depends_on edge: %v", err)
	}
	specStale = env.ActivateNodeViaGate(t, "bu-alpha", specStale.NodeID, specStale.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:s3-3",
		"base_commit":   strings.Repeat("3", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	g2Stale := env.OpenAndApproveGate(t, "bu-alpha", gate.Gate2, specStale.NodeID, specStale.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:s3-3",
		"plan":                "plan-s3-stale",
		"base_commit":         strings.Repeat("3", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)
	env.OpenAndApproveGate(t, "bu-alpha", gate.GateTCA, specStale.NodeID, specStale.AggregateVersion, map[string]string{
		"gate2_approval":   string(g2Stale.GateDecisionID),
		"base_commit":      strings.Repeat("3", 40),
		"oracle_surface":   "sha256:" + strings.Repeat("a", 64),
		"expected_red":     "sha256:" + strings.Repeat("b", 64),
		"negative_control": "sha256:" + strings.Repeat("c", 64),
		"mutation":         "sha256:" + strings.Repeat("d", 64),
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	// 4. Active spec with Gate2 active, NO TCA
	specNoTCA := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "S3-NO-TCA", "Missing TCA", "usr-alpha-builder", identity.RoleBuilder)
	specNoTCA = env.ActivateNodeViaGate(t, "bu-alpha", specNoTCA.NodeID, specNoTCA.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:s3-4",
		"base_commit":   strings.Repeat("4", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	env.OpenAndApproveGate(t, "bu-alpha", gate.Gate2, specNoTCA.NodeID, specNoTCA.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:s3-4",
		"plan":                "plan-s3-notca",
		"base_commit":         strings.Repeat("4", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	builderJWT := env.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")
	pat := env.MintPAT(t, builderJWT, "s3-pat", []string{"mcp:read", "mcp:write"})

	// Case 1: goal.start missing Gate2 -> explicitly cites MISSING_ACTIVE_GATE2 / Gate2
	_, rpcNoG2, rawNoG2 := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(specNoG2.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specNoG2.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if rpcNoG2.Result == nil || !rpcNoG2.Result.IsError {
		t.Fatalf("expected error for missing Gate2: %s", string(rawNoG2))
	}
	errNoG2 := httpharness.MCPErrorText(rpcNoG2)
	if !strings.Contains(errNoG2, "MISSING_ACTIVE_GATE2") || !strings.Contains(errNoG2, "Gate2") {
		t.Fatalf("missing Gate2 reason = %q, want MISSING_ACTIVE_GATE2 mentioning Gate2", errNoG2)
	}

	// Case 2: goal.start with bumped node version -> explicitly cites Gate2 version mismatch
	_, rpcDrift, rawDrift := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(specDriftG2.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, bumpedSpec.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if rpcDrift.Result == nil || !rpcDrift.Result.IsError {
		t.Fatalf("expected error for version-drifted Gate2: %s", string(rawDrift))
	}
	errDrift := httpharness.MCPErrorText(rpcDrift)
	if !strings.Contains(errDrift, "MISSING_ACTIVE_GATE2") || !strings.Contains(errDrift, "Gate2") || !strings.Contains(errDrift, fmt.Sprintf("version %d", bumpedSpec.AggregateVersion)) {
		t.Fatalf("drifted Gate2 reason = %q, want MISSING_ACTIVE_GATE2 with Gate2 and version %d", errDrift, bumpedSpec.AggregateVersion)
	}

	// Case 3: taskrun.submit_evidence on Stale node (with TCA on prior active state) -> explicitly cites NODE_STALE_OR_INACTIVE / Stale
	_, rpcStartStale, rawStartStale := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(specStale.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specStale.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if rpcStartStale.Result == nil || rpcStartStale.Result.IsError {
		t.Fatalf("setup goal.start for stale test failed: %s", string(rawStartStale))
	}
	var trStale appagent.TaskRunPayloadV1
	_ = json.Unmarshal(rpcStartStale.Result.StructuredContent, &trStale)

	upSum := "Upstream changed"
	if _, err := env.DecSvc.ReviseNode(ctx, appdecision.ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          upstream.NodeID,
		ExpectedVersion: upstream.AggregateVersion,
		Summary:         &upSum,
		Actor:           builderActor,
	}); err != nil {
		t.Fatalf("revise upstream: %v", err)
	}
	staleNode, err := env.DecSvc.GetNode(ctx, "bu-alpha", specStale.NodeID)
	if err != nil || staleNode.LifecycleState != decision.StateStale {
		t.Fatalf("expected Stale node, got state=%s err=%v", staleNode.LifecycleState, err)
	}

	_, rpcStaleEv, rawStaleEv := httpharness.DoMCP(t, env.Srv.URL, pat, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            trStale.TaskRunID,
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("a", 40),
		"pr_ref":                "PR-S3-1",
		"oracle_surface_digest": "sha256:" + strings.Repeat("a", 64),
	})
	if rpcStaleEv.Result == nil || !rpcStaleEv.Result.IsError {
		t.Fatalf("expected error on Stale node submit_evidence: %s", string(rawStaleEv))
	}
	errStale := httpharness.MCPErrorText(rpcStaleEv)
	if !strings.Contains(errStale, "NODE_STALE_OR_INACTIVE") || !strings.Contains(errStale, "Stale") {
		t.Fatalf("Stale submit_evidence reason = %q, want NODE_STALE_OR_INACTIVE mentioning Stale", errStale)
	}

	// Case 4 & 5: Active node missing TCA -> submit_evidence & gate.request_approval cite MISSING_ACTIVE_TCA / TCA; non-Gate3 cites ONLY_GATE3_ALLOWED / Gate3
	_, rpcStartNoTCA, rawStartNoTCA := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(specNoTCA.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specNoTCA.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if rpcStartNoTCA.Result == nil || rpcStartNoTCA.Result.IsError {
		t.Fatalf("setup goal.start for no-TCA test failed: %s", string(rawStartNoTCA))
	}
	var trNoTCA appagent.TaskRunPayloadV1
	_ = json.Unmarshal(rpcStartNoTCA.Result.StructuredContent, &trNoTCA)

	_, rpcNoTCAEv, rawNoTCAEv := httpharness.DoMCP(t, env.Srv.URL, pat, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            trNoTCA.TaskRunID,
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("b", 40),
		"pr_ref":                "PR-S3-2",
		"oracle_surface_digest": "sha256:" + strings.Repeat("a", 64),
	})
	if rpcNoTCAEv.Result == nil || !rpcNoTCAEv.Result.IsError {
		t.Fatalf("expected error on missing-TCA submit_evidence: %s", string(rawNoTCAEv))
	}
	errNoTCAEv := httpharness.MCPErrorText(rpcNoTCAEv)
	if !strings.Contains(errNoTCAEv, "MISSING_ACTIVE_TCA") || !strings.Contains(errNoTCAEv, "TCA") {
		t.Fatalf("missing TCA submit_evidence reason = %q, want MISSING_ACTIVE_TCA mentioning TCA", errNoTCAEv)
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
	if rpcNoTCAG3.Result == nil || !rpcNoTCAG3.Result.IsError {
		t.Fatalf("expected error on missing-TCA gate.request_approval: %s", string(rawNoTCAG3))
	}
	errNoTCAG3 := httpharness.MCPErrorText(rpcNoTCAG3)
	if !strings.Contains(errNoTCAG3, "MISSING_ACTIVE_TCA") || !strings.Contains(errNoTCAG3, "TCA") {
		t.Fatalf("missing TCA gate.request_approval reason = %q, want MISSING_ACTIVE_TCA mentioning TCA", errNoTCAG3)
	}

	_, rpcNonGate3, rawNonGate3 := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate2",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      string(specNoG2.NodeID),
		"target_aggregate_version": specNoG2.AggregateVersion,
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
	if rpcNonGate3.Result == nil || !rpcNonGate3.Result.IsError {
		t.Fatalf("expected error on non-Gate3 gate.request_approval: %s", string(rawNonGate3))
	}
	errNonGate3 := httpharness.MCPErrorText(rpcNonGate3)
	if !strings.Contains(errNonGate3, "ONLY_GATE3_ALLOWED") || !strings.Contains(errNonGate3, "Gate3") {
		t.Fatalf("non-Gate3 gate.request_approval reason = %q, want ONLY_GATE3_ALLOWED mentioning Gate3", errNonGate3)
	}
}

func TestP4_R4B1_TCABindingOracleSurfaceAndGate2Verification(t *testing.T) {
	env := httpharness.SetupAgentMCPServer(t)
	ctx := context.Background()

	oracleA := "sha256:" + strings.Repeat("a", 64)
	oracleB := "sha256:" + strings.Repeat("b", 64)

	countGates := func() int64 {
		t.Helper()
		var n int64
		if err := env.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM gate_decisions_projection`).Scan(&n); err != nil {
			t.Fatalf("count gates: %v", err)
		}
		return n
	}

	builderJWT := env.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")
	pat := env.MintPAT(t, builderJWT, "r4b1-pat", []string{"mcp:read", "mcp:write"})

	// 1. Setup valid Node1, Gate2 (gd-gate2-1), TaskRun started with gd-gate2-1, and active TCA bound to oracleA + gd-gate2-1
	spec1 := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "R4B1-SPEC-1", "Valid TCA binding check", "usr-alpha-builder", identity.RoleBuilder)
	spec1 = env.ActivateNodeViaGate(t, "bu-alpha", spec1.NodeID, spec1.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:r4b1-1",
		"base_commit":   strings.Repeat("1", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	g2One := env.OpenAndApproveGate(t, "bu-alpha", gate.Gate2, spec1.NodeID, spec1.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:r4b1-1",
		"plan":                "plan-r4b1-1",
		"base_commit":         strings.Repeat("1", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)
	tcaOne := env.OpenAndApproveGate(t, "bu-alpha", gate.GateTCA, spec1.NodeID, spec1.AggregateVersion, map[string]string{
		"gate2_approval":   string(g2One.GateDecisionID),
		"base_commit":      strings.Repeat("1", 40),
		"oracle_surface":   oracleA,
		"expected_red":     "sha256:" + strings.Repeat("c", 64),
		"negative_control": "sha256:" + strings.Repeat("d", 64),
		"mutation":         "sha256:" + strings.Repeat("e", 64),
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	stStart1, rpcStart1, rawStart1 := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(spec1.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, spec1.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if stStart1 != http.StatusOK || rpcStart1.Result == nil || rpcStart1.Result.IsError {
		t.Fatalf("goal.start spec1 failed: st=%d body=%s", stStart1, string(rawStart1))
	}
	var tr1 appagent.TaskRunPayloadV1
	_ = json.Unmarshal(rpcStart1.Result.StructuredContent, &tr1)
	if tr1.Gate2DecisionID != string(g2One.GateDecisionID) {
		t.Fatalf("tr1.Gate2DecisionID = %q, want %q", tr1.Gate2DecisionID, g2One.GateDecisionID)
	}

	// 2. taskrun.submit_evidence with mismatched oracle_surface_digest (sha256:bbb...) -> TCA_ORACLE_SURFACE_MISMATCH, 0 events added
	beforeEv := env.CountEvents(t)
	beforeGates := countGates()
	_, rpcBadEv, rawBadEv := httpharness.DoMCP(t, env.Srv.URL, pat, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            tr1.TaskRunID,
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("5", 40),
		"pr_ref":                "PR-R4B1-BAD",
		"oracle_surface_digest": oracleB,
	})
	if rpcBadEv.Result == nil || !rpcBadEv.Result.IsError || !strings.Contains(httpharness.MCPErrorText(rpcBadEv), "TCA_ORACLE_SURFACE_MISMATCH") {
		t.Fatalf("mismatched oracle_surface_digest must fail with TCA_ORACLE_SURFACE_MISMATCH: %s", string(rawBadEv))
	}
	if env.CountEvents(t) != beforeEv {
		t.Fatalf("rejected submit_evidence mutated events: before=%d after=%d", beforeEv, env.CountEvents(t))
	}

	// 3. gate.request_approval (Gate3) with mismatched oracle_surface (sha256:bbb...) or omitted oracle_surface -> TCA_ORACLE_SURFACE_MISMATCH, 0 events & 0 gates added
	_, rpcBadG3Oracle, rawBadG3Oracle := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "task_run",
		"target_aggregate_id":      tr1.TaskRunID,
		"target_aggregate_version": 1,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings": map[string]string{
			"taskrun_snapshot":            "sha256:r4b1-snap",
			"implementation_evidence_set": "sha256:r4b1-ies",
			"required_check_manifest":     "sha256:r4b1-rcm",
			"review_section":              "sha256:r4b1-rev",
			"oracle_surface":              oracleB,
		},
	})
	if rpcBadG3Oracle.Result == nil || !rpcBadG3Oracle.Result.IsError || !strings.Contains(httpharness.MCPErrorText(rpcBadG3Oracle), "TCA_ORACLE_SURFACE_MISMATCH") {
		t.Fatalf("mismatched bindings.oracle_surface must fail with TCA_ORACLE_SURFACE_MISMATCH: %s", string(rawBadG3Oracle))
	}

	_, rpcMissingG3Oracle, rawMissingG3Oracle := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "task_run",
		"target_aggregate_id":      tr1.TaskRunID,
		"target_aggregate_version": 1,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings": map[string]string{
			"taskrun_snapshot":            "sha256:r4b1-snap",
			"implementation_evidence_set": "sha256:r4b1-ies",
			"required_check_manifest":     "sha256:r4b1-rcm",
			"review_section":              "sha256:r4b1-rev",
		},
	})
	if rpcMissingG3Oracle.Result == nil || !rpcMissingG3Oracle.Result.IsError || !strings.Contains(httpharness.MCPErrorText(rpcMissingG3Oracle), "TCA_ORACLE_SURFACE_MISMATCH") {
		t.Fatalf("omitted bindings.oracle_surface must fail with TCA_ORACLE_SURFACE_MISMATCH: %s", string(rawMissingG3Oracle))
	}
	if env.CountEvents(t) != beforeEv || countGates() != beforeGates {
		t.Fatalf("rejected Gate3 oracle requests mutated DB: events %d->%d gates %d->%d", beforeEv, env.CountEvents(t), beforeGates, countGates())
	}

	// 4. Setup Node2 + Gate2 (gd-gate2-real) + TaskRun bound to gd-gate2-real, but TCA bound to gd-gate2-other (same oracleA) -> TCA_GATE2_BINDING_MISMATCH
	spec2 := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "spec", "R4B1-SPEC-2", "Gate2 binding mismatch check", "usr-alpha-builder", identity.RoleBuilder)
	spec2 = env.ActivateNodeViaGate(t, "bu-alpha", spec2.NodeID, spec2.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:r4b1-2",
		"base_commit":   strings.Repeat("2", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	g2Real := env.OpenAndApproveGate(t, "bu-alpha", gate.Gate2, spec2.NodeID, spec2.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:r4b1-2",
		"plan":                "plan-r4b1-2",
		"base_commit":         strings.Repeat("2", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)
	env.OpenAndApproveGate(t, "bu-alpha", gate.GateTCA, spec2.NodeID, spec2.AggregateVersion, map[string]string{
		"gate2_approval":   "gd-gate2-other",
		"base_commit":      strings.Repeat("2", 40),
		"oracle_surface":   oracleA,
		"expected_red":     "sha256:" + strings.Repeat("c", 64),
		"negative_control": "sha256:" + strings.Repeat("d", 64),
		"mutation":         "sha256:" + strings.Repeat("e", 64),
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	stStart2, rpcStart2, rawStart2 := httpharness.DoMCP(t, env.Srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(spec2.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, spec2.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if stStart2 != http.StatusOK || rpcStart2.Result == nil || rpcStart2.Result.IsError {
		t.Fatalf("goal.start spec2 failed: st=%d body=%s", stStart2, string(rawStart2))
	}
	var tr2 appagent.TaskRunPayloadV1
	_ = json.Unmarshal(rpcStart2.Result.StructuredContent, &tr2)
	if tr2.Gate2DecisionID != string(g2Real.GateDecisionID) {
		t.Fatalf("tr2.Gate2DecisionID = %q, want %q", tr2.Gate2DecisionID, g2Real.GateDecisionID)
	}

	beforeG2MismatchEv := env.CountEvents(t)
	beforeG2MismatchGates := countGates()

	_, rpcG2MisEv, rawG2MisEv := httpharness.DoMCP(t, env.Srv.URL, pat, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            tr2.TaskRunID,
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("6", 40),
		"pr_ref":                "PR-R4B1-G2MIS",
		"oracle_surface_digest": oracleA,
	})
	if rpcG2MisEv.Result == nil || !rpcG2MisEv.Result.IsError || !strings.Contains(httpharness.MCPErrorText(rpcG2MisEv), "TCA_GATE2_BINDING_MISMATCH") {
		t.Fatalf("submit_evidence with mismatched TCA gate2_approval must fail with TCA_GATE2_BINDING_MISMATCH: %s", string(rawG2MisEv))
	}

	_, rpcG2MisG3, rawG2MisG3 := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "task_run",
		"target_aggregate_id":      tr2.TaskRunID,
		"target_aggregate_version": 1,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings": map[string]string{
			"taskrun_snapshot":            "sha256:r4b1-snap",
			"implementation_evidence_set": "sha256:r4b1-ies",
			"required_check_manifest":     "sha256:r4b1-rcm",
			"review_section":              "sha256:r4b1-rev",
			"oracle_surface":              oracleA,
		},
	})
	if rpcG2MisG3.Result == nil || !rpcG2MisG3.Result.IsError || !strings.Contains(httpharness.MCPErrorText(rpcG2MisG3), "TCA_GATE2_BINDING_MISMATCH") {
		t.Fatalf("gate.request_approval with mismatched TCA gate2_approval must fail with TCA_GATE2_BINDING_MISMATCH: %s", string(rawG2MisG3))
	}
	if env.CountEvents(t) != beforeG2MismatchEv || countGates() != beforeG2MismatchGates {
		t.Fatalf("rejected Gate2-mismatch requests mutated DB: events %d->%d gates %d->%d", beforeG2MismatchEv, env.CountEvents(t), beforeG2MismatchGates, countGates())
	}

	// 5. Back to valid spec1 + tr1 (matching oracleA & g2One.GateDecisionID) -> both submit_evidence and gate.request_approval succeed and open Gate3 pending
	stOK, rpcOK, rawOK := httpharness.DoMCP(t, env.Srv.URL, pat, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            tr1.TaskRunID,
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("7", 40),
		"pr_ref":                "PR-R4B1-OK",
		"oracle_surface_digest": oracleA,
	})
	if stOK != http.StatusOK || rpcOK.Result == nil || rpcOK.Result.IsError {
		t.Fatalf("valid taskrun.submit_evidence failed: st=%d body=%s", stOK, string(rawOK))
	}
	var evOut appagent.SubmitEvidenceResult
	_ = json.Unmarshal(rpcOK.Result.StructuredContent, &evOut)
	if evOut.TCADecisionID != string(tcaOne.GateDecisionID) || evOut.OracleSurfaceDigest != oracleA {
		t.Fatalf("unexpected SubmitEvidenceResult: %+v", evOut)
	}

	// Mismatched tca_approval binding must be rejected with BINDING_TARGET_MISMATCH before clean Gate3 request
	beforeBadTCAIDEv := env.CountEvents(t)
	beforeBadTCAIDGates := countGates()
	_, rpcBadTCAID, rawBadTCAID := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "task_run",
		"target_aggregate_id":      tr1.TaskRunID,
		"target_aggregate_version": evOut.TaskRunVersion,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings": map[string]string{
			"taskrun_snapshot":            "sha256:r4b1-snap",
			"implementation_evidence_set": "sha256:r4b1-ies",
			"required_check_manifest":     "sha256:r4b1-rcm",
			"review_section":              "sha256:r4b1-rev",
			"oracle_surface":              oracleA,
			"tca_approval":                "gd-tca-other",
		},
	})
	if rpcBadTCAID.Result == nil || !rpcBadTCAID.Result.IsError || !strings.Contains(httpharness.MCPErrorText(rpcBadTCAID), "BINDING_TARGET_MISMATCH") {
		t.Fatalf("mismatched tca_approval must fail with BINDING_TARGET_MISMATCH: %s", string(rawBadTCAID))
	}
	if env.CountEvents(t) != beforeBadTCAIDEv || countGates() != beforeBadTCAIDGates {
		t.Fatalf("rejected tca_approval mutated DB: events %d->%d gates %d->%d", beforeBadTCAIDEv, env.CountEvents(t), beforeBadTCAIDGates, countGates())
	}

	stG3OK, rpcG3OK, rawG3OK := httpharness.DoMCP(t, env.Srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "task_run",
		"target_aggregate_id":      tr1.TaskRunID,
		"target_aggregate_version": evOut.TaskRunVersion,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings": map[string]string{
			"taskrun_snapshot":            "sha256:r4b1-snap",
			"implementation_evidence_set": "sha256:r4b1-ies",
			"required_check_manifest":     "sha256:r4b1-rcm",
			"review_section":              "sha256:r4b1-rev",
			"oracle_surface":              oracleA,
			"tca_approval":                string(tcaOne.GateDecisionID),
		},
	})
	if stG3OK != http.StatusOK || rpcG3OK.Result == nil || rpcG3OK.Result.IsError {
		t.Fatalf("valid gate.request_approval failed: st=%d body=%s", stG3OK, string(rawG3OK))
	}
	var g3Out appagent.GateSnapshot
	_ = json.Unmarshal(rpcG3OK.Result.StructuredContent, &g3Out)
	if g3Out.GateID != "Gate3" || g3Out.State != "pending" {
		t.Fatalf("unexpected Gate3 result: %+v", g3Out)
	}
}

func TestP4_R5B1_SpecProposeRejectsStaleAndNonActivePromise(t *testing.T) {
	env := httpharness.SetupAgentMCPServer(t)
	ctx := context.Background()
	builderActor := httpharness.MustActor(t, "usr-alpha-builder", identity.RoleBuilder)

	// 1. Create an upstream node and an Active promise that depends_on it, then revise upstream to make promise Stale.
	upstream := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "strategy", "R5B1-UPSTREAM", "Upstream strategy", "usr-alpha-builder", identity.RoleBuilder)
	stalePromise := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "promise", "R5B1-STALE-PROMISE", "Promise to become stale", "usr-alpha-builder", identity.RoleBuilder)
	if _, err := env.DecSvc.CreateImpactEdge(ctx, appdecision.CreateImpactEdgeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		SourceNodeID:    stalePromise.NodeID,
		TargetNodeID:    upstream.NodeID,
		EdgeType:        "depends_on",
		Actor:           builderActor,
	}); err != nil {
		t.Fatalf("create depends_on edge for stale promise: %v", err)
	}
	stalePromise = env.ActivateNodeViaGate(t, "bu-alpha", stalePromise.NodeID, stalePromise.AggregateVersion, gate.GatePromiseChange, map[string]string{
		"promise_version_digest": "sha256:r5b1-stale-v1",
		"impact_graph_digest":    "sha256:r5b1-graph-v1",
		"why_context_snapshot":   "sha256:r5b1-why-v1",
	}, "usr-alpha-builder", "usr-uria-owner", identity.RoleBUOwner)

	upRev := "Upstream strategy changed"
	if _, err := env.DecSvc.ReviseNode(ctx, appdecision.ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          upstream.NodeID,
		ExpectedVersion: upstream.AggregateVersion,
		Summary:         &upRev,
		Actor:           builderActor,
	}); err != nil {
		t.Fatalf("revise upstream: %v", err)
	}
	staleCheck, err := env.DecSvc.GetNode(ctx, "bu-alpha", stalePromise.NodeID)
	if err != nil || staleCheck.LifecycleState != decision.StateStale {
		t.Fatalf("expected Stale promise, got state=%s err=%v", staleCheck.LifecycleState, err)
	}

	// 2. Create a Proposed (unconfirmed) promise.
	proposedPromise := env.SeedNode(t, "bu-alpha", "grp-alpha-core", "promise", "R5B1-PROPOSED-PROMISE", "Unconfirmed promise", "usr-alpha-builder", identity.RoleBuilder)
	if proposedPromise.LifecycleState != decision.StateProposed {
		t.Fatalf("expected Proposed promise, got %s", proposedPromise.LifecycleState)
	}

	builderJWT := env.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")
	pat := env.MintPAT(t, builderJWT, "r5b1-pat", []string{"mcp:read", "mcp:write"})

	countTables := func() (events, nodes, edges, gates int64) {
		t.Helper()
		for _, q := range []struct {
			sql string
			dst *int64
		}{
			{`SELECT COUNT(*) FROM events`, &events},
			{`SELECT COUNT(*) FROM decision_nodes_projection`, &nodes},
			{`SELECT COUNT(*) FROM impact_edges_projection`, &edges},
			{`SELECT COUNT(*) FROM gate_decisions_projection`, &gates},
		} {
			if err := env.Pool.QueryRow(ctx, q.sql).Scan(q.dst); err != nil {
				t.Fatalf("count query %s: %v", q.sql, err)
			}
		}
		return events, nodes, edges, gates
	}

	specArgs := func(promiseID decision.NodeID, title string) map[string]any {
		return map[string]any{
			"bu_id":             "bu-alpha",
			"target_promise_id": string(promiseID),
			"initial_state":     "Proposed",
			"title":             title,
			"summary":           "R5B1 test spec proposal",
			"rules":             []string{"R1"},
			"corner_cases":      []string{"C1"},
			"why_refs":          []map[string]any{{"source_type": "doc", "snapshot_cas_digest": "sha256:" + strings.Repeat("1", 64), "summary": "Why"}},
			"owner_user_id":     "usr-alpha-builder",
			"if_match":          `"0"`,
			"idempotency_key":   uuid.NewString(),
		}
	}

	// Case A: Stale promise -> rejected with TARGET_PROMISE_STALE, 0 rows added to all 4 tables
	e0, n0, ed0, g0 := countTables()
	stStale, rpcStale, rawStale := httpharness.DoMCP(t, env.Srv.URL, pat, "spec.propose", specArgs(stalePromise.NodeID, "SPEC-ON-STALE"))
	if stStale != http.StatusOK || rpcStale.Result == nil || !rpcStale.Result.IsError {
		t.Fatalf("spec.propose on Stale promise must return tool error: st=%d body=%s", stStale, string(rawStale))
	}
	if !strings.Contains(httpharness.MCPErrorText(rpcStale), "TARGET_PROMISE_STALE") {
		t.Fatalf("spec.propose on Stale promise error = %q, want TARGET_PROMISE_STALE", httpharness.MCPErrorText(rpcStale))
	}
	e1, n1, ed1, g1 := countTables()
	if e1 != e0 || n1 != n0 || ed1 != ed0 || g1 != g0 {
		t.Fatalf("spec.propose on Stale promise mutated DB: events %d->%d nodes %d->%d edges %d->%d gates %d->%d", e0, e1, n0, n1, ed0, ed1, g0, g1)
	}

	// Case B: Proposed promise -> rejected with TARGET_PROMISE_NOT_ACTIVE, 0 rows added to all 4 tables
	stProp, rpcProp, rawProp := httpharness.DoMCP(t, env.Srv.URL, pat, "spec.propose", specArgs(proposedPromise.NodeID, "SPEC-ON-PROPOSED"))
	if stProp != http.StatusOK || rpcProp.Result == nil || !rpcProp.Result.IsError {
		t.Fatalf("spec.propose on Proposed promise must return tool error: st=%d body=%s", stProp, string(rawProp))
	}
	if !strings.Contains(httpharness.MCPErrorText(rpcProp), "TARGET_PROMISE_NOT_ACTIVE") {
		t.Fatalf("spec.propose on Proposed promise error = %q, want TARGET_PROMISE_NOT_ACTIVE", httpharness.MCPErrorText(rpcProp))
	}
	e2, n2, ed2, g2 := countTables()
	if e2 != e0 || n2 != n0 || ed2 != ed0 || g2 != g0 {
		t.Fatalf("spec.propose on Proposed promise mutated DB: events %d->%d nodes %d->%d edges %d->%d gates %d->%d", e0, e2, n0, n2, ed0, ed2, g0, g2)
	}

	// Case C: Confirm same promise to Active -> spec.propose succeeds and creates Proposed spec + Gate1 pending
	activePromise := env.ActivateNodeViaGate(t, "bu-alpha", proposedPromise.NodeID, proposedPromise.AggregateVersion, gate.GatePromiseChange, map[string]string{
		"promise_version_digest": "sha256:r5b1-prop-v1",
		"impact_graph_digest":    "sha256:r5b1-prop-graph",
		"why_context_snapshot":   "sha256:r5b1-prop-why",
	}, "usr-alpha-builder", "usr-uria-owner", identity.RoleBUOwner)
	if activePromise.LifecycleState != decision.StateActive {
		t.Fatalf("expected Active promise, got %s", activePromise.LifecycleState)
	}

	stOK, rpcOK, rawOK := httpharness.DoMCP(t, env.Srv.URL, pat, "spec.propose", specArgs(activePromise.NodeID, "SPEC-ON-ACTIVE"))
	if stOK != http.StatusOK || rpcOK.Result == nil || rpcOK.Result.IsError {
		t.Fatalf("spec.propose on Active promise failed: st=%d body=%s", stOK, string(rawOK))
	}
	var specOut appagent.SpecProposeResult
	if err := json.Unmarshal(rpcOK.Result.StructuredContent, &specOut); err != nil {
		t.Fatalf("unmarshal spec.propose result: %v", err)
	}
	if specOut.Node.LifecycleState != string(decision.StateProposed) || specOut.Gate.GateID != "Gate1" || specOut.Gate.State != "pending" {
		t.Fatalf("unexpected spec.propose output on Active promise: %+v", specOut)
	}
}

func TestP4_R5S2_HTTPHandoffEnforcesPATReadScope(t *testing.T) {
	env := httpharness.SetupAgentMCPServer(t)

	promiseNode := env.SeedActivePromise(t, "bu-alpha", "grp-alpha-core", "R5S2-HTTP-SCOPE-PROMISE", "HTTP PAT scope check")
	builderJWT := env.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")

	emptyPAT := env.MintPAT(t, builderJWT, "r5s2-empty", []string{})
	writeOnlyPAT := env.MintPAT(t, builderJWT, "r5s2-write", []string{"mcp:write"})
	readPAT := env.MintPAT(t, builderJWT, "r5s2-read", []string{"mcp:read"})

	endpoints := []string{
		fmt.Sprintf("/api/v1/business-units/bu-alpha/decision-nodes/%s/handoff", promiseNode.NodeID),
		"/api/v1/business-units",
		"/api/v1/me/agent-profile",
	}

	// PATs without mcp:read must be rejected with 403 application/problem+json
	for _, tc := range []struct {
		name  string
		token string
	}{
		{"empty-scopes-pat", emptyPAT},
		{"write-only-pat", writeOnlyPAT},
	} {
		for _, ep := range endpoints {
			st, hdr, body := httpharness.DoBearerJSON(t, http.MethodGet, env.Srv.URL+ep, tc.token, nil, nil)
			if st != http.StatusForbidden {
				t.Fatalf("%s GET %s status = %d, want 403, body=%s", tc.name, ep, st, string(body))
			}
			if !strings.Contains(hdr.Get("Content-Type"), "application/problem+json") {
				t.Fatalf("%s GET %s Content-Type = %q, want application/problem+json", tc.name, ep, hdr.Get("Content-Type"))
			}
		}
	}

	// PAT with mcp:read and human JWT must both succeed with 200
	for _, tc := range []struct {
		name  string
		token string
	}{
		{"read-scope-pat", readPAT},
		{"human-jwt", builderJWT},
	} {
		for _, ep := range endpoints {
			st, _, body := httpharness.DoBearerJSON(t, http.MethodGet, env.Srv.URL+ep, tc.token, nil, nil)
			if st != http.StatusOK {
				t.Fatalf("%s GET %s status = %d, want 200, body=%s", tc.name, ep, st, string(body))
			}
		}
	}
}
