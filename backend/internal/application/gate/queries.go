package gate

import (
	"context"
	"errors"
	"strings"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// GetGate retrieves a single GateDecisionView by BU and GateDecisionID.
func (s *Service) GetGate(ctx context.Context, buID string, gateDecisionID gate.GateDecisionID) (auditstore.GateDecisionView, error) {
	if err := decision.ValidateBUID(buID); err != nil {
		return auditstore.GateDecisionView{}, err
	}
	if strings.TrimSpace(string(gateDecisionID)) == "" {
		return auditstore.GateDecisionView{}, errorsx.New(errorsx.CodeInvalidArgument, "gate_decision_id is required")
	}
	view, err := s.gateRepo.GetGate(ctx, buID, gateDecisionID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return auditstore.GateDecisionView{}, errorsx.Wrap(errorsx.CodeNotFound, "gate decision not found", err)
		}
		return auditstore.GateDecisionView{}, err
	}
	return view, nil
}

// ListGates returns GateDecisionViews matching optional gate/state/target filters.
func (s *Service) ListGates(ctx context.Context, q ListGatesQuery) ([]auditstore.GateDecisionView, error) {
	if err := decision.ValidateBUID(q.BUID); err != nil {
		return nil, err
	}
	var filterGate gate.GateID
	if q.GateID != "" {
		parsed, err := gate.ParseGateID(q.GateID)
		if err != nil {
			return nil, err
		}
		filterGate = parsed
	}
	var filterState gate.State
	if q.State != "" {
		st := gate.State(strings.TrimSpace(q.State))
		if !st.IsValid() {
			return nil, ddd.NewRuleViolation("INVALID_GATE_STATE", "unsupported gate state: "+q.State)
		}
		filterState = st
	}

	items, err := s.gateRepo.ListGates(ctx, q.BUID)
	if err != nil {
		return nil, err
	}
	if filterGate == "" && filterState == "" && q.TargetAggregateID == "" {
		return items, nil
	}
	out := make([]auditstore.GateDecisionView, 0, len(items))
	for _, it := range items {
		if filterGate != "" && it.GateID != filterGate {
			continue
		}
		if filterState != "" && it.State != filterState {
			continue
		}
		if q.TargetAggregateID != "" && it.TargetAggregateID != q.TargetAggregateID {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}
