package e2e_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

type posrEdgeSnapshot struct {
	EdgeID           string
	BUID             string
	SourceNodeID     string
	TargetNodeID     string
	EdgeType         string
	AggregateVersion int64
	IsActive         bool
}

type posrGateSnapshot struct {
	GateDecisionID         string
	BUID                   string
	GateID                 string
	State                  string
	TargetAggregateType    string
	TargetAggregateID      string
	TargetAggregateVersion int64
	PlanID                 string
}

func snapshotImpactEdges(t *testing.T, pool *pgxpool.Pool, buID string) map[string]posrEdgeSnapshot {
	t.Helper()
	rows, err := pool.Query(
		context.Background(),
		`SELECT edge_id, bu_id, source_node_id, target_node_id, edge_type, aggregate_version, is_active
		 FROM impact_edges_projection
		 WHERE bu_id = $1
		 ORDER BY edge_id ASC`,
		buID,
	)
	if err != nil {
		t.Fatalf("snapshot impact edges for %s: %v", buID, err)
	}
	defer rows.Close()

	out := make(map[string]posrEdgeSnapshot)
	for rows.Next() {
		var s posrEdgeSnapshot
		if err := rows.Scan(&s.EdgeID, &s.BUID, &s.SourceNodeID, &s.TargetNodeID, &s.EdgeType, &s.AggregateVersion, &s.IsActive); err != nil {
			t.Fatalf("scan impact edge snapshot: %v", err)
		}
		out[s.EdgeID] = s
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate impact edge snapshots: %v", err)
	}
	return out
}

func snapshotInlineGates(t *testing.T, pool *pgxpool.Pool, buID string) map[string]posrGateSnapshot {
	t.Helper()
	rows, err := pool.Query(
		context.Background(),
		`SELECT gate_decision_id, bu_id, gate_id, state, target_aggregate_type, target_aggregate_id, target_aggregate_version, COALESCE(bindings->>'plan_id', '')
		 FROM gate_decisions_projection
		 WHERE bu_id = $1
		 ORDER BY gate_decision_id ASC`,
		buID,
	)
	if err != nil {
		t.Fatalf("snapshot inline gates for %s: %v", buID, err)
	}
	defer rows.Close()

	out := make(map[string]posrGateSnapshot)
	for rows.Next() {
		var s posrGateSnapshot
		if err := rows.Scan(&s.GateDecisionID, &s.BUID, &s.GateID, &s.State, &s.TargetAggregateType, &s.TargetAggregateID, &s.TargetAggregateVersion, &s.PlanID); err != nil {
			t.Fatalf("scan inline gate snapshot: %v", err)
		}
		out[s.GateDecisionID] = s
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate inline gate snapshots: %v", err)
	}
	return out
}

func assertImpactEdgesPreserved(t *testing.T, stage string, want, got map[string]posrEdgeSnapshot) {
	t.Helper()
	if len(got) < len(want) {
		t.Fatalf("%s: impact edges count shrank: got=%d want>=%d", stage, len(got), len(want))
	}
	for id, exp := range want {
		act, ok := got[id]
		if !ok {
			t.Fatalf("%s: original impact edge %s (%s -> %s [%s]) missing", stage, id, exp.SourceNodeID, exp.TargetNodeID, exp.EdgeType)
		}
		if act != exp {
			t.Fatalf("%s: original impact edge %s mutated: got=%+v want=%+v", stage, id, act, exp)
		}
	}
}

func assertInlineGatesPreserved(t *testing.T, stage string, want, got map[string]posrGateSnapshot) {
	t.Helper()
	if len(got) < len(want) {
		t.Fatalf("%s: inline gates count shrank: got=%d want>=%d", stage, len(got), len(want))
	}
	for id, exp := range want {
		act, ok := got[id]
		if !ok {
			t.Fatalf("%s: original inline gate %s (gate_id=%s target=%s) missing", stage, id, exp.GateID, exp.TargetAggregateID)
		}
		if act != exp {
			t.Fatalf("%s: original inline gate %s mutated: got=%+v want=%+v", stage, id, act, exp)
		}
	}
}

func findOptionalQuestion(t *testing.T, p s2PlanResp, layer string) (string, []string) {
	t.Helper()
	for _, q := range p.Questions {
		if q.Layer == layer && !q.Required && q.Status == "pending" {
			opts := make([]string, 0, len(q.Options))
			for _, o := range q.Options {
				opts = append(opts, o.ID)
			}
			return q.ID, opts
		}
	}
	t.Fatalf("no pending optional question for layer %q in plan %s", layer, p.PlanID)
	return "", nil
}

func skipQuestionAndDecode(t *testing.T, env *s2Env, jwt, buID, planID, qID string, ver int) s2PlanResp {
	t.Helper()
	st, hdr, b := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/"+buID+"/plans/"+planID+"/questions/"+qID+"/skip",
		jwt,
		writeHeaders(ver, ""),
		map[string]any{},
	)
	var out s2PlanResp
	if st != http.StatusOK || json.Unmarshal(b, &out) != nil {
		t.Fatalf("skip question %s failed: status=%d body=%s", qID, st, string(b))
	}
	if hdr.Get("ETag") == "" {
		t.Fatalf("expected ETag header on skip response for %s", qID)
	}
	return out
}

func advanceLayerAndDecode(t *testing.T, env *s2Env, jwt, buID, planID string, ver int) s2PlanResp {
	t.Helper()
	st, hdr, b := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/"+buID+"/plans/"+planID+"/advance-layer",
		jwt,
		writeHeaders(ver, ""),
		map[string]any{},
	)
	var out s2PlanResp
	if st != http.StatusOK || json.Unmarshal(b, &out) != nil {
		t.Fatalf("advance-layer failed: status=%d body=%s", st, string(b))
	}
	if hdr.Get("ETag") == "" {
		t.Fatalf("expected ETag header on advance-layer response")
	}
	return out
}

func findQuestionStatus(t *testing.T, p s2PlanResp, qID string) string {
	t.Helper()
	for _, q := range p.Questions {
		if q.ID == qID {
			return q.Status
		}
	}
	t.Fatalf("question %s not found in plan %s", qID, p.PlanID)
	return ""
}

// @bdd-scenario POSR_S01_1
func TestPOSR_S01_1_OptionalQuestionSkipAndLockLifecycle(t *testing.T) {
	recordS2Source(t, "POSR_S01_1", "TestPOSR_S01_1_OptionalQuestionSkipAndLockLifecycle", "本機測試 PostgreSQL 16 + HTTP API + mock PlanAI")
	env := startStage2Server(t)
	sellerJWT := env.devLogin(t, "eason.seller@example.com")

	p := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{
		"title": "POSR Skip Lifecycle Plan",
		"goal":  "Verify optional question skip and lock across clarifying, ready, and applied",
	})
	bizOptID, bizOptOpts := findOptionalQuestion(t, p, "business")

	// 1. Skip optional business question during clarifying -> status/layer stay clarifying/business.
	p = skipQuestionAndDecode(t, env, sellerJWT, "bu-alpha", p.PlanID, bizOptID, p.Version)
	// AC-ASSERT: POSR_S01_1 clarifying 狀態略過選答題後狀態與層級不變，題目轉為 skipped 且 Overview pending_questions 排除 skipped
	if p.Status != "clarifying" || p.Layer != "business" || findQuestionStatus(t, p, bizOptID) != "skipped" {
		t.Fatalf("unexpected state after clarifying skip: status=%s layer=%s qStatus=%s", p.Status, p.Layer, findQuestionStatus(t, p, bizOptID))
	}

	stOv, _, bodyOv := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/workspace/overview", sellerJWT, nil, nil)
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
	if stOv != http.StatusOK || json.Unmarshal(bodyOv, &ov) != nil || len(ov.PlansSummary.Items) != 1 {
		t.Fatalf("overview failed: status=%d body=%s", stOv, string(bodyOv))
	}
	it := ov.PlansSummary.Items[0]
	if it.PendingQuestions != 1 || it.AnsweredQuestions != 0 || it.SkippedQuestions != 1 || it.TotalQuestions != 2 || ov.PlansSummary.PendingQuestions != 1 {
		t.Fatalf("overview counts mismatch after skip: summary=%d item=%+v", ov.PlansSummary.PendingQuestions, it)
	}

	// 2. Skipped question is locked against both answering and re-skipping.
	stAnsSkip, _, bodyAnsSkip := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/answers", sellerJWT, writeHeaders(p.Version, ""), map[string]any{
		"question_id": bizOptID, "selected_options": bizOptOpts[:1], "answered_role": "seller",
	})
	stReSkip, _, bodyReSkip := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/questions/"+bizOptID+"/skip", sellerJWT, writeHeaders(p.Version, ""), map[string]any{})
	// AC-ASSERT: POSR_S01_1 已略過題目不可補答亦不可重複略過，皆回傳 422 QUESTION_ALREADY_SKIPPED
	if stAnsSkip != http.StatusUnprocessableEntity || !strings.Contains(string(bodyAnsSkip), "QUESTION_ALREADY_SKIPPED") ||
		stReSkip != http.StatusUnprocessableEntity || !strings.Contains(string(bodyReSkip), "QUESTION_ALREADY_SKIPPED") {
		t.Fatalf("skipped lock failed: ans=%d (%s) reSkip=%d (%s)", stAnsSkip, string(bodyAnsSkip), stReSkip, string(bodyReSkip))
	}

	// 3. Complete required questions across 3 layers -> ready; skip optional product question in ready.
	p = env.advanceAllLayers(t, sellerJWT, "seller", "bu-alpha", p)
	if p.Status != "ready" {
		t.Fatalf("expected ready after required questions, got %s", p.Status)
	}
	prodOptID, _ := findOptionalQuestion(t, p, "product")
	p = skipQuestionAndDecode(t, env, sellerJWT, "bu-alpha", p.PlanID, prodOptID, p.Version)
	// AC-ASSERT: POSR_S01_1 ready 狀態略過選答題後維持 ready 且層級不變
	if p.Status != "ready" || p.Layer != "technical" || findQuestionStatus(t, p, prodOptID) != "skipped" {
		t.Fatalf("ready skip altered state unexpectedly: status=%s layer=%s qStatus=%s", p.Status, p.Layer, findQuestionStatus(t, p, prodOptID))
	}

	// 4. Apply plan -> applied; skip optional technical question in applied.
	stApply, _, bodyApply := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/apply", sellerJWT, writeHeaders(p.Version, ""), defaultGateBindings())
	var applyOut struct {
		Plan s2PlanResp `json:"plan"`
	}
	if stApply != http.StatusOK || json.Unmarshal(bodyApply, &applyOut) != nil {
		t.Fatalf("apply failed: status=%d body=%s", stApply, string(bodyApply))
	}
	p = applyOut.Plan
	techOptID, _ := findOptionalQuestion(t, p, "technical")
	p = skipQuestionAndDecode(t, env, sellerJWT, "bu-alpha", p.PlanID, techOptID, p.Version)
	// AC-ASSERT: POSR_S01_1 applied 狀態略過選答題後維持 applied 且鎖定該題（資料庫同步為 skipped）
	if p.Status != "applied" || findQuestionStatus(t, p, techOptID) != "skipped" {
		t.Fatalf("applied skip failed: status=%s qStatus=%s", p.Status, findQuestionStatus(t, p, techOptID))
	}
	dbStatus := queryOne[string](t, env.pool, `SELECT status FROM plan_questions WHERE plan_id = $1 AND question_id = $2`, p.PlanID, techOptID)
	if dbStatus != "skipped" {
		t.Fatalf("expected DB status skipped for %s, got %q", techOptID, dbStatus)
	}
}

// @bdd-scenario POSR_S01_2
func TestPOSR_S01_2_RequiredQuestionCannotSkip(t *testing.T) {
	recordS2Source(t, "POSR_S01_2", "TestPOSR_S01_2_RequiredQuestionCannotSkip", "本機測試 PostgreSQL 16 + HTTP API")
	env := startStage2Server(t)
	sellerJWT := env.devLogin(t, "eason.seller@example.com")

	p := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{
		"title": "POSR Required Skip Guard",
		"goal":  "Ensure required questions cannot be skipped and archived plans reject skip",
	})
	reqBizID, _ := env.findRequiredQuestion(t, p, "business")

	stReq, _, bodyReq := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/questions/"+reqBizID+"/skip",
		sellerJWT,
		writeHeaders(p.Version, ""),
		map[string]any{},
	)
	// AC-ASSERT: POSR_S01_2 必答題呼叫 skip 回傳 422 REQUIRED_QUESTION_CANNOT_SKIP 且題目仍維持 pending
	if stReq != http.StatusUnprocessableEntity || !strings.Contains(string(bodyReq), "REQUIRED_QUESTION_CANNOT_SKIP") {
		t.Fatalf("skip required question got status=%d body=%s, want 422 REQUIRED_QUESTION_CANNOT_SKIP", stReq, string(bodyReq))
	}
	if dbStatus := queryOne[string](t, env.pool, `SELECT status FROM plan_questions WHERE plan_id = $1 AND question_id = $2`, p.PlanID, reqBizID); dbStatus != "pending" {
		t.Fatalf("required question status mutated in DB: %q", dbStatus)
	}

	// Archived plan rejects skip with 422 PLAN_ARCHIVED.
	optBizID, _ := findOptionalQuestion(t, p, "business")
	env.mustExec(t, `UPDATE plans SET status = 'archived' WHERE plan_id = $1`, p.PlanID)
	stArch, _, bodyArch := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/questions/"+optBizID+"/skip",
		sellerJWT,
		writeHeaders(p.Version, ""),
		map[string]any{},
	)
	// AC-ASSERT: POSR_S01_2 archived 狀態呼叫 skip 回傳 422 PLAN_ARCHIVED
	if stArch != http.StatusUnprocessableEntity || !strings.Contains(string(bodyArch), "PLAN_ARCHIVED") {
		t.Fatalf("archived skip got status=%d body=%s, want 422 PLAN_ARCHIVED", stArch, string(bodyArch))
	}
}

// @bdd-scenario POSR_S02_1
func TestPOSR_S02_1_ReadyReopenRegeneratesDraftsAndManualAdvance(t *testing.T) {
	recordS2Source(t, "POSR_S02_1", "TestPOSR_S02_1_ReadyReopenRegeneratesDraftsAndManualAdvance", "本機測試 PostgreSQL 16 + HTTP API + mock PlanAI")
	env := startStage2Server(t)
	sellerJWT := env.devLogin(t, "eason.seller@example.com")

	p := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{
		"title": "POSR Ready Reopen Plan",
		"goal":  "Reopen ready plan by answering optional business question and manually advance back to ready",
	})
	p = env.advanceAllLayers(t, sellerJWT, "seller", "bu-alpha", p)
	if p.Status != "ready" || p.Layer != "technical" {
		t.Fatalf("expected ready/technical, got %s/%s", p.Status, p.Layer)
	}

	bizOptID, bizOptOpts := findOptionalQuestion(t, p, "business")
	// Answer optional business question while status is ready -> must reopen to clarifying/business, recalculate drafts, and NOT auto-advance!
	p = env.answerAndDecode(t, sellerJWT, "bu-alpha", p.PlanID, p.Version, map[string]any{
		"question_id":      bizOptID,
		"selected_options": bizOptOpts[:1],
		"other_text":       "Reopened from ready with retention priority",
		"answered_role":    "seller",
	})
	// AC-ASSERT: POSR_S02_1 ready 狀態補答 business 選答題退回 clarifying/business，重算 NodeDrafts 且不自動跳回 ready
	if p.Status != "clarifying" || p.Layer != "business" || findQuestionStatus(t, p, bizOptID) != "answered" || len(p.NodeDrafts) == 0 {
		t.Fatalf("expected clarifying/business with drafts after ready reopen, got status=%s layer=%s drafts=%d", p.Status, p.Layer, len(p.NodeDrafts))
	}
	draftText := string(p.NodeDrafts[0])
	if !strings.Contains(draftText, "4 answers") {
		t.Fatalf("expected recalculated draft reflecting 4 answers, got %s", draftText)
	}

	// Re-answering the same business question while clarifying must NOT auto-jump layers.
	p = env.answerAndDecode(t, sellerJWT, "bu-alpha", p.PlanID, p.Version, map[string]any{
		"question_id":      bizOptID,
		"selected_options": bizOptOpts[:1],
		"other_text":       "Updated retention note while clarifying",
		"answered_role":    "seller",
	})
	if p.Status != "clarifying" || p.Layer != "business" {
		t.Fatalf("re-answering while reopened must stay clarifying/business, got %s/%s", p.Status, p.Layer)
	}

	// Manual step-by-step advance: business -> product -> technical -> ready.
	p = advanceLayerAndDecode(t, env, sellerJWT, "bu-alpha", p.PlanID, p.Version)
	if p.Status != "clarifying" || p.Layer != "product" {
		t.Fatalf("expected clarifying/product after 1st advance, got %s/%s", p.Status, p.Layer)
	}
	p = advanceLayerAndDecode(t, env, sellerJWT, "bu-alpha", p.PlanID, p.Version)
	if p.Status != "clarifying" || p.Layer != "technical" {
		t.Fatalf("expected clarifying/technical after 2nd advance, got %s/%s", p.Status, p.Layer)
	}
	p = advanceLayerAndDecode(t, env, sellerJWT, "bu-alpha", p.PlanID, p.Version)
	// AC-ASSERT: POSR_S02_1 手動逐層呼叫 advance-layer 依序推進 business -> product -> technical -> ready
	if p.Status != "ready" || p.Layer != "technical" || len(p.NodeDrafts) == 0 {
		t.Fatalf("expected ready/technical after 3rd advance, got %s/%s drafts=%d", p.Status, p.Layer, len(p.NodeDrafts))
	}
}

// @bdd-scenario POSR_S03_1
func TestPOSR_S03_1_AppliedReopenManualAdvanceAndReapplyUpsert(t *testing.T) {
	recordS2Source(t, "POSR_S03_1", "TestPOSR_S03_1_AppliedReopenManualAdvanceAndReapplyUpsert", "本機測試 PostgreSQL 16 + HTTP API + mock PlanAI")
	env := startStage2Server(t)
	sellerJWT := env.devLogin(t, "eason.seller@example.com")

	p := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{
		"title": "POSR Applied Reopen & Reapply",
		"goal":  "Reopen applied plan, manually advance to ready, and reapply without breaking existing nodes or gates",
	})
	p = env.advanceAllLayers(t, sellerJWT, "seller", "bu-alpha", p)

	type applyPayload struct {
		Plan         s2PlanResp `json:"plan"`
		AppliedNodes []struct {
			DraftID string `json:"draft_id"`
			Node    struct {
				NodeID           string `json:"node_id"`
				NodeType         string `json:"node_type"`
				AggregateVersion int64  `json:"aggregate_version"`
			} `json:"node"`
		} `json:"applied_nodes"`
		OpenedGates []struct {
			GateDecisionID    string `json:"gate_decision_id"`
			GateID            string `json:"gate_id"`
			TargetAggregateID string `json:"target_aggregate_id"`
		} `json:"opened_gates"`
	}

	stApply1, _, bodyApply1 := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/apply", sellerJWT, writeHeaders(p.Version, ""), defaultGateBindings())
	var app1 applyPayload
	if stApply1 != http.StatusOK || json.Unmarshal(bodyApply1, &app1) != nil || app1.Plan.Status != "applied" {
		t.Fatalf("first apply failed: status=%d body=%s", stApply1, string(bodyApply1))
	}
	p = app1.Plan

	var firstGoalNodeID string
	var firstGoalVersion int64
	for _, an := range app1.AppliedNodes {
		if an.Node.NodeType == "goal" {
			firstGoalNodeID = an.Node.NodeID
			firstGoalVersion = an.Node.AggregateVersion
			break
		}
	}
	if firstGoalNodeID == "" || firstGoalVersion < 1 || len(app1.OpenedGates) < 2 {
		t.Fatalf("expected goal node and >=2 opened gates on first apply, got %+v", app1)
	}
	initialEdges := snapshotImpactEdges(t, env.pool, "bu-alpha")
	if len(initialEdges) < 3 {
		t.Fatalf("expected >=3 impact edges after first apply, got %d", len(initialEdges))
	}
	initialGates := snapshotInlineGates(t, env.pool, "bu-alpha")
	if len(initialGates) != len(app1.OpenedGates) {
		t.Fatalf("expected %d inline gates in DB after first apply, got %d", len(app1.OpenedGates), len(initialGates))
	}
	for _, g := range app1.OpenedGates {
		snap, ok := initialGates[g.GateDecisionID]
		if !ok {
			t.Fatalf("opened gate %s missing from initial DB snapshot", g.GateDecisionID)
		}
		if snap.GateID != g.GateID || snap.TargetAggregateID != g.TargetAggregateID || snap.PlanID != p.PlanID || snap.State == "" {
			t.Fatalf("unexpected initial gate snapshot for %s: got=%+v resp=%+v planID=%s", g.GateDecisionID, snap, g, p.PlanID)
		}
	}

	// 1. Reopen applied plan by answering optional technical question -> clarifying/technical (no PLAN_NOT_CLARIFYING).
	techOptID, techOptOpts := findOptionalQuestion(t, p, "technical")
	p = env.answerAndDecode(t, sellerJWT, "bu-alpha", p.PlanID, p.Version, map[string]any{
		"question_id":      techOptID,
		"selected_options": techOptOpts[:1],
		"answered_role":    "seller",
	})
	// AC-ASSERT: POSR_S03_1 applied 狀態補答選答題不報 PLAN_NOT_CLARIFYING，退回 clarifying/technical 且重算草案
	if p.Status != "clarifying" || p.Layer != "technical" || findQuestionStatus(t, p, techOptID) != "answered" {
		t.Fatalf("applied reopen failed: status=%s layer=%s", p.Status, p.Layer)
	}

	// 2. Manually advance technical -> ready.
	p = advanceLayerAndDecode(t, env, sellerJWT, "bu-alpha", p.PlanID, p.Version)
	if p.Status != "ready" {
		t.Fatalf("expected ready after manual advance from technical, got %s", p.Status)
	}

	// 3. Re-apply via HTTP API -> succeeds and keeps all previously applied nodes, gates, and edges intact.
	stApply2, _, bodyApply2 := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/apply", sellerJWT, writeHeaders(p.Version, ""), defaultGateBindings())
	var app2 applyPayload
	if stApply2 != http.StatusOK || json.Unmarshal(bodyApply2, &app2) != nil || app2.Plan.Status != "applied" {
		t.Fatalf("second apply failed: status=%d body=%s", stApply2, string(bodyApply2))
	}
	p = app2.Plan

	if gotGoal := queryOne[int](t, env.pool, `SELECT count(*) FROM decision_nodes_projection WHERE node_id = $1`, firstGoalNodeID); gotGoal != 1 {
		t.Fatalf("existing goal node %s missing after reapply", firstGoalNodeID)
	}
	edgesAfter2 := snapshotImpactEdges(t, env.pool, "bu-alpha")
	assertImpactEdgesPreserved(t, "reapply#2", initialEdges, edgesAfter2)
	if len(edgesAfter2) < len(initialEdges)*2 {
		t.Fatalf("expected impact edges to preserve existing and add new (>=%d), got %d", len(initialEdges)*2, len(edgesAfter2))
	}
	gatesAfter2 := snapshotInlineGates(t, env.pool, "bu-alpha")
	assertInlineGatesPreserved(t, "reapply#2", initialGates, gatesAfter2)

	// 4. Verify in-place upsert on existing low-risk target_node_id after a second reopen from applied.
	prodOptID, prodOptOpts := findOptionalQuestion(t, p, "product")
	p = env.answerAndDecode(t, sellerJWT, "bu-alpha", p.PlanID, p.Version, map[string]any{
		"question_id":      prodOptID,
		"selected_options": prodOptOpts[:1],
		"answered_role":    "seller",
	})
	if p.Status != "clarifying" || p.Layer != "product" {
		t.Fatalf("expected clarifying/product on 2nd reopen, got %s/%s", p.Status, p.Layer)
	}
	p = advanceLayerAndDecode(t, env, sellerJWT, "bu-alpha", p.PlanID, p.Version) // -> technical
	p = advanceLayerAndDecode(t, env, sellerJWT, "bu-alpha", p.PlanID, p.Version) // -> ready

	// Point the goal draft at firstGoalNodeID (at firstGoalVersion) to verify ReviseNodeTx upsert keeps its edges intact.
	env.mustExec(t, `UPDATE plan_node_drafts SET target_node_id = $1, target_version = $2, summary = 'Upserted goal summary after applied reopen' WHERE plan_id = $3 AND node_type = 'goal'`, firstGoalNodeID, firstGoalVersion, p.PlanID)

	stApply3, _, bodyApply3 := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/apply", sellerJWT, writeHeaders(p.Version, ""), defaultGateBindings())
	var app3 applyPayload
	// AC-ASSERT: POSR_S03_1 applied 退回並手動推進回 ready 後重新 Apply（含既有低風險節點 upsert）回傳 200 applied，既有節點升版且既有 Gate／邊關聯完整保留
	if stApply3 != http.StatusOK || json.Unmarshal(bodyApply3, &app3) != nil || app3.Plan.Status != "applied" {
		t.Fatalf("third apply with upsert failed: status=%d body=%s", stApply3, string(bodyApply3))
	}
	goalVer := queryOne[int64](t, env.pool, `SELECT aggregate_version FROM decision_nodes_projection WHERE node_id = $1`, firstGoalNodeID)
	if goalVer != firstGoalVersion+1 {
		t.Fatalf("expected upserted goal node %s at aggregate_version=%d, got %d", firstGoalNodeID, firstGoalVersion+1, goalVer)
	}
	edgesAfter3 := snapshotImpactEdges(t, env.pool, "bu-alpha")
	assertImpactEdgesPreserved(t, "reapply#3-upsert", initialEdges, edgesAfter3)
	gatesAfter3 := snapshotInlineGates(t, env.pool, "bu-alpha")
	assertInlineGatesPreserved(t, "reapply#3-upsert", initialGates, gatesAfter3)
}

// @bdd-scenario POSR_S04_1
func TestPOSR_S04_1_ETagConcurrencyConflictAndGroupACLGuards(t *testing.T) {
	recordS2Source(t, "POSR_S04_1", "TestPOSR_S04_1_ETagConcurrencyConflictAndGroupACLGuards", "本機測試 PostgreSQL 16 + HTTP API + 多群組多角色 JWT")
	env := startStage2Server(t)
	sellerJWT := env.devLogin(t, "eason.seller@example.com")   // groups: grp-sales, grp-alpha-core
	builderJWT := env.devLogin(t, "dev.builder@example.com")    // groups: grp-eng, grp-alpha-core (no grp-sales)
	auditorJWT := env.devLogin(t, "audit.viewer@example.com")   // read-only role
	betaJWT := env.devLogin(t, "beta.builder@example.com")      // cross-BU

	p := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{
		"title":            "POSR ACL & ETag Guard",
		"goal":             "Verify 403 Group ACL / role and 409 ETag conflict on skip and advance-layer",
		"visibility_group": "grp-sales",
	})
	reqBizID, reqBizOpts := env.findRequiredQuestion(t, p, "business")
	optBizID, _ := findOptionalQuestion(t, p, "business")

	skipPath := "/api/v1/business-units/bu-alpha/plans/" + p.PlanID + "/questions/" + optBizID + "/skip"
	advPath := "/api/v1/business-units/bu-alpha/plans/" + p.PlanID + "/advance-layer"

	// 1. 403 Forbidden: auditor, same-BU builder missing grp-sales, cross-BU user.
	for _, tc := range []struct {
		name string
		jwt  string
		path string
	}{
		{"auditor-skip", auditorJWT, skipPath},
		{"group-acl-skip", builderJWT, skipPath},
		{"cross-bu-skip", betaJWT, skipPath},
		{"auditor-advance", auditorJWT, advPath},
		{"group-acl-advance", builderJWT, advPath},
		{"cross-bu-advance", betaJWT, advPath},
	} {
		st, _, b := env.doJSON(t, http.MethodPost, tc.path, tc.jwt, writeHeaders(p.Version, ""), map[string]any{})
		// AC-ASSERT: POSR_S04_1 auditor、缺授權群組與跨 BU 呼叫 skip 或 advance-layer 一律回傳 403 Forbidden
		if st != http.StatusForbidden {
			t.Fatalf("%s: got status=%d want 403 body=%s", tc.name, st, string(b))
		}
	}

	// 2. 409 CONCURRENCY_CONFLICT: If-Match "0" and stale ETag on skip and advance-layer.
	for _, tc := range []struct {
		name string
		path string
		ver  int
	}{
		{"skip-zero", skipPath, 0},
		{"skip-stale", skipPath, p.Version + 10},
		{"adv-zero", advPath, 0},
		{"adv-stale", advPath, p.Version + 10},
	} {
		st, _, b := env.doJSON(t, http.MethodPost, tc.path, sellerJWT, writeHeaders(tc.ver, ""), map[string]any{})
		// AC-ASSERT: POSR_S04_1 skip 與 advance-layer 帶入 If-Match "0" 或過期版本回傳 409 CONCURRENCY_CONFLICT 且版本不變
		if st != http.StatusConflict || !strings.Contains(string(b), "CONCURRENCY_CONFLICT") {
			t.Fatalf("%s: got status=%d body=%s want 409 CONCURRENCY_CONFLICT", tc.name, st, string(b))
		}
	}
	if dbVer := queryOne[int](t, env.pool, `SELECT version FROM plans WHERE plan_id = $1`, p.PlanID); dbVer != p.Version {
		t.Fatalf("version mutated after 409 conflicts: got %d want %d", dbVer, p.Version)
	}

	// 3. Idempotency-Key replay returns identical 200 and ETag for skip and advance-layer.
	skipKey := uuid.NewString()
	stSkip1, hdrSkip1, bSkip1 := env.doJSON(t, http.MethodPost, skipPath, sellerJWT, writeHeaders(p.Version, skipKey), map[string]any{})
	stSkip2, hdrSkip2, _ := env.doJSON(t, http.MethodPost, skipPath, sellerJWT, writeHeaders(p.Version, skipKey), map[string]any{})
	if stSkip1 != http.StatusOK || stSkip2 != http.StatusOK || hdrSkip1.Get("ETag") == "" || hdrSkip1.Get("ETag") != hdrSkip2.Get("ETag") {
		t.Fatalf("skip idempotency replay mismatch: st=(%d,%d) etag=(%q,%q)", stSkip1, stSkip2, hdrSkip1.Get("ETag"), hdrSkip2.Get("ETag"))
	}
	_ = json.Unmarshal(bSkip1, &p)

	// Complete all layers to reach ready, then reopen at business layer and verify advance-layer idempotency replay.
	p = env.advanceAllLayers(t, sellerJWT, "seller", "bu-alpha", p)
	// Reopen at business layer, then verify advance-layer idempotency replay.
	p = env.answerAndDecode(t, sellerJWT, "bu-alpha", p.PlanID, p.Version, map[string]any{
		"question_id": reqBizID, "selected_options": reqBizOpts[:1], "other_text": "reopen for adv replay", "answered_role": "seller",
	})
	advKey := uuid.NewString()
	stAdv1, hdrAdv1, bAdv1 := env.doJSON(t, http.MethodPost, advPath, sellerJWT, writeHeaders(p.Version, advKey), map[string]any{})
	stAdv2, hdrAdv2, _ := env.doJSON(t, http.MethodPost, advPath, sellerJWT, writeHeaders(p.Version, advKey), map[string]any{})
	// AC-ASSERT: POSR_S04_1 skip 與 advance-layer 同 Idempotency-Key 重播回傳一致 200 與 ETag
	if stAdv1 != http.StatusOK || stAdv2 != http.StatusOK || hdrAdv1.Get("ETag") == "" || hdrAdv1.Get("ETag") != hdrAdv2.Get("ETag") {
		t.Fatalf("advance-layer idempotency replay mismatch: st=(%d,%d) etag=(%q,%q) body=%s", stAdv1, stAdv2, hdrAdv1.Get("ETag"), hdrAdv2.Get("ETag"), string(bAdv1))
	}
}
