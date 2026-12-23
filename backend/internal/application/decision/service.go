package decision

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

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

// IdempotentActionResult captures the business write output to persist in IdempotencyStore.
type IdempotentActionResult struct {
	Status           int
	ResponseBody     json.RawMessage
	AggregateID      string
	ResultingVersion int64
}

// IdempotentReplayResult captures the executed or replayed result from ExecuteIdempotent.
type IdempotentReplayResult struct {
	Status           int
	ResponseBody     json.RawMessage
	ResultingVersion int64
	Replayed         bool
}

// Service orchestrates DecisionNode and ImpactEdge use cases over TxManager, EventStore, and DecisionRepository.
type Service struct {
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
		txManager:   txManager,
		events:      events,
		repo:        repo,
		eventIDGen:  eventIDGen,
		entityIDGen: entityIDGen,
		now:         func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// ExecuteIdempotent runs LockScope -> Get -> business action -> Save inside a single database transaction.
func (s *Service) ExecuteIdempotent(
	ctx context.Context,
	idem auditstore.IdempotencyStore,
	key auditstore.IdempotencyKey,
	requestFingerprint string,
	expiresAt time.Time,
	fn func(txCtx context.Context) (IdempotentActionResult, error),
) (IdempotentReplayResult, error) {
	var result IdempotentReplayResult
	if err := s.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		if idem != nil {
			if err := idem.LockScope(txCtx, key); err != nil {
				return err
			}
			rec, found, err := idem.Get(txCtx, key)
			if err != nil {
				return err
			}
			if found {
				if rec.RequestFingerprint != requestFingerprint {
					return ddd.NewRuleViolation("IDEMPOTENCY_PAYLOAD_MISMATCH", "idempotency key reused with a different request payload")
				}
				result = IdempotentReplayResult{
					Status:           rec.ResponseStatus,
					ResponseBody:     rec.ResponseBody,
					ResultingVersion: rec.ResultingVersion,
					Replayed:         true,
				}
				return nil
			}
		}

		actionRes, err := fn(txCtx)
		if err != nil {
			return err
		}

		if idem != nil {
			if err := idem.Save(txCtx, auditstore.IdempotencyRecord{
				Scope:              key,
				RequestFingerprint: requestFingerprint,
				ResponseStatus:     actionRes.Status,
				ResponseBody:       actionRes.ResponseBody,
				AggregateID:        actionRes.AggregateID,
				ResultingVersion:   actionRes.ResultingVersion,
				ExpiresAt:          expiresAt,
			}); err != nil {
				return err
			}
		}

		result = IdempotentReplayResult{
			Status:           actionRes.Status,
			ResponseBody:     actionRes.ResponseBody,
			ResultingVersion: actionRes.ResultingVersion,
			Replayed:         false,
		}
		return nil
	}); err != nil {
		return IdempotentReplayResult{}, err
	}
	return result, nil
}

func (s *Service) CreateNode(ctx context.Context, cmd CreateNodeCommand) (auditstore.DecisionNodeView, error) {
	var out auditstore.DecisionNodeView
	if err := s.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		view, err := s.CreateNodeTx(txCtx, cmd)
		if err != nil {
			return err
		}
		out = view
		return nil
	}); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	return out, nil
}

// CreateNodeTx executes CreateNode inside the caller's active transaction context.
func (s *Service) CreateNodeTx(ctx context.Context, cmd CreateNodeCommand) (auditstore.DecisionNodeView, error) {
	if cmd.ExpectedVersion != 0 {
		return auditstore.DecisionNodeView{}, errorsx.New(errorsx.CodeInvalidArgument, "create requires If-Match \"0\"")
	}
	nodeType, err := domain.ParseNodeType(cmd.NodeType)
	if err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	ownerRole, err := identity.ParseRole(cmd.OwnerRole)
	if err != nil {
		return auditstore.DecisionNodeView{}, err
	}

	now := s.now().UTC().Truncate(time.Microsecond)
	nodeID := domain.NodeID("node-" + strings.ToLower(s.eventIDGen.New()))
	eventID := s.eventIDGen.New()
	node, err := domain.NewDecisionNode(domain.NewNodeParams{
		ID:                    nodeID,
		BUID:                  cmd.BUID,
		NodeType:              nodeType,
		Title:                 cmd.Title,
		Summary:               cmd.Summary,
		OwnerUserID:           cmd.OwnerUserID,
		OwnerRole:             ownerRole,
		ActivePayingCustomers: cmd.ActivePayingCustomers,
		VisibilityGroup:       cmd.VisibilityGroup,
		SpecDigest:            cmd.SpecDigest,
		CodeCommitSHA:         cmd.CodeCommitSHA,
		TaskRunID:             cmd.TaskRunID,
		WhyRefs:               cmd.WhyRefs,
		Rules:                 cmd.Rules,
		CornerCases:           cmd.CornerCases,
		EventID:               eventID,
		Now:                   now,
	})
	if err != nil {
		return auditstore.DecisionNodeView{}, err
	}

	lastSeq, err := s.appendNodeEvents(ctx, node, 0, cmd.Actor, cmd.CorrelationID, now)
	if err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	out := viewFromNode(node, lastSeq)
	if err := s.repo.UpsertNode(ctx, out); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	return out, nil
}

func (s *Service) GetNode(ctx context.Context, buID string, nodeID domain.NodeID) (auditstore.DecisionNodeView, error) {
	if err := domain.ValidateBUID(buID); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	if _, err := domain.ParseNodeID(string(nodeID)); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	view, err := s.repo.GetNode(ctx, buID, nodeID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return auditstore.DecisionNodeView{}, errorsx.Wrap(errorsx.CodeNotFound, "decision node not found", err)
		}
		return auditstore.DecisionNodeView{}, err
	}
	return view, nil
}

func (s *Service) ListNodes(ctx context.Context, q ListNodesQuery) ([]auditstore.DecisionNodeView, error) {
	if err := domain.ValidateBUID(q.BUID); err != nil {
		return nil, err
	}
	var filterType domain.NodeType
	if q.NodeType != "" {
		parsed, err := domain.ParseNodeType(q.NodeType)
		if err != nil {
			return nil, err
		}
		filterType = parsed
	}
	var filterState domain.LifecycleState
	if q.LifecycleState != "" {
		st := domain.LifecycleState(strings.TrimSpace(q.LifecycleState))
		if !st.IsValid() {
			return nil, ddd.NewRuleViolation("INVALID_LIFECYCLE_STATE", "unsupported lifecycle_state: "+q.LifecycleState)
		}
		filterState = st
	}

	items, err := s.repo.ListNodes(ctx, q.BUID)
	if err != nil {
		return nil, err
	}
	if filterType == "" && filterState == "" {
		return items, nil
	}
	filtered := make([]auditstore.DecisionNodeView, 0, len(items))
	for _, it := range items {
		if filterType != "" && it.NodeType != filterType {
			continue
		}
		if filterState != "" && it.LifecycleState != filterState {
			continue
		}
		filtered = append(filtered, it)
	}
	return filtered, nil
}

func (s *Service) ReviseNode(ctx context.Context, cmd ReviseNodeCommand) (auditstore.DecisionNodeView, error) {
	var out auditstore.DecisionNodeView
	if err := s.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		view, err := s.ReviseNodeTx(txCtx, cmd)
		if err != nil {
			return err
		}
		out = view
		return nil
	}); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	return out, nil
}

// ReviseNodeTx executes ReviseNode inside the caller's active transaction context
// and propagates Stale status to Active downstream nodes along PropagatesStale edges.
func (s *Service) ReviseNodeTx(ctx context.Context, cmd ReviseNodeCommand) (auditstore.DecisionNodeView, error) {
	now := s.now().UTC().Truncate(time.Microsecond)
	updated, err := s.mutateNodeTx(ctx, cmd.BUID, cmd.NodeID, cmd.ExpectedVersion, cmd.Actor, cmd.CorrelationID, now, func(node *domain.DecisionNode) error {
		if cmd.Actor.Role == identity.RoleAgent && node.LifecycleState() != domain.StateProposed {
			return errorsx.New(errorsx.CodeForbidden, "agent can only revise Proposed decision nodes")
		}
		return node.Revise(domain.ReviseParams{
			Title:                 cmd.Title,
			Summary:               cmd.Summary,
			ActivePayingCustomers: cmd.ActivePayingCustomers,
			SpecDigest:            cmd.SpecDigest,
			CodeCommitSHA:         cmd.CodeCommitSHA,
			TaskRunID:             cmd.TaskRunID,
			WhyRefs:               cmd.WhyRefs,
			Rules:                 cmd.Rules,
			CornerCases:           cmd.CornerCases,
			EventID:               s.eventIDGen.New(),
			Now:                   now,
		})
	})
	if err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	if err := s.propagateStaleTx(ctx, updated, cmd.Actor, cmd.CorrelationID, now); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	return updated, nil
}

const maxStalePropagationNodes = 1000

func (s *Service) propagateStaleTx(
	ctx context.Context,
	upstream auditstore.DecisionNodeView,
	actor identity.Actor,
	correlationID string,
	now time.Time,
) error {
	queue := []domain.NodeID{upstream.NodeID}
	visited := map[domain.NodeID]bool{upstream.NodeID: true}
	reason := fmt.Sprintf("upstream %s revised to version %d", upstream.NodeID, upstream.AggregateVersion)

	for len(queue) > 0 {
		currID := queue[0]
		queue = queue[1:]

		edges, err := s.repo.ListDownstreamEdges(ctx, upstream.BUID, currID)
		if err != nil {
			return err
		}
		for _, edge := range edges {
			if !edge.IsActive || !edge.EdgeType.PropagatesStale() {
				continue
			}
			childID, ok := downstreamTargetForEdge(edge, currID)
			if !ok || visited[childID] {
				continue
			}
			visited[childID] = true
			if len(visited)-1 > maxStalePropagationNodes {
				return ddd.NewRuleViolation(
					"STALE_PROPAGATION_LIMIT_EXCEEDED",
					fmt.Sprintf("stale propagation exceeded maximum %d downstream nodes", maxStalePropagationNodes),
				)
			}

			childView, err := s.repo.GetNode(ctx, upstream.BUID, childID)
			if err != nil {
				if errors.Is(err, auditstore.ErrNotFound) {
					continue
				}
				return err
			}
			if childView.LifecycleState == domain.StateActive {
				childNode := nodeFromView(childView)
				if err := childNode.MarkStaleFromUpstream(actor.Role, reason, s.eventIDGen.New(), now); err != nil {
					return err
				}
				lastSeq, err := s.appendNodeEvents(ctx, childNode, childView.AggregateVersion, actor, correlationID, now)
				if err != nil {
					return err
				}
				if err := s.repo.UpsertNode(ctx, viewFromNode(childNode, lastSeq)); err != nil {
					return err
				}
			}
			queue = append(queue, childID)
		}
	}
	return nil
}

func downstreamTargetForEdge(edge domain.ImpactEdge, upstreamID domain.NodeID) (domain.NodeID, bool) {
	switch edge.EdgeType {
	case domain.EdgeDependsOn, domain.EdgeImplements:
		if edge.TargetNodeID == upstreamID {
			return edge.SourceNodeID, true
		}
	case domain.EdgeSupports:
		if edge.SourceNodeID == upstreamID {
			return edge.TargetNodeID, true
		}
	}
	return "", false
}

func (s *Service) ConfirmLowRisk(ctx context.Context, cmd ConfirmLowRiskCommand) (auditstore.DecisionNodeView, error) {
	var out auditstore.DecisionNodeView
	if err := s.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		view, err := s.ConfirmLowRiskTx(txCtx, cmd)
		if err != nil {
			return err
		}
		out = view
		return nil
	}); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	return out, nil
}

// ConfirmLowRiskTx executes ConfirmLowRisk inside the caller's active transaction context.
func (s *Service) ConfirmLowRiskTx(ctx context.Context, cmd ConfirmLowRiskCommand) (auditstore.DecisionNodeView, error) {
	now := s.now().UTC().Truncate(time.Microsecond)
	return s.mutateNodeTx(ctx, cmd.BUID, cmd.NodeID, cmd.ExpectedVersion, cmd.Actor, cmd.CorrelationID, now, func(node *domain.DecisionNode) error {
		return node.ConfirmLowRisk(cmd.Actor.Role, cmd.ConfirmationNote, cmd.WhyRefs, s.eventIDGen.New(), now)
	})
}

func (s *Service) TransitionLowRisk(ctx context.Context, cmd TransitionLowRiskCommand) (auditstore.DecisionNodeView, error) {
	var out auditstore.DecisionNodeView
	if err := s.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		view, err := s.TransitionLowRiskTx(txCtx, cmd)
		if err != nil {
			return err
		}
		out = view
		return nil
	}); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	return out, nil
}

// TransitionLowRiskTx executes TransitionLowRisk inside the caller's active transaction context.
func (s *Service) TransitionLowRiskTx(ctx context.Context, cmd TransitionLowRiskCommand) (auditstore.DecisionNodeView, error) {
	now := s.now().UTC().Truncate(time.Microsecond)
	return s.mutateNodeTx(ctx, cmd.BUID, cmd.NodeID, cmd.ExpectedVersion, cmd.Actor, cmd.CorrelationID, now, func(node *domain.DecisionNode) error {
		if !node.LifecycleState().IsTerminal() && cmd.FromState != "" && node.LifecycleState() != cmd.FromState {
			return ddd.NewRuleViolation("INVALID_TRANSITION_STATE", "from_lifecycle_state does not match current node lifecycle_state")
		}
		return node.TransitionLowRisk(cmd.TargetState, cmd.Actor.Role, cmd.Note, s.eventIDGen.New(), now)
	})
}

func (s *Service) mutateNodeTx(
	ctx context.Context,
	buID string,
	nodeID domain.NodeID,
	expectedVersion int64,
	actor identity.Actor,
	correlationID string,
	now time.Time,
	mutate func(*domain.DecisionNode) error,
) (auditstore.DecisionNodeView, error) {
	if err := domain.ValidateBUID(buID); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	if _, err := domain.ParseNodeID(string(nodeID)); err != nil {
		return auditstore.DecisionNodeView{}, err
	}

	view, err := s.repo.GetNode(ctx, buID, nodeID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return auditstore.DecisionNodeView{}, errorsx.Wrap(errorsx.CodeNotFound, "decision node not found", err)
		}
		return auditstore.DecisionNodeView{}, err
	}
	if view.AggregateVersion != expectedVersion {
		return auditstore.DecisionNodeView{}, wrapConflictError(&auditstore.ConcurrencyConflictError{
			AggregateID:     string(nodeID),
			ExpectedVersion: expectedVersion,
			CurrentVersion:  view.AggregateVersion,
		})
	}

	node := nodeFromView(view)
	if err := mutate(node); err != nil {
		return auditstore.DecisionNodeView{}, err
	}

	lastSeq, err := s.appendNodeEvents(ctx, node, expectedVersion, actor, correlationID, now)
	if err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	out := viewFromNode(node, lastSeq)
	if err := s.repo.UpsertNode(ctx, out); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	return out, nil
}

func (s *Service) CreateImpactEdge(ctx context.Context, cmd CreateImpactEdgeCommand) (domain.ImpactEdge, error) {
	var out domain.ImpactEdge
	if err := s.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		edge, err := s.CreateImpactEdgeTx(txCtx, cmd)
		if err != nil {
			return err
		}
		out = edge
		return nil
	}); err != nil {
		return domain.ImpactEdge{}, err
	}
	return out, nil
}

// CreateImpactEdgeTx executes CreateImpactEdge inside the caller's active transaction context.
func (s *Service) CreateImpactEdgeTx(ctx context.Context, cmd CreateImpactEdgeCommand) (domain.ImpactEdge, error) {
	if cmd.ExpectedVersion != 0 {
		return domain.ImpactEdge{}, errorsx.New(errorsx.CodeInvalidArgument, "create impact edge requires If-Match \"0\"")
	}
	edgeType, err := domain.ParseEdgeType(cmd.EdgeType)
	if err != nil {
		return domain.ImpactEdge{}, err
	}

	now := s.now().UTC().Truncate(time.Microsecond)
	edgeID := domain.EdgeID("edge-" + strings.ToLower(s.eventIDGen.New()))
	edge, err := domain.NewImpactEdge(edgeID, cmd.BUID, cmd.SourceNodeID, cmd.TargetNodeID, edgeType, now)
	if err != nil {
		return domain.ImpactEdge{}, err
	}

	if _, err := s.repo.GetNode(ctx, cmd.BUID, cmd.SourceNodeID); err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return domain.ImpactEdge{}, errorsx.Wrap(errorsx.CodeNotFound, "source_node_id not found", err)
		}
		return domain.ImpactEdge{}, err
	}
	if _, err := s.repo.GetNode(ctx, cmd.BUID, cmd.TargetNodeID); err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return domain.ImpactEdge{}, errorsx.Wrap(errorsx.CodeNotFound, "target_node_id not found", err)
		}
		return domain.ImpactEdge{}, err
	}

	eventID := s.eventIDGen.New()
	correlationID := cmd.CorrelationID
	if correlationID == "" {
		correlationID = "corr-" + s.entityIDGen.New()
	}
	payload, err := json.Marshal(domain.ImpactEdgeCreated{
		BaseEvent: ddd.BaseEvent{
			ID:            eventID,
			Name:          "ImpactEdgeCreated",
			AggregateKey:  string(edge.ID),
			AggregateKind: domain.AggregateTypeImpactEdge,
			At:            now,
			Ver:           1,
		},
		BUID:         edge.BUID,
		SourceNodeID: edge.SourceNodeID,
		TargetNodeID: edge.TargetNodeID,
		EdgeType:     edge.EdgeType,
	})
	if err != nil {
		return domain.ImpactEdge{}, err
	}
	env, err := s.events.Append(ctx, auditstore.AppendInput{
		EventID:         eventID,
		BUID:            edge.BUID,
		AggregateType:   domain.AggregateTypeImpactEdge,
		AggregateID:     string(edge.ID),
		ExpectedVersion: 0,
		EventType:       "ImpactEdgeCreated",
		SchemaVersion:   1,
		OccurredAt:      now,
		Actor:           cmd.Actor,
		CausationID:     "cmd-" + s.entityIDGen.New(),
		CorrelationID:   correlationID,
		PIIClass:        "none",
		Payload:         payload,
	})
	if err != nil {
		return domain.ImpactEdge{}, wrapConflictError(err)
	}
	if err := s.repo.UpsertEdge(ctx, edge, env.EventSeq); err != nil {
		return domain.ImpactEdge{}, err
	}

	return edge, nil
}

func (s *Service) ListImpactEdges(ctx context.Context, buID string) ([]domain.ImpactEdge, error) {
	if err := domain.ValidateBUID(buID); err != nil {
		return nil, err
	}
	return s.repo.ListEdges(ctx, buID)
}

func (s *Service) ListEvents(ctx context.Context, buID string, limit int) ([]auditstore.EventEnvelope, auditstore.ChainHead, error) {
	head, err := s.events.ReadChainHead(ctx)
	if err != nil {
		return nil, auditstore.ChainHead{}, err
	}
	events, err := s.events.ListEvents(ctx, buID, limit)
	if err != nil {
		return nil, auditstore.ChainHead{}, err
	}
	return events, head, nil
}

func (s *Service) VerifyHashChain(ctx context.Context) (auditstore.ChainVerificationResult, error) {
	return s.events.VerifyHashChain(ctx)
}

func (s *Service) appendNodeEvents(
	ctx context.Context,
	node *domain.DecisionNode,
	expectedBaseVersion int64,
	actor identity.Actor,
	correlationID string,
	now time.Time,
) (int64, error) {
	events := node.DomainEvents()
	var lastSeq int64
	expVer := expectedBaseVersion
	causation := "cmd-" + s.entityIDGen.New()
	if correlationID == "" {
		correlationID = "corr-" + s.entityIDGen.New()
	}

	for _, evt := range events {
		eventID := evt.EventID()
		if eventID == "" {
			eventID = s.eventIDGen.New()
		}
		occurredAt := evt.OccurredAt()
		if occurredAt.IsZero() {
			occurredAt = now
		}
		occurredAt = occurredAt.UTC().Truncate(time.Microsecond)

		payload, err := json.Marshal(evt)
		if err != nil {
			return 0, err
		}
		env, err := s.events.Append(ctx, auditstore.AppendInput{
			EventID:         eventID,
			BUID:            node.BUID(),
			AggregateType:   domain.AggregateTypeDecisionNode,
			AggregateID:     string(node.ID()),
			ExpectedVersion: expVer,
			EventType:       evt.EventName(),
			SchemaVersion:   1,
			OccurredAt:      occurredAt,
			Actor:           actor,
			CausationID:     causation,
			CorrelationID:   correlationID,
			PIIClass:        "none",
			Payload:         payload,
		})
		if err != nil {
			return 0, wrapConflictError(err)
		}
		lastSeq = env.EventSeq
		expVer = env.AggregateVersion
	}
	node.ClearEvents()
	return lastSeq, nil
}

func wrapConflictError(err error) error {
	var conflict *auditstore.ConcurrencyConflictError
	if errors.As(err, &conflict) {
		return errorsx.Wrap(errorsx.CodeConflict, "optimistic locking conflict", conflict).
			WithDetail("current_version", conflict.CurrentVersion).
			WithDetail("expected_version", conflict.ExpectedVersion).
			WithDetail("aggregate_id", conflict.AggregateID)
	}
	return err
}

func viewFromNode(n *domain.DecisionNode, lastEventSeq int64) auditstore.DecisionNodeView {
	return auditstore.DecisionNodeView{
		NodeID:                n.ID(),
		BUID:                  n.BUID(),
		NodeType:              n.NodeType(),
		LifecycleState:        n.LifecycleState(),
		RiskTier:              n.RiskTier(),
		AggregateVersion:      n.Version(),
		Title:                 n.Title(),
		Summary:               n.Summary(),
		OwnerUserID:           n.OwnerUserID(),
		OwnerRole:             n.OwnerRole(),
		ActivePayingCustomers: n.ActivePayingCustomers(),
		VisibilityGroup:       n.VisibilityGroup(),
		SpecDigest:            n.SpecDigest(),
		CodeCommitSHA:         n.CodeCommitSHA(),
		TaskRunID:             n.TaskRunID(),
		WhyRefs:               n.WhyRefs(),
		Rules:                 n.Rules(),
		CornerCases:           n.CornerCases(),
		StaleReason:           n.StaleReason(),
		LastEventSeq:          lastEventSeq,
		CreatedAt:             n.CreatedAt(),
		UpdatedAt:             n.UpdatedAt(),
	}
}

func nodeFromView(v auditstore.DecisionNodeView) *domain.DecisionNode {
	return domain.RehydrateDecisionNode(domain.RehydrateNodeParams{
		ID:                    v.NodeID,
		BUID:                  v.BUID,
		NodeType:              v.NodeType,
		LifecycleState:        v.LifecycleState,
		RiskTier:              v.RiskTier,
		Version:               v.AggregateVersion,
		Title:                 v.Title,
		Summary:               v.Summary,
		OwnerUserID:           v.OwnerUserID,
		OwnerRole:             v.OwnerRole,
		ActivePayingCustomers: v.ActivePayingCustomers,
		VisibilityGroup:       v.VisibilityGroup,
		SpecDigest:            v.SpecDigest,
		CodeCommitSHA:         v.CodeCommitSHA,
		TaskRunID:             v.TaskRunID,
		WhyRefs:               v.WhyRefs,
		Rules:                 v.Rules,
		CornerCases:           v.CornerCases,
		StaleReason:           v.StaleReason,
		CreatedAt:             v.CreatedAt,
		UpdatedAt:             v.UpdatedAt,
	})
}
