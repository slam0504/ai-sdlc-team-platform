package testutil

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
)

// MemPlanDelegationRepo is a thread-safe in-memory implementation of
// plandelegation.Repository, plandelegation.SnapshotStore, and plandelegation.GateStatusReader.
type MemPlanDelegationRepo struct {
	mu          sync.Mutex
	delegations map[string]*plan.PlanDelegation
	snapshots   map[string]map[int]plandelegation.SpecSnapshot
	gateStates  map[string][]gate.State
	gates       auditstore.GateRepository
	decisions   auditstore.DecisionRepository
}

var (
	_ plandelegation.Repository       = (*MemPlanDelegationRepo)(nil)
	_ plandelegation.SnapshotStore    = (*MemPlanDelegationRepo)(nil)
	_ plandelegation.GateStatusReader = (*MemPlanDelegationRepo)(nil)
)

// NewMemPlanDelegationRepo constructs a thread-safe in-memory PlanDelegation repository.
func NewMemPlanDelegationRepo() *MemPlanDelegationRepo {
	return &MemPlanDelegationRepo{
		delegations: make(map[string]*plan.PlanDelegation),
		snapshots:   make(map[string]map[int]plandelegation.SpecSnapshot),
		gateStates:  make(map[string][]gate.State),
	}
}

// WithGateSources wires GateRepository and DecisionRepository for dynamic ListAllGateStatesForPlan lookups.
func (r *MemPlanDelegationRepo) WithGateSources(gates auditstore.GateRepository, decisions auditstore.DecisionRepository) *MemPlanDelegationRepo {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gates = gates
	r.decisions = decisions
	return r
}

// SetPlanGateStates seeds explicit Gate states returned by ListAllGateStatesForPlan for (buID, planID).
func (r *MemPlanDelegationRepo) SetPlanGateStates(buID, planID string, states []gate.State) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gateStates[planGateKey(buID, planID)] = slices.Clone(states)
}

// Snapshot implements RollbackTarget so MemTxManager can roll back in-memory delegation and snapshot writes.
func (r *MemPlanDelegationRepo) Snapshot() func() {
	r.mu.Lock()
	origDelegations := make(map[string]*plan.PlanDelegation, len(r.delegations))
	for k, v := range r.delegations {
		origDelegations[k] = clonePlanDelegation(v)
	}
	origSnapshots := make(map[string]map[int]plandelegation.SpecSnapshot, len(r.snapshots))
	for did, versions := range r.snapshots {
		cp := make(map[int]plandelegation.SpecSnapshot, len(versions))
		for ver, snap := range versions {
			cp[ver] = cloneSpecSnapshot(snap)
		}
		origSnapshots[did] = cp
	}
	origGateStates := make(map[string][]gate.State, len(r.gateStates))
	for k, v := range r.gateStates {
		origGateStates[k] = slices.Clone(v)
	}
	r.mu.Unlock()

	return func() {
		r.mu.Lock()
		r.delegations = origDelegations
		r.snapshots = origSnapshots
		r.gateStates = origGateStates
		r.mu.Unlock()
	}
}

func (r *MemPlanDelegationRepo) Create(_ context.Context, d *plan.PlanDelegation) error {
	if d == nil {
		return errors.New("mem plan delegation: delegation must not be nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.delegations[d.ID]; exists {
		return errors.New("mem plan delegation: duplicate delegation_id")
	}
	if !d.Status.IsTerminal() {
		for _, existing := range r.delegations {
			if existing.PlanID == d.PlanID && existing.OwnerUserID == d.OwnerUserID && !existing.Status.IsTerminal() {
				return plandelegation.ErrDuplicateActiveDelegation
			}
		}
	}
	r.delegations[d.ID] = clonePlanDelegation(d)
	return nil
}

func (r *MemPlanDelegationRepo) GetByID(_ context.Context, buID, delegationID string) (*plan.PlanDelegation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d, ok := r.delegations[delegationID]
	if !ok || d.BUID != buID {
		return nil, plandelegation.ErrNotFound
	}
	return clonePlanDelegation(d), nil
}

func (r *MemPlanDelegationRepo) GetActiveByPlanAndOwner(_ context.Context, buID, planID, ownerUserID string) (*plan.PlanDelegation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, d := range r.delegations {
		if d.BUID == buID && d.PlanID == planID && d.OwnerUserID == ownerUserID && !d.Status.IsTerminal() {
			return clonePlanDelegation(d), nil
		}
	}
	return nil, plandelegation.ErrNotFound
}

func (r *MemPlanDelegationRepo) ListByPlan(_ context.Context, buID, planID string) ([]*plan.PlanDelegation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*plan.PlanDelegation, 0)
	for _, d := range r.delegations {
		if d.BUID == buID && d.PlanID == planID {
			out = append(out, clonePlanDelegation(d))
		}
	}
	sortDelegationsDesc(out)
	return out, nil
}

func (r *MemPlanDelegationRepo) ListByPlanAndOwner(_ context.Context, buID, planID, ownerUserID string) ([]*plan.PlanDelegation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*plan.PlanDelegation, 0)
	for _, d := range r.delegations {
		if d.BUID == buID && d.PlanID == planID && d.OwnerUserID == ownerUserID {
			out = append(out, clonePlanDelegation(d))
		}
	}
	sortDelegationsDesc(out)
	return out, nil
}

func (r *MemPlanDelegationRepo) ListByBUAndOwner(_ context.Context, buID, ownerUserID string) ([]*plan.PlanDelegation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*plan.PlanDelegation, 0)
	for _, d := range r.delegations {
		if d.BUID == buID && d.OwnerUserID == ownerUserID {
			out = append(out, clonePlanDelegation(d))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (r *MemPlanDelegationRepo) ListNonTerminalByPlan(_ context.Context, buID, planID string) ([]*plan.PlanDelegation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*plan.PlanDelegation, 0)
	for _, d := range r.delegations {
		if d.BUID == buID && d.PlanID == planID && !d.Status.IsTerminal() {
			out = append(out, clonePlanDelegation(d))
		}
	}
	sortDelegationsAsc(out)
	return out, nil
}

func (r *MemPlanDelegationRepo) ListNonTerminalByAppliedNode(_ context.Context, buID, nodeID, ownerUserID string) ([]*plan.PlanDelegation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	trimmedOwner := strings.TrimSpace(ownerUserID)
	out := make([]*plan.PlanDelegation, 0)
	for _, d := range r.delegations {
		if d.BUID != buID || d.Status.IsTerminal() {
			continue
		}
		if trimmedOwner != "" && d.OwnerUserID != trimmedOwner {
			continue
		}
		if d.HasAppliedNode(nodeID) {
			out = append(out, clonePlanDelegation(d))
		}
	}
	sortDelegationsAsc(out)
	return out, nil
}

func (r *MemPlanDelegationRepo) UpdateWithVersion(_ context.Context, d *plan.PlanDelegation, expectedVersion int64) error {
	if d == nil {
		return errors.New("mem plan delegation: delegation must not be nil")
	}
	if expectedVersion < 1 {
		return errors.New("mem plan delegation: expectedVersion must be >= 1")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	cur, ok := r.delegations[d.ID]
	if !ok || cur.BUID != d.BUID {
		return plandelegation.ErrNotFound
	}
	if cur.Version != expectedVersion {
		return &plandelegation.VersionConflictError{
			DelegationID:    d.ID,
			ExpectedVersion: expectedVersion,
			CurrentVersion:  cur.Version,
		}
	}
	if !d.Status.IsTerminal() {
		for _, other := range r.delegations {
			if other.ID != d.ID && other.PlanID == d.PlanID && other.OwnerUserID == d.OwnerUserID && !other.Status.IsTerminal() {
				return plandelegation.ErrDuplicateActiveDelegation
			}
		}
	}

	nextVersion := d.Version
	if nextVersion <= expectedVersion {
		nextVersion = expectedVersion + 1
	}
	updated := clonePlanDelegation(d)
	updated.Version = nextVersion
	r.delegations[d.ID] = updated
	d.Version = nextVersion
	return nil
}

func (r *MemPlanDelegationRepo) SaveSnapshot(_ context.Context, snapshot plandelegation.SpecSnapshot) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.snapshots[snapshot.DelegationID] == nil {
		r.snapshots[snapshot.DelegationID] = make(map[int]plandelegation.SpecSnapshot)
	}
	if _, exists := r.snapshots[snapshot.DelegationID][snapshot.SnapshotVersion]; exists {
		return errors.New("mem plan delegation: duplicate snapshot version")
	}
	r.snapshots[snapshot.DelegationID][snapshot.SnapshotVersion] = cloneSpecSnapshot(snapshot)
	return nil
}

func (r *MemPlanDelegationRepo) GetSnapshot(_ context.Context, delegationID string, snapshotVersion int) (plandelegation.SpecSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	versions, ok := r.snapshots[delegationID]
	if !ok {
		return plandelegation.SpecSnapshot{}, plandelegation.ErrNotFound
	}
	snap, ok := versions[snapshotVersion]
	if !ok {
		return plandelegation.SpecSnapshot{}, plandelegation.ErrNotFound
	}
	return cloneSpecSnapshot(snap), nil
}

func (r *MemPlanDelegationRepo) GetLatestSnapshot(_ context.Context, delegationID string) (plandelegation.SpecSnapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	versions, ok := r.snapshots[delegationID]
	if !ok || len(versions) == 0 {
		return plandelegation.SpecSnapshot{}, plandelegation.ErrNotFound
	}
	maxVer := -1
	for ver := range versions {
		if ver > maxVer {
			maxVer = ver
		}
	}
	return cloneSpecSnapshot(versions[maxVer]), nil
}

func (r *MemPlanDelegationRepo) ListAllGateStatesForPlan(ctx context.Context, buID, planID string) ([]gate.State, error) {
	r.mu.Lock()
	seeded, hasSeeded := r.gateStates[planGateKey(buID, planID)]
	gateRepo := r.gates
	decRepo := r.decisions
	r.mu.Unlock()

	if hasSeeded {
		return slices.Clone(seeded), nil
	}
	if gateRepo == nil {
		return []gate.State{}, nil
	}

	allGates, err := gateRepo.ListGates(ctx, buID)
	if err != nil {
		return nil, err
	}
	nodeByID := make(map[string]auditstore.DecisionNodeView)
	if decRepo != nil {
		nodes, err := decRepo.ListNodes(ctx, buID)
		if err != nil {
			return nil, err
		}
		for _, n := range nodes {
			nodeByID[string(n.NodeID)] = n
		}
	}

	states := make([]gate.State, 0)
	for _, g := range allGates {
		if gateMatchesPlan(g, planID, nodeByID) {
			states = append(states, g.State)
		}
	}
	return states, nil
}

func gateMatchesPlan(g auditstore.GateDecisionView, planID string, nodeByID map[string]auditstore.DecisionNodeView) bool {
	if g.Bindings != nil {
		if raw, ok := g.Bindings["plan_id"]; ok {
			if s, ok := raw.(string); ok {
				trimmed := strings.TrimSpace(s)
				if trimmed != "" {
					return trimmed == planID
				}
			}
		}
	}
	if g.TargetAggregateType != decision.AggregateTypeDecisionNode {
		return false
	}
	node, ok := nodeByID[strings.TrimSpace(g.TargetAggregateID)]
	if !ok {
		return false
	}
	for _, wr := range node.WhyRefs {
		st := strings.TrimSpace(wr.SourceType)
		sid := strings.TrimSpace(wr.SourceID)
		if (strings.EqualFold(st, "plan") && (sid == planID || sid == "plan:"+planID)) ||
			st == "plan:"+planID ||
			sid == "plan:"+planID {
			return true
		}
	}
	return false
}

func planGateKey(buID, planID string) string {
	return buID + "|" + planID
}

func clonePlanDelegation(d *plan.PlanDelegation) *plan.PlanDelegation {
	if d == nil {
		return nil
	}
	return plan.RehydratePlanDelegation(plan.RehydratePlanDelegationParams{
		ID:               d.ID,
		PlanID:           d.PlanID,
		BUID:             d.BUID,
		OwnerUserID:      d.OwnerUserID,
		Status:           d.Status,
		SnapshotVersion:  d.SnapshotVersion,
		AppliedNodeIDs:   d.AppliedNodeIDs,
		StartedNodeIDs:   d.StartedNodeIDs,
		CompletedNodeIDs: d.CompletedNodeIDs,
		Version:          d.Version,
		SyncError:        d.SyncError,
		DelegatedAt:      d.DelegatedAt,
		UpdatedAt:        d.UpdatedAt,
	})
}

func cloneSpecSnapshot(s plandelegation.SpecSnapshot) plandelegation.SpecSnapshot {
	s.AppliedNodeIDs = slices.Clone(s.AppliedNodeIDs)
	if s.Nodes != nil {
		nodes := make([]plandelegation.SpecNodeSnapshot, len(s.Nodes))
		for i, n := range s.Nodes {
			n.Rules = slices.Clone(n.Rules)
			n.CornerCases = slices.Clone(n.CornerCases)
			n.WhyRefs = slices.Clone(n.WhyRefs)
			n.Gates = slices.Clone(n.Gates)
			nodes[i] = n
		}
		s.Nodes = nodes
	}
	return s
}

func sortDelegationsDesc(items []*plan.PlanDelegation) {
	sort.Slice(items, func(i, j int) bool {
		if !items[i].DelegatedAt.Equal(items[j].DelegatedAt) {
			return items[i].DelegatedAt.After(items[j].DelegatedAt)
		}
		return items[i].ID < items[j].ID
	})
}

func sortDelegationsAsc(items []*plan.PlanDelegation) {
	sort.Slice(items, func(i, j int) bool {
		if !items[i].DelegatedAt.Equal(items[j].DelegatedAt) {
			return items[i].DelegatedAt.Before(items[j].DelegatedAt)
		}
		return items[i].ID < items[j].ID
	})
}
