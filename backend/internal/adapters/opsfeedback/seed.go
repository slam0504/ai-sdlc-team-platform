package opsfeedback

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/opsfeedback"
	ports "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/opsfeedback"
)

var defaultSeedBUIDs = []string{"bu-alpha", "bu-beta"}

// SeedOperationsFeedback idempotently seeds deterministic weekly ops reports and feedback items
// for development environments. Re-running produces zero duplicates and preserves existing item statuses.
func SeedOperationsFeedback(ctx context.Context, repo ports.Repository, buIDs ...string) error {
	if repo == nil {
		return errors.New("opsfeedback seed: repository must not be nil")
	}
	targets := normalizeSeedBUIDs(buIDs)
	for _, buID := range targets {
		if err := decision.ValidateBUID(buID); err != nil {
			return fmt.Errorf("opsfeedback seed invalid bu_id %q: %w", buID, err)
		}
		report, err := buildSeedReportForBU(buID)
		if err != nil {
			return fmt.Errorf("opsfeedback seed build report for %s: %w", buID, err)
		}
		existing, err := repo.ListWeeklyReports(ctx, buID)
		if err != nil {
			return fmt.Errorf("opsfeedback seed list existing for %s: %w", buID, err)
		}
		if hasConflictingWeekReport(report, existing) {
			continue
		}
		if err := repo.UpsertWeeklyReport(ctx, report); err != nil {
			return fmt.Errorf("opsfeedback seed upsert report for %s: %w", buID, err)
		}
	}
	return nil
}

func normalizeSeedBUIDs(buIDs []string) []string {
	if len(buIDs) == 0 {
		return slices.Clone(defaultSeedBUIDs)
	}
	seen := make(map[string]struct{}, len(buIDs))
	out := make([]string, 0, len(buIDs))
	for _, raw := range buIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return slices.Clone(defaultSeedBUIDs)
	}
	return out
}

func hasConflictingWeekReport(seed domain.WeeklyReport, existing []domain.WeeklyReport) bool {
	for _, rep := range existing {
		if rep.WeekStart.UTC().Equal(seed.WeekStart.UTC()) && rep.ID != seed.ID {
			// Avoid violating uq_ops_feedback_reports_bu_week when another report already owns this week.
			return true
		}
	}
	return false
}

func buildSeedReportForBU(buID string) (domain.WeeklyReport, error) {
	weekStart := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	reportID := fmt.Sprintf("rep-%s-2026w52", buID)

	type itemSpec struct {
		suffix        string
		source        string
		category      string
		severity      domain.Severity
		title         string
		summary       string
		metricDelta   string
		suggestedGoal string
		offsetHours   time.Duration
	}

	var (
		repTitle   string
		repSummary string
		metrics    []domain.MetricSnapshot
		specs      []itemSpec
	)

	switch buID {
	case "bu-alpha":
		repTitle = "Alpha Weekly Operations Pulse (2026-W52)"
		repSummary = "Enterprise trial activation dipped at SAML setup while API p99 latency crept near SLA threshold."
		metrics = []domain.MetricSnapshot{
			{Name: "Trial Activation", Value: "62%", Delta: "-14%"},
			{Name: "API P99 Latency", Value: "245ms", Delta: "+18%"},
			{Name: "Support Escalations", Value: "19", Delta: "+5"},
		}
		specs = []itemSpec{
			{
				suffix:        "001",
				source:        "support_ticket",
				category:      "onboarding_friction",
				severity:      domain.SeverityHigh,
				title:         "Enterprise SSO setup drops at SAML metadata upload",
				summary:       "14% of enterprise trials stall during SAML certificate validation without actionable error hints.",
				metricDelta:   "-14% trial-to-paid",
				suggestedGoal: "Streamline SAML metadata pre-flight validation and preserve enterprise SLA onboarding promises",
				offsetHours:   12,
			},
			{
				suffix:        "002",
				source:        "telemetry_alert",
				category:      "sla_reliability",
				severity:      domain.SeverityCritical,
				title:         "Webhook dispatch queue p99 exceeds 99.9% SLA budget",
				summary:       "Burst tenant imports trigger retry storms on shared delivery workers.",
				metricDelta:   "+18% p99 latency",
				suggestedGoal: "Isolate bulk webhook queues and tighten delivery SLA observability",
				offsetHours:   24,
			},
		}
	case "bu-beta":
		repTitle = "Beta Weekly Operations Pulse (2026-W52)"
		repSummary = "Pilot design partners report permission confusion on sandbox workspace resets."
		metrics = []domain.MetricSnapshot{
			{Name: "Pilot Weekly Active Teams", Value: "14", Delta: "+2"},
			{Name: "Sandbox Reset Failures", Value: "4", Delta: "+3"},
		}
		specs = []itemSpec{
			{
				suffix:        "001",
				source:        "customer_interview",
				category:      "pilot_usability",
				severity:      domain.SeverityMedium,
				title:         "Beta pilot sandbox reset lacks dry-run impact summary",
				summary:       "Design partners hesitate to reset test graphs without previewing dependent API keys.",
				metricDelta:   "+3 reset tickets",
				suggestedGoal: "Add pre-reset impact preview for Beta sandbox environments",
				offsetHours:   16,
			},
		}
	default:
		repTitle = fmt.Sprintf("%s Weekly Operations Pulse (2026-W52)", buID)
		repSummary = fmt.Sprintf("Operational telemetry and customer feedback summary for %s.", buID)
		metrics = []domain.MetricSnapshot{
			{Name: "Weekly Active Accounts", Value: "100%", Delta: "0%"},
		}
		specs = []itemSpec{
			{
				suffix:        "001",
				source:        "ops_review",
				category:      "reliability",
				severity:      domain.SeverityMedium,
				title:         fmt.Sprintf("Review weekly operational reliability backlog for %s", buID),
				summary:       fmt.Sprintf("Recurring operational alerts in %s require structured decision planning.", buID),
				metricDelta:   "+2 incidents",
				suggestedGoal: fmt.Sprintf("Address recurring operational alerts in %s", buID),
				offsetHours:   12,
			},
		}
	}

	items := make([]domain.FeedbackItem, 0, len(specs))
	for _, sp := range specs {
		it, err := domain.NewFeedbackItem(domain.NewFeedbackItemParams{
			ID:            fmt.Sprintf("fb-%s-%s", buID, sp.suffix),
			BUID:          buID,
			WeekStart:     weekStart,
			Source:        sp.source,
			Category:      sp.category,
			Severity:      sp.severity,
			Title:         sp.title,
			Summary:       sp.summary,
			MetricDelta:   sp.metricDelta,
			SuggestedGoal: sp.suggestedGoal,
			Status:        domain.StatusOpen,
			CreatedAt:     weekStart.Add(sp.offsetHours * time.Hour),
		})
		if err != nil {
			return domain.WeeklyReport{}, err
		}
		items = append(items, it)
	}

	return domain.NewWeeklyReport(domain.NewWeeklyReportParams{
		ID:        reportID,
		BUID:      buID,
		WeekStart: weekStart,
		Title:     repTitle,
		Summary:   repSummary,
		Metrics:   metrics,
		Items:     items,
		CreatedAt: weekStart.Add(36 * time.Hour),
	})
}
