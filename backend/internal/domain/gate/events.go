package gate

import (
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

const AggregateTypeGateDecision = "gate_decision"

// GateDecisionOpened is recorded when a new GateDecision is opened in pending state.
type GateDecisionOpened struct {
	ddd.BaseEvent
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
	Bindings               []BindingEntry
	ExpiresAt              time.Time
}

// GateApprovalRecorded is recorded when an eligible human approver casts a vote.
type GateApprovalRecorded struct {
	ddd.BaseEvent
	BUID           string
	GateID         GateID
	ApproverUserID string
	ApproverRole   identity.Role
	Decision       ApprovalDecision
	MFAVerified    bool
	Note           string
	ResultingState State
}

// GateDecisionActivated is recorded when quorum and mandatory roles are satisfied.
type GateDecisionActivated struct {
	ddd.BaseEvent
	BUID          string
	GateID        GateID
	ApproverCount int
	ActivatedByID string
	ActivatedRole identity.Role
}

// GateDecisionRejected is recorded when an eligible human rejects the gate.
type GateDecisionRejected struct {
	ddd.BaseEvent
	BUID           string
	GateID         GateID
	RejectedByID   string
	RejectedByRole identity.Role
	Note           string
}

// GateExpired is recorded when a pending GateDecision expires or its target drifts.
type GateExpired struct {
	ddd.BaseEvent
	BUID   string
	GateID GateID
	Reason string
}

func newBaseGateEvent(eventID, name string, id GateDecisionID, version int64, now time.Time) ddd.BaseEvent {
	return ddd.BaseEvent{
		ID:            eventID,
		Name:          name,
		AggregateKey:  string(id),
		AggregateKind: AggregateTypeGateDecision,
		At:            now.UTC(),
		Ver:           version,
	}
}
