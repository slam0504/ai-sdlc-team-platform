package gate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	portsgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/gate"
)

// OpenGateTx opens a high-risk GateDecision inside the caller's active transaction context.
func (s *Service) OpenGateTx(ctx context.Context, cmd OpenGateCommand) (auditstore.GateDecisionView, error) {
	if cmd.Principal.HasRole(identity.RoleAuditor) || cmd.Principal.OwnerHasRole(identity.RoleAuditor) || cmd.Actor.Role == identity.RoleAuditor {
		return auditstore.GateDecisionView{}, errorsx.New(errorsx.CodeForbidden, "auditor role is strictly read-only")
	}
	if cmd.ExpectedVersion != 0 {
		return auditstore.GateDecisionView{}, errorsx.New(errorsx.CodeInvalidArgument, "open gate requires If-Match \"0\"")
	}
	if err := decision.ValidateBUID(cmd.BUID); err != nil {
		return auditstore.GateDecisionView{}, err
	}
	gateID, err := gate.ParseGateID(cmd.GateID)
	if err != nil {
		return auditstore.GateDecisionView{}, err
	}
	if (cmd.Principal.IsAgent || cmd.Actor.Role == identity.RoleAgent) && (gateID == gate.GateRoleGrant || gateID == gate.GateDataErasure) {
		return auditstore.GateDecisionView{}, errorsx.New(errorsx.CodeForbidden, fmt.Sprintf("agents cannot open %s gate", gateID))
	}
	rule, ok := s.matrix.RuleFor(gateID)
	if !ok {
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation("GATE_POLICY_NOT_FOUND", "no policy rule defined for gate "+string(gateID))
	}

	targetType := strings.TrimSpace(cmd.TargetAggregateType)
	targetID := strings.TrimSpace(cmd.TargetAggregateID)
	if targetType == "" {
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation("TARGET_TYPE_REQUIRED", "target_aggregate_type is required")
	}
	if targetID == "" {
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation("TARGET_ID_REQUIRED", "target_aggregate_id is required")
	}
	if cmd.TargetAggregateVersion < 1 {
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation("INVALID_TARGET_VERSION", "target_aggregate_version must be >= 1")
	}
	if !gate.IsCompatibleGateTarget(rule, targetType) {
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation("INVALID_GATE_TARGET_TYPE", fmt.Sprintf("gate %s cannot target %s", gateID, targetType))
	}
	if !s.targetResolver.SupportsTargetType(targetType) {
		if targetType == "task_run" || targetType == "erasure_request" {
			return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
				"UNSUPPORTED_TARGET_AGGREGATE_TYPE",
				fmt.Sprintf("target_aggregate_type %q is not supported in stage 1", targetType),
			)
		}
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
			"UNSUPPORTED_TARGET_AGGREGATE_TYPE",
			fmt.Sprintf("target_aggregate_type %q is not supported", targetType),
		)
	}

	res, err := s.targetResolver.ValidateAndResolveOpen(ctx, portsgate.OpenTargetInput{
		BUID:                   cmd.BUID,
		GateID:                 gateID,
		TargetAggregateType:    targetType,
		TargetAggregateID:      targetID,
		TargetAggregateVersion: cmd.TargetAggregateVersion,
		Bindings:               cmd.Bindings,
		Principal:              cmd.Principal,
		Actor:                  cmd.Actor,
		FallbackAuthorUserID:   cmd.AuthorUserID,
	})
	if err != nil {
		return auditstore.GateDecisionView{}, err
	}

	now := s.now()
	gdID := gate.GateDecisionID("gate-" + strings.ToLower(s.eventIDGen.New()))
	gd, err := gate.NewGateDecision(gate.NewGateDecisionParams{
		ID:                     gdID,
		BUID:                   cmd.BUID,
		GateID:                 gateID,
		TargetAggregateType:    targetType,
		TargetAggregateID:      targetID,
		TargetAggregateVersion: cmd.TargetAggregateVersion,
		AuthorUserID:           res.AuthorUserID,
		Rule:                   rule,
		Bindings:               cmd.Bindings,
		EventID:                s.eventIDGen.New(),
		Now:                    now,
	})
	if err != nil {
		return auditstore.GateDecisionView{}, err
	}

	lastSeq, err := s.appendGateEvents(ctx, gd, 0, cmd.Actor, cmd.CorrelationID, now)
	if err != nil {
		return auditstore.GateDecisionView{}, err
	}
	view := viewFromGate(gd, lastSeq)
	if err := s.gateRepo.UpsertGate(ctx, view); err != nil {
		return auditstore.GateDecisionView{}, err
	}
	return view, nil
}

// DecideGateTx records a human approval or rejection inside the caller's active transaction context.
func (s *Service) DecideGateTx(ctx context.Context, cmd DecideGateCommand) (DecideGateResult, error) {
	if err := decision.ValidateBUID(cmd.BUID); err != nil {
		return DecideGateResult{}, err
	}
	if strings.TrimSpace(string(cmd.GateDecisionID)) == "" {
		return DecideGateResult{}, errorsx.New(errorsx.CodeInvalidArgument, "gate_decision_id is required")
	}

	if cmd.Principal.IsAgent {
		return DecideGateResult{}, errorsx.New(errorsx.CodeForbidden, "agents cannot approve or reject gates")
	}
	if cmd.Principal.HasRole(identity.RoleAuditor) || cmd.Principal.OwnerHasRole(identity.RoleAuditor) {
		return DecideGateResult{}, errorsx.New(errorsx.CodeForbidden, "auditor role is strictly read-only")
	}

	view, err := s.gateRepo.GetGate(ctx, cmd.BUID, cmd.GateDecisionID)
	if err != nil {
		if errors.Is(err, auditstore.ErrNotFound) {
			return DecideGateResult{}, errorsx.Wrap(errorsx.CodeNotFound, "gate decision not found", err)
		}
		return DecideGateResult{}, err
	}
	if view.AggregateVersion != cmd.ExpectedVersion {
		return DecideGateResult{}, txkit.WrapConflict(&auditstore.ConcurrencyConflictError{
			AggregateID:     string(cmd.GateDecisionID),
			ExpectedVersion: cmd.ExpectedVersion,
			CurrentVersion:  view.AggregateVersion,
		})
	}

	if view.GateID != gate.GateRoleGrant && cmd.Principal.HasRole(identity.RolePlatformAdmin) && !s.matrix.PlatformAdminBusinessSignoff {
		return DecideGateResult{}, errorsx.New(errorsx.CodeForbidden, "platform_admin cannot decide business gates")
	}

	approverRole, err := ResolveAndCheckDecideAuth(
		cmd.Principal,
		cmd.ApproverRole,
		view.GateID,
		view.RequiredRoles,
		cmd.Decision,
		view.Bindings,
	)
	if err != nil {
		return DecideGateResult{}, err
	}

	gd, err := gateFromView(view)
	if err != nil {
		return DecideGateResult{}, err
	}
	excludedAuthors, err := s.ResolveExcludedAuthors(
		ctx,
		cmd.BUID,
		view.TargetAggregateType,
		view.TargetAggregateID,
		view.TargetAggregateVersion,
		view.AuthorUserID,
	)
	if err != nil {
		return DecideGateResult{}, err
	}

	decideParams := gate.DecideGateParams{
		ApproverUserID:    cmd.Principal.UserID,
		ApproverRole:      approverRole,
		ApproverRoles:     cmd.Principal.Roles,
		IsAgent:           cmd.Principal.IsAgent,
		Decision:          gate.ApprovalDecision(strings.TrimSpace(cmd.Decision)),
		MFAVerified:       cmd.Principal.MFAVerified,
		Note:              cmd.Note,
		ExcludedAuthorIDs: excludedAuthors,
		ApprovalEventID:   s.eventIDGen.New(),
		TransitionEventID: s.eventIDGen.New(),
	}
	if err := gd.CanDecide(decideParams); err != nil {
		return DecideGateResult{}, mapGateDomainError(err)
	}

	via := cmd.Principal.Via
	if !via.IsValid() {
		via = identity.ViaWeb
	}
	actor, err := identity.NewActor(cmd.Principal.UserID, approverRole, via, cmd.Principal.OwnerUserID)
	if err != nil {
		return DecideGateResult{}, err
	}

	if decideParams.Decision == gate.DecisionApprove {
		if err := s.gateRepo.LockTargetForDecision(ctx, gd.TargetAggregateType(), gd.TargetAggregateID()); err != nil {
			return DecideGateResult{}, err
		}
	}

	// Re-sample decision time only after all blocking locks are held so wait time
	// cannot let an expired gate be activated.
	now := s.now().UTC().Truncate(time.Microsecond)
	decideParams.Now = now

	var driftReason string
	if !gd.ExpiresAt().IsZero() && !now.Before(gd.ExpiresAt()) {
		driftReason = "gate decision has expired"
	} else if decideParams.Decision == gate.DecisionApprove {
		driftRes, err := s.targetResolver.CheckDrift(ctx, cmd.BUID, gd)
		if err != nil {
			return DecideGateResult{}, err
		}
		if driftRes.Drifted {
			driftReason = driftRes.Reason
		}
	}

	if driftReason != "" {
		if err := gd.MarkExpired(driftReason, s.eventIDGen.New(), now); err != nil {
			return DecideGateResult{}, mapGateDomainError(err)
		}
		lastSeq, err := s.appendGateEvents(ctx, gd, cmd.ExpectedVersion, actor, cmd.CorrelationID, now)
		if err != nil {
			return DecideGateResult{}, err
		}
		out := viewFromGate(gd, lastSeq)
		if err := s.gateRepo.UpsertGate(ctx, out); err != nil {
			return DecideGateResult{}, err
		}
		return DecideGateResult{
			View:        out,
			Drifted:     true,
			DriftReason: driftReason,
		}, nil
	}

	if err := gd.Decide(decideParams); err != nil {
		return DecideGateResult{}, mapGateDomainError(err)
	}

	lastSeq, err := s.appendGateEvents(ctx, gd, cmd.ExpectedVersion, actor, cmd.CorrelationID, now)
	if err != nil {
		return DecideGateResult{}, err
	}
	out := viewFromGate(gd, lastSeq)
	if err := s.gateRepo.UpsertGate(ctx, out); err != nil {
		return DecideGateResult{}, err
	}
	return DecideGateResult{View: out}, nil
}
