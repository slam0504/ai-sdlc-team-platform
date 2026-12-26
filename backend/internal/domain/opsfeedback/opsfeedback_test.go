package opsfeedback_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/opsfeedback"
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

func sampleFeedbackParams() opsfeedback.NewFeedbackItemParams {
	week := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	return opsfeedback.NewFeedbackItemParams{
		ID:            "fb-alpha-001",
		BUID:          "bu-alpha",
		WeekStart:     week,
		Source:        "support_ticket",
		Category:      "onboarding_friction",
		Severity:      opsfeedback.SeverityHigh,
		Title:         "Enterprise SSO setup drops at SAML metadata step",
		Summary:       "14% of enterprise trials stall during SAML certificate upload.",
		MetricDelta:   "-14% trial-to-paid",
		SuggestedGoal: "Simplify SAML metadata upload and add pre-flight validation",
		Status:        opsfeedback.StatusOpen,
		CreatedAt:     week.Add(24 * time.Hour),
	}
}

func TestFeedbackItem_InvariantsAndBuildPlanSeed(t *testing.T) {
	item, err := opsfeedback.NewFeedbackItem(sampleFeedbackParams())
	if err != nil {
		t.Fatalf("NewFeedbackItem unexpected error: %v", err)
	}
	seed, err := item.BuildPlanSeed()
	if err != nil {
		t.Fatalf("BuildPlanSeed unexpected error: %v", err)
	}
	if seed.BUID != "bu-alpha" || seed.SourceFeedbackID != "fb-alpha-001" {
		t.Fatalf("unexpected seed identifiers: %+v", seed)
	}
	if seed.Goal != "Simplify SAML metadata upload and add pre-flight validation" {
		t.Fatalf("unexpected seed Goal: %q", seed.Goal)
	}
	if !strings.Contains(seed.WhyContext, "fb-alpha-001") || !strings.Contains(seed.WhyContext, "-14% trial-to-paid") {
		t.Fatalf("WhyContext missing provenance or metric delta: %q", seed.WhyContext)
	}

	// Fallback to Summary when SuggestedGoal is empty
	noGoal := sampleFeedbackParams()
	noGoal.SuggestedGoal = ""
	itemNoGoal, err := opsfeedback.NewFeedbackItem(noGoal)
	if err != nil {
		t.Fatalf("NewFeedbackItem noGoal: %v", err)
	}
	seedFallback, err := itemNoGoal.BuildPlanSeed()
	if err != nil {
		t.Fatalf("BuildPlanSeed noGoal: %v", err)
	}
	if seedFallback.Goal != itemNoGoal.Summary {
		t.Fatalf("expected fallback Goal=%q, got %q", itemNoGoal.Summary, seedFallback.Goal)
	}

	// MarkPlanned transitions open -> planned
	planned, err := item.MarkPlanned()
	if err != nil {
		t.Fatalf("MarkPlanned: %v", err)
	}
	if planned.Status != opsfeedback.StatusPlanned {
		t.Fatalf("Status = %s, want planned", planned.Status)
	}

	// Dismissed / resolved feedback cannot start a new Plan
	for _, closedStatus := range []opsfeedback.Status{opsfeedback.StatusDismissed, opsfeedback.StatusResolved} {
		p := sampleFeedbackParams()
		p.Status = closedStatus
		closedItem, err := opsfeedback.NewFeedbackItem(p)
		if err != nil {
			t.Fatalf("NewFeedbackItem(%s): %v", closedStatus, err)
		}
		_, err = closedItem.BuildPlanSeed()
		assertRuleViolation(t, err, "FEEDBACK_CLOSED")
		_, err = closedItem.MarkPlanned()
		assertRuleViolation(t, err, "FEEDBACK_CLOSED")
	}

	// Validation errors
	cases := []struct {
		name   string
		mutate func(*opsfeedback.NewFeedbackItemParams)
		code   string
	}{
		{"missing id", func(p *opsfeedback.NewFeedbackItemParams) { p.ID = "" }, "FEEDBACK_ID_REQUIRED"},
		{"invalid bu_id", func(p *opsfeedback.NewFeedbackItemParams) { p.BUID = "alpha" }, "INVALID_BU_ID"},
		{"zero week_start", func(p *opsfeedback.NewFeedbackItemParams) { p.WeekStart = time.Time{} }, "WEEK_START_REQUIRED"},
		{"missing source", func(p *opsfeedback.NewFeedbackItemParams) { p.Source = " " }, "FEEDBACK_SOURCE_REQUIRED"},
		{"missing category", func(p *opsfeedback.NewFeedbackItemParams) { p.Category = "" }, "FEEDBACK_CATEGORY_REQUIRED"},
		{"invalid severity", func(p *opsfeedback.NewFeedbackItemParams) { p.Severity = "urgent" }, "INVALID_FEEDBACK_SEVERITY"},
		{"missing title", func(p *opsfeedback.NewFeedbackItemParams) { p.Title = "" }, "FEEDBACK_TITLE_REQUIRED"},
		{"missing summary", func(p *opsfeedback.NewFeedbackItemParams) { p.Summary = " " }, "FEEDBACK_SUMMARY_REQUIRED"},
		{"invalid status", func(p *opsfeedback.NewFeedbackItemParams) { p.Status = "archived" }, "INVALID_FEEDBACK_STATUS"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := sampleFeedbackParams()
			tc.mutate(&p)
			_, err := opsfeedback.NewFeedbackItem(p)
			assertRuleViolation(t, err, tc.code)
		})
	}
}

func TestWeeklyReport_InvariantsAndCrossBUIsolation(t *testing.T) {
	week := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	alphaItem, err := opsfeedback.NewFeedbackItem(sampleFeedbackParams())
	if err != nil {
		t.Fatalf("NewFeedbackItem alpha: %v", err)
	}

	report, err := opsfeedback.NewWeeklyReport(opsfeedback.NewWeeklyReportParams{
		ID:        "rep-alpha-w52",
		BUID:      "bu-alpha",
		WeekStart: week,
		Title:     "Alpha Weekly Ops Pulse",
		Summary:   "Trial activation dipped due to SAML onboarding friction.",
		Metrics: []opsfeedback.MetricSnapshot{
			{Name: "Trial Activation", Value: "62%", Delta: "-14%"},
		},
		Items:     []opsfeedback.FeedbackItem{alphaItem},
		CreatedAt: week.Add(48 * time.Hour),
	})
	if err != nil {
		t.Fatalf("NewWeeklyReport unexpected error: %v", err)
	}
	if len(report.Items) != 1 || len(report.Metrics) != 1 {
		t.Fatalf("unexpected report contents: %+v", report)
	}

	// Cross-BU item inside WeeklyReport must be rejected
	betaParams := sampleFeedbackParams()
	betaParams.ID = "fb-beta-001"
	betaParams.BUID = "bu-beta"
	betaItem, err := opsfeedback.NewFeedbackItem(betaParams)
	if err != nil {
		t.Fatalf("NewFeedbackItem beta: %v", err)
	}
	_, err = opsfeedback.NewWeeklyReport(opsfeedback.NewWeeklyReportParams{
		ID:        "rep-alpha-cross",
		BUID:      "bu-alpha",
		WeekStart: week,
		Title:     "Alpha Weekly Ops Pulse",
		Summary:   "Cross-BU check",
		Items:     []opsfeedback.FeedbackItem{alphaItem, betaItem},
	})
	assertRuleViolation(t, err, "CROSS_BU_FEEDBACK_FORBIDDEN")

	// Duplicate item IDs rejected
	_, err = opsfeedback.NewWeeklyReport(opsfeedback.NewWeeklyReportParams{
		ID:        "rep-alpha-dup",
		BUID:      "bu-alpha",
		WeekStart: week,
		Title:     "Alpha Weekly Ops Pulse",
		Summary:   "Dup check",
		Items:     []opsfeedback.FeedbackItem{alphaItem, alphaItem},
	})
	assertRuleViolation(t, err, "DUPLICATE_FEEDBACK_ID")
}
