package gate

import (
	"context"
	"testing"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestOpenGateTx_AuthorResolutionCapsAtTargetNodeVersion(t *testing.T) {
	ctx := context.Background()
	authorV1, err := identity.NewActor("usr-author-v1", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("authorV1: %v", err)
	}
	authorV2, err := identity.NewActor("usr-concurrent-reviser-v2", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("authorV2: %v", err)
	}
	opener, err := identity.NewActor("usr-ops-opener", identity.RoleOperations, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("opener: %v", err)
	}

	es := testutil.NewMemEventStore()
	es.SeedEvents(
		auditstore.EventEnvelope{
			AggregateType:    decision.AggregateTypeDecisionNode,
			AggregateID:      "node-cap-1",
			AggregateVersion: 1,
			EventType:        "DecisionNodeProposed",
			Actor:            authorV1,
		},
		auditstore.EventEnvelope{
			AggregateType:    decision.AggregateTypeDecisionNode,
			AggregateID:      "node-cap-1",
			AggregateVersion: 2,
			EventType:        "DecisionNodeRevised",
			Actor:            authorV2,
		},
	)
	decRepo := testutil.NewMemDecisionRepo()
	_ = decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID:           "node-cap-1",
		BUID:             "bu-alpha",
		AggregateVersion: 1,
		OwnerUserID:      "usr-author-v1",
		UpdatedAt:        time.Now().UTC(),
	})
	gateRepo := testutil.NewMemGateRepo()
	matrix := gate.PolicyMatrix{
		Rules: map[gate.GateID]gate.PolicyRule{
			gate.Gate1: {
				GateID:               gate.Gate1,
				RequiredRoles:        []identity.Role{identity.RoleBuilder, identity.RoleBUOwner},
				RequiredBindings:     []string{"spec_manifest", "base_commit"},
				MinApprovers:         1,
				ForbidAuthorApproval: true,
				Expiry:               24 * time.Hour,
			},
		},
	}

	svc := NewService(testutil.NewMemTxManager(es, gateRepo, decRepo), es, gateRepo, decRepo, nil, matrix, idgen.UUIDv4(), idgen.UUIDv4())
	view, err := svc.OpenGateTx(ctx, OpenGateCommand{
		BUID:                   "bu-alpha",
		ExpectedVersion:        0,
		GateID:                 "Gate1",
		TargetAggregateType:    decision.AggregateTypeDecisionNode,
		TargetAggregateID:      "node-cap-1",
		TargetAggregateVersion: 1,
		Bindings: []gate.BindingEntry{
			{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: "sha256:s1"},
			{Key: "base_commit", Kind: gate.BindingKindString, StringValue: "abc123"},
		},
		Actor: opener,
	})
	if err != nil {
		t.Fatalf("OpenGateTx failed: %v", err)
	}
	if view.AuthorUserID != "usr-author-v1" {
		t.Fatalf("view.AuthorUserID = %q, want usr-author-v1 (must ignore v2 event > node.AggregateVersion=1)", view.AuthorUserID)
	}
}

func TestResolveExcludedAuthors_CollectsProposerAndLastModifierWithAgentOwnerResolution(t *testing.T) {
	ctx := context.Background()
	agentProposer, err := identity.NewActor("tok-agent-a", identity.RoleAgent, identity.ViaMCP, "usr-human-a")
	if err != nil {
		t.Fatalf("agentProposer: %v", err)
	}
	reviserB, err := identity.NewActor("usr-human-b", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("reviserB: %v", err)
	}
	reviserC, err := identity.NewActor("usr-human-c", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("reviserC: %v", err)
	}

	es := testutil.NewMemEventStore()
	es.SeedEvents(
		auditstore.EventEnvelope{
			AggregateType:    decision.AggregateTypeDecisionNode,
			AggregateID:      "node-excl-1",
			AggregateVersion: 1,
			EventType:        "DecisionNodeProposed",
			Actor:            agentProposer,
		},
		auditstore.EventEnvelope{
			AggregateType:    decision.AggregateTypeDecisionNode,
			AggregateID:      "node-excl-1",
			AggregateVersion: 2,
			EventType:        "DecisionNodeRevised",
			Actor:            reviserB,
		},
		auditstore.EventEnvelope{
			AggregateType:    decision.AggregateTypeDecisionNode,
			AggregateID:      "node-excl-1",
			AggregateVersion: 3,
			EventType:        "DecisionNodeRevised",
			Actor:            reviserC,
		},
	)
	decRepo := testutil.NewMemDecisionRepo()
	_ = decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID:           "node-excl-1",
		BUID:             "bu-alpha",
		AggregateVersion: 2,
		OwnerUserID:      "usr-node-owner",
		UpdatedAt:        time.Now().UTC(),
	})
	gateRepo := testutil.NewMemGateRepo()
	svc := NewService(testutil.NewMemTxManager(es, gateRepo, decRepo), es, gateRepo, decRepo, nil, gate.PolicyMatrix{}, idgen.UUIDv4(), idgen.UUIDv4())

	excluded, err := svc.ResolveExcludedAuthors(ctx, "bu-alpha", decision.AggregateTypeDecisionNode, "node-excl-1", 2, "usr-human-b")
	if err != nil {
		t.Fatalf("ResolveExcludedAuthors: %v", err)
	}
	want := map[string]bool{
		"usr-human-a":    false,
		"usr-human-b":    false,
		"usr-node-owner": false,
	}
	for _, id := range excluded {
		if id == "usr-human-c" {
			t.Fatalf("v3 reviser usr-human-c must not be excluded for targetVersion=2, got %v", excluded)
		}
		if id == "tok-agent-a" {
			t.Fatalf("agent token id must be resolved to owner user id, got %v", excluded)
		}
		if _, ok := want[id]; ok {
			want[id] = true
		}
	}
	for k, seen := range want {
		if !seen {
			t.Fatalf("missing expected excluded author %q in %v", k, excluded)
		}
	}
}

func TestOpenGateTx_RoleGrantRejectsEmptyPrincipalUserID(t *testing.T) {
	opener, err := identity.NewActor("usr-ops-opener", identity.RoleOperations, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("opener: %v", err)
	}
	dirStore := testutil.NewMemDirectoryStore(identity.DirectoryUser{
		UserID:          "usr-target-1",
		Email:           "target@example.com",
		DisplayName:     "Target User",
		Roles:           []identity.Role{identity.RoleBuilder},
		BUIDs:           []string{"bu-alpha"},
		RevocationEpoch: 1,
	})
	matrix := gate.PolicyMatrix{
		Rules: map[gate.GateID]gate.PolicyRule{
			gate.GateRoleGrant: {
				GateID:               gate.GateRoleGrant,
				RequiredRoles:        []identity.Role{identity.RoleBUOwner, identity.RolePlatformAdmin},
				RequiredBindings:     []string{"target_principal_id", "requested_role_diff", "requested_bu_scopes", "justification_digest"},
				MinApprovers:         2,
				ForbidAuthorApproval: true,
				Expiry:               24 * time.Hour,
			},
		},
	}
	es := testutil.NewMemEventStore()
	gateRepo := testutil.NewMemGateRepo()
	svc := NewService(testutil.NewMemTxManager(es, gateRepo), es, gateRepo, nil, dirStore, matrix, idgen.UUIDv4(), idgen.UUIDv4())

	for _, tc := range []struct {
		name      string
		principal identity.Principal
	}{
		{
			name:      "zero principal",
			principal: identity.Principal{},
		},
		{
			name: "whitespace user_id principal",
			principal: identity.Principal{
				UserID: "   ",
				Roles:  []identity.Role{identity.RolePlatformAdmin},
				BUIDs:  []string{"bu-alpha"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.OpenGateTx(context.Background(), OpenGateCommand{
				BUID:                   "bu-alpha",
				ExpectedVersion:        0,
				GateID:                 string(gate.GateRoleGrant),
				TargetAggregateType:    "role_grant",
				TargetAggregateID:      "usr-target-1",
				TargetAggregateVersion: 1,
				Bindings: []gate.BindingEntry{
					{Key: "target_principal_id", Kind: gate.BindingKindString, StringValue: "usr-target-1"},
					{Key: "requested_role_diff", Kind: gate.BindingKindString, StringValue: "+seller"},
					{Key: "requested_bu_scopes", Kind: gate.BindingKindString, StringValue: "bu-alpha"},
					{Key: "justification_digest", Kind: gate.BindingKindString, StringValue: "sha256:r7s1"},
				},
				AuthorUserID: "usr-ops-opener",
				Actor:        opener,
				Principal:    tc.principal,
			})
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if errorsx.CodeOf(err) != errorsx.CodeForbidden {
				t.Fatalf("error code = %v, want %v (err=%v)", errorsx.CodeOf(err), errorsx.CodeForbidden, err)
			}
			gates, _ := gateRepo.ListGates(context.Background(), "bu-alpha")
			if len(es.Events()) != 0 || len(gates) != 0 {
				t.Fatalf("rejected OpenGateTx wrote events=%d gates=%d, want 0", len(es.Events()), len(gates))
			}
		})
	}
}

func TestOpenGateTxAndDecideGateTx_RejectAuditorPrincipal(t *testing.T) {
	es := testutil.NewMemEventStore()
	gateRepo := testutil.NewMemGateRepo()
	svc := NewService(testutil.NewMemTxManager(es, gateRepo), es, gateRepo, nil, nil, gate.PolicyMatrix{}, idgen.UUIDv4(), idgen.UUIDv4())

	for _, tc := range []struct {
		name      string
		principal identity.Principal
	}{
		{
			name: "pure auditor",
			principal: identity.Principal{
				UserID: "usr-audit-viewer",
				Roles:  []identity.Role{identity.RoleAuditor},
				BUIDs:  []string{"bu-alpha"},
			},
		},
		{
			name: "multi-role [auditor, builder]",
			principal: identity.Principal{
				UserID: "usr-auditor-builder",
				Roles:  []identity.Role{identity.RoleAuditor, identity.RoleBuilder},
				BUIDs:  []string{"bu-alpha"},
			},
		},
		{
			name: "agent owned by auditor",
			principal: identity.Principal{
				UserID:      "tok-aud-agent",
				Roles:       []identity.Role{identity.RoleAuditor},
				BUIDs:       []string{"bu-alpha"},
				IsAgent:     true,
				OwnerUserID: "usr-audit-viewer",
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.OpenGateTx(context.Background(), OpenGateCommand{
				BUID:                   "bu-alpha",
				ExpectedVersion:        0,
				GateID:                 string(gate.Gate1),
				TargetAggregateType:    decision.AggregateTypeDecisionNode,
				TargetAggregateID:      "node-1",
				TargetAggregateVersion: 1,
				Principal:              tc.principal,
			}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
				t.Fatalf("OpenGateTx code = %v, want %v (err=%v)", errorsx.CodeOf(err), errorsx.CodeForbidden, err)
			}
			if _, err := svc.DecideGateTx(context.Background(), DecideGateCommand{
				BUID:            "bu-alpha",
				GateDecisionID:  "gate-1",
				ExpectedVersion: 1,
				Decision:        "approve",
				Principal:       tc.principal,
			}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
				t.Fatalf("DecideGateTx code = %v, want %v (err=%v)", errorsx.CodeOf(err), errorsx.CodeForbidden, err)
			}
		})
	}
}

func TestOpenGateTx_RejectsAgentForRoleGrantAndDataErasure(t *testing.T) {
	es := testutil.NewMemEventStore()
	gateRepo := testutil.NewMemGateRepo()
	svc := NewService(testutil.NewMemTxManager(es, gateRepo), es, gateRepo, nil, nil, gate.PolicyMatrix{}, idgen.UUIDv4(), idgen.UUIDv4())

	agentPrincipal := identity.Principal{
		UserID:      "tok-ops-agent",
		Roles:       []identity.Role{identity.RoleOperations},
		BUIDs:       []string{"bu-alpha"},
		IsAgent:     true,
		OwnerUserID: "usr-ops-release",
	}

	if err := CheckRoleGrantOpenScope("bu-alpha", agentPrincipal, nil); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("CheckRoleGrantOpenScope code = %v, want %v (err=%v)", errorsx.CodeOf(err), errorsx.CodeForbidden, err)
	}

	for _, tc := range []struct {
		gateID     gate.GateID
		targetType string
	}{
		{gate.GateRoleGrant, "role_grant"},
		{gate.GateDataErasure, "erasure_request"},
	} {
		if _, err := svc.OpenGateTx(context.Background(), OpenGateCommand{
			BUID:                   "bu-alpha",
			ExpectedVersion:        0,
			GateID:                 string(tc.gateID),
			TargetAggregateType:    tc.targetType,
			TargetAggregateID:      "target-1",
			TargetAggregateVersion: 1,
			Principal:              agentPrincipal,
		}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
			t.Fatalf("OpenGateTx(%s) code = %v, want %v (err=%v)", tc.gateID, errorsx.CodeOf(err), errorsx.CodeForbidden, err)
		}
	}
}
