package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

type inlineGateResponse struct {
	gateDecisionResponse
	ETag                  string   `json:"etag"`
	MissingRoles          []string `json:"missing_roles"`
	CanCurrentUserApprove bool     `json:"can_current_user_approve"`
	EligibleApproverRole  string   `json:"eligible_approver_role,omitempty"`
	SoDBlockedReason      string   `json:"sod_blocked_reason,omitempty"`
}

func (h *Stage2Handler) handleListInlineGates(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authorizeStage2Read(r, buID, "gate:read", "gate")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	stateFilter := strings.TrimSpace(r.URL.Query().Get("state"))
	if stateFilter == "" {
		stateFilter = string(gate.StatePending)
	}
	items, err := h.buildInlineGates(r.Context(), principal, buID, stateFilter)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Stage2Handler) buildInlineGates(ctx context.Context, principal identity.Principal, buID, stateFilter string) ([]inlineGateResponse, error) {
	buVisGroup, err := h.snapshots.GetBusinessUnitVisibilityGroup(ctx, buID)
	if err != nil {
		return nil, err
	}
	allNodes, err := h.snapshots.ListDecisionNodes(ctx, buID)
	if err != nil {
		return nil, err
	}
	groupSet := callerGroupSet(principal.Groups)
	readableIDs := make(map[decision.NodeID]bool, len(allNodes))
	for _, n := range allNodes {
		eff := n.VisibilityGroup
		if eff == "" {
			eff = buVisGroup
		}
		if eff != "" && groupSet[eff] {
			readableIDs[n.NodeID] = true
		}
	}
	return h.buildInlineGatesWithScope(ctx, principal, buID, stateFilter, buVisGroup, readableIDs)
}

func (h *Stage2Handler) buildInlineGatesWithScope(
	ctx context.Context,
	principal identity.Principal,
	buID, stateFilter, buVisGroup string,
	readableNodes map[decision.NodeID]bool,
) ([]inlineGateResponse, error) {
	gates, err := h.gateSvc.ListGates(ctx, appgate.ListGatesQuery{
		BUID:  buID,
		State: stateFilter,
	})
	if err != nil {
		return nil, err
	}
	groupSet := callerGroupSet(principal.Groups)
	out := make([]inlineGateResponse, 0, len(gates))
	for _, g := range gates {
		if g.GateID == gate.GateRoleGrant && !principal.HasRole(identity.RoleBUOwner) {
			continue
		}
		if !isGateVisibleToGroups(g, buVisGroup, readableNodes, groupSet) {
			continue
		}
		dto := toGateResponse(g)
		missing := computeMissingGateRoles(g)
		canApprove, eligibleRole, sodReason := h.evaluateInlineApprovalEligibility(ctx, principal, buID, g)
		out = append(out, inlineGateResponse{
			gateDecisionResponse:  dto,
			ETag:                  fmt.Sprintf("\"%d\"", g.AggregateVersion),
			MissingRoles:          missing,
			CanCurrentUserApprove: canApprove,
			EligibleApproverRole:  eligibleRole,
			SoDBlockedReason:      sodReason,
		})
	}
	return out, nil
}

func isGateVisibleToGroups(g auditstore.GateDecisionView, buVisGroup string, readableNodes map[decision.NodeID]bool, groupSet map[string]bool) bool {
	if g.TargetAggregateType == decision.AggregateTypeDecisionNode {
		return readableNodes[decision.NodeID(g.TargetAggregateID)]
	}
	return buVisGroup != "" && groupSet[buVisGroup]
}

func computeMissingGateRoles(g auditstore.GateDecisionView) []string {
	approvedRoles := make(map[identity.Role]bool, len(g.Approvals))
	approveCount := 0
	for _, a := range g.Approvals {
		if a.Decision == gate.DecisionApprove {
			approvedRoles[a.ApproverRole] = true
			approveCount++
		}
	}
	missing := make([]string, 0)
	for _, mr := range g.MandatoryRoles {
		if !approvedRoles[mr] {
			missing = append(missing, string(mr))
		}
	}
	if len(missing) == 0 && approveCount < g.MinApprovers {
		for _, rr := range g.RequiredRoles {
			if !approvedRoles[rr] {
				missing = append(missing, string(rr))
			}
		}
	}
	return missing
}

func (h *Stage2Handler) evaluateInlineApprovalEligibility(
	ctx context.Context,
	principal identity.Principal,
	buID string,
	g auditstore.GateDecisionView,
) (bool, string, string) {
	if g.State != gate.StatePending {
		return false, "", "gate is not pending"
	}
	if principal.IsAgent {
		return false, "", "agents cannot approve gates"
	}
	if principal.HasRole(identity.RoleAuditor) || principal.OwnerHasRole(identity.RoleAuditor) {
		return false, "", "auditor role is strictly read-only"
	}
	for _, a := range g.Approvals {
		if a.ApproverUserID == principal.UserID {
			return false, "", "principal has already submitted a decision for this gate"
		}
	}
	if g.ForbidAuthorApproval {
		excluded, err := h.gateSvc.ResolveExcludedAuthors(
			ctx,
			buID,
			g.TargetAggregateType,
			g.TargetAggregateID,
			g.TargetAggregateVersion,
			g.AuthorUserID,
		)
		if err != nil {
			return false, "", "unable to verify separation-of-duties (SoD) eligibility"
		}
		if slices.Contains(excluded, strings.TrimSpace(principal.UserID)) {
			return false, "", "proposal author or modifier cannot approve their own gate (SoD)"
		}
	}
	for _, r := range principal.Roles {
		if role, err := appgate.ResolveAndCheckDecideAuth(
			principal,
			string(r),
			g.GateID,
			g.RequiredRoles,
			string(gate.DecisionApprove),
			g.Bindings,
		); err == nil {
			return true, string(role), ""
		}
	}
	return false, "", "principal does not hold a required approver role for this gate"
}
