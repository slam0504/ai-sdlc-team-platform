package auditstore

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// ErrNotFound indicates a requested aggregate or projection row does not exist.
var ErrNotFound = errors.New("auditstore: not found")

// ConcurrencyConflictError carries the current aggregate version for RFC 9457 409 responses.
type ConcurrencyConflictError struct {
	AggregateID     string
	ExpectedVersion int64
	CurrentVersion  int64
}

func (e *ConcurrencyConflictError) Error() string {
	return "auditstore: optimistic locking conflict"
}

// EventEnvelope represents the 14-field canonical event record plus gapless EventSeq and BUID.
type EventEnvelope struct {
	EventSeq         int64
	EventID          string
	BUID             string
	AggregateType    string
	AggregateID      string
	AggregateVersion int64
	EventType        string
	SchemaVersion    int
	OccurredAt       time.Time
	Actor            identity.Actor
	CausationID      string
	CorrelationID    string
	PIIClass         string
	PrevHash         string
	Hash             string
	Payload          json.RawMessage
}

// AppendInput defines the input to append a single event with optimistic concurrency verification.
type AppendInput struct {
	EventID         string
	BUID            string
	AggregateType   string
	AggregateID     string
	ExpectedVersion int64
	EventType       string
	SchemaVersion   int
	OccurredAt      time.Time
	Actor           identity.Actor
	CausationID     string
	CorrelationID   string
	PIIClass        string
	Payload         json.RawMessage
}

// ChainHead represents the single-row audit_chain_head state.
type ChainHead struct {
	StreamID     string
	LastEventSeq int64
	LastHash     string
	UpdatedAt    time.Time
}

// ChainVerificationResult reports hash-chain integrity across all persisted events.
type ChainVerificationResult struct {
	Valid        bool
	TotalEvents  int64
	LastEventSeq int64
	LastHash     string
	BrokenAtSeq  int64
	FailureNote  string
}

// IdempotencyKey uniquely scopes an inbound write request AFTER authz passes.
type IdempotencyKey struct {
	PrincipalUserID string
	BUID            string
	Operation       string
	Key             string
}

// IdempotencyRecord stores a completed write response for safe replay.
type IdempotencyRecord struct {
	Scope              IdempotencyKey
	RequestFingerprint string
	ResponseStatus     int
	ResponseBody       json.RawMessage
	AggregateID        string
	ResultingVersion   int64
	ExpiresAt          time.Time
}

// BusinessUnitView is the read model for a Business Unit.
type BusinessUnitView struct {
	BUID            string
	Name            string
	Description     string
	VisibilityGroup string
	CreatedAt       time.Time
}

// DecisionNodeView is the CQRS read projection of a DecisionNode.
type DecisionNodeView struct {
	NodeID                decision.NodeID
	BUID                  string
	NodeType              decision.NodeType
	LifecycleState        decision.LifecycleState
	RiskTier              decision.RiskTier
	AggregateVersion      int64
	Title                 string
	Summary               string
	OwnerUserID           string
	OwnerRole             identity.Role
	ActivePayingCustomers int
	VisibilityGroup       string
	SpecDigest            string
	CodeCommitSHA         string
	TaskRunID             string
	WhyRefs               []decision.WhyReference
	Rules                 []string
	CornerCases           []string
	StaleReason           string
	LastEventSeq          int64
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// GateDecisionView is the CQRS read projection of a GateDecision.
type GateDecisionView struct {
	GateDecisionID         gate.GateDecisionID
	BUID                   string
	GateID                 gate.GateID
	State                  gate.State
	TargetAggregateType    string
	TargetAggregateID      string
	TargetAggregateVersion int64
	AuthorUserID           string
	ForbidAuthorApproval   bool
	MinApprovers           int
	RequiredRoles          []identity.Role
	MandatoryRoles         []identity.Role
	Approvals              []gate.ApprovalRecord
	Bindings               map[string]any
	ExpiresAt              time.Time
	AggregateVersion       int64
	LastEventSeq           int64
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// EventStore persists immutable events with zero-gap sequencing and SHA-256 hash chaining.
type EventStore interface {
	Append(ctx context.Context, in AppendInput) (EventEnvelope, error)
	ListEvents(ctx context.Context, buID string, limit int) ([]EventEnvelope, error)
	ListAggregateEvents(ctx context.Context, aggregateType, aggregateID string) ([]EventEnvelope, error)
	ReadChainHead(ctx context.Context) (ChainHead, error)
	VerifyHashChain(ctx context.Context) (ChainVerificationResult, error)
}

// IdempotencyStore manages scoped inbound write idempotency inside the same DB transaction.
type IdempotencyStore interface {
	LockScope(ctx context.Context, key IdempotencyKey) error
	Get(ctx context.Context, key IdempotencyKey) (IdempotencyRecord, bool, error)
	Save(ctx context.Context, rec IdempotencyRecord) error
}

// DecisionRepository manages CQRS projections for Business Units, DecisionNodes, and ImpactEdges.
type DecisionRepository interface {
	UpsertBusinessUnit(ctx context.Context, bu BusinessUnitView) error
	ListBusinessUnits(ctx context.Context, permittedBUIDs []string) ([]BusinessUnitView, error)
	GetBusinessUnit(ctx context.Context, buID string) (BusinessUnitView, error)

	UpsertNode(ctx context.Context, node DecisionNodeView) error
	GetNode(ctx context.Context, buID string, nodeID decision.NodeID) (DecisionNodeView, error)
	ListNodes(ctx context.Context, buID string) ([]DecisionNodeView, error)

	UpsertEdge(ctx context.Context, edge decision.ImpactEdge, lastEventSeq int64) error
	ListEdges(ctx context.Context, buID string) ([]decision.ImpactEdge, error)
	ListDownstreamEdges(ctx context.Context, buID string, upstreamNodeID decision.NodeID) ([]decision.ImpactEdge, error)
}

// GateRepository manages CQRS projections for GateDecisions.
type GateRepository interface {
	LockTargetForDecision(ctx context.Context, targetAggregateType, targetAggregateID string) error
	UpsertGate(ctx context.Context, gd GateDecisionView) error
	GetGate(ctx context.Context, buID string, gateDecisionID gate.GateDecisionID) (GateDecisionView, error)
	ListGates(ctx context.Context, buID string) ([]GateDecisionView, error)
	FindLatestActiveGate(ctx context.Context, buID string, targetAggregateID string, gateID gate.GateID) (GateDecisionView, bool, error)
	ListGatesForTarget(ctx context.Context, buID string, targetAggregateID string) ([]GateDecisionView, error)
}

// KnowledgeIndex performs SQL-level Pre-Prompt ACL filtering across all company projects.
type KnowledgeIndex interface {
	SearchPermitted(ctx context.Context, scope collab.ACLScope, query string, limit int) ([]collab.KnowledgeChunk, error)
}
