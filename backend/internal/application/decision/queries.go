package decision

import (
	"context"
	"errors"
	"strings"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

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
