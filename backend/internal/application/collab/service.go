package collab

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	domain "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/llmprovider"
)

const (
	defaultMaxChunks = 20
	maxAllowedChunks = 50
)

// AskCommand defines strongly-typed inputs for asking the Shared Collaborative AI Gateway.
type AskCommand struct {
	Principal      identity.Principal
	Question       string
	RequestedBUIDs []string
	MaxChunks      int
}

// ProviderStatus reports active LLM provider configuration and capabilities.
type ProviderStatus struct {
	ActiveProvider      string
	DefaultModel        string
	RegisteredProviders []string
	Capabilities        llmprovider.Capabilities
}

// Service orchestrates Pre-Prompt ACL filtering and swappable LLM execution.
type Service struct {
	index          auditstore.KnowledgeIndex
	registry       llmprovider.Registry
	activeProvider string
	defaultModel   string
	now            func() time.Time
}

// NewService constructs a collaborative AI Service via constructor injection.
func NewService(index auditstore.KnowledgeIndex, registry llmprovider.Registry, activeProvider, defaultModel string) *Service {
	if index == nil {
		panic("application/collab: NewService index must not be nil")
	}
	if registry == nil {
		panic("application/collab: NewService registry must not be nil")
	}
	return &Service{
		index:          index,
		registry:       registry,
		activeProvider: strings.TrimSpace(activeProvider),
		defaultModel:   strings.TrimSpace(defaultModel),
		now:            func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

// Ask answers a company knowledge question strictly within the caller's authorized BU/Group ACL scope.
func (s *Service) Ask(ctx context.Context, cmd AskCommand) (domain.Answer, error) {
	scope, err := domain.NewACLScope(cmd.Principal, cmd.RequestedBUIDs)
	if err != nil {
		return domain.Answer{}, errorsx.Wrap(errorsx.CodeForbidden, err.Error(), err)
	}

	question, err := domain.ValidateQuestion(cmd.Question)
	if err != nil {
		return domain.Answer{}, err
	}

	limit := cmd.MaxChunks
	if limit < 0 {
		return domain.Answer{}, errorsx.New(errorsx.CodeInvalidArgument, "max_chunks must be >= 0")
	}
	if limit == 0 {
		limit = defaultMaxChunks
	}
	if limit > maxAllowedChunks {
		limit = maxAllowedChunks
	}

	chunks, err := s.index.SearchPermitted(ctx, scope, question, limit)
	if err != nil {
		return domain.Answer{}, errorsx.Wrap(errorsx.CodeInternal, "search permitted knowledge", err)
	}

	for _, ch := range chunks {
		if !domain.ChunkAllowedByScope(ch, scope) {
			return domain.Answer{}, errorsx.New(errorsx.CodeForbidden, "knowledge index returned out-of-scope chunk")
		}
	}

	provider, err := s.registry.Resolve(s.activeProvider)
	if err != nil {
		return domain.Answer{}, errorsx.Wrap(errorsx.CodeUnavailable, "shared llm provider unavailable", err)
	}

	chatReq := llmprovider.ChatRequest{
		Model: s.defaultModel,
		Messages: []llmprovider.ChatMessage{
			{Role: "system", Content: buildGroundedSystemPrompt(chunks)},
			{Role: "user", Content: question},
		},
		Metadata: map[string]string{
			"user_id": scope.UserID,
		},
	}

	resp, err := provider.Chat(ctx, chatReq)
	if err != nil {
		return domain.Answer{}, errorsx.Wrap(errorsx.CodeUnavailable, "shared llm provider unavailable", err)
	}

	providerName := strings.TrimSpace(resp.Provider)
	if providerName == "" {
		providerName = provider.Name()
	}
	modelName := strings.TrimSpace(resp.Model)
	if modelName == "" {
		modelName = s.defaultModel
	}

	citations := make([]domain.Citation, 0, len(chunks))
	for _, ch := range chunks {
		citations = append(citations, domain.Citation{
			NodeID:   ch.NodeID,
			BUID:     ch.BUID,
			NodeType: ch.NodeType,
			Title:    ch.Title,
		})
	}

	return domain.Answer{
		Answer:           resp.Content,
		Provider:         providerName,
		Model:            modelName,
		PromptTokens:     resp.PromptTokens,
		CompletionTokens: resp.CompletionTokens,
		LatencyMs:        resp.LatencyMs,
		ACLScopeApplied:  scope,
		Citations:        citations,
		AnsweredAt:       s.now(),
	}, nil
}

// ProviderStatus returns the configured provider status and registered providers.
func (s *Service) ProviderStatus(ctx context.Context) (ProviderStatus, error) {
	if err := ctx.Err(); err != nil {
		return ProviderStatus{}, errorsx.Wrap(errorsx.CodeUnavailable, "context cancelled", err)
	}
	provider, err := s.registry.Resolve(s.activeProvider)
	if err != nil {
		return ProviderStatus{}, errorsx.Wrap(errorsx.CodeUnavailable, "shared llm provider unavailable", err)
	}
	return ProviderStatus{
		ActiveProvider:      s.activeProvider,
		DefaultModel:        s.defaultModel,
		RegisteredProviders: s.registry.Names(),
		Capabilities:        provider.Capabilities(),
	}, nil
}

func buildGroundedSystemPrompt(chunks []domain.KnowledgeChunk) string {
	var b strings.Builder
	b.WriteString("你是團隊決策平台共用 AI 助理。請嚴格僅依據以下已通過提問者 BU 與群組權限（Pre-Prompt ACL）過濾的專案知識回答問題，並於回答中標註引用的 Node ID（node_id）。\n")
	b.WriteString("絕對禁止推測、補充或編造任何未出現在下列上下文中的專案或部門資訊。\n\n")
	b.WriteString("=== 已授權專案知識上下文（ACL-Filtered Knowledge Context） ===\n")
	if len(chunks) == 0 {
		b.WriteString("目前授權範圍內查無符合的決策節點。請據實告知使用者目前授權範圍內查無相關資料。\n")
		return b.String()
	}
	for i, ch := range chunks {
		fmt.Fprintf(&b, "%d. [%s] bu_id=%s node_type=%s lifecycle_state=%s title=%q summary=%q",
			i+1, ch.NodeID, ch.BUID, ch.NodeType, ch.LifecycleState, ch.Title, ch.Summary)
		if len(ch.Rules) > 0 {
			fmt.Fprintf(&b, " rules=%q", strings.Join(ch.Rules, "; "))
		}
		if len(ch.CornerCases) > 0 {
			fmt.Fprintf(&b, " corner_cases=%q", strings.Join(ch.CornerCases, "; "))
		}
		b.WriteByte('\n')
	}
	return b.String()
}
