package attachment_test

import (
	"strings"
	"testing"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/attachment"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

func TestNewAttachment_ValidationAndAllowlist(t *testing.T) {
	t.Parallel()
	validDigest := "sha256:" + strings.Repeat("a", 64)
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

	okCases := []struct {
		name     string
		fileName string
		mime     string
		wantMime string
	}{
		{"pdf", "foundation-a1.pdf", "application/pdf", "application/pdf"},
		{"uppercase dwg", "STRUCTURAL.DWG", "", "application/octet-stream"},
		{"bim ifc", "TowerA.ifc", "model/ifc", "model/ifc"},
		{"revit rvt", "Core.RVT", "", "application/octet-stream"},
		{"dxf", "plan.dxf", "", "application/octet-stream"},
		{"image jpeg", "site.JPEG", "image/jpeg", "image/jpeg"},
	}
	for _, tc := range okCases {
		t.Run(tc.name, func(t *testing.T) {
			att, err := attachment.NewAttachment(attachment.NewAttachmentParams{
				AttachmentID:    "att-1",
				BUID:            "bu-alpha",
				NodeID:          "node-spec-1",
				VisibilityGroup: "grp-alpha-core",
				FileName:        tc.fileName,
				DocRevision:     "Rev.B",
				SHA256Digest:    validDigest,
				MimeType:        tc.mime,
				SizeBytes:       1024,
				UploadedBy:      "usr-alpha-builder",
				UploaderRole:    identity.RoleBuilder,
				CreatedAt:       now,
			})
			if err != nil {
				t.Fatalf("NewAttachment(%s) unexpected error: %v", tc.name, err)
			}
			if att.MimeType != tc.wantMime {
				t.Fatalf("MimeType = %q, want %q", att.MimeType, tc.wantMime)
			}
		})
	}

	errCases := []struct {
		name   string
		mutate func(*attachment.NewAttachmentParams)
		code   errorsx.Code
	}{
		{
			"disallowed extension exe",
			func(p *attachment.NewAttachmentParams) { p.FileName = "evil.exe" },
			errorsx.CodeInvalidArgument,
		},
		{
			"path traversal",
			func(p *attachment.NewAttachmentParams) { p.FileName = "../secret.pdf" },
			errorsx.CodeInvalidArgument,
		},
		{
			"backslash separator",
			func(p *attachment.NewAttachmentParams) { p.FileName = `dir\plan.pdf` },
			errorsx.CodeInvalidArgument,
		},
		{
			"empty doc_revision",
			func(p *attachment.NewAttachmentParams) { p.DocRevision = "   " },
			errorsx.CodeInvalidArgument,
		},
		{
			"invalid sha256 uppercase",
			func(p *attachment.NewAttachmentParams) { p.SHA256Digest = "sha256:" + strings.Repeat("A", 64) },
			errorsx.CodeInvalidArgument,
		},
		{
			"invalid sha256 short",
			func(p *attachment.NewAttachmentParams) { p.SHA256Digest = "sha256:abcd" },
			errorsx.CodeInvalidArgument,
		},
		{
			"oversize > 50MB",
			func(p *attachment.NewAttachmentParams) { p.SizeBytes = attachment.MaxAttachmentSizeBytes + 1 },
			errorsx.CodeInvalidArgument,
		},
		{
			"negative size",
			func(p *attachment.NewAttachmentParams) { p.SizeBytes = -1 },
			errorsx.CodeInvalidArgument,
		},
		{
			"readonly auditor role",
			func(p *attachment.NewAttachmentParams) { p.UploaderRole = identity.RoleAuditor },
			errorsx.CodeForbidden,
		},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			p := attachment.NewAttachmentParams{
				AttachmentID:    "att-1",
				BUID:            "bu-alpha",
				NodeID:          "node-spec-1",
				VisibilityGroup: "grp-alpha-core",
				FileName:        "drawing.pdf",
				DocRevision:     "Rev.A",
				SHA256Digest:    validDigest,
				MimeType:        "application/pdf",
				SizeBytes:       512,
				UploadedBy:      "usr-alpha-builder",
				UploaderRole:    identity.RoleBuilder,
				CreatedAt:       now,
			}
			tc.mutate(&p)
			_, err := attachment.NewAttachment(p)
			if errorsx.CodeOf(err) != tc.code {
				t.Fatalf("NewAttachment(%s) code = %v, want %v (err=%v)", tc.name, errorsx.CodeOf(err), tc.code, err)
			}
		})
	}
}
