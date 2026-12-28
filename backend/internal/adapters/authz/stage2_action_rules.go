package authz

import "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"

var stage2ActionRules = []ActionRule{
	{
		Action:              "plan:read",
		AllowAgent:          false,
		ForbidPlatformAdmin: true,
		AllowedRoles:        businessPlaintextRoles,
	},
	{
		Action:              "plan:write",
		AllowAgent:          false,
		ForbiddenRoles:      []identity.Role{identity.RoleAuditor},
		ForbidPlatformAdmin: true,
		AllowedRoles:        businessWriteRoles,
	},
	{
		Action:              "ops:feedback_read",
		AllowAgent:          false,
		ForbidPlatformAdmin: true,
		AllowedRoles:        businessPlaintextRoles,
	},
	{
		Action:              "ops:feedback_write",
		AllowAgent:          false,
		ForbiddenRoles:      []identity.Role{identity.RoleAuditor},
		ForbidPlatformAdmin: true,
		AllowedRoles:        businessWriteRoles,
	},
	{
		Action:              "node:comment_read",
		AllowAgent:          false,
		ForbidPlatformAdmin: true,
		AllowedRoles:        businessPlaintextRoles,
	},
	{
		Action:              "node:comment_write",
		AllowAgent:          false,
		ForbiddenRoles:      []identity.Role{identity.RoleAuditor},
		ForbidPlatformAdmin: true,
		AllowedRoles:        businessWriteRoles,
	},
}

var planDelegationActionRules = []ActionRule{
	{
		Action:              "plan_delegation:read",
		AllowAgent:          false,
		ForbidPlatformAdmin: true,
		AllowedRoles:        businessPlaintextRoles,
	},
	{
		Action:              "plan_delegation:write",
		AllowAgent:          false,
		ForbiddenRoles:      []identity.Role{identity.RoleAuditor},
		ForbidPlatformAdmin: true,
		AllowedRoles:        businessWriteRoles,
	},
}

func init() {
	defaultActionRules = append(defaultActionRules, stage2ActionRules...)
	defaultActionRules = append(defaultActionRules, planDelegationActionRules...)
}

// Stage2ActionRules returns a cloned copy of the Stage 2 declarative ActionRules.
func Stage2ActionRules() []ActionRule {
	out := make([]ActionRule, len(stage2ActionRules))
	for i, r := range stage2ActionRules {
		out[i] = cloneActionRule(r)
	}
	return out
}

// PlanDelegationActionRules returns a cloned copy of the Plan delegation ActionRules.
func PlanDelegationActionRules() []ActionRule {
	out := make([]ActionRule, len(planDelegationActionRules))
	for i, r := range planDelegationActionRules {
		out[i] = cloneActionRule(r)
	}
	return out
}
