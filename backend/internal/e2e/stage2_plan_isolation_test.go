package e2e_test

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestS2_PlanPendingGateCountAndIsolation(t *testing.T) {
	env := startStage2Server(t)
	sellerJWT := env.devLogin(t, "eason.seller@example.com")

	applyPlanAndCollectGates := func(title, goal string) (string, []string) {
		p := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{"title": title, "goal": goal})
		p = env.advanceAllLayers(t, sellerJWT, "seller", "bu-alpha", p)
		st, _, body := env.doJSON(
			t,
			http.MethodPost,
			"/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/apply",
			sellerJWT,
			writeHeaders(p.Version, ""),
			defaultGateBindings(),
		)
		var out struct {
			OpenedGates []struct {
				GateDecisionID string `json:"gate_decision_id"`
			} `json:"opened_gates"`
		}
		if st != http.StatusOK || json.Unmarshal(body, &out) != nil || len(out.OpenedGates) == 0 {
			t.Fatalf("apply %s failed: status=%d body=%s", title, st, string(body))
		}
		ids := make([]string, 0, len(out.OpenedGates))
		for _, g := range out.OpenedGates {
			ids = append(ids, g.GateDecisionID)
		}
		return p.PlanID, ids
	}

	planAID, planAGates := applyPlanAndCollectGates("Isolation Plan A", "Deliver Plan A enterprise promise")
	planBID, planBGates := applyPlanAndCollectGates("Isolation Plan B", "Deliver Plan B enterprise spec")

	// 1. Workspace overview reports exact per-plan pending_gate_count and pending_gate_ids.
	stOv, _, bodyOv := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/workspace/overview", sellerJWT, nil, nil)
	var ov struct {
		PlansSummary struct {
			Items []struct {
				PlanID           string   `json:"plan_id"`
				PendingGateCount int      `json:"pending_gate_count"`
				PendingGateIDs   []string `json:"pending_gate_ids"`
			} `json:"items"`
		} `json:"plans_summary"`
	}
	if stOv != http.StatusOK || json.Unmarshal(bodyOv, &ov) != nil {
		t.Fatalf("GET workspace/overview failed: status=%d body=%s", stOv, string(bodyOv))
	}
	foundA, foundB := false, false
	for _, it := range ov.PlansSummary.Items {
		if it.PlanID == planAID {
			foundA = true
			if it.PendingGateCount != len(planAGates) || len(it.PendingGateIDs) != len(planAGates) {
				t.Fatalf("plan A pending gates mismatch: got count=%d ids=%v want=%v", it.PendingGateCount, it.PendingGateIDs, planAGates)
			}
			for _, gid := range planAGates {
				if !slices.Contains(it.PendingGateIDs, gid) {
					t.Fatalf("plan A summary missing gate %s: %v", gid, it.PendingGateIDs)
				}
			}
		}
		if it.PlanID == planBID {
			foundB = true
			if it.PendingGateCount != len(planBGates) || len(it.PendingGateIDs) != len(planBGates) {
				t.Fatalf("plan B pending gates mismatch: got count=%d ids=%v want=%v", it.PendingGateCount, it.PendingGateIDs, planBGates)
			}
			for _, gid := range planBGates {
				if !slices.Contains(it.PendingGateIDs, gid) {
					t.Fatalf("plan B summary missing gate %s: %v", gid, it.PendingGateIDs)
				}
			}
		}
	}
	if !foundA || !foundB {
		t.Fatalf("expected both plans in overview summary: foundA=%v foundB=%v", foundA, foundB)
	}

	// 2. GET /gates/inline?plan_id=<id> returns ONLY that plan's pending gates.
	checkFiltered := func(planID string, expectedIDs, forbiddenIDs []string) {
		st, _, body := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/gates/inline?state=pending&plan_id="+planID, sellerJWT, nil, nil)
		var resp struct {
			Items []struct {
				GateDecisionID string `json:"gate_decision_id"`
				PlanID         string `json:"plan_id"`
			} `json:"items"`
		}
		if st != http.StatusOK || json.Unmarshal(body, &resp) != nil {
			t.Fatalf("GET gates/inline?plan_id=%s failed: status=%d body=%s", planID, st, string(body))
		}
		if len(resp.Items) != len(expectedIDs) {
			t.Fatalf("plan %s filtered inline gates len=%d want=%d body=%s", planID, len(resp.Items), len(expectedIDs), string(body))
		}
		got := make([]string, 0, len(resp.Items))
		for _, item := range resp.Items {
			if item.PlanID != planID {
				t.Fatalf("gate %s returned plan_id=%q want=%q", item.GateDecisionID, item.PlanID, planID)
			}
			if slices.Contains(forbiddenIDs, item.GateDecisionID) {
				t.Fatalf("plan %s leaked gate %s from other plan", planID, item.GateDecisionID)
			}
			got = append(got, item.GateDecisionID)
		}
		for _, want := range expectedIDs {
			if !slices.Contains(got, want) {
				t.Fatalf("plan %s missing expected gate %s in %v", planID, want, got)
			}
		}
	}
	checkFiltered(planAID, planAGates, planBGates)
	checkFiltered(planBID, planBGates, planAGates)

	// 3. Unfiltered GET /gates/inline still returns all pending gates in the BU.
	stAll, _, bodyAll := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/gates/inline?state=pending", sellerJWT, nil, nil)
	var allResp struct {
		Items []struct {
			GateDecisionID string `json:"gate_decision_id"`
		} `json:"items"`
	}
	if stAll != http.StatusOK || json.Unmarshal(bodyAll, &allResp) != nil || len(allResp.Items) != len(planAGates)+len(planBGates) {
		t.Fatalf("unfiltered gates/inline failed: status=%d count=%d want=%d", stAll, len(allResp.Items), len(planAGates)+len(planBGates))
	}
}

func TestS2_LegacyPendingGateWithoutPlanBindingUpgradeCompatibility(t *testing.T) {
	env := startStage2Server(t)
	sellerJWT := env.devLogin(t, "eason.seller@example.com")

	applyPlan := func(title, goal string) (string, []string) {
		p := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{"title": title, "goal": goal})
		p = env.advanceAllLayers(t, sellerJWT, "seller", "bu-alpha", p)
		st, _, body := env.doJSON(
			t,
			http.MethodPost,
			"/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/apply",
			sellerJWT,
			writeHeaders(p.Version, ""),
			defaultGateBindings(),
		)
		var out struct {
			OpenedGates []struct {
				GateDecisionID string `json:"gate_decision_id"`
			} `json:"opened_gates"`
		}
		if st != http.StatusOK || json.Unmarshal(body, &out) != nil || len(out.OpenedGates) == 0 {
			t.Fatalf("apply %s failed: status=%d body=%s", title, st, string(body))
		}
		ids := make([]string, 0, len(out.OpenedGates))
		for _, g := range out.OpenedGates {
			ids = append(ids, g.GateDecisionID)
		}
		return p.PlanID, ids
	}

	planAID, planAGates := applyPlan("Legacy Upgrade Plan A", "Deliver Plan A legacy enterprise promise")
	planBID, planBGates := applyPlan("Legacy Upgrade Plan B", "Deliver Plan B enterprise spec")

	// Simulate pre-upgrade baseline (680ce94) pending gates by removing bindings["plan_id"] in PostgreSQL.
	if _, err := env.pool.Exec(
		context.Background(),
		`UPDATE gate_decisions_projection SET bindings = bindings - 'plan_id' WHERE bu_id = $1 AND gate_decision_id = ANY($2)`,
		"bu-alpha", planAGates,
	); err != nil {
		t.Fatalf("strip plan_id from legacy gate bindings: %v", err)
	}
	var stillHasPlanID bool
	if err := env.pool.QueryRow(
		context.Background(),
		`SELECT EXISTS (SELECT 1 FROM gate_decisions_projection WHERE bu_id = $1 AND gate_decision_id = ANY($2) AND bindings ? 'plan_id')`,
		"bu-alpha", planAGates,
	).Scan(&stillHasPlanID); err != nil || stillHasPlanID {
		t.Fatalf("expected bindings['plan_id'] stripped for %v (err=%v, stillHasPlanID=%v)", planAGates, err, stillHasPlanID)
	}

	// 1. GET /workspace/overview still counts Plan A's legacy pending gates via WhyReference/draft fallback.
	stOv, _, bodyOv := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/workspace/overview", sellerJWT, nil, nil)
	var ov struct {
		PlansSummary struct {
			Items []struct {
				PlanID           string   `json:"plan_id"`
				PendingGateCount int      `json:"pending_gate_count"`
				PendingGateIDs   []string `json:"pending_gate_ids"`
			} `json:"items"`
		} `json:"plans_summary"`
	}
	if stOv != http.StatusOK || json.Unmarshal(bodyOv, &ov) != nil {
		t.Fatalf("GET workspace/overview failed: status=%d body=%s", stOv, string(bodyOv))
	}
	foundA := false
	for _, it := range ov.PlansSummary.Items {
		if it.PlanID == planAID {
			foundA = true
			if it.PendingGateCount != len(planAGates) || len(it.PendingGateIDs) != len(planAGates) {
				t.Fatalf("legacy plan A pending gates mismatch: count=%d ids=%v want=%v", it.PendingGateCount, it.PendingGateIDs, planAGates)
			}
			for _, gid := range planAGates {
				if !slices.Contains(it.PendingGateIDs, gid) {
					t.Fatalf("legacy plan A summary missing gate %s: %v", gid, it.PendingGateIDs)
				}
			}
		}
	}
	if !foundA {
		t.Fatalf("plan A %s missing from workspace/overview", planAID)
	}

	// 2. GET /gates/inline?plan_id=<planA> returns the legacy gate; ?plan_id=<planB> strictly excludes it.
	stA, _, bodyA := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/gates/inline?state=pending&plan_id="+planAID, sellerJWT, nil, nil)
	var respA struct {
		Items []struct {
			GateDecisionID string `json:"gate_decision_id"`
			PlanID         string `json:"plan_id"`
		} `json:"items"`
	}
	if stA != http.StatusOK || json.Unmarshal(bodyA, &respA) != nil {
		t.Fatalf("GET gates/inline?plan_id=%s failed: status=%d body=%s", planAID, stA, string(bodyA))
	}
	if len(respA.Items) != len(planAGates) {
		t.Fatalf("legacy plan A inline gates len=%d want=%d body=%s", len(respA.Items), len(planAGates), string(bodyA))
	}
	for _, it := range respA.Items {
		if it.PlanID != planAID || !slices.Contains(planAGates, it.GateDecisionID) {
			t.Fatalf("unexpected gate in plan A inline list: %+v (want %v)", it, planAGates)
		}
	}

	stB, _, bodyB := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/gates/inline?state=pending&plan_id="+planBID, sellerJWT, nil, nil)
	var respB struct {
		Items []struct {
			GateDecisionID string `json:"gate_decision_id"`
			PlanID         string `json:"plan_id"`
		} `json:"items"`
	}
	if stB != http.StatusOK || json.Unmarshal(bodyB, &respB) != nil {
		t.Fatalf("GET gates/inline?plan_id=%s failed: status=%d body=%s", planBID, stB, string(bodyB))
	}
	if len(respB.Items) != len(planBGates) {
		t.Fatalf("plan B inline gates len=%d want=%d body=%s", len(respB.Items), len(planBGates), string(bodyB))
	}
	for _, it := range respB.Items {
		if slices.Contains(planAGates, it.GateDecisionID) {
			t.Fatalf("plan B leaked legacy plan A gate %s", it.GateDecisionID)
		}
	}
}

func TestS2_LegacyDropPayingCustomerGateAttributesToDropPlanNotCreatorPlan(t *testing.T) {
	env := startStage2Server(t)
	sellerJWT := env.devLogin(t, "eason.seller@example.com")
	ownerJWT := env.devLogin(t, "uria.buowner@example.com")

	// 1. Plan A creates paying promise node A (with plan:planA in why_refs) and activates it.
	planA := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{
		"title": "Creator Plan A",
		"goal":  "Launch paying SLA promise node A",
	})
	planA = env.advanceAllLayers(t, sellerJWT, "seller", "bu-alpha", planA)
	env.mustExec(t, `DELETE FROM plan_node_drafts WHERE plan_id = $1`, planA.PlanID)
	env.mustExec(
		t,
		`INSERT INTO plan_node_drafts (draft_id, plan_id, title, node_type, summary, why_context, operation, active_paying_customers, impact_edges, sort_order)
		 VALUES ($1, $2, 'Paying Promise Node A', 'promise', 'Enterprise paying promise', 'planA origin', 'upsert', 25, '[]'::jsonb, 1)`,
		planA.PlanID+"-promise-a", planA.PlanID,
	)
	stApplyA, _, bodyApplyA := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/plans/"+planA.PlanID+"/apply",
		sellerJWT,
		writeHeaders(planA.Version, ""),
		defaultGateBindings(),
	)
	var outA struct {
		AppliedNodes []struct {
			Node struct {
				NodeID string `json:"node_id"`
			} `json:"node"`
		} `json:"applied_nodes"`
		OpenedGates []struct {
			GateDecisionID   string `json:"gate_decision_id"`
			GateID           string `json:"gate_id"`
			AggregateVersion int64  `json:"aggregate_version"`
		} `json:"opened_gates"`
	}
	if stApplyA != http.StatusOK || json.Unmarshal(bodyApplyA, &outA) != nil || len(outA.AppliedNodes) != 1 || len(outA.OpenedGates) != 1 {
		t.Fatalf("apply Plan A failed: status=%d body=%s", stApplyA, string(bodyApplyA))
	}
	nodeAID := outA.AppliedNodes[0].Node.NodeID
	stApproveA, bodyApproveA := env.decideGate(t, ownerJWT, "bu-alpha", outA.OpenedGates[0].GateDecisionID, outA.OpenedGates[0].AggregateVersion, "bu_owner", "activate paying node A")
	if stApproveA != http.StatusOK {
		t.Fatalf("approve Plan A gate failed: status=%d body=%s", stApproveA, string(bodyApproveA))
	}

	var whyRefsJSON string
	if err := env.pool.QueryRow(
		context.Background(),
		`SELECT why_refs::text FROM decision_nodes_projection WHERE bu_id = 'bu-alpha' AND node_id = $1`,
		nodeAID,
	).Scan(&whyRefsJSON); err != nil {
		t.Fatalf("query node A why_refs: %v", err)
	}
	if whyRefsJSON == "" || !strings.Contains(whyRefsJSON, planA.PlanID) {
		t.Fatalf("expected node A why_refs to reference %s, got %s", planA.PlanID, whyRefsJSON)
	}
	nodeAVer := queryOne[int](t, env.pool, `SELECT aggregate_version FROM decision_nodes_projection WHERE bu_id = 'bu-alpha' AND node_id = $1`, nodeAID)

	// 2. Plan B proposes dropping paying node A, leaving a pending drop_paying_customer Gate bound to node A.
	planB := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{
		"title": "Sunset Plan B",
		"goal":  "Drop paying promise node A",
	})
	planB = env.advanceAllLayers(t, sellerJWT, "seller", "bu-alpha", planB)
	env.mustExec(t, `DELETE FROM plan_node_drafts WHERE plan_id = $1`, planB.PlanID)
	env.mustExec(
		t,
		`INSERT INTO plan_node_drafts (draft_id, plan_id, title, node_type, summary, why_context, operation, target_node_id, target_version, active_paying_customers, impact_edges, sort_order)
		 VALUES ($1, $2, 'Drop Node A', 'promise', 'Sunset paying promise A', 'sunset via planB', 'drop', $3, $4, 25, '[]'::jsonb, 1)`,
		planB.PlanID+"-drop-a", planB.PlanID, nodeAID, nodeAVer,
	)
	stApplyB, _, bodyApplyB := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/plans/"+planB.PlanID+"/apply",
		sellerJWT,
		writeHeaders(planB.Version, ""),
		map[string]any{
			"default_bindings": map[string]any{
				"promise_version_digest":         shaDigest("5"),
				"affected_paying_customer_count": 25,
				"customer_migration_plan_digest": shaDigest("6"),
				"why_context_snapshot":           shaDigest("7"),
			},
		},
	)
	var outB struct {
		OpenedGates []struct {
			GateDecisionID    string `json:"gate_decision_id"`
			GateID            string `json:"gate_id"`
			TargetAggregateID string `json:"target_aggregate_id"`
		} `json:"opened_gates"`
	}
	if stApplyB != http.StatusOK || json.Unmarshal(bodyApplyB, &outB) != nil || len(outB.OpenedGates) != 1 || outB.OpenedGates[0].GateID != "drop_paying_customer" {
		t.Fatalf("apply Plan B drop failed: status=%d body=%s", stApplyB, string(bodyApplyB))
	}
	dropGateID := outB.OpenedGates[0].GateDecisionID
	if outB.OpenedGates[0].TargetAggregateID != nodeAID {
		t.Fatalf("expected drop_paying_customer bound to original node %s, got %s", nodeAID, outB.OpenedGates[0].TargetAggregateID)
	}

	// 3. Simulate pre-upgrade legacy gate by stripping bindings['plan_id'] in PostgreSQL.
	env.mustExec(
		t,
		`UPDATE gate_decisions_projection SET bindings = bindings - 'plan_id' WHERE bu_id = 'bu-alpha' AND gate_decision_id = $1`,
		dropGateID,
	)

	// 4. Overview must attribute dropGateID to Plan B, NOT creator Plan A.
	stOv, _, bodyOv := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/workspace/overview", sellerJWT, nil, nil)
	var ov struct {
		PlansSummary struct {
			Items []struct {
				PlanID           string   `json:"plan_id"`
				PendingGateCount int      `json:"pending_gate_count"`
				PendingGateIDs   []string `json:"pending_gate_ids"`
			} `json:"items"`
		} `json:"plans_summary"`
	}
	if stOv != http.StatusOK || json.Unmarshal(bodyOv, &ov) != nil {
		t.Fatalf("GET workspace/overview failed: status=%d body=%s", stOv, string(bodyOv))
	}
	var seenA, seenB bool
	for _, it := range ov.PlansSummary.Items {
		switch it.PlanID {
		case planA.PlanID:
			seenA = true
			if it.PendingGateCount != 0 || len(it.PendingGateIDs) != 0 {
				t.Fatalf("Plan A must have 0 pending gates (got count=%d ids=%v)", it.PendingGateCount, it.PendingGateIDs)
			}
		case planB.PlanID:
			seenB = true
			if it.PendingGateCount != 1 || !slices.Equal(it.PendingGateIDs, []string{dropGateID}) {
				t.Fatalf("Plan B must own drop gate %s (got count=%d ids=%v)", dropGateID, it.PendingGateCount, it.PendingGateIDs)
			}
		}
	}
	if !seenA || !seenB {
		t.Fatalf("expected both Plan A and Plan B in overview (seenA=%v seenB=%v)", seenA, seenB)
	}

	// 5. ?plan_id=<planB> returns dropGateID; ?plan_id=<planA> strictly excludes it.
	stInlineB, _, bodyInlineB := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/gates/inline?state=pending&plan_id="+planB.PlanID, sellerJWT, nil, nil)
	var respInlineB struct {
		Items []struct {
			GateDecisionID string `json:"gate_decision_id"`
			PlanID         string `json:"plan_id"`
		} `json:"items"`
	}
	if stInlineB != http.StatusOK || json.Unmarshal(bodyInlineB, &respInlineB) != nil ||
		len(respInlineB.Items) != 1 || respInlineB.Items[0].GateDecisionID != dropGateID || respInlineB.Items[0].PlanID != planB.PlanID {
		t.Fatalf("GET gates/inline?plan_id=%s mismatch: status=%d body=%s", planB.PlanID, stInlineB, string(bodyInlineB))
	}

	stInlineA, _, bodyInlineA := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/gates/inline?state=pending&plan_id="+planA.PlanID, sellerJWT, nil, nil)
	var respInlineA struct {
		Items []struct {
			GateDecisionID string `json:"gate_decision_id"`
		} `json:"items"`
	}
	if stInlineA != http.StatusOK || json.Unmarshal(bodyInlineA, &respInlineA) != nil || len(respInlineA.Items) != 0 {
		t.Fatalf("GET gates/inline?plan_id=%s must exclude drop gate %s: status=%d body=%s", planA.PlanID, dropGateID, stInlineA, string(bodyInlineA))
	}
}
