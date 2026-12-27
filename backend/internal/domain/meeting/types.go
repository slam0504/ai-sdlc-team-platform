package meeting

import (
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// PresenceMode indicates whether a user is viewing or actively editing a decision node.
type PresenceMode string

const (
	ModeViewing PresenceMode = "viewing"
	ModeEditing PresenceMode = "editing"
)

// IsValid reports whether m is a supported PresenceMode.
func (m PresenceMode) IsValid() bool {
	return m == ModeViewing || m == ModeEditing
}

// ParsePresenceMode validates and normalizes a PresenceMode string.
func ParsePresenceMode(raw string) (PresenceMode, error) {
	m := PresenceMode(strings.TrimSpace(raw))
	if !m.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_PRESENCE_MODE", "presence mode must be viewing or editing")
	}
	return m, nil
}

// ChatMessage represents a shared BU meeting Q&A message persisted for co-view participants.
type ChatMessage struct {
	MessageID         string
	BUID              string
	VisibilityGroup   string
	AuthorUserID      string
	AuthorDisplayName string
	AuthorRole        identity.Role
	Question          string
	Answer            string
	Provider          string
	CreatedAt         time.Time
}

// NewChatMessageParams defines validated inputs for creating a shared meeting ChatMessage.
type NewChatMessageParams struct {
	MessageID         string
	BUID              string
	VisibilityGroup   string
	AuthorUserID      string
	AuthorDisplayName string
	AuthorRole        identity.Role
	Question          string
	Answer            string
	Provider          string
	CreatedAt         time.Time
}

// NewChatMessage validates and constructs a ChatMessage.
func NewChatMessage(params NewChatMessageParams) (ChatMessage, error) {
	msgID := strings.TrimSpace(params.MessageID)
	if msgID == "" {
		return ChatMessage{}, ddd.NewRuleViolation("MESSAGE_ID_REQUIRED", "message_id is required")
	}
	if err := decision.ValidateBUID(params.BUID); err != nil {
		return ChatMessage{}, err
	}
	visGroup := strings.TrimSpace(params.VisibilityGroup)
	if visGroup == "" {
		return ChatMessage{}, ddd.NewRuleViolation("VISIBILITY_GROUP_REQUIRED", "visibility_group is required")
	}
	authorID := strings.TrimSpace(params.AuthorUserID)
	if authorID == "" {
		return ChatMessage{}, ddd.NewRuleViolation("AUTHOR_USER_ID_REQUIRED", "author_user_id is required")
	}
	displayName := strings.TrimSpace(params.AuthorDisplayName)
	if displayName == "" {
		displayName = authorID
	}
	if !params.AuthorRole.IsValid() {
		return ChatMessage{}, ddd.NewRuleViolation("INVALID_ROLE", "unsupported author role")
	}
	question := strings.TrimSpace(params.Question)
	if question == "" {
		return ChatMessage{}, ddd.NewRuleViolation("QUESTION_REQUIRED", "question is required")
	}
	answer := strings.TrimSpace(params.Answer)
	if answer == "" {
		return ChatMessage{}, ddd.NewRuleViolation("ANSWER_REQUIRED", "answer is required")
	}
	provider := strings.TrimSpace(params.Provider)
	if provider == "" {
		provider = "unknown"
	}
	createdAt := params.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	return ChatMessage{
		MessageID:         msgID,
		BUID:              params.BUID,
		VisibilityGroup:   visGroup,
		AuthorUserID:      authorID,
		AuthorDisplayName: displayName,
		AuthorRole:        params.AuthorRole,
		Question:          question,
		Answer:            answer,
		Provider:          provider,
		CreatedAt:         createdAt,
	}, nil
}

// NodePresence represents an active participant viewing or editing a DecisionNode.
type NodePresence struct {
	BUID        string
	NodeID      decision.NodeID
	UserID      string
	DisplayName string
	Role        identity.Role
	Mode        PresenceMode
	UpdatedAt   time.Time
}

// NewNodePresenceParams defines validated inputs for NodePresence.
type NewNodePresenceParams struct {
	BUID        string
	NodeID      decision.NodeID
	UserID      string
	DisplayName string
	Role        identity.Role
	Mode        PresenceMode
	UpdatedAt   time.Time
}

// NewNodePresence validates and constructs a NodePresence record.
func NewNodePresence(params NewNodePresenceParams) (NodePresence, error) {
	if err := decision.ValidateBUID(params.BUID); err != nil {
		return NodePresence{}, err
	}
	if _, err := decision.ParseNodeID(string(params.NodeID)); err != nil {
		return NodePresence{}, err
	}
	userID := strings.TrimSpace(params.UserID)
	if userID == "" {
		return NodePresence{}, ddd.NewRuleViolation("USER_ID_REQUIRED", "user_id is required")
	}
	displayName := strings.TrimSpace(params.DisplayName)
	if displayName == "" {
		displayName = userID
	}
	if !params.Role.IsValid() {
		return NodePresence{}, ddd.NewRuleViolation("INVALID_ROLE", "unsupported role")
	}
	if !params.Mode.IsValid() {
		return NodePresence{}, ddd.NewRuleViolation("INVALID_PRESENCE_MODE", "presence mode must be viewing or editing")
	}
	updatedAt := params.UpdatedAt.UTC()
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}
	return NodePresence{
		BUID:        params.BUID,
		NodeID:      params.NodeID,
		UserID:      userID,
		DisplayName: displayName,
		Role:        params.Role,
		Mode:        params.Mode,
		UpdatedAt:   updatedAt,
	}, nil
}
