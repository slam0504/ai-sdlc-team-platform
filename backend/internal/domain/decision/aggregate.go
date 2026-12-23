package decision

import (
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// NewNodeParams defines inputs required to construct a new DecisionNode aggregate.
type NewNodeParams struct {
	ID                    NodeID
	BUID                  string
	NodeType              NodeType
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
	EventID               string
	Now                   time.Time
}

// ReviseParams defines typed fields for revising a DecisionNode.
type ReviseParams struct {
	Title                 *string
	Summary               *string
	ActivePayingCustomers *int
	SpecDigest            *string
	CodeCommitSHA         *string
	TaskRunID             *string
	WhyRefs               []WhyReference
	Rules                 []string
	CornerCases           []string
	EventID               string
	Now                   time.Time
}

// RehydrateNodeParams defines persisted snapshot fields to rebuild a DecisionNode.
type RehydrateNodeParams struct {
	ID                    NodeID
	BUID                  string
	NodeType              NodeType
	LifecycleState        LifecycleState
	RiskTier              RiskTier
	Version               int64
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
	StaleReason           string
	CreatedAt             time.Time
	UpdatedAt             time.Time
}

// DecisionNode is the rich aggregate root for a Decision Impact Graph node.
// It carries zero DB/HTTP/JSON/ORM tags and exposes no arbitrary setters.
type DecisionNode struct {
	ddd.BaseAggregate[NodeID]
	buID                  string
	nodeType              NodeType
	lifecycleState        LifecycleState
	riskTier              RiskTier
	title                 string
	summary               string
	ownerUserID           string
	ownerRole             identity.Role
	activePayingCustomers int
	visibilityGroup       string
	specDigest            string
	codeCommitSHA         string
	taskRunID             string
	whyRefs               []WhyReference
	rules                 []string
	cornerCases           []string
	staleReason           string
	createdAt             time.Time
	updatedAt             time.Time
}

// NewDecisionNode constructs a DecisionNode in StateProposed at version 1 and records DecisionNodeProposed.
func NewDecisionNode(p NewNodeParams) (*DecisionNode, error) {
	id, err := ParseNodeID(string(p.ID))
	if err != nil {
		return nil, err
	}
	if err := ValidateBUID(p.BUID); err != nil {
		return nil, err
	}
	if !p.NodeType.IsValid() {
		return nil, ddd.NewRuleViolation("INVALID_NODE_TYPE", "unsupported node_type: "+string(p.NodeType))
	}
	title := strings.TrimSpace(p.Title)
	if title == "" {
		return nil, ddd.NewRuleViolation("TITLE_REQUIRED", "title is required")
	}
	summary := strings.TrimSpace(p.Summary)
	if summary == "" {
		return nil, ddd.NewRuleViolation("SUMMARY_REQUIRED", "summary is required")
	}
	ownerUserID := strings.TrimSpace(p.OwnerUserID)
	if ownerUserID == "" {
		return nil, ddd.NewRuleViolation("OWNER_USER_ID_REQUIRED", "owner_user_id is required")
	}
	if !p.OwnerRole.IsValid() {
		return nil, ddd.NewRuleViolation("INVALID_ROLE", "unsupported owner_role: "+string(p.OwnerRole))
	}
	if p.ActivePayingCustomers < 0 {
		return nil, ddd.NewRuleViolation("NEGATIVE_PAYING_CUSTOMERS", "active_paying_customers must be >= 0")
	}

	now := normalizeTime(p.Now)
	risk := ComputeRiskTier(p.NodeType, p.ActivePayingCustomers)
	whyRefs := slices.Clone(p.WhyRefs)
	rules := slices.Clone(p.Rules)
	cornerCases := slices.Clone(p.CornerCases)

	base := ddd.NewBaseAggregate(id)
	base.SetVersion(1)

	node := &DecisionNode{
		BaseAggregate:         base,
		buID:                  p.BUID,
		nodeType:              p.NodeType,
		lifecycleState:        StateProposed,
		riskTier:              risk,
		title:                 title,
		summary:               summary,
		ownerUserID:           ownerUserID,
		ownerRole:             p.OwnerRole,
		activePayingCustomers: p.ActivePayingCustomers,
		visibilityGroup:       strings.TrimSpace(p.VisibilityGroup),
		specDigest:            strings.TrimSpace(p.SpecDigest),
		codeCommitSHA:         strings.TrimSpace(p.CodeCommitSHA),
		taskRunID:             strings.TrimSpace(p.TaskRunID),
		whyRefs:               whyRefs,
		rules:                 rules,
		cornerCases:           cornerCases,
		createdAt:             now,
		updatedAt:             now,
	}

	node.Record(DecisionNodeProposed{
		BaseEvent:             newBaseNodeEvent(p.EventID, "DecisionNodeProposed", id, 1, now),
		BUID:                  node.buID,
		NodeType:              node.nodeType,
		LifecycleState:        node.lifecycleState,
		RiskTier:              node.riskTier,
		Title:                 node.title,
		Summary:               node.summary,
		OwnerUserID:           node.ownerUserID,
		OwnerRole:             node.ownerRole,
		ActivePayingCustomers: node.activePayingCustomers,
		VisibilityGroup:       node.visibilityGroup,
		SpecDigest:            node.specDigest,
		CodeCommitSHA:         node.codeCommitSHA,
		TaskRunID:             node.taskRunID,
		WhyRefs:               slices.Clone(node.whyRefs),
		Rules:                 slices.Clone(node.rules),
		CornerCases:           slices.Clone(node.cornerCases),
	})

	return node, nil
}

// RehydrateDecisionNode reconstructs a DecisionNode from persisted state without recording events.
func RehydrateDecisionNode(p RehydrateNodeParams) *DecisionNode {
	base := ddd.NewBaseAggregate(p.ID)
	base.SetVersion(p.Version)
	return &DecisionNode{
		BaseAggregate:         base,
		buID:                  p.BUID,
		nodeType:              p.NodeType,
		lifecycleState:        p.LifecycleState,
		riskTier:              p.RiskTier,
		title:                 p.Title,
		summary:               p.Summary,
		ownerUserID:           p.OwnerUserID,
		ownerRole:             p.OwnerRole,
		activePayingCustomers: p.ActivePayingCustomers,
		visibilityGroup:       p.VisibilityGroup,
		specDigest:            p.SpecDigest,
		codeCommitSHA:         p.CodeCommitSHA,
		taskRunID:             p.TaskRunID,
		whyRefs:               slices.Clone(p.WhyRefs),
		rules:                 slices.Clone(p.Rules),
		cornerCases:           slices.Clone(p.CornerCases),
		staleReason:           p.StaleReason,
		createdAt:             p.CreatedAt.UTC(),
		updatedAt:             p.UpdatedAt.UTC(),
	}
}

// Revise updates mutable specification fields on a non-terminal node and records DecisionNodeRevised.
func (n *DecisionNode) Revise(p ReviseParams) error {
	if n.lifecycleState.IsTerminal() {
		return ddd.NewRuleViolation("TERMINAL_STATE_IMMUTABLE", "terminal decision node cannot be revised")
	}

	nextTitle := n.title
	if p.Title != nil {
		trimmed := strings.TrimSpace(*p.Title)
		if trimmed == "" {
			return ddd.NewRuleViolation("TITLE_REQUIRED", "title cannot be empty")
		}
		nextTitle = trimmed
	}

	nextSummary := n.summary
	if p.Summary != nil {
		trimmed := strings.TrimSpace(*p.Summary)
		if trimmed == "" {
			return ddd.NewRuleViolation("SUMMARY_REQUIRED", "summary cannot be empty")
		}
		nextSummary = trimmed
	}

	nextPaying := n.activePayingCustomers
	if p.ActivePayingCustomers != nil {
		if *p.ActivePayingCustomers < 0 {
			return ddd.NewRuleViolation("NEGATIVE_PAYING_CUSTOMERS", "active_paying_customers must be >= 0")
		}
		nextPaying = *p.ActivePayingCustomers
	}

	nextSpecDigest := n.specDigest
	if p.SpecDigest != nil {
		nextSpecDigest = strings.TrimSpace(*p.SpecDigest)
	}
	nextCommitSHA := n.codeCommitSHA
	if p.CodeCommitSHA != nil {
		nextCommitSHA = strings.TrimSpace(*p.CodeCommitSHA)
	}
	nextTaskRunID := n.taskRunID
	if p.TaskRunID != nil {
		nextTaskRunID = strings.TrimSpace(*p.TaskRunID)
	}

	if p.Title == nil && p.Summary == nil && p.ActivePayingCustomers == nil &&
		p.SpecDigest == nil && p.CodeCommitSHA == nil && p.TaskRunID == nil &&
		p.WhyRefs == nil && p.Rules == nil && p.CornerCases == nil {
		return ddd.NewRuleViolation("EMPTY_REVISION", "at least one field must be provided for revision")
	}

	n.title = nextTitle
	n.summary = nextSummary
	n.activePayingCustomers = nextPaying
	n.specDigest = nextSpecDigest
	n.codeCommitSHA = nextCommitSHA
	n.taskRunID = nextTaskRunID
	if p.WhyRefs != nil {
		n.whyRefs = slices.Clone(p.WhyRefs)
	}
	if p.Rules != nil {
		n.rules = slices.Clone(p.Rules)
	}
	if p.CornerCases != nil {
		n.cornerCases = slices.Clone(p.CornerCases)
	}

	n.riskTier = ComputeRiskTier(n.nodeType, n.activePayingCustomers)
	now := normalizeTime(p.Now)
	n.updatedAt = now
	n.IncrementVersion()

	n.Record(DecisionNodeRevised{
		BaseEvent:             newBaseNodeEvent(p.EventID, "DecisionNodeRevised", n.ID(), n.Version(), now),
		BUID:                  n.buID,
		Title:                 n.title,
		Summary:               n.summary,
		RiskTier:              n.riskTier,
		ActivePayingCustomers: n.activePayingCustomers,
		SpecDigest:            n.specDigest,
		CodeCommitSHA:         n.codeCommitSHA,
		TaskRunID:             n.taskRunID,
		WhyRefs:               slices.Clone(n.whyRefs),
		Rules:                 slices.Clone(n.rules),
		CornerCases:           slices.Clone(n.cornerCases),
	})
	return nil
}

// ConfirmLowRisk transitions a low-risk Proposed node to Active on seller confirmation.
func (n *DecisionNode) ConfirmLowRisk(actorRole identity.Role, note string, whyRefs []WhyReference, eventID string, now time.Time) error {
	if n.lifecycleState.IsTerminal() {
		return ddd.NewRuleViolation("TERMINAL_STATE_IMMUTABLE", "terminal decision node cannot be confirmed")
	}
	if n.lifecycleState != StateProposed {
		return ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "only Proposed nodes can be confirmed via low-risk confirm")
	}
	if n.riskTier != RiskLow {
		return ddd.NewRuleViolation("HIGH_RISK_REQUIRES_GATE", "high-risk nodes cannot use low-risk confirmation")
	}
	if actorRole != identity.RoleSeller {
		return ddd.NewRuleViolation("ROLE_NOT_ALLOWED", "only seller can confirm a low-risk Proposed node")
	}
	trimmedNote := strings.TrimSpace(note)
	if trimmedNote == "" {
		return ddd.NewRuleViolation("CONFIRMATION_NOTE_REQUIRED", "confirmation_note is required")
	}

	from := n.lifecycleState
	ts := normalizeTime(now)
	n.lifecycleState = StateActive
	n.staleReason = ""
	if len(whyRefs) > 0 {
		n.whyRefs = append(n.whyRefs, whyRefs...)
	}
	n.updatedAt = ts
	n.IncrementVersion()

	n.Record(DecisionNodeActivated{
		BaseEvent:        newBaseNodeEvent(eventID, "DecisionNodeActivated", n.ID(), n.Version(), ts),
		BUID:             n.buID,
		FromState:        from,
		ActorRole:        actorRole,
		ConfirmationNote: trimmedNote,
		WhyRefs:          slices.Clone(whyRefs),
	})
	return nil
}

// MarkStale transitions an Active node to Stale with a non-empty reason.
func (n *DecisionNode) MarkStale(actorRole identity.Role, reason, eventID string, now time.Time) error {
	if actorRole != identity.RoleBuilder && actorRole != identity.RoleOperations && actorRole != identity.RoleAgent {
		return ddd.NewRuleViolation("ROLE_NOT_ALLOWED", "role cannot mark node as Stale")
	}
	return n.markStaleInternal(actorRole, reason, eventID, now)
}

// MarkStaleFromUpstream transitions an Active downstream node to Stale when an upstream node changes.
func (n *DecisionNode) MarkStaleFromUpstream(actorRole identity.Role, reason, eventID string, now time.Time) error {
	if !actorRole.IsValid() {
		return ddd.NewRuleViolation("INVALID_ROLE", "invalid actor role")
	}
	return n.markStaleInternal(actorRole, reason, eventID, now)
}

func (n *DecisionNode) markStaleInternal(actorRole identity.Role, reason, eventID string, now time.Time) error {
	if n.lifecycleState.IsTerminal() {
		return ddd.NewRuleViolation("TERMINAL_STATE_IMMUTABLE", "terminal decision node cannot be marked stale")
	}
	if n.lifecycleState != StateActive {
		return ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "only Active nodes can be marked Stale")
	}
	trimmedReason := strings.TrimSpace(reason)
	if trimmedReason == "" {
		return ddd.NewRuleViolation("STALE_REASON_REQUIRED", "stale reason is required")
	}

	ts := normalizeTime(now)
	n.lifecycleState = StateStale
	n.staleReason = trimmedReason
	n.updatedAt = ts
	n.IncrementVersion()

	n.Record(DecisionNodeMarkedStale{
		BaseEvent: newBaseNodeEvent(eventID, "DecisionNodeMarkedStale", n.ID(), n.Version(), ts),
		BUID:      n.buID,
		Reason:    trimmedReason,
		ActorRole: actorRole,
	})
	return nil
}

// TransitionLowRisk executes low-risk state transitions and enforces terminal immutability.
func (n *DecisionNode) TransitionLowRisk(target LifecycleState, actorRole identity.Role, note, eventID string, now time.Time) error {
	if n.lifecycleState.IsTerminal() {
		return ddd.NewRuleViolation("TERMINAL_STATE_IMMUTABLE", "terminal decision node cannot be transitioned or resurrected")
	}
	if !target.IsValid() {
		return ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "unsupported target lifecycle_state")
	}

	switch target {
	case StateStale:
		return n.MarkStale(actorRole, note, eventID, now)
	case StateLikelyOverturned:
		return n.markLikelyOverturned(actorRole, note, eventID, now)
	case StateActive:
		return n.reactivateLowRisk(actorRole, note, eventID, now)
	case StateSuperseded:
		return n.supersedeLowRisk(actorRole, note, eventID, now)
	case StateDropped:
		return n.dropLowRisk(actorRole, note, eventID, now)
	default:
		return ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "unsupported low-risk target state: "+string(target))
	}
}

func (n *DecisionNode) markLikelyOverturned(actorRole identity.Role, note, eventID string, now time.Time) error {
	if n.lifecycleState != StateActive {
		return ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "only Active nodes can be marked LikelyOverturned")
	}
	if actorRole != identity.RoleSeller && actorRole != identity.RoleOperations && actorRole != identity.RoleAgent {
		return ddd.NewRuleViolation("ROLE_NOT_ALLOWED", "role cannot mark node as LikelyOverturned")
	}
	trimmedNote := strings.TrimSpace(note)
	if trimmedNote == "" {
		return ddd.NewRuleViolation("CONFIRMATION_NOTE_REQUIRED", "confirmation_note is required")
	}

	ts := normalizeTime(now)
	n.lifecycleState = StateLikelyOverturned
	n.updatedAt = ts
	n.IncrementVersion()

	n.Record(DecisionNodeMarkedLikelyOverturned{
		BaseEvent: newBaseNodeEvent(eventID, "DecisionNodeMarkedLikelyOverturned", n.ID(), n.Version(), ts),
		BUID:      n.buID,
		Reason:    trimmedNote,
		ActorRole: actorRole,
	})
	return nil
}

func (n *DecisionNode) reactivateLowRisk(actorRole identity.Role, note, eventID string, now time.Time) error {
	if n.riskTier != RiskLow {
		return ddd.NewRuleViolation("HIGH_RISK_REQUIRES_GATE", "high-risk nodes require gate sign-off to activate")
	}
	switch n.lifecycleState {
	case StateStale:
		if actorRole != identity.RoleBuilder && actorRole != identity.RoleSeller {
			return ddd.NewRuleViolation("ROLE_NOT_ALLOWED", "only builder or seller can keep a Stale low-risk node Active")
		}
	case StateLikelyOverturned:
		if actorRole != identity.RoleSeller && actorRole != identity.RoleBUOwner {
			return ddd.NewRuleViolation("ROLE_NOT_ALLOWED", "only seller or bu_owner can keep a LikelyOverturned node Active")
		}
	default:
		return ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "low-risk transition to Active requires Stale or LikelyOverturned source state")
	}
	trimmedNote := strings.TrimSpace(note)
	if trimmedNote == "" {
		return ddd.NewRuleViolation("CONFIRMATION_NOTE_REQUIRED", "confirmation_note is required")
	}

	from := n.lifecycleState
	ts := normalizeTime(now)
	n.lifecycleState = StateActive
	n.staleReason = ""
	n.updatedAt = ts
	n.IncrementVersion()

	n.Record(DecisionNodeActivated{
		BaseEvent:        newBaseNodeEvent(eventID, "DecisionNodeActivated", n.ID(), n.Version(), ts),
		BUID:             n.buID,
		FromState:        from,
		ActorRole:        actorRole,
		ConfirmationNote: trimmedNote,
	})
	return nil
}

func (n *DecisionNode) supersedeLowRisk(actorRole identity.Role, note, eventID string, now time.Time) error {
	if n.riskTier != RiskLow {
		return ddd.NewRuleViolation("HIGH_RISK_REQUIRES_GATE", "high-risk nodes require gate sign-off to supersede")
	}
	if n.lifecycleState != StateStale {
		return ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "low-risk supersede requires Stale source state")
	}
	if actorRole != identity.RoleBuilder && actorRole != identity.RoleSeller {
		return ddd.NewRuleViolation("ROLE_NOT_ALLOWED", "only builder or seller can supersede a Stale low-risk node")
	}
	trimmedNote := strings.TrimSpace(note)
	if trimmedNote == "" {
		return ddd.NewRuleViolation("CONFIRMATION_NOTE_REQUIRED", "confirmation_note is required")
	}

	from := n.lifecycleState
	ts := normalizeTime(now)
	n.lifecycleState = StateSuperseded
	n.updatedAt = ts
	n.IncrementVersion()

	n.Record(DecisionNodeSuperseded{
		BaseEvent:        newBaseNodeEvent(eventID, "DecisionNodeSuperseded", n.ID(), n.Version(), ts),
		BUID:             n.buID,
		FromState:        from,
		ActorRole:        actorRole,
		ConfirmationNote: trimmedNote,
	})
	return nil
}

func (n *DecisionNode) dropLowRisk(actorRole identity.Role, note, eventID string, now time.Time) error {
	if n.activePayingCustomers > 0 {
		return ddd.NewRuleViolation("PAYING_CUSTOMER_DROP_REQUIRES_GATE", "nodes with active paying customers require drop_paying_customer gate")
	}
	if n.riskTier != RiskLow {
		return ddd.NewRuleViolation("HIGH_RISK_REQUIRES_GATE", "high-risk nodes require gate sign-off to drop")
	}
	if n.lifecycleState != StateStale && n.lifecycleState != StateLikelyOverturned {
		return ddd.NewRuleViolation("INVALID_STATE_TRANSITION", "low-risk drop requires Stale or LikelyOverturned source state")
	}
	if actorRole != identity.RoleBuilder && actorRole != identity.RoleSeller {
		return ddd.NewRuleViolation("ROLE_NOT_ALLOWED", "only builder or seller can drop a low-risk node")
	}
	trimmedNote := strings.TrimSpace(note)
	if trimmedNote == "" {
		return ddd.NewRuleViolation("CONFIRMATION_NOTE_REQUIRED", "confirmation_note is required")
	}

	from := n.lifecycleState
	ts := normalizeTime(now)
	n.lifecycleState = StateDropped
	n.updatedAt = ts
	n.IncrementVersion()

	n.Record(DecisionNodeDropped{
		BaseEvent:        newBaseNodeEvent(eventID, "DecisionNodeDropped", n.ID(), n.Version(), ts),
		BUID:             n.buID,
		FromState:        from,
		ActorRole:        actorRole,
		ConfirmationNote: trimmedNote,
	})
	return nil
}

func normalizeTime(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC()
	}
	return t.UTC()
}

func (n *DecisionNode) BUID() string                   { return n.buID }
func (n *DecisionNode) NodeType() NodeType             { return n.nodeType }
func (n *DecisionNode) LifecycleState() LifecycleState { return n.lifecycleState }
func (n *DecisionNode) RiskTier() RiskTier             { return n.riskTier }
func (n *DecisionNode) Title() string                  { return n.title }
func (n *DecisionNode) Summary() string                { return n.summary }
func (n *DecisionNode) OwnerUserID() string            { return n.ownerUserID }
func (n *DecisionNode) OwnerRole() identity.Role       { return n.ownerRole }
func (n *DecisionNode) ActivePayingCustomers() int     { return n.activePayingCustomers }
func (n *DecisionNode) VisibilityGroup() string        { return n.visibilityGroup }
func (n *DecisionNode) SpecDigest() string             { return n.specDigest }
func (n *DecisionNode) CodeCommitSHA() string          { return n.codeCommitSHA }
func (n *DecisionNode) TaskRunID() string              { return n.taskRunID }
func (n *DecisionNode) StaleReason() string            { return n.staleReason }
func (n *DecisionNode) CreatedAt() time.Time           { return n.createdAt }
func (n *DecisionNode) UpdatedAt() time.Time           { return n.updatedAt }

func (n *DecisionNode) WhyRefs() []WhyReference {
	return slices.Clone(n.whyRefs)
}

func (n *DecisionNode) Rules() []string {
	return slices.Clone(n.rules)
}

func (n *DecisionNode) CornerCases() []string {
	return slices.Clone(n.cornerCases)
}
