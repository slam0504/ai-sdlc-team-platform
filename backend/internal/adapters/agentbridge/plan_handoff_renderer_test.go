package agentbridge_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	adapteragent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/plandelegation"
)

// @bdd-scenario:PAH_UC2_1
func TestRenderer_RenderPlanHandoff_AllFiveAgentTemplates(t *testing.T) {
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	endpoint := "https://control.example.internal/mcp"
	in := adapteragent.PlanHandoffInput{
		BUID:            "bu-alpha",
		PlanID:          "plan-checkout-01",
		DelegationID:    "del-001",
		SnapshotVersion: 2,
		Title:           "Checkout Pricing V2",
		Goal:            "Implement checkout pricing rules and webhook audit",
		AppliedNodeIDs:  []string{"node-api-1", "node-spec-1"},
		Nodes: []plandelegation.SpecNodeSnapshot{
			{
				NodeID:         "node-api-1",
				NodeType:       string(decision.NodeAPI),
				Title:          "POST /checkout",
				Summary:        "Create checkout session",
				LifecycleState: string(decision.StateActive),
				Version:        1,
				Rules:          []string{"Require idempotency key"},
				CornerCases:    []string{"Handle expired coupon"},
				WhyRefs:        []decision.WhyReference{{SourceType: "plan", SourceID: "plan-checkout-01", Summary: "Checkout v2"}},
				Gates:          []agent.GateStatusSummary{{GateDecisionID: "gd-1", GateID: "gate1_spec_review", State: "active"}},
			},
		},
	}

	cases := []struct {
		agentType      agent.AgentType
		wantConfigFile string
		wantEnvMarker  string
		wantCmdPrefix  string
		wantCmdSubstr  string
	}{
		{
			agentType:      agent.AgentClaudeCode,
			wantConfigFile: ".mcp.json",
			wantEnvMarker:  "${SDLC_AGENT_PAT}",
			wantCmdPrefix:  "claude ",
			wantCmdSubstr:  "plan.read_spec (bu_id=bu-alpha, plan_id=plan-checkout-01)",
		},
		{
			agentType:      agent.AgentCodex,
			wantConfigFile: "config.toml",
			wantEnvMarker:  `bearer_token_env_var = "SDLC_AGENT_PAT"`,
			wantCmdPrefix:  "codex ",
			wantCmdSubstr:  "plan.start_build / plan.submit_evidence",
		},
		{
			agentType:      agent.AgentGeminiCLI,
			wantConfigFile: "settings.json",
			wantEnvMarker:  "$SDLC_AGENT_PAT",
			wantCmdPrefix:  "gemini ",
			wantCmdSubstr:  "plan.read_spec (bu_id=bu-alpha, plan_id=plan-checkout-01)",
		},
		{
			agentType:      agent.AgentCursor,
			wantConfigFile: ".cursor/mcp.json",
			wantEnvMarker:  "${env:SDLC_AGENT_PAT}",
			wantCmdPrefix:  "cursor ~/'workspace/bu-alpha' # ",
			wantCmdSubstr:  "plan.read_spec",
		},
		{
			agentType:      agent.AgentCustomMCP,
			wantConfigFile: "mcp-client-config.json",
			wantEnvMarker:  `"env": "SDLC_AGENT_PAT"`,
			wantCmdPrefix:  "mcp-client --endpoint 'https://control.example.internal/mcp' --tool plan.read_spec --bu 'bu-alpha' --plan 'plan-checkout-01'",
			wantCmdSubstr:  "--plan 'plan-checkout-01'",
		},
	}

	r := adapteragent.NewRenderer()
	for _, tc := range cases {
		for _, format := range []agent.OutputFormat{agent.FormatMarkdown, agent.FormatJSON} {
			t.Run(string(tc.agentType)+"/"+string(format), func(t *testing.T) {
				prof := agent.DefaultProfile("usr-builder-1", now)
				prof.AgentType = tc.agentType
				prof.OutputFormat = format

				pkg, err := r.RenderPlanHandoff(prof, in, endpoint, now)
				if err != nil {
					t.Fatalf("RenderPlanHandoff(%s, %s) err = %v", tc.agentType, format, err)
				}
				if pkg.ConfigFileName != tc.wantConfigFile {
					t.Fatalf("ConfigFileName = %q, want %q", pkg.ConfigFileName, tc.wantConfigFile)
				}
				if !strings.Contains(pkg.ConfigSnippet, tc.wantEnvMarker) {
					t.Fatalf("ConfigSnippet missing env marker %q:\n%s", tc.wantEnvMarker, pkg.ConfigSnippet)
				}
				if !strings.HasPrefix(pkg.CommandTemplate, tc.wantCmdPrefix) {
					t.Fatalf("CommandTemplate = %q, want prefix %q", pkg.CommandTemplate, tc.wantCmdPrefix)
				}
				if !strings.Contains(pkg.CommandTemplate, tc.wantCmdSubstr) {
					t.Fatalf("CommandTemplate = %q, want substr %q", pkg.CommandTemplate, tc.wantCmdSubstr)
				}

				for _, text := range []string{pkg.ConfigSnippet, pkg.CommandTemplate, pkg.WorkBrief, pkg.MCPEndpoint} {
					if agent.ContainsPlaintextPAT(text) || strings.Contains(strings.ToLower(text), "pat_") {
						t.Fatalf("plaintext pat_ leaked in %s output: %q", tc.agentType, text)
					}
				}

				if format == agent.FormatJSON {
					var parsed map[string]any
					if err := json.Unmarshal([]byte(pkg.WorkBrief), &parsed); err != nil {
						t.Fatalf("WorkBrief JSON invalid: %v\n%s", err, pkg.WorkBrief)
					}
					if parsed["plan_id"] != in.PlanID || parsed["delegation_id"] != in.DelegationID {
						t.Fatalf("unexpected WorkBrief JSON fields: %+v", parsed)
					}
				} else {
					if !strings.Contains(pkg.WorkBrief, "plan.read_spec") || !strings.Contains(pkg.WorkBrief, "node-api-1") {
						t.Fatalf("WorkBrief Markdown missing workflow or node details:\n%s", pkg.WorkBrief)
					}
				}
			})
		}
	}
}

// @bdd-scenario:PAH_UC2_1
func TestRenderer_RenderPlanHandoff_RejectsPlaintextPATAndInvalidAgent(t *testing.T) {
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	r := adapteragent.NewRenderer()
	prof := agent.DefaultProfile("usr-builder-1", now)
	in := adapteragent.PlanHandoffInput{
		BUID:            "bu-alpha",
		PlanID:          "plan-1",
		DelegationID:    "del-1",
		SnapshotVersion: 1,
		Title:           "Plan Title",
		AppliedNodeIDs:  []string{"node-1"},
	}

	_, err := r.RenderPlanHandoff(prof, in, "https://control.example/mcp?token=pat_0123456789abcdef0123456789abcdef", now)
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) || rv.Code != "PLAINTEXT_TOKEN_FORBIDDEN" {
		t.Fatalf("endpoint pat_ err = %v, want PLAINTEXT_TOKEN_FORBIDDEN", err)
	}

	leakyIn := in
	leakyIn.Title = "Leak pat_abcdef0123456789abcdef0123456789"
	_, err = r.RenderPlanHandoff(prof, leakyIn, "https://control.example/mcp", now)
	if !errors.As(err, &rv) || rv.Code != "PLAINTEXT_TOKEN_FORBIDDEN" {
		t.Fatalf("title pat_ err = %v, want PLAINTEXT_TOKEN_FORBIDDEN", err)
	}

	badProf := prof
	badProf.AgentType = agent.AgentType("unknown_agent")
	_, err = r.RenderPlanHandoff(badProf, in, "https://control.example/mcp", now)
	if !errors.As(err, &rv) || rv.Code != "INVALID_AGENT_TYPE" {
		t.Fatalf("invalid agent err = %v, want INVALID_AGENT_TYPE", err)
	}
}

// @bdd-scenario:PAH_UC2_1
func TestRenderer_RenderPlanHandoff_ShellInjectionSafe(t *testing.T) {
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	r := adapteragent.NewRenderer()

	maliciousTitles := []struct {
		name  string
		title string
	}{
		{name: "command_subst", title: "$(rm -rf /)"},
		{name: "backticks", title: "`id`"},
		{name: "single_quotes", title: "'quoted'"},
		{name: "newline_breakout", title: "safe\n$(whoami)"},
	}

	cliCases := []struct {
		agentType agent.AgentType
		bin       string
	}{
		{agent.AgentClaudeCode, "claude"},
		{agent.AgentCodex, "codex"},
		{agent.AgentGeminiCLI, "gemini"},
	}

	for _, tc := range maliciousTitles {
		in := adapteragent.PlanHandoffInput{
			BUID:            "bu-alpha",
			PlanID:          "plan-1",
			DelegationID:    "del-1",
			SnapshotVersion: 1,
			Title:           tc.title,
			AppliedNodeIDs:  []string{"node-1"},
		}
		for _, cli := range cliCases {
			t.Run(string(cli.agentType)+"/"+tc.name, func(t *testing.T) {
				prof := agent.DefaultProfile("usr-builder-1", now)
				prof.AgentType = cli.agentType
				pkg, err := r.RenderPlanHandoff(prof, in, "https://control.example/mcp", now)
				if err != nil {
					t.Fatalf("RenderPlanHandoff err = %v", err)
				}
				wantPrefix := cli.bin + " '"
				if !strings.HasPrefix(pkg.CommandTemplate, wantPrefix) || !strings.HasSuffix(pkg.CommandTemplate, "'") {
					t.Fatalf("CommandTemplate not POSIX single-quoted: %q", pkg.CommandTemplate)
				}
				if strings.HasPrefix(pkg.CommandTemplate, cli.bin+` "`) {
					t.Fatalf("CommandTemplate used Go %%q double quotes: %q", pkg.CommandTemplate)
				}
				if tc.name == "single_quotes" && !strings.Contains(pkg.CommandTemplate, `'"'"'quoted'"'"'`) {
					t.Fatalf("single quotes not POSIX-escaped: %q", pkg.CommandTemplate)
				}
			})
		}

		t.Run("cursor/"+tc.name, func(t *testing.T) {
			prof := agent.DefaultProfile("usr-builder-1", now)
			prof.AgentType = agent.AgentCursor
			pkg, err := r.RenderPlanHandoff(prof, in, "https://control.example/mcp", now)
			if err != nil {
				t.Fatalf("RenderPlanHandoff err = %v", err)
			}
			if !strings.HasPrefix(pkg.CommandTemplate, "cursor ~/'workspace/bu-alpha' # '") || !strings.HasSuffix(pkg.CommandTemplate, "'") {
				t.Fatalf("cursor CommandTemplate not POSIX single-quoted: %q", pkg.CommandTemplate)
			}
			if strings.ContainsAny(pkg.CommandTemplate, "\r\n") {
				t.Fatalf("cursor CommandTemplate contains raw newline: %q", pkg.CommandTemplate)
			}
			if tc.name == "single_quotes" && !strings.Contains(pkg.CommandTemplate, `'"'"'quoted'"'"'`) {
				t.Fatalf("cursor single quotes not POSIX-escaped: %q", pkg.CommandTemplate)
			}
		})
	}

	t.Run("custom_mcp/malicious_fields", func(t *testing.T) {
		prof := agent.DefaultProfile("usr-builder-1", now)
		prof.AgentType = agent.AgentCustomMCP
		in := adapteragent.PlanHandoffInput{
			BUID:            "bu-'alpha'$(id)",
			PlanID:          "plan-`whoami`",
			DelegationID:    "del-1",
			SnapshotVersion: 1,
			Title:           "$(rm -rf /)",
			AppliedNodeIDs:  []string{"node-1"},
		}
		endpoint := "https://control.example/mcp?x='a'&y=$(id)"
		pkg, err := r.RenderPlanHandoff(prof, in, endpoint, now)
		if err != nil {
			t.Fatalf("RenderPlanHandoff custom_mcp err = %v", err)
		}
		want := `mcp-client --endpoint 'https://control.example/mcp?x='"'"'a'"'"'&y=$(id)' --tool plan.read_spec --bu 'bu-'"'"'alpha'"'"'$(id)' --plan 'plan-` + "`whoami`" + `'`
		if pkg.CommandTemplate != want {
			t.Fatalf("custom_mcp CommandTemplate =\n  %s\nwant:\n  %s", pkg.CommandTemplate, want)
		}
	})
}
