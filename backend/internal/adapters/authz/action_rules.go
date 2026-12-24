package authz

import (
	"context"
	"slices"

	"github.com/slam0504/go-ddd-core/ports/auth"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// EvalContext provides parsed authorization inputs for declarative rule evaluation and custom checks.
type EvalContext struct {
	Caller   auth.Identity
	Action   string
	Resource auth.Resource
	Roles    []identity.Role
	IsAgent  bool
	Matrix   gate.PolicyMatrix
}

// ActionRule declaratively defines authorization policy for one action under default-deny enforcement.
type ActionRule struct {
	Action                           string
	AllowAgent                       bool
	AllowAgentFromMatrix             bool
	ForbiddenRoles                   []identity.Role
	ForbidAuditorWhenReadOnly        bool
	ForbidPlatformAdmin              bool
	AllowedRoles                     []identity.Role
	AllowPlatformAdminViaRoleOrOwner bool
	PlatformAdminAllowedGates        []gate.GateID
	AgentForbiddenGates              []gate.GateID
	UseGateMatrix                    bool
	BypassTargetBUCoverageRoles      []identity.Role
	RequireTargetBUCoverageRoles     []identity.Role
	CustomCheck                      func(ctx context.Context, eval EvalContext) error
}

var (
	businessPlaintextRoles = []identity.Role{
		identity.RoleSeller,
		identity.RoleBuilder,
		identity.RoleOperations,
		identity.RoleBUOwner,
		identity.RoleAuditor,
	}
	businessWriteRoles = []identity.Role{
		identity.RoleSeller,
		identity.RoleBuilder,
		identity.RoleOperations,
		identity.RoleBUOwner,
	}
)

var defaultActionRules = []ActionRule{
	{
		Action:                       "admin:disable_user",
		AllowAgent:                   false,
		ForbiddenRoles:               []identity.Role{identity.RoleAuditor},
		AllowedRoles:                 []identity.Role{identity.RolePlatformAdmin, identity.RoleBUOwner},
		BypassTargetBUCoverageRoles:  []identity.Role{identity.RolePlatformAdmin},
		RequireTargetBUCoverageRoles: []identity.Role{identity.RoleBUOwner},
	},
	{
		Action:              "decision:read",
		AllowAgent:          true,
		ForbidPlatformAdmin: true,
		AllowedRoles:        businessPlaintextRoles,
	},
	{
		Action:              "audit:read",
		AllowAgent:          false,
		ForbidPlatformAdmin: true,
		AllowedRoles:        businessPlaintextRoles,
	},
	{
		Action:                           "audit:verify_chain",
		AllowAgent:                       true,
		AllowedRoles:                     businessPlaintextRoles,
		AllowPlatformAdminViaRoleOrOwner: true,
	},
	{
		Action:                    "gate:read",
		AllowAgent:                true,
		PlatformAdminAllowedGates: []gate.GateID{gate.GateRoleGrant},
		AllowedRoles:              businessPlaintextRoles,
	},
	{
		Action:              "decision:write",
		AllowAgent:          true,
		ForbiddenRoles:      []identity.Role{identity.RoleAuditor},
		ForbidPlatformAdmin: true,
		AllowedRoles:        businessWriteRoles,
	},
	{
		Action:              "gate:open",
		AllowAgent:          true,
		ForbiddenRoles:      []identity.Role{identity.RoleAuditor},
		ForbidPlatformAdmin: true,
		AgentForbiddenGates: []gate.GateID{gate.GateRoleGrant, gate.GateDataErasure},
		AllowedRoles:        businessWriteRoles,
	},
	{
		Action:              "decision:confirm_low_risk",
		AllowAgent:          false,
		ForbiddenRoles:      []identity.Role{identity.RoleAuditor},
		ForbidPlatformAdmin: true,
		AllowedRoles:        []identity.Role{identity.RoleSeller},
	},
	{
		Action:                    "gate:decide",
		AllowAgentFromMatrix:      true,
		ForbidAuditorWhenReadOnly: true,
		UseGateMatrix:             true,
	},
}

// DefaultActionRules returns a copy of the default declarative ActionRule table.
func DefaultActionRules() []ActionRule {
	out := make([]ActionRule, len(defaultActionRules))
	for i, r := range defaultActionRules {
		out[i] = cloneActionRule(r)
	}
	return out
}

func cloneActionRule(r ActionRule) ActionRule {
	r.ForbiddenRoles = slices.Clone(r.ForbiddenRoles)
	r.AllowedRoles = slices.Clone(r.AllowedRoles)
	r.PlatformAdminAllowedGates = slices.Clone(r.PlatformAdminAllowedGates)
	r.AgentForbiddenGates = slices.Clone(r.AgentForbiddenGates)
	r.BypassTargetBUCoverageRoles = slices.Clone(r.BypassTargetBUCoverageRoles)
	r.RequireTargetBUCoverageRoles = slices.Clone(r.RequireTargetBUCoverageRoles)
	return r
}

func evaluateActionRule(ctx context.Context, rule ActionRule, eval EvalContext) error {
	if eval.IsAgent {
		if rule.AllowAgentFromMatrix {
			if !eval.Matrix.AgentCanApproveGate {
				return auth.ErrForbidden
			}
		} else if !rule.AllowAgent {
			return auth.ErrForbidden
		}
	}

	if hasAnyRole(eval.Roles, rule.ForbiddenRoles) {
		return auth.ErrForbidden
	}
	if rule.ForbidAuditorWhenReadOnly && eval.Matrix.AuditorReadOnly && slices.Contains(eval.Roles, identity.RoleAuditor) {
		return auth.ErrForbidden
	}

	isPlatformAdmin := hasPlatformAdminRole(eval.Roles, eval.Caller.Claims)
	if rule.ForbidPlatformAdmin && isPlatformAdmin {
		return auth.ErrForbidden
	}
	platformAdminGateAllowed := false
	if len(rule.PlatformAdminAllowedGates) > 0 && isPlatformAdmin {
		rawGateID, _ := eval.Caller.Claims["gate_id"].(string)
		gateID, err := gate.ParseGateID(rawGateID)
		if err != nil || !slices.Contains(rule.PlatformAdminAllowedGates, gateID) {
			return auth.ErrForbidden
		}
		platformAdminGateAllowed = true
	}

	if eval.IsAgent && len(rule.AgentForbiddenGates) > 0 {
		rawGateID, _ := eval.Caller.Claims["gate_id"].(string)
		if gateID, err := gate.ParseGateID(rawGateID); err == nil && slices.Contains(rule.AgentForbiddenGates, gateID) {
			return auth.ErrForbidden
		}
	}

	if !platformAdminGateAllowed {
		if rule.UseGateMatrix {
			if err := evaluateGateMatrixRule(eval); err != nil {
				return err
			}
		}

		if len(rule.AllowedRoles) > 0 || rule.AllowPlatformAdminViaRoleOrOwner {
			allowed := hasAnyRole(eval.Roles, rule.AllowedRoles) ||
				(rule.AllowPlatformAdminViaRoleOrOwner && isPlatformAdmin)
			if !allowed {
				return auth.ErrForbidden
			}
		}
	}

	if err := evaluateTargetBUCoverage(rule, eval); err != nil {
		return err
	}

	if rule.CustomCheck != nil {
		if err := rule.CustomCheck(ctx, eval); err != nil {
			return err
		}
	}
	return nil
}

func evaluateGateMatrixRule(eval EvalContext) error {
	rawGateID, _ := eval.Caller.Claims["gate_id"].(string)
	gateID, err := gate.ParseGateID(rawGateID)
	if err != nil {
		return auth.ErrForbidden
	}
	if slices.Contains(eval.Roles, identity.RolePlatformAdmin) &&
		gateID != gate.GateRoleGrant &&
		!eval.Matrix.PlatformAdminBusinessSignoff {
		return auth.ErrForbidden
	}
	matrixRule, ok := eval.Matrix.RuleFor(gateID)
	if !ok {
		return auth.ErrForbidden
	}
	if !hasAnyRole(eval.Roles, matrixRule.RequiredRoles) {
		return auth.ErrForbidden
	}
	return nil
}

func evaluateTargetBUCoverage(rule ActionRule, eval EvalContext) error {
	if len(rule.BypassTargetBUCoverageRoles) > 0 && hasAnyRole(eval.Roles, rule.BypassTargetBUCoverageRoles) {
		return nil
	}
	if len(rule.RequireTargetBUCoverageRoles) == 0 || !hasAnyRole(eval.Roles, rule.RequireTargetBUCoverageRoles) {
		return nil
	}
	rawTargetBUs, hasTargetBUs := eval.Caller.Claims["target_bu_ids"]
	if !hasTargetBUs {
		return auth.ErrForbidden
	}
	targetBUs := stringSliceFromValue(rawTargetBUs)
	if len(targetBUs) == 0 {
		return auth.ErrForbidden
	}
	actorBUs := stringSliceClaim(eval.Caller.Claims, "bu_ids")
	for _, bu := range targetBUs {
		if !slices.Contains(actorBUs, bu) {
			return auth.ErrForbidden
		}
	}
	return nil
}

func hasAnyRole(callerRoles, targetRoles []identity.Role) bool {
	for _, r := range targetRoles {
		if slices.Contains(callerRoles, r) {
			return true
		}
	}
	return false
}
