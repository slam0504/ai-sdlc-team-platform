package meetingstore

import (
	"context"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/meeting"
)

// Store persists shared BU meeting Quick Chat messages and active node presence records.
type Store interface {
	ListChatMessages(ctx context.Context, buID string, callerGroups []string, limit int) ([]meeting.ChatMessage, error)
	CreateChatMessage(ctx context.Context, msg meeting.ChatMessage) error
	ListActivePresence(ctx context.Context, buID string, nodeID decision.NodeID, since time.Time) ([]meeting.NodePresence, error)
	UpsertPresence(ctx context.Context, p meeting.NodePresence) error
	DeletePresence(ctx context.Context, buID string, nodeID decision.NodeID, userID string) error
}
