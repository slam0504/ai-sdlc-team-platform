package plan

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planai"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planstore"
)

const maxPlanContextChunks = 20

// CreatePlanCommand defines strongly-typed inputs to initiate a three-tier Plan interview.
type CreatePlanCommand struct {
	Principal        identity.Principal
	PlanID           string
	BUID             string
	Title            string
	Goal             string
	DomainPack       string
	VisibilityGroup  string
	SourceGroups     []string
	SourceFeedbackID string
	Questions        []domain.Question
}

// AnswerQuestionCommand defines inputs to record an answer and auto-advance clarification layers.
type AnswerQuestionCommand struct {
	Principal       identity.Principal
	BUID            string
	PlanID          string
	QuestionID      string
	SelectedOptions []string
	OtherText       string
	AnsweredRole    string
	ExpectedVersion int
}

// SkipQuestionCommand defines inputs to skip an optional pending clarification question.
type SkipQuestionCommand struct {
	Principal       identity.Principal
	BUID            string
	PlanID          string
	QuestionID      string
	ExpectedVersion int
}

// AdvancePlanLayerCommand defines inputs to manually advance a clarifying Plan to the next layer.
type AdvancePlanLayerCommand struct {
	Principal       identity.Principal
	BUID            string
	PlanID          string
	ExpectedVersion int
}

// Service orchestrates Plan/Clarify interviews, ACL-filtered AI generation, and ImpactPreview.
type Service struct {
	txManager      database.TxManager
	repo           planstore.Repository
	snapshots      planstore.DecisionSnapshotReader
	index          auditstore.KnowledgeIndex
	registry       planai.Registry
	activeProvider string
	idGen          idgen.Generator
	now            func() time.Time
	onPlanReopen   func(ctx context.Context, actor identity.Actor, buID, planID string, now time.Time) error
	lockPlan       PlanTxLocker
}

// WithPlanReopenHook registers an optional transactional callback invoked when an applied Plan reopens to clarifying.
func (s *Service) WithPlanReopenHook(fn func(ctx context.Context, actor identity.Actor, buID, planID string, now time.Time) error) *Service {
	s.onPlanReopen = fn
	return s
}

// WithPlanTxLocker registers an optional transaction-scoped exclusive lock acquired per Plan
// at the start of AnswerQuestion's transaction to serialize against concurrent Plan delegation.
func (s *Service) WithPlanTxLocker(locker PlanTxLocker) *Service {
	s.lockPlan = locker
	return s
}

// NewService constructs a plan.Service via constructor injection.
func NewService(txManager database.TxManager, repo planstore.Repository, snapshots planstore.DecisionSnapshotReader, index auditstore.KnowledgeIndex, registry planai.Registry, activeProvider string, idGen idgen.Generator) *Service {
	if repo == nil || snapshots == nil || index == nil || registry == nil {
		panic("application/plan: NewService dependencies must not be nil")
	}
	if idGen == nil {
		idGen = idgen.UUIDv4()
	}
	return &Service{
		txManager: txManager, repo: repo, snapshots: snapshots, index: index,
		registry: registry, activeProvider: strings.TrimSpace(activeProvider), idGen: idGen,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// CreatePlan creates a Plan in business layer, searches ACL-permitted context, and generates initial interview questions/drafts.
func (s *Service) CreatePlan(ctx context.Context, cmd CreatePlanCommand) (*domain.Plan, error) {
	if err := validateWritePrincipal(cmd.Principal, cmd.BUID); err != nil {
		return nil, err
	}
	domainPack, err := domain.ParseDomainPack(cmd.DomainPack)
	if err != nil {
		return nil, err
	}
	visGroup := cmd.VisibilityGroup
	if visGroup == "" {
		buVisGroup, err := s.snapshots.GetBusinessUnitVisibilityGroup(ctx, cmd.BUID)
		if err != nil {
			return nil, mapStoreError(err, "business unit not found")
		}
		visGroup = buVisGroup
	}
	chunks, err := s.searchPermittedContext(ctx, cmd.Principal, cmd.BUID, strings.TrimSpace(cmd.Title+" "+cmd.Goal))
	if err != nil {
		return nil, err
	}

	sourceGroups := appendUniqueGroups(slices.Clone(cmd.SourceGroups), chunks)
	planID := strings.TrimSpace(cmd.PlanID)
	if planID == "" {
		planID = "plan-" + s.idGen.New()
	}

	questions := cmd.Questions
	var drafts []domain.NodeDraft
	if len(questions) == 0 {
		aiRes, err := s.generateForPlan(ctx, planai.GenerateRequest{
			PlanID: planID, BUID: cmd.BUID, Title: cmd.Title, Goal: cmd.Goal, DomainPack: domainPack,
			Layer: domain.LayerBusiness, ApprovedContext: chunks, SourceFeedbackID: cmd.SourceFeedbackID,
		})
		if err != nil {
			return nil, err
		}
		questions, drafts = aiRes.Questions, aiRes.NodeDrafts
	}
	if err := ensureLayerQuestions(questions, domain.LayerBusiness); err != nil {
		return nil, err
	}
	if err := s.validateDraftsInBU(ctx, cmd.Principal, cmd.BUID, drafts); err != nil {
		return nil, err
	}

	now := s.now()
	p, err := domain.NewPlan(domain.NewPlanParams{
		ID: planID, BUID: cmd.BUID, Title: cmd.Title, Goal: cmd.Goal, DomainPack: domainPack,
		VisibilityGroup: visGroup, CallerGroups: cmd.Principal.Groups, SourceGroups: sourceGroups,
		CreatedBy: cmd.Principal.UserID, SourceFeedbackID: cmd.SourceFeedbackID, Questions: questions, Now: now,
	})
	if err != nil {
		return nil, err
	}
	if len(drafts) > 0 {
		if err := p.SetNodeDrafts(drafts, cmd.Principal.UserID, now); err != nil {
			return nil, err
		}
	}
	if err := s.runTx(ctx, func(txCtx context.Context) error { return s.repo.Create(txCtx, p) }); err != nil {
		return nil, err
	}
	return p, nil
}

// GetPlan retrieves a Plan after enforcing BU membership and strict Group subset ACL.
func (s *Service) GetPlan(ctx context.Context, principal identity.Principal, buID, planID string) (*domain.Plan, error) {
	if err := validateReadPrincipal(principal, buID); err != nil {
		return nil, err
	}
	p, err := s.repo.GetByID(ctx, buID, strings.TrimSpace(planID))
	if err != nil {
		return nil, mapStoreError(err, "plan not found")
	}
	if err := p.CheckGroupAccess(principal.Groups); err != nil {
		return nil, errorsx.Wrap(errorsx.CodeForbidden, err.Error(), err)
	}
	return p, nil
}

// ListPlans returns all Plans in buID visible to principal under strict Group subset ACL.
func (s *Service) ListPlans(ctx context.Context, principal identity.Principal, buID string) ([]*domain.Plan, error) {
	if err := validateReadPrincipal(principal, buID); err != nil {
		return nil, err
	}
	plans, err := s.repo.ListByBU(ctx, buID)
	if err != nil {
		return nil, err
	}
	out := make([]*domain.Plan, 0, len(plans))
	for _, p := range plans {
		if p.CheckGroupAccess(principal.Groups) == nil {
			out = append(out, p)
		}
	}
	return out, nil
}

// ListPendingQuestions returns unanswered clarification questions visible to principal for To Answer views.
func (s *Service) ListPendingQuestions(ctx context.Context, principal identity.Principal, buID, targetRole string) ([]planstore.PendingQuestionItem, error) {
	if err := validateReadPrincipal(principal, buID); err != nil {
		return nil, err
	}
	filterRole := strings.TrimSpace(targetRole)
	if filterRole != "" {
		if _, err := identity.ParseRole(filterRole); err != nil {
			return nil, err
		}
	}
	items, err := s.repo.ListPendingQuestions(ctx, buID)
	if err != nil {
		return nil, err
	}
	out := make([]planstore.PendingQuestionItem, 0, len(items))
	for _, it := range items {
		if domain.RehydratePlan(domain.RehydratePlanParams{VisibilityGroup: it.VisibilityGroup, SourceGroups: it.SourceGroups}).CheckGroupAccess(principal.Groups) != nil {
			continue
		}
		if filterRole != "" && it.Question.TargetRole != "" && it.Question.TargetRole != filterRole {
			continue
		}
		out = append(out, it)
	}
	return out, nil
}

// AnswerQuestion records a human answer (multi-select, Other, cross-role handoff), reopens ready/applied
// plans for AI draft regeneration without auto-advancing, or auto-advances initial clarifying layers.
func (s *Service) AnswerQuestion(ctx context.Context, cmd AnswerQuestionCommand) (*domain.Plan, error) {
	if err := validateWritePrincipal(cmd.Principal, cmd.BUID); err != nil {
		return nil, err
	}
	answeredRole, err := resolveAnsweredRole(cmd.Principal, cmd.AnsweredRole)
	if err != nil {
		return nil, err
	}

	p, expectedVersion, err := s.loadPlanForWrite(ctx, cmd.Principal, cmd.BUID, cmd.PlanID, cmd.ExpectedVersion)
	if err != nil {
		return nil, err
	}

	wasReopened := p.Status == domain.StatusReady || p.Status == domain.StatusApplied
	wasAppliedReopened := p.Status == domain.StatusApplied
	targetQ, hasTargetQ := findQuestionByID(p.Questions, cmd.QuestionID)

	now := s.now()
	if err := p.RecordAnswer(domain.RecordAnswerParams{
		QuestionID: cmd.QuestionID, SelectedOptions: cmd.SelectedOptions, OtherText: cmd.OtherText,
		AnsweredBy: cmd.Principal.UserID, AnsweredRole: string(answeredRole), AnsweredAt: now,
	}); err != nil {
		return nil, err
	}
	if wasReopened {
		if err := s.regenerateDraftsForReopen(ctx, cmd.Principal, p, now); err != nil {
			return nil, err
		}
	} else if shouldAutoAdvanceOnAnswer(p, targetQ, hasTargetQ) {
		if err := s.advanceAndGenerate(ctx, cmd.Principal, p, now); err != nil {
			return nil, err
		}
	}
	if p.Status == domain.StatusReady && len(p.NodeDrafts) == 0 {
		return nil, errorsx.New(errorsx.CodeUnavailable, "ready plan must contain at least one node draft")
	}
	if err := s.runTx(ctx, func(txCtx context.Context) error {
		if s.lockPlan != nil {
			if err := s.lockPlan(txCtx, cmd.BUID, p.ID); err != nil {
				return err
			}
		}
		if err := s.repo.UpdateWithVersion(txCtx, p, expectedVersion); err != nil {
			return err
		}
		if wasAppliedReopened && s.onPlanReopen != nil {
			via := cmd.Principal.Via
			if !via.IsValid() {
				via = identity.ViaWeb
			}
			actor, err := identity.NewActor(cmd.Principal.UserID, answeredRole, via, cmd.Principal.OwnerUserID)
			if err != nil {
				return err
			}
			if err := s.onPlanReopen(txCtx, actor, cmd.BUID, p.ID, now); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return p, nil
}

// SkipQuestion marks an optional pending clarification question as skipped without altering Plan status or layer.
func (s *Service) SkipQuestion(ctx context.Context, cmd SkipQuestionCommand) (*domain.Plan, error) {
	if err := validateWritePrincipal(cmd.Principal, cmd.BUID); err != nil {
		return nil, err
	}
	p, expectedVersion, err := s.loadPlanForWrite(ctx, cmd.Principal, cmd.BUID, cmd.PlanID, cmd.ExpectedVersion)
	if err != nil {
		return nil, err
	}

	now := s.now()
	if err := p.SkipQuestion(domain.SkipQuestionParams{
		QuestionID: cmd.QuestionID,
		SkippedBy:  cmd.Principal.UserID,
		SkippedAt:  now,
	}); err != nil {
		return nil, err
	}
	if err := s.runTx(ctx, func(txCtx context.Context) error {
		return s.repo.UpdateWithVersion(txCtx, p, expectedVersion)
	}); err != nil {
		return nil, err
	}
	return p, nil
}

// AdvancePlanLayer manually advances a clarifying Plan one layer forward (business -> product -> technical -> ready).
func (s *Service) AdvancePlanLayer(ctx context.Context, cmd AdvancePlanLayerCommand) (*domain.Plan, error) {
	if err := validateWritePrincipal(cmd.Principal, cmd.BUID); err != nil {
		return nil, err
	}
	p, expectedVersion, err := s.loadPlanForWrite(ctx, cmd.Principal, cmd.BUID, cmd.PlanID, cmd.ExpectedVersion)
	if err != nil {
		return nil, err
	}

	now := s.now()
	if err := s.advanceAndGenerate(ctx, cmd.Principal, p, now); err != nil {
		return nil, err
	}
	if p.Status == domain.StatusReady && len(p.NodeDrafts) == 0 {
		return nil, errorsx.New(errorsx.CodeUnavailable, "ready plan must contain at least one node draft")
	}
	if err := s.runTx(ctx, func(txCtx context.Context) error {
		return s.repo.UpdateWithVersion(txCtx, p, expectedVersion)
	}); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *Service) loadPlanForWrite(ctx context.Context, principal identity.Principal, buID, planID string, cmdExpectedVersion int) (*domain.Plan, int, error) {
	p, err := s.repo.GetByID(ctx, buID, strings.TrimSpace(planID))
	if err != nil {
		return nil, 0, mapStoreError(err, "plan not found")
	}
	if err := p.CheckGroupAccess(principal.Groups); err != nil {
		return nil, 0, errorsx.Wrap(errorsx.CodeForbidden, err.Error(), err)
	}
	expectedVersion := p.Version
	if cmdExpectedVersion > 0 && p.Version != cmdExpectedVersion {
		return nil, 0, &planstore.VersionConflictError{
			PlanID: p.ID, ExpectedVersion: cmdExpectedVersion, CurrentVersion: p.Version,
		}
	}
	return p, expectedVersion, nil
}

func (s *Service) advanceAndGenerate(ctx context.Context, principal identity.Principal, p *domain.Plan, now time.Time) error {
	if err := p.AdvanceLayerAt(principal.UserID, now); err != nil {
		return err
	}
	finalizeOnly := p.Status == domain.StatusReady || hasQuestionsInLayer(p, p.Layer)
	aiRes, err := s.generateWithContext(ctx, principal, p, finalizeOnly)
	if err != nil {
		return err
	}
	if !finalizeOnly && p.Status == domain.StatusClarifying {
		nextQuestions := filterNewLayerQuestions(p.Questions, aiRes.Questions, p.Layer)
		if err := ensureLayerQuestions(nextQuestions, p.Layer); err != nil {
			return err
		}
		if err := p.AddQuestions(nextQuestions, principal.UserID, now); err != nil {
			return err
		}
	}
	return s.applyGeneratedDrafts(ctx, principal, p, aiRes.NodeDrafts, now)
}

func (s *Service) regenerateDraftsForReopen(ctx context.Context, principal identity.Principal, p *domain.Plan, now time.Time) error {
	aiRes, err := s.generateWithContext(ctx, principal, p, true)
	if err != nil {
		return err
	}
	if len(aiRes.NodeDrafts) == 0 {
		return errorsx.New(errorsx.CodeUnavailable, "reopened plan must regenerate at least one node draft")
	}
	return s.applyGeneratedDrafts(ctx, principal, p, aiRes.NodeDrafts, now)
}

func (s *Service) generateWithContext(ctx context.Context, principal identity.Principal, p *domain.Plan, finalizeOnly bool) (planai.GenerateResult, error) {
	chunks, err := s.searchPermittedContext(ctx, principal, p.BUID, strings.TrimSpace(p.Title+" "+p.Goal+" "+string(p.Layer)))
	if err != nil {
		return planai.GenerateResult{}, err
	}
	if err := p.AddSourceGroups(appendUniqueGroups(nil, chunks)...); err != nil {
		return planai.GenerateResult{}, err
	}
	return s.generateForPlan(ctx, planai.GenerateRequest{
		PlanID: p.ID, BUID: p.BUID, Title: p.Title, Goal: p.Goal, DomainPack: p.DomainPack, Layer: p.Layer, FinalizeOnly: finalizeOnly,
		ExistingQuestions: p.Questions, ExistingAnswers: p.Answers, ExistingDrafts: p.NodeDrafts,
		ApprovedContext: chunks, SourceFeedbackID: p.SourceFeedbackID,
	})
}

func (s *Service) applyGeneratedDrafts(ctx context.Context, principal identity.Principal, p *domain.Plan, drafts []domain.NodeDraft, now time.Time) error {
	if len(drafts) == 0 {
		return nil
	}
	if err := s.validateDraftsInBU(ctx, principal, p.BUID, drafts); err != nil {
		return err
	}
	return p.SetNodeDrafts(drafts, principal.UserID, now)
}

// PreviewImpact classifies the Plan's NodeDrafts and downstream graph impact as New, Stale, or Unchanged.
func (s *Service) PreviewImpact(ctx context.Context, principal identity.Principal, buID, planID string) (domain.ImpactPreview, error) {
	p, err := s.GetPlan(ctx, principal, buID, planID)
	if err != nil {
		return domain.ImpactPreview{}, err
	}
	buVisGroup, nodes, err := s.loadBUNodes(ctx, buID)
	if err != nil {
		return domain.ImpactPreview{}, err
	}
	edges, err := s.snapshots.ListImpactEdges(ctx, buID)
	if err != nil {
		return domain.ImpactPreview{}, err
	}
	nodesByID, readableNodes, err := validateDraftsAgainstSnapshot(p.NodeDrafts, nodes, buVisGroup, principal.Groups, buID)
	if err != nil {
		return domain.ImpactPreview{}, err
	}
	return buildImpactPreview(p, nodesByID, readableNodes, edges), nil
}

func (s *Service) loadBUNodes(ctx context.Context, buID string) (string, []planstore.DecisionNodeSnapshot, error) {
	buVisGroup, err := s.snapshots.GetBusinessUnitVisibilityGroup(ctx, buID)
	if err != nil {
		return "", nil, mapStoreError(err, "business unit not found")
	}
	nodes, err := s.snapshots.ListDecisionNodes(ctx, buID)
	if err != nil {
		return "", nil, err
	}
	return buVisGroup, nodes, nil
}

func (s *Service) generateForPlan(ctx context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
	consultant, err := s.registry.Resolve(s.activeProvider)
	if err != nil {
		return planai.GenerateResult{}, errorsx.Wrap(errorsx.CodeUnavailable, "planai consultant unavailable", err)
	}
	res, err := consultant.Generate(ctx, req)
	if err != nil {
		return planai.GenerateResult{}, errorsx.Wrap(errorsx.CodeUnavailable, "planai generation failed", err)
	}
	for _, d := range res.NodeDrafts {
		if err := domain.ValidateNodeDraft(d); err != nil {
			return planai.GenerateResult{}, err
		}
	}
	return res, nil
}

func (s *Service) searchPermittedContext(ctx context.Context, principal identity.Principal, buID, query string) ([]collab.KnowledgeChunk, error) {
	scope, err := collab.NewACLScope(principal, []string{buID})
	if err != nil {
		return nil, errorsx.Wrap(errorsx.CodeForbidden, err.Error(), err)
	}
	chunks, err := s.index.SearchPermitted(ctx, scope, query, maxPlanContextChunks)
	if err != nil {
		return nil, errorsx.Wrap(errorsx.CodeInternal, "search permitted knowledge", err)
	}
	for _, ch := range chunks {
		if !collab.ChunkAllowedByScope(ch, scope) {
			return nil, errorsx.New(errorsx.CodeForbidden, "knowledge index returned out-of-scope chunk")
		}
	}
	return chunks, nil
}

func (s *Service) validateDraftsInBU(ctx context.Context, principal identity.Principal, buID string, drafts []domain.NodeDraft) error {
	if len(drafts) == 0 {
		return nil
	}
	buVisGroup, nodes, err := s.loadBUNodes(ctx, buID)
	if err != nil {
		return err
	}
	_, _, err = validateDraftsAgainstSnapshot(drafts, nodes, buVisGroup, principal.Groups, buID)
	return err
}

func validateDraftsAgainstSnapshot(drafts []domain.NodeDraft, nodes []planstore.DecisionNodeSnapshot, buVisGroup string, callerGroups []string, buID string) (map[string]planstore.DecisionNodeSnapshot, map[decision.NodeID]bool, error) {
	nodesByID := make(map[string]planstore.DecisionNodeSnapshot, len(nodes))
	for _, n := range nodes {
		nodesByID[string(n.NodeID)] = n
	}
	draftIDs := make(map[string]bool, len(drafts))
	for _, d := range drafts {
		if id := strings.TrimSpace(d.ID); id != "" {
			draftIDs[id] = true
		}
		if tid := strings.TrimSpace(d.TargetNodeID); tid != "" {
			draftIDs[tid] = true
		}
	}
	readableNodes := buildReadableNodeSet(nodesByID, buVisGroup, callerGroups)
	checkNode := func(nodeID string) error {
		if _, ok := nodesByID[nodeID]; !ok {
			return errorsx.New(errorsx.CodeForbidden, fmt.Sprintf("node reference %q does not belong to BU %s", nodeID, buID))
		}
		if !readableNodes[decision.NodeID(nodeID)] {
			return errorsx.New(errorsx.CodeForbidden, fmt.Sprintf("node reference %q is outside caller group ACL", nodeID))
		}
		return nil
	}
	for _, d := range drafts {
		if err := domain.ValidateNodeDraft(d); err != nil {
			return nil, nil, err
		}
		if tid := strings.TrimSpace(d.TargetNodeID); tid != "" {
			if err := checkNode(tid); err != nil {
				return nil, nil, err
			}
		}
		for _, e := range d.ImpactEdges {
			if ep := strings.TrimSpace(e.TargetNodeID); !draftIDs[ep] {
				if err := checkNode(ep); err != nil {
					return nil, nil, err
				}
			}
		}
	}
	return nodesByID, readableNodes, nil
}

func buildImpactPreview(p *domain.Plan, nodesByID map[string]planstore.DecisionNodeSnapshot, readableNodes map[decision.NodeID]bool, edges []decision.ImpactEdge) domain.ImpactPreview {
	toSnap := func(s planstore.DecisionNodeSnapshot, upstream bool) *domain.ExistingNodeSnapshot {
		return &domain.ExistingNodeSnapshot{
			NodeID: string(s.NodeID), NodeType: s.NodeType, Title: s.Title, Summary: s.Summary,
			LifecycleState: s.LifecycleState, Version: s.Version, ActivePayingCustomers: s.ActivePayingCustomers, UpstreamChanged: upstream,
		}
	}
	staleSeeds, draftedTargets := make([]decision.NodeID, 0), make(map[string]bool, len(p.NodeDrafts))
	for _, d := range p.NodeDrafts {
		if d.TargetNodeID == "" {
			continue
		}
		draftedTargets[d.TargetNodeID] = true
		var existingPtr *domain.ExistingNodeSnapshot
		if snap, ok := nodesByID[d.TargetNodeID]; ok {
			existingPtr = toSnap(snap, false)
		}
		if cls, _ := domain.ClassifyNodeDraft(d, existingPtr); cls == domain.ImpactStale {
			staleSeeds = append(staleSeeds, decision.NodeID(d.TargetNodeID))
		}
	}
	upstreamChanged, propagatedEdges := propagateUpstreamChanges(staleSeeds, edges, readableNodes)
	previewNodes := make([]domain.ImpactPreviewNode, 0, len(p.NodeDrafts)+len(upstreamChanged))
	nodeClassByID := make(map[string]domain.ImpactClassification, len(p.NodeDrafts)+len(upstreamChanged))
	for i, d := range p.NodeDrafts {
		var existingPtr *domain.ExistingNodeSnapshot
		curVer := 0
		if snap, ok := nodesByID[d.TargetNodeID]; d.TargetNodeID != "" && ok {
			curVer, existingPtr = snap.Version, toSnap(snap, upstreamChanged[snap.NodeID])
		}
		cls, reason := domain.ClassifyNodeDraft(d, existingPtr)
		nodeID := draftNodeIdentifier(p.ID, i, d)
		nodeClassByID[nodeID] = cls
		previewNodes = append(previewNodes, domain.ImpactPreviewNode{DraftID: d.ID, NodeID: nodeID, Title: d.Title, NodeType: d.NodeType, Summary: d.Summary, Operation: d.Operation, Classification: cls, Reason: reason, ActivePayingCustomers: d.ActivePayingCustomers, CurrentVersion: curVer})
	}
	appendExistingNode := func(idStr string, cls domain.ImpactClassification, reason string) {
		if _, seen := nodeClassByID[idStr]; seen || !readableNodes[decision.NodeID(idStr)] {
			return
		}
		if snap, ok := nodesByID[idStr]; ok {
			if cls == "" {
				cls, reason = domain.ImpactUnchanged, "referenced by preview edge"
				if snap.LifecycleState == decision.StateStale || snap.LifecycleState == decision.StateLikelyOverturned {
					cls, reason = domain.ImpactStale, "existing node is stale or likely overturned"
				}
			}
			nodeClassByID[idStr] = cls
			previewNodes = append(previewNodes, domain.ImpactPreviewNode{NodeID: idStr, Title: snap.Title, NodeType: snap.NodeType, Summary: snap.Summary, Operation: domain.OperationUpsert, Classification: cls, Reason: reason, ActivePayingCustomers: snap.ActivePayingCustomers, CurrentVersion: snap.Version})
		}
	}
	for downID := range upstreamChanged {
		if !draftedTargets[string(downID)] {
			appendExistingNode(string(downID), domain.ImpactStale, "affected by upstream change")
		}
	}
	previewEdges := collectPreviewEdges(p.ID, p.NodeDrafts, propagatedEdges, nodeClassByID)
	for _, e := range previewEdges {
		appendExistingNode(e.SourceNodeID, "", "")
		appendExistingNode(e.TargetNodeID, "", "")
	}
	return domain.NewImpactPreview(p.ID, p.BUID, previewNodes, previewEdges)
}

func buildReadableNodeSet(nodesByID map[string]planstore.DecisionNodeSnapshot, buVisGroup string, callerGroups []string) map[decision.NodeID]bool {
	groupSet := exactGroupMap(callerGroups)
	readable := make(map[decision.NodeID]bool, len(nodesByID))
	for id, snap := range nodesByID {
		eff := snap.VisibilityGroup
		if eff == "" {
			eff = buVisGroup
		}
		if eff != "" && groupSet[eff] {
			readable[decision.NodeID(id)] = true
		}
	}
	return readable
}

func propagateUpstreamChanges(seeds []decision.NodeID, edges []decision.ImpactEdge, readable map[decision.NodeID]bool) (map[decision.NodeID]bool, []decision.ImpactEdge) {
	if len(seeds) == 0 || len(edges) == 0 {
		return map[decision.NodeID]bool{}, nil
	}
	permitted := make([]decision.ImpactEdge, 0, len(edges))
	for _, e := range edges {
		if e.IsActive && readable[e.SourceNodeID] && readable[e.TargetNodeID] {
			permitted = append(permitted, e)
		}
	}
	visited, queue := make(map[decision.NodeID]bool, len(seeds)), make([]decision.NodeID, 0, len(seeds))
	for _, id := range seeds {
		if !visited[id] {
			visited[id], queue = true, append(queue, id)
		}
	}
	downstream := make(map[decision.NodeID]bool)
	var propagated []decision.ImpactEdge
	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		for _, e := range permitted {
			if sem, ok := e.EdgeType.Semantic(); ok {
				if child, hit := sem.DownstreamNode(e, curr); hit {
					propagated = append(propagated, e)
					if !visited[child] {
						visited[child], downstream[child], queue = true, true, append(queue, child)
					}
				}
			}
		}
	}
	return downstream, propagated
}

func collectPreviewEdges(planID string, drafts []domain.NodeDraft, propagated []decision.ImpactEdge, nodeClassByID map[string]domain.ImpactClassification) []domain.ImpactPreviewEdge {
	type edgeKey struct {
		src, dst string
		typ      decision.EdgeType
	}
	draftIDToNodeID := make(map[string]string, len(drafts))
	for i, d := range drafts {
		if id := strings.TrimSpace(d.ID); id != "" {
			draftIDToNodeID[id] = draftNodeIdentifier(planID, i, d)
		}
	}
	seen, out := make(map[edgeKey]bool), make([]domain.ImpactPreviewEdge, 0, len(drafts)+len(propagated))
	appendEdge := func(src, dst string, typ decision.EdgeType, cls domain.ImpactClassification) {
		if k := (edgeKey{src, dst, typ}); !seen[k] {
			seen[k] = true
			out = append(out, domain.ImpactPreviewEdge{SourceNodeID: src, TargetNodeID: dst, EdgeType: typ, Classification: cls})
		}
	}
	for i, d := range drafts {
		srcID := draftNodeIdentifier(planID, i, d)
		cls := nodeClassByID[srcID]
		if !cls.IsValid() {
			cls = domain.ImpactNew
		}
		for _, e := range d.ImpactEdges {
			dstID := strings.TrimSpace(e.TargetNodeID)
			if resolved, ok := draftIDToNodeID[dstID]; ok {
				dstID = resolved
			}
			appendEdge(srcID, dstID, e.EdgeType, cls)
		}
	}
	for _, e := range propagated {
		appendEdge(string(e.SourceNodeID), string(e.TargetNodeID), e.EdgeType, domain.ImpactStale)
	}
	return out
}

func draftNodeIdentifier(planID string, idx int, d domain.NodeDraft) string {
	if tid := strings.TrimSpace(d.TargetNodeID); tid != "" {
		return tid
	}
	if id := strings.TrimSpace(d.ID); id != "" {
		return id
	}
	return fmt.Sprintf("%s-draft-%d", planID, idx+1)
}

func (s *Service) runTx(ctx context.Context, fn func(context.Context) error) error {
	if s.txManager == nil {
		return fn(ctx)
	}
	return s.txManager.WithinTx(ctx, fn)
}

func validateReadPrincipal(p identity.Principal, buID string) error {
	if err := decision.ValidateBUID(buID); err != nil {
		return err
	}
	if strings.TrimSpace(p.UserID) == "" || p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return errorsx.New(errorsx.CodeForbidden, "principal cannot access business plans")
	}
	if p.IsAgent && strings.TrimSpace(p.OwnerUserID) == "" {
		return errorsx.New(errorsx.CodeForbidden, "agent principal must be bound to owner_user_id")
	}
	if !collab.HasReadableBusinessRole(p.Roles) || !p.CanAccessBU(buID) || len(exactGroupMap(p.Groups)) == 0 {
		return errorsx.New(errorsx.CodeForbidden, "principal lacks readable BU/group scope")
	}
	return nil
}

func validateWritePrincipal(p identity.Principal, buID string) error {
	if err := validateReadPrincipal(p, buID); err != nil {
		return err
	}
	if p.IsAgent {
		return errorsx.New(errorsx.CodeForbidden, "agents cannot mutate plans")
	}
	if _, err := resolveAnsweredRole(p, ""); err != nil {
		return errorsx.New(errorsx.CodeForbidden, "principal lacks writeable business role")
	}
	return nil
}

func resolveAnsweredRole(p identity.Principal, requested string) (identity.Role, error) {
	if strings.TrimSpace(requested) != "" {
		r, err := identity.ParseRole(requested)
		if err != nil {
			return "", err
		}
		if !r.CanApproveBusinessGate() || !p.HasRole(r) {
			return "", errorsx.New(errorsx.CodeForbidden, "principal cannot answer as requested role")
		}
		return r, nil
	}
	for _, r := range p.Roles {
		if r.CanApproveBusinessGate() {
			return r, nil
		}
	}
	return "", errorsx.New(errorsx.CodeForbidden, "principal lacks eligible business role")
}

func findQuestionByID(questions []domain.Question, rawQuestionID string) (domain.Question, bool) {
	qID := strings.TrimSpace(rawQuestionID)
	for _, q := range questions {
		if q.ID == qID {
			return q, true
		}
	}
	return domain.Question{}, false
}

func shouldAutoAdvanceOnAnswer(p *domain.Plan, prevTargetQ domain.Question, hasTargetQ bool) bool {
	return hasTargetQ &&
		prevTargetQ.Required &&
		prevTargetQ.Status == domain.QuestionPending &&
		checkLayerAdvanceReady(p, prevTargetQ.ID)
}

func checkLayerAdvanceReady(p *domain.Plan, questionID string) bool {
	qID, onCurrentLayer := strings.TrimSpace(questionID), false
	for _, q := range p.Questions {
		if q.ID == qID && q.Layer == p.Layer {
			onCurrentLayer = true
		}
		if q.Layer == p.Layer && q.Required && q.Status != domain.QuestionAnswered {
			return false
		}
	}
	return onCurrentLayer
}

func hasQuestionsInLayer(p *domain.Plan, layer domain.Layer) bool {
	for _, q := range p.Questions {
		if q.Layer == layer {
			return true
		}
	}
	return false
}

func filterNewLayerQuestions(existing, generated []domain.Question, minLayer domain.Layer) []domain.Question {
	seen := make(map[string]bool, len(existing))
	for _, q := range existing {
		seen[q.ID] = true
	}
	out := make([]domain.Question, 0, len(generated))
	for _, q := range generated {
		if !seen[q.ID] && q.Layer.Order() >= minLayer.Order() {
			seen[q.ID] = true
			out = append(out, q)
		}
	}
	return out
}

func ensureLayerQuestions(questions []domain.Question, targetLayer domain.Layer) error {
	for _, q := range questions {
		if q.Layer == targetLayer {
			return nil
		}
	}
	return errorsx.New(errorsx.CodeUnavailable, fmt.Sprintf("planai generated no valid question for layer %q", targetLayer))
}

func exactGroupMap(groups []string) map[string]bool {
	m := make(map[string]bool, len(groups))
	for _, g := range groups {
		if g != "" && strings.TrimSpace(g) == g {
			m[g] = true
		}
	}
	return m
}

func appendUniqueGroups(base []string, chunks []collab.KnowledgeChunk) []string {
	for _, ch := range chunks {
		if !slices.Contains(base, ch.VisibilityGroup) {
			base = append(base, ch.VisibilityGroup)
		}
	}
	return base
}

func mapStoreError(err error, notFoundMsg string) error {
	if errors.Is(err, planstore.ErrNotFound) {
		return errorsx.Wrap(errorsx.CodeNotFound, notFoundMsg, err)
	}
	return err
}
