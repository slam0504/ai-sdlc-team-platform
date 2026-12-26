package planai

import (
	"context"
	"fmt"
	"strings"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planai"
)

const defaultMockModel = "mock-plan-consultant-v1"

// MockConsultant provides deterministic offline three-tier Plan interview questions and NodeDrafts.
type MockConsultant struct {
	model string
}

// NewMockConsultant constructs a deterministic MockConsultant.
func NewMockConsultant(model string) *MockConsultant {
	clean := strings.TrimSpace(model)
	if clean == "" {
		clean = defaultMockModel
	}
	return &MockConsultant{model: clean}
}

func (m *MockConsultant) Generate(ctx context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
	if err := ctx.Err(); err != nil {
		return planai.GenerateResult{}, err
	}
	if !req.Layer.IsValid() {
		return planai.GenerateResult{}, fmt.Errorf("planai mock: invalid layer %q", req.Layer)
	}

	prefix := strings.TrimSpace(req.PlanID)
	if prefix == "" {
		prefix = "plan"
	}
	existingQ := make(map[string]bool, len(req.ExistingQuestions))
	for _, q := range req.ExistingQuestions {
		existingQ[q.ID] = true
	}

	var questions []plan.Question
	if !req.FinalizeOnly {
		questions = buildMockQuestions(prefix, req.Layer, req.Title, existingQ)
	}
	drafts := buildMockDrafts(prefix, req)

	return planai.GenerateResult{
		Questions:  questions,
		NodeDrafts: drafts,
		Provider:   "mock",
		Model:      m.model,
	}, nil
}

func buildMockQuestions(prefix string, layer plan.Layer, title string, existing map[string]bool) []plan.Question {
	topic := strings.TrimSpace(title)
	if topic == "" {
		topic = "planned initiative"
	}

	var candidates []plan.Question
	switch layer {
	case plan.LayerBusiness:
		candidates = []plan.Question{
			{
				ID:     fmt.Sprintf("%s-q-biz-1", prefix),
				Layer:  plan.LayerBusiness,
				Prompt: fmt.Sprintf("Which customer segments and revenue commitments are impacted by %s?", topic),
				Options: []plan.Option{
					{ID: "smb", Label: "SMB Self-Serve", Description: "Standard self-serve tier"},
					{ID: "ent", Label: "Enterprise Contract", Description: "Custom SLA & committed accounts"},
					{ID: "trial", Label: "Free / Trial", Description: "Non-paying evaluation accounts"},
				},
				AllowMultiSelect: true,
				AllowOther:       true,
				TargetRole:       "seller",
				Required:         true,
				Status:           plan.QuestionPending,
			},
			{
				ID:     fmt.Sprintf("%s-q-biz-2", prefix),
				Layer:  plan.LayerBusiness,
				Prompt: "Which business outcome priority governs this change?",
				Options: []plan.Option{
					{ID: "retention", Label: "Retention & SLA Trust", Description: "Protect active customer guarantees"},
					{ID: "expansion", Label: "New Revenue Expansion", Description: "Unlock new tier adoption"},
				},
				AllowMultiSelect: false,
				AllowOther:       true,
				TargetRole:       "bu_owner",
				Required:         false,
				Status:           plan.QuestionPending,
			},
		}
	case plan.LayerProduct:
		candidates = []plan.Question{
			{
				ID:     fmt.Sprintf("%s-q-prod-1", prefix),
				Layer:  plan.LayerProduct,
				Prompt: fmt.Sprintf("Which rollout channels and operational safeguards are needed for %s?", topic),
				Options: []plan.Option{
					{ID: "canary", Label: "Canary Opt-In", Description: "Gradual cohort activation"},
					{ID: "ga", Label: "General Availability", Description: "Full BU rollout"},
					{ID: "runbook", Label: "Ops Support Runbook", Description: "Updated weekly ops playbook"},
				},
				AllowMultiSelect: true,
				AllowOther:       true,
				TargetRole:       "operations",
				Required:         true,
				Status:           plan.QuestionPending,
			},
			{
				ID:     fmt.Sprintf("%s-q-prod-2", prefix),
				Layer:  plan.LayerProduct,
				Prompt: "How should customer-facing offer packaging be updated?",
				Options: []plan.Option{
					{ID: "keep_tier", Label: "Keep Current Tiers", Description: "No pricing table changes"},
					{ID: "new_addon", Label: "Add-On Packaging", Description: "Introduce optional capability pack"},
				},
				AllowMultiSelect: false,
				AllowOther:       true,
				TargetRole:       "bu_owner",
				Required:         false,
				Status:           plan.QuestionPending,
			},
		}
	case plan.LayerTechnical:
		candidates = []plan.Question{
			{
				ID:     fmt.Sprintf("%s-q-tech-1", prefix),
				Layer:  plan.LayerTechnical,
				Prompt: fmt.Sprintf("Which technical components must change to deliver %s?", topic),
				Options: []plan.Option{
					{ID: "api", Label: "HTTP / API Contract", Description: "Versioned REST endpoint changes"},
					{ID: "database", Label: "PostgreSQL Schema", Description: "Idempotent migration and indexes"},
					{ID: "integration", Label: "External Integration", Description: "Webhook or downstream sync"},
				},
				AllowMultiSelect: true,
				AllowOther:       true,
				TargetRole:       "builder",
				Required:         true,
				Status:           plan.QuestionPending,
			},
			{
				ID:     fmt.Sprintf("%s-q-tech-2", prefix),
				Layer:  plan.LayerTechnical,
				Prompt: "Select verification strategy before release:",
				Options: []plan.Option{
					{ID: "contract_test", Label: "Contract + E2E Tests", Description: "Automated regression and race suite"},
					{ID: "shadow_rollout", Label: "Shadow Validation", Description: "Verify telemetry without user impact"},
				},
				AllowMultiSelect: true,
				AllowOther:       false,
				TargetRole:       "builder",
				Required:         false,
				Status:           plan.QuestionPending,
			},
		}
	}

	out := make([]plan.Question, 0, len(candidates))
	for _, q := range candidates {
		if !existing[q.ID] {
			out = append(out, q)
		}
	}
	return out
}

func buildMockDrafts(prefix string, req planai.GenerateRequest) []plan.NodeDraft {
	topic := strings.TrimSpace(req.Title)
	if topic == "" {
		topic = "Planned Initiative"
	}
	why := fmt.Sprintf("Derived from %s layer clarification (%d answers, %d context nodes)",
		req.Layer, len(req.ExistingAnswers), len(req.ApprovedContext))
	if req.SourceFeedbackID != "" {
		why += fmt.Sprintf(" linked to feedback %s", req.SourceFeedbackID)
	}

	goalDraftID := fmt.Sprintf("%s-draft-goal", prefix)
	promiseDraftID := fmt.Sprintf("%s-draft-promise", prefix)
	specDraftID := fmt.Sprintf("%s-draft-spec", prefix)

	goalEdges := []plan.DraftEdge{}
	if len(req.ApprovedContext) > 0 && strings.TrimSpace(req.ApprovedContext[0].NodeID) != "" {
		goalEdges = append(goalEdges, plan.DraftEdge{
			TargetNodeID: req.ApprovedContext[0].NodeID,
			EdgeType:     decision.EdgeSupports,
		})
	}

	// Always include one low-risk node and one high-risk node; add technical spec in technical layer.
	drafts := []plan.NodeDraft{
		{
			ID:                    goalDraftID,
			Title:                 fmt.Sprintf("%s Delivery Goal", topic),
			NodeType:              decision.NodeGoal,
			Summary:               fmt.Sprintf("Establish measurable milestones for %s.", topic),
			WhyContext:            why,
			Operation:             plan.OperationUpsert,
			ActivePayingCustomers: 0,
			ImpactEdges:           goalEdges,
		},
		{
			ID:                    promiseDraftID,
			Title:                 fmt.Sprintf("%s Customer SLA Promise", topic),
			NodeType:              decision.NodePromise,
			Summary:               fmt.Sprintf("Commit customer-facing availability and rollout guarantees for %s.", topic),
			WhyContext:            why,
			Operation:             plan.OperationUpsert,
			ActivePayingCustomers: 12,
			ImpactEdges: []plan.DraftEdge{
				{TargetNodeID: goalDraftID, EdgeType: decision.EdgeSupports},
			},
		},
	}

	if req.Layer == plan.LayerProduct || req.Layer == plan.LayerTechnical {
		drafts = append(drafts, plan.NodeDraft{
			ID:                    fmt.Sprintf("%s-draft-feature", prefix),
			Title:                 fmt.Sprintf("%s Rollout Mechanism", topic),
			NodeType:              decision.NodeFeature,
			Summary:               fmt.Sprintf("Configure progressive rollout controls for %s.", topic),
			WhyContext:            why,
			Operation:             plan.OperationUpsert,
			ActivePayingCustomers: 0,
			ImpactEdges: []plan.DraftEdge{
				{TargetNodeID: promiseDraftID, EdgeType: decision.EdgeSupports},
			},
		})
	}
	if req.Layer == plan.LayerTechnical {
		drafts = append(drafts, plan.NodeDraft{
			ID:                    specDraftID,
			Title:                 fmt.Sprintf("%s Technical Spec", topic),
			NodeType:              decision.NodeSpec,
			Summary:               fmt.Sprintf("Define API contracts, persistence invariants, and verification gates for %s.", topic),
			WhyContext:            why,
			Operation:             plan.OperationUpsert,
			ActivePayingCustomers: 0,
			ImpactEdges: []plan.DraftEdge{
				{TargetNodeID: promiseDraftID, EdgeType: decision.EdgeImplements},
			},
		})
	}

	return drafts
}

var _ planai.Consultant = (*MockConsultant)(nil)
