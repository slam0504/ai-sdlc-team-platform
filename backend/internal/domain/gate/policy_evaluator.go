package gate

import (
	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// DropPolicyResult describes the deterministic Dual-Loop outcome for dropping a node.
type DropPolicyResult struct {
	AllowedLowRisk bool
	RequiredGate   GateID
}

// DropPolicy evaluates whether dropping a node can use the low-risk path
// or must go through a high-risk Gate.
type DropPolicy interface {
	EvaluateDrop(activePayingCustomers int, nodeType decision.NodeType, actorRole identity.Role) (DropPolicyResult, error)
}

// DropPolicyFunc adapts a function into a DropPolicy.
type DropPolicyFunc func(activePayingCustomers int, nodeType decision.NodeType, actorRole identity.Role) (DropPolicyResult, error)

// EvaluateDrop invokes f.
func (f DropPolicyFunc) EvaluateDrop(activePayingCustomers int, nodeType decision.NodeType, actorRole identity.Role) (DropPolicyResult, error) {
	return f(activePayingCustomers, nodeType, actorRole)
}

type defaultDropPolicy struct {
	riskEval decision.RiskEvaluator
}

// NewDefaultDropPolicy constructs the canonical Dual-Loop DropPolicy with an optional RiskEvaluator.
func NewDefaultDropPolicy(riskEval decision.RiskEvaluator) DropPolicy {
	if riskEval == nil {
		riskEval = decision.DefaultRiskEvaluator()
	}
	return &defaultDropPolicy{riskEval: riskEval}
}

var canonicalDropPolicy = NewDefaultDropPolicy(nil)

// DefaultDropPolicy returns the canonical Dual-Loop DropPolicy.
func DefaultDropPolicy() DropPolicy {
	return canonicalDropPolicy
}

func (p *defaultDropPolicy) EvaluateDrop(activePayingCustomers int, nodeType decision.NodeType, actorRole identity.Role) (DropPolicyResult, error) {
	if activePayingCustomers < 0 {
		return DropPolicyResult{}, ddd.NewRuleViolation("NEGATIVE_PAYING_CUSTOMERS", "active_paying_customers must be >= 0")
	}
	if activePayingCustomers > 0 {
		return DropPolicyResult{
			AllowedLowRisk: false,
			RequiredGate:   GateDropCustomer,
		}, ddd.NewRuleViolation("PAYING_CUSTOMER_DROP_REQUIRES_GATE", "nodes with active paying customers require drop_paying_customer gate")
	}
	if decision.ComputeRiskTierWith(p.riskEval, nodeType, activePayingCustomers) == decision.RiskHigh {
		return DropPolicyResult{
			AllowedLowRisk: false,
			RequiredGate:   GatePromiseChange,
		}, ddd.NewRuleViolation("HIGH_RISK_REQUIRES_GATE", "high-risk nodes cannot use low-risk drop")
	}
	if actorRole != identity.RoleBuilder && actorRole != identity.RoleSeller {
		return DropPolicyResult{
			AllowedLowRisk: false,
		}, ddd.NewRuleViolation("ROLE_NOT_ALLOWED", "only builder or seller can drop a low-risk node")
	}
	return DropPolicyResult{AllowedLowRisk: true}, nil
}

// EvaluateDropPolicyWith evaluates drop eligibility using policy (falling back to DefaultDropPolicy if nil).
func EvaluateDropPolicyWith(policy DropPolicy, activePayingCustomers int, nodeType decision.NodeType, actorRole identity.Role) (DropPolicyResult, error) {
	if policy == nil {
		policy = canonicalDropPolicy
	}
	return policy.EvaluateDrop(activePayingCustomers, nodeType, actorRole)
}

// EvaluateDropPolicy deterministically evaluates whether dropping a node can use
// the low-risk path or must go through the drop_paying_customer high-risk Gate.
func EvaluateDropPolicy(activePayingCustomers int, nodeType decision.NodeType, actorRole identity.Role) (DropPolicyResult, error) {
	return EvaluateDropPolicyWith(nil, activePayingCustomers, nodeType, actorRole)
}
