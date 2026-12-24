package authz_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/slam0504/go-ddd-core/ports/auth"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

func testPolicyMatrix() gate.PolicyMatrix {
	return gate.PolicyMatrix{
		DefaultDecision:              "deny",
		AuditorReadOnly:              true,
		AgentCanApproveGate:          false,
		PlatformAdminBusinessSignoff: false,
		Rules: map[gate.GateID]gate.PolicyRule{
			gate.Gate1: {
				GateID:        gate.Gate1,
				RequiredRoles: []identity.Role{identity.RoleBuilder, identity.RoleBUOwner},
			},
			gate.Gate2: {
				GateID:        gate.Gate2,
				RequiredRoles: []identity.Role{identity.RoleBuilder, identity.RoleOperations, identity.RoleBUOwner},
			},
			gate.GateTCA: {
				GateID:        gate.GateTCA,
				RequiredRoles: []identity.Role{identity.RoleBuilder},
			},
			gate.Gate3: {
				GateID:        gate.Gate3,
				RequiredRoles: []identity.Role{identity.RoleOperations, identity.RoleBUOwner},
			},
			gate.GatePromiseChange: {
				GateID:        gate.GatePromiseChange,
				RequiredRoles: []identity.Role{identity.RoleSeller, identity.RoleBUOwner},
			},
			gate.GateDropCustomer: {
				GateID:        gate.GateDropCustomer,
				RequiredRoles: []identity.Role{identity.RoleSeller, identity.RoleBUOwner},
			},
			gate.GateRoleGrant: {
				GateID:        gate.GateRoleGrant,
				RequiredRoles: []identity.Role{identity.RoleBUOwner, identity.RolePlatformAdmin},
			},
			gate.GateDataErasure: {
				GateID:        gate.GateDataErasure,
				RequiredRoles: []identity.Role{identity.RoleOperations, identity.RoleBUOwner},
			},
		},
	}
}

func TestActionRules_ExhaustiveActionRoleMatrix(t *testing.T) {
	matrix := testPolicyMatrix()
	a := authz.NewAuthorizer(matrix)

	allRoles := []identity.Role{
		identity.RoleSeller,
		identity.RoleBuilder,
		identity.RoleOperations,
		identity.RoleBUOwner,
		identity.RoleAuditor,
		identity.RolePlatformAdmin,
		identity.RoleAgent,
	}

	type actionCase struct {
		action   string
		resource auth.Resource
		claims   map[string]any
		expect   func(role identity.Role) error
	}

	cases := []actionCase{
		{
			action:   "admin:disable_user",
			resource: auth.Resource{Type: "user", ID: "usr-target"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}, "target_bu_ids": []string{"bu-alpha"}},
			expect: func(role identity.Role) error {
				if role == identity.RolePlatformAdmin || role == identity.RoleBUOwner {
					return nil
				}
				return auth.ErrForbidden
			},
		},
		{
			action:   "decision:read",
			resource: auth.Resource{Type: "decision_node", ID: "bu-alpha"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}},
			expect: func(role identity.Role) error {
				if role == identity.RolePlatformAdmin || role == identity.RoleAgent {
					return auth.ErrForbidden
				}
				return nil
			},
		},
		{
			action:   "audit:read",
			resource: auth.Resource{Type: "audit", ID: "system"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}},
			expect: func(role identity.Role) error {
				if role == identity.RolePlatformAdmin || role == identity.RoleAgent {
					return auth.ErrForbidden
				}
				return nil
			},
		},
		{
			action:   "audit:verify_chain",
			resource: auth.Resource{Type: "audit", ID: "system"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}},
			expect: func(role identity.Role) error {
				if role == identity.RoleAgent {
					return auth.ErrForbidden
				}
				return nil
			},
		},
		{
			action:   "gate:read",
			resource: auth.Resource{Type: "gate", ID: "bu-alpha"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": string(gate.Gate1)},
			expect: func(role identity.Role) error {
				if role == identity.RolePlatformAdmin || role == identity.RoleAgent {
					return auth.ErrForbidden
				}
				return nil
			},
		},
		{
			action:   "gate:read",
			resource: auth.Resource{Type: "gate", ID: "bu-alpha"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": string(gate.GateRoleGrant)},
			expect: func(role identity.Role) error {
				if role == identity.RoleAgent {
					return auth.ErrForbidden
				}
				return nil
			},
		},
		{
			action:   "decision:write",
			resource: auth.Resource{Type: "decision_node", ID: "bu-alpha"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}},
			expect: func(role identity.Role) error {
				if role == identity.RoleSeller || role == identity.RoleBuilder || role == identity.RoleOperations || role == identity.RoleBUOwner {
					return nil
				}
				return auth.ErrForbidden
			},
		},
		{
			action:   "gate:open",
			resource: auth.Resource{Type: "gate", ID: "bu-alpha"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": string(gate.Gate1)},
			expect: func(role identity.Role) error {
				if role == identity.RoleSeller || role == identity.RoleBuilder || role == identity.RoleOperations || role == identity.RoleBUOwner {
					return nil
				}
				return auth.ErrForbidden
			},
		},
		{
			action:   "decision:confirm_low_risk",
			resource: auth.Resource{Type: "decision_node", ID: "bu-alpha"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}},
			expect: func(role identity.Role) error {
				if role == identity.RoleSeller {
					return nil
				}
				return auth.ErrForbidden
			},
		},
		{
			action:   "gate:decide",
			resource: auth.Resource{Type: "gate", ID: "bu-alpha"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": string(gate.Gate1)},
			expect: func(role identity.Role) error {
				if role == identity.RoleBuilder || role == identity.RoleBUOwner {
					return nil
				}
				return auth.ErrForbidden
			},
		},
		{
			action:   "gate:decide",
			resource: auth.Resource{Type: "gate", ID: "bu-alpha"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": string(gate.GateRoleGrant)},
			expect: func(role identity.Role) error {
				if role == identity.RoleBUOwner || role == identity.RolePlatformAdmin {
					return nil
				}
				return auth.ErrForbidden
			},
		},
	}

	for _, tc := range cases {
		for _, role := range allRoles {
			err := a.Allow(context.Background(), auth.Identity{
				Subject: "usr-exhaustive",
				Roles:   []string{string(role)},
				Claims:  tc.claims,
			}, tc.action, tc.resource)
			want := tc.expect(role)
			if !errors.Is(err, want) {
				t.Fatalf("action=%s gate=%v role=%s: got %v, want %v", tc.action, tc.claims["gate_id"], role, err, want)
			}
		}
	}
}

func TestActionRules_DisabledAgentMultiRoleAndDefaultDeny(t *testing.T) {
	a := authz.NewAuthorizer(testPolicyMatrix())
	ctx := context.Background()

	// Unknown action -> default_decision: deny
	if err := a.Allow(ctx, auth.Identity{
		Subject: "usr-1",
		Roles:   []string{"bu_owner"},
		Claims:  map[string]any{"bu_ids": []string{"bu-alpha"}},
	}, "unknown:action", auth.Resource{Type: "decision_node", ID: "bu-alpha"}); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("unknown action: got %v, want ErrForbidden", err)
	}

	// Disabled user denied across all actions
	for _, r := range authz.DefaultActionRules() {
		err := a.Allow(ctx, auth.Identity{
			Subject: "usr-disabled",
			Roles:   []string{"bu_owner", "seller", "platform_admin"},
			Claims: map[string]any{
				"disabled":      true,
				"bu_ids":        []string{"bu-alpha"},
				"target_bu_ids": []string{"bu-alpha"},
				"gate_id":       string(gate.GateRoleGrant),
			},
		}, r.Action, auth.Resource{Type: "gate", ID: "bu-alpha"})
		if !errors.Is(err, auth.ErrForbidden) {
			t.Fatalf("disabled caller on %s: got %v, want ErrForbidden", r.Action, err)
		}
	}

	// Multi-role vetoes and BU coverage
	vetoCases := []struct {
		name     string
		action   string
		resource auth.Resource
		roles    []string
		claims   map[string]any
		wantErr  error
	}{
		{
			name:     "platform_admin + seller denied decision:read",
			action:   "decision:read",
			resource: auth.Resource{Type: "decision_node", ID: "bu-alpha"},
			roles:    []string{"platform_admin", "seller"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}},
			wantErr:  auth.ErrForbidden,
		},
		{
			name:     "auditor + seller denied decision:write",
			action:   "decision:write",
			resource: auth.Resource{Type: "decision_node", ID: "bu-alpha"},
			roles:    []string{"auditor", "seller"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}},
			wantErr:  auth.ErrForbidden,
		},
		{
			name:     "auditor + seller denied gate:decide",
			action:   "gate:decide",
			resource: auth.Resource{Type: "gate", ID: "bu-alpha"},
			roles:    []string{"auditor", "seller"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": string(gate.GatePromiseChange)},
			wantErr:  auth.ErrForbidden,
		},
		{
			name:     "bu_owner admin:disable_user cross-BU denied",
			action:   "admin:disable_user",
			resource: auth.Resource{Type: "user", ID: "usr-target"},
			roles:    []string{"bu_owner"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}, "target_bu_ids": []string{"bu-alpha", "bu-beta"}},
			wantErr:  auth.ErrForbidden,
		},
		{
			name:     "bu_owner admin:disable_user missing target_bu_ids denied",
			action:   "admin:disable_user",
			resource: auth.Resource{Type: "user", ID: "usr-target"},
			roles:    []string{"bu_owner"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}},
			wantErr:  auth.ErrForbidden,
		},
		{
			name:     "agent admin:disable_user denied even with platform_admin",
			action:   "admin:disable_user",
			resource: auth.Resource{Type: "user", ID: "usr-target"},
			roles:    []string{"platform_admin"},
			claims:   map[string]any{"is_agent": true, "bu_ids": []string{"bu-alpha"}, "target_bu_ids": []string{"bu-alpha"}},
			wantErr:  auth.ErrForbidden,
		},
		{
			name:     "cross-BU resource denied",
			action:   "decision:read",
			resource: auth.Resource{Type: "decision_node", ID: "bu-beta"},
			roles:    []string{"seller"},
			claims:   map[string]any{"bu_ids": []string{"bu-alpha"}},
			wantErr:  auth.ErrForbidden,
		},
	}

	for _, tc := range vetoCases {
		err := a.Allow(ctx, auth.Identity{
			Subject: "usr-veto",
			Roles:   tc.roles,
			Claims:  tc.claims,
		}, tc.action, tc.resource)
		if !errors.Is(err, tc.wantErr) {
			t.Fatalf("%s: got %v, want %v", tc.name, err, tc.wantErr)
		}
	}
}

func TestActionRules_ReplaceAndExtendWithoutModifyingCoreFlow(t *testing.T) {
	matrix := testPolicyMatrix()
	customRules := append(authz.DefaultActionRules(), authz.ActionRule{
		Action:       "custom:export",
		AllowAgent:   false,
		AllowedRoles: []identity.Role{identity.RoleBUOwner},
		CustomCheck: func(_ context.Context, eval authz.EvalContext) error {
			if tier, _ := eval.Caller.Claims["export_tier"].(string); tier != "approved" {
				return auth.ErrForbidden
			}
			return nil
		},
	})
	// Also override an existing rule in the replaced table without touching Authorizer.Allow
	for i := range customRules {
		if customRules[i].Action == "decision:read" {
			customRules[i].AllowedRoles = slices.Clone([]identity.Role{identity.RoleSeller})
		}
	}

	customAuthz := authz.NewAuthorizerWithRules(matrix, customRules)
	ctx := context.Background()

	// Extended action succeeds only when rule + CustomCheck pass
	if err := customAuthz.Allow(ctx, auth.Identity{
		Subject: "usr-owner",
		Roles:   []string{"bu_owner"},
		Claims:  map[string]any{"bu_ids": []string{"bu-alpha"}, "export_tier": "approved"},
	}, "custom:export", auth.Resource{Type: "export", ID: "bu-alpha"}); err != nil {
		t.Fatalf("custom:export with approved tier failed: %v", err)
	}
	if err := customAuthz.Allow(ctx, auth.Identity{
		Subject: "usr-owner",
		Roles:   []string{"bu_owner"},
		Claims:  map[string]any{"bu_ids": []string{"bu-alpha"}, "export_tier": "unapproved"},
	}, "custom:export", auth.Resource{Type: "export", ID: "bu-alpha"}); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("custom:export unapproved tier = %v, want ErrForbidden", err)
	}

	// Overridden decision:read now denies builder under custom table, while DefaultActionRules still allows builder
	if err := customAuthz.Allow(ctx, auth.Identity{
		Subject: "usr-builder",
		Roles:   []string{"builder"},
		Claims:  map[string]any{"bu_ids": []string{"bu-alpha"}},
	}, "decision:read", auth.Resource{Type: "decision_node", ID: "bu-alpha"}); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("overridden decision:read for builder = %v, want ErrForbidden", err)
	}

	// Empty rule table enforces default-deny on every action
	emptyAuthz := authz.NewAuthorizerWithRules(matrix, nil)
	if err := emptyAuthz.Allow(ctx, auth.Identity{
		Subject: "usr-seller",
		Roles:   []string{"seller"},
		Claims:  map[string]any{"bu_ids": []string{"bu-alpha"}},
	}, "decision:read", auth.Resource{Type: "decision_node", ID: "bu-alpha"}); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("empty rule table = %v, want ErrForbidden", err)
	}
}

func TestActionRules_PlatformAdminAllowedGatesStillRunsCustomCheck(t *testing.T) {
	matrix := testPolicyMatrix()
	ctx := context.Background()

	withGateReadCustomCheck := func(check func(ctx context.Context, eval authz.EvalContext) error) *authz.Authorizer {
		rules := authz.DefaultActionRules()
		for i := range rules {
			if rules[i].Action == "gate:read" {
				rules[i].CustomCheck = check
			}
		}
		return authz.NewAuthorizerWithRules(matrix, rules)
	}

	platformAdmin := auth.Identity{
		Subject: "usr-platform-admin",
		Roles:   []string{string(identity.RolePlatformAdmin)},
		Claims:  map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": string(gate.GateRoleGrant)},
	}
	res := auth.Resource{Type: "gate", ID: "bu-alpha"}

	denyCustom := withGateReadCustomCheck(func(context.Context, authz.EvalContext) error {
		return auth.ErrForbidden
	})
	if err := denyCustom.Allow(ctx, platformAdmin, "gate:read", res); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("platform_admin gate:read role_grant with failing CustomCheck = %v, want ErrForbidden", err)
	}

	allowCustom := withGateReadCustomCheck(func(context.Context, authz.EvalContext) error {
		return nil
	})
	if err := allowCustom.Allow(ctx, platformAdmin, "gate:read", res); err != nil {
		t.Fatalf("platform_admin gate:read role_grant with passing CustomCheck = %v, want nil", err)
	}

	otherGateAdmin := auth.Identity{
		Subject: "usr-platform-admin",
		Roles:   []string{string(identity.RolePlatformAdmin)},
		Claims:  map[string]any{"bu_ids": []string{"bu-alpha"}, "gate_id": string(gate.Gate1)},
	}
	if err := allowCustom.Allow(ctx, otherGateAdmin, "gate:read", res); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("platform_admin gate:read gate1 with passing CustomCheck = %v, want ErrForbidden", err)
	}
}
