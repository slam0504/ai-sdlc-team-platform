package agentbridge

import (
	"context"
	"errors"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// ErrNotFound indicates a profile or token does not exist.
var ErrNotFound = errors.New("agentbridge: not found")

// TokenMintResult returns the one-time plaintext PAT alongside its stored metadata.
type TokenMintResult struct {
	PlaintextToken string
	Meta           identity.AgentTokenMeta
}

// TokenStore persists hashed personal Agent Auth Tokens bound strictly to owner_user_id.
type TokenStore interface {
	Create(ctx context.Context, meta identity.AgentTokenMeta, tokenHash string) error
	LookupByHash(ctx context.Context, tokenHash string) (identity.AgentTokenMeta, error)
	ListByOwner(ctx context.Context, ownerUserID string) ([]identity.AgentTokenMeta, error)
	Revoke(ctx context.Context, ownerUserID, tokenID string, revokedAt time.Time) error
	RevokeAllByOwner(ctx context.Context, ownerUserID string, revokedAt time.Time) error
}

// ProfileStore persists each employee's configurable local AI Agent profile.
type ProfileStore interface {
	Get(ctx context.Context, userID string) (agent.Profile, error)
	Upsert(ctx context.Context, profile agent.Profile) error
}

// HandoffRenderer formats agent-specific MCP configuration and /goal work parameters.
type HandoffRenderer interface {
	Render(profile agent.Profile, node auditstore.DecisionNodeView, edges []agent.EdgeSummary, gates []agent.GateStatusSummary, mcpEndpoint string, now time.Time) (agent.HandoffPackage, error)
}

// TaskRunSnapshot captures the started metadata and current aggregate version of a task_run.
type TaskRunSnapshot struct {
	TaskRunID       string
	BUID            string
	NodeID          string
	NodeVersion     int64
	Gate2DecisionID string
	OwnerUserID     string
	ActorUserID     string
	LeaseExpiresAt  time.Time
	StartedAt       time.Time
	CurrentVersion  int64
}

// TaskRunStartInput captures the parameters to record a GoalTaskRunStarted event.
type TaskRunStartInput struct {
	EventID       string
	CorrelationID string
	Actor         identity.Actor
	Snapshot      TaskRunSnapshot
	RawPayload    []byte
}

// TaskRunEvidenceInput captures the parameters to append a TaskRunEvidenceSubmitted event.
type TaskRunEvidenceInput struct {
	EventID         string
	BUID            string
	TaskRunID       string
	ExpectedVersion int64
	OccurredAt      time.Time
	Actor           identity.Actor
	CorrelationID   string
	RawPayload      []byte
}

// TaskRunStore abstracts task_run event-stream lookup and lifecycle appends.
type TaskRunStore interface {
	FindStartedTaskRun(ctx context.Context, taskRunID string) (TaskRunSnapshot, bool, error)
	LoadTaskRunAtVersion(ctx context.Context, buID, taskRunID string, expectedVersion int64) (TaskRunSnapshot, error)
	AppendStarted(ctx context.Context, in TaskRunStartInput) (int64, error)
	AppendEvidence(ctx context.Context, in TaskRunEvidenceInput) (int64, error)
}
