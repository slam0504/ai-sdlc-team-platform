package gate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/directory"
)

// OpenGateCommand defines typed inputs to open a high-risk GateDecision.
type OpenGateCommand struct {
	BUID                   string
	ExpectedVersion        int64
	GateID                 string
	TargetAggregateType    string
	TargetAggregateID      string
	TargetAggregateVersion int64
	Bindings               []gate.BindingEntry
	AuthorUserID           string
	Actor                  identity.Actor
	Principal              identity.Principal
	CorrelationID          string
}

// DecideGateCommand defines typed inputs to approve or reject a GateDecision.
type DecideGateCommand struct {
	BUID            string
	GateDecisionID  gate.GateDecisionID
	ExpectedVersion int64
	Decision        string
	ApproverRole    string
	MFAVerified     bool
	Note            string
	Principal       identity.Principal
	CorrelationID   string
}

// DecideGateResult returns the persisted GateDecisionView and whether target drift or expiry transitioned the gate to expired.
type DecideGateResult struct {
	View        auditstore.GateDecisionView
	Drifted     bool
	DriftReason string
}

// ListGatesQuery filters GateDecisions in a BU.
type ListGatesQuery struct {
	BUID              string
	GateID            string
	State             string
	TargetAggregateID string
}

// IdempotentActionResult captures the business write output to persist in IdempotencyStore.
type IdempotentActionResult struct {
	Status           int
	ResponseBody     json.RawMessage
	AggregateID      string
	ResultingVersion int64
}

// IdempotentReplayResult captures the executed or replayed result from ExecuteIdempotent.
type IdempotentReplayResult struct {
	Status           int
	ResponseBody     json.RawMessage
	ResultingVersion int64
	Replayed         bool
}

// Service orchestrates high-risk GateDecision creation and SoD sign-offs.
type Service struct {
	txManager      database.TxManager
	events         auditstore.EventStore
	gateRepo       auditstore.GateRepository
	decisionRepo   auditstore.DecisionRepository
	directoryStore directory.Store
	matrix         gate.PolicyMatrix
	eventIDGen     idgen.Generator
	entityIDGen    idgen.Generator
	now            func() time.Time
}

// NewService constructs gate.Service via constructor injection.
func NewService(
	txManager database.TxManager,
	events auditstore.EventStore,
	gateRepo auditstore.GateRepository,
	decisionRepo auditstore.DecisionRepository,
	directoryStore directory.Store,
	matrix gate.PolicyMatrix,
	eventIDGen idgen.Generator,
	entityIDGen idgen.Generator,
) *Service {
	if eventIDGen == nil {
		panic("application/gate: NewService eventIDGen must not be nil")
	}
	if entityIDGen == nil {
		entityIDGen = idgen.UUIDv4()
	}
	return &Service{
		txManager:      txManager,
		events:         events,
		gateRepo:       gateRepo,
		decisionRepo:   decisionRepo,
		directoryStore: directoryStore,
		matrix:         matrix,
		eventIDGen:     eventIDGen,
		entityIDGen:    entityIDGen,
		now:            func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithNow overrides the service clock (truncated to microseconds in UTC) for deterministic tests.
func (s *Service) WithNow(fn func() time.Time) *Service {
	if fn != nil {
		s.now = func() time.Time { return fn().UTC().Truncate(time.Microsecond) }
	}
	return s
}

func (s *Service) PolicyMatrix() gate.PolicyMatrix {
	return s.matrix
}

// ExecuteIdempotent runs LockScope -> Get -> fn -> Save inside a single database transaction.
func (s *Service) ExecuteIdempotent(
	ctx context.Context,
	idem auditstore.IdempotencyStore,
	key auditstore.IdempotencyKey,
	requestFingerprint string,
	expiresAt time.Time,
	fn func(txCtx context.Context) (IdempotentActionResult, error),
) (IdempotentReplayResult, error) {
	var result IdempotentReplayResult
	if err := s.txManager.WithinTx(ctx, func(txCtx context.Context) error {
		if idem != nil {
			if err := idem.LockScope(txCtx, key); err != nil {
				return err
			}
			rec, found, err := idem.Get(txCtx, key)
			if err != nil {
				return err
			}
			if found {
				if rec.RequestFingerprint != requestFingerprint {
					return ddd.NewRuleViolation("IDEMPOTENCY_PAYLOAD_MISMATCH", "idempotency key reused with a different request payload")
				}
				result = IdempotentReplayResult{
					Status:           rec.ResponseStatus,
					ResponseBody:     rec.ResponseBody,
					ResultingVersion: rec.ResultingVersion,
					Replayed:         true,
				}
				return nil
			}
		}

		actionRes, err := fn(txCtx)
		if err != nil {
			return err
		}

		if idem != nil {
			if err := idem.Save(txCtx, auditstore.IdempotencyRecord{
				Scope:              key,
				RequestFingerprint: requestFingerprint,
				ResponseStatus:     actionRes.Status,
				ResponseBody:       actionRes.ResponseBody,
				AggregateID:        actionRes.AggregateID,
				ResultingVersion:   actionRes.ResultingVersion,
				ExpiresAt:          expiresAt,
			}); err != nil {
				return err
			}
		}

		result = IdempotentReplayResult{
			Status:           actionRes.Status,
			ResponseBody:     actionRes.ResponseBody,
			ResultingVersion: actionRes.ResultingVersion,
			Replayed:         false,
		}
		return nil
	}); err != nil {
		return IdempotentReplayResult{}, err
	}
	return result, nil
}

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
	if !isCompatibleGateTarget(gateID, targetType) {
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation("INVALID_GATE_TARGET_TYPE", fmt.Sprintf("gate %s cannot target %s", gateID, targetType))
	}

	var authorUserID string
	switch targetType {
	case decision.AggregateTypeDecisionNode:
		if s.decisionRepo == nil {
			return auditstore.GateDecisionView{}, errorsx.New(errorsx.CodeInternal, "decision repository not configured")
		}
		nodeID, err := decision.ParseNodeID(targetID)
		if err != nil {
			return auditstore.GateDecisionView{}, err
		}
		node, err := s.decisionRepo.GetNode(ctx, cmd.BUID, nodeID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return auditstore.GateDecisionView{}, errorsx.Wrap(errorsx.CodeNotFound, "target decision node not found", err)
			}
			return auditstore.GateDecisionView{}, err
		}
		if cmd.TargetAggregateVersion != node.AggregateVersion {
			return auditstore.GateDecisionView{}, wrapConflictError(&auditstore.ConcurrencyConflictError{
				AggregateID:     targetID,
				ExpectedVersion: cmd.TargetAggregateVersion,
				CurrentVersion:  node.AggregateVersion,
			})
		}
		if gateID == gate.GateDropCustomer {
			if node.ActivePayingCustomers <= 0 {
				return auditstore.GateDecisionView{}, ddd.NewRuleViolation("NO_PAYING_CUSTOMERS_AFFECTED", "drop_paying_customer gate requires target node with active_paying_customers > 0")
			}
			if affectedCount, ok := findIntBinding(cmd.Bindings, "affected_paying_customer_count"); ok && (affectedCount <= 0 || affectedCount != node.ActivePayingCustomers) {
				return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
					"INVALID_GATE_BINDING",
					fmt.Sprintf("affected_paying_customer_count must equal target node active_paying_customers (%d)", node.ActivePayingCustomers),
				)
			}
		}
		resolvedAuthor, err := s.resolveDecisionNodeAuthor(ctx, targetID, node)
		if err != nil {
			return auditstore.GateDecisionView{}, err
		}
		authorUserID = resolvedAuthor

	case "role_grant":
		if s.directoryStore == nil {
			return auditstore.GateDecisionView{}, errorsx.New(errorsx.CodeInternal, "directory store not configured")
		}
		targetUser, err := s.directoryStore.LookupByUserID(ctx, targetID)
		if err != nil {
			if errors.Is(err, directory.ErrUserNotFound) {
				return auditstore.GateDecisionView{}, errorsx.Wrap(errorsx.CodeNotFound, "target user not found", err)
			}
			return auditstore.GateDecisionView{}, err
		}
		if cmd.TargetAggregateVersion != targetUser.RevocationEpoch {
			return auditstore.GateDecisionView{}, wrapConflictError(&auditstore.ConcurrencyConflictError{
				AggregateID:     targetID,
				ExpectedVersion: cmd.TargetAggregateVersion,
				CurrentVersion:  targetUser.RevocationEpoch,
			})
		}
		if targetPrincipalID, ok := gate.FindStringBinding(cmd.Bindings, "target_principal_id"); ok && targetPrincipalID != targetID {
			return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
				"INVALID_GATE_BINDING",
				fmt.Sprintf("target_principal_id must equal target_aggregate_id (%s)", targetID),
			)
		}
		if err := CheckRoleGrantOpenScope(cmd.BUID, cmd.Principal, cmd.Bindings); err != nil {
			return auditstore.GateDecisionView{}, err
		}
		authorUserID = effectiveActorUserID(cmd.Actor)
		if authorUserID == "" {
			authorUserID = strings.TrimSpace(cmd.AuthorUserID)
		}

	case "task_run", "erasure_request":
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
			"UNSUPPORTED_TARGET_AGGREGATE_TYPE",
			fmt.Sprintf("target_aggregate_type %q is not supported in stage 1", targetType),
		)

	default:
		return auditstore.GateDecisionView{}, ddd.NewRuleViolation(
			"UNSUPPORTED_TARGET_AGGREGATE_TYPE",
			fmt.Sprintf("target_aggregate_type %q is not supported", targetType),
		)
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
		AuthorUserID:           authorUserID,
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
		return DecideGateResult{}, wrapConflictError(&auditstore.ConcurrencyConflictError{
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
		drifted, reason, err := s.checkGateTargetDrift(ctx, cmd.BUID, gd)
		if err != nil {
			return DecideGateResult{}, err
		}
		if drifted {
			driftReason = reason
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

// CheckRoleGrantOpenScope validates role_grant requested_bu_scopes format, gate BU membership,
// and caller BU coverage for non-platform_admin callers.
func CheckRoleGrantOpenScope(buID string, principal identity.Principal, bindings []gate.BindingEntry) error {
	if strings.TrimSpace(principal.UserID) == "" {
		return errorsx.New(errorsx.CodeForbidden, "authenticated principal is required for role_grant")
	}
	if principal.IsAgent {
		return errorsx.New(errorsx.CodeForbidden, "agents cannot open role_grant gates")
	}
	var rawScopes string
	var hasStringBinding bool
	for _, b := range bindings {
		if b.Key == "requested_bu_scopes" {
			if b.Kind != gate.BindingKindString {
				return nil
			}
			rawScopes = b.StringValue
			hasStringBinding = true
			break
		}
	}
	if !hasStringBinding {
		return nil
	}
	scopes, err := gate.ParseRequestedBUScopes(rawScopes)
	if err != nil {
		return err
	}
	if !slices.Contains(scopes, buID) {
		return ddd.NewRuleViolation("REQUESTED_BU_SCOPES_MUST_INCLUDE_GATE_BU", fmt.Sprintf("requested_bu_scopes must include gate bu_id %q", buID))
	}
	if !principal.HasRole(identity.RolePlatformAdmin) && !gate.CoversAllBUs(principal.BUIDs, scopes) {
		return errorsx.New(errorsx.CodeForbidden, "caller does not cover all requested_bu_scopes")
	}
	return nil
}

// ResolveAndCheckDecideAuth resolves the approver role and enforces BU scope coverage
// when approving role_grant as bu_owner (or without platform_admin role).
func ResolveAndCheckDecideAuth(
	principal identity.Principal,
	requestedRole string,
	gateID gate.GateID,
	requiredRoles []identity.Role,
	decisionStr string,
	bindings map[string]any,
) (identity.Role, error) {
	approverRole, err := resolveApproverRole(principal, requestedRole, gateID, requiredRoles)
	if err != nil {
		return "", err
	}
	if gateID == gate.GateRoleGrant &&
		gate.ApprovalDecision(strings.TrimSpace(decisionStr)) == gate.DecisionApprove &&
		(approverRole == identity.RoleBUOwner || !principal.HasRole(identity.RolePlatformAdmin)) {
		rawScopes, ok := bindings["requested_bu_scopes"].(string)
		if !ok {
			return "", errorsx.New(errorsx.CodeForbidden, "bu_owner does not cover all requested_bu_scopes")
		}
		scopes, err := gate.ParseRequestedBUScopes(rawScopes)
		if err != nil {
			return "", errorsx.New(errorsx.CodeForbidden, "bu_owner does not cover all requested_bu_scopes")
		}
		if !gate.CoversAllBUs(principal.BUIDs, scopes) {
			return "", errorsx.New(errorsx.CodeForbidden, "bu_owner does not cover all requested_bu_scopes")
		}
	}
	return approverRole, nil
}

func resolveApproverRole(p identity.Principal, requested string, gateID gate.GateID, requiredRoles []identity.Role) (identity.Role, error) {
	if gateID != gate.GateRoleGrant && p.HasRole(identity.RolePlatformAdmin) {
		return "", errorsx.New(errorsx.CodeForbidden, "platform_admin cannot decide business gates")
	}
	if strings.TrimSpace(requested) != "" {
		parsed, err := identity.ParseRole(requested)
		if err != nil {
			return "", err
		}
		if !p.HasRole(parsed) {
			return "", errorsx.New(errorsx.CodeForbidden, "principal does not hold role "+string(parsed))
		}
		if parsed == identity.RolePlatformAdmin && gateID != gate.GateRoleGrant {
			return "", errorsx.New(errorsx.CodeForbidden, "platform_admin cannot decide business gates")
		}
		if !slices.Contains(requiredRoles, parsed) {
			return "", errorsx.New(errorsx.CodeForbidden, "role "+string(parsed)+" is not allowed for gate "+string(gateID))
		}
		return parsed, nil
	}

	for _, r := range p.Roles {
		if r == identity.RolePlatformAdmin && gateID != gate.GateRoleGrant {
			continue
		}
		if slices.Contains(requiredRoles, r) {
			return r, nil
		}
	}
	return "", errorsx.New(errorsx.CodeForbidden, "principal holds no eligible role for gate "+string(gateID))
}

func isCompatibleGateTarget(gateID gate.GateID, targetType string) bool {
	switch gateID {
	case gate.Gate1, gate.Gate2, gate.GatePromiseChange, gate.GateDropCustomer:
		return targetType == decision.AggregateTypeDecisionNode
	case gate.GateTCA, gate.Gate3:
		return targetType == "task_run" || targetType == decision.AggregateTypeDecisionNode
	case gate.GateDataErasure:
		return targetType == "erasure_request"
	case gate.GateRoleGrant:
		return targetType == "role_grant"
	default:
		return false
	}
}

func findIntBinding(bindings []gate.BindingEntry, key string) (int, bool) {
	for _, b := range bindings {
		if b.Key == key && b.Kind == gate.BindingKindInt {
			return b.IntValue, true
		}
	}
	return 0, false
}

// ResolveExcludedAuthors collects deduplicated human user IDs that must be excluded from approving
// a Gate due to SoD (original proposer, last modifier within targetVersion, node owner, opener, or role_grant target).
func (s *Service) ResolveExcludedAuthors(
	ctx context.Context,
	buID string,
	targetType string,
	targetID string,
	targetVersion int64,
	storedAuthorID string,
) ([]string, error) {
	var excluded []string
	addAuthor := func(raw string) {
		uid := strings.TrimSpace(raw)
		if uid == "" || slices.Contains(excluded, uid) {
			return
		}
		excluded = append(excluded, uid)
	}

	addAuthor(storedAuthorID)

	switch strings.TrimSpace(targetType) {
	case decision.AggregateTypeDecisionNode:
		if s.events != nil {
			evts, err := s.events.ListAggregateEvents(ctx, decision.AggregateTypeDecisionNode, targetID)
			if err != nil {
				return nil, err
			}
			for _, ev := range evts {
				if ev.AggregateVersion > targetVersion {
					continue
				}
				if ev.EventType == "DecisionNodeProposed" {
					if uid := effectiveActorUserID(ev.Actor); uid != "" {
						addAuthor(uid)
						break
					}
				}
			}
			foundModifier := false
			for i := len(evts) - 1; i >= 0; i-- {
				ev := evts[i]
				if ev.AggregateVersion > targetVersion {
					continue
				}
				if ev.EventType == "DecisionNodeRevised" || ev.EventType == "DecisionNodeProposed" {
					if uid := effectiveActorUserID(ev.Actor); uid != "" {
						addAuthor(uid)
						foundModifier = true
						break
					}
				}
			}
			if !foundModifier {
				for i := len(evts) - 1; i >= 0; i-- {
					ev := evts[i]
					if ev.AggregateVersion > targetVersion {
						continue
					}
					if uid := effectiveActorUserID(ev.Actor); uid != "" {
						addAuthor(uid)
						break
					}
				}
			}
		}
		if s.decisionRepo != nil {
			nodeID, err := decision.ParseNodeID(targetID)
			if err == nil {
				node, err := s.decisionRepo.GetNode(ctx, buID, nodeID)
				if err != nil && !errors.Is(err, auditstore.ErrNotFound) {
					return nil, err
				}
				if err == nil {
					addAuthor(node.OwnerUserID)
				}
			}
		}
	case "role_grant":
		addAuthor(targetID)
	}

	return excluded, nil
}

func (s *Service) checkGateTargetDrift(ctx context.Context, buID string, gd *gate.GateDecision) (bool, string, error) {
	switch gd.TargetAggregateType() {
	case decision.AggregateTypeDecisionNode:
		if s.decisionRepo == nil {
			return false, "", errorsx.New(errorsx.CodeInternal, "decision repository not configured")
		}
		nodeID, err := decision.ParseNodeID(gd.TargetAggregateID())
		if err != nil {
			return false, "", err
		}
		node, err := s.decisionRepo.GetNode(ctx, buID, nodeID)
		if err != nil {
			if errors.Is(err, auditstore.ErrNotFound) {
				return true, "target decision node no longer exists", nil
			}
			return false, "", err
		}
		if node.AggregateVersion != gd.TargetAggregateVersion() {
			return true, fmt.Sprintf("target aggregate version or binding drifted (expected version %d, current %d)", gd.TargetAggregateVersion(), node.AggregateVersion), nil
		}
		if gd.GateID() == gate.GateDropCustomer {
			affectedCount, ok := findIntBinding(gd.Bindings(), "affected_paying_customer_count")
			if node.ActivePayingCustomers <= 0 || !ok || affectedCount <= 0 || affectedCount != node.ActivePayingCustomers {
				return true, fmt.Sprintf("target aggregate version or binding drifted (affected_paying_customer_count=%d, active_paying_customers=%d)", affectedCount, node.ActivePayingCustomers), nil
			}
		}
		return false, "", nil

	case "role_grant":
		if s.directoryStore == nil {
			return false, "", errorsx.New(errorsx.CodeInternal, "directory store not configured")
		}
		targetUser, err := s.directoryStore.LookupByUserID(ctx, gd.TargetAggregateID())
		if err != nil {
			if errors.Is(err, directory.ErrUserNotFound) {
				return true, "target directory user no longer exists", nil
			}
			return false, "", err
		}
		if targetUser.Disabled || targetUser.RevocationEpoch != gd.TargetAggregateVersion() {
			return true, fmt.Sprintf("target aggregate version or binding drifted (expected epoch %d, current %d)", gd.TargetAggregateVersion(), targetUser.RevocationEpoch), nil
		}
		return false, "", nil

	default:
		return true, fmt.Sprintf("unsupported target_aggregate_type %q", gd.TargetAggregateType()), nil
	}
}

func (s *Service) resolveDecisionNodeAuthor(ctx context.Context, targetID string, node auditstore.DecisionNodeView) (string, error) {
	if s.events != nil {
		evts, err := s.events.ListAggregateEvents(ctx, decision.AggregateTypeDecisionNode, targetID)
		if err != nil {
			return "", err
		}
		for i := len(evts) - 1; i >= 0; i-- {
			ev := evts[i]
			if ev.AggregateVersion > node.AggregateVersion {
				continue
			}
			if ev.EventType == "DecisionNodeRevised" || ev.EventType == "DecisionNodeProposed" {
				if uid := effectiveActorUserID(ev.Actor); uid != "" {
					return uid, nil
				}
			}
		}
		for i := len(evts) - 1; i >= 0; i-- {
			ev := evts[i]
			if ev.AggregateVersion > node.AggregateVersion {
				continue
			}
			if uid := effectiveActorUserID(ev.Actor); uid != "" {
				return uid, nil
			}
		}
	}
	return strings.TrimSpace(node.OwnerUserID), nil
}

func effectiveActorUserID(actor identity.Actor) string {
	if actor.Role == identity.RoleAgent {
		return strings.TrimSpace(actor.OwnerUserID)
	}
	return strings.TrimSpace(actor.UserID)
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

func (s *Service) appendGateEvents(
	ctx context.Context,
	gd *gate.GateDecision,
	expectedBaseVersion int64,
	actor identity.Actor,
	correlationID string,
	now time.Time,
) (int64, error) {
	events := gd.DomainEvents()
	var lastSeq int64
	expVer := expectedBaseVersion
	causation := "cmd-" + s.entityIDGen.New()
	if correlationID == "" {
		correlationID = "corr-" + s.entityIDGen.New()
	}

	for _, evt := range events {
		eventID := evt.EventID()
		if eventID == "" {
			eventID = s.eventIDGen.New()
		}
		occurredAt := evt.OccurredAt()
		if occurredAt.IsZero() {
			occurredAt = now
		}
		occurredAt = occurredAt.UTC().Truncate(time.Microsecond)

		payload, err := json.Marshal(evt)
		if err != nil {
			return 0, err
		}
		env, err := s.events.Append(ctx, auditstore.AppendInput{
			EventID:         eventID,
			BUID:            gd.BUID(),
			AggregateType:   gate.AggregateTypeGateDecision,
			AggregateID:     string(gd.ID()),
			ExpectedVersion: expVer,
			EventType:       evt.EventName(),
			SchemaVersion:   1,
			OccurredAt:      occurredAt,
			Actor:           actor,
			CausationID:     causation,
			CorrelationID:   correlationID,
			PIIClass:        "none",
			Payload:         payload,
		})
		if err != nil {
			return 0, wrapConflictError(err)
		}
		lastSeq = env.EventSeq
		expVer = env.AggregateVersion
	}
	gd.ClearEvents()
	return lastSeq, nil
}

func wrapConflictError(err error) error {
	var conflict *auditstore.ConcurrencyConflictError
	if errors.As(err, &conflict) {
		return errorsx.Wrap(errorsx.CodeConflict, "optimistic locking conflict", conflict).
			WithDetail("current_version", conflict.CurrentVersion).
			WithDetail("expected_version", conflict.ExpectedVersion).
			WithDetail("aggregate_id", conflict.AggregateID)
	}
	return err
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
		switch v := raw[k].(type) {
		case string:
			out = append(out, gate.BindingEntry{Key: k, Kind: gate.BindingKindString, StringValue: v})
		case int:
			out = append(out, gate.BindingEntry{Key: k, Kind: gate.BindingKindInt, IntValue: v})
		case int64:
			out = append(out, gate.BindingEntry{Key: k, Kind: gate.BindingKindInt, IntValue: int(v)})
		case float64:
			out = append(out, gate.BindingEntry{Key: k, Kind: gate.BindingKindInt, IntValue: int(v)})
		case json.Number:
			n, err := v.Int64()
			if err != nil {
				return nil, fmt.Errorf("invalid integer binding %q: %w", k, err)
			}
			out = append(out, gate.BindingEntry{Key: k, Kind: gate.BindingKindInt, IntValue: int(n)})
		default:
			return nil, fmt.Errorf("unsupported binding value type for %q", k)
		}
	}
	return out, nil
}
