package postgres_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/directory"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestAgentProfileStore_GetUpsertAndNotFound(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	authStore := postgres.NewAuthStore(pool)
	decRepo := postgres.NewDecisionRepository(pool)
	if err := directory.LoadMockDirectory(ctx, filepath.Join(repoRoot, "seed", "mock_directory.yaml"), authStore, decRepo); err != nil {
		t.Fatalf("load mock directory: %v", err)
	}

	store := postgres.NewAgentProfileStore(pool)

	if _, err := store.Get(ctx, "usr-alpha-builder"); !errors.Is(err, agentbridge.ErrNotFound) {
		t.Fatalf("Get missing profile err = %v, want ErrNotFound", err)
	}

	now := time.Now().UTC().Truncate(time.Microsecond)
	p1 := agent.Profile{
		UserID:                "usr-alpha-builder",
		AgentType:             agent.AgentCodex,
		WorkspacePathTemplate: "~/src/{bu_id}",
		OutputFormat:          agent.FormatMarkdown,
		EnabledTools:          []string{agent.ToolPromiseRead, agent.ToolGoalGetSnapshot},
		CustomConfig:          map[string]string{"model": "gpt-5.3-codex"},
		UpdatedAt:             now,
	}
	if err := store.Upsert(ctx, p1); err != nil {
		t.Fatalf("Upsert p1: %v", err)
	}

	got, err := store.Get(ctx, "usr-alpha-builder")
	if err != nil {
		t.Fatalf("Get p1: %v", err)
	}
	if got.AgentType != agent.AgentCodex || got.WorkspacePathTemplate != "~/src/{bu_id}" || !slices.Equal(got.EnabledTools, p1.EnabledTools) || got.CustomConfig["model"] != "gpt-5.3-codex" {
		t.Fatalf("Get p1 mismatch: %+v", got)
	}

	p2 := p1
	p2.AgentType = agent.AgentClaudeCode
	p2.OutputFormat = agent.FormatJSON
	p2.EnabledTools = agent.ValidToolNames()
	p2.UpdatedAt = now.Add(time.Minute)
	if err := store.Upsert(ctx, p2); err != nil {
		t.Fatalf("Upsert p2: %v", err)
	}

	got2, err := store.Get(ctx, "usr-alpha-builder")
	if err != nil {
		t.Fatalf("Get p2: %v", err)
	}
	if got2.AgentType != agent.AgentClaudeCode || got2.OutputFormat != agent.FormatJSON || !slices.Equal(got2.EnabledTools, p2.EnabledTools) {
		t.Fatalf("Get p2 mismatch: %+v", got2)
	}
}
