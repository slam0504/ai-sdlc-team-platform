package decision

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestReviseNodeTx_PropagatesStaleAcrossCycleAndRespectsEdgeSemantics(t *testing.T) {
	ctx := context.Background()
	es := testutil.NewMemEventStore()
	es.SetRelaxedInitialVersion(true)
	repo := testutil.NewMemDecisionRepo()
	var seq int
	seqGen := idgen.GeneratorFunc(func() string {
		seq++
		return fmt.Sprintf("01ARZ3NDEKTSV4RRFFQ69G5F%02d", seq)
	})
	svc := NewService(testutil.NewMemTxManager(es, repo), es, repo, seqGen, idgen.UUIDv4())

	now := time.Now().UTC().Truncate(time.Microsecond)
	makeActive := func(id domain.NodeID) {
		_ = repo.UpsertNode(ctx, auditstore.DecisionNodeView{
			NodeID:           id,
			BUID:             "bu-alpha",
			NodeType:         domain.NodeFeature,
			LifecycleState:   domain.StateActive,
			RiskTier:         domain.RiskLow,
			AggregateVersion: 2,
			Title:            string(id),
			Summary:          "summary",
			OwnerUserID:      "usr-alpha-builder",
			OwnerRole:        identity.RoleBuilder,
			CreatedAt:        now,
			UpdatedAt:        now,
		})
	}

	makeActive("node-a1")
	makeActive("node-b1")
	makeActive("node-c1")
	makeActive("node-unrelated1")

	// node-b1 depends_on node-a1; node-a1 supports node-c1; cycle node-a1 depends_on node-c1; node-unrelated1 validated_by node-a1 (does NOT propagate)
	for _, edge := range []domain.ImpactEdge{
		{ID: "e1", BUID: "bu-alpha", SourceNodeID: "node-b1", TargetNodeID: "node-a1", EdgeType: domain.EdgeDependsOn, IsActive: true},
		{ID: "e2", BUID: "bu-alpha", SourceNodeID: "node-a1", TargetNodeID: "node-c1", EdgeType: domain.EdgeSupports, IsActive: true},
		{ID: "e3", BUID: "bu-alpha", SourceNodeID: "node-a1", TargetNodeID: "node-c1", EdgeType: domain.EdgeDependsOn, IsActive: true},
		{ID: "e4", BUID: "bu-alpha", SourceNodeID: "node-unrelated1", TargetNodeID: "node-a1", EdgeType: domain.EdgeValidatedBy, IsActive: true},
	} {
		_ = repo.UpsertEdge(ctx, edge, 1)
	}

	sellerActor, err := identity.NewActor("usr-eason-seller", identity.RoleSeller, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new actor: %v", err)
	}
	newSummary := "Revised upstream A"
	updatedA, err := svc.ReviseNodeTx(ctx, ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          "node-a1",
		ExpectedVersion: 2,
		Summary:         &newSummary,
		Actor:           sellerActor,
	})
	if err != nil {
		t.Fatalf("ReviseNodeTx failed: %v", err)
	}
	if updatedA.LifecycleState != domain.StateActive || updatedA.AggregateVersion != 3 {
		t.Fatalf("upstream node-a1 unexpected state=%s ver=%d", updatedA.LifecycleState, updatedA.AggregateVersion)
	}

	for _, id := range []domain.NodeID{"node-b1", "node-c1"} {
		n, err := repo.GetNode(ctx, "bu-alpha", id)
		if err != nil {
			t.Fatalf("get %s: %v", id, err)
		}
		if n.LifecycleState != domain.StateStale {
			t.Fatalf("%s state = %s, want Stale", id, n.LifecycleState)
		}
		if !strings.Contains(n.StaleReason, "node-a1") {
			t.Fatalf("%s stale_reason = %q, want mention of node-a1", id, n.StaleReason)
		}
	}

	unrelated, err := repo.GetNode(ctx, "bu-alpha", "node-unrelated1")
	if err != nil {
		t.Fatalf("get node-unrelated1: %v", err)
	}
	if unrelated.LifecycleState != domain.StateActive {
		t.Fatalf("validated_by edge should not propagate Stale, got %s", unrelated.LifecycleState)
	}
}

func TestReviseNodeTx_PropagatesStaleBeyondDepth32(t *testing.T) {
	ctx := context.Background()
	es := testutil.NewMemEventStore()
	es.SetRelaxedInitialVersion(true)
	repo := testutil.NewMemDecisionRepo()
	var seq int
	seqGen := idgen.GeneratorFunc(func() string {
		seq++
		return fmt.Sprintf("01ARZ3NDEKTSV4RRFFQ69G6A%02d", seq)
	})
	svc := NewService(testutil.NewMemTxManager(es, repo), es, repo, seqGen, idgen.UUIDv4())

	now := time.Now().UTC().Truncate(time.Microsecond)
	const chainDepth = 34
	for i := 0; i <= chainDepth; i++ {
		id := domain.NodeID(fmt.Sprintf("node-chain-%02d", i))
		_ = repo.UpsertNode(ctx, auditstore.DecisionNodeView{
			NodeID:           id,
			BUID:             "bu-alpha",
			NodeType:         domain.NodeFeature,
			LifecycleState:   domain.StateActive,
			RiskTier:         domain.RiskLow,
			AggregateVersion: 2,
			Title:            string(id),
			Summary:          "summary",
			OwnerUserID:      "usr-alpha-builder",
			OwnerRole:        identity.RoleBuilder,
			CreatedAt:        now,
			UpdatedAt:        now,
		})
		if i > 0 {
			prevID := domain.NodeID(fmt.Sprintf("node-chain-%02d", i-1))
			_ = repo.UpsertEdge(ctx, domain.ImpactEdge{
				ID:           domain.EdgeID(fmt.Sprintf("edge-chain-%02d", i)),
				BUID:         "bu-alpha",
				SourceNodeID: id,
				TargetNodeID: prevID,
				EdgeType:     domain.EdgeDependsOn,
				IsActive:     true,
			}, 1)
		}
	}

	sellerActor, err := identity.NewActor("usr-eason-seller", identity.RoleSeller, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new actor: %v", err)
	}
	newSummary := "Revised root node-chain-00"
	if _, err := svc.ReviseNodeTx(ctx, ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          "node-chain-00",
		ExpectedVersion: 2,
		Summary:         &newSummary,
		Actor:           sellerActor,
	}); err != nil {
		t.Fatalf("ReviseNodeTx failed: %v", err)
	}

	root, err := repo.GetNode(ctx, "bu-alpha", "node-chain-00")
	if err != nil {
		t.Fatalf("get root: %v", err)
	}
	if root.LifecycleState != domain.StateActive || root.AggregateVersion != 3 {
		t.Fatalf("root node unexpected state=%s ver=%d", root.LifecycleState, root.AggregateVersion)
	}
	for i := 1; i <= chainDepth; i++ {
		id := domain.NodeID(fmt.Sprintf("node-chain-%02d", i))
		n, err := repo.GetNode(ctx, "bu-alpha", id)
		if err != nil {
			t.Fatalf("get %s: %v", id, err)
		}
		if n.LifecycleState != domain.StateStale {
			t.Fatalf("depth %d (%s) state = %s, want Stale", i, id, n.LifecycleState)
		}
		if !strings.Contains(n.StaleReason, "node-chain-00") {
			t.Fatalf("depth %d (%s) stale_reason = %q, want mention of node-chain-00", i, id, n.StaleReason)
		}
	}
}

var errInjectedDownstream = errors.New("injected downstream projection write failure")

type failingDownstreamRepo struct {
	auditstore.DecisionRepository
	failOnUpsert int
	upsertCount  int
}

func (f *failingDownstreamRepo) UpsertNode(ctx context.Context, node auditstore.DecisionNodeView) error {
	f.upsertCount++
	if f.upsertCount == f.failOnUpsert {
		return errInjectedDownstream
	}
	return f.DecisionRepository.UpsertNode(ctx, node)
}

func TestReviseNode_DownstreamFailureRollsBackTx(t *testing.T) {
	es := testutil.NewMemEventStore()
	realRepo := testutil.NewMemDecisionRepo()
	txMgr := testutil.NewMemTxManager(es, realRepo)
	var seq int
	seqGen := idgen.GeneratorFunc(func() string {
		seq++
		return fmt.Sprintf("01ARZ3NDEKTSV4RRFFQ69G6B%02d", seq)
	})
	setupSvc := NewService(txMgr, es, realRepo, seqGen, idgen.UUIDv4())

	ctx := context.Background()
	actor, err := identity.NewActor("usr-eason-seller", identity.RoleSeller, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new actor: %v", err)
	}

	makeActiveNode := func(title string) domain.NodeID {
		created, err := setupSvc.CreateNode(ctx, CreateNodeCommand{
			BUID:        "bu-alpha",
			NodeType:    "feature",
			Title:       title,
			Summary:     title + " summary",
			OwnerUserID: "usr-eason-seller",
			OwnerRole:   "seller",
			Actor:       actor,
		})
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		confirmed, err := setupSvc.ConfirmLowRisk(ctx, ConfirmLowRiskCommand{
			BUID:             "bu-alpha",
			NodeID:           created.NodeID,
			ExpectedVersion:  1,
			ConfirmationNote: "confirm",
			Actor:            actor,
		})
		if err != nil {
			t.Fatalf("confirm %s: %v", title, err)
		}
		return confirmed.NodeID
	}

	rootID := makeActiveNode("Root")
	midID := makeActiveNode("Mid")
	leafID := makeActiveNode("Leaf")

	if _, err := setupSvc.CreateImpactEdge(ctx, CreateImpactEdgeCommand{
		BUID:         "bu-alpha",
		SourceNodeID: midID,
		TargetNodeID: rootID,
		EdgeType:     "depends_on",
		Actor:        actor,
	}); err != nil {
		t.Fatalf("edge mid->root: %v", err)
	}
	if _, err := setupSvc.CreateImpactEdge(ctx, CreateImpactEdgeCommand{
		BUID:         "bu-alpha",
		SourceNodeID: leafID,
		TargetNodeID: midID,
		EdgeType:     "depends_on",
		Actor:        actor,
	}); err != nil {
		t.Fatalf("edge leaf->mid: %v", err)
	}

	failingRepo := &failingDownstreamRepo{DecisionRepository: realRepo, failOnUpsert: 3}
	failingSvc := NewService(txMgr, es, failingRepo, seqGen, idgen.UUIDv4())

	eventsBefore := len(es.Events())
	headBefore, _ := es.ReadChainHead(ctx)
	revSummary := "Should roll back atomically"
	_, err = failingSvc.ReviseNode(ctx, ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          rootID,
		ExpectedVersion: 2,
		Summary:         &revSummary,
		Actor:           actor,
	})
	if !errors.Is(err, errInjectedDownstream) {
		t.Fatalf("expected injected downstream error, got %v", err)
	}
	if failingRepo.upsertCount != 3 {
		t.Fatalf("failingRepo.upsertCount = %d, want 3", failingRepo.upsertCount)
	}
	headAfter, _ := es.ReadChainHead(ctx)
	if len(es.Events()) != eventsBefore || headAfter.LastEventSeq != headBefore.LastEventSeq {
		t.Fatalf("event store was not rolled back: len=%d (want %d), seq=%d (want %d)", len(es.Events()), eventsBefore, headAfter.LastEventSeq, headBefore.LastEventSeq)
	}

	rootAfter, _ := realRepo.GetNode(ctx, "bu-alpha", rootID)
	if rootAfter.AggregateVersion != 2 || rootAfter.Summary != "Root summary" {
		t.Fatalf("root node was not rolled back: ver=%d summary=%q", rootAfter.AggregateVersion, rootAfter.Summary)
	}
	for _, id := range []domain.NodeID{midID, leafID} {
		n, _ := realRepo.GetNode(ctx, "bu-alpha", id)
		if n.LifecycleState != domain.StateActive || n.AggregateVersion != 2 {
			t.Fatalf("downstream %s was not rolled back: state=%s ver=%d", id, n.LifecycleState, n.AggregateVersion)
		}
	}
}

func TestReviseNodeTx_RejectsAgentRevisingNonProposedNode(t *testing.T) {
	es := testutil.NewMemEventStore()
	repo := testutil.NewMemDecisionRepo()
	txMgr := testutil.NewMemTxManager(es, repo)
	var seq int
	seqGen := idgen.GeneratorFunc(func() string {
		seq++
		return fmt.Sprintf("01ARZ3NDEKTSV4RRFFQ69G6C%02d", seq)
	})
	svc := NewService(txMgr, es, repo, seqGen, idgen.UUIDv4())

	ctx := context.Background()
	humanBuilder, err := identity.NewActor("usr-alpha-builder", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new human actor: %v", err)
	}
	sellerActor, err := identity.NewActor("usr-eason-seller", identity.RoleSeller, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new seller actor: %v", err)
	}
	agentActor, err := identity.NewActor("agent:pat_r10b1", identity.RoleAgent, identity.ViaMCP, "usr-alpha-builder")
	if err != nil {
		t.Fatalf("new agent actor: %v", err)
	}

	upstream, err := svc.CreateNode(ctx, CreateNodeCommand{
		BUID:        "bu-alpha",
		NodeType:    "feature",
		Title:       "Upstream Feature",
		Summary:     "Initial Proposed summary",
		OwnerUserID: "usr-alpha-builder",
		OwnerRole:   "builder",
		Actor:       humanBuilder,
	})
	if err != nil {
		t.Fatalf("create upstream: %v", err)
	}
	downstream, err := svc.CreateNode(ctx, CreateNodeCommand{
		BUID:        "bu-alpha",
		NodeType:    "feature",
		Title:       "Downstream Feature",
		Summary:     "Downstream summary",
		OwnerUserID: "usr-alpha-builder",
		OwnerRole:   "builder",
		Actor:       humanBuilder,
	})
	if err != nil {
		t.Fatalf("create downstream: %v", err)
	}
	downstream, err = svc.ConfirmLowRisk(ctx, ConfirmLowRiskCommand{
		BUID:             "bu-alpha",
		NodeID:           downstream.NodeID,
		ExpectedVersion:  1,
		ConfirmationNote: "confirm downstream",
		Actor:            sellerActor,
	})
	if err != nil {
		t.Fatalf("confirm downstream: %v", err)
	}
	if _, err := svc.CreateImpactEdge(ctx, CreateImpactEdgeCommand{
		BUID:         "bu-alpha",
		SourceNodeID: downstream.NodeID,
		TargetNodeID: upstream.NodeID,
		EdgeType:     "depends_on",
		Actor:        humanBuilder,
	}); err != nil {
		t.Fatalf("create impact edge: %v", err)
	}

	// Agent CAN revise a Proposed node.
	proposedSummary := "Agent revised Proposed draft"
	upstream, err = svc.ReviseNodeTx(ctx, ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          upstream.NodeID,
		ExpectedVersion: 1,
		Summary:         &proposedSummary,
		Actor:           agentActor,
	})
	if err != nil {
		t.Fatalf("agent revising Proposed node should succeed, got %v", err)
	}

	// Seller confirms upstream -> Active (version 3), and keeps downstream Active for the negative test.
	upstream, err = svc.ConfirmLowRisk(ctx, ConfirmLowRiskCommand{
		BUID:             "bu-alpha",
		NodeID:           upstream.NodeID,
		ExpectedVersion:  2,
		ConfirmationNote: "confirm upstream",
		Actor:            sellerActor,
	})
	if err != nil {
		t.Fatalf("confirm upstream: %v", err)
	}
	downstream, err = svc.TransitionLowRisk(ctx, TransitionLowRiskCommand{
		BUID:            "bu-alpha",
		NodeID:          downstream.NodeID,
		ExpectedVersion: 3,
		FromState:       domain.StateStale,
		TargetState:     domain.StateActive,
		Note:            "reactivate downstream before active revise rejection check",
		Actor:           sellerActor,
	})
	if err != nil {
		t.Fatalf("reactivate downstream: %v", err)
	}

	eventsBefore := len(es.Events())
	headBefore, _ := es.ReadChainHead(ctx)
	forbiddenSummary := "Agent illegal overwrite of Active node"
	_, err = svc.ReviseNodeTx(ctx, ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          upstream.NodeID,
		ExpectedVersion: upstream.AggregateVersion,
		Summary:         &forbiddenSummary,
		Actor:           agentActor,
	})
	if errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("agent revising Active node error code = %v (err=%v), want CodeForbidden", errorsx.CodeOf(err), err)
	}
	headAfter, _ := es.ReadChainHead(ctx)
	if len(es.Events()) != eventsBefore || headAfter.LastEventSeq != headBefore.LastEventSeq {
		t.Fatalf("event store mutated on forbidden agent revise: len=%d (want %d), seq=%d (want %d)", len(es.Events()), eventsBefore, headAfter.LastEventSeq, headBefore.LastEventSeq)
	}
	if got, _ := repo.GetNode(ctx, "bu-alpha", upstream.NodeID); got.Summary != proposedSummary || got.AggregateVersion != 3 || got.LifecycleState != domain.StateActive {
		t.Fatalf("upstream node mutated on forbidden agent revise: %+v", got)
	}
	if got, _ := repo.GetNode(ctx, "bu-alpha", downstream.NodeID); got.LifecycleState != domain.StateActive || got.AggregateVersion != 4 {
		t.Fatalf("downstream node mutated on forbidden agent revise: %+v", got)
	}
}
