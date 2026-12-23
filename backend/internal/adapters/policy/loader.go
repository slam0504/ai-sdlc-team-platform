package policy

import (
	"fmt"
	"os"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

type rawMatrix struct {
	DefaultDecision              string             `yaml:"default_decision"`
	AgentCanApproveGate          bool               `yaml:"agent_can_approve_gate"`
	PlatformAdminBusinessSignoff bool               `yaml:"platform_admin_business_signoff"`
	AuditorReadOnly              bool               `yaml:"auditor_read_only"`
	Gates                        map[string]rawRule `yaml:"gates"`
}

type rawRule struct {
	Category             string   `yaml:"category"`
	DisplayName          string   `yaml:"display_name"`
	RequiredRoles        []string `yaml:"required_roles"`
	MandatoryRoles       []string `yaml:"mandatory_roles"`
	Bindings             []string `yaml:"bindings"`
	MinApprovers         int      `yaml:"min_approvers"`
	ForbidAuthorApproval bool     `yaml:"forbid_author_approval"`
	Expiry               string   `yaml:"expiry"`
	BreakGlass           struct {
		Allowed bool `yaml:"allowed"`
	} `yaml:"break_glass"`
}

// LoadGateMatrix parses policy/gate-signoff-matrix.yaml into domain/gate.PolicyMatrix.
func LoadGateMatrix(path string) (gate.PolicyMatrix, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return gate.PolicyMatrix{}, fmt.Errorf("policy: read %s: %w", path, err)
	}
	return ParseGateMatrix(raw)
}

// ParseGateMatrix parses raw YAML bytes into a domain/gate.PolicyMatrix.
func ParseGateMatrix(data []byte) (gate.PolicyMatrix, error) {
	var parsed rawMatrix
	if err := yaml.Unmarshal(data, &parsed); err != nil {
		return gate.PolicyMatrix{}, fmt.Errorf("policy: unmarshal gate matrix: %w", err)
	}
	matrix := gate.PolicyMatrix{
		DefaultDecision:              parsed.DefaultDecision,
		AgentCanApproveGate:          parsed.AgentCanApproveGate,
		PlatformAdminBusinessSignoff: parsed.PlatformAdminBusinessSignoff,
		AuditorReadOnly:              parsed.AuditorReadOnly,
		Rules:                        make(map[gate.GateID]gate.PolicyRule, len(parsed.Gates)),
	}
	for k, r := range parsed.Gates {
		gid, err := gate.ParseGateID(k)
		if err != nil {
			return gate.PolicyMatrix{}, err
		}
		reqRoles, err := parseRoles(r.RequiredRoles)
		if err != nil {
			return gate.PolicyMatrix{}, fmt.Errorf("policy: gate %s required_roles: %w", k, err)
		}
		mandRoles, err := parseRoles(r.MandatoryRoles)
		if err != nil {
			return gate.PolicyMatrix{}, fmt.Errorf("policy: gate %s mandatory_roles: %w", k, err)
		}
		exp := 48 * time.Hour
		if r.Expiry != "" {
			d, err := time.ParseDuration(r.Expiry)
			if err != nil {
				return gate.PolicyMatrix{}, fmt.Errorf("policy: gate %s expiry %q: %w", k, r.Expiry, err)
			}
			exp = d
		}
		minApp := r.MinApprovers
		if minApp < 1 {
			minApp = 1
		}
		matrix.Rules[gid] = gate.PolicyRule{
			GateID:               gid,
			Category:             r.Category,
			DisplayName:          r.DisplayName,
			RequiredRoles:        reqRoles,
			MandatoryRoles:       mandRoles,
			RequiredBindings:     append([]string(nil), r.Bindings...),
			MinApprovers:         minApp,
			ForbidAuthorApproval: r.ForbidAuthorApproval,
			Expiry:               exp,
			BreakGlassAllowed:    r.BreakGlass.Allowed,
		}
	}
	return matrix, nil
}

func parseRoles(in []string) ([]identity.Role, error) {
	out := make([]identity.Role, 0, len(in))
	for _, s := range in {
		r, err := identity.ParseRole(s)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}
