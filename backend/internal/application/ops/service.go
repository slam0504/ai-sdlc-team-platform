package ops

import (
	"context"
	"errors"
	"slices"
	"strings"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/opsfeedback"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	ports "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/opsfeedback"
)

// Service orchestrates BU-scoped operational weekly reports and one-click Plan launches from feedback.
type Service struct {
	repo  ports.Repository
	plans ports.PlanCreator
}

// NewService constructs an ops.Service via constructor injection.
func NewService(repo ports.Repository, plans ports.PlanCreator) *Service {
	if repo == nil {
		panic("application/ops: NewService repo must not be nil")
	}
	if plans == nil {
		panic("application/ops: NewService plans must not be nil")
	}
	return &Service{repo: repo, plans: plans}
}

// ListWeeklyReports returns weekly operational reports strictly scoped to buID after verifying BU membership.
func (s *Service) ListWeeklyReports(ctx context.Context, caller identity.Principal, buID string) ([]domain.WeeklyReport, error) {
	if err := validateReadPrincipal(caller, buID); err != nil {
		return nil, err
	}
	reports, err := s.repo.ListWeeklyReports(ctx, buID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.WeeklyReport, 0, len(reports))
	for _, r := range reports {
		if r.BUID != buID {
			return nil, errorsx.New(errorsx.CodeForbidden, "cross-BU weekly report access forbidden")
		}
		for _, it := range r.Items {
			if it.BUID != buID {
				return nil, errorsx.New(errorsx.CodeForbidden, "cross-BU feedback item access forbidden")
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// StartPlanFromFeedback validates write authority & BU scope, derives a PlanSeed, creates a Plan, and links the feedback item.
func (s *Service) StartPlanFromFeedback(ctx context.Context, caller identity.Principal, buID, feedbackID, visibilityGroup string) (*plan.Plan, error) {
	if err := validateWritePrincipal(caller, buID); err != nil {
		return nil, err
	}
	cleanFeedbackID := strings.TrimSpace(feedbackID)
	if cleanFeedbackID == "" {
		return nil, ddd.NewRuleViolation("FEEDBACK_ID_REQUIRED", "feedback_id is required")
	}
	cleanVisGroup := strings.TrimSpace(visibilityGroup)
	if cleanVisGroup != "" && !slices.Contains(caller.Groups, cleanVisGroup) {
		return nil, errorsx.New(errorsx.CodeForbidden, "visibility_group is outside caller groups")
	}

	item, err := s.repo.GetFeedbackItem(ctx, buID, cleanFeedbackID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return nil, errorsx.Wrap(errorsx.CodeNotFound, "feedback item not found", err)
		}
		return nil, err
	}
	if item.BUID != buID {
		return nil, errorsx.New(errorsx.CodeForbidden, "cross-BU feedback item access forbidden")
	}

	seed, err := item.BuildPlanSeed()
	if err != nil {
		return nil, err
	}

	createdPlan, err := s.plans.CreatePlan(ctx, ports.CreatePlanInput{
		Principal:        caller,
		BUID:             buID,
		Title:            seed.Title,
		Goal:             seed.Goal,
		WhyContext:       seed.WhyContext,
		VisibilityGroup:  cleanVisGroup,
		SourceFeedbackID: seed.SourceFeedbackID,
	})
	if err != nil {
		return nil, err
	}
	if createdPlan == nil || strings.TrimSpace(createdPlan.ID) == "" {
		return nil, errorsx.New(errorsx.CodeInternal, "plan creator returned empty plan")
	}
	if createdPlan.BUID != buID {
		return nil, errorsx.New(errorsx.CodeForbidden, "created plan BU mismatch")
	}

	if err := s.repo.MarkFeedbackLinkedToPlan(ctx, buID, item.ID, createdPlan.ID); err != nil {
		return nil, err
	}
	return createdPlan, nil
}

func validateReadPrincipal(p identity.Principal, buID string) error {
	if err := decision.ValidateBUID(buID); err != nil {
		return err
	}
	if strings.TrimSpace(p.UserID) == "" {
		return errorsx.New(errorsx.CodeForbidden, "principal user_id is required")
	}
	if p.IsAgent {
		return errorsx.New(errorsx.CodeForbidden, "agents cannot access ops feedback")
	}
	if p.HasRole(identity.RolePlatformAdmin) || p.OwnerHasRole(identity.RolePlatformAdmin) {
		return errorsx.New(errorsx.CodeForbidden, "platform_admin cannot access business ops feedback")
	}
	if !collab.HasReadableBusinessRole(p.Roles) || !p.CanAccessBU(buID) {
		return errorsx.New(errorsx.CodeForbidden, "principal lacks readable BU scope for ops feedback")
	}
	return nil
}

func validateWritePrincipal(p identity.Principal, buID string) error {
	if err := validateReadPrincipal(p, buID); err != nil {
		return err
	}
	if p.HasRole(identity.RoleAuditor) || p.OwnerHasRole(identity.RoleAuditor) {
		return errorsx.New(errorsx.CodeForbidden, "auditor cannot start plan from ops feedback")
	}
	if !hasWritableBusinessRole(p.Roles) {
		return errorsx.New(errorsx.CodeForbidden, "principal lacks writeable role for ops feedback")
	}
	return nil
}

func hasWritableBusinessRole(roles []identity.Role) bool {
	for _, r := range roles {
		if r.CanApproveBusinessGate() {
			return true
		}
	}
	return false
}
