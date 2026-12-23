package gate_test

import (
	"errors"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

func assertGateViolation(t *testing.T, err error, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected RuleViolation %q, got nil", wantCode)
	}
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) || rv.Code != wantCode {
		t.Fatalf("err = %v, want RuleViolation %q", err, wantCode)
	}
}

func TestGateDecision_SoDAndQuorumInvariants(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	dropRule := gate.PolicyRule{
		GateID:               gate.GateDropCustomer,
		RequiredRoles:        []identity.Role{identity.RoleSeller, identity.RoleBUOwner},
		MandatoryRoles:       []identity.Role{identity.RoleSeller},
		MinApprovers:         2,
		ForbidAuthorApproval: true,
		Expiry:               48 * time.Hour,
	}

	gd, err := gate.NewGateDecision(gate.NewGateDecisionParams{
		ID:                     "gate-001",
		BUID:                   "bu-alpha",
		GateID:                 gate.GateDropCustomer,
		TargetAggregateType:    "decision_node",
		TargetAggregateID:      "node-001",
		TargetAggregateVersion: 1,
		AuthorUserID:           "usr-author",
		Rule:                   dropRule,
		EventID:                "evt-1",
		Now:                    now,
	})
	if err != nil {
		t.Fatalf("NewGateDecision: %v", err)
	}
	if gd.State() != gate.StatePending || gd.Version() != 1 {
		t.Fatalf("initial gate state=%s ver=%d", gd.State(), gd.Version())
	}

	// Author self-approval forbidden
	assertGateViolation(t, gd.Decide(gate.DecideGateParams{
		ApproverUserID:  "usr-author",
		ApproverRole:    identity.RoleSeller,
		Decision:        gate.DecisionApprove,
		ApprovalEventID: "evt-self",
		Now:             now,
	}), "AUTHOR_SELF_APPROVAL_FORBIDDEN")

	// Agent forbidden
	assertGateViolation(t, gd.Decide(gate.DecideGateParams{
		ApproverUserID:  "tok-agent-1",
		ApproverRole:    identity.RoleAgent,
		IsAgent:         true,
		Decision:        gate.DecisionApprove,
		ApprovalEventID: "evt-agent",
		Now:             now,
	}), "AGENT_CANNOT_APPROVE_GATE")

	// Auditor forbidden
	assertGateViolation(t, gd.Decide(gate.DecideGateParams{
		ApproverUserID:  "usr-auditor",
		ApproverRole:    identity.RoleAuditor,
		Decision:        gate.DecisionApprove,
		ApprovalEventID: "evt-aud",
		Now:             now,
	}), "AUDITOR_READ_ONLY")

	// Platform admin forbidden on business gate
	assertGateViolation(t, gd.Decide(gate.DecideGateParams{
		ApproverUserID:  "usr-admin",
		ApproverRole:    identity.RolePlatformAdmin,
		Decision:        gate.DecisionApprove,
		ApprovalEventID: "evt-admin",
		Now:             now,
	}), "PLATFORM_ADMIN_FORBIDDEN_BUSINESS_GATE")

	// 1st vote: bu_owner -> remains pending
	if err := gd.Decide(gate.DecideGateParams{
		ApproverUserID:  "usr-owner",
		ApproverRole:    identity.RoleBUOwner,
		Decision:        gate.DecisionApprove,
		Note:            "owner approved",
		ApprovalEventID: "evt-2",
		Now:             now.Add(time.Minute),
	}); err != nil {
		t.Fatalf("bu_owner decide: %v", err)
	}
	if gd.State() != gate.StatePending || gd.Version() != 2 {
		t.Fatalf("after 1 vote: state=%s ver=%d", gd.State(), gd.Version())
	}

	// Duplicate vote by same user -> DUPLICATE_APPROVER
	assertGateViolation(t, gd.Decide(gate.DecideGateParams{
		ApproverUserID:  "usr-owner",
		ApproverRole:    identity.RoleBUOwner,
		Decision:        gate.DecisionApprove,
		ApprovalEventID: "evt-dup",
		Now:             now.Add(2 * time.Minute),
	}), "DUPLICATE_APPROVER")

	// 2nd vote: seller -> activates gate (records GateApprovalRecorded + GateDecisionActivated)
	if err := gd.Decide(gate.DecideGateParams{
		ApproverUserID:    "usr-seller",
		ApproverRole:      identity.RoleSeller,
		Decision:          gate.DecisionApprove,
		Note:              "seller approved",
		ApprovalEventID:   "evt-3",
		TransitionEventID: "evt-4",
		Now:               now.Add(3 * time.Minute),
	}); err != nil {
		t.Fatalf("seller decide: %v", err)
	}
	if gd.State() != gate.StateActive || gd.Version() != 4 {
		t.Fatalf("after 2nd vote: state=%s ver=%d", gd.State(), gd.Version())
	}

	// Further vote on non-pending gate -> GATE_NOT_PENDING
	assertGateViolation(t, gd.Decide(gate.DecideGateParams{
		ApproverUserID:  "usr-seller-2",
		ApproverRole:    identity.RoleSeller,
		Decision:        gate.DecisionApprove,
		ApprovalEventID: "evt-late",
		Now:             now.Add(4 * time.Minute),
	}), "GATE_NOT_PENDING")
}

func TestGateDecision_RoleGrantAndRejectionAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	roleGrantRule := gate.PolicyRule{
		GateID:               gate.GateRoleGrant,
		RequiredRoles:        []identity.Role{identity.RoleBUOwner, identity.RolePlatformAdmin},
		MandatoryRoles:       []identity.Role{identity.RoleBUOwner, identity.RolePlatformAdmin},
		MinApprovers:         2,
		ForbidAuthorApproval: true,
		Expiry:               24 * time.Hour,
	}

	gd, err := gate.NewGateDecision(gate.NewGateDecisionParams{
		ID:                     "gate-rg-1",
		BUID:                   "bu-alpha",
		GateID:                 gate.GateRoleGrant,
		TargetAggregateType:    "role_binding",
		TargetAggregateID:      "usr-target",
		TargetAggregateVersion: 1,
		AuthorUserID:           "usr-requester",
		Rule:                   roleGrantRule,
		Bindings: []gate.BindingEntry{
			{Key: "requested_bu_scopes", Kind: gate.BindingKindString, StringValue: "bu-alpha"},
		},
		EventID: "evt-1",
		Now:     now,
	})
	if err != nil {
		t.Fatalf("NewGateDecision role_grant: %v", err)
	}

	// platform_admin CAN vote on role_grant
	if err := gd.Decide(gate.DecideGateParams{
		ApproverUserID:  "usr-admin",
		ApproverRole:    identity.RolePlatformAdmin,
		Decision:        gate.DecisionApprove,
		ApprovalEventID: "evt-2",
		Now:             now.Add(time.Minute),
	}); err != nil {
		t.Fatalf("platform_admin decide on role_grant: %v", err)
	}
	if gd.State() != gate.StatePending {
		t.Fatalf("state after 1 vote = %s, want pending", gd.State())
	}

	// bu_owner rejects -> StateRejected
	if err := gd.Decide(gate.DecideGateParams{
		ApproverUserID:  "usr-owner",
		ApproverRole:    identity.RoleBUOwner,
		Decision:        gate.DecisionReject,
		Note:            "scope too broad",
		ApprovalEventID: "evt-3",
		Now:             now.Add(2 * time.Minute),
	}); err != nil {
		t.Fatalf("bu_owner reject: %v", err)
	}
	if gd.State() != gate.StateRejected {
		t.Fatalf("state after reject = %s, want rejected", gd.State())
	}

	// Expiry check
	gdExp, err := gate.NewGateDecision(gate.NewGateDecisionParams{
		ID:                     "gate-exp-1",
		BUID:                   "bu-alpha",
		GateID:                 gate.Gate1,
		TargetAggregateType:    "decision_node",
		TargetAggregateID:      "node-1",
		TargetAggregateVersion: 1,
		AuthorUserID:           "usr-author",
		Rule: gate.PolicyRule{
			GateID:               gate.Gate1,
			RequiredRoles:        []identity.Role{identity.RoleBuilder},
			MinApprovers:         1,
			ForbidAuthorApproval: true,
			Expiry:               time.Hour,
		},
		EventID: "evt-exp-1",
		Now:     now,
	})
	if err != nil {
		t.Fatalf("NewGateDecision exp: %v", err)
	}
	assertGateViolation(t, gdExp.Decide(gate.DecideGateParams{
		ApproverUserID:  "usr-builder-2",
		ApproverRole:    identity.RoleBuilder,
		Decision:        gate.DecisionApprove,
		ApprovalEventID: "evt-exp-2",
		Now:             now.Add(2 * time.Hour),
	}), "GATE_EXPIRED")
}

func TestEvaluateDropPolicy_EdgeCases(t *testing.T) {
	_, err := gate.EvaluateDropPolicy(-1, decision.NodeFeature, identity.RoleBuilder)
	assertGateViolation(t, err, "NEGATIVE_PAYING_CUSTOMERS")

	res, err := gate.EvaluateDropPolicy(0, decision.NodePromise, identity.RoleSeller)
	assertGateViolation(t, err, "HIGH_RISK_REQUIRES_GATE")
	if res.AllowedLowRisk {
		t.Fatalf("expected high-risk promise node to disallow low-risk drop")
	}

	_, err = gate.EvaluateDropPolicy(0, decision.NodeFeature, identity.RoleAuditor)
	assertGateViolation(t, err, "ROLE_NOT_ALLOWED")
}

func TestGateDecision_ExcludedAuthorsMarkExpiredAndBindingKeyWhitespace(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	rule := gate.PolicyRule{
		GateID:               gate.Gate1,
		RequiredRoles:        []identity.Role{identity.RoleBuilder, identity.RoleBUOwner},
		RequiredBindings:     []string{"spec_manifest", "base_commit"},
		MinApprovers:         1,
		ForbidAuthorApproval: true,
		Expiry:               24 * time.Hour,
	}

	// Whitespace in binding key -> INVALID_BINDING_KEY
	_, err := gate.NewGateDecision(gate.NewGateDecisionParams{
		ID:                     "gate-ws-1",
		BUID:                   "bu-alpha",
		GateID:                 gate.Gate1,
		TargetAggregateType:    "decision_node",
		TargetAggregateID:      "node-1",
		TargetAggregateVersion: 1,
		AuthorUserID:           "usr-b",
		Rule:                   rule,
		Bindings: []gate.BindingEntry{
			{Key: " spec_manifest ", Kind: gate.BindingKindString, StringValue: "sha256:s1"},
			{Key: "base_commit", Kind: gate.BindingKindString, StringValue: "abc123"},
		},
		EventID: "evt-ws-1",
		Now:     now,
	})
	assertGateViolation(t, err, "INVALID_BINDING_KEY")

	gd, err := gate.NewGateDecision(gate.NewGateDecisionParams{
		ID:                     "gate-sod-1",
		BUID:                   "bu-alpha",
		GateID:                 gate.Gate1,
		TargetAggregateType:    "decision_node",
		TargetAggregateID:      "node-1",
		TargetAggregateVersion: 2,
		AuthorUserID:           "usr-b",
		Rule:                   rule,
		Bindings: []gate.BindingEntry{
			{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: "sha256:s1"},
			{Key: "base_commit", Kind: gate.BindingKindString, StringValue: "abc123"},
		},
		EventID: "evt-sod-1",
		Now:     now,
	})
	if err != nil {
		t.Fatalf("NewGateDecision: %v", err)
	}

	// Original proposer in ExcludedAuthorIDs -> AUTHOR_CANNOT_APPROVE
	assertGateViolation(t, gd.Decide(gate.DecideGateParams{
		ApproverUserID:    "usr-a",
		ApproverRole:      identity.RoleBuilder,
		Decision:          gate.DecisionApprove,
		ExcludedAuthorIDs: []string{"usr-a", "usr-b"},
		ApprovalEventID:   "evt-sod-2",
		Now:               now.Add(time.Minute),
	}), "AUTHOR_CANNOT_APPROVE")

	// MarkExpired -> StateExpired + GateExpired event
	if err := gd.MarkExpired("target aggregate version or binding drifted", "evt-exp-1", now.Add(2*time.Minute)); err != nil {
		t.Fatalf("MarkExpired: %v", err)
	}
	if gd.State() != gate.StateExpired || gd.Version() != 2 {
		t.Fatalf("after MarkExpired: state=%s ver=%d, want expired ver=2", gd.State(), gd.Version())
	}
	evts := gd.DomainEvents()
	lastEvt := evts[len(evts)-1]
	if lastEvt.EventName() != "GateExpired" {
		t.Fatalf("last event = %s, want GateExpired", lastEvt.EventName())
	}
	assertGateViolation(t, gd.MarkExpired("again", "evt-exp-2", now.Add(3*time.Minute)), "GATE_NOT_PENDING")
}

func TestParseRequestedBUScopesAndRoleGrantGateValidation(t *testing.T) {
	scopes, err := gate.ParseRequestedBUScopes(" bu-alpha , bu-beta , bu-alpha ")
	if err != nil {
		t.Fatalf("ParseRequestedBUScopes valid: %v", err)
	}
	if len(scopes) != 2 || scopes[0] != "bu-alpha" || scopes[1] != "bu-beta" {
		t.Fatalf("scopes = %v, want [bu-alpha bu-beta]", scopes)
	}

	for _, bad := range []string{"", "   ", "*", "invalid_bu", "bu-alpha,", ",bu-alpha", "bu-alpha, ,bu-beta", "BU-ALPHA"} {
		_, err := gate.ParseRequestedBUScopes(bad)
		assertGateViolation(t, err, "INVALID_REQUESTED_BU_SCOPES")
	}

	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	roleGrantRule := gate.PolicyRule{
		GateID:               gate.GateRoleGrant,
		RequiredRoles:        []identity.Role{identity.RoleBUOwner, identity.RolePlatformAdmin},
		MandatoryRoles:       []identity.Role{identity.RoleBUOwner, identity.RolePlatformAdmin},
		RequiredBindings:     []string{"target_principal_id", "requested_role_diff", "requested_bu_scopes", "justification_digest"},
		MinApprovers:         2,
		ForbidAuthorApproval: true,
		Expiry:               24 * time.Hour,
	}

	_, err = gate.NewGateDecision(gate.NewGateDecisionParams{
		ID:                     "gate-rg-bad-scope",
		BUID:                   "bu-alpha",
		GateID:                 gate.GateRoleGrant,
		TargetAggregateType:    "role_grant",
		TargetAggregateID:      "usr-target",
		TargetAggregateVersion: 1,
		AuthorUserID:           "usr-requester",
		Rule:                   roleGrantRule,
		Bindings: []gate.BindingEntry{
			{Key: "target_principal_id", Kind: gate.BindingKindString, StringValue: "usr-target"},
			{Key: "requested_role_diff", Kind: gate.BindingKindString, StringValue: "+seller"},
			{Key: "requested_bu_scopes", Kind: gate.BindingKindString, StringValue: "bu-alpha,"},
			{Key: "justification_digest", Kind: gate.BindingKindString, StringValue: "sha256:j1"},
		},
		EventID: "evt-1",
		Now:     now,
	})
	assertGateViolation(t, err, "INVALID_REQUESTED_BU_SCOPES")

	_, err = gate.NewGateDecision(gate.NewGateDecisionParams{
		ID:                     "gate-rg-other-bu",
		BUID:                   "bu-alpha",
		GateID:                 gate.GateRoleGrant,
		TargetAggregateType:    "role_grant",
		TargetAggregateID:      "usr-target",
		TargetAggregateVersion: 1,
		AuthorUserID:           "usr-requester",
		Rule:                   roleGrantRule,
		Bindings: []gate.BindingEntry{
			{Key: "target_principal_id", Kind: gate.BindingKindString, StringValue: "usr-target"},
			{Key: "requested_role_diff", Kind: gate.BindingKindString, StringValue: "+seller"},
			{Key: "requested_bu_scopes", Kind: gate.BindingKindString, StringValue: "bu-beta"},
			{Key: "justification_digest", Kind: gate.BindingKindString, StringValue: "sha256:j1"},
		},
		EventID: "evt-2",
		Now:     now,
	})
	assertGateViolation(t, err, "REQUESTED_BU_SCOPES_MUST_INCLUDE_GATE_BU")
}
