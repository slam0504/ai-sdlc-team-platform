package agentbridge

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// EventBackedTaskRunStore implements portsagent.TaskRunStore over auditstore.EventStore.
type EventBackedTaskRunStore struct {
	events     auditstore.EventStore
	eventIDGen idgen.Generator
}

// NewEventBackedTaskRunStore constructs the default event-stream-backed TaskRunStore.
func NewEventBackedTaskRunStore(events auditstore.EventStore, eventIDGen idgen.Generator) *EventBackedTaskRunStore {
	if eventIDGen == nil {
		eventIDGen = idgen.UUIDv4()
	}
	return &EventBackedTaskRunStore{
		events:     events,
		eventIDGen: eventIDGen,
	}
}

var _ portsagent.TaskRunStore = (*EventBackedTaskRunStore)(nil)

// FindStartedTaskRun loads the task_run aggregate event stream and returns its GoalTaskRunStarted snapshot if present.
func (s *EventBackedTaskRunStore) FindStartedTaskRun(ctx context.Context, taskRunID string) (portsagent.TaskRunSnapshot, bool, error) {
	if s.events == nil {
		return portsagent.TaskRunSnapshot{}, false, errors.New("agentbridge: event store not configured")
	}
	evts, err := s.events.ListAggregateEvents(ctx, aggregateTypeTaskRun, taskRunID)
	if err != nil {
		return portsagent.TaskRunSnapshot{}, false, err
	}
	if len(evts) == 0 {
		return portsagent.TaskRunSnapshot{}, false, nil
	}
	startedPayload, foundStarted, err := findStartedTaskRun(evts)
	if err != nil {
		return portsagent.TaskRunSnapshot{}, false, err
	}
	if !foundStarted {
		return portsagent.TaskRunSnapshot{}, false, nil
	}
	curVer := evts[len(evts)-1].AggregateVersion
	return snapshotFromPayload(startedPayload, curVer), true, nil
}

// LoadTaskRunAtVersion verifies the task_run exists in buID and matches expectedVersion.
func (s *EventBackedTaskRunStore) LoadTaskRunAtVersion(ctx context.Context, buID, taskRunID string, expectedVersion int64) (portsagent.TaskRunSnapshot, error) {
	if s.events == nil {
		return portsagent.TaskRunSnapshot{}, errors.New("agentbridge: event store not configured")
	}
	evts, err := s.events.ListAggregateEvents(ctx, aggregateTypeTaskRun, taskRunID)
	if err != nil {
		return portsagent.TaskRunSnapshot{}, err
	}
	if len(evts) == 0 {
		return portsagent.TaskRunSnapshot{}, errorsx.New(errorsx.CodeNotFound, "task_run not found")
	}
	startedPayload, foundStarted, err := findStartedTaskRun(evts)
	if err != nil {
		return portsagent.TaskRunSnapshot{}, err
	}
	if !foundStarted {
		return portsagent.TaskRunSnapshot{}, errorsx.New(errorsx.CodeNotFound, "task_run has no GoalTaskRunStarted event")
	}
	if startedPayload.BUID != buID {
		return portsagent.TaskRunSnapshot{}, errorsx.New(errorsx.CodeForbidden, "task_run belongs to another business unit")
	}
	curTaskRunVer := evts[len(evts)-1].AggregateVersion
	if curTaskRunVer != expectedVersion {
		return portsagent.TaskRunSnapshot{}, txkit.WrapConflict(&auditstore.ConcurrencyConflictError{
			AggregateID:     taskRunID,
			ExpectedVersion: expectedVersion,
			CurrentVersion:  curTaskRunVer,
		})
	}
	return snapshotFromPayload(startedPayload, curTaskRunVer), nil
}

// AppendStarted appends the initial GoalTaskRunStarted event at version 0.
func (s *EventBackedTaskRunStore) AppendStarted(ctx context.Context, in portsagent.TaskRunStartInput) (int64, error) {
	if s.events == nil {
		return 0, errors.New("agentbridge: event store not configured")
	}
	eventID := in.EventID
	if eventID == "" {
		eventID = s.eventIDGen.New()
	}
	env, err := s.events.Append(ctx, auditstore.AppendInput{
		EventID:         eventID,
		BUID:            in.Snapshot.BUID,
		AggregateType:   aggregateTypeTaskRun,
		AggregateID:     in.Snapshot.TaskRunID,
		ExpectedVersion: 0,
		EventType:       "GoalTaskRunStarted",
		SchemaVersion:   1,
		OccurredAt:      in.Snapshot.StartedAt,
		Actor:           in.Actor,
		CorrelationID:   in.CorrelationID,
		PIIClass:        "none",
		Payload:         in.RawPayload,
	})
	if err != nil {
		return 0, txkit.WrapConflict(err)
	}
	return env.AggregateVersion, nil
}

// AppendEvidence appends a TaskRunEvidenceSubmitted event with optimistic locking.
func (s *EventBackedTaskRunStore) AppendEvidence(ctx context.Context, in portsagent.TaskRunEvidenceInput) (int64, error) {
	if s.events == nil {
		return 0, errors.New("agentbridge: event store not configured")
	}
	eventID := in.EventID
	if eventID == "" {
		eventID = s.eventIDGen.New()
	}
	env, err := s.events.Append(ctx, auditstore.AppendInput{
		EventID:         eventID,
		BUID:            in.BUID,
		AggregateType:   aggregateTypeTaskRun,
		AggregateID:     in.TaskRunID,
		ExpectedVersion: in.ExpectedVersion,
		EventType:       "TaskRunEvidenceSubmitted",
		SchemaVersion:   1,
		OccurredAt:      in.OccurredAt,
		Actor:           in.Actor,
		CorrelationID:   in.CorrelationID,
		PIIClass:        "none",
		Payload:         in.RawPayload,
	})
	if err != nil {
		return 0, txkit.WrapConflict(err)
	}
	return env.AggregateVersion, nil
}

func findStartedTaskRun(evts []auditstore.EventEnvelope) (TaskRunPayloadV1, bool, error) {
	for _, ev := range evts {
		if ev.EventType == "GoalTaskRunStarted" {
			var payload TaskRunPayloadV1
			if err := json.Unmarshal(ev.Payload, &payload); err != nil {
				return TaskRunPayloadV1{}, false, err
			}
			return payload, true, nil
		}
	}
	return TaskRunPayloadV1{}, false, nil
}

func snapshotFromPayload(p TaskRunPayloadV1, currentVersion int64) portsagent.TaskRunSnapshot {
	return portsagent.TaskRunSnapshot{
		TaskRunID:       p.TaskRunID,
		BUID:            p.BUID,
		NodeID:          p.NodeID,
		NodeVersion:     p.NodeVersion,
		Gate2DecisionID: p.Gate2DecisionID,
		OwnerUserID:     p.OwnerUserID,
		ActorUserID:     p.ActorUserID,
		LeaseExpiresAt:  p.LeaseExpiresAt,
		StartedAt:       p.StartedAt,
		CurrentVersion:  currentVersion,
	}
}
