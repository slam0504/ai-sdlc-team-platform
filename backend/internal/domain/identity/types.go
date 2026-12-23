package identity

import (
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
)

// Role enumerates the 7 canonical platform roles from the blueprint SSOT.
type Role string

const (
	RoleSeller        Role = "seller"
	RoleBuilder       Role = "builder"
	RoleOperations    Role = "operations"
	RoleBUOwner       Role = "bu_owner"
	RoleAuditor       Role = "auditor"
	RolePlatformAdmin Role = "platform_admin"
	RoleAgent         Role = "agent"
)

var validRoles = []Role{
	RoleSeller,
	RoleBuilder,
	RoleOperations,
	RoleBUOwner,
	RoleAuditor,
	RolePlatformAdmin,
	RoleAgent,
}

// ParseRole validates and returns a canonical Role.
func ParseRole(raw string) (Role, error) {
	r := Role(strings.TrimSpace(raw))
	if !r.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_ROLE", "unsupported role: "+raw)
	}
	return r, nil
}

// IsValid reports whether r is one of the 7 canonical roles.
func (r Role) IsValid() bool {
	return slices.Contains(validRoles, r)
}

// CanApproveBusinessGate reports whether the role is ever eligible to approve
// a business gate (excludes agent, read-only auditor, and platform_admin).
func (r Role) CanApproveBusinessGate() bool {
	switch r {
	case RoleSeller, RoleBuilder, RoleOperations, RoleBUOwner:
		return true
	default:
		return false
	}
}

// ActorVia enumerates the 3 canonical transport channels for event actors.
type ActorVia string

const (
	ViaWeb        ActorVia = "web"
	ViaMCP        ActorVia = "mcp"
	ViaMeetIngest ActorVia = "meet_ingest"
)

// IsValid reports whether v is a canonical ActorVia value.
func (v ActorVia) IsValid() bool {
	switch v {
	case ViaWeb, ViaMCP, ViaMeetIngest:
		return true
	default:
		return false
	}
}

// Actor identifies who caused a domain event.
// Invariant: when Role == RoleAgent, OwnerUserID MUST be non-empty.
type Actor struct {
	UserID      string
	Role        Role
	Via         ActorVia
	OwnerUserID string
}

// NewActor validates and constructs an Actor value object.
func NewActor(userID string, role Role, via ActorVia, ownerUserID string) (Actor, error) {
	userID = strings.TrimSpace(userID)
	ownerUserID = strings.TrimSpace(ownerUserID)
	if userID == "" {
		return Actor{}, ddd.NewRuleViolation("ACTOR_USER_ID_REQUIRED", "actor user_id is required")
	}
	if !role.IsValid() {
		return Actor{}, ddd.NewRuleViolation("INVALID_ROLE", "invalid actor role")
	}
	if !via.IsValid() {
		return Actor{}, ddd.NewRuleViolation("INVALID_ACTOR_VIA", "invalid actor via channel")
	}
	if role == RoleAgent && ownerUserID == "" {
		return Actor{}, ddd.NewRuleViolation("AGENT_OWNER_REQUIRED", "agent actor must carry owner_user_id")
	}
	return Actor{
		UserID:      userID,
		Role:        role,
		Via:         via,
		OwnerUserID: ownerUserID,
	}, nil
}

// DirectoryUser represents an employee entry resolved from the swappable DirectoryStore.
type DirectoryUser struct {
	UserID          string
	Email           string
	DisplayName     string
	Roles           []Role
	BUIDs           []string
	Groups          []string
	Disabled        bool
	RevocationEpoch int64
}

// HasRole reports whether the user holds the specified role.
func (u DirectoryUser) HasRole(role Role) bool {
	return slices.Contains(u.Roles, role)
}

// CanAccessBU reports whether the user is permitted to access buID.
func (u DirectoryUser) CanAccessBU(buID string) bool {
	return slices.Contains(u.BUIDs, buID)
}

// HasGroup reports whether the user belongs to groupID.
func (u DirectoryUser) HasGroup(groupID string) bool {
	return slices.Contains(u.Groups, groupID)
}

// Principal is the authenticated human or agent identity for a request.
type Principal struct {
	UserID          string
	Email           string
	DisplayName     string
	Roles           []Role
	BUIDs           []string
	Groups          []string
	IsAgent         bool
	OwnerUserID     string
	Via             ActorVia
	TokenID         string
	Scopes          []string
	RevocationEpoch int64
	MFAVerified     bool
}

// EffectiveOwnerID returns OwnerUserID for an agent principal, or UserID for a human principal.
func (p Principal) EffectiveOwnerID() string {
	if p.IsAgent && p.OwnerUserID != "" {
		return p.OwnerUserID
	}
	return p.UserID
}

// PrimaryRole returns the primary effective role for event attribution.
func (p Principal) PrimaryRole() Role {
	if p.IsAgent {
		return RoleAgent
	}
	if len(p.Roles) > 0 {
		return p.Roles[0]
	}
	return ""
}

// HasRole reports whether the principal holds role (agents never hold human approval roles).
func (p Principal) HasRole(role Role) bool {
	if p.IsAgent {
		return role == RoleAgent
	}
	return slices.Contains(p.Roles, role)
}

// OwnerHasRole reports whether the underlying human (or agent's owner) holds role.
func (p Principal) OwnerHasRole(role Role) bool {
	return slices.Contains(p.Roles, role)
}

// CanAccessBU reports whether the principal has access to buID.
func (p Principal) CanAccessBU(buID string) bool {
	return slices.Contains(p.BUIDs, buID)
}

// AgentTokenMeta describes a persisted personal Agent Auth Token (never contains plaintext secret).
type AgentTokenMeta struct {
	TokenID     string
	OwnerUserID string
	Name        string
	Scopes      []string
	RevokedAt   *time.Time
	ExpiresAt   time.Time
	CreatedAt   time.Time
}

// IsActive reports whether the token is neither revoked nor expired at now.
func (t AgentTokenMeta) IsActive(now time.Time) bool {
	if t.RevokedAt != nil {
		return false
	}
	return now.Before(t.ExpiresAt)
}
