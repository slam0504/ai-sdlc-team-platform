package discussion

import (
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// MaxCommentBodyLength is the maximum permitted rune count for a trimmed comment body.
const MaxCommentBodyLength = 4000

var ulidPattern = regexp.MustCompile(`^[0-7][0-9A-HJKMNP-TV-Z]{25}$`)

// Comment represents an immutable discussion comment attached to a DecisionNode.
type Comment struct {
	CommentID       string
	BUID            string
	NodeID          decision.NodeID
	VisibilityGroup string
	AuthorUserID    string
	AuthorRole      identity.Role
	Body            string
	CreatedAt       time.Time
}

// NewCommentParams holds inputs for creating a new Comment entity.
type NewCommentParams struct {
	CommentID       string
	BUID            string
	NodeID          decision.NodeID
	VisibilityGroup string
	AuthorUserID    string
	AuthorRole      identity.Role
	Body            string
	CreatedAt       time.Time
}

// ValidateCommentID validates that raw is a canonical 26-char Crockford Base32 ULID.
func ValidateCommentID(raw string) error {
	if !ulidPattern.MatchString(raw) {
		return ddd.NewRuleViolation("INVALID_COMMENT_ID", "comment_id must be a valid 26-char ULID")
	}
	return nil
}

// IsBusinessWriteRole reports whether role is allowed to author node discussion comments.
func IsBusinessWriteRole(role identity.Role) bool {
	switch role {
	case identity.RoleSeller, identity.RoleBuilder, identity.RoleOperations, identity.RoleBUOwner:
		return true
	default:
		return false
	}
}

// NewComment validates all domain invariants and constructs a Comment.
func NewComment(p NewCommentParams) (Comment, error) {
	if err := ValidateCommentID(p.CommentID); err != nil {
		return Comment{}, err
	}
	if err := decision.ValidateBUID(p.BUID); err != nil {
		return Comment{}, err
	}
	nodeID, err := decision.ParseNodeID(string(p.NodeID))
	if err != nil {
		return Comment{}, err
	}

	visGroup := strings.TrimSpace(p.VisibilityGroup)
	if visGroup == "" || visGroup != p.VisibilityGroup {
		return Comment{}, ddd.NewRuleViolation("INVALID_VISIBILITY_GROUP", "visibility_group must be non-empty without surrounding whitespace")
	}

	authorID := strings.TrimSpace(p.AuthorUserID)
	if authorID == "" {
		return Comment{}, ddd.NewRuleViolation("INVALID_AUTHOR_USER_ID", "author_user_id must not be empty")
	}

	if !IsBusinessWriteRole(p.AuthorRole) {
		return Comment{}, ddd.NewRuleViolation("INVALID_AUTHOR_ROLE", "author_role must be a business write role (seller, builder, operations, bu_owner)")
	}

	body := strings.TrimSpace(p.Body)
	if body == "" {
		return Comment{}, ddd.NewRuleViolation("EMPTY_COMMENT_BODY", "comment body must not be empty")
	}
	if utf8.RuneCountInString(body) > MaxCommentBodyLength {
		return Comment{}, ddd.NewRuleViolation("COMMENT_BODY_TOO_LONG", "comment body must not exceed 4000 characters")
	}

	createdAt := p.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	} else {
		createdAt = createdAt.UTC()
	}

	return Comment{
		CommentID:       p.CommentID,
		BUID:            p.BUID,
		NodeID:          nodeID,
		VisibilityGroup: visGroup,
		AuthorUserID:    authorID,
		AuthorRole:      p.AuthorRole,
		Body:            body,
		CreatedAt:       createdAt,
	}, nil
}
