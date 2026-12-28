package plan

import "time"

// AggregateTypePlanDelegation is the canonical EventStore aggregate_type for PlanDelegation events.
const AggregateTypePlanDelegation = "plan_delegation"

// Canonical event type names recorded for PlanDelegation lifecycle transitions.
const (
	EventPlanDelegated               = "PlanDelegated"
	EventPlanDelegationRefreshed     = "PlanDelegationRefreshed"
	EventPlanDelegationBuildStarted  = "PlanDelegationBuildStarted"
	EventPlanDelegationNodeCompleted = "PlanDelegationNodeCompleted"
	EventPlanDelegationDelivered     = "PlanDelegationDelivered"
	EventPlanDelegationMarkedStale   = "PlanDelegationMarkedStale"
	EventPlanDelegationRevoked       = "PlanDelegationRevoked"
)

// PlanDelegatedPayload is persisted when a new PlanDelegation is created.
type PlanDelegatedPayload struct {
	DelegationID    string           `json:"delegation_id"`
	PlanID          string           `json:"plan_id"`
	BUID            string           `json:"bu_id"`
	OwnerUserID     string           `json:"owner_user_id"`
	Status          DelegationStatus `json:"status"`
	SnapshotVersion int              `json:"snapshot_version"`
	AppliedNodeIDs  []string         `json:"applied_node_ids"`
	DelegatedAt     time.Time        `json:"delegated_at"`
}

// PlanDelegationRefreshedPayload is persisted when a stale or delegated PlanDelegation refreshes its snapshot.
type PlanDelegationRefreshedPayload struct {
	DelegationID            string           `json:"delegation_id"`
	PlanID                  string           `json:"plan_id"`
	BUID                    string           `json:"bu_id"`
	OwnerUserID             string           `json:"owner_user_id"`
	PreviousSnapshotVersion int              `json:"previous_snapshot_version"`
	SnapshotVersion         int              `json:"snapshot_version"`
	AppliedNodeIDs          []string         `json:"applied_node_ids"`
	Status                  DelegationStatus `json:"status"`
	RefreshedAt             time.Time        `json:"refreshed_at"`
}

// PlanDelegationBuildStartedPayload is persisted when a build starts or adds a started node.
type PlanDelegationBuildStartedPayload struct {
	DelegationID   string           `json:"delegation_id"`
	PlanID         string           `json:"plan_id"`
	BUID           string           `json:"bu_id"`
	OwnerUserID    string           `json:"owner_user_id"`
	NodeID         string           `json:"node_id,omitempty"`
	StartedNodeIDs []string         `json:"started_node_ids"`
	Status         DelegationStatus `json:"status"`
	StartedAt      time.Time        `json:"started_at"`
}

// PlanDelegationNodeCompletedPayload is persisted when evidence is recorded for an applied node.
type PlanDelegationNodeCompletedPayload struct {
	DelegationID     string           `json:"delegation_id"`
	PlanID           string           `json:"plan_id"`
	BUID             string           `json:"bu_id"`
	OwnerUserID      string           `json:"owner_user_id"`
	NodeID           string           `json:"node_id"`
	CompletedNodeIDs []string         `json:"completed_node_ids"`
	AppliedNodeIDs   []string         `json:"applied_node_ids"`
	Status           DelegationStatus `json:"status"`
	CommitSHA        string           `json:"commit_sha,omitempty"`
	PRRef            string           `json:"pr_ref,omitempty"`
	Summary          string           `json:"summary,omitempty"`
	CompletedAt      time.Time        `json:"completed_at"`
}

// PlanDelegationDeliveredPayload is persisted when all applied_node_ids have completed evidence submission.
type PlanDelegationDeliveredPayload struct {
	DelegationID     string    `json:"delegation_id"`
	PlanID           string    `json:"plan_id"`
	BUID             string    `json:"bu_id"`
	OwnerUserID      string    `json:"owner_user_id"`
	CompletedNodeIDs []string  `json:"completed_node_ids"`
	AppliedNodeIDs   []string  `json:"applied_node_ids"`
	DeliveredAt      time.Time `json:"delivered_at"`
}

// PlanDelegationMarkedStalePayload is persisted when a Plan reopen marks an active delegation stale.
type PlanDelegationMarkedStalePayload struct {
	DelegationID   string           `json:"delegation_id"`
	PlanID         string           `json:"plan_id"`
	BUID           string           `json:"bu_id"`
	OwnerUserID    string           `json:"owner_user_id"`
	PreviousStatus DelegationStatus `json:"previous_status"`
	Reason         string           `json:"reason,omitempty"`
	MarkedStaleAt  time.Time        `json:"marked_stale_at"`
}

// PlanDelegationRevokedPayload is persisted when a non-terminal delegation is revoked.
type PlanDelegationRevokedPayload struct {
	DelegationID   string           `json:"delegation_id"`
	PlanID         string           `json:"plan_id"`
	BUID           string           `json:"bu_id"`
	OwnerUserID    string           `json:"owner_user_id"`
	PreviousStatus DelegationStatus `json:"previous_status"`
	Reason         string           `json:"reason,omitempty"`
	RevokedAt      time.Time        `json:"revoked_at"`
}
