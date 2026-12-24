package gate

import (
	"slices"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
)

// BindingKindSpec declares the expected typed value kind for a gate binding key.
type BindingKindSpec struct {
	Key  string
	Kind BindingKind
}

// DefaultBindingKindSpecs declares the canonical value kinds for the 26 standard gate bindings.
var DefaultBindingKindSpecs = []BindingKindSpec{
	{Key: "affected_paying_customer_count", Kind: BindingKindInt},
	{Key: "spec_manifest", Kind: BindingKindString},
	{Key: "base_commit", Kind: BindingKindString},
	{Key: "plan", Kind: BindingKindString},
	{Key: "risk_policy", Kind: BindingKindString},
	{Key: "permission_manifest", Kind: BindingKindString},
	{Key: "gate2_approval", Kind: BindingKindString},
	{Key: "oracle_surface", Kind: BindingKindString},
	{Key: "expected_red", Kind: BindingKindString},
	{Key: "negative_control", Kind: BindingKindString},
	{Key: "mutation", Kind: BindingKindString},
	{Key: "taskrun_snapshot", Kind: BindingKindString},
	{Key: "implementation_evidence_set", Kind: BindingKindString},
	{Key: "required_check_manifest", Kind: BindingKindString},
	{Key: "review_section", Kind: BindingKindString},
	{Key: "promise_version_digest", Kind: BindingKindString},
	{Key: "impact_graph_digest", Kind: BindingKindString},
	{Key: "why_context_snapshot", Kind: BindingKindString},
	{Key: "customer_migration_plan_digest", Kind: BindingKindString},
	{Key: "erasure_request_id", Kind: BindingKindString},
	{Key: "subject_key_id", Kind: BindingKindString},
	{Key: "legal_basis_digest", Kind: BindingKindString},
	{Key: "target_principal_id", Kind: BindingKindString},
	{Key: "requested_role_diff", Kind: BindingKindString},
	{Key: "requested_bu_scopes", Kind: BindingKindString},
	{Key: "justification_digest", Kind: BindingKindString},
}

var defaultBindingKindMap = func() map[string]BindingKind {
	m := make(map[string]BindingKind, len(DefaultBindingKindSpecs))
	for _, spec := range DefaultBindingKindSpecs {
		m[spec.Key] = spec.Kind
	}
	return m
}()

// DefaultGateTargetTypes declares the compatible target aggregate types for each canonical GateID.
var DefaultGateTargetTypes = map[GateID][]string{
	Gate1:             {decision.AggregateTypeDecisionNode},
	Gate2:             {decision.AggregateTypeDecisionNode},
	GatePromiseChange: {decision.AggregateTypeDecisionNode},
	GateDropCustomer:  {decision.AggregateTypeDecisionNode},
	GateTCA:           {"task_run", decision.AggregateTypeDecisionNode},
	Gate3:             {"task_run", decision.AggregateTypeDecisionNode},
	GateDataErasure:   {"erasure_request"},
	GateRoleGrant:     {"role_grant"},
}

// ExpectedBindingKind returns the default expected BindingKind for key, falling back to BindingKindString.
func ExpectedBindingKind(key string) BindingKind {
	if kind, ok := defaultBindingKindMap[key]; ok {
		return kind
	}
	return BindingKindString
}

// ExpectedBindingKind returns the expected BindingKind for key using r.BindingKinds overrides
// if present, falling back to DefaultBindingKindSpecs (and BindingKindString for unknown keys).
func (r PolicyRule) ExpectedBindingKind(key string) BindingKind {
	if len(r.BindingKinds) > 0 {
		if kind, ok := r.BindingKinds[key]; ok && kind != "" {
			return kind
		}
	}
	return ExpectedBindingKind(key)
}

// EffectiveAllowedTargetTypes returns r.AllowedTargetTypes if configured,
// otherwise falling back to DefaultGateTargetTypes[r.GateID].
func (r PolicyRule) EffectiveAllowedTargetTypes() []string {
	if len(r.AllowedTargetTypes) > 0 {
		return slices.Clone(r.AllowedTargetTypes)
	}
	return slices.Clone(DefaultGateTargetTypes[r.GateID])
}

// IsTargetTypeCompatible reports whether targetType is permitted for this PolicyRule.
func (r PolicyRule) IsTargetTypeCompatible(targetType string) bool {
	return slices.Contains(r.EffectiveAllowedTargetTypes(), targetType)
}

// IsCompatibleGateTarget reports whether targetType is permitted for rule (or gateID defaults).
func IsCompatibleGateTarget(rule PolicyRule, targetType string) bool {
	return rule.IsTargetTypeCompatible(targetType)
}
