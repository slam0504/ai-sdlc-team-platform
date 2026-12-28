package plan

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
)

const (
	maxConflictRetries = 1
	maxSyncErrorLen    = 500
	eventTypeTaskStart = "GoalTaskRunStarted"
	eventTypeTaskEv    = "TaskRunEvidenceSubmitted"
	aggregateTaskRun   = "task_run"
)

// DelegationAdvancerConfig configures dependencies for DelegationAdvancer.
type DelegationAdvancerConfig struct {
	TxManager      database.TxManager
	DelegationRepo plandelegation.Repository
	SnapshotStore  plandelegation.SnapshotStore
	EventStore     auditstore.EventStore
	IDGen          idgen.Generator
}

// DelegationAdvancer advances PlanDelegation state in response to TaskRun lifecycle events
// and performs read-time reconciliation from immutable EventStore records.
type DelegationAdvancer struct {
	txManager      database.TxManager
	delegationRepo plandelegation.Repository
	snapshotStore  plandelegation.SnapshotStore
	eventStore     auditstore.EventStore
	idGen          idgen.Generator
	now            func() time.Time
}

var (
	_ plandelegation.StateAdvancer = (*DelegationAdvancer)(nil)
	_ plandelegation.Reconciler    = (*DelegationAdvancer)(nil)
)

// NewDelegationAdvancer constructs a DelegationAdvancer from DelegationAdvancerConfig.
func NewDelegationAdvancer(cfg DelegationAdvancerConfig) *DelegationAdvancer {
	if cfg.DelegationRepo == nil || cfg.SnapshotStore == nil || cfg.EventStore == nil {
		panic("application/plan: NewDelegationAdvancer required dependencies must not be nil")
	}
	idGen := cfg.IDGen
	if idGen == nil {
		idGen = idgen.UUIDv4()
	}
	return &DelegationAdvancer{
		txManager:      cfg.TxManager,
		delegationRepo: cfg.DelegationRepo,
		snapshotStore:  cfg.SnapshotStore,
		eventStore:     cfg.EventStore,
		idGen:          idGen,
		now:            func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithNow overrides the clock for deterministic tests.
func (a *DelegationAdvancer) WithNow(fn func() time.Time) *DelegationAdvancer {
	if fn != nil {
		a.now = func() time.Time { return fn().UTC().Truncate(time.Microsecond) }
	}
	return a
}

type pendingDelegationEvent struct {
	eventType  string
	occurredAt time.Time
	actor      identity.Actor
	payload    any
}

type taskRunEventRecord struct {
	eventType   string
	buID        string
	nodeID      string
	ownerUserID string
	commitSHA   string
	prRef       string
	summary     string
	occurredAt  time.Time
	actor       identity.Actor
}

type taskRunEventPayload struct {
	BUID        string    `json:"bu_id"`
	NodeID      string    `json:"node_id"`
	OwnerUserID string    `json:"owner_user_id"`
	CommitSHA   string    `json:"commit_sha"`
	PRRef       string    `json:"pr_ref"`
	Summary     string    `json:"summary"`
	StartedAt   time.Time `json:"started_at"`
	SubmittedAt time.Time `json:"submitted_at"`
}

// OnGoalStarted advances owner's active delegations containing nodeID from delegated to building.
func (a *DelegationAdvancer) OnGoalStarted(ctx context.Context, buID, nodeID, ownerUserID string, startedAt time.Time) error {
	ts := normalizeAdvancerTime(startedAt, a.now)
	trimmedNodeID := strings.TrimSpace(nodeID)
	return a.advanceMatchingDelegations(ctx, buID, trimmedNodeID, ownerUserID, ts, func(cur *domain.PlanDelegation, actor identity.Actor) ([]pendingDelegationEvent, error) {
		ev, ok, err := startNodeIfPending(cur, trimmedNodeID, ts, actor)
		if err != nil || !ok {
			return nil, err
		}
		return []pendingDelegationEvent{ev}, nil
	})
}

// OnEvidenceSubmitted records completion of nodeID on owner's active delegations and transitions to delivered once all applied_node_ids complete.
func (a *DelegationAdvancer) OnEvidenceSubmitted(ctx context.Context, buID, nodeID, ownerUserID string, submittedAt time.Time) error {
	ts := normalizeAdvancerTime(submittedAt, a.now)
	trimmedNodeID := strings.TrimSpace(nodeID)
	return a.advanceMatchingDelegations(ctx, buID, trimmedNodeID, ownerUserID, ts, func(cur *domain.PlanDelegation, actor identity.Actor) ([]pendingDelegationEvent, error) {
		var events []pendingDelegationEvent
		if !slices.Contains(cur.StartedNodeIDs, trimmedNodeID) || cur.Status == domain.DelegationStatusDelegated {
			startEv, ok, err := startNodeIfPending(cur, trimmedNodeID, ts, actor)
			if err != nil {
				return nil, err
			}
			if ok {
				events = append(events, startEv)
			}
		}

		compEvents, err := completeNodeIfPending(cur, trimmedNodeID, "", "", "", ts, actor)
		if err != nil {
			return nil, err
		}
		events = append(events, compEvents...)
		return events, nil
	})
}

// ReconcileDelegation catches up delegated/building delegations using TaskRun events since the active snapshot
// and clears sync_error once persisted state and audit events are consistent.
func (a *DelegationAdvancer) ReconcileDelegation(ctx context.Context, d *domain.PlanDelegation) error {
	if !isAdvancerEligibleStatus(d) {
		return nil
	}

	since, err := a.snapshotBaselineTime(ctx, d)
	if err != nil {
		return err
	}
	rawEvents, err := a.eventStore.ListEvents(ctx, d.BUID, 0)
	if err != nil {
		return err
	}
	records, err := parseTaskRunRecords(rawEvents)
	if err != nil {
		return err
	}

	probe := cloneDelegation(d)
	probeEvents, err := applyTaskRunRecords(probe, records, since)
	if err != nil {
		return err
	}
	if len(probeEvents) == 0 && strings.TrimSpace(d.SyncError) == "" {
		return nil
	}

	var reconciled *domain.PlanDelegation
	for attempt := 0; attempt <= maxConflictRetries; attempt++ {
		err = a.runTx(ctx, func(txCtx context.Context) error {
			cur, getErr := a.delegationRepo.GetByID(txCtx, d.BUID, d.ID)
			if getErr != nil {
				if errors.Is(getErr, plandelegation.ErrNotFound) {
					return nil
				}
				return getErr
			}
			if !isAdvancerEligibleStatus(cur) {
				reconciled = cur
				return nil
			}
			curSince, baseErr := a.snapshotBaselineTime(txCtx, cur)
			if baseErr != nil {
				return baseErr
			}
			expectedVer := cur.Version
			auditEvents, applyErr := applyTaskRunRecords(cur, records, curSince)
			if applyErr != nil {
				return applyErr
			}
			hadSyncError := strings.TrimSpace(cur.SyncError) != ""
			if len(auditEvents) == 0 && !hadSyncError {
				reconciled = cur
				return nil
			}

			cur.SyncError = ""
			if len(auditEvents) == 0 {
				cur.UpdatedAt = a.now()
			}
			if err := a.delegationRepo.UpdateWithVersion(txCtx, cur, expectedVer); err != nil {
				return err
			}
			for _, ev := range auditEvents {
				if err := a.appendDelegationEvent(txCtx, cur.BUID, cur.ID, ev.eventType, ev.occurredAt, ev.actor, ev.payload); err != nil {
					return err
				}
			}
			reconciled = cur
			return nil
		})
		if err == nil {
			if reconciled != nil {
				*d = *reconciled
			}
			return nil
		}
		if isConflictError(err) && attempt < maxConflictRetries {
			continue
		}
		return err
	}
	return err
}

func (a *DelegationAdvancer) advanceMatchingDelegations(
	ctx context.Context,
	buID, nodeID, ownerUserID string,
	eventTS time.Time,
	transition func(cur *domain.PlanDelegation, actor identity.Actor) ([]pendingDelegationEvent, error),
) error {
	buID = strings.TrimSpace(buID)
	nodeID = strings.TrimSpace(nodeID)
	ownerUserID = strings.TrimSpace(ownerUserID)
	if buID == "" || nodeID == "" || ownerUserID == "" {
		return nil
	}

	candidates, err := a.delegationRepo.ListNonTerminalByAppliedNode(ctx, buID, nodeID, ownerUserID)
	if err != nil {
		return err
	}
	if len(candidates) == 0 {
		return nil
	}

	var errs []error
	for _, cand := range candidates {
		if !isAdvancerEligibleStatus(cand) || cand.BUID != buID || cand.OwnerUserID != ownerUserID || !cand.HasAppliedNode(nodeID) {
			continue
		}
		if err := a.advanceSingleDelegation(ctx, cand, nodeID, ownerUserID, eventTS, transition); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (a *DelegationAdvancer) advanceSingleDelegation(
	ctx context.Context,
	initial *domain.PlanDelegation,
	nodeID, ownerUserID string,
	eventTS time.Time,
	transition func(cur *domain.PlanDelegation, actor identity.Actor) ([]pendingDelegationEvent, error),
) error {
	var lastErr error
	for attempt := 0; attempt <= maxConflictRetries; attempt++ {
		err := a.runTx(ctx, func(txCtx context.Context) error {
			var cur *domain.PlanDelegation
			if attempt == 0 {
				cur = cloneDelegation(initial)
			} else {
				loaded, getErr := a.delegationRepo.GetByID(txCtx, initial.BUID, initial.ID)
				if getErr != nil {
					if errors.Is(getErr, plandelegation.ErrNotFound) {
						return nil
					}
					return getErr
				}
				cur = loaded
			}

			if !isAdvancerEligibleStatus(cur) || cur.OwnerUserID != ownerUserID || !cur.HasAppliedNode(nodeID) {
				return nil
			}
			baseline, baseErr := a.snapshotBaselineTime(txCtx, cur)
			if baseErr != nil {
				return baseErr
			}
			if eventTS.Before(baseline) {
				return nil
			}

			actor, actorErr := agentActorForOwner(ownerUserID)
			if actorErr != nil {
				return actorErr
			}
			expectedVer := cur.Version
			auditEvents, transErr := transition(cur, actor)
			if transErr != nil {
				if isIgnorableTransitionError(transErr) {
					return nil
				}
				return transErr
			}
			if len(auditEvents) == 0 {
				return nil
			}

			cur.SyncError = ""
			if err := a.delegationRepo.UpdateWithVersion(txCtx, cur, expectedVer); err != nil {
				return err
			}
			for _, ev := range auditEvents {
				if err := a.appendDelegationEvent(txCtx, cur.BUID, cur.ID, ev.eventType, ev.occurredAt, ev.actor, ev.payload); err != nil {
					return err
				}
			}
			return nil
		})
		if err == nil {
			return nil
		}
		lastErr = err
		if isConflictError(err) && attempt < maxConflictRetries {
			continue
		}
		break
	}

	if lastErr != nil {
		a.recordSyncErrorBestEffort(ctx, initial.BUID, initial.ID, lastErr.Error())
		return lastErr
	}
	return nil
}

func (a *DelegationAdvancer) recordSyncErrorBestEffort(ctx context.Context, buID, delegationID, msg string) {
	msg = truncateSyncError(msg)
	if msg == "" {
		return
	}
	var err error
	for attempt := 0; attempt <= maxConflictRetries; attempt++ {
		err = a.runTx(ctx, func(txCtx context.Context) error {
			cur, getErr := a.delegationRepo.GetByID(txCtx, buID, delegationID)
			if getErr != nil {
				if errors.Is(getErr, plandelegation.ErrNotFound) {
					return nil
				}
				return getErr
			}
			if !isAdvancerEligibleStatus(cur) {
				return nil
			}
			expectedVer := cur.Version
			cur.SyncError = msg
			cur.UpdatedAt = a.now()
			return a.delegationRepo.UpdateWithVersion(txCtx, cur, expectedVer)
		})
		if err == nil {
			return
		}
		if !isConflictError(err) {
			break
		}
	}
	slog.WarnContext(ctx, "best-effort delegation sync_error persistence failed",
		"bu_id", buID,
		"delegation_id", delegationID,
		"error", err,
	)
}

func (a *DelegationAdvancer) snapshotBaselineTime(ctx context.Context, d *domain.PlanDelegation) (time.Time, error) {
	if d.SnapshotVersion > 0 {
		snap, err := a.snapshotStore.GetSnapshot(ctx, d.ID, d.SnapshotVersion)
		if err == nil && !snap.CreatedAt.IsZero() {
			return snap.CreatedAt.UTC(), nil
		}
		if err != nil && !errors.Is(err, plandelegation.ErrNotFound) {
			return time.Time{}, err
		}
	}
	snap, err := a.snapshotStore.GetLatestSnapshot(ctx, d.ID)
	if err == nil && !snap.CreatedAt.IsZero() {
		return snap.CreatedAt.UTC(), nil
	}
	if err != nil && !errors.Is(err, plandelegation.ErrNotFound) {
		return time.Time{}, err
	}
	return d.DelegatedAt.UTC(), nil
}

func (a *DelegationAdvancer) appendDelegationEvent(
	ctx context.Context,
	buID, delegationID, eventType string,
	occurredAt time.Time,
	actor identity.Actor,
	payloadObj any,
) error {
	payload, err := json.Marshal(payloadObj)
	if err != nil {
		return err
	}
	existingEvents, err := a.eventStore.ListAggregateEvents(ctx, domain.AggregateTypePlanDelegation, delegationID)
	if err != nil {
		return err
	}
	var expectedEventVer int64
	for _, ev := range existingEvents {
		if ev.AggregateVersion > expectedEventVer {
			expectedEventVer = ev.AggregateVersion
		}
	}
	_, err = a.eventStore.Append(ctx, auditstore.AppendInput{
		EventID:         a.idGen.New(),
		BUID:            buID,
		AggregateType:   domain.AggregateTypePlanDelegation,
		AggregateID:     delegationID,
		ExpectedVersion: expectedEventVer,
		EventType:       eventType,
		SchemaVersion:   1,
		OccurredAt:      occurredAt,
		Actor:           actor,
		PIIClass:        "none",
		Payload:         payload,
	})
	return err
}

func (a *DelegationAdvancer) runTx(ctx context.Context, fn func(context.Context) error) error {
	if a.txManager == nil {
		return fn(ctx)
	}
	return a.txManager.WithinTx(ctx, fn)
}

func parseTaskRunRecords(envelopes []auditstore.EventEnvelope) ([]taskRunEventRecord, error) {
	records := make([]taskRunEventRecord, 0)
	for _, ev := range envelopes {
		if ev.AggregateType != aggregateTaskRun {
			continue
		}
		if ev.EventType != eventTypeTaskStart && ev.EventType != eventTypeTaskEv {
			continue
		}
		var payload taskRunEventPayload
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return nil, err
		}
		owner := strings.TrimSpace(payload.OwnerUserID)
		if owner == "" {
			owner = strings.TrimSpace(ev.Actor.OwnerUserID)
		}
		buID := strings.TrimSpace(payload.BUID)
		if buID == "" {
			buID = ev.BUID
		}
		ts := ev.OccurredAt.UTC()
		if ev.EventType == eventTypeTaskStart && !payload.StartedAt.IsZero() {
			ts = payload.StartedAt.UTC()
		} else if ev.EventType == eventTypeTaskEv && !payload.SubmittedAt.IsZero() {
			ts = payload.SubmittedAt.UTC()
		}
		records = append(records, taskRunEventRecord{
			eventType:   ev.EventType,
			buID:        buID,
			nodeID:      strings.TrimSpace(payload.NodeID),
			ownerUserID: owner,
			commitSHA:   strings.TrimSpace(payload.CommitSHA),
			prRef:       strings.TrimSpace(payload.PRRef),
			summary:     strings.TrimSpace(payload.Summary),
			occurredAt:  ts,
			actor:       ev.Actor,
		})
	}
	return records, nil
}

func applyTaskRunRecords(cur *domain.PlanDelegation, records []taskRunEventRecord, since time.Time) ([]pendingDelegationEvent, error) {
	events := make([]pendingDelegationEvent, 0)
	for _, rec := range records {
		if cur.Status.IsTerminal() {
			break
		}
		if rec.buID != cur.BUID || rec.ownerUserID != cur.OwnerUserID || !cur.HasAppliedNode(rec.nodeID) {
			continue
		}
		if rec.occurredAt.Before(since) {
			continue
		}

		actor := rec.actor
		if actor.Role != identity.RoleAgent || strings.TrimSpace(actor.OwnerUserID) != cur.OwnerUserID {
			var err error
			actor, err = agentActorForOwner(cur.OwnerUserID)
			if err != nil {
				return nil, err
			}
		}

		switch rec.eventType {
		case eventTypeTaskStart:
			ev, ok, err := startNodeIfPending(cur, rec.nodeID, rec.occurredAt, actor)
			if err != nil {
				if isIgnorableTransitionError(err) {
					continue
				}
				return nil, err
			}
			if ok {
				events = append(events, ev)
			}
		case eventTypeTaskEv:
			compEvents, err := completeNodeIfPending(cur, rec.nodeID, rec.commitSHA, rec.prRef, rec.summary, rec.occurredAt, actor)
			if err != nil {
				if isIgnorableTransitionError(err) {
					continue
				}
				return nil, err
			}
			events = append(events, compEvents...)
		}
	}
	return events, nil
}

func startNodeIfPending(cur *domain.PlanDelegation, nodeID string, occurredAt time.Time, actor identity.Actor) (pendingDelegationEvent, bool, error) {
	prevVer := cur.Version
	if err := cur.MarkBuilding(nodeID, occurredAt); err != nil {
		return pendingDelegationEvent{}, false, err
	}
	if cur.Version == prevVer {
		return pendingDelegationEvent{}, false, nil
	}
	return pendingDelegationEvent{
		eventType:  domain.EventPlanDelegationBuildStarted,
		occurredAt: occurredAt,
		actor:      actor,
		payload: domain.PlanDelegationBuildStartedPayload{
			DelegationID:   cur.ID,
			PlanID:         cur.PlanID,
			BUID:           cur.BUID,
			OwnerUserID:    cur.OwnerUserID,
			NodeID:         nodeID,
			StartedNodeIDs: slices.Clone(cur.StartedNodeIDs),
			Status:         cur.Status,
			StartedAt:      cur.UpdatedAt,
		},
	}, true, nil
}

func completeNodeIfPending(cur *domain.PlanDelegation, nodeID, commitSHA, prRef, summary string, occurredAt time.Time, actor identity.Actor) ([]pendingDelegationEvent, error) {
	prevVer := cur.Version
	becameDelivered, err := cur.RecordNodeCompleted(nodeID, occurredAt)
	if err != nil {
		return nil, err
	}
	if cur.Version == prevVer {
		return nil, nil
	}
	events := []pendingDelegationEvent{{
		eventType:  domain.EventPlanDelegationNodeCompleted,
		occurredAt: occurredAt,
		actor:      actor,
		payload: domain.PlanDelegationNodeCompletedPayload{
			DelegationID:     cur.ID,
			PlanID:           cur.PlanID,
			BUID:             cur.BUID,
			OwnerUserID:      cur.OwnerUserID,
			NodeID:           nodeID,
			CompletedNodeIDs: slices.Clone(cur.CompletedNodeIDs),
			AppliedNodeIDs:   slices.Clone(cur.AppliedNodeIDs),
			Status:           cur.Status,
			CommitSHA:        commitSHA,
			PRRef:            prRef,
			Summary:          summary,
			CompletedAt:      cur.UpdatedAt,
		},
	}}
	if becameDelivered {
		events = append(events, pendingDelegationEvent{
			eventType:  domain.EventPlanDelegationDelivered,
			occurredAt: occurredAt,
			actor:      actor,
			payload: domain.PlanDelegationDeliveredPayload{
				DelegationID:     cur.ID,
				PlanID:           cur.PlanID,
				BUID:             cur.BUID,
				OwnerUserID:      cur.OwnerUserID,
				CompletedNodeIDs: slices.Clone(cur.CompletedNodeIDs),
				AppliedNodeIDs:   slices.Clone(cur.AppliedNodeIDs),
				DeliveredAt:      cur.UpdatedAt,
			},
		})
	}
	return events, nil
}

func isAdvancerEligibleStatus(d *domain.PlanDelegation) bool {
	if d == nil {
		return false
	}
	return d.Status == domain.DelegationStatusDelegated || d.Status == domain.DelegationStatusBuilding
}

func isIgnorableTransitionError(err error) bool {
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) {
		return false
	}
	switch rv.Code {
	case "DELEGATION_TERMINAL", "DELEGATION_STALE", "NODE_NOT_IN_DELEGATION":
		return true
	default:
		return false
	}
}

func isConflictError(err error) bool {
	if errors.Is(err, plandelegation.ErrConflict) {
		return true
	}
	var ccErr *auditstore.ConcurrencyConflictError
	return errors.As(err, &ccErr)
}

func agentActorForOwner(ownerUserID string) (identity.Actor, error) {
	return identity.NewActor("agent:"+ownerUserID, identity.RoleAgent, identity.ViaMCP, ownerUserID)
}

func normalizeAdvancerTime(ts time.Time, fallback func() time.Time) time.Time {
	if ts.IsZero() {
		return fallback().UTC().Truncate(time.Microsecond)
	}
	return ts.UTC().Truncate(time.Microsecond)
}

func truncateSyncError(msg string) string {
	trimmed := strings.TrimSpace(msg)
	if len(trimmed) <= maxSyncErrorLen {
		return trimmed
	}
	return trimmed[:maxSyncErrorLen]
}

func cloneDelegation(d *domain.PlanDelegation) *domain.PlanDelegation {
	return domain.RehydratePlanDelegation(domain.RehydratePlanDelegationParams{
		ID:               d.ID,
		PlanID:           d.PlanID,
		BUID:             d.BUID,
		OwnerUserID:      d.OwnerUserID,
		Status:           d.Status,
		SnapshotVersion:  d.SnapshotVersion,
		AppliedNodeIDs:   d.AppliedNodeIDs,
		StartedNodeIDs:   d.StartedNodeIDs,
		CompletedNodeIDs: d.CompletedNodeIDs,
		Version:          d.Version,
		SyncError:        d.SyncError,
		DelegatedAt:      d.DelegatedAt,
		UpdatedAt:        d.UpdatedAt,
	})
}
