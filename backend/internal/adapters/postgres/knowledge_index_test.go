package postgres_test

import (
	"context"
	"slices"
	"testing"
	"time"

	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestKnowledgeIndex_PrePromptACLAndLikeEscaping(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()

	txMgr := pgxdb.NewTxManager(pool)
	es := postgres.NewEventStore(pool)
	decRepo := postgres.NewDecisionRepository(pool)
	decSvc := appdecision.NewService(txMgr, es, decRepo, platform.NewULIDGenerator(), idgen.UUIDv4())
	idx := postgres.NewKnowledgeIndex(pool)

	// Business units: bu-alpha has grp-alpha-core, bu-null-grp has empty visibility_group
	for _, bu := range []auditstore.BusinessUnitView{
		{BUID: "bu-alpha", Name: "Alpha", VisibilityGroup: "grp-alpha-core"},
		{BUID: "bu-beta", Name: "Beta", VisibilityGroup: "grp-beta-core"},
		{BUID: "bu-null-grp", Name: "NoGroup", VisibilityGroup: ""},
	} {
		if err := decRepo.UpsertBusinessUnit(ctx, bu); err != nil {
			t.Fatalf("upsert bu %s: %v", bu.BUID, err)
		}
	}

	actor, err := identity.NewActor("usr-seller", identity.RoleSeller, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new actor: %v", err)
	}

	createNode := func(buID, visGroup, title, summary string, confirm bool) string {
		view, err := decSvc.CreateNodeTx(ctx, appdecision.CreateNodeCommand{
			BUID:            buID,
			ExpectedVersion: 0,
			NodeType:        "feature",
			Title:           title,
			Summary:         summary,
			OwnerUserID:     "usr-seller",
			OwnerRole:       string(identity.RoleSeller),
			VisibilityGroup: visGroup,
			Actor:           actor,
			CorrelationID:   "test-ki",
		})
		if err != nil {
			t.Fatalf("create node %s: %v", title, err)
		}
		if confirm {
			if _, err := decSvc.ConfirmLowRiskTx(ctx, appdecision.ConfirmLowRiskCommand{
				BUID:             buID,
				NodeID:           view.NodeID,
				ExpectedVersion:  view.AggregateVersion,
				ConfirmationNote: "seller confirmed for knowledge index test",
				Actor:            actor,
				CorrelationID:    "test-ki-confirm",
			}); err != nil {
				t.Fatalf("confirm node %s: %v", title, err)
			}
		}
		return string(view.NodeID)
	}

	// 1. Node inherits BU visibility_group when node.visibility_group is empty ("")
	inheritedID := createNode("bu-alpha", "", "Inherited 100%_test\\path Node", "Literal percent and underscore", false)
	// 2. Active node in same BU+group (should rank ahead of Proposed when query is empty)
	activeID := createNode("bu-alpha", "grp-alpha-core", "Active Alpha SLA", "Active commitment", true)
	// 3. Exec-only node in bu-alpha
	_ = createNode("bu-alpha", "grp-exec", "Alpha Exec Secret", "Secret exec", false)
	// 4. Node in bu-beta
	_ = createNode("bu-beta", "grp-beta-core", "Beta Secret", "Beta", false)
	// 5. Node in bu-null-grp with empty visibility_group (effective_group = NULL -> fail-closed!)
	_ = createNode("bu-null-grp", "", "Orphan Group Node", "Should never be returned", false)

	// Verify active ranks before proposed when query is empty
	scopeAlpha := collab.ACLScope{
		UserID:          "usr-alpha",
		PermittedBUIDs:  []string{"bu-alpha"},
		PermittedGroups: []string{"grp-alpha-core"},
	}
	allAlpha, err := idx.SearchPermitted(ctx, scopeAlpha, "", 20)
	if err != nil {
		t.Fatalf("SearchPermitted empty query: %v", err)
	}
	if len(allAlpha) != 2 || allAlpha[0].NodeID != activeID || allAlpha[1].NodeID != inheritedID {
		t.Fatalf("unexpected ranking or visibility filtering: %+v", allAlpha)
	}
	if allAlpha[1].VisibilityGroup != "grp-alpha-core" {
		t.Fatalf("inherited VisibilityGroup = %q, want grp-alpha-core", allAlpha[1].VisibilityGroup)
	}

	// Verify LIKE special characters (% _ \) are escaped: searching "100%_test\\path" ranks literal match first
	escapedResults, err := idx.SearchPermitted(ctx, scopeAlpha, `100%_test\path`, 1)
	if err != nil {
		t.Fatalf("SearchPermitted escaped query: %v", err)
	}
	if len(escapedResults) != 1 || escapedResults[0].NodeID != inheritedID {
		t.Fatalf("expected literal escaped match %s to rank first, got %+v", inheritedID, escapedResults)
	}

	// Verify NULL effective_group is never matched even if caller somehow holds empty group or other groups
	nullScope := collab.ACLScope{
		UserID:          "usr-null",
		PermittedBUIDs:  []string{"bu-null-grp"},
		PermittedGroups: []string{"", "grp-alpha-core"},
	}
	nullRes, err := idx.SearchPermitted(ctx, nullScope, "", 20)
	if err != nil {
		t.Fatalf("SearchPermitted null group: %v", err)
	}
	if len(nullRes) != 0 {
		t.Fatalf("expected 0 results for NULL effective_group, got %+v", nullRes)
	}

	// Verify empty PermittedBUIDs / PermittedGroups / mismatched RequestedBUIDs return empty without error
	emptyRes, err := idx.SearchPermitted(ctx, collab.ACLScope{
		UserID:          "usr-mismatch",
		PermittedBUIDs:  []string{"bu-alpha"},
		PermittedGroups: []string{"grp-alpha-core"},
		RequestedBUIDs:  []string{"bu-beta"},
	}, "", 20)
	if err != nil || len(emptyRes) != 0 {
		t.Fatalf("expected empty mismatched scope result, got (%+v, %v)", emptyRes, err)
	}

	// Verify whitespace-padded PermittedBUIDs / PermittedGroups are never trimmed into valid SQL ACL grants
	for _, paddedScope := range []collab.ACLScope{
		{
			UserID:          "usr-padded-bu",
			PermittedBUIDs:  []string{" bu-beta "},
			PermittedGroups: []string{"grp-beta-core"},
		},
		{
			UserID:          "usr-padded-grp",
			PermittedBUIDs:  []string{"bu-beta"},
			PermittedGroups: []string{" grp-beta-core "},
		},
	} {
		paddedRes, err := idx.SearchPermitted(ctx, paddedScope, "", 20)
		if err != nil {
			t.Fatalf("SearchPermitted padded scope %+v: %v", paddedScope, err)
		}
		if len(paddedRes) != 0 {
			t.Fatalf("expected 0 results for padded scope %+v, got %+v", paddedScope, paddedRes)
		}
	}

	mixedRes, err := idx.SearchPermitted(ctx, collab.ACLScope{
		UserID:          "usr-mixed",
		PermittedBUIDs:  []string{"bu-alpha", " bu-beta "},
		PermittedGroups: []string{"grp-alpha-core", " grp-beta-core "},
	}, "", 20)
	if err != nil {
		t.Fatalf("SearchPermitted mixed scope: %v", err)
	}
	if len(mixedRes) != 2 {
		t.Fatalf("expected 2 bu-alpha results for mixed scope, got %+v", mixedRes)
	}
	for _, ch := range mixedRes {
		if ch.BUID != "bu-alpha" || ch.VisibilityGroup != "grp-alpha-core" {
			t.Fatalf("unexpected non-alpha chunk in mixedRes: %+v", ch)
		}
	}

	// Unused imports guard check via decision types
	_ = decision.StateActive
	_ = time.Second
	_ = slices.Equal([]string{}, []string{})
}
