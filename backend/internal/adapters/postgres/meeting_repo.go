package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/meeting"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/meetingstore"
)

// MeetingRepository implements meetingstore.Store backed by PostgreSQL 16.
type MeetingRepository struct {
	pool *pgxpool.Pool
}

// NewMeetingRepository constructs a PostgreSQL MeetingRepository.
func NewMeetingRepository(pool *pgxpool.Pool) *MeetingRepository {
	return &MeetingRepository{pool: pool}
}

// ListChatMessages returns up to limit recent shared meeting chat messages visible to callerGroups in chronological ASC order.
func (r *MeetingRepository) ListChatMessages(ctx context.Context, buID string, callerGroups []string, limit int) ([]meeting.ChatMessage, error) {
	groups := cleanGroups(callerGroups)
	if len(groups) == 0 {
		return []meeting.ChatMessage{}, nil
	}
	if limit <= 0 {
		limit = 50
	}

	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT message_id, bu_id, visibility_group, author_user_id, author_display_name, author_role, question, answer, provider, created_at
		FROM (
			SELECT message_id, bu_id, visibility_group, author_user_id, author_display_name, author_role, question, answer, provider, created_at
			FROM bu_meeting_chat_messages
			WHERE bu_id = $1
			  AND visibility_group = ANY($2)
			ORDER BY created_at DESC, message_id DESC
			LIMIT $3
		) recent
		ORDER BY created_at ASC, message_id ASC`,
		buID,
		groups,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list meeting chat messages: %w", err)
	}
	defer rows.Close()

	out := []meeting.ChatMessage{}
	for rows.Next() {
		var (
			m       meeting.ChatMessage
			roleStr string
		)
		if err := rows.Scan(
			&m.MessageID,
			&m.BUID,
			&m.VisibilityGroup,
			&m.AuthorUserID,
			&m.AuthorDisplayName,
			&roleStr,
			&m.Question,
			&m.Answer,
			&m.Provider,
			&m.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("postgres scan meeting chat message: %w", err)
		}
		m.AuthorRole = identity.Role(roleStr)
		m.CreatedAt = m.CreatedAt.UTC()
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres iterate meeting chat messages: %w", err)
	}
	return out, nil
}

// CreateChatMessage persists a shared BU meeting chat message.
func (r *MeetingRepository) CreateChatMessage(ctx context.Context, msg meeting.ChatMessage) error {
	exec := pgxdb.Executor(ctx, r.pool)
	if _, err := exec.Exec(
		ctx,
		`INSERT INTO bu_meeting_chat_messages (
			message_id, bu_id, visibility_group, author_user_id, author_display_name, author_role, question, answer, provider, created_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		msg.MessageID,
		msg.BUID,
		msg.VisibilityGroup,
		msg.AuthorUserID,
		msg.AuthorDisplayName,
		string(msg.AuthorRole),
		msg.Question,
		msg.Answer,
		msg.Provider,
		msg.CreatedAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres create meeting chat message: %w", err)
	}
	return nil
}

// ListActivePresence returns presence entries for (buID, nodeID) updated at or after since.
func (r *MeetingRepository) ListActivePresence(ctx context.Context, buID string, nodeID decision.NodeID, since time.Time) ([]meeting.NodePresence, error) {
	exec := pgxdb.Executor(ctx, r.pool)
	rows, err := exec.Query(
		ctx,
		`SELECT bu_id, node_id, user_id, display_name, role, mode, updated_at
		FROM node_presence
		WHERE bu_id = $1
		  AND node_id = $2
		  AND updated_at >= $3
		ORDER BY updated_at DESC, user_id ASC`,
		buID,
		string(nodeID),
		since.UTC(),
	)
	if err != nil {
		return nil, fmt.Errorf("postgres list node presence: %w", err)
	}
	defer rows.Close()

	out := []meeting.NodePresence{}
	for rows.Next() {
		var (
			p       meeting.NodePresence
			nodeStr string
			roleStr string
			modeStr string
		)
		if err := rows.Scan(
			&p.BUID,
			&nodeStr,
			&p.UserID,
			&p.DisplayName,
			&roleStr,
			&modeStr,
			&p.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("postgres scan node presence: %w", err)
		}
		p.NodeID = decision.NodeID(nodeStr)
		p.Role = identity.Role(roleStr)
		p.Mode = meeting.PresenceMode(modeStr)
		p.UpdatedAt = p.UpdatedAt.UTC()
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres iterate node presence: %w", err)
	}
	return out, nil
}

// UpsertPresence inserts or refreshes a user's presence state on a DecisionNode.
func (r *MeetingRepository) UpsertPresence(ctx context.Context, p meeting.NodePresence) error {
	exec := pgxdb.Executor(ctx, r.pool)
	if _, err := exec.Exec(
		ctx,
		`INSERT INTO node_presence (
			bu_id, node_id, user_id, display_name, role, mode, updated_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (bu_id, node_id, user_id) DO UPDATE SET
			display_name = EXCLUDED.display_name,
			role = EXCLUDED.role,
			mode = EXCLUDED.mode,
			updated_at = EXCLUDED.updated_at`,
		p.BUID,
		string(p.NodeID),
		p.UserID,
		p.DisplayName,
		string(p.Role),
		string(p.Mode),
		p.UpdatedAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres upsert node presence: %w", err)
	}
	return nil
}

// DeletePresence removes a user's presence entry on a DecisionNode.
func (r *MeetingRepository) DeletePresence(ctx context.Context, buID string, nodeID decision.NodeID, userID string) error {
	exec := pgxdb.Executor(ctx, r.pool)
	if _, err := exec.Exec(
		ctx,
		`DELETE FROM node_presence WHERE bu_id = $1 AND node_id = $2 AND user_id = $3`,
		buID,
		string(nodeID),
		userID,
	); err != nil {
		return fmt.Errorf("postgres delete node presence: %w", err)
	}
	return nil
}

var _ meetingstore.Store = (*MeetingRepository)(nil)
