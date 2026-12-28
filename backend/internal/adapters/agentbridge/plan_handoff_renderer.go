package agentbridge

import (
	"fmt"
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
)

// PlanHandoffInput carries frozen Plan delegation metadata and node snapshots for rendering.
type PlanHandoffInput struct {
	BUID            string
	PlanID          string
	DelegationID    string
	SnapshotVersion int
	Title           string
	Goal            string
	AppliedNodeIDs  []string
	Nodes           []plandelegation.SpecNodeSnapshot
}

// PlanHandoffPackage is the structured Plan-level MCP handoff bundle for an owner's local AI agent.
type PlanHandoffPackage struct {
	AgentType       agent.AgentType
	ConfigFileName  string
	ConfigSnippet   string
	CommandTemplate string
	BUID            string
	PlanID          string
	DelegationID    string
	SnapshotVersion int
	Title           string
	Goal            string
	AppliedNodeIDs  []string
	MCPEndpoint     string
	OutputFormat    agent.OutputFormat
	WorkBrief       string
	GeneratedAt     time.Time
}

// RenderPlanHandoff renders a Plan-level MCP handoff package for any of the 5 supported AgentTypes
// without ever embedding plaintext PAT tokens.
func (r *Renderer) RenderPlanHandoff(
	profile agent.Profile,
	in PlanHandoffInput,
	mcpEndpoint string,
	now time.Time,
) (PlanHandoffPackage, error) {
	agentType := agent.AgentType(strings.TrimSpace(string(profile.AgentType)))
	spec, ok := r.registry.Lookup(agentType)
	if !ok {
		return PlanHandoffPackage{}, ddd.NewRuleViolation("INVALID_AGENT_TYPE", "unsupported agent_type")
	}
	outFormat, err := agent.ParseOutputFormat(string(profile.OutputFormat))
	if err != nil {
		return PlanHandoffPackage{}, err
	}

	endpoint := strings.TrimSpace(mcpEndpoint)
	if endpoint == "" {
		endpoint = "http://localhost:8080/mcp"
	}
	if agent.ContainsPlaintextPAT(endpoint) {
		return PlanHandoffPackage{}, ddd.NewRuleViolation("PLAINTEXT_TOKEN_FORBIDDEN", "mcp endpoint must not contain plaintext tokens")
	}

	wsTpl := strings.TrimSpace(profile.WorkspacePathTemplate)
	if wsTpl == "" {
		wsTpl = "~/workspace/{bu_id}"
	}
	resolvedWS := strings.ReplaceAll(wsTpl, "{bu_id}", in.BUID)

	tools := slices.Clone(profile.EnabledTools)
	if len(tools) == 0 {
		tools = agent.ValidToolNames()
	}

	tplCtx := TemplateContext{
		AgentType:    agentType,
		Endpoint:     endpoint,
		ResolvedWS:   resolvedWS,
		BUID:         in.BUID,
		NodeID:       firstAppliedNodeID(in.AppliedNodeIDs),
		GoalLink:     fmt.Sprintf("bu://%s/plans/%s", in.BUID, in.PlanID),
		EnabledTools: tools,
	}
	cfgSnippet, _, err := spec.RenderConfig(tplCtx)
	if err != nil {
		return PlanHandoffPackage{}, err
	}
	cmdTpl := renderPlanCommandTemplate(agentType, endpoint, resolvedWS, in)

	appliedNodeIDs := slices.Clone(in.AppliedNodeIDs)
	if appliedNodeIDs == nil {
		appliedNodeIDs = []string{}
	}
	nodes := slices.Clone(in.Nodes)
	if nodes == nil {
		nodes = []plandelegation.SpecNodeSnapshot{}
	}

	workBrief, err := renderPlanWorkBrief(outFormat, in, appliedNodeIDs, nodes, endpoint)
	if err != nil {
		return PlanHandoffPackage{}, err
	}
	if agent.ContainsPlaintextPAT(cfgSnippet) || agent.ContainsPlaintextPAT(cmdTpl) || agent.ContainsPlaintextPAT(workBrief) {
		return PlanHandoffPackage{}, ddd.NewRuleViolation("PLAINTEXT_TOKEN_FORBIDDEN", "handoff package must not embed plaintext pat_ tokens")
	}

	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}

	return PlanHandoffPackage{
		AgentType:       agentType,
		ConfigFileName:  spec.ConfigFileName,
		ConfigSnippet:   cfgSnippet,
		CommandTemplate: cmdTpl,
		BUID:            in.BUID,
		PlanID:          in.PlanID,
		DelegationID:    in.DelegationID,
		SnapshotVersion: in.SnapshotVersion,
		Title:           in.Title,
		Goal:            in.Goal,
		AppliedNodeIDs:  appliedNodeIDs,
		MCPEndpoint:     endpoint,
		OutputFormat:    outFormat,
		WorkBrief:       workBrief,
		GeneratedAt:     ts,
	}, nil
}

func firstAppliedNodeID(ids []string) string {
	if len(ids) > 0 {
		return ids[0]
	}
	return ""
}

func renderPlanCommandTemplate(agentType agent.AgentType, endpoint, resolvedWS string, in PlanHandoffInput) string {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = in.PlanID
	}
	prompt := fmt.Sprintf(
		"Build %s. Read specs via MCP plan.read_spec (bu_id=%s, plan_id=%s) and call plan.start_build / plan.submit_evidence.",
		title, in.BUID, in.PlanID,
	)
	switch agentType {
	case agent.AgentClaudeCode:
		return fmt.Sprintf("claude %s", posixShellQuote(prompt))
	case agent.AgentCodex:
		return fmt.Sprintf("codex %s", posixShellQuote(prompt))
	case agent.AgentGeminiCLI:
		return fmt.Sprintf("gemini %s", posixShellQuote(prompt))
	case agent.AgentCursor:
		comment := strings.NewReplacer("\r", " ", "\n", " ").Replace(prompt)
		return fmt.Sprintf("cursor %s # %s", posixShellPathExpr(resolvedWS), posixShellQuote(comment))
	case agent.AgentCustomMCP:
		return fmt.Sprintf(
			"mcp-client --endpoint %s --tool plan.read_spec --bu %s --plan %s",
			posixShellQuote(endpoint), posixShellQuote(in.BUID), posixShellQuote(in.PlanID),
		)
	default:
		return fmt.Sprintf("%s %s", posixShellQuote(string(agentType)), posixShellQuote(prompt))
	}
}

func renderPlanWorkBrief(
	format agent.OutputFormat,
	in PlanHandoffInput,
	appliedNodeIDs []string,
	nodes []plandelegation.SpecNodeSnapshot,
	endpoint string,
) (string, error) {
	workflow := []string{
		"plan.read_spec",
		"plan.read_changes",
		"plan.start_build",
		"plan.submit_evidence",
	}
	if format == agent.FormatJSON {
		return marshalPrettyJSON(map[string]any{
			"bu_id":            in.BUID,
			"plan_id":          in.PlanID,
			"delegation_id":    in.DelegationID,
			"snapshot_version": in.SnapshotVersion,
			"title":            in.Title,
			"goal":             in.Goal,
			"applied_node_ids": appliedNodeIDs,
			"nodes":            nodes,
			"mcp_endpoint":     endpoint,
			"mcp_workflow":     workflow,
		})
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# Plan Handoff: %s\n\n", in.Title)
	fmt.Fprintf(&b, "- **BU**: `%s`\n", in.BUID)
	fmt.Fprintf(&b, "- **Plan**: `%s`\n", in.PlanID)
	fmt.Fprintf(&b, "- **Delegation**: `%s`\n", in.DelegationID)
	fmt.Fprintf(&b, "- **Snapshot Version**: `%d`\n", in.SnapshotVersion)
	fmt.Fprintf(&b, "- **MCP Endpoint**: `%s`\n\n", endpoint)
	fmt.Fprintf(&b, "## Goal\n%s\n\n", in.Goal)

	b.WriteString("## Applied Nodes\n")
	if len(appliedNodeIDs) == 0 {
		b.WriteString("- (none)\n")
	} else {
		nodeByID := make(map[string]plandelegation.SpecNodeSnapshot, len(nodes))
		for _, n := range nodes {
			nodeByID[n.NodeID] = n
		}
		for _, id := range appliedNodeIDs {
			if n, ok := nodeByID[id]; ok {
				fmt.Fprintf(&b, "- `%s` (`%s`, state=`%s`): %s\n", id, n.NodeType, n.LifecycleState, n.Title)
			} else {
				fmt.Fprintf(&b, "- `%s`\n", id)
			}
		}
	}

	b.WriteString("\n## MCP Workflow\n")
	fmt.Fprintf(&b, "1. Read spec: `plan.read_spec` (`bu_id=%s`, `plan_id=%s`)\n", in.BUID, in.PlanID)
	fmt.Fprintf(&b, "2. Check diff: `plan.read_changes` (`bu_id=%s`, `plan_id=%s`)\n", in.BUID, in.PlanID)
	fmt.Fprintf(&b, "3. Start build: `plan.start_build` (`bu_id=%s`, `plan_id=%s`)\n", in.BUID, in.PlanID)
	fmt.Fprintf(&b, "4. Submit evidence per node: `plan.submit_evidence` (`bu_id=%s`, `plan_id=%s`, `node_id=...`)\n", in.BUID, in.PlanID)
	return b.String(), nil
}
