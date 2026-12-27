package meeting_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/llm"
	appcollab "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/collab"
	appmeeting "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/meeting"
	domaincollab "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domainmeeting "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/meeting"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/llmprovider"
)

type aclFilteringKnowledgeIndex struct {
	chunks []domaincollab.KnowledgeChunk
}

func (idx *aclFilteringKnowledgeIndex) SearchPermitted(_ context.Context, scope domaincollab.ACLScope, _ string, limit int) ([]domaincollab.KnowledgeChunk, error) {
	out := make([]domaincollab.KnowledgeChunk, 0, len(idx.chunks))
	for _, ch := range idx.chunks {
		if domaincollab.ChunkAllowedByScope(ch, scope) {
			out = append(out, ch)
		}
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

type stubRegistry struct {
	provider llmprovider.Provider
}

func (r *stubRegistry) Register(string, llmprovider.Provider) error { return nil }
func (r *stubRegistry) Resolve(string) (llmprovider.Provider, error) {
	return r.provider, nil
}
func (r *stubRegistry) Names() []string { return []string{r.provider.Name()} }

type stubNodeReader struct {
	bus map[string]auditstore.BusinessUnitView
}

func (r *stubNodeReader) GetBusinessUnit(_ context.Context, buID string) (auditstore.BusinessUnitView, error) {
	bu, ok := r.bus[buID]
	if !ok {
		return auditstore.BusinessUnitView{}, auditstore.ErrNotFound
	}
	return bu, nil
}

func (r *stubNodeReader) GetNode(context.Context, string, decision.NodeID) (auditstore.DecisionNodeView, error) {
	return auditstore.DecisionNodeView{}, auditstore.ErrNotFound
}

type memMeetingStore struct {
	messages []domainmeeting.ChatMessage
}

func (m *memMeetingStore) ListChatMessages(_ context.Context, buID string, callerGroups []string, _ int) ([]domainmeeting.ChatMessage, error) {
	out := make([]domainmeeting.ChatMessage, 0, len(m.messages))
	for _, msg := range m.messages {
		if msg.BUID == buID && slices.Contains(callerGroups, msg.VisibilityGroup) {
			out = append(out, msg)
		}
	}
	return out, nil
}

func (m *memMeetingStore) CreateChatMessage(_ context.Context, msg domainmeeting.ChatMessage) error {
	m.messages = append(m.messages, msg)
	return nil
}

func (m *memMeetingStore) ListActivePresence(context.Context, string, decision.NodeID, time.Time) ([]domainmeeting.NodePresence, error) {
	return nil, nil
}
func (m *memMeetingStore) UpsertPresence(context.Context, domainmeeting.NodePresence) error {
	return nil
}
func (m *memMeetingStore) DeletePresence(context.Context, string, decision.NodeID, string) error {
	return nil
}

func TestPostChatMessage_ScopesCollabPrincipalToBUVisibilityGroup(t *testing.T) {
	const (
		coreNodeID = "node-alpha-core-1"
		coreTitle  = "Alpha Core Delivery Baseline"
		execNodeID = "node-alpha-exec-secret"
		execTitle  = "Confidential Exec Margin Strategy"
	)

	index := &aclFilteringKnowledgeIndex{
		chunks: []domaincollab.KnowledgeChunk{
			{
				NodeID:          coreNodeID,
				BUID:            "bu-alpha",
				VisibilityGroup: "grp-alpha-core",
				NodeType:        "promise",
				LifecycleState:  "Active",
				Title:           coreTitle,
				Summary:         "Shared Alpha BU baseline",
			},
			{
				NodeID:          execNodeID,
				BUID:            "bu-alpha",
				VisibilityGroup: "grp-exec",
				NodeType:        "strategy",
				LifecycleState:  "Active",
				Title:           execTitle,
				Summary:         "Restricted executive pricing floor",
			},
			{
				NodeID:          "node-beta-core-1",
				BUID:            "bu-beta",
				VisibilityGroup: "grp-beta-core",
				NodeType:        "promise",
				LifecycleState:  "Active",
				Title:           "Beta Core Secret",
				Summary:         "Different BU baseline",
			},
		},
	}

	collabSvc := appcollab.NewService(index, &stubRegistry{provider: llm.NewMockProvider("")}, "mock", "mock-collab-v1")
	store := &memMeetingStore{}
	nodes := &stubNodeReader{
		bus: map[string]auditstore.BusinessUnitView{
			"bu-alpha": {BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core"},
		},
	}
	svc := appmeeting.NewService(store, collabSvc, nodes, idgen.UUIDv4())

	buOwner := identity.Principal{
		UserID:      "usr-uria-owner",
		DisplayName: "Uria (BU Owner)",
		Roles:       []identity.Role{identity.RoleBUOwner},
		BUIDs:       []string{"bu-alpha", "bu-beta"},
		Groups:      []string{"grp-exec", "grp-alpha-core", "grp-beta-core"},
	}

	res, err := svc.PostChatMessage(context.Background(), buOwner, "bu-alpha", "目前專案承諾為何？")
	if err != nil {
		t.Fatalf("PostChatMessage failed: %v", err)
	}

	// Verify original principal slices are untouched.
	if !slices.Equal(buOwner.BUIDs, []string{"bu-alpha", "bu-beta"}) ||
		!slices.Equal(buOwner.Groups, []string{"grp-exec", "grp-alpha-core", "grp-beta-core"}) {
		t.Fatalf("caller principal slices mutated: BUIDs=%v Groups=%v", buOwner.BUIDs, buOwner.Groups)
	}

	// Verify Collab ACLScope was narrowed strictly to bu-alpha + grp-alpha-core.
	if !slices.Equal(res.CollabAnswer.ACLScopeApplied.PermittedBUIDs, []string{"bu-alpha"}) {
		t.Fatalf("PermittedBUIDs = %v, want [bu-alpha]", res.CollabAnswer.ACLScopeApplied.PermittedBUIDs)
	}
	if !slices.Equal(res.CollabAnswer.ACLScopeApplied.PermittedGroups, []string{"grp-alpha-core"}) {
		t.Fatalf("PermittedGroups = %v, want [grp-alpha-core]", res.CollabAnswer.ACLScopeApplied.PermittedGroups)
	}

	// Verify answer & citations & persisted DB store exclude grp-exec and bu-beta content.
	for _, text := range []string{res.Message.Answer, res.CollabAnswer.Answer} {
		if strings.Contains(text, execNodeID) || strings.Contains(text, execTitle) {
			t.Fatalf("answer leaked restricted grp-exec node: %s", text)
		}
		if strings.Contains(text, "node-beta-core-1") || strings.Contains(text, "Beta Core Secret") {
			t.Fatalf("answer leaked cross-BU node: %s", text)
		}
		if !strings.Contains(text, coreNodeID) || !strings.Contains(text, coreTitle) {
			t.Fatalf("answer missing authorized grp-alpha-core node: %s", text)
		}
	}
	if len(res.CollabAnswer.Citations) != 1 || res.CollabAnswer.Citations[0].NodeID != coreNodeID {
		t.Fatalf("unexpected citations: %+v", res.CollabAnswer.Citations)
	}
	if len(store.messages) != 1 || store.messages[0].VisibilityGroup != "grp-alpha-core" {
		t.Fatalf("unexpected persisted messages: %+v", store.messages)
	}
	if strings.Contains(store.messages[0].Answer, execNodeID) || strings.Contains(store.messages[0].Answer, execTitle) {
		t.Fatalf("persisted message leaked restricted grp-exec node: %s", store.messages[0].Answer)
	}
}

func TestPostChatMessage_RejectsCallerMissingBUOrVisibilityGroup(t *testing.T) {
	collabSvc := appcollab.NewService(&aclFilteringKnowledgeIndex{}, &stubRegistry{provider: llm.NewMockProvider("")}, "mock", "mock-collab-v1")
	svc := appmeeting.NewService(&memMeetingStore{}, collabSvc, &stubNodeReader{
		bus: map[string]auditstore.BusinessUnitView{
			"bu-alpha": {BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core"},
		},
	}, idgen.UUIDv4())

	missingGroup := identity.Principal{
		UserID:      "usr-no-vis",
		DisplayName: "No Core Group",
		Roles:       []identity.Role{identity.RoleBUOwner},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-exec"},
	}
	if _, err := svc.PostChatMessage(context.Background(), missingGroup, "bu-alpha", "hello"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("missing BU visibility_group err = %v, want Forbidden", err)
	}

	missingBU := identity.Principal{
		UserID:      "usr-beta",
		DisplayName: "Beta Only",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-beta"},
		Groups:      []string{"grp-alpha-core"},
	}
	if _, err := svc.PostChatMessage(context.Background(), missingBU, "bu-alpha", "hello"); errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("missing BU access err = %v, want Forbidden", err)
	}
}
