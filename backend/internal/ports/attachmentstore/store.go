package attachmentstore

import (
	"context"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/attachment"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
)

// Store persists and retrieves DecisionNode attachment registrations with Group ACL filtering.
type Store interface {
	ListByNode(ctx context.Context, buID string, nodeID decision.NodeID, callerGroups []string) ([]attachment.Attachment, error)
	Create(ctx context.Context, att attachment.Attachment) error
}
