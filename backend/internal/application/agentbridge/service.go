package agentbridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

const (
	aggregateTypeTaskRun   = "task_run"
	defaultLeaseSeconds    = 3600
	maxLeaseSeconds        = 86400
	idempotencyTTL         = 24 * time.Hour
	defaultBaseCommitZeros = "0000000000000000000000000000000000000000"
	scopeMCPRead           = "mcp:read"
	scopeMCPWrite          = "mcp:write"
)

var (
	ifMatchPattern   = regexp.MustCompile(`^"([0-9]+)"$`)
	uuidPattern      = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	commitSHAPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
	sha256Pattern    = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// UpdateProfileCommand defines inputs for updating an employee's local AI Agent profile.
type UpdateProfileCommand struct {
	AgentType             string
	WorkspacePathTemplate string
	OutputFormat          string
	EnabledTools          []string
	CustomConfig          map[string]string
}

// WhyRefInput captures a WhyReference passed via MCP tools.
type WhyRefInput struct {
	SourceType        string    `json:"source_type"`
	SnapshotCASDigest string    `json:"snapshot_cas_digest"`
	SourceID          string    `json:"source_id,omitempty"`
	Summary           string    `json:"summary"`
	CapturedAt        time.Time `json:"captured_at,omitempty"`
}

// PromiseReadCommand defines inputs for the promise.read MCP tool.
type PromiseReadCommand struct {
	BUID      string
	PromiseID string
}

// PromiseSummary represents a visible promise node returned by promise.read.
type PromiseSummary struct {
	NodeID           string        `json:"node_id"`
	BUID             string        `json:"bu_id"`
	NodeType         string        `json:"node_type"`
	LifecycleState   string        `json:"lifecycle_state"`
	AggregateVersion int64         `json:"aggregate_version"`
	Title            string        `json:"title"`
	Summary          string        `json:"summary"`
	WhyRefs          []WhyRefInput `json:"why_refs,omitempty"`
	Rules            []string      `json:"rules,omitempty"`
	CornerCases      []string      `json:"corner_cases,omitempty"`
}

// PromiseReadResult is the typed output of promise.read.
type PromiseReadResult struct {
	BUID     string           `json:"bu_id"`
	Promises []PromiseSummary `json:"promises"`
}

// GoalGetSnapshotCommand defines inputs for goal.get_snapshot.
type GoalGetSnapshotCommand struct {
	BUID     string
	PlanLink string
}

// EdgeSnapshot captures a related edge in MCP snapshots.
type EdgeSnapshot struct {
	EdgeID       string `json:"edge_id,omitempty"`
	Direction    string `json:"direction"`
	EdgeType     string `json:"edge_type"`
	SourceNodeID string `json:"source_node_id,omitempty"`
	TargetNodeID string `json:"target_node_id,omitempty"`
	PeerNodeID   string `json:"peer_node_id,omitempty"`
	PeerTitle    string `json:"peer_title,omitempty"`
	PeerState    string `json:"peer_state,omitempty"`
}

// GateSnapshot captures a Gate status summary in MCP snapshots/results.
type GateSnapshot struct {
	GateDecisionID         string    `json:"gate_decision_id"`
	BUID                   string    `json:"bu_id,omitempty"`
	GateID                 string    `json:"gate_id"`
	State                  string    `json:"state"`
	TargetAggregateType    string    `json:"target_aggregate_type,omitempty"`
	TargetAggregateID      string    `json:"target_aggregate_id,omitempty"`
	TargetAggregateVersion int64     `json:"target_aggregate_version,omitempty"`
	AuthorUserID           string    `json:"author_user_id,omitempty"`
	ExpiresAt              time.Time `json:"expires_at,omitempty"`
}

// NodeSnapshot captures a DecisionNode snapshot in MCP outputs.
type NodeSnapshot struct {
	NodeID           string         `json:"node_id"`
	BUID             string         `json:"bu_id"`
	NodeType         string         `json:"node_type"`
	LifecycleState   string         `json:"lifecycle_state"`
	RiskTier         string         `json:"risk_tier"`
	AggregateVersion int64          `json:"aggregate_version"`
	Title            string         `json:"title"`
	Summary          string         `json:"summary"`
	OwnerUserID      string         `json:"owner_user_id"`
	WhyRefs          []WhyRefInput  `json:"why_refs,omitempty"`
	Rules            []string       `json:"rules,omitempty"`
	CornerCases      []string       `json:"corner_cases,omitempty"`
	RelatedEdges     []EdgeSnapshot `json:"related_edges,omitempty"`
	Gates            []GateSnapshot `json:"gates,omitempty"`
}

// SpecProposeCommand defines inputs for spec.propose.
type SpecProposeCommand struct {
	BUID            string
	TargetPromiseID string
	NodeType        string
	InitialState    string
	Title           string
	Summary         string
	Rules           []string
	CornerCases     []string
	WhyRefs         []WhyRefInput
	SpecDigest      string
	BaseCommit      string
	OwnerUserID     string
	IfMatch         string
	IdempotencyKey  string
	CorrelationID   string
}

// SpecProposeResult is the typed output of spec.propose.
type SpecProposeResult struct {
	Node NodeSnapshot `json:"node"`
	Edge EdgeSnapshot `json:"edge"`
	Gate GateSnapshot `json:"gate"`
}

// GoalStartCommand defines inputs for goal.start.
type GoalStartCommand struct {
	BUID           string
	PlanLink       string
	OwnerUserID    string
	IfMatch        string
	IdempotencyKey string
	LeaseSeconds   int
	CorrelationID  string
}

// TaskRunPayloadV1 is the immutable output of goal.start.
type TaskRunPayloadV1 struct {
	TaskRunID       string    `json:"taskrun_id"`
	BUID            string    `json:"bu_id"`
	NodeID          string    `json:"node_id"`
	NodeVersion     int64     `json:"node_version"`
	Gate2DecisionID string    `json:"gate2_decision_id"`
	OwnerUserID     string    `json:"owner_user_id"`
	ActorUserID     string    `json:"actor_user_id"`
	LeaseExpiresAt  time.Time `json:"lease_expires_at"`
	StartedAt       time.Time `json:"started_at"`
}

// SubmitEvidenceCommand defines inputs for taskrun.submit_evidence.
type SubmitEvidenceCommand struct {
	BUID                         string
	TaskRunID                    string
	TargetNodeID                 string
	OwnerUserID                  string
	IfMatch                      string
	IdempotencyKey               string
	CommitSHA                    string
	PRRef                        string
	OracleSurfaceDigest          string
	ImplementationEvidenceDigest string
	Summary                      string
	CorrelationID                string
}

// SubmitEvidenceResult is the typed output of taskrun.submit_evidence.
type SubmitEvidenceResult struct {
	TaskRunID           string    `json:"taskrun_id"`
	BUID                string    `json:"bu_id"`
	NodeID              string    `json:"node_id"`
	NodeVersion         int64     `json:"node_version"`
	TaskRunVersion      int64     `json:"taskrun_version"`
	TCADecisionID       string    `json:"tca_decision_id"`
	CommitSHA           string    `json:"commit_sha"`
	PRRef               string    `json:"pr_ref"`
	OracleSurfaceDigest string    `json:"oracle_surface_digest"`
	SubmittedAt         time.Time `json:"submitted_at"`
}

// GateRequestApprovalCommand defines inputs for gate.request_approval.
type GateRequestApprovalCommand struct {
	BUID                   string
	TargetGate             string
	TargetAggregateType    string
	TargetAggregateID      string
	TargetAggregateVersion int64
	OwnerUserID            string
	IfMatch                string
	IdempotencyKey         string
	Bindings               map[string]string
	CorrelationID          string
}

type taskRunEvidencePayload struct {
	TaskRunID                    string    `json:"taskrun_id"`
	BUID                         string    `json:"bu_id"`
	NodeID                       string    `json:"node_id"`
	NodeVersion                  int64     `json:"node_version"`
	TCADecisionID                string    `json:"tca_decision_id"`
	CommitSHA                    string    `json:"commit_sha"`
	PRRef                        string    `json:"pr_ref"`
	OracleSurfaceDigest          string    `json:"oracle_surface_digest"`
	ImplementationEvidenceDigest string    `json:"implementation_evidence_digest,omitempty"`
	Summary                      string    `json:"summary,omitempty"`
	OwnerUserID                  string    `json:"owner_user_id"`
	SubmittedAt                  time.Time `json:"submitted_at"`
}

// Service orchestrates personal AI Agent profiles, handoff packages, and the 6 MCP tool use cases.
type Service struct {
	profiles    portsagent.ProfileStore
	renderer    portsagent.HandoffRenderer
	txManager   database.TxManager
	events      auditstore.EventStore
	idem        auditstore.IdempotencyStore
	decisions   auditstore.DecisionRepository
	gates       auditstore.GateRepository
	decisionSvc *appdecision.Service
	gateSvc     *appgate.Service
	eventIDGen  idgen.Generator
	mcpEndpoint string
	now         func() time.Time
}

// NewService constructs an agentbridge.Service via constructor injection.
func NewService(
	profiles portsagent.ProfileStore,
	renderer portsagent.HandoffRenderer,
	txManager database.TxManager,
	events auditstore.EventStore,
	idem auditstore.IdempotencyStore,
	decisions auditstore.DecisionRepository,
	gates auditstore.GateRepository,
	decisionSvc *appdecision.Service,
	gateSvc *appgate.Service,
	eventIDGen idgen.Generator,
	mcpEndpoint string,
) *Service {
	if eventIDGen == nil {
		panic("application/agentbridge: NewService eventIDGen must not be nil")
	}
	return &Service{
		profiles:    profiles,
		renderer:    renderer,
		txManager:   txManager,
		events:      events,
		idem:        idem,
		decisions:   decisions,
		gates:       gates,
		decisionSvc: decisionSvc,
		gateSvc:     gateSvc,
		eventIDGen:  eventIDGen,
		mcpEndpoint: strings.TrimSpace(mcpEndpoint),
		now:         func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithNow overrides the service clock (truncated to microseconds in UTC) for deterministic tests.
func (s *Service) WithNow(fn func() time.Time) *Service {
	if fn != nil {
		s.now = func() time.Time { return fn().UTC().Truncate(time.Microsecond) }
	}
	return s
}

func (s *Service) ListPermittedBusinessUnits(ctx context.Context, principal identity.Principal) ([]auditstore.BusinessUnitView, error) {
	if err := ensureBusinessReadablePrincipal(principal); err != nil {
		return nil, err
	}
	exactBUs := exactValidBUIDs(principal.BUIDs)
	if len(exactBUs) == 0 {
		return []auditstore.BusinessUnitView{}, nil
	}
	items, err := s.decisions.ListBusinessUnits(ctx, exactBUs)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []auditstore.BusinessUnitView{}, nil
	}
	return items, nil
}

func (s *Service) GetProfile(ctx context.Context, principal identity.Principal) (agent.Profile, error) {
	if err := ensureProfileReadablePrincipal(principal); err != nil {
		return agent.Profile{}, err
	}
	ownerID := principal.EffectiveOwnerID()
	prof, err := s.profiles.Get(ctx, ownerID)
	if err != nil {
		if errors.Is(err, portsagent.ErrNotFound) {
			return agent.DefaultProfile(ownerID, s.now()), nil
		}
		return agent.Profile{}, err
	}
	return prof, nil
}

func (s *Service) UpdateProfile(ctx context.Context, principal identity.Principal, cmd UpdateProfileCommand) (agent.Profile, error) {
	if strings.TrimSpace(principal.UserID) == "" {
		return agent.Profile{}, errorsx.New(errorsx.CodeUnauthorized, "authentication required")
	}
	if principal.IsAgent {
		return agent.Profile{}, errorsx.New(errorsx.CodeForbidden, "agents cannot modify employee agent profile")
	}
	if principal.HasRole(identity.RolePlatformAdmin) || principal.OwnerHasRole(identity.RolePlatformAdmin) {
		return agent.Profile{}, errorsx.New(errorsx.CodeForbidden, "platform_admin cannot configure business agent profile")
	}
	if principal.HasRole(identity.RoleAuditor) || principal.OwnerHasRole(identity.RoleAuditor) {
		return agent.Profile{}, errorsx.New(errorsx.CodeForbidden, "auditor role is strictly read-only")
	}

	prof, err := agent.ValidateProfile(agent.Profile{
		UserID:                principal.UserID,
		AgentType:             agent.AgentType(cmd.AgentType),
		WorkspacePathTemplate: cmd.WorkspacePathTemplate,
		OutputFormat:          agent.OutputFormat(cmd.OutputFormat),
		EnabledTools:          cmd.EnabledTools,
		CustomConfig:          cmd.CustomConfig,
		UpdatedAt:             s.now(),
	})
	if err != nil {
		return agent.Profile{}, err
	}
	if err := s.profiles.Upsert(ctx, prof); err != nil {
		return agent.Profile{}, err
	}
	return prof, nil
}

func (s *Service) BuildHandoff(ctx context.Context, principal identity.Principal, buID string, nodeID decision.NodeID, overrideAgentType string) (agent.HandoffPackage, error) {
	if err := ensureBusinessReadablePrincipal(principal); err != nil {
		return agent.HandoffPackage{}, err
	}
	if err := checkExactBUAccess(principal, buID); err != nil {
		return agent.HandoffPackage{}, err
	}
	parsedNodeID, err := decision.ParseNodeID(string(nodeID))
	if err != nil {
		return agent.HandoffPackage{}, err
	}

	var overrideType agent.AgentType
	if strings.TrimSpace(overrideAgentType) != "" {
		overrideType, err = agent.ParseAgentType(overrideAgentType)
		if err != nil {
			return agent.HandoffPackage{}, err
		}
	}

	bu, err := s.decisions.GetBusinessUnit(ctx, buID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return agent.HandoffPackage{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
		}
		return agent.HandoffPackage{}, err
	}
	node, err := s.decisions.GetNode(ctx, buID, parsedNodeID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return agent.HandoffPackage{}, errorsx.Wrap(errorsx.CodeNotFound, "decision node not found", err)
		}
		return agent.HandoffPackage{}, err
	}
	if err := checkNodeGroupACL(principal, bu, node); err != nil {
		return agent.HandoffPackage{}, err
	}

	ownerID := principal.EffectiveOwnerID()
	prof, err := s.profiles.Get(ctx, ownerID)
	if err != nil {
		if errors.Is(err, portsagent.ErrNotFound) {
			prof = agent.DefaultProfile(ownerID, s.now())
		} else {
			return agent.HandoffPackage{}, err
		}
	}
	if overrideType != "" {
		prof.AgentType = overrideType
	}

	edgeSummaries, err := s.buildEdgeSummaries(ctx, principal, bu, parsedNodeID)
	if err != nil {
		return agent.HandoffPackage{}, err
	}
	gateViews, err := s.gates.ListGatesForTarget(ctx, buID, string(parsedNodeID))
	if err != nil {
		return agent.HandoffPackage{}, err
	}
	gateSummaries := make([]agent.GateStatusSummary, 0, len(gateViews))
	for _, g := range gateViews {
		gateSummaries = append(gateSummaries, agent.GateStatusSummary{
			GateDecisionID: string(g.GateDecisionID),
			GateID:         string(g.GateID),
			State:          string(g.State),
		})
	}

	return s.renderer.Render(prof, node, edgeSummaries, gateSummaries, s.mcpEndpoint, s.now())
}

func (s *Service) PromiseRead(ctx context.Context, principal identity.Principal, cmd PromiseReadCommand) (PromiseReadResult, error) {
	if err := authorizeMCPTool(principal, agent.ToolPromiseRead, cmd.BUID); err != nil {
		return PromiseReadResult{}, err
	}
	bu, err := s.decisions.GetBusinessUnit(ctx, cmd.BUID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return PromiseReadResult{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
		}
		return PromiseReadResult{}, err
	}

	if strings.TrimSpace(cmd.PromiseID) != "" {
		nodeID, err := decision.ParseNodeID(strings.TrimSpace(cmd.PromiseID))
		if err != nil {
			return PromiseReadResult{}, err
		}
		node, err := s.decisions.GetNode(ctx, cmd.BUID, nodeID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return PromiseReadResult{}, errorsx.Wrap(errorsx.CodeNotFound, "promise node not found", err)
			}
			return PromiseReadResult{}, err
		}
		if node.NodeType != decision.NodePromise {
			return PromiseReadResult{}, errorsx.New(errorsx.CodeNotFound, "target node is not a promise")
		}
		if err := checkNodeGroupACL(principal, bu, node); err != nil {
			return PromiseReadResult{}, err
		}
		return PromiseReadResult{
			BUID:     cmd.BUID,
			Promises: []PromiseSummary{toPromiseSummary(node)},
		}, nil
	}

	nodes, err := s.decisions.ListNodes(ctx, cmd.BUID)
	if err != nil {
		return PromiseReadResult{}, err
	}
	promises := make([]PromiseSummary, 0)
	for _, n := range nodes {
		if n.NodeType != decision.NodePromise {
			continue
		}
		if err := checkNodeGroupACL(principal, bu, n); err != nil {
			continue
		}
		promises = append(promises, toPromiseSummary(n))
	}
	return PromiseReadResult{
		BUID:     cmd.BUID,
		Promises: promises,
	}, nil
}

func (s *Service) GoalGetSnapshot(ctx context.Context, principal identity.Principal, cmd GoalGetSnapshotCommand) (NodeSnapshot, error) {
	if err := authorizeMCPTool(principal, agent.ToolGoalGetSnapshot, cmd.BUID); err != nil {
		return NodeSnapshot{}, err
	}
	nodeIDStr, err := agent.ParsePlanLink(cmd.BUID, cmd.PlanLink)
	if err != nil {
		return NodeSnapshot{}, err
	}
	nodeID := decision.NodeID(nodeIDStr)

	bu, err := s.decisions.GetBusinessUnit(ctx, cmd.BUID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return NodeSnapshot{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
		}
		return NodeSnapshot{}, err
	}
	node, err := s.decisions.GetNode(ctx, cmd.BUID, nodeID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return NodeSnapshot{}, errorsx.Wrap(errorsx.CodeNotFound, "decision node not found", err)
		}
		return NodeSnapshot{}, err
	}
	if err := checkNodeGroupACL(principal, bu, node); err != nil {
		return NodeSnapshot{}, err
	}

	edgeSummaries, err := s.buildEdgeSummaries(ctx, principal, bu, nodeID)
	if err != nil {
		return NodeSnapshot{}, err
	}
	edges := make([]EdgeSnapshot, 0, len(edgeSummaries))
	for _, e := range edgeSummaries {
		edges = append(edges, EdgeSnapshot{
			Direction:  e.Direction,
			EdgeType:   e.EdgeType,
			PeerNodeID: e.PeerNodeID,
			PeerTitle:  e.PeerTitle,
			PeerState:  e.PeerState,
		})
	}
	gateViews, err := s.gates.ListGatesForTarget(ctx, cmd.BUID, nodeIDStr)
	if err != nil {
		return NodeSnapshot{}, err
	}
	gates := make([]GateSnapshot, 0, len(gateViews))
	for _, g := range gateViews {
		gates = append(gates, toGateSnapshot(g))
	}
	return toNodeSnapshot(node, edges, gates), nil
}

func (s *Service) SpecPropose(ctx context.Context, principal identity.Principal, cmd SpecProposeCommand) (SpecProposeResult, error) {
	if err := authorizeMCPTool(principal, agent.ToolSpecPropose, cmd.BUID); err != nil {
		return SpecProposeResult{}, err
	}
	if err := checkOwnerSpoofing(principal, cmd.OwnerUserID); err != nil {
		return SpecProposeResult{}, err
	}
	expectedVer, err := parseIfMatchVersion(cmd.IfMatch)
	if err != nil {
		return SpecProposeResult{}, err
	}
	if expectedVer != 0 {
		return SpecProposeResult{}, errorsx.New(errorsx.CodeInvalidArgument, `spec.propose requires if_match "0"`)
	}
	idemKey, err := parseIdempotencyUUID(cmd.IdempotencyKey)
	if err != nil {
		return SpecProposeResult{}, err
	}
	if strings.TrimSpace(cmd.InitialState) != string(decision.StateProposed) {
		return SpecProposeResult{}, ddd.NewRuleViolation("INVALID_INITIAL_STATE", "initial_state must be Proposed")
	}
	targetPromiseID, err := decision.ParseNodeID(strings.TrimSpace(cmd.TargetPromiseID))
	if err != nil {
		return SpecProposeResult{}, err
	}
	nodeType := strings.TrimSpace(cmd.NodeType)
	if nodeType == "" {
		nodeType = string(decision.NodeSpec)
	}
	if _, err := decision.ParseNodeType(nodeType); err != nil {
		return SpecProposeResult{}, err
	}
	if len(cmd.Rules) == 0 {
		return SpecProposeResult{}, ddd.NewRuleViolation("RULES_REQUIRED", "rules must contain at least 1 item")
	}
	for _, r := range cmd.Rules {
		if strings.TrimSpace(r) == "" {
			return SpecProposeResult{}, ddd.NewRuleViolation("INVALID_RULE", "rule must not be empty")
		}
	}
	if len(cmd.CornerCases) == 0 {
		return SpecProposeResult{}, ddd.NewRuleViolation("CORNER_CASES_REQUIRED", "corner_cases must contain at least 1 item")
	}
	for _, c := range cmd.CornerCases {
		if strings.TrimSpace(c) == "" {
			return SpecProposeResult{}, ddd.NewRuleViolation("INVALID_CORNER_CASE", "corner_case must not be empty")
		}
	}
	if len(cmd.WhyRefs) == 0 {
		return SpecProposeResult{}, ddd.NewRuleViolation("WHY_REFS_REQUIRED", "why_refs must contain at least 1 item")
	}
	whyRefs := toDomainWhyRefs(cmd.WhyRefs, s.now())
	for _, w := range whyRefs {
		if strings.TrimSpace(w.SourceType) == "" || strings.TrimSpace(w.SnapshotCASDigest) == "" || strings.TrimSpace(w.Summary) == "" {
			return SpecProposeResult{}, ddd.NewRuleViolation("INVALID_WHY_REF", "why_ref requires source_type, snapshot_cas_digest, and summary")
		}
	}

	actor, err := mcpAgentActor(principal)
	if err != nil {
		return SpecProposeResult{}, err
	}
	ownerRole, err := ownerRoleForSpecPropose(principal)
	if err != nil {
		return SpecProposeResult{}, err
	}
	if err := s.ensureNodeGroupPermitted(ctx, principal, cmd.BUID, targetPromiseID); err != nil {
		return SpecProposeResult{}, err
	}

	fingerprint, err := computeCommandFingerprint(cmd)
	if err != nil {
		return SpecProposeResult{}, err
	}
	scope := auditstore.IdempotencyKey{
		PrincipalUserID: mcpIdempotencyPrincipal(principal),
		BUID:            cmd.BUID,
		Operation:       "mcp:" + agent.ToolSpecPropose,
		Key:             idemKey,
	}

	replay, err := s.decisionSvc.ExecuteIdempotent(ctx, s.idem, scope, fingerprint, s.now().Add(idempotencyTTL), func(txCtx context.Context) (appdecision.IdempotentActionResult, error) {
		if err := s.gates.LockTargetForDecision(txCtx, decision.AggregateTypeDecisionNode, string(targetPromiseID)); err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		bu, err := s.decisions.GetBusinessUnit(txCtx, cmd.BUID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return appdecision.IdempotentActionResult{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
			}
			return appdecision.IdempotentActionResult{}, err
		}
		targetPromise, err := s.decisions.GetNode(txCtx, cmd.BUID, targetPromiseID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return appdecision.IdempotentActionResult{}, errorsx.Wrap(errorsx.CodeNotFound, "target_promise_id not found", err)
			}
			return appdecision.IdempotentActionResult{}, err
		}
		if err := checkNodeGroupACL(principal, bu, targetPromise); err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		if targetPromise.NodeType != decision.NodePromise {
			return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation("INVALID_TARGET_PROMISE", "target_promise_id must reference a promise node")
		}
		if targetPromise.LifecycleState != decision.StateActive {
			if targetPromise.LifecycleState == decision.StateStale {
				return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation(
					"TARGET_PROMISE_STALE",
					"spec.propose requires an Active target promise; Stale promise is frozen",
				)
			}
			return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation(
				"TARGET_PROMISE_NOT_ACTIVE",
				"spec.propose requires an Active target promise",
			)
		}

		specDigest := strings.TrimSpace(cmd.SpecDigest)
		if specDigest == "" {
			specDigest = computeSpecManifestDigest(cmd.Title, cmd.Summary, cmd.Rules, cmd.CornerCases)
		}
		baseCommit := strings.TrimSpace(cmd.BaseCommit)
		if baseCommit == "" {
			baseCommit = defaultBaseCommitZeros
		}

		createdNode, err := s.decisionSvc.CreateNodeTx(txCtx, appdecision.CreateNodeCommand{
			BUID:            cmd.BUID,
			ExpectedVersion: 0,
			NodeType:        nodeType,
			Title:           cmd.Title,
			Summary:         cmd.Summary,
			OwnerUserID:     principal.OwnerUserID,
			OwnerRole:       string(ownerRole),
			VisibilityGroup: targetPromise.VisibilityGroup,
			SpecDigest:      specDigest,
			CodeCommitSHA:   cmd.BaseCommit,
			WhyRefs:         whyRefs,
			Rules:           cmd.Rules,
			CornerCases:     cmd.CornerCases,
			Actor:           actor,
			CorrelationID:   cmd.CorrelationID,
		})
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}

		edge, err := s.decisionSvc.CreateImpactEdgeTx(txCtx, appdecision.CreateImpactEdgeCommand{
			BUID:            cmd.BUID,
			ExpectedVersion: 0,
			SourceNodeID:    createdNode.NodeID,
			TargetNodeID:    targetPromise.NodeID,
			EdgeType:        string(decision.EdgeImplements),
			Actor:           actor,
			CorrelationID:   cmd.CorrelationID,
		})
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}

		gateView, err := s.gateSvc.OpenGateTx(txCtx, appgate.OpenGateCommand{
			BUID:                   cmd.BUID,
			ExpectedVersion:        0,
			GateID:                 string(gate.Gate1),
			TargetAggregateType:    decision.AggregateTypeDecisionNode,
			TargetAggregateID:      string(createdNode.NodeID),
			TargetAggregateVersion: createdNode.AggregateVersion,
			Bindings: []gate.BindingEntry{
				{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: specDigest},
				{Key: "base_commit", Kind: gate.BindingKindString, StringValue: baseCommit},
			},
			AuthorUserID:  principal.OwnerUserID,
			Actor:         actor,
			Principal:     principal,
			CorrelationID: cmd.CorrelationID,
		})
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}

		out := SpecProposeResult{
			Node: toNodeSnapshot(createdNode, nil, []GateSnapshot{toGateSnapshot(gateView)}),
			Edge: EdgeSnapshot{
				EdgeID:       string(edge.ID),
				Direction:    "upstream",
				EdgeType:     string(edge.EdgeType),
				SourceNodeID: string(edge.SourceNodeID),
				TargetNodeID: string(edge.TargetNodeID),
				PeerNodeID:   string(targetPromise.NodeID),
				PeerTitle:    targetPromise.Title,
				PeerState:    string(targetPromise.LifecycleState),
			},
			Gate: toGateSnapshot(gateView),
		}
		raw, err := json.Marshal(out)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		return appdecision.IdempotentActionResult{
			Status:           201,
			ResponseBody:     raw,
			AggregateID:      string(createdNode.NodeID),
			ResultingVersion: createdNode.AggregateVersion,
		}, nil
	})
	if err != nil {
		return SpecProposeResult{}, err
	}

	var out SpecProposeResult
	if err := json.Unmarshal(replay.ResponseBody, &out); err != nil {
		return SpecProposeResult{}, errorsx.Wrap(errorsx.CodeInternal, "decode spec.propose result", err)
	}
	return out, nil
}

func (s *Service) GoalStart(ctx context.Context, principal identity.Principal, cmd GoalStartCommand) (TaskRunPayloadV1, error) {
	if err := authorizeMCPTool(principal, agent.ToolGoalStart, cmd.BUID); err != nil {
		return TaskRunPayloadV1{}, err
	}
	if err := checkOwnerSpoofing(principal, cmd.OwnerUserID); err != nil {
		return TaskRunPayloadV1{}, err
	}
	expectedVer, err := parseIfMatchVersion(cmd.IfMatch)
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	if expectedVer < 1 {
		return TaskRunPayloadV1{}, errorsx.New(errorsx.CodeInvalidArgument, "goal.start requires if_match >= 1")
	}
	idemKey, err := parseIdempotencyUUID(cmd.IdempotencyKey)
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	nodeIDStr, err := agent.ParsePlanLink(cmd.BUID, cmd.PlanLink)
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	nodeID := decision.NodeID(nodeIDStr)

	leaseSeconds := cmd.LeaseSeconds
	if leaseSeconds <= 0 {
		leaseSeconds = defaultLeaseSeconds
	}
	if leaseSeconds > maxLeaseSeconds {
		leaseSeconds = maxLeaseSeconds
	}

	actor, err := mcpAgentActor(principal)
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	if err := s.ensureNodeGroupPermitted(ctx, principal, cmd.BUID, nodeID); err != nil {
		return TaskRunPayloadV1{}, err
	}
	fingerprint, err := computeCommandFingerprint(cmd)
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	scope := auditstore.IdempotencyKey{
		PrincipalUserID: mcpIdempotencyPrincipal(principal),
		BUID:            cmd.BUID,
		Operation:       "mcp:" + agent.ToolGoalStart + ":" + nodeIDStr,
		Key:             idemKey,
	}

	replay, err := s.decisionSvc.ExecuteIdempotent(ctx, s.idem, scope, fingerprint, s.now().Add(idempotencyTTL), func(txCtx context.Context) (appdecision.IdempotentActionResult, error) {
		if err := s.gates.LockTargetForDecision(txCtx, decision.AggregateTypeDecisionNode, nodeIDStr); err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		bu, err := s.decisions.GetBusinessUnit(txCtx, cmd.BUID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return appdecision.IdempotentActionResult{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
			}
			return appdecision.IdempotentActionResult{}, err
		}
		node, err := s.decisions.GetNode(txCtx, cmd.BUID, nodeID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return appdecision.IdempotentActionResult{}, errorsx.Wrap(errorsx.CodeNotFound, "decision node not found", err)
			}
			return appdecision.IdempotentActionResult{}, err
		}
		if err := checkNodeGroupACL(principal, bu, node); err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		if node.AggregateVersion != expectedVer {
			return appdecision.IdempotentActionResult{}, wrapConflictError(&auditstore.ConcurrencyConflictError{
				AggregateID:     nodeIDStr,
				ExpectedVersion: expectedVer,
				CurrentVersion:  node.AggregateVersion,
			})
		}
		if node.LifecycleState != decision.StateActive {
			return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation(
				"NODE_NOT_ACTIVE",
				fmt.Sprintf("goal.start requires Active node, got %s", node.LifecycleState),
			)
		}

		now := s.now()
		gateViews, err := s.gates.ListGatesForTarget(txCtx, cmd.BUID, nodeIDStr)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		gate2, ok := findValidActiveGate(gateViews, gate.Gate2, node.AggregateVersion, now)
		if !ok {
			return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation(
				"MISSING_ACTIVE_GATE2",
				fmt.Sprintf("active unexpired Gate2 matching node version %d is required for goal.start", node.AggregateVersion),
			)
		}

		taskRunID := "tr-" + strings.ToLower(s.eventIDGen.New())
		payloadObj := TaskRunPayloadV1{
			TaskRunID:       taskRunID,
			BUID:            cmd.BUID,
			NodeID:          nodeIDStr,
			NodeVersion:     node.AggregateVersion,
			Gate2DecisionID: string(gate2.GateDecisionID),
			OwnerUserID:     principal.OwnerUserID,
			ActorUserID:     principal.UserID,
			LeaseExpiresAt:  now.Add(time.Duration(leaseSeconds) * time.Second),
			StartedAt:       now,
		}
		rawPayload, err := json.Marshal(payloadObj)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		if _, err := s.events.Append(txCtx, auditstore.AppendInput{
			EventID:         s.eventIDGen.New(),
			BUID:            cmd.BUID,
			AggregateType:   aggregateTypeTaskRun,
			AggregateID:     taskRunID,
			ExpectedVersion: 0,
			EventType:       "GoalTaskRunStarted",
			SchemaVersion:   1,
			OccurredAt:      now,
			Actor:           actor,
			CorrelationID:   cmd.CorrelationID,
			PIIClass:        "none",
			Payload:         rawPayload,
		}); err != nil {
			return appdecision.IdempotentActionResult{}, wrapConflictError(err)
		}

		return appdecision.IdempotentActionResult{
			Status:           201,
			ResponseBody:     rawPayload,
			AggregateID:      taskRunID,
			ResultingVersion: 1,
		}, nil
	})
	if err != nil {
		return TaskRunPayloadV1{}, err
	}

	var out TaskRunPayloadV1
	if err := json.Unmarshal(replay.ResponseBody, &out); err != nil {
		return TaskRunPayloadV1{}, errorsx.Wrap(errorsx.CodeInternal, "decode goal.start result", err)
	}
	return out, nil
}

func (s *Service) TaskRunSubmitEvidence(ctx context.Context, principal identity.Principal, cmd SubmitEvidenceCommand) (SubmitEvidenceResult, error) {
	if err := authorizeMCPTool(principal, agent.ToolTaskRunSubmitEvidence, cmd.BUID); err != nil {
		return SubmitEvidenceResult{}, err
	}
	if err := checkOwnerSpoofing(principal, cmd.OwnerUserID); err != nil {
		return SubmitEvidenceResult{}, err
	}
	expectedVer, err := parseIfMatchVersion(cmd.IfMatch)
	if err != nil {
		return SubmitEvidenceResult{}, err
	}
	if expectedVer < 1 {
		return SubmitEvidenceResult{}, errorsx.New(errorsx.CodeInvalidArgument, "taskrun.submit_evidence requires if_match >= 1")
	}
	idemKey, err := parseIdempotencyUUID(cmd.IdempotencyKey)
	if err != nil {
		return SubmitEvidenceResult{}, err
	}
	taskRunID := strings.TrimSpace(cmd.TaskRunID)
	if taskRunID == "" {
		return SubmitEvidenceResult{}, ddd.NewRuleViolation("TASKRUN_ID_REQUIRED", "taskrun_id is required")
	}
	commitSHA := strings.TrimSpace(cmd.CommitSHA)
	if !commitSHAPattern.MatchString(commitSHA) {
		return SubmitEvidenceResult{}, ddd.NewRuleViolation("INVALID_COMMIT_SHA", "commit_sha must be 40-char lowercase hex")
	}
	prRef := strings.TrimSpace(cmd.PRRef)
	if prRef == "" {
		return SubmitEvidenceResult{}, ddd.NewRuleViolation("PR_REF_REQUIRED", "pr_ref is required")
	}
	oracleDigest := strings.TrimSpace(cmd.OracleSurfaceDigest)
	if !sha256Pattern.MatchString(oracleDigest) {
		return SubmitEvidenceResult{}, ddd.NewRuleViolation("INVALID_ORACLE_DIGEST", "oracle_surface_digest must match ^sha256:[0-9a-f]{64}$")
	}

	actor, err := mcpAgentActor(principal)
	if err != nil {
		return SubmitEvidenceResult{}, err
	}
	if err := s.precheckTaskRunNodeGroupACL(ctx, principal, cmd.BUID, taskRunID, cmd.TargetNodeID); err != nil {
		return SubmitEvidenceResult{}, err
	}
	fingerprint, err := computeCommandFingerprint(cmd)
	if err != nil {
		return SubmitEvidenceResult{}, err
	}
	scope := auditstore.IdempotencyKey{
		PrincipalUserID: mcpIdempotencyPrincipal(principal),
		BUID:            cmd.BUID,
		Operation:       "mcp:" + agent.ToolTaskRunSubmitEvidence + ":" + taskRunID,
		Key:             idemKey,
	}

	replay, err := s.decisionSvc.ExecuteIdempotent(ctx, s.idem, scope, fingerprint, s.now().Add(idempotencyTTL), func(txCtx context.Context) (appdecision.IdempotentActionResult, error) {
		bu, err := s.decisions.GetBusinessUnit(txCtx, cmd.BUID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return appdecision.IdempotentActionResult{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
			}
			return appdecision.IdempotentActionResult{}, err
		}

		evts, err := s.events.ListAggregateEvents(txCtx, aggregateTypeTaskRun, taskRunID)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}

		if len(evts) == 0 {
			// Check node status if caller supplied a node-... identifier or target_node_id, then always fail closed.
			probeNodeID := strings.TrimSpace(cmd.TargetNodeID)
			if probeNodeID == "" && strings.HasPrefix(taskRunID, "node-") {
				probeNodeID = taskRunID
			}
			if parsedProbe, parseErr := decision.ParseNodeID(probeNodeID); parseErr == nil {
				if node, nodeErr := s.decisions.GetNode(txCtx, cmd.BUID, parsedProbe); nodeErr == nil {
					if aclErr := checkNodeGroupACL(principal, bu, node); aclErr != nil {
						return appdecision.IdempotentActionResult{}, aclErr
					}
					if node.LifecycleState != decision.StateActive {
						return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation(
							"NODE_STALE_OR_INACTIVE",
							fmt.Sprintf("cannot submit evidence when node lifecycle_state is %s", node.LifecycleState),
						)
					}
				}
			}
			return appdecision.IdempotentActionResult{}, errorsx.New(errorsx.CodeNotFound, "task_run not found")
		}

		startedPayload, foundStarted, err := findStartedTaskRun(evts)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		if !foundStarted {
			return appdecision.IdempotentActionResult{}, errorsx.New(errorsx.CodeNotFound, "task_run has no GoalTaskRunStarted event")
		}
		if startedPayload.BUID != cmd.BUID {
			return appdecision.IdempotentActionResult{}, errorsx.New(errorsx.CodeForbidden, "task_run belongs to another business unit")
		}
		if strings.TrimSpace(cmd.TargetNodeID) != "" && strings.TrimSpace(cmd.TargetNodeID) != startedPayload.NodeID {
			return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation("TARGET_NODE_MISMATCH", "target_node_id does not match task_run node_id")
		}

		currentTaskRunVer := evts[len(evts)-1].AggregateVersion
		if currentTaskRunVer != expectedVer {
			return appdecision.IdempotentActionResult{}, wrapConflictError(&auditstore.ConcurrencyConflictError{
				AggregateID:     taskRunID,
				ExpectedVersion: expectedVer,
				CurrentVersion:  currentTaskRunVer,
			})
		}

		if err := s.gates.LockTargetForDecision(txCtx, decision.AggregateTypeDecisionNode, startedPayload.NodeID); err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		nodeID, err := decision.ParseNodeID(startedPayload.NodeID)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		node, err := s.decisions.GetNode(txCtx, cmd.BUID, nodeID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return appdecision.IdempotentActionResult{}, errorsx.Wrap(errorsx.CodeNotFound, "bound decision node not found", err)
			}
			return appdecision.IdempotentActionResult{}, err
		}
		if err := checkNodeGroupACL(principal, bu, node); err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		if node.LifecycleState != decision.StateActive {
			return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation(
				"NODE_STALE_OR_INACTIVE",
				fmt.Sprintf("cannot submit evidence when node lifecycle_state is %s", node.LifecycleState),
			)
		}

		now := s.now()
		if !startedPayload.LeaseExpiresAt.IsZero() && !now.Before(startedPayload.LeaseExpiresAt) {
			return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation(
				"TASKRUN_LEASE_EXPIRED",
				"task_run session lease has expired",
			)
		}
		gate2DecisionID := strings.TrimSpace(startedPayload.Gate2DecisionID)
		if gate2DecisionID == "" {
			return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation(
				"TCA_GATE2_BINDING_MISMATCH",
				"task_run is missing gate2_decision_id binding",
			)
		}
		gateViews, err := s.gates.ListGatesForTarget(txCtx, cmd.BUID, startedPayload.NodeID)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		tcaGate, err := findMatchingActiveTCA(
			gateViews,
			decision.AggregateTypeDecisionNode,
			startedPayload.NodeID,
			node.AggregateVersion,
			now,
			oracleDigest,
			gate2DecisionID,
		)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}

		evPayload := taskRunEvidencePayload{
			TaskRunID:                    taskRunID,
			BUID:                         cmd.BUID,
			NodeID:                       startedPayload.NodeID,
			NodeVersion:                  node.AggregateVersion,
			TCADecisionID:                string(tcaGate.GateDecisionID),
			CommitSHA:                    commitSHA,
			PRRef:                        prRef,
			OracleSurfaceDigest:          oracleDigest,
			ImplementationEvidenceDigest: strings.TrimSpace(cmd.ImplementationEvidenceDigest),
			Summary:                      strings.TrimSpace(cmd.Summary),
			OwnerUserID:                  principal.OwnerUserID,
			SubmittedAt:                  now,
		}
		rawEvPayload, err := json.Marshal(evPayload)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}

		env, err := s.events.Append(txCtx, auditstore.AppendInput{
			EventID:         s.eventIDGen.New(),
			BUID:            cmd.BUID,
			AggregateType:   aggregateTypeTaskRun,
			AggregateID:     taskRunID,
			ExpectedVersion: expectedVer,
			EventType:       "TaskRunEvidenceSubmitted",
			SchemaVersion:   1,
			OccurredAt:      now,
			Actor:           actor,
			CorrelationID:   cmd.CorrelationID,
			PIIClass:        "none",
			Payload:         rawEvPayload,
		})
		if err != nil {
			return appdecision.IdempotentActionResult{}, wrapConflictError(err)
		}

		out := SubmitEvidenceResult{
			TaskRunID:           taskRunID,
			BUID:                cmd.BUID,
			NodeID:              startedPayload.NodeID,
			NodeVersion:         node.AggregateVersion,
			TaskRunVersion:      env.AggregateVersion,
			TCADecisionID:       string(tcaGate.GateDecisionID),
			CommitSHA:           commitSHA,
			PRRef:               prRef,
			OracleSurfaceDigest: oracleDigest,
			SubmittedAt:         now,
		}
		rawOut, err := json.Marshal(out)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		return appdecision.IdempotentActionResult{
			Status:           200,
			ResponseBody:     rawOut,
			AggregateID:      taskRunID,
			ResultingVersion: env.AggregateVersion,
		}, nil
	})
	if err != nil {
		return SubmitEvidenceResult{}, err
	}

	var out SubmitEvidenceResult
	if err := json.Unmarshal(replay.ResponseBody, &out); err != nil {
		return SubmitEvidenceResult{}, errorsx.Wrap(errorsx.CodeInternal, "decode taskrun.submit_evidence result", err)
	}
	return out, nil
}

func (s *Service) GateRequestApproval(ctx context.Context, principal identity.Principal, cmd GateRequestApprovalCommand) (GateSnapshot, error) {
	if err := authorizeMCPTool(principal, agent.ToolGateRequestApproval, cmd.BUID); err != nil {
		return GateSnapshot{}, err
	}
	if err := checkOwnerSpoofing(principal, cmd.OwnerUserID); err != nil {
		return GateSnapshot{}, err
	}
	expectedVer, err := parseIfMatchVersion(cmd.IfMatch)
	if err != nil {
		return GateSnapshot{}, err
	}
	if expectedVer != 0 {
		return GateSnapshot{}, errorsx.New(errorsx.CodeInvalidArgument, `gate.request_approval requires if_match "0"`)
	}
	idemKey, err := parseIdempotencyUUID(cmd.IdempotencyKey)
	if err != nil {
		return GateSnapshot{}, err
	}
	if strings.TrimSpace(cmd.TargetGate) != string(gate.Gate3) {
		return GateSnapshot{}, ddd.NewRuleViolation("ONLY_GATE3_ALLOWED", "gate.request_approval only allows opening pending Gate3")
	}
	targetType := strings.TrimSpace(cmd.TargetAggregateType)
	if targetType != decision.AggregateTypeDecisionNode && targetType != aggregateTypeTaskRun {
		return GateSnapshot{}, ddd.NewRuleViolation("INVALID_TARGET_AGGREGATE_TYPE", "target_aggregate_type must be decision_node or task_run")
	}
	targetID := strings.TrimSpace(cmd.TargetAggregateID)
	if targetID == "" {
		return GateSnapshot{}, ddd.NewRuleViolation("TARGET_ID_REQUIRED", "target_aggregate_id is required")
	}
	if cmd.TargetAggregateVersion < 1 {
		return GateSnapshot{}, ddd.NewRuleViolation("INVALID_TARGET_VERSION", "target_aggregate_version must be >= 1")
	}
	if len(cmd.Bindings) == 0 {
		return GateSnapshot{}, ddd.NewRuleViolation("BINDINGS_REQUIRED", "bindings must not be empty")
	}
	if err := validateGate3AuthoritativeBindings(targetType, targetID, cmd.Bindings); err != nil {
		return GateSnapshot{}, err
	}

	actor, err := mcpAgentActor(principal)
	if err != nil {
		return GateSnapshot{}, err
	}
	if targetType == aggregateTypeTaskRun {
		if err := s.precheckTaskRunNodeGroupACL(ctx, principal, cmd.BUID, targetID, ""); err != nil {
			return GateSnapshot{}, err
		}
	} else {
		parsedNodeID, err := decision.ParseNodeID(targetID)
		if err != nil {
			return GateSnapshot{}, err
		}
		if err := s.ensureNodeGroupPermitted(ctx, principal, cmd.BUID, parsedNodeID); err != nil {
			return GateSnapshot{}, err
		}
	}
	callerOracleSurface := strings.TrimSpace(cmd.Bindings["oracle_surface"])
	if callerOracleSurface == "" {
		return GateSnapshot{}, ddd.NewRuleViolation("TCA_ORACLE_SURFACE_MISMATCH", "oracle_surface binding is required and must match active TCA")
	}
	fingerprint, err := computeCommandFingerprint(cmd)
	if err != nil {
		return GateSnapshot{}, err
	}
	scope := auditstore.IdempotencyKey{
		PrincipalUserID: mcpIdempotencyPrincipal(principal),
		BUID:            cmd.BUID,
		Operation:       "mcp:" + agent.ToolGateRequestApproval + ":" + targetID,
		Key:             idemKey,
	}

	replay, err := s.decisionSvc.ExecuteIdempotent(ctx, s.idem, scope, fingerprint, s.now().Add(idempotencyTTL), func(txCtx context.Context) (appdecision.IdempotentActionResult, error) {
		var (
			nodeIDStr   string
			taskRunMeta TaskRunPayloadV1
		)
		if targetType == aggregateTypeTaskRun {
			startedPayload, err := s.loadTaskRunAtVersion(txCtx, cmd.BUID, targetID, cmd.TargetAggregateVersion)
			if err != nil {
				return appdecision.IdempotentActionResult{}, err
			}
			taskRunMeta = startedPayload
			nodeIDStr = startedPayload.NodeID
		} else {
			parsedID, err := decision.ParseNodeID(targetID)
			if err != nil {
				return appdecision.IdempotentActionResult{}, err
			}
			nodeIDStr = string(parsedID)
		}

		if err := s.gates.LockTargetForDecision(txCtx, decision.AggregateTypeDecisionNode, nodeIDStr); err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		if targetType == aggregateTypeTaskRun {
			reloadedMeta, err := s.loadTaskRunAtVersion(txCtx, cmd.BUID, targetID, cmd.TargetAggregateVersion)
			if err != nil {
				return appdecision.IdempotentActionResult{}, err
			}
			if reloadedMeta.NodeID != nodeIDStr {
				return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation("TARGET_NODE_MISMATCH", "task_run node_id does not match locked decision node")
			}
			taskRunMeta = reloadedMeta
		}

		bu, err := s.decisions.GetBusinessUnit(txCtx, cmd.BUID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return appdecision.IdempotentActionResult{}, errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
			}
			return appdecision.IdempotentActionResult{}, err
		}
		nodeID, err := decision.ParseNodeID(nodeIDStr)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		node, err := s.decisions.GetNode(txCtx, cmd.BUID, nodeID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return appdecision.IdempotentActionResult{}, errorsx.Wrap(errorsx.CodeNotFound, "target decision node not found", err)
			}
			return appdecision.IdempotentActionResult{}, err
		}
		if err := checkNodeGroupACL(principal, bu, node); err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		if targetType == decision.AggregateTypeDecisionNode && node.AggregateVersion != cmd.TargetAggregateVersion {
			return appdecision.IdempotentActionResult{}, wrapConflictError(&auditstore.ConcurrencyConflictError{
				AggregateID:     nodeIDStr,
				ExpectedVersion: cmd.TargetAggregateVersion,
				CurrentVersion:  node.AggregateVersion,
			})
		}
		if node.LifecycleState != decision.StateActive {
			return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation(
				"NODE_STALE_OR_INACTIVE",
				fmt.Sprintf("gate.request_approval requires Active node, got %s", node.LifecycleState),
			)
		}

		now := s.now()
		expectedGate2ID := ""
		if targetType == aggregateTypeTaskRun {
			if !taskRunMeta.LeaseExpiresAt.IsZero() && !now.Before(taskRunMeta.LeaseExpiresAt) {
				return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation(
					"TASKRUN_LEASE_EXPIRED",
					"task_run session lease has expired",
				)
			}
			expectedGate2ID = strings.TrimSpace(taskRunMeta.Gate2DecisionID)
			if expectedGate2ID == "" {
				return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation(
					"TCA_GATE2_BINDING_MISMATCH",
					"task_run is missing gate2_decision_id binding",
				)
			}
		}
		gateViews, err := s.gates.ListGatesForTarget(txCtx, cmd.BUID, nodeIDStr)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		tcaGate, err := findMatchingActiveTCA(
			gateViews,
			decision.AggregateTypeDecisionNode,
			nodeIDStr,
			node.AggregateVersion,
			now,
			callerOracleSurface,
			expectedGate2ID,
		)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}

		if v, exists := cmd.Bindings["tca_approval"]; exists && strings.TrimSpace(v) != string(tcaGate.GateDecisionID) {
			return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation("BINDING_TARGET_MISMATCH", "bindings.tca_approval does not match active TCA decision")
		}
		if v, exists := cmd.Bindings["target_node_id"]; exists && v != nodeIDStr {
			return appdecision.IdempotentActionResult{}, ddd.NewRuleViolation("BINDING_TARGET_MISMATCH", "bindings.target_node_id does not match target decision_node")
		}

		bindingsMap := make(map[string]string, len(cmd.Bindings)+2)
		for k, v := range cmd.Bindings {
			bindingsMap[k] = v
		}
		bindingsMap["oracle_surface"] = callerOracleSurface
		bindingsMap["requested_target_type"] = targetType
		if targetType == aggregateTypeTaskRun {
			bindingsMap["taskrun_id"] = targetID
		} else {
			delete(bindingsMap, "taskrun_id")
		}
		if _, exists := bindingsMap["target_node_id"]; exists {
			bindingsMap["target_node_id"] = nodeIDStr
		}

		keys := make([]string, 0, len(bindingsMap))
		for k := range bindingsMap {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		bindings := make([]gate.BindingEntry, 0, len(keys))
		for _, k := range keys {
			bindings = append(bindings, gate.BindingEntry{
				Key:         k,
				Kind:        gate.BindingKindString,
				StringValue: bindingsMap[k],
			})
		}

		gdView, err := s.gateSvc.OpenGateTx(txCtx, appgate.OpenGateCommand{
			BUID:                   cmd.BUID,
			ExpectedVersion:        0,
			GateID:                 string(gate.Gate3),
			TargetAggregateType:    decision.AggregateTypeDecisionNode,
			TargetAggregateID:      nodeIDStr,
			TargetAggregateVersion: node.AggregateVersion,
			Bindings:               bindings,
			AuthorUserID:           principal.OwnerUserID,
			Actor:                  actor,
			Principal:              principal,
			CorrelationID:          cmd.CorrelationID,
		})
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}

		out := toGateSnapshot(gdView)
		rawOut, err := json.Marshal(out)
		if err != nil {
			return appdecision.IdempotentActionResult{}, err
		}
		return appdecision.IdempotentActionResult{
			Status:           201,
			ResponseBody:     rawOut,
			AggregateID:      string(gdView.GateDecisionID),
			ResultingVersion: gdView.AggregateVersion,
		}, nil
	})
	if err != nil {
		return GateSnapshot{}, err
	}

	var out GateSnapshot
	if err := json.Unmarshal(replay.ResponseBody, &out); err != nil {
		return GateSnapshot{}, errorsx.Wrap(errorsx.CodeInternal, "decode gate.request_approval result", err)
	}
	return out, nil
}

func (s *Service) buildEdgeSummaries(
	ctx context.Context,
	principal identity.Principal,
	bu auditstore.BusinessUnitView,
	nodeID decision.NodeID,
) ([]agent.EdgeSummary, error) {
	edges, err := s.decisions.ListEdges(ctx, bu.BUID)
	if err != nil {
		return nil, err
	}
	nodes, err := s.decisions.ListNodes(ctx, bu.BUID)
	if err != nil {
		return nil, err
	}
	nodeByID := make(map[decision.NodeID]auditstore.DecisionNodeView, len(nodes))
	for _, n := range nodes {
		nodeByID[n.NodeID] = n
	}

	out := make([]agent.EdgeSummary, 0)
	for _, e := range edges {
		if !e.IsActive {
			continue
		}
		var (
			direction string
			peerID    decision.NodeID
		)
		switch {
		case e.SourceNodeID == nodeID:
			peerID = e.TargetNodeID
			if e.EdgeType == decision.EdgeSupports {
				direction = "downstream"
			} else {
				direction = "upstream"
			}
		case e.TargetNodeID == nodeID:
			peerID = e.SourceNodeID
			if e.EdgeType == decision.EdgeSupports {
				direction = "upstream"
			} else {
				direction = "downstream"
			}
		default:
			continue
		}

		peerTitle := ""
		peerState := ""
		if peer, ok := nodeByID[peerID]; ok && checkNodeGroupACL(principal, bu, peer) == nil {
			peerTitle = peer.Title
			peerState = string(peer.LifecycleState)
		} else {
			continue
		}

		out = append(out, agent.EdgeSummary{
			Direction:  direction,
			EdgeType:   string(e.EdgeType),
			PeerNodeID: string(peerID),
			PeerTitle:  peerTitle,
			PeerState:  peerState,
		})
	}
	return out, nil
}

func ensureProfileReadablePrincipal(p identity.Principal) error {
	if strings.TrimSpace(p.UserID) == "" {
		return errorsx.New(errorsx.CodeUnauthorized, "authentication required")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return errorsx.New(errorsx.CodeForbidden, "platform_admin cannot access business agent profile")
	}
	if p.IsAgent {
		if strings.TrimSpace(p.OwnerUserID) == "" {
			return errorsx.New(errorsx.CodeForbidden, "unbound agent cannot access profile")
		}
		if !hasExactScope(p.Scopes, scopeMCPRead) {
			return errorsx.New(errorsx.CodeForbidden, "agent token lacks required mcp:read scope")
		}
	}
	return nil
}

func ensureBusinessReadablePrincipal(p identity.Principal) error {
	if err := ensureProfileReadablePrincipal(p); err != nil {
		return err
	}
	if !hasReadableBusinessRole(p) {
		return errorsx.New(errorsx.CodeForbidden, "principal holds no readable business role")
	}
	return nil
}

func hasReadableBusinessRole(p identity.Principal) bool {
	return p.OwnerHasRole(identity.RoleSeller) ||
		p.OwnerHasRole(identity.RoleBuilder) ||
		p.OwnerHasRole(identity.RoleOperations) ||
		p.OwnerHasRole(identity.RoleBUOwner) ||
		p.OwnerHasRole(identity.RoleAuditor)
}

func exactValidBUIDs(items []string) []string {
	out := make([]string, 0, len(items))
	for _, v := range items {
		if v == "" || strings.TrimSpace(v) != v {
			continue
		}
		if decision.ValidateBUID(v) != nil {
			continue
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func checkExactBUAccess(p identity.Principal, buID string) error {
	if buID == "" || strings.TrimSpace(buID) != buID {
		return errorsx.New(errorsx.CodeInvalidArgument, "invalid bu_id")
	}
	if err := decision.ValidateBUID(buID); err != nil {
		return errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	for _, permitted := range p.BUIDs {
		if permitted != "" && strings.TrimSpace(permitted) == permitted && permitted == buID {
			return nil
		}
	}
	return errorsx.New(errorsx.CodeForbidden, "access denied to business unit "+buID)
}

func checkNodeGroupACL(p identity.Principal, bu auditstore.BusinessUnitView, node auditstore.DecisionNodeView) error {
	effGroup := node.VisibilityGroup
	if effGroup == "" {
		effGroup = bu.VisibilityGroup
	}
	if effGroup == "" || strings.TrimSpace(effGroup) != effGroup {
		return errorsx.New(errorsx.CodeForbidden, "node visibility_group is missing or invalid")
	}
	for _, g := range p.Groups {
		if g != "" && strings.TrimSpace(g) == g && g == effGroup {
			return nil
		}
	}
	return errorsx.New(errorsx.CodeForbidden, "access denied by visibility group ACL")
}

func (s *Service) ensureNodeGroupPermitted(ctx context.Context, principal identity.Principal, buID string, nodeID decision.NodeID) error {
	bu, err := s.decisions.GetBusinessUnit(ctx, buID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return errorsx.Wrap(errorsx.CodeNotFound, "business unit not found", err)
		}
		return err
	}
	node, err := s.decisions.GetNode(ctx, buID, nodeID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return nil
		}
		return err
	}
	return checkNodeGroupACL(principal, bu, node)
}

func (s *Service) precheckTaskRunNodeGroupACL(ctx context.Context, principal identity.Principal, buID, taskRunID, targetNodeID string) error {
	evts, err := s.events.ListAggregateEvents(ctx, aggregateTypeTaskRun, taskRunID)
	if err != nil {
		return err
	}
	if len(evts) == 0 {
		probeNodeID := strings.TrimSpace(targetNodeID)
		if probeNodeID == "" && strings.HasPrefix(taskRunID, "node-") {
			probeNodeID = taskRunID
		}
		if parsedProbe, parseErr := decision.ParseNodeID(probeNodeID); parseErr == nil {
			return s.ensureNodeGroupPermitted(ctx, principal, buID, parsedProbe)
		}
		return nil
	}
	startedPayload, foundStarted, err := findStartedTaskRun(evts)
	if err != nil {
		return err
	}
	if !foundStarted {
		return nil
	}
	if startedPayload.BUID != buID {
		return errorsx.New(errorsx.CodeForbidden, "task_run belongs to another business unit")
	}
	nodeID, err := decision.ParseNodeID(startedPayload.NodeID)
	if err != nil {
		return err
	}
	return s.ensureNodeGroupPermitted(ctx, principal, buID, nodeID)
}

func (s *Service) loadTaskRunAtVersion(
	ctx context.Context,
	buID, taskRunID string,
	expectedVer int64,
) (TaskRunPayloadV1, error) {
	evts, err := s.events.ListAggregateEvents(ctx, aggregateTypeTaskRun, taskRunID)
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	if len(evts) == 0 {
		return TaskRunPayloadV1{}, errorsx.New(errorsx.CodeNotFound, "task_run not found")
	}
	startedPayload, foundStarted, err := findStartedTaskRun(evts)
	if err != nil {
		return TaskRunPayloadV1{}, err
	}
	if !foundStarted {
		return TaskRunPayloadV1{}, errorsx.New(errorsx.CodeNotFound, "task_run has no GoalTaskRunStarted event")
	}
	if startedPayload.BUID != buID {
		return TaskRunPayloadV1{}, errorsx.New(errorsx.CodeForbidden, "task_run belongs to another business unit")
	}
	curTaskRunVer := evts[len(evts)-1].AggregateVersion
	if curTaskRunVer != expectedVer {
		return TaskRunPayloadV1{}, wrapConflictError(&auditstore.ConcurrencyConflictError{
			AggregateID:     taskRunID,
			ExpectedVersion: expectedVer,
			CurrentVersion:  curTaskRunVer,
		})
	}
	return startedPayload, nil
}

func findStartedTaskRun(evts []auditstore.EventEnvelope) (TaskRunPayloadV1, bool, error) {
	for _, ev := range evts {
		if ev.EventType == "GoalTaskRunStarted" {
			var payload TaskRunPayloadV1
			if err := json.Unmarshal(ev.Payload, &payload); err != nil {
				return TaskRunPayloadV1{}, false, err
			}
			return payload, true, nil
		}
	}
	return TaskRunPayloadV1{}, false, nil
}

func validateGate3AuthoritativeBindings(targetType, targetID string, bindings map[string]string) error {
	if v, exists := bindings["requested_target_type"]; exists && v != targetType {
		return ddd.NewRuleViolation("BINDING_TARGET_MISMATCH", "bindings.requested_target_type does not match target_aggregate_type")
	}
	if v, exists := bindings["taskrun_id"]; exists {
		if targetType != aggregateTypeTaskRun || v != targetID {
			return ddd.NewRuleViolation("BINDING_TARGET_MISMATCH", "bindings.taskrun_id does not match target task_run")
		}
	}
	return nil
}

func authorizeMCPTool(p identity.Principal, toolName, buID string) error {
	if strings.TrimSpace(p.UserID) == "" || !p.IsAgent || strings.TrimSpace(p.OwnerUserID) == "" || p.Via != identity.ViaMCP {
		return errorsx.New(errorsx.CodeUnauthorized, "valid MCP PAT agent principal is required")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return errorsx.New(errorsx.CodeForbidden, "platform_admin PAT is forbidden on MCP")
	}

	var requiredScope string
	var isWrite bool
	switch toolName {
	case agent.ToolPromiseRead, agent.ToolGoalGetSnapshot:
		requiredScope = scopeMCPRead
		isWrite = false
	case agent.ToolSpecPropose, agent.ToolGoalStart, agent.ToolTaskRunSubmitEvidence, agent.ToolGateRequestApproval:
		requiredScope = scopeMCPWrite
		isWrite = true
	default:
		return errorsx.New(errorsx.CodeForbidden, "unknown mcp tool")
	}

	if !hasExactScope(p.Scopes, requiredScope) {
		return errorsx.New(errorsx.CodeForbidden, "PAT lacks required scope "+requiredScope)
	}
	if isWrite && p.OwnerHasRole(identity.RoleAuditor) {
		return errorsx.New(errorsx.CodeForbidden, "auditor-owned PAT is strictly read-only")
	}

	switch toolName {
	case agent.ToolPromiseRead, agent.ToolGoalGetSnapshot:
		if !hasReadableBusinessRole(p) {
			return errorsx.New(errorsx.CodeForbidden, "PAT owner holds no readable business role")
		}
	case agent.ToolSpecPropose:
		if !p.OwnerHasRole(identity.RoleSeller) && !p.OwnerHasRole(identity.RoleBuilder) && !p.OwnerHasRole(identity.RoleBUOwner) {
			return errorsx.New(errorsx.CodeForbidden, "spec.propose requires owner role seller, builder, or bu_owner")
		}
	case agent.ToolGoalStart:
		if !p.OwnerHasRole(identity.RoleBuilder) {
			return errorsx.New(errorsx.CodeForbidden, "goal.start requires owner role builder")
		}
	case agent.ToolTaskRunSubmitEvidence, agent.ToolGateRequestApproval:
		if !p.OwnerHasRole(identity.RoleBuilder) && !p.OwnerHasRole(identity.RoleOperations) {
			return errorsx.New(errorsx.CodeForbidden, toolName+" requires owner role builder or operations")
		}
	}

	return checkExactBUAccess(p, buID)
}

func hasExactScope(scopes []string, want string) bool {
	for _, s := range scopes {
		if s != "" && strings.TrimSpace(s) == s && s == want {
			return true
		}
	}
	return false
}

func checkOwnerSpoofing(p identity.Principal, ownerUserID string) error {
	if strings.TrimSpace(ownerUserID) == "" || ownerUserID != p.OwnerUserID {
		return errorsx.New(errorsx.CodeForbidden, "owner_user_id must strictly match PAT owner_user_id")
	}
	return nil
}

func parseIfMatchVersion(raw string) (int64, error) {
	trimmed := strings.TrimSpace(raw)
	matches := ifMatchPattern.FindStringSubmatch(trimmed)
	if len(matches) != 2 {
		return 0, errorsx.New(errorsx.CodeInvalidArgument, `if_match must be a strong ETag matching ^"[0-9]+"$`)
	}
	ver, err := strconv.ParseInt(matches[1], 10, 64)
	if err != nil || ver < 0 {
		return 0, errorsx.New(errorsx.CodeInvalidArgument, "if_match version is invalid")
	}
	return ver, nil
}

func parseIdempotencyUUID(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if !uuidPattern.MatchString(trimmed) {
		return "", errorsx.New(errorsx.CodeInvalidArgument, "idempotency_key must be a valid UUID")
	}
	return strings.ToLower(trimmed), nil
}

func mcpAgentActor(p identity.Principal) (identity.Actor, error) {
	return identity.NewActor(p.UserID, identity.RoleAgent, identity.ViaMCP, p.OwnerUserID)
}

func mcpIdempotencyPrincipal(p identity.Principal) string {
	tokID := p.TokenID
	if tokID == "" {
		tokID = p.UserID
	}
	return "mcp:" + p.OwnerUserID + ":" + tokID
}

func ownerRoleForSpecPropose(p identity.Principal) (identity.Role, error) {
	for _, candidate := range []identity.Role{identity.RoleBuilder, identity.RoleSeller, identity.RoleBUOwner} {
		if p.OwnerHasRole(candidate) {
			return candidate, nil
		}
	}
	return "", errorsx.New(errorsx.CodeForbidden, "owner holds no eligible role for spec.propose")
}

func findValidActiveGate(views []auditstore.GateDecisionView, gateID gate.GateID, targetVersion int64, now time.Time) (auditstore.GateDecisionView, bool) {
	for i := len(views) - 1; i >= 0; i-- {
		v := views[i]
		if v.GateID == gateID &&
			v.State == gate.StateActive &&
			v.TargetAggregateType == decision.AggregateTypeDecisionNode &&
			v.TargetAggregateVersion == targetVersion &&
			v.ExpiresAt.After(now) {
			return v, true
		}
	}
	return auditstore.GateDecisionView{}, false
}

func stringBinding(bindings map[string]any, key string) string {
	if len(bindings) == 0 {
		return ""
	}
	raw, ok := bindings[key]
	if !ok || raw == nil {
		return ""
	}
	s, ok := raw.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func findMatchingActiveTCA(
	views []auditstore.GateDecisionView,
	targetType, targetID string,
	expectedVer int64,
	now time.Time,
	expectedOracleSurface, expectedGate2ID string,
) (auditstore.GateDecisionView, error) {
	expectedOracle := strings.TrimSpace(expectedOracleSurface)
	expectedGate2 := strings.TrimSpace(expectedGate2ID)

	activeTCAs := make([]auditstore.GateDecisionView, 0)
	for i := len(views) - 1; i >= 0; i-- {
		v := views[i]
		if v.GateID == gate.GateTCA &&
			v.State == gate.StateActive &&
			v.TargetAggregateType == targetType &&
			v.TargetAggregateID == targetID &&
			v.TargetAggregateVersion == expectedVer &&
			v.ExpiresAt.After(now) {
			activeTCAs = append(activeTCAs, v)
		}
	}
	if len(activeTCAs) == 0 {
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
			"MISSING_ACTIVE_TCA",
			fmt.Sprintf("active unexpired TCA gate matching node version %d is required", expectedVer),
		)
	}

	if expectedOracle == "" {
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
			"TCA_ORACLE_SURFACE_MISMATCH",
			"oracle_surface does not match active TCA binding",
		)
	}

	oracleMatched := false
	for _, g := range activeTCAs {
		tcaOracle := stringBinding(g.Bindings, "oracle_surface")
		tcaGate2 := stringBinding(g.Bindings, "gate2_approval")
		if tcaOracle != "" && tcaOracle == expectedOracle {
			oracleMatched = true
			if expectedGate2 == "" || tcaGate2 == expectedGate2 {
				return g, nil
			}
		}
	}

	if oracleMatched {
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
			"TCA_GATE2_BINDING_MISMATCH",
			"active TCA gate2_approval does not match TaskRun Gate2 decision",
		)
	}
	return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
		"TCA_ORACLE_SURFACE_MISMATCH",
		"oracle_surface does not match active TCA binding",
	)
}

func computeSpecManifestDigest(title, summary string, rules, cornerCases []string) string {
	payload, _ := json.Marshal(map[string]any{
		"title":        strings.TrimSpace(title),
		"summary":      strings.TrimSpace(summary),
		"rules":        rules,
		"corner_cases": cornerCases,
	})
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func computeCommandFingerprint(cmd any) (string, error) {
	raw, err := json.Marshal(cmd)
	if err != nil {
		return "", errorsx.Wrap(errorsx.CodeInternal, "marshal command fingerprint", err)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	var val any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&val); err == nil {
		if err := enc.Encode(val); err == nil {
			raw = bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
		}
	}
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

func wrapConflictError(err error) error {
	var conflict *auditstore.ConcurrencyConflictError
	if errors.As(err, &conflict) {
		return errorsx.Wrap(errorsx.CodeConflict, "optimistic locking conflict", conflict).
			WithDetail("current_version", conflict.CurrentVersion).
			WithDetail("expected_version", conflict.ExpectedVersion).
			WithDetail("aggregate_id", conflict.AggregateID)
	}
	return err
}

func toDomainWhyRefs(in []WhyRefInput, fallbackNow time.Time) []decision.WhyReference {
	out := make([]decision.WhyReference, 0, len(in))
	for _, r := range in {
		ts := r.CapturedAt
		if ts.IsZero() {
			ts = fallbackNow
		}
		out = append(out, decision.WhyReference{
			SourceType:        r.SourceType,
			SnapshotCASDigest: r.SnapshotCASDigest,
			SourceID:          r.SourceID,
			Summary:           r.Summary,
			CapturedAt:        ts.UTC(),
		})
	}
	return out
}

func fromDomainWhyRefs(in []decision.WhyReference) []WhyRefInput {
	if len(in) == 0 {
		return nil
	}
	out := make([]WhyRefInput, 0, len(in))
	for _, r := range in {
		out = append(out, WhyRefInput{
			SourceType:        r.SourceType,
			SnapshotCASDigest: r.SnapshotCASDigest,
			SourceID:          r.SourceID,
			Summary:           r.Summary,
			CapturedAt:        r.CapturedAt,
		})
	}
	return out
}

func toPromiseSummary(n auditstore.DecisionNodeView) PromiseSummary {
	return PromiseSummary{
		NodeID:           string(n.NodeID),
		BUID:             n.BUID,
		NodeType:         string(n.NodeType),
		LifecycleState:   string(n.LifecycleState),
		AggregateVersion: n.AggregateVersion,
		Title:            n.Title,
		Summary:          n.Summary,
		WhyRefs:          fromDomainWhyRefs(n.WhyRefs),
		Rules:            slices.Clone(n.Rules),
		CornerCases:      slices.Clone(n.CornerCases),
	}
}

func toGateSnapshot(g auditstore.GateDecisionView) GateSnapshot {
	return GateSnapshot{
		GateDecisionID:         string(g.GateDecisionID),
		BUID:                   g.BUID,
		GateID:                 string(g.GateID),
		State:                  string(g.State),
		TargetAggregateType:    g.TargetAggregateType,
		TargetAggregateID:      g.TargetAggregateID,
		TargetAggregateVersion: g.TargetAggregateVersion,
		AuthorUserID:           g.AuthorUserID,
		ExpiresAt:              g.ExpiresAt,
	}
}

func toNodeSnapshot(n auditstore.DecisionNodeView, edges []EdgeSnapshot, gates []GateSnapshot) NodeSnapshot {
	return NodeSnapshot{
		NodeID:           string(n.NodeID),
		BUID:             n.BUID,
		NodeType:         string(n.NodeType),
		LifecycleState:   string(n.LifecycleState),
		RiskTier:         string(n.RiskTier),
		AggregateVersion: n.AggregateVersion,
		Title:            n.Title,
		Summary:          n.Summary,
		OwnerUserID:      n.OwnerUserID,
		WhyRefs:          fromDomainWhyRefs(n.WhyRefs),
		Rules:            slices.Clone(n.Rules),
		CornerCases:      slices.Clone(n.CornerCases),
		RelatedEdges:     edges,
		Gates:            gates,
	}
}
