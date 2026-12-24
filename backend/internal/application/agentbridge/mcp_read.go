package agentbridge

import (
	"context"
	"errors"
	"strings"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// PromiseRead executes the promise.read MCP read tool within BU and group ACLs.
func (s *Service) PromiseRead(ctx context.Context, principal identity.Principal, cmd PromiseReadCommand) (PromiseReadResult, error) {
	if err := authorizeMCPTool(principal, agent.ToolPromiseRead, cmd.BUID); err != nil {
		return PromiseReadResult{}, err
	}
	bu, err := s.decisions.GetBusinessUnit(ctx, cmd.BUID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return PromiseReadResult{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
		}
		return PromiseReadResult{}, err
	}

	if strings.TrimSpace(cmd.PromiseID) != "" {
		nodeID, err := decision.ParseNodeID(strings.TrimSpace(cmd.PromiseID))
		if err != nil {
			return PromiseReadResult{}, err
		}
		node, err := s.decisions.GetNode(ctx, cmd.BUID, nodeID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return PromiseReadResult{}, errorsx.Wrap(errorsx.CodeNotFound, "promise node not found", err)
			}
			return PromiseReadResult{}, err
		}
		if node.NodeType != decision.NodePromise {
			return PromiseReadResult{}, errorsx.New(errorsx.CodeNotFound, "target node is not a promise")
		}
		if err := checkNodeGroupACL(principal, bu, node); err != nil {
			return PromiseReadResult{}, err
		}
		return PromiseReadResult{
			BUID:     cmd.BUID,
			Promises: []PromiseSummary{toPromiseSummary(node)},
		}, nil
	}

	nodes, err := s.decisions.ListNodes(ctx, cmd.BUID)
	if err != nil {
		return PromiseReadResult{}, err
	}
	promises := make([]PromiseSummary, 0)
	for _, n := range nodes {
		if n.NodeType != decision.NodePromise {
			continue
		}
		if err := checkNodeGroupACL(principal, bu, n); err != nil {
			continue
		}
		promises = append(promises, toPromiseSummary(n))
	}
	return PromiseReadResult{
		BUID:     cmd.BUID,
		Promises: promises,
	}, nil
}

// GoalGetSnapshot executes the goal.get_snapshot MCP read tool within BU and group ACLs.
func (s *Service) GoalGetSnapshot(ctx context.Context, principal identity.Principal, cmd GoalGetSnapshotCommand) (NodeSnapshot, error) {
	if err := authorizeMCPTool(principal, agent.ToolGoalGetSnapshot, cmd.BUID); err != nil {
		return NodeSnapshot{}, err
	}
	nodeIDStr, err := agent.ParsePlanLink(cmd.BUID, cmd.PlanLink)
	if err != nil {
		return NodeSnapshot{}, err
	}
	nodeID := decision.NodeID(nodeIDStr)

	bu, err := s.decisions.GetBusinessUnit(ctx, cmd.BUID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return NodeSnapshot{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
		}
		return NodeSnapshot{}, err
	}
	node, err := s.decisions.GetNode(ctx, cmd.BUID, nodeID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return NodeSnapshot{}, errorsx.Wrap(errorsx.CodeNotFound, "decision node not found", err)
		}
		return NodeSnapshot{}, err
	}
	if err := checkNodeGroupACL(principal, bu, node); err != nil {
		return NodeSnapshot{}, err
	}

	edgeSummaries, err := s.buildEdgeSummaries(ctx, principal, bu, nodeID)
	if err != nil {
		return NodeSnapshot{}, err
	}
	edges := make([]EdgeSnapshot, 0, len(edgeSummaries))
	for _, e := range edgeSummaries {
		edges = append(edges, EdgeSnapshot{
			Direction:  e.Direction,
			EdgeType:   e.EdgeType,
			PeerNodeID: e.PeerNodeID,
			PeerTitle:  e.PeerTitle,
			PeerState:  e.PeerState,
		})
	}
	gateViews, err := s.gates.ListGatesForTarget(ctx, cmd.BUID, nodeIDStr)
	if err != nil {
		return NodeSnapshot{}, err
	}
	gates := make([]GateSnapshot, 0, len(gateViews))
	for _, g := range gateViews {
		gates = append(gates, toGateSnapshot(g))
	}
	return toNodeSnapshot(node, edges, gates), nil
}
