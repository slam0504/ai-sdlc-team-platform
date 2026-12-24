package gate_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

func gateErrorCodeOf(err error) string {
	if err == nil {
		return ""
	}
	var rv *ddd.RuleViolation
	if errors.As(err, &rv) {
		return rv.Code
	}
	return err.Error()
}

func TestGateBindingsAndDrop_GoldenEquivalence(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "golden", "gate_bindings_drop.json"))
	if err != nil {
		t.Fatalf("read golden gate_bindings_drop.json: %v", err)
	}
	var golden struct {
		BindingKinds []struct {
			Key             string           `json:"key"`
			ExpectedKind    gate.BindingKind `json:"expected_kind"`
			StringAllowed   bool             `json:"string_allowed"`
			StringErrorCode string           `json:"string_error_code"`
			IntAllowed      bool             `json:"int_allowed"`
			IntErrorCode    string           `json:"int_error_code"`
		} `json:"binding_kinds"`
		DropPolicy []struct {
			ActivePayingCustomers int               `json:"active_paying_customers"`
			NodeType              decision.NodeType `json:"node_type"`
			ActorRole             identity.Role     `json:"actor_role"`
			AllowedLowRisk        bool              `json:"allowed_low_risk"`
			RequiredGate          gate.GateID       `json:"required_gate"`
			ErrorCode             string            `json:"error_code"`
		} `json:"drop_policy"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("unmarshal golden gate_bindings_drop.json: %v", err)
	}
	if len(golden.BindingKinds) != 28 {
		t.Fatalf("expected 28 binding_kinds cases, got %d", len(golden.BindingKinds))
	}
	if len(golden.DropPolicy) != 544 {
		t.Fatalf("expected 544 drop_policy cases, got %d", len(golden.DropPolicy))
	}

	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	for _, tc := range golden.BindingKinds {
		if got := gate.ExpectedBindingKind(tc.Key); got != tc.ExpectedKind {
			t.Fatalf("ExpectedBindingKind(%q) = %q, want %q", tc.Key, got, tc.ExpectedKind)
		}
		rule := gate.PolicyRule{
			GateID:           gate.Gate1,
			RequiredRoles:    []identity.Role{identity.RoleBuilder},
			RequiredBindings: []string{tc.Key},
			MinApprovers:     1,
			Expiry:           24 * time.Hour,
		}
		_, strErr := gate.NewGateDecision(gate.NewGateDecisionParams{
			ID:                     "gate-b-str",
			BUID:                   "bu-alpha",
			GateID:                 gate.Gate1,
			TargetAggregateType:    "decision_node",
			TargetAggregateID:      "node-1",
			TargetAggregateVersion: 1,
			AuthorUserID:           "u-author",
			Rule:                   rule,
			Bindings:               []gate.BindingEntry{{Key: tc.Key, Kind: gate.BindingKindString, StringValue: "val"}},
			EventID:                "evt-1",
			Now:                    now,
		})
		if (strErr == nil) != tc.StringAllowed || gateErrorCodeOf(strErr) != tc.StringErrorCode {
			t.Fatalf("binding %q string got err=%v, want allowed=%v code=%q", tc.Key, strErr, tc.StringAllowed, tc.StringErrorCode)
		}

		_, intErr := gate.NewGateDecision(gate.NewGateDecisionParams{
			ID:                     "gate-b-int",
			BUID:                   "bu-alpha",
			GateID:                 gate.Gate1,
			TargetAggregateType:    "decision_node",
			TargetAggregateID:      "node-1",
			TargetAggregateVersion: 1,
			AuthorUserID:           "u-author",
			Rule:                   rule,
			Bindings:               []gate.BindingEntry{{Key: tc.Key, Kind: gate.BindingKindInt, IntValue: 1}},
			EventID:                "evt-2",
			Now:                    now,
		})
		if (intErr == nil) != tc.IntAllowed || gateErrorCodeOf(intErr) != tc.IntErrorCode {
			t.Fatalf("binding %q int got err=%v, want allowed=%v code=%q", tc.Key, intErr, tc.IntAllowed, tc.IntErrorCode)
		}
	}

	for _, tc := range golden.DropPolicy {
		res, err := gate.EvaluateDropPolicy(tc.ActivePayingCustomers, tc.NodeType, tc.ActorRole)
		if res.AllowedLowRisk != tc.AllowedLowRisk || res.RequiredGate != tc.RequiredGate || gateErrorCodeOf(err) != tc.ErrorCode {
			t.Fatalf("EvaluateDropPolicy(%d, %s, %s) = (%+v, %v), want allowed=%v gate=%q code=%q",
				tc.ActivePayingCustomers, tc.NodeType, tc.ActorRole, res, err, tc.AllowedLowRisk, tc.RequiredGate, tc.ErrorCode)
		}
		resWith, errWith := gate.EvaluateDropPolicyWith(gate.DefaultDropPolicy(), tc.ActivePayingCustomers, tc.NodeType, tc.ActorRole)
		if resWith != res || gateErrorCodeOf(errWith) != tc.ErrorCode {
			t.Fatalf("EvaluateDropPolicyWith(default) mismatch for (%d, %s, %s)", tc.ActivePayingCustomers, tc.NodeType, tc.ActorRole)
		}
	}
}

func TestDropPolicy_Swap(t *testing.T) {
	// Swapped policy: allow bu_owner to drop low-risk nodes, and require GateDropCustomer only when paying >= 5.
	customPolicy := gate.DropPolicyFunc(func(activePayingCustomers int, nodeType decision.NodeType, actorRole identity.Role) (gate.DropPolicyResult, error) {
		if activePayingCustomers >= 5 {
			return gate.DropPolicyResult{AllowedLowRisk: false, RequiredGate: gate.GateDropCustomer},
				ddd.NewRuleViolation("PAYING_CUSTOMER_DROP_REQUIRES_GATE", "custom threshold reached")
		}
		if actorRole != identity.RoleBUOwner {
			return gate.DropPolicyResult{AllowedLowRisk: false},
				ddd.NewRuleViolation("ROLE_NOT_ALLOWED", "custom policy requires bu_owner")
		}
		return gate.DropPolicyResult{AllowedLowRisk: true}, nil
	})

	res, err := gate.EvaluateDropPolicyWith(customPolicy, 2, decision.NodeFeature, identity.RoleBUOwner)
	if err != nil || !res.AllowedLowRisk {
		t.Fatalf("custom policy(2, bu_owner) = (%+v, %v), want AllowedLowRisk=true", res, err)
	}
	resDenied, errDenied := gate.EvaluateDropPolicyWith(customPolicy, 2, decision.NodeFeature, identity.RoleSeller)
	if errDenied == nil || resDenied.AllowedLowRisk {
		t.Fatalf("custom policy(2, seller) expected denial, got (%+v, %v)", resDenied, errDenied)
	}
	// Default remains unaffected.
	if _, defErr := gate.EvaluateDropPolicy(2, decision.NodeFeature, identity.RoleBUOwner); defErr == nil {
		t.Fatal("default EvaluateDropPolicy(2) must still deny")
	}
}

func TestBindingPolicy_ExtendNewBindingKeyAndTargetTypes(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	extendedRule := gate.PolicyRule{
		GateID:             gate.Gate1,
		RequiredRoles:      []identity.Role{identity.RoleBuilder},
		RequiredBindings:   []string{"custom_risk_score", "custom_evidence_digest"},
		BindingKinds:       map[string]gate.BindingKind{"custom_risk_score": gate.BindingKindInt, "custom_evidence_digest": gate.BindingKindString},
		AllowedTargetTypes: []string{"task_run"},
		MinApprovers:       1,
		Expiry:             24 * time.Hour,
	}

	// Wrong kind for custom_risk_score (string instead of int) -> INVALID_BINDING_TYPE
	_, err := gate.NewGateDecision(gate.NewGateDecisionParams{
		ID:                     "gate-ext-bad",
		BUID:                   "bu-alpha",
		GateID:                 gate.Gate1,
		TargetAggregateType:    "task_run",
		TargetAggregateID:      "tr-1",
		TargetAggregateVersion: 1,
		AuthorUserID:           "u-author",
		Rule:                   extendedRule,
		Bindings: []gate.BindingEntry{
			{Key: "custom_risk_score", Kind: gate.BindingKindString, StringValue: "10"},
			{Key: "custom_evidence_digest", Kind: gate.BindingKindString, StringValue: "sha256:abc"},
		},
		EventID: "evt-1",
		Now:     now,
	})
	assertGateViolation(t, err, "INVALID_BINDING_TYPE")

	// Valid custom binding kinds succeed without changing core validateBindings switch
	gd, err := gate.NewGateDecision(gate.NewGateDecisionParams{
		ID:                     "gate-ext-ok",
		BUID:                   "bu-alpha",
		GateID:                 gate.Gate1,
		TargetAggregateType:    "task_run",
		TargetAggregateID:      "tr-1",
		TargetAggregateVersion: 1,
		AuthorUserID:           "u-author",
		Rule:                   extendedRule,
		Bindings: []gate.BindingEntry{
			{Key: "custom_risk_score", Kind: gate.BindingKindInt, IntValue: 10},
			{Key: "custom_evidence_digest", Kind: gate.BindingKindString, StringValue: "sha256:abc"},
		},
		EventID: "evt-2",
		Now:     now,
	})
	if err != nil {
		t.Fatalf("NewGateDecision with extended bindings failed: %v", err)
	}
	if len(gd.Bindings()) != 2 {
		t.Fatalf("bindings len = %d, want 2", len(gd.Bindings()))
	}

	// AllowedTargetTypes override vs default fallback
	if !gate.IsCompatibleGateTarget(extendedRule, "task_run") {
		t.Fatal("extended rule should allow task_run")
	}
	if gate.IsCompatibleGateTarget(extendedRule, decision.AggregateTypeDecisionNode) {
		t.Fatal("extended rule should reject decision_node when AllowedTargetTypes=[task_run]")
	}
	defaultRule := gate.PolicyRule{GateID: gate.Gate1}
	if !gate.IsCompatibleGateTarget(defaultRule, decision.AggregateTypeDecisionNode) {
		t.Fatal("default Gate1 rule should allow decision_node via DefaultGateTargetTypes fallback")
	}
}
