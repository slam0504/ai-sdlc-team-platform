package discussion_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/discussion"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

const validULID = "01JGQZ9Y8X7W6V5T4S3R2Q1P0N"

func TestNewComment_SuccessAndTrim(t *testing.T) {
	t.Parallel()

	ts := time.Date(2026, 12, 26, 12, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	c, err := discussion.NewComment(discussion.NewCommentParams{
		CommentID:       validULID,
		BUID:            "bu-alpha",
		NodeID:          decision.NodeID("node-promise-1"),
		VisibilityGroup: "grp-alpha-core",
		AuthorUserID:    "usr-eason-seller",
		AuthorRole:      identity.RoleSeller,
		Body:            "  Need to clarify SLA tier  ",
		CreatedAt:       ts,
	})
	if err != nil {
		t.Fatalf("NewComment unexpected error: %v", err)
	}
	if c.Body != "Need to clarify SLA tier" {
		t.Fatalf("expected trimmed body, got %q", c.Body)
	}
	if c.CreatedAt.Location() != time.UTC {
		t.Fatalf("expected UTC created_at, got %v", c.CreatedAt.Location())
	}
}

func TestNewComment_MaxLengthBoundary(t *testing.T) {
	t.Parallel()

	// Exactly 4000 runes (using multibyte CJK characters to verify rune count vs byte count).
	exact := strings.Repeat("論", discussion.MaxCommentBodyLength)
	if _, err := discussion.NewComment(discussion.NewCommentParams{
		CommentID:       validULID,
		BUID:            "bu-alpha",
		NodeID:          decision.NodeID("node-promise-1"),
		VisibilityGroup: "grp-alpha-core",
		AuthorUserID:    "usr-eason-seller",
		AuthorRole:      identity.RoleSeller,
		Body:            exact,
		CreatedAt:       time.Now().UTC(),
	}); err != nil {
		t.Fatalf("expected 4000-rune body to succeed, got %v", err)
	}

	over := exact + "超"
	_, err := discussion.NewComment(discussion.NewCommentParams{
		CommentID:       validULID,
		BUID:            "bu-alpha",
		NodeID:          decision.NodeID("node-promise-1"),
		VisibilityGroup: "grp-alpha-core",
		AuthorUserID:    "usr-eason-seller",
		AuthorRole:      identity.RoleSeller,
		Body:            over,
		CreatedAt:       time.Now().UTC(),
	})
	assertRuleViolationCode(t, err, "COMMENT_BODY_TOO_LONG")
}

func TestNewComment_Invariants(t *testing.T) {
	t.Parallel()

	base := func() discussion.NewCommentParams {
		return discussion.NewCommentParams{
			CommentID:       validULID,
			BUID:            "bu-alpha",
			NodeID:          decision.NodeID("node-promise-1"),
			VisibilityGroup: "grp-alpha-core",
			AuthorUserID:    "usr-eason-seller",
			AuthorRole:      identity.RoleSeller,
			Body:            "Valid comment body",
			CreatedAt:       time.Now().UTC(),
		}
	}

	cases := []struct {
		name     string
		mutate   func(*discussion.NewCommentParams)
		wantCode string
	}{
		{
			name:     "invalid comment_id",
			mutate:   func(p *discussion.NewCommentParams) { p.CommentID = "not-a-ulid" },
			wantCode: "INVALID_COMMENT_ID",
		},
		{
			name:     "invalid bu_id",
			mutate:   func(p *discussion.NewCommentParams) { p.BUID = "alpha" },
			wantCode: "INVALID_BU_ID",
		},
		{
			name:     "invalid node_id",
			mutate:   func(p *discussion.NewCommentParams) { p.NodeID = "bad-id" },
			wantCode: "INVALID_NODE_ID",
		},
		{
			name:     "empty visibility_group",
			mutate:   func(p *discussion.NewCommentParams) { p.VisibilityGroup = "   " },
			wantCode: "INVALID_VISIBILITY_GROUP",
		},
		{
			name:     "whitespace-padded visibility_group",
			mutate:   func(p *discussion.NewCommentParams) { p.VisibilityGroup = " grp-alpha-core " },
			wantCode: "INVALID_VISIBILITY_GROUP",
		},
		{
			name:     "empty author_user_id",
			mutate:   func(p *discussion.NewCommentParams) { p.AuthorUserID = "  " },
			wantCode: "INVALID_AUTHOR_USER_ID",
		},
		{
			name:     "auditor author_role rejected",
			mutate:   func(p *discussion.NewCommentParams) { p.AuthorRole = identity.RoleAuditor },
			wantCode: "INVALID_AUTHOR_ROLE",
		},
		{
			name:     "platform_admin author_role rejected",
			mutate:   func(p *discussion.NewCommentParams) { p.AuthorRole = identity.RolePlatformAdmin },
			wantCode: "INVALID_AUTHOR_ROLE",
		},
		{
			name:     "agent author_role rejected",
			mutate:   func(p *discussion.NewCommentParams) { p.AuthorRole = identity.RoleAgent },
			wantCode: "INVALID_AUTHOR_ROLE",
		},
		{
			name:     "empty body",
			mutate:   func(p *discussion.NewCommentParams) { p.Body = " \n\t " },
			wantCode: "EMPTY_COMMENT_BODY",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := base()
			tc.mutate(&p)
			_, err := discussion.NewComment(p)
			assertRuleViolationCode(t, err, tc.wantCode)
		})
	}
}

func assertRuleViolationCode(t *testing.T, err error, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected rule violation %s, got nil", wantCode)
	}
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) {
		t.Fatalf("expected *ddd.RuleViolation(%s), got %T: %v", wantCode, err, err)
	}
	if rv.Code != wantCode {
		t.Fatalf("got rule violation code %q, want %q (msg=%s)", rv.Code, wantCode, rv.Message)
	}
}
