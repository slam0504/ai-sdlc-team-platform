package agentbridge

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

const planDelegationAuthErrMsg = "plan delegation not found or unauthorized"

// PlanReadSpecCommand defines inputs for the plan.read_spec MCP tool.
type PlanReadSpecCommand struct {
	BUID   string
	PlanID string
}

// PlanReadSpecResult is the typed output of plan.read_spec.
type PlanReadSpecResult struct {
	PlanID           string                            `json:"plan_id"`
	BUID             string                            `json:"bu_id"`
	Title            string                            `json:"title"`
	Goal             string                            `json:"goal"`
	DelegationID     string                            `json:"delegation_id"`
	DelegationStatus string                            `json:"delegation_status"`
	SnapshotVersion  int                               `json:"snapshot_version"`
	AppliedNodeIDs   []string                          `json:"applied_node_ids"`
	Nodes            []plandelegation.SpecNodeSnapshot `json:"nodes"`
}

// PlanReadChangesCommand defines inputs for the plan.read_changes MCP tool.
type PlanReadChangesCommand struct {
	BUID                string
	PlanID              string
	BaseSnapshotVersion *int
}

// PlanNodeModification identifies a node modified between two snapshots and which fields changed.
type PlanNodeModification struct {
	NodeID        string   `json:"node_id"`
	ChangedFields []string `json:"changed_fields"`
}

// PlanReadChangesResult is the typed output of plan.read_changes.
type PlanReadChangesResult struct {
	PlanID                 string                            `json:"plan_id"`
	BUID                   string                            `json:"bu_id"`
	BaseSnapshotVersion    int                               `json:"base_snapshot_version"`
	CurrentSnapshotVersion int                               `json:"current_snapshot_version"`
	IsStale                bool                              `json:"is_stale"`
	AddedNodes             []plandelegation.SpecNodeSnapshot `json:"added_nodes"`
	ModifiedNodes          []PlanNodeModification            `json:"modified_nodes"`
	RemovedNodeIDs         []string                          `json:"removed_node_ids"`
}

// PlanStartBuildCommand defines inputs for the plan.start_build MCP tool.
type PlanStartBuildCommand struct {
	BUID           string
	PlanID         string
	NodeID         string
	OwnerUserID    string
	IdempotencyKey string
	CorrelationID  string
}

// PlanStartBuildResult is the typed output of plan.start_build.
type PlanStartBuildResult struct {
	DelegationID   string    `json:"delegation_id"`
	PlanID         string    `json:"plan_id"`
	BUID           string    `json:"bu_id"`
	OwnerUserID    string    `json:"owner_user_id"`
	Status         string    `json:"status"`
	StartedNodeIDs []string  `json:"started_node_ids"`
	Version        int64     `json:"version"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// PlanSubmitEvidenceCommand defines inputs for the plan.submit_evidence MCP tool.
type PlanSubmitEvidenceCommand struct {
	BUID           string
	PlanID         string
	NodeID         string
	OwnerUserID    string
	IdempotencyKey string
	CommitSHA      string
	PRRef          string
	Summary        string
	CorrelationID  string
}

// PlanSubmitEvidenceResult is the typed output of plan.submit_evidence.
type PlanSubmitEvidenceResult struct {
	DelegationID     string    `json:"delegation_id"`
	PlanID           string    `json:"plan_id"`
	BUID             string    `json:"bu_id"`
	NodeID           string    `json:"node_id"`
	OwnerUserID      string    `json:"owner_user_id"`
	Status           string    `json:"status"`
	CompletedNodeIDs []string  `json:"completed_node_ids"`
	AppliedNodeIDs   []string  `json:"applied_node_ids"`
	BecameDelivered  bool      `json:"became_delivered"`
	CommitSHA        string    `json:"commit_sha"`
	PRRef            string    `json:"pr_ref"`
	Version          int64     `json:"version"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// PlanReadSpec executes the plan.read_spec MCP read tool with strict owner, BU, and group isolation.
func (s *Service) PlanReadSpec(ctx context.Context, principal identity.Principal, cmd PlanReadSpecCommand) (PlanReadSpecResult, error) {
	if err := authorizePlanMCPTool(principal, agent.ToolPlanReadSpec, cmd.BUID, false); err != nil {
		return PlanReadSpecResult{}, err
	}
	planID, err := requirePlanID(cmd.PlanID)
	if err != nil {
		return PlanReadSpecResult{}, err
	}
	if err := s.requirePlanDelegationStores(false); err != nil {
		return PlanReadSpecResult{}, err
	}

	_, delegation, err := s.loadAuthorizedPlanDelegation(ctx, principal, cmd.BUID, planID)
	if err != nil {
		return PlanReadSpecResult{}, err
	}

	snap, err := s.loadDelegationSnapshot(ctx, delegation.ID, delegation.SnapshotVersion)
	if err != nil {
		return PlanReadSpecResult{}, err
	}

	return PlanReadSpecResult{
		PlanID:           snap.PlanID,
		BUID:             snap.BUID,
		Title:            snap.Title,
		Goal:             snap.Goal,
		DelegationID:     delegation.ID,
		DelegationStatus: string(delegation.Status),
		SnapshotVersion:  snap.SnapshotVersion,
		AppliedNodeIDs:   cloneNonNilStrings(snap.AppliedNodeIDs),
		Nodes:            normalizeSpecNodeSnapshots(snap.Nodes),
	}, nil
}

// PlanReadChanges executes the plan.read_changes MCP read tool, computing diffs against a prior SpecSnapshot.
func (s *Service) PlanReadChanges(ctx context.Context, principal identity.Principal, cmd PlanReadChangesCommand) (PlanReadChangesResult, error) {
	if err := authorizePlanMCPTool(principal, agent.ToolPlanReadChanges, cmd.BUID, false); err != nil {
		return PlanReadChangesResult{}, err
	}
	planID, err := requirePlanID(cmd.PlanID)
	if err != nil {
		return PlanReadChangesResult{}, err
	}
	if err := s.requirePlanDelegationStores(false); err != nil {
		return PlanReadChangesResult{}, err
	}

	_, delegation, err := s.loadAuthorizedPlanDelegation(ctx, principal, cmd.BUID, planID)
	if err != nil {
		return PlanReadChangesResult{}, err
	}

	currentSnap, err := s.loadDelegationSnapshot(ctx, delegation.ID, delegation.SnapshotVersion)
	if err != nil {
		return PlanReadChangesResult{}, err
	}
	currentVer := currentSnap.SnapshotVersion

	baseVer := 0
	if cmd.BaseSnapshotVersion == nil {
		if currentVer > 1 {
			baseVer = currentVer - 1
		}
	} else {
		baseVer = *cmd.BaseSnapshotVersion
		if baseVer < 0 || baseVer > currentVer {
			return PlanReadChangesResult{}, errorsx.New(errorsx.CodeInvalidArgument, "base_snapshot_version is out of range")
		}
	}

	var baseNodes []plandelegation.SpecNodeSnapshot
	if baseVer > 0 {
		baseSnap, err := s.snapshots.GetSnapshot(ctx, delegation.ID, baseVer)
		if err != nil {
			if errors.Is(err, plandelegation.ErrNotFound) {
				return PlanReadChangesResult{}, errorsx.New(errorsx.CodeNotFound, "base snapshot version not found")
			}
			return PlanReadChangesResult{}, err
		}
		baseNodes = baseSnap.Nodes
	}

	added, modified, removed := diffSpecSnapshots(baseNodes, currentSnap.Nodes)
	return PlanReadChangesResult{
		PlanID:                 currentSnap.PlanID,
		BUID:                   currentSnap.BUID,
		BaseSnapshotVersion:    baseVer,
		CurrentSnapshotVersion: currentVer,
		IsStale:                delegation.Status == plan.DelegationStatusStale,
		AddedNodes:             added,
		ModifiedNodes:          modified,
		RemovedNodeIDs:         removed,
	}, nil
}

// PlanStartBuild executes the plan.start_build MCP write tool (Option A: direct plan-level build transition).
func (s *Service) PlanStartBuild(ctx context.Context, principal identity.Principal, cmd PlanStartBuildCommand) (PlanStartBuildResult, error) {
	if err := authorizePlanMCPTool(principal, agent.ToolPlanStartBuild, cmd.BUID, true); err != nil {
		return PlanStartBuildResult{}, err
	}
	if err := checkOwnerSpoofing(principal, cmd.OwnerUserID); err != nil {
		return PlanStartBuildResult{}, err
	}
	planID, err := requirePlanID(cmd.PlanID)
	if err != nil {
		return PlanStartBuildResult{}, err
	}
	idemKey, err := txkit.ParseStrictUUID(cmd.IdempotencyKey)
	if err != nil {
		return PlanStartBuildResult{}, err
	}
	if err := s.requirePlanDelegationStores(true); err != nil {
		return PlanStartBuildResult{}, err
	}
	actor, err := mcpAgentActor(principal)
	if err != nil {
		return PlanStartBuildResult{}, err
	}

	// Pre-authorize Plan + valid delegation + group ACL before entering ExecuteIdempotent.
	if _, _, err := s.loadAuthorizedPlanDelegation(ctx, principal, cmd.BUID, planID); err != nil {
		return PlanStartBuildResult{}, err
	}

	nodeID := strings.TrimSpace(cmd.NodeID)
	fingerprint, err := computeCommandFingerprint(cmd)
	if err != nil {
		return PlanStartBuildResult{}, err
	}
	scope := auditstore.IdempotencyKey{
		PrincipalUserID: mcpIdempotencyPrincipal(principal),
		BUID:            cmd.BUID,
		Operation:       "mcp:" + agent.ToolPlanStartBuild + ":" + planID,
		Key:             idemKey,
	}

	replay, err := txkit.ExecuteIdempotent[PlanStartBuildResult](ctx, s.txManager, s.idem, scope, fingerprint, s.now().Add(idempotencyTTL), func(txCtx context.Context) (txkit.TypedActionResult[PlanStartBuildResult], error) {
		_, delegation, err := s.loadAuthorizedPlanDelegation(txCtx, principal, cmd.BUID, planID)
		if err != nil {
			return txkit.TypedActionResult[PlanStartBuildResult]{}, err
		}

		now := s.now()
		expectedVer := delegation.Version
		hadSyncError := delegation.SyncError != ""
		if err := delegation.MarkBuilding(nodeID, now); err != nil {
			return txkit.TypedActionResult[PlanStartBuildResult]{}, err
		}
		didTransition := delegation.Version != expectedVer
		delegation.SyncError = ""
		if !didTransition && hadSyncError {
			delegation.Version++
			delegation.UpdatedAt = now.UTC()
		}

		if delegation.Version != expectedVer {
			if err := s.delegations.UpdateWithVersion(txCtx, delegation, expectedVer); err != nil {
				return txkit.TypedActionResult[PlanStartBuildResult]{}, txkit.WrapConflict(err)
			}
			if didTransition {
				if err := s.appendPlanDelegationEvent(
					txCtx,
					cmd.BUID,
					delegation.ID,
					plan.EventPlanDelegationBuildStarted,
					now,
					actor,
					cmd.CorrelationID,
					plan.PlanDelegationBuildStartedPayload{
						DelegationID:   delegation.ID,
						PlanID:         delegation.PlanID,
						BUID:           delegation.BUID,
						OwnerUserID:    delegation.OwnerUserID,
						NodeID:         nodeID,
						StartedNodeIDs: cloneNonNilStrings(delegation.StartedNodeIDs),
						Status:         delegation.Status,
						StartedAt:      delegation.UpdatedAt,
					},
				); err != nil {
					return txkit.TypedActionResult[PlanStartBuildResult]{}, err
				}
			}
		}

		out := PlanStartBuildResult{
			DelegationID:   delegation.ID,
			PlanID:         delegation.PlanID,
			BUID:           delegation.BUID,
			OwnerUserID:    delegation.OwnerUserID,
			Status:         string(delegation.Status),
			StartedNodeIDs: cloneNonNilStrings(delegation.StartedNodeIDs),
			Version:        delegation.Version,
			UpdatedAt:      delegation.UpdatedAt,
		}
		return txkit.TypedActionResult[PlanStartBuildResult]{
			Status:           200,
			Response:         out,
			AggregateID:      delegation.ID,
			ResultingVersion: delegation.Version,
		}, nil
	})
	if err != nil {
		return PlanStartBuildResult{}, err
	}
	return replay.Response, nil
}

// PlanSubmitEvidence executes the plan.submit_evidence MCP write tool (Option A: per-node evidence & auto-delivered).
func (s *Service) PlanSubmitEvidence(ctx context.Context, principal identity.Principal, cmd PlanSubmitEvidenceCommand) (PlanSubmitEvidenceResult, error) {
	if err := authorizePlanMCPTool(principal, agent.ToolPlanSubmitEvidence, cmd.BUID, true); err != nil {
		return PlanSubmitEvidenceResult{}, err
	}
	if err := checkOwnerSpoofing(principal, cmd.OwnerUserID); err != nil {
		return PlanSubmitEvidenceResult{}, err
	}
	planID, err := requirePlanID(cmd.PlanID)
	if err != nil {
		return PlanSubmitEvidenceResult{}, err
	}
	nodeID, commitSHA, prRef, err := validatePlanSubmitEvidenceFields(cmd)
	if err != nil {
		return PlanSubmitEvidenceResult{}, err
	}
	idemKey, err := txkit.ParseStrictUUID(cmd.IdempotencyKey)
	if err != nil {
		return PlanSubmitEvidenceResult{}, err
	}
	if err := s.requirePlanDelegationStores(true); err != nil {
		return PlanSubmitEvidenceResult{}, err
	}
	actor, err := mcpAgentActor(principal)
	if err != nil {
		return PlanSubmitEvidenceResult{}, err
	}

	// Pre-authorize Plan + valid delegation + group ACL before entering ExecuteIdempotent.
	if _, _, err := s.loadAuthorizedPlanDelegation(ctx, principal, cmd.BUID, planID); err != nil {
		return PlanSubmitEvidenceResult{}, err
	}

	fingerprint, err := computeCommandFingerprint(cmd)
	if err != nil {
		return PlanSubmitEvidenceResult{}, err
	}
	scope := auditstore.IdempotencyKey{
		PrincipalUserID: mcpIdempotencyPrincipal(principal),
		BUID:            cmd.BUID,
		Operation:       "mcp:" + agent.ToolPlanSubmitEvidence + ":" + planID + ":" + nodeID,
		Key:             idemKey,
	}

	replay, err := txkit.ExecuteIdempotent[PlanSubmitEvidenceResult](ctx, s.txManager, s.idem, scope, fingerprint, s.now().Add(idempotencyTTL), func(txCtx context.Context) (txkit.TypedActionResult[PlanSubmitEvidenceResult], error) {
		_, delegation, err := s.loadAuthorizedPlanDelegation(txCtx, principal, cmd.BUID, planID)
		if err != nil {
			return txkit.TypedActionResult[PlanSubmitEvidenceResult]{}, err
		}

		now := s.now()
		expectedVer := delegation.Version
		hadSyncError := delegation.SyncError != ""
		backfilledStart := false
		if delegation.Status == plan.DelegationStatusDelegated {
			preStartVer := delegation.Version
			if err := delegation.MarkBuilding(nodeID, now); err != nil {
				return txkit.TypedActionResult[PlanSubmitEvidenceResult]{}, err
			}
			backfilledStart = delegation.Version != preStartVer
		}
		preCompleteVer := delegation.Version
		becameDelivered, err := delegation.RecordNodeCompleted(nodeID, now)
		if err != nil {
			return txkit.TypedActionResult[PlanSubmitEvidenceResult]{}, err
		}
		didComplete := delegation.Version != preCompleteVer
		delegation.SyncError = ""
		if delegation.Version == expectedVer && hadSyncError {
			delegation.Version++
			delegation.UpdatedAt = now.UTC()
		}

		if delegation.Version != expectedVer {
			if err := s.delegations.UpdateWithVersion(txCtx, delegation, expectedVer); err != nil {
				return txkit.TypedActionResult[PlanSubmitEvidenceResult]{}, txkit.WrapConflict(err)
			}
			if backfilledStart {
				if err := s.appendPlanDelegationEvent(
					txCtx,
					cmd.BUID,
					delegation.ID,
					plan.EventPlanDelegationBuildStarted,
					now,
					actor,
					cmd.CorrelationID,
					plan.PlanDelegationBuildStartedPayload{
						DelegationID:   delegation.ID,
						PlanID:         delegation.PlanID,
						BUID:           delegation.BUID,
						OwnerUserID:    delegation.OwnerUserID,
						NodeID:         nodeID,
						StartedNodeIDs: cloneNonNilStrings(delegation.StartedNodeIDs),
						Status:         plan.DelegationStatusBuilding,
						StartedAt:      delegation.UpdatedAt,
					},
				); err != nil {
					return txkit.TypedActionResult[PlanSubmitEvidenceResult]{}, err
				}
			}
			if didComplete {
				if err := s.appendPlanDelegationEvent(
					txCtx,
					cmd.BUID,
					delegation.ID,
					plan.EventPlanDelegationNodeCompleted,
					now,
					actor,
					cmd.CorrelationID,
					plan.PlanDelegationNodeCompletedPayload{
						DelegationID:     delegation.ID,
						PlanID:           delegation.PlanID,
						BUID:             delegation.BUID,
						OwnerUserID:      delegation.OwnerUserID,
						NodeID:           nodeID,
						CompletedNodeIDs: cloneNonNilStrings(delegation.CompletedNodeIDs),
						AppliedNodeIDs:   cloneNonNilStrings(delegation.AppliedNodeIDs),
						Status:           delegation.Status,
						CommitSHA:        commitSHA,
						PRRef:            prRef,
						Summary:          strings.TrimSpace(cmd.Summary),
						CompletedAt:      delegation.UpdatedAt,
					},
				); err != nil {
					return txkit.TypedActionResult[PlanSubmitEvidenceResult]{}, err
				}
			}
			if becameDelivered {
				if err := s.appendPlanDelegationEvent(
					txCtx,
					cmd.BUID,
					delegation.ID,
					plan.EventPlanDelegationDelivered,
					now,
					actor,
					cmd.CorrelationID,
					plan.PlanDelegationDeliveredPayload{
						DelegationID:     delegation.ID,
						PlanID:           delegation.PlanID,
						BUID:             delegation.BUID,
						OwnerUserID:      delegation.OwnerUserID,
						CompletedNodeIDs: cloneNonNilStrings(delegation.CompletedNodeIDs),
						AppliedNodeIDs:   cloneNonNilStrings(delegation.AppliedNodeIDs),
						DeliveredAt:      delegation.UpdatedAt,
					},
				); err != nil {
					return txkit.TypedActionResult[PlanSubmitEvidenceResult]{}, err
				}
			}
		}

		out := PlanSubmitEvidenceResult{
			DelegationID:     delegation.ID,
			PlanID:           delegation.PlanID,
			BUID:             delegation.BUID,
			NodeID:           nodeID,
			OwnerUserID:      delegation.OwnerUserID,
			Status:           string(delegation.Status),
			CompletedNodeIDs: cloneNonNilStrings(delegation.CompletedNodeIDs),
			AppliedNodeIDs:   cloneNonNilStrings(delegation.AppliedNodeIDs),
			BecameDelivered:  becameDelivered,
			CommitSHA:        commitSHA,
			PRRef:            prRef,
			Version:          delegation.Version,
			UpdatedAt:        delegation.UpdatedAt,
		}
		return txkit.TypedActionResult[PlanSubmitEvidenceResult]{
			Status:           200,
			Response:         out,
			AggregateID:      delegation.ID,
			ResultingVersion: delegation.Version,
		}, nil
	})
	if err != nil {
		return PlanSubmitEvidenceResult{}, err
	}
	return replay.Response, nil
}

func authorizePlanMCPTool(p identity.Principal, toolName, buID string, isWrite bool) error {
	if strings.TrimSpace(p.UserID) == "" || !p.IsAgent || strings.TrimSpace(p.OwnerUserID) == "" || p.Via != identity.ViaMCP {
		return errorsx.New(errorsx.CodeUnauthorized, "valid MCP PAT agent principal is required")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return errorsx.New(errorsx.CodeForbidden, "platform_admin PAT is forbidden on MCP")
	}

	requiredScope := scopeMCPRead
	if isWrite {
		requiredScope = scopeMCPWrite
	}
	if !hasExactScope(p.Scopes, requiredScope) {
		return errorsx.New(errorsx.CodeForbidden, "PAT lacks required scope "+requiredScope)
	}
	if isWrite {
		if p.OwnerHasRole(identity.RoleAuditor) {
			return errorsx.New(errorsx.CodeForbidden, "auditor-owned PAT is strictly read-only")
		}
		if !hasBusinessWriteRole(p.Roles) {
			return errorsx.New(errorsx.CodeForbidden, toolName+" requires owner business write role")
		}
	} else {
		if !collab.HasReadableBusinessRole(p.Roles) {
			return errorsx.New(errorsx.CodeForbidden, "PAT owner holds no readable business role")
		}
	}

	return checkExactBUAccess(p, buID)
}

func hasBusinessWriteRole(roles []identity.Role) bool {
	for _, r := range roles {
		if r.CanApproveBusinessGate() {
			return true
		}
	}
	return false
}

func (s *Service) requirePlanDelegationStores(requireWrite bool) error {
	if s.plans == nil || s.delegations == nil || s.snapshots == nil {
		return errorsx.New(errorsx.CodeInternal, "plan delegation store not configured")
	}
	if requireWrite && (s.txManager == nil || s.events == nil) {
		return errorsx.New(errorsx.CodeInternal, "plan delegation write dependencies not configured")
	}
	return nil
}

func requirePlanID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errorsx.New(errorsx.CodeInvalidArgument, "plan_id is required")
	}
	return trimmed, nil
}

func validatePlanSubmitEvidenceFields(cmd PlanSubmitEvidenceCommand) (nodeID, commitSHA, prRef string, err error) {
	nodeID = strings.TrimSpace(cmd.NodeID)
	if nodeID == "" {
		return "", "", "", ddd.NewRuleViolation("NODE_ID_REQUIRED", "node_id is required")
	}
	commitSHA = strings.TrimSpace(cmd.CommitSHA)
	if !commitSHAPattern.MatchString(commitSHA) {
		return "", "", "", ddd.NewRuleViolation("INVALID_COMMIT_SHA", "commit_sha must be 40-char lowercase hex")
	}
	prRef = strings.TrimSpace(cmd.PRRef)
	if prRef == "" {
		return "", "", "", ddd.NewRuleViolation("PR_REF_REQUIRED", "pr_ref is required")
	}
	return nodeID, commitSHA, prRef, nil
}

// loadAuthorizedPlanDelegation enforces Step 3 & Step 4 without leaking Plan existence:
// caller's OwnerUserID must hold a valid delegation (delegated/building/delivered/stale, never revoked)
// and principal.Groups must satisfy Plan.CheckGroupAccess.
func (s *Service) loadAuthorizedPlanDelegation(ctx context.Context, principal identity.Principal, buID, planID string) (*plan.Plan, *plan.PlanDelegation, error) {
	p, err := s.plans.GetByID(ctx, buID, planID)
	if err != nil {
		if errors.Is(err, planstore.ErrNotFound) {
			return nil, nil, errorsx.New(errorsx.CodeNotFound, planDelegationAuthErrMsg)
		}
		return nil, nil, err
	}
	if err := p.CheckGroupAccess(principal.Groups); err != nil {
		return nil, nil, errorsx.New(errorsx.CodeNotFound, planDelegationAuthErrMsg)
	}

	items, err := s.delegations.ListByPlanAndOwner(ctx, buID, planID, principal.OwnerUserID)
	if err != nil {
		return nil, nil, err
	}
	d := selectValidOwnerDelegation(items)
	if d == nil {
		return nil, nil, errorsx.New(errorsx.CodeNotFound, planDelegationAuthErrMsg)
	}
	return p, d, nil
}

func selectValidOwnerDelegation(items []*plan.PlanDelegation) *plan.PlanDelegation {
	var delivered *plan.PlanDelegation
	for _, d := range items {
		if d == nil || !d.Status.IsValid() || d.Status == plan.DelegationStatusRevoked {
			continue
		}
		if !d.Status.IsTerminal() {
			return d
		}
		if d.Status == plan.DelegationStatusDelivered && delivered == nil {
			delivered = d
		}
	}
	return delivered
}

func (s *Service) loadDelegationSnapshot(ctx context.Context, delegationID string, snapshotVersion int) (plandelegation.SpecSnapshot, error) {
	if snapshotVersion > 0 {
		snap, err := s.snapshots.GetSnapshot(ctx, delegationID, snapshotVersion)
		if err == nil {
			return snap, nil
		}
		if !errors.Is(err, plandelegation.ErrNotFound) {
			return plandelegation.SpecSnapshot{}, err
		}
	}
	snap, err := s.snapshots.GetLatestSnapshot(ctx, delegationID)
	if err != nil {
		if errors.Is(err, plandelegation.ErrNotFound) {
			return plandelegation.SpecSnapshot{}, errorsx.New(errorsx.CodeNotFound, planDelegationAuthErrMsg)
		}
		return plandelegation.SpecSnapshot{}, err
	}
	return snap, nil
}

func (s *Service) appendPlanDelegationEvent(
	ctx context.Context,
	buID, delegationID, eventType string,
	occurredAt time.Time,
	actor identity.Actor,
	correlationID string,
	payloadObj any,
) error {
	if s.events == nil {
		return errors.New("agentbridge: event store not configured")
	}
	payload, err := json.Marshal(payloadObj)
	if err != nil {
		return err
	}
	existingEvents, err := s.events.ListAggregateEvents(ctx, plan.AggregateTypePlanDelegation, delegationID)
	if err != nil {
		return err
	}
	var expectedEventVer int64
	for _, ev := range existingEvents {
		if ev.AggregateVersion > expectedEventVer {
			expectedEventVer = ev.AggregateVersion
		}
	}
	_, err = s.events.Append(ctx, auditstore.AppendInput{
		EventID:         s.eventIDGen.New(),
		BUID:            buID,
		AggregateType:   plan.AggregateTypePlanDelegation,
		AggregateID:     delegationID,
		ExpectedVersion: expectedEventVer,
		EventType:       eventType,
		SchemaVersion:   1,
		OccurredAt:      occurredAt,
		Actor:           actor,
		CorrelationID:   strings.TrimSpace(correlationID),
		PIIClass:        "none",
		Payload:         payload,
	})
	return txkit.WrapConflict(err)
}

func diffSpecSnapshots(baseNodes, currentNodes []plandelegation.SpecNodeSnapshot) (
	added []plandelegation.SpecNodeSnapshot,
	modified []PlanNodeModification,
	removedIDs []string,
) {
	baseByID := make(map[string]plandelegation.SpecNodeSnapshot, len(baseNodes))
	for _, n := range baseNodes {
		baseByID[n.NodeID] = normalizeSpecNodeSnapshot(n)
	}
	currByID := make(map[string]plandelegation.SpecNodeSnapshot, len(currentNodes))
	for _, n := range currentNodes {
		currByID[n.NodeID] = normalizeSpecNodeSnapshot(n)
	}

	added = make([]plandelegation.SpecNodeSnapshot, 0)
	modified = make([]PlanNodeModification, 0)
	removedIDs = make([]string, 0)

	currIDs := make([]string, 0, len(currByID))
	for id := range currByID {
		currIDs = append(currIDs, id)
	}
	sort.Strings(currIDs)

	for _, id := range currIDs {
		curr := currByID[id]
		prev, existed := baseByID[id]
		if !existed {
			added = append(added, curr)
			continue
		}
		if changed := diffNodeFields(prev, curr); len(changed) > 0 {
			modified = append(modified, PlanNodeModification{
				NodeID:        id,
				ChangedFields: changed,
			})
		}
	}

	for id := range baseByID {
		if _, exists := currByID[id]; !exists {
			removedIDs = append(removedIDs, id)
		}
	}
	sort.Strings(removedIDs)
	return added, modified, removedIDs
}

func diffNodeFields(prev, curr plandelegation.SpecNodeSnapshot) []string {
	changed := make([]string, 0, 8)
	if prev.Title != curr.Title {
		changed = append(changed, "title")
	}
	if prev.Summary != curr.Summary {
		changed = append(changed, "summary")
	}
	if prev.LifecycleState != curr.LifecycleState {
		changed = append(changed, "lifecycle_state")
	}
	if prev.Version != curr.Version {
		changed = append(changed, "version")
	}
	if !slices.Equal(prev.Rules, curr.Rules) {
		changed = append(changed, "rules")
	}
	if !slices.Equal(prev.CornerCases, curr.CornerCases) {
		changed = append(changed, "corner_cases")
	}
	if !whyRefsEqual(prev.WhyRefs, curr.WhyRefs) {
		changed = append(changed, "why_refs")
	}
	if !slices.Equal(prev.Gates, curr.Gates) {
		changed = append(changed, "gates")
	}
	return changed
}

func whyRefsEqual(a, b []decision.WhyReference) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].SourceType != b[i].SourceType ||
			a[i].SnapshotCASDigest != b[i].SnapshotCASDigest ||
			a[i].SourceID != b[i].SourceID ||
			a[i].Summary != b[i].Summary ||
			!a[i].CapturedAt.UTC().Equal(b[i].CapturedAt.UTC()) {
			return false
		}
	}
	return true
}

func normalizeSpecNodeSnapshots(nodes []plandelegation.SpecNodeSnapshot) []plandelegation.SpecNodeSnapshot {
	out := make([]plandelegation.SpecNodeSnapshot, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, normalizeSpecNodeSnapshot(n))
	}
	return out
}

func normalizeSpecNodeSnapshot(n plandelegation.SpecNodeSnapshot) plandelegation.SpecNodeSnapshot {
	rules := slices.Clone(n.Rules)
	if rules == nil {
		rules = []string{}
	}
	corners := slices.Clone(n.CornerCases)
	if corners == nil {
		corners = []string{}
	}
	whyRefs := slices.Clone(n.WhyRefs)
	if whyRefs == nil {
		whyRefs = []decision.WhyReference{}
	}
	gates := slices.Clone(n.Gates)
	if gates == nil {
		gates = []agent.GateStatusSummary{}
	}
	return plandelegation.SpecNodeSnapshot{
		NodeID:         n.NodeID,
		NodeType:       n.NodeType,
		Title:          n.Title,
		Summary:        n.Summary,
		LifecycleState: n.LifecycleState,
		Version:        n.Version,
		Rules:          rules,
		CornerCases:    corners,
		WhyRefs:        whyRefs,
		Gates:          gates,
	}
}

func cloneNonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return slices.Clone(in)
}
