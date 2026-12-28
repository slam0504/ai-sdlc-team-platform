package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/ports/auth"
	"github.com/slam0504/go-ddd-core/ports/database"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	appattachment "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/attachment"
	appdiscussion "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/discussion"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	appmeeting "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/meeting"
	appops "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/ops"
	appplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domainplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

// Stage2HandlerConfig bundles dependencies for Stage 2 AllWill workspace HTTP routes.
type Stage2HandlerConfig struct {
	TxManager     database.TxManager
	PlanSvc       *appplan.Service
	ApplySvc      *appplan.ApplyService
	OpsSvc        *appops.Service
	GateSvc       *appgate.Service
	DiscussionSvc *appdiscussion.Service
	AttachmentSvc *appattachment.Service
	MeetingSvc    *appmeeting.Service
	DelegationSvc *appplan.DelegationService
	Snapshots     planstore.DecisionSnapshotReader
	IdemStore     auditstore.IdempotencyStore
	Authorizer    auth.Authorizer
	Resolver      PrincipalResolver
}

// Stage2Handler serves Stage 2 Workspace Overview, Plan/Clarify, Impact Preview, Ops Feedback, Inline Gate, and Node Discussion endpoints.
type Stage2Handler struct {
	txMgr         database.TxManager
	idemExec      txkit.IdempotentExecutor
	planSvc       *appplan.Service
	applySvc      *appplan.ApplyService
	opsSvc        *appops.Service
	gateSvc       *appgate.Service
	discussionSvc *appdiscussion.Service
	attachmentSvc *appattachment.Service
	meetingSvc    *appmeeting.Service
	delegationSvc *appplan.DelegationService
	snapshots     planstore.DecisionSnapshotReader
	idem          auditstore.IdempotencyStore
	authorizer    auth.Authorizer
	resolver      PrincipalResolver
}

// NewStage2Handler constructs a Stage2Handler.
func NewStage2Handler(cfg Stage2HandlerConfig) *Stage2Handler {
	resolver := cfg.Resolver
	if resolver == nil {
		resolver = ContextPrincipalResolver{}
	}
	return &Stage2Handler{
		txMgr:         cfg.TxManager,
		idemExec:      txkit.NewIdempotentExecutor(cfg.TxManager),
		planSvc:       cfg.PlanSvc,
		applySvc:      cfg.ApplySvc,
		opsSvc:        cfg.OpsSvc,
		gateSvc:       cfg.GateSvc,
		discussionSvc: cfg.DiscussionSvc,
		attachmentSvc: cfg.AttachmentSvc,
		meetingSvc:    cfg.MeetingSvc,
		delegationSvc: cfg.DelegationSvc,
		snapshots:     cfg.Snapshots,
		idem:          cfg.IdemStore,
		authorizer:    cfg.Authorizer,
		resolver:      resolver,
	}
}

// RegisterRoutes mounts all Stage 2 endpoints on the human control plane mux.
func (h *Stage2Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/workspace/overview", h.handleWorkspaceOverview)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/plans", h.handleListPlans)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/plans", h.handleCreatePlan)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/plans/{plan_id}", h.handleGetPlan)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/plans/{plan_id}/answers", h.handleAnswerQuestion)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/plans/{plan_id}/questions/{question_id}/skip", h.handleSkipQuestion)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/plans/{plan_id}/advance-layer", h.handleAdvancePlanLayer)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/plans/{plan_id}/impact-preview", h.handleImpactPreview)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/plans/{plan_id}/apply", h.handleApplyPlan)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/plans/{plan_id}/delegation-eligibility", h.handleGetPlanDelegationEligibility)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/plans/{plan_id}/delegations", h.handleCreatePlanDelegation)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/plans/{plan_id}/delegations", h.handleListPlanDelegations)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/ops/feedback", h.handleListOpsFeedback)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/ops/feedback/{feedback_id}/start-plan", h.handleStartPlanFromFeedback)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/gates/inline", h.handleListInlineGates)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/comments", h.handleListNodeComments)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/comments", h.handlePostNodeComment)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/attachments", h.handleListNodeAttachments)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/attachments", h.handleRegisterNodeAttachment)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/meeting-chat", h.handleListMeetingChat)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/meeting-chat", h.handlePostMeetingChat)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/presence", h.handleListNodePresence)
	mux.HandleFunc("PUT /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/presence", h.handleUpsertNodePresence)
	mux.HandleFunc("DELETE /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/presence", h.handleDeleteNodePresence)
}

func (h *Stage2Handler) authorizeAction(ctx context.Context, p identity.Principal, action, resourceType, buID string, extra map[string]any) error {
	if h.authorizer == nil {
		return nil
	}
	err := h.authorizer.Allow(ctx, authz.IdentityFromPrincipal(p, extra), action, auth.Resource{Type: resourceType, ID: buID})
	if err != nil {
		if errors.Is(err, auth.ErrForbidden) {
			return errorsx.New(errorsx.CodeForbidden, "forbidden for action "+action)
		}
		return err
	}
	return nil
}

func (h *Stage2Handler) authorizeStage2Read(r *http.Request, buID, action, resourceType string) (identity.Principal, error) {
	principal, err := resolvePrincipalAndCheckBU(h.resolver, r, buID)
	if err != nil {
		return identity.Principal{}, err
	}
	if !canReadBusinessPlaintext(principal) {
		return identity.Principal{}, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to read business data")
	}
	if err := h.authorizeAction(r.Context(), principal, action, resourceType, buID, nil); err != nil {
		return identity.Principal{}, err
	}
	return principal, nil
}

func (h *Stage2Handler) authorizeStage2Write(r *http.Request, buID, action, resourceType string) (identity.Principal, error) {
	principal, err := resolvePrincipalAndCheckBU(h.resolver, r, buID)
	if err != nil {
		return identity.Principal{}, err
	}
	if !canWriteDecision(principal) {
		return identity.Principal{}, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to perform write operations")
	}
	if err := h.authorizeAction(r.Context(), principal, action, resourceType, buID, nil); err != nil {
		return identity.Principal{}, err
	}
	return principal, nil
}

func writeStage2Problem(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, domainplan.ErrRestrictedGroupPublishForbidden) {
		instance := ""
		if r != nil && r.URL != nil {
			instance = r.URL.Path
		}
		pd := ProblemDetails{
			Type:     problemBaseURI + "restricted-group-publish-forbidden",
			Title:    http.StatusText(http.StatusForbidden),
			Status:   http.StatusForbidden,
			Detail:   err.Error(),
			Instance: instance,
			Code:     "RESTRICTED_GROUP_PUBLISH_FORBIDDEN",
		}
		w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(pd)
		return
	}
	WriteProblem(w, r, err)
}

func callerGroupSet(groups []string) map[string]bool {
	set := make(map[string]bool, len(groups))
	for _, g := range groups {
		if g != "" && strings.TrimSpace(g) == g {
			set[g] = true
		}
	}
	return set
}

func (h *Stage2Handler) checkPlanCreateGroups(ctx context.Context, principal identity.Principal, buID, visGroup string, sourceGroups []string) error {
	effVis := visGroup
	if effVis == "" {
		buVis, err := h.snapshots.GetBusinessUnitVisibilityGroup(ctx, buID)
		if err != nil {
			if errors.Is(err, planstore.ErrNotFound) {
				return errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
			}
			return err
		}
		effVis = buVis
	}
	if effVis == "" || !slices.Contains(principal.Groups, effVis) {
		return errorsx.New(errorsx.CodeForbidden, "visibility_group is outside caller groups")
	}
	for _, sg := range sourceGroups {
		if sg == "" || strings.TrimSpace(sg) != sg {
			continue
		}
		if !slices.Contains(principal.Groups, sg) {
			return errorsx.New(errorsx.CodeForbidden, "source_group is outside caller groups")
		}
	}
	return nil
}

func (h *Stage2Handler) checkExistingIdempotentPlanACL(ctx context.Context, principal identity.Principal, buID, operation, rawIdemKey string) error {
	if h.idem == nil {
		return nil
	}
	idemKey, err := txkit.ParseIdempotencyUUID(rawIdemKey)
	if err != nil {
		return nil
	}
	rec, found, err := h.idem.Get(ctx, auditstore.IdempotencyKey{
		PrincipalUserID: idempotencyPrincipalID(principal),
		BUID:            buID,
		Operation:       operation,
		Key:             idemKey,
	})
	if err != nil || !found {
		return err
	}
	planID := strings.TrimSpace(rec.AggregateID)
	if planID == "" {
		var cached struct {
			PlanID string `json:"plan_id"`
		}
		if err := json.Unmarshal(rec.ResponseBody, &cached); err == nil {
			planID = strings.TrimSpace(cached.PlanID)
		}
	}
	if planID == "" {
		return errorsx.New(errorsx.CodeForbidden, "unable to verify ACL for existing idempotent plan")
	}
	if _, err := h.planSvc.GetPlan(ctx, principal, buID, planID); err != nil {
		return err
	}
	return nil
}

func (h *Stage2Handler) verifyReplayedPlanACL(ctx context.Context, principal identity.Principal, buID string, res txkit.IdempotentReplayResult) error {
	if !res.Replayed {
		return nil
	}
	var cached struct {
		PlanID string `json:"plan_id"`
	}
	if err := json.Unmarshal(res.ResponseBody, &cached); err != nil || strings.TrimSpace(cached.PlanID) == "" {
		return errorsx.New(errorsx.CodeForbidden, "unable to verify ACL for replayed plan")
	}
	if _, err := h.planSvc.GetPlan(ctx, principal, buID, cached.PlanID); err != nil {
		return err
	}
	return nil
}
