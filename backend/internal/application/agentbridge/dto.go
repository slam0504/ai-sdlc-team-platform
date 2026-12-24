package agentbridge

import (
	"regexp"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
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
type WhyRefInput = txkit.WhyRefDTO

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
