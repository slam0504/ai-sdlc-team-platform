package postgres

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/discussion"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/discussionstore"
)

// DiscussionRepository implements discussionstore.Store backed by PostgreSQL 16.
type DiscussionRepository struct {
	pool *pgxpool.Pool
}

// NewDiscussionRepository constructs a PostgreSQL DiscussionRepository.
func NewDiscussionRepository(pool *pgxpool.Pool) *DiscussionRepository {
	return &DiscussionRepository{pool: pool}
}

// ListByNode returns comments for (buID, nodeID) visible to callerGroups in chronological order.
func (r *DiscussionRepository) ListByNode(ctx context.Context, buID string, nodeID decision.NodeID, callerGroups []string) ([]discussion.Comment, error) {
	groups := cleanGroups(callerGroups)
	if len(groups) == 0 {
		return []discussion.Comment{}, nil
	}

	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT comment_id, bu_id, node_id, visibility_group, author_user_id, author_role, body, created_at
		FROM decision_node_comments
		WHERE bu_id = $1
		  AND node_id = $2
		  AND visibility_group = ANY($3)
		ORDER BY created_at ASC, comment_id ASC`,
		buID,
		string(nodeID),
		groups,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list node comments: %w", err)
	}
	defer rows.Close()

	out := []discussion.Comment{}
	for rows.Next() {
		var (
			c       discussion.Comment
			nodeStr string
			roleStr string
		)
		if err := rows.Scan(
			&c.CommentID,
			&c.BUID,
			&nodeStr,
			&c.VisibilityGroup,
			&c.AuthorUserID,
			&roleStr,
			&c.Body,
			&c.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("postgres scan node comment: %w", err)
		}
		c.NodeID = decision.NodeID(nodeStr)
		c.AuthorRole = identity.Role(roleStr)
		c.CreatedAt = c.CreatedAt.UTC()
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres iterate node comments: %w", err)
	}
	return out, nil
}

// Create persists a new decision node comment.
func (r *DiscussionRepository) Create(ctx context.Context, comment discussion.Comment) error {
	exec := pgxdb.Executor(ctx, r.pool)
	if _, err := exec.Exec(
		ctx,
		`INSERT INTO decision_node_comments (
			comment_id, bu_id, node_id, visibility_group, author_user_id, author_role, body, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		comment.CommentID,
		comment.BUID,
		string(comment.NodeID),
		comment.VisibilityGroup,
		comment.AuthorUserID,
		string(comment.AuthorRole),
		comment.Body,
		comment.CreatedAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres create node comment: %w", err)
	}
	return nil
}

func cleanGroups(groups []string) []string {
	out := make([]string, 0, len(groups))
	for _, g := range groups {
		if g != "" && strings.TrimSpace(g) == g && !slices.Contains(out, g) {
			out = append(out, g)
		}
	}
	return out
}

var _ discussionstore.Store = (*DiscussionRepository)(nil)
