package opsfeedback

import (
	"context"
	"errors"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/opsfeedback"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
)

// ErrNotFound indicates a requested weekly report or feedback item does not exist within the scoped BU.
var ErrNotFound = errors.New("opsfeedback: not found")

// Repository abstracts persistence or external BI/ticketing systems for operational weekly reports and feedback.
type Repository interface {
	ListWeeklyReports(ctx context.Context, buID string) ([]domain.WeeklyReport, error)
	GetFeedbackItem(ctx context.Context, buID, itemID string) (domain.FeedbackItem, error)
	UpsertWeeklyReport(ctx context.Context, report domain.WeeklyReport) error
	MarkFeedbackLinkedToPlan(ctx context.Context, buID, itemID, planID string) error
}

// CreatePlanInput carries structured context derived from operational feedback to initiate a Plan.
type CreatePlanInput struct {
	Principal        identity.Principal
	BUID             string
	Title            string
	Goal             string
	WhyContext       string
	VisibilityGroup  string
	SourceFeedbackID string
}

// PlanCreator decouples application/ops from concrete Plan creation implementations.
type PlanCreator interface {
	CreatePlan(ctx context.Context, in CreatePlanInput) (*plan.Plan, error)
}
