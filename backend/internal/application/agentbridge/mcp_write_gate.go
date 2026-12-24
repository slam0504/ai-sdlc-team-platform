package agentbridge

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// GateRequestApproval executes the gate.request_approval MCP write tool after full authz, spoofing, and ACL checks.
func (s *Service) GateRequestApproval(ctx context.Context, principal identity.Principal, cmd GateRequestApprovalCommand) (GateSnapshot, error) {
	if err := authorizeMCPTool(principal, agent.ToolGateRequestApproval, cmd.BUID); err != nil {
		return GateSnapshot{}, err
	}
	if err := checkOwnerSpoofing(principal, cmd.OwnerUserID); err != nil {
		return GateSnapshot{}, err
	}
	expectedVer, err := txkit.ParseIfMatchVersion(cmd.IfMatch)
	if err != nil {
		return GateSnapshot{}, err
	}
	if expectedVer != 0 {
		return GateSnapshot{}, errorsx.New(errorsx.CodeInvalidArgument, `gate.request_approval requires if_match "0"`)
	}
	idemKey, err := txkit.ParseStrictUUID(cmd.IdempotencyKey)
	if err != nil {
		return GateSnapshot{}, err
	}
	if strings.TrimSpace(cmd.TargetGate) != string(gate.Gate3) {
		return GateSnapshot{}, ddd.NewRuleViolation("ONLY_GATE3_ALLOWED", "gate.request_approval only allows opening pending Gate3")
	}
	targetType := strings.TrimSpace(cmd.TargetAggregateType)
	if targetType != decision.AggregateTypeDecisionNode && targetType != aggregateTypeTaskRun {
		return GateSnapshot{}, ddd.NewRuleViolation("INVALID_TARGET_AGGREGATE_TYPE", "target_aggregate_type must be decision_node or task_run")
	}
	targetID := strings.TrimSpace(cmd.TargetAggregateID)
	if targetID == "" {
		return GateSnapshot{}, ddd.NewRuleViolation("TARGET_ID_REQUIRED", "target_aggregate_id is required")
	}
	if cmd.TargetAggregateVersion < 1 {
		return GateSnapshot{}, ddd.NewRuleViolation("INVALID_TARGET_VERSION", "target_aggregate_version must be >= 1")
	}
	if len(cmd.Bindings) == 0 {
		return GateSnapshot{}, ddd.NewRuleViolation("BINDINGS_REQUIRED", "bindings must not be empty")
	}
	if err := validateGate3AuthoritativeBindings(targetType, targetID, cmd.Bindings); err != nil {
		return GateSnapshot{}, err
	}

	actor, err := mcpAgentActor(principal)
	if err != nil {
		return GateSnapshot{}, err
	}
	if targetType == aggregateTypeTaskRun {
		if err := s.precheckTaskRunNodeGroupACL(ctx, principal, cmd.BUID, targetID, ""); err != nil {
			return GateSnapshot{}, err
		}
	} else {
		parsedNodeID, err := decision.ParseNodeID(targetID)
		if err != nil {
			return GateSnapshot{}, err
		}
		if err := s.ensureNodeGroupPermitted(ctx, principal, cmd.BUID, parsedNodeID); err != nil {
			return GateSnapshot{}, err
		}
	}
	callerOracleSurface := strings.TrimSpace(cmd.Bindings["oracle_surface"])
	if callerOracleSurface == "" {
		return GateSnapshot{}, ddd.NewRuleViolation("TCA_ORACLE_SURFACE_MISMATCH", "oracle_surface binding is required and must match active TCA")
	}
	fingerprint, err := computeCommandFingerprint(cmd)
	if err != nil {
		return GateSnapshot{}, err
	}
	scope := auditstore.IdempotencyKey{
		PrincipalUserID: mcpIdempotencyPrincipal(principal),
		BUID:            cmd.BUID,
		Operation:       "mcp:" + agent.ToolGateRequestApproval + ":" + targetID,
		Key:             idemKey,
	}

	replay, err := txkit.ExecuteIdempotent[GateSnapshot](ctx, s.txManager, s.idem, scope, fingerprint, s.now().Add(idempotencyTTL), func(txCtx context.Context) (txkit.TypedActionResult[GateSnapshot], error) {
		var (
			nodeIDStr   string
			taskRunMeta portsagent.TaskRunSnapshot
		)
		if targetType == aggregateTypeTaskRun {
			startedSnap, err := s.taskRuns.LoadTaskRunAtVersion(txCtx, cmd.BUID, targetID, cmd.TargetAggregateVersion)
			if err != nil {
				return txkit.TypedActionResult[GateSnapshot]{}, err
			}
			taskRunMeta = startedSnap
			nodeIDStr = startedSnap.NodeID
		} else {
			parsedID, err := decision.ParseNodeID(targetID)
			if err != nil {
				return txkit.TypedActionResult[GateSnapshot]{}, err
			}
			nodeIDStr = string(parsedID)
		}

		if err := s.gates.LockTargetForDecision(txCtx, decision.AggregateTypeDecisionNode, nodeIDStr); err != nil {
			return txkit.TypedActionResult[GateSnapshot]{}, err
		}
		if targetType == aggregateTypeTaskRun {
			reloadedMeta, err := s.taskRuns.LoadTaskRunAtVersion(txCtx, cmd.BUID, targetID, cmd.TargetAggregateVersion)
			if err != nil {
				return txkit.TypedActionResult[GateSnapshot]{}, err
			}
			if reloadedMeta.NodeID != nodeIDStr {
				return txkit.TypedActionResult[GateSnapshot]{}, ddd.NewRuleViolation("TARGET_NODE_MISMATCH", "task_run node_id does not match locked decision node")
			}
			taskRunMeta = reloadedMeta
		}

		bu, err := s.decisions.GetBusinessUnit(txCtx, cmd.BUID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return txkit.TypedActionResult[GateSnapshot]{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
			}
			return txkit.TypedActionResult[GateSnapshot]{}, err
		}
		nodeID, err := decision.ParseNodeID(nodeIDStr)
		if err != nil {
			return txkit.TypedActionResult[GateSnapshot]{}, err
		}
		node, err := s.decisions.GetNode(txCtx, cmd.BUID, nodeID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return txkit.TypedActionResult[GateSnapshot]{}, errorsx.Wrap(errorsx.CodeNotFound, "target decision node not found", err)
			}
			return txkit.TypedActionResult[GateSnapshot]{}, err
		}
		if err := checkNodeGroupACL(principal, bu, node); err != nil {
			return txkit.TypedActionResult[GateSnapshot]{}, err
		}
		if targetType == decision.AggregateTypeDecisionNode && node.AggregateVersion != cmd.TargetAggregateVersion {
			return txkit.TypedActionResult[GateSnapshot]{}, txkit.WrapConflict(&auditstore.ConcurrencyConflictError{
				AggregateID:     nodeIDStr,
				ExpectedVersion: cmd.TargetAggregateVersion,
				CurrentVersion:  node.AggregateVersion,
			})
		}
		if node.LifecycleState != decision.StateActive {
			return txkit.TypedActionResult[GateSnapshot]{}, ddd.NewRuleViolation(
				"NODE_STALE_OR_INACTIVE",
				fmt.Sprintf("gate.request_approval requires Active node, got %s", node.LifecycleState),
			)
		}

		now := s.now()
		expectedGate2ID := ""
		if targetType == aggregateTypeTaskRun {
			if !taskRunMeta.LeaseExpiresAt.IsZero() && !now.Before(taskRunMeta.LeaseExpiresAt) {
				return txkit.TypedActionResult[GateSnapshot]{}, ddd.NewRuleViolation(
					"TASKRUN_LEASE_EXPIRED",
					"task_run session lease has expired",
				)
			}
			expectedGate2ID = strings.TrimSpace(taskRunMeta.Gate2DecisionID)
			if expectedGate2ID == "" {
				return txkit.TypedActionResult[GateSnapshot]{}, ddd.NewRuleViolation(
					"TCA_GATE2_BINDING_MISMATCH",
					"task_run is missing gate2_decision_id binding",
				)
			}
		}
		gateViews, err := s.gates.ListGatesForTarget(txCtx, cmd.BUID, nodeIDStr)
		if err != nil {
			return txkit.TypedActionResult[GateSnapshot]{}, err
		}
		tcaGate, err := findMatchingActiveTCA(
			gateViews,
			decision.AggregateTypeDecisionNode,
			nodeIDStr,
			node.AggregateVersion,
			now,
			callerOracleSurface,
			expectedGate2ID,
		)
		if err != nil {
			return txkit.TypedActionResult[GateSnapshot]{}, err
		}

		if v, exists := cmd.Bindings["tca_approval"]; exists && strings.TrimSpace(v) != string(tcaGate.GateDecisionID) {
			return txkit.TypedActionResult[GateSnapshot]{}, ddd.NewRuleViolation("BINDING_TARGET_MISMATCH", "bindings.tca_approval does not match active TCA decision")
		}
		if v, exists := cmd.Bindings["target_node_id"]; exists && v != nodeIDStr {
			return txkit.TypedActionResult[GateSnapshot]{}, ddd.NewRuleViolation("BINDING_TARGET_MISMATCH", "bindings.target_node_id does not match target decision_node")
		}

		bindings := buildGate3Bindings(cmd.Bindings, callerOracleSurface, targetType, targetID, nodeIDStr)
		gdView, err := s.gateSvc.OpenGateTx(txCtx, appgate.OpenGateCommand{
			BUID:                   cmd.BUID,
			ExpectedVersion:        0,
			GateID:                 string(gate.Gate3),
			TargetAggregateType:    decision.AggregateTypeDecisionNode,
			TargetAggregateID:      nodeIDStr,
			TargetAggregateVersion: node.AggregateVersion,
			Bindings:               bindings,
			AuthorUserID:           principal.OwnerUserID,
			Actor:                  actor,
			Principal:              principal,
			CorrelationID:          cmd.CorrelationID,
		})
		if err != nil {
			return txkit.TypedActionResult[GateSnapshot]{}, err
		}

		out := toGateSnapshot(gdView)
		return txkit.TypedActionResult[GateSnapshot]{
			Status:           201,
			Response:         out,
			AggregateID:      string(gdView.GateDecisionID),
			ResultingVersion: gdView.AggregateVersion,
		}, nil
	})
	if err != nil {
		return GateSnapshot{}, err
	}
	return replay.Response, nil
}

func buildGate3Bindings(raw map[string]string, callerOracleSurface, targetType, targetID, nodeIDStr string) []gate.BindingEntry {
	bindingsMap := make(map[string]string, len(raw)+2)
	for k, v := range raw {
		bindingsMap[k] = v
	}
	bindingsMap["oracle_surface"] = callerOracleSurface
	bindingsMap["requested_target_type"] = targetType
	if targetType == aggregateTypeTaskRun {
		bindingsMap["taskrun_id"] = targetID
	} else {
		delete(bindingsMap, "taskrun_id")
	}
	if _, exists := bindingsMap["target_node_id"]; exists {
		bindingsMap["target_node_id"] = nodeIDStr
	}

	keys := make([]string, 0, len(bindingsMap))
	for k := range bindingsMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	bindings := make([]gate.BindingEntry, 0, len(keys))
	for _, k := range keys {
		bindings = append(bindings, gate.BindingEntry{
			Key:         k,
			Kind:        gate.BindingKindString,
			StringValue: bindingsMap[k],
		})
	}
	return bindings
}
