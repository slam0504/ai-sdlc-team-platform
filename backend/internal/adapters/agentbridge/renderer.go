package agentbridge

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	portsagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

// Renderer formats agent-specific MCP configuration and /goal handoff packages.
type Renderer struct {
	registry *TemplateRegistry
}

// NewRenderer constructs a HandoffRenderer backed by the default 5-agent TemplateRegistry.
func NewRenderer() *Renderer {
	return NewRendererWithRegistry(NewDefaultTemplateRegistry())
}

// NewRendererWithRegistry constructs a HandoffRenderer using a custom TemplateRegistry.
func NewRendererWithRegistry(registry *TemplateRegistry) *Renderer {
	if registry == nil {
		registry = NewDefaultTemplateRegistry()
	}
	return &Renderer{registry: registry}
}

func (r *Renderer) Render(
	profile agent.Profile,
	node auditstore.DecisionNodeView,
	edges []agent.EdgeSummary,
	gates []agent.GateStatusSummary,
	mcpEndpoint string,
	now time.Time,
) (agent.HandoffPackage, error) {
	agentType := agent.AgentType(strings.TrimSpace(string(profile.AgentType)))
	spec, ok := r.registry.Lookup(agentType)
	if !ok {
		return agent.HandoffPackage{}, ddd.NewRuleViolation("INVALID_AGENT_TYPE", "unsupported agent_type")
	}
	outFormat, err := agent.ParseOutputFormat(string(profile.OutputFormat))
	if err != nil {
		return agent.HandoffPackage{}, err
	}
	endpoint := strings.TrimSpace(mcpEndpoint)
	if endpoint == "" {
		endpoint = "http://localhost:8080/mcp"
	}
	if agent.ContainsPlaintextPAT(endpoint) {
		return agent.HandoffPackage{}, ddd.NewRuleViolation("PLAINTEXT_TOKEN_FORBIDDEN", "mcp endpoint must not contain plaintext tokens")
	}

	wsTpl := strings.TrimSpace(profile.WorkspacePathTemplate)
	if wsTpl == "" {
		wsTpl = "~/workspace/{bu_id}"
	}
	resolvedWS := strings.ReplaceAll(wsTpl, "{bu_id}", node.BUID)

	tools := slices.Clone(profile.EnabledTools)
	if len(tools) == 0 {
		tools = agent.ValidToolNames()
	}

	tplCtx := TemplateContext{
		AgentType:    agentType,
		Endpoint:     endpoint,
		ResolvedWS:   resolvedWS,
		BUID:         node.BUID,
		NodeID:       string(node.NodeID),
		GoalLink:     fmt.Sprintf("bu://%s/nodes/%s", node.BUID, string(node.NodeID)),
		EnabledTools: tools,
	}
	cfgSnippet, cmdTpl, err := spec.RenderConfig(tplCtx)
	if err != nil {
		return agent.HandoffPackage{}, err
	}
	cfgFile := spec.ConfigFileName

	whySummaries := make([]string, 0, len(node.WhyRefs))
	for _, w := range node.WhyRefs {
		if w.SourceID != "" {
			whySummaries = append(whySummaries, fmt.Sprintf("[%s:%s] %s", w.SourceType, w.SourceID, w.Summary))
		} else {
			whySummaries = append(whySummaries, fmt.Sprintf("[%s] %s", w.SourceType, w.Summary))
		}
	}

	rules := slices.Clone(node.Rules)
	if rules == nil {
		rules = []string{}
	}
	cornerCases := slices.Clone(node.CornerCases)
	if cornerCases == nil {
		cornerCases = []string{}
	}
	relEdges := slices.Clone(edges)
	if relEdges == nil {
		relEdges = []agent.EdgeSummary{}
	}
	relGates := slices.Clone(gates)
	if relGates == nil {
		relGates = []agent.GateStatusSummary{}
	}

	workBrief, err := renderWorkBrief(outFormat, node, whySummaries, rules, cornerCases, relEdges, relGates, endpoint)
	if err != nil {
		return agent.HandoffPackage{}, err
	}
	if agent.ContainsPlaintextPAT(cfgSnippet) || agent.ContainsPlaintextPAT(cmdTpl) || agent.ContainsPlaintextPAT(workBrief) {
		return agent.HandoffPackage{}, ddd.NewRuleViolation("PLAINTEXT_TOKEN_FORBIDDEN", "handoff package must not embed plaintext pat_ tokens")
	}

	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	return agent.HandoffPackage{
		AgentType:        agentType,
		ConfigFileName:   cfgFile,
		ConfigSnippet:    cfgSnippet,
		CommandTemplate:  cmdTpl,
		BUID:             node.BUID,
		NodeID:           string(node.NodeID),
		NodeType:         string(node.NodeType),
		Title:            node.Title,
		Summary:          node.Summary,
		LifecycleState:   string(node.LifecycleState),
		AggregateVersion: node.AggregateVersion,
		WhySummaries:     whySummaries,
		Rules:            rules,
		CornerCases:      cornerCases,
		RelatedEdges:     relEdges,
		Gates:            relGates,
		MCPEndpoint:      endpoint,
		OutputFormat:     outFormat,
		WorkBrief:        workBrief,
		GeneratedAt:      ts,
	}, nil
}

func posixShellPathExpr(p string) string {
	if p == "~" {
		return "~"
	}
	if strings.HasPrefix(p, "~/") {
		return "~/" + posixShellQuote(strings.TrimPrefix(p, "~/"))
	}
	return posixShellQuote(p)
}

func posixShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

func marshalPrettyJSON(v any) (string, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func renderWorkBrief(
	format agent.OutputFormat,
	node auditstore.DecisionNodeView,
	whySummaries []string,
	rules []string,
	cornerCases []string,
	edges []agent.EdgeSummary,
	gates []agent.GateStatusSummary,
	endpoint string,
) (string, error) {
	if format == agent.FormatJSON {
		return marshalPrettyJSON(map[string]any{
			"bu_id":             node.BUID,
			"node_id":           string(node.NodeID),
			"node_type":         string(node.NodeType),
			"title":             node.Title,
			"summary":           node.Summary,
			"lifecycle_state":   string(node.LifecycleState),
			"aggregate_version": node.AggregateVersion,
			"why_summaries":     whySummaries,
			"rules":             rules,
			"corner_cases":      cornerCases,
			"related_edges":     edges,
			"gates":             gates,
			"mcp_endpoint":      endpoint,
		})
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# /goal %s\n\n", node.Title)
	fmt.Fprintf(&b, "- **BU**: `%s`\n", node.BUID)
	fmt.Fprintf(&b, "- **Node**: `%s` (`%s`)\n", node.NodeID, node.NodeType)
	fmt.Fprintf(&b, "- **Lifecycle State**: `%s`\n", node.LifecycleState)
	fmt.Fprintf(&b, "- **Aggregate Version**: `%d`\n", node.AggregateVersion)
	fmt.Fprintf(&b, "- **MCP Endpoint**: `%s`\n\n", endpoint)
	fmt.Fprintf(&b, "## Summary\n%s\n\n", node.Summary)

	b.WriteString("## Why\n")
	if len(whySummaries) == 0 {
		b.WriteString("- (none)\n")
	} else {
		for _, w := range whySummaries {
			fmt.Fprintf(&b, "- %s\n", w)
		}
	}

	b.WriteString("\n## Rules\n")
	if len(rules) == 0 {
		b.WriteString("- (none)\n")
	} else {
		for _, r := range rules {
			fmt.Fprintf(&b, "- %s\n", r)
		}
	}

	b.WriteString("\n## Corner Cases\n")
	if len(cornerCases) == 0 {
		b.WriteString("- (none)\n")
	} else {
		for _, c := range cornerCases {
			fmt.Fprintf(&b, "- %s\n", c)
		}
	}

	b.WriteString("\n## Related Edges\n")
	if len(edges) == 0 {
		b.WriteString("- (none)\n")
	} else {
		for _, e := range edges {
			fmt.Fprintf(&b, "- [%s] `%s` -> `%s` (%s, state=%s)\n", e.Direction, e.EdgeType, e.PeerNodeID, e.PeerTitle, e.PeerState)
		}
	}

	b.WriteString("\n## Gates\n")
	if len(gates) == 0 {
		b.WriteString("- (none)\n")
	} else {
		for _, g := range gates {
			fmt.Fprintf(&b, "- `%s` (`%s`): `%s`\n", g.GateID, g.GateDecisionID, g.State)
		}
	}
	return b.String(), nil
}

var _ portsagent.HandoffRenderer = (*Renderer)(nil)
