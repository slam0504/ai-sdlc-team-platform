package agentbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// TaskRunSubmitEvidence executes the taskrun.submit_evidence MCP write tool after full authz, spoofing, and ACL checks.
func (s *Service) TaskRunSubmitEvidence(ctx context.Context, principal identity.Principal, cmd SubmitEvidenceCommand) (SubmitEvidenceResult, error) {
	if err := authorizeMCPTool(principal, agent.ToolTaskRunSubmitEvidence, cmd.BUID); err != nil {
		return SubmitEvidenceResult{}, err
	}
	if err := checkOwnerSpoofing(principal, cmd.OwnerUserID); err != nil {
		return SubmitEvidenceResult{}, err
	}
	expectedVer, err := txkit.ParseIfMatchVersion(cmd.IfMatch)
	if err != nil {
		return SubmitEvidenceResult{}, err
	}
	if expectedVer < 1 {
		return SubmitEvidenceResult{}, errorsx.New(errorsx.CodeInvalidArgument, "taskrun.submit_evidence requires if_match >= 1")
	}
	idemKey, err := txkit.ParseStrictUUID(cmd.IdempotencyKey)
	if err != nil {
		return SubmitEvidenceResult{}, err
	}
	taskRunID, commitSHA, prRef, oracleDigest, err := validateSubmitEvidenceFields(cmd)
	if err != nil {
		return SubmitEvidenceResult{}, err
	}

	actor, err := mcpAgentActor(principal)
	if err != nil {
		return SubmitEvidenceResult{}, err
	}
	if err := s.precheckTaskRunNodeGroupACL(ctx, principal, cmd.BUID, taskRunID, cmd.TargetNodeID); err != nil {
		return SubmitEvidenceResult{}, err
	}
	fingerprint, err := computeCommandFingerprint(cmd)
	if err != nil {
		return SubmitEvidenceResult{}, err
	}
	scope := auditstore.IdempotencyKey{
		PrincipalUserID: mcpIdempotencyPrincipal(principal),
		BUID:            cmd.BUID,
		Operation:       "mcp:" + agent.ToolTaskRunSubmitEvidence + ":" + taskRunID,
		Key:             idemKey,
	}

	replay, err := txkit.ExecuteIdempotent[SubmitEvidenceResult](ctx, s.txManager, s.idem, scope, fingerprint, s.now().Add(idempotencyTTL), func(txCtx context.Context) (txkit.TypedActionResult[SubmitEvidenceResult], error) {
		bu, err := s.decisions.GetBusinessUnit(txCtx, cmd.BUID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return txkit.TypedActionResult[SubmitEvidenceResult]{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
			}
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, err
		}

		startedSnap, foundStarted, err := s.taskRuns.FindStartedTaskRun(txCtx, taskRunID)
		if err != nil {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, err
		}
		if !foundStarted {
			// Check node status if caller supplied a node-... identifier or target_node_id, then always fail closed.
			probeNodeID := strings.TrimSpace(cmd.TargetNodeID)
			if probeNodeID == "" && strings.HasPrefix(taskRunID, "node-") {
				probeNodeID = taskRunID
			}
			if parsedProbe, parseErr := decision.ParseNodeID(probeNodeID); parseErr == nil {
				if node, nodeErr := s.decisions.GetNode(txCtx, cmd.BUID, parsedProbe); nodeErr == nil {
					if aclErr := checkNodeGroupACL(principal, bu, node); aclErr != nil {
						return txkit.TypedActionResult[SubmitEvidenceResult]{}, aclErr
					}
					if node.LifecycleState != decision.StateActive {
						return txkit.TypedActionResult[SubmitEvidenceResult]{}, ddd.NewRuleViolation(
							"NODE_STALE_OR_INACTIVE",
							fmt.Sprintf("cannot submit evidence when node lifecycle_state is %s", node.LifecycleState),
						)
					}
				}
			}
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, errorsx.New(errorsx.CodeNotFound, "task_run not found")
		}
		if startedSnap.BUID != cmd.BUID {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, errorsx.New(errorsx.CodeForbidden, "task_run belongs to another business unit")
		}
		if strings.TrimSpace(cmd.TargetNodeID) != "" && strings.TrimSpace(cmd.TargetNodeID) != startedSnap.NodeID {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, ddd.NewRuleViolation("TARGET_NODE_MISMATCH", "target_node_id does not match task_run node_id")
		}
		if startedSnap.CurrentVersion != expectedVer {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, txkit.WrapConflict(&auditstore.ConcurrencyConflictError{
				AggregateID:     taskRunID,
				ExpectedVersion: expectedVer,
				CurrentVersion:  startedSnap.CurrentVersion,
			})
		}

		if err := s.gates.LockTargetForDecision(txCtx, decision.AggregateTypeDecisionNode, startedSnap.NodeID); err != nil {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, err
		}
		nodeID, err := decision.ParseNodeID(startedSnap.NodeID)
		if err != nil {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, err
		}
		node, err := s.decisions.GetNode(txCtx, cmd.BUID, nodeID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return txkit.TypedActionResult[SubmitEvidenceResult]{}, errorsx.Wrap(errorsx.CodeNotFound, "bound decision node not found", err)
			}
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, err
		}
		if err := checkNodeGroupACL(principal, bu, node); err != nil {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, err
		}
		if node.LifecycleState != decision.StateActive {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, ddd.NewRuleViolation(
				"NODE_STALE_OR_INACTIVE",
				fmt.Sprintf("cannot submit evidence when node lifecycle_state is %s", node.LifecycleState),
			)
		}

		now := s.now()
		if !startedSnap.LeaseExpiresAt.IsZero() && !now.Before(startedSnap.LeaseExpiresAt) {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, ddd.NewRuleViolation(
				"TASKRUN_LEASE_EXPIRED",
				"task_run session lease has expired",
			)
		}
		gate2DecisionID := strings.TrimSpace(startedSnap.Gate2DecisionID)
		if gate2DecisionID == "" {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, ddd.NewRuleViolation(
				"TCA_GATE2_BINDING_MISMATCH",
				"task_run is missing gate2_decision_id binding",
			)
		}
		gateViews, err := s.gates.ListGatesForTarget(txCtx, cmd.BUID, startedSnap.NodeID)
		if err != nil {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, err
		}
		tcaGate, err := findMatchingActiveTCA(
			gateViews,
			decision.AggregateTypeDecisionNode,
			startedSnap.NodeID,
			node.AggregateVersion,
			now,
			oracleDigest,
			gate2DecisionID,
		)
		if err != nil {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, err
		}

		evPayload := taskRunEvidencePayload{
			TaskRunID:                    taskRunID,
			BUID:                         cmd.BUID,
			NodeID:                       startedSnap.NodeID,
			NodeVersion:                  node.AggregateVersion,
			TCADecisionID:                string(tcaGate.GateDecisionID),
			CommitSHA:                    commitSHA,
			PRRef:                        prRef,
			OracleSurfaceDigest:          oracleDigest,
			ImplementationEvidenceDigest: strings.TrimSpace(cmd.ImplementationEvidenceDigest),
			Summary:                      strings.TrimSpace(cmd.Summary),
			OwnerUserID:                  principal.OwnerUserID,
			SubmittedAt:                  now,
		}
		rawEvPayload, err := json.Marshal(evPayload)
		if err != nil {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, err
		}

		newVer, err := s.taskRuns.AppendEvidence(txCtx, portsagent.TaskRunEvidenceInput{
			EventID:         s.eventIDGen.New(),
			BUID:            cmd.BUID,
			TaskRunID:       taskRunID,
			ExpectedVersion: expectedVer,
			OccurredAt:      now,
			Actor:           actor,
			CorrelationID:   cmd.CorrelationID,
			RawPayload:      rawEvPayload,
		})
		if err != nil {
			return txkit.TypedActionResult[SubmitEvidenceResult]{}, err
		}

		out := SubmitEvidenceResult{
			TaskRunID:           taskRunID,
			BUID:                cmd.BUID,
			NodeID:              startedSnap.NodeID,
			NodeVersion:         node.AggregateVersion,
			TaskRunVersion:      newVer,
			TCADecisionID:       string(tcaGate.GateDecisionID),
			CommitSHA:           commitSHA,
			PRRef:               prRef,
			OracleSurfaceDigest: oracleDigest,
			SubmittedAt:         now,
		}
		return txkit.TypedActionResult[SubmitEvidenceResult]{
			Status:           200,
			Response:         out,
			AggregateID:      taskRunID,
			ResultingVersion: newVer,
		}, nil
	})
	if err != nil {
		return SubmitEvidenceResult{}, err
	}
	if !replay.Replayed && s.delegationAdvancer != nil {
		if advErr := s.delegationAdvancer.OnEvidenceSubmitted(ctx, cmd.BUID, replay.Response.NodeID, principal.OwnerUserID, replay.Response.SubmittedAt); advErr != nil {
			slog.WarnContext(ctx, "plan delegation advancer failed on taskrun.submit_evidence",
				"bu_id", cmd.BUID,
				"node_id", replay.Response.NodeID,
				"owner_user_id", principal.OwnerUserID,
				"error", advErr,
			)
		}
	}
	return replay.Response, nil
}

func validateSubmitEvidenceFields(cmd SubmitEvidenceCommand) (taskRunID, commitSHA, prRef, oracleDigest string, err error) {
	taskRunID = strings.TrimSpace(cmd.TaskRunID)
	if taskRunID == "" {
		return "", "", "", "", ddd.NewRuleViolation("TASKRUN_ID_REQUIRED", "taskrun_id is required")
	}
	commitSHA = strings.TrimSpace(cmd.CommitSHA)
	if !commitSHAPattern.MatchString(commitSHA) {
		return "", "", "", "", ddd.NewRuleViolation("INVALID_COMMIT_SHA", "commit_sha must be 40-char lowercase hex")
	}
	prRef = strings.TrimSpace(cmd.PRRef)
	if prRef == "" {
		return "", "", "", "", ddd.NewRuleViolation("PR_REF_REQUIRED", "pr_ref is required")
	}
	oracleDigest = strings.TrimSpace(cmd.OracleSurfaceDigest)
	if !sha256Pattern.MatchString(oracleDigest) {
		return "", "", "", "", ddd.NewRuleViolation("INVALID_ORACLE_DIGEST", "oracle_surface_digest must match ^sha256:[0-9a-f]{64}$")
	}
	return taskRunID, commitSHA, prRef, oracleDigest, nil
}
