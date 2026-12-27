package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	domaindiscussion "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/discussion"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

type postNodeCommentRequest struct {
	Body string `json:"body"`
}

type nodeCommentDTO struct {
	CommentID    string    `json:"comment_id"`
	BUID         string    `json:"bu_id"`
	NodeID       string    `json:"node_id"`
	AuthorUserID string    `json:"author_user_id"`
	AuthorRole   string    `json:"author_role"`
	Body         string    `json:"body"`
	CreatedAt    time.Time `json:"created_at"`
}

func toNodeCommentDTO(c domaindiscussion.Comment) nodeCommentDTO {
	return nodeCommentDTO{
		CommentID:    c.CommentID,
		BUID:         c.BUID,
		NodeID:       string(c.NodeID),
		AuthorUserID: c.AuthorUserID,
		AuthorRole:   string(c.AuthorRole),
		Body:         c.Body,
		CreatedAt:    c.CreatedAt.UTC(),
	}
}

func (h *Stage2Handler) handleListNodeComments(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	nodeID := strings.TrimSpace(r.PathValue("node_id"))
	principal, err := h.authorizeStage2Read(r, buID, "node:comment_read", "business_unit")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	if h.discussionSvc == nil {
		writeStage2Problem(w, r, errorsx.New(errorsx.CodeInternal, "discussion service is not configured"))
		return
	}

	comments, err := h.discussionSvc.ListNodeComments(r.Context(), principal, buID, nodeID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	items := make([]nodeCommentDTO, 0, len(comments))
	for _, c := range comments {
		items = append(items, toNodeCommentDTO(c))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Stage2Handler) handlePostNodeComment(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	nodeID := strings.TrimSpace(r.PathValue("node_id"))
	principal, err := h.authorizeStage2Write(r, buID, "node:comment_write", "business_unit")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	if h.discussionSvc == nil {
		writeStage2Problem(w, r, errorsx.New(errorsx.CodeInternal, "discussion service is not configured"))
		return
	}

	idemKey, err := txkit.ParseIdempotencyUUID(r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}

	rawBody, err := readLimitedBody(r.Body)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	var req postNodeCommentRequest
	fingerprint, err := decodeStrictJSON(rawBody, &req)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}

	// Enforce target node existence and Group ACL BEFORE IdempotencyStore lookup/replay.
	if err := h.discussionSvc.CheckNodeAccess(r.Context(), principal, buID, nodeID); err != nil {
		writeStage2Problem(w, r, err)
		return
	}

	scope := auditstore.IdempotencyKey{
		PrincipalUserID: idempotencyPrincipalID(principal),
		BUID:            buID,
		Operation:       "stage2_post_node_comment:" + nodeID,
		Key:             idemKey,
	}

	res, err := h.idemExec.ExecuteIdempotent(
		r.Context(),
		h.idem,
		scope,
		fingerprint,
		time.Now().UTC().Add(24*time.Hour),
		func(txCtx context.Context) (txkit.IdempotentActionResult, error) {
			created, err := h.discussionSvc.PostNodeComment(txCtx, principal, buID, nodeID, req.Body)
			if err != nil {
				return txkit.IdempotentActionResult{}, err
			}
			dto := toNodeCommentDTO(created)
			respBytes, err := json.Marshal(dto)
			if err != nil {
				return txkit.IdempotentActionResult{}, err
			}
			canonBody, err := txkit.CanonicalJSON(respBytes)
			if err != nil {
				canonBody = bytes.TrimSpace(respBytes)
			}
			return txkit.IdempotentActionResult{
				Status:       http.StatusCreated,
				ResponseBody: canonBody,
				AggregateID:  created.CommentID,
			}, nil
		},
	)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}

	// Re-verify ACL on replayed responses as defense-in-depth against concurrent group revocation.
	if res.Replayed {
		if err := h.discussionSvc.CheckNodeAccess(r.Context(), principal, buID, nodeID); err != nil {
			writeStage2Problem(w, r, err)
			return
		}
	}

	if res.Status >= 400 {
		w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
	}
	w.WriteHeader(res.Status)
	outBody, err := txkit.CanonicalJSON(res.ResponseBody)
	if err != nil {
		outBody = bytes.TrimSpace(res.ResponseBody)
	}
	_, _ = w.Write(outBody)
}
