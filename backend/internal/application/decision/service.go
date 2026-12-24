package decision

import (
	"time"

	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// CreateNodeCommand defines strongly-typed inputs to create a DecisionNode.
type CreateNodeCommand struct {
	BUID                  string
	ExpectedVersion       int64
	NodeType              string
	Title                 string
	Summary               string
	OwnerUserID           string
	OwnerRole             string
	ActivePayingCustomers int
	VisibilityGroup       string
	SpecDigest            string
	CodeCommitSHA         string
	TaskRunID             string
	WhyRefs               []domain.WhyReference
	Rules                 []string
	CornerCases           []string
	Actor                 identity.Actor
	CorrelationID         string
}

// ReviseNodeCommand defines strongly-typed inputs to revise a DecisionNode.
type ReviseNodeCommand struct {
	BUID                  string
	NodeID                domain.NodeID
	ExpectedVersion       int64
	Title                 *string
	Summary               *string
	ActivePayingCustomers *int
	SpecDigest            *string
	CodeCommitSHA         *string
	TaskRunID             *string
	WhyRefs               []domain.WhyReference
	Rules                 []string
	CornerCases           []string
	Actor                 identity.Actor
	CorrelationID         string
}

// ConfirmLowRiskCommand defines inputs to confirm a low-risk Proposed DecisionNode.
type ConfirmLowRiskCommand struct {
	BUID             string
	NodeID           domain.NodeID
	ExpectedVersion  int64
	ConfirmationNote string
	WhyRefs          []domain.WhyReference
	Actor            identity.Actor
	CorrelationID    string
}

// TransitionLowRiskCommand defines inputs for low-risk state transitions.
type TransitionLowRiskCommand struct {
	BUID            string
	NodeID          domain.NodeID
	ExpectedVersion int64
	FromState       domain.LifecycleState
	TargetState     domain.LifecycleState
	Note            string
	Actor           identity.Actor
	CorrelationID   string
}

// CreateImpactEdgeCommand defines inputs to create an ImpactEdge.
type CreateImpactEdgeCommand struct {
	BUID            string
	ExpectedVersion int64
	SourceNodeID    domain.NodeID
	TargetNodeID    domain.NodeID
	EdgeType        string
	Actor           identity.Actor
	CorrelationID   string
}

// ListNodesQuery filters DecisionNodes in a BU.
type ListNodesQuery struct {
	BUID           string
	NodeType       string
	LifecycleState string
}

// IdempotentActionResult aliases txkit.IdempotentActionResult for transition compatibility.
type IdempotentActionResult = txkit.IdempotentActionResult

// IdempotentReplayResult aliases txkit.IdempotentReplayResult for transition compatibility.
type IdempotentReplayResult = txkit.IdempotentReplayResult

// Service orchestrates DecisionNode and ImpactEdge use cases over TxManager, EventStore, and DecisionRepository.
type Service struct {
	txkit.IdempotentExecutor
	txManager   database.TxManager
	events      auditstore.EventStore
	repo        auditstore.DecisionRepository
	eventIDGen  idgen.Generator
	entityIDGen idgen.Generator
	now         func() time.Time
}

// NewService constructs a Service via constructor injection.
func NewService(
	txManager database.TxManager,
	events auditstore.EventStore,
	repo auditstore.DecisionRepository,
	eventIDGen idgen.Generator,
	entityIDGen idgen.Generator,
) *Service {
	if eventIDGen == nil {
		panic("application/decision: NewService eventIDGen must not be nil")
	}
	if entityIDGen == nil {
		entityIDGen = idgen.UUIDv4()
	}
	return &Service{
		IdempotentExecutor: txkit.NewIdempotentExecutor(txManager),
		txManager:          txManager,
		events:             events,
		repo:               repo,
		eventIDGen:         eventIDGen,
		entityIDGen:        entityIDGen,
		now:                func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}
