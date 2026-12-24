package collab_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	ddd "github.com/slam0504/go-ddd-core/domain"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

func assertRuleViolation(t *testing.T, err error, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected RuleViolation %q, got nil", wantCode)
	}
	var rv *ddd.RuleViolation
	if !errors.As(err, &rv) {
		t.Fatalf("expected *ddd.RuleViolation, got %T (%v)", err, err)
	}
	if rv.Code != wantCode {
		t.Fatalf("RuleViolation.Code = %q, want %q (msg=%s)", rv.Code, wantCode, rv.Message)
	}
}

func TestNewACLScope_IsolationAndNormalization(t *testing.T) {
	basePrincipal := identity.Principal{
		UserID: "usr-alpha-builder",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-beta", "bu-alpha", "bu-alpha", " "},
		Groups: []string{"grp-eng", "grp-alpha-core", "grp-eng"},
	}

	scope, err := collab.NewACLScope(basePrincipal, nil)
	if err != nil {
		t.Fatalf("NewACLScope(nil) unexpected error: %v", err)
	}
	if !slices.Equal(scope.PermittedBUIDs, []string{"bu-alpha", "bu-beta"}) {
		t.Fatalf("PermittedBUIDs = %v, want [bu-alpha bu-beta]", scope.PermittedBUIDs)
	}
	if !slices.Equal(scope.PermittedGroups, []string{"grp-alpha-core", "grp-eng"}) {
		t.Fatalf("PermittedGroups = %v, want [grp-alpha-core grp-eng]", scope.PermittedGroups)
	}
	if len(scope.RequestedBUIDs) != 0 {
		t.Fatalf("RequestedBUIDs = %v, want empty", scope.RequestedBUIDs)
	}

	// Requested subset deduplicated and sorted
	subset, err := collab.NewACLScope(basePrincipal, []string{" bu-alpha ", "bu-alpha"})
	if err != nil {
		t.Fatalf("NewACLScope(subset) unexpected error: %v", err)
	}
	if !slices.Equal(subset.PermittedBUIDs, []string{"bu-alpha"}) || !slices.Equal(subset.RequestedBUIDs, []string{"bu-alpha"}) {
		t.Fatalf("subset scope = %+v, want [bu-alpha]", subset)
	}

	// Requested BU containing unauthorized BU MUST fail-closed (never silently filtered)
	_, err = collab.NewACLScope(identity.Principal{
		UserID: "usr-alpha",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
	}, []string{"bu-alpha", "bu-beta"})
	assertRuleViolation(t, err, "REQUESTED_BU_FORBIDDEN")

	// Empty string inside requestedBUIDs must fail-closed
	_, err = collab.NewACLScope(basePrincipal, []string{"bu-alpha", "  "})
	assertRuleViolation(t, err, "INVALID_REQUESTED_BU")
}

func TestNewACLScope_RoleAndAgentChecks(t *testing.T) {
	// Empty UserID
	_, err := collab.NewACLScope(identity.Principal{
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
	}, nil)
	assertRuleViolation(t, err, "USER_ID_REQUIRED")

	// platform_admin strictly forbidden
	_, err = collab.NewACLScope(identity.Principal{
		UserID: "usr-platform-admin",
		Roles:  []identity.Role{identity.RolePlatformAdmin},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
	}, nil)
	assertRuleViolation(t, err, "PLATFORM_ADMIN_FORBIDDEN")

	// Agent owned by platform_admin strictly forbidden
	_, err = collab.NewACLScope(identity.Principal{
		UserID:      "agent-1",
		Roles:       []identity.Role{identity.RolePlatformAdmin},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha-core"},
		IsAgent:     true,
		OwnerUserID: "usr-platform-admin",
	}, nil)
	assertRuleViolation(t, err, "PLATFORM_ADMIN_FORBIDDEN")

	// Unbound agent rejected
	_, err = collab.NewACLScope(identity.Principal{
		UserID:  "agent-unbound",
		Roles:   []identity.Role{identity.RoleBuilder},
		BUIDs:   []string{"bu-alpha"},
		Groups:  []string{"grp-alpha-core"},
		IsAgent: true,
	}, nil)
	assertRuleViolation(t, err, "AGENT_OWNER_REQUIRED")

	// Agent bound to valid owner succeeds (including auditor owner)
	for _, ownerRole := range []identity.Role{
		identity.RoleSeller,
		identity.RoleBuilder,
		identity.RoleOperations,
		identity.RoleBUOwner,
		identity.RoleAuditor,
	} {
		scope, err := collab.NewACLScope(identity.Principal{
			UserID:      "agent-bound",
			Roles:       []identity.Role{ownerRole},
			BUIDs:       []string{"bu-alpha"},
			Groups:      []string{"grp-alpha-core"},
			IsAgent:     true,
			OwnerUserID: "usr-owner",
		}, nil)
		if err != nil {
			t.Fatalf("bound agent with owner role %s unexpected err: %v", ownerRole, err)
		}
		if scope.UserID != "agent-bound" {
			t.Fatalf("scope.UserID = %q, want agent-bound", scope.UserID)
		}
	}

	// Non-business role only (e.g. RoleAgent without owner business role) rejected
	_, err = collab.NewACLScope(identity.Principal{
		UserID:      "agent-no-biz-role",
		Roles:       []identity.Role{identity.RoleAgent},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha-core"},
		IsAgent:     true,
		OwnerUserID: "usr-owner",
	}, nil)
	assertRuleViolation(t, err, "ROLE_FORBIDDEN")

	// Exported HasReadableBusinessRole check
	if !collab.HasReadableBusinessRole([]identity.Role{identity.RoleSeller}) ||
		collab.HasReadableBusinessRole([]identity.Role{identity.RolePlatformAdmin, identity.RoleAgent}) {
		t.Fatal("HasReadableBusinessRole returned unexpected result")
	}

	// Zero BU or Zero Group rejected
	_, err = collab.NewACLScope(identity.Principal{
		UserID: "usr-no-bu",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  nil,
		Groups: []string{"grp-alpha-core"},
	}, nil)
	assertRuleViolation(t, err, "EMPTY_ACL_SCOPE")

	_, err = collab.NewACLScope(identity.Principal{
		UserID: "usr-no-grp",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"  "},
	}, nil)
	assertRuleViolation(t, err, "EMPTY_ACL_SCOPE")
}

func TestValidateQuestionAndChunkAllowedByScope(t *testing.T) {
	if _, err := collab.ValidateQuestion("   \t\n "); err == nil {
		t.Fatal("expected empty question violation")
	}
	exact4000 := strings.Repeat("中", 4000)
	got, err := collab.ValidateQuestion("  " + exact4000 + "  ")
	if err != nil || got != exact4000 {
		t.Fatalf("ValidateQuestion(4000 runes) = (%d runes, %v), want 4000 runes nil err", len([]rune(got)), err)
	}
	if _, err := collab.ValidateQuestion(strings.Repeat("測", 4001)); err == nil {
		t.Fatal("expected >4000 rune question violation")
	}

	scope := collab.ACLScope{
		UserID:          "usr-1",
		PermittedBUIDs:  []string{"bu-alpha"},
		PermittedGroups: []string{"grp-alpha-core"},
	}
	if !collab.ChunkAllowedByScope(collab.KnowledgeChunk{BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core"}, scope) {
		t.Fatal("expected matching chunk to be allowed")
	}
	for _, bad := range []collab.KnowledgeChunk{
		{BUID: "bu-beta", VisibilityGroup: "grp-alpha-core"},
		{BUID: "bu-alpha", VisibilityGroup: "grp-exec"},
		{BUID: "bu-alpha", VisibilityGroup: ""},
		{BUID: "", VisibilityGroup: "grp-alpha-core"},
		{BUID: " bu-alpha ", VisibilityGroup: "grp-alpha-core"},
		{BUID: "bu-alpha", VisibilityGroup: " grp-alpha-core "},
	} {
		if collab.ChunkAllowedByScope(bad, scope) {
			t.Fatalf("expected chunk %+v to be rejected", bad)
		}
	}

	paddedScope := collab.ACLScope{
		UserID:          "usr-1",
		PermittedBUIDs:  []string{" bu-alpha "},
		PermittedGroups: []string{" grp-alpha-core "},
	}
	for _, ch := range []collab.KnowledgeChunk{
		{BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core"},
		{BUID: " bu-alpha ", VisibilityGroup: " grp-alpha-core "},
	} {
		if collab.ChunkAllowedByScope(ch, paddedScope) {
			t.Fatalf("expected chunk %+v to be rejected against padded scope", ch)
		}
	}
}

func TestNewACLScope_RejectsWhitespacePaddedPrincipals(t *testing.T) {
	// Padded BU only -> must NOT normalize " bu-beta " into "bu-beta"
	_, err := collab.NewACLScope(identity.Principal{
		UserID: "usr-padded-bu",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{" bu-beta "},
		Groups: []string{"grp-beta-core"},
	}, nil)
	assertRuleViolation(t, err, "EMPTY_ACL_SCOPE")

	// Padded Group only -> must NOT normalize " grp-beta-core " into "grp-beta-core"
	_, err = collab.NewACLScope(identity.Principal{
		UserID: "usr-padded-grp",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-beta"},
		Groups: []string{" grp-beta-core "},
	}, nil)
	assertRuleViolation(t, err, "EMPTY_ACL_SCOPE")

	// Mixed exact + padded entries -> only exact entries remain; padded entries excluded
	mixedPrincipal := identity.Principal{
		UserID: "usr-mixed-padded",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha", " bu-beta "},
		Groups: []string{"grp-alpha-core", " grp-beta-core "},
	}
	mixedScope, err := collab.NewACLScope(mixedPrincipal, nil)
	if err != nil {
		t.Fatalf("NewACLScope(mixedPrincipal, nil) unexpected error: %v", err)
	}
	if !slices.Equal(mixedScope.PermittedBUIDs, []string{"bu-alpha"}) {
		t.Fatalf("mixed PermittedBUIDs = %v, want [bu-alpha]", mixedScope.PermittedBUIDs)
	}
	if !slices.Equal(mixedScope.PermittedGroups, []string{"grp-alpha-core"}) {
		t.Fatalf("mixed PermittedGroups = %v, want [grp-alpha-core]", mixedScope.PermittedGroups)
	}

	// Requesting "bu-beta" or " bu-beta " against mixedPrincipal must be rejected
	for _, req := range [][]string{{"bu-beta"}, {" bu-beta "}} {
		_, err = collab.NewACLScope(mixedPrincipal, req)
		assertRuleViolation(t, err, "REQUESTED_BU_FORBIDDEN")
	}

	// Requesting padded " bu-alpha " still matches exact permitted "bu-alpha"
	reqAlpha, err := collab.NewACLScope(mixedPrincipal, []string{" bu-alpha "})
	if err != nil {
		t.Fatalf("NewACLScope(mixedPrincipal, [\" bu-alpha \"]) unexpected error: %v", err)
	}
	if !slices.Equal(reqAlpha.PermittedBUIDs, []string{"bu-alpha"}) || !slices.Equal(reqAlpha.RequestedBUIDs, []string{"bu-alpha"}) {
		t.Fatalf("reqAlpha scope = %+v, want [bu-alpha]", reqAlpha)
	}
}
