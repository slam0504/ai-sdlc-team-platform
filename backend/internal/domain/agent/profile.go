package agent

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
)

var (
	plaintextPATPattern  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])pat_[a-z0-9]`)
	fullIssuedPATPattern = regexp.MustCompile(`(?i)pat_[0-9a-f]{32,}`)
)

const (
	ToolPromiseRead           = "promise.read"
	ToolGoalGetSnapshot       = "goal.get_snapshot"
	ToolSpecPropose           = "spec.propose"
	ToolGoalStart             = "goal.start"
	ToolTaskRunSubmitEvidence = "taskrun.submit_evidence"
	ToolGateRequestApproval   = "gate.request_approval"
	ToolPlanReadSpec          = "plan.read_spec"
	ToolPlanReadChanges       = "plan.read_changes"
	ToolPlanStartBuild        = "plan.start_build"
	ToolPlanSubmitEvidence    = "plan.submit_evidence"

	defaultWorkspaceTemplate = "~/workspace/{bu_id}"
	maxWorkspaceTemplateLen  = 256
	maxCustomConfigEntries   = 20
)

var validTools = []string{
	ToolPromiseRead,
	ToolGoalGetSnapshot,
	ToolSpecPropose,
	ToolGoalStart,
	ToolTaskRunSubmitEvidence,
	ToolGateRequestApproval,
	ToolPlanReadSpec,
	ToolPlanReadChanges,
	ToolPlanStartBuild,
	ToolPlanSubmitEvidence,
}

// ValidToolNames returns the canonical list of supported MCP tools.
func ValidToolNames() []string {
	return slices.Clone(validTools)
}

// ValidateProfile validates and normalizes an employee's local AI Agent Profile.
func ValidateProfile(p Profile) (Profile, error) {
	userID := strings.TrimSpace(p.UserID)
	if userID == "" {
		return Profile{}, ddd.NewRuleViolation("USER_ID_REQUIRED", "user_id is required")
	}

	agentType, err := ParseAgentType(string(p.AgentType))
	if err != nil {
		return Profile{}, err
	}

	outputFormat, err := ParseOutputFormat(string(p.OutputFormat))
	if err != nil {
		return Profile{}, err
	}

	tpl := strings.TrimSpace(p.WorkspacePathTemplate)
	if tpl == "" {
		tpl = defaultWorkspaceTemplate
	}
	if hasControlChars(tpl) || utf8.RuneCountInString(tpl) > maxWorkspaceTemplateLen {
		return Profile{}, ddd.NewRuleViolation(
			"INVALID_WORKSPACE_TEMPLATE",
			"workspace_path_template must not contain control characters and must be <= 256 characters",
		)
	}
	if ContainsPlaintextPAT(tpl) {
		return Profile{}, ddd.NewRuleViolation(
			"SECRET_IN_PROFILE",
			"workspace_path_template must not contain plaintext agent token",
		)
	}

	var enabled []string
	if len(p.EnabledTools) == 0 {
		enabled = ValidToolNames()
	} else {
		enabled = make([]string, 0, len(p.EnabledTools))
		for _, raw := range p.EnabledTools {
			tool := strings.TrimSpace(raw)
			if tool == "" || !slices.Contains(validTools, tool) {
				return Profile{}, ddd.NewRuleViolation("INVALID_MCP_TOOL", "unsupported mcp tool in enabled_tools")
			}
			if !slices.Contains(enabled, tool) {
				enabled = append(enabled, tool)
			}
		}
	}

	if len(p.CustomConfig) > maxCustomConfigEntries {
		return Profile{}, ddd.NewRuleViolation("TOO_MANY_CUSTOM_CONFIG_ENTRIES", "custom_config cannot exceed 20 entries")
	}
	cleanConfig := make(map[string]string, len(p.CustomConfig))
	for rawKey, val := range p.CustomConfig {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			return Profile{}, ddd.NewRuleViolation("INVALID_CUSTOM_CONFIG", "custom_config key must not be empty")
		}
		if hasControlChars(rawKey) || hasControlChars(val) {
			return Profile{}, ddd.NewRuleViolation("INVALID_CUSTOM_CONFIG", "custom_config must not contain control characters")
		}
		if ContainsPlaintextPAT(key) || ContainsPlaintextPAT(val) {
			return Profile{}, ddd.NewRuleViolation("SECRET_IN_PROFILE", "custom_config must not contain plaintext agent token")
		}
		if _, dup := cleanConfig[key]; dup {
			return Profile{}, ddd.NewRuleViolation("INVALID_CUSTOM_CONFIG", "duplicate custom_config key")
		}
		cleanConfig[key] = val
	}

	updatedAt := p.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	} else {
		updatedAt = updatedAt.UTC()
	}

	return Profile{
		UserID:                userID,
		AgentType:             agentType,
		WorkspacePathTemplate: tpl,
		OutputFormat:          outputFormat,
		EnabledTools:          enabled,
		CustomConfig:          maps.Clone(cleanConfig),
		UpdatedAt:             updatedAt,
	}, nil
}

// ParsePlanLink parses node-<id>, bu://<bu>/nodes/<id>, or bu://<bu>/specs/<id> and enforces BU matching.
func ParsePlanLink(buID, planLink string) (string, error) {
	if err := decision.ValidateBUID(buID); err != nil {
		return "", err
	}
	raw := strings.TrimSpace(planLink)
	if raw == "" {
		return "", ddd.NewRuleViolation("INVALID_PLAN_LINK", "plan_link is required")
	}
	if strings.HasPrefix(raw, "bu://") {
		rest := strings.TrimPrefix(raw, "bu://")
		parts := strings.Split(rest, "/")
		if len(parts) != 3 || (parts[1] != "nodes" && parts[1] != "specs") || parts[0] == "" || parts[2] == "" {
			return "", ddd.NewRuleViolation(
				"INVALID_PLAN_LINK",
				"plan_link must match bu://<bu_id>/nodes/<node_id> or bu://<bu_id>/specs/<node_id>",
			)
		}
		if err := decision.ValidateBUID(parts[0]); err != nil {
			return "", ddd.NewRuleViolation("INVALID_PLAN_LINK", "invalid bu_id in plan_link")
		}
		if parts[0] != buID {
			return "", ddd.NewRuleViolation(
				"PLAN_LINK_BU_MISMATCH",
				"plan_link bu_id does not match target bu_id",
			)
		}
		nodeID, err := decision.ParseNodeID(parts[2])
		if err != nil {
			return "", err
		}
		return string(nodeID), nil
	}

	nodeID, err := decision.ParseNodeID(raw)
	if err != nil {
		return "", err
	}
	return string(nodeID), nil
}

func hasControlChars(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// ContainsPlaintextPAT reports whether s contains a plaintext agent PAT or test PAT pattern.
func ContainsPlaintextPAT(s string) bool {
	return fullIssuedPATPattern.MatchString(s) || plaintextPATPattern.MatchString(s)
}
