package decision

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

func (s *Service) CreateImpactEdge(ctx context.Context, cmd CreateImpactEdgeCommand) (domain.ImpactEdge, error) {
	return txkit.WithinTxValue(ctx, s.txManager, func(txCtx context.Context) (domain.ImpactEdge, error) {
		return s.CreateImpactEdgeTx(txCtx, cmd)
	})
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
		return domain.ImpactEdge{}, txkit.WrapConflict(err)
	}
	if err := s.repo.UpsertEdge(ctx, edge, env.EventSeq); err != nil {
		return domain.ImpactEdge{}, err
	}

	return edge, nil
}
