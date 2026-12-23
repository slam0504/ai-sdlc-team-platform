package agentbridge_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/directory"
)

type memTxManager struct{}

func (memTxManager) WithinTx(ctx context.Context, fn database.TxFunc) error {
	return fn(ctx)
}

var _ database.TxManager = memTxManager{}

type memProfileStore struct {
	profiles map[string]agent.Profile
}

func (s *memProfileStore) Get(_ context.Context, userID string) (agent.Profile, error) {
	p, ok := s.profiles[userID]
	if !ok {
		return agent.Profile{}, portsagent.ErrNotFound
	}
	return p, nil
}

func (s *memProfileStore) Upsert(_ context.Context, p agent.Profile) error {
	s.profiles[p.UserID] = p
	return nil
}

type stubRenderer struct{}

func (stubRenderer) Render(
	profile agent.Profile,
	node auditstore.DecisionNodeView,
	edges []agent.EdgeSummary,
	gates []agent.GateStatusSummary,
	mcpEndpoint string,
	now time.Time,
) (agent.HandoffPackage, error) {
	return agent.HandoffPackage{
		AgentType:        profile.AgentType,
		ConfigFileName:   ".mcp.json",
		ConfigSnippet:    "{}",
		CommandTemplate:  "claude /goal",
		BUID:             node.BUID,
		NodeID:           string(node.NodeID),
		NodeType:         string(node.NodeType),
		Title:            node.Title,
		Summary:          node.Summary,
		LifecycleState:   string(node.LifecycleState),
		AggregateVersion: node.AggregateVersion,
		Rules:            node.Rules,
		CornerCases:      node.CornerCases,
		RelatedEdges:     edges,
		Gates:            gates,
		MCPEndpoint:      mcpEndpoint,
		OutputFormat:     profile.OutputFormat,
		WorkBrief:        node.Title,
		GeneratedAt:      now,
	}, nil
}

type memEventStore struct {
	events []auditstore.EventEnvelope
}

func (s *memEventStore) Append(_ context.Context, in auditstore.AppendInput) (auditstore.EventEnvelope, error) {
	var maxVer int64
	for _, ev := range s.events {
		if ev.AggregateID == in.AggregateID && ev.AggregateVersion > maxVer {
			maxVer = ev.AggregateVersion
		}
	}
	if maxVer != in.ExpectedVersion {
		return auditstore.EventEnvelope{}, &auditstore.ConcurrencyConflictError{
			AggregateID:     in.AggregateID,
			ExpectedVersion: in.ExpectedVersion,
			CurrentVersion:  maxVer,
		}
	}
	seq := int64(len(s.events) + 1)
	env := auditstore.EventEnvelope{
		EventSeq:         seq,
		EventID:          in.EventID,
		BUID:             in.BUID,
		AggregateType:    in.AggregateType,
		AggregateID:      in.AggregateID,
		AggregateVersion: maxVer + 1,
		EventType:        in.EventType,
		SchemaVersion:    in.SchemaVersion,
		OccurredAt:       in.OccurredAt,
		Actor:            in.Actor,
		Payload:          in.Payload,
	}
	s.events = append(s.events, env)
	return env, nil
}

func (s *memEventStore) ListEvents(_ context.Context, buID string, limit int) ([]auditstore.EventEnvelope, error) {
	var out []auditstore.EventEnvelope
	for _, ev := range s.events {
		if buID == "" || ev.BUID == buID {
			out = append(out, ev)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *memEventStore) ListAggregateEvents(_ context.Context, aggType, aggID string) ([]auditstore.EventEnvelope, error) {
	var out []auditstore.EventEnvelope
	for _, ev := range s.events {
		if ev.AggregateType == aggType && ev.AggregateID == aggID {
			out = append(out, ev)
		}
	}
	return out, nil
}

func (s *memEventStore) ReadChainHead(context.Context) (auditstore.ChainHead, error) {
	return auditstore.ChainHead{StreamID: "global", LastEventSeq: int64(len(s.events))}, nil
}

func (s *memEventStore) VerifyHashChain(context.Context) (auditstore.ChainVerificationResult, error) {
	return auditstore.ChainVerificationResult{Valid: true, TotalEvents: int64(len(s.events))}, nil
}

type memIdemStore struct {
	recs map[auditstore.IdempotencyKey]auditstore.IdempotencyRecord
}

func (s *memIdemStore) LockScope(context.Context, auditstore.IdempotencyKey) error { return nil }
func (s *memIdemStore) Get(_ context.Context, key auditstore.IdempotencyKey) (auditstore.IdempotencyRecord, bool, error) {
	r, ok := s.recs[key]
	return r, ok, nil
}
func (s *memIdemStore) Save(_ context.Context, rec auditstore.IdempotencyRecord) error {
	s.recs[rec.Scope] = rec
	return nil
}

type memDecisionRepo struct {
	bus   map[string]auditstore.BusinessUnitView
	nodes map[string]auditstore.DecisionNodeView
	edges map[decision.EdgeID]decision.ImpactEdge
}

func (r *memDecisionRepo) UpsertBusinessUnit(_ context.Context, bu auditstore.BusinessUnitView) error {
	r.bus[bu.BUID] = bu
	return nil
}

func (r *memDecisionRepo) ListBusinessUnits(_ context.Context, permitted []string) ([]auditstore.BusinessUnitView, error) {
	var out []auditstore.BusinessUnitView
	for _, id := range permitted {
		if bu, ok := r.bus[id]; ok {
			out = append(out, bu)
		}
	}
	return out, nil
}

func (r *memDecisionRepo) GetBusinessUnit(_ context.Context, buID string) (auditstore.BusinessUnitView, error) {
	bu, ok := r.bus[buID]
	if !ok {
		return auditstore.BusinessUnitView{}, auditstore.ErrNotFound
	}
	return bu, nil
}

func (r *memDecisionRepo) UpsertNode(_ context.Context, n auditstore.DecisionNodeView) error {
	r.nodes[n.BUID+":"+string(n.NodeID)] = n
	return nil
}

func (r *memDecisionRepo) GetNode(_ context.Context, buID string, nodeID decision.NodeID) (auditstore.DecisionNodeView, error) {
	n, ok := r.nodes[buID+":"+string(nodeID)]
	if !ok {
		return auditstore.DecisionNodeView{}, auditstore.ErrNotFound
	}
	return n, nil
}

func (r *memDecisionRepo) ListNodes(_ context.Context, buID string) ([]auditstore.DecisionNodeView, error) {
	var out []auditstore.DecisionNodeView
	for _, n := range r.nodes {
		if n.BUID == buID {
			out = append(out, n)
		}
	}
	return out, nil
}

func (r *memDecisionRepo) UpsertEdge(_ context.Context, e decision.ImpactEdge, _ int64) error {
	r.edges[e.ID] = e
	return nil
}

func (r *memDecisionRepo) ListEdges(_ context.Context, buID string) ([]decision.ImpactEdge, error) {
	var out []decision.ImpactEdge
	for _, e := range r.edges {
		if e.BUID == buID {
			out = append(out, e)
		}
	}
	return out, nil
}

func (r *memDecisionRepo) ListDownstreamEdges(ctx context.Context, buID string, _ decision.NodeID) ([]decision.ImpactEdge, error) {
	return r.ListEdges(ctx, buID)
}

type memGateRepo struct {
	gates  map[gate.GateDecisionID]auditstore.GateDecisionView
	onLock func(targetType, targetID string)
}

func (r *memGateRepo) LockTargetForDecision(_ context.Context, targetType, targetID string) error {
	if r.onLock != nil {
		r.onLock(targetType, targetID)
	}
	return nil
}
func (r *memGateRepo) UpsertGate(_ context.Context, gd auditstore.GateDecisionView) error {
	r.gates[gd.GateDecisionID] = gd
	return nil
}
func (r *memGateRepo) GetGate(_ context.Context, buID string, id gate.GateDecisionID) (auditstore.GateDecisionView, error) {
	g, ok := r.gates[id]
	if !ok || g.BUID != buID {
		return auditstore.GateDecisionView{}, auditstore.ErrNotFound
	}
	return g, nil
}
func (r *memGateRepo) ListGates(_ context.Context, buID string) ([]auditstore.GateDecisionView, error) {
	var out []auditstore.GateDecisionView
	for _, g := range r.gates {
		if g.BUID == buID {
			out = append(out, g)
		}
	}
	return out, nil
}
func (r *memGateRepo) FindLatestActiveGate(_ context.Context, buID, targetID string, gateID gate.GateID) (auditstore.GateDecisionView, bool, error) {
	for _, g := range r.gates {
		if g.BUID == buID && g.TargetAggregateID == targetID && g.GateID == gateID && g.State == gate.StateActive {
			return g, true, nil
		}
	}
	return auditstore.GateDecisionView{}, false, nil
}
func (r *memGateRepo) ListGatesForTarget(_ context.Context, buID, targetID string) ([]auditstore.GateDecisionView, error) {
	var out []auditstore.GateDecisionView
	for _, g := range r.gates {
		if g.BUID == buID && g.TargetAggregateID == targetID {
			out = append(out, g)
		}
	}
	return out, nil
}

type memDirStore struct{}

func (memDirStore) LookupByEmail(context.Context, string) (identity.DirectoryUser, error) {
	return identity.DirectoryUser{}, directory.ErrUserNotFound
}
func (memDirStore) LookupByUserID(context.Context, string) (identity.DirectoryUser, error) {
	return identity.DirectoryUser{}, directory.ErrUserNotFound
}
func (memDirStore) ListUsers(context.Context) ([]identity.DirectoryUser, error) { return nil, nil }
func (memDirStore) UpsertUser(context.Context, identity.DirectoryUser) error    { return nil }
func (memDirStore) SetDisabled(context.Context, string, bool) (int64, error)    { return 0, nil }
func (memDirStore) IsRevoked(context.Context, string, int64) (bool, error)      { return false, nil }

type unitHarness struct {
	svc      *appagent.Service
	es       *memEventStore
	decRepo  *memDecisionRepo
	gateRepo *memGateRepo
}

func newUnitHarness() *unitHarness {
	seq := 0
	gen := idgen.GeneratorFunc(func() string {
		seq++
		return fmt.Sprintf("01JABCDEFGHJKMNPQRSTVWXY%02d", seq)
	})
	es := &memEventStore{}
	idem := &memIdemStore{recs: map[auditstore.IdempotencyKey]auditstore.IdempotencyRecord{}}
	decRepo := &memDecisionRepo{
		bus: map[string]auditstore.BusinessUnitView{
			"bu-alpha": {BUID: "bu-alpha", Name: "Alpha", VisibilityGroup: "grp-alpha-core"},
			"bu-beta":  {BUID: "bu-beta", Name: "Beta", VisibilityGroup: "grp-beta-core"},
		},
		nodes: map[string]auditstore.DecisionNodeView{},
		edges: map[decision.EdgeID]decision.ImpactEdge{},
	}
	gateRepo := &memGateRepo{gates: map[gate.GateDecisionID]auditstore.GateDecisionView{}}
	matrix := gate.PolicyMatrix{
		DefaultDecision: "deny",
		Rules: map[gate.GateID]gate.PolicyRule{
			gate.Gate1: {
				GateID:               gate.Gate1,
				RequiredRoles:        []identity.Role{identity.RoleBuilder, identity.RoleBUOwner},
				RequiredBindings:     []string{"spec_manifest", "base_commit"},
				MinApprovers:         1,
				ForbidAuthorApproval: true,
				Expiry:               72 * time.Hour,
			},
			gate.Gate3: {
				GateID:               gate.Gate3,
				RequiredRoles:        []identity.Role{identity.RoleBuilder, identity.RoleOperations},
				RequiredBindings:     []string{"taskrun_snapshot", "implementation_evidence_set", "required_check_manifest", "review_section", "oracle_surface"},
				MinApprovers:         1,
				ForbidAuthorApproval: true,
				Expiry:               48 * time.Hour,
			},
		},
	}
	decSvc := appdecision.NewService(memTxManager{}, es, decRepo, gen, gen)
	gateSvc := appgate.NewService(memTxManager{}, es, gateRepo, decRepo, memDirStore{}, matrix, gen, gen)
	svc := appagent.NewService(
		&memProfileStore{profiles: map[string]agent.Profile{}},
		stubRenderer{},
		memTxManager{},
		es,
		idem,
		decRepo,
		gateRepo,
		decSvc,
		gateSvc,
		gen,
		"http://localhost:8080/mcp",
	)
	return &unitHarness{svc: svc, es: es, decRepo: decRepo, gateRepo: gateRepo}
}

func mcpBuilder() identity.Principal {
	return identity.Principal{
		UserID:      "tok-1",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha-core"},
		IsAgent:     true,
		OwnerUserID: "usr-alpha-builder",
		Via:         identity.ViaMCP,
		TokenID:     "tok-1",
		Scopes:      []string{"mcp:read", "mcp:write"},
	}
}

func TestService_ProfileAndACLGuards(t *testing.T) {
	h := newUnitHarness()
	ctx := context.Background()

	human := identity.Principal{
		UserID: "usr-alpha-builder",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
		Via:    identity.ViaWeb,
	}

	prof, err := h.svc.GetProfile(ctx, human)
	if err != nil || prof.AgentType != agent.AgentClaudeCode {
		t.Fatalf("GetProfile default: %+v err=%v", prof, err)
	}

	for _, bad := range []identity.Principal{
		mcpBuilder(),
		{UserID: "usr-auditor", Roles: []identity.Role{identity.RoleAuditor}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}},
		{UserID: "usr-admin", Roles: []identity.Role{identity.RolePlatformAdmin}, BUIDs: []string{"bu-alpha"}, Groups: []string{"grp-alpha-core"}},
	} {
		if _, err := h.svc.UpdateProfile(ctx, bad, appagent.UpdateProfileCommand{AgentType: "codex"}); errorsx.CodeOf(err) != errorsx.CodeForbidden {
			t.Fatalf("UpdateProfile(%s) code = %v, want forbidden", bad.UserID, errorsx.CodeOf(err))
		}
	}

	// Blank-padded BU must be ignored
	padded := human
	padded.BUIDs = []string{" bu-alpha "}
	bus, err := h.svc.ListPermittedBusinessUnits(ctx, padded)
	if err != nil || len(bus) != 0 {
		t.Fatalf("padded BU list = %+v err=%v, want empty", bus, err)
	}

	// Visibility group mismatch must deny handoff
	_ = h.decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID:           "node-exec-1",
		BUID:             "bu-alpha",
		NodeType:         decision.NodeStrategy,
		LifecycleState:   decision.StateActive,
		AggregateVersion: 1,
		Title:            "Exec",
		Summary:          "Exec",
		VisibilityGroup:  "grp-exec",
	})
	if _, err := h.svc.BuildHandoff(ctx, human, "bu-alpha", "node-exec-1", ""); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("BuildHandoff visibility group mismatch code = %v, want forbidden", errorsx.CodeOf(err))
	}
}

func TestService_MCPGateExpiryVersionAndIdempotency(t *testing.T) {
	h := newUnitHarness()
	ctx := context.Background()
	p := mcpBuilder()

	node := auditstore.DecisionNodeView{
		NodeID:           "node-spec-1",
		BUID:             "bu-alpha",
		NodeType:         decision.NodeSpec,
		LifecycleState:   decision.StateActive,
		RiskTier:         decision.RiskHigh,
		AggregateVersion: 2,
		Title:            "Spec 1",
		Summary:          "Summary 1",
		OwnerUserID:      "usr-alpha-builder",
		OwnerRole:        identity.RoleBuilder,
		VisibilityGroup:  "grp-alpha-core",
	}
	_ = h.decRepo.UpsertNode(ctx, node)

	// Expired Gate2 -> rejected
	_ = h.gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID:         "gate-g2-exp",
		BUID:                   "bu-alpha",
		GateID:                 gate.Gate2,
		State:                  gate.StateActive,
		TargetAggregateType:    decision.AggregateTypeDecisionNode,
		TargetAggregateID:      "node-spec-1",
		TargetAggregateVersion: 2,
		ExpiresAt:              time.Now().UTC().Add(-time.Minute),
	})
	_, err := h.svc.GoalStart(ctx, p, appagent.GoalStartCommand{
		BUID:           "bu-alpha",
		PlanLink:       "node-spec-1",
		OwnerUserID:    "usr-alpha-builder",
		IfMatch:        `"2"`,
		IdempotencyKey: uuid.NewString(),
	})
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) || rv.Code != "MISSING_ACTIVE_GATE2" {
		t.Fatalf("GoalStart expired Gate2 err = %v, want MISSING_ACTIVE_GATE2", err)
	}

	// Valid Gate2 + Expired TCA -> GoalStart succeeds, SubmitEvidence & GateRequestApproval fail
	_ = h.gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID:         "gate-g2-ok",
		BUID:                   "bu-alpha",
		GateID:                 gate.Gate2,
		State:                  gate.StateActive,
		TargetAggregateType:    decision.AggregateTypeDecisionNode,
		TargetAggregateID:      "node-spec-1",
		TargetAggregateVersion: 2,
		ExpiresAt:              time.Now().UTC().Add(time.Hour),
	})
	_ = h.gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID:         "gate-tca-exp",
		BUID:                   "bu-alpha",
		GateID:                 gate.GateTCA,
		State:                  gate.StateActive,
		TargetAggregateType:    decision.AggregateTypeDecisionNode,
		TargetAggregateID:      "node-spec-1",
		TargetAggregateVersion: 2,
		ExpiresAt:              time.Now().UTC().Add(-time.Minute),
	})

	startKey := uuid.NewString()
	startCmd := appagent.GoalStartCommand{
		BUID:           "bu-alpha",
		PlanLink:       "bu://bu-alpha/specs/node-spec-1",
		OwnerUserID:    "usr-alpha-builder",
		IfMatch:        `"2"`,
		IdempotencyKey: startKey,
	}
	tr, err := h.svc.GoalStart(ctx, p, startCmd)
	if err != nil {
		t.Fatalf("GoalStart valid Gate2: %v", err)
	}
	tr2, err := h.svc.GoalStart(ctx, p, startCmd)
	if err != nil || tr2.TaskRunID != tr.TaskRunID {
		t.Fatalf("GoalStart idempotent replay mismatch: %+v err=%v", tr2, err)
	}
	startCmd.LeaseSeconds = 99
	if _, err := h.svc.GoalStart(ctx, p, startCmd); !errors.As(err, &rv) || rv.Code != "IDEMPOTENCY_PAYLOAD_MISMATCH" {
		t.Fatalf("GoalStart payload mismatch err = %v", err)
	}

	_, err = h.svc.TaskRunSubmitEvidence(ctx, p, appagent.SubmitEvidenceCommand{
		BUID:                "bu-alpha",
		TaskRunID:           tr.TaskRunID,
		OwnerUserID:         "usr-alpha-builder",
		IfMatch:             `"1"`,
		IdempotencyKey:      uuid.NewString(),
		CommitSHA:           strings.Repeat("a", 40),
		PRRef:               "PR-1",
		OracleSurfaceDigest: "sha256:" + strings.Repeat("b", 64),
	})
	if !errors.As(err, &rv) || rv.Code != "MISSING_ACTIVE_TCA" {
		t.Fatalf("SubmitEvidence expired TCA err = %v, want MISSING_ACTIVE_TCA", err)
	}

	// Valid TCA -> SubmitEvidence and GateRequestApproval succeed
	_ = h.gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID:         "gate-tca-ok",
		BUID:                   "bu-alpha",
		GateID:                 gate.GateTCA,
		State:                  gate.StateActive,
		TargetAggregateType:    decision.AggregateTypeDecisionNode,
		TargetAggregateID:      "node-spec-1",
		TargetAggregateVersion: 2,
		Bindings: map[string]any{
			"gate2_approval": "gate-g2-ok",
			"oracle_surface": "sha256:" + strings.Repeat("b", 64),
		},
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	})
	evRes, err := h.svc.TaskRunSubmitEvidence(ctx, p, appagent.SubmitEvidenceCommand{
		BUID:                "bu-alpha",
		TaskRunID:           tr.TaskRunID,
		OwnerUserID:         "usr-alpha-builder",
		IfMatch:             `"1"`,
		IdempotencyKey:      uuid.NewString(),
		CommitSHA:           strings.Repeat("a", 40),
		PRRef:               "PR-1",
		OracleSurfaceDigest: "sha256:" + strings.Repeat("b", 64),
	})
	if err != nil || evRes.TaskRunVersion != 2 {
		t.Fatalf("SubmitEvidence valid: %+v err=%v", evRes, err)
	}

	g3, err := h.svc.GateRequestApproval(ctx, p, appagent.GateRequestApprovalCommand{
		BUID:                   "bu-alpha",
		TargetGate:             "Gate3",
		TargetAggregateType:    "task_run",
		TargetAggregateID:      tr.TaskRunID,
		TargetAggregateVersion: evRes.TaskRunVersion,
		OwnerUserID:            "usr-alpha-builder",
		IfMatch:                `"0"`,
		IdempotencyKey:         uuid.NewString(),
		Bindings: map[string]string{
			"taskrun_snapshot":            "sha256:1",
			"implementation_evidence_set": "sha256:2",
			"required_check_manifest":     "sha256:3",
			"review_section":              "sha256:4",
			"oracle_surface":              "sha256:" + strings.Repeat("b", 64),
		},
	})
	if err != nil || g3.GateID != "Gate3" || g3.State != "pending" {
		t.Fatalf("GateRequestApproval valid: %+v err=%v", g3, err)
	}

	// Non-empty slice check for lint sanity
	if !slices.Contains([]string{"Gate3"}, g3.GateID) {
		t.Fatalf("unexpected gate id")
	}
	_ = json.RawMessage{}
}

func TestService_MCPWriteIdempotencyReplayDeniedOnGroupRemoval(t *testing.T) {
	h := newUnitHarness()
	ctx := context.Background()
	p := mcpBuilder()

	promise := auditstore.DecisionNodeView{
		NodeID:           "node-promise-1",
		BUID:             "bu-alpha",
		NodeType:         decision.NodePromise,
		LifecycleState:   decision.StateActive,
		AggregateVersion: 1,
		Title:            "Secret Alpha Promise",
		Summary:          "Restricted to grp-alpha-core",
		VisibilityGroup:  "grp-alpha-core",
	}
	_ = h.decRepo.UpsertNode(ctx, promise)

	spec := auditstore.DecisionNodeView{
		NodeID:           "node-spec-1",
		BUID:             "bu-alpha",
		NodeType:         decision.NodeSpec,
		LifecycleState:   decision.StateActive,
		RiskTier:         decision.RiskHigh,
		AggregateVersion: 1,
		Title:            "Secret Alpha Spec",
		Summary:          "Restricted to grp-alpha-core",
		OwnerUserID:      "usr-alpha-builder",
		OwnerRole:        identity.RoleBuilder,
		VisibilityGroup:  "grp-alpha-core",
	}
	_ = h.decRepo.UpsertNode(ctx, spec)
	_ = h.gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID:         "gate-g2-unit",
		BUID:                   "bu-alpha",
		GateID:                 gate.Gate2,
		State:                  gate.StateActive,
		TargetAggregateType:    decision.AggregateTypeDecisionNode,
		TargetAggregateID:      "node-spec-1",
		TargetAggregateVersion: 1,
		ExpiresAt:              time.Now().UTC().Add(time.Hour),
	})
	_ = h.gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID:         "gate-tca-unit",
		BUID:                   "bu-alpha",
		GateID:                 gate.GateTCA,
		State:                  gate.StateActive,
		TargetAggregateType:    decision.AggregateTypeDecisionNode,
		TargetAggregateID:      "node-spec-1",
		TargetAggregateVersion: 1,
		Bindings: map[string]any{
			"gate2_approval": "gate-g2-unit",
			"oracle_surface": "sha256:" + strings.Repeat("b", 64),
		},
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	})

	specCmd := appagent.SpecProposeCommand{
		BUID:            "bu-alpha",
		TargetPromiseID: "node-promise-1",
		InitialState:    "Proposed",
		Title:           "Unit Spec Proposal",
		Summary:         "Unit summary",
		Rules:           []string{"R1"},
		CornerCases:     []string{"C1"},
		WhyRefs:         []appagent.WhyRefInput{{SourceType: "doc", SnapshotCASDigest: "sha256:" + strings.Repeat("1", 64), Summary: "Why"}},
		OwnerUserID:     "usr-alpha-builder",
		IfMatch:         `"0"`,
		IdempotencyKey:  uuid.NewString(),
	}
	if _, err := h.svc.SpecPropose(ctx, p, specCmd); err != nil {
		t.Fatalf("SpecPropose initial: %v", err)
	}

	startCmd := appagent.GoalStartCommand{
		BUID:           "bu-alpha",
		PlanLink:       "node-spec-1",
		OwnerUserID:    "usr-alpha-builder",
		IfMatch:        `"1"`,
		IdempotencyKey: uuid.NewString(),
	}
	tr, err := h.svc.GoalStart(ctx, p, startCmd)
	if err != nil {
		t.Fatalf("GoalStart initial: %v", err)
	}

	evCmd := appagent.SubmitEvidenceCommand{
		BUID:                "bu-alpha",
		TaskRunID:           tr.TaskRunID,
		OwnerUserID:         "usr-alpha-builder",
		IfMatch:             `"1"`,
		IdempotencyKey:      uuid.NewString(),
		CommitSHA:           strings.Repeat("a", 40),
		PRRef:               "PR-10",
		OracleSurfaceDigest: "sha256:" + strings.Repeat("b", 64),
	}
	evRes, err := h.svc.TaskRunSubmitEvidence(ctx, p, evCmd)
	if err != nil {
		t.Fatalf("SubmitEvidence initial: %v", err)
	}

	g3Cmd := appagent.GateRequestApprovalCommand{
		BUID:                   "bu-alpha",
		TargetGate:             "Gate3",
		TargetAggregateType:    "task_run",
		TargetAggregateID:      tr.TaskRunID,
		TargetAggregateVersion: evRes.TaskRunVersion,
		OwnerUserID:            "usr-alpha-builder",
		IfMatch:                `"0"`,
		IdempotencyKey:         uuid.NewString(),
		Bindings: map[string]string{
			"taskrun_snapshot":            "sha256:1",
			"implementation_evidence_set": "sha256:2",
			"required_check_manifest":     "sha256:3",
			"review_section":              "sha256:4",
			"oracle_surface":              "sha256:" + strings.Repeat("b", 64),
		},
	}
	if _, err := h.svc.GateRequestApproval(ctx, p, g3Cmd); err != nil {
		t.Fatalf("GateRequestApproval initial: %v", err)
	}

	// Revoke grp-alpha-core while keeping bu-alpha and builder role
	revoked := p
	revoked.Groups = []string{}

	if _, err := h.svc.SpecPropose(ctx, revoked, specCmd); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("SpecPropose replay after group removal code = %v, want forbidden (%v)", errorsx.CodeOf(err), err)
	}
	if _, err := h.svc.GoalStart(ctx, revoked, startCmd); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("GoalStart replay after group removal code = %v, want forbidden (%v)", errorsx.CodeOf(err), err)
	}
	if _, err := h.svc.TaskRunSubmitEvidence(ctx, revoked, evCmd); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("SubmitEvidence replay after group removal code = %v, want forbidden (%v)", errorsx.CodeOf(err), err)
	}
	if _, err := h.svc.GateRequestApproval(ctx, revoked, g3Cmd); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("GateRequestApproval replay after group removal code = %v, want forbidden (%v)", errorsx.CodeOf(err), err)
	}
}

func TestService_TaskRunLeaseExpiration(t *testing.T) {
	h := newUnitHarness()
	ctx := context.Background()
	p := mcpBuilder()

	baseNow := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	currentNow := baseNow
	h.svc.WithNow(func() time.Time { return currentNow })

	oracleDigest := "sha256:" + strings.Repeat("a", 64)
	_ = h.decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID:           "node-spec-lease",
		BUID:             "bu-alpha",
		NodeType:         decision.NodeSpec,
		LifecycleState:   decision.StateActive,
		RiskTier:         decision.RiskHigh,
		AggregateVersion: 1,
		Title:            "Lease Spec",
		Summary:          "Lease Spec Summary",
		OwnerUserID:      "usr-alpha-builder",
		OwnerRole:        identity.RoleBuilder,
		VisibilityGroup:  "grp-alpha-core",
	})
	_ = h.gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID:         "gate-g2-lease",
		BUID:                   "bu-alpha",
		GateID:                 gate.Gate2,
		State:                  gate.StateActive,
		TargetAggregateType:    decision.AggregateTypeDecisionNode,
		TargetAggregateID:      "node-spec-lease",
		TargetAggregateVersion: 1,
		ExpiresAt:              baseNow.Add(24 * time.Hour),
	})
	_ = h.gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID:         "gate-tca-lease",
		BUID:                   "bu-alpha",
		GateID:                 gate.GateTCA,
		State:                  gate.StateActive,
		TargetAggregateType:    decision.AggregateTypeDecisionNode,
		TargetAggregateID:      "node-spec-lease",
		TargetAggregateVersion: 1,
		Bindings: map[string]any{
			"gate2_approval": "gate-g2-lease",
			"oracle_surface": oracleDigest,
		},
		ExpiresAt: baseNow.Add(24 * time.Hour),
	})

	tr, err := h.svc.GoalStart(ctx, p, appagent.GoalStartCommand{
		BUID:           "bu-alpha",
		PlanLink:       "node-spec-lease",
		OwnerUserID:    "usr-alpha-builder",
		IfMatch:        `"1"`,
		IdempotencyKey: uuid.NewString(),
		LeaseSeconds:   60,
	})
	if err != nil {
		t.Fatalf("GoalStart: %v", err)
	}

	// Advance clock to exact LeaseExpiresAt (and past it): both TaskRunSubmitEvidence and GateRequestApproval must fail closed with 0 events
	for _, ts := range []time.Time{tr.LeaseExpiresAt, tr.LeaseExpiresAt.Add(time.Minute)} {
		currentNow = ts
		beforeEvents := len(h.es.events)

		_, err := h.svc.TaskRunSubmitEvidence(ctx, p, appagent.SubmitEvidenceCommand{
			BUID:                "bu-alpha",
			TaskRunID:           tr.TaskRunID,
			OwnerUserID:         "usr-alpha-builder",
			IfMatch:             `"1"`,
			IdempotencyKey:      uuid.NewString(),
			CommitSHA:           strings.Repeat("c", 40),
			PRRef:               "PR-LEASE-1",
			OracleSurfaceDigest: oracleDigest,
		})
		var rv *ddd.RuleViolation
		if !errors.As(err, &rv) || rv.Code != "TASKRUN_LEASE_EXPIRED" {
			t.Fatalf("SubmitEvidence at %v err = %v, want TASKRUN_LEASE_EXPIRED", ts, err)
		}
		if len(h.es.events) != beforeEvents {
			t.Fatalf("SubmitEvidence lease expired mutated events: before=%d after=%d", beforeEvents, len(h.es.events))
		}

		_, err = h.svc.GateRequestApproval(ctx, p, appagent.GateRequestApprovalCommand{
			BUID:                   "bu-alpha",
			TargetGate:             "Gate3",
			TargetAggregateType:    "task_run",
			TargetAggregateID:      tr.TaskRunID,
			TargetAggregateVersion: 1,
			OwnerUserID:            "usr-alpha-builder",
			IfMatch:                `"0"`,
			IdempotencyKey:         uuid.NewString(),
			Bindings: map[string]string{
				"taskrun_snapshot":            "sha256:1",
				"implementation_evidence_set": "sha256:2",
				"required_check_manifest":     "sha256:3",
				"review_section":              "sha256:4",
				"oracle_surface":              oracleDigest,
			},
		})
		if !errors.As(err, &rv) || rv.Code != "TASKRUN_LEASE_EXPIRED" {
			t.Fatalf("GateRequestApproval at %v err = %v, want TASKRUN_LEASE_EXPIRED", ts, err)
		}
		if len(h.es.events) != beforeEvents {
			t.Fatalf("GateRequestApproval lease expired mutated events: before=%d after=%d", beforeEvents, len(h.es.events))
		}
	}
}

func TestService_GateRequestApprovalRejectsConcurrentTaskRunVersionBumpAfterLock(t *testing.T) {
	h := newUnitHarness()
	ctx := context.Background()
	p := mcpBuilder()

	oracleDigest := "sha256:" + strings.Repeat("a", 64)
	_ = h.decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID:           "node-spec-lock",
		BUID:             "bu-alpha",
		NodeType:         decision.NodeSpec,
		LifecycleState:   decision.StateActive,
		RiskTier:         decision.RiskHigh,
		AggregateVersion: 1,
		Title:            "Lock Spec",
		Summary:          "Lock Spec Summary",
		OwnerUserID:      "usr-alpha-builder",
		OwnerRole:        identity.RoleBuilder,
		VisibilityGroup:  "grp-alpha-core",
	})
	_ = h.gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID:         "gate-g2-lock",
		BUID:                   "bu-alpha",
		GateID:                 gate.Gate2,
		State:                  gate.StateActive,
		TargetAggregateType:    decision.AggregateTypeDecisionNode,
		TargetAggregateID:      "node-spec-lock",
		TargetAggregateVersion: 1,
		ExpiresAt:              time.Now().UTC().Add(time.Hour),
	})
	_ = h.gateRepo.UpsertGate(ctx, auditstore.GateDecisionView{
		GateDecisionID:         "gate-tca-lock",
		BUID:                   "bu-alpha",
		GateID:                 gate.GateTCA,
		State:                  gate.StateActive,
		TargetAggregateType:    decision.AggregateTypeDecisionNode,
		TargetAggregateID:      "node-spec-lock",
		TargetAggregateVersion: 1,
		Bindings: map[string]any{
			"gate2_approval": "gate-g2-lock",
			"oracle_surface": oracleDigest,
		},
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	})

	tr, err := h.svc.GoalStart(ctx, p, appagent.GoalStartCommand{
		BUID:           "bu-alpha",
		PlanLink:       "node-spec-lock",
		OwnerUserID:    "usr-alpha-builder",
		IfMatch:        `"1"`,
		IdempotencyKey: uuid.NewString(),
	})
	if err != nil {
		t.Fatalf("GoalStart: %v", err)
	}

	// Simulate a concurrent TaskRunEvidenceSubmitted bumping task_run to version 2 right as LockTargetForDecision runs.
	h.gateRepo.onLock = func(targetType, targetID string) {
		if targetType == decision.AggregateTypeDecisionNode && targetID == "node-spec-lock" {
			h.gateRepo.onLock = nil
			actor, _ := identity.NewActor("tok-1", identity.RoleAgent, identity.ViaMCP, "usr-alpha-builder")
			_, _ = h.es.Append(ctx, auditstore.AppendInput{
				EventID:         "ev-concurrent-bump",
				BUID:            "bu-alpha",
				AggregateType:   "task_run",
				AggregateID:     tr.TaskRunID,
				ExpectedVersion: 1,
				EventType:       "TaskRunEvidenceSubmitted",
				SchemaVersion:   1,
				OccurredAt:      time.Now().UTC(),
				Actor:           actor,
				Payload:         []byte(`{"commit_sha":"` + strings.Repeat("d", 40) + `"}`),
			})
		}
	}

	beforeGates := len(h.gateRepo.gates)
	beforeEvents := len(h.es.events)
	_, err = h.svc.GateRequestApproval(ctx, p, appagent.GateRequestApprovalCommand{
		BUID:                   "bu-alpha",
		TargetGate:             "Gate3",
		TargetAggregateType:    "task_run",
		TargetAggregateID:      tr.TaskRunID,
		TargetAggregateVersion: 1,
		OwnerUserID:            "usr-alpha-builder",
		IfMatch:                `"0"`,
		IdempotencyKey:         uuid.NewString(),
		Bindings: map[string]string{
			"taskrun_snapshot":            "sha256:1",
			"implementation_evidence_set": "sha256:2",
			"required_check_manifest":     "sha256:3",
			"review_section":              "sha256:4",
			"oracle_surface":              oracleDigest,
		},
	})
	if errorsx.CodeOf(err) != errorsx.CodeConflict {
		t.Fatalf("GateRequestApproval after concurrent version bump code = %v, want conflict (err=%v)", errorsx.CodeOf(err), err)
	}
	if len(h.gateRepo.gates) != beforeGates {
		t.Fatalf("GateRequestApproval after concurrent bump created gate: before=%d after=%d", beforeGates, len(h.gateRepo.gates))
	}
	// Only the concurrent bump event (+1) should exist; no GateOpened event was appended.
	if len(h.es.events) != beforeEvents+1 {
		t.Fatalf("unexpected events count after conflict: got %d, want %d", len(h.es.events), beforeEvents+1)
	}
}
