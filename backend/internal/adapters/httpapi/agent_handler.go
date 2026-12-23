package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// AgentHandler serves personal AI Agent profile, permitted BU list, and /goal handoff endpoints.
type AgentHandler struct {
	svc      *appagent.Service
	resolver PrincipalResolver
}

// NewAgentHandler constructs an AgentHandler.
func NewAgentHandler(svc *appagent.Service, resolver PrincipalResolver) *AgentHandler {
	if resolver == nil {
		resolver = ContextPrincipalResolver{}
	}
	return &AgentHandler{svc: svc, resolver: resolver}
}

// RegisterRoutes registers P4 routes on mux.
func (h *AgentHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/business-units", h.handleListBusinessUnits)
	mux.HandleFunc("GET /api/v1/me/agent-profile", h.handleGetProfile)
	mux.HandleFunc("PUT /api/v1/me/agent-profile", h.handleUpdateProfile)
	mux.HandleFunc("GET /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/handoff", h.handleGetHandoff)
}

// RegisterProtectedRoutes registers P4 routes wrapped with authMW.
func (h *AgentHandler) RegisterProtectedRoutes(mux *http.ServeMux, authMW func(http.Handler) http.Handler) {
	if authMW == nil {
		h.RegisterRoutes(mux)
		return
	}
	mux.Handle("GET /api/v1/business-units", authMW(http.HandlerFunc(h.handleListBusinessUnits)))
	mux.Handle("GET /api/v1/me/agent-profile", authMW(http.HandlerFunc(h.handleGetProfile)))
	mux.Handle("PUT /api/v1/me/agent-profile", authMW(http.HandlerFunc(h.handleUpdateProfile)))
	mux.Handle("GET /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/handoff", authMW(http.HandlerFunc(h.handleGetHandoff)))
}

func (h *AgentHandler) handleListBusinessUnits(w http.ResponseWriter, r *http.Request) {
	principal, err := h.resolver.ResolvePrincipal(r)
	if err != nil {
		if errorsx.CodeOf(err) == errorsx.CodeUnknown {
			err = errorsx.Wrap(errorsx.CodeUnauthorized, "authentication required", err)
		}
		WriteProblem(w, r, err)
		return
	}

	bus, err := h.svc.ListPermittedBusinessUnits(r.Context(), principal)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	items := make([]businessUnitResponse, 0, len(bus))
	for _, b := range bus {
		items = append(items, toBusinessUnitResponse(b))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *AgentHandler) handleGetProfile(w http.ResponseWriter, r *http.Request) {
	principal, err := h.resolver.ResolvePrincipal(r)
	if err != nil {
		if errorsx.CodeOf(err) == errorsx.CodeUnknown {
			err = errorsx.Wrap(errorsx.CodeUnauthorized, "authentication required", err)
		}
		WriteProblem(w, r, err)
		return
	}

	prof, err := h.svc.GetProfile(r.Context(), principal)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toProfileResponse(prof))
}

func (h *AgentHandler) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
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
	var req updateProfileRequest
	if _, err := decodeStrictJSON(rawBody, &req); err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, "invalid agent profile JSON payload"))
		return
	}

	prof, err := h.svc.UpdateProfile(r.Context(), principal, appagent.UpdateProfileCommand{
		AgentType:             req.AgentType,
		WorkspacePathTemplate: req.WorkspacePathTemplate,
		OutputFormat:          req.OutputFormat,
		EnabledTools:          req.EnabledTools,
		CustomConfig:          req.CustomConfig,
	})
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toProfileResponse(prof))
}

func (h *AgentHandler) handleGetHandoff(w http.ResponseWriter, r *http.Request) {
	principal, err := h.resolver.ResolvePrincipal(r)
	if err != nil {
		if errorsx.CodeOf(err) == errorsx.CodeUnknown {
			err = errorsx.Wrap(errorsx.CodeUnauthorized, "authentication required", err)
		}
		WriteProblem(w, r, err)
		return
	}

	buID := r.PathValue("bu_id")
	if err := decision.ValidateBUID(buID); err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, err.Error()))
		return
	}
	nodeID, err := decision.ParseNodeID(r.PathValue("node_id"))
	if err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, err.Error()))
		return
	}

	overrideType := strings.TrimSpace(r.URL.Query().Get("agent_type"))
	pkg, err := h.svc.BuildHandoff(r.Context(), principal, buID, nodeID, overrideType)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toHandoffResponse(pkg))
}

type businessUnitResponse struct {
	BUID            string    `json:"bu_id"`
	Name            string    `json:"name"`
	Description     string    `json:"description"`
	VisibilityGroup string    `json:"visibility_group"`
	CreatedAt       time.Time `json:"created_at"`
}

func toBusinessUnitResponse(b auditstore.BusinessUnitView) businessUnitResponse {
	return businessUnitResponse{
		BUID:            b.BUID,
		Name:            b.Name,
		Description:     b.Description,
		VisibilityGroup: b.VisibilityGroup,
		CreatedAt:       b.CreatedAt,
	}
}

type updateProfileRequest struct {
	AgentType             string            `json:"agent_type"`
	WorkspacePathTemplate string            `json:"workspace_path_template"`
	OutputFormat          string            `json:"output_format"`
	EnabledTools          []string          `json:"enabled_tools"`
	CustomConfig          map[string]string `json:"custom_config"`
}

type agentProfileResponse struct {
	UserID                string            `json:"user_id"`
	AgentType             string            `json:"agent_type"`
	WorkspacePathTemplate string            `json:"workspace_path_template"`
	OutputFormat          string            `json:"output_format"`
	EnabledTools          []string          `json:"enabled_tools"`
	CustomConfig          map[string]string `json:"custom_config"`
	UpdatedAt             time.Time         `json:"updated_at"`
}

func toProfileResponse(p agent.Profile) agentProfileResponse {
	cfg := p.CustomConfig
	if cfg == nil {
		cfg = map[string]string{}
	}
	return agentProfileResponse{
		UserID:                p.UserID,
		AgentType:             string(p.AgentType),
		WorkspacePathTemplate: p.WorkspacePathTemplate,
		OutputFormat:          string(p.OutputFormat),
		EnabledTools:          nonNilStrings(p.EnabledTools),
		CustomConfig:          cfg,
		UpdatedAt:             p.UpdatedAt,
	}
}

type handoffEdgeResponse struct {
	Direction  string `json:"direction"`
	EdgeType   string `json:"edge_type"`
	PeerNodeID string `json:"peer_node_id"`
	PeerTitle  string `json:"peer_title"`
	PeerState  string `json:"peer_state"`
}

type handoffGateResponse struct {
	GateDecisionID string `json:"gate_decision_id"`
	GateID         string `json:"gate_id"`
	State          string `json:"state"`
}

type handoffPackageResponse struct {
	AgentType        string                `json:"agent_type"`
	ConfigFileName   string                `json:"config_file_name"`
	ConfigSnippet    string                `json:"config_snippet"`
	CommandTemplate  string                `json:"command_template"`
	BUID             string                `json:"bu_id"`
	NodeID           string                `json:"node_id"`
	NodeType         string                `json:"node_type"`
	Title            string                `json:"title"`
	Summary          string                `json:"summary"`
	LifecycleState   string                `json:"lifecycle_state"`
	AggregateVersion int64                 `json:"aggregate_version"`
	WhySummaries     []string              `json:"why_summaries"`
	Rules            []string              `json:"rules"`
	CornerCases      []string              `json:"corner_cases"`
	RelatedEdges     []handoffEdgeResponse `json:"related_edges"`
	Gates            []handoffGateResponse `json:"gates"`
	MCPEndpoint      string                `json:"mcp_endpoint"`
	OutputFormat     string                `json:"output_format"`
	WorkBrief        string                `json:"work_brief"`
	GeneratedAt      time.Time             `json:"generated_at"`
}

func toHandoffResponse(pkg agent.HandoffPackage) handoffPackageResponse {
	edges := make([]handoffEdgeResponse, 0, len(pkg.RelatedEdges))
	for _, e := range pkg.RelatedEdges {
		edges = append(edges, handoffEdgeResponse{
			Direction:  e.Direction,
			EdgeType:   e.EdgeType,
			PeerNodeID: e.PeerNodeID,
			PeerTitle:  e.PeerTitle,
			PeerState:  e.PeerState,
		})
	}
	gates := make([]handoffGateResponse, 0, len(pkg.Gates))
	for _, g := range pkg.Gates {
		gates = append(gates, handoffGateResponse{
			GateDecisionID: g.GateDecisionID,
			GateID:         g.GateID,
			State:          g.State,
		})
	}
	return handoffPackageResponse{
		AgentType:        string(pkg.AgentType),
		ConfigFileName:   pkg.ConfigFileName,
		ConfigSnippet:    pkg.ConfigSnippet,
		CommandTemplate:  pkg.CommandTemplate,
		BUID:             pkg.BUID,
		NodeID:           pkg.NodeID,
		NodeType:         pkg.NodeType,
		Title:            pkg.Title,
		Summary:          pkg.Summary,
		LifecycleState:   pkg.LifecycleState,
		AggregateVersion: pkg.AggregateVersion,
		WhySummaries:     nonNilStrings(pkg.WhySummaries),
		Rules:            nonNilStrings(pkg.Rules),
		CornerCases:      nonNilStrings(pkg.CornerCases),
		RelatedEdges:     edges,
		Gates:            gates,
		MCPEndpoint:      pkg.MCPEndpoint,
		OutputFormat:     string(pkg.OutputFormat),
		WorkBrief:        pkg.WorkBrief,
		GeneratedAt:      pkg.GeneratedAt,
	}
}
