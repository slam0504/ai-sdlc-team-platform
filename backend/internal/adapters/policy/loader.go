package policy

import (
	"context"
	"fmt"
	"maps"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// PolicyLoader abstracts loading a Gate PolicyMatrix so policy sources can be swapped in tests or future adapters.
type PolicyLoader interface {
	Load(ctx context.Context) (gate.PolicyMatrix, error)
}

// FilePolicyLoader loads a Gate PolicyMatrix from a YAML file path on disk.
type FilePolicyLoader struct {
	Path string
}

// NewFilePolicyLoader constructs a FilePolicyLoader for path.
func NewFilePolicyLoader(path string) *FilePolicyLoader {
	return &FilePolicyLoader{Path: path}
}

// Load reads and parses the YAML gate matrix at l.Path.
func (l *FilePolicyLoader) Load(_ context.Context) (gate.PolicyMatrix, error) {
	return LoadGateMatrix(l.Path)
}

var _ PolicyLoader = (*FilePolicyLoader)(nil)

type rawMatrix struct {
	DefaultDecision              string             `yaml:"default_decision"`
	AgentCanApproveGate          bool               `yaml:"agent_can_approve_gate"`
	PlatformAdminBusinessSignoff bool               `yaml:"platform_admin_business_signoff"`
	AuditorReadOnly              bool               `yaml:"auditor_read_only"`
	BindingTypes                 map[string]string  `yaml:"binding_types"`
	Gates                        map[string]rawRule `yaml:"gates"`
}

type rawRule struct {
	Category             string            `yaml:"category"`
	DisplayName          string            `yaml:"display_name"`
	RequiredRoles        []string          `yaml:"required_roles"`
	MandatoryRoles       []string          `yaml:"mandatory_roles"`
	Bindings             []string          `yaml:"bindings"`
	BindingTypes         map[string]string `yaml:"binding_types"`
	AllowedTargetTypes   []string          `yaml:"allowed_target_types"`
	MinApprovers         int               `yaml:"min_approvers"`
	ForbidAuthorApproval bool              `yaml:"forbid_author_approval"`
	Expiry               string            `yaml:"expiry"`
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
	matrixBindingKinds, err := parseBindingKinds(parsed.BindingTypes)
	if err != nil {
		return gate.PolicyMatrix{}, fmt.Errorf("policy: binding_types: %w", err)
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
		gateBindingKinds, err := parseBindingKinds(r.BindingTypes)
		if err != nil {
			return gate.PolicyMatrix{}, fmt.Errorf("policy: gate %s binding_types: %w", k, err)
		}
		mergedKinds := mergeBindingKinds(matrixBindingKinds, gateBindingKinds)

		allowedTargets, err := parseTargetTypes(r.AllowedTargetTypes)
		if err != nil {
			return gate.PolicyMatrix{}, fmt.Errorf("policy: gate %s allowed_target_types: %w", k, err)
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
			BindingKinds:         mergedKinds,
			AllowedTargetTypes:   allowedTargets,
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

func parseBindingKinds(in map[string]string) (map[string]gate.BindingKind, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make(map[string]gate.BindingKind, len(in))
	for rawKey, rawKind := range in {
		key := strings.TrimSpace(rawKey)
		if key == "" || key != rawKey {
			return nil, fmt.Errorf("invalid binding key %q", rawKey)
		}
		kind := gate.BindingKind(strings.TrimSpace(rawKind))
		if kind != gate.BindingKindString && kind != gate.BindingKindInt {
			return nil, fmt.Errorf("unsupported binding kind %q for key %q", rawKind, key)
		}
		out[key] = kind
	}
	return out, nil
}

func mergeBindingKinds(base, override map[string]gate.BindingKind) map[string]gate.BindingKind {
	if len(base) == 0 && len(override) == 0 {
		return nil
	}
	merged := make(map[string]gate.BindingKind, len(base)+len(override))
	maps.Copy(merged, base)
	maps.Copy(merged, override)
	return merged
}

func parseTargetTypes(in []string) ([]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(in))
	for _, raw := range in {
		t := strings.TrimSpace(raw)
		if t == "" {
			return nil, fmt.Errorf("allowed_target_types must not contain empty values")
		}
		out = append(out, t)
	}
	return out, nil
}
