package decision

import (
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

const (
	AggregateTypeDecisionNode = "decision_node"
	AggregateTypeImpactEdge   = "impact_edge"
)

// DecisionNodeProposed is recorded when a new DecisionNode is created in Proposed state.
type DecisionNodeProposed struct {
	ddd.BaseEvent
	BUID                  string
	NodeType              NodeType
	LifecycleState        LifecycleState
	RiskTier              RiskTier
	Title                 string
	Summary               string
	OwnerUserID           string
	OwnerRole             identity.Role
	ActivePayingCustomers int
	VisibilityGroup       string
	SpecDigest            string
	CodeCommitSHA         string
	TaskRunID             string
	WhyRefs               []WhyReference
	Rules                 []string
	CornerCases           []string
}

// DecisionNodeRevised is recorded when a non-terminal DecisionNode is revised.
type DecisionNodeRevised struct {
	ddd.BaseEvent
	BUID                  string
	Title                 string
	Summary               string
	RiskTier              RiskTier
	ActivePayingCustomers int
	SpecDigest            string
	CodeCommitSHA         string
	TaskRunID             string
	WhyRefs               []WhyReference
	Rules                 []string
	CornerCases           []string
}

// DecisionNodeActivated is recorded when a DecisionNode transitions to Active.
type DecisionNodeActivated struct {
	ddd.BaseEvent
	BUID             string
	FromState        LifecycleState
	ActorRole        identity.Role
	ConfirmationNote string
	WhyRefs          []WhyReference
}

// DecisionNodeMarkedStale is recorded when an Active DecisionNode becomes Stale.
type DecisionNodeMarkedStale struct {
	ddd.BaseEvent
	BUID      string
	Reason    string
	ActorRole identity.Role
}

// DecisionNodeMarkedLikelyOverturned is recorded when an Active DecisionNode transitions to LikelyOverturned.
type DecisionNodeMarkedLikelyOverturned struct {
	ddd.BaseEvent
	BUID      string
	Reason    string
	ActorRole identity.Role
}

// DecisionNodeSuperseded is recorded when a DecisionNode transitions to Superseded.
type DecisionNodeSuperseded struct {
	ddd.BaseEvent
	BUID             string
	FromState        LifecycleState
	ActorRole        identity.Role
	ConfirmationNote string
}

// DecisionNodeDropped is recorded when a DecisionNode transitions to Dropped.
type DecisionNodeDropped struct {
	ddd.BaseEvent
	BUID             string
	FromState        LifecycleState
	ActorRole        identity.Role
	ConfirmationNote string
}

// ImpactEdgeCreated is recorded when a new ImpactEdge is created.
type ImpactEdgeCreated struct {
	ddd.BaseEvent
	BUID         string
	SourceNodeID NodeID
	TargetNodeID NodeID
	EdgeType     EdgeType
}

func newBaseNodeEvent(eventID, name string, id NodeID, version int64, now time.Time) ddd.BaseEvent {
	return ddd.BaseEvent{
		ID:            eventID,
		Name:          name,
		AggregateKey:  string(id),
		AggregateKind: AggregateTypeDecisionNode,
		At:            now.UTC(),
		Ver:           version,
	}
}
