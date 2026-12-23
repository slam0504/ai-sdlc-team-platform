package decision

import (
	"errors"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

func assertRuleViolationCode(t *testing.T, err error, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected RuleViolation %q, got nil", wantCode)
	}
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) {
		t.Fatalf("expected *ddd.RuleViolation, got %T (%v)", err, err)
	}
	if rv.Code != wantCode {
		t.Fatalf("RuleViolation.Code = %q, want %q (msg=%s)", rv.Code, wantCode, rv.Message)
	}
}

func validLowRiskParams() NewNodeParams {
	return NewNodeParams{
		ID:                    "node-feature-001",
		BUID:                  "bu-alpha",
		NodeType:              NodeFeature,
		Title:                 "Offline Sync",
		Summary:               "Sync changes offline",
		OwnerUserID:           "u-builder-1",
		OwnerRole:             identity.RoleBuilder,
		ActivePayingCustomers: 0,
		EventID:               "01ARZ3NDEKTSV4RRFFQ69G5FAV",
		Now:                   time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC),
	}
}

func TestNewDecisionNode_InvariantsAndEvents(t *testing.T) {
	node, err := NewDecisionNode(validLowRiskParams())
	if err != nil {
		t.Fatalf("NewDecisionNode failed: %v", err)
	}
	if node.LifecycleState() != StateProposed {
		t.Fatalf("state = %s, want Proposed", node.LifecycleState())
	}
	if node.Version() != 1 {
		t.Fatalf("version = %d, want 1", node.Version())
	}
	if node.RiskTier() != RiskLow {
		t.Fatalf("risk = %s, want low", node.RiskTier())
	}
	events := node.DomainEvents()
	if len(events) != 1 || events[0].EventName() != "DecisionNodeProposed" {
		t.Fatalf("unexpected events: %+v", events)
	}

	// High risk by node type
	highType := validLowRiskParams()
	highType.NodeType = NodeSpec
	highNode, err := NewDecisionNode(highType)
	if err != nil {
		t.Fatalf("NewDecisionNode highType failed: %v", err)
	}
	if highNode.RiskTier() != RiskHigh {
		t.Fatalf("spec node risk = %s, want high", highNode.RiskTier())
	}

	// High risk by active_paying_customers > 0
	paying := validLowRiskParams()
	paying.ActivePayingCustomers = 1
	payingNode, err := NewDecisionNode(paying)
	if err != nil {
		t.Fatalf("NewDecisionNode paying failed: %v", err)
	}
	if payingNode.RiskTier() != RiskHigh {
		t.Fatalf("paying node risk = %s, want high", payingNode.RiskTier())
	}

	// Invalid cases
	cases := []struct {
		name   string
		mutate func(*NewNodeParams)
		code   string
	}{
		{"invalid node id", func(p *NewNodeParams) { p.ID = "bad-id" }, "INVALID_NODE_ID"},
		{"invalid bu id", func(p *NewNodeParams) { p.BUID = "bad" }, "INVALID_BU_ID"},
		{"invalid node type", func(p *NewNodeParams) { p.NodeType = "unknown" }, "INVALID_NODE_TYPE"},
		{"empty title", func(p *NewNodeParams) { p.Title = "  " }, "TITLE_REQUIRED"},
		{"empty summary", func(p *NewNodeParams) { p.Summary = "" }, "SUMMARY_REQUIRED"},
		{"empty owner", func(p *NewNodeParams) { p.OwnerUserID = "" }, "OWNER_USER_ID_REQUIRED"},
		{"invalid role", func(p *NewNodeParams) { p.OwnerRole = "ghost" }, "INVALID_ROLE"},
		{"negative paying", func(p *NewNodeParams) { p.ActivePayingCustomers = -1 }, "NEGATIVE_PAYING_CUSTOMERS"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := validLowRiskParams()
			tc.mutate(&p)
			_, err := NewDecisionNode(p)
			assertRuleViolationCode(t, err, tc.code)
		})
	}
}

func TestDecisionNode_LifecycleAndTerminalImmutability(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	node, err := NewDecisionNode(validLowRiskParams())
	if err != nil {
		t.Fatalf("NewDecisionNode: %v", err)
	}
	node.ClearEvents()

	// Revise Proposed -> v2
	newTitle := "Offline Sync v2"
	if err := node.Revise(ReviseParams{Title: &newTitle, EventID: "evt-2", Now: now}); err != nil {
		t.Fatalf("Revise: %v", err)
	}
	if node.Version() != 2 || node.Title() != newTitle {
		t.Fatalf("after Revise: ver=%d title=%q", node.Version(), node.Title())
	}

	// Non-seller confirm rejected
	assertRuleViolationCode(t, node.ConfirmLowRisk(identity.RoleBuilder, "ok", nil, "evt-bad", now), "ROLE_NOT_ALLOWED")

	// Seller confirms -> Active (v3)
	if err := node.ConfirmLowRisk(identity.RoleSeller, "looks good", nil, "evt-3", now); err != nil {
		t.Fatalf("ConfirmLowRisk: %v", err)
	}
	if node.LifecycleState() != StateActive || node.Version() != 3 {
		t.Fatalf("after ConfirmLowRisk: state=%s ver=%d", node.LifecycleState(), node.Version())
	}

	// MarkStale -> Stale (v4)
	if err := node.MarkStale(identity.RoleBuilder, "upstream changed", "evt-4", now); err != nil {
		t.Fatalf("MarkStale: %v", err)
	}
	if node.LifecycleState() != StateStale || node.StaleReason() != "upstream changed" || node.Version() != 4 {
		t.Fatalf("after MarkStale: state=%s reason=%q ver=%d", node.LifecycleState(), node.StaleReason(), node.Version())
	}

	// TransitionLowRisk Stale -> Active (v5)
	if err := node.TransitionLowRisk(StateActive, identity.RoleSeller, "re-verified", "evt-5", now); err != nil {
		t.Fatalf("TransitionLowRisk Active: %v", err)
	}
	if node.LifecycleState() != StateActive || node.StaleReason() != "" || node.Version() != 5 {
		t.Fatalf("after keep Active: state=%s ver=%d", node.LifecycleState(), node.Version())
	}

	// Active -> Stale (v6) -> Dropped (v7)
	if err := node.TransitionLowRisk(StateStale, identity.RoleOperations, "stale again", "evt-6", now); err != nil {
		t.Fatalf("TransitionLowRisk Stale: %v", err)
	}
	if err := node.TransitionLowRisk(StateDropped, identity.RoleBuilder, "no longer needed", "evt-7", now); err != nil {
		t.Fatalf("TransitionLowRisk Dropped: %v", err)
	}
	if node.LifecycleState() != StateDropped || node.Version() != 7 {
		t.Fatalf("after Dropped: state=%s ver=%d", node.LifecycleState(), node.Version())
	}

	// Terminal resurrection & revise MUST fail with TERMINAL_STATE_IMMUTABLE
	assertRuleViolationCode(t, node.TransitionLowRisk(StateActive, identity.RoleSeller, "resurrect", "evt-8", now), "TERMINAL_STATE_IMMUTABLE")
	assertRuleViolationCode(t, node.Revise(ReviseParams{Title: &newTitle, EventID: "evt-9", Now: now}), "TERMINAL_STATE_IMMUTABLE")
	assertRuleViolationCode(t, node.ConfirmLowRisk(identity.RoleSeller, "resurrect", nil, "evt-10", now), "TERMINAL_STATE_IMMUTABLE")
	assertRuleViolationCode(t, node.MarkStale(identity.RoleBuilder, "stale", "evt-11", now), "TERMINAL_STATE_IMMUTABLE")

	if len(node.DomainEvents()) != 6 {
		t.Fatalf("expected 6 recorded domain events after ClearEvents, got %d", len(node.DomainEvents()))
	}
}

func TestDecisionNode_PayingCustomerDropBlocked(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	node := RehydrateDecisionNode(RehydrateNodeParams{
		ID:                    "node-feature-002",
		BUID:                  "bu-alpha",
		NodeType:              NodeFeature,
		LifecycleState:        StateStale,
		RiskTier:              RiskHigh,
		Version:               3,
		Title:                 "Paid Feature",
		Summary:               "Used by 1 customer",
		OwnerUserID:           "u-builder-1",
		OwnerRole:             identity.RoleBuilder,
		ActivePayingCustomers: 1,
		CreatedAt:             now,
		UpdatedAt:             now,
	})
	assertRuleViolationCode(t, node.TransitionLowRisk(StateDropped, identity.RoleBuilder, "drop", "evt-1", now), "PAYING_CUSTOMER_DROP_REQUIRES_GATE")
}

func TestDecisionNode_MarkLikelyOverturned(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	node, err := NewDecisionNode(validLowRiskParams())
	if err != nil {
		t.Fatalf("NewDecisionNode: %v", err)
	}
	// Non-Active (Proposed) -> LikelyOverturned must fail
	assertRuleViolationCode(t, node.TransitionLowRisk(StateLikelyOverturned, identity.RoleSeller, "challenge", "evt-bad-state", now), "INVALID_STATE_TRANSITION")

	if err := node.ConfirmLowRisk(identity.RoleSeller, "confirm active", nil, "evt-2", now); err != nil {
		t.Fatalf("ConfirmLowRisk: %v", err)
	}
	node.ClearEvents()

	// Disallowed role (builder) -> ROLE_NOT_ALLOWED
	assertRuleViolationCode(t, node.TransitionLowRisk(StateLikelyOverturned, identity.RoleBuilder, "challenge", "evt-bad-role", now), "ROLE_NOT_ALLOWED")

	// Empty note -> CONFIRMATION_NOTE_REQUIRED
	assertRuleViolationCode(t, node.TransitionLowRisk(StateLikelyOverturned, identity.RoleSeller, "  ", "evt-bad-note", now), "CONFIRMATION_NOTE_REQUIRED")

	// Active -> LikelyOverturned by seller succeeds (v3)
	if err := node.TransitionLowRisk(StateLikelyOverturned, identity.RoleSeller, "market feedback overturned assumption", "evt-3", now); err != nil {
		t.Fatalf("TransitionLowRisk LikelyOverturned: %v", err)
	}
	if node.LifecycleState() != StateLikelyOverturned || node.Version() != 3 {
		t.Fatalf("after LikelyOverturned: state=%s ver=%d", node.LifecycleState(), node.Version())
	}
	events := node.DomainEvents()
	if len(events) != 1 || events[0].EventName() != "DecisionNodeMarkedLikelyOverturned" {
		t.Fatalf("unexpected events after LikelyOverturned: %+v", events)
	}

	// Keep LikelyOverturned -> Active by bu_owner succeeds (v4)
	if err := node.TransitionLowRisk(StateActive, identity.RoleBUOwner, "bu owner re-confirmed", "evt-4", now); err != nil {
		t.Fatalf("keep from LikelyOverturned: %v", err)
	}
	if node.LifecycleState() != StateActive || node.Version() != 4 {
		t.Fatalf("after keep from LikelyOverturned: state=%s ver=%d", node.LifecycleState(), node.Version())
	}

	// Active -> LikelyOverturned by operations succeeds (v5)
	if err := node.TransitionLowRisk(StateLikelyOverturned, identity.RoleOperations, "ops flagged anomaly", "evt-5", now); err != nil {
		t.Fatalf("TransitionLowRisk LikelyOverturned by operations: %v", err)
	}
	if node.LifecycleState() != StateLikelyOverturned || node.Version() != 5 {
		t.Fatalf("after ops LikelyOverturned: state=%s ver=%d", node.LifecycleState(), node.Version())
	}
}
