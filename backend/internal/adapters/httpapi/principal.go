package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// PrincipalResolver resolves the authenticated Principal for an inbound HTTP request.
type PrincipalResolver interface {
	ResolvePrincipal(r *http.Request) (identity.Principal, error)
}

type principalCtxKey int

const keyPrincipal principalCtxKey = iota

// WithPrincipal attaches a Principal to ctx.
func WithPrincipal(ctx context.Context, p identity.Principal) context.Context {
	return context.WithValue(ctx, keyPrincipal, p)
}

// PrincipalFromContext retrieves the Principal attached to ctx.
func PrincipalFromContext(ctx context.Context) (identity.Principal, bool) {
	p, ok := ctx.Value(keyPrincipal).(identity.Principal)
	return p, ok
}

// ContextPrincipalResolver reads identity.Principal from the request context.
type ContextPrincipalResolver struct{}

// ResolvePrincipal extracts identity.Principal from r.Context().
func (ContextPrincipalResolver) ResolvePrincipal(r *http.Request) (identity.Principal, error) {
	p, ok := PrincipalFromContext(r.Context())
	if !ok || p.UserID == "" {
		return identity.Principal{}, errorsx.New(errorsx.CodeUnauthorized, "authentication required")
	}
	return p, nil
}

func resolvePrincipalOrUnauthorized(resolver PrincipalResolver, r *http.Request, fallbackMsg string) (identity.Principal, error) {
	p, err := resolver.ResolvePrincipal(r)
	if err != nil {
		if errorsx.CodeOf(err) == errorsx.CodeUnknown {
			return identity.Principal{}, errorsx.Wrap(errorsx.CodeUnauthorized, fallbackMsg, err)
		}
		return identity.Principal{}, err
	}
	return p, nil
}

func resolvePrincipalAndCheckBU(resolver PrincipalResolver, r *http.Request, buID string) (identity.Principal, error) {
	p, err := resolvePrincipalOrUnauthorized(resolver, r, "authentication failed")
	if err != nil {
		return identity.Principal{}, err
	}
	if err := decision.ValidateBUID(buID); err != nil {
		return identity.Principal{}, errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	if !p.CanAccessBU(buID) {
		return identity.Principal{}, errorsx.New(errorsx.CodeForbidden, "access denied to business unit "+buID)
	}
	return p, nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func idempotencyPrincipalID(p identity.Principal) string {
	if p.IsAgent {
		return "agent:" + p.OwnerUserID + ":" + p.UserID
	}
	return p.UserID
}

func isPlatformAdminPrincipal(p identity.Principal) bool {
	return p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin)
}

func canReadBusinessPlaintext(p identity.Principal) bool {
	if isPlatformAdminPrincipal(p) {
		return false
	}
	if p.IsAgent && strings.TrimSpace(p.OwnerUserID) == "" {
		return false
	}
	return p.OwnerHasRole(identity.RoleSeller) ||
		p.OwnerHasRole(identity.RoleBuilder) ||
		p.OwnerHasRole(identity.RoleOperations) ||
		p.OwnerHasRole(identity.RoleBUOwner) ||
		p.OwnerHasRole(identity.RoleAuditor)
}

func canReadRawAuditEvents(p identity.Principal) bool {
	if p.IsAgent {
		return false
	}
	return canReadBusinessPlaintext(p)
}

func canVerifyAuditChain(p identity.Principal) bool {
	if p.IsAgent && strings.TrimSpace(p.OwnerUserID) == "" {
		return false
	}
	return p.OwnerHasRole(identity.RolePlatformAdmin) ||
		p.OwnerHasRole(identity.RoleAuditor) ||
		p.OwnerHasRole(identity.RoleSeller) ||
		p.OwnerHasRole(identity.RoleBuilder) ||
		p.OwnerHasRole(identity.RoleOperations) ||
		p.OwnerHasRole(identity.RoleBUOwner)
}

func canWriteDecision(p identity.Principal) bool {
	if p.HasRole(identity.RoleAuditor) || p.OwnerHasRole(identity.RoleAuditor) {
		return false
	}
	if isPlatformAdminPrincipal(p) {
		return false
	}
	if p.IsAgent && strings.TrimSpace(p.OwnerUserID) == "" {
		return false
	}
	return p.OwnerHasRole(identity.RoleSeller) ||
		p.OwnerHasRole(identity.RoleBuilder) ||
		p.OwnerHasRole(identity.RoleOperations) ||
		p.OwnerHasRole(identity.RoleBUOwner)
}

func actorFromPrincipal(p identity.Principal, requestedRole string) (identity.Actor, error) {
	if !p.IsAgent && len(p.Roles) == 0 {
		return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "principal has no assigned roles")
	}
	role := p.PrimaryRole()
	if strings.TrimSpace(requestedRole) != "" {
		parsed, err := identity.ParseRole(requestedRole)
		if err != nil {
			return identity.Actor{}, err
		}
		if !p.HasRole(parsed) {
			return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "principal does not hold role "+string(parsed))
		}
		role = parsed
	}
	via := p.Via
	if !via.IsValid() {
		via = identity.ViaWeb
	}
	return identity.NewActor(p.UserID, role, via, p.OwnerUserID)
}

func actorForAllowedRoles(p identity.Principal, requestedRole string, allowedHumanRoles []identity.Role, allowAgent bool) (identity.Actor, error) {
	if !p.IsAgent && len(p.Roles) == 0 {
		return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "principal has no assigned roles")
	}
	via := p.Via
	if !via.IsValid() {
		via = identity.ViaWeb
	}

	if p.IsAgent {
		if !allowAgent {
			return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "agent role is not allowed for this transition")
		}
		if strings.TrimSpace(requestedRole) != "" {
			parsed, err := identity.ParseRole(requestedRole)
			if err != nil {
				return identity.Actor{}, err
			}
			if parsed != identity.RoleAgent {
				return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "agent principal cannot assume role "+string(parsed))
			}
		}
		hasOwnerRole := false
		for _, r := range allowedHumanRoles {
			if p.OwnerHasRole(r) {
				hasOwnerRole = true
				break
			}
		}
		if !hasOwnerRole {
			return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "agent owner does not hold an allowed role for this transition")
		}
		return identity.NewActor(p.UserID, identity.RoleAgent, via, p.OwnerUserID)
	}

	if strings.TrimSpace(requestedRole) != "" {
		parsed, err := identity.ParseRole(requestedRole)
		if err != nil {
			return identity.Actor{}, err
		}
		if !p.HasRole(parsed) {
			return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "principal does not hold role "+string(parsed))
		}
		if !slices.Contains(allowedHumanRoles, parsed) {
			return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "role "+string(parsed)+" is not allowed for this transition")
		}
		return identity.NewActor(p.UserID, parsed, via, p.OwnerUserID)
	}

	for _, r := range p.Roles {
		if slices.Contains(allowedHumanRoles, r) {
			return identity.NewActor(p.UserID, r, via, p.OwnerUserID)
		}
	}
	return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "principal does not hold any allowed role for this transition")
}
