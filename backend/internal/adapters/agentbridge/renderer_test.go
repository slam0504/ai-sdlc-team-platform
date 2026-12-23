package agentbridge_test

import (
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	adapteragent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

func TestRenderer_AllFiveAgentTypesAndFormats(t *testing.T) {
	r := adapteragent.NewRenderer()
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	node := auditstore.DecisionNodeView{
		NodeID:           "node-spec-101",
		BUID:             "bu-alpha",
		NodeType:         decision.NodeSpec,
		LifecycleState:   decision.StateActive,
		AggregateVersion: 3,
		Title:            "Billing Retry Spec",
		Summary:          "Idempotent retry backoff for billing webhook",
		OwnerUserID:      "usr-alpha-builder",
		OwnerRole:        identity.RoleBuilder,
		WhyRefs: []decision.WhyReference{{
			SourceType: "meeting",
			SourceID:   "meet-42",
			Summary:    "Why: customer SLA requires zero double charge",
		}},
		Rules:       []string{"Use idempotency key"},
		CornerCases: []string{"Handle 429 retry-after"},
	}
	edges := []agent.EdgeSummary{{
		Direction:  "upstream",
		EdgeType:   "implements",
		PeerNodeID: "node-promise-1",
		PeerTitle:  "Zero Double Charge",
		PeerState:  "Active",
	}}
	gates := []agent.GateStatusSummary{{
		GateDecisionID: "gate-1",
		GateID:         "Gate2",
		State:          "active",
	}}

	cases := []struct {
		at       agent.AgentType
		format   agent.OutputFormat
		wantFile string
		isJSON   bool
	}{
		{agent.AgentClaudeCode, agent.FormatMarkdown, ".mcp.json", true},
		{agent.AgentCodex, agent.FormatMarkdown, "config.toml", false},
		{agent.AgentGeminiCLI, agent.FormatJSON, "settings.json", true},
		{agent.AgentCursor, agent.FormatMarkdown, ".cursor/mcp.json", true},
		{agent.AgentCustomMCP, agent.FormatJSON, "mcp-client-config.json", true},
	}

	for _, tc := range cases {
		prof := agent.DefaultProfile("usr-alpha-builder", now)
		prof.AgentType = tc.at
		prof.OutputFormat = tc.format

		pkg, err := r.Render(prof, node, edges, gates, "http://127.0.0.1:8080/mcp", now)
		if err != nil {
			t.Fatalf("Render(%s) err: %v", tc.at, err)
		}
		if pkg.ConfigFileName != tc.wantFile {
			t.Fatalf("Render(%s) file = %q, want %q", tc.at, pkg.ConfigFileName, tc.wantFile)
		}
		if strings.Contains(pkg.ConfigSnippet, "pat_") || strings.Contains(pkg.WorkBrief, "pat_") {
			t.Fatalf("Render(%s) leaked pat_!", tc.at)
		}
		if !strings.Contains(pkg.ConfigSnippet, "SDLC_AGENT_PAT") {
			t.Fatalf("Render(%s) missing SDLC_AGENT_PAT placeholder: %s", tc.at, pkg.ConfigSnippet)
		}
		if tc.isJSON {
			var parsed map[string]any
			if err := json.Unmarshal([]byte(pkg.ConfigSnippet), &parsed); err != nil {
				t.Fatalf("Render(%s) config_snippet invalid json: %v\n%s", tc.at, err, pkg.ConfigSnippet)
			}
		} else {
			if !strings.Contains(pkg.ConfigSnippet, "[mcp_servers.ai_sdlc_control_plane]") || !strings.Contains(pkg.ConfigSnippet, `bearer_token_env_var = "SDLC_AGENT_PAT"`) {
				t.Fatalf("Render(codex) invalid toml: %s", pkg.ConfigSnippet)
			}
		}
		if tc.format == agent.FormatJSON {
			var briefMap map[string]any
			if err := json.Unmarshal([]byte(pkg.WorkBrief), &briefMap); err != nil {
				t.Fatalf("Render(%s) json work_brief invalid: %v", tc.at, err)
			}
		} else {
			if !strings.Contains(pkg.WorkBrief, "Billing Retry Spec") || !strings.Contains(pkg.WorkBrief, "Use idempotency key") || !strings.Contains(pkg.WorkBrief, "Gate2") {
				t.Fatalf("Render(%s) markdown work_brief incomplete: %s", tc.at, pkg.WorkBrief)
			}
		}
	}
}

func TestRenderer_CursorCommandQuotesSpacesAndSingleQuotes(t *testing.T) {
	r := adapteragent.NewRenderer()
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)

	node := auditstore.DecisionNodeView{
		NodeID:           "node-spec-202",
		BUID:             "bu-alpha",
		NodeType:         decision.NodeSpec,
		LifecycleState:   decision.StateActive,
		AggregateVersion: 1,
		Title:            "Quoted Workspace Spec",
		Summary:          "Verify cursor shell quoting",
	}

	cases := []struct {
		name         string
		template     string
		wantPathExpr string
		wantExpanded string
	}{
		{
			name:         "default home workspace",
			template:     "~/workspace/{bu_id}",
			wantPathExpr: `~/'workspace/bu-alpha'`,
			wantExpanded: "/tmp/test-home/workspace/bu-alpha",
		},
		{
			name:         "quoted spaces and single quotes under home",
			template:     "~/my workspace/team's repo/{bu_id}",
			wantPathExpr: `~/'my workspace/team'"'"'s repo/bu-alpha'`,
			wantExpanded: "/tmp/test-home/my workspace/team's repo/bu-alpha",
		},
		{
			name:         "absolute path with spaces",
			template:     "/tmp/my workspace/{bu_id}",
			wantPathExpr: `'/tmp/my workspace/bu-alpha'`,
			wantExpanded: "/tmp/my workspace/bu-alpha",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			prof := agent.DefaultProfile("usr-alpha-builder", now)
			prof.AgentType = agent.AgentCursor
			prof.WorkspacePathTemplate = tc.template

			pkg, err := r.Render(prof, node, nil, nil, "http://127.0.0.1:8080/mcp", now)
			if err != nil {
				t.Fatalf("Render(cursor) err: %v", err)
			}
			wantCmd := "cursor " + tc.wantPathExpr + " # /goal bu://bu-alpha/nodes/node-spec-202"
			if pkg.CommandTemplate != wantCmd {
				t.Fatalf("CommandTemplate = %q, want %q", pkg.CommandTemplate, wantCmd)
			}

			cmd := exec.Command("/bin/sh", "-c", "printf '%s' "+tc.wantPathExpr)
			cmd.Env = []string{"HOME=/tmp/test-home"}
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("/bin/sh expand %s failed: %v", tc.wantPathExpr, err)
			}
			if string(out) != tc.wantExpanded {
				t.Fatalf("POSIX shell expanded %s = %q, want %q", tc.wantPathExpr, string(out), tc.wantExpanded)
			}
		})
	}
}

func TestRenderer_AllowsNormalCompatModeTextAndRejectsPlaintextPAT(t *testing.T) {
	r := adapteragent.NewRenderer()
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)

	cleanNode := auditstore.DecisionNodeView{
		NodeID:           "node-spec-303",
		BUID:             "bu-alpha",
		NodeType:         decision.NodeSpec,
		LifecycleState:   decision.StateActive,
		AggregateVersion: 1,
		Title:            "Enable compat_mode fallback",
		Summary:          "Verify compat_mode text does not trigger false-positive PAT detection",
		Rules:            []string{"Preserve compat_mode header"},
		CornerCases:      []string{"compat_mode disabled"},
	}

	for _, format := range []agent.OutputFormat{agent.FormatMarkdown, agent.FormatJSON} {
		prof := agent.DefaultProfile("usr-alpha-builder", now)
		prof.AgentType = agent.AgentCodex
		prof.OutputFormat = format

		pkg, err := r.Render(prof, cleanNode, nil, nil, "http://127.0.0.1:8080/mcp", now)
		if err != nil {
			t.Fatalf("Render(%s) with compat_mode failed: %v", format, err)
		}
		for _, want := range []string{"Enable compat_mode fallback", "Preserve compat_mode header", "compat_mode disabled"} {
			if !strings.Contains(pkg.WorkBrief, want) {
				t.Fatalf("Render(%s) WorkBrief missing %q: %s", format, want, pkg.WorkBrief)
			}
		}
	}

	prefixedPAT := "prefixpat_" + strings.Repeat("a", 64)
	for _, tc := range []struct {
		name     string
		node     auditstore.DecisionNodeView
		endpoint string
	}{
		{
			name: "prefixed-pat-in-title",
			node: func() auditstore.DecisionNodeView {
				n := cleanNode
				n.Title = "Leaky " + prefixedPAT
				return n
			}(),
			endpoint: "http://127.0.0.1:8080/mcp",
		},
		{
			name: "prefixed-pat-in-rules",
			node: func() auditstore.DecisionNodeView {
				n := cleanNode
				n.Rules = []string{"token=" + prefixedPAT}
				return n
			}(),
			endpoint: "http://127.0.0.1:8080/mcp",
		},
		{
			name:     "prefixed-pat-in-endpoint",
			node:     cleanNode,
			endpoint: "http://127.0.0.1:8080/mcp?token=" + prefixedPAT,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prof := agent.DefaultProfile("usr-alpha-builder", now)
			prof.AgentType = agent.AgentCodex
			prof.OutputFormat = agent.FormatMarkdown

			_, err := r.Render(prof, tc.node, nil, nil, tc.endpoint, now)
			if err == nil {
				t.Fatalf("%s expected PLAINTEXT_TOKEN_FORBIDDEN error, got nil", tc.name)
			}
			var rv *ddd.RuleViolation
			if !errors.As(err, &rv) || rv.Code != "PLAINTEXT_TOKEN_FORBIDDEN" {
				t.Fatalf("%s err = %v, want RuleViolation PLAINTEXT_TOKEN_FORBIDDEN", tc.name, err)
			}
			if strings.Contains(err.Error(), prefixedPAT) {
				t.Fatalf("%s error echoed raw PAT: %v", tc.name, err)
			}
		})
	}
}

func TestRenderer_CursorMCPConfigUsesEnvInterpolationSyntax(t *testing.T) {
	r := adapteragent.NewRenderer()
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	mcpEndpoint := "http://127.0.0.1:8080/mcp"

	node := auditstore.DecisionNodeView{
		NodeID:           "node-spec-cursor-env",
		BUID:             "bu-alpha",
		NodeType:         decision.NodeSpec,
		LifecycleState:   decision.StateActive,
		AggregateVersion: 1,
		Title:            "Cursor Env Interpolation Spec",
		Summary:          "Verify .cursor/mcp.json uses Cursor Config interpolation syntax",
	}

	prof := agent.DefaultProfile("usr-alpha-builder", now)
	prof.AgentType = agent.AgentCursor

	pkg, err := r.Render(prof, node, nil, nil, mcpEndpoint, now)
	if err != nil {
		t.Fatalf("Render(cursor) err: %v", err)
	}
	if pkg.ConfigFileName != ".cursor/mcp.json" {
		t.Fatalf("ConfigFileName = %q, want %q", pkg.ConfigFileName, ".cursor/mcp.json")
	}

	var parsed struct {
		MCPServers map[string]struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(pkg.ConfigSnippet), &parsed); err != nil {
		t.Fatalf("unmarshal cursor config_snippet: %v\n%s", err, pkg.ConfigSnippet)
	}
	srv, ok := parsed.MCPServers["ai-sdlc-control-plane"]
	if !ok {
		t.Fatalf("missing mcpServers[\"ai-sdlc-control-plane\"] in %s", pkg.ConfigSnippet)
	}
	if srv.URL != mcpEndpoint {
		t.Fatalf("mcpServers[\"ai-sdlc-control-plane\"].url = %q, want %q", srv.URL, mcpEndpoint)
	}
	if got := srv.Headers["Authorization"]; got != "Bearer ${env:SDLC_AGENT_PAT}" {
		t.Fatalf("mcpServers[\"ai-sdlc-control-plane\"].headers.Authorization = %q, want %q", got, "Bearer ${env:SDLC_AGENT_PAT}")
	}
}
