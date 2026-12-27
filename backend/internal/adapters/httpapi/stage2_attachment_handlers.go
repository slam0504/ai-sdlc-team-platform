package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appattachment "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/attachment"
	domainatt "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/attachment"
)

type registerAttachmentRequest struct {
	FileName     string `json:"file_name"`
	DocRevision  string `json:"doc_revision"`
	SHA256Digest string `json:"sha256_digest"`
	MimeType     string `json:"mime_type"`
	SizeBytes    int64  `json:"size_bytes"`
}

type nodeAttachmentDTO struct {
	AttachmentID    string    `json:"attachment_id"`
	BUID            string    `json:"bu_id"`
	NodeID          string    `json:"node_id"`
	VisibilityGroup string    `json:"visibility_group"`
	FileName        string    `json:"file_name"`
	DocRevision     string    `json:"doc_revision"`
	SHA256Digest    string    `json:"sha256_digest"`
	MimeType        string    `json:"mime_type"`
	SizeBytes       int64     `json:"size_bytes"`
	UploadedBy      string    `json:"uploaded_by"`
	UploaderRole    string    `json:"uploader_role"`
	CreatedAt       time.Time `json:"created_at"`
}

func toNodeAttachmentDTO(att domainatt.Attachment) nodeAttachmentDTO {
	return nodeAttachmentDTO{
		AttachmentID:    att.AttachmentID,
		BUID:            att.BUID,
		NodeID:          string(att.NodeID),
		VisibilityGroup: att.VisibilityGroup,
		FileName:        att.FileName,
		DocRevision:     att.DocRevision,
		SHA256Digest:    att.SHA256Digest,
		MimeType:        att.MimeType,
		SizeBytes:       att.SizeBytes,
		UploadedBy:      att.UploadedBy,
		UploaderRole:    string(att.UploaderRole),
		CreatedAt:       att.CreatedAt.UTC(),
	}
}

func (h *Stage2Handler) handleListNodeAttachments(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	nodeID := strings.TrimSpace(r.PathValue("node_id"))
	principal, err := h.authorizeStage2Read(r, buID, "node:comment_read", "business_unit")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	if h.attachmentSvc == nil {
		writeStage2Problem(w, r, errorsx.New(errorsx.CodeInternal, "attachment service is not configured"))
		return
	}

	items, err := h.attachmentSvc.ListNodeAttachments(r.Context(), principal, buID, nodeID)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	dtos := make([]nodeAttachmentDTO, 0, len(items))
	for _, att := range items {
		dtos = append(dtos, toNodeAttachmentDTO(att))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": dtos})
}

func (h *Stage2Handler) handleRegisterNodeAttachment(w http.ResponseWriter, r *http.Request) {
	buID := r.PathValue("bu_id")
	nodeID := strings.TrimSpace(r.PathValue("node_id"))
	principal, err := h.authorizeStage2Write(r, buID, "node:comment_write", "business_unit")
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	if h.attachmentSvc == nil {
		writeStage2Problem(w, r, errorsx.New(errorsx.CodeInternal, "attachment service is not configured"))
		return
	}

	rawBody, err := readLimitedBody(r.Body)
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	var req registerAttachmentRequest
	if _, err := decodeStrictJSON(rawBody, &req); err != nil {
		writeStage2Problem(w, r, err)
		return
	}

	created, err := h.attachmentSvc.RegisterAttachment(r.Context(), principal, buID, nodeID, appattachment.RegisterCommand{
		FileName:     req.FileName,
		DocRevision:  req.DocRevision,
		SHA256Digest: req.SHA256Digest,
		MimeType:     req.MimeType,
		SizeBytes:    req.SizeBytes,
	})
	if err != nil {
		writeStage2Problem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toNodeAttachmentDTO(created))
}
