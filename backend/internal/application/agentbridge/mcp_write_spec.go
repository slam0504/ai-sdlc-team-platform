package agentbridge

import (
	"context"
	"errors"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// SpecPropose executes the spec.propose MCP write tool after full authz, spoofing, and ACL checks.
func (s *Service) SpecPropose(ctx context.Context, principal identity.Principal, cmd SpecProposeCommand) (SpecProposeResult, error) {
	if err := authorizeMCPTool(principal, agent.ToolSpecPropose, cmd.BUID); err != nil {
		return SpecProposeResult{}, err
	}
	if err := checkOwnerSpoofing(principal, cmd.OwnerUserID); err != nil {
		return SpecProposeResult{}, err
	}
	expectedVer, err := txkit.ParseIfMatchVersion(cmd.IfMatch)
	if err != nil {
		return SpecProposeResult{}, err
	}
	if expectedVer != 0 {
		return SpecProposeResult{}, errorsx.New(errorsx.CodeInvalidArgument, `spec.propose requires if_match "0"`)
	}
	idemKey, err := txkit.ParseStrictUUID(cmd.IdempotencyKey)
	if err != nil {
		return SpecProposeResult{}, err
	}
	if strings.TrimSpace(cmd.InitialState) != string(decision.StateProposed) {
		return SpecProposeResult{}, ddd.NewRuleViolation("INVALID_INITIAL_STATE", "initial_state must be Proposed")
	}
	targetPromiseID, err := decision.ParseNodeID(strings.TrimSpace(cmd.TargetPromiseID))
	if err != nil {
		return SpecProposeResult{}, err
	}
	nodeType := strings.TrimSpace(cmd.NodeType)
	if nodeType == "" {
		nodeType = string(decision.NodeSpec)
	}
	if _, err := decision.ParseNodeType(nodeType); err != nil {
		return SpecProposeResult{}, err
	}
	whyRefs, err := validateSpecProposeContent(cmd, s.now())
	if err != nil {
		return SpecProposeResult{}, err
	}

	actor, err := mcpAgentActor(principal)
	if err != nil {
		return SpecProposeResult{}, err
	}
	ownerRole, err := ownerRoleForSpecPropose(principal)
	if err != nil {
		return SpecProposeResult{}, err
	}
	if err := s.ensureNodeGroupPermitted(ctx, principal, cmd.BUID, targetPromiseID); err != nil {
		return SpecProposeResult{}, err
	}

	fingerprint, err := computeCommandFingerprint(cmd)
	if err != nil {
		return SpecProposeResult{}, err
	}
	scope := auditstore.IdempotencyKey{
		PrincipalUserID: mcpIdempotencyPrincipal(principal),
		BUID:            cmd.BUID,
		Operation:       "mcp:" + agent.ToolSpecPropose,
		Key:             idemKey,
	}

	replay, err := txkit.ExecuteIdempotent[SpecProposeResult](ctx, s.txManager, s.idem, scope, fingerprint, s.now().Add(idempotencyTTL), func(txCtx context.Context) (txkit.TypedActionResult[SpecProposeResult], error) {
		if err := s.gates.LockTargetForDecision(txCtx, decision.AggregateTypeDecisionNode, string(targetPromiseID)); err != nil {
			return txkit.TypedActionResult[SpecProposeResult]{}, err
		}
		bu, err := s.decisions.GetBusinessUnit(txCtx, cmd.BUID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return txkit.TypedActionResult[SpecProposeResult]{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
			}
			return txkit.TypedActionResult[SpecProposeResult]{}, err
		}
		targetPromise, err := s.decisions.GetNode(txCtx, cmd.BUID, targetPromiseID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return txkit.TypedActionResult[SpecProposeResult]{}, errorsx.Wrap(errorsx.CodeNotFound, "target_promise_id not found", err)
			}
			return txkit.TypedActionResult[SpecProposeResult]{}, err
		}
		if err := checkNodeGroupACL(principal, bu, targetPromise); err != nil {
			return txkit.TypedActionResult[SpecProposeResult]{}, err
		}
		if targetPromise.NodeType != decision.NodePromise {
			return txkit.TypedActionResult[SpecProposeResult]{}, ddd.NewRuleViolation("INVALID_TARGET_PROMISE", "target_promise_id must reference a promise node")
		}
		if targetPromise.LifecycleState != decision.StateActive {
			if targetPromise.LifecycleState == decision.StateStale {
				return txkit.TypedActionResult[SpecProposeResult]{}, ddd.NewRuleViolation(
					"TARGET_PROMISE_STALE",
					"spec.propose requires an Active target promise; Stale promise is frozen",
				)
			}
			return txkit.TypedActionResult[SpecProposeResult]{}, ddd.NewRuleViolation(
				"TARGET_PROMISE_NOT_ACTIVE",
				"spec.propose requires an Active target promise",
			)
		}

		specDigest := strings.TrimSpace(cmd.SpecDigest)
		if specDigest == "" {
			specDigest = computeSpecManifestDigest(cmd.Title, cmd.Summary, cmd.Rules, cmd.CornerCases)
		}
		baseCommit := strings.TrimSpace(cmd.BaseCommit)
		if baseCommit == "" {
			baseCommit = defaultBaseCommitZeros
		}

		createdNode, err := s.decisionSvc.CreateNodeTx(txCtx, appdecision.CreateNodeCommand{
			BUID:            cmd.BUID,
			ExpectedVersion: 0,
			NodeType:        nodeType,
			Title:           cmd.Title,
			Summary:         cmd.Summary,
			OwnerUserID:     principal.OwnerUserID,
			OwnerRole:       string(ownerRole),
			VisibilityGroup: targetPromise.VisibilityGroup,
			SpecDigest:      specDigest,
			CodeCommitSHA:   cmd.BaseCommit,
			WhyRefs:         whyRefs,
			Rules:           cmd.Rules,
			CornerCases:     cmd.CornerCases,
			Actor:           actor,
			CorrelationID:   cmd.CorrelationID,
		})
		if err != nil {
			return txkit.TypedActionResult[SpecProposeResult]{}, err
		}

		edge, err := s.decisionSvc.CreateImpactEdgeTx(txCtx, appdecision.CreateImpactEdgeCommand{
			BUID:            cmd.BUID,
			ExpectedVersion: 0,
			SourceNodeID:    createdNode.NodeID,
			TargetNodeID:    targetPromise.NodeID,
			EdgeType:        string(decision.EdgeImplements),
			Actor:           actor,
			CorrelationID:   cmd.CorrelationID,
		})
		if err != nil {
			return txkit.TypedActionResult[SpecProposeResult]{}, err
		}

		gateView, err := s.gateSvc.OpenGateTx(txCtx, appgate.OpenGateCommand{
			BUID:                   cmd.BUID,
			ExpectedVersion:        0,
			GateID:                 string(gate.Gate1),
			TargetAggregateType:    decision.AggregateTypeDecisionNode,
			TargetAggregateID:      string(createdNode.NodeID),
			TargetAggregateVersion: createdNode.AggregateVersion,
			Bindings: []gate.BindingEntry{
				{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: specDigest},
				{Key: "base_commit", Kind: gate.BindingKindString, StringValue: baseCommit},
			},
			AuthorUserID:  principal.OwnerUserID,
			Actor:         actor,
			Principal:     principal,
			CorrelationID: cmd.CorrelationID,
		})
		if err != nil {
			return txkit.TypedActionResult[SpecProposeResult]{}, err
		}

		out := SpecProposeResult{
			Node: toNodeSnapshot(createdNode, nil, []GateSnapshot{toGateSnapshot(gateView)}),
			Edge: EdgeSnapshot{
				EdgeID:       string(edge.ID),
				Direction:    "upstream",
				EdgeType:     string(edge.EdgeType),
				SourceNodeID: string(edge.SourceNodeID),
				TargetNodeID: string(edge.TargetNodeID),
				PeerNodeID:   string(targetPromise.NodeID),
				PeerTitle:    targetPromise.Title,
				PeerState:    string(targetPromise.LifecycleState),
			},
			Gate: toGateSnapshot(gateView),
		}
		return txkit.TypedActionResult[SpecProposeResult]{
			Status:           201,
			Response:         out,
			AggregateID:      string(createdNode.NodeID),
			ResultingVersion: createdNode.AggregateVersion,
		}, nil
	})
	if err != nil {
		return SpecProposeResult{}, err
	}
	return replay.Response, nil
}

func validateSpecProposeContent(cmd SpecProposeCommand, now time.Time) ([]decision.WhyReference, error) {
	if len(cmd.Rules) == 0 {
		return nil, ddd.NewRuleViolation("RULES_REQUIRED", "rules must contain at least 1 item")
	}
	for _, r := range cmd.Rules {
		if strings.TrimSpace(r) == "" {
			return nil, ddd.NewRuleViolation("INVALID_RULE", "rule must not be empty")
		}
	}
	if len(cmd.CornerCases) == 0 {
		return nil, ddd.NewRuleViolation("CORNER_CASES_REQUIRED", "corner_cases must contain at least 1 item")
	}
	for _, c := range cmd.CornerCases {
		if strings.TrimSpace(c) == "" {
			return nil, ddd.NewRuleViolation("INVALID_CORNER_CASE", "corner_case must not be empty")
		}
	}
	if len(cmd.WhyRefs) == 0 {
		return nil, ddd.NewRuleViolation("WHY_REFS_REQUIRED", "why_refs must contain at least 1 item")
	}
	whyRefs := txkit.ToDomainWhyRefs(cmd.WhyRefs, &now)
	for _, w := range whyRefs {
		if strings.TrimSpace(w.SourceType) == "" || strings.TrimSpace(w.SnapshotCASDigest) == "" || strings.TrimSpace(w.Summary) == "" {
			return nil, ddd.NewRuleViolation("INVALID_WHY_REF", "why_ref requires source_type, snapshot_cas_digest, and summary")
		}
	}
	return whyRefs, nil
}
