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
	domainplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

type inlineGateResponse struct {
	gateDecisionResponse
	PlanID                string   `json:"plan_id,omitempty"`
	ETag                  string   `json:"etag"`
	MissingRoles          []string `json:"missing_roles"`
	CanCurrentUserApprove bool     `json:"can_current_user_approve"`
	EligibleApproverRole  string   `json:"eligible_approver_role,omitempty"`
	SoDBlockedReason      string   `json:"sod_blocked_reason,omitempty"`
}

func hasAuthoritativePlanBinding(g auditstore.GateDecisionView) bool {
	if g.Bindings == nil {
		return false
	}
	raw, ok := g.Bindings["plan_id"]
	if !ok {
		return false
	}
	s, ok := raw.(string)
	return ok && strings.TrimSpace(s) != ""
}

func resolveGatePlanID(
	g auditstore.GateDecisionView,
	nodeByID map[decision.NodeID]planstore.DecisionNodeSnapshot,
	uniqueDropPlanByTargetNodeID map[string]string,
	uniquePlanByTargetNodeID map[string]string,
) string {
	if g.Bindings != nil {
		if raw, ok := g.Bindings["plan_id"]; ok {
			if s, ok := raw.(string); ok {
				if pid := strings.TrimSpace(s); pid != "" {
					return pid
				}
			}
		}
	}
	if g.TargetAggregateType == decision.AggregateTypeDecisionNode {
		targetID := strings.TrimSpace(g.TargetAggregateID)
		// Legacy drop_paying_customer gates bind to the original paying node A, whose WhyRefs point to
		// creator Plan A; only match applied drop drafts targeting A and never fall back to WhyRefs.
		if g.GateID == gate.GateDropCustomer {
			return uniqueDropPlanByTargetNodeID[targetID]
		}
		if node, ok := nodeByID[decision.NodeID(g.TargetAggregateID)]; ok {
			for i := len(node.WhyRefs) - 1; i >= 0; i-- {
				if pid := parsePlanIDFromWhyRef(node.WhyRefs[i]); pid != "" {
					return pid
				}
			}
		}
		if pid := uniquePlanByTargetNodeID[targetID]; pid != "" {
			return pid
		}
	}
	return ""
}

func parsePlanIDFromWhyRef(ref decision.WhyReference) string {
	sourceType := strings.TrimSpace(ref.SourceType)
	sourceID := strings.TrimSpace(ref.SourceID)
	if strings.EqualFold(sourceType, "plan") && sourceID != "" {
		if pid := strings.TrimSpace(strings.TrimPrefix(sourceID, "plan:")); pid != "" {
			return pid
		}
	}
	if strings.HasPrefix(sourceType, "plan:") {
		if pid := strings.TrimSpace(strings.TrimPrefix(sourceType, "plan:")); pid != "" {
			return pid
		}
	}
	if strings.HasPrefix(sourceID, "plan:") {
		if pid := strings.TrimSpace(strings.TrimPrefix(sourceID, "plan:")); pid != "" {
			return pid
		}
	}
	return ""
}

func buildUniqueDropPlanByTargetNodeID(plans []*domainplan.Plan) map[string]string {
	return buildUniquePlanMapByTargetNodeID(plans, true)
}

func buildUniquePlanByTargetNodeID(plans []*domainplan.Plan) map[string]string {
	return buildUniquePlanMapByTargetNodeID(plans, false)
}

func buildUniquePlanMapByTargetNodeID(plans []*domainplan.Plan, dropAppliedOnly bool) map[string]string {
	if len(plans) == 0 {
		return nil
	}
	counts := make(map[string]map[string]bool)
	for _, p := range plans {
		if dropAppliedOnly && p.Status != domainplan.StatusApplied {
			continue
		}
		for _, d := range p.NodeDrafts {
			if dropAppliedOnly && d.Operation != domainplan.OperationDrop {
				continue
			}
			tid := strings.TrimSpace(d.TargetNodeID)
			if tid == "" {
				continue
			}
			if counts[tid] == nil {
				counts[tid] = make(map[string]bool)
			}
			counts[tid][p.ID] = true
		}
	}
	out := make(map[string]string, len(counts))
	for tid, pids := range counts {
		if len(pids) == 1 {
			for pid := range pids {
				out[tid] = pid
			}
		}
	}
	return out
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
	planIDFilter := strings.TrimSpace(r.URL.Query().Get("plan_id"))
	items, err := h.buildInlineGates(r.Context(), principal, buID, stateFilter)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	if planIDFilter != "" {
		filtered := make([]inlineGateResponse, 0, len(items))
		for _, item := range items {
			if item.PlanID == planIDFilter {
				filtered = append(filtered, item)
			}
		}
		items = filtered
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
	return h.buildInlineGatesWithScope(ctx, principal, buID, stateFilter, buVisGroup, readableIDs, allNodes, nil)
}

func (h *Stage2Handler) buildInlineGatesWithScope(
	ctx context.Context,
	principal identity.Principal,
	buID, stateFilter, buVisGroup string,
	readableNodes map[decision.NodeID]bool,
	allNodes []planstore.DecisionNodeSnapshot,
	plans []*domainplan.Plan,
) ([]inlineGateResponse, error) {
	gates, err := h.gateSvc.ListGates(ctx, appgate.ListGatesQuery{
		BUID:  buID,
		State: stateFilter,
	})
	if err != nil {
		return nil, err
	}
	nodeByID := make(map[decision.NodeID]planstore.DecisionNodeSnapshot, len(allNodes))
	for _, n := range allNodes {
		nodeByID[n.NodeID] = n
	}
	uniqueDropPlanByTarget := buildUniqueDropPlanByTargetNodeID(plans)
	uniquePlanByTarget := buildUniquePlanByTargetNodeID(plans)
	plansLoaded := plans != nil
	dropLookup, hasDropLookup := h.snapshots.(planstore.DropPlanTargetLookup)
	dropLookupCache := make(map[string]string)

	groupSet := callerGroupSet(principal.Groups)
	out := make([]inlineGateResponse, 0, len(gates))
	for _, g := range gates {
		if g.GateID == gate.GateRoleGrant && !principal.HasRole(identity.RoleBUOwner) {
			continue
		}
		if !isGateVisibleToGroups(g, buVisGroup, readableNodes, groupSet) {
			continue
		}
		if g.TargetAggregateType == decision.AggregateTypeDecisionNode && g.GateID == gate.GateDropCustomer && !hasAuthoritativePlanBinding(g) {
			targetID := strings.TrimSpace(g.TargetAggregateID)
			if hasDropLookup {
				pid, cached := dropLookupCache[targetID]
				if !cached {
					var lookupErr error
					pid, lookupErr = dropLookup.LookupUniqueDropPlanIDByTargetNode(ctx, buID, targetID)
					if lookupErr != nil {
						return nil, lookupErr
					}
					dropLookupCache[targetID] = pid
				}
				if uniqueDropPlanByTarget == nil {
					uniqueDropPlanByTarget = make(map[string]string)
				}
				uniqueDropPlanByTarget[targetID] = pid
			} else if !plansLoaded && h.planSvc != nil {
				loadedPlans, listErr := h.planSvc.ListPlans(ctx, principal, buID)
				plansLoaded = true
				if listErr == nil {
					uniqueDropPlanByTarget = buildUniqueDropPlanByTargetNodeID(loadedPlans)
					uniquePlanByTarget = buildUniquePlanByTargetNodeID(loadedPlans)
				}
			}
		}
		planID := resolveGatePlanID(g, nodeByID, uniqueDropPlanByTarget, uniquePlanByTarget)
		if planID == "" && g.GateID != gate.GateDropCustomer && !plansLoaded && g.TargetAggregateType == decision.AggregateTypeDecisionNode && h.planSvc != nil {
			loadedPlans, listErr := h.planSvc.ListPlans(ctx, principal, buID)
			plansLoaded = true
			if listErr == nil {
				uniqueDropPlanByTarget = buildUniqueDropPlanByTargetNodeID(loadedPlans)
				uniquePlanByTarget = buildUniquePlanByTargetNodeID(loadedPlans)
				planID = resolveGatePlanID(g, nodeByID, uniqueDropPlanByTarget, uniquePlanByTarget)
			}
		}
		dto := toGateResponse(g)
		missing := computeMissingGateRoles(g)
		canApprove, eligibleRole, sodReason := h.evaluateInlineApprovalEligibility(ctx, principal, buID, g)
		out = append(out, inlineGateResponse{
			gateDecisionResponse:  dto,
			PlanID:                planID,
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
