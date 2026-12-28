package plandelegation

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

var (
	// ErrNotFound indicates a requested delegation or snapshot does not exist.
	ErrNotFound = errors.New("plandelegation: not found")
	// ErrConflict indicates an optimistic locking mismatch during UpdateWithVersion.
	ErrConflict = errors.New("plandelegation: optimistic locking conflict")
	// ErrDuplicateActiveDelegation indicates a non-terminal delegation already exists for (plan_id, owner_user_id).
	ErrDuplicateActiveDelegation = errors.New("plandelegation: duplicate active delegation")
)

// VersionConflictError carries optimistic locking details while matching both ErrConflict and auditstore.ConcurrencyConflictError.
type VersionConflictError struct {
	DelegationID    string
	ExpectedVersion int64
	CurrentVersion  int64
}

func (e *VersionConflictError) Error() string {
	return fmt.Sprintf(
		"plandelegation: optimistic locking conflict for delegation %s (expected version %d, current version %d)",
		e.DelegationID, e.ExpectedVersion, e.CurrentVersion,
	)
}

// Unwrap bridges VersionConflictError to ErrConflict and auditstore.ConcurrencyConflictError for HTTP 409 mapping.
func (e *VersionConflictError) Unwrap() []error {
	return []error{
		ErrConflict,
		&auditstore.ConcurrencyConflictError{
			AggregateID:     e.DelegationID,
			ExpectedVersion: e.ExpectedVersion,
			CurrentVersion:  e.CurrentVersion,
		},
	}
}

// SpecNodeSnapshot captures the frozen specification of a single DecisionNode within a delegated Plan snapshot.
type SpecNodeSnapshot struct {
	NodeID         string                    `json:"node_id"`
	NodeType       string                    `json:"node_type"`
	Title          string                    `json:"title"`
	Summary        string                    `json:"summary"`
	LifecycleState string                    `json:"lifecycle_state"`
	Version        int64                     `json:"version"`
	Rules          []string                  `json:"rules"`
	CornerCases    []string                  `json:"corner_cases"`
	WhyRefs        []decision.WhyReference   `json:"why_refs"`
	Gates          []agent.GateStatusSummary `json:"gates"`
}

// SpecSnapshot captures an immutable, versioned Plan specification snapshot bound to a PlanDelegation.
type SpecSnapshot struct {
	PlanID          string             `json:"plan_id"`
	DelegationID    string             `json:"delegation_id"`
	SnapshotVersion int                `json:"snapshot_version"`
	BUID            string             `json:"bu_id"`
	Title           string             `json:"title"`
	Goal            string             `json:"goal"`
	AppliedNodeIDs  []string           `json:"applied_node_ids"`
	Nodes           []SpecNodeSnapshot `json:"nodes"`
	CreatedAt       time.Time          `json:"created_at"`
}

// Repository persists and retrieves PlanDelegation aggregates with strict optimistic concurrency control.
type Repository interface {
	Create(ctx context.Context, delegation *plan.PlanDelegation) error
	GetByID(ctx context.Context, buID, delegationID string) (*plan.PlanDelegation, error)
	GetActiveByPlanAndOwner(ctx context.Context, buID, planID, ownerUserID string) (*plan.PlanDelegation, error)
	ListByPlan(ctx context.Context, buID, planID string) ([]*plan.PlanDelegation, error)
	ListByPlanAndOwner(ctx context.Context, buID, planID, ownerUserID string) ([]*plan.PlanDelegation, error)
	ListByBUAndOwner(ctx context.Context, buID, ownerUserID string) ([]*plan.PlanDelegation, error)
	ListNonTerminalByPlan(ctx context.Context, buID, planID string) ([]*plan.PlanDelegation, error)
	ListNonTerminalByAppliedNode(ctx context.Context, buID, nodeID, ownerUserID string) ([]*plan.PlanDelegation, error)
	UpdateWithVersion(ctx context.Context, delegation *plan.PlanDelegation, expectedVersion int64) error
}

// SnapshotStore persists and retrieves versioned SpecSnapshot records for a delegation.
type SnapshotStore interface {
	SaveSnapshot(ctx context.Context, snapshot SpecSnapshot) error
	GetSnapshot(ctx context.Context, delegationID string, snapshotVersion int) (SpecSnapshot, error)
	GetLatestSnapshot(ctx context.Context, delegationID string) (SpecSnapshot, error)
}

// GateStatusReader retrieves all Gate states associated with a Plan across every lifecycle state.
// Implementations MUST inspect all states (pending, active, rejected, expired, stale, superseded) rather than filtering only pending.
type GateStatusReader interface {
	ListAllGateStatesForPlan(ctx context.Context, buID, planID string) ([]gate.State, error)
}

// StateAdvancer advances PlanDelegation state in response to TaskRun lifecycle transitions.
type StateAdvancer interface {
	OnGoalStarted(ctx context.Context, buID, nodeID, ownerUserID string, startedAt time.Time) error
	OnEvidenceSubmitted(ctx context.Context, buID, nodeID, ownerUserID string, submittedAt time.Time) error
}

// Reconciler performs read-time reconciliation for a PlanDelegation when sync errors or lagged state are detected.
type Reconciler interface {
	ReconcileDelegation(ctx context.Context, delegation *plan.PlanDelegation) error
}
