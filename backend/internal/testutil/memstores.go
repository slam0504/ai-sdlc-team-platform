package testutil

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"sync"

	"github.com/slam0504/go-ddd-core/ports/database"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// RollbackTarget captures and restores in-memory state when a simulated transaction fails.
type RollbackTarget interface {
	Snapshot() func()
}

// MemTxManager is a thread-safe in-memory database.TxManager with optional rollback targets.
// Transactions are serialized under txMu (lock order: txMu -> store.mu) so concurrent failing
// transactions never clobber committed writes from another transaction.
type MemTxManager struct {
	txMu    sync.Mutex
	targets []RollbackTarget
}

var _ database.TxManager = (*MemTxManager)(nil)

// NewMemTxManager returns an in-memory TxManager that rolls back all provided targets on error.
func NewMemTxManager(targets ...RollbackTarget) *MemTxManager {
	return &MemTxManager{targets: targets}
}

func (m *MemTxManager) WithinTx(ctx context.Context, fn database.TxFunc) error {
	if fn == nil {
		return nil
	}
	m.txMu.Lock()
	defer m.txMu.Unlock()

	restores := make([]func(), 0, len(m.targets))
	for _, target := range m.targets {
		if target != nil {
			restores = append(restores, target.Snapshot())
		}
	}
	if err := fn(ctx); err != nil {
		for i := len(restores) - 1; i >= 0; i-- {
			restores[i]()
		}
		return err
	}
	return nil
}

// MemEventStore is a thread-safe in-memory auditstore.EventStore enforcing optimistic concurrency.
type MemEventStore struct {
	mu                 sync.Mutex
	seq                int64
	events             []auditstore.EventEnvelope
	relaxedInitialZero bool
}

var _ auditstore.EventStore = (*MemEventStore)(nil)

// NewMemEventStore constructs a thread-safe in-memory EventStore.
func NewMemEventStore() *MemEventStore {
	return &MemEventStore{}
}

// SetRelaxedInitialVersion allows appending ExpectedVersion > 0 when no events exist yet
// for an aggregate (useful when tests seed projection rows without prior event history).
func (m *MemEventStore) SetRelaxedInitialVersion(relaxed bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.relaxedInitialZero = relaxed
}

func (m *MemEventStore) Snapshot() func() {
	m.mu.Lock()
	origSeq := m.seq
	origEvents := cloneEventEnvelopes(m.events)
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		m.seq = origSeq
		m.events = cloneEventEnvelopes(origEvents)
		m.mu.Unlock()
	}
}

func (m *MemEventStore) Append(_ context.Context, in auditstore.AppendInput) (auditstore.EventEnvelope, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var maxVer int64
	var seen bool
	for _, ev := range m.events {
		if ev.AggregateID == in.AggregateID && (in.AggregateType == "" || ev.AggregateType == "" || ev.AggregateType == in.AggregateType) {
			seen = true
			if ev.AggregateVersion > maxVer {
				maxVer = ev.AggregateVersion
			}
		}
	}
	if (seen || !m.relaxedInitialZero) && maxVer != in.ExpectedVersion {
		return auditstore.EventEnvelope{}, &auditstore.ConcurrencyConflictError{
			AggregateID:     in.AggregateID,
			ExpectedVersion: in.ExpectedVersion,
			CurrentVersion:  maxVer,
		}
	}

	m.seq++
	nextVer := in.ExpectedVersion + 1
	if seen {
		nextVer = maxVer + 1
	}
	env := auditstore.EventEnvelope{
		EventSeq:         m.seq,
		EventID:          in.EventID,
		BUID:             in.BUID,
		AggregateType:    in.AggregateType,
		AggregateID:      in.AggregateID,
		AggregateVersion: nextVer,
		EventType:        in.EventType,
		SchemaVersion:    in.SchemaVersion,
		OccurredAt:       in.OccurredAt,
		Actor:            in.Actor,
		CausationID:      in.CausationID,
		CorrelationID:    in.CorrelationID,
		PIIClass:         in.PIIClass,
		Payload:          slices.Clone(in.Payload),
	}
	m.events = append(m.events, env)
	return cloneEventEnvelope(env), nil
}

func (m *MemEventStore) ListEvents(_ context.Context, buID string, limit int) ([]auditstore.EventEnvelope, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]auditstore.EventEnvelope, 0, len(m.events))
	for _, ev := range m.events {
		if buID == "" || ev.BUID == buID {
			out = append(out, cloneEventEnvelope(ev))
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemEventStore) ListAggregateEvents(_ context.Context, aggType, aggID string) ([]auditstore.EventEnvelope, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []auditstore.EventEnvelope
	for _, ev := range m.events {
		if ev.AggregateType == aggType && ev.AggregateID == aggID {
			out = append(out, cloneEventEnvelope(ev))
		}
	}
	return out, nil
}

func (m *MemEventStore) ReadChainHead(context.Context) (auditstore.ChainHead, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return auditstore.ChainHead{StreamID: "global", LastEventSeq: m.seq}, nil
}

func (m *MemEventStore) VerifyHashChain(context.Context) (auditstore.ChainVerificationResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return auditstore.ChainVerificationResult{
		Valid:        true,
		TotalEvents:  int64(len(m.events)),
		LastEventSeq: m.seq,
	}, nil
}

// Events returns a snapshot copy of all appended events for test assertions.
func (m *MemEventStore) Events() []auditstore.EventEnvelope {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneEventEnvelopes(m.events)
}

// SeedEvents pre-populates event history (e.g. aggregate events for author resolution tests).
func (m *MemEventStore) SeedEvents(events ...auditstore.EventEnvelope) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ev := range events {
		if ev.EventSeq <= m.seq {
			m.seq++
			if ev.EventSeq == 0 {
				ev.EventSeq = m.seq
			}
		} else {
			m.seq = ev.EventSeq
		}
		m.events = append(m.events, cloneEventEnvelope(ev))
	}
}

// MemIdemStore is a thread-safe in-memory auditstore.IdempotencyStore.
type MemIdemStore struct {
	mu   sync.Mutex
	recs map[auditstore.IdempotencyKey]auditstore.IdempotencyRecord
}

var _ auditstore.IdempotencyStore = (*MemIdemStore)(nil)

// NewMemIdemStore constructs a thread-safe in-memory IdempotencyStore.
func NewMemIdemStore() *MemIdemStore {
	return &MemIdemStore{recs: make(map[auditstore.IdempotencyKey]auditstore.IdempotencyRecord)}
}

func (s *MemIdemStore) Snapshot() func() {
	s.mu.Lock()
	orig := cloneIdemMap(s.recs)
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		s.recs = cloneIdemMap(orig)
		s.mu.Unlock()
	}
}

func (s *MemIdemStore) LockScope(context.Context, auditstore.IdempotencyKey) error { return nil }

func (s *MemIdemStore) Get(_ context.Context, key auditstore.IdempotencyKey) (auditstore.IdempotencyRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.recs[key]
	if !ok {
		return auditstore.IdempotencyRecord{}, false, nil
	}
	return cloneIdempotencyRecord(rec), true, nil
}

func (s *MemIdemStore) Save(_ context.Context, rec auditstore.IdempotencyRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recs[rec.Scope] = cloneIdempotencyRecord(rec)
	return nil
}

// MemDecisionRepo is a thread-safe in-memory auditstore.DecisionRepository.
type MemDecisionRepo struct {
	mu        sync.Mutex
	bus       map[string]auditstore.BusinessUnitView
	nodes     map[string]auditstore.DecisionNodeView
	edges     map[decision.EdgeID]decision.ImpactEdge
	edgeOrder []decision.EdgeID
}

var _ auditstore.DecisionRepository = (*MemDecisionRepo)(nil)

// NewMemDecisionRepo constructs a thread-safe in-memory DecisionRepository.
func NewMemDecisionRepo() *MemDecisionRepo {
	return &MemDecisionRepo{
		bus:   make(map[string]auditstore.BusinessUnitView),
		nodes: make(map[string]auditstore.DecisionNodeView),
		edges: make(map[decision.EdgeID]decision.ImpactEdge),
	}
}

func nodeKey(buID string, nodeID decision.NodeID) string {
	return buID + ":" + string(nodeID)
}

func (r *MemDecisionRepo) Snapshot() func() {
	r.mu.Lock()
	origBUs := maps.Clone(r.bus)
	origNodes := cloneNodeMap(r.nodes)
	origEdges := maps.Clone(r.edges)
	origOrder := slices.Clone(r.edgeOrder)
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		r.bus = maps.Clone(origBUs)
		r.nodes = cloneNodeMap(origNodes)
		r.edges = maps.Clone(origEdges)
		r.edgeOrder = slices.Clone(origOrder)
		r.mu.Unlock()
	}
}

func (r *MemDecisionRepo) UpsertBusinessUnit(_ context.Context, bu auditstore.BusinessUnitView) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bus[bu.BUID] = bu
	return nil
}

func (r *MemDecisionRepo) ListBusinessUnits(_ context.Context, permitted []string) ([]auditstore.BusinessUnitView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]auditstore.BusinessUnitView, 0, len(permitted))
	for _, id := range permitted {
		if bu, ok := r.bus[id]; ok {
			out = append(out, bu)
		}
	}
	return out, nil
}

func (r *MemDecisionRepo) GetBusinessUnit(_ context.Context, buID string) (auditstore.BusinessUnitView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	bu, ok := r.bus[buID]
	if !ok {
		return auditstore.BusinessUnitView{}, auditstore.ErrNotFound
	}
	return bu, nil
}

func (r *MemDecisionRepo) UpsertNode(_ context.Context, node auditstore.DecisionNodeView) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nodes[nodeKey(node.BUID, node.NodeID)] = cloneDecisionNodeView(node)
	return nil
}

func (r *MemDecisionRepo) GetNode(_ context.Context, buID string, nodeID decision.NodeID) (auditstore.DecisionNodeView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n, ok := r.nodes[nodeKey(buID, nodeID)]
	if !ok {
		return auditstore.DecisionNodeView{}, auditstore.ErrNotFound
	}
	return cloneDecisionNodeView(n), nil
}

func (r *MemDecisionRepo) ListNodes(_ context.Context, buID string) ([]auditstore.DecisionNodeView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []auditstore.DecisionNodeView
	for _, n := range r.nodes {
		if n.BUID == buID {
			out = append(out, cloneDecisionNodeView(n))
		}
	}
	return out, nil
}

func (r *MemDecisionRepo) UpsertEdge(_ context.Context, edge decision.ImpactEdge, _ int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.edges[edge.ID]; !exists {
		r.edgeOrder = append(r.edgeOrder, edge.ID)
	}
	r.edges[edge.ID] = edge
	return nil
}

func (r *MemDecisionRepo) ListEdges(_ context.Context, buID string) ([]decision.ImpactEdge, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []decision.ImpactEdge
	for _, id := range r.edgeOrder {
		e := r.edges[id]
		if e.BUID == buID {
			out = append(out, e)
		}
	}
	return out, nil
}

func (r *MemDecisionRepo) ListDownstreamEdges(_ context.Context, buID string, upstreamNodeID decision.NodeID) ([]decision.ImpactEdge, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []decision.ImpactEdge
	for _, id := range r.edgeOrder {
		e := r.edges[id]
		if e.BUID != buID || !e.IsActive {
			continue
		}
		if (e.TargetNodeID == upstreamNodeID && (e.EdgeType == decision.EdgeDependsOn || e.EdgeType == decision.EdgeImplements)) ||
			(e.SourceNodeID == upstreamNodeID && e.EdgeType == decision.EdgeSupports) {
			out = append(out, e)
		}
	}
	return out, nil
}

// MemGateRepo is a thread-safe in-memory auditstore.GateRepository.
type MemGateRepo struct {
	mu     sync.Mutex
	gates  map[gate.GateDecisionID]auditstore.GateDecisionView
	order  []gate.GateDecisionID
	OnLock func(targetType, targetID string)
}

var _ auditstore.GateRepository = (*MemGateRepo)(nil)

// NewMemGateRepo constructs a thread-safe in-memory GateRepository.
func NewMemGateRepo() *MemGateRepo {
	return &MemGateRepo{gates: make(map[gate.GateDecisionID]auditstore.GateDecisionView)}
}

func (r *MemGateRepo) Snapshot() func() {
	r.mu.Lock()
	origGates := cloneGateMap(r.gates)
	origOrder := slices.Clone(r.order)
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		r.gates = cloneGateMap(origGates)
		r.order = slices.Clone(origOrder)
		r.mu.Unlock()
	}
}

func (r *MemGateRepo) LockTargetForDecision(_ context.Context, targetType, targetID string) error {
	r.mu.Lock()
	cb := r.OnLock
	r.mu.Unlock()
	if cb != nil {
		cb(targetType, targetID)
	}
	return nil
}

func (r *MemGateRepo) UpsertGate(_ context.Context, gd auditstore.GateDecisionView) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.gates[gd.GateDecisionID]; !exists {
		r.order = append(r.order, gd.GateDecisionID)
	}
	r.gates[gd.GateDecisionID] = cloneGateDecisionView(gd)
	return nil
}

func (r *MemGateRepo) GetGate(_ context.Context, buID string, id gate.GateDecisionID) (auditstore.GateDecisionView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	gd, ok := r.gates[id]
	if !ok || gd.BUID != buID {
		return auditstore.GateDecisionView{}, auditstore.ErrNotFound
	}
	return cloneGateDecisionView(gd), nil
}

func (r *MemGateRepo) ListGates(_ context.Context, buID string) ([]auditstore.GateDecisionView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []auditstore.GateDecisionView
	for _, id := range r.order {
		gd := r.gates[id]
		if gd.BUID == buID {
			out = append(out, cloneGateDecisionView(gd))
		}
	}
	return out, nil
}

func (r *MemGateRepo) FindLatestActiveGate(_ context.Context, buID, targetID string, gateID gate.GateID) (auditstore.GateDecisionView, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := len(r.order) - 1; i >= 0; i-- {
		gd := r.gates[r.order[i]]
		if gd.BUID == buID && gd.TargetAggregateID == targetID && gd.GateID == gateID && gd.State == gate.StateActive {
			return cloneGateDecisionView(gd), true, nil
		}
	}
	return auditstore.GateDecisionView{}, false, nil
}

func (r *MemGateRepo) ListGatesForTarget(_ context.Context, buID, targetID string) ([]auditstore.GateDecisionView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []auditstore.GateDecisionView
	for _, id := range r.order {
		gd := r.gates[id]
		if gd.BUID == buID && gd.TargetAggregateID == targetID {
			out = append(out, cloneGateDecisionView(gd))
		}
	}
	return out, nil
}

func cloneEventEnvelope(ev auditstore.EventEnvelope) auditstore.EventEnvelope {
	ev.Payload = slices.Clone(ev.Payload)
	return ev
}

func cloneEventEnvelopes(src []auditstore.EventEnvelope) []auditstore.EventEnvelope {
	if src == nil {
		return nil
	}
	out := make([]auditstore.EventEnvelope, len(src))
	for i, ev := range src {
		out[i] = cloneEventEnvelope(ev)
	}
	return out
}

func cloneIdempotencyRecord(rec auditstore.IdempotencyRecord) auditstore.IdempotencyRecord {
	rec.ResponseBody = slices.Clone(rec.ResponseBody)
	return rec
}

func cloneIdemMap(src map[auditstore.IdempotencyKey]auditstore.IdempotencyRecord) map[auditstore.IdempotencyKey]auditstore.IdempotencyRecord {
	if src == nil {
		return nil
	}
	out := make(map[auditstore.IdempotencyKey]auditstore.IdempotencyRecord, len(src))
	for k, v := range src {
		out[k] = cloneIdempotencyRecord(v)
	}
	return out
}

func cloneDecisionNodeView(n auditstore.DecisionNodeView) auditstore.DecisionNodeView {
	n.WhyRefs = slices.Clone(n.WhyRefs)
	n.Rules = slices.Clone(n.Rules)
	n.CornerCases = slices.Clone(n.CornerCases)
	return n
}

func cloneNodeMap(src map[string]auditstore.DecisionNodeView) map[string]auditstore.DecisionNodeView {
	if src == nil {
		return nil
	}
	out := make(map[string]auditstore.DecisionNodeView, len(src))
	for k, v := range src {
		out[k] = cloneDecisionNodeView(v)
	}
	return out
}

func cloneGateDecisionView(gd auditstore.GateDecisionView) auditstore.GateDecisionView {
	gd.RequiredRoles = slices.Clone(gd.RequiredRoles)
	gd.MandatoryRoles = slices.Clone(gd.MandatoryRoles)
	gd.Approvals = slices.Clone(gd.Approvals)
	gd.Bindings = cloneAnyMap(gd.Bindings)
	return gd
}

func cloneGateMap(src map[gate.GateDecisionID]auditstore.GateDecisionView) map[gate.GateDecisionID]auditstore.GateDecisionView {
	if src == nil {
		return nil
	}
	out := make(map[gate.GateDecisionID]auditstore.GateDecisionView, len(src))
	for k, v := range src {
		out[k] = cloneGateDecisionView(v)
	}
	return out
}

func cloneAnyMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = cloneAnyValue(v)
	}
	return out
}

func cloneAnyValue(v any) any {
	if v == nil {
		return nil
	}
	switch val := v.(type) {
	case map[string]any:
		return cloneAnyMap(val)
	case []any:
		if val == nil {
			return ([]any)(nil)
		}
		out := make([]any, len(val))
		for i, elem := range val {
			out[i] = cloneAnyValue(elem)
		}
		return out
	case []string:
		return slices.Clone(val)
	case []byte:
		return slices.Clone(val)
	case []int:
		return slices.Clone(val)
	case []int64:
		return slices.Clone(val)
	case []float64:
		return slices.Clone(val)
	case []bool:
		return slices.Clone(val)
	default:
		rv := reflect.ValueOf(v)
		switch rv.Kind() {
		case reflect.Slice:
			if rv.IsNil() {
				return v
			}
			cp := reflect.MakeSlice(rv.Type(), rv.Len(), rv.Len())
			elemType := rv.Type().Elem()
			for i := 0; i < rv.Len(); i++ {
				cp.Index(i).Set(reflectValueForType(cloneAnyValue(rv.Index(i).Interface()), elemType))
			}
			return cp.Interface()
		case reflect.Map:
			if rv.IsNil() {
				return v
			}
			cp := reflect.MakeMapWithSize(rv.Type(), rv.Len())
			keyType := rv.Type().Key()
			elemType := rv.Type().Elem()
			iter := rv.MapRange()
			for iter.Next() {
				keyVal := reflectValueForType(cloneAnyValue(iter.Key().Interface()), keyType)
				elemVal := reflectValueForType(cloneAnyValue(iter.Value().Interface()), elemType)
				cp.SetMapIndex(keyVal, elemVal)
			}
			return cp.Interface()
		default:
			return v
		}
	}
}

func reflectValueForType(cloned any, targetType reflect.Type) reflect.Value {
	if cloned == nil {
		return reflect.Zero(targetType)
	}
	rv := reflect.ValueOf(cloned)
	if rv.Type().AssignableTo(targetType) {
		return rv
	}
	if rv.Type().ConvertibleTo(targetType) {
		return rv.Convert(targetType)
	}
	return reflect.Zero(targetType)
}
