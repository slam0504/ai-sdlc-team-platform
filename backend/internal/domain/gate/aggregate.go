package gate

import (
	"fmt"
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// NewGateDecisionParams defines inputs to open a new GateDecision aggregate.
type NewGateDecisionParams struct {
	ID                     GateDecisionID
	BUID                   string
	GateID                 GateID
	TargetAggregateType    string
	TargetAggregateID      string
	TargetAggregateVersion int64
	AuthorUserID           string
	Rule                   PolicyRule
	Bindings               []BindingEntry
	EventID                string
	Now                    time.Time
}

// RehydrateGateParams defines persisted snapshot fields to rebuild a GateDecision.
type RehydrateGateParams struct {
	ID                     GateDecisionID
	BUID                   string
	GateID                 GateID
	State                  State
	TargetAggregateType    string
	TargetAggregateID      string
	TargetAggregateVersion int64
	AuthorUserID           string
	ForbidAuthorApproval   bool
	MinApprovers           int
	RequiredRoles          []identity.Role
	MandatoryRoles         []identity.Role
	Approvals              []ApprovalRecord
	Bindings               []BindingEntry
	ExpiresAt              time.Time
	Version                int64
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

// DecideGateParams defines inputs for recording an approval or rejection on a GateDecision.
type DecideGateParams struct {
	ApproverUserID    string
	ApproverRole      identity.Role
	ApproverRoles     []identity.Role
	IsAgent           bool
	Decision          ApprovalDecision
	MFAVerified       bool
	Note              string
	ExcludedAuthorIDs []string
	ApprovalEventID   string
	TransitionEventID string
	Now               time.Time
}

// GateDecision is the rich aggregate root for high-risk Gate sign-offs.
type GateDecision struct {
	ddd.BaseAggregate[GateDecisionID]
	buID                   string
	gateID                 GateID
	state                  State
	targetAggregateType    string
	targetAggregateID      string
	targetAggregateVersion int64
	authorUserID           string
	forbidAuthorApproval   bool
	minApprovers           int
	requiredRoles          []identity.Role
	mandatoryRoles         []identity.Role
	approvals              []ApprovalRecord
	bindings               []BindingEntry
	expiresAt              time.Time
	createdAt              time.Time
	updatedAt              time.Time
}

// NewGateDecision constructs a GateDecision in pending state at version 1 and records GateDecisionOpened.
func NewGateDecision(p NewGateDecisionParams) (*GateDecision, error) {
	if strings.TrimSpace(string(p.ID)) == "" {
		return nil, ddd.NewRuleViolation("GATE_DECISION_ID_REQUIRED", "gate_decision_id is required")
	}
	if err := decision.ValidateBUID(p.BUID); err != nil {
		return nil, err
	}
	if !p.GateID.IsValid() {
		return nil, ddd.NewRuleViolation("INVALID_GATE_ID", "unsupported gate_id: "+string(p.GateID))
	}
	targetType := strings.TrimSpace(p.TargetAggregateType)
	if targetType == "" {
		return nil, ddd.NewRuleViolation("TARGET_TYPE_REQUIRED", "target_aggregate_type is required")
	}
	targetID := strings.TrimSpace(p.TargetAggregateID)
	if targetID == "" {
		return nil, ddd.NewRuleViolation("TARGET_ID_REQUIRED", "target_aggregate_id is required")
	}
	if p.TargetAggregateVersion < 1 {
		return nil, ddd.NewRuleViolation("INVALID_TARGET_VERSION", "target_aggregate_version must be >= 1")
	}
	authorID := strings.TrimSpace(p.AuthorUserID)
	if authorID == "" {
		return nil, ddd.NewRuleViolation("AUTHOR_USER_ID_REQUIRED", "author_user_id is required")
	}
	if err := validateBindings(p.Rule.RequiredBindings, p.Bindings); err != nil {
		return nil, err
	}
	if p.GateID == GateRoleGrant {
		rawScopes, ok := FindStringBinding(p.Bindings, "requested_bu_scopes")
		if !ok {
			return nil, ddd.NewRuleViolation("MISSING_REQUIRED_BINDING", "missing required gate binding: requested_bu_scopes")
		}
		scopes, err := ParseRequestedBUScopes(rawScopes)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(scopes, p.BUID) {
			return nil, ddd.NewRuleViolation("REQUESTED_BU_SCOPES_MUST_INCLUDE_GATE_BU", fmt.Sprintf("requested_bu_scopes must include gate bu_id %q", p.BUID))
		}
	}

	now := normalizeTime(p.Now)
	expiry := p.Rule.Expiry
	if expiry <= 0 {
		expiry = 48 * time.Hour
	}
	minApprovers := p.Rule.MinApprovers
	if minApprovers < 1 {
		minApprovers = 1
	}

	base := ddd.NewBaseAggregate(p.ID)
	base.SetVersion(1)

	gd := &GateDecision{
		BaseAggregate:          base,
		buID:                   p.BUID,
		gateID:                 p.GateID,
		state:                  StatePending,
		targetAggregateType:    targetType,
		targetAggregateID:      targetID,
		targetAggregateVersion: p.TargetAggregateVersion,
		authorUserID:           authorID,
		forbidAuthorApproval:   p.Rule.ForbidAuthorApproval,
		minApprovers:           minApprovers,
		requiredRoles:          slices.Clone(p.Rule.RequiredRoles),
		mandatoryRoles:         slices.Clone(p.Rule.MandatoryRoles),
		approvals:              []ApprovalRecord{},
		bindings:               cloneBindings(p.Bindings),
		expiresAt:              now.Add(expiry),
		createdAt:              now,
		updatedAt:              now,
	}

	gd.Record(GateDecisionOpened{
		BaseEvent:              newBaseGateEvent(p.EventID, "GateDecisionOpened", p.ID, 1, now),
		BUID:                   gd.buID,
		GateID:                 gd.gateID,
		State:                  gd.state,
		TargetAggregateType:    gd.targetAggregateType,
		TargetAggregateID:      gd.targetAggregateID,
		TargetAggregateVersion: gd.targetAggregateVersion,
		AuthorUserID:           gd.authorUserID,
		ForbidAuthorApproval:   gd.forbidAuthorApproval,
		MinApprovers:           gd.minApprovers,
		RequiredRoles:          slices.Clone(gd.requiredRoles),
		MandatoryRoles:         slices.Clone(gd.mandatoryRoles),
		Bindings:               cloneBindings(gd.bindings),
		ExpiresAt:              gd.expiresAt,
	})
	return gd, nil
}

// RehydrateGateDecision rebuilds a GateDecision from persisted state without recording events.
func RehydrateGateDecision(p RehydrateGateParams) *GateDecision {
	base := ddd.NewBaseAggregate(p.ID)
	base.SetVersion(p.Version)
	return &GateDecision{
		BaseAggregate:          base,
		buID:                   p.BUID,
		gateID:                 p.GateID,
		state:                  p.State,
		targetAggregateType:    p.TargetAggregateType,
		targetAggregateID:      p.TargetAggregateID,
		targetAggregateVersion: p.TargetAggregateVersion,
		authorUserID:           p.AuthorUserID,
		forbidAuthorApproval:   p.ForbidAuthorApproval,
		minApprovers:           p.MinApprovers,
		requiredRoles:          slices.Clone(p.RequiredRoles),
		mandatoryRoles:         slices.Clone(p.MandatoryRoles),
		approvals:              slices.Clone(p.Approvals),
		bindings:               cloneBindings(p.Bindings),
		expiresAt:              p.ExpiresAt.UTC(),
		createdAt:              p.CreatedAt.UTC(),
		updatedAt:              p.UpdatedAt.UTC(),
	}
}

// CanDecide validates caller eligibility, SoD, duplicate votes, and gate pending state without mutating state or checking expiry.
func (g *GateDecision) CanDecide(p DecideGateParams) error {
	if g.state != StatePending {
		return ddd.NewRuleViolation("GATE_NOT_PENDING", "gate decision is not in pending state")
	}
	if p.IsAgent || p.ApproverRole == identity.RoleAgent || slices.Contains(p.ApproverRoles, identity.RoleAgent) {
		return ddd.NewRuleViolation("AGENT_CANNOT_APPROVE_GATE", "agents are strictly forbidden from deciding gates")
	}
	if p.ApproverRole == identity.RoleAuditor || slices.Contains(p.ApproverRoles, identity.RoleAuditor) {
		return ddd.NewRuleViolation("AUDITOR_READ_ONLY", "auditor role is strictly read-only")
	}
	if (p.ApproverRole == identity.RolePlatformAdmin || slices.Contains(p.ApproverRoles, identity.RolePlatformAdmin)) && g.gateID != GateRoleGrant {
		return ddd.NewRuleViolation("PLATFORM_ADMIN_FORBIDDEN_BUSINESS_GATE", "platform_admin cannot decide business gates")
	}
	if !p.ApproverRole.IsValid() || !slices.Contains(g.requiredRoles, p.ApproverRole) {
		return ddd.NewRuleViolation("ROLE_NOT_ALLOWED", "approver role is not permitted for gate "+string(g.gateID))
	}
	approverID := strings.TrimSpace(p.ApproverUserID)
	if approverID == "" {
		return ddd.NewRuleViolation("APPROVER_USER_ID_REQUIRED", "approver_user_id is required")
	}
	if g.forbidAuthorApproval {
		if approverID == g.authorUserID {
			return ddd.NewRuleViolation("AUTHOR_SELF_APPROVAL_FORBIDDEN", "proposal author cannot approve or reject their own gate")
		}
		for _, excluded := range p.ExcludedAuthorIDs {
			if strings.TrimSpace(excluded) == approverID {
				return ddd.NewRuleViolation("AUTHOR_CANNOT_APPROVE", "proposal author or modifier cannot approve or reject their own gate")
			}
		}
	}
	for _, existing := range g.approvals {
		if existing.ApproverUserID == approverID {
			return ddd.NewRuleViolation("DUPLICATE_APPROVER", "approver has already recorded a decision on this gate")
		}
	}
	if p.Decision != DecisionApprove && p.Decision != DecisionReject {
		return ddd.NewRuleViolation("INVALID_APPROVAL_DECISION", "decision must be approve or reject")
	}
	return nil
}

// Decide applies a human sign-off decision while enforcing SoD, role eligibility, and quorum rules.
func (g *GateDecision) Decide(p DecideGateParams) error {
	if err := g.CanDecide(p); err != nil {
		return err
	}
	now := normalizeTime(p.Now)
	if !g.expiresAt.IsZero() && !now.Before(g.expiresAt) {
		return ddd.NewRuleViolation("GATE_EXPIRED", "gate decision has expired")
	}
	approverID := strings.TrimSpace(p.ApproverUserID)

	note := strings.TrimSpace(p.Note)
	record := ApprovalRecord{
		ApproverUserID: approverID,
		ApproverRole:   p.ApproverRole,
		Decision:       p.Decision,
		MFAVerified:    p.MFAVerified,
		Note:           note,
		DecidedAt:      now,
	}
	g.approvals = append(g.approvals, record)
	g.updatedAt = now

	if p.Decision == DecisionReject {
		g.state = StateRejected
		g.IncrementVersion()
		g.Record(GateDecisionRejected{
			BaseEvent:      newBaseGateEvent(p.ApprovalEventID, "GateDecisionRejected", g.ID(), g.Version(), now),
			BUID:           g.buID,
			GateID:         g.gateID,
			RejectedByID:   approverID,
			RejectedByRole: p.ApproverRole,
			Note:           note,
		})
		return nil
	}

	quorumMet := g.approvalCount() >= g.minApprovers && g.mandatoryRolesSatisfied()
	nextState := StatePending
	if quorumMet {
		nextState = StateActive
	}

	g.IncrementVersion()
	g.Record(GateApprovalRecorded{
		BaseEvent:      newBaseGateEvent(p.ApprovalEventID, "GateApprovalRecorded", g.ID(), g.Version(), now),
		BUID:           g.buID,
		GateID:         g.gateID,
		ApproverUserID: approverID,
		ApproverRole:   p.ApproverRole,
		Decision:       p.Decision,
		MFAVerified:    p.MFAVerified,
		Note:           note,
		ResultingState: nextState,
	})

	if quorumMet {
		g.state = StateActive
		g.IncrementVersion()
		g.Record(GateDecisionActivated{
			BaseEvent:     newBaseGateEvent(p.TransitionEventID, "GateDecisionActivated", g.ID(), g.Version(), now),
			BUID:          g.buID,
			GateID:        g.gateID,
			ApproverCount: g.approvalCount(),
			ActivatedByID: approverID,
			ActivatedRole: p.ApproverRole,
		})
	}
	return nil
}

// MarkExpired transitions a pending GateDecision to StateExpired and records GateExpired.
func (g *GateDecision) MarkExpired(reason, eventID string, now time.Time) error {
	if g.state != StatePending {
		return ddd.NewRuleViolation("GATE_NOT_PENDING", "gate decision is not in pending state")
	}
	normNow := normalizeTime(now)
	trimmedReason := strings.TrimSpace(reason)
	if trimmedReason == "" {
		trimmedReason = "gate expired"
	}
	g.state = StateExpired
	g.updatedAt = normNow
	g.IncrementVersion()
	g.Record(GateExpired{
		BaseEvent: newBaseGateEvent(eventID, "GateExpired", g.ID(), g.Version(), normNow),
		BUID:      g.buID,
		GateID:    g.gateID,
		Reason:    trimmedReason,
	})
	return nil
}

func (g *GateDecision) approvalCount() int {
	count := 0
	for _, a := range g.approvals {
		if a.Decision == DecisionApprove {
			count++
		}
	}
	return count
}

func (g *GateDecision) mandatoryRolesSatisfied() bool {
	for _, req := range g.mandatoryRoles {
		satisfied := false
		for _, a := range g.approvals {
			if a.Decision == DecisionApprove && a.ApproverRole == req {
				satisfied = true
				break
			}
		}
		if !satisfied {
			return false
		}
	}
	return true
}

func normalizeTime(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC().Truncate(time.Microsecond)
	}
	return t.UTC().Truncate(time.Microsecond)
}

func cloneBindings(in []BindingEntry) []BindingEntry {
	if len(in) == 0 {
		return nil
	}
	return slices.Clone(in)
}

func validateBindings(required []string, bindings []BindingEntry) error {
	seen := make(map[string]BindingEntry, len(bindings))
	for _, b := range bindings {
		if strings.TrimSpace(b.Key) != b.Key {
			return ddd.NewRuleViolation("INVALID_BINDING_KEY", "binding key must not have leading or trailing whitespace")
		}
		key := b.Key
		if key == "" {
			return ddd.NewRuleViolation("INVALID_GATE_BINDING", "binding key must not be empty")
		}
		if _, dup := seen[key]; dup {
			return ddd.NewRuleViolation("INVALID_GATE_BINDING", "duplicate binding key: "+key)
		}
		if b.Kind != BindingKindString && b.Kind != BindingKindInt {
			return ddd.NewRuleViolation("INVALID_GATE_BINDING", "binding "+key+" has unsupported kind: "+string(b.Kind))
		}
		if expected := expectedBindingKind(key); expected != "" && b.Kind != expected {
			return ddd.NewRuleViolation("INVALID_BINDING_TYPE", fmt.Sprintf("binding %s must have type %s, got %s", key, expected, b.Kind))
		}
		switch b.Kind {
		case BindingKindString:
			if strings.TrimSpace(b.StringValue) == "" {
				return ddd.NewRuleViolation("INVALID_GATE_BINDING", "binding "+key+" must have a non-empty string value")
			}
		case BindingKindInt:
			if b.IntValue < 0 {
				return ddd.NewRuleViolation("INVALID_GATE_BINDING", "binding "+key+" must have a non-negative integer value")
			}
		}
		seen[key] = b
	}
	for _, reqKey := range required {
		if _, ok := seen[reqKey]; !ok {
			return ddd.NewRuleViolation("MISSING_REQUIRED_BINDING", "missing required gate binding: "+reqKey)
		}
	}
	return nil
}

func expectedBindingKind(key string) BindingKind {
	switch key {
	case "affected_paying_customer_count":
		return BindingKindInt
	case "spec_manifest",
		"base_commit",
		"plan",
		"risk_policy",
		"permission_manifest",
		"gate2_approval",
		"oracle_surface",
		"expected_red",
		"negative_control",
		"mutation",
		"taskrun_snapshot",
		"implementation_evidence_set",
		"required_check_manifest",
		"review_section",
		"promise_version_digest",
		"impact_graph_digest",
		"why_context_snapshot",
		"customer_migration_plan_digest",
		"erasure_request_id",
		"subject_key_id",
		"legal_basis_digest",
		"target_principal_id",
		"requested_role_diff",
		"requested_bu_scopes",
		"justification_digest":
		return BindingKindString
	default:
		return BindingKindString
	}
}

// ParseRequestedBUScopes validates, normalizes, and deduplicates a comma-separated
// list of BU IDs for role_grant requested_bu_scopes.
func ParseRequestedBUScopes(raw string) ([]string, error) {
	parts := strings.Split(raw, ",")
	scopes := make([]string, 0, len(parts))
	for _, part := range parts {
		bu := strings.TrimSpace(part)
		if bu == "" {
			return nil, ddd.NewRuleViolation("INVALID_REQUESTED_BU_SCOPES", "requested_bu_scopes must not contain empty BU entries")
		}
		if err := decision.ValidateBUID(bu); err != nil {
			return nil, ddd.NewRuleViolation("INVALID_REQUESTED_BU_SCOPES", fmt.Sprintf("invalid BU scope %q: %s", bu, err.Error()))
		}
		if !slices.Contains(scopes, bu) {
			scopes = append(scopes, bu)
		}
	}
	if len(scopes) == 0 {
		return nil, ddd.NewRuleViolation("INVALID_REQUESTED_BU_SCOPES", "requested_bu_scopes must contain at least one valid BU ID")
	}
	return scopes, nil
}

// FindStringBinding returns the trimmed string value of key if present with BindingKindString.
func FindStringBinding(bindings []BindingEntry, key string) (string, bool) {
	for _, b := range bindings {
		if b.Key == key && b.Kind == BindingKindString {
			return strings.TrimSpace(b.StringValue), true
		}
	}
	return "", false
}

// CoversAllBUs reports whether heldBUs contains every BU in requiredBUs.
func CoversAllBUs(heldBUs, requiredBUs []string) bool {
	if len(requiredBUs) == 0 {
		return false
	}
	for _, req := range requiredBUs {
		if !slices.Contains(heldBUs, req) {
			return false
		}
	}
	return true
}

func (g *GateDecision) BUID() string                    { return g.buID }
func (g *GateDecision) GateID() GateID                  { return g.gateID }
func (g *GateDecision) State() State                    { return g.state }
func (g *GateDecision) TargetAggregateType() string     { return g.targetAggregateType }
func (g *GateDecision) TargetAggregateID() string       { return g.targetAggregateID }
func (g *GateDecision) TargetAggregateVersion() int64   { return g.targetAggregateVersion }
func (g *GateDecision) AuthorUserID() string            { return g.authorUserID }
func (g *GateDecision) ForbidAuthorApproval() bool      { return g.forbidAuthorApproval }
func (g *GateDecision) MinApprovers() int               { return g.minApprovers }
func (g *GateDecision) RequiredRoles() []identity.Role  { return slices.Clone(g.requiredRoles) }
func (g *GateDecision) MandatoryRoles() []identity.Role { return slices.Clone(g.mandatoryRoles) }
func (g *GateDecision) Approvals() []ApprovalRecord     { return slices.Clone(g.approvals) }
func (g *GateDecision) Bindings() []BindingEntry        { return cloneBindings(g.bindings) }
func (g *GateDecision) ExpiresAt() time.Time            { return g.expiresAt }
func (g *GateDecision) CreatedAt() time.Time            { return g.createdAt }
func (g *GateDecision) UpdatedAt() time.Time            { return g.updatedAt }
