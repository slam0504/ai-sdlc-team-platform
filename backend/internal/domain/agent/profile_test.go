package agent

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
)

func TestValidateProfile_DefaultsAndValidCases(t *testing.T) {
	now := time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)
	for _, at := range []AgentType{AgentClaudeCode, AgentCodex, AgentGeminiCLI, AgentCursor, AgentCustomMCP} {
		prof, err := ValidateProfile(Profile{
			UserID:    "usr-alpha-builder",
			AgentType: at,
			UpdatedAt: now,
		})
		if err != nil {
			t.Fatalf("ValidateProfile(%s) unexpected error: %v", at, err)
		}
		if prof.WorkspacePathTemplate != "~/workspace/{bu_id}" {
			t.Fatalf("default workspace template = %q", prof.WorkspacePathTemplate)
		}
		if prof.OutputFormat != FormatMarkdown {
			t.Fatalf("default output format = %q", prof.OutputFormat)
		}
		if !slices.Equal(prof.EnabledTools, ValidToolNames()) {
			t.Fatalf("default enabled tools = %v, want %v", prof.EnabledTools, ValidToolNames())
		}
	}

	prof, err := ValidateProfile(Profile{
		UserID:                "usr-alpha-builder",
		AgentType:             AgentCodex,
		WorkspacePathTemplate: "/Users/dev/src/{bu_id}",
		OutputFormat:          FormatJSON,
		EnabledTools:          []string{"promise.read", "goal.get_snapshot", "promise.read"},
		CustomConfig:          map[string]string{"model": "gpt-5.3-codex"},
		UpdatedAt:             now,
	})
	if err != nil {
		t.Fatalf("ValidateProfile custom unexpected error: %v", err)
	}
	if !slices.Equal(prof.EnabledTools, []string{"promise.read", "goal.get_snapshot"}) {
		t.Fatalf("deduplicated enabled tools = %v", prof.EnabledTools)
	}
}

func TestValidateProfile_Rejections(t *testing.T) {
	tooMany := make(map[string]string, 21)
	for i := 0; i < 21; i++ {
		tooMany[fmt.Sprintf("k%02d", i)] = "v"
	}

	cases := []struct {
		name     string
		prof     Profile
		wantCode string
	}{
		{
			name:     "empty user id",
			prof:     Profile{UserID: "  ", AgentType: AgentClaudeCode},
			wantCode: "USER_ID_REQUIRED",
		},
		{
			name:     "invalid agent type",
			prof:     Profile{UserID: "usr-1", AgentType: "unknown_bot"},
			wantCode: "INVALID_AGENT_TYPE",
		},
		{
			name:     "invalid output format",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, OutputFormat: "xml"},
			wantCode: "INVALID_OUTPUT_FORMAT",
		},
		{
			name:     "newline in workspace template",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, WorkspacePathTemplate: "~/ws\nrm -rf"},
			wantCode: "INVALID_WORKSPACE_TEMPLATE",
		},
		{
			name:     "too long workspace template",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, WorkspacePathTemplate: strings.Repeat("a", 257)},
			wantCode: "INVALID_WORKSPACE_TEMPLATE",
		},
		{
			name:     "invalid mcp tool",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, EnabledTools: []string{"gate.approve"}},
			wantCode: "INVALID_MCP_TOOL",
		},
		{
			name:     "too many custom config entries",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, CustomConfig: tooMany},
			wantCode: "TOO_MANY_CUSTOM_CONFIG_ENTRIES",
		},
		{
			name:     "control char in custom config",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, CustomConfig: map[string]string{"k": "v\x00"}},
			wantCode: "INVALID_CUSTOM_CONFIG",
		},
		{
			name:     "plaintext pat in workspace template",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, WorkspacePathTemplate: "~/work/pat_SECRET_123"},
			wantCode: "SECRET_IN_PROFILE",
		},
		{
			name:     "plaintext pat in custom config value",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, CustomConfig: map[string]string{"token": "pat_secret123"}},
			wantCode: "SECRET_IN_PROFILE",
		},
		{
			name:     "plaintext equals pat in custom config value",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, CustomConfig: map[string]string{"auth": "token=pat_TEST_ONLY"}},
			wantCode: "SECRET_IN_PROFILE",
		},
		{
			name:     "plaintext colon pat in custom config value",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, CustomConfig: map[string]string{"auth": "auth:pat_abc"}},
			wantCode: "SECRET_IN_PROFILE",
		},
		{
			name:     "plaintext bearer pat in custom config value",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, CustomConfig: map[string]string{"auth": "Bearer pat_xyz"}},
			wantCode: "SECRET_IN_PROFILE",
		},
		{
			name:     "plaintext uppercase pat in custom config value",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, CustomConfig: map[string]string{"auth": "PAT_UPPER"}},
			wantCode: "SECRET_IN_PROFILE",
		},
		{
			name:     "plaintext quoted pat in custom config value",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, CustomConfig: map[string]string{"auth": `"pat_123"`}},
			wantCode: "SECRET_IN_PROFILE",
		},
		{
			name:     "plaintext underscore prefix pat in custom config value",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, CustomConfig: map[string]string{"auth": "my_pat_123"}},
			wantCode: "SECRET_IN_PROFILE",
		},
		{
			name:     "plaintext pat in custom config key",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, CustomConfig: map[string]string{"pat_KEY_999": "v"}},
			wantCode: "SECRET_IN_PROFILE",
		},
		{
			name:     "alphanumeric prefixed full issued pat in workspace template",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, WorkspacePathTemplate: "prefixpat_" + strings.Repeat("a", 64)},
			wantCode: "SECRET_IN_PROFILE",
		},
		{
			name:     "alphanumeric prefixed full issued pat in custom config key",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, CustomConfig: map[string]string{"prefixpat_" + strings.Repeat("b", 64): "v"}},
			wantCode: "SECRET_IN_PROFILE",
		},
		{
			name:     "alphanumeric prefixed full issued pat in custom config value",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, CustomConfig: map[string]string{"auth": "prefixpat_" + strings.Repeat("c", 64)}},
			wantCode: "SECRET_IN_PROFILE",
		},
		{
			name:     "full issued pat in invalid agent type does not echo token",
			prof:     Profile{UserID: "usr-1", AgentType: AgentType("pat_" + strings.Repeat("d", 64))},
			wantCode: "INVALID_AGENT_TYPE",
		},
		{
			name:     "full issued pat in invalid enabled tool does not echo token",
			prof:     Profile{UserID: "usr-1", AgentType: AgentClaudeCode, EnabledTools: []string{"pat_" + strings.Repeat("e", 64)}},
			wantCode: "INVALID_MCP_TOOL",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateProfile(tc.prof)
			if err == nil {
				t.Fatalf("expected error %s, got nil", tc.wantCode)
			}
			var rv *ddd.RuleViolation
			if !errors.As(err, &rv) {
				t.Fatalf("expected RuleViolation, got %T: %v", err, err)
			}
			if rv.Code != tc.wantCode {
				t.Fatalf("RuleViolation code = %q, want %q (%s)", rv.Code, tc.wantCode, rv.Message)
			}
			if strings.Contains(strings.ToLower(rv.Message), "pat_") {
				t.Fatalf("RuleViolation message must not echo plaintext pat_: %q", rv.Message)
			}
		})
	}
}

func TestValidateProfile_AllowedPlaceholdersAndNormalWords(t *testing.T) {
	prof, err := ValidateProfile(Profile{
		UserID:                "usr-1",
		AgentType:             AgentClaudeCode,
		WorkspacePathTemplate: "~/workspace/{bu_id}",
		CustomConfig: map[string]string{
			"env_name":    "SDLC_AGENT_PAT",
			"header":      "Bearer ${SDLC_AGENT_PAT}",
			"compat_mode": "compat_mode",
		},
	})
	if err != nil {
		t.Fatalf("expected placeholders/compat_mode to be allowed, got err: %v", err)
	}
	if prof.CustomConfig["compat_mode"] != "compat_mode" {
		t.Fatalf("unexpected custom config: %+v", prof.CustomConfig)
	}
}

func TestParsePlanLink(t *testing.T) {
	id, err := ParsePlanLink("bu-alpha", "node-abc-123")
	if err != nil || id != "node-abc-123" {
		t.Fatalf("direct node id: id=%q err=%v", id, err)
	}

	id, err = ParsePlanLink("bu-alpha", "bu://bu-alpha/nodes/node-abc-123")
	if err != nil || id != "node-abc-123" {
		t.Fatalf("bu nodes link: id=%q err=%v", id, err)
	}

	id, err = ParsePlanLink("bu-alpha", "bu://bu-alpha/specs/node-spec-9")
	if err != nil || id != "node-spec-9" {
		t.Fatalf("bu specs link: id=%q err=%v", id, err)
	}

	_, err = ParsePlanLink("bu-alpha", "bu://bu-beta/nodes/node-abc-123")
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) || rv.Code != "PLAN_LINK_BU_MISMATCH" {
		t.Fatalf("expected PLAN_LINK_BU_MISMATCH, got %v", err)
	}
	if strings.Contains(rv.Message, "bu-beta") || strings.Contains(rv.Message, "bu-alpha") {
		t.Fatalf("PLAN_LINK_BU_MISMATCH must not echo user input: %q", rv.Message)
	}

	fullPAT := "pat_" + strings.Repeat("f", 64)
	if _, err := ParseAgentType(fullPAT); err == nil {
		t.Fatalf("ParseAgentType(%q) expected error, got nil", fullPAT)
	} else if strings.Contains(strings.ToLower(err.Error()), "pat_") {
		t.Fatalf("ParseAgentType error must not echo plaintext pat_: %q", err.Error())
	}

	for _, bad := range []string{"", "bu://bu-alpha/other/node-1", "bu://bu-alpha/nodes/node-1/extra", "invalid-node"} {
		if _, err := ParsePlanLink("bu-alpha", bad); err == nil {
			t.Fatalf("ParsePlanLink(%q) expected error, got nil", bad)
		}
	}
}
