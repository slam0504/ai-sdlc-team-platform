package collab

import (
	"slices"
	"strings"
	"unicode/utf8"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

const maxQuestionRunes = 4000

// NewACLScope builds an ACLScope value object from an authenticated Principal and optional requested BU IDs.
// It enforces fail-closed isolation for platform_admin, unbound agents, non-business roles,
// empty BU/group sets, and any requested BU outside the caller's permitted BUs.
func NewACLScope(p identity.Principal, requestedBUIDs []string) (ACLScope, error) {
	userID := strings.TrimSpace(p.UserID)
	if userID == "" {
		return ACLScope{}, ddd.NewRuleViolation("USER_ID_REQUIRED", "principal user_id is required")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return ACLScope{}, ddd.NewRuleViolation("PLATFORM_ADMIN_FORBIDDEN", "platform_admin cannot query business knowledge")
	}
	if p.IsAgent && strings.TrimSpace(p.OwnerUserID) == "" {
		return ACLScope{}, ddd.NewRuleViolation("AGENT_OWNER_REQUIRED", "agent principal must be bound to an owner_user_id")
	}
	if !hasReadableBusinessRole(p) {
		return ACLScope{}, ddd.NewRuleViolation("ROLE_FORBIDDEN", "principal does not hold a readable business role")
	}

	permittedBUs := exactUniqueSorted(p.BUIDs)
	permittedGroups := exactUniqueSorted(p.Groups)
	if len(permittedBUs) == 0 || len(permittedGroups) == 0 {
		return ACLScope{}, ddd.NewRuleViolation("EMPTY_ACL_SCOPE", "principal must have at least one permitted BU and group")
	}

	if len(requestedBUIDs) == 0 {
		return ACLScope{
			UserID:          userID,
			PermittedBUIDs:  permittedBUs,
			PermittedGroups: permittedGroups,
			RequestedBUIDs:  []string{},
		}, nil
	}

	cleanRequested := make([]string, 0, len(requestedBUIDs))
	for _, raw := range requestedBUIDs {
		bu := strings.TrimSpace(raw)
		if bu == "" {
			return ACLScope{}, ddd.NewRuleViolation("INVALID_REQUESTED_BU", "requested bu_id must not be empty")
		}
		if !slices.Contains(permittedBUs, bu) || !p.CanAccessBU(bu) {
			return ACLScope{}, ddd.NewRuleViolation("REQUESTED_BU_FORBIDDEN", "requested bu_id is outside permitted scope: "+bu)
		}
		if !slices.Contains(cleanRequested, bu) {
			cleanRequested = append(cleanRequested, bu)
		}
	}
	slices.Sort(cleanRequested)

	return ACLScope{
		UserID:          userID,
		PermittedBUIDs:  cleanRequested,
		PermittedGroups: permittedGroups,
		RequestedBUIDs:  slices.Clone(cleanRequested),
	}, nil
}

// ValidateQuestion validates and normalizes a user question for the Shared Collaborative AI Gateway.
func ValidateQuestion(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ddd.NewRuleViolation("QUESTION_REQUIRED", "question is required")
	}
	if utf8.RuneCountInString(trimmed) > maxQuestionRunes {
		return "", ddd.NewRuleViolation("QUESTION_TOO_LONG", "question must not exceed 4000 characters")
	}
	return trimmed, nil
}

// ChunkAllowedByScope enforces defense-in-depth ACL checks on retrieved knowledge chunks.
func ChunkAllowedByScope(chunk KnowledgeChunk, scope ACLScope) bool {
	if chunk.BUID == "" || chunk.VisibilityGroup == "" {
		return false
	}
	if strings.TrimSpace(chunk.BUID) != chunk.BUID || strings.TrimSpace(chunk.VisibilityGroup) != chunk.VisibilityGroup {
		return false
	}
	if !slices.Contains(scope.PermittedBUIDs, chunk.BUID) {
		return false
	}
	if len(scope.RequestedBUIDs) > 0 && !slices.Contains(scope.RequestedBUIDs, chunk.BUID) {
		return false
	}
	return slices.Contains(scope.PermittedGroups, chunk.VisibilityGroup)
}

// HasReadableBusinessRole reports whether roles includes at least one business or auditor role.
func HasReadableBusinessRole(roles []identity.Role) bool {
	return slices.Contains(roles, identity.RoleSeller) ||
		slices.Contains(roles, identity.RoleBuilder) ||
		slices.Contains(roles, identity.RoleOperations) ||
		slices.Contains(roles, identity.RoleBUOwner) ||
		slices.Contains(roles, identity.RoleAuditor)
}

func hasReadableBusinessRole(p identity.Principal) bool {
	return HasReadableBusinessRole(p.Roles)
}

func exactUniqueSorted(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, v := range items {
		if v == "" || strings.TrimSpace(v) != v {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}
