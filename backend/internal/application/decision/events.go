package decision

import (
	"context"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

func (s *Service) appendNode(
	ctx context.Context,
	node *domain.DecisionNode,
	expectedBaseVersion int64,
	actor identity.Actor,
	correlationID string,
	now time.Time,
) (int64, error) {
	return txkit.AppendAggregateEvents(ctx, txkit.AppendEventsParams{
		Events:    s.events,
		Aggregate: node,
		Base: auditstore.AppendInput{
			BUID:          node.BUID(),
			AggregateType: domain.AggregateTypeDecisionNode,
			AggregateID:   string(node.ID()),
			Actor:         actor,
			CorrelationID: correlationID,
		},
		ExpectedBaseVersion: expectedBaseVersion,
		Now:                 now,
		EventIDGen:          s.eventIDGen,
		EntityIDGen:         s.entityIDGen,
	})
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
