package agentbridge_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	ddd "github.com/slam0504/go-ddd-core/domain"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	adapteragent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/agentbridge"
	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/discussion"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

type stubDiscussionStore struct {
	comments []discussion.Comment
}

func (s *stubDiscussionStore) ListByNode(_ context.Context, buID string, nodeID decision.NodeID, callerGroups []string) ([]discussion.Comment, error) {
	out := []discussion.Comment{}
	for _, c := range s.comments {
		if c.BUID == buID && c.NodeID == nodeID && slices.Contains(callerGroups, c.VisibilityGroup) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *stubDiscussionStore) Create(_ context.Context, c discussion.Comment) error {
	s.comments = append(s.comments, c)
	return nil
}

func TestBuildHandoff_DiscussionNotesCompatACLAndFormat(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

	profiles := testutil.NewMemProfileStore()
	decRepo := testutil.NewMemDecisionRepo()
	_ = decRepo.UpsertBusinessUnit(ctx, auditstore.BusinessUnitView{
		BUID:            "bu-alpha",
		Name:            "Alpha",
		VisibilityGroup: "grp-alpha-core",
	})
	_ = decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID:           "node-spec-1",
		BUID:             "bu-alpha",
		NodeType:         decision.NodeSpec,
		LifecycleState:   decision.StateActive,
		AggregateVersion: 1,
		Title:            "Spec With Notes",
		Summary:          "Spec summary",
		VisibilityGroup:  "grp-alpha-core",
	})
	_ = decRepo.UpsertNode(ctx, auditstore.DecisionNodeView{
		NodeID:           "node-spec-clean",
		BUID:             "bu-alpha",
		NodeType:         decision.NodeSpec,
		LifecycleState:   decision.StateActive,
		AggregateVersion: 1,
		Title:            "Spec Without Notes",
		Summary:          "Clean summary",
		VisibilityGroup:  "grp-alpha-core",
	})

	discStore := &stubDiscussionStore{
		comments: []discussion.Comment{
			{
				CommentID:       "cmt-1",
				BUID:            "bu-alpha",
				NodeID:          "node-spec-1",
				VisibilityGroup: "grp-alpha-core",
				AuthorUserID:    "usr-alpha-builder",
				AuthorRole:      identity.RoleBuilder,
				Body:            "Check rebar splice length",
				CreatedAt:       now,
			},
			{
				CommentID:       "cmt-2",
				BUID:            "bu-alpha",
				NodeID:          "node-spec-1",
				VisibilityGroup: "grp-exec",
				AuthorUserID:    "usr-uria-owner",
				AuthorRole:      identity.RoleBUOwner,
				Body:            "SECRET_EXEC_RESERVE",
				CreatedAt:       now.Add(time.Minute),
			},
		},
	}

	renderer := adapteragent.NewRenderer()
	svc := appagent.NewService(
		profiles,
		renderer,
		testutil.NewMemTxManager(),
		testutil.NewMemEventStore(),
		testutil.NewMemIdemStore(),
		decRepo,
		testutil.NewMemGateRepo(),
		nil,
		nil,
		idgen.UUIDv4(),
		"http://127.0.0.1:8080/mcp",
	).WithDiscussionStore(discStore).WithNow(func() time.Time { return now })

	alphaUser := identity.Principal{
		UserID: "usr-alpha-builder",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
	}

	// 1. Zero-comment node must match Renderer output byte-for-byte
	cleanNode, _ := decRepo.GetNode(ctx, "bu-alpha", "node-spec-clean")
	wantClean, err := renderer.Render(agent.DefaultProfile("usr-alpha-builder", now), cleanNode, nil, nil, "http://127.0.0.1:8080/mcp", now)
	if err != nil {
		t.Fatalf("renderer.Render clean: %v", err)
	}
	gotClean, err := svc.BuildHandoff(ctx, alphaUser, "bu-alpha", "node-spec-clean", "")
	if err != nil {
		t.Fatalf("BuildHandoff clean: %v", err)
	}
	if gotClean.WorkBrief != wantClean.WorkBrief {
		t.Fatalf("zero-comment WorkBrief modified:\ngot:\n%s\nwant:\n%s", gotClean.WorkBrief, wantClean.WorkBrief)
	}

	// 2. Markdown handoff includes grp-alpha-core comment and excludes grp-exec comment
	gotNotes, err := svc.BuildHandoff(ctx, alphaUser, "bu-alpha", "node-spec-1", "")
	if err != nil {
		t.Fatalf("BuildHandoff notes: %v", err)
	}
	if !strings.Contains(gotNotes.WorkBrief, "## Discussion Notes") ||
		!strings.Contains(gotNotes.WorkBrief, "[builder] usr-alpha-builder: Check rebar splice length") {
		t.Fatalf("markdown WorkBrief missing discussion note:\n%s", gotNotes.WorkBrief)
	}
	if strings.Contains(gotNotes.WorkBrief, "SECRET_EXEC_RESERVE") {
		t.Fatalf("markdown WorkBrief leaked grp-exec comment:\n%s", gotNotes.WorkBrief)
	}

	// 3. JSON output format embeds discussion_notes array
	_ = profiles.Upsert(ctx, agent.Profile{
		UserID:                "usr-alpha-builder",
		AgentType:             agent.AgentCodex,
		WorkspacePathTemplate: "~/ws/{bu_id}",
		OutputFormat:          agent.FormatJSON,
		EnabledTools:          agent.ValidToolNames(),
		UpdatedAt:             now,
	})
	gotJSON, err := svc.BuildHandoff(ctx, alphaUser, "bu-alpha", "node-spec-1", "")
	if err != nil {
		t.Fatalf("BuildHandoff json: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(gotJSON.WorkBrief), &parsed); err != nil {
		t.Fatalf("unmarshal json WorkBrief: %v", err)
	}
	notesArr, ok := parsed["discussion_notes"].([]any)
	if !ok || len(notesArr) != 1 {
		t.Fatalf("expected 1 discussion_note in JSON WorkBrief, got %v", parsed["discussion_notes"])
	}

	// 4. Plaintext PAT in discussion comment must be blocked
	discStore.comments = append(discStore.comments, discussion.Comment{
		CommentID:       "cmt-pat",
		BUID:            "bu-alpha",
		NodeID:          "node-spec-1",
		VisibilityGroup: "grp-alpha-core",
		AuthorUserID:    "usr-alpha-builder",
		AuthorRole:      identity.RoleBuilder,
		Body:            "token is pat_0123456789abcdef0123456789abcdef",
		CreatedAt:       now.Add(2 * time.Minute),
	})
	_, patErr := svc.BuildHandoff(ctx, alphaUser, "bu-alpha", "node-spec-1", "")
	var rv *ddd.RuleViolation
	if !errors.As(patErr, &rv) || rv.Code != "PLAINTEXT_TOKEN_FORBIDDEN" {
		t.Fatalf("PAT in comment err = %v, want PLAINTEXT_TOKEN_FORBIDDEN", patErr)
	}
}
