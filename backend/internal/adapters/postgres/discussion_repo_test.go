package postgres_test

import (
	"context"
	"testing"
	"time"

	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/discussion"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestDiscussionRepository_PersistenceOrderingAndGroupACL(t *testing.T) {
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
		NodeType:        "promise",
		Title:           "Core SLA Promise",
		Summary:         "99.95% uptime SLA",
		OwnerUserID:     "usr-eason-seller",
		OwnerRole:       string(identity.RoleSeller),
		VisibilityGroup: "grp-alpha-core",
		Actor:           actor,
		CorrelationID:   "test-disc-core",
	})
	if err != nil {
		t.Fatalf("CreateNodeTx core: %v", err)
	}

	execNode, err := decSvc.CreateNodeTx(ctx, appdecision.CreateNodeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		NodeType:        "strategy",
		Title:           "Executive Pricing Strategy",
		Summary:         "Confidential Q1 pricing",
		OwnerUserID:     "usr-uria-owner",
		OwnerRole:       string(identity.RoleBUOwner),
		VisibilityGroup: "grp-exec",
		Actor:           actor,
		CorrelationID:   "test-disc-exec",
	})
	if err != nil {
		t.Fatalf("CreateNodeTx exec: %v", err)
	}

	repo := postgres.NewDiscussionRepository(pool)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

	// Insert out of chronological order to verify ORDER BY created_at ASC, comment_id ASC.
	c2, err := discussion.NewComment(discussion.NewCommentParams{
		CommentID:       "01JGQZ9Y8X7W6V5T4S3R2Q1P02",
		BUID:            "bu-alpha",
		NodeID:          coreNode.NodeID,
		VisibilityGroup: "grp-alpha-core",
		AuthorUserID:    "usr-alpha-builder",
		AuthorRole:      identity.RoleBuilder,
		Body:            "Second comment chronologically",
		CreatedAt:       now.Add(2 * time.Minute),
	})
	if err != nil {
		t.Fatalf("NewComment c2: %v", err)
	}
	c1, err := discussion.NewComment(discussion.NewCommentParams{
		CommentID:       "01JGQZ9Y8X7W6V5T4S3R2Q1P01",
		BUID:            "bu-alpha",
		NodeID:          coreNode.NodeID,
		VisibilityGroup: "grp-alpha-core",
		AuthorUserID:    "usr-eason-seller",
		AuthorRole:      identity.RoleSeller,
		Body:            "First comment chronologically",
		CreatedAt:       now.Add(1 * time.Minute),
	})
	if err != nil {
		t.Fatalf("NewComment c1: %v", err)
	}
	cExec, err := discussion.NewComment(discussion.NewCommentParams{
		CommentID:       "01JGQZ9Y8X7W6V5T4S3R2Q1P03",
		BUID:            "bu-alpha",
		NodeID:          execNode.NodeID,
		VisibilityGroup: "grp-exec",
		AuthorUserID:    "usr-uria-owner",
		AuthorRole:      identity.RoleBUOwner,
		Body:            "Confidential exec note",
		CreatedAt:       now.Add(3 * time.Minute),
	})
	if err != nil {
		t.Fatalf("NewComment cExec: %v", err)
	}

	for _, c := range []discussion.Comment{c2, c1, cExec} {
		if err := repo.Create(ctx, c); err != nil {
			t.Fatalf("repo.Create %s: %v", c.CommentID, err)
		}
	}

	// 1. Chronological order on coreNode for grp-alpha-core caller.
	got, err := repo.ListByNode(ctx, "bu-alpha", coreNode.NodeID, []string{"grp-alpha-core"})
	if err != nil {
		t.Fatalf("ListByNode core: %v", err)
	}
	if len(got) != 2 || got[0].CommentID != c1.CommentID || got[1].CommentID != c2.CommentID {
		t.Fatalf("unexpected chronological order: %+v", got)
	}

	// 2. Group ACL filtering: caller without grp-exec sees 0 comments on execNode.
	gotExecDenied, err := repo.ListByNode(ctx, "bu-alpha", execNode.NodeID, []string{"grp-alpha-core"})
	if err != nil {
		t.Fatalf("ListByNode exec denied: %v", err)
	}
	if len(gotExecDenied) != 0 {
		t.Fatalf("expected 0 comments for non-exec group, got %d", len(gotExecDenied))
	}

	// 3. Empty callerGroups returns empty list (Fail-Closed).
	gotEmpty, err := repo.ListByNode(ctx, "bu-alpha", coreNode.NodeID, nil)
	if err != nil || len(gotEmpty) != 0 {
		t.Fatalf("expected empty list for nil groups, got len=%d err=%v", len(gotEmpty), err)
	}

	// 4. Caller with grp-exec sees exec comment.
	gotExecOK, err := repo.ListByNode(ctx, "bu-alpha", execNode.NodeID, []string{"grp-exec"})
	if err != nil || len(gotExecOK) != 1 || gotExecOK[0].Body != "Confidential exec note" {
		t.Fatalf("ListByNode exec allowed mismatch: %+v err=%v", gotExecOK, err)
	}
}
