package decision

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

type noopTxManager struct{}

func (noopTxManager) WithinTx(ctx context.Context, fn database.TxFunc) error {
	return fn(ctx)
}

type memEventStore struct {
	seq    int64
	events []auditstore.EventEnvelope
}

func (m *memEventStore) Append(_ context.Context, in auditstore.AppendInput) (auditstore.EventEnvelope, error) {
	m.seq++
	env := auditstore.EventEnvelope{
		EventSeq:         m.seq,
		EventID:          in.EventID,
		BUID:             in.BUID,
		AggregateType:    in.AggregateType,
		AggregateID:      in.AggregateID,
		AggregateVersion: in.ExpectedVersion + 1,
		EventType:        in.EventType,
		SchemaVersion:    in.SchemaVersion,
		OccurredAt:       in.OccurredAt,
		Actor:            in.Actor,
		CausationID:      in.CausationID,
		CorrelationID:    in.CorrelationID,
		PIIClass:         in.PIIClass,
		Payload:          in.Payload,
	}
	m.events = append(m.events, env)
	return env, nil
}

func (m *memEventStore) ListEvents(_ context.Context, buID string, _ int) ([]auditstore.EventEnvelope, error) {
	return m.events, nil
}

func (m *memEventStore) ListAggregateEvents(context.Context, string, string) ([]auditstore.EventEnvelope, error) {
	return nil, nil
}

func (m *memEventStore) ReadChainHead(context.Context) (auditstore.ChainHead, error) {
	return auditstore.ChainHead{LastEventSeq: m.seq}, nil
}

func (m *memEventStore) VerifyHashChain(context.Context) (auditstore.ChainVerificationResult, error) {
	return auditstore.ChainVerificationResult{Valid: true}, nil
}

type memDecisionRepo struct {
	nodes map[domain.NodeID]auditstore.DecisionNodeView
	edges []domain.ImpactEdge
}

func (r *memDecisionRepo) UpsertBusinessUnit(context.Context, auditstore.BusinessUnitView) error {
	return nil
}
func (r *memDecisionRepo) ListBusinessUnits(context.Context, []string) ([]auditstore.BusinessUnitView, error) {
	return nil, nil
}
func (r *memDecisionRepo) GetBusinessUnit(context.Context, string) (auditstore.BusinessUnitView, error) {
	return auditstore.BusinessUnitView{}, auditstore.ErrNotFound
}
func (r *memDecisionRepo) UpsertNode(_ context.Context, node auditstore.DecisionNodeView) error {
	r.nodes[node.NodeID] = node
	return nil
}
func (r *memDecisionRepo) GetNode(_ context.Context, _ string, nodeID domain.NodeID) (auditstore.DecisionNodeView, error) {
	n, ok := r.nodes[nodeID]
	if !ok {
		return auditstore.DecisionNodeView{}, auditstore.ErrNotFound
	}
	return n, nil
}
func (r *memDecisionRepo) ListNodes(_ context.Context, _ string) ([]auditstore.DecisionNodeView, error) {
	return nil, nil
}
func (r *memDecisionRepo) UpsertEdge(_ context.Context, edge domain.ImpactEdge, _ int64) error {
	r.edges = append(r.edges, edge)
	return nil
}
func (r *memDecisionRepo) ListEdges(_ context.Context, _ string) ([]domain.ImpactEdge, error) {
	return r.edges, nil
}
func (r *memDecisionRepo) ListDownstreamEdges(_ context.Context, buID string, upstreamNodeID domain.NodeID) ([]domain.ImpactEdge, error) {
	var out []domain.ImpactEdge
	for _, e := range r.edges {
		if e.BUID != buID || !e.IsActive {
			continue
		}
		if (e.TargetNodeID == upstreamNodeID && (e.EdgeType == domain.EdgeDependsOn || e.EdgeType == domain.EdgeImplements)) ||
			(e.SourceNodeID == upstreamNodeID && e.EdgeType == domain.EdgeSupports) {
			out = append(out, e)
		}
	}
	return out, nil
}

var _ auditstore.KnowledgeIndex = (*dummyKnowledge)(nil)

type dummyKnowledge struct{}

func (dummyKnowledge) SearchPermitted(context.Context, collab.ACLScope, string, int) ([]collab.KnowledgeChunk, error) {
	return nil, nil
}

func TestReviseNodeTx_PropagatesStaleAcrossCycleAndRespectsEdgeSemantics(t *testing.T) {
	es := &memEventStore{}
	repo := &memDecisionRepo{nodes: make(map[domain.NodeID]auditstore.DecisionNodeView)}
	var seq int
	seqGen := idgen.GeneratorFunc(func() string {
		seq++
		return fmt.Sprintf("01ARZ3NDEKTSV4RRFFQ69G5F%02d", seq)
	})
	svc := NewService(noopTxManager{}, es, repo, seqGen, idgen.UUIDv4())

	now := time.Now().UTC().Truncate(time.Microsecond)
	makeActive := func(id domain.NodeID) {
		repo.nodes[id] = auditstore.DecisionNodeView{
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
		}
	}

	makeActive("node-a1")
	makeActive("node-b1")
	makeActive("node-c1")
	makeActive("node-unrelated1")

	// node-b1 depends_on node-a1; node-a1 supports node-c1; cycle node-a1 depends_on node-c1; node-unrelated1 validated_by node-a1 (does NOT propagate)
	repo.edges = []domain.ImpactEdge{
		{ID: "e1", BUID: "bu-alpha", SourceNodeID: "node-b1", TargetNodeID: "node-a1", EdgeType: domain.EdgeDependsOn, IsActive: true},
		{ID: "e2", BUID: "bu-alpha", SourceNodeID: "node-a1", TargetNodeID: "node-c1", EdgeType: domain.EdgeSupports, IsActive: true},
		{ID: "e3", BUID: "bu-alpha", SourceNodeID: "node-a1", TargetNodeID: "node-c1", EdgeType: domain.EdgeDependsOn, IsActive: true},
		{ID: "e4", BUID: "bu-alpha", SourceNodeID: "node-unrelated1", TargetNodeID: "node-a1", EdgeType: domain.EdgeValidatedBy, IsActive: true},
	}

	sellerActor, err := identity.NewActor("usr-eason-seller", identity.RoleSeller, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new actor: %v", err)
	}
	newSummary := "Revised upstream A"
	updatedA, err := svc.ReviseNodeTx(context.Background(), ReviseNodeCommand{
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
		n := repo.nodes[id]
		if n.LifecycleState != domain.StateStale {
			t.Fatalf("%s state = %s, want Stale", id, n.LifecycleState)
		}
		if !strings.Contains(n.StaleReason, "node-a1") {
			t.Fatalf("%s stale_reason = %q, want mention of node-a1", id, n.StaleReason)
		}
	}

	if repo.nodes["node-unrelated1"].LifecycleState != domain.StateActive {
		t.Fatalf("validated_by edge should not propagate Stale, got %s", repo.nodes["node-unrelated1"].LifecycleState)
	}
}

func TestReviseNodeTx_PropagatesStaleBeyondDepth32(t *testing.T) {
	es := &memEventStore{}
	repo := &memDecisionRepo{nodes: make(map[domain.NodeID]auditstore.DecisionNodeView)}
	var seq int
	seqGen := idgen.GeneratorFunc(func() string {
		seq++
		return fmt.Sprintf("01ARZ3NDEKTSV4RRFFQ69G6A%02d", seq)
	})
	svc := NewService(noopTxManager{}, es, repo, seqGen, idgen.UUIDv4())

	now := time.Now().UTC().Truncate(time.Microsecond)
	const chainDepth = 34
	for i := 0; i <= chainDepth; i++ {
		id := domain.NodeID(fmt.Sprintf("node-chain-%02d", i))
		repo.nodes[id] = auditstore.DecisionNodeView{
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
		}
		if i > 0 {
			prevID := domain.NodeID(fmt.Sprintf("node-chain-%02d", i-1))
			repo.edges = append(repo.edges, domain.ImpactEdge{
				ID:           domain.EdgeID(fmt.Sprintf("edge-chain-%02d", i)),
				BUID:         "bu-alpha",
				SourceNodeID: id,
				TargetNodeID: prevID,
				EdgeType:     domain.EdgeDependsOn,
				IsActive:     true,
			})
		}
	}

	sellerActor, err := identity.NewActor("usr-eason-seller", identity.RoleSeller, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new actor: %v", err)
	}
	newSummary := "Revised root node-chain-00"
	if _, err := svc.ReviseNodeTx(context.Background(), ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          "node-chain-00",
		ExpectedVersion: 2,
		Summary:         &newSummary,
		Actor:           sellerActor,
	}); err != nil {
		t.Fatalf("ReviseNodeTx failed: %v", err)
	}

	if repo.nodes["node-chain-00"].LifecycleState != domain.StateActive || repo.nodes["node-chain-00"].AggregateVersion != 3 {
		t.Fatalf("root node unexpected state=%s ver=%d", repo.nodes["node-chain-00"].LifecycleState, repo.nodes["node-chain-00"].AggregateVersion)
	}
	for i := 1; i <= chainDepth; i++ {
		id := domain.NodeID(fmt.Sprintf("node-chain-%02d", i))
		n := repo.nodes[id]
		if n.LifecycleState != domain.StateStale {
			t.Fatalf("depth %d (%s) state = %s, want Stale", i, id, n.LifecycleState)
		}
		if !strings.Contains(n.StaleReason, "node-chain-00") {
			t.Fatalf("depth %d (%s) stale_reason = %q, want mention of node-chain-00", i, id, n.StaleReason)
		}
	}
}

type memTxManager struct {
	es   *memEventStore
	repo *memDecisionRepo
}

func (m *memTxManager) WithinTx(ctx context.Context, fn database.TxFunc) error {
	origSeq := m.es.seq
	origEvents := slices.Clone(m.es.events)
	origNodes := maps.Clone(m.repo.nodes)
	origEdges := slices.Clone(m.repo.edges)
	if err := fn(ctx); err != nil {
		m.es.seq = origSeq
		m.es.events = origEvents
		m.repo.nodes = origNodes
		m.repo.edges = origEdges
		return err
	}
	return nil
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
	es := &memEventStore{}
	realRepo := &memDecisionRepo{nodes: make(map[domain.NodeID]auditstore.DecisionNodeView)}
	txMgr := &memTxManager{es: es, repo: realRepo}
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

	eventsBefore := len(es.events)
	seqBefore := es.seq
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
	if len(es.events) != eventsBefore || es.seq != seqBefore {
		t.Fatalf("event store was not rolled back: len=%d (want %d), seq=%d (want %d)", len(es.events), eventsBefore, es.seq, seqBefore)
	}

	rootAfter := realRepo.nodes[rootID]
	if rootAfter.AggregateVersion != 2 || rootAfter.Summary != "Root summary" {
		t.Fatalf("root node was not rolled back: ver=%d summary=%q", rootAfter.AggregateVersion, rootAfter.Summary)
	}
	for _, id := range []domain.NodeID{midID, leafID} {
		n := realRepo.nodes[id]
		if n.LifecycleState != domain.StateActive || n.AggregateVersion != 2 {
			t.Fatalf("downstream %s was not rolled back: state=%s ver=%d", id, n.LifecycleState, n.AggregateVersion)
		}
	}
}

func TestReviseNodeTx_RejectsAgentRevisingNonProposedNode(t *testing.T) {
	es := &memEventStore{}
	repo := &memDecisionRepo{nodes: make(map[domain.NodeID]auditstore.DecisionNodeView)}
	txMgr := &memTxManager{es: es, repo: repo}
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

	eventsBefore := len(es.events)
	seqBefore := es.seq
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
	if len(es.events) != eventsBefore || es.seq != seqBefore {
		t.Fatalf("event store mutated on forbidden agent revise: len=%d (want %d), seq=%d (want %d)", len(es.events), eventsBefore, es.seq, seqBefore)
	}
	if got := repo.nodes[upstream.NodeID]; got.Summary != proposedSummary || got.AggregateVersion != 3 || got.LifecycleState != domain.StateActive {
		t.Fatalf("upstream node mutated on forbidden agent revise: %+v", got)
	}
	if got := repo.nodes[downstream.NodeID]; got.LifecycleState != domain.StateActive || got.AggregateVersion != 4 {
		t.Fatalf("downstream node mutated on forbidden agent revise: %+v", got)
	}
}
