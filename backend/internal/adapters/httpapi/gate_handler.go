package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/ports/auth"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// GateHandler serves high-risk GateDecision HTTP endpoints.
type GateHandler struct {
	svc        *appgate.Service
	idem       auditstore.IdempotencyStore
	authorizer auth.Authorizer
	resolver   PrincipalResolver
}

// NewGateHandler constructs a GateHandler.
func NewGateHandler(svc *appgate.Service, idem auditstore.IdempotencyStore, authorizer auth.Authorizer, resolver PrincipalResolver) *GateHandler {
	if resolver == nil {
		resolver = ContextPrincipalResolver{}
	}
	return &GateHandler{
		svc:        svc,
		idem:       idem,
		authorizer: authorizer,
		resolver:   resolver,
	}
}

// RegisterRoutes registers all P2 Gate routes on mux.
func (h *GateHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/gates", h.handleOpenGate)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/gates", h.handleListGates)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/gates/{gate_decision_id}", h.handleGetGate)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/gates/{gate_decision_id}/decisions", h.handleDecideGate)
}

func (h *GateHandler) authorizeAction(ctx context.Context, p identity.Principal, action, buID string, extra map[string]any) error {
	if h.authorizer == nil {
		return nil
	}
	err := h.authorizer.Allow(ctx, authz.IdentityFromPrincipal(p, extra), action, auth.Resource{Type: "gate", ID: buID})
	if err != nil {
		if errors.Is(err, auth.ErrForbidden) {
			return errorsx.New(errorsx.CodeForbidden, "forbidden for action "+action)
		}
		return err
	}
	return nil
}

func (h *GateHandler) handleOpenGate(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := resolvePrincipalAndCheckBU(h.resolver, r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	if !canWriteDecision(principal) {
		WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to open gates"))
		return
	}
	if err := h.authorizeAction(r.Context(), principal, "gate:open", buID, nil); err != nil {
		WriteProblem(w, r, err)
		return
	}

	serveIdempotentWrite(w, r, principal, buID, "open_gate", h.idem, gateIdempotentRunner(h.svc), func(rawBody []byte, expectedVer int64) (preparedWriteFunc, string, error) {
		var req openGateRequest
		fingerprint, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		if err := h.authorizeAction(r.Context(), principal, "gate:open", buID, map[string]any{"gate_id": req.GateID}); err != nil {
			return nil, "", err
		}
		actor, err := actorFromPrincipal(principal, "")
		if err != nil {
			return nil, "", err
		}
		bindings, err := decodeBindingEntries(req.Bindings)
		if err != nil {
			return nil, "", err
		}
		if parsedGateID, err := gate.ParseGateID(req.GateID); err == nil {
			if principal.IsAgent && (parsedGateID == gate.GateRoleGrant || parsedGateID == gate.GateDataErasure) {
				return nil, "", errorsx.New(errorsx.CodeForbidden, fmt.Sprintf("agents cannot open %s gate", parsedGateID))
			}
			if parsedGateID == gate.GateRoleGrant {
				if err := appgate.CheckRoleGrantOpenScope(buID, principal, bindings); err != nil {
					return nil, "", err
				}
			}
		}
		cmd := appgate.OpenGateCommand{
			BUID:                   buID,
			ExpectedVersion:        expectedVer,
			GateID:                 req.GateID,
			TargetAggregateType:    req.TargetAggregateType,
			TargetAggregateID:      req.TargetAggregateID,
			TargetAggregateVersion: req.TargetAggregateVersion,
			Bindings:               bindings,
			AuthorUserID:           principal.EffectiveOwnerID(),
			Actor:                  actor,
			Principal:              principal,
			CorrelationID:          r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			view, err := h.svc.OpenGateTx(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusCreated, toGateResponse(view), string(view.GateDecisionID), view.AggregateVersion, nil
		}, fingerprint, nil
	})
}

func (h *GateHandler) handleListGates(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := resolvePrincipalAndCheckBU(h.resolver, r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	queryGateID := strings.TrimSpace(r.URL.Query().Get("gate_id"))
	isAdmin := isPlatformAdminPrincipal(principal)
	if !canReadBusinessPlaintext(principal) && !isAdmin {
		WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to read gates"))
		return
	}
	var authzExtra map[string]any
	if isAdmin {
		effectiveGateID := queryGateID
		if effectiveGateID == "" {
			effectiveGateID = string(gate.GateRoleGrant)
		}
		authzExtra = map[string]any{"gate_id": effectiveGateID}
	}
	if err := h.authorizeAction(r.Context(), principal, "gate:read", buID, authzExtra); err != nil {
		WriteProblem(w, r, err)
		return
	}
	if isAdmin && queryGateID != "" && queryGateID != string(gate.GateRoleGrant) {
		WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "platform_admin cannot read business gates"))
		return
	}
	if isAdmin {
		queryGateID = string(gate.GateRoleGrant)
	}
	items, err := h.svc.ListGates(r.Context(), appgate.ListGatesQuery{
		BUID:              buID,
		GateID:            queryGateID,
		State:             r.URL.Query().Get("state"),
		TargetAggregateID: r.URL.Query().Get("target_aggregate_id"),
	})
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	respItems := make([]gateDecisionResponse, 0, len(items))
	for _, it := range items {
		if isAdmin && it.GateID != gate.GateRoleGrant {
			continue
		}
		respItems = append(respItems, toGateResponse(it))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": respItems})
}

func (h *GateHandler) handleGetGate(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := resolvePrincipalAndCheckBU(h.resolver, r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	isAdmin := isPlatformAdminPrincipal(principal)
	if !canReadBusinessPlaintext(principal) && !isAdmin {
		WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to read gates"))
		return
	}
	gdID := gate.GateDecisionID(strings.TrimSpace(r.PathValue("gate_decision_id")))
	view, err := h.svc.GetGate(r.Context(), buID, gdID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	if err := h.authorizeAction(r.Context(), principal, "gate:read", buID, map[string]any{
		"gate_id": string(view.GateID),
	}); err != nil {
		WriteProblem(w, r, err)
		return
	}
	if isAdmin && view.GateID != gate.GateRoleGrant {
		WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "platform_admin cannot read business gates"))
		return
	}
	w.Header().Set("ETag", fmt.Sprintf("\"%d\"", view.AggregateVersion))
	writeJSON(w, http.StatusOK, toGateResponse(view))
}

func (h *GateHandler) handleDecideGate(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := resolvePrincipalAndCheckBU(h.resolver, r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	if principal.IsAgent {
		WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "agents cannot approve or reject gates"))
		return
	}
	if principal.HasRole(identity.RoleAuditor) || principal.OwnerHasRole(identity.RoleAuditor) {
		WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "auditor role is strictly read-only"))
		return
	}

	gdID := gate.GateDecisionID(strings.TrimSpace(r.PathValue("gate_decision_id")))
	gateView, err := h.svc.GetGate(r.Context(), buID, gdID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}

	// Enforce AuthZ and SoD BEFORE reading/storing idempotency records.
	if err := h.authorizeAction(r.Context(), principal, "gate:decide", buID, map[string]any{
		"gate_id": string(gateView.GateID),
	}); err != nil {
		WriteProblem(w, r, err)
		return
	}
	if gateView.ForbidAuthorApproval {
		excludedAuthors, err := h.svc.ResolveExcludedAuthors(
			r.Context(),
			buID,
			gateView.TargetAggregateType,
			gateView.TargetAggregateID,
			gateView.TargetAggregateVersion,
			gateView.AuthorUserID,
		)
		if err != nil {
			WriteProblem(w, r, err)
			return
		}
		if slices.Contains(excludedAuthors, strings.TrimSpace(principal.UserID)) {
			WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "proposal author or modifier cannot approve or reject their own gate"))
			return
		}
	}

	serveIdempotentWrite(w, r, principal, buID, "decide_gate:"+string(gdID), h.idem, gateIdempotentRunner(h.svc), func(rawBody []byte, expectedVer int64) (preparedWriteFunc, string, error) {
		var req decideGateRequest
		fingerprint, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		if _, err := appgate.ResolveAndCheckDecideAuth(
			principal,
			req.ApproverRole,
			gateView.GateID,
			gateView.RequiredRoles,
			req.Decision,
			gateView.Bindings,
		); err != nil {
			return nil, "", err
		}

		cmd := appgate.DecideGateCommand{
			BUID:            buID,
			GateDecisionID:  gdID,
			ExpectedVersion: expectedVer,
			Decision:        req.Decision,
			ApproverRole:    req.ApproverRole,
			MFAVerified:     principal.MFAVerified,
			Note:            req.Note,
			Principal:       principal,
			CorrelationID:   r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			res, err := h.svc.DecideGateTx(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			if res.Drifted {
				curVer := res.View.AggregateVersion
				pd := gateDriftProblemDetails{
					ProblemDetails: ProblemDetails{
						Type:           problemBaseURI + "gate-target-drifted",
						Title:          http.StatusText(http.StatusConflict),
						Status:         http.StatusConflict,
						Detail:         res.DriftReason,
						Instance:       r.URL.Path,
						Code:           "GATE_TARGET_DRIFTED",
						AggregateID:    string(res.View.GateDecisionID),
						CurrentVersion: &curVer,
						CurrentETag:    fmt.Sprintf("\"%d\"", curVer),
					},
					GateState: string(res.View.State),
				}
				return http.StatusConflict, pd, string(res.View.GateDecisionID), curVer, nil
			}
			return http.StatusOK, toGateResponse(res.View), string(res.View.GateDecisionID), res.View.AggregateVersion, nil
		}, fingerprint, nil
	})
}

func gateIdempotentRunner(svc *appgate.Service) idempotentWriteRunner {
	return func(
		ctx context.Context,
		idem auditstore.IdempotencyStore,
		key auditstore.IdempotencyKey,
		fingerprint string,
		expiresAt time.Time,
		fn func(txCtx context.Context) (txkit.IdempotentActionResult, error),
	) (txkit.IdempotentReplayResult, error) {
		res, err := svc.ExecuteIdempotent(ctx, idem, key, fingerprint, expiresAt, func(txCtx context.Context) (appgate.IdempotentActionResult, error) {
			actionRes, err := fn(txCtx)
			if err != nil {
				return appgate.IdempotentActionResult{}, err
			}
			return appgate.IdempotentActionResult{
				Status:           actionRes.Status,
				ResponseBody:     actionRes.ResponseBody,
				AggregateID:      actionRes.AggregateID,
				ResultingVersion: actionRes.ResultingVersion,
			}, nil
		})
		if err != nil {
			return txkit.IdempotentReplayResult{}, err
		}
		return txkit.IdempotentReplayResult{
			Status:           res.Status,
			ResponseBody:     res.ResponseBody,
			ResultingVersion: res.ResultingVersion,
			Replayed:         res.Replayed,
		}, nil
	}
}
