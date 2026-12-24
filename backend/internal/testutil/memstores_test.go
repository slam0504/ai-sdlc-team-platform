package testutil

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

func TestMemEventStore_OptimisticLockAndRollback(t *testing.T) {
	ctx := context.Background()
	es := NewMemEventStore()
	repo := NewMemDecisionRepo()
	tx := NewMemTxManager(es, repo)

	actor, err := identity.NewActor("usr-1", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new actor: %v", err)
	}

	env1, err := es.Append(ctx, auditstore.AppendInput{
		EventID:         "evt-1",
		BUID:            "bu-alpha",
		AggregateType:   decision.AggregateTypeDecisionNode,
		AggregateID:     "node-1",
		ExpectedVersion: 0,
		EventType:       "DecisionNodeCreated",
		SchemaVersion:   1,
		OccurredAt:      time.Now().UTC(),
		Actor:           actor,
		Payload:         json.RawMessage(`{"ok":true}`),
	})
	if err != nil || env1.AggregateVersion != 1 || env1.EventSeq != 1 {
		t.Fatalf("first append unexpected: env=%+v err=%v", env1, err)
	}

	// Stale ExpectedVersion must return ConcurrencyConflictError.
	_, err = es.Append(ctx, auditstore.AppendInput{
		EventID:         "evt-stale",
		BUID:            "bu-alpha",
		AggregateType:   decision.AggregateTypeDecisionNode,
		AggregateID:     "node-1",
		ExpectedVersion: 0,
		EventType:       "DecisionNodeRevised",
		SchemaVersion:   1,
		OccurredAt:      time.Now().UTC(),
		Actor:           actor,
	})
	var conflict *auditstore.ConcurrencyConflictError
	if !errors.As(err, &conflict) || conflict.CurrentVersion != 1 || conflict.ExpectedVersion != 0 {
		t.Fatalf("expected ConcurrencyConflictError(current=1, expected=0), got %v", err)
	}

	// Failed transaction rolls back both EventStore and DecisionRepository.
	boom := errors.New("tx failed")
	err = tx.WithinTx(ctx, func(txCtx context.Context) error {
		if _, err := es.Append(txCtx, auditstore.AppendInput{
			EventID:         "evt-2",
			BUID:            "bu-alpha",
			AggregateType:   decision.AggregateTypeDecisionNode,
			AggregateID:     "node-1",
			ExpectedVersion: 1,
			EventType:       "DecisionNodeRevised",
			SchemaVersion:   1,
			OccurredAt:      time.Now().UTC(),
			Actor:           actor,
		}); err != nil {
			return err
		}
		if err := repo.UpsertNode(txCtx, auditstore.DecisionNodeView{
			NodeID: "node-1",
			BUID:   "bu-alpha",
			Title:  "rolled-back",
		}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom, got %v", err)
	}
	if len(es.Events()) != 1 {
		t.Fatalf("events len = %d, want 1 after rollback", len(es.Events()))
	}
	if _, err := repo.GetNode(ctx, "bu-alpha", "node-1"); !errors.Is(err, auditstore.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after rollback, got %v", err)
	}
}

func TestMemStores_BasicCRUDAndConcurrencySafety(t *testing.T) {
	ctx := context.Background()
	idem := NewMemIdemStore()
	decRepo := NewMemDecisionRepo()
	gateRepo := NewMemGateRepo()

	key := auditstore.IdempotencyKey{PrincipalUserID: "usr-1", BUID: "bu-alpha", Operation: "op", Key: "k1"}
	if err := idem.Save(ctx, auditstore.IdempotencyRecord{Scope: key, ResponseStatus: 201}); err != nil {
		t.Fatalf("save idem: %v", err)
	}
	if rec, ok, err := idem.Get(ctx, key); err != nil || !ok || rec.ResponseStatus != 201 {
		t.Fatalf("get idem unexpected: rec=%+v ok=%v err=%v", rec, ok, err)
	}

	if err := decRepo.UpsertBusinessUnit(ctx, auditstore.BusinessUnitView{BUID: "bu-alpha", Name: "Alpha"}); err != nil {
		t.Fatalf("upsert bu: %v", err)
	}
	if err := decRepo.UpsertEdge(ctx, decision.ImpactEdge{
		ID:           "edge-1",
		BUID:         "bu-alpha",
		SourceNodeID: "node-b",
		TargetNodeID: "node-a",
		EdgeType:     decision.EdgeDependsOn,
		IsActive:     true,
	}, 1); err != nil {
		t.Fatalf("upsert edge: %v", err)
	}
	downstream, err := decRepo.ListDownstreamEdges(ctx, "bu-alpha", "node-a")
	if err != nil || len(downstream) != 1 || downstream[0].ID != "edge-1" {
		t.Fatalf("ListDownstreamEdges = (%+v, %v)", downstream, err)
	}

	if err := gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID:    "gd-1",
		BUID:              "bu-alpha",
		GateID:            gate.Gate1,
		State:             gate.StateActive,
		TargetAggregateID: "node-a",
	}); err != nil {
		t.Fatalf("upsert gate: %v", err)
	}
	latest, ok, err := gateRepo.FindLatestActiveGate(ctx, "bu-alpha", "node-a", gate.Gate1)
	if err != nil || !ok || latest.GateDecisionID != "gd-1" {
		t.Fatalf("FindLatestActiveGate = (%+v, %v, %v)", latest, ok, err)
	}

	// Concurrent writes under -race should not panic or race.
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_ = decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
				NodeID: decision.NodeID("node-" + string(rune('a'+idx))),
				BUID:   "bu-alpha",
			})
		}(i)
	}
	wg.Wait()
}

type txLifecycleProbe struct {
	mu                     sync.Mutex
	snapshots              int
	aRolledBack            chan struct{}
	rollbackOnce           sync.Once
	bSnapshotBeforeRestore atomic.Bool
}

func (p *txLifecycleProbe) Snapshot() func() {
	p.mu.Lock()
	p.snapshots++
	idx := p.snapshots
	p.mu.Unlock()

	if idx == 2 {
		select {
		case <-p.aRolledBack:
		default:
			p.bSnapshotBeforeRestore.Store(true)
		}
	}
	return func() {
		if idx == 1 {
			p.rollbackOnce.Do(func() {
				close(p.aRolledBack)
			})
		}
	}
}

func TestMemTxManager_ConcurrentFailureDoesNotClobberCommittedTx(t *testing.T) {
	ctx := context.Background()
	es := NewMemEventStore()
	decRepo := NewMemDecisionRepo()
	probe := &txLifecycleProbe{aRolledBack: make(chan struct{})}
	tx := NewMemTxManager(probe, es, decRepo)

	actor, err := identity.NewActor("usr-1", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new actor: %v", err)
	}

	txAEntered := make(chan struct{})
	txBAboutToEnter := make(chan struct{})
	txBEntered := make(chan struct{})
	var closeAEntered sync.Once
	var txAActive atomic.Bool
	var bEnteredWhileAActive atomic.Bool
	var bSawARolledBack atomic.Bool

	boom := errors.New("tx A failed")
	var wg sync.WaitGroup
	wg.Add(2)

	var errA, errB error
	go func() {
		defer wg.Done()
		errA = tx.WithinTx(ctx, func(txCtx context.Context) error {
			txAActive.Store(true)
			defer txAActive.Store(false)
			defer closeAEntered.Do(func() { close(txAEntered) })

			if _, err := es.Append(txCtx, auditstore.AppendInput{
				EventID:         "evt-a",
				BUID:            "bu-alpha",
				AggregateType:   decision.AggregateTypeDecisionNode,
				AggregateID:     "node-a",
				ExpectedVersion: 0,
				EventType:       "DecisionNodeCreated",
				SchemaVersion:   1,
				OccurredAt:      time.Now().UTC(),
				Actor:           actor,
			}); err != nil {
				return err
			}
			if err := decRepo.UpsertNode(txCtx, auditstore.DecisionNodeView{
				NodeID: "node-a",
				BUID:   "bu-alpha",
				Title:  "should-rollback",
			}); err != nil {
				return err
			}

			// Signal B to attempt entering WithinTx while A still holds the tx lock.
			closeAEntered.Do(func() { close(txAEntered) })
			<-txBAboutToEnter

			// Yield cooperatively without fixed sleeps; B must stay blocked until A finishes rollback.
			for range 100 {
				runtime.Gosched()
				select {
				case <-txBEntered:
					bEnteredWhileAActive.Store(true)
				default:
				}
			}
			return boom
		})
	}()

	go func() {
		defer wg.Done()
		<-txAEntered
		close(txBAboutToEnter)
		errB = tx.WithinTx(ctx, func(txCtx context.Context) error {
			if txAActive.Load() {
				bEnteredWhileAActive.Store(true)
			}
			select {
			case <-probe.aRolledBack:
				bSawARolledBack.Store(true)
			default:
			}
			close(txBEntered)

			if _, err := es.Append(txCtx, auditstore.AppendInput{
				EventID:         "evt-b",
				BUID:            "bu-alpha",
				AggregateType:   decision.AggregateTypeDecisionNode,
				AggregateID:     "node-b",
				ExpectedVersion: 0,
				EventType:       "DecisionNodeCreated",
				SchemaVersion:   1,
				OccurredAt:      time.Now().UTC(),
				Actor:           actor,
			}); err != nil {
				return err
			}
			return decRepo.UpsertNode(txCtx, auditstore.DecisionNodeView{
				NodeID: "node-b",
				BUID:   "bu-alpha",
				Title:  "committed-b",
			})
		})
	}()

	wg.Wait()
	if !errors.Is(errA, boom) {
		t.Fatalf("expected tx A boom, got %v", errA)
	}
	if errB != nil {
		t.Fatalf("expected tx B nil, got %v", errB)
	}
	if bEnteredWhileAActive.Load() {
		t.Fatalf("tx B entered callback while tx A was still active")
	}
	if probe.bSnapshotBeforeRestore.Load() {
		t.Fatalf("tx B took snapshot before tx A rollback completed")
	}
	if !bSawARolledBack.Load() {
		t.Fatalf("tx B did not observe tx A rollback completion before entering")
	}

	gotB, err := decRepo.GetNode(ctx, "bu-alpha", "node-b")
	if err != nil || gotB.Title != "committed-b" {
		t.Fatalf("committed node-b was clobbered: got=(%+v, %v)", gotB, err)
	}
	if _, err := decRepo.GetNode(ctx, "bu-alpha", "node-a"); !errors.Is(err, auditstore.ErrNotFound) {
		t.Fatalf("rolled-back node-a should not exist, got err=%v", err)
	}
	events := es.Events()
	if len(events) != 1 || events[0].EventID != "evt-b" {
		t.Fatalf("events = %+v, want single committed evt-b", events)
	}
}

func TestMemTxManager_RollbackRestoresMutatedSlicesAndMaps(t *testing.T) {
	ctx := context.Background()
	decRepo := NewMemDecisionRepo()
	gateRepo := NewMemGateRepo()
	tx := NewMemTxManager(decRepo, gateRepo)

	if err := decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID: "node-1",
		BUID:   "bu-alpha",
		Rules:  []string{"rule-orig"},
		WhyRefs: []decision.WhyReference{
			{SourceType: "doc", SourceID: "ref-1", Summary: "why-orig"},
		},
		CornerCases: []string{"edge-orig"},
	}); err != nil {
		t.Fatalf("seed node: %v", err)
	}

	if err := gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID:    "gd-1",
		BUID:              "bu-alpha",
		GateID:            gate.Gate1,
		State:             gate.StateActive,
		TargetAggregateID: "node-1",
		RequiredRoles:     []identity.Role{identity.RoleBUOwner},
		Bindings: map[string]any{
			"k":      "orig",
			"nested": map[string]any{"inner": "orig-inner"},
			"tags":   []string{"t0"},
		},
	}); err != nil {
		t.Fatalf("seed gate: %v", err)
	}

	boom := errors.New("rollback mutation test")
	err := tx.WithinTx(ctx, func(txCtx context.Context) error {
		node, err := decRepo.GetNode(txCtx, "bu-alpha", "node-1")
		if err != nil {
			return err
		}
		node.Rules[0] = "rule-mutated"
		node.WhyRefs[0].Summary = "why-mutated"
		node.CornerCases[0] = "edge-mutated"
		if err := decRepo.UpsertNode(txCtx, node); err != nil {
			return err
		}

		gd, err := gateRepo.GetGate(txCtx, "bu-alpha", "gd-1")
		if err != nil {
			return err
		}
		gd.Bindings["k"] = "mutated"
		gd.Bindings["nested"].(map[string]any)["inner"] = "mutated-inner"
		gd.Bindings["tags"].([]string)[0] = "t-mutated"
		gd.RequiredRoles[0] = identity.RoleBuilder
		if err := gateRepo.UpsertGate(txCtx, gd); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("expected boom, got %v", err)
	}

	nodeAfter, err := decRepo.GetNode(ctx, "bu-alpha", "node-1")
	if err != nil {
		t.Fatalf("get node after rollback: %v", err)
	}
	if nodeAfter.Rules[0] != "rule-orig" ||
		nodeAfter.WhyRefs[0].Summary != "why-orig" ||
		nodeAfter.CornerCases[0] != "edge-orig" {
		t.Fatalf("node slices polluted after rollback: %+v", nodeAfter)
	}

	gateAfter, err := gateRepo.GetGate(ctx, "bu-alpha", "gd-1")
	if err != nil {
		t.Fatalf("get gate after rollback: %v", err)
	}
	nestedAfter := gateAfter.Bindings["nested"].(map[string]any)
	tagsAfter := gateAfter.Bindings["tags"].([]string)
	if gateAfter.Bindings["k"] != "orig" ||
		nestedAfter["inner"] != "orig-inner" ||
		tagsAfter[0] != "t0" ||
		gateAfter.RequiredRoles[0] != identity.RoleBUOwner {
		t.Fatalf("gate bindings/roles polluted after rollback: %+v", gateAfter)
	}

	// Mutating returned values outside tx must also not pollute stored state.
	nodeAfter.Rules[0] = "outside-mutated"
	gateAfter.Bindings["k"] = "outside-mutated"
	nodeFresh, _ := decRepo.GetNode(ctx, "bu-alpha", "node-1")
	gateFresh, _ := gateRepo.GetGate(ctx, "bu-alpha", "gd-1")
	if nodeFresh.Rules[0] != "rule-orig" || gateFresh.Bindings["k"] != "orig" {
		t.Fatalf("external read mutation leaked into store: node=%+v gate=%+v", nodeFresh, gateFresh)
	}
}

func TestMemGateRepo_CloneAnyValuePreservesTypedNilsAndNestedNils(t *testing.T) {
	ctx := context.Background()
	gateRepo := NewMemGateRepo()
	tx := NewMemTxManager(gateRepo)
	boom := errors.New("rollback nil bindings test")

	t.Run("nested map with typed nil []any value keeps key", func(t *testing.T) {
		gd := auditstore.GateDecisionView{
			GateDecisionID:    "gd-nil-map-slice",
			BUID:              "bu-alpha",
			GateID:            gate.Gate1,
			State:             gate.StateActive,
			TargetAggregateID: "node-1",
			Bindings: map[string]any{
				"nested":    map[string][]any{"keep": nil},
				"nil_slice": ([]any)(nil),
			},
		}
		if err := gateRepo.UpsertGate(ctx, gd); err != nil {
			t.Fatalf("upsert gate: %v", err)
		}

		assertKept := func(label string) {
			t.Helper()
			got, err := gateRepo.GetGate(ctx, "bu-alpha", "gd-nil-map-slice")
			if err != nil {
				t.Fatalf("%s: get gate: %v", label, err)
			}
			nested, ok := got.Bindings["nested"].(map[string][]any)
			if !ok {
				t.Fatalf("%s: nested type = %T, want map[string][]any", label, got.Bindings["nested"])
			}
			val, exists := nested["keep"]
			if !exists {
				t.Fatalf("%s: expected key 'keep' to exist in %+v", label, nested)
			}
			if val != nil {
				t.Fatalf("%s: expected nested['keep'] == nil, got %#v", label, val)
			}
			topNilSlice, ok := got.Bindings["nil_slice"].([]any)
			if !ok || topNilSlice != nil {
				t.Fatalf("%s: expected typed ([]any)(nil), got (%T, %#v)", label, got.Bindings["nil_slice"], got.Bindings["nil_slice"])
			}
		}

		assertKept("after upsert")

		err := tx.WithinTx(ctx, func(txCtx context.Context) error {
			got, err := gateRepo.GetGate(txCtx, "bu-alpha", "gd-nil-map-slice")
			if err != nil {
				return err
			}
			got.Bindings["nested"].(map[string][]any)["keep"] = []any{"mutated"}
			if err := gateRepo.UpsertGate(txCtx, got); err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("expected boom, got %v", err)
		}
		assertKept("after rollback")
	})

	t.Run("nested [][]any with nil element does not panic and preserves nil element", func(t *testing.T) {
		gd := auditstore.GateDecisionView{
			GateDecisionID:    "gd-nil-slice-slice",
			BUID:              "bu-alpha",
			GateID:            gate.Gate1,
			State:             gate.StateActive,
			TargetAggregateID: "node-1",
			Bindings: map[string]any{
				"nested": [][]any{nil},
			},
		}
		if err := gateRepo.UpsertGate(ctx, gd); err != nil {
			t.Fatalf("upsert gate: %v", err)
		}

		assertKept := func(label string) {
			t.Helper()
			got, err := gateRepo.GetGate(ctx, "bu-alpha", "gd-nil-slice-slice")
			if err != nil {
				t.Fatalf("%s: get gate: %v", label, err)
			}
			nested, ok := got.Bindings["nested"].([][]any)
			if !ok {
				t.Fatalf("%s: nested type = %T, want [][]any", label, got.Bindings["nested"])
			}
			if len(nested) != 1 || nested[0] != nil {
				t.Fatalf("%s: expected [][]any{nil}, got %#v", label, nested)
			}
		}

		assertKept("after upsert")

		err := tx.WithinTx(ctx, func(txCtx context.Context) error {
			got, err := gateRepo.GetGate(txCtx, "bu-alpha", "gd-nil-slice-slice")
			if err != nil {
				return err
			}
			got.Bindings["nested"].([][]any)[0] = []any{"mutated"}
			if err := gateRepo.UpsertGate(txCtx, got); err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("expected boom, got %v", err)
		}
		assertKept("after rollback")
	})

	t.Run("nested map[string]any and reflected containers preserve untyped nil values and keys", func(t *testing.T) {
		gd := auditstore.GateDecisionView{
			GateDecisionID:    "gd-nil-untyped",
			BUID:              "bu-alpha",
			GateID:            gate.Gate1,
			State:             gate.StateActive,
			TargetAggregateID: "node-1",
			Bindings: map[string]any{
				"nested":        map[string]any{"nil_val": nil},
				"typed_nil_map": map[string]map[string]any{"keep_map": nil},
				"int_any_map":   map[int]any{1: nil},
				"any_key_map":   map[any]any{nil: "nil-key-val", "k": nil},
				"err_slice":     []error{nil},
			},
		}
		if err := gateRepo.UpsertGate(ctx, gd); err != nil {
			t.Fatalf("upsert gate: %v", err)
		}

		assertKept := func(label string) {
			t.Helper()
			got, err := gateRepo.GetGate(ctx, "bu-alpha", "gd-nil-untyped")
			if err != nil {
				t.Fatalf("%s: get gate: %v", label, err)
			}
			nested, ok := got.Bindings["nested"].(map[string]any)
			if !ok {
				t.Fatalf("%s: nested type = %T, want map[string]any", label, got.Bindings["nested"])
			}
			val, exists := nested["nil_val"]
			if !exists || val != nil {
				t.Fatalf("%s: expected nested['nil_val'] == nil (exists), got exists=%v val=%#v", label, exists, val)
			}

			typedNilMap, ok := got.Bindings["typed_nil_map"].(map[string]map[string]any)
			if !ok {
				t.Fatalf("%s: typed_nil_map type = %T", label, got.Bindings["typed_nil_map"])
			}
			mv, mExists := typedNilMap["keep_map"]
			if !mExists || mv != nil {
				t.Fatalf("%s: expected keep_map nil (exists), got exists=%v val=%#v", label, mExists, mv)
			}

			intAnyMap, ok := got.Bindings["int_any_map"].(map[int]any)
			if !ok {
				t.Fatalf("%s: int_any_map type = %T", label, got.Bindings["int_any_map"])
			}
			iv, iExists := intAnyMap[1]
			if !iExists || iv != nil {
				t.Fatalf("%s: expected int_any_map[1] nil (exists), got exists=%v val=%#v", label, iExists, iv)
			}

			anyKeyMap, ok := got.Bindings["any_key_map"].(map[any]any)
			if !ok {
				t.Fatalf("%s: any_key_map type = %T", label, got.Bindings["any_key_map"])
			}
			if v, ok := anyKeyMap[nil]; !ok || v != "nil-key-val" {
				t.Fatalf("%s: expected any_key_map[nil]='nil-key-val', got ok=%v val=%#v", label, ok, v)
			}
			if v, ok := anyKeyMap["k"]; !ok || v != nil {
				t.Fatalf("%s: expected any_key_map['k']=nil, got ok=%v val=%#v", label, ok, v)
			}

			errSlice, ok := got.Bindings["err_slice"].([]error)
			if !ok || len(errSlice) != 1 || errSlice[0] != nil {
				t.Fatalf("%s: expected []error{nil}, got (%T, %#v)", label, got.Bindings["err_slice"], got.Bindings["err_slice"])
			}
		}

		assertKept("after upsert")

		err := tx.WithinTx(ctx, func(txCtx context.Context) error {
			got, err := gateRepo.GetGate(txCtx, "bu-alpha", "gd-nil-untyped")
			if err != nil {
				return err
			}
			got.Bindings["nested"].(map[string]any)["nil_val"] = "mutated"
			got.Bindings["int_any_map"].(map[int]any)[1] = "mutated"
			got.Bindings["err_slice"].([]error)[0] = boom
			if err := gateRepo.UpsertGate(txCtx, got); err != nil {
				return err
			}
			return boom
		})
		if !errors.Is(err, boom) {
			t.Fatalf("expected boom, got %v", err)
		}
		assertKept("after rollback")
	})
}

func TestMemStores_DirectoryProfileAndSeedEvents(t *testing.T) {
	ctx := context.Background()
	es := NewMemEventStore()
	es.SeedEvents(auditstore.EventEnvelope{
		EventID:          "evt-seed-1",
		BUID:             "bu-alpha",
		AggregateType:    decision.AggregateTypeDecisionNode,
		AggregateID:      "node-seed",
		AggregateVersion: 1,
		EventType:        "DecisionNodeProposed",
	})
	aggEvents, err := es.ListAggregateEvents(ctx, decision.AggregateTypeDecisionNode, "node-seed")
	if err != nil || len(aggEvents) != 1 || aggEvents[0].EventID != "evt-seed-1" {
		t.Fatalf("ListAggregateEvents after SeedEvents = (%+v, %v)", aggEvents, err)
	}

	dir := NewMemDirectoryStore(identity.DirectoryUser{
		UserID:          "usr-1",
		Email:           "u1@example.com",
		Roles:           []identity.Role{identity.RoleBuilder},
		BUIDs:           []string{"bu-alpha"},
		RevocationEpoch: 1,
	})
	if u, err := dir.LookupByEmail(ctx, "u1@example.com"); err != nil || u.UserID != "usr-1" {
		t.Fatalf("LookupByEmail = (%+v, %v)", u, err)
	}
	if epoch, err := dir.SetDisabled(ctx, "usr-1", true); err != nil || epoch != 2 {
		t.Fatalf("SetDisabled = (%d, %v)", epoch, err)
	}
	if rev, err := dir.IsRevoked(ctx, "usr-1", 1); err != nil || !rev {
		t.Fatalf("IsRevoked = (%v, %v), want true", rev, err)
	}

	profiles := NewMemProfileStore()
	if err := profiles.Upsert(ctx, agent.Profile{UserID: "usr-1", AgentType: agent.AgentCodex}); err != nil {
		t.Fatalf("Upsert profile: %v", err)
	}
	if p, err := profiles.Get(ctx, "usr-1"); err != nil || p.AgentType != agent.AgentCodex {
		t.Fatalf("Get profile = (%+v, %v)", p, err)
	}

	if chunks, err := (NoopKnowledgeIndex{}).SearchPermitted(ctx, collab.ACLScope{}, "q", 5); err != nil || len(chunks) != 0 {
		t.Fatalf("NoopKnowledgeIndex = (%+v, %v)", chunks, err)
	}
}
