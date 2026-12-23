package collab_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appcollab "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/llmprovider"
)

type stubRegistry struct {
	providers map[string]llmprovider.Provider
}

func newStubRegistry() *stubRegistry {
	return &stubRegistry{providers: make(map[string]llmprovider.Provider)}
}

func (r *stubRegistry) Register(name string, p llmprovider.Provider) error {
	r.providers[name] = p
	return nil
}

func (r *stubRegistry) Resolve(name string) (llmprovider.Provider, error) {
	p, ok := r.providers[name]
	if !ok {
		return nil, errors.New("not found")
	}
	return p, nil
}

func (r *stubRegistry) Names() []string {
	names := make([]string, 0, len(r.providers))
	for k := range r.providers {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

type stubKnowledgeIndex struct {
	chunks    []collab.KnowledgeChunk
	err       error
	lastLimit int
	lastScope collab.ACLScope
	calls     int
}

func (s *stubKnowledgeIndex) SearchPermitted(ctx context.Context, scope collab.ACLScope, query string, limit int) ([]collab.KnowledgeChunk, error) {
	s.calls++
	s.lastLimit = limit
	s.lastScope = scope
	if s.err != nil {
		return nil, s.err
	}
	return s.chunks, nil
}

type stubLLMProvider struct {
	name  string
	calls int
	resp  llmprovider.ChatResponse
	err   error
}

func (s *stubLLMProvider) Name() string { return s.name }
func (s *stubLLMProvider) Capabilities() llmprovider.Capabilities {
	return llmprovider.Capabilities{Streaming: true, MaxContext: 8192}
}
func (s *stubLLMProvider) Chat(ctx context.Context, req llmprovider.ChatRequest) (llmprovider.ChatResponse, error) {
	s.calls++
	if s.err != nil {
		return llmprovider.ChatResponse{}, s.err
	}
	return s.resp, nil
}
func (s *stubLLMProvider) StreamChat(ctx context.Context, req llmprovider.ChatRequest, onDelta func(llmprovider.StreamDelta) error) (llmprovider.ChatResponse, error) {
	return s.Chat(ctx, req)
}
func (s *stubLLMProvider) HealthCheck(ctx context.Context) error { return nil }

func TestServiceAsk_DefenseInDepthOutOfScopeChunkRejectedBeforeLLM(t *testing.T) {
	idx := &stubKnowledgeIndex{
		chunks: []collab.KnowledgeChunk{
			{NodeID: "node-alpha", BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core", Title: "Alpha"},
			{NodeID: "node-leak", BUID: "bu-beta", VisibilityGroup: "grp-beta-core", Title: "Beta Leak"},
		},
	}
	provider := &stubLLMProvider{name: "spy"}
	reg := newStubRegistry()
	_ = reg.Register("spy", provider)

	svc := appcollab.NewService(idx, reg, "spy", "spy-v1")
	_, err := svc.Ask(context.Background(), appcollab.AskCommand{
		Principal: identity.Principal{
			UserID: "usr-alpha-builder",
			Roles:  []identity.Role{identity.RoleBuilder},
			BUIDs:  []string{"bu-alpha"},
			Groups: []string{"grp-alpha-core"},
		},
		Question: "列出承諾",
	})
	if errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("expected CodeForbidden when index returns out-of-scope chunk, got %v", err)
	}
	if provider.calls != 0 {
		t.Fatalf("provider.calls = %d, want 0 (out-of-scope chunk must never reach LLM)", provider.calls)
	}
}

func TestServiceAsk_AgentOwnerPermissionCapAndMaxChunksClamp(t *testing.T) {
	idx := &stubKnowledgeIndex{
		chunks: []collab.KnowledgeChunk{
			{NodeID: "node-1", BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core", NodeType: "promise", Title: "SLA"},
		},
	}
	provider := &stubLLMProvider{
		name: "mock",
		resp: llmprovider.ChatResponse{Content: "answer", Model: "mock-v1", PromptTokens: 10, CompletionTokens: 5, LatencyMs: 2},
	}
	reg := newStubRegistry()
	_ = reg.Register("mock", provider)
	svc := appcollab.NewService(idx, reg, "mock", "mock-v1")

	// Valid bound agent inherits owner cap and clamps MaxChunks > 50 -> 50
	ans, err := svc.Ask(context.Background(), appcollab.AskCommand{
		Principal: identity.Principal{
			UserID:      "agent-pat-1",
			Roles:       []identity.Role{identity.RoleBuilder},
			BUIDs:       []string{"bu-alpha"},
			Groups:      []string{"grp-alpha-core"},
			IsAgent:     true,
			OwnerUserID: "usr-alpha-builder",
		},
		Question:  "查詢 SLA",
		MaxChunks: 200,
	})
	if err != nil {
		t.Fatalf("bound agent Ask unexpected error: %v", err)
	}
	if idx.lastLimit != 50 {
		t.Fatalf("idx.lastLimit = %d, want clamped 50", idx.lastLimit)
	}
	if len(ans.Citations) != 1 || ans.Citations[0].NodeID != "node-1" {
		t.Fatalf("citations = %+v, want node-1", ans.Citations)
	}

	// Negative MaxChunks -> CodeInvalidArgument without hitting DB/LLM
	_, err = svc.Ask(context.Background(), appcollab.AskCommand{
		Principal: identity.Principal{
			UserID: "usr-1",
			Roles:  []identity.Role{identity.RoleBuilder},
			BUIDs:  []string{"bu-alpha"},
			Groups: []string{"grp-alpha-core"},
		},
		Question:  "查詢",
		MaxChunks: -1,
	})
	if errorsx.CodeOf(err) != errorsx.CodeInvalidArgument {
		t.Fatalf("negative MaxChunks code = %v, want InvalidArgument", errorsx.CodeOf(err))
	}

	// Unbound agent -> CodeForbidden without querying index
	callsBefore := idx.calls
	_, err = svc.Ask(context.Background(), appcollab.AskCommand{
		Principal: identity.Principal{
			UserID:  "agent-unbound",
			Roles:   []identity.Role{identity.RoleBuilder},
			BUIDs:   []string{"bu-alpha"},
			Groups:  []string{"grp-alpha-core"},
			IsAgent: true,
		},
		Question: "查詢",
	})
	if errorsx.CodeOf(err) != errorsx.CodeForbidden {
		t.Fatalf("unbound agent code = %v, want Forbidden", errorsx.CodeOf(err))
	}
	if idx.calls != callsBefore {
		t.Fatalf("expected index not to be called for forbidden agent")
	}
}

func TestServiceAsk_ProviderUnavailableAndStatus(t *testing.T) {
	idx := &stubKnowledgeIndex{chunks: []collab.KnowledgeChunk{}}
	failing := &stubLLMProvider{name: "oai", err: errors.New("upstream 502")}
	reg := newStubRegistry()
	_ = reg.Register("oai", failing)
	_ = reg.Register("mock", &stubLLMProvider{name: "mock"})

	svc := appcollab.NewService(idx, reg, "oai", "qwen")

	_, err := svc.Ask(context.Background(), appcollab.AskCommand{
		Principal: identity.Principal{
			UserID: "usr-1",
			Roles:  []identity.Role{identity.RoleSeller},
			BUIDs:  []string{"bu-alpha"},
			Groups: []string{"grp-alpha-core"},
		},
		Question: "有無承諾",
	})
	if errorsx.CodeOf(err) != errorsx.CodeUnavailable {
		t.Fatalf("provider failure code = %v, want CodeUnavailable", errorsx.CodeOf(err))
	}

	status, err := svc.ProviderStatus(context.Background())
	if err != nil {
		t.Fatalf("ProviderStatus unexpected error: %v", err)
	}
	if status.ActiveProvider != "oai" || status.DefaultModel != "qwen" {
		t.Fatalf("ProviderStatus = %+v", status)
	}
	if !slices.Equal(status.RegisteredProviders, []string{"mock", "oai"}) {
		t.Fatalf("RegisteredProviders = %v, want [mock oai]", status.RegisteredProviders)
	}
	if !strings.Contains(strings.Join(status.RegisteredProviders, ","), "oai") {
		t.Fatal("missing oai in registered providers")
	}
}

func TestServiceAsk_RejectsWhitespacePaddedPrincipalsBeforeIndexAndLLM(t *testing.T) {
	for _, tc := range []struct {
		name   string
		buIDs  []string
		groups []string
		reqBUs []string
	}{
		{
			name:   "padded_bu_only",
			buIDs:  []string{" bu-beta "},
			groups: []string{"grp-beta-core"},
		},
		{
			name:   "padded_group_only",
			buIDs:  []string{"bu-beta"},
			groups: []string{" grp-beta-core "},
		},
		{
			name:   "mixed_requesting_padded_bu",
			buIDs:  []string{"bu-alpha", " bu-beta "},
			groups: []string{"grp-alpha-core", " grp-beta-core "},
			reqBUs: []string{"bu-beta"},
		},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			idx := &stubKnowledgeIndex{
				chunks: []collab.KnowledgeChunk{
					{NodeID: "node-beta", BUID: "bu-beta", VisibilityGroup: "grp-beta-core", Title: "Beta Secret"},
				},
			}
			provider := &stubLLMProvider{name: "spy"}
			reg := newStubRegistry()
			_ = reg.Register("spy", provider)
			svc := appcollab.NewService(idx, reg, "spy", "spy-v1")

			_, err := svc.Ask(context.Background(), appcollab.AskCommand{
				Principal: identity.Principal{
					UserID: "usr-padded",
					Roles:  []identity.Role{identity.RoleBuilder},
					BUIDs:  tc.buIDs,
					Groups: tc.groups,
				},
				Question:       "列出 Beta 機密",
				RequestedBUIDs: tc.reqBUs,
			})
			if errorsx.CodeOf(err) != errorsx.CodeForbidden {
				t.Fatalf("expected CodeForbidden, got %v", err)
			}
			if idx.calls != 0 {
				t.Fatalf("idx.calls = %d, want 0", idx.calls)
			}
			if provider.calls != 0 {
				t.Fatalf("provider.calls = %d, want 0", provider.calls)
			}
		})
	}

	// Mixed exact + padded principal querying all -> scope passed to index excludes padded entries
	idx := &stubKnowledgeIndex{
		chunks: []collab.KnowledgeChunk{
			{NodeID: "node-alpha", BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core", Title: "Alpha SLA"},
		},
	}
	provider := &stubLLMProvider{
		name: "spy",
		resp: llmprovider.ChatResponse{Content: "alpha-only", Model: "spy-v1"},
	}
	reg := newStubRegistry()
	_ = reg.Register("spy", provider)
	svc := appcollab.NewService(idx, reg, "spy", "spy-v1")

	ans, err := svc.Ask(context.Background(), appcollab.AskCommand{
		Principal: identity.Principal{
			UserID: "usr-mixed",
			Roles:  []identity.Role{identity.RoleBuilder},
			BUIDs:  []string{"bu-alpha", " bu-beta "},
			Groups: []string{"grp-alpha-core", " grp-beta-core "},
		},
		Question: "查詢全部",
	})
	if err != nil {
		t.Fatalf("mixed Ask unexpected error: %v", err)
	}
	if !slices.Equal(idx.lastScope.PermittedBUIDs, []string{"bu-alpha"}) {
		t.Fatalf("idx.lastScope.PermittedBUIDs = %v, want [bu-alpha]", idx.lastScope.PermittedBUIDs)
	}
	if !slices.Equal(idx.lastScope.PermittedGroups, []string{"grp-alpha-core"}) {
		t.Fatalf("idx.lastScope.PermittedGroups = %v, want [grp-alpha-core]", idx.lastScope.PermittedGroups)
	}
	if !slices.Equal(ans.ACLScopeApplied.PermittedBUIDs, []string{"bu-alpha"}) {
		t.Fatalf("ans.ACLScopeApplied.PermittedBUIDs = %v, want [bu-alpha]", ans.ACLScopeApplied.PermittedBUIDs)
	}
	if provider.calls != 1 {
		t.Fatalf("provider.calls = %d, want 1", provider.calls)
	}
}
