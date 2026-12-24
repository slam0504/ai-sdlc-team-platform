package httpapi

import (
	"encoding/json"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

type whyRefDTO struct {
	SourceType        string    `json:"source_type"`
	SnapshotCASDigest string    `json:"snapshot_cas_digest"`
	SourceID          string    `json:"source_id,omitempty"`
	Summary           string    `json:"summary"`
	CapturedAt        time.Time `json:"captured_at"`
}

func toDomainWhyRefs(in []whyRefDTO) []decision.WhyReference {
	if len(in) == 0 {
		return nil
	}
	out := make([]decision.WhyReference, 0, len(in))
	for _, r := range in {
		out = append(out, decision.WhyReference{
			SourceType:        r.SourceType,
			SnapshotCASDigest: r.SnapshotCASDigest,
			SourceID:          r.SourceID,
			Summary:           r.Summary,
			CapturedAt:        r.CapturedAt,
		})
	}
	return out
}

func fromDomainWhyRefs(in []decision.WhyReference) []whyRefDTO {
	if len(in) == 0 {
		return nil
	}
	out := make([]whyRefDTO, 0, len(in))
	for _, r := range in {
		out = append(out, whyRefDTO{
			SourceType:        r.SourceType,
			SnapshotCASDigest: r.SnapshotCASDigest,
			SourceID:          r.SourceID,
			Summary:           r.Summary,
			CapturedAt:        r.CapturedAt,
		})
	}
	return out
}

type createNodeRequest struct {
	BUID                  string      `json:"bu_id"`
	NodeType              string      `json:"node_type"`
	InitialState          string      `json:"initial_state"`
	Title                 string      `json:"title"`
	Summary               string      `json:"summary"`
	OwnerUserID           string      `json:"owner_user_id"`
	OwnerRole             string      `json:"owner_role"`
	ActivePayingCustomers int         `json:"active_paying_customers"`
	VisibilityGroup       string      `json:"visibility_group"`
	SpecDigest            string      `json:"spec_digest"`
	CodeCommitSHA         string      `json:"code_commit_sha"`
	TaskRunID             string      `json:"taskrun_id"`
	WhyRefs               []whyRefDTO `json:"why_refs"`
	Rules                 []string    `json:"rules"`
	CornerCases           []string    `json:"corner_cases"`
}

type reviseNodeRequest struct {
	Title                 *string     `json:"title"`
	Summary               *string     `json:"summary"`
	ActivePayingCustomers *int        `json:"active_paying_customers"`
	SpecDigest            *string     `json:"spec_digest"`
	CodeCommitSHA         *string     `json:"code_commit_sha"`
	TaskRunID             *string     `json:"taskrun_id"`
	WhyRefs               []whyRefDTO `json:"why_refs"`
	Rules                 []string    `json:"rules"`
	CornerCases           []string    `json:"corner_cases"`
}

type confirmLowRiskRequest struct {
	ConfirmedByRole      string      `json:"confirmed_by_role"`
	RiskTier             string      `json:"risk_tier"`
	TargetLifecycleState string      `json:"target_lifecycle_state"`
	ConfirmationNote     string      `json:"confirmation_note"`
	WhyRefs              []whyRefDTO `json:"why_refs"`
}

type transitionLowRiskRequest struct {
	DecisionAction       string `json:"decision_action"`
	FromLifecycleState   string `json:"from_lifecycle_state"`
	TargetLifecycleState string `json:"target_lifecycle_state"`
	RiskTier             string `json:"risk_tier"`
	ActorRole            string `json:"actor_role"`
	ConfirmationNote     string `json:"confirmation_note"`
	Reason               string `json:"reason"`
	Note                 string `json:"note"`
}

type createImpactEdgeRequest struct {
	BUID         string `json:"bu_id"`
	SourceNodeID string `json:"source_node_id"`
	TargetNodeID string `json:"target_node_id"`
	EdgeType     string `json:"edge_type"`
}

type decisionNodeResponse struct {
	NodeID                string      `json:"node_id"`
	BUID                  string      `json:"bu_id"`
	NodeType              string      `json:"node_type"`
	LifecycleState        string      `json:"lifecycle_state"`
	RiskTier              string      `json:"risk_tier"`
	AggregateVersion      int64       `json:"aggregate_version"`
	Title                 string      `json:"title"`
	Summary               string      `json:"summary"`
	OwnerUserID           string      `json:"owner_user_id"`
	OwnerRole             string      `json:"owner_role"`
	ActivePayingCustomers int         `json:"active_paying_customers"`
	VisibilityGroup       string      `json:"visibility_group,omitempty"`
	SpecDigest            string      `json:"spec_digest,omitempty"`
	CodeCommitSHA         string      `json:"code_commit_sha,omitempty"`
	TaskRunID             string      `json:"taskrun_id,omitempty"`
	WhyRefs               []whyRefDTO `json:"why_refs,omitempty"`
	Rules                 []string    `json:"rules,omitempty"`
	CornerCases           []string    `json:"corner_cases,omitempty"`
	StaleReason           string      `json:"stale_reason,omitempty"`
	CreatedAt             time.Time   `json:"created_at"`
	UpdatedAt             time.Time   `json:"updated_at"`
}

func toNodeResponse(v auditstore.DecisionNodeView) decisionNodeResponse {
	return decisionNodeResponse{
		NodeID:                string(v.NodeID),
		BUID:                  v.BUID,
		NodeType:              string(v.NodeType),
		LifecycleState:        string(v.LifecycleState),
		RiskTier:              string(v.RiskTier),
		AggregateVersion:      v.AggregateVersion,
		Title:                 v.Title,
		Summary:               v.Summary,
		OwnerUserID:           v.OwnerUserID,
		OwnerRole:             string(v.OwnerRole),
		ActivePayingCustomers: v.ActivePayingCustomers,
		VisibilityGroup:       v.VisibilityGroup,
		SpecDigest:            v.SpecDigest,
		CodeCommitSHA:         v.CodeCommitSHA,
		TaskRunID:             v.TaskRunID,
		WhyRefs:               fromDomainWhyRefs(v.WhyRefs),
		Rules:                 v.Rules,
		CornerCases:           v.CornerCases,
		StaleReason:           v.StaleReason,
		CreatedAt:             v.CreatedAt,
		UpdatedAt:             v.UpdatedAt,
	}
}

type impactEdgeResponse struct {
	EdgeID           string    `json:"edge_id"`
	BUID             string    `json:"bu_id"`
	SourceNodeID     string    `json:"source_node_id"`
	TargetNodeID     string    `json:"target_node_id"`
	EdgeType         string    `json:"edge_type"`
	AggregateVersion int64     `json:"aggregate_version"`
	IsActive         bool      `json:"is_active"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func toEdgeResponse(e decision.ImpactEdge) impactEdgeResponse {
	return impactEdgeResponse{
		EdgeID:           string(e.ID),
		BUID:             e.BUID,
		SourceNodeID:     string(e.SourceNodeID),
		TargetNodeID:     string(e.TargetNodeID),
		EdgeType:         string(e.EdgeType),
		AggregateVersion: e.AggregateVersion,
		IsActive:         e.IsActive,
		UpdatedAt:        e.UpdatedAt,
	}
}

type actorResponse struct {
	UserID      string `json:"user_id"`
	Role        string `json:"role"`
	Via         string `json:"via"`
	OwnerUserID string `json:"owner_user_id,omitempty"`
}

type eventEnvelopeResponse struct {
	EventSeq         int64           `json:"event_seq"`
	EventID          string          `json:"event_id"`
	BUID             string          `json:"bu_id"`
	AggregateType    string          `json:"aggregate_type"`
	AggregateID      string          `json:"aggregate_id"`
	AggregateVersion int64           `json:"aggregate_version"`
	EventType        string          `json:"event_type"`
	SchemaVersion    int             `json:"schema_version"`
	OccurredAt       time.Time       `json:"occurred_at"`
	Actor            actorResponse   `json:"actor"`
	CausationID      string          `json:"causation_id"`
	CorrelationID    string          `json:"correlation_id"`
	PIIClass         string          `json:"pii_class"`
	PrevHash         string          `json:"prev_hash"`
	Hash             string          `json:"hash"`
	Payload          json.RawMessage `json:"payload"`
}

func toEventResponse(ev auditstore.EventEnvelope) eventEnvelopeResponse {
	return eventEnvelopeResponse{
		EventSeq:         ev.EventSeq,
		EventID:          ev.EventID,
		BUID:             ev.BUID,
		AggregateType:    ev.AggregateType,
		AggregateID:      ev.AggregateID,
		AggregateVersion: ev.AggregateVersion,
		EventType:        ev.EventType,
		SchemaVersion:    ev.SchemaVersion,
		OccurredAt:       ev.OccurredAt,
		Actor: actorResponse{
			UserID:      ev.Actor.UserID,
			Role:        string(ev.Actor.Role),
			Via:         string(ev.Actor.Via),
			OwnerUserID: ev.Actor.OwnerUserID,
		},
		CausationID:   ev.CausationID,
		CorrelationID: ev.CorrelationID,
		PIIClass:      ev.PIIClass,
		PrevHash:      ev.PrevHash,
		Hash:          ev.Hash,
		Payload:       ev.Payload,
	}
}
