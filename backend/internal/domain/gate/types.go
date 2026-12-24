package gate

import (
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// GateDecisionID uniquely identifies a GateDecision aggregate.
type GateDecisionID string

// GateID enumerates the 8 canonical high-risk Gate IDs from policy/gate-signoff-matrix.yaml.
type GateID string

const (
	Gate1             GateID = "Gate1"
	Gate2             GateID = "Gate2"
	GateTCA           GateID = "TCA"
	Gate3             GateID = "Gate3"
	GatePromiseChange GateID = "promise_change"
	GateDropCustomer  GateID = "drop_paying_customer"
	GateDataErasure   GateID = "data_erasure"
	GateRoleGrant     GateID = "role_grant"
)

var validGateIDs = []GateID{
	Gate1, Gate2, GateTCA, Gate3,
	GatePromiseChange, GateDropCustomer, GateDataErasure, GateRoleGrant,
}

// ParseGateID validates and returns a canonical GateID.
func ParseGateID(raw string) (GateID, error) {
	id := GateID(strings.TrimSpace(raw))
	if !id.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_GATE_ID", "unsupported gate_id: "+raw)
	}
	return id, nil
}

// IsValid reports whether g is one of the 8 canonical Gate IDs.
func (g GateID) IsValid() bool {
	return slices.Contains(validGateIDs, g)
}

// State enumerates the 6 lowercase serialized Gate states from the blueprint SSOT.
type State string

const (
	StatePending    State = "pending"
	StateActive     State = "active"
	StateStale      State = "stale"
	StateSuperseded State = "superseded"
	StateRejected   State = "rejected"
	StateExpired    State = "expired"
)

// IsValid reports whether s is a canonical lowercase Gate state.
func (s State) IsValid() bool {
	switch s {
	case StatePending, StateActive, StateStale, StateSuperseded, StateRejected, StateExpired:
		return true
	default:
		return false
	}
}

// ApprovalDecision is either approve or reject.
type ApprovalDecision string

const (
	DecisionApprove ApprovalDecision = "approve"
	DecisionReject  ApprovalDecision = "reject"
)

// ApprovalRecord records a single human sign-off decision on a Gate.
type ApprovalRecord struct {
	ApproverUserID string
	ApproverRole   identity.Role
	Decision       ApprovalDecision
	MFAVerified    bool
	Note           string
	DecidedAt      time.Time
}

// BindingKind identifies the typed value kind of a Gate binding entry.
type BindingKind string

const (
	BindingKindString BindingKind = "string"
	BindingKindInt    BindingKind = "int"
)

// BindingEntry is a strongly-typed immutable resource binding attached to a Gate.
type BindingEntry struct {
	Key         string
	Kind        BindingKind
	StringValue string
	IntValue    int
}

// PolicyRule defines the authorization & SoD matrix for one GateID.
type PolicyRule struct {
	GateID               GateID
	Category             string
	DisplayName          string
	RequiredRoles        []identity.Role
	MandatoryRoles       []identity.Role
	RequiredBindings     []string
	BindingKinds         map[string]BindingKind
	AllowedTargetTypes   []string
	MinApprovers         int
	ForbidAuthorApproval bool
	Expiry               time.Duration
	BreakGlassAllowed    bool
}

// PolicyMatrix holds all 8 canonical gate rules loaded from policy/gate-signoff-matrix.yaml.
type PolicyMatrix struct {
	DefaultDecision              string
	AgentCanApproveGate          bool
	PlatformAdminBusinessSignoff bool
	AuditorReadOnly              bool
	Rules                        map[GateID]PolicyRule
}

// RuleFor returns the PolicyRule for gateID if defined.
func (m PolicyMatrix) RuleFor(gateID GateID) (PolicyRule, bool) {
	r, ok := m.Rules[gateID]
	return r, ok
}
