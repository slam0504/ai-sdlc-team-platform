package plan_test

import (
	"slices"
	"testing"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
)

func newTestDelegation(t *testing.T, nodeIDs []string, now time.Time) *plan.PlanDelegation {
	t.Helper()
	d, err := plan.NewPlanDelegation(plan.NewPlanDelegationParams{
		ID:             "del-001",
		PlanID:         "plan-001",
		BUID:           "bu-alpha",
		OwnerUserID:    "usr-builder-1",
		AppliedNodeIDs: nodeIDs,
		Now:            now,
	})
	if err != nil {
		t.Fatalf("NewPlanDelegation unexpected error: %v", err)
	}
	return d
}

// @bdd-scenario:PAH_UC2_1
func TestNewPlanDelegation_ValidationAndNormalization(t *testing.T) {
	now := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)

	d := newTestDelegation(t, []string{"node-b", "node-a", "node-b"}, now)
	if d.Status != plan.DelegationStatusDelegated {
		t.Fatalf("Status = %q, want %q", d.Status, plan.DelegationStatusDelegated)
	}
	if d.SnapshotVersion != 1 || d.Version != 1 {
		t.Fatalf("SnapshotVersion=%d Version=%d, want 1/1", d.SnapshotVersion, d.Version)
	}
	if !slices.Equal(d.AppliedNodeIDs, []string{"node-a", "node-b"}) {
		t.Fatalf("AppliedNodeIDs = %v, want [node-a node-b]", d.AppliedNodeIDs)
	}
	if d.StartedNodeIDs == nil || len(d.StartedNodeIDs) != 0 {
		t.Fatalf("StartedNodeIDs = %v, want non-nil empty slice", d.StartedNodeIDs)
	}
	if d.CompletedNodeIDs == nil || len(d.CompletedNodeIDs) != 0 {
		t.Fatalf("CompletedNodeIDs = %v, want non-nil empty slice", d.CompletedNodeIDs)
	}

	// Reject empty/invalid inputs
	badCases := []struct {
		name     string
		params   plan.NewPlanDelegationParams
		wantCode string
	}{
		{
			name: "missing id",
			params: plan.NewPlanDelegationParams{
				PlanID: "plan-1", BUID: "bu-alpha", OwnerUserID: "usr-1", AppliedNodeIDs: []string{"node-a"},
			},
			wantCode: "DELEGATION_ID_REQUIRED",
		},
		{
			name: "missing plan_id",
			params: plan.NewPlanDelegationParams{
				ID: "del-1", BUID: "bu-alpha", OwnerUserID: "usr-1", AppliedNodeIDs: []string{"node-a"},
			},
			wantCode: "PLAN_ID_REQUIRED",
		},
		{
			name: "invalid bu_id",
			params: plan.NewPlanDelegationParams{
				ID: "del-1", PlanID: "plan-1", BUID: "invalid", OwnerUserID: "usr-1", AppliedNodeIDs: []string{"node-a"},
			},
			wantCode: "INVALID_BU_ID",
		},
		{
			name: "missing owner_user_id",
			params: plan.NewPlanDelegationParams{
				ID: "del-1", PlanID: "plan-1", BUID: "bu-alpha", AppliedNodeIDs: []string{"node-a"},
			},
			wantCode: "OWNER_USER_ID_REQUIRED",
		},
		{
			name: "empty applied_node_ids",
			params: plan.NewPlanDelegationParams{
				ID: "del-1", PlanID: "plan-1", BUID: "bu-alpha", OwnerUserID: "usr-1", AppliedNodeIDs: nil,
			},
			wantCode: "APPLIED_NODE_IDS_REQUIRED",
		},
		{
			name: "blank entry in applied_node_ids",
			params: plan.NewPlanDelegationParams{
				ID: "del-1", PlanID: "plan-1", BUID: "bu-alpha", OwnerUserID: "usr-1", AppliedNodeIDs: []string{"node-a", "   "},
			},
			wantCode: "NODE_ID_REQUIRED",
		},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := plan.NewPlanDelegation(tc.params)
			assertRuleViolation(t, err, tc.wantCode)
		})
	}
}

func TestDelegationStatus_ValidityAndTerminal(t *testing.T) {
	cases := []struct {
		status   plan.DelegationStatus
		valid    bool
		terminal bool
	}{
		{plan.DelegationStatusDelegated, true, false},
		{plan.DelegationStatusBuilding, true, false},
		{plan.DelegationStatusStale, true, false},
		{plan.DelegationStatusDelivered, true, true},
		{plan.DelegationStatusRevoked, true, true},
		{plan.DelegationStatus("unknown"), false, false},
	}
	for _, tc := range cases {
		if tc.status.IsValid() != tc.valid {
			t.Fatalf("%q.IsValid() = %v, want %v", tc.status, tc.status.IsValid(), tc.valid)
		}
		if tc.status.IsTerminal() != tc.terminal {
			t.Fatalf("%q.IsTerminal() = %v, want %v", tc.status, tc.status.IsTerminal(), tc.terminal)
		}
	}
	if _, err := plan.ParseDelegationStatus("bogus"); err == nil {
		t.Fatal("expected ParseDelegationStatus error for bogus")
	}
	parsed, err := plan.ParseDelegationStatus(" building ")
	if err != nil || parsed != plan.DelegationStatusBuilding {
		t.Fatalf("ParseDelegationStatus = (%q, %v), want (building, nil)", parsed, err)
	}
}

// @bdd-scenario:PAH_UC4_1
func TestPlanDelegation_MarkBuilding_TransitionsAndIdempotency(t *testing.T) {
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	d := newTestDelegation(t, []string{"node-a", "node-b"}, now)

	// Reject node_id outside AppliedNodeIDs
	assertRuleViolation(t, d.MarkBuilding("node-other", now.Add(time.Minute)), "NODE_NOT_IN_DELEGATION")
	if d.Status != plan.DelegationStatusDelegated || d.Version != 1 {
		t.Fatalf("unexpected state after failed MarkBuilding: status=%s ver=%d", d.Status, d.Version)
	}

	// Empty nodeID is allowed for Plan-level plan.start_build
	if err := d.MarkBuilding("", now.Add(2*time.Minute)); err != nil {
		t.Fatalf("MarkBuilding empty nodeID: %v", err)
	}
	if d.Status != plan.DelegationStatusBuilding || d.Version != 2 {
		t.Fatalf("after plan.start_build: status=%s ver=%d", d.Status, d.Version)
	}

	// Idempotent repeat empty nodeID while building
	if err := d.MarkBuilding("", now.Add(3*time.Minute)); err != nil {
		t.Fatalf("idempotent MarkBuilding empty nodeID: %v", err)
	}
	if d.Version != 2 {
		t.Fatalf("Version = %d, want 2 on idempotent empty MarkBuilding", d.Version)
	}

	// Multi-node starts record StartedNodeIDs deduplicated and sorted
	if err := d.MarkBuilding("node-b", now.Add(4*time.Minute)); err != nil {
		t.Fatalf("MarkBuilding node-b: %v", err)
	}
	if err := d.MarkBuilding("node-a", now.Add(5*time.Minute)); err != nil {
		t.Fatalf("MarkBuilding node-a: %v", err)
	}
	if err := d.MarkBuilding("node-a", now.Add(6*time.Minute)); err != nil {
		t.Fatalf("idempotent MarkBuilding node-a: %v", err)
	}
	if !slices.Equal(d.StartedNodeIDs, []string{"node-a", "node-b"}) {
		t.Fatalf("StartedNodeIDs = %v, want [node-a node-b]", d.StartedNodeIDs)
	}
	if d.Version != 4 {
		t.Fatalf("Version = %d, want 4", d.Version)
	}
}

// @bdd-scenario:PAH_UC5_1
func TestPlanDelegation_RecordNodeCompleted_MultiNodeDelivery(t *testing.T) {
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	d := newTestDelegation(t, []string{"node-1", "node-2", "node-3"}, now)

	// Invalid node rejections
	_, err := d.RecordNodeCompleted("", now.Add(time.Minute))
	assertRuleViolation(t, err, "NODE_ID_REQUIRED")
	_, err = d.RecordNodeCompleted("node-unknown", now.Add(time.Minute))
	assertRuleViolation(t, err, "NODE_NOT_IN_DELEGATION")

	// First node completion from delegated advances to building, not yet delivered
	delivered, err := d.RecordNodeCompleted("node-2", now.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("RecordNodeCompleted node-2: %v", err)
	}
	if delivered || d.Status != plan.DelegationStatusBuilding {
		t.Fatalf("after 1/3: delivered=%v status=%s, want false/building", delivered, d.Status)
	}

	// Duplicate submission for node-2 stays building and idempotent
	delivered, err = d.RecordNodeCompleted("node-2", now.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("duplicate RecordNodeCompleted node-2: %v", err)
	}
	if delivered || d.Status != plan.DelegationStatusBuilding {
		t.Fatalf("after dup node-2: delivered=%v status=%s", delivered, d.Status)
	}

	// Second node completion still remains building
	delivered, err = d.RecordNodeCompleted("node-1", now.Add(4*time.Minute))
	if err != nil {
		t.Fatalf("RecordNodeCompleted node-1: %v", err)
	}
	if delivered || d.Status != plan.DelegationStatusBuilding {
		t.Fatalf("after 2/3: delivered=%v status=%s, want false/building", delivered, d.Status)
	}

	// Final node completion advances to delivered
	delivered, err = d.RecordNodeCompleted("node-3", now.Add(5*time.Minute))
	if err != nil {
		t.Fatalf("RecordNodeCompleted node-3: %v", err)
	}
	if !delivered || d.Status != plan.DelegationStatusDelivered {
		t.Fatalf("after 3/3: delivered=%v status=%s, want true/delivered", delivered, d.Status)
	}
	if !slices.Equal(d.CompletedNodeIDs, []string{"node-1", "node-2", "node-3"}) {
		t.Fatalf("CompletedNodeIDs = %v", d.CompletedNodeIDs)
	}
}

// @bdd-scenario:PAH_UC5_2
// @bdd-scenario:PAH_UC2_3
func TestPlanDelegation_MarkStaleAndRefreshSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 28, 11, 0, 0, 0, time.UTC)
	d := newTestDelegation(t, []string{"node-1", "node-2"}, now)

	// Cannot refresh snapshot while delegated; all fields must remain untouched
	assertRuleViolation(t, d.RefreshSnapshot([]string{"node-9"}, now.Add(30*time.Second)), "INVALID_DELEGATION_TRANSITION")
	if d.Status != plan.DelegationStatusDelegated || d.SnapshotVersion != 1 || d.Version != 1 {
		t.Fatalf("delegated mutated on rejected RefreshSnapshot: status=%s snap=%d ver=%d", d.Status, d.SnapshotVersion, d.Version)
	}
	if !slices.Equal(d.AppliedNodeIDs, []string{"node-1", "node-2"}) || len(d.StartedNodeIDs) != 0 || len(d.CompletedNodeIDs) != 0 {
		t.Fatalf("delegated node slices mutated on rejected RefreshSnapshot: applied=%v started=%v completed=%v", d.AppliedNodeIDs, d.StartedNodeIDs, d.CompletedNodeIDs)
	}

	// Start building & complete node-1
	if err := d.MarkBuilding("node-1", now.Add(time.Minute)); err != nil {
		t.Fatalf("MarkBuilding: %v", err)
	}
	if _, err := d.RecordNodeCompleted("node-1", now.Add(2*time.Minute)); err != nil {
		t.Fatalf("RecordNodeCompleted: %v", err)
	}

	// Cannot refresh snapshot while building
	assertRuleViolation(t, d.RefreshSnapshot([]string{"node-3"}, now.Add(3*time.Minute)), "INVALID_DELEGATION_TRANSITION")

	// MarkStale on building transitions to stale
	if err := d.MarkStale(now.Add(4 * time.Minute)); err != nil {
		t.Fatalf("MarkStale: %v", err)
	}
	if d.Status != plan.DelegationStatusStale {
		t.Fatalf("Status = %s, want stale", d.Status)
	}
	verAfterStale := d.Version

	// Idempotent MarkStale on already stale keeps state/version unchanged
	if err := d.MarkStale(now.Add(5 * time.Minute)); err != nil {
		t.Fatalf("idempotent MarkStale: %v", err)
	}
	if d.Version != verAfterStale {
		t.Fatalf("Version = %d, want %d on idempotent MarkStale", d.Version, verAfterStale)
	}

	// Stale delegation cannot start build or record completion until refreshed
	assertRuleViolation(t, d.MarkBuilding("node-2", now.Add(6*time.Minute)), "DELEGATION_STALE")
	_, err := d.RecordNodeCompleted("node-2", now.Add(6*time.Minute))
	assertRuleViolation(t, err, "DELEGATION_STALE")

	// RefreshSnapshot with empty nodes fails
	assertRuleViolation(t, d.RefreshSnapshot(nil, now.Add(7*time.Minute)), "APPLIED_NODE_IDS_REQUIRED")

	// RefreshSnapshot succeeds: increments SnapshotVersion, resets Started/CompletedNodeIDs, returns to delegated
	if err := d.RefreshSnapshot([]string{"node-3", "node-1", "node-3"}, now.Add(8*time.Minute)); err != nil {
		t.Fatalf("RefreshSnapshot: %v", err)
	}
	if d.Status != plan.DelegationStatusDelegated {
		t.Fatalf("Status = %s, want delegated", d.Status)
	}
	if d.SnapshotVersion != 2 {
		t.Fatalf("SnapshotVersion = %d, want 2", d.SnapshotVersion)
	}
	if !slices.Equal(d.AppliedNodeIDs, []string{"node-1", "node-3"}) {
		t.Fatalf("AppliedNodeIDs = %v, want [node-1 node-3]", d.AppliedNodeIDs)
	}
	if len(d.StartedNodeIDs) != 0 || len(d.CompletedNodeIDs) != 0 {
		t.Fatalf("expected old progress cleared, got started=%v completed=%v", d.StartedNodeIDs, d.CompletedNodeIDs)
	}

	// Delegated after refresh also rejects RefreshSnapshot without mutating any fields
	verBeforeRejected := d.Version
	updatedBeforeRejected := d.UpdatedAt
	assertRuleViolation(t, d.RefreshSnapshot([]string{"node-4"}, now.Add(9*time.Minute)), "INVALID_DELEGATION_TRANSITION")
	if d.Status != plan.DelegationStatusDelegated || d.SnapshotVersion != 2 || d.Version != verBeforeRejected || !d.UpdatedAt.Equal(updatedBeforeRejected) {
		t.Fatalf("delegated mutated after rejected refresh: status=%s snap=%d ver=%d updated=%v", d.Status, d.SnapshotVersion, d.Version, d.UpdatedAt)
	}
	if !slices.Equal(d.AppliedNodeIDs, []string{"node-1", "node-3"}) || len(d.StartedNodeIDs) != 0 || len(d.CompletedNodeIDs) != 0 {
		t.Fatalf("delegated node slices mutated after rejected refresh: applied=%v started=%v completed=%v", d.AppliedNodeIDs, d.StartedNodeIDs, d.CompletedNodeIDs)
	}
}

// @bdd-scenario:PAH_UC2_4
func TestPlanDelegation_TerminalImmutabilityAndRevoke(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	// 1. Delivered terminal locks all transitions
	deliveredDel := newTestDelegation(t, []string{"node-1"}, now)
	becameDelivered, err := deliveredDel.RecordNodeCompleted("node-1", now.Add(time.Minute))
	if err != nil || !becameDelivered {
		t.Fatalf("RecordNodeCompleted = (%v, %v), want (true, nil)", becameDelivered, err)
	}
	verDelivered := deliveredDel.Version

	assertRuleViolation(t, deliveredDel.MarkBuilding("node-1", now.Add(2*time.Minute)), "DELEGATION_TERMINAL")
	_, err = deliveredDel.RecordNodeCompleted("node-1", now.Add(2*time.Minute))
	assertRuleViolation(t, err, "DELEGATION_TERMINAL")
	assertRuleViolation(t, deliveredDel.MarkStale(now.Add(2*time.Minute)), "DELEGATION_TERMINAL")
	assertRuleViolation(t, deliveredDel.RefreshSnapshot([]string{"node-2"}, now.Add(2*time.Minute)), "DELEGATION_TERMINAL")
	assertRuleViolation(t, deliveredDel.Revoke(now.Add(2*time.Minute)), "DELEGATION_TERMINAL")
	if deliveredDel.Status != plan.DelegationStatusDelivered || deliveredDel.Version != verDelivered {
		t.Fatalf("delivered delegation mutated: status=%s ver=%d", deliveredDel.Status, deliveredDel.Version)
	}

	// 2. Non-terminal (delegated/building/stale) can revoke, then terminal locks all transitions
	for _, startStatus := range []plan.DelegationStatus{
		plan.DelegationStatusDelegated,
		plan.DelegationStatusBuilding,
		plan.DelegationStatusStale,
	} {
		d := plan.RehydratePlanDelegation(plan.RehydratePlanDelegationParams{
			ID:              "del-" + string(startStatus),
			PlanID:          "plan-001",
			BUID:            "bu-alpha",
			OwnerUserID:     "usr-builder-1",
			Status:          startStatus,
			SnapshotVersion: 1,
			AppliedNodeIDs:  []string{"node-1"},
			Version:         2,
			DelegatedAt:     now,
			UpdatedAt:       now,
		})
		if err := d.Revoke(now.Add(time.Minute)); err != nil {
			t.Fatalf("Revoke from %s: %v", startStatus, err)
		}
		if d.Status != plan.DelegationStatusRevoked || d.Version != 3 {
			t.Fatalf("after Revoke from %s: status=%s ver=%d", startStatus, d.Status, d.Version)
		}
		assertRuleViolation(t, d.MarkBuilding("node-1", now.Add(2*time.Minute)), "DELEGATION_TERMINAL")
		_, err := d.RecordNodeCompleted("node-1", now.Add(2*time.Minute))
		assertRuleViolation(t, err, "DELEGATION_TERMINAL")
		assertRuleViolation(t, d.MarkStale(now.Add(2*time.Minute)), "DELEGATION_TERMINAL")
		assertRuleViolation(t, d.RefreshSnapshot([]string{"node-2"}, now.Add(2*time.Minute)), "DELEGATION_TERMINAL")
		assertRuleViolation(t, d.Revoke(now.Add(2*time.Minute)), "DELEGATION_TERMINAL")
	}
}

func TestRehydratePlanDelegation_AndHasAppliedNode(t *testing.T) {
	now := time.Date(2026, 12, 28, 13, 0, 0, 0, time.UTC)
	d := plan.RehydratePlanDelegation(plan.RehydratePlanDelegationParams{
		ID:               "del-rehydrate",
		PlanID:           "plan-001",
		BUID:             "bu-alpha",
		OwnerUserID:      "usr-builder-1",
		Status:           plan.DelegationStatusBuilding,
		SnapshotVersion:  2,
		AppliedNodeIDs:   []string{"node-b", "node-a", "node-a"},
		StartedNodeIDs:   nil,
		CompletedNodeIDs: []string{"node-b"},
		Version:          5,
		SyncError:        "optimistic lock conflict",
		DelegatedAt:      now,
		UpdatedAt:        now.Add(time.Minute),
	})
	if !slices.Equal(d.AppliedNodeIDs, []string{"node-a", "node-b"}) {
		t.Fatalf("AppliedNodeIDs = %v, want [node-a node-b]", d.AppliedNodeIDs)
	}
	if d.StartedNodeIDs == nil || len(d.StartedNodeIDs) != 0 {
		t.Fatalf("StartedNodeIDs = %v, want non-nil empty slice", d.StartedNodeIDs)
	}
	if !d.HasAppliedNode(" node-a ") || d.HasAppliedNode("") || d.HasAppliedNode("node-c") {
		t.Fatalf("HasAppliedNode assertions failed for %v", d.AppliedNodeIDs)
	}
	if d.SyncError != "optimistic lock conflict" || d.Version != 5 || d.SnapshotVersion != 2 {
		t.Fatalf("unexpected rehydrated metadata: syncErr=%q ver=%d snap=%d", d.SyncError, d.Version, d.SnapshotVersion)
	}
}

// @bdd-scenario:PAH_UC1_1
// @bdd-scenario:PAH_UC1_2
// @bdd-scenario:PAH_UC1_3
// @bdd-scenario:PAH_UC1_4
// @bdd-scenario:PAH_UC1_5
func TestEvaluateEligibility_AllRulesAndGateStates(t *testing.T) {
	cases := []struct {
		name         string
		input        plan.EligibilityInput
		wantEligible bool
		wantReasons  []plan.EligibilityReason
	}{
		{
			name: "eligible with canonical active gates",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      []gate.State{gate.StateActive},
				Roles:           []identity.Role{identity.RoleBuilder},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: true,
			wantReasons:  []plan.EligibilityReason{},
		},
		{
			name: "non-canonical gate state (approved or unknown) rejected as gate_not_passed",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      []gate.State{gate.StateActive, gate.State("approved")},
				Roles:           []identity.Role{identity.RoleBuilder},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonGateNotPassed},
		},
		{
			name: "eligible with zero gates (low risk applied plan)",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      nil,
				Roles:           []identity.Role{identity.RoleSeller},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: true,
			wantReasons:  []plan.EligibilityReason{},
		},
		{
			name: "plan clarifying not applied",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusClarifying,
				GateStates:      []gate.State{gate.StateActive},
				Roles:           []identity.Role{identity.RoleOperations},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonPlanNotApplied},
		},
		{
			name: "plan ready not applied",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusReady,
				Roles:           []identity.Role{identity.RoleBUOwner},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonPlanNotApplied},
		},
		{
			name: "gate pending",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      []gate.State{gate.StateActive, gate.StatePending},
				Roles:           []identity.Role{identity.RoleBuilder},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonGatePending},
		},
		{
			name: "gate rejected",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      []gate.State{gate.StateActive, gate.StateRejected},
				Roles:           []identity.Role{identity.RoleBuilder},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonGateNotPassed},
		},
		{
			name: "gate expired",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      []gate.State{gate.StateExpired},
				Roles:           []identity.Role{identity.RoleBuilder},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonGateNotPassed},
		},
		{
			name: "gate stale",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      []gate.State{gate.StateStale},
				Roles:           []identity.Role{identity.RoleBuilder},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonGateNotPassed},
		},
		{
			name: "gate superseded",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      []gate.State{gate.StateSuperseded},
				Roles:           []identity.Role{identity.RoleBuilder},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonGateNotPassed},
		},
		{
			name: "both pending and rejected gates emit both reasons deduplicated",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      []gate.State{gate.StatePending, gate.StatePending, gate.StateRejected, gate.StateExpired},
				Roles:           []identity.Role{identity.RoleBuilder},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonGatePending, plan.ReasonGateNotPassed},
		},
		{
			name: "platform_admin forbidden even when holding builder role",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      []gate.State{gate.StateActive},
				Roles:           []identity.Role{identity.RolePlatformAdmin, identity.RoleBuilder},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonRoleForbidden},
		},
		{
			name: "auditor forbidden",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      []gate.State{gate.StateActive},
				Roles:           []identity.Role{identity.RoleAuditor},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonRoleForbidden},
		},
		{
			name: "empty or agent-only roles forbidden",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      []gate.State{gate.StateActive},
				Roles:           []identity.Role{identity.RoleAgent},
				HasAgentProfile: true,
				HasActivePAT:    true,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonRoleForbidden},
		},
		{
			name: "missing agent profile and active PAT",
			input: plan.EligibilityInput{
				PlanStatus:      plan.StatusApplied,
				GateStates:      []gate.State{gate.StateActive},
				Roles:           []identity.Role{identity.RoleBuilder},
				HasAgentProfile: false,
				HasActivePAT:    false,
			},
			wantEligible: false,
			wantReasons:  []plan.EligibilityReason{plan.ReasonNoAgentProfile, plan.ReasonNoActivePAT},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := plan.EvaluateEligibility(tc.input)
			if res.Eligible != tc.wantEligible {
				t.Fatalf("Eligible = %v, want %v (reasons=%v)", res.Eligible, tc.wantEligible, res.Reasons)
			}
			if !slices.Equal(res.Reasons, tc.wantReasons) {
				t.Fatalf("Reasons = %v, want %v", res.Reasons, tc.wantReasons)
			}
		})
	}
}
