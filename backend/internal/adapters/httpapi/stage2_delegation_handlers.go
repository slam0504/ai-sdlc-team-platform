package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domainplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
)

type planDelegationDTO struct {
	DelegationID     string   `json:"delegation_id"`
	PlanID           string   `json:"plan_id"`
	BUID             string   `json:"bu_id"`
	OwnerUserID      string   `json:"owner_user_id"`
	Status           string   `json:"status"`
	SnapshotVersion  int      `json:"snapshot_version"`
	AppliedNodeIDs   []string `json:"applied_node_ids"`
	StartedNodeIDs   []string `json:"started_node_ids"`
	CompletedNodeIDs []string `json:"completed_node_ids"`
	Version          int64    `json:"version"`
	SyncError        string   `json:"sync_error"`
	SyncDegraded     bool     `json:"sync_degraded"`
	DelegatedAt      string   `json:"delegated_at"`
	UpdatedAt        string   `json:"updated_at"`
}

type planHandoffPackageDTO struct {
	AgentType       string   `json:"agent_type"`
	ConfigFileName  string   `json:"config_file_name"`
	ConfigSnippet   string   `json:"config_snippet"`
	CommandTemplate string   `json:"command_template"`
	BUID            string   `json:"bu_id"`
	PlanID          string   `json:"plan_id"`
	DelegationID    string   `json:"delegation_id"`
	SnapshotVersion int      `json:"snapshot_version"`
	Title           string   `json:"title"`
	Goal            string   `json:"goal"`
	AppliedNodeIDs  []string `json:"applied_node_ids"`
	MCPEndpoint     string   `json:"mcp_endpoint"`
	OutputFormat    string   `json:"output_format"`
	WorkBrief       string   `json:"work_brief"`
	GeneratedAt     string   `json:"generated_at"`
}

type delegationEligibilityResponse struct {
	Eligible           bool               `json:"eligible"`
	Reasons            []string           `json:"reasons"`
	HasAgentProfile    bool               `json:"has_agent_profile"`
	HasActivePAT       bool               `json:"has_active_pat"`
	ExistingDelegation *planDelegationDTO `json:"existing_delegation"`
}

type createDelegationResponse struct {
	Delegation planDelegationDTO     `json:"delegation"`
	Handoff    planHandoffPackageDTO `json:"handoff"`
	Refreshed  bool                  `json:"refreshed"`
}

type listDelegationsResponse struct {
	Items        []planDelegationDTO `json:"items"`
	SyncDegraded bool                `json:"sync_degraded"`
}

type delegationIneligibleProblem struct {
	ProblemDetails
	Reasons []string `json:"reasons"`
}

func (h *Stage2Handler) handleGetPlanDelegationEligibility(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	planID := strings.TrimSpace(r.PathValue("plan_id"))
	// PAH_UC1_4: eligibility queries share write-role authorization so auditor receives 403 Forbidden.
	principal, err := h.authorizeDelegationWrite(r, buID)
	if err != nil {
		writeDelegationProblem(w, r, err)
		return
	}
	if h.delegationSvc == nil {
		writeDelegationProblem(w, r, errorsx.New(errorsx.CodeInternal, "plan delegation service is not configured"))
		return
	}

	details, err := h.delegationSvc.CheckEligibility(r.Context(), principal, buID, planID)
	if err != nil {
		writeDelegationProblem(w, r, err)
		return
	}

	reasons := make([]string, 0, len(details.Reasons))
	for _, reason := range details.Reasons {
		reasons = append(reasons, string(reason))
	}
	var existingDTO *planDelegationDTO
	if details.ExistingDelegation != nil {
		dto := toPlanDelegationDTO(details.ExistingDelegation, strings.TrimSpace(details.ExistingDelegation.SyncError) != "")
		existingDTO = &dto
	}
	writeJSON(w, http.StatusOK, delegationEligibilityResponse{
		Eligible:           details.Eligible,
		Reasons:            reasons,
		HasAgentProfile:    details.HasAgentProfile,
		HasActivePAT:       details.HasActivePAT,
		ExistingDelegation: existingDTO,
	})
}

func (h *Stage2Handler) handleCreatePlanDelegation(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	planID := strings.TrimSpace(r.PathValue("plan_id"))
	principal, err := h.authorizeDelegationWrite(r, buID)
	if err != nil {
		writeDelegationProblem(w, r, err)
		return
	}
	if h.delegationSvc == nil {
		writeDelegationProblem(w, r, errorsx.New(errorsx.CodeInternal, "plan delegation service is not configured"))
		return
	}

	res, err := h.delegationSvc.CreateOrRefreshDelegation(r.Context(), principal, buID, planID)
	if err != nil {
		writeDelegationProblem(w, r, err)
		return
	}

	status := http.StatusCreated
	if res.Refreshed {
		status = http.StatusOK
	}
	writeJSON(w, status, createDelegationResponse{
		Delegation: toPlanDelegationDTO(res.Delegation, strings.TrimSpace(res.Delegation.SyncError) != ""),
		Handoff:    toPlanHandoffPackageDTO(res.Handoff),
		Refreshed:  res.Refreshed,
	})
}

func (h *Stage2Handler) handleListPlanDelegations(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	planID := strings.TrimSpace(r.PathValue("plan_id"))
	principal, err := h.authorizeDelegationRead(r, buID)
	if err != nil {
		writeDelegationProblem(w, r, err)
		return
	}
	if h.delegationSvc == nil {
		writeDelegationProblem(w, r, errorsx.New(errorsx.CodeInternal, "plan delegation service is not configured"))
		return
	}

	views, err := h.delegationSvc.ListDelegations(r.Context(), principal, buID, planID)
	if err != nil {
		writeDelegationProblem(w, r, err)
		return
	}

	items := make([]planDelegationDTO, 0, len(views))
	anyDegraded := false
	for _, v := range views {
		if v.SyncDegraded {
			anyDegraded = true
		}
		items = append(items, toPlanDelegationDTO(v.Delegation, v.SyncDegraded))
	}
	writeJSON(w, http.StatusOK, listDelegationsResponse{
		Items:        items,
		SyncDegraded: anyDegraded,
	})
}

func (h *Stage2Handler) authorizeDelegationRead(r *http.Request, buID string) (identity.Principal, error) {
	principal, err := resolvePrincipalOrUnauthorized(h.resolver, r, "authentication required")
	if err != nil {
		return identity.Principal{}, err
	}
	if err := decision.ValidateBUID(buID); err != nil {
		return identity.Principal{}, errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	if !canReadBusinessPlaintext(principal) {
		return identity.Principal{}, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to read plan delegations")
	}
	if !principal.CanAccessBU(buID) {
		return identity.Principal{}, errorsx.New(errorsx.CodeNotFound, "plan not found")
	}
	if err := h.authorizeAction(r.Context(), principal, "plan_delegation:read", "plan", buID, nil); err != nil {
		return identity.Principal{}, err
	}
	return principal, nil
}

func (h *Stage2Handler) authorizeDelegationWrite(r *http.Request, buID string) (identity.Principal, error) {
	principal, err := resolvePrincipalOrUnauthorized(h.resolver, r, "authentication required")
	if err != nil {
		return identity.Principal{}, err
	}
	if err := decision.ValidateBUID(buID); err != nil {
		return identity.Principal{}, errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	if !canWriteDecision(principal) {
		return identity.Principal{}, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to create plan delegations")
	}
	if !principal.CanAccessBU(buID) {
		return identity.Principal{}, errorsx.New(errorsx.CodeNotFound, "plan not found")
	}
	if err := h.authorizeAction(r.Context(), principal, "plan_delegation:write", "plan", buID, nil); err != nil {
		return identity.Principal{}, err
	}
	return principal, nil
}

func writeDelegationProblem(w http.ResponseWriter, r *http.Request, err error) {
	var inelig *appplan.DelegationIneligibleError
	if errors.As(err, &inelig) {
		instance := ""
		if r != nil && r.URL != nil {
			instance = r.URL.Path
		}
		reasons := make([]string, 0, len(inelig.Reasons))
		for _, reason := range inelig.Reasons {
			reasons = append(reasons, string(reason))
		}
		pd := delegationIneligibleProblem{
			ProblemDetails: ProblemDetails{
				Type:     problemBaseURI + "delegation-ineligible",
				Title:    "Business Rule Violation",
				Status:   http.StatusUnprocessableEntity,
				Detail:   inelig.Error(),
				Instance: instance,
				Code:     "DELEGATION_INELIGIBLE",
			},
			Reasons: reasons,
		}
		w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_ = json.NewEncoder(w).Encode(pd)
		return
	}
	if errors.Is(err, plandelegation.ErrDuplicateActiveDelegation) || errors.Is(err, plandelegation.ErrConflict) {
		writeStage2Problem(w, r, errorsx.Wrap(errorsx.CodeConflict, err.Error(), err))
		return
	}
	writeStage2Problem(w, r, err)
}

func toPlanDelegationDTO(d *domainplan.PlanDelegation, syncDegraded bool) planDelegationDTO {
	if d == nil {
		return planDelegationDTO{}
	}
	return planDelegationDTO{
		DelegationID:     d.ID,
		PlanID:           d.PlanID,
		BUID:             d.BUID,
		OwnerUserID:      d.OwnerUserID,
		Status:           string(d.Status),
		SnapshotVersion:  d.SnapshotVersion,
		AppliedNodeIDs:   nonNilStrings(d.AppliedNodeIDs),
		StartedNodeIDs:   nonNilStrings(d.StartedNodeIDs),
		CompletedNodeIDs: nonNilStrings(d.CompletedNodeIDs),
		Version:          d.Version,
		SyncError:        d.SyncError,
		SyncDegraded:     syncDegraded,
		DelegatedAt:      d.DelegatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:        d.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
}

func toPlanHandoffPackageDTO(pkg appplan.PlanHandoffPackage) planHandoffPackageDTO {
	return planHandoffPackageDTO{
		AgentType:       string(pkg.AgentType),
		ConfigFileName:  pkg.ConfigFileName,
		ConfigSnippet:   pkg.ConfigSnippet,
		CommandTemplate: pkg.CommandTemplate,
		BUID:            pkg.BUID,
		PlanID:          pkg.PlanID,
		DelegationID:    pkg.DelegationID,
		SnapshotVersion: pkg.SnapshotVersion,
		Title:           pkg.Title,
		Goal:            pkg.Goal,
		AppliedNodeIDs:  nonNilStrings(pkg.AppliedNodeIDs),
		MCPEndpoint:     pkg.MCPEndpoint,
		OutputFormat:    string(pkg.OutputFormat),
		WorkBrief:       pkg.WorkBrief,
		GeneratedAt:     pkg.GeneratedAt.UTC().Format(time.RFC3339Nano),
	}
}
