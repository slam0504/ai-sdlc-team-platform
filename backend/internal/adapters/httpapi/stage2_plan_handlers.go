package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domainops "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/opsfeedback"
	domainplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

type createPlanRequest struct {
	Title            string   `json:"title"`
	Goal             string   `json:"goal"`
	DomainPack       string   `json:"domain_pack"`
	VisibilityGroup  string   `json:"visibility_group"`
	SourceGroups     []string `json:"source_groups"`
	SourceFeedbackID string   `json:"source_feedback_id"`
}

type answerQuestionRequest struct {
	QuestionID      string   `json:"question_id"`
	SelectedOptions []string `json:"selected_options"`
	OtherText       string   `json:"other_text"`
	AnsweredRole    string   `json:"answered_role"`
}

type applyPlanRequest struct {
	DefaultBindings  json.RawMessage            `json:"default_bindings"`
	DraftBindings    map[string]json.RawMessage `json:"draft_bindings"`
	ConfirmationNote string                     `json:"confirmation_note"`
}

// WorkspacePlanSummaryItem represents a single Plan entry in workspace/overview plans_summary.items.
type WorkspacePlanSummaryItem struct {
	PlanID                   string   `json:"plan_id"`
	Title                    string   `json:"title"`
	Status                   string   `json:"status"`
	Layer                    string   `json:"layer"`
	VisibilityGroup          string   `json:"visibility_group"`
	Version                  int      `json:"version"`
	ETag                     string   `json:"etag"`
	PendingQuestions         int      `json:"pending_questions"`
	AnsweredQuestions        int      `json:"answered_questions"`
	SkippedQuestions         int      `json:"skipped_questions"`
	TotalQuestions           int      `json:"total_questions"`
	DraftCount               int      `json:"draft_count"`
	SourceFeedbackID         string   `json:"source_feedback_id"`
	PendingGateCount         int      `json:"pending_gate_count"`
	PendingGateIDs           []string `json:"pending_gate_ids"`
	DelegationStatus         string   `json:"delegation_status"`
	DelegationSyncDegraded   bool     `json:"delegation_sync_degraded"`
	DelegationCompletedNodes int      `json:"delegation_completed_nodes"`
	DelegationTotalNodes     int      `json:"delegation_total_nodes"`
}

type planOptionDTO struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

type planQuestionDTO struct {
	ID               string          `json:"id"`
	Layer            string          `json:"layer"`
	Prompt           string          `json:"prompt"`
	Options          []planOptionDTO `json:"options"`
	AllowMultiSelect bool            `json:"allow_multi_select"`
	AllowOther       bool            `json:"allow_other"`
	TargetRole       string          `json:"target_role,omitempty"`
	Required         bool            `json:"required"`
	Status           string          `json:"status"`
}

type planAnswerDTO struct {
	QuestionID      string    `json:"question_id"`
	SelectedOptions []string  `json:"selected_options"`
	OtherText       string    `json:"other_text,omitempty"`
	AnsweredBy      string    `json:"answered_by"`
	AnsweredRole    string    `json:"answered_role"`
	AnsweredAt      time.Time `json:"answered_at"`
}

type planDraftEdgeDTO struct {
	TargetNodeID string `json:"target_node_id"`
	EdgeType     string `json:"edge_type"`
}

type planNodeDraftDTO struct {
	ID                    string             `json:"id"`
	Title                 string             `json:"title"`
	NodeType              string             `json:"node_type"`
	Summary               string             `json:"summary"`
	WhyContext            string             `json:"why_context,omitempty"`
	Operation             string             `json:"operation"`
	TargetNodeID          string             `json:"target_node_id,omitempty"`
	TargetVersion         int                `json:"target_version,omitempty"`
	ActivePayingCustomers int                `json:"active_paying_customers"`
	ImpactEdges           []planDraftEdgeDTO `json:"impact_edges"`
}

type planResponse struct {
	PlanID           string             `json:"plan_id"`
	BUID             string             `json:"bu_id"`
	Title            string             `json:"title"`
	Goal             string             `json:"goal"`
	DomainPack       string             `json:"domain_pack"`
	Status           string             `json:"status"`
	Layer            string             `json:"layer"`
	VisibilityGroup  string             `json:"visibility_group"`
	SourceGroups     []string           `json:"source_groups"`
	SourceFeedbackID string             `json:"source_feedback_id,omitempty"`
	Version          int                `json:"version"`
	ETag             string             `json:"etag"`
	CreatedBy        string             `json:"created_by"`
	UpdatedBy        string             `json:"updated_by"`
	Questions        []planQuestionDTO  `json:"questions"`
	Answers          []planAnswerDTO    `json:"answers"`
	NodeDrafts       []planNodeDraftDTO `json:"node_drafts"`
	CreatedAt        time.Time          `json:"created_at"`
	UpdatedAt        time.Time          `json:"updated_at"`
}

func toPlanResponse(p *domainplan.Plan) planResponse {
	qs := make([]planQuestionDTO, 0, len(p.Questions))
	for _, q := range p.Questions {
		opts := make([]planOptionDTO, 0, len(q.Options))
		for _, o := range q.Options {
			opts = append(opts, planOptionDTO{ID: o.ID, Label: o.Label, Description: o.Description})
		}
		qs = append(qs, planQuestionDTO{
			ID: q.ID, Layer: string(q.Layer), Prompt: q.Prompt, Options: opts,
			AllowMultiSelect: q.AllowMultiSelect, AllowOther: q.AllowOther,
			TargetRole: q.TargetRole, Required: q.Required, Status: string(q.Status),
		})
	}
	ans := make([]planAnswerDTO, 0, len(p.Answers))
	for _, a := range p.Answers {
		ans = append(ans, planAnswerDTO{
			QuestionID: a.QuestionID, SelectedOptions: nonNilStrings(a.SelectedOptions),
			OtherText: a.OtherText, AnsweredBy: a.AnsweredBy, AnsweredRole: a.AnsweredRole, AnsweredAt: a.AnsweredAt,
		})
	}
	drafts := make([]planNodeDraftDTO, 0, len(p.NodeDrafts))
	for _, d := range p.NodeDrafts {
		edges := make([]planDraftEdgeDTO, 0, len(d.ImpactEdges))
		for _, e := range d.ImpactEdges {
			edges = append(edges, planDraftEdgeDTO{TargetNodeID: e.TargetNodeID, EdgeType: string(e.EdgeType)})
		}
		drafts = append(drafts, planNodeDraftDTO{
			ID: d.ID, Title: d.Title, NodeType: string(d.NodeType), Summary: d.Summary, WhyContext: d.WhyContext,
			Operation: string(d.Operation), TargetNodeID: d.TargetNodeID, TargetVersion: d.TargetVersion,
			ActivePayingCustomers: d.ActivePayingCustomers, ImpactEdges: edges,
		})
	}
	return planResponse{
		PlanID: p.ID, BUID: p.BUID, Title: p.Title, Goal: p.Goal, DomainPack: string(p.DomainPack), Status: string(p.Status), Layer: string(p.Layer),
		VisibilityGroup: p.VisibilityGroup, SourceGroups: nonNilStrings(p.SourceGroups), SourceFeedbackID: p.SourceFeedbackID,
		Version: p.Version, ETag: fmt.Sprintf("\"%d\"", p.Version), CreatedBy: p.CreatedBy, UpdatedBy: p.UpdatedBy,
		Questions: qs, Answers: ans, NodeDrafts: drafts, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func (h *Stage2Handler) handleWorkspaceOverview(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authorizeStage2Read(r, buID, "plan:read", "plan")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	ctx := r.Context()
	buVisGroup, err := h.snapshots.GetBusinessUnitVisibilityGroup(ctx, buID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	allNodes, err := h.snapshots.ListDecisionNodes(ctx, buID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	allEdges, err := h.snapshots.ListImpactEdges(ctx, buID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	plans, err := h.planSvc.ListPlans(ctx, principal, buID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	pendingQs, err := h.planSvc.ListPendingQuestions(ctx, principal, buID, "")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	reports, err := h.opsSvc.ListWeeklyReports(ctx, principal, buID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}

	groupSet := callerGroupSet(principal.Groups)
	readableIDs := make(map[decision.NodeID]bool, len(allNodes))
	type blockStats struct {
		NodeCount     int `json:"node_count"`
		ActiveCount   int `json:"active_count"`
		ProposedCount int `json:"proposed_count"`
		StaleCount    int `json:"stale_count"`
		PendingGates  int `json:"pending_gates"`
	}
	var sellerStats, builderStats blockStats
	mapNodes := make([]map[string]any, 0, len(allNodes))
	for _, n := range allNodes {
		effGroup := n.VisibilityGroup
		if effGroup == "" {
			effGroup = buVisGroup
		}
		if effGroup == "" || !groupSet[effGroup] {
			continue
		}
		readableIDs[n.NodeID] = true
		blk := classifyWorkspaceBlock(n.NodeType)
		stats := &sellerStats
		if blk == "builder" {
			stats = &builderStats
		}
		stats.NodeCount++
		switch n.LifecycleState {
		case decision.StateActive:
			stats.ActiveCount++
		case decision.StateProposed:
			stats.ProposedCount++
		case decision.StateStale, decision.StateLikelyOverturned:
			stats.StaleCount++
		}
		mapNodes = append(mapNodes, map[string]any{
			"node_id": string(n.NodeID), "node_type": string(n.NodeType), "title": n.Title, "summary": n.Summary,
			"lifecycle_state": string(n.LifecycleState), "block": blk, "version": n.Version,
			"active_paying_customers": n.ActivePayingCustomers, "visibility_group": effGroup,
		})
	}
	mapEdges := make([]map[string]any, 0, len(allEdges))
	for _, e := range allEdges {
		if e.IsActive && readableIDs[e.SourceNodeID] && readableIDs[e.TargetNodeID] {
			mapEdges = append(mapEdges, map[string]any{
				"edge_id": string(e.ID), "source_node_id": string(e.SourceNodeID),
				"target_node_id": string(e.TargetNodeID), "edge_type": string(e.EdgeType),
			})
		}
	}
	inlineGates, err := h.buildInlineGatesWithScope(ctx, principal, buID, "pending", buVisGroup, readableIDs, allNodes, plans)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	for _, g := range inlineGates {
		if g.GateID == string(gate.GatePromiseChange) || g.GateID == string(gate.GateDropCustomer) {
			sellerStats.PendingGates++
		} else {
			builderStats.PendingGates++
		}
	}

	openFB, plannedFB := 0, 0
	latestRepTitle := ""
	if len(reports) > 0 {
		latestRepTitle = reports[0].Title
	}
	for _, rep := range reports {
		for _, it := range rep.Items {
			if it.Status == domainops.StatusOpen {
				openFB++
			} else if it.Status == domainops.StatusPlanned {
				plannedFB++
			}
		}
	}

	pendingGatesByPlan := make(map[string][]string)
	for _, g := range inlineGates {
		if g.PlanID != "" {
			pendingGatesByPlan[g.PlanID] = append(pendingGatesByPlan[g.PlanID], g.GateDecisionID)
		}
	}

	var delegationSummaries map[string]appplan.OverviewDelegationSummary
	if h.delegationSvc != nil {
		var delErr error
		delegationSummaries, delErr = h.delegationSvc.GetOverviewDelegationSummary(ctx, principal, buID)
		if delErr != nil {
			writeStage2Problem(w, r, delErr)
			return
		}
	}

	clarifying, ready, applied := 0, 0, 0
	planItems := make([]WorkspacePlanSummaryItem, 0, len(plans))
	for _, p := range plans {
		switch p.Status {
		case domainplan.StatusClarifying:
			clarifying++
		case domainplan.StatusReady:
			ready++
		case domainplan.StatusApplied:
			applied++
		}
		pPending, pAnswered, pSkipped := 0, 0, 0
		for _, q := range p.Questions {
			switch q.Status {
			case domainplan.QuestionPending:
				pPending++
			case domainplan.QuestionAnswered:
				pAnswered++
			case domainplan.QuestionSkipped:
				pSkipped++
			}
		}
		planGateIDs := pendingGatesByPlan[p.ID]
		if planGateIDs == nil {
			planGateIDs = []string{}
		}
		delStatus := "none"
		delSyncDegraded := false
		delCompleted := 0
		delTotal := 0
		if summary, ok := delegationSummaries[p.ID]; ok {
			delStatus = summary.DelegationStatus
			delSyncDegraded = summary.DelegationSyncDegraded
			delCompleted = summary.DelegationCompletedNodes
			delTotal = summary.DelegationTotalNodes
		}
		planItems = append(planItems, WorkspacePlanSummaryItem{
			PlanID:                   p.ID,
			Title:                    p.Title,
			Status:                   string(p.Status),
			Layer:                    string(p.Layer),
			VisibilityGroup:          p.VisibilityGroup,
			Version:                  p.Version,
			ETag:                     fmt.Sprintf("\"%d\"", p.Version),
			PendingQuestions:         pPending,
			AnsweredQuestions:        pAnswered,
			SkippedQuestions:         pSkipped,
			TotalQuestions:           len(p.Questions),
			DraftCount:               len(p.NodeDrafts),
			SourceFeedbackID:         p.SourceFeedbackID,
			PendingGateCount:         len(planGateIDs),
			PendingGateIDs:           planGateIDs,
			DelegationStatus:         delStatus,
			DelegationSyncDegraded:   delSyncDegraded,
			DelegationCompletedNodes: delCompleted,
			DelegationTotalNodes:     delTotal,
		})
	}

	toAnswerQs := make([]map[string]any, 0, len(pendingQs))
	for _, pq := range pendingQs {
		toAnswerQs = append(toAnswerQs, map[string]any{
			"plan_id": pq.PlanID, "plan_title": pq.PlanTitle, "plan_layer": string(pq.PlanLayer),
			"question_id": pq.Question.ID, "prompt": pq.Question.Prompt, "target_role": pq.Question.TargetRole,
			"required": pq.Question.Required, "allow_multi_select": pq.Question.AllowMultiSelect,
			"allow_other": pq.Question.AllowOther,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"bu_id": buID, "visibility_group": buVisGroup,
		"blocks": map[string]any{
			"seller":  sellerStats,
			"builder": builderStats,
			"operations": map[string]any{
				"report_count": len(reports), "open_feedback_count": openFB,
				"planned_feedback_count": plannedFB, "latest_report_title": latestRepTitle,
			},
		},
		"map": map[string]any{"nodes": mapNodes, "edges": mapEdges},
		"plans_summary": map[string]any{
			"total": len(plans), "clarifying": clarifying, "ready": ready, "applied": applied,
			"pending_questions": len(toAnswerQs), "pending_gates": len(inlineGates), "items": planItems,
		},
		"to_answer": map[string]any{"pending_questions": toAnswerQs, "pending_gates": inlineGates},
	})
}

func classifyWorkspaceBlock(nt decision.NodeType) string {
	switch nt {
	case decision.NodeAssumption, decision.NodeMechanism, decision.NodeFeature,
		decision.NodeSpec, decision.NodeAPI, decision.NodeDatabase, decision.NodeIntegration, decision.NodeBuild:
		return "builder"
	default:
		return "seller"
	}
}

func (h *Stage2Handler) handleListPlans(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authorizeStage2Read(r, buID, "plan:read", "plan")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	plans, err := h.planSvc.ListPlans(r.Context(), principal, buID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	items := make([]planResponse, 0, len(plans))
	for _, p := range plans {
		items = append(items, toPlanResponse(p))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Stage2Handler) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	planID := strings.TrimSpace(r.PathValue("plan_id"))
	principal, err := h.authorizeStage2Read(r, buID, "plan:read", "plan")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	p, err := h.planSvc.GetPlan(r.Context(), principal, buID, planID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf("\"%d\"", p.Version))
	writeJSON(w, http.StatusOK, toPlanResponse(p))
}

func (h *Stage2Handler) handleCreatePlan(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authorizeStage2Write(r, buID, "plan:write", "plan")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	// Enforce full Plan Group ACL (including auto-accumulated source_groups) BEFORE IdempotencyStore fingerprint check.
	if err := h.checkExistingIdempotentPlanACL(r.Context(), principal, buID, "stage2_create_plan", r.Header.Get("Idempotency-Key")); err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	runner := func(ctx context.Context, idem auditstore.IdempotencyStore, key auditstore.IdempotencyKey, fp string, exp time.Time, fn func(context.Context) (txkit.IdempotentActionResult, error)) (txkit.IdempotentReplayResult, error) {
		res, err := h.idemExec.ExecuteIdempotent(ctx, idem, key, fp, exp, fn)
		if err != nil {
			return res, err
		}
		if err := h.verifyReplayedPlanACL(ctx, principal, buID, res); err != nil {
			return txkit.IdempotentReplayResult{}, err
		}
		return res, nil
	}
	serveIdempotentWrite(w, r, principal, buID, "stage2_create_plan", h.idem, runner, func(rawBody []byte, expectedVer int64) (preparedWriteFunc, string, error) {
		var req createPlanRequest
		fp, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		if err := h.checkPlanCreateGroups(r.Context(), principal, buID, req.VisibilityGroup, req.SourceGroups); err != nil {
			return nil, "", err
		}
		cmd := appplan.CreatePlanCommand{
			Principal: principal, BUID: buID, Title: req.Title, Goal: req.Goal, DomainPack: req.DomainPack,
			VisibilityGroup: req.VisibilityGroup, SourceGroups: req.SourceGroups, SourceFeedbackID: req.SourceFeedbackID,
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			if expectedVer != 0 {
				return 0, nil, "", 0, errorsx.New(errorsx.CodeConflict, `If-Match must be "0" when creating a plan`)
			}
			p, err := h.planSvc.CreatePlan(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusCreated, toPlanResponse(p), p.ID, int64(p.Version), nil
		}, fp, nil
	})
}

func (h *Stage2Handler) handleAnswerQuestion(w http.ResponseWriter, r *http.Request) {
	h.servePlanMutation(w, r, "stage2_answer_plan:"+strings.TrimSpace(r.PathValue("plan_id")), func(principal identity.Principal, buID, planID string, rawBody []byte, expectedVer int64) (func(context.Context) (*domainplan.Plan, error), string, error) {
		var req answerQuestionRequest
		fp, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		cmd := appplan.AnswerQuestionCommand{
			Principal: principal, BUID: buID, PlanID: planID, QuestionID: req.QuestionID,
			SelectedOptions: req.SelectedOptions, OtherText: req.OtherText,
			AnsweredRole: req.AnsweredRole, ExpectedVersion: int(expectedVer),
		}
		return func(txCtx context.Context) (*domainplan.Plan, error) {
			return h.planSvc.AnswerQuestion(txCtx, cmd)
		}, fp, nil
	})
}

func (h *Stage2Handler) handleSkipQuestion(w http.ResponseWriter, r *http.Request) {
	planID := strings.TrimSpace(r.PathValue("plan_id"))
	questionID := strings.TrimSpace(r.PathValue("question_id"))
	h.servePlanMutation(w, r, "stage2_skip_question:"+planID+":"+questionID, func(principal identity.Principal, buID, planID string, rawBody []byte, expectedVer int64) (func(context.Context) (*domainplan.Plan, error), string, error) {
		fp, err := parseOptionalEmptyJSONObject(rawBody)
		if err != nil {
			return nil, "", err
		}
		cmd := appplan.SkipQuestionCommand{
			Principal: principal, BUID: buID, PlanID: planID, QuestionID: questionID,
			ExpectedVersion: int(expectedVer),
		}
		return func(txCtx context.Context) (*domainplan.Plan, error) {
			return h.planSvc.SkipQuestion(txCtx, cmd)
		}, fp, nil
	})
}

func (h *Stage2Handler) handleAdvancePlanLayer(w http.ResponseWriter, r *http.Request) {
	planID := strings.TrimSpace(r.PathValue("plan_id"))
	h.servePlanMutation(w, r, "stage2_advance_plan_layer:"+planID, func(principal identity.Principal, buID, planID string, rawBody []byte, expectedVer int64) (func(context.Context) (*domainplan.Plan, error), string, error) {
		fp, err := parseOptionalEmptyJSONObject(rawBody)
		if err != nil {
			return nil, "", err
		}
		cmd := appplan.AdvancePlanLayerCommand{
			Principal: principal, BUID: buID, PlanID: planID,
			ExpectedVersion: int(expectedVer),
		}
		return func(txCtx context.Context) (*domainplan.Plan, error) {
			return h.planSvc.AdvancePlanLayer(txCtx, cmd)
		}, fp, nil
	})
}

func (h *Stage2Handler) servePlanMutation(
	w http.ResponseWriter,
	r *http.Request,
	operation string,
	prepare func(principal identity.Principal, buID, planID string, rawBody []byte, expectedVer int64) (func(context.Context) (*domainplan.Plan, error), string, error),
) {
	buID := r.PathValue("bu_id")
	planID := strings.TrimSpace(r.PathValue("plan_id"))
	principal, err := h.authorizeStage2Write(r, buID, "plan:write", "plan")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	// Enforce Group ACL strictly BEFORE IdempotencyStore lookup/replay.
	currentPlan, err := h.planSvc.GetPlan(r.Context(), principal, buID, planID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}

	serveIdempotentWrite(w, r, principal, buID, operation, h.idem, h.idemExec.ExecuteIdempotent, func(rawBody []byte, expectedVer int64) (preparedWriteFunc, string, error) {
		if expectedVer <= 0 {
			return nil, "", &planstore.VersionConflictError{
				PlanID:          planID,
				ExpectedVersion: int(expectedVer),
				CurrentVersion:  currentPlan.Version,
			}
		}
		execPlan, fp, err := prepare(principal, buID, planID, rawBody, expectedVer)
		if err != nil {
			return nil, "", err
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			p, err := execPlan(txCtx)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusOK, toPlanResponse(p), p.ID, int64(p.Version), nil
		}, fp, nil
	})
}

func parseOptionalEmptyJSONObject(rawBody []byte) (string, error) {
	if len(bytes.TrimSpace(rawBody)) == 0 {
		return hashRequestBody([]byte("{}")), nil
	}
	var req struct{}
	return decodeStrictJSON(rawBody, &req)
}

func (h *Stage2Handler) handleImpactPreview(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	planID := strings.TrimSpace(r.PathValue("plan_id"))
	principal, err := h.authorizeStage2Read(r, buID, "plan:read", "plan")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	preview, err := h.planSvc.PreviewImpact(r.Context(), principal, buID, planID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	nodes := make([]map[string]any, 0, len(preview.Nodes))
	for _, n := range preview.Nodes {
		nodes = append(nodes, map[string]any{
			"draft_id": n.DraftID, "node_id": n.NodeID, "title": n.Title, "node_type": string(n.NodeType),
			"summary": n.Summary, "operation": string(n.Operation), "classification": string(n.Classification),
			"reason": n.Reason, "active_paying_customers": n.ActivePayingCustomers, "current_version": n.CurrentVersion,
		})
	}
	edges := make([]map[string]any, 0, len(preview.Edges))
	for _, e := range preview.Edges {
		edges = append(edges, map[string]any{
			"source_node_id": e.SourceNodeID, "target_node_id": e.TargetNodeID,
			"edge_type": string(e.EdgeType), "classification": string(e.Classification),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"plan_id": preview.PlanID, "bu_id": preview.BUID, "nodes": nodes, "edges": edges,
		"summary": map[string]int{
			"new": preview.Summary.New, "stale": preview.Summary.Stale, "unchanged": preview.Summary.Unchanged,
		},
	})
}

func (h *Stage2Handler) handleApplyPlan(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	planID := strings.TrimSpace(r.PathValue("plan_id"))
	principal, err := h.authorizeStage2Write(r, buID, "plan:write", "plan")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	// Enforce Group ACL and restricted-group publish guard BEFORE IdempotencyStore lookup/replay.
	p, err := h.planSvc.GetPlan(r.Context(), principal, buID, planID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	buVisGroup, err := h.snapshots.GetBusinessUnitVisibilityGroup(r.Context(), buID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	if err := p.CanPublishToBU(buVisGroup); err != nil {
		writeStage2Problem(w, r, err)
		return
	}

	serveIdempotentWrite(w, r, principal, buID, "stage2_apply_plan:"+planID, h.idem, h.idemExec.ExecuteIdempotent, func(rawBody []byte, expectedVer int64) (preparedWriteFunc, string, error) {
		var req applyPlanRequest
		fp, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		defaultBindings, err := decodeBindingEntries(req.DefaultBindings)
		if err != nil {
			return nil, "", err
		}
		draftBindings := make(map[string][]gate.BindingEntry, len(req.DraftBindings))
		for k, raw := range req.DraftBindings {
			entries, err := decodeBindingEntries(raw)
			if err != nil {
				return nil, "", err
			}
			draftBindings[k] = entries
		}
		cmd := appplan.ApplyPlanCommand{
			Principal: principal, BUID: buID, PlanID: planID, ExpectedVersion: int(expectedVer),
			DraftBindings: draftBindings, DefaultBindings: defaultBindings,
			ConfirmationNote: req.ConfirmationNote, CorrelationID: r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			res, err := h.applySvc.ApplyPlan(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			appliedNodes := make([]map[string]any, 0, len(res.AppliedNodes))
			for _, an := range res.AppliedNodes {
				item := map[string]any{
					"draft_id": an.DraftID, "node": toNodeResponse(an.Node),
					"risk_tier": string(an.RiskTier), "low_risk_confirmed": an.LowRiskConfirmed,
					"target_node_id": string(an.TargetNodeID),
				}
				if an.Gate != nil {
					item["gate"] = toGateResponse(*an.Gate)
				}
				appliedNodes = append(appliedNodes, item)
			}
			createdEdges := make([]map[string]any, 0, len(res.CreatedEdges))
			for _, e := range res.CreatedEdges {
				createdEdges = append(createdEdges, map[string]any{
					"edge_id": string(e.ID), "source_node_id": string(e.SourceNodeID),
					"target_node_id": string(e.TargetNodeID), "edge_type": string(e.EdgeType),
				})
			}
			openedGates := make([]gateDecisionResponse, 0, len(res.OpenedGates))
			for _, g := range res.OpenedGates {
				openedGates = append(openedGates, toGateResponse(g))
			}
			body := map[string]any{
				"plan": toPlanResponse(res.Plan), "applied_nodes": appliedNodes,
				"created_edges": createdEdges, "opened_gates": openedGates,
			}
			return http.StatusOK, body, res.Plan.ID, int64(res.Plan.Version), nil
		}, fp, nil
	})
}
