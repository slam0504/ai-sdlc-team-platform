package plan

import (
	"context"
	"fmt"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/ports/database"

	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/txkit"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

// ApplyTxRunner runs Plan application inside a single atomic database transaction.
// Any database.TxManager satisfies this interface.
type ApplyTxRunner interface {
	WithinTx(ctx context.Context, fn database.TxFunc) error
}

// NodeApplier abstracts transactional DecisionNode and ImpactEdge mutations inside an active tx.
// *application/decision.Service satisfies this interface directly.
type NodeApplier interface {
	GetNode(ctx context.Context, buID string, nodeID decision.NodeID) (auditstore.DecisionNodeView, error)
	CreateNodeTx(ctx context.Context, cmd appdecision.CreateNodeCommand) (auditstore.DecisionNodeView, error)
	ReviseNodeTx(ctx context.Context, cmd appdecision.ReviseNodeCommand) (auditstore.DecisionNodeView, error)
	ConfirmLowRiskTx(ctx context.Context, cmd appdecision.ConfirmLowRiskCommand) (auditstore.DecisionNodeView, error)
	TransitionLowRiskTx(ctx context.Context, cmd appdecision.TransitionLowRiskCommand) (auditstore.DecisionNodeView, error)
	CreateImpactEdgeTx(ctx context.Context, cmd appdecision.CreateImpactEdgeCommand) (decision.ImpactEdge, error)
}

// GateOpener abstracts transactional high-risk Gate creation inside an active tx.
// *application/gate.Service satisfies this interface directly.
type GateOpener interface {
	OpenGateTx(ctx context.Context, cmd appgate.OpenGateCommand) (auditstore.GateDecisionView, error)
}

// ApplyPlanCommand defines strongly-typed inputs to atomically apply a ready Plan.
type ApplyPlanCommand struct {
	Principal        identity.Principal
	BUID             string
	PlanID           string
	ExpectedVersion  int
	DraftBindings    map[string][]gate.BindingEntry
	DefaultBindings  []gate.BindingEntry
	ConfirmationNote string
	CorrelationID    string
}

// AppliedDraftResult captures the resulting node, Gate target node, and optional high-risk Gate for one NodeDraft.
type AppliedDraftResult struct {
	DraftID          string
	Node             auditstore.DecisionNodeView
	RiskTier         decision.RiskTier
	LowRiskConfirmed bool
	Gate             *auditstore.GateDecisionView
	TargetNodeID     decision.NodeID
}

// ApplyPlanResult captures the complete outcome of an atomic ApplyPlan execution.
type ApplyPlanResult struct {
	Plan         *domain.Plan
	AppliedNodes []AppliedDraftResult
	CreatedEdges []decision.ImpactEdge
	OpenedGates  []auditstore.GateDecisionView
}

// ApplyService orchestrates atomic Plan application: BU & strict Group ACL checks,
// restricted-group publish guard, preview-to-apply target drift check, node/edge writes,
// high-risk Gate opening, and Plan status transition inside a single transaction.
type ApplyService struct {
	txRunner  ApplyTxRunner
	planRepo  planstore.Repository
	snapshots planstore.DecisionSnapshotReader
	nodes     NodeApplier
	gates     GateOpener
	now       func() time.Time
}

// NewApplyService constructs an ApplyService via constructor injection.
func NewApplyService(txRunner ApplyTxRunner, planRepo planstore.Repository, snapshots planstore.DecisionSnapshotReader, nodes NodeApplier, gates GateOpener) *ApplyService {
	if txRunner == nil || planRepo == nil || snapshots == nil || nodes == nil || gates == nil {
		panic("application/plan: NewApplyService dependencies must not be nil")
	}
	return &ApplyService{
		txRunner: txRunner, planRepo: planRepo, snapshots: snapshots, nodes: nodes, gates: gates,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// WithNow overrides the clock for deterministic tests.
func (s *ApplyService) WithNow(fn func() time.Time) *ApplyService {
	if fn != nil {
		s.now = func() time.Time { return fn().UTC().Truncate(time.Microsecond) }
	}
	return s
}

// ApplyPlan atomically applies a ready Plan into the BU decision graph inside a single transaction.
func (s *ApplyService) ApplyPlan(ctx context.Context, cmd ApplyPlanCommand) (ApplyPlanResult, error) {
	if err := validateWritePrincipal(cmd.Principal, cmd.BUID); err != nil {
		return ApplyPlanResult{}, err
	}
	planID := strings.TrimSpace(cmd.PlanID)
	if planID == "" {
		return ApplyPlanResult{}, errorsx.New(errorsx.CodeInvalidArgument, "plan_id is required")
	}
	if cmd.ExpectedVersion < 1 {
		return ApplyPlanResult{}, errorsx.New(errorsx.CodeInvalidArgument, "expected_version (If-Match) must be >= 1")
	}

	buVisGroup, err := s.snapshots.GetBusinessUnitVisibilityGroup(ctx, cmd.BUID)
	if err != nil {
		return ApplyPlanResult{}, mapStoreError(err, "business unit not found")
	}

	writeRole, err := resolveAnsweredRole(cmd.Principal, "")
	if err != nil {
		return ApplyPlanResult{}, err
	}
	via := cmd.Principal.Via
	if !via.IsValid() {
		via = identity.ViaWeb
	}
	writeActor, err := identity.NewActor(cmd.Principal.UserID, writeRole, via, cmd.Principal.OwnerUserID)
	if err != nil {
		return ApplyPlanResult{}, err
	}
	confirmActor := writeActor
	if cmd.Principal.HasRole(identity.RoleSeller) {
		confirmActor, err = identity.NewActor(cmd.Principal.UserID, identity.RoleSeller, via, cmd.Principal.OwnerUserID)
		if err != nil {
			return ApplyPlanResult{}, err
		}
	}

	var result ApplyPlanResult
	err = s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		txRes, txErr := s.applyPlanTx(txCtx, cmd, planID, buVisGroup, writeActor, confirmActor)
		if txErr != nil {
			return txErr
		}
		result = txRes
		return nil
	})
	if err != nil {
		return ApplyPlanResult{}, err
	}
	return result, nil
}

func (s *ApplyService) applyPlanTx(ctx context.Context, cmd ApplyPlanCommand, planID, buVisGroup string, writeActor, confirmActor identity.Actor) (ApplyPlanResult, error) {
	p, err := s.planRepo.GetByID(ctx, cmd.BUID, planID)
	if err != nil {
		return ApplyPlanResult{}, mapStoreError(err, "plan not found")
	}
	if err := p.CheckGroupAccess(cmd.Principal.Groups); err != nil {
		return ApplyPlanResult{}, errorsx.Wrap(errorsx.CodeForbidden, err.Error(), err)
	}
	if err := p.CanPublishToBU(buVisGroup); err != nil {
		return ApplyPlanResult{}, errorsx.Wrap(errorsx.CodeForbidden, err.Error(), err)
	}
	if p.Version != cmd.ExpectedVersion {
		return ApplyPlanResult{}, txkit.WrapConflict(&planstore.VersionConflictError{
			PlanID:          p.ID,
			ExpectedVersion: cmd.ExpectedVersion,
			CurrentVersion:  p.Version,
		})
	}
	if p.Status != domain.StatusReady {
		return ApplyPlanResult{}, ddd.NewRuleViolation("PLAN_NOT_READY", "plan must be in ready status before applying")
	}
	if len(p.NodeDrafts) == 0 {
		return ApplyPlanResult{}, ddd.NewRuleViolation("PLAN_NO_NODE_DRAFTS", "plan must have at least one node draft to apply")
	}
	for _, d := range p.NodeDrafts {
		if err := domain.ValidateNodeDraft(d); err != nil {
			return ApplyPlanResult{}, err
		}
	}

	callerGroupSet := exactGroupMap(cmd.Principal.Groups)
	existingTargets, err := s.validateTargetsAndEndpointsTx(ctx, cmd.BUID, p.NodeDrafts, buVisGroup, callerGroupSet)
	if err != nil {
		return ApplyPlanResult{}, err
	}

	now := s.now()
	confirmNote := strings.TrimSpace(cmd.ConfirmationNote)
	if confirmNote == "" {
		confirmNote = fmt.Sprintf("Confirmed low-risk node via plan %s", p.ID)
	}

	appliedNodes := make([]AppliedDraftResult, 0, len(p.NodeDrafts))
	openedGates := make([]auditstore.GateDecisionView, 0)
	createdEdges := make([]decision.ImpactEdge, 0)
	draftToNodeID := make(map[string]decision.NodeID, len(p.NodeDrafts)*2)

	expectedTargets := make(map[string]auditstore.DecisionNodeView, len(existingTargets))
	for k, v := range existingTargets {
		expectedTargets[k] = v
	}
	for i, d := range p.NodeDrafts {
		draftRes, proposalEdge, err := s.applySingleDraftTx(ctx, cmd, p, i, d, existingTargets, buVisGroup, confirmNote, writeActor, confirmActor, now)
		if err != nil {
			return ApplyPlanResult{}, err
		}
		if tid := strings.TrimSpace(d.TargetNodeID); tid != "" {
			if orig, ok := existingTargets[tid]; ok && draftRes.Node.NodeID == orig.NodeID {
				expectedTargets[tid] = draftRes.Node
			}
		}
		appliedNodes = append(appliedNodes, draftRes)
		if draftRes.Gate != nil {
			openedGates = append(openedGates, *draftRes.Gate)
		}
		if proposalEdge != nil {
			createdEdges = append(createdEdges, *proposalEdge)
		}
		recordDraftNodeMapping(draftToNodeID, p.ID, i, d, draftRes.Node.NodeID)
	}

	draftEdges, err := s.createDraftEdgesTx(ctx, cmd, p, appliedNodes, draftToNodeID, writeActor)
	if err != nil {
		return ApplyPlanResult{}, err
	}
	createdEdges = append(createdEdges, draftEdges...)

	if err := p.MarkApplied(buVisGroup, cmd.Principal.UserID, now); err != nil {
		return ApplyPlanResult{}, err
	}
	if err := s.planRepo.UpdateWithVersion(ctx, p, cmd.ExpectedVersion); err != nil {
		return ApplyPlanResult{}, txkit.WrapConflict(err)
	}
	if err := s.verifyTargetsBeforeCommitTx(ctx, cmd.BUID, p.NodeDrafts, expectedTargets); err != nil {
		return ApplyPlanResult{}, err
	}

	return ApplyPlanResult{Plan: p, AppliedNodes: appliedNodes, CreatedEdges: createdEdges, OpenedGates: openedGates}, nil
}

func (s *ApplyService) verifyTargetsBeforeCommitTx(ctx context.Context, buID string, drafts []domain.NodeDraft, expectedTargets map[string]auditstore.DecisionNodeView) error {
	checked := make(map[string]bool, len(expectedTargets))
	for _, d := range drafts {
		tid := strings.TrimSpace(d.TargetNodeID)
		if tid == "" || checked[tid] {
			continue
		}
		checked[tid] = true
		exp, ok := expectedTargets[tid]
		if !ok {
			continue
		}
		latest, err := s.nodes.GetNode(ctx, buID, exp.NodeID)
		if err != nil {
			return err
		}
		if latest.AggregateVersion != exp.AggregateVersion || latest.ActivePayingCustomers != exp.ActivePayingCustomers {
			return txkit.WrapConflict(&auditstore.ConcurrencyConflictError{
				AggregateID:     string(exp.NodeID),
				ExpectedVersion: exp.AggregateVersion,
				CurrentVersion:  latest.AggregateVersion,
			})
		}
	}
	return nil
}

func (s *ApplyService) validateTargetsAndEndpointsTx(ctx context.Context, buID string, drafts []domain.NodeDraft, buVisGroup string, callerGroupSet map[string]bool) (map[string]auditstore.DecisionNodeView, error) {
	draftIDs := make(map[string]bool, len(drafts))
	for _, d := range drafts {
		if id := strings.TrimSpace(d.ID); id != "" {
			draftIDs[id] = true
		}
	}

	loaded := make(map[string]auditstore.DecisionNodeView, len(drafts))
	loadAndCheck := func(rawID string) (auditstore.DecisionNodeView, error) {
		if v, ok := loaded[rawID]; ok {
			return v, nil
		}
		nid, err := decision.ParseNodeID(rawID)
		if err != nil {
			return auditstore.DecisionNodeView{}, err
		}
		view, err := s.nodes.GetNode(ctx, buID, nid)
		if err != nil {
			return auditstore.DecisionNodeView{}, err
		}
		if err := checkNodeGroupAccess(view, buVisGroup, callerGroupSet); err != nil {
			return auditstore.DecisionNodeView{}, err
		}
		loaded[rawID] = view
		return view, nil
	}

	existingTargets := make(map[string]auditstore.DecisionNodeView)
	for _, d := range drafts {
		if tid := strings.TrimSpace(d.TargetNodeID); tid != "" {
			view, err := loadAndCheck(tid)
			if err != nil {
				return nil, err
			}
			if d.TargetVersion > 0 && view.AggregateVersion != int64(d.TargetVersion) {
				return nil, txkit.WrapConflict(&auditstore.ConcurrencyConflictError{
					AggregateID:     string(view.NodeID),
					ExpectedVersion: int64(d.TargetVersion),
					CurrentVersion:  view.AggregateVersion,
				})
			}
			if d.NodeType != view.NodeType {
				return nil, ddd.NewRuleViolation(
					"TARGET_NODE_TYPE_MISMATCH",
					fmt.Sprintf("draft node_type %q does not match existing target node %s type %q", d.NodeType, view.NodeID, view.NodeType),
				)
			}
			if view.LifecycleState.IsTerminal() {
				return nil, ddd.NewRuleViolation("TERMINAL_STATE_IMMUTABLE", "terminal decision node cannot be modified or dropped")
			}
			existingTargets[tid] = view
		}
		for _, e := range d.ImpactEdges {
			ep := strings.TrimSpace(e.TargetNodeID)
			if !draftIDs[ep] {
				if _, err := loadAndCheck(ep); err != nil {
					return nil, err
				}
			}
		}
	}
	return existingTargets, nil
}

func checkNodeGroupAccess(view auditstore.DecisionNodeView, buVisGroup string, callerGroupSet map[string]bool) error {
	effGroup := strings.TrimSpace(view.VisibilityGroup)
	if effGroup == "" {
		effGroup = buVisGroup
	}
	if effGroup == "" || !callerGroupSet[effGroup] {
		return errorsx.New(
			errorsx.CodeForbidden,
			fmt.Sprintf("node reference %s visibility_group %q is outside caller group ACL", view.NodeID, effGroup),
		)
	}
	if buVisGroup == "" || effGroup != buVisGroup {
		return errorsx.Wrap(
			errorsx.CodeForbidden,
			fmt.Sprintf("node reference %s visibility_group %q cannot be published to BU visibility_group %q", view.NodeID, effGroup, buVisGroup),
			domain.ErrRestrictedGroupPublishForbidden,
		)
	}
	return nil
}

func (s *ApplyService) applySingleDraftTx(
	ctx context.Context, cmd ApplyPlanCommand, p *domain.Plan, idx int, d domain.NodeDraft,
	existingTargets map[string]auditstore.DecisionNodeView, buVisGroup, confirmNote string,
	writeActor, confirmActor identity.Actor, now time.Time,
) (AppliedDraftResult, *decision.ImpactEdge, error) {
	var existing *auditstore.DecisionNodeView
	if tid := strings.TrimSpace(d.TargetNodeID); tid != "" {
		view, ok := existingTargets[tid]
		if !ok {
			return AppliedDraftResult{}, nil, errorsx.New(errorsx.CodeNotFound, "target decision node not found")
		}
		existing = &view
	}

	effectiveNodeType := d.NodeType
	effectivePaying := d.ActivePayingCustomers
	if existing != nil {
		effectiveNodeType = existing.NodeType
		if existing.ActivePayingCustomers > effectivePaying {
			effectivePaying = existing.ActivePayingCustomers
		}
	}

	spec, err := ResolveHighRiskGate(effectiveNodeType, d.Operation, effectivePaying)
	if err != nil {
		return AppliedDraftResult{}, nil, err
	}

	var validatedBindings []gate.BindingEntry
	if spec.RequiresGate {
		rawBindings := resolveDraftBindings(cmd, p.ID, idx, d)
		validatedBindings, err = ValidateGateBindingsForDraft(spec, rawBindings, effectivePaying)
		if err != nil {
			return AppliedDraftResult{}, nil, err
		}
		validatedBindings = WithPlanIDBinding(validatedBindings, p.ID)
	}

	whyRefs := buildDraftWhyRefs(p, d, now)
	nodeView, proposalEdge, lowRiskConfirmed, err := s.mutateDraftNodeTx(
		ctx, cmd, d, existing, effectiveNodeType, effectivePaying, spec, buVisGroup, confirmNote, whyRefs, writeActor, confirmActor, now,
	)
	if err != nil {
		return AppliedDraftResult{}, nil, err
	}

	var openedGate *auditstore.GateDecisionView
	var gateTargetNodeID decision.NodeID
	if spec.RequiresGate {
		gateTarget := nodeView
		// Paying-customer drops create a Proposed node P while binding the Gate to A so drift and SoD check A directly.
		if spec.GateID == gate.GateDropCustomer && existing != nil {
			gateTarget = *existing
		}
		gateTargetNodeID = gateTarget.NodeID
		gv, err := s.gates.OpenGateTx(ctx, appgate.OpenGateCommand{
			BUID:                   cmd.BUID,
			ExpectedVersion:        0,
			GateID:                 string(spec.GateID),
			TargetAggregateType:    decision.AggregateTypeDecisionNode,
			TargetAggregateID:      string(gateTarget.NodeID),
			TargetAggregateVersion: gateTarget.AggregateVersion,
			Bindings:               validatedBindings,
			AuthorUserID:           cmd.Principal.UserID,
			Actor:                  writeActor,
			Principal:              cmd.Principal,
			CorrelationID:          cmd.CorrelationID,
		})
		if err != nil {
			return AppliedDraftResult{}, nil, err
		}
		openedGate = &gv
	}

	riskTier := decision.ComputeRiskTier(effectiveNodeType, effectivePaying)
	if spec.RequiresGate {
		riskTier = decision.RiskHigh
	}
	return AppliedDraftResult{
		DraftID:          d.ID,
		Node:             nodeView,
		RiskTier:         riskTier,
		LowRiskConfirmed: lowRiskConfirmed,
		Gate:             openedGate,
		TargetNodeID:     gateTargetNodeID,
	}, proposalEdge, nil
}

func (s *ApplyService) mutateDraftNodeTx(
	ctx context.Context, cmd ApplyPlanCommand, d domain.NodeDraft, existing *auditstore.DecisionNodeView,
	effectiveNodeType decision.NodeType, effectivePaying int, spec GateMappingSpec,
	buVisGroup, confirmNote string, whyRefs []decision.WhyReference, writeActor, confirmActor identity.Actor, now time.Time,
) (auditstore.DecisionNodeView, *decision.ImpactEdge, bool, error) {
	if d.Operation == domain.OperationDrop {
		if existing == nil {
			return auditstore.DecisionNodeView{}, nil, false, ddd.NewRuleViolation("TARGET_NODE_ID_REQUIRED", "target_node_id is required for drop operation")
		}
		if spec.GateID == gate.GateDropCustomer {
			if existing.ActivePayingCustomers <= 0 {
				return auditstore.DecisionNodeView{}, nil, false, ddd.NewRuleViolation("NO_PAYING_CUSTOMERS_AFFECTED", "drop_paying_customer requires target node with active_paying_customers > 0")
			}
			if !isForbiddenAuthorOfNode(cmd.Principal.UserID, *existing) {
				return auditstore.DecisionNodeView{}, nil, false, ddd.NewRuleViolation(
					"DROP_PAYING_CUSTOMER_PROPOSER_MUST_BE_NODE_OWNER",
					"drop_paying_customer via plan requires caller to be in target node owner/author set so SoD and drift checks bind to the original node",
				)
			}
		}
		if spec.RequiresGate {
			return s.createProposalForExistingTx(ctx, cmd, d, existing, effectiveNodeType, effectivePaying, buVisGroup, whyRefs, writeActor, now)
		}
		dropped, err := s.nodes.TransitionLowRiskTx(ctx, appdecision.TransitionLowRiskCommand{
			BUID: cmd.BUID, NodeID: existing.NodeID, ExpectedVersion: existing.AggregateVersion,
			FromState: existing.LifecycleState, TargetState: decision.StateDropped, Note: confirmNote,
			Actor: writeActor, CorrelationID: cmd.CorrelationID,
		})
		if err != nil {
			return auditstore.DecisionNodeView{}, nil, false, err
		}
		return dropped, nil, true, nil
	}

	if existing != nil && spec.RequiresGate && existing.LifecycleState != decision.StateProposed {
		return s.createProposalForExistingTx(ctx, cmd, d, existing, effectiveNodeType, effectivePaying, buVisGroup, whyRefs, writeActor, now)
	}

	var nodeView auditstore.DecisionNodeView
	var err error
	if existing == nil {
		nodeView, err = s.nodes.CreateNodeTx(ctx, appdecision.CreateNodeCommand{
			BUID:                  cmd.BUID,
			ExpectedVersion:       0,
			NodeType:              string(effectiveNodeType),
			Title:                 d.Title,
			Summary:               d.Summary,
			OwnerUserID:           cmd.Principal.UserID,
			OwnerRole:             string(writeActor.Role),
			ActivePayingCustomers: effectivePaying,
			VisibilityGroup:       buVisGroup,
			WhyRefs:               whyRefs,
			Actor:                 writeActor,
			CorrelationID:         cmd.CorrelationID,
		})
		if err != nil {
			return auditstore.DecisionNodeView{}, nil, false, err
		}
	} else {
		title := d.Title
		summary := d.Summary
		paying := effectivePaying
		nodeView, err = s.nodes.ReviseNodeTx(ctx, appdecision.ReviseNodeCommand{
			BUID:                  cmd.BUID,
			NodeID:                existing.NodeID,
			ExpectedVersion:       existing.AggregateVersion,
			Title:                 &title,
			Summary:               &summary,
			ActivePayingCustomers: &paying,
			WhyRefs:               whyRefs,
			Actor:                 writeActor,
			CorrelationID:         cmd.CorrelationID,
		})
		if err != nil {
			return auditstore.DecisionNodeView{}, nil, false, err
		}
	}

	if !spec.RequiresGate && nodeView.LifecycleState == decision.StateProposed {
		confirmed, err := s.nodes.ConfirmLowRiskTx(ctx, appdecision.ConfirmLowRiskCommand{
			BUID: cmd.BUID, NodeID: nodeView.NodeID, ExpectedVersion: nodeView.AggregateVersion,
			ConfirmationNote: confirmNote, WhyRefs: whyRefs, Actor: confirmActor, CorrelationID: cmd.CorrelationID,
		})
		if err != nil {
			return auditstore.DecisionNodeView{}, nil, false, err
		}
		return confirmed, nil, true, nil
	}
	return nodeView, nil, false, nil
}

func isForbiddenAuthorOfNode(callerUserID string, node auditstore.DecisionNodeView) bool {
	uid := strings.TrimSpace(callerUserID)
	return uid != "" && uid == strings.TrimSpace(node.OwnerUserID)
}

func (s *ApplyService) createProposalForExistingTx(
	ctx context.Context, cmd ApplyPlanCommand, d domain.NodeDraft, existing *auditstore.DecisionNodeView,
	effectiveNodeType decision.NodeType, effectivePaying int, buVisGroup string,
	whyRefs []decision.WhyReference, writeActor identity.Actor, now time.Time,
) (auditstore.DecisionNodeView, *decision.ImpactEdge, bool, error) {
	proposalRefs := append(append([]decision.WhyReference(nil), whyRefs...), decision.WhyReference{
		SourceType: "supersedes",
		SourceID:   string(existing.NodeID),
		Summary:    fmt.Sprintf("Proposed %s for %s v%d", d.Operation, existing.NodeID, existing.AggregateVersion),
		CapturedAt: now,
	})
	proposalNode, err := s.nodes.CreateNodeTx(ctx, appdecision.CreateNodeCommand{
		BUID:                  cmd.BUID,
		ExpectedVersion:       0,
		NodeType:              string(effectiveNodeType),
		Title:                 d.Title,
		Summary:               d.Summary,
		OwnerUserID:           cmd.Principal.UserID,
		OwnerRole:             string(writeActor.Role),
		ActivePayingCustomers: effectivePaying,
		VisibilityGroup:       buVisGroup,
		WhyRefs:               proposalRefs,
		Actor:                 writeActor,
		CorrelationID:         cmd.CorrelationID,
	})
	if err != nil {
		return auditstore.DecisionNodeView{}, nil, false, err
	}
	edge, err := s.nodes.CreateImpactEdgeTx(ctx, appdecision.CreateImpactEdgeCommand{
		BUID:            cmd.BUID,
		ExpectedVersion: 0,
		SourceNodeID:    proposalNode.NodeID,
		TargetNodeID:    existing.NodeID,
		EdgeType:        string(decision.EdgeDependsOn),
		Actor:           writeActor,
		CorrelationID:   cmd.CorrelationID,
	})
	if err != nil {
		return auditstore.DecisionNodeView{}, nil, false, err
	}
	return proposalNode, &edge, false, nil
}

func (s *ApplyService) createDraftEdgesTx(
	ctx context.Context,
	cmd ApplyPlanCommand,
	p *domain.Plan,
	appliedNodes []AppliedDraftResult,
	draftToNodeID map[string]decision.NodeID,
	writeActor identity.Actor,
) ([]decision.ImpactEdge, error) {
	edges := make([]decision.ImpactEdge, 0)
	for i, d := range p.NodeDrafts {
		srcID := appliedNodes[i].Node.NodeID
		for _, e := range d.ImpactEdges {
			rawTarget := strings.TrimSpace(e.TargetNodeID)
			dstID, ok := draftToNodeID[rawTarget]
			if !ok {
				parsed, err := decision.ParseNodeID(rawTarget)
				if err != nil {
					return nil, err
				}
				dstID = parsed
			}
			created, err := s.nodes.CreateImpactEdgeTx(ctx, appdecision.CreateImpactEdgeCommand{
				BUID:            cmd.BUID,
				ExpectedVersion: 0,
				SourceNodeID:    srcID,
				TargetNodeID:    dstID,
				EdgeType:        string(e.EdgeType),
				Actor:           writeActor,
				CorrelationID:   cmd.CorrelationID,
			})
			if err != nil {
				return nil, err
			}
			edges = append(edges, created)
		}
	}
	return edges, nil
}

func resolveDraftBindings(cmd ApplyPlanCommand, planID string, idx int, d domain.NodeDraft) []gate.BindingEntry {
	keys := []string{
		strings.TrimSpace(d.ID),
		strings.TrimSpace(d.TargetNodeID),
		draftNodeIdentifier(planID, idx, d),
	}
	var specific []gate.BindingEntry
	for _, k := range keys {
		if k == "" {
			continue
		}
		if b, ok := cmd.DraftBindings[k]; ok {
			specific = b
			break
		}
	}
	if len(cmd.DefaultBindings) == 0 {
		return specific
	}
	if len(specific) == 0 {
		return cmd.DefaultBindings
	}
	merged := make([]gate.BindingEntry, 0, len(cmd.DefaultBindings)+len(specific))
	overrideKeys := make(map[string]bool, len(specific))
	for _, b := range specific {
		overrideKeys[strings.TrimSpace(b.Key)] = true
	}
	for _, b := range cmd.DefaultBindings {
		if !overrideKeys[strings.TrimSpace(b.Key)] {
			merged = append(merged, b)
		}
	}
	merged = append(merged, specific...)
	return merged
}

func recordDraftNodeMapping(m map[string]decision.NodeID, planID string, idx int, d domain.NodeDraft, nodeID decision.NodeID) {
	if id := strings.TrimSpace(d.ID); id != "" {
		m[id] = nodeID
	}
	tid := strings.TrimSpace(d.TargetNodeID)
	if tid != "" && decision.NodeID(tid) == nodeID {
		m[tid] = nodeID
	}
	if tid == "" || decision.NodeID(tid) == nodeID {
		m[draftNodeIdentifier(planID, idx, d)] = nodeID
	}
}

func buildDraftWhyRefs(p *domain.Plan, d domain.NodeDraft, now time.Time) []decision.WhyReference {
	summary := strings.TrimSpace(d.WhyContext)
	if summary == "" {
		summary = strings.TrimSpace(p.Goal)
	}
	if summary == "" {
		summary = strings.TrimSpace(p.Title)
	}
	return []decision.WhyReference{
		{
			SourceType: "plan",
			SourceID:   p.ID,
			Summary:    summary,
			CapturedAt: now,
		},
	}
}
