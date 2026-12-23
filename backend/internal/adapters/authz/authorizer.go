package authz

import (
	"context"
	"slices"
	"strings"

	"github.com/slam0504/go-ddd-core/ports/auth"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// Authorizer implements go-ddd-core/ports/auth.Authorizer with default-deny policy enforcement.
type Authorizer struct {
	matrix gate.PolicyMatrix
}

// NewAuthorizer constructs an Authorizer from a PolicyMatrix.
func NewAuthorizer(matrix gate.PolicyMatrix) *Authorizer {
	return &Authorizer{matrix: matrix}
}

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

	switch action {
	case "admin:disable_user":
		if isAgent {
			return auth.ErrForbidden
		}
		if slices.Contains(roles, identity.RoleAuditor) {
			return auth.ErrForbidden
		}
		if slices.Contains(roles, identity.RolePlatformAdmin) {
			return nil
		}
		if slices.Contains(roles, identity.RoleBUOwner) {
			rawTargetBUs, hasTargetBUs := caller.Claims["target_bu_ids"]
			if !hasTargetBUs {
				return auth.ErrForbidden
			}
			targetBUs := stringSliceFromValue(rawTargetBUs)
			if len(targetBUs) == 0 {
				return auth.ErrForbidden
			}
			actorBUs := stringSliceClaim(caller.Claims, "bu_ids")
			for _, bu := range targetBUs {
				if !slices.Contains(actorBUs, bu) {
					return auth.ErrForbidden
				}
			}
			return nil
		}
		return auth.ErrForbidden

	case "decision:read":
		if hasPlatformAdminRole(roles, caller.Claims) {
			return auth.ErrForbidden
		}
		if canReadBusinessPlaintextRoles(roles) {
			return nil
		}
		return auth.ErrForbidden

	case "audit:read":
		if isAgent || hasPlatformAdminRole(roles, caller.Claims) {
			return auth.ErrForbidden
		}
		if canReadBusinessPlaintextRoles(roles) {
			return nil
		}
		return auth.ErrForbidden

	case "audit:verify_chain":
		if hasPlatformAdminRole(roles, caller.Claims) || canReadBusinessPlaintextRoles(roles) {
			return nil
		}
		return auth.ErrForbidden

	case "gate:read":
		if hasPlatformAdminRole(roles, caller.Claims) {
			rawGateID, _ := caller.Claims["gate_id"].(string)
			gateID, err := gate.ParseGateID(rawGateID)
			if err != nil || gateID != gate.GateRoleGrant {
				return auth.ErrForbidden
			}
			return nil
		}
		if canReadBusinessPlaintextRoles(roles) {
			return nil
		}
		return auth.ErrForbidden

	case "decision:write":
		if slices.Contains(roles, identity.RoleAuditor) {
			return auth.ErrForbidden
		}
		if hasPlatformAdminRole(roles, caller.Claims) {
			return auth.ErrForbidden
		}
		if hasBusinessWriteRole(roles) {
			return nil
		}
		return auth.ErrForbidden

	case "gate:open":
		if slices.Contains(roles, identity.RoleAuditor) {
			return auth.ErrForbidden
		}
		if hasPlatformAdminRole(roles, caller.Claims) {
			return auth.ErrForbidden
		}
		if isAgent {
			rawGateID, _ := caller.Claims["gate_id"].(string)
			if gateID, err := gate.ParseGateID(rawGateID); err == nil && (gateID == gate.GateRoleGrant || gateID == gate.GateDataErasure) {
				return auth.ErrForbidden
			}
		}
		if hasBusinessWriteRole(roles) {
			return nil
		}
		return auth.ErrForbidden

	case "decision:confirm_low_risk":
		if isAgent {
			return auth.ErrForbidden
		}
		if slices.Contains(roles, identity.RoleAuditor) || hasPlatformAdminRole(roles, caller.Claims) {
			return auth.ErrForbidden
		}
		if slices.Contains(roles, identity.RoleSeller) {
			return nil
		}
		return auth.ErrForbidden

	case "gate:decide":
		if isAgent && !a.matrix.AgentCanApproveGate {
			return auth.ErrForbidden
		}
		if slices.Contains(roles, identity.RoleAuditor) && a.matrix.AuditorReadOnly {
			return auth.ErrForbidden
		}
		rawGateID, _ := caller.Claims["gate_id"].(string)
		gateID, err := gate.ParseGateID(rawGateID)
		if err != nil {
			return auth.ErrForbidden
		}
		if slices.Contains(roles, identity.RolePlatformAdmin) && gateID != gate.GateRoleGrant && !a.matrix.PlatformAdminBusinessSignoff {
			return auth.ErrForbidden
		}
		rule, ok := a.matrix.RuleFor(gateID)
		if !ok {
			return auth.ErrForbidden
		}
		for _, r := range roles {
			if slices.Contains(rule.RequiredRoles, r) {
				return nil
			}
		}
		return auth.ErrForbidden

	default:
		// default_decision: deny
		return auth.ErrForbidden
	}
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

func canReadBusinessPlaintextRoles(roles []identity.Role) bool {
	for _, r := range roles {
		if r.CanApproveBusinessGate() || r == identity.RoleAuditor {
			return true
		}
	}
	return false
}

func hasBusinessWriteRole(roles []identity.Role) bool {
	for _, r := range roles {
		if r.CanApproveBusinessGate() {
			return true
		}
	}
	return false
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
