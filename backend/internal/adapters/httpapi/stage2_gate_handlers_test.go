package httpapi

import (
	"testing"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	domainplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

func TestResolveGatePlanID_PrecedenceAndLegacyFallbacks(t *testing.T) {
	nodeID := decision.NodeID("node-promise-legacy-1")
	nodeWithWhy := map[decision.NodeID]planstore.DecisionNodeSnapshot{
		nodeID: {
			NodeID: nodeID,
			WhyRefs: []decision.WhyReference{
				{SourceType: "doc", SourceID: "doc-1"},
				{SourceType: "plan", SourceID: "plan:plan-why-prefixed"},
			},
		},
	}

	// 1. Authoritative bindings["plan_id"] takes precedence over WhyRefs and drafts.
	gBinding := auditstore.GateDecisionView{
		TargetAggregateType: decision.AggregateTypeDecisionNode,
		TargetAggregateID:   string(nodeID),
		Bindings:            map[string]any{"plan_id": "plan-authoritative"},
	}
	if got := resolveGatePlanID(gBinding, nodeWithWhy, nil, map[string]string{string(nodeID): "plan-draft"}); got != "plan-authoritative" {
		t.Fatalf("got %q, want plan-authoritative", got)
	}

	// 2. Legacy non-drop gate without bindings["plan_id"] resolves from node WhyReference ("plan:<plan_id>").
	gLegacyWhy := auditstore.GateDecisionView{
		GateID:              gate.GatePromiseChange,
		TargetAggregateType: decision.AggregateTypeDecisionNode,
		TargetAggregateID:   string(nodeID),
		Bindings:            map[string]any{"why_context_snapshot": "snap"},
	}
	if got := resolveGatePlanID(gLegacyWhy, nodeWithWhy, nil, nil); got != "plan-why-prefixed" {
		t.Fatalf("got %q, want plan-why-prefixed", got)
	}

	// 3. Legacy non-drop gate whose target node lacks plan WhyReference falls back to unique plan_node_drafts.target_node_id.
	otherNodeID := decision.NodeID("node-existing-1")
	uniqueMap := buildUniquePlanByTargetNodeID([]*domainplan.Plan{
		domainplan.RehydratePlan(domainplan.RehydratePlanParams{
			ID:         "plan-upsert-unique",
			Status:     domainplan.StatusApplied,
			NodeDrafts: []domainplan.NodeDraft{{Operation: domainplan.OperationUpsert, TargetNodeID: string(otherNodeID)}},
		}),
	})
	gLegacyOther := auditstore.GateDecisionView{
		GateID:              gate.Gate1,
		TargetAggregateType: decision.AggregateTypeDecisionNode,
		TargetAggregateID:   string(otherNodeID),
	}
	if got := resolveGatePlanID(gLegacyOther, nodeWithWhy, nil, uniqueMap); got != "plan-upsert-unique" {
		t.Fatalf("got %q, want plan-upsert-unique", got)
	}

	// 4. Ambiguous target_node_id shared by two plans does not guess, and unrelated nodes return "".
	ambiguousMap := buildUniquePlanByTargetNodeID([]*domainplan.Plan{
		domainplan.RehydratePlan(domainplan.RehydratePlanParams{
			ID:         "plan-1",
			Status:     domainplan.StatusApplied,
			NodeDrafts: []domainplan.NodeDraft{{Operation: domainplan.OperationUpsert, TargetNodeID: string(otherNodeID)}},
		}),
		domainplan.RehydratePlan(domainplan.RehydratePlanParams{
			ID:         "plan-2",
			Status:     domainplan.StatusApplied,
			NodeDrafts: []domainplan.NodeDraft{{Operation: domainplan.OperationUpsert, TargetNodeID: string(otherNodeID)}},
		}),
	})
	if got := resolveGatePlanID(gLegacyOther, nodeWithWhy, nil, ambiguousMap); got != "" {
		t.Fatalf("expected empty plan_id for ambiguous target_node_id, got %q", got)
	}

	// 5. Legacy drop_paying_customer gate MUST resolve to applied drop Plan B and NEVER misattribute to creator Plan A in WhyRefs.
	gLegacyDropPaying := auditstore.GateDecisionView{
		GateID:              gate.GateDropCustomer,
		TargetAggregateType: decision.AggregateTypeDecisionNode,
		TargetAggregateID:   string(nodeID),
		Bindings:            map[string]any{"why_context_snapshot": "snap"},
	}
	dropPlans := []*domainplan.Plan{
		domainplan.RehydratePlan(domainplan.RehydratePlanParams{
			ID:         "plan-drop-ready-ignored",
			Status:     domainplan.StatusReady,
			NodeDrafts: []domainplan.NodeDraft{{Operation: domainplan.OperationDrop, TargetNodeID: string(nodeID)}},
		}),
		domainplan.RehydratePlan(domainplan.RehydratePlanParams{
			ID:         "plan-drop-b",
			Status:     domainplan.StatusApplied,
			NodeDrafts: []domainplan.NodeDraft{{Operation: domainplan.OperationDrop, TargetNodeID: string(nodeID)}},
		}),
	}
	uniqueDropMap := buildUniqueDropPlanByTargetNodeID(dropPlans)
	if got := resolveGatePlanID(gLegacyDropPaying, nodeWithWhy, uniqueDropMap, map[string]string{string(nodeID): "plan-why-prefixed"}); got != "plan-drop-b" {
		t.Fatalf("legacy drop_paying_customer got %q, want plan-drop-b", got)
	}
	// If drop lookup is empty or ambiguous, drop_paying_customer MUST return "" rather than Plan A from WhyRefs.
	if got := resolveGatePlanID(gLegacyDropPaying, nodeWithWhy, nil, map[string]string{string(nodeID): "plan-why-prefixed"}); got != "" {
		t.Fatalf("expected empty plan_id when drop plan missing/ambiguous, got %q (must not fall back to creator WhyRefs)", got)
	}
}
