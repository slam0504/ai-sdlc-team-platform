package plan

import (
	"fmt"
	"slices"
	"strings"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
)

// GateMappingSpec declaratively defines the high-risk Gate ID, SoD requirements,
// and required typed bindings for a Plan NodeDraft (aligned with policy/gate-signoff-matrix.yaml).
type GateMappingSpec struct {
	RequiresGate         bool
	GateID               gate.GateID
	RequiredRoles        []identity.Role
	MandatoryRoles       []identity.Role
	MinApprovers         int
	ForbidAuthorApproval bool
	RequiredBindings     []gate.BindingKindSpec
}

var (
	commercialPromiseNodeTypes = []decision.NodeType{
		decision.NodePromise,
		decision.NodeOffer,
		decision.NodeSegment,
	}

	engineeringGate1NodeTypes = []decision.NodeType{
		decision.NodeSpec,
		decision.NodeAPI,
		decision.NodeDatabase,
		decision.NodeIntegration,
		decision.NodeBuild,
	}

	dropPayingCustomerGateSpec = GateMappingSpec{
		RequiresGate:         true,
		GateID:               gate.GateDropCustomer,
		RequiredRoles:        []identity.Role{identity.RoleSeller, identity.RoleBUOwner},
		MandatoryRoles:       []identity.Role{identity.RoleSeller},
		MinApprovers:         2,
		ForbidAuthorApproval: true,
		RequiredBindings: []gate.BindingKindSpec{
			{Key: "promise_version_digest", Kind: gate.BindingKindString},
			{Key: "affected_paying_customer_count", Kind: gate.BindingKindInt},
			{Key: "customer_migration_plan_digest", Kind: gate.BindingKindString},
			{Key: "why_context_snapshot", Kind: gate.BindingKindString},
		},
	}

	promiseChangeGateSpec = GateMappingSpec{
		RequiresGate:         true,
		GateID:               gate.GatePromiseChange,
		RequiredRoles:        []identity.Role{identity.RoleSeller, identity.RoleBUOwner},
		MinApprovers:         1,
		ForbidAuthorApproval: true,
		RequiredBindings: []gate.BindingKindSpec{
			{Key: "promise_version_digest", Kind: gate.BindingKindString},
			{Key: "impact_graph_digest", Kind: gate.BindingKindString},
			{Key: "why_context_snapshot", Kind: gate.BindingKindString},
		},
	}

	gate1MappingSpec = GateMappingSpec{
		RequiresGate:         true,
		GateID:               gate.Gate1,
		RequiredRoles:        []identity.Role{identity.RoleBuilder, identity.RoleBUOwner},
		MinApprovers:         1,
		ForbidAuthorApproval: true,
		RequiredBindings: []gate.BindingKindSpec{
			{Key: "spec_manifest", Kind: gate.BindingKindString},
			{Key: "base_commit", Kind: gate.BindingKindString},
		},
	}
)

// ResolveHighRiskGate deterministically maps (nodeType, op, activePayingCustomers) to a
// GateMappingSpec aligned with policy/gate-signoff-matrix.yaml and decision.ComputeRiskTier.
//
// Precedence:
//  1. active_paying_customers > 0 AND op == drop -> drop_paying_customer
//  2. promise / offer / segment -> promise_change
//  3. spec / api / database / integration / build -> Gate1
//  4. Non-engineering node promoted to RiskHigh by decision.ComputeRiskTier (active_paying_customers > 0) -> promise_change
//  5. Otherwise low-risk -> RequiresGate: false
func ResolveHighRiskGate(nodeType decision.NodeType, op domain.DraftOperation, activePayingCustomers int) (GateMappingSpec, error) {
	if !nodeType.IsValid() {
		return GateMappingSpec{}, ddd.NewRuleViolation("INVALID_NODE_TYPE", "unsupported node_type: "+string(nodeType))
	}
	if !op.IsValid() {
		return GateMappingSpec{}, ddd.NewRuleViolation("INVALID_DRAFT_OPERATION", "unsupported draft operation: "+string(op))
	}
	if activePayingCustomers < 0 {
		return GateMappingSpec{}, ddd.NewRuleViolation("NEGATIVE_PAYING_CUSTOMERS", "active_paying_customers must be >= 0")
	}

	if activePayingCustomers > 0 && op == domain.OperationDrop {
		return cloneGateMappingSpec(dropPayingCustomerGateSpec), nil
	}
	if slices.Contains(commercialPromiseNodeTypes, nodeType) {
		return cloneGateMappingSpec(promiseChangeGateSpec), nil
	}
	if slices.Contains(engineeringGate1NodeTypes, nodeType) {
		return cloneGateMappingSpec(gate1MappingSpec), nil
	}
	if decision.ComputeRiskTier(nodeType, activePayingCustomers) == decision.RiskHigh {
		return cloneGateMappingSpec(promiseChangeGateSpec), nil
	}
	return GateMappingSpec{RequiresGate: false}, nil
}

// ValidateGateBindings enforces Fail-Closed presence and typed-value validation for all required bindings in spec.
func ValidateGateBindings(spec GateMappingSpec, bindings []gate.BindingEntry) ([]gate.BindingEntry, error) {
	if !spec.RequiresGate {
		return nil, nil
	}

	byKey := make(map[string]gate.BindingEntry, len(bindings))
	normalized := make([]gate.BindingEntry, 0, len(bindings))
	for _, raw := range bindings {
		key := strings.TrimSpace(raw.Key)
		if key == "" {
			return nil, ddd.NewRuleViolation("INVALID_GATE_BINDING", "gate binding key cannot be empty")
		}
		if _, dup := byKey[key]; dup {
			return nil, ddd.NewRuleViolation("DUPLICATE_GATE_BINDING", fmt.Sprintf("duplicate gate binding key %q", key))
		}
		entry := gate.BindingEntry{
			Key:         key,
			Kind:        raw.Kind,
			StringValue: strings.TrimSpace(raw.StringValue),
			IntValue:    raw.IntValue,
		}
		byKey[key] = entry
		normalized = append(normalized, entry)
	}

	for _, req := range spec.RequiredBindings {
		entry, ok := byKey[req.Key]
		if !ok {
			return nil, ddd.NewRuleViolation(
				"MISSING_REQUIRED_BINDING",
				fmt.Sprintf("missing required gate binding %q for gate %s", req.Key, spec.GateID),
			)
		}
		if entry.Kind != req.Kind {
			return nil, ddd.NewRuleViolation(
				"INVALID_GATE_BINDING",
				fmt.Sprintf("gate binding %q for gate %s must have kind %s", req.Key, spec.GateID, req.Kind),
			)
		}
		switch req.Kind {
		case gate.BindingKindString:
			if entry.StringValue == "" {
				return nil, ddd.NewRuleViolation(
					"INVALID_GATE_BINDING",
					fmt.Sprintf("gate binding %q for gate %s must be a non-empty string", req.Key, spec.GateID),
				)
			}
		case gate.BindingKindInt:
			if entry.IntValue <= 0 {
				return nil, ddd.NewRuleViolation(
					"INVALID_GATE_BINDING",
					fmt.Sprintf("gate binding %q for gate %s must be a positive integer", req.Key, spec.GateID),
				)
			}
		default:
			return nil, ddd.NewRuleViolation(
				"INVALID_GATE_BINDING",
				fmt.Sprintf("unsupported binding kind %q for gate binding %q", req.Kind, req.Key),
			)
		}
	}

	return normalized, nil
}

// ValidateGateBindingsForDraft validates required bindings and checks affected_paying_customer_count
// consistency when opening drop_paying_customer.
func ValidateGateBindingsForDraft(spec GateMappingSpec, bindings []gate.BindingEntry, activePayingCustomers int) ([]gate.BindingEntry, error) {
	validated, err := ValidateGateBindings(spec, bindings)
	if err != nil {
		return nil, err
	}
	if !spec.RequiresGate || spec.GateID != gate.GateDropCustomer {
		return validated, nil
	}
	for _, b := range validated {
		if b.Key == "affected_paying_customer_count" {
			if b.IntValue != activePayingCustomers {
				return nil, ddd.NewRuleViolation(
					"INVALID_GATE_BINDING",
					fmt.Sprintf("affected_paying_customer_count (%d) must equal active_paying_customers (%d)", b.IntValue, activePayingCustomers),
				)
			}
			break
		}
	}
	return validated, nil
}

func cloneGateMappingSpec(spec GateMappingSpec) GateMappingSpec {
	spec.RequiredRoles = slices.Clone(spec.RequiredRoles)
	spec.MandatoryRoles = slices.Clone(spec.MandatoryRoles)
	spec.RequiredBindings = slices.Clone(spec.RequiredBindings)
	return spec
}

// WithPlanIDBinding ensures the authoritative plan_id is recorded in Gate bindings
// for durable Plan-to-Gate traceability without mutating caller input slices.
func WithPlanIDBinding(bindings []gate.BindingEntry, planID string) []gate.BindingEntry {
	pid := strings.TrimSpace(planID)
	if pid == "" {
		return slices.Clone(bindings)
	}
	out := make([]gate.BindingEntry, 0, len(bindings)+1)
	for _, b := range bindings {
		if strings.TrimSpace(b.Key) == "plan_id" {
			continue
		}
		out = append(out, b)
	}
	out = append(out, gate.BindingEntry{
		Key:         "plan_id",
		Kind:        gate.BindingKindString,
		StringValue: pid,
	})
	return out
}
