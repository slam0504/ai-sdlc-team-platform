package agentbridge

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
)

// TemplateContext carries resolved inputs for rendering an AgentType's MCP config and CLI command.
type TemplateContext struct {
	AgentType    agent.AgentType
	Endpoint     string
	ResolvedWS   string
	BUID         string
	NodeID       string
	GoalLink     string
	EnabledTools []string
}

// AgentTemplateSpec declaratively describes how an AgentType renders its MCP config and command template.
type AgentTemplateSpec struct {
	AgentType      agent.AgentType
	ConfigFileName string
	RenderConfig   func(ctx TemplateContext) (configSnippet string, commandTemplate string, err error)
}

// TemplateRegistry stores declarative AgentTemplateSpec entries keyed by AgentType.
type TemplateRegistry struct {
	mu    sync.RWMutex
	specs map[agent.AgentType]AgentTemplateSpec
}

// NewTemplateRegistry constructs an empty TemplateRegistry.
func NewTemplateRegistry() *TemplateRegistry {
	return &TemplateRegistry{
		specs: make(map[agent.AgentType]AgentTemplateSpec),
	}
}

// Register adds or replaces an AgentTemplateSpec in the registry.
func (r *TemplateRegistry) Register(spec AgentTemplateSpec) error {
	at := agent.AgentType(strings.TrimSpace(string(spec.AgentType)))
	if at == "" {
		return ddd.NewRuleViolation("INVALID_AGENT_TYPE", "agent_type is required for template registration")
	}
	if strings.TrimSpace(spec.ConfigFileName) == "" {
		return ddd.NewRuleViolation("INVALID_TEMPLATE_SPEC", "config_file_name is required")
	}
	if spec.RenderConfig == nil {
		return ddd.NewRuleViolation("INVALID_TEMPLATE_SPEC", "render_config function is required")
	}
	spec.AgentType = at
	r.mu.Lock()
	defer r.mu.Unlock()
	r.specs[at] = spec
	return nil
}

// Lookup returns the registered AgentTemplateSpec for agentType, if present.
func (r *TemplateRegistry) Lookup(agentType agent.AgentType) (AgentTemplateSpec, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	spec, ok := r.specs[agentType]
	return spec, ok
}

// RegisteredTypes returns a sorted list of all registered AgentTypes.
func (r *TemplateRegistry) RegisteredTypes() []agent.AgentType {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]agent.AgentType, 0, len(r.specs))
	for k := range maps.Keys(r.specs) {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// DefaultTemplateSpecs returns the declarative template specs for the 5 canonical AgentTypes.
func DefaultTemplateSpecs() []AgentTemplateSpec {
	return []AgentTemplateSpec{
		{
			AgentType:      agent.AgentClaudeCode,
			ConfigFileName: ".mcp.json",
			RenderConfig: func(ctx TemplateContext) (string, string, error) {
				raw, err := marshalPrettyJSON(map[string]any{
					"mcpServers": map[string]any{
						"ai-sdlc-control-plane": map[string]any{
							"type": "http",
							"url":  ctx.Endpoint,
							"headers": map[string]string{
								"Authorization": "Bearer ${SDLC_AGENT_PAT}",
							},
						},
					},
				})
				return raw, fmt.Sprintf(`claude "/goal %s"`, ctx.GoalLink), err
			},
		},
		{
			AgentType:      agent.AgentCodex,
			ConfigFileName: "config.toml",
			RenderConfig: func(ctx TemplateContext) (string, string, error) {
				snippet := fmt.Sprintf("[mcp_servers.ai_sdlc_control_plane]\nurl = %s\nbearer_token_env_var = \"SDLC_AGENT_PAT\"\n", strconv.Quote(ctx.Endpoint))
				return snippet, fmt.Sprintf(`codex "/goal %s"`, ctx.GoalLink), nil
			},
		},
		{
			AgentType:      agent.AgentGeminiCLI,
			ConfigFileName: "settings.json",
			RenderConfig: func(ctx TemplateContext) (string, string, error) {
				raw, err := marshalPrettyJSON(map[string]any{
					"mcpServers": map[string]any{
						"ai-sdlc-control-plane": map[string]any{
							"httpUrl": ctx.Endpoint,
							"headers": map[string]string{
								"Authorization": "Bearer $SDLC_AGENT_PAT",
							},
						},
					},
				})
				return raw, fmt.Sprintf(`gemini "/goal %s"`, ctx.GoalLink), err
			},
		},
		{
			AgentType:      agent.AgentCursor,
			ConfigFileName: ".cursor/mcp.json",
			RenderConfig: func(ctx TemplateContext) (string, string, error) {
				raw, err := marshalPrettyJSON(map[string]any{
					"mcpServers": map[string]any{
						"ai-sdlc-control-plane": map[string]any{
							"url": ctx.Endpoint,
							"headers": map[string]string{
								"Authorization": "Bearer ${env:SDLC_AGENT_PAT}",
							},
						},
					},
				})
				return raw, fmt.Sprintf("cursor %s # /goal %s", posixShellPathExpr(ctx.ResolvedWS), ctx.GoalLink), err
			},
		},
		{
			AgentType:      agent.AgentCustomMCP,
			ConfigFileName: "mcp-client-config.json",
			RenderConfig: func(ctx TemplateContext) (string, string, error) {
				raw, err := marshalPrettyJSON(map[string]any{
					"transport": "streamable-http",
					"endpoint":  ctx.Endpoint,
					"auth": map[string]string{
						"type": "bearer",
						"env":  "SDLC_AGENT_PAT",
					},
					"enabled_tools": ctx.EnabledTools,
				})
				return raw, fmt.Sprintf("mcp-client --endpoint %s --tool goal.get_snapshot --bu %s --node %s", ctx.Endpoint, ctx.BUID, ctx.NodeID), err
			},
		},
	}
}

// NewDefaultTemplateRegistry builds a TemplateRegistry preloaded with the 5 canonical AgentTypes.
func NewDefaultTemplateRegistry() *TemplateRegistry {
	reg := NewTemplateRegistry()
	for _, spec := range DefaultTemplateSpecs() {
		if err := reg.Register(spec); err != nil {
			panic(err)
		}
	}
	return reg
}
