package planai

import (
	"context"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
)

// GenerateRequest carries the clarification state and ACL-filtered knowledge context to a Plan Consultant.
type GenerateRequest struct {
	PlanID            string
	BUID              string
	Title             string
	Goal              string
	DomainPack        plan.DomainPack
	Layer             plan.Layer
	FinalizeOnly      bool
	ExistingQuestions []plan.Question
	ExistingAnswers   []plan.Answer
	ExistingDrafts    []plan.NodeDraft
	ApprovedContext   []collab.KnowledgeChunk
	SourceFeedbackID  string
}

// GenerateResult contains the generated interview questions and structured decision node drafts.
type GenerateResult struct {
	Questions  []plan.Question
	NodeDrafts []plan.NodeDraft
	Provider   string
	Model      string
}

// Consultant is the vendor-agnostic port for generating Plan clarification questions and NodeDrafts.
type Consultant interface {
	Generate(ctx context.Context, req GenerateRequest) (GenerateResult, error)
}

// Registry resolves a named Plan Consultant configured via environment/config.
type Registry interface {
	Register(name string, consultant Consultant) error
	Resolve(name string) (Consultant, error)
	Names() []string
}
