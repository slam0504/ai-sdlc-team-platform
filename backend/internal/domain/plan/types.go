package plan

import (
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
)

var (
	// ErrRestrictedGroupPublishForbidden indicates a restricted-group Plan cannot be published into the BU decision graph.
	ErrRestrictedGroupPublishForbidden = ddd.NewRuleViolation(
		"RESTRICTED_GROUP_PUBLISH_FORBIDDEN",
		"plans with restricted visibility_group or source_groups cannot be published to BU decision graph",
	)
	// ErrGroupAccessDenied indicates the caller lacks full subset access to visibility_group and all source_groups.
	ErrGroupAccessDenied = ddd.NewRuleViolation(
		"PLAN_GROUP_ACCESS_DENIED",
		"caller does not hold access to plan visibility_group and all source_groups",
	)
)

// Status enumerates the lifecycle statuses of a Plan aggregate.
type Status string

// DomainPack identifies the industry/domain template for Plan clarification and drafting.
type DomainPack string

const (
	DomainPackSoftwareSaaS    DomainPack = "software_saas"
	DomainPackConstructionEPC DomainPack = "construction_epc"
)

// IsValid reports whether dp is a supported DomainPack value.
func (dp DomainPack) IsValid() bool {
	return dp == DomainPackSoftwareSaaS || dp == DomainPackConstructionEPC
}

// ParseDomainPack validates and returns a canonical DomainPack, defaulting empty to software_saas.
func ParseDomainPack(raw string) (DomainPack, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return DomainPackSoftwareSaaS, nil
	}
	dp := DomainPack(trimmed)
	if !dp.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_DOMAIN_PACK", "unsupported domain_pack: "+raw)
	}
	return dp, nil
}

const (
	StatusClarifying Status = "clarifying"
	StatusReady      Status = "ready"
	StatusApplied    Status = "applied"
	StatusArchived   Status = "archived"
)

// IsValid reports whether s is a canonical Plan status.
func (s Status) IsValid() bool {
	switch s {
	case StatusClarifying, StatusReady, StatusApplied, StatusArchived:
		return true
	default:
		return false
	}
}

// ParseStatus validates and returns a canonical Plan Status.
func ParseStatus(raw string) (Status, error) {
	s := Status(strings.TrimSpace(raw))
	if !s.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_PLAN_STATUS", "unsupported plan status: "+raw)
	}
	return s, nil
}

// Layer enumerates the 3 sequential clarification interview layers.
type Layer string

const (
	LayerBusiness  Layer = "business"
	LayerProduct   Layer = "product"
	LayerTechnical Layer = "technical"
)

// IsValid reports whether l is a canonical Plan interview layer.
func (l Layer) IsValid() bool {
	switch l {
	case LayerBusiness, LayerProduct, LayerTechnical:
		return true
	default:
		return false
	}
}

// Order returns the sequential position (1..3) of a canonical interview layer, or 0 if invalid.
func (l Layer) Order() int {
	switch l {
	case LayerBusiness:
		return 1
	case LayerProduct:
		return 2
	case LayerTechnical:
		return 3
	default:
		return 0
	}
}

// ParseLayer validates and returns a canonical Plan Layer.
func ParseLayer(raw string) (Layer, error) {
	l := Layer(strings.TrimSpace(raw))
	if !l.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_PLAN_LAYER", "unsupported plan layer: "+raw)
	}
	return l, nil
}

// QuestionStatus enumerates whether a Plan interview question is pending, answered, or skipped.
type QuestionStatus string

const (
	QuestionPending  QuestionStatus = "pending"
	QuestionAnswered QuestionStatus = "answered"
	QuestionSkipped  QuestionStatus = "skipped"
)

// IsValid reports whether q is a canonical QuestionStatus.
func (q QuestionStatus) IsValid() bool {
	return q == QuestionPending || q == QuestionAnswered || q == QuestionSkipped
}

// Option represents a selectable choice on an interview Question.
type Option struct {
	ID          string
	Label       string
	Description string
}

// Question represents a structured clarification prompt in a Plan interview layer.
type Question struct {
	ID               string
	Layer            Layer
	Prompt           string
	Options          []Option
	AllowMultiSelect bool
	AllowOther       bool
	TargetRole       string
	Required         bool
	Status           QuestionStatus
}

// Answer captures a human response to a Question, supporting multi-select, Other, and cross-role handoff.
type Answer struct {
	QuestionID      string
	SelectedOptions []string
	OtherText       string
	AnsweredBy      string
	AnsweredRole    string
	AnsweredAt      time.Time
}

// DraftOperation enumerates supported operations for a Plan NodeDraft.
type DraftOperation string

const (
	OperationUpsert DraftOperation = "upsert"
	OperationDrop   DraftOperation = "drop"
)

// IsValid reports whether op is upsert or drop.
func (op DraftOperation) IsValid() bool {
	return op == OperationUpsert || op == OperationDrop
}

// ParseDraftOperation validates and returns a canonical DraftOperation.
func ParseDraftOperation(raw string) (DraftOperation, error) {
	op := DraftOperation(strings.TrimSpace(raw))
	if !op.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_DRAFT_OPERATION", "unsupported draft operation: "+raw)
	}
	return op, nil
}

// DraftEdge represents an intended ImpactEdge originating from a NodeDraft.
type DraftEdge struct {
	TargetNodeID string
	EdgeType     decision.EdgeType
}

// NodeDraft represents a structured decision node mutation proposed by a Plan.
type NodeDraft struct {
	ID                    string
	Title                 string
	NodeType              decision.NodeType
	Summary               string
	WhyContext            string
	Operation             DraftOperation
	TargetNodeID          string
	TargetVersion         int
	ActivePayingCustomers int
	ImpactEdges           []DraftEdge
}

// ValidateNodeDraft enforces semantic invariants on a NodeDraft.
func ValidateNodeDraft(d NodeDraft) error {
	if strings.TrimSpace(d.Title) == "" {
		return ddd.NewRuleViolation("DRAFT_TITLE_REQUIRED", "node draft title is required")
	}
	if strings.TrimSpace(d.Summary) == "" {
		return ddd.NewRuleViolation("DRAFT_SUMMARY_REQUIRED", "node draft summary is required")
	}
	if !d.Operation.IsValid() {
		return ddd.NewRuleViolation("INVALID_DRAFT_OPERATION", "unsupported draft operation: "+string(d.Operation))
	}
	if _, err := decision.ParseNodeType(string(d.NodeType)); err != nil {
		return err
	}
	if d.ActivePayingCustomers < 0 {
		return ddd.NewRuleViolation("NEGATIVE_PAYING_CUSTOMERS", "active_paying_customers must be >= 0")
	}
	if d.TargetVersion < 0 {
		return ddd.NewRuleViolation("INVALID_TARGET_VERSION", "target_version must be >= 0")
	}
	targetID := strings.TrimSpace(d.TargetNodeID)
	if d.Operation == OperationDrop && targetID == "" {
		return ddd.NewRuleViolation("TARGET_NODE_ID_REQUIRED", "target_node_id is required for drop operation")
	}
	for _, edge := range d.ImpactEdges {
		edgeTarget := strings.TrimSpace(edge.TargetNodeID)
		if edgeTarget == "" {
			return ddd.NewRuleViolation("EDGE_ENDPOINT_REQUIRED", "draft edge target_node_id is required")
		}
		if targetID != "" && edgeTarget == targetID {
			return ddd.NewRuleViolation("EDGE_SELF_LOOP", "draft edge cannot point to its own target_node_id")
		}
		if !edge.EdgeType.IsValid() {
			return ddd.NewRuleViolation("INVALID_EDGE_TYPE", "unsupported edge_type: "+string(edge.EdgeType))
		}
	}
	return nil
}

// ImpactClassification categorizes how a NodeDraft affects the BU Decision Graph.
type ImpactClassification string

const (
	ImpactNew       ImpactClassification = "New"
	ImpactStale     ImpactClassification = "Stale"
	ImpactUnchanged ImpactClassification = "Unchanged"
)

// IsValid reports whether c is one of New, Stale, or Unchanged.
func (c ImpactClassification) IsValid() bool {
	return c == ImpactNew || c == ImpactStale || c == ImpactUnchanged
}

// ImpactPreviewNode summarizes the predicted impact of one NodeDraft against the current graph.
type ImpactPreviewNode struct {
	DraftID               string
	NodeID                string
	Title                 string
	NodeType              decision.NodeType
	Summary               string
	Operation             DraftOperation
	Classification        ImpactClassification
	Reason                string
	ActivePayingCustomers int
	CurrentVersion        int
}

// ImpactPreviewEdge summarizes a predicted impact edge in the preview graph.
type ImpactPreviewEdge struct {
	SourceNodeID   string
	TargetNodeID   string
	EdgeType       decision.EdgeType
	Classification ImpactClassification
}

// ImpactPreviewSummary aggregates node classification counts for quick UI rendering.
type ImpactPreviewSummary struct {
	New       int
	Stale     int
	Unchanged int
}

// ImpactPreview represents the full Decisions Impact preview for a Plan.
type ImpactPreview struct {
	PlanID  string
	BUID    string
	Nodes   []ImpactPreviewNode
	Edges   []ImpactPreviewEdge
	Summary ImpactPreviewSummary
}

// ExistingNodeSnapshot provides existing decision node state for pure-domain impact classification.
type ExistingNodeSnapshot struct {
	NodeID                string
	NodeType              decision.NodeType
	Title                 string
	Summary               string
	LifecycleState        decision.LifecycleState
	Version               int
	ActivePayingCustomers int
	UpstreamChanged       bool
}

// ClassifyNodeDraft deterministically classifies a NodeDraft as New, Stale, or Unchanged.
func ClassifyNodeDraft(d NodeDraft, existing *ExistingNodeSnapshot) (ImpactClassification, string) {
	if existing == nil {
		return ImpactNew, "new decision node"
	}
	if d.Operation == OperationDrop {
		return ImpactStale, "existing node will be dropped"
	}
	if existing.LifecycleState == decision.StateStale || existing.LifecycleState == decision.StateLikelyOverturned {
		return ImpactStale, "existing node is stale or likely overturned"
	}
	if existing.UpstreamChanged {
		return ImpactStale, "affected by upstream change"
	}
	if d.TargetVersion > 0 && d.TargetVersion != existing.Version {
		return ImpactStale, "target node version has advanced"
	}
	if strings.TrimSpace(d.Title) != strings.TrimSpace(existing.Title) ||
		strings.TrimSpace(d.Summary) != strings.TrimSpace(existing.Summary) ||
		d.NodeType != existing.NodeType ||
		d.ActivePayingCustomers != existing.ActivePayingCustomers {
		return ImpactStale, "draft modifies existing decision node"
	}
	return ImpactUnchanged, "matches existing decision node"
}

// NewImpactPreview constructs an ImpactPreview and computes summary counts from nodes.
func NewImpactPreview(planID, buID string, nodes []ImpactPreviewNode, edges []ImpactPreviewEdge) ImpactPreview {
	var summary ImpactPreviewSummary
	for _, n := range nodes {
		switch n.Classification {
		case ImpactNew:
			summary.New++
		case ImpactStale:
			summary.Stale++
		case ImpactUnchanged:
			summary.Unchanged++
		}
	}
	return ImpactPreview{
		PlanID:  planID,
		BUID:    buID,
		Nodes:   slices.Clone(nodes),
		Edges:   slices.Clone(edges),
		Summary: summary,
	}
}
