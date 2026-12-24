package policy_test

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/policy"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
)

func TestParseGateMatrix_EquivalenceAndExtendBindingAndTargetTypes(t *testing.T) {
	yamlPath := filepath.Join("..", "..", "..", "..", "policy", "gate-signoff-matrix.yaml")

	directMatrix, err := policy.LoadGateMatrix(yamlPath)
	if err != nil {
		t.Fatalf("LoadGateMatrix: %v", err)
	}
	loaderMatrix, err := policy.NewFilePolicyLoader(yamlPath).Load(context.Background())
	if err != nil {
		t.Fatalf("FilePolicyLoader.Load: %v", err)
	}
	if !reflect.DeepEqual(directMatrix, loaderMatrix) {
		t.Fatal("FilePolicyLoader.Load output differs from LoadGateMatrix")
	}

	// Default matrix omits binding_types and allowed_target_types -> falls back to domain defaults.
	dropRule, ok := directMatrix.RuleFor(gate.GateDropCustomer)
	if !ok {
		t.Fatal("missing drop_paying_customer rule")
	}
	if got := dropRule.ExpectedBindingKind("affected_paying_customer_count"); got != gate.BindingKindInt {
		t.Fatalf("dropRule ExpectedBindingKind(affected_paying_customer_count) = %q, want int", got)
	}
	if !dropRule.IsTargetTypeCompatible(decision.AggregateTypeDecisionNode) || dropRule.IsTargetTypeCompatible("task_run") {
		t.Fatalf("unexpected default target compatibility for drop_paying_customer: %v", dropRule.EffectiveAllowedTargetTypes())
	}

	// Extended YAML overrides binding_types (matrix + per-gate) and allowed_target_types.
	customYAML := []byte(`
default_decision: deny
agent_can_approve_gate: false
platform_admin_business_signoff: false
auditor_read_only: true
binding_types:
  matrix_counter: int
gates:
  Gate1:
    category: business_engineering
    display_name: Gate1 Extended
    required_roles: [builder]
    min_approvers: 1
    forbid_author_approval: true
    expiry: 24h
    bindings: [spec_manifest, matrix_counter, gate_score]
    binding_types:
      gate_score: int
      matrix_counter: string
    allowed_target_types: [decision_node, task_run]
`)
	extMatrix, err := policy.ParseGateMatrix(customYAML)
	if err != nil {
		t.Fatalf("ParseGateMatrix(extended): %v", err)
	}
	g1, ok := extMatrix.RuleFor(gate.Gate1)
	if !ok {
		t.Fatal("missing Gate1 in extended matrix")
	}
	if got := g1.ExpectedBindingKind("gate_score"); got != gate.BindingKindInt {
		t.Fatalf("g1 ExpectedBindingKind(gate_score) = %q, want int", got)
	}
	if got := g1.ExpectedBindingKind("matrix_counter"); got != gate.BindingKindString {
		t.Fatalf("g1 ExpectedBindingKind(matrix_counter) = %q, want string (gate override)", got)
	}
	if got := g1.ExpectedBindingKind("affected_paying_customer_count"); got != gate.BindingKindInt {
		t.Fatalf("g1 ExpectedBindingKind(default) = %q, want int fallback", got)
	}
	if !slices.Equal(g1.EffectiveAllowedTargetTypes(), []string{"decision_node", "task_run"}) {
		t.Fatalf("g1 EffectiveAllowedTargetTypes = %v, want [decision_node task_run]", g1.EffectiveAllowedTargetTypes())
	}
	if !g1.IsTargetTypeCompatible("task_run") {
		t.Fatal("g1 should allow task_run via allowed_target_types override")
	}

	// Invalid binding kind fails closed.
	if _, err := policy.ParseGateMatrix([]byte(`
default_decision: deny
binding_types:
  bad_key: float64
gates: {}
`)); err == nil {
		t.Fatal("expected error for unsupported binding_types value")
	}
}

type stubPolicyLoader struct {
	matrix gate.PolicyMatrix
}

func (s stubPolicyLoader) Load(context.Context) (gate.PolicyMatrix, error) {
	return s.matrix, nil
}

func TestPolicyLoader_Swap(t *testing.T) {
	var loader policy.PolicyLoader = stubPolicyLoader{
		matrix: gate.PolicyMatrix{
			DefaultDecision: "deny",
			Rules: map[gate.GateID]gate.PolicyRule{
				gate.Gate1: {
					GateID:             gate.Gate1,
					AllowedTargetTypes: []string{"custom_target"},
				},
			},
		},
	}
	m, err := loader.Load(context.Background())
	if err != nil {
		t.Fatalf("stub PolicyLoader.Load: %v", err)
	}
	r, ok := m.RuleFor(gate.Gate1)
	if !ok || !r.IsTargetTypeCompatible("custom_target") {
		t.Fatalf("swapped PolicyLoader returned unexpected rule: %+v", r)
	}
}
