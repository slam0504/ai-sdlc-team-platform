package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/attachment"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/attachmentstore"
)

// AttachmentRepository implements attachmentstore.Store backed by PostgreSQL 16.
type AttachmentRepository struct {
	pool *pgxpool.Pool
}

// NewAttachmentRepository constructs a PostgreSQL AttachmentRepository.
func NewAttachmentRepository(pool *pgxpool.Pool) *AttachmentRepository {
	return &AttachmentRepository{pool: pool}
}

// ListByNode returns registered attachments for (buID, nodeID) visible to callerGroups in newest-first order.
func (r *AttachmentRepository) ListByNode(ctx context.Context, buID string, nodeID decision.NodeID, callerGroups []string) ([]attachment.Attachment, error) {
	groups := cleanGroups(callerGroups)
	if len(groups) == 0 {
		return []attachment.Attachment{}, nil
	}

	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT attachment_id, bu_id, node_id, visibility_group, file_name, doc_revision,
			sha256_digest, mime_type, size_bytes, uploaded_by, uploader_role, created_at
		FROM node_attachments
		WHERE bu_id = $1
		  AND node_id = $2
		  AND visibility_group = ANY($3)
		ORDER BY created_at DESC, attachment_id DESC`,
		buID,
		string(nodeID),
		groups,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list node attachments: %w", err)
	}
	defer rows.Close()

	out := []attachment.Attachment{}
	for rows.Next() {
		var (
			att     attachment.Attachment
			nodeStr string
			roleStr string
		)
		if err := rows.Scan(
			&att.AttachmentID,
			&att.BUID,
			&nodeStr,
			&att.VisibilityGroup,
			&att.FileName,
			&att.DocRevision,
			&att.SHA256Digest,
			&att.MimeType,
			&att.SizeBytes,
			&att.UploadedBy,
			&roleStr,
			&att.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("postgres scan node attachment: %w", err)
		}
		att.NodeID = decision.NodeID(nodeStr)
		att.UploaderRole = identity.Role(roleStr)
		att.CreatedAt = att.CreatedAt.UTC()
		out = append(out, att)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres iterate node attachments: %w", err)
	}
	return out, nil
}

// Create persists a new node attachment registration.
func (r *AttachmentRepository) Create(ctx context.Context, att attachment.Attachment) error {
	exec := pgxdb.Executor(ctx, r.pool)
	if _, err := exec.Exec(
		ctx,
		`INSERT INTO node_attachments (
			attachment_id, bu_id, node_id, visibility_group, file_name, doc_revision,
			sha256_digest, mime_type, size_bytes, uploaded_by, uploader_role, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		att.AttachmentID,
		att.BUID,
		string(att.NodeID),
		att.VisibilityGroup,
		att.FileName,
		att.DocRevision,
		att.SHA256Digest,
		att.MimeType,
		att.SizeBytes,
		att.UploadedBy,
		string(att.UploaderRole),
		att.CreatedAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres create node attachment: %w", err)
	}
	return nil
}

var _ attachmentstore.Store = (*AttachmentRepository)(nil)
