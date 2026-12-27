package agentbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/discussion"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// ListPermittedBusinessUnits lists business units accessible to the authenticated principal.
func (s *Service) ListPermittedBusinessUnits(ctx context.Context, principal identity.Principal) ([]auditstore.BusinessUnitView, error) {
	if err := ensureBusinessReadablePrincipal(principal); err != nil {
		return nil, err
	}
	exactBUs := exactValidBUIDs(principal.BUIDs)
	if len(exactBUs) == 0 {
		return []auditstore.BusinessUnitView{}, nil
	}
	items, err := s.decisions.ListBusinessUnits(ctx, exactBUs)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []auditstore.BusinessUnitView{}, nil
	}
	return items, nil
}

// GetProfile returns the caller's (or agent owner's) agent profile, falling back to DefaultProfile.
func (s *Service) GetProfile(ctx context.Context, principal identity.Principal) (agent.Profile, error) {
	if err := ensureProfileReadablePrincipal(principal); err != nil {
		return agent.Profile{}, err
	}
	ownerID := principal.EffectiveOwnerID()
	prof, err := s.profiles.Get(ctx, ownerID)
	if err != nil {
		if errors.Is(err, portsagent.ErrNotFound) {
			return agent.DefaultProfile(ownerID, s.now()), nil
		}
		return agent.Profile{}, err
	}
	return prof, nil
}

// UpdateProfile validates and persists a human user's personal AI agent profile.
func (s *Service) UpdateProfile(ctx context.Context, principal identity.Principal, cmd UpdateProfileCommand) (agent.Profile, error) {
	if strings.TrimSpace(principal.UserID) == "" {
		return agent.Profile{}, errorsx.New(errorsx.CodeUnauthorized, "authentication required")
	}
	if principal.IsAgent {
		return agent.Profile{}, errorsx.New(errorsx.CodeForbidden, "agents cannot modify employee agent profile")
	}
	if principal.HasRole(identity.RolePlatformAdmin) || principal.OwnerHasRole(identity.RolePlatformAdmin) {
		return agent.Profile{}, errorsx.New(errorsx.CodeForbidden, "platform_admin cannot configure business agent profile")
	}
	if principal.HasRole(identity.RoleAuditor) || principal.OwnerHasRole(identity.RoleAuditor) {
		return agent.Profile{}, errorsx.New(errorsx.CodeForbidden, "auditor role is strictly read-only")
	}

	prof, err := agent.ValidateProfile(agent.Profile{
		UserID:                principal.UserID,
		AgentType:             agent.AgentType(cmd.AgentType),
		WorkspacePathTemplate: cmd.WorkspacePathTemplate,
		OutputFormat:          agent.OutputFormat(cmd.OutputFormat),
		EnabledTools:          cmd.EnabledTools,
		CustomConfig:          cmd.CustomConfig,
		UpdatedAt:             s.now(),
	})
	if err != nil {
		return agent.Profile{}, err
	}
	if err := s.profiles.Upsert(ctx, prof); err != nil {
		return agent.Profile{}, err
	}
	return prof, nil
}

// BuildHandoff renders a local AI agent handoff package for an authorized BU and DecisionNode.
func (s *Service) BuildHandoff(ctx context.Context, principal identity.Principal, buID string, nodeID decision.NodeID, overrideAgentType string) (agent.HandoffPackage, error) {
	if err := ensureBusinessReadablePrincipal(principal); err != nil {
		return agent.HandoffPackage{}, err
	}
	if err := checkExactBUAccess(principal, buID); err != nil {
		return agent.HandoffPackage{}, err
	}
	parsedNodeID, err := decision.ParseNodeID(string(nodeID))
	if err != nil {
		return agent.HandoffPackage{}, err
	}

	var overrideType agent.AgentType
	if strings.TrimSpace(overrideAgentType) != "" {
		overrideType, err = agent.ParseAgentType(overrideAgentType)
		if err != nil {
			return agent.HandoffPackage{}, err
		}
	}

	bu, err := s.decisions.GetBusinessUnit(ctx, buID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return agent.HandoffPackage{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
		}
		return agent.HandoffPackage{}, err
	}
	node, err := s.decisions.GetNode(ctx, buID, parsedNodeID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return agent.HandoffPackage{}, errorsx.Wrap(errorsx.CodeNotFound, "decision node not found", err)
		}
		return agent.HandoffPackage{}, err
	}
	if err := checkNodeGroupACL(principal, bu, node); err != nil {
		return agent.HandoffPackage{}, err
	}

	ownerID := principal.EffectiveOwnerID()
	prof, err := s.profiles.Get(ctx, ownerID)
	if err != nil {
		if errors.Is(err, portsagent.ErrNotFound) {
			prof = agent.DefaultProfile(ownerID, s.now())
		} else {
			return agent.HandoffPackage{}, err
		}
	}
	if overrideType != "" {
		prof.AgentType = overrideType
	}

	edgeSummaries, err := s.buildEdgeSummaries(ctx, principal, bu, parsedNodeID)
	if err != nil {
		return agent.HandoffPackage{}, err
	}
	gateViews, err := s.gates.ListGatesForTarget(ctx, buID, string(parsedNodeID))
	if err != nil {
		return agent.HandoffPackage{}, err
	}
	gateSummaries := make([]agent.GateStatusSummary, 0, len(gateViews))
	for _, g := range gateViews {
		gateSummaries = append(gateSummaries, agent.GateStatusSummary{
			GateDecisionID: string(g.GateDecisionID),
			GateID:         string(g.GateID),
			State:          string(g.State),
		})
	}

	pkg, err := s.renderer.Render(prof, node, edgeSummaries, gateSummaries, s.mcpEndpoint, s.now())
	if err != nil {
		return agent.HandoffPackage{}, err
	}
	if s.discussions != nil {
		comments, err := s.discussions.ListByNode(ctx, buID, parsedNodeID, principal.Groups)
		if err != nil {
			return agent.HandoffPackage{}, err
		}
		if len(comments) > 0 {
			updatedBrief, err := appendDiscussionNotesToWorkBrief(pkg.OutputFormat, pkg.WorkBrief, comments)
			if err != nil {
				return agent.HandoffPackage{}, err
			}
			if agent.ContainsPlaintextPAT(updatedBrief) {
				return agent.HandoffPackage{}, ddd.NewRuleViolation("PLAINTEXT_TOKEN_FORBIDDEN", "handoff package must not embed plaintext pat_ tokens")
			}
			pkg.WorkBrief = updatedBrief
		}
	}
	return pkg, nil
}

func appendDiscussionNotesToWorkBrief(format agent.OutputFormat, workBrief string, comments []discussion.Comment) (string, error) {
	if format == agent.FormatJSON {
		var obj map[string]any
		if err := json.Unmarshal([]byte(workBrief), &obj); err != nil {
			return "", fmt.Errorf("unmarshal json work_brief for discussion notes: %w", err)
		}
		notes := make([]map[string]any, 0, len(comments))
		for _, c := range comments {
			notes = append(notes, map[string]any{
				"comment_id":     c.CommentID,
				"author_role":    string(c.AuthorRole),
				"author_user_id": c.AuthorUserID,
				"body":           c.Body,
				"created_at":     c.CreatedAt.UTC(),
			})
		}
		obj["discussion_notes"] = notes
		out, err := json.MarshalIndent(obj, "", "  ")
		if err != nil {
			return "", fmt.Errorf("marshal json work_brief with discussion notes: %w", err)
		}
		return string(out), nil
	}

	var b strings.Builder
	b.WriteString(strings.TrimRight(workBrief, "\n"))
	b.WriteString("\n\n## Discussion Notes\n")
	for _, c := range comments {
		fmt.Fprintf(&b, "- [%s] %s: %s\n", c.AuthorRole, c.AuthorUserID, strings.TrimSpace(c.Body))
	}
	return b.String(), nil
}

func (s *Service) buildEdgeSummaries(
	ctx context.Context,
	principal identity.Principal,
	bu auditstore.BusinessUnitView,
	nodeID decision.NodeID,
) ([]agent.EdgeSummary, error) {
	edges, err := s.decisions.ListEdges(ctx, bu.BUID)
	if err != nil {
		return nil, err
	}
	nodes, err := s.decisions.ListNodes(ctx, bu.BUID)
	if err != nil {
		return nil, err
	}
	nodeByID := make(map[decision.NodeID]auditstore.DecisionNodeView, len(nodes))
	for _, n := range nodes {
		nodeByID[n.NodeID] = n
	}

	out := make([]agent.EdgeSummary, 0)
	for _, e := range edges {
		if !e.IsActive {
			continue
		}
		sem, ok := e.EdgeType.Semantic()
		targetIsDownstream := ok && sem.PropagatesStale && !sem.DownstreamIsSource

		var (
			direction string
			peerID    decision.NodeID
		)
		switch {
		case e.SourceNodeID == nodeID:
			peerID = e.TargetNodeID
			if targetIsDownstream {
				direction = "downstream"
			} else {
				direction = "upstream"
			}
		case e.TargetNodeID == nodeID:
			peerID = e.SourceNodeID
			if targetIsDownstream {
				direction = "upstream"
			} else {
				direction = "downstream"
			}
		default:
			continue
		}

		peer, ok := nodeByID[peerID]
		if !ok || checkNodeGroupACL(principal, bu, peer) != nil {
			continue
		}

		out = append(out, agent.EdgeSummary{
			Direction:  direction,
			EdgeType:   string(e.EdgeType),
			PeerNodeID: string(peerID),
			PeerTitle:  peer.Title,
			PeerState:  string(peer.LifecycleState),
		})
	}
	return out, nil
}
