package decision

import (
	"context"
	"errors"
	"fmt"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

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
				lastSeq, err := s.appendNode(ctx, childNode, childView.AggregateVersion, actor, correlationID, now)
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
	sem, ok := edge.EdgeType.Semantic()
	if !ok || !sem.PropagatesStale {
		return "", false
	}
	if sem.DownstreamIsSource {
		if edge.TargetNodeID == upstreamID {
			return edge.SourceNodeID, true
		}
		return "", false
	}
	if edge.SourceNodeID == upstreamID {
		return edge.TargetNodeID, true
	}
	return "", false
}
