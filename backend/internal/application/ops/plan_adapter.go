package ops

import (
	"context"
	"strings"

	planapp "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	ports "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/opsfeedback"
)

type planServiceCreator struct {
	svc *planapp.Service
}

// NewPlanServiceCreator adapts *plan.Service to ports/opsfeedback.PlanCreator.
func NewPlanServiceCreator(svc *planapp.Service) ports.PlanCreator {
	if svc == nil {
		panic("application/ops: NewPlanServiceCreator svc must not be nil")
	}
	return &planServiceCreator{svc: svc}
}

// CreatePlan maps operational feedback context into a plan.CreatePlanCommand and invokes *plan.Service.CreatePlan.
func (c *planServiceCreator) CreatePlan(ctx context.Context, in ports.CreatePlanInput) (*plan.Plan, error) {
	goal := strings.TrimSpace(in.Goal)
	if why := strings.TrimSpace(in.WhyContext); why != "" {
		if goal == "" {
			goal = why
		} else if !strings.Contains(goal, why) {
			goal = goal + "\n\nWhyContext: " + why
		}
	}

	return c.svc.CreatePlan(ctx, planapp.CreatePlanCommand{
		Principal:        in.Principal,
		BUID:             in.BUID,
		Title:            in.Title,
		Goal:             goal,
		VisibilityGroup:  in.VisibilityGroup,
		SourceFeedbackID: in.SourceFeedbackID,
	})
}
