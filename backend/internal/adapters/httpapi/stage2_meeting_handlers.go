package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	domainmeeting "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/meeting"
)

type postMeetingChatRequest struct {
	Question string `json:"question"`
}

type meetingChatMessageDTO struct {
	MessageID         string    `json:"message_id"`
	BUID              string    `json:"bu_id"`
	VisibilityGroup   string    `json:"visibility_group"`
	AuthorUserID      string    `json:"author_user_id"`
	AuthorDisplayName string    `json:"author_display_name"`
	AuthorRole        string    `json:"author_role"`
	Question          string    `json:"question"`
	Answer            string    `json:"answer"`
	Provider          string    `json:"provider"`
	CreatedAt         time.Time `json:"created_at"`
}

type postMeetingChatResponseDTO struct {
	meetingChatMessageDTO
	ACLScopeApplied aclScopeResponse   `json:"acl_scope_applied"`
	Citations       []citationResponse `json:"citations"`
}

type putNodePresenceRequest struct {
	Mode string `json:"mode"`
}

type nodePresenceDTO struct {
	BUID        string    `json:"bu_id"`
	NodeID      string    `json:"node_id"`
	UserID      string    `json:"user_id"`
	DisplayName string    `json:"display_name"`
	Role        string    `json:"role"`
	Mode        string    `json:"mode"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func toMeetingChatMessageDTO(m domainmeeting.ChatMessage) meetingChatMessageDTO {
	return meetingChatMessageDTO{
		MessageID:         m.MessageID,
		BUID:              m.BUID,
		VisibilityGroup:   m.VisibilityGroup,
		AuthorUserID:      m.AuthorUserID,
		AuthorDisplayName: m.AuthorDisplayName,
		AuthorRole:        string(m.AuthorRole),
		Question:          m.Question,
		Answer:            m.Answer,
		Provider:          m.Provider,
		CreatedAt:         m.CreatedAt.UTC(),
	}
}

func toNodePresenceDTO(p domainmeeting.NodePresence) nodePresenceDTO {
	return nodePresenceDTO{
		BUID:        p.BUID,
		NodeID:      string(p.NodeID),
		UserID:      p.UserID,
		DisplayName: p.DisplayName,
		Role:        string(p.Role),
		Mode:        string(p.Mode),
		UpdatedAt:   p.UpdatedAt.UTC(),
	}
}

func (h *Stage2Handler) handleListMeetingChat(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authorizeStage2Read(r, buID, "node:comment_read", "business_unit")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	if h.meetingSvc == nil {
		writeStage2Problem(w, r, errorsx.New(errorsx.CodeInternal, "meeting service is not configured"))
		return
	}

	msgs, err := h.meetingSvc.ListChatMessages(r.Context(), principal, buID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	items := make([]meetingChatMessageDTO, 0, len(msgs))
	for _, m := range msgs {
		items = append(items, toMeetingChatMessageDTO(m))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Stage2Handler) handlePostMeetingChat(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	principal, err := h.authorizeStage2Write(r, buID, "node:comment_write", "business_unit")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	if h.meetingSvc == nil {
		writeStage2Problem(w, r, errorsx.New(errorsx.CodeInternal, "meeting service is not configured"))
		return
	}

	rawBody, err := readLimitedBody(r.Body)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	var req postMeetingChatRequest
	if _, err := decodeStrictJSON(rawBody, &req); err != nil {
		writeStage2Problem(w, r, err)
		return
	}

	res, err := h.meetingSvc.PostChatMessage(r.Context(), principal, buID, req.Question)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	askResp := toAskResponse(res.CollabAnswer)
	writeJSON(w, http.StatusCreated, postMeetingChatResponseDTO{
		meetingChatMessageDTO: toMeetingChatMessageDTO(res.Message),
		ACLScopeApplied:       askResp.ACLScopeApplied,
		Citations:             askResp.Citations,
	})
}

func (h *Stage2Handler) handleListNodePresence(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	nodeID := strings.TrimSpace(r.PathValue("node_id"))
	principal, err := h.authorizeStage2Read(r, buID, "node:comment_read", "business_unit")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	if h.meetingSvc == nil {
		writeStage2Problem(w, r, errorsx.New(errorsx.CodeInternal, "meeting service is not configured"))
		return
	}

	items, err := h.meetingSvc.ListNodePresence(r.Context(), principal, buID, nodeID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	dtos := make([]nodePresenceDTO, 0, len(items))
	for _, item := range items {
		dtos = append(dtos, toNodePresenceDTO(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": dtos})
}

func (h *Stage2Handler) handleUpsertNodePresence(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	nodeID := strings.TrimSpace(r.PathValue("node_id"))
	principal, err := h.authorizeStage2Write(r, buID, "node:comment_write", "business_unit")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	if h.meetingSvc == nil {
		writeStage2Problem(w, r, errorsx.New(errorsx.CodeInternal, "meeting service is not configured"))
		return
	}

	rawBody, err := readLimitedBody(r.Body)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	var req putNodePresenceRequest
	if _, err := decodeStrictJSON(rawBody, &req); err != nil {
		writeStage2Problem(w, r, err)
		return
	}

	items, err := h.meetingSvc.UpsertNodePresence(r.Context(), principal, buID, nodeID, req.Mode)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	dtos := make([]nodePresenceDTO, 0, len(items))
	for _, item := range items {
		dtos = append(dtos, toNodePresenceDTO(item))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": dtos})
}

func (h *Stage2Handler) handleDeleteNodePresence(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	nodeID := strings.TrimSpace(r.PathValue("node_id"))
	principal, err := h.authorizeStage2Write(r, buID, "node:comment_write", "business_unit")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	if h.meetingSvc == nil {
		writeStage2Problem(w, r, errorsx.New(errorsx.CodeInternal, "meeting service is not configured"))
		return
	}

	if err := h.meetingSvc.DeleteNodePresence(r.Context(), principal, buID, nodeID); err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
