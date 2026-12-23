package agent

import (
	"slices"
	"strings"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
)

// AgentType enumerates the 5 supported employee local AI agent types.
type AgentType string

const (
	AgentClaudeCode AgentType = "claude_code"
	AgentCodex      AgentType = "codex"
	AgentGeminiCLI  AgentType = "gemini_cli"
	AgentCursor     AgentType = "cursor"
	AgentCustomMCP  AgentType = "custom_mcp"
)

var validAgentTypes = []AgentType{
	AgentClaudeCode,
	AgentCodex,
	AgentGeminiCLI,
	AgentCursor,
	AgentCustomMCP,
}

// ParseAgentType validates raw into a supported AgentType.
func ParseAgentType(raw string) (AgentType, error) {
	t := AgentType(strings.TrimSpace(raw))
	if !t.IsValid() {
		return "", ddd.NewRuleViolation("INVALID_AGENT_TYPE", "unsupported agent_type: "+raw)
	}
	return t, nil
}

// IsValid reports whether t is one of the 5 supported agent types.
func (t AgentType) IsValid() bool {
	return slices.Contains(validAgentTypes, t)
}

// OutputFormat enumerates preferred handoff payload formats.
type OutputFormat string

const (
	FormatMarkdown OutputFormat = "markdown"
	FormatJSON     OutputFormat = "json"
)

// ParseOutputFormat validates raw into a supported OutputFormat.
func ParseOutputFormat(raw string) (OutputFormat, error) {
	if strings.TrimSpace(raw) == "" {
		return FormatMarkdown, nil
	}
	f := OutputFormat(strings.TrimSpace(raw))
	if f != FormatMarkdown && f != FormatJSON {
		return "", ddd.NewRuleViolation("INVALID_OUTPUT_FORMAT", "output_format must be markdown or json")
	}
	return f, nil
}

// Profile holds an employee's configurable local AI Agent preferences.
type Profile struct {
	UserID                string
	AgentType             AgentType
	WorkspacePathTemplate string
	OutputFormat          OutputFormat
	EnabledTools          []string
	CustomConfig          map[string]string
	UpdatedAt             time.Time
}

// DefaultProfile returns a sensible default Profile for a user.
func DefaultProfile(userID string, now time.Time) Profile {
	return Profile{
		UserID:                userID,
		AgentType:             AgentClaudeCode,
		WorkspacePathTemplate: "~/workspace/{bu_id}",
		OutputFormat:          FormatMarkdown,
		EnabledTools:          []string{"promise.read", "goal.get_snapshot", "spec.propose", "goal.start", "taskrun.submit_evidence", "gate.request_approval"},
		CustomConfig:          map[string]string{},
		UpdatedAt:             now.UTC(),
	}
}

// GateStatusSummary summarizes a relevant gate's state in a work handoff package.
type GateStatusSummary struct {
	GateDecisionID string
	GateID         string
	State          string
}

// EdgeSummary summarizes an adjacent ImpactEdge in a work handoff package.
type EdgeSummary struct {
	Direction    string // "upstream" | "downstream"
	EdgeType     string
	PeerNodeID   string
	PeerTitle    string
	PeerState    string
}

// HandoffPackage is the structured work-parameter bundle generated for an employee's local AI agent.
type HandoffPackage struct {
	AgentType        AgentType
	ConfigFileName   string
	ConfigSnippet    string
	CommandTemplate  string
	BUID             string
	NodeID           string
	NodeType         string
	Title            string
	Summary          string
	LifecycleState   string
	AggregateVersion int64
	WhySummaries     []string
	Rules            []string
	CornerCases      []string
	RelatedEdges     []EdgeSummary
	Gates            []GateStatusSummary
	MCPEndpoint      string
	OutputFormat     OutputFormat
	WorkBrief        string
	GeneratedAt      time.Time
}
