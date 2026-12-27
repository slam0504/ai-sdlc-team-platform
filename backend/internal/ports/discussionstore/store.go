package discussionstore

import (
	"context"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/discussion"
)

// Store persists and retrieves DecisionNode discussion comments with Group ACL filtering.
type Store interface {
	ListByNode(ctx context.Context, buID string, nodeID decision.NodeID, callerGroups []string) ([]discussion.Comment, error)
	Create(ctx context.Context, comment discussion.Comment) error
}
