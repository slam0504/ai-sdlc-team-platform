package agentbridge

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

func ensureProfileReadablePrincipal(p identity.Principal) error {
	if strings.TrimSpace(p.UserID) == "" {
		return errorsx.New(errorsx.CodeUnauthorized, "authentication required")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return errorsx.New(errorsx.CodeForbidden, "platform_admin cannot access business agent profile")
	}
	if p.IsAgent {
		if strings.TrimSpace(p.OwnerUserID) == "" {
			return errorsx.New(errorsx.CodeForbidden, "unbound agent cannot access profile")
		}
		if !hasExactScope(p.Scopes, scopeMCPRead) {
			return errorsx.New(errorsx.CodeForbidden, "agent token lacks required mcp:read scope")
		}
	}
	return nil
}

func ensureBusinessReadablePrincipal(p identity.Principal) error {
	if err := ensureProfileReadablePrincipal(p); err != nil {
		return err
	}
	if !collab.HasReadableBusinessRole(p.Roles) {
		return errorsx.New(errorsx.CodeForbidden, "principal holds no readable business role")
	}
	return nil
}

func exactValidBUIDs(items []string) []string {
	out := make([]string, 0, len(items))
	for _, v := range items {
		if v == "" || strings.TrimSpace(v) != v {
			continue
		}
		if decision.ValidateBUID(v) != nil {
			continue
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func checkExactBUAccess(p identity.Principal, buID string) error {
	if buID == "" || strings.TrimSpace(buID) != buID {
		return errorsx.New(errorsx.CodeInvalidArgument, "invalid bu_id")
	}
	if err := decision.ValidateBUID(buID); err != nil {
		return errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	for _, permitted := range p.BUIDs {
		if permitted != "" && strings.TrimSpace(permitted) == permitted && permitted == buID {
			return nil
		}
	}
	return errorsx.New(errorsx.CodeForbidden, "access denied to business unit "+buID)
}

func checkNodeGroupACL(p identity.Principal, bu auditstore.BusinessUnitView, node auditstore.DecisionNodeView) error {
	effGroup := node.VisibilityGroup
	if effGroup == "" {
		effGroup = bu.VisibilityGroup
	}
	if effGroup == "" || strings.TrimSpace(effGroup) != effGroup {
		return errorsx.New(errorsx.CodeForbidden, "node visibility_group is missing or invalid")
	}
	for _, g := range p.Groups {
		if g != "" && strings.TrimSpace(g) == g && g == effGroup {
			return nil
		}
	}
	return errorsx.New(errorsx.CodeForbidden, "access denied by visibility group ACL")
}

func (s *Service) ensureNodeGroupPermitted(ctx context.Context, principal identity.Principal, buID string, nodeID decision.NodeID) error {
	bu, err := s.decisions.GetBusinessUnit(ctx, buID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
		}
		return err
	}
	node, err := s.decisions.GetNode(ctx, buID, nodeID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return nil
		}
		return err
	}
	return checkNodeGroupACL(principal, bu, node)
}

func (s *Service) precheckTaskRunNodeGroupACL(ctx context.Context, principal identity.Principal, buID, taskRunID, targetNodeID string) error {
	startedSnap, foundStarted, err := s.taskRuns.FindStartedTaskRun(ctx, taskRunID)
	if err != nil {
		return err
	}
	if !foundStarted {
		probeNodeID := strings.TrimSpace(targetNodeID)
		if probeNodeID == "" && strings.HasPrefix(taskRunID, "node-") {
			probeNodeID = taskRunID
		}
		if parsedProbe, parseErr := decision.ParseNodeID(probeNodeID); parseErr == nil {
			return s.ensureNodeGroupPermitted(ctx, principal, buID, parsedProbe)
		}
		return nil
	}
	if startedSnap.BUID != buID {
		return errorsx.New(errorsx.CodeForbidden, "task_run belongs to another business unit")
	}
	nodeID, err := decision.ParseNodeID(startedSnap.NodeID)
	if err != nil {
		return err
	}
	return s.ensureNodeGroupPermitted(ctx, principal, buID, nodeID)
}

func authorizeMCPTool(p identity.Principal, toolName, buID string) error {
	if strings.TrimSpace(p.UserID) == "" || !p.IsAgent || strings.TrimSpace(p.OwnerUserID) == "" || p.Via != identity.ViaMCP {
		return errorsx.New(errorsx.CodeUnauthorized, "valid MCP PAT agent principal is required")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return errorsx.New(errorsx.CodeForbidden, "platform_admin PAT is forbidden on MCP")
	}

	var requiredScope string
	var isWrite bool
	switch toolName {
	case agent.ToolPromiseRead, agent.ToolGoalGetSnapshot:
		requiredScope = scopeMCPRead
		isWrite = false
	case agent.ToolSpecPropose, agent.ToolGoalStart, agent.ToolTaskRunSubmitEvidence, agent.ToolGateRequestApproval:
		requiredScope = scopeMCPWrite
		isWrite = true
	default:
		return errorsx.New(errorsx.CodeForbidden, "unknown mcp tool")
	}

	if !hasExactScope(p.Scopes, requiredScope) {
		return errorsx.New(errorsx.CodeForbidden, "PAT lacks required scope "+requiredScope)
	}
	if isWrite && p.OwnerHasRole(identity.RoleAuditor) {
		return errorsx.New(errorsx.CodeForbidden, "auditor-owned PAT is strictly read-only")
	}

	switch toolName {
	case agent.ToolPromiseRead, agent.ToolGoalGetSnapshot:
		if !collab.HasReadableBusinessRole(p.Roles) {
			return errorsx.New(errorsx.CodeForbidden, "PAT owner holds no readable business role")
		}
	case agent.ToolSpecPropose:
		if !p.OwnerHasRole(identity.RoleSeller) && !p.OwnerHasRole(identity.RoleBuilder) && !p.OwnerHasRole(identity.RoleBUOwner) {
			return errorsx.New(errorsx.CodeForbidden, "spec.propose requires owner role seller, builder, or bu_owner")
		}
	case agent.ToolGoalStart:
		if !p.OwnerHasRole(identity.RoleBuilder) {
			return errorsx.New(errorsx.CodeForbidden, "goal.start requires owner role builder")
		}
	case agent.ToolTaskRunSubmitEvidence, agent.ToolGateRequestApproval:
		if !p.OwnerHasRole(identity.RoleBuilder) && !p.OwnerHasRole(identity.RoleOperations) {
			return errorsx.New(errorsx.CodeForbidden, toolName+" requires owner role builder or operations")
		}
	}

	return checkExactBUAccess(p, buID)
}

func hasExactScope(scopes []string, want string) bool {
	for _, s := range scopes {
		if s != "" && strings.TrimSpace(s) == s && s == want {
			return true
		}
	}
	return false
}

func checkOwnerSpoofing(p identity.Principal, ownerUserID string) error {
	if strings.TrimSpace(ownerUserID) == "" || ownerUserID != p.OwnerUserID {
		return errorsx.New(errorsx.CodeForbidden, "owner_user_id must strictly match PAT owner_user_id")
	}
	return nil
}

func mcpAgentActor(p identity.Principal) (identity.Actor, error) {
	return identity.NewActor(p.UserID, identity.RoleAgent, identity.ViaMCP, p.OwnerUserID)
}

func mcpIdempotencyPrincipal(p identity.Principal) string {
	tokID := p.TokenID
	if tokID == "" {
		tokID = p.UserID
	}
	return "mcp:" + p.OwnerUserID + ":" + tokID
}

func ownerRoleForSpecPropose(p identity.Principal) (identity.Role, error) {
	for _, candidate := range []identity.Role{identity.RoleBuilder, identity.RoleSeller, identity.RoleBUOwner} {
		if p.OwnerHasRole(candidate) {
			return candidate, nil
		}
	}
	return "", errorsx.New(errorsx.CodeForbidden, "owner holds no eligible role for spec.propose")
}
