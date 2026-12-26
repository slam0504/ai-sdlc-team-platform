package plan

import (
	"slices"
	"testing"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
)

func TestGateMapping_DeclarativeMatrix(t *testing.T) {
	t.Run("drop_paying_customer takes precedence when active_paying_customers > 0 and op is drop", func(t *testing.T) {
		for _, nt := range []decision.NodeType{
			decision.NodePromise,
			decision.NodeOffer,
			decision.NodeSegment,
			decision.NodeFeature,
			decision.NodeSpec,
			decision.NodeAPI,
		} {
			spec, err := ResolveHighRiskGate(nt, domain.OperationDrop, 12)
			if err != nil {
				t.Fatalf("ResolveHighRiskGate(%s, drop, 12) error: %v", nt, err)
			}
			if !spec.RequiresGate || spec.GateID != gate.GateDropCustomer {
				t.Fatalf("nodeType=%s: got RequiresGate=%v GateID=%s, want drop_paying_customer", nt, spec.RequiresGate, spec.GateID)
			}
			if spec.MinApprovers != 2 || !spec.ForbidAuthorApproval {
				t.Fatalf("drop_paying_customer SoD mismatch: min=%d forbidAuthor=%v", spec.MinApprovers, spec.ForbidAuthorApproval)
			}
			if !slices.Equal(spec.RequiredRoles, []identity.Role{identity.RoleSeller, identity.RoleBUOwner}) {
				t.Fatalf("unexpected required_roles: %v", spec.RequiredRoles)
			}
			if !slices.Equal(spec.MandatoryRoles, []identity.Role{identity.RoleSeller}) {
				t.Fatalf("unexpected mandatory_roles: %v", spec.MandatoryRoles)
			}
		}
	})

	t.Run("promise, offer, segment, and paying-customer promoted non-engineering types map to promise_change", func(t *testing.T) {
		cases := []struct {
			nodeType decision.NodeType
			op       domain.DraftOperation
			paying   int
		}{
			{decision.NodePromise, domain.OperationUpsert, 0},
			{decision.NodePromise, domain.OperationUpsert, 5},
			{decision.NodePromise, domain.OperationDrop, 0},
			{decision.NodeOffer, domain.OperationUpsert, 0},
			{decision.NodeSegment, domain.OperationUpsert, 0},
			{decision.NodeFeature, domain.OperationUpsert, 3},
			{decision.NodeGoal, domain.OperationUpsert, 1},
			{decision.NodeChannel, domain.OperationUpsert, 10},
		}
		for _, tc := range cases {
			spec, err := ResolveHighRiskGate(tc.nodeType, tc.op, tc.paying)
			if err != nil {
				t.Fatalf("ResolveHighRiskGate(%s, %s, %d) error: %v", tc.nodeType, tc.op, tc.paying, err)
			}
			if !spec.RequiresGate || spec.GateID != gate.GatePromiseChange {
				t.Fatalf("case (%s,%s,%d): got RequiresGate=%v GateID=%s, want promise_change", tc.nodeType, tc.op, tc.paying, spec.RequiresGate, spec.GateID)
			}
			if spec.MinApprovers != 1 || !spec.ForbidAuthorApproval {
				t.Fatalf("promise_change SoD mismatch: min=%d forbidAuthor=%v", spec.MinApprovers, spec.ForbidAuthorApproval)
			}
			if !slices.Equal(spec.RequiredRoles, []identity.Role{identity.RoleSeller, identity.RoleBUOwner}) {
				t.Fatalf("unexpected required_roles: %v", spec.RequiredRoles)
			}
		}
	})

	t.Run("spec, api, database, integration, build map to Gate1", func(t *testing.T) {
		for _, nt := range []decision.NodeType{
			decision.NodeSpec,
			decision.NodeAPI,
			decision.NodeDatabase,
			decision.NodeIntegration,
			decision.NodeBuild,
		} {
			for _, paying := range []int{0, 4} {
				spec, err := ResolveHighRiskGate(nt, domain.OperationUpsert, paying)
				if err != nil {
					t.Fatalf("ResolveHighRiskGate(%s, upsert, %d) error: %v", nt, paying, err)
				}
				if !spec.RequiresGate || spec.GateID != gate.Gate1 {
					t.Fatalf("nodeType=%s paying=%d: got RequiresGate=%v GateID=%s, want Gate1", nt, paying, spec.RequiresGate, spec.GateID)
				}
				if spec.MinApprovers != 1 || !spec.ForbidAuthorApproval {
					t.Fatalf("Gate1 SoD mismatch: min=%d forbidAuthor=%v", spec.MinApprovers, spec.ForbidAuthorApproval)
				}
				if !slices.Equal(spec.RequiredRoles, []identity.Role{identity.RoleBuilder, identity.RoleBUOwner}) {
					t.Fatalf("unexpected required_roles: %v", spec.RequiredRoles)
				}
			}
		}
	})

	t.Run("low-risk non-commercial non-engineering nodes require no gate", func(t *testing.T) {
		for _, nt := range []decision.NodeType{
			decision.NodeFeature,
			decision.NodeGoal,
			decision.NodeStrategy,
			decision.NodeAssumption,
			decision.NodeMechanism,
		} {
			spec, err := ResolveHighRiskGate(nt, domain.OperationUpsert, 0)
			if err != nil {
				t.Fatalf("ResolveHighRiskGate(%s, upsert, 0) error: %v", nt, err)
			}
			if spec.RequiresGate || spec.GateID != "" {
				t.Fatalf("nodeType=%s: expected no gate, got %+v", nt, spec)
			}
		}
	})

	t.Run("invalid inputs fail closed", func(t *testing.T) {
		if _, err := ResolveHighRiskGate("unknown", domain.OperationUpsert, 0); err == nil {
			t.Fatal("expected error for invalid node_type")
		}
		if _, err := ResolveHighRiskGate(decision.NodePromise, "invalid_op", 0); err == nil {
			t.Fatal("expected error for invalid operation")
		}
		if _, err := ResolveHighRiskGate(decision.NodePromise, domain.OperationUpsert, -1); err == nil {
			t.Fatal("expected error for negative active_paying_customers")
		}
	})
}

func TestGateMapping_BindingsFailClosed(t *testing.T) {
	gate1Spec, _ := ResolveHighRiskGate(decision.NodeSpec, domain.OperationUpsert, 0)
	promiseSpec, _ := ResolveHighRiskGate(decision.NodePromise, domain.OperationUpsert, 0)
	dropSpec, _ := ResolveHighRiskGate(decision.NodePromise, domain.OperationDrop, 7)

	t.Run("valid bindings pass for all three gates", func(t *testing.T) {
		if _, err := ValidateGateBindingsForDraft(gate1Spec, []gate.BindingEntry{
			{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: "sha256:spec"},
			{Key: "base_commit", Kind: gate.BindingKindString, StringValue: "abc1234"},
		}, 0); err != nil {
			t.Fatalf("Gate1 valid bindings failed: %v", err)
		}
		if _, err := ValidateGateBindingsForDraft(promiseSpec, []gate.BindingEntry{
			{Key: "promise_version_digest", Kind: gate.BindingKindString, StringValue: "sha256:p1"},
			{Key: "impact_graph_digest", Kind: gate.BindingKindString, StringValue: "sha256:g1"},
			{Key: "why_context_snapshot", Kind: gate.BindingKindString, StringValue: "sha256:w1"},
		}, 0); err != nil {
			t.Fatalf("promise_change valid bindings failed: %v", err)
		}
		if _, err := ValidateGateBindingsForDraft(dropSpec, []gate.BindingEntry{
			{Key: "promise_version_digest", Kind: gate.BindingKindString, StringValue: "sha256:p1"},
			{Key: "affected_paying_customer_count", Kind: gate.BindingKindInt, IntValue: 7},
			{Key: "customer_migration_plan_digest", Kind: gate.BindingKindString, StringValue: "sha256:m1"},
			{Key: "why_context_snapshot", Kind: gate.BindingKindString, StringValue: "sha256:w1"},
		}, 7); err != nil {
			t.Fatalf("drop_paying_customer valid bindings failed: %v", err)
		}
	})

	t.Run("missing key, empty string, wrong kind, non-positive int, or mismatched count fail closed", func(t *testing.T) {
		badCases := []struct {
			name     string
			spec     GateMappingSpec
			bindings []gate.BindingEntry
			paying   int
		}{
			{
				name: "Gate1 missing base_commit",
				spec: gate1Spec,
				bindings: []gate.BindingEntry{
					{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: "sha256:spec"},
				},
			},
			{
				name: "Gate1 empty spec_manifest",
				spec: gate1Spec,
				bindings: []gate.BindingEntry{
					{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: "   "},
					{Key: "base_commit", Kind: gate.BindingKindString, StringValue: "abc1234"},
				},
			},
			{
				name: "promise_change missing why_context_snapshot",
				spec: promiseSpec,
				bindings: []gate.BindingEntry{
					{Key: "promise_version_digest", Kind: gate.BindingKindString, StringValue: "sha256:p1"},
					{Key: "impact_graph_digest", Kind: gate.BindingKindString, StringValue: "sha256:g1"},
				},
			},
			{
				name: "drop_paying_customer zero affected_paying_customer_count",
				spec: dropSpec,
				bindings: []gate.BindingEntry{
					{Key: "promise_version_digest", Kind: gate.BindingKindString, StringValue: "sha256:p1"},
					{Key: "affected_paying_customer_count", Kind: gate.BindingKindInt, IntValue: 0},
					{Key: "customer_migration_plan_digest", Kind: gate.BindingKindString, StringValue: "sha256:m1"},
					{Key: "why_context_snapshot", Kind: gate.BindingKindString, StringValue: "sha256:w1"},
				},
				paying: 7,
			},
			{
				name: "drop_paying_customer string kind for int binding",
				spec: dropSpec,
				bindings: []gate.BindingEntry{
					{Key: "promise_version_digest", Kind: gate.BindingKindString, StringValue: "sha256:p1"},
					{Key: "affected_paying_customer_count", Kind: gate.BindingKindString, StringValue: "7"},
					{Key: "customer_migration_plan_digest", Kind: gate.BindingKindString, StringValue: "sha256:m1"},
					{Key: "why_context_snapshot", Kind: gate.BindingKindString, StringValue: "sha256:w1"},
				},
				paying: 7,
			},
			{
				name: "drop_paying_customer count mismatch",
				spec: dropSpec,
				bindings: []gate.BindingEntry{
					{Key: "promise_version_digest", Kind: gate.BindingKindString, StringValue: "sha256:p1"},
					{Key: "affected_paying_customer_count", Kind: gate.BindingKindInt, IntValue: 3},
					{Key: "customer_migration_plan_digest", Kind: gate.BindingKindString, StringValue: "sha256:m1"},
					{Key: "why_context_snapshot", Kind: gate.BindingKindString, StringValue: "sha256:w1"},
				},
				paying: 7,
			},
		}
		for _, tc := range badCases {
			if _, err := ValidateGateBindingsForDraft(tc.spec, tc.bindings, tc.paying); err == nil {
				t.Fatalf("%s: expected fail-closed error, got nil", tc.name)
			}
		}
	})
}
