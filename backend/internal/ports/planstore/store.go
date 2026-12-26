package planstore

import (
	"context"
	"errors"
	"fmt"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// ErrNotFound indicates a requested Plan or Business Unit record does not exist.
var ErrNotFound = errors.New("planstore: not found")

// VersionConflictError indicates an optimistic locking mismatch during UpdateWithVersion.
type VersionConflictError struct {
	PlanID          string
	ExpectedVersion int
	CurrentVersion  int
}

func (e *VersionConflictError) Error() string {
	return fmt.Sprintf(
		"planstore: optimistic locking conflict for plan %s (expected version %d, current version %d)",
		e.PlanID, e.ExpectedVersion, e.CurrentVersion,
	)
}

// Unwrap bridges VersionConflictError to auditstore.ConcurrencyConflictError for HTTP 409 RFC 9457 mapping.
func (e *VersionConflictError) Unwrap() error {
	return &auditstore.ConcurrencyConflictError{
		AggregateID:     e.PlanID,
		ExpectedVersion: int64(e.ExpectedVersion),
		CurrentVersion:  int64(e.CurrentVersion),
	}
}

// PendingQuestionItem represents an unanswered clarification question enriched with Plan ACL metadata for To Answer views.
type PendingQuestionItem struct {
	PlanID          string
	BUID            string
	PlanTitle       string
	PlanStatus      plan.Status
	PlanLayer       plan.Layer
	VisibilityGroup string
	SourceGroups    []string
	Question        plan.Question
}

// DecisionNodeSnapshot provides read-only decision node state for ImpactPreview computation.
type DecisionNodeSnapshot struct {
	NodeID                decision.NodeID
	BUID                  string
	NodeType              decision.NodeType
	LifecycleState        decision.LifecycleState
	Version               int
	Title                 string
	Summary               string
	VisibilityGroup       string
	ActivePayingCustomers int
	WhyRefs               []decision.WhyReference
}

// Repository persists and retrieves Plan aggregates with strict optimistic concurrency control.
type Repository interface {
	Create(ctx context.Context, p *plan.Plan) error
	GetByID(ctx context.Context, buID, planID string) (*plan.Plan, error)
	ListByBU(ctx context.Context, buID string) ([]*plan.Plan, error)
	UpdateWithVersion(ctx context.Context, p *plan.Plan, expectedVersion int) error
	ListPendingQuestions(ctx context.Context, buID string) ([]PendingQuestionItem, error)
}

// DecisionSnapshotReader provides read-only access to BU decision graph state for PreviewImpact.
type DecisionSnapshotReader interface {
	GetBusinessUnitVisibilityGroup(ctx context.Context, buID string) (string, error)
	ListDecisionNodes(ctx context.Context, buID string) ([]DecisionNodeSnapshot, error)
	ListImpactEdges(ctx context.Context, buID string) ([]decision.ImpactEdge, error)
}

// DropPlanTargetLookup resolves a unique applied Plan ID that proposed dropping a target decision node.
type DropPlanTargetLookup interface {
	LookupUniqueDropPlanIDByTargetNode(ctx context.Context, buID, targetNodeID string) (string, error)
}
