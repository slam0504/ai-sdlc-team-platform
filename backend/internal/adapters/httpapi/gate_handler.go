package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/ports/auth"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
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

func (h *GateHandler) resolveAndCheckBU(r *http.Request, buID string) (identity.Principal, error) {
	p, err := h.resolver.ResolvePrincipal(r)
	if err != nil {
		if errorsx.CodeOf(err) == errorsx.CodeUnknown {
			return identity.Principal{}, errorsx.Wrap(errorsx.CodeUnauthorized, "authentication failed", err)
		}
		return identity.Principal{}, err
	}
	if err := decision.ValidateBUID(buID); err != nil {
		return identity.Principal{}, errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	if !p.CanAccessBU(buID) {
		return identity.Principal{}, errorsx.New(errorsx.CodeForbidden, "access denied to business unit "+buID)
	}
	return p, nil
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
	principal, err := h.resolveAndCheckBU(r, buID)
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

	h.handleWriteWithIdempotency(w, r, principal, buID, "open_gate", func(rawBody []byte, expectedVer int64) (func(context.Context) (int, any, string, int64, error), string, error) {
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

func isPlatformAdminPrincipal(p identity.Principal) bool {
	return p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin)
}

func (h *GateHandler) handleListGates(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.resolveAndCheckBU(r, buID)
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
	principal, err := h.resolveAndCheckBU(r, buID)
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

type gateDriftProblemDetails struct {
	ProblemDetails
	GateState string `json:"gate_state,omitempty"`
}

func (h *GateHandler) handleDecideGate(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.resolveAndCheckBU(r, buID)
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

	h.handleWriteWithIdempotency(w, r, principal, buID, "decide_gate:"+string(gdID), func(rawBody []byte, expectedVer int64) (func(context.Context) (int, any, string, int64, error), string, error) {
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

func (h *GateHandler) handleWriteWithIdempotency(
	w http.ResponseWriter,
	r *http.Request,
	principal identity.Principal,
	buID string,
	operation string,
	prepare func(rawBody []byte, expectedVersion int64) (func(txCtx context.Context) (status int, resp any, aggID string, version int64, err error), string, error),
) {
	serveIdempotentWrite(w, r, principal, buID, operation, h.idem, func(
		ctx context.Context,
		idem auditstore.IdempotencyStore,
		key auditstore.IdempotencyKey,
		fingerprint string,
		expiresAt time.Time,
		fn func(txCtx context.Context) (int, json.RawMessage, string, int64, error),
	) (int, json.RawMessage, int64, error) {
		res, err := h.svc.ExecuteIdempotent(ctx, idem, key, fingerprint, expiresAt, func(txCtx context.Context) (appgate.IdempotentActionResult, error) {
			st, body, aggID, ver, err := fn(txCtx)
			if err != nil {
				return appgate.IdempotentActionResult{}, err
			}
			return appgate.IdempotentActionResult{
				Status:           st,
				ResponseBody:     body,
				AggregateID:      aggID,
				ResultingVersion: ver,
			}, nil
		})
		if err != nil {
			return 0, nil, 0, err
		}
		return res.Status, res.ResponseBody, res.ResultingVersion, nil
	}, prepare)
}

type openGateRequest struct {
	GateID                 string          `json:"gate_id"`
	TargetAggregateType    string          `json:"target_aggregate_type"`
	TargetAggregateID      string          `json:"target_aggregate_id"`
	TargetAggregateVersion int64           `json:"target_aggregate_version"`
	Bindings               json.RawMessage `json:"bindings"`
}

func decodeBindingEntries(raw json.RawMessage) ([]gate.BindingEntry, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return nil, errorsx.Wrap(errorsx.CodeInvalidArgument, "bindings must be a JSON object", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errorsx.New(errorsx.CodeInvalidArgument, "bindings must contain a single JSON object")
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	entries := make([]gate.BindingEntry, 0, len(keys))
	for _, k := range keys {
		if strings.TrimSpace(k) != k {
			return nil, ddd.NewRuleViolation("INVALID_BINDING_KEY", fmt.Sprintf("binding key %q must not have leading or trailing whitespace", k))
		}
		switch v := obj[k].(type) {
		case string:
			entries = append(entries, gate.BindingEntry{
				Key:         k,
				Kind:        gate.BindingKindString,
				StringValue: v,
			})
		case json.Number:
			n, err := v.Int64()
			if err != nil {
				return nil, errorsx.New(errorsx.CodeInvalidArgument, fmt.Sprintf("binding %q numeric value must be an integer", k))
			}
			entries = append(entries, gate.BindingEntry{
				Key:      k,
				Kind:     gate.BindingKindInt,
				IntValue: int(n),
			})
		default:
			return nil, errorsx.New(errorsx.CodeInvalidArgument, fmt.Sprintf("binding %q must be a string or integer", k))
		}
	}
	return entries, nil
}

type decideGateRequest struct {
	Decision     string `json:"decision"`
	ApproverRole string `json:"approver_role"`
	MFAVerified  bool   `json:"mfa_verified"`
	Note         string `json:"note"`
}

type approvalRecordDTO struct {
	ApproverUserID string    `json:"approver_user_id"`
	ApproverRole   string    `json:"approver_role"`
	Decision       string    `json:"decision"`
	MFAVerified    bool      `json:"mfa_verified"`
	Note           string    `json:"note,omitempty"`
	DecidedAt      time.Time `json:"decided_at"`
}

type gateDecisionResponse struct {
	GateDecisionID         string              `json:"gate_decision_id"`
	BUID                   string              `json:"bu_id"`
	GateID                 string              `json:"gate_id"`
	State                  string              `json:"state"`
	TargetAggregateType    string              `json:"target_aggregate_type"`
	TargetAggregateID      string              `json:"target_aggregate_id"`
	TargetAggregateVersion int64               `json:"target_aggregate_version"`
	AuthorUserID           string              `json:"author_user_id"`
	ForbidAuthorApproval   bool                `json:"forbid_author_approval"`
	MinApprovers           int                 `json:"min_approvers"`
	RequiredRoles          []string            `json:"required_roles"`
	MandatoryRoles         []string            `json:"mandatory_roles,omitempty"`
	Approvals              []approvalRecordDTO `json:"approvals"`
	Bindings               map[string]any      `json:"bindings,omitempty"`
	ExpiresAt              time.Time           `json:"expires_at"`
	AggregateVersion       int64               `json:"aggregate_version"`
	CreatedAt              time.Time           `json:"created_at"`
	UpdatedAt              time.Time           `json:"updated_at"`
}

func toGateResponse(v auditstore.GateDecisionView) gateDecisionResponse {
	reqRoles := make([]string, 0, len(v.RequiredRoles))
	for _, r := range v.RequiredRoles {
		reqRoles = append(reqRoles, string(r))
	}
	mandRoles := make([]string, 0, len(v.MandatoryRoles))
	for _, r := range v.MandatoryRoles {
		mandRoles = append(mandRoles, string(r))
	}
	approvals := make([]approvalRecordDTO, 0, len(v.Approvals))
	for _, a := range v.Approvals {
		approvals = append(approvals, approvalRecordDTO{
			ApproverUserID: a.ApproverUserID,
			ApproverRole:   string(a.ApproverRole),
			Decision:       string(a.Decision),
			MFAVerified:    a.MFAVerified,
			Note:           a.Note,
			DecidedAt:      a.DecidedAt,
		})
	}
	return gateDecisionResponse{
		GateDecisionID:         string(v.GateDecisionID),
		BUID:                   v.BUID,
		GateID:                 string(v.GateID),
		State:                  string(v.State),
		TargetAggregateType:    v.TargetAggregateType,
		TargetAggregateID:      v.TargetAggregateID,
		TargetAggregateVersion: v.TargetAggregateVersion,
		AuthorUserID:           v.AuthorUserID,
		ForbidAuthorApproval:   v.ForbidAuthorApproval,
		MinApprovers:           v.MinApprovers,
		RequiredRoles:          reqRoles,
		MandatoryRoles:         mandRoles,
		Approvals:              approvals,
		Bindings:               v.Bindings,
		ExpiresAt:              v.ExpiresAt,
		AggregateVersion:       v.AggregateVersion,
		CreatedAt:              v.CreatedAt,
		UpdatedAt:              v.UpdatedAt,
	}
}
