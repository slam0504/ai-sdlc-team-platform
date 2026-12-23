package httpapi

import (
	"net/http"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appcollab "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
)

// CollabHandler serves Shared Collaborative AI Gateway HTTP endpoints.
type CollabHandler struct {
	svc      *appcollab.Service
	resolver PrincipalResolver
}

// NewCollabHandler constructs a CollabHandler.
func NewCollabHandler(svc *appcollab.Service, resolver PrincipalResolver) *CollabHandler {
	if resolver == nil {
		resolver = ContextPrincipalResolver{}
	}
	return &CollabHandler{svc: svc, resolver: resolver}
}

// RegisterRoutes registers P3 collaborative AI routes directly on mux.
func (h *CollabHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/collab/ask", h.handleAsk)
	mux.HandleFunc("GET /api/v1/collab/providers", h.handleProviders)
}

// RegisterProtectedRoutes registers P3 collaborative AI routes wrapped with authMW.
func (h *CollabHandler) RegisterProtectedRoutes(mux *http.ServeMux, authMW func(http.Handler) http.Handler) {
	if authMW == nil {
		h.RegisterRoutes(mux)
		return
	}
	mux.Handle("POST /api/v1/collab/ask", authMW(http.HandlerFunc(h.handleAsk)))
	mux.Handle("GET /api/v1/collab/providers", authMW(http.HandlerFunc(h.handleProviders)))
}

func (h *CollabHandler) handleAsk(w http.ResponseWriter, r *http.Request) {
	principal, err := h.resolver.ResolvePrincipal(r)
	if err != nil {
		if errorsx.CodeOf(err) == errorsx.CodeUnknown {
			err = errorsx.Wrap(errorsx.CodeUnauthorized, "authentication required", err)
		}
		WriteProblem(w, r, err)
		return
	}

	rawBody, err := readLimitedBody(r.Body)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	var req askRequest
	if _, err := decodeStrictJSON(rawBody, &req); err != nil {
		WriteProblem(w, r, err)
		return
	}

	ans, err := h.svc.Ask(r.Context(), appcollab.AskCommand{
		Principal:      principal,
		Question:       req.Question,
		RequestedBUIDs: req.BUIDs,
		MaxChunks:      req.MaxChunks,
	})
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toAskResponse(ans))
}

func (h *CollabHandler) handleProviders(w http.ResponseWriter, r *http.Request) {
	if _, err := h.resolver.ResolvePrincipal(r); err != nil {
		if errorsx.CodeOf(err) == errorsx.CodeUnknown {
			err = errorsx.Wrap(errorsx.CodeUnauthorized, "authentication required", err)
		}
		WriteProblem(w, r, err)
		return
	}

	status, err := h.svc.ProviderStatus(r.Context())
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, providerStatusResponse{
		ActiveProvider:      status.ActiveProvider,
		DefaultModel:        status.DefaultModel,
		RegisteredProviders: nonNilStrings(status.RegisteredProviders),
		Capabilities: capabilitiesResponse{
			Streaming:   status.Capabilities.Streaming,
			ToolCalling: status.Capabilities.ToolCalling,
			MaxContext:  status.Capabilities.MaxContext,
		},
	})
}

type askRequest struct {
	Question  string   `json:"question"`
	BUIDs     []string `json:"bu_ids"`
	MaxChunks int      `json:"max_chunks"`
}

type usageResponse struct {
	PromptTokens     int   `json:"prompt_tokens"`
	CompletionTokens int   `json:"completion_tokens"`
	LatencyMs        int64 `json:"latency_ms"`
}

type aclScopeResponse struct {
	UserID          string   `json:"user_id"`
	PermittedBUIDs  []string `json:"permitted_bu_ids"`
	PermittedGroups []string `json:"permitted_groups"`
	RequestedBUIDs  []string `json:"requested_bu_ids"`
}

type citationResponse struct {
	NodeID   string `json:"node_id"`
	BUID     string `json:"bu_id"`
	NodeType string `json:"node_type"`
	Title    string `json:"title"`
}

type askResponse struct {
	Answer          string             `json:"answer"`
	Provider        string             `json:"provider"`
	Model           string             `json:"model"`
	Usage           usageResponse      `json:"usage"`
	ACLScopeApplied aclScopeResponse   `json:"acl_scope_applied"`
	Citations       []citationResponse `json:"citations"`
	AnsweredAt      time.Time          `json:"answered_at"`
}

type capabilitiesResponse struct {
	Streaming   bool `json:"streaming"`
	ToolCalling bool `json:"tool_calling"`
	MaxContext  int  `json:"max_context"`
}

type providerStatusResponse struct {
	ActiveProvider      string               `json:"active_provider"`
	DefaultModel        string               `json:"default_model"`
	RegisteredProviders []string             `json:"registered_providers"`
	Capabilities        capabilitiesResponse `json:"capabilities"`
}

func toAskResponse(ans collab.Answer) askResponse {
	citations := make([]citationResponse, 0, len(ans.Citations))
	for _, c := range ans.Citations {
		citations = append(citations, citationResponse{
			NodeID:   c.NodeID,
			BUID:     c.BUID,
			NodeType: c.NodeType,
			Title:    c.Title,
		})
	}
	return askResponse{
		Answer:   ans.Answer,
		Provider: ans.Provider,
		Model:    ans.Model,
		Usage: usageResponse{
			PromptTokens:     ans.PromptTokens,
			CompletionTokens: ans.CompletionTokens,
			LatencyMs:        ans.LatencyMs,
		},
		ACLScopeApplied: aclScopeResponse{
			UserID:          ans.ACLScopeApplied.UserID,
			PermittedBUIDs:  nonNilStrings(ans.ACLScopeApplied.PermittedBUIDs),
			PermittedGroups: nonNilStrings(ans.ACLScopeApplied.PermittedGroups),
			RequestedBUIDs:  nonNilStrings(ans.ACLScopeApplied.RequestedBUIDs),
		},
		Citations:  citations,
		AnsweredAt: ans.AnsweredAt,
	}
}
