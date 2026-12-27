package postgres_test

import (
	"context"
	"strings"
	"testing"
	"time"

	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/attachment"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestAttachmentRepository_PersistenceOrderingAndGroupACL(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()

	decRepo := postgres.NewDecisionRepository(pool)
	if err := decRepo.UpsertBusinessUnit(ctx, auditstore.BusinessUnitView{
		BUID:            "bu-alpha",
		Name:            "Alpha",
		VisibilityGroup: "grp-alpha-core",
	}); err != nil {
		t.Fatalf("upsert bu-alpha: %v", err)
	}

	decSvc := appdecision.NewService(
		pgxdb.NewTxManager(pool),
		postgres.NewEventStore(pool),
		decRepo,
		platform.NewULIDGenerator(),
		idgen.UUIDv4(),
	)
	actor, err := identity.NewActor("usr-uria-owner", identity.RoleBUOwner, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("NewActor: %v", err)
	}

	coreNode, err := decSvc.CreateNodeTx(ctx, appdecision.CreateNodeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		NodeType:        "spec",
		Title:           "Structural Core Spec",
		Summary:         "Core drawing spec",
		OwnerUserID:     "usr-alpha-builder",
		OwnerRole:       string(identity.RoleBuilder),
		VisibilityGroup: "grp-alpha-core",
		Actor:           actor,
		CorrelationID:   "test-att-core",
	})
	if err != nil {
		t.Fatalf("CreateNodeTx core: %v", err)
	}

	execNode, err := decSvc.CreateNodeTx(ctx, appdecision.CreateNodeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		NodeType:        "spec",
		Title:           "Exec Bid Drawing",
		Summary:         "Exec only",
		OwnerUserID:     "usr-uria-owner",
		OwnerRole:       string(identity.RoleBUOwner),
		VisibilityGroup: "grp-exec",
		Actor:           actor,
		CorrelationID:   "test-att-exec",
	})
	if err != nil {
		t.Fatalf("CreateNodeTx exec: %v", err)
	}

	repo := postgres.NewAttachmentRepository(pool)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)

	attOld, err := attachment.NewAttachment(attachment.NewAttachmentParams{
		AttachmentID:    "att-01",
		BUID:            "bu-alpha",
		NodeID:          coreNode.NodeID,
		VisibilityGroup: "grp-alpha-core",
		FileName:        "plan-a1.pdf",
		DocRevision:     "Rev.A",
		SHA256Digest:    "sha256:" + strings.Repeat("1", 64),
		MimeType:        "application/pdf",
		SizeBytes:       1024,
		UploadedBy:      "usr-alpha-builder",
		UploaderRole:    identity.RoleBuilder,
		CreatedAt:       now,
	})
	if err != nil {
		t.Fatalf("NewAttachment attOld: %v", err)
	}
	attNew, err := attachment.NewAttachment(attachment.NewAttachmentParams{
		AttachmentID:    "att-02",
		BUID:            "bu-alpha",
		NodeID:          coreNode.NodeID,
		VisibilityGroup: "grp-alpha-core",
		FileName:        "plan-a1-r2.dwg",
		DocRevision:     "Rev.B",
		SHA256Digest:    "sha256:" + strings.Repeat("2", 64),
		MimeType:        "application/acad",
		SizeBytes:       2048,
		UploadedBy:      "usr-alpha-builder",
		UploaderRole:    identity.RoleBuilder,
		CreatedAt:       now.Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("NewAttachment attNew: %v", err)
	}
	attExec, err := attachment.NewAttachment(attachment.NewAttachmentParams{
		AttachmentID:    "att-03",
		BUID:            "bu-alpha",
		NodeID:          execNode.NodeID,
		VisibilityGroup: "grp-exec",
		FileName:        "exec-budget.pdf",
		DocRevision:     "Rev.A",
		SHA256Digest:    "sha256:" + strings.Repeat("3", 64),
		MimeType:        "application/pdf",
		SizeBytes:       512,
		UploadedBy:      "usr-uria-owner",
		UploaderRole:    identity.RoleBUOwner,
		CreatedAt:       now.Add(10 * time.Minute),
	})
	if err != nil {
		t.Fatalf("NewAttachment attExec: %v", err)
	}

	for _, a := range []attachment.Attachment{attOld, attNew, attExec} {
		if err := repo.Create(ctx, a); err != nil {
			t.Fatalf("repo.Create %s: %v", a.AttachmentID, err)
		}
	}

	// Newest-first ordering for authorized grp-alpha-core
	got, err := repo.ListByNode(ctx, "bu-alpha", coreNode.NodeID, []string{"grp-alpha-core"})
	if err != nil {
		t.Fatalf("ListByNode core: %v", err)
	}
	if len(got) != 2 || got[0].AttachmentID != "att-02" || got[1].AttachmentID != "att-01" {
		t.Fatalf("unexpected attachment ordering: %+v", got)
	}

	// Group ACL filter excludes grp-exec from grp-alpha-core caller
	denied, err := repo.ListByNode(ctx, "bu-alpha", execNode.NodeID, []string{"grp-alpha-core"})
	if err != nil || len(denied) != 0 {
		t.Fatalf("expected 0 attachments for non-exec caller, got len=%d err=%v", len(denied), err)
	}

	// Fail-closed on empty caller groups
	empty, err := repo.ListByNode(ctx, "bu-alpha", coreNode.NodeID, nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty list for nil groups, got len=%d err=%v", len(empty), err)
	}
}
