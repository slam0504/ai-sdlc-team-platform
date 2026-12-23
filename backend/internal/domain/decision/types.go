package decision

import (
	"regexp"
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
)

// NodeID is the strongly-typed aggregate identifier for a DecisionNode.
type NodeID string

// EdgeID is the strongly-typed identifier for an ImpactEdge.
type EdgeID string

var (
	nodeIDPattern = regexp.MustCompile(`^node-[a-z0-9][a-z0-9-]{1,62}$`)
	buIDPattern   = regexp.MustCompile(`^bu-[a-z0-9][a-z0-9-]{1,48}$`)
)

// ParseNodeID validates a DecisionNode ID.
func ParseNodeID(raw string) (NodeID, error) {
	if !nodeIDPattern.MatchString(raw) {
		return "", ddd.NewRuleViolation("INVALID_NODE_ID", "node_id must match ^node-[a-z0-9][a-z0-9-]{1,62}$")
	}
	return NodeID(raw), nil
}

// ValidateBUID validates a Business Unit identifier.
func ValidateBUID(raw string) error {
	if !buIDPattern.MatchString(raw) {
		return ddd.NewRuleViolation("INVALID_BU_ID", "bu_id must match ^bu-[a-z0-9][a-z0-9-]{1,48}$")
	}
	return nil
}

// NodeType enumerates the 17 canonical Decision Node types from docs/glossary.md.
type NodeType string

const (
	NodePlanInput     NodeType = "plan_input"
	NodeStrategy      NodeType = "strategy"
	NodeBusinessModel NodeType = "business_model"
	NodeGoal          NodeType = "goal"
	NodePlan          NodeType = "plan"
	NodePromise       NodeType = "promise"
	NodeSegment       NodeType = "segment"
	NodeOffer         NodeType = "offer"
	NodeChannel       NodeType = "channel"
	NodeAssumption    NodeType = "assumption"
	NodeMechanism     NodeType = "mechanism"
	NodeFeature       NodeType = "feature"
	NodeSpec          NodeType = "spec"
	NodeAPI           NodeType = "api"
	NodeDatabase      NodeType = "database"
	NodeIntegration   NodeType = "integration"
	NodeBuild         NodeType = "build"
)

var validNodeTypes = []NodeType{
	NodePlanInput, NodeStrategy, NodeBusinessModel, NodeGoal, NodePlan,
	NodePromise, NodeSegment, NodeOffer, NodeChannel, NodeAssumption,
	NodeMechanism, NodeFeature, NodeSpec, NodeAPI, NodeDatabase,
	NodeIntegration, NodeBuild,
}

// ParseNodeType validates and returns one of the 17 canonical NodeType values.
func ParseNodeType(raw string) (NodeType, error) {
	t := NodeType(strings.TrimSpace(raw))
	if !t.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_NODE_TYPE", "unsupported node_type: "+raw)
	}
	return t, nil
}

// IsValid reports whether t is a canonical NodeType.
func (t NodeType) IsValid() bool {
	return slices.Contains(validNodeTypes, t)
}

// LifecycleState enumerates the 6 canonical Decision Node lifecycle states.
type LifecycleState string

const (
	StateProposed         LifecycleState = "Proposed"
	StateActive           LifecycleState = "Active"
	StateStale            LifecycleState = "Stale"
	StateLikelyOverturned LifecycleState = "LikelyOverturned"
	StateSuperseded       LifecycleState = "Superseded"
	StateDropped          LifecycleState = "Dropped"
)

// IsValid reports whether s is a canonical LifecycleState.
func (s LifecycleState) IsValid() bool {
	switch s {
	case StateProposed, StateActive, StateStale, StateLikelyOverturned, StateSuperseded, StateDropped:
		return true
	default:
		return false
	}
}

// IsTerminal reports whether s is a terminal state (Superseded or Dropped).
func (s LifecycleState) IsTerminal() bool {
	return s == StateSuperseded || s == StateDropped
}

// RiskTier enumerates deterministic Dual-Loop risk levels.
type RiskTier string

const (
	RiskLow  RiskTier = "low"
	RiskHigh RiskTier = "high"
)

// IsValid reports whether r is low or high.
func (r RiskTier) IsValid() bool {
	return r == RiskLow || r == RiskHigh
}

// ComputeRiskTier deterministically derives the risk tier for a node.
func ComputeRiskTier(nodeType NodeType, activePayingCustomers int) RiskTier {
	if activePayingCustomers > 0 {
		return RiskHigh
	}
	switch nodeType {
	case NodePromise, NodeSpec, NodeAPI, NodeDatabase, NodeIntegration, NodeBuild:
		return RiskHigh
	default:
		return RiskLow
	}
}

// EdgeType enumerates the 5 canonical Impact Edge semantics.
type EdgeType string

const (
	EdgeSupports    EdgeType = "supports"
	EdgeImplements  EdgeType = "implements"
	EdgeDependsOn   EdgeType = "depends_on"
	EdgeValidatedBy EdgeType = "validated_by"
	EdgeContradicts EdgeType = "contradicts"
)

var validEdgeTypes = []EdgeType{
	EdgeSupports, EdgeImplements, EdgeDependsOn, EdgeValidatedBy, EdgeContradicts,
}

// ParseEdgeType validates and returns one of the 5 canonical EdgeType values.
func ParseEdgeType(raw string) (EdgeType, error) {
	e := EdgeType(strings.TrimSpace(raw))
	if !e.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_EDGE_TYPE", "unsupported edge_type: "+raw)
	}
	return e, nil
}

// IsValid reports whether e is a canonical EdgeType.
func (e EdgeType) IsValid() bool {
	return slices.Contains(validEdgeTypes, e)
}

// PropagatesStale reports whether upstream changes propagate Stale across this edge type.
func (e EdgeType) PropagatesStale() bool {
	return e == EdgeDependsOn || e == EdgeImplements || e == EdgeSupports
}

// WhyReference captures an immutable evidence link justifying a decision.
type WhyReference struct {
	SourceType        string
	SnapshotCASDigest string
	SourceID          string
	Summary           string
	CapturedAt        time.Time
}

// ImpactEdge is a directed semantic link between two DecisionNodes.
type ImpactEdge struct {
	ID               EdgeID
	BUID             string
	SourceNodeID     NodeID
	TargetNodeID     NodeID
	EdgeType         EdgeType
	AggregateVersion int64
	IsActive         bool
	UpdatedAt        time.Time
}

// NewImpactEdge validates invariants (including no self-loop) and builds an ImpactEdge.
func NewImpactEdge(id EdgeID, buID string, source, target NodeID, edgeType EdgeType, now time.Time) (ImpactEdge, error) {
	if err := ValidateBUID(buID); err != nil {
		return ImpactEdge{}, err
	}
	if source == "" || target == "" {
		return ImpactEdge{}, ddd.NewRuleViolation("EDGE_ENDPOINT_REQUIRED", "source and target node_id are required")
	}
	if source == target {
		return ImpactEdge{}, ddd.NewRuleViolation("EDGE_SELF_LOOP", "impact edge cannot connect a node to itself")
	}
	if !edgeType.IsValid() {
		return ImpactEdge{}, ddd.NewRuleViolation("INVALID_EDGE_TYPE", "invalid impact edge type")
	}
	return ImpactEdge{
		ID:               id,
		BUID:             buID,
		SourceNodeID:     source,
		TargetNodeID:     target,
		EdgeType:         edgeType,
		AggregateVersion: 1,
		IsActive:         true,
		UpdatedAt:        now.UTC(),
	}, nil
}
