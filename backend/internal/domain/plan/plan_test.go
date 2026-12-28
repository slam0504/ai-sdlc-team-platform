package plan_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
)

func assertRuleViolation(t *testing.T, err error, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected RuleViolation %q, got nil", wantCode)
	}
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) {
		t.Fatalf("expected *ddd.RuleViolation, got %T (%v)", err, err)
	}
	if rv.Code != wantCode {
		t.Fatalf("RuleViolation.Code = %q, want %q (msg=%s)", rv.Code, wantCode, rv.Message)
	}
}

func baseQuestions() []plan.Question {
	return []plan.Question{
		{
			ID:               "q-biz-1",
			Layer:            plan.LayerBusiness,
			Prompt:           "Which customer segments are impacted?",
			Options:          []plan.Option{{ID: "smb", Label: "SMB"}, {ID: "ent", Label: "Enterprise"}},
			AllowMultiSelect: true,
			AllowOther:       true,
			TargetRole:       "seller",
			Required:         true,
			Status:           plan.QuestionPending,
		},
		{
			ID:               "q-prod-1",
			Layer:            plan.LayerProduct,
			Prompt:           "Select rollout strategy",
			Options:          []plan.Option{{ID: "opt-in", Label: "Opt-in"}, {ID: "ga", Label: "GA"}},
			AllowMultiSelect: false,
			AllowOther:       false,
			TargetRole:       "bu_owner",
			Required:         true,
			Status:           plan.QuestionPending,
		},
		{
			ID:               "q-tech-1",
			Layer:            plan.LayerTechnical,
			Prompt:           "Select technical components",
			Options:          []plan.Option{{ID: "api", Label: "API"}, {ID: "db", Label: "Database"}},
			AllowMultiSelect: true,
			AllowOther:       true,
			TargetRole:       "builder",
			Required:         true,
			Status:           plan.QuestionPending,
		},
	}
}

func TestNewPlan_VisibilityGroupValidation(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

	p, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-001",
		BUID:            "bu-alpha",
		Title:           "Enterprise SLA Refresh",
		Goal:            "Clarify Q1 promise & API changes",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core", "grp-exec"},
		CreatedBy:       "usr-seller-1",
		Questions:       baseQuestions(),
		Now:             now,
	})
	if err != nil {
		t.Fatalf("NewPlan unexpected error: %v", err)
	}
	if p.Status != plan.StatusClarifying || p.Layer != plan.LayerBusiness || p.Version != 1 {
		t.Fatalf("unexpected initial plan state: status=%s layer=%s ver=%d", p.Status, p.Layer, p.Version)
	}
	if p.PendingQuestionCount() != 3 {
		t.Fatalf("PendingQuestionCount = %d, want 3", p.PendingQuestionCount())
	}

	// Empty visibility_group fails
	_, err = plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-bad-vis",
		BUID:            "bu-alpha",
		Title:           "Bad",
		VisibilityGroup: "",
		CallerGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller-1",
		Now:             now,
	})
	assertRuleViolation(t, err, "VISIBILITY_GROUP_REQUIRED")

	// visibility_group not in callerGroups fails
	_, err = plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-unauth-vis",
		BUID:            "bu-alpha",
		Title:           "Bad",
		VisibilityGroup: "grp-exec",
		CallerGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller-1",
		Now:             now,
	})
	assertRuleViolation(t, err, "VISIBILITY_GROUP_FORBIDDEN")

	// Whitespace-padded callerGroups must not match untrimmed visibility_group
	_, err = plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-padded-caller",
		BUID:            "bu-alpha",
		Title:           "Bad",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{" grp-alpha-core "},
		CreatedBy:       "usr-seller-1",
		Now:             now,
	})
	assertRuleViolation(t, err, "VISIBILITY_GROUP_FORBIDDEN")
}

func TestPlan_GroupSubsetACLAndRestrictedPublish(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

	p, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-acl-1",
		BUID:            "bu-alpha",
		Title:           "Mixed Context Plan",
		VisibilityGroup: "grp-a",
		CallerGroups:    []string{"grp-a", "grp-b"},
		CreatedBy:       "usr-seller-1",
		Now:             now,
	})
	if err != nil {
		t.Fatalf("NewPlan: %v", err)
	}

	// Accumulate source_groups with deduplication: {grp-a, grp-b}
	if err := p.AddSourceGroups("grp-a", "grp-b", "grp-a"); err != nil {
		t.Fatalf("AddSourceGroups: %v", err)
	}
	if !slices.Equal(p.SourceGroups, []string{"grp-a", "grp-b"}) {
		t.Fatalf("SourceGroups = %v, want [grp-a grp-b]", p.SourceGroups)
	}
	if p.Version != 2 {
		t.Fatalf("Version = %d, want 2 after adding new source groups", p.Version)
	}
	// Adding only already-present groups is a no-op
	if err := p.AddSourceGroups("grp-b"); err != nil {
		t.Fatalf("AddSourceGroups duplicate: %v", err)
	}
	if p.Version != 2 {
		t.Fatalf("Version = %d, want 2 on duplicate-only AddSourceGroups", p.Version)
	}

	// Strict subset ACL: caller with ONLY {grp-a} MUST BE DENIED when source_groups is {grp-a, grp-b}
	err = p.CheckGroupAccess([]string{"grp-a"})
	if !errors.Is(err, plan.ErrGroupAccessDenied) {
		t.Fatalf("CheckGroupAccess({grp-a}) = %v, want ErrGroupAccessDenied", err)
	}
	// Caller with {grp-b} only (missing visibility_group grp-a) MUST BE DENIED
	err = p.CheckGroupAccess([]string{"grp-b"})
	if !errors.Is(err, plan.ErrGroupAccessDenied) {
		t.Fatalf("CheckGroupAccess({grp-b}) = %v, want ErrGroupAccessDenied", err)
	}
	// Caller with {grp-a, grp-b, grp-c} (superset) SUCCEEDS
	if err := p.CheckGroupAccess([]string{"grp-a", "grp-b", "grp-c"}); err != nil {
		t.Fatalf("CheckGroupAccess(superset) unexpected error: %v", err)
	}

	// Restricted publish check: buVisibilityGroup="grp-a" fails because source_groups contains "grp-b"
	err = p.CanPublishToBU("grp-a")
	if !errors.Is(err, plan.ErrRestrictedGroupPublishForbidden) {
		t.Fatalf("CanPublishToBU(grp-a) = %v, want ErrRestrictedGroupPublishForbidden", err)
	}
	assertRuleViolation(t, err, "RESTRICTED_GROUP_PUBLISH_FORBIDDEN")

	// Empty buVisibilityGroup fails closed
	err = p.CanPublishToBU("")
	if !errors.Is(err, plan.ErrRestrictedGroupPublishForbidden) {
		t.Fatalf("CanPublishToBU('') = %v, want ErrRestrictedGroupPublishForbidden", err)
	}

	// Plan strictly matching BU visibility_group can publish
	pubPlan, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-pub-1",
		BUID:            "bu-alpha",
		Title:           "Public BU Plan",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core"},
		SourceGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller-1",
		Now:             now,
	})
	if err != nil {
		t.Fatalf("NewPlan pubPlan: %v", err)
	}
	if err := pubPlan.CanPublishToBU("grp-alpha-core"); err != nil {
		t.Fatalf("CanPublishToBU(grp-alpha-core) unexpected error: %v", err)
	}
}

func TestPlan_ThreeTierInterviewMultiSelectOtherAndHandoff(t *testing.T) {
	t0 := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

	p, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-flow-1",
		BUID:            "bu-alpha",
		Title:           "Q1 Pricing Tier",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller-1",
		Questions:       baseQuestions(),
		Now:             t0,
	})
	if err != nil {
		t.Fatalf("NewPlan: %v", err)
	}

	// Cannot advance business layer while required business question is pending
	assertRuleViolation(t, p.AdvanceLayer(), "REQUIRED_QUESTIONS_PENDING")

	// Empty answer rejected
	assertRuleViolation(t, p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:   "q-biz-1",
		AnsweredBy:   "usr-seller-1",
		AnsweredRole: "seller",
		AnsweredAt:   t0.Add(time.Minute),
	}), "ANSWER_EMPTY")

	// Auditor / invalid role rejected
	assertRuleViolation(t, p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-biz-1",
		SelectedOptions: []string{"smb"},
		AnsweredBy:      "usr-auditor-1",
		AnsweredRole:    "auditor",
		AnsweredAt:      t0.Add(time.Minute),
	}), "ROLE_FORBIDDEN")

	// Multi-select + Other answered by seller (v1 -> v2)
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-biz-1",
		SelectedOptions: []string{"smb", "ent"},
		OtherText:       "Mid-market expansion",
		AnsweredBy:      "usr-seller-1",
		AnsweredRole:    "seller",
		AnsweredAt:      t0.Add(2 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer q-biz-1: %v", err)
	}
	if p.Version != 2 || p.Questions[0].Status != plan.QuestionAnswered || len(p.Answers) != 1 {
		t.Fatalf("unexpected state after q-biz-1: ver=%d status=%s answers=%d", p.Version, p.Questions[0].Status, len(p.Answers))
	}

	// Advance business -> product (v2 -> v3)
	if err := p.AdvanceLayerAt("usr-seller-1", t0.Add(3*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayer business->product: %v", err)
	}
	if p.Layer != plan.LayerProduct || p.Status != plan.StatusClarifying || p.Version != 3 {
		t.Fatalf("unexpected layer after 1st advance: layer=%s status=%s ver=%d", p.Layer, p.Status, p.Version)
	}

	// Single-select question rejects multi-select and Other
	assertRuleViolation(t, p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-prod-1",
		SelectedOptions: []string{"opt-in", "ga"},
		AnsweredBy:      "usr-owner-1",
		AnsweredRole:    "bu_owner",
		AnsweredAt:      t0.Add(4 * time.Minute),
	}), "MULTI_SELECT_NOT_ALLOWED")
	assertRuleViolation(t, p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-prod-1",
		SelectedOptions: []string{"opt-in"},
		OtherText:       "custom rollout",
		AnsweredBy:      "usr-owner-1",
		AnsweredRole:    "bu_owner",
		AnsweredAt:      t0.Add(4 * time.Minute),
	}), "OTHER_TEXT_NOT_ALLOWED")

	// Cross-role handoff: bu_owner answers product question (v3 -> v4)
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-prod-1",
		SelectedOptions: []string{"opt-in"},
		AnsweredBy:      "usr-owner-1",
		AnsweredRole:    "bu_owner",
		AnsweredAt:      t0.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer q-prod-1: %v", err)
	}

	// Advance product -> technical (v4 -> v5)
	if err := p.AdvanceLayerAt("usr-owner-1", t0.Add(6*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayer product->technical: %v", err)
	}
	if p.Layer != plan.LayerTechnical || p.Status != plan.StatusClarifying {
		t.Fatalf("unexpected layer after 2nd advance: layer=%s status=%s", p.Layer, p.Status)
	}

	// Cross-role handoff: builder answers technical question with OtherText only (v5 -> v6)
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:   "q-tech-1",
		OtherText:    "Edge worker webhook + schema migration",
		AnsweredBy:   "usr-builder-1",
		AnsweredRole: "builder",
		AnsweredAt:   t0.Add(7 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer q-tech-1: %v", err)
	}
	if p.Answers[2].AnsweredBy != "usr-builder-1" || p.Answers[2].AnsweredRole != "builder" {
		t.Fatalf("expected builder handoff attribution, got %+v", p.Answers[2])
	}

	// Advance technical -> ready (v6 -> v7)
	if err := p.AdvanceLayerAt("usr-builder-1", t0.Add(8*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayer technical->ready: %v", err)
	}
	if p.Layer != plan.LayerTechnical || p.Status != plan.StatusReady || p.Version != 7 {
		t.Fatalf("unexpected state at ready: layer=%s status=%s ver=%d", p.Layer, p.Status, p.Version)
	}

	// Advancing past ready fails
	assertRuleViolation(t, p.AdvanceLayer(), "INVALID_LAYER_TRANSITION")

	// SetNodeDrafts & MarkApplied (v7 -> v8 -> v9)
	draft := plan.NodeDraft{
		ID:                    "draft-1",
		Title:                 "Enterprise 99.9% SLA",
		NodeType:              decision.NodePromise,
		Summary:               "Updated uptime guarantee",
		WhyContext:            "Q1 customer commitment",
		Operation:             plan.OperationUpsert,
		ActivePayingCustomers: 12,
		ImpactEdges:           []plan.DraftEdge{{TargetNodeID: "node-goal-1", EdgeType: decision.EdgeSupports}},
	}
	if err := p.SetNodeDrafts([]plan.NodeDraft{draft}, "usr-builder-1", t0.Add(10*time.Minute)); err != nil {
		t.Fatalf("SetNodeDrafts: %v", err)
	}
	// Restricted BU visibility mismatch fails MarkApplied
	err = p.MarkApplied("grp-other", "usr-owner-1", t0.Add(11*time.Minute))
	if !errors.Is(err, plan.ErrRestrictedGroupPublishForbidden) {
		t.Fatalf("MarkApplied mismatched BU group = %v, want ErrRestrictedGroupPublishForbidden", err)
	}
	if err := p.MarkApplied("grp-alpha-core", "usr-owner-1", t0.Add(12*time.Minute)); err != nil {
		t.Fatalf("MarkApplied: %v", err)
	}
	if p.Status != plan.StatusApplied || p.Version != 9 {
		t.Fatalf("after MarkApplied: status=%s ver=%d", p.Status, p.Version)
	}

	// Archived plan rejects RecordAnswer with PLAN_ARCHIVED
	if err := p.Archive("usr-owner-1", t0.Add(13*time.Minute)); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	assertRuleViolation(t, p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-biz-1",
		SelectedOptions: []string{"smb"},
		AnsweredBy:      "usr-seller-1",
		AnsweredRole:    "seller",
		AnsweredAt:      t0.Add(14 * time.Minute),
	}), "PLAN_ARCHIVED")
}

func TestValidateNodeDraftAndImpactClassification(t *testing.T) {
	valid := plan.NodeDraft{
		ID:                    "draft-ok",
		Title:                 "Billing API v2",
		NodeType:              decision.NodeAPI,
		Summary:               "Add idempotent invoice endpoint",
		Operation:             plan.OperationUpsert,
		TargetNodeID:          "node-api-billing",
		TargetVersion:         2,
		ActivePayingCustomers: 5,
		ImpactEdges:           []plan.DraftEdge{{TargetNodeID: "node-spec-1", EdgeType: decision.EdgeImplements}},
	}
	if err := plan.ValidateNodeDraft(valid); err != nil {
		t.Fatalf("ValidateNodeDraft valid failed: %v", err)
	}

	cases := []struct {
		name   string
		mutate func(*plan.NodeDraft)
		code   string
	}{
		{"empty title", func(d *plan.NodeDraft) { d.Title = "  " }, "DRAFT_TITLE_REQUIRED"},
		{"empty summary", func(d *plan.NodeDraft) { d.Summary = "" }, "DRAFT_SUMMARY_REQUIRED"},
		{"invalid operation", func(d *plan.NodeDraft) { d.Operation = "truncate" }, "INVALID_DRAFT_OPERATION"},
		{"arbitrary node_type", func(d *plan.NodeDraft) { d.NodeType = "arbitrary_magic" }, "INVALID_NODE_TYPE"},
		{"negative paying customers", func(d *plan.NodeDraft) { d.ActivePayingCustomers = -1 }, "NEGATIVE_PAYING_CUSTOMERS"},
		{"drop without target", func(d *plan.NodeDraft) { d.Operation = plan.OperationDrop; d.TargetNodeID = "" }, "TARGET_NODE_ID_REQUIRED"},
		{"negative target version", func(d *plan.NodeDraft) { d.TargetVersion = -1 }, "INVALID_TARGET_VERSION"},
		{"empty edge target", func(d *plan.NodeDraft) {
			d.ImpactEdges = []plan.DraftEdge{{TargetNodeID: "  ", EdgeType: decision.EdgeSupports}}
		}, "EDGE_ENDPOINT_REQUIRED"},
		{"invalid edge type", func(d *plan.NodeDraft) {
			d.ImpactEdges = []plan.DraftEdge{{TargetNodeID: "node-2", EdgeType: "links_to"}}
		}, "INVALID_EDGE_TYPE"},
		{"self loop edge", func(d *plan.NodeDraft) {
			d.ImpactEdges = []plan.DraftEdge{{TargetNodeID: "node-api-billing", EdgeType: decision.EdgeSupports}}
		}, "EDGE_SELF_LOOP"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := valid
			tc.mutate(&d)
			assertRuleViolation(t, plan.ValidateNodeDraft(d), tc.code)
		})
	}

	// Impact classification: New, Stale, Unchanged
	clsNew, _ := plan.ClassifyNodeDraft(valid, nil)
	if clsNew != plan.ImpactNew {
		t.Fatalf("ClassifyNodeDraft(nil) = %s, want New", clsNew)
	}

	unchangedExisting := &plan.ExistingNodeSnapshot{
		NodeID:                "node-api-billing",
		NodeType:              decision.NodeAPI,
		Title:                 "Billing API v2",
		Summary:               "Add idempotent invoice endpoint",
		LifecycleState:        decision.StateActive,
		Version:               2,
		ActivePayingCustomers: 5,
	}
	clsUnchanged, _ := plan.ClassifyNodeDraft(valid, unchangedExisting)
	if clsUnchanged != plan.ImpactUnchanged {
		t.Fatalf("ClassifyNodeDraft(identical) = %s, want Unchanged", clsUnchanged)
	}

	staleUpstream := *unchangedExisting
	staleUpstream.UpstreamChanged = true
	clsStale, _ := plan.ClassifyNodeDraft(valid, &staleUpstream)
	if clsStale != plan.ImpactStale {
		t.Fatalf("ClassifyNodeDraft(upstreamChanged) = %s, want Stale", clsStale)
	}

	staleVersion := *unchangedExisting
	staleVersion.Version = 3
	if clsVer, _ := plan.ClassifyNodeDraft(valid, &staleVersion); clsVer != plan.ImpactStale {
		t.Fatalf("ClassifyNodeDraft(versionMismatch) = %s, want Stale", clsVer)
	}

	dropDraft := valid
	dropDraft.Operation = plan.OperationDrop
	if clsDrop, _ := plan.ClassifyNodeDraft(dropDraft, unchangedExisting); clsDrop != plan.ImpactStale {
		t.Fatalf("ClassifyNodeDraft(drop) = %s, want Stale", clsDrop)
	}

	preview := plan.NewImpactPreview("plan-1", "bu-alpha", []plan.ImpactPreviewNode{
		{DraftID: "d1", Classification: plan.ImpactNew},
		{DraftID: "d2", Classification: plan.ImpactStale},
		{DraftID: "d3", Classification: plan.ImpactUnchanged},
	}, nil)
	if preview.Summary.New != 1 || preview.Summary.Stale != 1 || preview.Summary.Unchanged != 1 {
		t.Fatalf("unexpected summary counts: %+v", preview.Summary)
	}
}

func TestPlan_RehydrateArchiveAndAppliedImmutability(t *testing.T) {
	t0 := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	rehydrated := plan.RehydratePlan(plan.RehydratePlanParams{
		ID:              "plan-reh-1",
		BUID:            "bu-alpha",
		Title:           "Rehydrated",
		Status:          plan.StatusApplied,
		Layer:           plan.LayerTechnical,
		VisibilityGroup: "grp-alpha-core",
		SourceGroups:    []string{"grp-alpha-core"},
		Version:         5,
		CreatedBy:       "usr-seller-1",
		UpdatedBy:       "usr-owner-1",
		CreatedAt:       t0,
		UpdatedAt:       t0,
	})
	assertRuleViolation(t, rehydrated.AddSourceGroups("grp-new"), "PLAN_IMMUTABLE")
	assertRuleViolation(t, rehydrated.SetNodeDrafts(nil, "usr-owner-1", t0), "PLAN_IMMUTABLE")

	if err := rehydrated.Archive("usr-owner-1", t0.Add(time.Hour)); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	if rehydrated.Status != plan.StatusArchived || rehydrated.Version != 6 {
		t.Fatalf("after Archive: status=%s ver=%d", rehydrated.Status, rehydrated.Version)
	}
	assertRuleViolation(t, rehydrated.Archive("usr-owner-1", t0.Add(2*time.Hour)), "PLAN_ALREADY_ARCHIVED")
}

func TestPlan_QuestionAnswerConsistencyAndPastLayerGuard(t *testing.T) {
	t0 := time.Date(2026, 12, 26, 13, 0, 0, 0, time.UTC)

	// B1.1: NewPlan rejects questions pre-initialized as QuestionAnswered
	preAnswered := baseQuestions()
	preAnswered[0].Status = plan.QuestionAnswered
	_, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-pre-ans",
		BUID:            "bu-alpha",
		Title:           "Bypass attempt",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller-1",
		Questions:       preAnswered,
		Now:             t0,
	})
	assertRuleViolation(t, err, "INITIAL_QUESTION_ANSWERED_FORBIDDEN")

	// B1.1b: AddQuestions rejects questions initialized as QuestionAnswered
	p, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-b1-guard",
		BUID:            "bu-alpha",
		Title:           "Layer & Answer Consistency",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller-1",
		Questions:       baseQuestions(),
		Now:             t0,
	})
	if err != nil {
		t.Fatalf("NewPlan: %v", err)
	}
	err = p.AddQuestions([]plan.Question{{
		ID:       "q-biz-pre",
		Layer:    plan.LayerBusiness,
		Prompt:   "Pre-answered question",
		Required: true,
		Status:   plan.QuestionAnswered,
	}}, "usr-seller-1", t0.Add(time.Minute))
	assertRuleViolation(t, err, "INITIAL_QUESTION_ANSWERED_FORBIDDEN")
	if len(p.Questions) != 3 || p.Version != 1 {
		t.Fatalf("AddQuestions failure mutated plan: questions=%d ver=%d", len(p.Questions), p.Version)
	}

	// Answer business question and advance to product layer
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-biz-1",
		SelectedOptions: []string{"smb"},
		AnsweredBy:      "usr-seller-1",
		AnsweredRole:    "seller",
		AnsweredAt:      t0.Add(2 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer q-biz-1: %v", err)
	}
	if err := p.AdvanceLayerAt("usr-seller-1", t0.Add(3*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt business->product: %v", err)
	}

	// B1.2: AddQuestions rejects questions belonging to an earlier layer (business while in product)
	err = p.AddQuestions([]plan.Question{{
		ID:       "q-late-biz",
		Layer:    plan.LayerBusiness,
		Prompt:   "Late business question",
		Required: true,
	}}, "usr-owner-1", t0.Add(4*time.Minute))
	assertRuleViolation(t, err, "PAST_LAYER_QUESTION_FORBIDDEN")
	if len(p.Questions) != 3 || p.Version != 3 {
		t.Fatalf("past-layer AddQuestions mutated plan: questions=%d ver=%d", len(p.Questions), p.Version)
	}

	// B1.3: AdvanceLayer refuses advancing if a required question has QuestionAnswered without a valid Answer
	corrupted := plan.RehydratePlan(plan.RehydratePlanParams{
		ID:              "plan-corrupted-ans",
		BUID:            "bu-alpha",
		Title:           "Missing Answer Record",
		Status:          plan.StatusClarifying,
		Layer:           plan.LayerBusiness,
		VisibilityGroup: "grp-alpha-core",
		SourceGroups:    []string{"grp-alpha-core"},
		Version:         1,
		CreatedBy:       "usr-seller-1",
		UpdatedBy:       "usr-seller-1",
		Questions: []plan.Question{{
			ID:       "q-biz-orphan",
			Layer:    plan.LayerBusiness,
			Prompt:   "Marked answered without answer row",
			Required: true,
			Status:   plan.QuestionAnswered,
		}},
		Answers:   []plan.Answer{},
		CreatedAt: t0,
		UpdatedAt: t0,
	})
	assertRuleViolation(t, corrupted.AdvanceLayer(), "REQUIRED_QUESTION_ANSWER_MISSING")
}

func TestPlan_BatchAtomicityAndTargetRoleAlignment(t *testing.T) {
	t0 := time.Date(2026, 12, 26, 14, 0, 0, 0, time.UTC)

	p, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-batch-1",
		BUID:            "bu-alpha",
		Title:           "Batch & Role Alignment",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core"},
		SourceGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller-1",
		Questions:       baseQuestions(),
		Now:             t0,
	})
	if err != nil {
		t.Fatalf("NewPlan: %v", err)
	}

	// Suggestion 1a: AddSourceGroups failure on second element must leave SourceGroups & Version untouched
	err = p.AddSourceGroups("grp-valid-new", " invalid-padded ")
	assertRuleViolation(t, err, "INVALID_SOURCE_GROUP")
	if !slices.Equal(p.SourceGroups, []string{"grp-alpha-core"}) || p.Version != 1 {
		t.Fatalf("AddSourceGroups was not atomic: sourceGroups=%v ver=%d", p.SourceGroups, p.Version)
	}

	// Suggestion 1b: AddQuestions failure on second element (duplicate ID) must leave Questions, UpdatedBy & Version untouched
	err = p.AddQuestions([]plan.Question{
		{
			ID:         "q-prod-new",
			Layer:      plan.LayerProduct,
			Prompt:     "Valid new question",
			TargetRole: "operations",
			Required:   false,
		},
		{
			ID:       "q-prod-1", // already exists
			Layer:    plan.LayerProduct,
			Prompt:   "Duplicate question",
			Required: true,
		},
	}, "usr-ops-1", t0.Add(time.Minute))
	assertRuleViolation(t, err, "DUPLICATE_QUESTION_ID")
	if len(p.Questions) != 3 || p.Version != 1 || p.UpdatedBy != "usr-seller-1" {
		t.Fatalf("AddQuestions was not atomic: questions=%d ver=%d updatedBy=%s", len(p.Questions), p.Version, p.UpdatedBy)
	}

	// Suggestion 2: TargetRole rejects non-business interview roles (auditor, platform_admin, agent)
	for _, forbiddenRole := range []string{"auditor", "platform_admin", "agent"} {
		err := p.AddQuestions([]plan.Question{{
			ID:         "q-bad-role-" + forbiddenRole,
			Layer:      plan.LayerTechnical,
			Prompt:     "Disallowed target role",
			TargetRole: forbiddenRole,
		}}, "usr-builder-1", t0.Add(2*time.Minute))
		assertRuleViolation(t, err, "ROLE_FORBIDDEN")
	}

	// Valid business roles (including operations and empty string) succeed atomically
	err = p.AddQuestions([]plan.Question{
		{
			ID:         "q-ops-ok",
			Layer:      plan.LayerProduct,
			Prompt:     "Operations impact?",
			TargetRole: "operations",
		},
		{
			ID:         "q-any-ok",
			Layer:      plan.LayerTechnical,
			Prompt:     "Open to any business interview role",
			TargetRole: "",
		},
	}, "usr-ops-1", t0.Add(3*time.Minute))
	if err != nil {
		t.Fatalf("AddQuestions valid business target_roles failed: %v", err)
	}
	if len(p.Questions) != 5 || p.Version != 2 || p.UpdatedBy != "usr-ops-1" {
		t.Fatalf("unexpected state after valid AddQuestions: questions=%d ver=%d updatedBy=%s", len(p.Questions), p.Version, p.UpdatedBy)
	}
}

func TestPlan_SkipQuestionAndLockInvariants(t *testing.T) {
	t0 := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	if !plan.QuestionSkipped.IsValid() {
		t.Fatalf("QuestionSkipped.IsValid() = false, want true")
	}

	// NewPlan and AddQuestions reject questions pre-initialized as QuestionSkipped
	preSkipped := baseQuestions()
	preSkipped[0].Status = plan.QuestionSkipped
	_, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-pre-skip",
		BUID:            "bu-alpha",
		Title:           "Pre-skipped attempt",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller-1",
		Questions:       preSkipped,
		Now:             t0,
	})
	assertRuleViolation(t, err, "INITIAL_QUESTION_SKIPPED_FORBIDDEN")

	questions := append(baseQuestions(),
		plan.Question{
			ID:         "q-biz-opt",
			Layer:      plan.LayerBusiness,
			Prompt:     "Optional business context?",
			Options:    []plan.Option{{ID: "b1", Label: "B1"}},
			AllowOther: true,
			TargetRole: "seller",
			Required:   false,
			Status:     plan.QuestionPending,
		},
		plan.Question{
			ID:         "q-biz-opt-ans",
			Layer:      plan.LayerBusiness,
			Prompt:     "Optional business context to answer?",
			Options:    []plan.Option{{ID: "b2", Label: "B2"}},
			AllowOther: true,
			TargetRole: "seller",
			Required:   false,
			Status:     plan.QuestionPending,
		},
		plan.Question{
			ID:         "q-prod-opt",
			Layer:      plan.LayerProduct,
			Prompt:     "Optional product context?",
			Options:    []plan.Option{{ID: "p1", Label: "P1"}},
			AllowOther: true,
			TargetRole: "bu_owner",
			Required:   false,
			Status:     plan.QuestionPending,
		},
		plan.Question{
			ID:         "q-tech-opt",
			Layer:      plan.LayerTechnical,
			Prompt:     "Optional technical context?",
			Options:    []plan.Option{{ID: "t1", Label: "T1"}},
			AllowOther: true,
			TargetRole: "builder",
			Required:   false,
			Status:     plan.QuestionPending,
		},
	)

	p, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-skip-1",
		BUID:            "bu-alpha",
		Title:           "Optional Skip Plan",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core"},
		SourceGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller-1",
		Questions:       questions,
		Now:             t0,
	})
	if err != nil {
		t.Fatalf("NewPlan: %v", err)
	}

	assertRuleViolation(t, p.AddQuestions([]plan.Question{{
		ID:       "q-add-skip",
		Layer:    plan.LayerBusiness,
		Prompt:   "Pre-skipped added question",
		Required: false,
		Status:   plan.QuestionSkipped,
	}}, "usr-seller-1", t0.Add(time.Minute)), "INITIAL_QUESTION_SKIPPED_FORBIDDEN")

	// Validation errors on SkipQuestion
	assertRuleViolation(t, p.SkipQuestion(plan.SkipQuestionParams{
		QuestionID: "  ",
		SkippedBy:  "usr-seller-1",
		SkippedAt:  t0.Add(time.Minute),
	}), "QUESTION_ID_REQUIRED")
	assertRuleViolation(t, p.SkipQuestion(plan.SkipQuestionParams{
		QuestionID: "q-biz-opt",
		SkippedBy:  " ",
		SkippedAt:  t0.Add(time.Minute),
	}), "SKIPPED_BY_REQUIRED")
	assertRuleViolation(t, p.SkipQuestion(plan.SkipQuestionParams{
		QuestionID: "q-missing",
		SkippedBy:  "usr-seller-1",
		SkippedAt:  t0.Add(time.Minute),
	}), "QUESTION_NOT_FOUND")
	assertRuleViolation(t, p.SkipQuestion(plan.SkipQuestionParams{
		QuestionID: "q-biz-1",
		SkippedBy:  "usr-seller-1",
		SkippedAt:  t0.Add(time.Minute),
	}), "REQUIRED_QUESTION_CANNOT_SKIP")

	// Skip optional question during clarifying: does not alter Status or Layer
	if err := p.SkipQuestion(plan.SkipQuestionParams{
		QuestionID: "q-biz-opt",
		SkippedBy:  "usr-seller-1",
		SkippedAt:  t0.Add(2 * time.Minute),
	}); err != nil {
		t.Fatalf("SkipQuestion q-biz-opt: %v", err)
	}
	if p.Status != plan.StatusClarifying || p.Layer != plan.LayerBusiness || p.Version != 2 {
		t.Fatalf("unexpected plan state after skip: status=%s layer=%s ver=%d", p.Status, p.Layer, p.Version)
	}
	if p.PendingQuestionCount() != 6 || p.SkippedQuestionCount() != 1 {
		t.Fatalf("counts = pending:%d skipped:%d, want 6 and 1", p.PendingQuestionCount(), p.SkippedQuestionCount())
	}

	// Skipped question is locked against re-skip and RecordAnswer
	assertRuleViolation(t, p.SkipQuestion(plan.SkipQuestionParams{
		QuestionID: "q-biz-opt",
		SkippedBy:  "usr-seller-1",
		SkippedAt:  t0.Add(3 * time.Minute),
	}), "QUESTION_ALREADY_SKIPPED")
	assertRuleViolation(t, p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-biz-opt",
		SelectedOptions: []string{"b1"},
		AnsweredBy:      "usr-seller-1",
		AnsweredRole:    "seller",
		AnsweredAt:      t0.Add(3 * time.Minute),
	}), "QUESTION_ALREADY_SKIPPED")

	// Answer required & optional business questions
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-biz-1",
		SelectedOptions: []string{"smb"},
		AnsweredBy:      "usr-seller-1",
		AnsweredRole:    "seller",
		AnsweredAt:      t0.Add(4 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer q-biz-1: %v", err)
	}
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-biz-opt-ans",
		SelectedOptions: []string{"b2"},
		AnsweredBy:      "usr-seller-1",
		AnsweredRole:    "seller",
		AnsweredAt:      t0.Add(4 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer q-biz-opt-ans: %v", err)
	}
	// Answered optional question cannot be skipped
	assertRuleViolation(t, p.SkipQuestion(plan.SkipQuestionParams{
		QuestionID: "q-biz-opt-ans",
		SkippedBy:  "usr-seller-1",
		SkippedAt:  t0.Add(4 * time.Minute),
	}), "QUESTION_ALREADY_ANSWERED")

	if err := p.AdvanceLayerAt("usr-seller-1", t0.Add(5*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt business->product: %v", err)
	}
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-prod-1",
		SelectedOptions: []string{"ga"},
		AnsweredBy:      "usr-owner-1",
		AnsweredRole:    "bu_owner",
		AnsweredAt:      t0.Add(6 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer q-prod-1: %v", err)
	}
	if err := p.AdvanceLayerAt("usr-owner-1", t0.Add(7*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt product->technical: %v", err)
	}
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-tech-1",
		SelectedOptions: []string{"api"},
		AnsweredBy:      "usr-builder-1",
		AnsweredRole:    "builder",
		AnsweredAt:      t0.Add(8 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer q-tech-1: %v", err)
	}
	if err := p.AdvanceLayerAt("usr-builder-1", t0.Add(9*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt technical->ready: %v", err)
	}
	if p.Status != plan.StatusReady {
		t.Fatalf("Status = %s, want ready", p.Status)
	}

	// Skip optional product question in StatusReady: stays StatusReady & LayerTechnical
	verBeforeReadySkip := p.Version
	if err := p.SkipQuestion(plan.SkipQuestionParams{
		QuestionID: "q-prod-opt",
		SkippedBy:  "usr-owner-1",
		SkippedAt:  t0.Add(10 * time.Minute),
	}); err != nil {
		t.Fatalf("SkipQuestion in ready: %v", err)
	}
	if p.Status != plan.StatusReady || p.Layer != plan.LayerTechnical || p.Version != verBeforeReadySkip+1 {
		t.Fatalf("unexpected state after skip in ready: status=%s layer=%s ver=%d", p.Status, p.Layer, p.Version)
	}
	assertRuleViolation(t, p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-prod-opt",
		SelectedOptions: []string{"p1"},
		AnsweredBy:      "usr-owner-1",
		AnsweredRole:    "bu_owner",
		AnsweredAt:      t0.Add(10 * time.Minute),
	}), "QUESTION_ALREADY_SKIPPED")

	// MarkApplied and skip optional technical question in StatusApplied: stays StatusApplied
	if err := p.SetNodeDrafts([]plan.NodeDraft{{
		ID:        "draft-skip",
		Title:     "Keep SLA",
		NodeType:  decision.NodePromise,
		Summary:   "Standard SLA",
		Operation: plan.OperationUpsert,
	}}, "usr-builder-1", t0.Add(11*time.Minute)); err != nil {
		t.Fatalf("SetNodeDrafts: %v", err)
	}
	if err := p.MarkApplied("grp-alpha-core", "usr-owner-1", t0.Add(12*time.Minute)); err != nil {
		t.Fatalf("MarkApplied: %v", err)
	}
	verBeforeAppliedSkip := p.Version
	if err := p.SkipQuestion(plan.SkipQuestionParams{
		QuestionID: "q-tech-opt",
		SkippedBy:  "usr-builder-1",
		SkippedAt:  t0.Add(13 * time.Minute),
	}); err != nil {
		t.Fatalf("SkipQuestion in applied: %v", err)
	}
	if p.Status != plan.StatusApplied || p.Layer != plan.LayerTechnical || p.Version != verBeforeAppliedSkip+1 {
		t.Fatalf("unexpected state after skip in applied: status=%s layer=%s ver=%d", p.Status, p.Layer, p.Version)
	}
	if p.PendingQuestionCount() != 0 || p.SkippedQuestionCount() != 3 {
		t.Fatalf("counts = pending:%d skipped:%d, want 0 and 3", p.PendingQuestionCount(), p.SkippedQuestionCount())
	}

	// Archived plan rejects SkipQuestion and RecordAnswer with PLAN_ARCHIVED
	if err := p.Archive("usr-owner-1", t0.Add(14*time.Minute)); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	assertRuleViolation(t, p.SkipQuestion(plan.SkipQuestionParams{
		QuestionID: "q-tech-opt",
		SkippedBy:  "usr-builder-1",
		SkippedAt:  t0.Add(15 * time.Minute),
	}), "PLAN_ARCHIVED")
	assertRuleViolation(t, p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-biz-1",
		SelectedOptions: []string{"ent"},
		AnsweredBy:      "usr-seller-1",
		AnsweredRole:    "seller",
		AnsweredAt:      t0.Add(15 * time.Minute),
	}), "PLAN_ARCHIVED")
}

func TestPlan_ReopenFromReadyAndAppliedWithSequentialAdvance(t *testing.T) {
	t0 := time.Date(2026, 12, 27, 11, 0, 0, 0, time.UTC)

	questions := append(baseQuestions(), plan.Question{
		ID:         "q-prod-opt",
		Layer:      plan.LayerProduct,
		Prompt:     "Optional product follow-up?",
		Options:    []plan.Option{{ID: "p1", Label: "P1"}, {ID: "p2", Label: "P2"}},
		AllowOther: true,
		TargetRole: "bu_owner",
		Required:   false,
		Status:     plan.QuestionPending,
	})

	p, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-reopen-1",
		BUID:            "bu-alpha",
		Title:           "Reopen & Sequential Advance",
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core"},
		SourceGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-seller-1",
		Questions:       questions,
		Now:             t0,
	})
	if err != nil {
		t.Fatalf("NewPlan: %v", err)
	}

	// Complete all required questions to reach StatusReady
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID: "q-biz-1", SelectedOptions: []string{"smb"},
		AnsweredBy: "usr-seller-1", AnsweredRole: "seller", AnsweredAt: t0.Add(time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer q-biz-1: %v", err)
	}
	if err := p.AdvanceLayerAt("usr-seller-1", t0.Add(2*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt business->product: %v", err)
	}
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID: "q-prod-1", SelectedOptions: []string{"opt-in"},
		AnsweredBy: "usr-owner-1", AnsweredRole: "bu_owner", AnsweredAt: t0.Add(3 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer q-prod-1: %v", err)
	}
	if err := p.AdvanceLayerAt("usr-owner-1", t0.Add(4*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt product->technical: %v", err)
	}
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID: "q-tech-1", SelectedOptions: []string{"api"},
		AnsweredBy: "usr-builder-1", AnsweredRole: "builder", AnsweredAt: t0.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer q-tech-1: %v", err)
	}
	if err := p.AdvanceLayerAt("usr-builder-1", t0.Add(6*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt technical->ready: %v", err)
	}
	if p.Status != plan.StatusReady || p.Layer != plan.LayerTechnical {
		t.Fatalf("want ready/technical, got %s/%s", p.Status, p.Layer)
	}

	// Reopen from StatusReady by answering an optional product-layer question
	verReady := p.Version
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-prod-opt",
		SelectedOptions: []string{"p1"},
		AnsweredBy:      "usr-owner-1",
		AnsweredRole:    "bu_owner",
		AnsweredAt:      t0.Add(7 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer reopen from ready: %v", err)
	}
	if p.Status != plan.StatusClarifying || p.Layer != plan.LayerProduct || p.Version != verReady+1 {
		t.Fatalf("after reopen from ready: status=%s layer=%s ver=%d (want clarifying/product/%d)", p.Status, p.Layer, p.Version, verReady+1)
	}
	if p.PendingQuestionCount() != 0 {
		t.Fatalf("PendingQuestionCount = %d, want 0", p.PendingQuestionCount())
	}

	// Must advance sequentially: product -> technical -> ready
	if err := p.AdvanceLayerAt("usr-owner-1", t0.Add(8*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt product->technical after reopen: %v", err)
	}
	if p.Status != plan.StatusClarifying || p.Layer != plan.LayerTechnical {
		t.Fatalf("after 1st step: status=%s layer=%s", p.Status, p.Layer)
	}
	if err := p.AdvanceLayerAt("usr-builder-1", t0.Add(9*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt technical->ready after reopen: %v", err)
	}
	if p.Status != plan.StatusReady || p.Layer != plan.LayerTechnical {
		t.Fatalf("after 2nd step: status=%s layer=%s", p.Status, p.Layer)
	}

	// MarkApplied, then reopen from StatusApplied by updating a business-layer answer
	if err := p.SetNodeDrafts([]plan.NodeDraft{{
		ID:        "draft-reopen",
		Title:     "Rollout Policy",
		NodeType:  decision.NodePromise,
		Summary:   "Updated policy",
		Operation: plan.OperationUpsert,
	}}, "usr-builder-1", t0.Add(10*time.Minute)); err != nil {
		t.Fatalf("SetNodeDrafts: %v", err)
	}
	if err := p.MarkApplied("grp-alpha-core", "usr-owner-1", t0.Add(11*time.Minute)); err != nil {
		t.Fatalf("MarkApplied: %v", err)
	}
	verApplied := p.Version
	if err := p.RecordAnswer(plan.RecordAnswerParams{
		QuestionID:      "q-biz-1",
		SelectedOptions: []string{"ent"},
		AnsweredBy:      "usr-seller-1",
		AnsweredRole:    "seller",
		AnsweredAt:      t0.Add(12 * time.Minute),
	}); err != nil {
		t.Fatalf("RecordAnswer reopen from applied: %v", err)
	}
	if p.Status != plan.StatusClarifying || p.Layer != plan.LayerBusiness || p.Version != verApplied+1 {
		t.Fatalf("after reopen from applied: status=%s layer=%s ver=%d (want clarifying/business/%d)", p.Status, p.Layer, p.Version, verApplied+1)
	}

	// Sequential advance from business -> product -> technical -> ready
	if err := p.AdvanceLayerAt("usr-seller-1", t0.Add(13*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt business->product: %v", err)
	}
	if p.Layer != plan.LayerProduct || p.Status != plan.StatusClarifying {
		t.Fatalf("want clarifying/product, got %s/%s", p.Status, p.Layer)
	}
	if err := p.AdvanceLayerAt("usr-owner-1", t0.Add(14*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt product->technical: %v", err)
	}
	if p.Layer != plan.LayerTechnical || p.Status != plan.StatusClarifying {
		t.Fatalf("want clarifying/technical, got %s/%s", p.Status, p.Layer)
	}
	if err := p.AdvanceLayerAt("usr-builder-1", t0.Add(15*time.Minute)); err != nil {
		t.Fatalf("AdvanceLayerAt technical->ready: %v", err)
	}
	if p.Status != plan.StatusReady || p.Layer != plan.LayerTechnical {
		t.Fatalf("want ready/technical, got %s/%s", p.Status, p.Layer)
	}
}
