package discussion_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	appdiscussion "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/discussion"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	domaindiscussion "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/discussion"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

type fakeDiscussionStore struct {
	comments []domaindiscussion.Comment
}

func (f *fakeDiscussionStore) ListByNode(_ context.Context, buID string, nodeID decision.NodeID, callerGroups []string) ([]domaindiscussion.Comment, error) {
	out := []domaindiscussion.Comment{}
	for _, c := range f.comments {
		if c.BUID == buID && c.NodeID == nodeID && slices.Contains(callerGroups, c.VisibilityGroup) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeDiscussionStore) Create(_ context.Context, comment domaindiscussion.Comment) error {
	f.comments = append(f.comments, comment)
	return nil
}

type fakeNodeReader struct {
	nodes map[string]auditstore.DecisionNodeView
	bus   map[string]auditstore.BusinessUnitView
}

func (f *fakeNodeReader) GetNode(_ context.Context, buID string, nodeID decision.NodeID) (auditstore.DecisionNodeView, error) {
	n, ok := f.nodes[buID+":"+string(nodeID)]
	if !ok {
		return auditstore.DecisionNodeView{}, auditstore.ErrNotFound
	}
	return n, nil
}

func (f *fakeNodeReader) GetBusinessUnit(_ context.Context, buID string) (auditstore.BusinessUnitView, error) {
	bu, ok := f.bus[buID]
	if !ok {
		return auditstore.BusinessUnitView{}, auditstore.ErrNotFound
	}
	return bu, nil
}

func staticULIDGen(ids ...string) idgen.Generator {
	idx := 0
	return idgen.GeneratorFunc(func() string {
		id := ids[idx%len(ids)]
		idx++
		return id
	})
}

func TestService_PostAndList_InheritsBUVisibilityAndEnforcesACL(t *testing.T) {
	t.Parallel()

	store := &fakeDiscussionStore{}
	nodes := &fakeNodeReader{
		bus: map[string]auditstore.BusinessUnitView{
			"bu-alpha": {BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core"},
		},
		nodes: map[string]auditstore.DecisionNodeView{
			"bu-alpha:node-promise-1": {
				NodeID:          "node-promise-1",
				BUID:            "bu-alpha",
				VisibilityGroup: "", // inherits bu-alpha default grp-alpha-core
			},
			"bu-alpha:node-exec-1": {
				NodeID:          "node-exec-1",
				BUID:            "bu-alpha",
				VisibilityGroup: "grp-exec",
			},
		},
	}

	svc := appdiscussion.NewService(store, nodes, staticULIDGen(
		"01JGQZ9Y8X7W6V5T4S3R2Q1P01",
		"01JGQZ9Y8X7W6V5T4S3R2Q1P02",
	))

	seller := identity.Principal{
		UserID: "usr-eason-seller",
		Roles:  []identity.Role{identity.RoleSeller},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core", "grp-sales"},
	}
	owner := identity.Principal{
		UserID: "usr-uria-owner",
		Roles:  []identity.Role{identity.RoleBUOwner},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core", "grp-exec"},
	}
	auditor := identity.Principal{
		UserID: "usr-audit-viewer",
		Roles:  []identity.Role{identity.RoleAuditor},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core", "grp-audit"},
	}
	admin := identity.Principal{
		UserID: "usr-platform-admin",
		Roles:  []identity.Role{identity.RolePlatformAdmin},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core", "grp-exec"},
	}
	agent := identity.Principal{
		UserID:      "agent-1",
		OwnerUserID: "usr-eason-seller",
		IsAgent:     true,
		Roles:       []identity.Role{identity.RoleAgent},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha-core"},
	}
	betaBuilder := identity.Principal{
		UserID: "usr-beta-builder",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-beta"},
		Groups: []string{"grp-beta-core"},
	}

	ctx := context.Background()

	// 1. Seller posts on node inheriting BU visibility_group.
	c1, err := svc.PostNodeComment(ctx, seller, "bu-alpha", "node-promise-1", "Let us confirm the SLA target.")
	if err != nil {
		t.Fatalf("PostNodeComment seller failed: %v", err)
	}
	if c1.VisibilityGroup != "grp-alpha-core" || c1.AuthorRole != identity.RoleSeller {
		t.Fatalf("unexpected comment metadata: %+v", c1)
	}

	// 2. Auditor can read, but cannot write.
	list, err := svc.ListNodeComments(ctx, auditor, "bu-alpha", "node-promise-1")
	if err != nil || len(list) != 1 || list[0].CommentID != c1.CommentID {
		t.Fatalf("auditor ListNodeComments failed: len=%d err=%v", len(list), err)
	}
	if _, err := svc.PostNodeComment(ctx, auditor, "bu-alpha", "node-promise-1", "auditor write"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("expected auditor write Forbidden, got %v", err)
	}

	// 3. Platform admin and agent are denied both read and write.
	if _, err := svc.ListNodeComments(ctx, admin, "bu-alpha", "node-promise-1"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("expected platform_admin read Forbidden, got %v", err)
	}
	if _, err := svc.PostNodeComment(ctx, admin, "bu-alpha", "node-promise-1", "hi"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("expected platform_admin write Forbidden, got %v", err)
	}
	if _, err := svc.ListNodeComments(ctx, agent, "bu-alpha", "node-promise-1"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("expected agent read Forbidden, got %v", err)
	}
	if _, err := svc.PostNodeComment(ctx, agent, "bu-alpha", "node-promise-1", "hi"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("expected agent write Forbidden, got %v", err)
	}

	// 4. Cross-BU denied.
	if _, err := svc.ListNodeComments(ctx, betaBuilder, "bu-alpha", "node-promise-1"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("expected cross-BU read Forbidden, got %v", err)
	}

	// 5. Cross-Group ACL: owner posts on grp-exec node; seller (lacking grp-exec) is denied both read and write.
	cExec, err := svc.PostNodeComment(ctx, owner, "bu-alpha", "node-exec-1", "Executive pricing discussion")
	if err != nil || cExec.VisibilityGroup != "grp-exec" {
		t.Fatalf("owner PostNodeComment on grp-exec failed: %+v err=%v", cExec, err)
	}
	if _, err := svc.ListNodeComments(ctx, seller, "bu-alpha", "node-exec-1"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("expected cross-group read Forbidden, got %v", err)
	}
	if _, err := svc.PostNodeComment(ctx, seller, "bu-alpha", "node-exec-1", "nope"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("expected cross-group write Forbidden, got %v", err)
	}

	// 6. Missing node returns 404 NotFound.
	if _, err := svc.ListNodeComments(ctx, seller, "bu-alpha", "node-missing-999"); errorsx.CodeOf(err) != errorsx.CodeNotFound {
		t.Fatalf("expected missing node NotFound, got %v", err)
	}
	if _, err := svc.PostNodeComment(ctx, seller, "bu-alpha", "node-missing-999", "hi"); errorsx.CodeOf(err) != errorsx.CodeNotFound {
		t.Fatalf("expected missing node write NotFound, got %v", err)
	}

	// Keep time import used in case of future timestamp assertions.
	_ = time.UTC
}
