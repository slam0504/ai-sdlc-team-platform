package agentbridge

import (
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/discussionstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

// Service orchestrates personal AI Agent profiles, handoff packages, and MCP tool use cases.
type Service struct {
	profiles           portsagent.ProfileStore
	renderer           portsagent.HandoffRenderer
	txManager          database.TxManager
	events             auditstore.EventStore
	idem               auditstore.IdempotencyStore
	decisions          auditstore.DecisionRepository
	gates              auditstore.GateRepository
	discussions        discussionstore.Store
	plans              planstore.Repository
	delegations        plandelegation.Repository
	snapshots          plandelegation.SnapshotStore
	delegationAdvancer plandelegation.StateAdvancer
	decisionSvc        *appdecision.Service
	gateSvc            *appgate.Service
	taskRuns           portsagent.TaskRunStore
	eventIDGen         idgen.Generator
	mcpEndpoint        string
	now                func() time.Time
}

// NewService constructs an agentbridge.Service via constructor injection.
func NewService(
	profiles portsagent.ProfileStore,
	renderer portsagent.HandoffRenderer,
	txManager database.TxManager,
	events auditstore.EventStore,
	idem auditstore.IdempotencyStore,
	decisions auditstore.DecisionRepository,
	gates auditstore.GateRepository,
	decisionSvc *appdecision.Service,
	gateSvc *appgate.Service,
	eventIDGen idgen.Generator,
	mcpEndpoint string,
) *Service {
	if eventIDGen == nil {
		panic("application/agentbridge: NewService eventIDGen must not be nil")
	}
	return &Service{
		profiles:    profiles,
		renderer:    renderer,
		txManager:   txManager,
		events:      events,
		idem:        idem,
		decisions:   decisions,
		gates:       gates,
		decisionSvc: decisionSvc,
		gateSvc:     gateSvc,
		taskRuns:    NewEventBackedTaskRunStore(events, eventIDGen),
		eventIDGen:  eventIDGen,
		mcpEndpoint: strings.TrimSpace(mcpEndpoint),
		now:         func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithNow overrides the service clock (truncated to microseconds in UTC) for deterministic tests.
func (s *Service) WithNow(fn func() time.Time) *Service {
	if fn != nil {
		s.now = func() time.Time { return fn().UTC().Truncate(time.Microsecond) }
	}
	return s
}

// WithTaskRunStore overrides the TaskRunStore seam for testing or storage substitution.
func (s *Service) WithTaskRunStore(store portsagent.TaskRunStore) *Service {
	if store != nil {
		s.taskRuns = store
	}
	return s
}

// WithDiscussionStore injects an optional discussion store for appending authorized discussion notes to /goal handoffs.
func (s *Service) WithDiscussionStore(store discussionstore.Store) *Service {
	if store != nil {
		s.discussions = store
	}
	return s
}

// WithPlanDelegation injects Plan and PlanDelegation repositories and snapshot store for Plan-level MCP tools.
func (s *Service) WithPlanDelegation(
	plans planstore.Repository,
	delegations plandelegation.Repository,
	snapshots plandelegation.SnapshotStore,
) *Service {
	if plans != nil {
		s.plans = plans
	}
	if delegations != nil {
		s.delegations = delegations
	}
	if snapshots != nil {
		s.snapshots = snapshots
	}
	return s
}

// WithDelegationAdvancer injects an optional StateAdvancer for goal.start and taskrun.submit_evidence lifecycle hooks.
func (s *Service) WithDelegationAdvancer(advancer plandelegation.StateAdvancer) *Service {
	s.delegationAdvancer = advancer
	return s
}
