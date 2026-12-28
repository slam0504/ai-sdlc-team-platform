package plan

import (
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// DelegationStatus enumerates the lifecycle states of a PlanDelegation aggregate.
type DelegationStatus string

const (
	DelegationStatusDelegated DelegationStatus = "delegated"
	DelegationStatusBuilding  DelegationStatus = "building"
	DelegationStatusDelivered DelegationStatus = "delivered"
	DelegationStatusStale     DelegationStatus = "stale"
	DelegationStatusRevoked   DelegationStatus = "revoked"
)

// IsValid reports whether s is a canonical DelegationStatus.
func (s DelegationStatus) IsValid() bool {
	switch s {
	case DelegationStatusDelegated,
		DelegationStatusBuilding,
		DelegationStatusDelivered,
		DelegationStatusStale,
		DelegationStatusRevoked:
		return true
	default:
		return false
	}
}

// IsTerminal reports whether s is a terminal delegation state (delivered or revoked).
func (s DelegationStatus) IsTerminal() bool {
	return s == DelegationStatusDelivered || s == DelegationStatusRevoked
}

// ParseDelegationStatus validates and returns a canonical DelegationStatus.
func ParseDelegationStatus(raw string) (DelegationStatus, error) {
	s := DelegationStatus(strings.TrimSpace(raw))
	if !s.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_DELEGATION_STATUS", "unsupported delegation status: "+raw)
	}
	return s, nil
}

// NewPlanDelegationParams defines inputs required to construct a new PlanDelegation aggregate.
type NewPlanDelegationParams struct {
	ID             string
	PlanID         string
	BUID           string
	OwnerUserID    string
	AppliedNodeIDs []string
	Now            time.Time
}

// RehydratePlanDelegationParams defines persisted fields used to rebuild a PlanDelegation aggregate.
type RehydratePlanDelegationParams struct {
	ID               string
	PlanID           string
	BUID             string
	OwnerUserID      string
	Status           DelegationStatus
	SnapshotVersion  int
	AppliedNodeIDs   []string
	StartedNodeIDs   []string
	CompletedNodeIDs []string
	Version          int64
	SyncError        string
	DelegatedAt      time.Time
	UpdatedAt        time.Time
}

// PlanDelegation tracks an individual owner's MCP pull-based coding delegation for an applied Plan.
type PlanDelegation struct {
	ID               string
	PlanID           string
	BUID             string
	OwnerUserID      string
	Status           DelegationStatus
	SnapshotVersion  int
	AppliedNodeIDs   []string
	StartedNodeIDs   []string
	CompletedNodeIDs []string
	Version          int64
	SyncError        string
	DelegatedAt      time.Time
	UpdatedAt        time.Time
}

// NewPlanDelegation validates creation invariants and constructs a PlanDelegation at SnapshotVersion 1 and Version 1.
func NewPlanDelegation(params NewPlanDelegationParams) (*PlanDelegation, error) {
	id := strings.TrimSpace(params.ID)
	if id == "" {
		return nil, ddd.NewRuleViolation("DELEGATION_ID_REQUIRED", "delegation id is required")
	}
	planID := strings.TrimSpace(params.PlanID)
	if planID == "" {
		return nil, ddd.NewRuleViolation("PLAN_ID_REQUIRED", "plan_id is required")
	}
	if err := decision.ValidateBUID(params.BUID); err != nil {
		return nil, err
	}
	ownerUserID := strings.TrimSpace(params.OwnerUserID)
	if ownerUserID == "" {
		return nil, ddd.NewRuleViolation("OWNER_USER_ID_REQUIRED", "owner_user_id is required")
	}
	appliedNodeIDs, err := normalizeRequiredNodeIDs(params.AppliedNodeIDs)
	if err != nil {
		return nil, err
	}
	now := normalizeTime(params.Now)
	return &PlanDelegation{
		ID:               id,
		PlanID:           planID,
		BUID:             params.BUID,
		OwnerUserID:      ownerUserID,
		Status:           DelegationStatusDelegated,
		SnapshotVersion:  1,
		AppliedNodeIDs:   appliedNodeIDs,
		StartedNodeIDs:   []string{},
		CompletedNodeIDs: []string{},
		Version:          1,
		DelegatedAt:      now,
		UpdatedAt:        now,
	}, nil
}

// RehydratePlanDelegation reconstructs a PlanDelegation aggregate from persisted state.
func RehydratePlanDelegation(params RehydratePlanDelegationParams) *PlanDelegation {
	return &PlanDelegation{
		ID:               params.ID,
		PlanID:           params.PlanID,
		BUID:             params.BUID,
		OwnerUserID:      params.OwnerUserID,
		Status:           params.Status,
		SnapshotVersion:  params.SnapshotVersion,
		AppliedNodeIDs:   normalizeOptionalNodeIDs(params.AppliedNodeIDs),
		StartedNodeIDs:   normalizeOptionalNodeIDs(params.StartedNodeIDs),
		CompletedNodeIDs: normalizeOptionalNodeIDs(params.CompletedNodeIDs),
		Version:          params.Version,
		SyncError:        params.SyncError,
		DelegatedAt:      params.DelegatedAt.UTC(),
		UpdatedAt:        params.UpdatedAt.UTC(),
	}
}

// HasAppliedNode reports whether nodeID is part of the delegation's frozen AppliedNodeIDs.
func (d *PlanDelegation) HasAppliedNode(nodeID string) bool {
	trimmed := strings.TrimSpace(nodeID)
	if trimmed == "" {
		return false
	}
	return slices.Contains(d.AppliedNodeIDs, trimmed)
}

// MarkBuilding transitions delegated -> building (idempotent for building / multi-node starts).
// Empty nodeID is permitted for Plan-level plan.start_build; non-empty nodeID must belong to AppliedNodeIDs.
func (d *PlanDelegation) MarkBuilding(nodeID string, now time.Time) error {
	if err := d.requireActiveMutable("start build on"); err != nil {
		return err
	}
	trimmed := strings.TrimSpace(nodeID)
	changed := false
	if trimmed != "" {
		if !slices.Contains(d.AppliedNodeIDs, trimmed) {
			return ddd.NewRuleViolation("NODE_NOT_IN_DELEGATION", "node_id does not belong to delegation applied_node_ids: "+trimmed)
		}
		if !slices.Contains(d.StartedNodeIDs, trimmed) {
			d.StartedNodeIDs = insertSortedUnique(d.StartedNodeIDs, trimmed)
			changed = true
		}
	}
	if d.Status == DelegationStatusDelegated {
		d.Status = DelegationStatusBuilding
		changed = true
	}
	if changed {
		d.UpdatedAt = normalizeTime(now)
		d.Version++
	}
	return nil
}

// RecordNodeCompleted records evidence submission for nodeID (must belong to AppliedNodeIDs).
// It transitions to delivered (returning becameDelivered=true) only once CompletedNodeIDs covers all AppliedNodeIDs;
// otherwise it advances/maintains building and returns becameDelivered=false.
func (d *PlanDelegation) RecordNodeCompleted(nodeID string, now time.Time) (becameDelivered bool, err error) {
	if err := d.requireActiveMutable("record node completion on"); err != nil {
		return false, err
	}
	trimmed := strings.TrimSpace(nodeID)
	if trimmed == "" {
		return false, ddd.NewRuleViolation("NODE_ID_REQUIRED", "node_id is required")
	}
	if !slices.Contains(d.AppliedNodeIDs, trimmed) {
		return false, ddd.NewRuleViolation("NODE_NOT_IN_DELEGATION", "node_id does not belong to delegation applied_node_ids: "+trimmed)
	}

	changed := false
	if !slices.Contains(d.CompletedNodeIDs, trimmed) {
		d.CompletedNodeIDs = insertSortedUnique(d.CompletedNodeIDs, trimmed)
		changed = true
	}
	if d.allNodesCompleted() {
		d.Status = DelegationStatusDelivered
		d.UpdatedAt = normalizeTime(now)
		d.Version++
		return true, nil
	}
	if d.Status == DelegationStatusDelegated {
		d.Status = DelegationStatusBuilding
		changed = true
	}
	if changed {
		d.UpdatedAt = normalizeTime(now)
		d.Version++
	}
	return false, nil
}

// MarkStale marks any non-terminal delegation as stale on Plan reopen.
// Terminal delegations (delivered or revoked) are immutable and return DELEGATION_TERMINAL without modification.
func (d *PlanDelegation) MarkStale(now time.Time) error {
	if !d.Status.IsValid() {
		return ddd.NewRuleViolation("INVALID_DELEGATION_STATUS", "unsupported delegation status: "+string(d.Status))
	}
	if d.Status.IsTerminal() {
		return ddd.NewRuleViolation("DELEGATION_TERMINAL", "terminal delegation cannot be marked stale")
	}
	if d.Status == DelegationStatusStale {
		return nil
	}
	d.Status = DelegationStatusStale
	d.UpdatedAt = normalizeTime(now)
	d.Version++
	return nil
}

// RefreshSnapshot refreshes a stale delegation with a new frozen node set,
// increments SnapshotVersion, clears StartedNodeIDs and CompletedNodeIDs, and resets Status to delegated.
func (d *PlanDelegation) RefreshSnapshot(newAppliedNodeIDs []string, now time.Time) error {
	if !d.Status.IsValid() {
		return ddd.NewRuleViolation("INVALID_DELEGATION_STATUS", "unsupported delegation status: "+string(d.Status))
	}
	if d.Status.IsTerminal() {
		return ddd.NewRuleViolation("DELEGATION_TERMINAL", "terminal delegation cannot refresh snapshot")
	}
	if d.Status != DelegationStatusStale {
		return ddd.NewRuleViolation("INVALID_DELEGATION_TRANSITION", "only stale delegation can refresh snapshot, got: "+string(d.Status))
	}
	cleanNodeIDs, err := normalizeRequiredNodeIDs(newAppliedNodeIDs)
	if err != nil {
		return err
	}
	d.SnapshotVersion++
	d.AppliedNodeIDs = cleanNodeIDs
	d.StartedNodeIDs = []string{}
	d.CompletedNodeIDs = []string{}
	d.Status = DelegationStatusDelegated
	d.UpdatedAt = normalizeTime(now)
	d.Version++
	return nil
}

// Revoke transitions any non-terminal delegation to revoked. Terminal delegations cannot be revoked.
func (d *PlanDelegation) Revoke(now time.Time) error {
	if !d.Status.IsValid() {
		return ddd.NewRuleViolation("INVALID_DELEGATION_STATUS", "unsupported delegation status: "+string(d.Status))
	}
	if d.Status.IsTerminal() {
		return ddd.NewRuleViolation("DELEGATION_TERMINAL", "terminal delegation cannot be revoked")
	}
	d.Status = DelegationStatusRevoked
	d.UpdatedAt = normalizeTime(now)
	d.Version++
	return nil
}

func (d *PlanDelegation) requireActiveMutable(action string) error {
	if !d.Status.IsValid() {
		return ddd.NewRuleViolation("INVALID_DELEGATION_STATUS", "unsupported delegation status: "+string(d.Status))
	}
	if d.Status.IsTerminal() {
		return ddd.NewRuleViolation("DELEGATION_TERMINAL", "cannot "+action+" terminal delegation: "+string(d.Status))
	}
	if d.Status == DelegationStatusStale {
		return ddd.NewRuleViolation("DELEGATION_STALE", "cannot "+action+" stale delegation until snapshot is refreshed")
	}
	return nil
}

func (d *PlanDelegation) allNodesCompleted() bool {
	if len(d.AppliedNodeIDs) == 0 {
		return false
	}
	for _, id := range d.AppliedNodeIDs {
		if !slices.Contains(d.CompletedNodeIDs, id) {
			return false
		}
	}
	return true
}

// EligibilityReason enumerates machine-readable reasons why a Plan delegation is disallowed.
type EligibilityReason string

const (
	ReasonPlanNotApplied EligibilityReason = "plan_not_applied"
	ReasonGatePending    EligibilityReason = "gate_pending"
	ReasonGateNotPassed  EligibilityReason = "gate_not_passed"
	ReasonNoAgentProfile EligibilityReason = "no_agent_profile"
	ReasonNoActivePAT    EligibilityReason = "no_active_pat"
	ReasonRoleForbidden  EligibilityReason = "role_forbidden"
)

// EligibilityInput captures all domain inputs required to evaluate Plan delegation eligibility.
type EligibilityInput struct {
	PlanStatus      Status
	GateStates      []gate.State
	Roles           []identity.Role
	HasAgentProfile bool
	HasActivePAT    bool
}

// EligibilityResult reports whether a user can delegate a Plan and all blocking reasons if ineligible.
type EligibilityResult struct {
	Eligible bool
	Reasons  []EligibilityReason
}

// EvaluateEligibility purely evaluates whether a Plan is eligible for personal Coding Agent delegation.
// It inspects the full GateStates set rather than assuming absence of pending means all gates passed.
func EvaluateEligibility(in EligibilityInput) EligibilityResult {
	reasons := make([]EligibilityReason, 0, 6)

	if !hasDelegationWriteRole(in.Roles) {
		reasons = append(reasons, ReasonRoleForbidden)
	}
	if in.PlanStatus != StatusApplied {
		reasons = append(reasons, ReasonPlanNotApplied)
	}

	hasPendingGate := false
	hasNotPassedGate := false
	for _, gs := range in.GateStates {
		normalized := gate.State(strings.TrimSpace(string(gs)))
		switch normalized {
		case gate.StatePending:
			hasPendingGate = true
		case gate.StateActive:
			// Passed state (canonical gate.StateActive only).
		default:
			hasNotPassedGate = true
		}
	}
	if hasPendingGate {
		reasons = append(reasons, ReasonGatePending)
	}
	if hasNotPassedGate {
		reasons = append(reasons, ReasonGateNotPassed)
	}
	if !in.HasAgentProfile {
		reasons = append(reasons, ReasonNoAgentProfile)
	}
	if !in.HasActivePAT {
		reasons = append(reasons, ReasonNoActivePAT)
	}

	return EligibilityResult{
		Eligible: len(reasons) == 0,
		Reasons:  reasons,
	}
}

func hasDelegationWriteRole(roles []identity.Role) bool {
	hasWriteRole := false
	for _, r := range roles {
		if r == identity.RolePlatformAdmin || r == identity.RoleAuditor {
			return false
		}
		if r.CanApproveBusinessGate() {
			hasWriteRole = true
		}
	}
	return hasWriteRole
}

func normalizeRequiredNodeIDs(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, ddd.NewRuleViolation("APPLIED_NODE_IDS_REQUIRED", "applied_node_ids must contain at least one node_id")
	}
	clean := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			return nil, ddd.NewRuleViolation("NODE_ID_REQUIRED", "applied_node_ids must not contain empty node_id")
		}
		if !slices.Contains(clean, trimmed) {
			clean = append(clean, trimmed)
		}
	}
	if len(clean) == 0 {
		return nil, ddd.NewRuleViolation("APPLIED_NODE_IDS_REQUIRED", "applied_node_ids must contain at least one node_id")
	}
	slices.Sort(clean)
	return clean, nil
}

func normalizeOptionalNodeIDs(raw []string) []string {
	if len(raw) == 0 {
		return []string{}
	}
	clean := make([]string, 0, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if !slices.Contains(clean, trimmed) {
			clean = append(clean, trimmed)
		}
	}
	slices.Sort(clean)
	return clean
}

func insertSortedUnique(existing []string, item string) []string {
	out := slices.Clone(existing)
	if !slices.Contains(out, item) {
		out = append(out, item)
	}
	slices.Sort(out)
	return out
}
