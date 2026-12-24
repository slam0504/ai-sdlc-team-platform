package authz

import (
	"context"
	"slices"
	"strings"

	"github.com/slam0504/go-ddd-core/ports/auth"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// Authorizer implements go-ddd-core/ports/auth.Authorizer with default-deny declarative ActionRules.
type Authorizer struct {
	matrix gate.PolicyMatrix
	rules  map[string]ActionRule
}

// NewAuthorizer constructs an Authorizer from a PolicyMatrix using DefaultActionRules.
func NewAuthorizer(matrix gate.PolicyMatrix) *Authorizer {
	return NewAuthorizerWithRules(matrix, DefaultActionRules())
}

// NewAuthorizerWithRules constructs an Authorizer with a custom declarative ActionRule table.
func NewAuthorizerWithRules(matrix gate.PolicyMatrix, rules []ActionRule) *Authorizer {
	ruleMap := make(map[string]ActionRule, len(rules))
	for _, r := range rules {
		if strings.TrimSpace(r.Action) == "" {
			continue
		}
		ruleMap[r.Action] = cloneActionRule(r)
	}
	return &Authorizer{
		matrix: matrix,
		rules:  ruleMap,
	}
}

// Allow enforces default-deny authorization using the declarative ActionRule table.
func (a *Authorizer) Allow(ctx context.Context, caller auth.Identity, action string, resource auth.Resource) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(caller.Subject) == "" || strings.TrimSpace(action) == "" || strings.TrimSpace(resource.Type) == "" {
		return auth.ErrInvalidAuthorizationRequest
	}
	if disabled, _ := caller.Claims["disabled"].(bool); disabled {
		return auth.ErrForbidden
	}

	isAgentClaim, _ := caller.Claims["is_agent"].(bool)
	roles := parseIdentityRoles(caller.Roles)
	if len(roles) == 0 {
		return auth.ErrForbidden
	}
	isAgent := isAgentClaim || slices.Contains(roles, identity.RoleAgent)

	if strings.HasPrefix(resource.ID, "bu-") {
		buIDs := stringSliceClaim(caller.Claims, "bu_ids")
		if !slices.Contains(buIDs, resource.ID) {
			return auth.ErrForbidden
		}
	}

	rule, ok := a.rules[action]
	if !ok {
		// default_decision: deny
		return auth.ErrForbidden
	}

	return evaluateActionRule(ctx, rule, EvalContext{
		Caller:   caller,
		Action:   action,
		Resource: resource,
		Roles:    roles,
		IsAgent:  isAgent,
		Matrix:   a.matrix,
	})
}

// IdentityFromPrincipal adapts a domain Principal into a ports/auth.Identity.
func IdentityFromPrincipal(p identity.Principal, extra map[string]any) auth.Identity {
	roles := make([]string, 0, len(p.Roles))
	for _, r := range p.Roles {
		roles = append(roles, string(r))
	}
	claims := map[string]any{
		"is_agent":      p.IsAgent,
		"owner_user_id": p.OwnerUserID,
		"bu_ids":        p.BUIDs,
		"groups":        p.Groups,
	}
	for k, v := range extra {
		claims[k] = v
	}
	return auth.Identity{
		Subject: p.UserID,
		Roles:   roles,
		Claims:  claims,
	}
}

func parseIdentityRoles(raw []string) []identity.Role {
	out := make([]identity.Role, 0, len(raw))
	for _, s := range raw {
		if r, err := identity.ParseRole(s); err == nil {
			out = append(out, r)
		}
	}
	return out
}

func hasPlatformAdminRole(roles []identity.Role, claims map[string]any) bool {
	if slices.Contains(roles, identity.RolePlatformAdmin) {
		return true
	}
	ownerRoles := parseIdentityRoles(stringSliceClaim(claims, "owner_roles"))
	return slices.Contains(ownerRoles, identity.RolePlatformAdmin)
}

func stringSliceClaim(claims map[string]any, key string) []string {
	if claims == nil {
		return nil
	}
	v, ok := claims[key]
	if !ok {
		return nil
	}
	return stringSliceFromValue(v)
}

func stringSliceFromValue(v any) []string {
	switch s := v.(type) {
	case []string:
		return s
	case []any:
		out := make([]string, 0, len(s))
		for _, item := range s {
			if str, ok := item.(string); ok {
				out = append(out, str)
			}
		}
		return out
	default:
		return nil
	}
}

var _ auth.Authorizer = (*Authorizer)(nil)
