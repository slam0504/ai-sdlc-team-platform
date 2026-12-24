package decision

import (
	"slices"
	"strings"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// TransitionAction names a canonical low-risk lifecycle transition operation.
const (
	ActionConfirmLowRisk       = "confirm_low_risk"
	ActionKeep                 = "keep"
	ActionUpdate               = "update"
	ActionDrop                 = "drop"
	ActionMarkStale            = "mark_stale"
	ActionMarkLikelyOverturned = "mark_likely_overturned"
)

// TransitionRule declaratively describes one (Action, FromState) -> TargetState transition and its guards.
type TransitionRule struct {
	Action                  string
	FromState               LifecycleState
	TargetState             LifecycleState
	AllowedRoles            []identity.Role
	AllowAgent              bool
	RequireLowRisk          bool
	ForbidPayingCustomers   bool
	RequireNote             bool
	InvalidFromStateMessage string
	PayingCustomerMessage   string
	HighRiskErrorMessage    string
	RoleErrorMessage        string
	NoteErrorCode           string
	NoteErrorMessage        string
}

// AllowsRole reports whether actorRole is permitted by this TransitionRule.
func (r TransitionRule) AllowsRole(actorRole identity.Role) bool {
	if actorRole == identity.RoleAgent {
		return r.AllowAgent
	}
	return slices.Contains(r.AllowedRoles, actorRole)
}

var declarativeTransitionRules = []TransitionRule{
	{
		Action:                  ActionConfirmLowRisk,
		FromState:               StateProposed,
		TargetState:             StateActive,
		AllowedRoles:            []identity.Role{identity.RoleSeller},
		AllowAgent:              false,
		RequireLowRisk:          true,
		RequireNote:             true,
		InvalidFromStateMessage: "only Proposed nodes can be confirmed via low-risk confirm",
		HighRiskErrorMessage:    "high-risk nodes cannot use low-risk confirmation",
		RoleErrorMessage:        "only seller can confirm a low-risk Proposed node",
		NoteErrorCode:           "CONFIRMATION_NOTE_REQUIRED",
		NoteErrorMessage:        "confirmation_note is required",
	},
	{
		Action:                  ActionKeep,
		FromState:               StateStale,
		TargetState:             StateActive,
		AllowedRoles:            []identity.Role{identity.RoleBuilder, identity.RoleSeller},
		AllowAgent:              false,
		RequireLowRisk:          true,
		RequireNote:             true,
		InvalidFromStateMessage: "low-risk transition to Active requires Stale or LikelyOverturned source state",
		HighRiskErrorMessage:    "high-risk nodes require gate sign-off to activate",
		RoleErrorMessage:        "only builder or seller can keep a Stale low-risk node Active",
		NoteErrorCode:           "CONFIRMATION_NOTE_REQUIRED",
		NoteErrorMessage:        "confirmation_note is required",
	},
	{
		Action:                  ActionKeep,
		FromState:               StateLikelyOverturned,
		TargetState:             StateActive,
		AllowedRoles:            []identity.Role{identity.RoleSeller, identity.RoleBUOwner},
		AllowAgent:              false,
		RequireLowRisk:          true,
		RequireNote:             true,
		InvalidFromStateMessage: "low-risk transition to Active requires Stale or LikelyOverturned source state",
		HighRiskErrorMessage:    "high-risk nodes require gate sign-off to activate",
		RoleErrorMessage:        "only seller or bu_owner can keep a LikelyOverturned node Active",
		NoteErrorCode:           "CONFIRMATION_NOTE_REQUIRED",
		NoteErrorMessage:        "confirmation_note is required",
	},
	{
		Action:                  ActionUpdate,
		FromState:               StateStale,
		TargetState:             StateSuperseded,
		AllowedRoles:            []identity.Role{identity.RoleBuilder, identity.RoleSeller},
		AllowAgent:              false,
		RequireLowRisk:          true,
		RequireNote:             true,
		InvalidFromStateMessage: "low-risk supersede requires Stale source state",
		HighRiskErrorMessage:    "high-risk nodes require gate sign-off to supersede",
		RoleErrorMessage:        "only builder or seller can supersede a Stale low-risk node",
		NoteErrorCode:           "CONFIRMATION_NOTE_REQUIRED",
		NoteErrorMessage:        "confirmation_note is required",
	},
	{
		Action:                  ActionDrop,
		FromState:               StateStale,
		TargetState:             StateDropped,
		AllowedRoles:            []identity.Role{identity.RoleBuilder, identity.RoleSeller},
		AllowAgent:              false,
		RequireLowRisk:          true,
		ForbidPayingCustomers:   true,
		RequireNote:             true,
		InvalidFromStateMessage: "low-risk drop requires Stale or LikelyOverturned source state",
		PayingCustomerMessage:   "nodes with active paying customers require drop_paying_customer gate",
		HighRiskErrorMessage:    "high-risk nodes require gate sign-off to drop",
		RoleErrorMessage:        "only builder or seller can drop a low-risk node",
		NoteErrorCode:           "CONFIRMATION_NOTE_REQUIRED",
		NoteErrorMessage:        "confirmation_note is required",
	},
	{
		Action:                  ActionDrop,
		FromState:               StateLikelyOverturned,
		TargetState:             StateDropped,
		AllowedRoles:            []identity.Role{identity.RoleBuilder, identity.RoleSeller},
		AllowAgent:              false,
		RequireLowRisk:          true,
		ForbidPayingCustomers:   true,
		RequireNote:             true,
		InvalidFromStateMessage: "low-risk drop requires Stale or LikelyOverturned source state",
		PayingCustomerMessage:   "nodes with active paying customers require drop_paying_customer gate",
		HighRiskErrorMessage:    "high-risk nodes require gate sign-off to drop",
		RoleErrorMessage:        "only builder or seller can drop a low-risk node",
		NoteErrorCode:           "CONFIRMATION_NOTE_REQUIRED",
		NoteErrorMessage:        "confirmation_note is required",
	},
	{
		Action:                  ActionMarkStale,
		FromState:               StateActive,
		TargetState:             StateStale,
		AllowedRoles:            []identity.Role{identity.RoleBuilder, identity.RoleOperations},
		AllowAgent:              true,
		RequireLowRisk:          false,
		RequireNote:             true,
		InvalidFromStateMessage: "only Active nodes can be marked Stale",
		RoleErrorMessage:        "role cannot mark node as Stale",
		NoteErrorCode:           "STALE_REASON_REQUIRED",
		NoteErrorMessage:        "stale reason is required",
	},
	{
		Action:                  ActionMarkLikelyOverturned,
		FromState:               StateActive,
		TargetState:             StateLikelyOverturned,
		AllowedRoles:            []identity.Role{identity.RoleSeller, identity.RoleOperations},
		AllowAgent:              true,
		RequireLowRisk:          false,
		RequireNote:             true,
		InvalidFromStateMessage: "only Active nodes can be marked LikelyOverturned",
		RoleErrorMessage:        "role cannot mark node as LikelyOverturned",
		NoteErrorCode:           "CONFIRMATION_NOTE_REQUIRED",
		NoteErrorMessage:        "confirmation_note is required",
	},
}

var lowRiskActionByTarget = map[LifecycleState]string{
	StateActive:           ActionKeep,
	StateSuperseded:       ActionUpdate,
	StateDropped:          ActionDrop,
	StateStale:            ActionMarkStale,
	StateLikelyOverturned: ActionMarkLikelyOverturned,
}

func cloneTransitionRule(r TransitionRule) TransitionRule {
	r.AllowedRoles = slices.Clone(r.AllowedRoles)
	return r
}

// AllTransitionRules returns a copy of all declarative low-risk transition rules.
func AllTransitionRules() []TransitionRule {
	out := make([]TransitionRule, len(declarativeTransitionRules))
	for i, r := range declarativeTransitionRules {
		out[i] = cloneTransitionRule(r)
	}
	return out
}

// DefaultActionForLowRiskTarget maps a target LifecycleState in TransitionLowRisk to its canonical action name.
func DefaultActionForLowRiskTarget(target LifecycleState) (string, bool) {
	act, ok := lowRiskActionByTarget[target]
	return act, ok
}

// DefaultTargetForLowRiskAction returns the target LifecycleState for a TransitionLowRisk action.
func DefaultTargetForLowRiskAction(action string) (LifecycleState, bool) {
	if action == ActionConfirmLowRisk {
		return "", false
	}
	for _, r := range declarativeTransitionRules {
		if r.Action == action {
			return r.TargetState, true
		}
	}
	return "", false
}

// AllowedFromStatesForLowRiskAction returns the allowed source LifecycleStates for a TransitionLowRisk action.
func AllowedFromStatesForLowRiskAction(action string) []LifecycleState {
	if action == ActionConfirmLowRisk {
		return nil
	}
	var out []LifecycleState
	for _, r := range declarativeTransitionRules {
		if r.Action == action && !slices.Contains(out, r.FromState) {
			out = append(out, r.FromState)
		}
	}
	return out
}

// LookupLowRiskActionRule returns the TransitionRule for a TransitionLowRisk (action, fromState) pair.
func LookupLowRiskActionRule(action string, fromState LifecycleState) (TransitionRule, bool) {
	if action == ActionConfirmLowRisk {
		return TransitionRule{}, false
	}
	return lookupRuleByActionAndState(action, fromState)
}

func lookupRuleByActionAndState(action string, fromState LifecycleState) (TransitionRule, bool) {
	for _, r := range declarativeTransitionRules {
		if r.Action == action && r.FromState == fromState {
			return cloneTransitionRule(r), true
		}
	}
	return TransitionRule{}, false
}

func actionDefaults(action string) (TransitionRule, bool) {
	for _, r := range declarativeTransitionRules {
		if r.Action == action {
			return r, true
		}
	}
	return TransitionRule{}, false
}

func validateActionTransition(
	action string,
	fromState LifecycleState,
	riskTier RiskTier,
	activePayingCustomers int,
	actorRole identity.Role,
	note string,
) (TransitionRule, string, error) {
	defaults, hasAction := actionDefaults(action)
	if !hasAction {
		return TransitionRule{}, "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "unsupported transition action: "+action)
	}
	if action != ActionConfirmLowRisk {
		if defaults.ForbidPayingCustomers && activePayingCustomers > 0 {
			return TransitionRule{}, "", ddd.NewRuleViolation("PAYING_CUSTOMER_DROP_REQUIRES_GATE", defaults.PayingCustomerMessage)
		}
		if defaults.RequireLowRisk && riskTier != RiskLow {
			return TransitionRule{}, "", ddd.NewRuleViolation("HIGH_RISK_REQUIRES_GATE", defaults.HighRiskErrorMessage)
		}
	}

	rule, ok := lookupRuleByActionAndState(action, fromState)
	if !ok {
		return TransitionRule{}, "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", defaults.InvalidFromStateMessage)
	}
	if action == ActionConfirmLowRisk && rule.RequireLowRisk && riskTier != RiskLow {
		return TransitionRule{}, "", ddd.NewRuleViolation("HIGH_RISK_REQUIRES_GATE", rule.HighRiskErrorMessage)
	}
	if !rule.AllowsRole(actorRole) {
		return TransitionRule{}, "", ddd.NewRuleViolation("ROLE_NOT_ALLOWED", rule.RoleErrorMessage)
	}
	trimmedNote := strings.TrimSpace(note)
	if rule.RequireNote && trimmedNote == "" {
		return TransitionRule{}, "", ddd.NewRuleViolation(rule.NoteErrorCode, rule.NoteErrorMessage)
	}
	return rule, trimmedNote, nil
}
