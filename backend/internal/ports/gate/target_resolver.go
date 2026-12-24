package gate

import (
	"context"

	domaingate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// OpenTargetInput carries target metadata needed to validate and attach a GateDecision.
type OpenTargetInput struct {
	BUID                   string
	GateID                 domaingate.GateID
	TargetAggregateType    string
	TargetAggregateID      string
	TargetAggregateVersion int64
	Bindings               []domaingate.BindingEntry
	Principal              identity.Principal
	Actor                  identity.Actor
	FallbackAuthorUserID   string
}

// TargetResolution returns the resolved author identity for SoD tracking when opening a Gate.
type TargetResolution struct {
	AuthorUserID string
}

// DriftCheckResult reports whether a pending Gate's target aggregate has drifted.
type DriftCheckResult struct {
	Drifted bool
	Reason  string
}

// TargetResolver isolates target-specific validation, SoD author resolution, and drift checks
// across gate target types (e.g., decision_node, role_grant, task_run, erasure_request).
type TargetResolver interface {
	SupportsTargetType(targetType string) bool
	ValidateAndResolveOpen(ctx context.Context, in OpenTargetInput) (TargetResolution, error)
	ResolveExcludedAuthors(ctx context.Context, buID, targetType, targetID string, targetVersion int64, storedAuthorID string) ([]string, error)
	CheckDrift(ctx context.Context, buID string, gd *domaingate.GateDecision) (DriftCheckResult, error)
}
