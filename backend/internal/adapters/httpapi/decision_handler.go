package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

var ifMatchPattern = regexp.MustCompile(`^"([0-9]+)"$`)

const maxRequestBodyBytes = 1 << 20

// PrincipalResolver resolves the authenticated Principal for an inbound HTTP request.
type PrincipalResolver interface {
	ResolvePrincipal(r *http.Request) (identity.Principal, error)
}

type principalCtxKey int

const keyPrincipal principalCtxKey = iota

// WithPrincipal attaches a Principal to ctx.
func WithPrincipal(ctx context.Context, p identity.Principal) context.Context {
	return context.WithValue(ctx, keyPrincipal, p)
}

// PrincipalFromContext retrieves the Principal attached to ctx.
func PrincipalFromContext(ctx context.Context) (identity.Principal, bool) {
	p, ok := ctx.Value(keyPrincipal).(identity.Principal)
	return p, ok
}

// ContextPrincipalResolver reads identity.Principal from the request context.
type ContextPrincipalResolver struct{}

func (ContextPrincipalResolver) ResolvePrincipal(r *http.Request) (identity.Principal, error) {
	p, ok := PrincipalFromContext(r.Context())
	if !ok || p.UserID == "" {
		return identity.Principal{}, errorsx.New(errorsx.CodeUnauthorized, "authentication required")
	}
	return p, nil
}

// DecisionHandler serves P1 DecisionNode, ImpactEdge, and Audit EventStore HTTP endpoints.
type DecisionHandler struct {
	svc      *appdecision.Service
	idem     auditstore.IdempotencyStore
	resolver PrincipalResolver
}

// NewDecisionHandler constructs a DecisionHandler.
func NewDecisionHandler(svc *appdecision.Service, idem auditstore.IdempotencyStore, resolver PrincipalResolver) *DecisionHandler {
	if resolver == nil {
		resolver = ContextPrincipalResolver{}
	}
	return &DecisionHandler{
		svc:      svc,
		idem:     idem,
		resolver: resolver,
	}
}

// RegisterRoutes registers all P1 decision and audit routes on mux.
func (h *DecisionHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/decision-nodes", h.handleCreateNode)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/decision-nodes", h.handleListNodes)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/decision-nodes/{node_id}", h.handleGetNode)
	mux.HandleFunc("PATCH /api/v1/business-units/{bu_id}/decision-nodes/{node_id}", h.handleReviseNode)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/confirm", h.handleConfirmLowRisk)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/low-risk-transitions", h.handleTransitionLowRisk)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/impact-edges", h.handleCreateImpactEdge)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/impact-edges", h.handleListImpactEdges)
	mux.HandleFunc("GET /api/v1/audit/events", h.handleListAuditEvents)
	mux.HandleFunc("GET /api/v1/audit/verify-chain", h.handleVerifyChain)
}

func (h *DecisionHandler) authenticateAndAuthorizeBU(r *http.Request, buID string) (identity.Principal, error) {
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

func (h *DecisionHandler) authenticateAndAuthorizeRead(r *http.Request, buID string) (identity.Principal, error) {
	p, err := h.authenticateAndAuthorizeBU(r, buID)
	if err != nil {
		return identity.Principal{}, err
	}
	if !canReadBusinessPlaintext(p) {
		return identity.Principal{}, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to read business plaintext")
	}
	return p, nil
}

func (h *DecisionHandler) authenticateAndAuthorizeWrite(r *http.Request, buID string) (identity.Principal, error) {
	p, err := h.authenticateAndAuthorizeBU(r, buID)
	if err != nil {
		return identity.Principal{}, err
	}
	if !canWriteDecision(p) {
		return identity.Principal{}, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to perform write operations")
	}
	return p, nil
}

func canReadBusinessPlaintext(p identity.Principal) bool {
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return false
	}
	if p.IsAgent && strings.TrimSpace(p.OwnerUserID) == "" {
		return false
	}
	return p.OwnerHasRole(identity.RoleSeller) ||
		p.OwnerHasRole(identity.RoleBuilder) ||
		p.OwnerHasRole(identity.RoleOperations) ||
		p.OwnerHasRole(identity.RoleBUOwner) ||
		p.OwnerHasRole(identity.RoleAuditor)
}

func canReadRawAuditEvents(p identity.Principal) bool {
	if p.IsAgent {
		return false
	}
	return canReadBusinessPlaintext(p)
}

func canVerifyAuditChain(p identity.Principal) bool {
	if p.IsAgent && strings.TrimSpace(p.OwnerUserID) == "" {
		return false
	}
	return p.OwnerHasRole(identity.RolePlatformAdmin) ||
		p.OwnerHasRole(identity.RoleAuditor) ||
		p.OwnerHasRole(identity.RoleSeller) ||
		p.OwnerHasRole(identity.RoleBuilder) ||
		p.OwnerHasRole(identity.RoleOperations) ||
		p.OwnerHasRole(identity.RoleBUOwner)
}

func canWriteDecision(p identity.Principal) bool {
	if p.HasRole(identity.RoleAuditor) || p.OwnerHasRole(identity.RoleAuditor) {
		return false
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return false
	}
	if p.IsAgent && strings.TrimSpace(p.OwnerUserID) == "" {
		return false
	}
	return p.OwnerHasRole(identity.RoleSeller) ||
		p.OwnerHasRole(identity.RoleBuilder) ||
		p.OwnerHasRole(identity.RoleOperations) ||
		p.OwnerHasRole(identity.RoleBUOwner)
}

func (h *DecisionHandler) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authenticateAndAuthorizeWrite(r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}

	h.handleWriteWithIdempotency(w, r, principal, buID, "create_decision_node", func(rawBody []byte, expectedVer int64) (func(context.Context) (int, any, string, int64, error), string, error) {
		var req createNodeRequest
		fingerprint, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		if req.BUID != "" && req.BUID != buID {
			return nil, "", errorsx.New(errorsx.CodeInvalidArgument, "body bu_id does not match path bu_id")
		}
		if req.InitialState != "" && req.InitialState != string(decision.StateProposed) {
			return nil, "", ddd.NewRuleViolation("INVALID_INITIAL_STATE", "initial_state must be Proposed")
		}
		actor, err := actorFromPrincipal(principal, "")
		if err != nil {
			return nil, "", err
		}
		ownerUserID := strings.TrimSpace(req.OwnerUserID)
		if ownerUserID == "" {
			ownerUserID = principal.EffectiveOwnerID()
		}
		ownerRole := strings.TrimSpace(req.OwnerRole)
		if ownerRole == "" {
			ownerRole = string(actor.Role)
		}
		cmd := appdecision.CreateNodeCommand{
			BUID:                  buID,
			ExpectedVersion:       expectedVer,
			NodeType:              req.NodeType,
			Title:                 req.Title,
			Summary:               req.Summary,
			OwnerUserID:           ownerUserID,
			OwnerRole:             ownerRole,
			ActivePayingCustomers: req.ActivePayingCustomers,
			VisibilityGroup:       req.VisibilityGroup,
			SpecDigest:            req.SpecDigest,
			CodeCommitSHA:         req.CodeCommitSHA,
			TaskRunID:             req.TaskRunID,
			WhyRefs:               toDomainWhyRefs(req.WhyRefs),
			Rules:                 req.Rules,
			CornerCases:           req.CornerCases,
			Actor:                 actor,
			CorrelationID:         r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			view, err := h.svc.CreateNodeTx(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusCreated, toNodeResponse(view), string(view.NodeID), view.AggregateVersion, nil
		}, fingerprint, nil
	})
}

func (h *DecisionHandler) handleListNodes(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	if _, err := h.authenticateAndAuthorizeRead(r, buID); err != nil {
		WriteProblem(w, r, err)
		return
	}
	items, err := h.svc.ListNodes(r.Context(), appdecision.ListNodesQuery{
		BUID:           buID,
		NodeType:       r.URL.Query().Get("node_type"),
		LifecycleState: r.URL.Query().Get("lifecycle_state"),
	})
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	respItems := make([]decisionNodeResponse, 0, len(items))
	for _, it := range items {
		respItems = append(respItems, toNodeResponse(it))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": respItems})
}

func (h *DecisionHandler) handleGetNode(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	if _, err := h.authenticateAndAuthorizeRead(r, buID); err != nil {
		WriteProblem(w, r, err)
		return
	}
	nodeID, err := decision.ParseNodeID(r.PathValue("node_id"))
	if err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, err.Error()))
		return
	}
	view, err := h.svc.GetNode(r.Context(), buID, nodeID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	w.Header().Set("ETag", fmt.Sprintf("\"%d\"", view.AggregateVersion))
	writeJSON(w, http.StatusOK, toNodeResponse(view))
}

func (h *DecisionHandler) handleReviseNode(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authenticateAndAuthorizeWrite(r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	nodeID, err := decision.ParseNodeID(r.PathValue("node_id"))
	if err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, err.Error()))
		return
	}

	h.handleWriteWithIdempotency(w, r, principal, buID, "revise_decision_node:"+string(nodeID), func(rawBody []byte, expectedVer int64) (func(context.Context) (int, any, string, int64, error), string, error) {
		var req reviseNodeRequest
		fingerprint, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		actor, err := actorFromPrincipal(principal, "")
		if err != nil {
			return nil, "", err
		}
		if principal.IsAgent || actor.Role == identity.RoleAgent {
			current, err := h.svc.GetNode(r.Context(), buID, nodeID)
			if err == nil && current.LifecycleState != decision.StateProposed {
				return nil, "", errorsx.New(errorsx.CodeForbidden, "agent can only revise Proposed decision nodes")
			}
			if err != nil && errorsx.CodeOf(err) != errorsx.CodeNotFound {
				return nil, "", err
			}
		}
		var whyRefs []decision.WhyReference
		if req.WhyRefs != nil {
			whyRefs = toDomainWhyRefs(req.WhyRefs)
		}
		cmd := appdecision.ReviseNodeCommand{
			BUID:                  buID,
			NodeID:                nodeID,
			ExpectedVersion:       expectedVer,
			Title:                 req.Title,
			Summary:               req.Summary,
			ActivePayingCustomers: req.ActivePayingCustomers,
			SpecDigest:            req.SpecDigest,
			CodeCommitSHA:         req.CodeCommitSHA,
			TaskRunID:             req.TaskRunID,
			WhyRefs:               whyRefs,
			Rules:                 req.Rules,
			CornerCases:           req.CornerCases,
			Actor:                 actor,
			CorrelationID:         r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			view, err := h.svc.ReviseNodeTx(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusOK, toNodeResponse(view), string(view.NodeID), view.AggregateVersion, nil
		}, fingerprint, nil
	})
}

func (h *DecisionHandler) handleConfirmLowRisk(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authenticateAndAuthorizeWrite(r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	if principal.IsAgent || !principal.HasRole(identity.RoleSeller) {
		WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "only seller role can confirm low-risk nodes"))
		return
	}
	nodeID, err := decision.ParseNodeID(r.PathValue("node_id"))
	if err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, err.Error()))
		return
	}

	h.handleWriteWithIdempotency(w, r, principal, buID, "confirm_low_risk:"+string(nodeID), func(rawBody []byte, expectedVer int64) (func(context.Context) (int, any, string, int64, error), string, error) {
		var req confirmLowRiskRequest
		fingerprint, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		if req.RiskTier != "" && req.RiskTier != string(decision.RiskLow) {
			return nil, "", ddd.NewRuleViolation("HIGH_RISK_REQUIRES_GATE", "confirm endpoint only allows risk_tier=low")
		}
		if req.TargetLifecycleState != "" && req.TargetLifecycleState != string(decision.StateActive) {
			return nil, "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "confirm endpoint only allows target_lifecycle_state=Active")
		}
		actor, err := actorFromPrincipal(principal, req.ConfirmedByRole)
		if err != nil {
			return nil, "", err
		}
		if actor.Role != identity.RoleSeller {
			return nil, "", errorsx.New(errorsx.CodeForbidden, "only seller role can confirm low-risk nodes")
		}
		cmd := appdecision.ConfirmLowRiskCommand{
			BUID:             buID,
			NodeID:           nodeID,
			ExpectedVersion:  expectedVer,
			ConfirmationNote: req.ConfirmationNote,
			WhyRefs:          toDomainWhyRefs(req.WhyRefs),
			Actor:            actor,
			CorrelationID:    r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			view, err := h.svc.ConfirmLowRiskTx(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusOK, toNodeResponse(view), string(view.NodeID), view.AggregateVersion, nil
		}, fingerprint, nil
	})
}

func (h *DecisionHandler) handleTransitionLowRisk(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authenticateAndAuthorizeWrite(r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	nodeID, err := decision.ParseNodeID(r.PathValue("node_id"))
	if err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, err.Error()))
		return
	}

	h.handleWriteWithIdempotency(w, r, principal, buID, "low_risk_transition:"+string(nodeID), func(rawBody []byte, expectedVer int64) (func(context.Context) (int, any, string, int64, error), string, error) {
		var req transitionLowRiskRequest
		fingerprint, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		actor, fromState, targetState, err := authorizeLowRiskTransition(principal, req)
		if err != nil {
			return nil, "", err
		}
		note := strings.TrimSpace(req.ConfirmationNote)
		if note == "" {
			note = strings.TrimSpace(req.Reason)
		}
		if note == "" {
			note = strings.TrimSpace(req.Note)
		}
		cmd := appdecision.TransitionLowRiskCommand{
			BUID:            buID,
			NodeID:          nodeID,
			ExpectedVersion: expectedVer,
			FromState:       fromState,
			TargetState:     targetState,
			Note:            note,
			Actor:           actor,
			CorrelationID:   r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			view, err := h.svc.TransitionLowRiskTx(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusOK, toNodeResponse(view), string(view.NodeID), view.AggregateVersion, nil
		}, fingerprint, nil
	})
}

func (h *DecisionHandler) handleCreateImpactEdge(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authenticateAndAuthorizeWrite(r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}

	h.handleWriteWithIdempotency(w, r, principal, buID, "create_impact_edge", func(rawBody []byte, expectedVer int64) (func(context.Context) (int, any, string, int64, error), string, error) {
		var req createImpactEdgeRequest
		fingerprint, err := decodeStrictJSON(rawBody, &req)
		if err != nil {
			return nil, "", err
		}
		if req.BUID != "" && req.BUID != buID {
			return nil, "", errorsx.New(errorsx.CodeInvalidArgument, "body bu_id does not match path bu_id")
		}
		srcID, err := decision.ParseNodeID(req.SourceNodeID)
		if err != nil {
			return nil, "", err
		}
		dstID, err := decision.ParseNodeID(req.TargetNodeID)
		if err != nil {
			return nil, "", err
		}
		actor, err := actorFromPrincipal(principal, "")
		if err != nil {
			return nil, "", err
		}
		cmd := appdecision.CreateImpactEdgeCommand{
			BUID:            buID,
			ExpectedVersion: expectedVer,
			SourceNodeID:    srcID,
			TargetNodeID:    dstID,
			EdgeType:        req.EdgeType,
			Actor:           actor,
			CorrelationID:   r.Header.Get("X-Correlation-Id"),
		}
		return func(txCtx context.Context) (int, any, string, int64, error) {
			edge, err := h.svc.CreateImpactEdgeTx(txCtx, cmd)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return http.StatusCreated, toEdgeResponse(edge), string(edge.ID), edge.AggregateVersion, nil
		}, fingerprint, nil
	})
}

func (h *DecisionHandler) handleListImpactEdges(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	if _, err := h.authenticateAndAuthorizeRead(r, buID); err != nil {
		WriteProblem(w, r, err)
		return
	}
	edges, err := h.svc.ListImpactEdges(r.Context(), buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	respItems := make([]impactEdgeResponse, 0, len(edges))
	for _, e := range edges {
		respItems = append(respItems, toEdgeResponse(e))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": respItems})
}

func (h *DecisionHandler) handleListAuditEvents(w http.ResponseWriter, r *http.Request) {
	principal, err := h.resolver.ResolvePrincipal(r)
	if err != nil {
		if errorsx.CodeOf(err) == errorsx.CodeUnknown {
			WriteProblem(w, r, errorsx.Wrap(errorsx.CodeUnauthorized, "authentication failed", err))
			return
		}
		WriteProblem(w, r, err)
		return
	}
	if !canReadRawAuditEvents(principal) {
		WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to read raw audit events"))
		return
	}
	buID := strings.TrimSpace(r.URL.Query().Get("bu_id"))
	if buID != "" {
		if err := decision.ValidateBUID(buID); err != nil {
			WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, err.Error()))
			return
		}
		if !principal.CanAccessBU(buID) {
			WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "access denied to business unit "+buID))
			return
		}
	}

	limit := 0
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 {
			WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, "limit must be a positive integer"))
			return
		}
		limit = parsed
	}

	events, head, err := h.svc.ListEvents(r.Context(), buID, limit)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}

	items := make([]eventEnvelopeResponse, 0, len(events))
	for _, ev := range events {
		if buID == "" && !principal.CanAccessBU(ev.BUID) {
			continue
		}
		items = append(items, toEventResponse(ev))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"last_event_seq": head.LastEventSeq,
		"last_hash":      head.LastHash,
		"items":          items,
	})
}

func (h *DecisionHandler) handleVerifyChain(w http.ResponseWriter, r *http.Request) {
	principal, err := h.resolver.ResolvePrincipal(r)
	if err != nil {
		if errorsx.CodeOf(err) == errorsx.CodeUnknown {
			WriteProblem(w, r, errorsx.Wrap(errorsx.CodeUnauthorized, "authentication failed", err))
			return
		}
		WriteProblem(w, r, err)
		return
	}
	if !canVerifyAuditChain(principal) {
		WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to verify audit chain"))
		return
	}
	res, err := h.svc.VerifyHashChain(r.Context())
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"valid":          res.Valid,
		"total_events":   res.TotalEvents,
		"last_event_seq": res.LastEventSeq,
		"last_hash":      res.LastHash,
		"broken_at_seq":  res.BrokenAtSeq,
		"failure_note":   res.FailureNote,
	})
}

type idempotentWriteRunner func(
	ctx context.Context,
	idem auditstore.IdempotencyStore,
	key auditstore.IdempotencyKey,
	fingerprint string,
	expiresAt time.Time,
	fn func(txCtx context.Context) (status int, body json.RawMessage, aggID string, version int64, err error),
) (status int, body json.RawMessage, version int64, err error)

func serveIdempotentWrite(
	w http.ResponseWriter,
	r *http.Request,
	principal identity.Principal,
	buID string,
	operation string,
	idem auditstore.IdempotencyStore,
	runner idempotentWriteRunner,
	prepare func(rawBody []byte, expectedVersion int64) (func(txCtx context.Context) (status int, resp any, aggID string, version int64, err error), string, error),
) {
	expectedVersion, idemKey, err := parseWriteHeaders(r)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	rawBody, err := readLimitedBody(r.Body)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}

	execInTx, fingerprint, err := prepare(rawBody, expectedVersion)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}

	scope := auditstore.IdempotencyKey{
		PrincipalUserID: idempotencyPrincipalID(principal),
		BUID:            buID,
		Operation:       operation,
		Key:             idemKey,
	}

	status, respBody, resultingVersion, err := runner(
		r.Context(),
		idem,
		scope,
		fingerprint,
		time.Now().UTC().Add(24*time.Hour),
		func(txCtx context.Context) (int, json.RawMessage, string, int64, error) {
			st, resp, aggID, version, err := execInTx(txCtx)
			if err != nil {
				return 0, nil, "", 0, err
			}
			respBytes, err := json.Marshal(resp)
			if err != nil {
				return 0, nil, "", 0, err
			}
			return st, canonicalJSONBytes(respBytes), aggID, version, nil
		},
	)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}

	if resultingVersion > 0 {
		w.Header().Set("ETag", fmt.Sprintf("\"%d\"", resultingVersion))
	}
	if status >= 400 {
		w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	w.WriteHeader(status)
	_, _ = w.Write(canonicalJSONBytes(respBody))
}

func (h *DecisionHandler) handleWriteWithIdempotency(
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
		res, err := h.svc.ExecuteIdempotent(ctx, idem, key, fingerprint, expiresAt, func(txCtx context.Context) (appdecision.IdempotentActionResult, error) {
			st, body, aggID, ver, err := fn(txCtx)
			if err != nil {
				return appdecision.IdempotentActionResult{}, err
			}
			return appdecision.IdempotentActionResult{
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

func idempotencyPrincipalID(p identity.Principal) string {
	if p.IsAgent {
		return "agent:" + p.OwnerUserID + ":" + p.UserID
	}
	return p.UserID
}

func readLimitedBody(body io.Reader) ([]byte, error) {
	rawBody, err := io.ReadAll(io.LimitReader(body, maxRequestBodyBytes+1))
	if err != nil {
		return nil, errorsx.Wrap(errorsx.CodeInvalidArgument, "failed to read request body", err)
	}
	if len(rawBody) > maxRequestBodyBytes {
		return nil, &payloadTooLargeError{limitBytes: maxRequestBodyBytes}
	}
	return rawBody, nil
}

func parseWriteHeaders(r *http.Request) (int64, string, error) {
	rawIfMatch := strings.TrimSpace(r.Header.Get("If-Match"))
	if rawIfMatch == "" || rawIfMatch == `"*"` || rawIfMatch == "*" {
		return 0, "", errorsx.New(errorsx.CodeInvalidArgument, "If-Match header is required and cannot be '*'")
	}
	matches := ifMatchPattern.FindStringSubmatch(rawIfMatch)
	if len(matches) != 2 {
		return 0, "", errorsx.New(errorsx.CodeInvalidArgument, "If-Match header must be a strong ETag matching ^\"[0-9]+\"$")
	}
	ver, err := strconv.ParseInt(matches[1], 10, 64)
	if err != nil || ver < 0 {
		return 0, "", errorsx.New(errorsx.CodeInvalidArgument, "If-Match version is invalid")
	}

	rawIdemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if rawIdemKey == "" {
		return 0, "", errorsx.New(errorsx.CodeInvalidArgument, "Idempotency-Key header is required")
	}
	parsedUUID, err := uuid.Parse(rawIdemKey)
	if err != nil {
		return 0, "", errorsx.New(errorsx.CodeInvalidArgument, "Idempotency-Key must be a valid UUID")
	}
	return ver, parsedUUID.String(), nil
}

func canonicalJSONBytes(raw []byte) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var val any
	if err := dec.Decode(&val); err == nil {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if encErr := enc.Encode(val); encErr == nil {
			return bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
		}
	}
	return trimmed
}

func hashRequestBody(raw []byte) string {
	canon := canonicalJSONBytes(raw)
	sum := sha256.Sum256(canon)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func validateStrictJSONObject(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return errorsx.New(errorsx.CodeInvalidArgument, "request body is required")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()

	tok, err := dec.Token()
	if err != nil {
		return errorsx.Wrap(errorsx.CodeInvalidArgument, "invalid JSON request body", err)
	}
	if tok != json.Delim('{') {
		return errorsx.New(errorsx.CodeInvalidArgument, "request body must be a JSON object")
	}
	if err := validateStrictJSONObjectBody(dec); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return errorsx.New(errorsx.CodeInvalidArgument, "request body must contain a single JSON value")
	}
	return nil
}

func validateStrictJSONObjectBody(dec *json.Decoder) error {
	seen := make(map[string]struct{})
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return errorsx.Wrap(errorsx.CodeInvalidArgument, "invalid JSON request body", err)
		}
		key, ok := keyTok.(string)
		if !ok {
			return errorsx.New(errorsx.CodeInvalidArgument, "invalid JSON object key")
		}
		lowerKey := strings.ToLower(key)
		if _, dup := seen[lowerKey]; dup {
			return errorsx.New(errorsx.CodeInvalidArgument, fmt.Sprintf("duplicate or ambiguous JSON key %q", key))
		}
		seen[lowerKey] = struct{}{}
		if err := validateStrictJSONValue(dec); err != nil {
			return err
		}
	}
	endTok, err := dec.Token()
	if err != nil || endTok != json.Delim('}') {
		return errorsx.New(errorsx.CodeInvalidArgument, "invalid JSON object terminator")
	}
	return nil
}

func validateStrictJSONValue(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return errorsx.Wrap(errorsx.CodeInvalidArgument, "invalid JSON request body", err)
	}
	switch tok {
	case json.Delim('{'):
		return validateStrictJSONObjectBody(dec)
	case json.Delim('['):
		for dec.More() {
			if err := validateStrictJSONValue(dec); err != nil {
				return err
			}
		}
		endTok, err := dec.Token()
		if err != nil || endTok != json.Delim(']') {
			return errorsx.New(errorsx.CodeInvalidArgument, "invalid JSON array terminator")
		}
		return nil
	default:
		return nil
	}
}

func decodeStrictJSON(raw []byte, dst any) (string, error) {
	if err := validateStrictJSONObject(raw); err != nil {
		return "", err
	}
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return "", errorsx.Wrap(errorsx.CodeInvalidArgument, "invalid JSON request body", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return "", errorsx.New(errorsx.CodeInvalidArgument, "request body must contain a single JSON value")
	}
	canonStruct, err := json.Marshal(dst)
	if err != nil {
		return "", errorsx.Wrap(errorsx.CodeInternal, "marshal canonical request", err)
	}
	return hashRequestBody(canonStruct), nil
}

func actorFromPrincipal(p identity.Principal, requestedRole string) (identity.Actor, error) {
	if !p.IsAgent && len(p.Roles) == 0 {
		return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "principal has no assigned roles")
	}
	role := p.PrimaryRole()
	if strings.TrimSpace(requestedRole) != "" {
		parsed, err := identity.ParseRole(requestedRole)
		if err != nil {
			return identity.Actor{}, err
		}
		if !p.HasRole(parsed) {
			return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "principal does not hold role "+string(parsed))
		}
		role = parsed
	}
	via := p.Via
	if !via.IsValid() {
		via = identity.ViaWeb
	}
	return identity.NewActor(p.UserID, role, via, p.OwnerUserID)
}

func actorForAllowedRoles(p identity.Principal, requestedRole string, allowedHumanRoles []identity.Role, allowAgent bool) (identity.Actor, error) {
	if !p.IsAgent && len(p.Roles) == 0 {
		return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "principal has no assigned roles")
	}
	via := p.Via
	if !via.IsValid() {
		via = identity.ViaWeb
	}

	if p.IsAgent {
		if !allowAgent {
			return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "agent role is not allowed for this transition")
		}
		if strings.TrimSpace(requestedRole) != "" {
			parsed, err := identity.ParseRole(requestedRole)
			if err != nil {
				return identity.Actor{}, err
			}
			if parsed != identity.RoleAgent {
				return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "agent principal cannot assume role "+string(parsed))
			}
		}
		hasOwnerRole := false
		for _, r := range allowedHumanRoles {
			if p.OwnerHasRole(r) {
				hasOwnerRole = true
				break
			}
		}
		if !hasOwnerRole {
			return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "agent owner does not hold an allowed role for this transition")
		}
		return identity.NewActor(p.UserID, identity.RoleAgent, via, p.OwnerUserID)
	}

	if strings.TrimSpace(requestedRole) != "" {
		parsed, err := identity.ParseRole(requestedRole)
		if err != nil {
			return identity.Actor{}, err
		}
		if !p.HasRole(parsed) {
			return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "principal does not hold role "+string(parsed))
		}
		if !slices.Contains(allowedHumanRoles, parsed) {
			return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "role "+string(parsed)+" is not allowed for this transition")
		}
		return identity.NewActor(p.UserID, parsed, via, p.OwnerUserID)
	}

	for _, r := range p.Roles {
		if slices.Contains(allowedHumanRoles, r) {
			return identity.NewActor(p.UserID, r, via, p.OwnerUserID)
		}
	}
	return identity.Actor{}, errorsx.New(errorsx.CodeForbidden, "principal does not hold any allowed role for this transition")
}

func authorizeLowRiskTransition(principal identity.Principal, req transitionLowRiskRequest) (identity.Actor, decision.LifecycleState, decision.LifecycleState, error) {
	if req.RiskTier != "" && req.RiskTier != string(decision.RiskLow) {
		return identity.Actor{}, "", "", ddd.NewRuleViolation("HIGH_RISK_REQUIRES_GATE", "low-risk-transitions only allows risk_tier=low")
	}
	if principal.HasRole(identity.RoleAuditor) || principal.OwnerHasRole(identity.RoleAuditor) {
		return identity.Actor{}, "", "", errorsx.New(errorsx.CodeForbidden, "auditor role is strictly read-only")
	}

	action := strings.TrimSpace(req.DecisionAction)
	fromState := decision.LifecycleState(strings.TrimSpace(req.FromLifecycleState))
	target := decision.LifecycleState(strings.TrimSpace(req.TargetLifecycleState))

	if action == "" {
		switch target {
		case decision.StateActive:
			action = "keep"
		case decision.StateSuperseded:
			action = "update"
		case decision.StateDropped:
			action = "drop"
		case decision.StateStale:
			action = "mark_stale"
		case decision.StateLikelyOverturned:
			action = "mark_likely_overturned"
		}
	}

	var (
		allowedFromStates []decision.LifecycleState
		allowedHumanRoles []identity.Role
		allowAgent        bool
	)

	switch action {
	case "keep":
		if target == "" {
			target = decision.StateActive
		} else if target != decision.StateActive {
			return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "keep requires target_lifecycle_state=Active")
		}
		if principal.IsAgent {
			return identity.Actor{}, "", "", errorsx.New(errorsx.CodeForbidden, "agent cannot execute keep transition")
		}
		allowedFromStates = []decision.LifecycleState{decision.StateStale, decision.StateLikelyOverturned}
	case "update":
		if target == "" {
			target = decision.StateSuperseded
		} else if target != decision.StateSuperseded {
			return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "update requires target_lifecycle_state=Superseded")
		}
		if principal.IsAgent {
			return identity.Actor{}, "", "", errorsx.New(errorsx.CodeForbidden, "agent cannot execute update transition")
		}
		allowedFromStates = []decision.LifecycleState{decision.StateStale}
		allowedHumanRoles = []identity.Role{identity.RoleBuilder, identity.RoleSeller}
	case "drop":
		if target == "" {
			target = decision.StateDropped
		} else if target != decision.StateDropped {
			return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "drop requires target_lifecycle_state=Dropped")
		}
		if principal.IsAgent {
			return identity.Actor{}, "", "", errorsx.New(errorsx.CodeForbidden, "agent cannot execute drop transition")
		}
		allowedFromStates = []decision.LifecycleState{decision.StateStale, decision.StateLikelyOverturned}
		allowedHumanRoles = []identity.Role{identity.RoleBuilder, identity.RoleSeller}
	case "mark_stale":
		if target == "" {
			target = decision.StateStale
		} else if target != decision.StateStale {
			return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "mark_stale requires target_lifecycle_state=Stale")
		}
		allowedFromStates = []decision.LifecycleState{decision.StateActive}
		allowedHumanRoles = []identity.Role{identity.RoleBuilder, identity.RoleOperations}
		allowAgent = true
	case "mark_likely_overturned":
		if target == "" {
			target = decision.StateLikelyOverturned
		} else if target != decision.StateLikelyOverturned {
			return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "mark_likely_overturned requires target_lifecycle_state=LikelyOverturned")
		}
		allowedFromStates = []decision.LifecycleState{decision.StateActive}
		allowedHumanRoles = []identity.Role{identity.RoleSeller, identity.RoleOperations}
		allowAgent = true
	case "":
		if principal.IsAgent {
			return identity.Actor{}, "", "", errorsx.New(errorsx.CodeForbidden, "agent cannot execute unspecified transition")
		}
		return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "decision_action or target_lifecycle_state is required")
	default:
		if principal.IsAgent {
			return identity.Actor{}, "", "", errorsx.New(errorsx.CodeForbidden, "agent cannot execute unsupported transition")
		}
		return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "unsupported decision_action: "+action)
	}

	if fromState == "" {
		return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_TRANSITION_STATE", "from_lifecycle_state is required")
	}
	if !fromState.IsValid() || fromState.IsTerminal() || !slices.Contains(allowedFromStates, fromState) {
		return identity.Actor{}, "", "", ddd.NewRuleViolation("INVALID_TRANSITION_STATE", fmt.Sprintf("invalid from_lifecycle_state %q for action %s", fromState, action))
	}

	if action == "keep" {
		switch fromState {
		case decision.StateStale:
			allowedHumanRoles = []identity.Role{identity.RoleBuilder, identity.RoleSeller}
		case decision.StateLikelyOverturned:
			allowedHumanRoles = []identity.Role{identity.RoleSeller, identity.RoleBUOwner}
		}
	}

	actor, err := actorForAllowedRoles(principal, req.ActorRole, allowedHumanRoles, allowAgent)
	if err != nil {
		return identity.Actor{}, "", "", err
	}
	return actor, fromState, target, nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

type whyRefDTO struct {
	SourceType        string    `json:"source_type"`
	SnapshotCASDigest string    `json:"snapshot_cas_digest"`
	SourceID          string    `json:"source_id,omitempty"`
	Summary           string    `json:"summary"`
	CapturedAt        time.Time `json:"captured_at"`
}

func toDomainWhyRefs(in []whyRefDTO) []decision.WhyReference {
	if len(in) == 0 {
		return nil
	}
	out := make([]decision.WhyReference, 0, len(in))
	for _, r := range in {
		out = append(out, decision.WhyReference{
			SourceType:        r.SourceType,
			SnapshotCASDigest: r.SnapshotCASDigest,
			SourceID:          r.SourceID,
			Summary:           r.Summary,
			CapturedAt:        r.CapturedAt,
		})
	}
	return out
}

func fromDomainWhyRefs(in []decision.WhyReference) []whyRefDTO {
	if len(in) == 0 {
		return nil
	}
	out := make([]whyRefDTO, 0, len(in))
	for _, r := range in {
		out = append(out, whyRefDTO{
			SourceType:        r.SourceType,
			SnapshotCASDigest: r.SnapshotCASDigest,
			SourceID:          r.SourceID,
			Summary:           r.Summary,
			CapturedAt:        r.CapturedAt,
		})
	}
	return out
}

type createNodeRequest struct {
	BUID                  string      `json:"bu_id"`
	NodeType              string      `json:"node_type"`
	InitialState          string      `json:"initial_state"`
	Title                 string      `json:"title"`
	Summary               string      `json:"summary"`
	OwnerUserID           string      `json:"owner_user_id"`
	OwnerRole             string      `json:"owner_role"`
	ActivePayingCustomers int         `json:"active_paying_customers"`
	VisibilityGroup       string      `json:"visibility_group"`
	SpecDigest            string      `json:"spec_digest"`
	CodeCommitSHA         string      `json:"code_commit_sha"`
	TaskRunID             string      `json:"taskrun_id"`
	WhyRefs               []whyRefDTO `json:"why_refs"`
	Rules                 []string    `json:"rules"`
	CornerCases           []string    `json:"corner_cases"`
}

type reviseNodeRequest struct {
	Title                 *string     `json:"title"`
	Summary               *string     `json:"summary"`
	ActivePayingCustomers *int        `json:"active_paying_customers"`
	SpecDigest            *string     `json:"spec_digest"`
	CodeCommitSHA         *string     `json:"code_commit_sha"`
	TaskRunID             *string     `json:"taskrun_id"`
	WhyRefs               []whyRefDTO `json:"why_refs"`
	Rules                 []string    `json:"rules"`
	CornerCases           []string    `json:"corner_cases"`
}

type confirmLowRiskRequest struct {
	ConfirmedByRole      string      `json:"confirmed_by_role"`
	RiskTier             string      `json:"risk_tier"`
	TargetLifecycleState string      `json:"target_lifecycle_state"`
	ConfirmationNote     string      `json:"confirmation_note"`
	WhyRefs              []whyRefDTO `json:"why_refs"`
}

type transitionLowRiskRequest struct {
	DecisionAction       string `json:"decision_action"`
	FromLifecycleState   string `json:"from_lifecycle_state"`
	TargetLifecycleState string `json:"target_lifecycle_state"`
	RiskTier             string `json:"risk_tier"`
	ActorRole            string `json:"actor_role"`
	ConfirmationNote     string `json:"confirmation_note"`
	Reason               string `json:"reason"`
	Note                 string `json:"note"`
}

type createImpactEdgeRequest struct {
	BUID         string `json:"bu_id"`
	SourceNodeID string `json:"source_node_id"`
	TargetNodeID string `json:"target_node_id"`
	EdgeType     string `json:"edge_type"`
}

type decisionNodeResponse struct {
	NodeID                string      `json:"node_id"`
	BUID                  string      `json:"bu_id"`
	NodeType              string      `json:"node_type"`
	LifecycleState        string      `json:"lifecycle_state"`
	RiskTier              string      `json:"risk_tier"`
	AggregateVersion      int64       `json:"aggregate_version"`
	Title                 string      `json:"title"`
	Summary               string      `json:"summary"`
	OwnerUserID           string      `json:"owner_user_id"`
	OwnerRole             string      `json:"owner_role"`
	ActivePayingCustomers int         `json:"active_paying_customers"`
	VisibilityGroup       string      `json:"visibility_group,omitempty"`
	SpecDigest            string      `json:"spec_digest,omitempty"`
	CodeCommitSHA         string      `json:"code_commit_sha,omitempty"`
	TaskRunID             string      `json:"taskrun_id,omitempty"`
	WhyRefs               []whyRefDTO `json:"why_refs,omitempty"`
	Rules                 []string    `json:"rules,omitempty"`
	CornerCases           []string    `json:"corner_cases,omitempty"`
	StaleReason           string      `json:"stale_reason,omitempty"`
	CreatedAt             time.Time   `json:"created_at"`
	UpdatedAt             time.Time   `json:"updated_at"`
}

func toNodeResponse(v auditstore.DecisionNodeView) decisionNodeResponse {
	return decisionNodeResponse{
		NodeID:                string(v.NodeID),
		BUID:                  v.BUID,
		NodeType:              string(v.NodeType),
		LifecycleState:        string(v.LifecycleState),
		RiskTier:              string(v.RiskTier),
		AggregateVersion:      v.AggregateVersion,
		Title:                 v.Title,
		Summary:               v.Summary,
		OwnerUserID:           v.OwnerUserID,
		OwnerRole:             string(v.OwnerRole),
		ActivePayingCustomers: v.ActivePayingCustomers,
		VisibilityGroup:       v.VisibilityGroup,
		SpecDigest:            v.SpecDigest,
		CodeCommitSHA:         v.CodeCommitSHA,
		TaskRunID:             v.TaskRunID,
		WhyRefs:               fromDomainWhyRefs(v.WhyRefs),
		Rules:                 v.Rules,
		CornerCases:           v.CornerCases,
		StaleReason:           v.StaleReason,
		CreatedAt:             v.CreatedAt,
		UpdatedAt:             v.UpdatedAt,
	}
}

type impactEdgeResponse struct {
	EdgeID           string    `json:"edge_id"`
	BUID             string    `json:"bu_id"`
	SourceNodeID     string    `json:"source_node_id"`
	TargetNodeID     string    `json:"target_node_id"`
	EdgeType         string    `json:"edge_type"`
	AggregateVersion int64     `json:"aggregate_version"`
	IsActive         bool      `json:"is_active"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func toEdgeResponse(e decision.ImpactEdge) impactEdgeResponse {
	return impactEdgeResponse{
		EdgeID:           string(e.ID),
		BUID:             e.BUID,
		SourceNodeID:     string(e.SourceNodeID),
		TargetNodeID:     string(e.TargetNodeID),
		EdgeType:         string(e.EdgeType),
		AggregateVersion: e.AggregateVersion,
		IsActive:         e.IsActive,
		UpdatedAt:        e.UpdatedAt,
	}
}

type actorResponse struct {
	UserID      string `json:"user_id"`
	Role        string `json:"role"`
	Via         string `json:"via"`
	OwnerUserID string `json:"owner_user_id,omitempty"`
}

type eventEnvelopeResponse struct {
	EventSeq         int64           `json:"event_seq"`
	EventID          string          `json:"event_id"`
	BUID             string          `json:"bu_id"`
	AggregateType    string          `json:"aggregate_type"`
	AggregateID      string          `json:"aggregate_id"`
	AggregateVersion int64           `json:"aggregate_version"`
	EventType        string          `json:"event_type"`
	SchemaVersion    int             `json:"schema_version"`
	OccurredAt       time.Time       `json:"occurred_at"`
	Actor            actorResponse   `json:"actor"`
	CausationID      string          `json:"causation_id"`
	CorrelationID    string          `json:"correlation_id"`
	PIIClass         string          `json:"pii_class"`
	PrevHash         string          `json:"prev_hash"`
	Hash             string          `json:"hash"`
	Payload          json.RawMessage `json:"payload"`
}

func toEventResponse(ev auditstore.EventEnvelope) eventEnvelopeResponse {
	return eventEnvelopeResponse{
		EventSeq:         ev.EventSeq,
		EventID:          ev.EventID,
		BUID:             ev.BUID,
		AggregateType:    ev.AggregateType,
		AggregateID:      ev.AggregateID,
		AggregateVersion: ev.AggregateVersion,
		EventType:        ev.EventType,
		SchemaVersion:    ev.SchemaVersion,
		OccurredAt:       ev.OccurredAt,
		Actor: actorResponse{
			UserID:      ev.Actor.UserID,
			Role:        string(ev.Actor.Role),
			Via:         string(ev.Actor.Via),
			OwnerUserID: ev.Actor.OwnerUserID,
		},
		CausationID:   ev.CausationID,
		CorrelationID: ev.CorrelationID,
		PIIClass:      ev.PIIClass,
		PrevHash:      ev.PrevHash,
		Hash:          ev.Hash,
		Payload:       ev.Payload,
	}
}
