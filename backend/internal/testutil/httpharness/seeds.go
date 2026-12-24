package httpharness

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// SeedNode creates a DecisionNode via DecSvc using CreateNodeTx so collab tests and agent tests share one helper.
func (e *ServerEnv) SeedNode(t *testing.T, buID, visGroup, nodeType, title, summary, authorUserID string, authorRole identity.Role, rules ...string) auditstore.DecisionNodeView {
	t.Helper()
	if len(rules) == 0 {
		rules = []string{"Rule: fail closed on missing ACL", "Rule: idempotent writes"}
	}
	actor := MustActor(t, authorUserID, authorRole)
	view, err := e.DecSvc.CreateNodeTx(context.Background(), appdecision.CreateNodeCommand{
		BUID:            buID,
		ExpectedVersion: 0,
		NodeType:        nodeType,
		Title:           title,
		Summary:         summary,
		OwnerUserID:     authorUserID,
		OwnerRole:       string(authorRole),
		VisibilityGroup: visGroup,
		SpecDigest:      "sha256:" + strings.Repeat("b", 64),
		WhyRefs: []decision.WhyReference{{
			SourceType:        "doc",
			SnapshotCASDigest: "sha256:" + strings.Repeat("c", 64),
			SourceID:          "adr-010",
			Summary:           "Why: align spec with customer SLA promise",
			CapturedAt:        time.Now().UTC().Truncate(time.Microsecond),
		}},
		Rules:         rules,
		CornerCases:   []string{"Corner: stale upstream invalidates task run"},
		Actor:         actor,
		CorrelationID: "seed-harness",
	})
	if err != nil {
		t.Fatalf("seed node (%s, %s): %v", buID, visGroup, err)
	}
	return view
}

func (e *ServerEnv) SeedActivePromise(t *testing.T, buID, visGroup, title, summary string) auditstore.DecisionNodeView {
	t.Helper()
	ctx := context.Background()
	sellerActor := MustActor(t, "usr-eason-seller", identity.RoleSeller)
	if buID == "bu-beta" {
		sellerActor = MustActor(t, "usr-beta-builder", identity.RoleBuilder)
	}
	node, err := e.DecSvc.CreateNode(ctx, appdecision.CreateNodeCommand{
		BUID:            buID,
		ExpectedVersion: 0,
		NodeType:        "promise",
		Title:           title,
		Summary:         summary,
		OwnerUserID:     sellerActor.UserID,
		OwnerRole:       string(sellerActor.Role),
		VisibilityGroup: visGroup,
		WhyRefs: []decision.WhyReference{{
			SourceType:        "meeting",
			SnapshotCASDigest: "sha256:" + strings.Repeat("a", 64),
			SourceID:          "meet-001",
			Summary:           "Customer SLA commitment agreed in Q4 review",
			CapturedAt:        time.Now().UTC().Truncate(time.Microsecond),
		}},
		Rules:       []string{"99.95% uptime SLA", "No unannounced breaking schema changes"},
		CornerCases: []string{"Graceful degradation during region failover"},
		Actor:       sellerActor,
	})
	if err != nil {
		t.Fatalf("seed promise (%s): %v", buID, err)
	}
	return e.ActivateNodeViaGate(t, buID, node.NodeID, node.AggregateVersion, gate.GatePromiseChange, map[string]string{
		"promise_version_digest": "sha256:promise-v1",
		"impact_graph_digest":    "sha256:graph-v1",
		"why_context_snapshot":   "sha256:why-v1",
	}, sellerActor.UserID, "usr-uria-owner", identity.RoleBUOwner)
}

func (e *ServerEnv) OpenAndApproveGate(
	t *testing.T,
	buID string,
	gateID gate.GateID,
	targetNodeID decision.NodeID,
	targetVer int64,
	bindingsMap map[string]string,
	openerUserID string,
	openerRoles []identity.Role,
	approverUserID string,
	approverRole identity.Role,
) auditstore.GateDecisionView {
	t.Helper()
	ctx := context.Background()
	openerRole := identity.RoleBuilder
	if len(openerRoles) > 0 {
		openerRole = openerRoles[0]
	}
	openerActor := MustActor(t, openerUserID, openerRole)
	openerPrincipal := identity.Principal{
		UserID: openerUserID,
		Roles:  openerRoles,
		BUIDs:  []string{buID},
		Groups: []string{"grp-alpha-core"},
	}
	var bindings []gate.BindingEntry
	for k, v := range bindingsMap {
		bindings = append(bindings, gate.BindingEntry{Key: k, Kind: gate.BindingKindString, StringValue: v})
	}
	var gd auditstore.GateDecisionView
	if err := e.TxManager.WithinTx(ctx, func(txCtx context.Context) error {
		var openErr error
		gd, openErr = e.GateSvc.OpenGateTx(txCtx, appgate.OpenGateCommand{
			BUID:                   buID,
			ExpectedVersion:        0,
			GateID:                 string(gateID),
			TargetAggregateType:    decision.AggregateTypeDecisionNode,
			TargetAggregateID:      string(targetNodeID),
			TargetAggregateVersion: targetVer,
			Bindings:               bindings,
			AuthorUserID:           openerUserID,
			Actor:                  openerActor,
			Principal:              openerPrincipal,
		})
		return openErr
	}); err != nil {
		t.Fatalf("open gate %s: %v", gateID, err)
	}

	approverPrincipal := identity.Principal{
		UserID:      approverUserID,
		Roles:       []identity.Role{approverRole},
		BUIDs:       []string{buID},
		Groups:      []string{"grp-alpha-core"},
		MFAVerified: true,
	}
	var res appgate.DecideGateResult
	if err := e.TxManager.WithinTx(ctx, func(txCtx context.Context) error {
		var decErr error
		res, decErr = e.GateSvc.DecideGateTx(txCtx, appgate.DecideGateCommand{
			BUID:            buID,
			GateDecisionID:  gd.GateDecisionID,
			ExpectedVersion: gd.AggregateVersion,
			Decision:        "approve",
			ApproverRole:    string(approverRole),
			MFAVerified:     true,
			Note:            "approved for test",
			Principal:       approverPrincipal,
		})
		return decErr
	}); err != nil {
		t.Fatalf("approve gate %s: %v", gateID, err)
	}
	if res.View.State != gate.StateActive {
		t.Fatalf("gate %s state = %s, want active", gateID, res.View.State)
	}
	return res.View
}

func (e *ServerEnv) ActivateNodeViaGate(
	t *testing.T,
	buID string,
	nodeID decision.NodeID,
	nodeVer int64,
	gateID gate.GateID,
	bindingsMap map[string]string,
	authorUserID string,
	approverUserID string,
	approverRole identity.Role,
) auditstore.DecisionNodeView {
	t.Helper()
	e.OpenAndApproveGate(t, buID, gateID, nodeID, nodeVer, bindingsMap, authorUserID, []identity.Role{identity.RoleBuilder, identity.RoleSeller}, approverUserID, approverRole)
	ctx := context.Background()
	node, err := e.DecSvc.GetNode(ctx, buID, nodeID)
	if err != nil {
		t.Fatalf("get node for activation: %v", err)
	}
	actor := MustActor(t, approverUserID, approverRole)
	if node.LifecycleState == decision.StateProposed {
		payload, _ := json.Marshal(map[string]any{
			"node_id": string(nodeID),
			"state":   "Active",
		})
		env, err := e.ES.Append(ctx, auditstore.AppendInput{
			BUID:            buID,
			AggregateType:   decision.AggregateTypeDecisionNode,
			AggregateID:     string(nodeID),
			ExpectedVersion: node.AggregateVersion,
			EventType:       "DecisionNodeActivated",
			SchemaVersion:   1,
			Actor:           actor,
			PIIClass:        "none",
			Payload:         payload,
		})
		if err != nil {
			t.Fatalf("append DecisionNodeActivated: %v", err)
		}
		node.LifecycleState = decision.StateActive
		node.AggregateVersion = env.AggregateVersion
		node.LastEventSeq = env.EventSeq
		if err := e.DecRepo.UpsertNode(ctx, node); err != nil {
			t.Fatalf("upsert activated node: %v", err)
		}
	}
	return node
}

func (e *ServerEnv) CountEvents(t *testing.T) int64 {
	t.Helper()
	var n int64
	if err := e.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&n); err != nil {
		t.Fatalf("count events: %v", err)
	}
	return n
}

func (e *ServerEnv) AssertGateExpiredOnlyOnce(t *testing.T, ctx context.Context, gateDecisionID string) {
	t.Helper()
	evts, err := e.ES.ListAggregateEvents(ctx, gate.AggregateTypeGateDecision, gateDecisionID)
	if err != nil {
		t.Fatalf("list gate events: %v", err)
	}
	var expiredCount int
	var sawActivated bool
	for _, ev := range evts {
		if ev.EventType == "GateExpired" {
			expiredCount++
		}
		if ev.EventType == "GateDecisionActivated" {
			sawActivated = true
		}
	}
	if expiredCount != 1 || sawActivated {
		t.Fatalf("gate events check failed: expiredCount=%d (want 1) sawActivated=%v (want false)", expiredCount, sawActivated)
	}
}

func (e *ServerEnv) WaitForPgLockBlockedByTx(t *testing.T, ctx context.Context, blockerPID int32, querySubstr string, earlyCh <-chan AsyncHTTPResult) {
	t.Helper()
	for {
		var waiting int
		if err := e.Pool.QueryRow(ctx, `
			SELECT COUNT(*)
			FROM pg_stat_activity
			WHERE datname = current_database()
			  AND pid <> pg_backend_pid()
			  AND wait_event_type = 'Lock'
			  AND $1 = ANY(pg_blocking_pids(pid))
			  AND query LIKE $2
		`, blockerPID, "%"+querySubstr+"%").Scan(&waiting); err != nil {
			t.Fatalf("poll pg_stat_activity for lock blocked by pid %d on %q: %v", blockerPID, querySubstr, err)
		}
		if waiting >= 1 {
			return
		}
		select {
		case res := <-earlyCh:
			t.Fatalf("request finished unexpectedly before blocking on %q (blocker pid %d): status=%d err=%v body=%s", querySubstr, blockerPID, res.Status, res.Err, string(res.Body))
		case <-ctx.Done():
			t.Fatalf("timed out waiting for PostgreSQL lock wait blocked by pid %d on %q: %v", blockerPID, querySubstr, ctx.Err())
		case <-time.After(15 * time.Millisecond):
		}
	}
}
