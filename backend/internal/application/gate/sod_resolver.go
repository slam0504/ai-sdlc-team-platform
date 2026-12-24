package gate

import (
	"context"
	"fmt"
	"slices"
	"strings"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// CheckRoleGrantOpenScope validates role_grant requested_bu_scopes format, gate BU membership,
// and caller BU coverage for non-platform_admin callers.
func CheckRoleGrantOpenScope(buID string, principal identity.Principal, bindings []gate.BindingEntry) error {
	if strings.TrimSpace(principal.UserID) == "" {
		return errorsx.New(errorsx.CodeForbidden, "authenticated principal is required for role_grant")
	}
	if principal.IsAgent {
		return errorsx.New(errorsx.CodeForbidden, "agents cannot open role_grant gates")
	}
	var rawScopes string
	var hasStringBinding bool
	for _, b := range bindings {
		if b.Key == "requested_bu_scopes" {
			if b.Kind != gate.BindingKindString {
				return nil
			}
			rawScopes = b.StringValue
			hasStringBinding = true
			break
		}
	}
	if !hasStringBinding {
		return nil
	}
	scopes, err := gate.ParseRequestedBUScopes(rawScopes)
	if err != nil {
		return err
	}
	if !slices.Contains(scopes, buID) {
		return ddd.NewRuleViolation("REQUESTED_BU_SCOPES_MUST_INCLUDE_GATE_BU", fmt.Sprintf("requested_bu_scopes must include gate bu_id %q", buID))
	}
	if !principal.HasRole(identity.RolePlatformAdmin) && !gate.CoversAllBUs(principal.BUIDs, scopes) {
		return errorsx.New(errorsx.CodeForbidden, "caller does not cover all requested_bu_scopes")
	}
	return nil
}

// ResolveAndCheckDecideAuth resolves the approver role and enforces BU scope coverage
// when approving role_grant as bu_owner (or without platform_admin role).
func ResolveAndCheckDecideAuth(
	principal identity.Principal,
	requestedRole string,
	gateID gate.GateID,
	requiredRoles []identity.Role,
	decisionStr string,
	bindings map[string]any,
) (identity.Role, error) {
	approverRole, err := resolveApproverRole(principal, requestedRole, gateID, requiredRoles)
	if err != nil {
		return "", err
	}
	if gateID == gate.GateRoleGrant &&
		gate.ApprovalDecision(strings.TrimSpace(decisionStr)) == gate.DecisionApprove &&
		(approverRole == identity.RoleBUOwner || !principal.HasRole(identity.RolePlatformAdmin)) {
		rawScopes, ok := bindings["requested_bu_scopes"].(string)
		if !ok {
			return "", errorsx.New(errorsx.CodeForbidden, "bu_owner does not cover all requested_bu_scopes")
		}
		scopes, err := gate.ParseRequestedBUScopes(rawScopes)
		if err != nil {
			return "", errorsx.New(errorsx.CodeForbidden, "bu_owner does not cover all requested_bu_scopes")
		}
		if !gate.CoversAllBUs(principal.BUIDs, scopes) {
			return "", errorsx.New(errorsx.CodeForbidden, "bu_owner does not cover all requested_bu_scopes")
		}
	}
	return approverRole, nil
}

func resolveApproverRole(p identity.Principal, requested string, gateID gate.GateID, requiredRoles []identity.Role) (identity.Role, error) {
	if gateID != gate.GateRoleGrant && p.HasRole(identity.RolePlatformAdmin) {
		return "", errorsx.New(errorsx.CodeForbidden, "platform_admin cannot decide business gates")
	}
	if strings.TrimSpace(requested) != "" {
		parsed, err := identity.ParseRole(requested)
		if err != nil {
			return "", err
		}
		if !p.HasRole(parsed) {
			return "", errorsx.New(errorsx.CodeForbidden, "principal does not hold role "+string(parsed))
		}
		if parsed == identity.RolePlatformAdmin && gateID != gate.GateRoleGrant {
			return "", errorsx.New(errorsx.CodeForbidden, "platform_admin cannot decide business gates")
		}
		if !slices.Contains(requiredRoles, parsed) {
			return "", errorsx.New(errorsx.CodeForbidden, "role "+string(parsed)+" is not allowed for gate "+string(gateID))
		}
		return parsed, nil
	}

	for _, r := range p.Roles {
		if r == identity.RolePlatformAdmin && gateID != gate.GateRoleGrant {
			continue
		}
		if slices.Contains(requiredRoles, r) {
			return r, nil
		}
	}
	return "", errorsx.New(errorsx.CodeForbidden, "principal holds no eligible role for gate "+string(gateID))
}

// ResolveExcludedAuthors collects deduplicated human user IDs that must be excluded from approving
// a Gate due to SoD (original proposer, last modifier within targetVersion, node owner, opener, or role_grant target).
func (s *Service) ResolveExcludedAuthors(
	ctx context.Context,
	buID string,
	targetType string,
	targetID string,
	targetVersion int64,
	storedAuthorID string,
) ([]string, error) {
	return s.targetResolver.ResolveExcludedAuthors(ctx, buID, targetType, targetID, targetVersion, storedAuthorID)
}
