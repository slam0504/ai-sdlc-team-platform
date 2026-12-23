package gate_test

import (
	"errors"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestS1MVP_S03_3_DropPayingCustomerBoundary(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S03_3",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate::TestS1MVP_S03_3_DropPayingCustomerBoundary",
		"fake",
		"直接傳入領域狀態機與節點結構",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	// 1. active_paying_customers=0 allows builder and seller via low-risk path
	for _, role := range []identity.Role{identity.RoleBuilder, identity.RoleSeller} {
		res, err := gate.EvaluateDropPolicy(0, decision.NodeFeature, role)
		// AC-ASSERT: S1MVP_S03_3 active_paying_customers=0 允許 builder 與 seller 走低風險 Drop
		if err != nil {
			t.Fatalf("EvaluateDropPolicy(0, %s) unexpected err: %v", role, err)
		}
		if !res.AllowedLowRisk || res.RequiredGate != "" {
			t.Fatalf("EvaluateDropPolicy(0, %s) = %+v, want AllowedLowRisk=true", role, res)
		}

		node := decision.RehydrateDecisionNode(decision.RehydrateNodeParams{
			ID:                    decision.NodeID("node-drop-zero-" + string(role)),
			BUID:                  "bu-alpha",
			NodeType:              decision.NodeFeature,
			LifecycleState:        decision.StateStale,
			RiskTier:              decision.RiskLow,
			Version:               2,
			Title:                 "Zero Paying Feature",
			Summary:               "No paying customers impacted",
			OwnerUserID:           "usr-alpha-builder",
			OwnerRole:             identity.RoleBuilder,
			ActivePayingCustomers: 0,
			CreatedAt:             now,
			UpdatedAt:             now,
		})
		// AC-ASSERT: S1MVP_S03_3 DecisionNode.TransitionLowRisk 允許 active_paying_customers=0 進入 Dropped
		if err := node.TransitionLowRisk(decision.StateDropped, role, "deprecate unused feature", "01ARZ3NDEKTSV4RRFFQ69G5FAV", now); err != nil {
			t.Fatalf("TransitionLowRisk Dropped(0, %s) failed: %v", role, err)
		}
		if node.LifecycleState() != decision.StateDropped {
			t.Fatalf("node state = %s, want Dropped", node.LifecycleState())
		}
	}

	// 2. active_paying_customers=1 rejects low-risk path and mandates drop_paying_customer Gate
	resOne, err := gate.EvaluateDropPolicy(1, decision.NodeFeature, identity.RoleSeller)
	// AC-ASSERT: S1MVP_S03_3 active_paying_customers=1 拒絕低風險路徑並指定 gate.GateDropCustomer
	if err == nil {
		t.Fatalf("EvaluateDropPolicy(1, seller) expected error, got nil (res=%+v)", resOne)
	}
	if resOne.AllowedLowRisk || resOne.RequiredGate != gate.GateDropCustomer {
		t.Fatalf("EvaluateDropPolicy(1, seller) = %+v, want AllowedLowRisk=false RequiredGate=%s", resOne, gate.GateDropCustomer)
	}
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) || rv.Code != "PAYING_CUSTOMER_DROP_REQUIRES_GATE" {
		t.Fatalf("EvaluateDropPolicy(1) err = %v, want RuleViolation PAYING_CUSTOMER_DROP_REQUIRES_GATE", err)
	}

	payingNode := decision.RehydrateDecisionNode(decision.RehydrateNodeParams{
		ID:                    "node-drop-one",
		BUID:                  "bu-alpha",
		NodeType:              decision.NodeFeature,
		LifecycleState:        decision.StateStale,
		RiskTier:              decision.RiskHigh,
		Version:               2,
		Title:                 "Paying Feature",
		Summary:               "1 active paying customer",
		OwnerUserID:           "usr-alpha-builder",
		OwnerRole:             identity.RoleBuilder,
		ActivePayingCustomers: 1,
		CreatedAt:             now,
		UpdatedAt:             now,
	})
	// AC-ASSERT: S1MVP_S03_3 DecisionNode.TransitionLowRisk 拒絕 active_paying_customers=1 並回傳規則違規
	dropErr := payingNode.TransitionLowRisk(decision.StateDropped, identity.RoleSeller, "attempt low risk drop", "01ARZ3NDEKTSV4RRFFQ69G5FAW", now)
	var dropRV *ddd.RuleViolation
	if !errors.As(dropErr, &dropRV) || dropRV.Code != "PAYING_CUSTOMER_DROP_REQUIRES_GATE" {
		t.Fatalf("TransitionLowRisk Dropped(1) err = %v, want RuleViolation PAYING_CUSTOMER_DROP_REQUIRES_GATE", dropErr)
	}
	if payingNode.LifecycleState() != decision.StateStale {
		t.Fatalf("payingNode state mutated to %s, want Stale", payingNode.LifecycleState())
	}
}
