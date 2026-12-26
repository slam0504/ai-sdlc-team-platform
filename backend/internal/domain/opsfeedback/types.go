package opsfeedback

import (
	"fmt"
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
)

// Severity enumerates operational feedback urgency levels.
type Severity string

const (
	SeverityLow      Severity = "low"
	SeverityMedium   Severity = "medium"
	SeverityHigh     Severity = "high"
	SeverityCritical Severity = "critical"
)

// IsValid reports whether s is a canonical Severity value.
func (s Severity) IsValid() bool {
	switch s {
	case SeverityLow, SeverityMedium, SeverityHigh, SeverityCritical:
		return true
	default:
		return false
	}
}

// ParseSeverity validates and returns a canonical Severity.
func ParseSeverity(raw string) (Severity, error) {
	s := Severity(strings.TrimSpace(raw))
	if !s.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_FEEDBACK_SEVERITY", "unsupported feedback severity: "+raw)
	}
	return s, nil
}

// Status enumerates operational feedback item lifecycle states.
type Status string

const (
	StatusOpen      Status = "open"
	StatusPlanned   Status = "planned"
	StatusResolved  Status = "resolved"
	StatusDismissed Status = "dismissed"
)

// IsValid reports whether st is a canonical feedback Status.
func (st Status) IsValid() bool {
	switch st {
	case StatusOpen, StatusPlanned, StatusResolved, StatusDismissed:
		return true
	default:
		return false
	}
}

// ParseStatus validates and returns a canonical feedback Status.
func ParseStatus(raw string) (Status, error) {
	st := Status(strings.TrimSpace(raw))
	if !st.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_FEEDBACK_STATUS", "unsupported feedback status: "+raw)
	}
	return st, nil
}

// MetricSnapshot captures a weekly KPI figure and delta inside a WeeklyReport.
type MetricSnapshot struct {
	Name  string
	Value string
	Delta string
}

// PlanSeed carries structured context extracted from a FeedbackItem to launch a Plan in one click.
type PlanSeed struct {
	BUID             string
	SourceFeedbackID string
	Title            string
	Goal             string
	WhyContext       string
	Category         string
	Severity         Severity
}

// NewFeedbackItemParams defines validated inputs for constructing a FeedbackItem.
type NewFeedbackItemParams struct {
	ID            string
	BUID          string
	WeekStart     time.Time
	Source        string
	Category      string
	Severity      Severity
	Title         string
	Summary       string
	MetricDelta   string
	SuggestedGoal string
	Status        Status
	CreatedAt     time.Time
}

// FeedbackItem is the domain value object representing a single operational/market feedback signal.
type FeedbackItem struct {
	ID            string
	BUID          string
	WeekStart     time.Time
	Source        string
	Category      string
	Severity      Severity
	Title         string
	Summary       string
	MetricDelta   string
	SuggestedGoal string
	Status        Status
	CreatedAt     time.Time
}

// NewFeedbackItem validates invariants and constructs a FeedbackItem.
func NewFeedbackItem(p NewFeedbackItemParams) (FeedbackItem, error) {
	status := p.Status
	if status == "" {
		status = StatusOpen
	}
	createdAt := p.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	item := FeedbackItem{
		ID:            strings.TrimSpace(p.ID),
		BUID:          strings.TrimSpace(p.BUID),
		WeekStart:     p.WeekStart.UTC(),
		Source:        strings.TrimSpace(p.Source),
		Category:      strings.TrimSpace(p.Category),
		Severity:      p.Severity,
		Title:         strings.TrimSpace(p.Title),
		Summary:       strings.TrimSpace(p.Summary),
		MetricDelta:   strings.TrimSpace(p.MetricDelta),
		SuggestedGoal: strings.TrimSpace(p.SuggestedGoal),
		Status:        status,
		CreatedAt:     createdAt.UTC(),
	}
	if err := item.Validate(); err != nil {
		return FeedbackItem{}, err
	}
	return item, nil
}

// Validate checks all domain invariants on a FeedbackItem.
func (f FeedbackItem) Validate() error {
	if strings.TrimSpace(f.ID) == "" {
		return ddd.NewRuleViolation("FEEDBACK_ID_REQUIRED", "feedback id is required")
	}
	if err := decision.ValidateBUID(f.BUID); err != nil {
		return err
	}
	if f.WeekStart.IsZero() {
		return ddd.NewRuleViolation("WEEK_START_REQUIRED", "week_start is required")
	}
	if strings.TrimSpace(f.Source) == "" {
		return ddd.NewRuleViolation("FEEDBACK_SOURCE_REQUIRED", "feedback source is required")
	}
	if strings.TrimSpace(f.Category) == "" {
		return ddd.NewRuleViolation("FEEDBACK_CATEGORY_REQUIRED", "feedback category is required")
	}
	if !f.Severity.IsValid() {
		return ddd.NewRuleViolation("INVALID_FEEDBACK_SEVERITY", "unsupported feedback severity: "+string(f.Severity))
	}
	if strings.TrimSpace(f.Title) == "" {
		return ddd.NewRuleViolation("FEEDBACK_TITLE_REQUIRED", "feedback title is required")
	}
	if strings.TrimSpace(f.Summary) == "" {
		return ddd.NewRuleViolation("FEEDBACK_SUMMARY_REQUIRED", "feedback summary is required")
	}
	if !f.Status.IsValid() {
		return ddd.NewRuleViolation("INVALID_FEEDBACK_STATUS", "unsupported feedback status: "+string(f.Status))
	}
	return nil
}

// BuildPlanSeed derives a structured PlanSeed for one-click Plan creation from operational feedback.
func (f FeedbackItem) BuildPlanSeed() (PlanSeed, error) {
	if err := f.Validate(); err != nil {
		return PlanSeed{}, err
	}
	if f.Status == StatusDismissed || f.Status == StatusResolved {
		return PlanSeed{}, ddd.NewRuleViolation(
			"FEEDBACK_CLOSED",
			fmt.Sprintf("cannot start plan from feedback in %s status", f.Status),
		)
	}
	goal := strings.TrimSpace(f.SuggestedGoal)
	if goal == "" {
		goal = strings.TrimSpace(f.Summary)
	}
	why := fmt.Sprintf(
		"OpsFeedback[%s] week=%s source=%s category=%s severity=%s",
		f.ID,
		f.WeekStart.UTC().Format("2006-01-02"),
		f.Source,
		f.Category,
		f.Severity,
	)
	if delta := strings.TrimSpace(f.MetricDelta); delta != "" {
		why += " metric_delta=" + delta
	}
	why += ": " + strings.TrimSpace(f.Summary)

	return PlanSeed{
		BUID:             f.BUID,
		SourceFeedbackID: f.ID,
		Title:            strings.TrimSpace(f.Title),
		Goal:             goal,
		WhyContext:       why,
		Category:         strings.TrimSpace(f.Category),
		Severity:         f.Severity,
	}, nil
}

// MarkPlanned returns a copy of the FeedbackItem transitioned to StatusPlanned.
func (f FeedbackItem) MarkPlanned() (FeedbackItem, error) {
	if err := f.Validate(); err != nil {
		return FeedbackItem{}, err
	}
	if f.Status == StatusDismissed || f.Status == StatusResolved {
		return FeedbackItem{}, ddd.NewRuleViolation("FEEDBACK_CLOSED", "closed feedback cannot transition to planned")
	}
	f.Status = StatusPlanned
	return f, nil
}

// NewWeeklyReportParams defines inputs for constructing a WeeklyReport value object.
type NewWeeklyReportParams struct {
	ID        string
	BUID      string
	WeekStart time.Time
	Title     string
	Summary   string
	Metrics   []MetricSnapshot
	Items     []FeedbackItem
	CreatedAt time.Time
}

// WeeklyReport aggregates a BU's weekly operational metrics and feedback items.
type WeeklyReport struct {
	ID        string
	BUID      string
	WeekStart time.Time
	Title     string
	Summary   string
	Metrics   []MetricSnapshot
	Items     []FeedbackItem
	CreatedAt time.Time
}

// NewWeeklyReport validates BU isolation across all contained FeedbackItems and builds a WeeklyReport.
func NewWeeklyReport(p NewWeeklyReportParams) (WeeklyReport, error) {
	id := strings.TrimSpace(p.ID)
	if id == "" {
		return WeeklyReport{}, ddd.NewRuleViolation("REPORT_ID_REQUIRED", "weekly report id is required")
	}
	if err := decision.ValidateBUID(p.BUID); err != nil {
		return WeeklyReport{}, err
	}
	if p.WeekStart.IsZero() {
		return WeeklyReport{}, ddd.NewRuleViolation("WEEK_START_REQUIRED", "week_start is required")
	}
	title := strings.TrimSpace(p.Title)
	if title == "" {
		return WeeklyReport{}, ddd.NewRuleViolation("REPORT_TITLE_REQUIRED", "weekly report title is required")
	}
	summary := strings.TrimSpace(p.Summary)
	if summary == "" {
		return WeeklyReport{}, ddd.NewRuleViolation("REPORT_SUMMARY_REQUIRED", "weekly report summary is required")
	}

	items := make([]FeedbackItem, 0, len(p.Items))
	seenIDs := make(map[string]struct{}, len(p.Items))
	for _, it := range p.Items {
		if err := it.Validate(); err != nil {
			return WeeklyReport{}, err
		}
		if it.BUID != p.BUID {
			return WeeklyReport{}, ddd.NewRuleViolation("CROSS_BU_FEEDBACK_FORBIDDEN", "feedback item bu_id must match weekly report bu_id")
		}
		if _, dup := seenIDs[it.ID]; dup {
			return WeeklyReport{}, ddd.NewRuleViolation("DUPLICATE_FEEDBACK_ID", "duplicate feedback item id in weekly report: "+it.ID)
		}
		seenIDs[it.ID] = struct{}{}
		items = append(items, it)
	}

	createdAt := p.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	metrics := slices.Clone(p.Metrics)
	if metrics == nil {
		metrics = []MetricSnapshot{}
	}

	return WeeklyReport{
		ID:        id,
		BUID:      p.BUID,
		WeekStart: p.WeekStart.UTC(),
		Title:     title,
		Summary:   summary,
		Metrics:   metrics,
		Items:     items,
		CreatedAt: createdAt.UTC(),
	}, nil
}
