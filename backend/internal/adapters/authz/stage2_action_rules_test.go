package authz_test

import (
	"context"
	"errors"
	"testing"

	"github.com/slam0504/go-ddd-core/ports/auth"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

func TestStage2ActionRules_RoleMatrixAndSoD(t *testing.T) {
	ctx := context.Background()
	authorizer := authz.NewAuthorizer(testPolicyMatrix())

	stage2Rules := authz.Stage2ActionRules()
	if len(stage2Rules) != 6 {
		t.Fatalf("expected 6 Stage 2 action rules, got %d", len(stage2Rules))
	}

	allRoles := []identity.Role{
		identity.RoleSeller,
		identity.RoleBuilder,
		identity.RoleOperations,
		identity.RoleBUOwner,
		identity.RoleAuditor,
		identity.RolePlatformAdmin,
		identity.RoleAgent,
	}

	cases := []struct {
		action   string
		resource auth.Resource
		expect   func(role identity.Role) error
	}{
		{
			action:   "plan:read",
			resource: auth.Resource{Type: "plan", ID: "bu-alpha"},
			expect: func(role identity.Role) error {
				switch role {
				case identity.RoleSeller, identity.RoleBuilder, identity.RoleOperations, identity.RoleBUOwner, identity.RoleAuditor:
					return nil
				default:
					return auth.ErrForbidden
				}
			},
		},
		{
			action:   "plan:write",
			resource: auth.Resource{Type: "plan", ID: "bu-alpha"},
			expect: func(role identity.Role) error {
				switch role {
				case identity.RoleSeller, identity.RoleBuilder, identity.RoleOperations, identity.RoleBUOwner:
					return nil
				default:
					return auth.ErrForbidden
				}
			},
		},
		{
			action:   "ops:feedback_read",
			resource: auth.Resource{Type: "ops_feedback", ID: "bu-alpha"},
			expect: func(role identity.Role) error {
				switch role {
				case identity.RoleSeller, identity.RoleBuilder, identity.RoleOperations, identity.RoleBUOwner, identity.RoleAuditor:
					return nil
				default:
					return auth.ErrForbidden
				}
			},
		},
		{
			action:   "ops:feedback_write",
			resource: auth.Resource{Type: "ops_feedback", ID: "bu-alpha"},
			expect: func(role identity.Role) error {
				switch role {
				case identity.RoleSeller, identity.RoleBuilder, identity.RoleOperations, identity.RoleBUOwner:
					return nil
				default:
					return auth.ErrForbidden
				}
			},
		},
		{
			action:   "node:comment_read",
			resource: auth.Resource{Type: "business_unit", ID: "bu-alpha"},
			expect: func(role identity.Role) error {
				switch role {
				case identity.RoleSeller, identity.RoleBuilder, identity.RoleOperations, identity.RoleBUOwner, identity.RoleAuditor:
					return nil
				default:
					return auth.ErrForbidden
				}
			},
		},
		{
			action:   "node:comment_write",
			resource: auth.Resource{Type: "business_unit", ID: "bu-alpha"},
			expect: func(role identity.Role) error {
				switch role {
				case identity.RoleSeller, identity.RoleBuilder, identity.RoleOperations, identity.RoleBUOwner:
					return nil
				default:
					return auth.ErrForbidden
				}
			},
		},
	}

	for _, tc := range cases {
		for _, role := range allRoles {
			claims := map[string]any{
				"bu_ids":   []string{"bu-alpha"},
				"is_agent": role == identity.RoleAgent,
			}
			err := authorizer.Allow(ctx, auth.Identity{
				Subject: "usr-" + string(role),
				Roles:   []string{string(role)},
				Claims:  claims,
			}, tc.action, tc.resource)
			want := tc.expect(role)
			if !errors.Is(err, want) {
				t.Errorf("action=%s role=%s: got %v, want %v", tc.action, role, err, want)
			}
		}
	}

	// Multi-role vetoes: platform_admin + seller denied; auditor + seller denied on writes; agent with seller owner denied.
	vetoes := []struct {
		name   string
		action string
		roles  []string
		claims map[string]any
	}{
		{
			name:   "platform_admin + seller denied plan:read",
			action: "plan:read",
			roles:  []string{"platform_admin", "seller"},
			claims: map[string]any{"bu_ids": []string{"bu-alpha"}},
		},
		{
			name:   "auditor + seller denied plan:write",
			action: "plan:write",
			roles:  []string{"auditor", "seller"},
			claims: map[string]any{"bu_ids": []string{"bu-alpha"}},
		},
		{
			name:   "auditor + operations denied ops:feedback_write",
			action: "ops:feedback_write",
			roles:  []string{"auditor", "operations"},
			claims: map[string]any{"bu_ids": []string{"bu-alpha"}},
		},
		{
			name:   "agent with seller role denied plan:read",
			action: "plan:read",
			roles:  []string{"seller", "agent"},
			claims: map[string]any{"bu_ids": []string{"bu-alpha"}, "is_agent": true},
		},
		{
			name:   "cross-BU seller denied ops:feedback_read",
			action: "ops:feedback_read",
			roles:  []string{"seller"},
			claims: map[string]any{"bu_ids": []string{"bu-beta"}},
		},
		{
			name:   "platform_admin + seller denied node:comment_read",
			action: "node:comment_read",
			roles:  []string{"platform_admin", "seller"},
			claims: map[string]any{"bu_ids": []string{"bu-alpha"}},
		},
		{
			name:   "auditor + builder denied node:comment_write",
			action: "node:comment_write",
			roles:  []string{"auditor", "builder"},
			claims: map[string]any{"bu_ids": []string{"bu-alpha"}},
		},
		{
			name:   "agent with seller role denied node:comment_read",
			action: "node:comment_read",
			roles:  []string{"seller", "agent"},
			claims: map[string]any{"bu_ids": []string{"bu-alpha"}, "is_agent": true},
		},
	}

	for _, vc := range vetoes {
		err := authorizer.Allow(ctx, auth.Identity{
			Subject: "usr-veto",
			Roles:   vc.roles,
			Claims:  vc.claims,
		}, vc.action, auth.Resource{Type: "plan", ID: "bu-alpha"})
		if !errors.Is(err, auth.ErrForbidden) {
			t.Errorf("%s: got %v, want ErrForbidden", vc.name, err)
		}
	}
}
