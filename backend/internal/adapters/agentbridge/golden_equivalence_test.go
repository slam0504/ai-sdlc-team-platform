package agentbridge_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"

	adapteragent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

func TestRenderer_GoldenEquivalence(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "golden", "renderer_outputs.json"))
	if err != nil {
		t.Fatalf("read golden renderer_outputs.json: %v", err)
	}

	var golden struct {
		Cases []struct {
			Name        string                      `json:"name"`
			Profile     agent.Profile               `json:"profile"`
			Node        auditstore.DecisionNodeView `json:"node"`
			Edges       []agent.EdgeSummary         `json:"edges"`
			Gates       []agent.GateStatusSummary   `json:"gates"`
			MCPEndpoint string                      `json:"mcp_endpoint"`
			Now         time.Time                   `json:"now"`
			Output      agent.HandoffPackage        `json:"output"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatalf("unmarshal renderer_outputs.json: %v", err)
	}
	if len(golden.Cases) != 12 {
		t.Fatalf("expected 12 golden render cases, got %d", len(golden.Cases))
	}

	r := adapteragent.NewRenderer()
	for _, tc := range golden.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := r.Render(tc.Profile, tc.Node, tc.Edges, tc.Gates, tc.MCPEndpoint, tc.Now)
			if err != nil {
				t.Fatalf("Render(%s) unexpected error: %v", tc.Name, err)
			}
			// Normalize empty vs nil slices after JSON roundtrip.
			if got.WhySummaries == nil {
				got.WhySummaries = []string{}
			}
			if tc.Output.WhySummaries == nil {
				tc.Output.WhySummaries = []string{}
			}
			if !reflect.DeepEqual(got, tc.Output) {
				t.Fatalf("Render(%s) mismatch:\ngot:  %+v\nwant: %+v", tc.Name, got, tc.Output)
			}
		})
	}
}

func TestTemplateRegistry_ExtendAndSwap(t *testing.T) {
	now := time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC)
	node := auditstore.DecisionNodeView{
		NodeID:           "node-spec-500",
		BUID:             "bu-alpha",
		NodeType:         decision.NodeSpec,
		LifecycleState:   decision.StateActive,
		AggregateVersion: 1,
		Title:            "Windsurf Custom Spec",
		Summary:          "Test extensible template registry",
	}

	// Extend: register a 6th AgentType without modifying Renderer core.
	const windsurfType agent.AgentType = "windsurf"
	reg := adapteragent.NewDefaultTemplateRegistry()
	if err := reg.Register(adapteragent.AgentTemplateSpec{
		AgentType:      windsurfType,
		ConfigFileName: ".windsurf/mcp.json",
		RenderConfig: func(ctx adapteragent.TemplateContext) (string, string, error) {
			return `{"server":"` + ctx.Endpoint + `"}`, "windsurf --goal " + ctx.GoalLink, nil
		},
	}); err != nil {
		t.Fatalf("Register(windsurf): %v", err)
	}

	r := adapteragent.NewRendererWithRegistry(reg)
	prof := agent.DefaultProfile("usr-alpha-builder", now)
	prof.AgentType = windsurfType

	pkg, err := r.Render(prof, node, nil, nil, "http://127.0.0.1:8080/mcp", now)
	if err != nil {
		t.Fatalf("Render(windsurf): %v", err)
	}
	if pkg.ConfigFileName != ".windsurf/mcp.json" || pkg.CommandTemplate != "windsurf --goal bu://bu-alpha/nodes/node-spec-500" {
		t.Fatalf("unexpected custom package: %+v", pkg)
	}

	// Swap: override an existing AgentType template in custom registry.
	if err := reg.Register(adapteragent.AgentTemplateSpec{
		AgentType:      agent.AgentCodex,
		ConfigFileName: "codex-custom.toml",
		RenderConfig: func(ctx adapteragent.TemplateContext) (string, string, error) {
			return "endpoint=" + ctx.Endpoint, "codex-custom " + ctx.GoalLink, nil
		},
	}); err != nil {
		t.Fatalf("Register(codex override): %v", err)
	}
	profCodex := agent.DefaultProfile("usr-alpha-builder", now)
	profCodex.AgentType = agent.AgentCodex
	codexPkg, err := r.Render(profCodex, node, nil, nil, "http://127.0.0.1:8080/mcp", now)
	if err != nil {
		t.Fatalf("Render(swapped codex): %v", err)
	}
	if codexPkg.ConfigFileName != "codex-custom.toml" {
		t.Fatalf("swapped codex ConfigFileName = %q, want codex-custom.toml", codexPkg.ConfigFileName)
	}

	// Security invariant: ContainsPlaintextPAT MUST still block leaky registered templates.
	const leakyType agent.AgentType = "leaky_agent"
	if err := reg.Register(adapteragent.AgentTemplateSpec{
		AgentType:      leakyType,
		ConfigFileName: "leaky.json",
		RenderConfig: func(ctx adapteragent.TemplateContext) (string, string, error) {
			return `{"token":"pat_0123456789abcdef0123456789abcdef"}`, "leaky", nil
		},
	}); err != nil {
		t.Fatalf("Register(leaky_agent): %v", err)
	}
	profLeaky := agent.DefaultProfile("usr-alpha-builder", now)
	profLeaky.AgentType = leakyType
	_, leakErr := r.Render(profLeaky, node, nil, nil, "http://127.0.0.1:8080/mcp", now)
	var rv *ddd.RuleViolation
	if !errors.As(leakErr, &rv) || rv.Code != "PLAINTEXT_TOKEN_FORBIDDEN" {
		t.Fatalf("leaky template err = %v, want PLAINTEXT_TOKEN_FORBIDDEN", leakErr)
	}
}
