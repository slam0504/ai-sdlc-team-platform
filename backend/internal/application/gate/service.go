package gate

import (
	"time"

	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/directory"
	portsgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/gate"
)

// OpenGateCommand defines typed inputs to open a high-risk GateDecision.
type OpenGateCommand struct {
	BUID                   string
	ExpectedVersion        int64
	GateID                 string
	TargetAggregateType    string
	TargetAggregateID      string
	TargetAggregateVersion int64
	Bindings               []gate.BindingEntry
	AuthorUserID           string
	Actor                  identity.Actor
	Principal              identity.Principal
	CorrelationID          string
}

// DecideGateCommand defines typed inputs to approve or reject a GateDecision.
type DecideGateCommand struct {
	BUID            string
	GateDecisionID  gate.GateDecisionID
	ExpectedVersion int64
	Decision        string
	ApproverRole    string
	MFAVerified     bool
	Note            string
	Principal       identity.Principal
	CorrelationID   string
}

// DecideGateResult returns the persisted GateDecisionView and whether target drift or expiry transitioned the gate to expired.
type DecideGateResult struct {
	View        auditstore.GateDecisionView
	Drifted     bool
	DriftReason string
}

// ListGatesQuery filters GateDecisions in a BU.
type ListGatesQuery struct {
	BUID              string
	GateID            string
	State             string
	TargetAggregateID string
}

// IdempotentActionResult captures the business write output to persist in IdempotencyStore.
type IdempotentActionResult = txkit.IdempotentActionResult

// IdempotentReplayResult captures the executed or replayed result from ExecuteIdempotent.
type IdempotentReplayResult = txkit.IdempotentReplayResult

// Service orchestrates high-risk GateDecision creation and SoD sign-offs.
type Service struct {
	txkit.IdempotentExecutor
	txManager      database.TxManager
	events         auditstore.EventStore
	gateRepo       auditstore.GateRepository
	decisionRepo   auditstore.DecisionRepository
	directoryStore directory.Store
	targetResolver portsgate.TargetResolver
	matrix         gate.PolicyMatrix
	eventIDGen     idgen.Generator
	entityIDGen    idgen.Generator
	now            func() time.Time
}

// NewService constructs gate.Service via constructor injection.
func NewService(
	txManager database.TxManager,
	events auditstore.EventStore,
	gateRepo auditstore.GateRepository,
	decisionRepo auditstore.DecisionRepository,
	directoryStore directory.Store,
	matrix gate.PolicyMatrix,
	eventIDGen idgen.Generator,
	entityIDGen idgen.Generator,
) *Service {
	if eventIDGen == nil {
		panic("application/gate: NewService eventIDGen must not be nil")
	}
	if entityIDGen == nil {
		entityIDGen = idgen.UUIDv4()
	}
	return &Service{
		IdempotentExecutor: txkit.NewIdempotentExecutor(txManager),
		txManager:          txManager,
		events:             events,
		gateRepo:           gateRepo,
		decisionRepo:       decisionRepo,
		directoryStore:     directoryStore,
		targetResolver:     NewDefaultTargetResolver(events, decisionRepo, directoryStore),
		matrix:             matrix,
		eventIDGen:         eventIDGen,
		entityIDGen:        entityIDGen,
		now:                func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithTargetResolver overrides the target resolver seam for custom gate target types.
func (s *Service) WithTargetResolver(r portsgate.TargetResolver) *Service {
	if r != nil {
		s.targetResolver = r
	}
	return s
}

// WithNow overrides the service clock (truncated to microseconds in UTC) for deterministic tests.
func (s *Service) WithNow(fn func() time.Time) *Service {
	if fn != nil {
		s.now = func() time.Time { return fn().UTC().Truncate(time.Microsecond) }
	}
	return s
}

// PolicyMatrix returns the configured Gate PolicyMatrix.
func (s *Service) PolicyMatrix() gate.PolicyMatrix {
	return s.matrix
}
