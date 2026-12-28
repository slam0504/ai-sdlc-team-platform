package plan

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

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

// PlanHandoffInput carries frozen Plan metadata and node snapshots to a PlanHandoffRenderer.
type PlanHandoffInput struct {
	BUID            string
	PlanID          string
	DelegationID    string
	SnapshotVersion int
	Title           string
	Goal            string
	AppliedNodeIDs  []string
	Nodes           []plandelegation.SpecNodeSnapshot
}

// PlanHandoffPackage represents the rendered Plan-level MCP handoff package without plaintext secrets.
type PlanHandoffPackage struct {
	AgentType       agent.AgentType
	ConfigFileName  string
	ConfigSnippet   string
	CommandTemplate string
	BUID            string
	PlanID          string
	DelegationID    string
	SnapshotVersion int
	Title           string
	Goal            string
	AppliedNodeIDs  []string
	MCPEndpoint     string
	OutputFormat    agent.OutputFormat
	WorkBrief       string
	GeneratedAt     time.Time
}

// PlanHandoffRenderer formats agent-specific Plan MCP configuration, command templates, and work briefs.
type PlanHandoffRenderer interface {
	RenderPlanHandoff(profile agent.Profile, in PlanHandoffInput, mcpEndpoint string, now time.Time) (PlanHandoffPackage, error)
}

// DelegationIneligibleError indicates a Plan delegation request failed eligibility checks (HTTP 422) and carries structured reasons.
type DelegationIneligibleError struct {
	Reasons []domain.EligibilityReason
	Message string
}

func (e *DelegationIneligibleError) Error() string {
	return e.Message
}

// Unwrap bridges DelegationIneligibleError to ddd.RuleViolation for standard 422 mapping.
func (e *DelegationIneligibleError) Unwrap() error {
	return ddd.NewRuleViolation("DELEGATION_INELIGIBLE", e.Message)
}

// EligibilityDetails bundles domain eligibility evaluation with onboarding readiness and existing delegation info.
type EligibilityDetails struct {
	Eligible           bool
	Reasons            []domain.EligibilityReason
	HasAgentProfile    bool
	HasActivePAT       bool
	ExistingDelegation *domain.PlanDelegation
}

// DelegationView pairs a PlanDelegation aggregate with its read-time reconciliation health flag.
type DelegationView struct {
	Delegation   *domain.PlanDelegation
	SyncDegraded bool
}

// DelegationWithHandoff is returned when creating or refreshing a PlanDelegation.
type DelegationWithHandoff struct {
	Delegation *domain.PlanDelegation
	Handoff    PlanHandoffPackage
	Refreshed  bool
}

// OverviewDelegationSummary projects a single per-Plan delegation summary for Workspace Overview.
type OverviewDelegationSummary struct {
	DelegationStatus         string
	DelegationSyncDegraded   bool
	DelegationCompletedNodes int
	DelegationTotalNodes     int
}

// PlanTxLocker acquires a transaction-scoped exclusive lock for a Plan (buID, planID).
// Implementations must acquire a lock bound to the active transaction in ctx (e.g., pg_advisory_xact_lock)
// so it is automatically released on commit or rollback.
type PlanTxLocker func(ctx context.Context, buID, planID string) error

// DelegationServiceConfig configures dependencies for DelegationService.
type DelegationServiceConfig struct {
	TxManager      database.TxManager
	PlanRepo       planstore.Repository
	DelegationRepo plandelegation.Repository
	SnapshotStore  plandelegation.SnapshotStore
	GateReader     plandelegation.GateStatusReader
	DecisionRepo   auditstore.DecisionRepository
	EventStore     auditstore.EventStore
	ProfileStore   portsagent.ProfileStore
	TokenStore     portsagent.TokenStore
	PlanRenderer   PlanHandoffRenderer
	IDGen          idgen.Generator
	MCPEndpoint    string
	Reconciler     plandelegation.Reconciler
	GateRepo       auditstore.GateRepository
}

// DelegationService orchestrates Plan-level personal Coding Agent delegations, spec snapshots, and read-time reconciliation.
type DelegationService struct {
	txManager      database.TxManager
	planRepo       planstore.Repository
	delegationRepo plandelegation.Repository
	snapshotStore  plandelegation.SnapshotStore
	gateReader     plandelegation.GateStatusReader
	decisionRepo   auditstore.DecisionRepository
	eventStore     auditstore.EventStore
	profileStore   portsagent.ProfileStore
	tokenStore     portsagent.TokenStore
	planRenderer   PlanHandoffRenderer
	idGen          idgen.Generator
	mcpEndpoint    string
	reconciler     plandelegation.Reconciler
	gateRepo       auditstore.GateRepository
	lockPlan       PlanTxLocker
	now            func() time.Time
}

// NewDelegationService constructs a DelegationService from DelegationServiceConfig.
func NewDelegationService(cfg DelegationServiceConfig) *DelegationService {
	if cfg.PlanRepo == nil || cfg.DelegationRepo == nil || cfg.SnapshotStore == nil ||
		cfg.GateReader == nil || cfg.DecisionRepo == nil || cfg.EventStore == nil ||
		cfg.ProfileStore == nil || cfg.TokenStore == nil || cfg.PlanRenderer == nil {
		panic("application/plan: NewDelegationService required dependencies must not be nil")
	}
	idGen := cfg.IDGen
	if idGen == nil {
		idGen = idgen.UUIDv4()
	}
	endpoint := strings.TrimSpace(cfg.MCPEndpoint)
	if endpoint == "" {
		endpoint = "http://localhost:8080/mcp"
	}
	return &DelegationService{
		txManager:      cfg.TxManager,
		planRepo:       cfg.PlanRepo,
		delegationRepo: cfg.DelegationRepo,
		snapshotStore:  cfg.SnapshotStore,
		gateReader:     cfg.GateReader,
		decisionRepo:   cfg.DecisionRepo,
		eventStore:     cfg.EventStore,
		profileStore:   cfg.ProfileStore,
		tokenStore:     cfg.TokenStore,
		planRenderer:   cfg.PlanRenderer,
		idGen:          idGen,
		mcpEndpoint:    endpoint,
		reconciler:     cfg.Reconciler,
		gateRepo:       cfg.GateRepo,
		now:            func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithReconciler attaches an optional read-time Reconciler.
func (s *DelegationService) WithReconciler(r plandelegation.Reconciler) *DelegationService {
	s.reconciler = r
	return s
}

// WithGateRepo attaches an optional GateRepository for populating SpecNodeSnapshot gates.
func (s *DelegationService) WithGateRepo(r auditstore.GateRepository) *DelegationService {
	s.gateRepo = r
	return s
}

// WithPlanTxLocker attaches an optional transaction-scoped exclusive lock acquired per Plan
// at the start of CreateOrRefreshDelegation's transaction to serialize against concurrent Plan Reopen.
func (s *DelegationService) WithPlanTxLocker(locker PlanTxLocker) *DelegationService {
	s.lockPlan = locker
	return s
}

// WithNow overrides the clock for deterministic tests.
func (s *DelegationService) WithNow(fn func() time.Time) *DelegationService {
	if fn != nil {
		s.now = func() time.Time { return fn().UTC().Truncate(time.Microsecond) }
	}
	return s
}

// CheckEligibility evaluates whether principal can delegate planID in buID without leaking cross-BU or restricted-group Plans.
func (s *DelegationService) CheckEligibility(ctx context.Context, principal identity.Principal, buID, planID string) (EligibilityDetails, error) {
	if _, err := validateDelegationWritePrincipal(principal, buID); err != nil {
		return EligibilityDetails{}, err
	}
	p, err := s.loadPlanWithAccess(ctx, principal, buID, planID)
	if err != nil {
		return EligibilityDetails{}, err
	}

	now := s.now()
	gateStates, err := s.gateReader.ListAllGateStatesForPlan(ctx, buID, p.ID)
	if err != nil {
		return EligibilityDetails{}, err
	}
	_, hasProfile, err := s.lookupProfile(ctx, principal.UserID)
	if err != nil {
		return EligibilityDetails{}, err
	}
	hasActivePAT, err := s.hasActivePAT(ctx, principal.UserID, now)
	if err != nil {
		return EligibilityDetails{}, err
	}

	elig := domain.EvaluateEligibility(domain.EligibilityInput{
		PlanStatus:      p.Status,
		GateStates:      gateStates,
		Roles:           principal.Roles,
		HasAgentProfile: hasProfile,
		HasActivePAT:    hasActivePAT,
	})

	existing, err := s.findExistingForEligibility(ctx, buID, p.ID, principal.UserID)
	if err != nil {
		return EligibilityDetails{}, err
	}

	reasons := elig.Reasons
	if reasons == nil {
		reasons = []domain.EligibilityReason{}
	}
	return EligibilityDetails{
		Eligible:           elig.Eligible,
		Reasons:            reasons,
		HasAgentProfile:    hasProfile,
		HasActivePAT:       hasActivePAT,
		ExistingDelegation: existing,
	}, nil
}

// CreateOrRefreshDelegation creates a new PlanDelegation (or refreshes a stale delegation's snapshot),
// persists the immutable SpecSnapshot and audit event, and returns a plaintext-PAT-free PlanHandoffPackage.
func (s *DelegationService) CreateOrRefreshDelegation(ctx context.Context, principal identity.Principal, buID, planID string) (DelegationWithHandoff, error) {
	writeRole, err := validateDelegationWritePrincipal(principal, buID)
	if err != nil {
		return DelegationWithHandoff{}, err
	}
	trimmedPlanID := strings.TrimSpace(planID)
	if trimmedPlanID == "" {
		return DelegationWithHandoff{}, errorsx.New(errorsx.CodeInvalidArgument, "plan_id is required")
	}
	if !principal.CanAccessBU(buID) {
		return DelegationWithHandoff{}, errorsx.New(errorsx.CodeNotFound, "plan not found")
	}

	via := principal.Via
	if !via.IsValid() {
		via = identity.ViaWeb
	}
	actor, err := identity.NewActor(principal.UserID, writeRole, via, principal.OwnerUserID)
	if err != nil {
		return DelegationWithHandoff{}, err
	}

	var result DelegationWithHandoff
	err = s.runTx(ctx, func(txCtx context.Context) error {
		if s.lockPlan != nil {
			if err := s.lockPlan(txCtx, buID, trimmedPlanID); err != nil {
				return err
			}
		}
		p, err := s.loadPlanWithAccess(txCtx, principal, buID, trimmedPlanID)
		if err != nil {
			return err
		}

		now := s.now()
		gateStates, err := s.gateReader.ListAllGateStatesForPlan(txCtx, buID, p.ID)
		if err != nil {
			return err
		}
		profile, hasProfile, err := s.lookupProfile(txCtx, principal.UserID)
		if err != nil {
			return err
		}
		hasActivePAT, err := s.hasActivePAT(txCtx, principal.UserID, now)
		if err != nil {
			return err
		}

		elig := domain.EvaluateEligibility(domain.EligibilityInput{
			PlanStatus:      p.Status,
			GateStates:      gateStates,
			Roles:           principal.Roles,
			HasAgentProfile: hasProfile,
			HasActivePAT:    hasActivePAT,
		})
		if !elig.Eligible {
			return &DelegationIneligibleError{
				Reasons: elig.Reasons,
				Message: formatIneligibleMessage(elig.Reasons),
			}
		}

		appliedNodeIDs, specNodes, err := s.resolveAppliedPlanNodes(txCtx, buID, p)
		if err != nil {
			return err
		}
		if len(appliedNodeIDs) == 0 {
			return ddd.NewRuleViolation("APPLIED_NODE_IDS_REQUIRED", "applied plan has no decision nodes to delegate")
		}

		existing, lookupErr := s.delegationRepo.GetActiveByPlanAndOwner(txCtx, buID, p.ID, principal.UserID)
		if lookupErr != nil && !errors.Is(lookupErr, plandelegation.ErrNotFound) {
			return lookupErr
		}

		var (
			delegation *domain.PlanDelegation
			refreshed  bool
		)
		if lookupErr == nil {
			if existing.Status != domain.DelegationStatusStale {
				return errorsx.Wrap(
					errorsx.CodeConflict,
					"an active delegation already exists for this plan and owner",
					plandelegation.ErrDuplicateActiveDelegation,
				)
			}
			prevSnapVer := existing.SnapshotVersion
			expectedVer := existing.Version
			if err := existing.RefreshSnapshot(appliedNodeIDs, now); err != nil {
				return err
			}
			if err := s.delegationRepo.UpdateWithVersion(txCtx, existing, expectedVer); err != nil {
				return txkit.WrapConflict(err)
			}
			if err := s.persistSnapshotAndEvent(txCtx, buID, p, existing, specNodes, domain.EventPlanDelegationRefreshed, now, actor, domain.PlanDelegationRefreshedPayload{
				DelegationID:            existing.ID,
				PlanID:                  p.ID,
				BUID:                    buID,
				OwnerUserID:             principal.UserID,
				PreviousSnapshotVersion: prevSnapVer,
				SnapshotVersion:         existing.SnapshotVersion,
				AppliedNodeIDs:          slices.Clone(existing.AppliedNodeIDs),
				Status:                  existing.Status,
				RefreshedAt:             existing.UpdatedAt,
			}); err != nil {
				return err
			}
			delegation = existing
			refreshed = true
		} else {
			created, err := domain.NewPlanDelegation(domain.NewPlanDelegationParams{
				ID:             "pdel-" + s.idGen.New(),
				PlanID:         p.ID,
				BUID:           buID,
				OwnerUserID:    principal.UserID,
				AppliedNodeIDs: appliedNodeIDs,
				Now:            now,
			})
			if err != nil {
				return err
			}
			if err := s.delegationRepo.Create(txCtx, created); err != nil {
				if errors.Is(err, plandelegation.ErrDuplicateActiveDelegation) {
					return errorsx.Wrap(errorsx.CodeConflict, "an active delegation already exists for this plan and owner", err)
				}
				return err
			}
			if err := s.persistSnapshotAndEvent(txCtx, buID, p, created, specNodes, domain.EventPlanDelegated, now, actor, domain.PlanDelegatedPayload{
				DelegationID:    created.ID,
				PlanID:          p.ID,
				BUID:            buID,
				OwnerUserID:     principal.UserID,
				Status:          created.Status,
				SnapshotVersion: created.SnapshotVersion,
				AppliedNodeIDs:  slices.Clone(created.AppliedNodeIDs),
				DelegatedAt:     created.DelegatedAt,
			}); err != nil {
				return err
			}
			delegation = created
			refreshed = false
		}

		// Render handoff before committing so renderer validation failures roll back the transaction atomically.
		pkg, err := s.planRenderer.RenderPlanHandoff(profile, PlanHandoffInput{
			BUID:            buID,
			PlanID:          p.ID,
			DelegationID:    delegation.ID,
			SnapshotVersion: delegation.SnapshotVersion,
			Title:           p.Title,
			Goal:            p.Goal,
			AppliedNodeIDs:  slices.Clone(delegation.AppliedNodeIDs),
			Nodes:           specNodes,
		}, s.mcpEndpoint, now)
		if err != nil {
			return err
		}

		result = DelegationWithHandoff{
			Delegation: delegation,
			Handoff:    pkg,
			Refreshed:  refreshed,
		}
		return nil
	})
	if err != nil {
		return DelegationWithHandoff{}, err
	}
	return result, nil
}

func (s *DelegationService) persistSnapshotAndEvent(
	txCtx context.Context,
	buID string,
	p *domain.Plan,
	delegation *domain.PlanDelegation,
	specNodes []plandelegation.SpecNodeSnapshot,
	eventType string,
	now time.Time,
	actor identity.Actor,
	eventPayload any,
) error {
	snap := plandelegation.SpecSnapshot{
		PlanID:          p.ID,
		DelegationID:    delegation.ID,
		SnapshotVersion: delegation.SnapshotVersion,
		BUID:            buID,
		Title:           p.Title,
		Goal:            p.Goal,
		AppliedNodeIDs:  slices.Clone(delegation.AppliedNodeIDs),
		Nodes:           specNodes,
		CreatedAt:       now,
	}
	if err := s.snapshotStore.SaveSnapshot(txCtx, snap); err != nil {
		return err
	}
	payload, err := json.Marshal(eventPayload)
	if err != nil {
		return err
	}
	if err := s.eventStoreAppendDelegation(txCtx, buID, delegation.ID, eventType, now, actor, payload); err != nil {
		return txkit.WrapConflict(err)
	}
	return nil
}

// ListDelegations lists the caller's delegations for planID in buID, performing read-time reconciliation on non-terminal entries.
func (s *DelegationService) ListDelegations(ctx context.Context, principal identity.Principal, buID, planID string) ([]DelegationView, error) {
	p, err := s.loadPlanForRead(ctx, principal, buID, planID)
	if err != nil {
		return nil, err
	}
	items, err := s.delegationRepo.ListByPlanAndOwner(ctx, buID, p.ID, principal.UserID)
	if err != nil {
		return nil, err
	}

	out := make([]DelegationView, 0, len(items))
	for _, d := range items {
		reconciled, syncDegraded := s.reconcileForRead(ctx, buID, d)
		out = append(out, DelegationView{
			Delegation:   reconciled,
			SyncDegraded: syncDegraded,
		})
	}
	return out, nil
}

// MarkStaleOnPlanReopen marks all non-terminal delegations for planID as stale and appends PlanDelegationMarkedStale audit events.
// Terminal delegations (delivered/revoked) and already-stale delegations are left untouched.
func (s *DelegationService) MarkStaleOnPlanReopen(ctx context.Context, actor identity.Actor, buID, planID string, now time.Time) error {
	if err := decision.ValidateBUID(buID); err != nil {
		return err
	}
	trimmedPlanID := strings.TrimSpace(planID)
	if trimmedPlanID == "" {
		return errorsx.New(errorsx.CodeInvalidArgument, "plan_id is required")
	}
	ts := now.UTC()
	if ts.IsZero() {
		ts = s.now()
	}

	items, err := s.delegationRepo.ListNonTerminalByPlan(ctx, buID, trimmedPlanID)
	if err != nil {
		return err
	}
	for _, d := range items {
		if d.Status.IsTerminal() || d.Status == domain.DelegationStatusStale {
			continue
		}
		prevStatus := d.Status
		expectedVer := d.Version
		if err := d.MarkStale(ts); err != nil {
			return err
		}
		if err := s.delegationRepo.UpdateWithVersion(ctx, d, expectedVer); err != nil {
			return txkit.WrapConflict(err)
		}
		payload, err := json.Marshal(domain.PlanDelegationMarkedStalePayload{
			DelegationID:   d.ID,
			PlanID:         d.PlanID,
			BUID:           d.BUID,
			OwnerUserID:    d.OwnerUserID,
			PreviousStatus: prevStatus,
			Reason:         "plan_reopened",
			MarkedStaleAt:  d.UpdatedAt,
		})
		if err != nil {
			return err
		}
		if err := s.eventStoreAppendDelegation(ctx, buID, d.ID, domain.EventPlanDelegationMarkedStale, ts, actor, payload); err != nil {
			return txkit.WrapConflict(err)
		}
	}
	return nil
}

func (s *DelegationService) eventStoreAppendDelegation(
	ctx context.Context,
	buID, delegationID, eventType string,
	occurredAt time.Time,
	actor identity.Actor,
	payload []byte,
) error {
	existingEvents, err := s.eventStore.ListAggregateEvents(ctx, domain.AggregateTypePlanDelegation, delegationID)
	if err != nil {
		return err
	}
	var expectedEventVer int64
	for _, ev := range existingEvents {
		if ev.AggregateVersion > expectedEventVer {
			expectedEventVer = ev.AggregateVersion
		}
	}
	_, err = s.eventStore.Append(ctx, auditstore.AppendInput{
		EventID:         s.idGen.New(),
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

// GetOverviewDelegationSummary projects one delegation summary per Plan in buID for the current user:
// latest non-terminal delegation first, else latest delivered terminal delegation, else none.
func (s *DelegationService) GetOverviewDelegationSummary(ctx context.Context, principal identity.Principal, buID string) (map[string]OverviewDelegationSummary, error) {
	if err := validateDelegationReadPrincipal(principal, buID); err != nil {
		return nil, err
	}
	if !principal.CanAccessBU(buID) {
		return nil, errorsx.New(errorsx.CodeNotFound, "business unit not found")
	}

	items, err := s.delegationRepo.ListByBUAndOwner(ctx, buID, principal.UserID)
	if err != nil {
		return nil, err
	}

	byPlan := make(map[string][]*domain.PlanDelegation)
	for _, d := range items {
		byPlan[d.PlanID] = append(byPlan[d.PlanID], d)
	}

	out := make(map[string]OverviewDelegationSummary, len(byPlan))
	for planID, list := range byPlan {
		chosen := pickOverviewDelegation(list)
		if chosen == nil {
			continue
		}
		reconciled, syncDegraded := s.reconcileForRead(ctx, buID, chosen)
		out[planID] = OverviewDelegationSummary{
			DelegationStatus:         string(reconciled.Status),
			DelegationSyncDegraded:   syncDegraded,
			DelegationCompletedNodes: len(reconciled.CompletedNodeIDs),
			DelegationTotalNodes:     len(reconciled.AppliedNodeIDs),
		}
	}
	return out, nil
}

func (s *DelegationService) reconcileForRead(ctx context.Context, buID string, d *domain.PlanDelegation) (*domain.PlanDelegation, bool) {
	if d == nil {
		return nil, false
	}
	syncDegraded := strings.TrimSpace(d.SyncError) != ""
	if d.Status.IsTerminal() || s.reconciler == nil {
		return d, syncDegraded
	}
	if err := s.reconciler.ReconcileDelegation(ctx, d); err != nil {
		return d, true
	}
	if fresh, getErr := s.delegationRepo.GetByID(ctx, buID, d.ID); getErr == nil && fresh.Version > d.Version {
		d = fresh
	}
	return d, strings.TrimSpace(d.SyncError) != ""
}

func pickOverviewDelegation(list []*domain.PlanDelegation) *domain.PlanDelegation {
	var bestNonTerminal, bestDelivered *domain.PlanDelegation
	for _, d := range list {
		if d == nil {
			continue
		}
		if !d.Status.IsTerminal() {
			if bestNonTerminal == nil || isDelegationNewer(d, bestNonTerminal) {
				bestNonTerminal = d
			}
			continue
		}
		if d.Status == domain.DelegationStatusDelivered {
			if bestDelivered == nil || isDelegationNewer(d, bestDelivered) {
				bestDelivered = d
			}
		}
	}
	if bestNonTerminal != nil {
		return bestNonTerminal
	}
	return bestDelivered
}

func isDelegationNewer(cand, cur *domain.PlanDelegation) bool {
	if !cand.UpdatedAt.Equal(cur.UpdatedAt) {
		return cand.UpdatedAt.After(cur.UpdatedAt)
	}
	if !cand.DelegatedAt.Equal(cur.DelegatedAt) {
		return cand.DelegatedAt.After(cur.DelegatedAt)
	}
	return cand.ID > cur.ID
}

func (s *DelegationService) loadPlanForRead(ctx context.Context, principal identity.Principal, buID, planID string) (*domain.Plan, error) {
	if err := validateDelegationReadPrincipal(principal, buID); err != nil {
		return nil, err
	}
	return s.loadPlanWithAccess(ctx, principal, buID, planID)
}

func (s *DelegationService) loadPlanWithAccess(ctx context.Context, principal identity.Principal, buID, planID string) (*domain.Plan, error) {
	trimmedPlanID := strings.TrimSpace(planID)
	if trimmedPlanID == "" {
		return nil, errorsx.New(errorsx.CodeInvalidArgument, "plan_id is required")
	}
	if !principal.CanAccessBU(buID) {
		return nil, errorsx.New(errorsx.CodeNotFound, "plan not found")
	}
	p, err := s.planRepo.GetByID(ctx, buID, trimmedPlanID)
	if err != nil {
		if errors.Is(err, planstore.ErrNotFound) {
			return nil, errorsx.New(errorsx.CodeNotFound, "plan not found")
		}
		return nil, err
	}
	if err := p.CheckGroupAccess(principal.Groups); err != nil {
		return nil, errorsx.New(errorsx.CodeNotFound, "plan not found")
	}
	return p, nil
}

func (s *DelegationService) lookupProfile(ctx context.Context, userID string) (agent.Profile, bool, error) {
	prof, err := s.profileStore.Get(ctx, userID)
	if err != nil {
		if errors.Is(err, portsagent.ErrNotFound) {
			return agent.Profile{}, false, nil
		}
		return agent.Profile{}, false, err
	}
	return prof, true, nil
}

func (s *DelegationService) hasActivePAT(ctx context.Context, ownerUserID string, now time.Time) (bool, error) {
	tokens, err := s.tokenStore.ListByOwner(ctx, ownerUserID)
	if err != nil {
		return false, err
	}
	for _, t := range tokens {
		if t.IsActive(now) {
			return true, nil
		}
	}
	return false, nil
}

func (s *DelegationService) findExistingForEligibility(ctx context.Context, buID, planID, ownerUserID string) (*domain.PlanDelegation, error) {
	active, err := s.delegationRepo.GetActiveByPlanAndOwner(ctx, buID, planID, ownerUserID)
	if err == nil {
		return active, nil
	}
	if !errors.Is(err, plandelegation.ErrNotFound) {
		return nil, err
	}
	all, err := s.delegationRepo.ListByPlanAndOwner(ctx, buID, planID, ownerUserID)
	if err != nil {
		return nil, err
	}
	for _, d := range all {
		if d.Status == domain.DelegationStatusDelivered {
			return d, nil
		}
	}
	return nil, nil
}

func (s *DelegationService) resolveAppliedPlanNodes(ctx context.Context, buID string, p *domain.Plan) ([]string, []plandelegation.SpecNodeSnapshot, error) {
	allNodes, err := s.decisionRepo.ListNodes(ctx, buID)
	if err != nil {
		return nil, nil, err
	}
	targetDraftNodeIDs := make(map[string]bool, len(p.NodeDrafts))
	for _, d := range p.NodeDrafts {
		if tid := strings.TrimSpace(d.TargetNodeID); tid != "" {
			targetDraftNodeIDs[tid] = true
		}
	}

	matchedByID := make(map[string]auditstore.DecisionNodeView)
	for _, n := range allNodes {
		id := string(n.NodeID)
		if nodeWhyRefsMatchPlan(n.WhyRefs, p.ID) || targetDraftNodeIDs[id] {
			matchedByID[id] = n
		}
	}

	appliedIDs := make([]string, 0, len(matchedByID))
	for id := range matchedByID {
		appliedIDs = append(appliedIDs, id)
	}
	sort.Strings(appliedIDs)

	specNodes := make([]plandelegation.SpecNodeSnapshot, 0, len(appliedIDs))
	for _, id := range appliedIDs {
		n := matchedByID[id]
		rules := slices.Clone(n.Rules)
		if rules == nil {
			rules = []string{}
		}
		corners := slices.Clone(n.CornerCases)
		if corners == nil {
			corners = []string{}
		}
		whyRefs := slices.Clone(n.WhyRefs)
		if whyRefs == nil {
			whyRefs = []decision.WhyReference{}
		}
		gates := []agent.GateStatusSummary{}
		if s.gateRepo != nil {
			gvs, gErr := s.gateRepo.ListGatesForTarget(ctx, buID, id)
			if gErr != nil {
				return nil, nil, gErr
			}
			for _, g := range gvs {
				gates = append(gates, agent.GateStatusSummary{
					GateDecisionID: string(g.GateDecisionID),
					GateID:         string(g.GateID),
					State:          string(g.State),
				})
			}
		}
		specNodes = append(specNodes, plandelegation.SpecNodeSnapshot{
			NodeID:         id,
			NodeType:       string(n.NodeType),
			Title:          n.Title,
			Summary:        n.Summary,
			LifecycleState: string(n.LifecycleState),
			Version:        n.AggregateVersion,
			Rules:          rules,
			CornerCases:    corners,
			WhyRefs:        whyRefs,
			Gates:          gates,
		})
	}
	return appliedIDs, specNodes, nil
}

func nodeWhyRefsMatchPlan(refs []decision.WhyReference, planID string) bool {
	for _, wr := range refs {
		st := strings.TrimSpace(wr.SourceType)
		sid := strings.TrimSpace(wr.SourceID)
		if (strings.EqualFold(st, "plan") && (sid == planID || sid == "plan:"+planID)) ||
			st == "plan:"+planID ||
			sid == "plan:"+planID {
			return true
		}
	}
	return false
}

func (s *DelegationService) runTx(ctx context.Context, fn func(context.Context) error) error {
	if s.txManager == nil {
		return fn(ctx)
	}
	return s.txManager.WithinTx(ctx, fn)
}

func validateDelegationReadPrincipal(p identity.Principal, buID string) error {
	if err := decision.ValidateBUID(buID); err != nil {
		return errorsx.New(errorsx.CodeInvalidArgument, err.Error())
	}
	if strings.TrimSpace(p.UserID) == "" {
		return errorsx.New(errorsx.CodeUnauthorized, "authentication required")
	}
	if p.IsAgent || p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return errorsx.New(errorsx.CodeForbidden, "principal cannot access plan delegations")
	}
	if !collab.HasReadableBusinessRole(p.Roles) {
		return errorsx.New(errorsx.CodeForbidden, "principal lacks readable business role")
	}
	return nil
}

func validateDelegationWritePrincipal(p identity.Principal, buID string) (identity.Role, error) {
	if err := validateDelegationReadPrincipal(p, buID); err != nil {
		return "", err
	}
	if p.HasRole(identity.RoleAuditor) || p.OwnerHasRole(identity.RoleAuditor) {
		return "", errorsx.New(errorsx.CodeForbidden, "auditor cannot create or modify plan delegations")
	}
	for _, r := range p.Roles {
		if r.CanApproveBusinessGate() {
			return r, nil
		}
	}
	return "", errorsx.New(errorsx.CodeForbidden, "principal lacks writeable business role")
}

func formatIneligibleMessage(reasons []domain.EligibilityReason) string {
	parts := make([]string, 0, len(reasons))
	for _, r := range reasons {
		parts = append(parts, string(r))
	}
	if len(parts) == 0 {
		return "plan is not eligible for delegation"
	}
	return fmt.Sprintf("plan is not eligible for delegation: %s", strings.Join(parts, ", "))
}
