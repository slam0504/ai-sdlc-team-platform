package plan

import (
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// NewPlanParams defines inputs required to create a new Plan aggregate.
type NewPlanParams struct {
	ID               string
	BUID             string
	Title            string
	Goal             string
	DomainPack       DomainPack
	VisibilityGroup  string
	CallerGroups     []string
	SourceGroups     []string
	CreatedBy        string
	SourceFeedbackID string
	Questions        []Question
	Now              time.Time
}

// RehydratePlanParams defines persisted fields used to rebuild a Plan aggregate.
type RehydratePlanParams struct {
	ID               string
	BUID             string
	Title            string
	Goal             string
	DomainPack       DomainPack
	Status           Status
	Layer            Layer
	VisibilityGroup  string
	SourceGroups     []string
	Version          int
	CreatedBy        string
	UpdatedBy        string
	SourceFeedbackID string
	Questions        []Question
	Answers          []Answer
	NodeDrafts       []NodeDraft
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// RecordAnswerParams defines inputs for recording a human answer to a clarification question.
type RecordAnswerParams struct {
	QuestionID      string
	SelectedOptions []string
	OtherText       string
	AnsweredBy      string
	AnsweredRole    string
	AnsweredAt      time.Time
}

// SkipQuestionParams defines inputs for skipping an optional clarification question.
type SkipQuestionParams struct {
	QuestionID string
	SkippedBy  string
	SkippedAt  time.Time
}

// Plan is the aggregate root for AI-guided three-tier clarification and structured decision drafting.
type Plan struct {
	ID               string
	BUID             string
	Title            string
	Goal             string
	DomainPack       DomainPack
	Status           Status
	Layer            Layer
	VisibilityGroup  string
	SourceGroups     []string
	Version          int
	CreatedBy        string
	UpdatedBy        string
	SourceFeedbackID string
	Questions        []Question
	Answers          []Answer
	NodeDrafts       []NodeDraft
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// NewPlan validates creation invariants (including visibility_group ∈ callerGroups) and builds a Plan.
func NewPlan(params NewPlanParams) (*Plan, error) {
	id := strings.TrimSpace(params.ID)
	if id == "" {
		return nil, ddd.NewRuleViolation("PLAN_ID_REQUIRED", "plan id is required")
	}
	if err := decision.ValidateBUID(params.BUID); err != nil {
		return nil, err
	}
	title := strings.TrimSpace(params.Title)
	if title == "" {
		return nil, ddd.NewRuleViolation("PLAN_TITLE_REQUIRED", "plan title is required")
	}
	domainPack, err := ParseDomainPack(string(params.DomainPack))
	if err != nil {
		return nil, err
	}
	createdBy := strings.TrimSpace(params.CreatedBy)
	if createdBy == "" {
		return nil, ddd.NewRuleViolation("CREATED_BY_REQUIRED", "created_by is required")
	}
	visGroup := params.VisibilityGroup
	if visGroup == "" || strings.TrimSpace(visGroup) != visGroup {
		return nil, ddd.NewRuleViolation("VISIBILITY_GROUP_REQUIRED", "visibility_group is required and must not have surrounding whitespace")
	}

	callerSet := exactGroupSet(params.CallerGroups)
	if !callerSet[visGroup] {
		return nil, ddd.NewRuleViolation("VISIBILITY_GROUP_FORBIDDEN", "visibility_group must belong to caller groups")
	}

	sourceGroups := make([]string, 0, len(params.SourceGroups))
	for _, g := range params.SourceGroups {
		if g == "" || strings.TrimSpace(g) != g {
			return nil, ddd.NewRuleViolation("INVALID_SOURCE_GROUP", "source_group must be non-empty without surrounding whitespace")
		}
		if !callerSet[g] {
			return nil, ddd.NewRuleViolation("SOURCE_GROUP_FORBIDDEN", "initial source_group must belong to caller groups")
		}
		if !slices.Contains(sourceGroups, g) {
			sourceGroups = append(sourceGroups, g)
		}
	}

	questions := make([]Question, 0, len(params.Questions))
	seenQIDs := make(map[string]struct{}, len(params.Questions))
	for _, q := range params.Questions {
		cleanQ, err := normalizeQuestion(q)
		if err != nil {
			return nil, err
		}
		if _, dup := seenQIDs[cleanQ.ID]; dup {
			return nil, ddd.NewRuleViolation("DUPLICATE_QUESTION_ID", "duplicate question id: "+cleanQ.ID)
		}
		seenQIDs[cleanQ.ID] = struct{}{}
		questions = append(questions, cleanQ)
	}

	now := normalizeTime(params.Now)
	return &Plan{
		ID:               id,
		BUID:             params.BUID,
		Title:            title,
		Goal:             strings.TrimSpace(params.Goal),
		DomainPack:       domainPack,
		Status:           StatusClarifying,
		Layer:            LayerBusiness,
		VisibilityGroup:  visGroup,
		SourceGroups:     sourceGroups,
		Version:          1,
		CreatedBy:        createdBy,
		UpdatedBy:        createdBy,
		SourceFeedbackID: strings.TrimSpace(params.SourceFeedbackID),
		Questions:        questions,
		Answers:          []Answer{},
		NodeDrafts:       []NodeDraft{},
		CreatedAt:        now,
		UpdatedAt:        now,
	}, nil
}

// RehydratePlan reconstructs a Plan aggregate from persisted state without triggering mutations.
func RehydratePlan(params RehydratePlanParams) *Plan {
	sourceGroups := slices.Clone(params.SourceGroups)
	if sourceGroups == nil {
		sourceGroups = []string{}
	}
	domainPack := params.DomainPack
	if domainPack == "" {
		domainPack = DomainPackSoftwareSaaS
	}
	questions := cloneQuestions(params.Questions)
	answers := cloneAnswers(params.Answers)
	drafts := cloneNodeDrafts(params.NodeDrafts)
	return &Plan{
		ID:               params.ID,
		BUID:             params.BUID,
		Title:            params.Title,
		Goal:             params.Goal,
		DomainPack:       domainPack,
		Status:           params.Status,
		Layer:            params.Layer,
		VisibilityGroup:  params.VisibilityGroup,
		SourceGroups:     sourceGroups,
		Version:          params.Version,
		CreatedBy:        params.CreatedBy,
		UpdatedBy:        params.UpdatedBy,
		SourceFeedbackID: params.SourceFeedbackID,
		Questions:        questions,
		Answers:          answers,
		NodeDrafts:       drafts,
		CreatedAt:        params.CreatedAt.UTC(),
		UpdatedAt:        params.UpdatedAt.UTC(),
	}
}

// CheckGroupAccess enforces strict subset ACL: visibility_group ∈ permittedGroups AND every source_group ∈ permittedGroups.
func (p *Plan) CheckGroupAccess(permittedGroups []string) error {
	if p.VisibilityGroup == "" || strings.TrimSpace(p.VisibilityGroup) != p.VisibilityGroup {
		return ErrGroupAccessDenied
	}
	permittedSet := exactGroupSet(permittedGroups)
	if !permittedSet[p.VisibilityGroup] {
		return ErrGroupAccessDenied
	}
	for _, sg := range p.SourceGroups {
		if sg == "" || strings.TrimSpace(sg) != sg || !permittedSet[sg] {
			return ErrGroupAccessDenied
		}
	}
	return nil
}

// CanPublishToBU enforces Fail-Closed protection against publishing restricted-group Plans into the BU decision graph.
func (p *Plan) CanPublishToBU(buVisibilityGroup string) error {
	if buVisibilityGroup == "" || strings.TrimSpace(buVisibilityGroup) != buVisibilityGroup {
		return ErrRestrictedGroupPublishForbidden
	}
	if p.VisibilityGroup == "" || p.VisibilityGroup != buVisibilityGroup {
		return ErrRestrictedGroupPublishForbidden
	}
	for _, sg := range p.SourceGroups {
		if sg != buVisibilityGroup {
			return ErrRestrictedGroupPublishForbidden
		}
	}
	return nil
}

// AddSourceGroups deduplicates and accumulates context source groups atomically on the Plan.
func (p *Plan) AddSourceGroups(groups ...string) error {
	if p.Status == StatusApplied || p.Status == StatusArchived {
		return ddd.NewRuleViolation("PLAN_IMMUTABLE", "cannot modify source_groups of applied or archived plan")
	}
	if len(groups) == 0 {
		return nil
	}
	seen := exactGroupSet(p.SourceGroups)
	toAdd := make([]string, 0, len(groups))
	for _, g := range groups {
		if g == "" || strings.TrimSpace(g) != g {
			return ddd.NewRuleViolation("INVALID_SOURCE_GROUP", "source_group must be non-empty without surrounding whitespace")
		}
		if !seen[g] {
			seen[g] = true
			toAdd = append(toAdd, g)
		}
	}
	if len(toAdd) > 0 {
		p.SourceGroups = append(p.SourceGroups, toAdd...)
		p.Version++
	}
	return nil
}

// AddQuestions atomically validates and appends clarification questions for current or future layers.
func (p *Plan) AddQuestions(questions []Question, updatedBy string, now time.Time) error {
	if p.Status != StatusClarifying {
		return ddd.NewRuleViolation("PLAN_NOT_CLARIFYING", "questions can only be added while plan is clarifying")
	}
	currentOrder := p.Layer.Order()
	if currentOrder == 0 {
		return ddd.NewRuleViolation("INVALID_PLAN_LAYER", "unsupported current layer: "+string(p.Layer))
	}
	if len(questions) == 0 {
		return nil
	}
	existing := make(map[string]struct{}, len(p.Questions)+len(questions))
	for _, q := range p.Questions {
		existing[q.ID] = struct{}{}
	}
	normalized := make([]Question, 0, len(questions))
	for _, raw := range questions {
		q, err := normalizeQuestion(raw)
		if err != nil {
			return err
		}
		if q.Layer.Order() < currentOrder {
			return ddd.NewRuleViolation(
				"PAST_LAYER_QUESTION_FORBIDDEN",
				"cannot add question for layer earlier than current layer: "+string(q.Layer),
			)
		}
		if _, dup := existing[q.ID]; dup {
			return ddd.NewRuleViolation("DUPLICATE_QUESTION_ID", "duplicate question id: "+q.ID)
		}
		existing[q.ID] = struct{}{}
		normalized = append(normalized, q)
	}
	p.Questions = append(p.Questions, normalized...)
	if actor := strings.TrimSpace(updatedBy); actor != "" {
		p.UpdatedBy = actor
	}
	p.UpdatedAt = normalizeTime(now)
	p.Version++
	return nil
}

// RecordAnswer validates and records an answer (supporting multi-select, Other, and cross-role handoff),
// updates the question status to answered, reopens ready/applied plans to clarifying at the question's layer,
// and increments Plan Version.
func (p *Plan) RecordAnswer(params RecordAnswerParams) error {
	if p.Status == StatusArchived {
		return ddd.NewRuleViolation("PLAN_ARCHIVED", "answers cannot be recorded on an archived plan")
	}
	if p.Status != StatusClarifying && p.Status != StatusReady && p.Status != StatusApplied {
		return ddd.NewRuleViolation("INVALID_PLAN_STATUS", "unsupported plan status: "+string(p.Status))
	}
	qID := strings.TrimSpace(params.QuestionID)
	if qID == "" {
		return ddd.NewRuleViolation("QUESTION_ID_REQUIRED", "question_id is required")
	}

	qIdx := -1
	for i := range p.Questions {
		if p.Questions[i].ID == qID {
			qIdx = i
			break
		}
	}
	if qIdx == -1 {
		return ddd.NewRuleViolation("QUESTION_NOT_FOUND", "question not found in plan: "+qID)
	}
	if p.Questions[qIdx].Status == QuestionSkipped {
		return ddd.NewRuleViolation("QUESTION_ALREADY_SKIPPED", "skipped question cannot be answered: "+qID)
	}
	ans, err := validateAnswerForQuestion(p.Questions[qIdx], params)
	if err != nil {
		return err
	}

	replaced := false
	for i := range p.Answers {
		if p.Answers[i].QuestionID == qID {
			p.Answers[i] = ans
			replaced = true
			break
		}
	}
	if !replaced {
		p.Answers = append(p.Answers, ans)
	}

	p.Questions[qIdx].Status = QuestionAnswered
	if p.Status == StatusReady || p.Status == StatusApplied {
		p.Status = StatusClarifying
		p.Layer = p.Questions[qIdx].Layer
	}
	p.UpdatedBy = ans.AnsweredBy
	p.UpdatedAt = ans.AnsweredAt
	p.Version++
	return nil
}

// SkipQuestion marks an optional pending question as skipped without altering Plan Status or Layer.
func (p *Plan) SkipQuestion(params SkipQuestionParams) error {
	if p.Status == StatusArchived {
		return ddd.NewRuleViolation("PLAN_ARCHIVED", "questions cannot be skipped on an archived plan")
	}
	if p.Status != StatusClarifying && p.Status != StatusReady && p.Status != StatusApplied {
		return ddd.NewRuleViolation("INVALID_PLAN_STATUS", "unsupported plan status: "+string(p.Status))
	}
	qID := strings.TrimSpace(params.QuestionID)
	if qID == "" {
		return ddd.NewRuleViolation("QUESTION_ID_REQUIRED", "question_id is required")
	}
	skippedBy := strings.TrimSpace(params.SkippedBy)
	if skippedBy == "" {
		return ddd.NewRuleViolation("SKIPPED_BY_REQUIRED", "skipped_by is required")
	}

	qIdx := -1
	for i := range p.Questions {
		if p.Questions[i].ID == qID {
			qIdx = i
			break
		}
	}
	if qIdx == -1 {
		return ddd.NewRuleViolation("QUESTION_NOT_FOUND", "question not found in plan: "+qID)
	}
	q := p.Questions[qIdx]
	if q.Required {
		return ddd.NewRuleViolation("REQUIRED_QUESTION_CANNOT_SKIP", "required question cannot be skipped: "+qID)
	}
	if q.Status == QuestionSkipped {
		return ddd.NewRuleViolation("QUESTION_ALREADY_SKIPPED", "question is already skipped: "+qID)
	}
	if q.Status == QuestionAnswered {
		return ddd.NewRuleViolation("QUESTION_ALREADY_ANSWERED", "answered question cannot be skipped: "+qID)
	}

	p.Questions[qIdx].Status = QuestionSkipped
	p.UpdatedBy = skippedBy
	p.UpdatedAt = normalizeTime(params.SkippedAt)
	p.Version++
	return nil
}

// AdvanceLayer advances the Plan sequentially along business -> product -> technical -> ready.
// Skipping layers or moving backward is disallowed.
func (p *Plan) AdvanceLayer() error {
	return p.AdvanceLayerAt(p.UpdatedBy, time.Now().UTC())
}

// AdvanceLayerAt advances the Plan sequentially along business -> product -> technical -> ready with explicit actor/timestamp.
func (p *Plan) AdvanceLayerAt(updatedBy string, now time.Time) error {
	if p.Status != StatusClarifying {
		return ddd.NewRuleViolation("INVALID_LAYER_TRANSITION", "plan can only advance layers while status is clarifying")
	}
	answersByQID := make(map[string]Answer, len(p.Answers))
	for _, ans := range p.Answers {
		answersByQID[ans.QuestionID] = ans
	}
	for _, q := range p.Questions {
		if q.Layer != p.Layer || !q.Required {
			continue
		}
		if q.Status != QuestionAnswered {
			return ddd.NewRuleViolation("REQUIRED_QUESTIONS_PENDING", "all required questions in current layer must be answered before advancing")
		}
		ans, ok := answersByQID[q.ID]
		if !ok || !isValidAnswerForQuestion(q, ans) {
			return ddd.NewRuleViolation("REQUIRED_QUESTION_ANSWER_MISSING", "required question is marked answered without a valid answer: "+q.ID)
		}
	}

	switch p.Layer {
	case LayerBusiness:
		p.Layer = LayerProduct
	case LayerProduct:
		p.Layer = LayerTechnical
	case LayerTechnical:
		p.Status = StatusReady
	default:
		return ddd.NewRuleViolation("INVALID_LAYER_TRANSITION", "unsupported current layer: "+string(p.Layer))
	}

	if actor := strings.TrimSpace(updatedBy); actor != "" {
		p.UpdatedBy = actor
	}
	p.UpdatedAt = normalizeTime(now)
	p.Version++
	return nil
}

// SetNodeDrafts validates and sets structured NodeDrafts on a clarifying or ready Plan.
func (p *Plan) SetNodeDrafts(drafts []NodeDraft, updatedBy string, now time.Time) error {
	if p.Status == StatusApplied || p.Status == StatusArchived {
		return ddd.NewRuleViolation("PLAN_IMMUTABLE", "cannot modify node drafts on applied or archived plan")
	}
	clean := make([]NodeDraft, 0, len(drafts))
	for _, d := range drafts {
		if err := ValidateNodeDraft(d); err != nil {
			return err
		}
		clean = append(clean, cloneNodeDraft(d))
	}
	p.NodeDrafts = clean
	if actor := strings.TrimSpace(updatedBy); actor != "" {
		p.UpdatedBy = actor
	}
	p.UpdatedAt = normalizeTime(now)
	p.Version++
	return nil
}

// MarkApplied enforces restricted-group publish protection and transitions a ready Plan to applied.
func (p *Plan) MarkApplied(buVisibilityGroup, appliedBy string, now time.Time) error {
	if err := p.CanPublishToBU(buVisibilityGroup); err != nil {
		return err
	}
	if p.Status != StatusReady {
		return ddd.NewRuleViolation("PLAN_NOT_READY", "plan must be in ready status before applying")
	}
	if len(p.NodeDrafts) == 0 {
		return ddd.NewRuleViolation("PLAN_NO_NODE_DRAFTS", "plan must have at least one node draft to apply")
	}
	for _, d := range p.NodeDrafts {
		if err := ValidateNodeDraft(d); err != nil {
			return err
		}
	}
	actor := strings.TrimSpace(appliedBy)
	if actor == "" {
		return ddd.NewRuleViolation("APPLIED_BY_REQUIRED", "applied_by is required")
	}
	p.Status = StatusApplied
	p.UpdatedBy = actor
	p.UpdatedAt = normalizeTime(now)
	p.Version++
	return nil
}

// Archive transitions a non-archived Plan to archived status.
func (p *Plan) Archive(archivedBy string, now time.Time) error {
	if p.Status == StatusArchived {
		return ddd.NewRuleViolation("PLAN_ALREADY_ARCHIVED", "plan is already archived")
	}
	if actor := strings.TrimSpace(archivedBy); actor != "" {
		p.UpdatedBy = actor
	}
	p.Status = StatusArchived
	p.UpdatedAt = normalizeTime(now)
	p.Version++
	return nil
}

// PendingQuestionCount returns the number of unanswered (pending) questions in the Plan.
func (p *Plan) PendingQuestionCount() int {
	count := 0
	for _, q := range p.Questions {
		if q.Status == QuestionPending {
			count++
		}
	}
	return count
}

// SkippedQuestionCount returns the number of skipped questions in the Plan.
func (p *Plan) SkippedQuestionCount() int {
	count := 0
	for _, q := range p.Questions {
		if q.Status == QuestionSkipped {
			count++
		}
	}
	return count
}

func validateAnswerForQuestion(q Question, params RecordAnswerParams) (Answer, error) {
	answeredBy := strings.TrimSpace(params.AnsweredBy)
	if answeredBy == "" {
		return Answer{}, ddd.NewRuleViolation("ANSWERED_BY_REQUIRED", "answered_by is required")
	}
	role, err := identity.ParseRole(params.AnsweredRole)
	if err != nil {
		return Answer{}, err
	}
	if !role.CanApproveBusinessGate() {
		return Answer{}, ddd.NewRuleViolation("ROLE_FORBIDDEN", "role cannot answer plan clarification questions: "+string(role))
	}

	cleanSelected := make([]string, 0, len(params.SelectedOptions))
	for _, rawOpt := range params.SelectedOptions {
		opt := strings.TrimSpace(rawOpt)
		if opt == "" {
			continue
		}
		if !slices.Contains(cleanSelected, opt) {
			cleanSelected = append(cleanSelected, opt)
		}
	}
	otherText := strings.TrimSpace(params.OtherText)

	if len(cleanSelected) == 0 && otherText == "" {
		return Answer{}, ddd.NewRuleViolation("ANSWER_EMPTY", "at least one selected option or other_text is required")
	}
	if !q.AllowMultiSelect && len(cleanSelected) > 1 {
		return Answer{}, ddd.NewRuleViolation("MULTI_SELECT_NOT_ALLOWED", "question does not allow selecting multiple options")
	}
	if !q.AllowOther && otherText != "" {
		return Answer{}, ddd.NewRuleViolation("OTHER_TEXT_NOT_ALLOWED", "question does not allow other_text")
	}
	if len(cleanSelected) > 0 {
		validOptionIDs := make(map[string]bool, len(q.Options))
		for _, opt := range q.Options {
			if id := strings.TrimSpace(opt.ID); id != "" {
				validOptionIDs[id] = true
			}
		}
		for _, sel := range cleanSelected {
			if !validOptionIDs[sel] {
				return Answer{}, ddd.NewRuleViolation("INVALID_OPTION_SELECTED", "selected option is not valid for question: "+sel)
			}
		}
	}

	return Answer{
		QuestionID:      q.ID,
		SelectedOptions: cleanSelected,
		OtherText:       otherText,
		AnsweredBy:      answeredBy,
		AnsweredRole:    string(role),
		AnsweredAt:      normalizeTime(params.AnsweredAt),
	}, nil
}

func isValidAnswerForQuestion(q Question, ans Answer) bool {
	if ans.QuestionID != q.ID {
		return false
	}
	_, err := validateAnswerForQuestion(q, RecordAnswerParams{
		QuestionID:      ans.QuestionID,
		SelectedOptions: ans.SelectedOptions,
		OtherText:       ans.OtherText,
		AnsweredBy:      ans.AnsweredBy,
		AnsweredRole:    ans.AnsweredRole,
		AnsweredAt:      ans.AnsweredAt,
	})
	return err == nil
}

func normalizeQuestion(q Question) (Question, error) {
	id := strings.TrimSpace(q.ID)
	if id == "" {
		return Question{}, ddd.NewRuleViolation("QUESTION_ID_REQUIRED", "question id is required")
	}
	layer, err := ParseLayer(string(q.Layer))
	if err != nil {
		return Question{}, err
	}
	prompt := strings.TrimSpace(q.Prompt)
	if prompt == "" {
		return Question{}, ddd.NewRuleViolation("QUESTION_PROMPT_REQUIRED", "question prompt is required")
	}
	targetRole := strings.TrimSpace(q.TargetRole)
	if targetRole != "" {
		role, err := identity.ParseRole(targetRole)
		if err != nil {
			return Question{}, err
		}
		if !role.CanApproveBusinessGate() {
			return Question{}, ddd.NewRuleViolation("ROLE_FORBIDDEN", "target_role must be a business interview role: "+string(role))
		}
		targetRole = string(role)
	}
	status := q.Status
	if status == "" {
		status = QuestionPending
	}
	if !status.IsValid() {
		return Question{}, ddd.NewRuleViolation("INVALID_QUESTION_STATUS", "unsupported question status: "+string(status))
	}
	if status == QuestionAnswered {
		return Question{}, ddd.NewRuleViolation("INITIAL_QUESTION_ANSWERED_FORBIDDEN", "new questions cannot be initialized with answered status")
	}
	if status == QuestionSkipped {
		return Question{}, ddd.NewRuleViolation("INITIAL_QUESTION_SKIPPED_FORBIDDEN", "new questions cannot be initialized with skipped status")
	}
	opts := make([]Option, 0, len(q.Options))
	for _, o := range q.Options {
		opts = append(opts, Option{
			ID:          strings.TrimSpace(o.ID),
			Label:       strings.TrimSpace(o.Label),
			Description: strings.TrimSpace(o.Description),
		})
	}
	return Question{
		ID:               id,
		Layer:            layer,
		Prompt:           prompt,
		Options:          opts,
		AllowMultiSelect: q.AllowMultiSelect,
		AllowOther:       q.AllowOther,
		TargetRole:       targetRole,
		Required:         q.Required,
		Status:           status,
	}, nil
}

func exactGroupSet(groups []string) map[string]bool {
	set := make(map[string]bool, len(groups))
	for _, g := range groups {
		if g == "" || strings.TrimSpace(g) != g {
			continue
		}
		set[g] = true
	}
	return set
}

func normalizeTime(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC()
	}
	return t.UTC()
}

func cloneQuestions(in []Question) []Question {
	if len(in) == 0 {
		return []Question{}
	}
	out := make([]Question, len(in))
	for i, q := range in {
		q.Options = slices.Clone(q.Options)
		out[i] = q
	}
	return out
}

func cloneAnswers(in []Answer) []Answer {
	if len(in) == 0 {
		return []Answer{}
	}
	out := make([]Answer, len(in))
	for i, a := range in {
		a.SelectedOptions = slices.Clone(a.SelectedOptions)
		a.AnsweredAt = a.AnsweredAt.UTC()
		out[i] = a
	}
	return out
}

func cloneNodeDraft(d NodeDraft) NodeDraft {
	d.ImpactEdges = slices.Clone(d.ImpactEdges)
	if d.ImpactEdges == nil {
		d.ImpactEdges = []DraftEdge{}
	}
	return d
}

func cloneNodeDrafts(in []NodeDraft) []NodeDraft {
	if len(in) == 0 {
		return []NodeDraft{}
	}
	out := make([]NodeDraft, len(in))
	for i, d := range in {
		out[i] = cloneNodeDraft(d)
	}
	return out
}
