package agentbridge_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

func TestEventBackedTaskRunStore_LifecycleAndGuards(t *testing.T) {
	ctx := context.Background()
	es := &memEventStore{}
	store := appagent.NewEventBackedTaskRunStore(es, idgen.UUIDv4())
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)

	if _, found, err := store.FindStartedTaskRun(ctx, "tr-missing"); err != nil || found {
		t.Fatalf("FindStartedTaskRun(missing) = found:%v err:%v, want false/nil", found, err)
	}
	if _, err := store.LoadTaskRunAtVersion(ctx, "bu-alpha", "tr-missing", 1); errorsx.CodeOf(err) != errorsx.CodeNotFound {
		t.Fatalf("LoadTaskRunAtVersion(missing) code = %v, want NotFound", errorsx.CodeOf(err))
	}

	actor, err := identity.NewActor("tok-agent-1", identity.RoleAgent, identity.ViaMCP, "usr-builder-1")
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}
	payloadObj := appagent.TaskRunPayloadV1{
		TaskRunID:       "tr-unit-1",
		BUID:            "bu-alpha",
		NodeID:          "node-spec-1",
		NodeVersion:     2,
		Gate2DecisionID: "gate-g2-1",
		OwnerUserID:     "usr-builder-1",
		ActorUserID:     "tok-agent-1",
		LeaseExpiresAt:  now.Add(time.Hour),
		StartedAt:       now,
	}
	rawStart, _ := json.Marshal(payloadObj)
	ver1, err := store.AppendStarted(ctx, portsagent.TaskRunStartInput{
		EventID:       "evt-start-1",
		CorrelationID: "corr-1",
		Actor:         actor,
		Snapshot: portsagent.TaskRunSnapshot{
			TaskRunID:       payloadObj.TaskRunID,
			BUID:            payloadObj.BUID,
			NodeID:          payloadObj.NodeID,
			NodeVersion:     payloadObj.NodeVersion,
			Gate2DecisionID: payloadObj.Gate2DecisionID,
			OwnerUserID:     payloadObj.OwnerUserID,
			ActorUserID:     payloadObj.ActorUserID,
			LeaseExpiresAt:  payloadObj.LeaseExpiresAt,
			StartedAt:       payloadObj.StartedAt,
		},
		RawPayload: rawStart,
	})
	if err != nil || ver1 != 1 {
		t.Fatalf("AppendStarted = ver:%d err:%v, want ver=1 nil", ver1, err)
	}

	snap, found, err := store.FindStartedTaskRun(ctx, "tr-unit-1")
	if err != nil || !found {
		t.Fatalf("FindStartedTaskRun = found:%v err:%v", found, err)
	}
	if snap.CurrentVersion != 1 || snap.NodeID != "node-spec-1" || snap.Gate2DecisionID != "gate-g2-1" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	if _, err := store.LoadTaskRunAtVersion(ctx, "bu-beta", "tr-unit-1", 1); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("LoadTaskRunAtVersion(wrong BU) code = %v, want Forbidden", errorsx.CodeOf(err))
	}
	if _, err := store.LoadTaskRunAtVersion(ctx, "bu-alpha", "tr-unit-1", 2); errorsx.CodeOf(err) != errorsx.CodeConflict {
		t.Fatalf("LoadTaskRunAtVersion(stale version) code = %v, want Conflict", errorsx.CodeOf(err))
	}

	ver2, err := store.AppendEvidence(ctx, portsagent.TaskRunEvidenceInput{
		EventID:         "evt-ev-1",
		BUID:            "bu-alpha",
		TaskRunID:       "tr-unit-1",
		ExpectedVersion: 1,
		OccurredAt:      now.Add(5 * time.Minute),
		Actor:           actor,
		CorrelationID:   "corr-2",
		RawPayload:      []byte(`{"commit_sha":"` + strings.Repeat("a", 40) + `"}`),
	})
	if err != nil || ver2 != 2 {
		t.Fatalf("AppendEvidence = ver:%d err:%v, want ver=2 nil", ver2, err)
	}

	// Conflicting expected version returns CodeConflict.
	if _, err := store.AppendEvidence(ctx, portsagent.TaskRunEvidenceInput{
		EventID:         "evt-ev-conflict",
		BUID:            "bu-alpha",
		TaskRunID:       "tr-unit-1",
		ExpectedVersion: 1,
		OccurredAt:      now.Add(6 * time.Minute),
		Actor:           actor,
		RawPayload:      []byte(`{}`),
	}); errorsx.CodeOf(err) != errorsx.CodeConflict {
		t.Fatalf("AppendEvidence(stale) code = %v, want Conflict", errorsx.CodeOf(err))
	}
}

type stubCustomTaskRunStore struct {
	runs          map[string]portsagent.TaskRunSnapshot
	startCalls    int
	evidenceCalls int
	loadCalls     int
}

func (s *stubCustomTaskRunStore) FindStartedTaskRun(_ context.Context, taskRunID string) (portsagent.TaskRunSnapshot, bool, error) {
	snap, ok := s.runs[taskRunID]
	return snap, ok, nil
}

func (s *stubCustomTaskRunStore) LoadTaskRunAtVersion(_ context.Context, buID, taskRunID string, expectedVersion int64) (portsagent.TaskRunSnapshot, error) {
	s.loadCalls++
	snap, ok := s.runs[taskRunID]
	if !ok {
		return portsagent.TaskRunSnapshot{}, errorsx.New(errorsx.CodeNotFound, "task_run not found")
	}
	if snap.BUID != buID {
		return portsagent.TaskRunSnapshot{}, errorsx.New(errorsx.CodeForbidden, "wrong BU")
	}
	if snap.CurrentVersion != expectedVersion {
		return portsagent.TaskRunSnapshot{}, errorsx.New(errorsx.CodeConflict, "version mismatch")
	}
	return snap, nil
}

func (s *stubCustomTaskRunStore) AppendStarted(_ context.Context, in portsagent.TaskRunStartInput) (int64, error) {
	s.startCalls++
	snap := in.Snapshot
	snap.CurrentVersion = 1
	s.runs[snap.TaskRunID] = snap
	return 1, nil
}

func (s *stubCustomTaskRunStore) AppendEvidence(_ context.Context, in portsagent.TaskRunEvidenceInput) (int64, error) {
	s.evidenceCalls++
	snap := s.runs[in.TaskRunID]
	snap.CurrentVersion = in.ExpectedVersion + 1
	s.runs[in.TaskRunID] = snap
	return snap.CurrentVersion, nil
}

func TestTaskRunStoreSeam_SwapsStorageWithoutModifyingMCPWriteFlow(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 5, 1, 14, 0, 0, 0, time.UTC)

	es := &memEventStore{}
	decRepo := &memDecisionRepo{
		bus: map[string]auditstore.BusinessUnitView{
			"bu-alpha": {BUID: "bu-alpha", Name: "Alpha", VisibilityGroup: "grp-alpha"},
		},
		nodes: map[string]auditstore.DecisionNodeView{
			"bu-alpha:node-spec-seam": {
				NodeID:           "node-spec-seam",
				BUID:             "bu-alpha",
				NodeType:         decision.NodeSpec,
				LifecycleState:   decision.StateActive,
				RiskTier:         decision.RiskLow,
				AggregateVersion: 1,
				Title:            "Seam Spec",
				Summary:          "Test TaskRunStore seam",
				OwnerUserID:      "usr-builder-seam",
				VisibilityGroup:  "grp-alpha",
			},
		},
		edges: make(map[decision.EdgeID]decision.ImpactEdge),
	}
	gateRepo := &memGateRepo{
		gates: map[gate.GateDecisionID]auditstore.GateDecisionView{
			"gate-2-seam": {
				GateDecisionID:         "gate-2-seam",
				BUID:                   "bu-alpha",
				GateID:                 gate.Gate2,
				State:                  gate.StateActive,
				TargetAggregateType:    decision.AggregateTypeDecisionNode,
				TargetAggregateID:      "node-spec-seam",
				TargetAggregateVersion: 1,
				ExpiresAt:              now.Add(24 * time.Hour),
			},
			"gate-tca-seam": {
				GateDecisionID:         "gate-tca-seam",
				BUID:                   "bu-alpha",
				GateID:                 gate.GateTCA,
				State:                  gate.StateActive,
				TargetAggregateType:    decision.AggregateTypeDecisionNode,
				TargetAggregateID:      "node-spec-seam",
				TargetAggregateVersion: 1,
				Bindings: map[string]any{
					"oracle_surface": "sha256:" + strings.Repeat("b", 64),
					"gate2_approval": "gate-2-seam",
				},
				ExpiresAt: now.Add(24 * time.Hour),
			},
		},
	}
	matrix := gate.PolicyMatrix{
		Rules: map[gate.GateID]gate.PolicyRule{
			gate.Gate3: {
				GateID:               gate.Gate3,
				RequiredRoles:        []identity.Role{identity.RoleOperations, identity.RoleBUOwner},
				RequiredBindings:     []string{"oracle_surface"},
				MinApprovers:         1,
				ForbidAuthorApproval: true,
				Expiry:               24 * time.Hour,
			},
		},
	}
	decSvc := appdecision.NewService(memTxManager{}, es, decRepo, idgen.UUIDv4(), idgen.UUIDv4())
	gateSvc := appgate.NewService(memTxManager{}, es, gateRepo, decRepo, nil, matrix, idgen.UUIDv4(), idgen.UUIDv4()).
		WithNow(func() time.Time { return now })

	customStore := &stubCustomTaskRunStore{runs: make(map[string]portsagent.TaskRunSnapshot)}
	svc := appagent.NewService(
		&memProfileStore{profiles: make(map[string]agent.Profile)},
		stubRenderer{},
		memTxManager{},
		es,
		&memIdemStore{recs: make(map[auditstore.IdempotencyKey]auditstore.IdempotencyRecord)},
		decRepo,
		gateRepo,
		decSvc,
		gateSvc,
		idgen.UUIDv4(),
		"http://localhost/mcp",
	).WithNow(func() time.Time { return now }).WithTaskRunStore(customStore)

	principal := identity.Principal{
		UserID:      "tok-seam-1",
		TokenID:     "tok-seam-1",
		IsAgent:     true,
		OwnerUserID: "usr-builder-seam",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha"},
		Scopes:      []string{"mcp:read", "mcp:write"},
		Via:         identity.ViaMCP,
	}

	tr, err := svc.GoalStart(ctx, principal, appagent.GoalStartCommand{
		BUID:           "bu-alpha",
		PlanLink:       "bu://bu-alpha/nodes/node-spec-seam",
		OwnerUserID:    "usr-builder-seam",
		IfMatch:        `"1"`,
		IdempotencyKey: uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("GoalStart: %v", err)
	}
	if customStore.startCalls != 1 {
		t.Fatalf("customStore.startCalls = %d, want 1", customStore.startCalls)
	}

	evRes, err := svc.TaskRunSubmitEvidence(ctx, principal, appagent.SubmitEvidenceCommand{
		BUID:                "bu-alpha",
		TaskRunID:           tr.TaskRunID,
		OwnerUserID:         "usr-builder-seam",
		IfMatch:             `"1"`,
		IdempotencyKey:      uuid.NewString(),
		CommitSHA:           strings.Repeat("c", 40),
		PRRef:               "pr-101",
		OracleSurfaceDigest: "sha256:" + strings.Repeat("b", 64),
	})
	if err != nil {
		t.Fatalf("TaskRunSubmitEvidence: %v", err)
	}
	if customStore.evidenceCalls != 1 || evRes.TaskRunVersion != 2 {
		t.Fatalf("evidenceCalls=%d version=%d, want 1 and 2", customStore.evidenceCalls, evRes.TaskRunVersion)
	}

	_, err = svc.GateRequestApproval(ctx, principal, appagent.GateRequestApprovalCommand{
		BUID:                   "bu-alpha",
		TargetGate:             string(gate.Gate3),
		TargetAggregateType:    "task_run",
		TargetAggregateID:      tr.TaskRunID,
		TargetAggregateVersion: 2,
		OwnerUserID:            "usr-builder-seam",
		IfMatch:                `"0"`,
		IdempotencyKey:         uuid.NewString(),
		Bindings: map[string]string{
			"oracle_surface": "sha256:" + strings.Repeat("b", 64),
		},
	})
	if err != nil {
		t.Fatalf("GateRequestApproval: %v", err)
	}
	if customStore.loadCalls < 1 {
		t.Fatalf("customStore.loadCalls = %d, want >= 1", customStore.loadCalls)
	}
	if len(es.events) != 1 {
		t.Fatalf("expected only Gate1/Gate3 open event in memEventStore (0 task_run events in es), got %d events", len(es.events))
	}
}
