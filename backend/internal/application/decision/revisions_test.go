package decision_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestService_ListNodeRevisions_HistoryAndACL(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	seq := 0
	gen := idgen.GeneratorFunc(func() string {
		seq++
		return fmt.Sprintf("01JABCDEFGHJKMNPQRSTVWXY%02d", seq)
	})
	es := testutil.NewMemEventStore()
	decRepo := testutil.NewMemDecisionRepo()
	_ = decRepo.UpsertBusinessUnit(ctx, auditstore.BusinessUnitView{
		BUID:            "bu-alpha",
		Name:            "Alpha",
		VisibilityGroup: "grp-alpha-core",
	})
	txMgr := testutil.NewMemTxManager(es, decRepo)
	svc := appdecision.NewService(txMgr, es, decRepo, gen, gen)

	actor, err := identity.NewActor("usr-alpha-builder", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}
	v1, err := svc.CreateNodeTx(ctx, appdecision.CreateNodeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		NodeType:        "goal",
		Title:           "Structural Spec v1",
		Summary:         "Initial summary",
		OwnerUserID:     "usr-alpha-builder",
		OwnerRole:       string(identity.RoleBuilder),
		VisibilityGroup: "grp-alpha-core",
		Rules:           []string{"Rule 1"},
		CornerCases:     []string{"Case 1"},
		Actor:           actor,
		CorrelationID:   "corr-rev-1",
	})
	if err != nil {
		t.Fatalf("CreateNodeTx: %v", err)
	}

	// Confirm low risk (creates DecisionNodeActivated at version 2) and then revise (DecisionNodeRevised at version 3)
	sellerActor, _ := identity.NewActor("usr-eason-seller", identity.RoleSeller, identity.ViaWeb, "")
	v2Confirmed, err := svc.ConfirmLowRiskTx(ctx, appdecision.ConfirmLowRiskCommand{
		BUID:             "bu-alpha",
		NodeID:           v1.NodeID,
		ExpectedVersion:  1,
		ConfirmationNote: "Confirm low risk",
		Actor:            sellerActor,
		CorrelationID:    "corr-rev-2",
	})
	if err != nil {
		t.Fatalf("ConfirmLowRiskTx: %v", err)
	}

	newTitle := "Structural Spec v2"
	newSummary := "Revised summary"
	_, err = svc.ReviseNodeTx(ctx, appdecision.ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          v1.NodeID,
		ExpectedVersion: v2Confirmed.AggregateVersion,
		Title:           &newTitle,
		Summary:         &newSummary,
		Rules:           []string{"Rule 1", "Rule 2"},
		CornerCases:     []string{"Case 1"},
		Actor:           actor,
		CorrelationID:   "corr-rev-3",
	})
	if err != nil {
		t.Fatalf("ReviseNodeTx: %v", err)
	}

	execNode, err := svc.CreateNodeTx(ctx, appdecision.CreateNodeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		NodeType:        "promise",
		Title:           "Exec Restricted",
		Summary:         "Confidential",
		OwnerUserID:     "usr-uria-owner",
		OwnerRole:       string(identity.RoleBUOwner),
		VisibilityGroup: "grp-exec",
		Actor:           actor,
		CorrelationID:   "corr-rev-exec",
	})
	if err != nil {
		t.Fatalf("CreateNodeTx exec: %v", err)
	}

	alphaPrincipal := identity.Principal{
		UserID: "usr-alpha-builder",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
	}
	revs, err := svc.ListNodeRevisions(ctx, alphaPrincipal, "bu-alpha", v1.NodeID)
	if err != nil {
		t.Fatalf("ListNodeRevisions: %v", err)
	}
	if len(revs) != 2 {
		t.Fatalf("expected 2 content revisions (Proposed + Revised), got %d: %+v", len(revs), revs)
	}
	if revs[0].Version != 1 || revs[0].Title != "Structural Spec v1" || revs[0].Summary != "Initial summary" {
		t.Fatalf("unexpected v1 revision: %+v", revs[0])
	}
	if revs[1].Version != 3 || revs[1].Title != "Structural Spec v2" || revs[1].Summary != "Revised summary" || !slices.Equal(revs[1].Rules, []string{"Rule 1", "Rule 2"}) {
		t.Fatalf("unexpected v3 revision: %+v", revs[1])
	}
	if revs[0].OccurredAt.After(time.Now().UTC().Add(time.Minute)) {
		t.Fatalf("unexpected OccurredAt: %v", revs[0].OccurredAt)
	}

	// Cross-BU -> 403
	betaPrincipal := identity.Principal{
		UserID: "usr-beta-builder",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-beta"},
		Groups: []string{"grp-beta-core"},
	}
	if _, err := svc.ListNodeRevisions(ctx, betaPrincipal, "bu-alpha", v1.NodeID); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("cross-BU code = %v, want forbidden", errorsx.CodeOf(err))
	}

	// Missing visibility_group -> 403
	if _, err := svc.ListNodeRevisions(ctx, alphaPrincipal, "bu-alpha", execNode.NodeID); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("missing group code = %v, want forbidden", errorsx.CodeOf(err))
	}

	// Missing node -> 404
	if _, err := svc.ListNodeRevisions(ctx, alphaPrincipal, "bu-alpha", "node-missing"); errorsx.CodeOf(err) != errorsx.CodeNotFound {
		t.Fatalf("missing node code = %v, want not_found", errorsx.CodeOf(err))
	}
}
