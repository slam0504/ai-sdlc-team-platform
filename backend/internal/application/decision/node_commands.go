package decision

import (
	"context"
	"errors"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

func (s *Service) CreateNode(ctx context.Context, cmd CreateNodeCommand) (auditstore.DecisionNodeView, error) {
	return txkit.WithinTxValue(ctx, s.txManager, func(txCtx context.Context) (auditstore.DecisionNodeView, error) {
		return s.CreateNodeTx(txCtx, cmd)
	})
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

	lastSeq, err := s.appendNode(ctx, node, 0, cmd.Actor, cmd.CorrelationID, now)
	if err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	out := viewFromNode(node, lastSeq)
	if err := s.repo.UpsertNode(ctx, out); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	return out, nil
}

func (s *Service) ReviseNode(ctx context.Context, cmd ReviseNodeCommand) (auditstore.DecisionNodeView, error) {
	return txkit.WithinTxValue(ctx, s.txManager, func(txCtx context.Context) (auditstore.DecisionNodeView, error) {
		return s.ReviseNodeTx(txCtx, cmd)
	})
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

func (s *Service) ConfirmLowRisk(ctx context.Context, cmd ConfirmLowRiskCommand) (auditstore.DecisionNodeView, error) {
	return txkit.WithinTxValue(ctx, s.txManager, func(txCtx context.Context) (auditstore.DecisionNodeView, error) {
		return s.ConfirmLowRiskTx(txCtx, cmd)
	})
}

// ConfirmLowRiskTx executes ConfirmLowRisk inside the caller's active transaction context.
func (s *Service) ConfirmLowRiskTx(ctx context.Context, cmd ConfirmLowRiskCommand) (auditstore.DecisionNodeView, error) {
	now := s.now().UTC().Truncate(time.Microsecond)
	return s.mutateNodeTx(ctx, cmd.BUID, cmd.NodeID, cmd.ExpectedVersion, cmd.Actor, cmd.CorrelationID, now, func(node *domain.DecisionNode) error {
		return node.ConfirmLowRisk(cmd.Actor.Role, cmd.ConfirmationNote, cmd.WhyRefs, s.eventIDGen.New(), now)
	})
}

func (s *Service) TransitionLowRisk(ctx context.Context, cmd TransitionLowRiskCommand) (auditstore.DecisionNodeView, error) {
	return txkit.WithinTxValue(ctx, s.txManager, func(txCtx context.Context) (auditstore.DecisionNodeView, error) {
		return s.TransitionLowRiskTx(txCtx, cmd)
	})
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
		return auditstore.DecisionNodeView{}, txkit.WrapConflict(&auditstore.ConcurrencyConflictError{
			AggregateID:     string(nodeID),
			ExpectedVersion: expectedVersion,
			CurrentVersion:  view.AggregateVersion,
		})
	}

	node := nodeFromView(view)
	if err := mutate(node); err != nil {
		return auditstore.DecisionNodeView{}, err
	}

	lastSeq, err := s.appendNode(ctx, node, expectedVersion, actor, correlationID, now)
	if err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	out := viewFromNode(node, lastSeq)
	if err := s.repo.UpsertNode(ctx, out); err != nil {
		return auditstore.DecisionNodeView{}, err
	}
	return out, nil
}
