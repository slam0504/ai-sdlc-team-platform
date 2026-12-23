package directory

import (
	"context"
	"fmt"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	portsdir "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/directory"
)

type rawSeedFile struct {
	BusinessUnits []rawBusinessUnit `yaml:"business_units"`
	Users         []rawUser         `yaml:"users"`
}

type rawBusinessUnit struct {
	BUID            string `yaml:"bu_id"`
	Name            string `yaml:"name"`
	Description     string `yaml:"description"`
	VisibilityGroup string `yaml:"visibility_group"`
}

type rawUser struct {
	UserID      string   `yaml:"user_id"`
	Email       string   `yaml:"email"`
	DisplayName string   `yaml:"display_name"`
	Roles       []string `yaml:"roles"`
	BUIDs       []string `yaml:"bu_ids"`
	Groups      []string `yaml:"groups"`
	Disabled    bool     `yaml:"disabled"`
}

// ParseEmailAliases parses comma-separated alias=canonical email mappings from MOCK_EMAIL_ALIASES.
func ParseEmailAliases(raw string) map[string]string {
	out := make(map[string]string)
	for _, entry := range strings.Split(raw, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) != 2 {
			continue
		}
		alias := strings.ToLower(strings.TrimSpace(parts[0]))
		target := strings.ToLower(strings.TrimSpace(parts[1]))
		if alias != "" && target != "" {
			out[alias] = target
		}
	}
	return out
}

// LoadMockDirectory loads business units and users from seed/mock_directory.yaml into stores.
func LoadMockDirectory(ctx context.Context, yamlPath string, dirStore portsdir.Store, decRepo auditstore.DecisionRepository) error {
	raw, err := os.ReadFile(yamlPath)
	if err != nil {
		return fmt.Errorf("directory: read seed %s: %w", yamlPath, err)
	}
	var parsed rawSeedFile
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("directory: unmarshal seed %s: %w", yamlPath, err)
	}

	if decRepo != nil {
		for _, bu := range parsed.BusinessUnits {
			if err := decRepo.UpsertBusinessUnit(ctx, auditstore.BusinessUnitView{
				BUID:            strings.TrimSpace(bu.BUID),
				Name:            strings.TrimSpace(bu.Name),
				Description:     strings.TrimSpace(bu.Description),
				VisibilityGroup: strings.TrimSpace(bu.VisibilityGroup),
			}); err != nil {
				return fmt.Errorf("directory: upsert business unit %s: %w", bu.BUID, err)
			}
		}
	}

	if dirStore != nil {
		for _, u := range parsed.Users {
			roles := make([]identity.Role, 0, len(u.Roles))
			for _, rs := range u.Roles {
				role, err := identity.ParseRole(rs)
				if err != nil {
					return fmt.Errorf("directory: user %s role %q: %w", u.UserID, rs, err)
				}
				roles = append(roles, role)
			}
			if err := dirStore.UpsertUser(ctx, identity.DirectoryUser{
				UserID:          strings.TrimSpace(u.UserID),
				Email:           strings.ToLower(strings.TrimSpace(u.Email)),
				DisplayName:     strings.TrimSpace(u.DisplayName),
				Roles:           roles,
				BUIDs:           u.BUIDs,
				Groups:          u.Groups,
				Disabled:        u.Disabled,
				RevocationEpoch: 1,
			}); err != nil {
				return fmt.Errorf("directory: upsert user %s: %w", u.UserID, err)
			}
		}
	}
	return nil
}
