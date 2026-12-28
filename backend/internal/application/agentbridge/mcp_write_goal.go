package agentbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// GoalStart executes the goal.start MCP write tool after full authz, spoofing, and ACL checks.
func (s *Service) GoalStart(ctx context.Context, principal identity.Principal, cmd GoalStartCommand) (TaskRunPayloadV1, error) {
	if err := authorizeMCPTool(principal, agent.ToolGoalStart, cmd.BUID); err != nil {
		return TaskRunPayloadV1{}, err
	}
	if err := checkOwnerSpoofing(principal, cmd.OwnerUserID); err != nil {
		return TaskRunPayloadV1{}, err
	}
	expectedVer, err := txkit.ParseIfMatchVersion(cmd.IfMatch)
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	if expectedVer < 1 {
		return TaskRunPayloadV1{}, errorsx.New(errorsx.CodeInvalidArgument, "goal.start requires if_match >= 1")
	}
	idemKey, err := txkit.ParseStrictUUID(cmd.IdempotencyKey)
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	nodeIDStr, err := agent.ParsePlanLink(cmd.BUID, cmd.PlanLink)
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	nodeID := decision.NodeID(nodeIDStr)

	leaseSeconds := cmd.LeaseSeconds
	if leaseSeconds <= 0 {
		leaseSeconds = defaultLeaseSeconds
	}
	if leaseSeconds > maxLeaseSeconds {
		leaseSeconds = maxLeaseSeconds
	}

	actor, err := mcpAgentActor(principal)
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	if err := s.ensureNodeGroupPermitted(ctx, principal, cmd.BUID, nodeID); err != nil {
		return TaskRunPayloadV1{}, err
	}
	fingerprint, err := computeCommandFingerprint(cmd)
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	scope := auditstore.IdempotencyKey{
		PrincipalUserID: mcpIdempotencyPrincipal(principal),
		BUID:            cmd.BUID,
		Operation:       "mcp:" + agent.ToolGoalStart + ":" + nodeIDStr,
		Key:             idemKey,
	}

	replay, err := txkit.ExecuteIdempotent[TaskRunPayloadV1](ctx, s.txManager, s.idem, scope, fingerprint, s.now().Add(idempotencyTTL), func(txCtx context.Context) (txkit.TypedActionResult[TaskRunPayloadV1], error) {
		if err := s.gates.LockTargetForDecision(txCtx, decision.AggregateTypeDecisionNode, nodeIDStr); err != nil {
			return txkit.TypedActionResult[TaskRunPayloadV1]{}, err
		}
		bu, err := s.decisions.GetBusinessUnit(txCtx, cmd.BUID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return txkit.TypedActionResult[TaskRunPayloadV1]{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
			}
			return txkit.TypedActionResult[TaskRunPayloadV1]{}, err
		}
		node, err := s.decisions.GetNode(txCtx, cmd.BUID, nodeID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return txkit.TypedActionResult[TaskRunPayloadV1]{}, errorsx.Wrap(errorsx.CodeNotFound, "decision node not found", err)
			}
			return txkit.TypedActionResult[TaskRunPayloadV1]{}, err
		}
		if err := checkNodeGroupACL(principal, bu, node); err != nil {
			return txkit.TypedActionResult[TaskRunPayloadV1]{}, err
		}
		if node.AggregateVersion != expectedVer {
			return txkit.TypedActionResult[TaskRunPayloadV1]{}, txkit.WrapConflict(&auditstore.ConcurrencyConflictError{
				AggregateID:     nodeIDStr,
				ExpectedVersion: expectedVer,
				CurrentVersion:  node.AggregateVersion,
			})
		}
		if node.LifecycleState != decision.StateActive {
			return txkit.TypedActionResult[TaskRunPayloadV1]{}, ddd.NewRuleViolation(
				"NODE_NOT_ACTIVE",
				fmt.Sprintf("goal.start requires Active node, got %s", node.LifecycleState),
			)
		}

		now := s.now()
		gateViews, err := s.gates.ListGatesForTarget(txCtx, cmd.BUID, nodeIDStr)
		if err != nil {
			return txkit.TypedActionResult[TaskRunPayloadV1]{}, err
		}
		gate2, ok := findValidActiveGate(gateViews, gate.Gate2, node.AggregateVersion, now)
		if !ok {
			return txkit.TypedActionResult[TaskRunPayloadV1]{}, ddd.NewRuleViolation(
				"MISSING_ACTIVE_GATE2",
				fmt.Sprintf("active unexpired Gate2 matching node version %d is required for goal.start", node.AggregateVersion),
			)
		}

		taskRunID := "tr-" + strings.ToLower(s.eventIDGen.New())
		payloadObj := TaskRunPayloadV1{
			TaskRunID:       taskRunID,
			BUID:            cmd.BUID,
			NodeID:          nodeIDStr,
			NodeVersion:     node.AggregateVersion,
			Gate2DecisionID: string(gate2.GateDecisionID),
			OwnerUserID:     principal.OwnerUserID,
			ActorUserID:     principal.UserID,
			LeaseExpiresAt:  now.Add(time.Duration(leaseSeconds) * time.Second),
			StartedAt:       now,
		}
		rawPayload, err := json.Marshal(payloadObj)
		if err != nil {
			return txkit.TypedActionResult[TaskRunPayloadV1]{}, err
		}
		ver, err := s.taskRuns.AppendStarted(txCtx, portsagent.TaskRunStartInput{
			EventID:       s.eventIDGen.New(),
			CorrelationID: cmd.CorrelationID,
			Actor:         actor,
			Snapshot:      snapshotFromPayload(payloadObj, 0),
			RawPayload:    rawPayload,
		})
		if err != nil {
			return txkit.TypedActionResult[TaskRunPayloadV1]{}, err
		}

		return txkit.TypedActionResult[TaskRunPayloadV1]{
			Status:           201,
			Response:         payloadObj,
			AggregateID:      taskRunID,
			ResultingVersion: ver,
		}, nil
	})
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	if !replay.Replayed && s.delegationAdvancer != nil {
		if advErr := s.delegationAdvancer.OnGoalStarted(ctx, cmd.BUID, nodeIDStr, principal.OwnerUserID, replay.Response.StartedAt); advErr != nil {
			slog.WarnContext(ctx, "plan delegation advancer failed on goal.start",
				"bu_id", cmd.BUID,
				"node_id", nodeIDStr,
				"owner_user_id", principal.OwnerUserID,
				"error", advErr,
			)
		}
	}
	return replay.Response, nil
}
