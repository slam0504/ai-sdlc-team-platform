package httpapi

import (
	"net/http"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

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
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/revisions", h.handleListNodeRevisions)
	mux.HandleFunc("PATCH /api/v1/business-units/{bu_id}/decision-nodes/{node_id}", h.handleReviseNode)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/confirm", h.handleConfirmLowRisk)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/low-risk-transitions", h.handleTransitionLowRisk)
	mux.HandleFunc("POST /api/v1/business-units/{bu_id}/impact-edges", h.handleCreateImpactEdge)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/impact-edges", h.handleListImpactEdges)
	mux.HandleFunc("GET /api/v1/audit/events", h.handleListAuditEvents)
	mux.HandleFunc("GET /api/v1/audit/verify-chain", h.handleVerifyChain)
}

func (h *DecisionHandler) authenticateAndAuthorizeRead(r *http.Request, buID string) (identity.Principal, error) {
	p, err := resolvePrincipalAndCheckBU(h.resolver, r, buID)
	if err != nil {
		return identity.Principal{}, err
	}
	if !canReadBusinessPlaintext(p) {
		return identity.Principal{}, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to read business plaintext")
	}
	return p, nil
}

func (h *DecisionHandler) authenticateAndAuthorizeWrite(r *http.Request, buID string) (identity.Principal, error) {
	p, err := resolvePrincipalAndCheckBU(h.resolver, r, buID)
	if err != nil {
		return identity.Principal{}, err
	}
	if !canWriteDecision(p) {
		return identity.Principal{}, errorsx.New(errorsx.CodeForbidden, "principal is not authorized to perform write operations")
	}
	return p, nil
}
