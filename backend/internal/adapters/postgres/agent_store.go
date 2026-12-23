package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
)

// AgentProfileStore implements agentbridge.ProfileStore over PostgreSQL 16.
type AgentProfileStore struct {
	pool *pgxpool.Pool
}

// NewAgentProfileStore constructs an AgentProfileStore.
func NewAgentProfileStore(pool *pgxpool.Pool) *AgentProfileStore {
	return &AgentProfileStore{pool: pool}
}

func (s *AgentProfileStore) Get(ctx context.Context, userID string) (agent.Profile, error) {
	exec := pgxdb.Executor(ctx, s.pool)
	var (
		p           agent.Profile
		agentType   string
		outFormat   string
		toolsBytes  []byte
		configBytes []byte
	)
	err := exec.QueryRow(
		ctx,
		`SELECT user_id, agent_type, workspace_path_template, output_format, enabled_tools, custom_config, updated_at
		FROM agent_profiles
		WHERE user_id = $1`,
		strings.TrimSpace(userID),
	).Scan(
		&p.UserID,
		&agentType,
		&p.WorkspacePathTemplate,
		&outFormat,
		&toolsBytes,
		&configBytes,
		&p.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return agent.Profile{}, agentbridge.ErrNotFound
		}
		return agent.Profile{}, fmt.Errorf("postgres get agent profile: %w", err)
	}
	p.AgentType = agent.AgentType(agentType)
	p.OutputFormat = agent.OutputFormat(outFormat)
	p.UpdatedAt = p.UpdatedAt.UTC()
	if len(toolsBytes) > 0 {
		if err := json.Unmarshal(toolsBytes, &p.EnabledTools); err != nil {
			return agent.Profile{}, fmt.Errorf("postgres unmarshal enabled_tools: %w", err)
		}
	}
	if len(configBytes) > 0 {
		if err := json.Unmarshal(configBytes, &p.CustomConfig); err != nil {
			return agent.Profile{}, fmt.Errorf("postgres unmarshal custom_config: %w", err)
		}
	}
	if p.CustomConfig == nil {
		p.CustomConfig = map[string]string{}
	}
	return p, nil
}

func (s *AgentProfileStore) Upsert(ctx context.Context, profile agent.Profile) error {
	exec := pgxdb.Executor(ctx, s.pool)
	toolsJSON, err := marshalJSONOrEmptyArray(profile.EnabledTools)
	if err != nil {
		return fmt.Errorf("postgres marshal enabled_tools: %w", err)
	}
	cfgJSON := "{}"
	if len(profile.CustomConfig) > 0 {
		b, err := json.Marshal(profile.CustomConfig)
		if err != nil {
			return fmt.Errorf("postgres marshal custom_config: %w", err)
		}
		cfgJSON = string(b)
	}
	updatedAt := profile.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	}

	if _, err := exec.Exec(
		ctx,
		`INSERT INTO agent_profiles (
			user_id, agent_type, workspace_path_template, output_format, enabled_tools, custom_config, updated_at
		) VALUES ($1, $2, $3, $4, $5::jsonb, $6::jsonb, $7)
		ON CONFLICT (user_id) DO UPDATE SET
			agent_type = EXCLUDED.agent_type,
			workspace_path_template = EXCLUDED.workspace_path_template,
			output_format = EXCLUDED.output_format,
			enabled_tools = EXCLUDED.enabled_tools,
			custom_config = EXCLUDED.custom_config,
			updated_at = EXCLUDED.updated_at`,
		profile.UserID,
		string(profile.AgentType),
		profile.WorkspacePathTemplate,
		string(profile.OutputFormat),
		toolsJSON,
		cfgJSON,
		updatedAt.UTC(),
	); err != nil {
		return fmt.Errorf("postgres upsert agent profile: %w", err)
	}
	return nil
}

var _ agentbridge.ProfileStore = (*AgentProfileStore)(nil)
