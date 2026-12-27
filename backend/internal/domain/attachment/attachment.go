package attachment

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// MaxAttachmentSizeBytes is the maximum allowed attachment size (50 MiB).
const MaxAttachmentSizeBytes int64 = 52428800

var (
	sha256DigestPattern = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	allowedExtensions   = []string{
		".pdf", ".png", ".jpg", ".jpeg", ".dxf", ".dwg", ".ifc", ".rvt", ".txt", ".md",
	}
	businessWriteRoles = []identity.Role{
		identity.RoleSeller,
		identity.RoleBuilder,
		identity.RoleOperations,
		identity.RoleBUOwner,
	}
)

// Attachment represents an immutable engineering drawing / BIM file hash registration bound to a DecisionNode.
type Attachment struct {
	AttachmentID    string
	BUID            string
	NodeID          decision.NodeID
	VisibilityGroup string
	FileName        string
	DocRevision     string
	SHA256Digest    string
	MimeType        string
	SizeBytes       int64
	UploadedBy      string
	UploaderRole    identity.Role
	CreatedAt       time.Time
}

// NewAttachmentParams captures validated creation inputs for an Attachment.
type NewAttachmentParams struct {
	AttachmentID    string
	BUID            string
	NodeID          decision.NodeID
	VisibilityGroup string
	FileName        string
	DocRevision     string
	SHA256Digest    string
	MimeType        string
	SizeBytes       int64
	UploadedBy      string
	UploaderRole    identity.Role
	CreatedAt       time.Time
}

// IsBusinessWriteRole reports whether role may register attachments on a DecisionNode.
func IsBusinessWriteRole(role identity.Role) bool {
	return slices.Contains(businessWriteRoles, role)
}

// NewAttachment validates all domain invariants and returns a normalized Attachment.
func NewAttachment(p NewAttachmentParams) (Attachment, error) {
	id := strings.TrimSpace(p.AttachmentID)
	if id == "" {
		return Attachment{}, errorsx.New(errorsx.CodeInvalidArgument, "attachment_id is required")
	}
	if err := decision.ValidateBUID(p.BUID); err != nil {
		return Attachment{}, errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	nodeID, err := decision.ParseNodeID(string(p.NodeID))
	if err != nil {
		return Attachment{}, errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	visGroup := strings.TrimSpace(p.VisibilityGroup)
	if visGroup == "" {
		return Attachment{}, errorsx.New(errorsx.CodeForbidden, "visibility_group is required")
	}

	fileName, err := validateFileName(p.FileName)
	if err != nil {
		return Attachment{}, err
	}
	docRev := strings.TrimSpace(p.DocRevision)
	if docRev == "" {
		return Attachment{}, errorsx.New(errorsx.CodeInvalidArgument, "doc_revision is required")
	}
	if len(docRev) > 64 {
		return Attachment{}, errorsx.New(errorsx.CodeInvalidArgument, "doc_revision exceeds 64 characters")
	}

	digest := strings.TrimSpace(p.SHA256Digest)
	if !sha256DigestPattern.MatchString(digest) {
		return Attachment{}, errorsx.New(errorsx.CodeInvalidArgument, "sha256_digest must match ^sha256:[a-f0-9]{64}$")
	}

	if p.SizeBytes < 0 || p.SizeBytes > MaxAttachmentSizeBytes {
		return Attachment{}, errorsx.New(errorsx.CodeInvalidArgument, "size_bytes must be between 0 and 52428800")
	}

	mimeType := strings.TrimSpace(p.MimeType)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}

	uploadedBy := strings.TrimSpace(p.UploadedBy)
	if uploadedBy == "" {
		return Attachment{}, errorsx.New(errorsx.CodeInvalidArgument, "uploaded_by is required")
	}
	if !IsBusinessWriteRole(p.UploaderRole) {
		return Attachment{}, errorsx.New(errorsx.CodeForbidden, "uploader_role cannot register attachments")
	}

	createdAt := p.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	return Attachment{
		AttachmentID:    id,
		BUID:            p.BUID,
		NodeID:          nodeID,
		VisibilityGroup: visGroup,
		FileName:        fileName,
		DocRevision:     docRev,
		SHA256Digest:    digest,
		MimeType:        mimeType,
		SizeBytes:       p.SizeBytes,
		UploadedBy:      uploadedBy,
		UploaderRole:    p.UploaderRole,
		CreatedAt:       createdAt,
	}, nil
}

func validateFileName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errorsx.New(errorsx.CodeInvalidArgument, "file_name is required")
	}
	if len(name) > 255 {
		return "", errorsx.New(errorsx.CodeInvalidArgument, "file_name exceeds 255 characters")
	}
	if strings.Contains(name, "..") || strings.Contains(name, "/") || strings.Contains(name, `\`) {
		return "", errorsx.New(errorsx.CodeInvalidArgument, "file_name must not contain path separators or '..'")
	}
	ext := strings.ToLower(filepath.Ext(name))
	if !slices.Contains(allowedExtensions, ext) {
		return "", errorsx.New(errorsx.CodeInvalidArgument, "unsupported attachment file extension: "+ext)
	}
	return name, nil
}
