package authz_test

import (
	"context"
	"errors"
	"testing"

	"github.com/slam0504/go-ddd-core/ports/auth"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
)

func TestAuthorizer_ConfirmLowRiskRejectsAuditorEvenWithSeller(t *testing.T) {
	a := authz.NewAuthorizer(gate.PolicyMatrix{AuditorReadOnly: true})
	res := auth.Resource{Type: "decision_node", ID: "bu-alpha"}

	for _, tc := range []struct {
		name    string
		roles   []string
		isAgent bool
		wantErr error
	}{
		{"auditor only", []string{"auditor"}, false, auth.ErrForbidden},
		{"auditor + seller", []string{"auditor", "seller"}, false, auth.ErrForbidden},
		{"agent + seller", []string{"seller"}, true, auth.ErrForbidden},
		{"seller only", []string{"seller"}, false, nil},
	} {
		err := a.Allow(context.Background(), auth.Identity{
			Subject: "usr-test",
			Roles:   tc.roles,
			Claims: map[string]any{
				"is_agent": tc.isAgent,
				"bu_ids":   []string{"bu-alpha"},
			},
		}, "decision:confirm_low_risk", res)
		if !errors.Is(err, tc.wantErr) {
			t.Fatalf("%s: err = %v, want %v", tc.name, err, tc.wantErr)
		}
	}
}

func TestAuthorizer_PlatformAdminPlaintextAndAuditIsolation(t *testing.T) {
	a := authz.NewAuthorizer(gate.PolicyMatrix{
		AuditorReadOnly:              true,
		PlatformAdminBusinessSignoff: false,
	})
	buRes := auth.Resource{Type: "decision_node", ID: "bu-alpha"}
	gateRes := auth.Resource{Type: "gate", ID: "bu-alpha"}
	auditRes := auth.Resource{Type: "audit", ID: "system"}

	// 1. decision:read and audit:read MUST reject platform_admin (pure, multi-role, and agent-owned), while allowing business roles and auditor
	for _, action := range []string{"decision:read", "audit:read"} {
		for _, tc := range []struct {
			name    string
			roles   []string
			claims  map[string]any
			wantErr error
		}{
			{"platform_admin only", []string{"platform_admin"}, map[string]any{"bu_ids": []string{"bu-alpha"}}, auth.ErrForbidden},
			{"platform_admin + builder", []string{"platform_admin", "builder"}, map[string]any{"bu_ids": []string{"bu-alpha"}}, auth.ErrForbidden},
			{"agent owned by platform_admin", []string{"platform_admin"}, map[string]any{"is_agent": true, "bu_ids": []string{"bu-alpha"}}, auth.ErrForbidden},
			{"agent with owner_roles platform_admin", []string{"agent"}, map[string]any{"is_agent": true, "owner_roles": []string{"platform_admin"}, "bu_ids": []string{"bu-alpha"}}, auth.ErrForbidden},
			{"agent only without business role", []string{"agent"}, map[string]any{"is_agent": true, "bu_ids": []string{"bu-alpha"}}, auth.ErrForbidden},
			{"builder", []string{"builder"}, map[string]any{"bu_ids": []string{"bu-alpha"}}, nil},
			{"seller", []string{"seller"}, map[string]any{"bu_ids": []string{"bu-alpha"}}, nil},
			{"operations", []string{"operations"}, map[string]any{"bu_ids": []string{"bu-alpha"}}, nil},
			{"bu_owner", []string{"bu_owner"}, map[string]any{"bu_ids": []string{"bu-alpha"}}, nil},
			{"auditor", []string{"auditor"}, map[string]any{"bu_ids": []string{"bu-alpha"}}, nil},
		} {
			res := buRes
			if action == "audit:read" {
				res = auditRes
			}
			err := a.Allow(context.Background(), auth.Identity{
				Subject: "usr-test",
				Roles:   tc.roles,
				Claims:  tc.claims,
			}, action, res)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("%s (%s): err = %v, want %v", action, tc.name, err, tc.wantErr)
			}
		}
	}

	// 2. audit:verify_chain allows platform_admin, business roles, and auditor (pure metadata)
	for _, tc := range []struct {
		name    string
		roles   []string
		wantErr error
	}{
		{"platform_admin", []string{"platform_admin"}, nil},
		{"builder", []string{"builder"}, nil},
		{"auditor", []string{"auditor"}, nil},
		{"agent without human role", []string{"agent"}, auth.ErrForbidden},
	} {
		err := a.Allow(context.Background(), auth.Identity{
			Subject: "usr-test",
			Roles:   tc.roles,
		}, "audit:verify_chain", auditRes)
		if !errors.Is(err, tc.wantErr) {
			t.Fatalf("audit:verify_chain (%s): err = %v, want %v", tc.name, err, tc.wantErr)
		}
	}

	// 3. gate:read allows platform_admin ONLY for role_grant, rejecting all business gates and missing gate_id
	for _, tc := range []struct {
		name    string
		roles   []string
		claims  map[string]any
		wantErr error
	}{
		{"platform_admin missing gate_id", []string{"platform_admin"}, map[string]any{"bu_ids": []string{"bu-alpha"}}, auth.ErrForbidden},
		{"platform_admin Gate1", []string{"platform_admin"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "Gate1"}, auth.ErrForbidden},
		{"platform_admin Gate2", []string{"platform_admin"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "Gate2"}, auth.ErrForbidden},
		{"platform_admin TCA", []string{"platform_admin"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "TCA"}, auth.ErrForbidden},
		{"platform_admin Gate3", []string{"platform_admin"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "Gate3"}, auth.ErrForbidden},
		{"platform_admin promise_change", []string{"platform_admin"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "promise_change"}, auth.ErrForbidden},
		{"platform_admin drop_paying_customer", []string{"platform_admin"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "drop_paying_customer"}, auth.ErrForbidden},
		{"platform_admin data_erasure", []string{"platform_admin"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "data_erasure"}, auth.ErrForbidden},
		{"platform_admin + builder Gate1", []string{"platform_admin", "builder"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "Gate1"}, auth.ErrForbidden},
		{"agent owned by platform_admin Gate1", []string{"platform_admin"}, map[string]any{"is_agent": true, "bu_ids": []string{"bu-alpha"}, "gate_id": "Gate1"}, auth.ErrForbidden},
		{"platform_admin role_grant", []string{"platform_admin"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "role_grant"}, nil},
		{"builder Gate1", []string{"builder"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "Gate1"}, nil},
		{"auditor Gate1", []string{"auditor"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "Gate1"}, nil},
	} {
		err := a.Allow(context.Background(), auth.Identity{
			Subject: "usr-test",
			Roles:   tc.roles,
			Claims:  tc.claims,
		}, "gate:read", gateRes)
		if !errors.Is(err, tc.wantErr) {
			t.Fatalf("gate:read (%s): err = %v, want %v", tc.name, err, tc.wantErr)
		}
	}

	// 4. decision:write and gate:open MUST reject platform_admin + builder multi-role
	for _, action := range []string{"decision:write", "gate:open"} {
		err := a.Allow(context.Background(), auth.Identity{
			Subject: "usr-multi",
			Roles:   []string{"platform_admin", "builder"},
			Claims:  map[string]any{"bu_ids": []string{"bu-alpha"}},
		}, action, gateRes)
		if !errors.Is(err, auth.ErrForbidden) {
			t.Fatalf("%s (platform_admin + builder): err = %v, want ErrForbidden", action, err)
		}
	}
}

func TestAuthorizer_AgentAuditReadIsolationAndForbiddenGateOpen(t *testing.T) {
	a := authz.NewAuthorizer(gate.PolicyMatrix{
		AuditorReadOnly:              true,
		PlatformAdminBusinessSignoff: false,
	})
	buRes := auth.Resource{Type: "decision_node", ID: "bu-alpha"}
	auditRes := auth.Resource{Type: "audit", ID: "system"}
	gateRes := auth.Resource{Type: "gate", ID: "bu-alpha"}

	// 1. Agent owned by business role (builder/seller) is forbidden on audit:read, allowed on decision:read;
	// human builder and auditor are allowed on audit:read.
	for _, tc := range []struct {
		name    string
		action  string
		res     auth.Resource
		roles   []string
		claims  map[string]any
		wantErr error
	}{
		{"builder agent is_agent claim audit:read", "audit:read", auditRes, []string{"builder"}, map[string]any{"is_agent": true, "bu_ids": []string{"bu-alpha"}}, auth.ErrForbidden},
		{"seller agent is_agent claim audit:read", "audit:read", auditRes, []string{"seller"}, map[string]any{"is_agent": true, "bu_ids": []string{"bu-alpha"}}, auth.ErrForbidden},
		{"agent role without is_agent claim audit:read", "audit:read", auditRes, []string{"agent", "builder"}, map[string]any{"bu_ids": []string{"bu-alpha"}}, auth.ErrForbidden},
		{"auditor agent audit:read", "audit:read", auditRes, []string{"auditor"}, map[string]any{"is_agent": true, "bu_ids": []string{"bu-alpha"}}, auth.ErrForbidden},
		{"builder agent decision:read", "decision:read", buRes, []string{"builder"}, map[string]any{"is_agent": true, "bu_ids": []string{"bu-alpha"}}, nil},
		{"human builder audit:read", "audit:read", auditRes, []string{"builder"}, map[string]any{"bu_ids": []string{"bu-alpha"}}, nil},
		{"human auditor audit:read", "audit:read", auditRes, []string{"auditor"}, map[string]any{"bu_ids": []string{"bu-alpha"}}, nil},
	} {
		err := a.Allow(context.Background(), auth.Identity{
			Subject: "usr-test",
			Roles:   tc.roles,
			Claims:  tc.claims,
		}, tc.action, tc.res)
		if !errors.Is(err, tc.wantErr) {
			t.Fatalf("%s: err = %v, want %v", tc.name, err, tc.wantErr)
		}
	}

	// 2. Agent is forbidden from opening role_grant and data_erasure gates, while allowed for Gate1;
	// humans with business write roles can open role_grant and data_erasure.
	for _, tc := range []struct {
		name    string
		roles   []string
		claims  map[string]any
		wantErr error
	}{
		{"agent role_grant", []string{"operations"}, map[string]any{"is_agent": true, "bu_ids": []string{"bu-alpha"}, "gate_id": "role_grant"}, auth.ErrForbidden},
		{"agent role_grant via role", []string{"agent", "bu_owner"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "role_grant"}, auth.ErrForbidden},
		{"agent data_erasure", []string{"operations"}, map[string]any{"is_agent": true, "bu_ids": []string{"bu-alpha"}, "gate_id": "data_erasure"}, auth.ErrForbidden},
		{"agent Gate1", []string{"builder"}, map[string]any{"is_agent": true, "bu_ids": []string{"bu-alpha"}, "gate_id": "Gate1"}, nil},
		{"human operations role_grant", []string{"operations"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "role_grant"}, nil},
		{"human operations data_erasure", []string{"operations"}, map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": "data_erasure"}, nil},
	} {
		err := a.Allow(context.Background(), auth.Identity{
			Subject: "usr-test",
			Roles:   tc.roles,
			Claims:  tc.claims,
		}, "gate:open", gateRes)
		if !errors.Is(err, tc.wantErr) {
			t.Fatalf("gate:open (%s): err = %v, want %v", tc.name, err, tc.wantErr)
		}
	}
}
