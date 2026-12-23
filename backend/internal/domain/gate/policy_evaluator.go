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

// EvaluateDropPolicy deterministically evaluates whether dropping a node can use
// the low-risk path or must go through the drop_paying_customer high-risk Gate.
func EvaluateDropPolicy(activePayingCustomers int, nodeType decision.NodeType, actorRole identity.Role) (DropPolicyResult, error) {
	if activePayingCustomers < 0 {
		return DropPolicyResult{}, ddd.NewRuleViolation("NEGATIVE_PAYING_CUSTOMERS", "active_paying_customers must be >= 0")
	}
	if activePayingCustomers > 0 {
		return DropPolicyResult{
			AllowedLowRisk: false,
			RequiredGate:   GateDropCustomer,
		}, ddd.NewRuleViolation("PAYING_CUSTOMER_DROP_REQUIRES_GATE", "nodes with active paying customers require drop_paying_customer gate")
	}
	if decision.ComputeRiskTier(nodeType, activePayingCustomers) == decision.RiskHigh {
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
