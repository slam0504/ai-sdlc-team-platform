package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
)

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

type nodeRevisionResponse struct {
	Version     int64     `json:"version"`
	EventType   string    `json:"event_type"`
	ActorUserID string    `json:"actor_user_id"`
	ActorRole   string    `json:"actor_role"`
	OccurredAt  time.Time `json:"occurred_at"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary"`
	Rules       []string  `json:"rules"`
	CornerCases []string  `json:"corner_cases"`
}

func (h *DecisionHandler) handleListNodeRevisions(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authenticateAndAuthorizeRead(r, buID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	nodeID, err := decision.ParseNodeID(r.PathValue("node_id"))
	if err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeInvalidArgument, err.Error()))
		return
	}
	revisions, err := h.svc.ListNodeRevisions(r.Context(), principal, buID, nodeID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	items := make([]nodeRevisionResponse, 0, len(revisions))
	for _, rev := range revisions {
		items = append(items, nodeRevisionResponse{
			Version:     rev.Version,
			EventType:   rev.EventType,
			ActorUserID: rev.ActorUserID,
			ActorRole:   rev.ActorRole,
			OccurredAt:  rev.OccurredAt.UTC(),
			Title:       rev.Title,
			Summary:     rev.Summary,
			Rules:       nonNilStrings(rev.Rules),
			CornerCases: nonNilStrings(rev.CornerCases),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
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
	principal, err := resolvePrincipalOrUnauthorized(h.resolver, r, "authentication failed")
	if err != nil {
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
	principal, err := resolvePrincipalOrUnauthorized(h.resolver, r, "authentication failed")
	if err != nil {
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
