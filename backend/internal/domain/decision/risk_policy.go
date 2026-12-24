package decision

// RiskEvaluator determines the Dual-Loop RiskTier for a DecisionNode.
type RiskEvaluator interface {
	EvaluateRisk(nodeType NodeType, activePayingCustomers int) RiskTier
}

// RiskEvaluatorFunc adapts a function into a RiskEvaluator.
type RiskEvaluatorFunc func(nodeType NodeType, activePayingCustomers int) RiskTier

// EvaluateRisk invokes f.
func (f RiskEvaluatorFunc) EvaluateRisk(nodeType NodeType, activePayingCustomers int) RiskTier {
	return f(nodeType, activePayingCustomers)
}

// DefaultHighRiskNodeTypes declares the canonical node types that always require high-risk governance.
var DefaultHighRiskNodeTypes = []NodeType{
	NodePromise,
	NodeSpec,
	NodeAPI,
	NodeDatabase,
	NodeIntegration,
	NodeBuild,
}

type tableRiskEvaluator struct {
	highRisk map[NodeType]bool
}

// NewTableRiskEvaluator constructs a RiskEvaluator from a declarative list of high-risk node types.
func NewTableRiskEvaluator(highRiskNodeTypes []NodeType) RiskEvaluator {
	m := make(map[NodeType]bool, len(highRiskNodeTypes))
	for _, nt := range highRiskNodeTypes {
		m[nt] = true
	}
	return &tableRiskEvaluator{highRisk: m}
}

func (e *tableRiskEvaluator) EvaluateRisk(nodeType NodeType, activePayingCustomers int) RiskTier {
	if activePayingCustomers > 0 || e.highRisk[nodeType] {
		return RiskHigh
	}
	return RiskLow
}

var defaultRiskEvaluator = NewTableRiskEvaluator(DefaultHighRiskNodeTypes)

// DefaultRiskEvaluator returns the canonical Dual-Loop RiskEvaluator.
func DefaultRiskEvaluator() RiskEvaluator {
	return defaultRiskEvaluator
}

// ComputeRiskTierWith evaluates risk using eval (falling back to DefaultRiskEvaluator if nil).
func ComputeRiskTierWith(eval RiskEvaluator, nodeType NodeType, activePayingCustomers int) RiskTier {
	if eval == nil {
		eval = defaultRiskEvaluator
	}
	return eval.EvaluateRisk(nodeType, activePayingCustomers)
}
