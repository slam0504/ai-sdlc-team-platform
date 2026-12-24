package gate

import (
	"context"
	"testing"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	portsgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/gate"
)

type customTaskRunResolver struct {
	openCalled    bool
	excludeCalled bool
	driftCalled   bool
	drifted       bool
	authorID      string
}

func (r *customTaskRunResolver) SupportsTargetType(targetType string) bool {
	return targetType == "task_run"
}

func (r *customTaskRunResolver) ValidateAndResolveOpen(_ context.Context, in portsgate.OpenTargetInput) (portsgate.TargetResolution, error) {
	r.openCalled = true
	return portsgate.TargetResolution{AuthorUserID: r.authorID}, nil
}

func (r *customTaskRunResolver) ResolveExcludedAuthors(_ context.Context, _, _, _ string, _ int64, storedAuthorID string) ([]string, error) {
	r.excludeCalled = true
	if storedAuthorID == "" {
		return []string{r.authorID}, nil
	}
	return []string{storedAuthorID}, nil
}

func (r *customTaskRunResolver) CheckDrift(_ context.Context, _ string, _ *gate.GateDecision) (portsgate.DriftCheckResult, error) {
	r.driftCalled = true
	if r.drifted {
		return portsgate.DriftCheckResult{Drifted: true, Reason: "task_run state drifted in custom resolver"}, nil
	}
	return portsgate.DriftCheckResult{}, nil
}

type mapGateRepo struct {
	views map[gate.GateDecisionID]auditstore.GateDecisionView
}

func (r *mapGateRepo) LockTargetForDecision(context.Context, string, string) error { return nil }
func (r *mapGateRepo) UpsertGate(_ context.Context, gd auditstore.GateDecisionView) error {
	r.views[gd.GateDecisionID] = gd
	return nil
}
func (r *mapGateRepo) GetGate(_ context.Context, _ string, id gate.GateDecisionID) (auditstore.GateDecisionView, error) {
	v, ok := r.views[id]
	if !ok {
		return auditstore.GateDecisionView{}, auditstore.ErrNotFound
	}
	return v, nil
}
func (r *mapGateRepo) ListGates(context.Context, string) ([]auditstore.GateDecisionView, error) {
	return nil, nil
}
func (r *mapGateRepo) FindLatestActiveGate(context.Context, string, string, gate.GateID) (auditstore.GateDecisionView, bool, error) {
	return auditstore.GateDecisionView{}, false, nil
}
func (r *mapGateRepo) ListGatesForTarget(context.Context, string, string) ([]auditstore.GateDecisionView, error) {
	return nil, nil
}

func TestTargetResolverSeam_SwapsTargetHandlingWithoutCoreChanges(t *testing.T) {
	fixedNow := time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)
	es := &stubEventStore{}
	gateRepo := &mapGateRepo{views: make(map[gate.GateDecisionID]auditstore.GateDecisionView)}
	matrix := gate.PolicyMatrix{
		Rules: map[gate.GateID]gate.PolicyRule{
			gate.Gate3: {
				GateID:               gate.Gate3,
				RequiredRoles:        []identity.Role{identity.RoleOperations, identity.RoleBUOwner},
				RequiredBindings:     []string{"taskrun_snapshot"},
				MinApprovers:         1,
				ForbidAuthorApproval: true,
				Expiry:               24 * time.Hour,
			},
		},
	}

	resolver := &customTaskRunResolver{authorID: "usr-taskrun-author"}
	svc := NewService(stubTxManager{}, es, gateRepo, nil, nil, matrix, idgen.UUIDv4(), idgen.UUIDv4()).
		WithNow(func() time.Time { return fixedNow }).
		WithTargetResolver(resolver)

	openerActor, _ := identity.NewActor("usr-builder-1", identity.RoleBuilder, identity.ViaWeb, "")
	openerPrincipal := identity.Principal{
		UserID: "usr-builder-1",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
	}

	opened, err := svc.OpenGateTx(context.Background(), OpenGateCommand{
		BUID:                   "bu-alpha",
		ExpectedVersion:        0,
		GateID:                 string(gate.Gate3),
		TargetAggregateType:    "task_run",
		TargetAggregateID:      "tr-custom-1",
		TargetAggregateVersion: 1,
		Bindings: []gate.BindingEntry{
			{Key: "taskrun_snapshot", Kind: gate.BindingKindString, StringValue: "sha256:tr1"},
		},
		Actor:     openerActor,
		Principal: openerPrincipal,
	})
	if err != nil {
		t.Fatalf("OpenGateTx with custom TargetResolver failed: %v", err)
	}
	if !resolver.openCalled {
		t.Fatalf("expected custom TargetResolver.ValidateAndResolveOpen to be called")
	}
	if opened.AuthorUserID != "usr-taskrun-author" {
		t.Fatalf("opened.AuthorUserID = %q, want usr-taskrun-author", opened.AuthorUserID)
	}

	// Custom resolver reports drift -> DecideGateTx transitions gate to expired without changing core flow.
	resolver.drifted = true
	approverPrincipal := identity.Principal{
		UserID:      "usr-ops-1",
		Roles:       []identity.Role{identity.RoleOperations},
		BUIDs:       []string{"bu-alpha"},
		MFAVerified: true,
	}
	decided, err := svc.DecideGateTx(context.Background(), DecideGateCommand{
		BUID:            "bu-alpha",
		GateDecisionID:  opened.GateDecisionID,
		ExpectedVersion: opened.AggregateVersion,
		Decision:        "approve",
		ApproverRole:    string(identity.RoleOperations),
		MFAVerified:     true,
		Principal:       approverPrincipal,
	})
	if err != nil {
		t.Fatalf("DecideGateTx with custom TargetResolver failed: %v", err)
	}
	if !resolver.excludeCalled || !resolver.driftCalled {
		t.Fatalf("expected ResolveExcludedAuthors (%v) and CheckDrift (%v) to be called", resolver.excludeCalled, resolver.driftCalled)
	}
	if !decided.Drifted || decided.View.State != gate.StateExpired {
		t.Fatalf("expected drifted expired gate, got drifted=%v state=%s", decided.Drifted, decided.View.State)
	}
}
