package decision_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

func errorCodeOf(err error) string {
	if err == nil {
		return ""
	}
	var rv *ddd.RuleViolation
	if errors.As(err, &rv) {
		return rv.Code
	}
	return err.Error()
}

func TestDecisionRules_GoldenEquivalence(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "golden", "decision_rules.json"))
	if err != nil {
		t.Fatalf("read golden decision_rules.json: %v", err)
	}

	var golden struct {
		RiskTiers []struct {
			NodeType              decision.NodeType `json:"node_type"`
			ActivePayingCustomers int               `json:"active_paying_customers"`
			RiskTier              decision.RiskTier `json:"risk_tier"`
		} `json:"risk_tiers"`
		ConfirmLowRisk []struct {
			FromState decision.LifecycleState `json:"from_state"`
			RiskTier  decision.RiskTier       `json:"risk_tier"`
			ActorRole identity.Role           `json:"actor_role"`
			Note      string                  `json:"note"`
			Allowed   bool                    `json:"allowed"`
			ErrorCode string                  `json:"error_code"`
			NextState decision.LifecycleState `json:"next_state"`
			EventName string                  `json:"event_name"`
		} `json:"confirm_low_risk"`
		MarkStale []struct {
			FromState decision.LifecycleState `json:"from_state"`
			RiskTier  decision.RiskTier       `json:"risk_tier"`
			ActorRole identity.Role           `json:"actor_role"`
			Reason    string                  `json:"reason"`
			Allowed   bool                    `json:"allowed"`
			ErrorCode string                  `json:"error_code"`
			NextState decision.LifecycleState `json:"next_state"`
			EventName string                  `json:"event_name"`
		} `json:"mark_stale"`
		MarkStaleFromUpstream []struct {
			FromState decision.LifecycleState `json:"from_state"`
			RiskTier  decision.RiskTier       `json:"risk_tier"`
			ActorRole identity.Role           `json:"actor_role"`
			Reason    string                  `json:"reason"`
			Allowed   bool                    `json:"allowed"`
			ErrorCode string                  `json:"error_code"`
			NextState decision.LifecycleState `json:"next_state"`
			EventName string                  `json:"event_name"`
		} `json:"mark_stale_from_upstream"`
		TransitionLowRisk []struct {
			FromState             decision.LifecycleState `json:"from_state"`
			TargetState           decision.LifecycleState `json:"target_state"`
			RiskTier              decision.RiskTier       `json:"risk_tier"`
			ActivePayingCustomers int                     `json:"active_paying_customers"`
			ActorRole             identity.Role           `json:"actor_role"`
			Note                  string                  `json:"note"`
			Allowed               bool                    `json:"allowed"`
			ErrorCode             string                  `json:"error_code"`
			NextState             decision.LifecycleState `json:"next_state"`
			EventName             string                  `json:"event_name"`
		} `json:"transition_low_risk"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("unmarshal golden decision_rules.json: %v", err)
	}

	if len(golden.RiskTiers) != 34 {
		t.Fatalf("expected 34 risk_tier cases, got %d", len(golden.RiskTiers))
	}
	if len(golden.ConfirmLowRisk) != 168 {
		t.Fatalf("expected 168 confirm_low_risk cases, got %d", len(golden.ConfirmLowRisk))
	}
	if len(golden.MarkStale) != 168 {
		t.Fatalf("expected 168 mark_stale cases, got %d", len(golden.MarkStale))
	}
	if len(golden.MarkStaleFromUpstream) != 96 {
		t.Fatalf("expected 96 mark_stale_from_upstream cases, got %d", len(golden.MarkStaleFromUpstream))
	}
	if len(golden.TransitionLowRisk) != 2352 {
		t.Fatalf("expected 2352 transition_low_risk cases, got %d", len(golden.TransitionLowRisk))
	}
	for _, tc := range golden.RiskTiers {
		if got := decision.ComputeRiskTier(tc.NodeType, tc.ActivePayingCustomers); got != tc.RiskTier {
			t.Fatalf("ComputeRiskTier(%s, %d) = %s, want %s", tc.NodeType, tc.ActivePayingCustomers, got, tc.RiskTier)
		}
		if got := decision.ComputeRiskTierWith(decision.DefaultRiskEvaluator(), tc.NodeType, tc.ActivePayingCustomers); got != tc.RiskTier {
			t.Fatalf("ComputeRiskTierWith(default, %s, %d) = %s, want %s", tc.NodeType, tc.ActivePayingCustomers, got, tc.RiskTier)
		}
	}

	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)

	for _, tc := range golden.ConfirmLowRisk {
		node := decision.RehydrateDecisionNode(decision.RehydrateNodeParams{
			ID:             "node-g-1",
			BUID:           "bu-alpha",
			NodeType:       decision.NodeFeature,
			LifecycleState: tc.FromState,
			RiskTier:       tc.RiskTier,
			Version:        1,
			Title:          "t",
			Summary:        "s",
			OwnerUserID:    "u-1",
			OwnerRole:      identity.RoleBuilder,
			CreatedAt:      now,
			UpdatedAt:      now,
		})
		err := node.ConfirmLowRisk(tc.ActorRole, tc.Note, nil, "evt-1", now)
		if (err == nil) != tc.Allowed || errorCodeOf(err) != tc.ErrorCode {
			t.Fatalf("ConfirmLowRisk(%+v) got err=%v, want allowed=%v code=%q", tc, err, tc.Allowed, tc.ErrorCode)
		}
		if tc.Allowed {
			evts := node.DomainEvents()
			if node.LifecycleState() != tc.NextState || len(evts) == 0 || evts[len(evts)-1].EventName() != tc.EventName {
				t.Fatalf("ConfirmLowRisk(%+v) state=%s evts=%+v", tc, node.LifecycleState(), evts)
			}
		}
	}

	for _, tc := range golden.MarkStale {
		node := decision.RehydrateDecisionNode(decision.RehydrateNodeParams{
			ID:             "node-g-2",
			BUID:           "bu-alpha",
			NodeType:       decision.NodeFeature,
			LifecycleState: tc.FromState,
			RiskTier:       tc.RiskTier,
			Version:        1,
			Title:          "t",
			Summary:        "s",
			OwnerUserID:    "u-1",
			OwnerRole:      identity.RoleBuilder,
			CreatedAt:      now,
			UpdatedAt:      now,
		})
		err := node.MarkStale(tc.ActorRole, tc.Reason, "evt-1", now)
		if (err == nil) != tc.Allowed || errorCodeOf(err) != tc.ErrorCode {
			t.Fatalf("MarkStale(%+v) got err=%v, want allowed=%v code=%q", tc, err, tc.Allowed, tc.ErrorCode)
		}
		if tc.Allowed {
			evts := node.DomainEvents()
			if node.LifecycleState() != tc.NextState || len(evts) == 0 || evts[len(evts)-1].EventName() != tc.EventName {
				t.Fatalf("MarkStale(%+v) state=%s evts=%+v", tc, node.LifecycleState(), evts)
			}
		}
	}

	for _, tc := range golden.MarkStaleFromUpstream {
		node := decision.RehydrateDecisionNode(decision.RehydrateNodeParams{
			ID:             "node-g-3",
			BUID:           "bu-alpha",
			NodeType:       decision.NodeFeature,
			LifecycleState: tc.FromState,
			RiskTier:       tc.RiskTier,
			Version:        1,
			Title:          "t",
			Summary:        "s",
			OwnerUserID:    "u-1",
			OwnerRole:      identity.RoleBuilder,
			CreatedAt:      now,
			UpdatedAt:      now,
		})
		err := node.MarkStaleFromUpstream(tc.ActorRole, tc.Reason, "evt-1", now)
		if (err == nil) != tc.Allowed || errorCodeOf(err) != tc.ErrorCode {
			t.Fatalf("MarkStaleFromUpstream(%+v) got err=%v, want allowed=%v code=%q", tc, err, tc.Allowed, tc.ErrorCode)
		}
		if tc.Allowed {
			evts := node.DomainEvents()
			if node.LifecycleState() != tc.NextState || len(evts) == 0 || evts[len(evts)-1].EventName() != tc.EventName {
				t.Fatalf("MarkStaleFromUpstream(%+v) state=%s evts=%+v", tc, node.LifecycleState(), evts)
			}
		}
	}

	for _, tc := range golden.TransitionLowRisk {
		node := decision.RehydrateDecisionNode(decision.RehydrateNodeParams{
			ID:                    "node-g-4",
			BUID:                  "bu-alpha",
			NodeType:              decision.NodeFeature,
			LifecycleState:        tc.FromState,
			RiskTier:              tc.RiskTier,
			ActivePayingCustomers: tc.ActivePayingCustomers,
			Version:               1,
			Title:                 "t",
			Summary:               "s",
			OwnerUserID:           "u-1",
			OwnerRole:             identity.RoleBuilder,
			CreatedAt:             now,
			UpdatedAt:             now,
		})
		err := node.TransitionLowRisk(tc.TargetState, tc.ActorRole, tc.Note, "evt-1", now)
		if (err == nil) != tc.Allowed || errorCodeOf(err) != tc.ErrorCode {
			t.Fatalf("TransitionLowRisk(%+v) got err=%v, want allowed=%v code=%q", tc, err, tc.Allowed, tc.ErrorCode)
		}
		if tc.Allowed {
			evts := node.DomainEvents()
			if node.LifecycleState() != tc.NextState || len(evts) == 0 || evts[len(evts)-1].EventName() != tc.EventName {
				t.Fatalf("TransitionLowRisk(%+v) state=%s evts=%+v", tc, node.LifecycleState(), evts)
			}
		}
	}

	// Verify M3-facing query helpers
	if act, ok := decision.DefaultActionForLowRiskTarget(decision.StateActive); !ok || act != decision.ActionKeep {
		t.Fatalf("DefaultActionForLowRiskTarget(Active) = (%q, %v)", act, ok)
	}
	if tgt, ok := decision.DefaultTargetForLowRiskAction(decision.ActionDrop); !ok || tgt != decision.StateDropped {
		t.Fatalf("DefaultTargetForLowRiskAction(drop) = (%q, %v)", tgt, ok)
	}
	if rule, ok := decision.LookupLowRiskActionRule(decision.ActionKeep, decision.StateLikelyOverturned); !ok || !slices.Equal(rule.AllowedRoles, []identity.Role{identity.RoleSeller, identity.RoleBUOwner}) {
		t.Fatalf("LookupLowRiskActionRule(keep, LikelyOverturned) = (%+v, %v)", rule, ok)
	}
	if _, ok := decision.LookupLowRiskActionRule(decision.ActionConfirmLowRisk, decision.StateProposed); ok {
		t.Fatal("LookupLowRiskActionRule should not expose confirm_low_risk as a TransitionLowRisk action")
	}
}

func TestEdgeSemantics_GoldenEquivalence(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "golden", "edge_semantics.json"))
	if err != nil {
		t.Fatalf("read golden edge_semantics.json: %v", err)
	}
	var golden struct {
		Edges []struct {
			EdgeType           decision.EdgeType `json:"edge_type"`
			IsValid            bool              `json:"is_valid"`
			PropagatesStale    bool              `json:"propagates_stale"`
			DownstreamIsSource bool              `json:"downstream_is_source"`
		} `json:"edges"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("unmarshal edge_semantics.json: %v", err)
	}
	if len(golden.Edges) != 6 {
		t.Fatalf("expected 6 edge semantics cases, got %d", len(golden.Edges))
	}

	for _, tc := range golden.Edges {
		if tc.EdgeType.IsValid() != tc.IsValid {
			t.Fatalf("%s.IsValid() = %v, want %v", tc.EdgeType, tc.EdgeType.IsValid(), tc.IsValid)
		}
		if tc.EdgeType.PropagatesStale() != tc.PropagatesStale {
			t.Fatalf("%s.PropagatesStale() = %v, want %v", tc.EdgeType, tc.EdgeType.PropagatesStale(), tc.PropagatesStale)
		}
		sem, ok := tc.EdgeType.Semantic()
		if ok != tc.IsValid {
			t.Fatalf("%s.Semantic() ok = %v, want %v", tc.EdgeType, ok, tc.IsValid)
		}
		if ok {
			if sem.PropagatesStale != tc.PropagatesStale || sem.DownstreamIsSource != tc.DownstreamIsSource {
				t.Fatalf("%s.Semantic() = %+v, want PropagatesStale=%v DownstreamIsSource=%v", tc.EdgeType, sem, tc.PropagatesStale, tc.DownstreamIsSource)
			}
			edge := decision.ImpactEdge{
				SourceNodeID: "node-src",
				TargetNodeID: "node-tgt",
				EdgeType:     tc.EdgeType,
				IsActive:     true,
			}
			if tc.PropagatesStale {
				if tc.DownstreamIsSource {
					child, hit := sem.DownstreamNode(edge, "node-tgt")
					if !hit || child != "node-src" {
						t.Fatalf("%s.DownstreamNode(tgt) = (%s, %v), want (node-src, true)", tc.EdgeType, child, hit)
					}
				} else {
					child, hit := sem.DownstreamNode(edge, "node-src")
					if !hit || child != "node-tgt" {
						t.Fatalf("%s.DownstreamNode(src) = (%s, %v), want (node-tgt, true)", tc.EdgeType, child, hit)
					}
				}
			} else if _, hit := sem.DownstreamNode(edge, "node-src"); hit {
				t.Fatalf("%s should not propagate stale", tc.EdgeType)
			}
		}
	}

	if all := decision.AllEdgeSemantics(); len(all) != 5 {
		t.Fatalf("AllEdgeSemantics len = %d, want 5", len(all))
	}
	if stale := decision.StalePropagatingEdges(); len(stale) != 3 {
		t.Fatalf("StalePropagatingEdges len = %d, want 3", len(stale))
	}
}

func TestRiskEvaluator_SwapAndExtend(t *testing.T) {
	// Swap: custom evaluator flips NodeFeature (0 paying) to RiskHigh and NodeSpec to RiskLow.
	customEval := decision.RiskEvaluatorFunc(func(nodeType decision.NodeType, activePayingCustomers int) decision.RiskTier {
		if nodeType == decision.NodeFeature {
			return decision.RiskHigh
		}
		if nodeType == decision.NodeSpec && activePayingCustomers == 0 {
			return decision.RiskLow
		}
		return decision.DefaultRiskEvaluator().EvaluateRisk(nodeType, activePayingCustomers)
	})
	if got := decision.ComputeRiskTierWith(customEval, decision.NodeFeature, 0); got != decision.RiskHigh {
		t.Fatalf("swapped ComputeRiskTierWith(NodeFeature, 0) = %s, want high", got)
	}
	if got := decision.ComputeRiskTierWith(customEval, decision.NodeSpec, 0); got != decision.RiskLow {
		t.Fatalf("swapped ComputeRiskTierWith(NodeSpec, 0) = %s, want low", got)
	}
	// Default ComputeRiskTier remains unchanged.
	if got := decision.ComputeRiskTier(decision.NodeFeature, 0); got != decision.RiskLow {
		t.Fatalf("default ComputeRiskTier(NodeFeature, 0) = %s, want low", got)
	}

	// Extend: add a new NodeType to a declarative table evaluator without editing core switch.
	const customNodeType decision.NodeType = "compliance_control"
	extendedList := append(slices.Clone(decision.DefaultHighRiskNodeTypes), customNodeType)
	extendedEval := decision.NewTableRiskEvaluator(extendedList)
	if got := decision.ComputeRiskTierWith(extendedEval, customNodeType, 0); got != decision.RiskHigh {
		t.Fatalf("extended ComputeRiskTierWith(compliance_control, 0) = %s, want high", got)
	}
	if got := decision.ComputeRiskTierWith(extendedEval, decision.NodeFeature, 0); got != decision.RiskLow {
		t.Fatalf("extended ComputeRiskTierWith(NodeFeature, 0) = %s, want low", got)
	}
}

func TestTransitionErrorMessages_BaselineEquivalence(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	makeNode := func(state decision.LifecycleState, risk decision.RiskTier, paying int) *decision.DecisionNode {
		return decision.RehydrateDecisionNode(decision.RehydrateNodeParams{
			ID:                    "node-msg-1",
			BUID:                  "bu-alpha",
			NodeType:              decision.NodeFeature,
			LifecycleState:        state,
			RiskTier:              risk,
			ActivePayingCustomers: paying,
			Version:               1,
			Title:                 "t",
			Summary:               "s",
			OwnerUserID:           "u-1",
			OwnerRole:             identity.RoleBuilder,
			CreatedAt:             now,
			UpdatedAt:             now,
		})
	}
	assertViolation := func(name string, err error, wantCode, wantMsg string) {
		t.Helper()
		var rv *ddd.RuleViolation
		if !errors.As(err, &rv) {
			t.Fatalf("%s: expected *ddd.RuleViolation, got %v", name, err)
		}
		if rv.Code != wantCode || rv.Message != wantMsg {
			t.Fatalf("%s: got (%q, %q), want (%q, %q)", name, rv.Code, rv.Message, wantCode, wantMsg)
		}
	}

	// ConfirmLowRisk failure messages
	assertViolation("confirm_terminal",
		makeNode(decision.StateSuperseded, decision.RiskLow, 0).ConfirmLowRisk(identity.RoleSeller, "ok", nil, "e1", now),
		"TERMINAL_STATE_IMMUTABLE", "terminal decision node cannot be confirmed")
	assertViolation("confirm_non_proposed",
		makeNode(decision.StateActive, decision.RiskLow, 0).ConfirmLowRisk(identity.RoleSeller, "ok", nil, "e2", now),
		"INVALID_STATE_TRANSITION", "only Proposed nodes can be confirmed via low-risk confirm")
	assertViolation("confirm_high_risk",
		makeNode(decision.StateProposed, decision.RiskHigh, 0).ConfirmLowRisk(identity.RoleSeller, "ok", nil, "e3", now),
		"HIGH_RISK_REQUIRES_GATE", "high-risk nodes cannot use low-risk confirmation")
	assertViolation("confirm_role",
		makeNode(decision.StateProposed, decision.RiskLow, 0).ConfirmLowRisk(identity.RoleBuilder, "ok", nil, "e4", now),
		"ROLE_NOT_ALLOWED", "only seller can confirm a low-risk Proposed node")
	assertViolation("confirm_empty_note",
		makeNode(decision.StateProposed, decision.RiskLow, 0).ConfirmLowRisk(identity.RoleSeller, "   ", nil, "e5", now),
		"CONFIRMATION_NOTE_REQUIRED", "confirmation_note is required")

	// MarkStale & MarkStaleFromUpstream failure messages
	assertViolation("mark_stale_role",
		makeNode(decision.StateActive, decision.RiskLow, 0).MarkStale(identity.RoleSeller, "reason", "e6", now),
		"ROLE_NOT_ALLOWED", "role cannot mark node as Stale")
	assertViolation("mark_stale_terminal",
		makeNode(decision.StateDropped, decision.RiskLow, 0).MarkStale(identity.RoleBuilder, "reason", "e7", now),
		"TERMINAL_STATE_IMMUTABLE", "terminal decision node cannot be marked stale")
	assertViolation("mark_stale_non_active",
		makeNode(decision.StateProposed, decision.RiskLow, 0).MarkStale(identity.RoleBuilder, "reason", "e8", now),
		"INVALID_STATE_TRANSITION", "only Active nodes can be marked Stale")
	assertViolation("mark_stale_empty_reason",
		makeNode(decision.StateActive, decision.RiskLow, 0).MarkStale(identity.RoleBuilder, " ", "e9", now),
		"STALE_REASON_REQUIRED", "stale reason is required")
	assertViolation("mark_stale_upstream_invalid_role",
		makeNode(decision.StateActive, decision.RiskLow, 0).MarkStaleFromUpstream(identity.Role("unknown"), "reason", "e10", now),
		"INVALID_ROLE", "invalid actor role")
	assertViolation("mark_stale_upstream_non_active",
		makeNode(decision.StateProposed, decision.RiskLow, 0).MarkStaleFromUpstream(identity.RoleSeller, "reason", "e11", now),
		"INVALID_STATE_TRANSITION", "only Active nodes can be marked Stale")

	// TransitionLowRisk general guards
	assertViolation("transition_terminal_dropped",
		makeNode(decision.StateDropped, decision.RiskLow, 0).TransitionLowRisk(decision.StateActive, identity.RoleSeller, "ok", "e12", now),
		"TERMINAL_STATE_IMMUTABLE", "terminal decision node cannot be transitioned or resurrected")
	assertViolation("transition_terminal_superseded",
		makeNode(decision.StateSuperseded, decision.RiskLow, 0).TransitionLowRisk(decision.StateActive, identity.RoleSeller, "ok", "e12b", now),
		"TERMINAL_STATE_IMMUTABLE", "terminal decision node cannot be transitioned or resurrected")
	assertViolation("transition_invalid_target",
		makeNode(decision.StateActive, decision.RiskLow, 0).TransitionLowRisk(decision.LifecycleState("Unknown"), identity.RoleSeller, "ok", "e13", now),
		"INVALID_STATE_TRANSITION", "unsupported target lifecycle_state")
	assertViolation("transition_unsupported_target_proposed",
		makeNode(decision.StateActive, decision.RiskLow, 0).TransitionLowRisk(decision.StateProposed, identity.RoleSeller, "ok", "e14", now),
		"INVALID_STATE_TRANSITION", "unsupported low-risk target state: Proposed")

	// TransitionLowRisk -> LikelyOverturned
	assertViolation("likely_overturned_non_active",
		makeNode(decision.StateProposed, decision.RiskLow, 0).TransitionLowRisk(decision.StateLikelyOverturned, identity.RoleSeller, "ok", "e15", now),
		"INVALID_STATE_TRANSITION", "only Active nodes can be marked LikelyOverturned")
	assertViolation("likely_overturned_role",
		makeNode(decision.StateActive, decision.RiskLow, 0).TransitionLowRisk(decision.StateLikelyOverturned, identity.RoleBuilder, "ok", "e16", now),
		"ROLE_NOT_ALLOWED", "role cannot mark node as LikelyOverturned")
	assertViolation("likely_overturned_note",
		makeNode(decision.StateActive, decision.RiskLow, 0).TransitionLowRisk(decision.StateLikelyOverturned, identity.RoleSeller, "", "e17", now),
		"CONFIRMATION_NOTE_REQUIRED", "confirmation_note is required")

	// TransitionLowRisk -> Active (reactivateLowRisk)
	assertViolation("reactivate_high_risk",
		makeNode(decision.StateStale, decision.RiskHigh, 0).TransitionLowRisk(decision.StateActive, identity.RoleSeller, "ok", "e18", now),
		"HIGH_RISK_REQUIRES_GATE", "high-risk nodes require gate sign-off to activate")
	assertViolation("reactivate_invalid_from_state",
		makeNode(decision.StateProposed, decision.RiskLow, 0).TransitionLowRisk(decision.StateActive, identity.RoleSeller, "ok", "e19", now),
		"INVALID_STATE_TRANSITION", "low-risk transition to Active requires Stale or LikelyOverturned source state")
	assertViolation("reactivate_stale_role",
		makeNode(decision.StateStale, decision.RiskLow, 0).TransitionLowRisk(decision.StateActive, identity.RoleOperations, "ok", "e20", now),
		"ROLE_NOT_ALLOWED", "only builder or seller can keep a Stale low-risk node Active")
	assertViolation("reactivate_likely_overturned_role",
		makeNode(decision.StateLikelyOverturned, decision.RiskLow, 0).TransitionLowRisk(decision.StateActive, identity.RoleBuilder, "ok", "e21", now),
		"ROLE_NOT_ALLOWED", "only seller or bu_owner can keep a LikelyOverturned node Active")
	assertViolation("reactivate_empty_note",
		makeNode(decision.StateStale, decision.RiskLow, 0).TransitionLowRisk(decision.StateActive, identity.RoleSeller, "", "e22", now),
		"CONFIRMATION_NOTE_REQUIRED", "confirmation_note is required")

	// TransitionLowRisk -> Superseded (supersedeLowRisk)
	assertViolation("supersede_high_risk",
		makeNode(decision.StateStale, decision.RiskHigh, 0).TransitionLowRisk(decision.StateSuperseded, identity.RoleSeller, "ok", "e23", now),
		"HIGH_RISK_REQUIRES_GATE", "high-risk nodes require gate sign-off to supersede")
	assertViolation("supersede_invalid_from_state",
		makeNode(decision.StateActive, decision.RiskLow, 0).TransitionLowRisk(decision.StateSuperseded, identity.RoleSeller, "ok", "e24", now),
		"INVALID_STATE_TRANSITION", "low-risk supersede requires Stale source state")
	assertViolation("supersede_role",
		makeNode(decision.StateStale, decision.RiskLow, 0).TransitionLowRisk(decision.StateSuperseded, identity.RoleOperations, "ok", "e25", now),
		"ROLE_NOT_ALLOWED", "only builder or seller can supersede a Stale low-risk node")
	assertViolation("supersede_empty_note",
		makeNode(decision.StateStale, decision.RiskLow, 0).TransitionLowRisk(decision.StateSuperseded, identity.RoleBuilder, "", "e26", now),
		"CONFIRMATION_NOTE_REQUIRED", "confirmation_note is required")

	// TransitionLowRisk -> Dropped (dropLowRisk)
	assertViolation("drop_paying_customers",
		makeNode(decision.StateStale, decision.RiskLow, 2).TransitionLowRisk(decision.StateDropped, identity.RoleSeller, "ok", "e27", now),
		"PAYING_CUSTOMER_DROP_REQUIRES_GATE", "nodes with active paying customers require drop_paying_customer gate")
	assertViolation("drop_high_risk",
		makeNode(decision.StateStale, decision.RiskHigh, 0).TransitionLowRisk(decision.StateDropped, identity.RoleSeller, "ok", "e28", now),
		"HIGH_RISK_REQUIRES_GATE", "high-risk nodes require gate sign-off to drop")
	assertViolation("drop_invalid_from_state",
		makeNode(decision.StateActive, decision.RiskLow, 0).TransitionLowRisk(decision.StateDropped, identity.RoleSeller, "ok", "e29", now),
		"INVALID_STATE_TRANSITION", "low-risk drop requires Stale or LikelyOverturned source state")
	assertViolation("drop_role",
		makeNode(decision.StateStale, decision.RiskLow, 0).TransitionLowRisk(decision.StateDropped, identity.RoleOperations, "ok", "e30", now),
		"ROLE_NOT_ALLOWED", "only builder or seller can drop a low-risk node")
	assertViolation("drop_empty_note",
		makeNode(decision.StateLikelyOverturned, decision.RiskLow, 0).TransitionLowRisk(decision.StateDropped, identity.RoleSeller, "  ", "e31", now),
		"CONFIRMATION_NOTE_REQUIRED", "confirmation_note is required")
}
