package gate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

func (s *Service) appendGateEvents(
	ctx context.Context,
	gd *gate.GateDecision,
	expectedBaseVersion int64,
	actor identity.Actor,
	correlationID string,
	now time.Time,
) (int64, error) {
	return txkit.AppendAggregateEvents(ctx, txkit.AppendEventsParams{
		Events:    s.events,
		Aggregate: gd,
		Base: auditstore.AppendInput{
			BUID:          gd.BUID(),
			AggregateType: gate.AggregateTypeGateDecision,
			AggregateID:   string(gd.ID()),
			Actor:         actor,
			CorrelationID: correlationID,
		},
		ExpectedBaseVersion: expectedBaseVersion,
		Now:                 now,
		EventIDGen:          s.eventIDGen,
		EntityIDGen:         s.entityIDGen,
	})
}

func mapGateDomainError(err error) error {
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) {
		return err
	}
	switch rv.Code {
	case "AGENT_CANNOT_APPROVE_GATE",
		"AUDITOR_READ_ONLY",
		"PLATFORM_ADMIN_FORBIDDEN_BUSINESS_GATE",
		"ROLE_NOT_ALLOWED",
		"AUTHOR_SELF_APPROVAL_FORBIDDEN",
		"AUTHOR_CANNOT_APPROVE":
		return errorsx.New(errorsx.CodeForbidden, rv.Message)
	default:
		return err
	}
}

func viewFromGate(g *gate.GateDecision, lastEventSeq int64) auditstore.GateDecisionView {
	return auditstore.GateDecisionView{
		GateDecisionID:         g.ID(),
		BUID:                   g.BUID(),
		GateID:                 g.GateID(),
		State:                  g.State(),
		TargetAggregateType:    g.TargetAggregateType(),
		TargetAggregateID:      g.TargetAggregateID(),
		TargetAggregateVersion: g.TargetAggregateVersion(),
		AuthorUserID:           g.AuthorUserID(),
		ForbidAuthorApproval:   g.ForbidAuthorApproval(),
		MinApprovers:           g.MinApprovers(),
		RequiredRoles:          g.RequiredRoles(),
		MandatoryRoles:         g.MandatoryRoles(),
		Approvals:              g.Approvals(),
		Bindings:               bindingsToPortMap(g.Bindings()),
		ExpiresAt:              g.ExpiresAt(),
		AggregateVersion:       g.Version(),
		LastEventSeq:           lastEventSeq,
		CreatedAt:              g.CreatedAt(),
		UpdatedAt:              g.UpdatedAt(),
	}
}

func gateFromView(v auditstore.GateDecisionView) (*gate.GateDecision, error) {
	bindings, err := bindingsFromPortMap(v.Bindings)
	if err != nil {
		return nil, err
	}
	return gate.RehydrateGateDecision(gate.RehydrateGateParams{
		ID:                     v.GateDecisionID,
		BUID:                   v.BUID,
		GateID:                 v.GateID,
		State:                  v.State,
		TargetAggregateType:    v.TargetAggregateType,
		TargetAggregateID:      v.TargetAggregateID,
		TargetAggregateVersion: v.TargetAggregateVersion,
		AuthorUserID:           v.AuthorUserID,
		ForbidAuthorApproval:   v.ForbidAuthorApproval,
		MinApprovers:           v.MinApprovers,
		RequiredRoles:          v.RequiredRoles,
		MandatoryRoles:         v.MandatoryRoles,
		Approvals:              v.Approvals,
		Bindings:               bindings,
		ExpiresAt:              v.ExpiresAt,
		Version:                v.AggregateVersion,
		CreatedAt:              v.CreatedAt,
		UpdatedAt:              v.UpdatedAt,
	}), nil
}

// bindingsToPortMap and bindingsFromPortMap form the single centralized port boundary
// between typed domain []gate.BindingEntry (keeping encoding/json out of domain/gate)
// and ports/auditstore.GateDecisionView.Bindings (map[string]any for Postgres JSONB,
// REST responses, and existing port tests).
func bindingsToPortMap(entries []gate.BindingEntry) map[string]any {
	if len(entries) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(entries))
	for _, e := range entries {
		switch e.Kind {
		case gate.BindingKindInt:
			out[e.Key] = e.IntValue
		default:
			out[e.Key] = e.StringValue
		}
	}
	return out
}

func bindingsFromPortMap(raw map[string]any) ([]gate.BindingEntry, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]gate.BindingEntry, 0, len(keys))
	for _, k := range keys {
		entry, err := decodeBindingEntry(k, raw[k])
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, nil
}

func decodeBindingEntry(key string, rawVal any) (gate.BindingEntry, error) {
	switch v := rawVal.(type) {
	case string:
		return gate.BindingEntry{Key: key, Kind: gate.BindingKindString, StringValue: v}, nil
	case int:
		return gate.BindingEntry{Key: key, Kind: gate.BindingKindInt, IntValue: v}, nil
	case int64:
		return gate.BindingEntry{Key: key, Kind: gate.BindingKindInt, IntValue: int(v)}, nil
	case float64:
		return gate.BindingEntry{Key: key, Kind: gate.BindingKindInt, IntValue: int(v)}, nil
	case json.Number:
		n, err := v.Int64()
		if err != nil {
			return gate.BindingEntry{}, fmt.Errorf("invalid integer binding %q: %w", key, err)
		}
		return gate.BindingEntry{Key: key, Kind: gate.BindingKindInt, IntValue: int(n)}, nil
	default:
		return gate.BindingEntry{}, fmt.Errorf("unsupported binding value type for %q", key)
	}
}
