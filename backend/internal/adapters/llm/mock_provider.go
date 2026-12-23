package llm

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/llmprovider"
)

const defaultMockModel = "mock-collab-v1"

var mockNodeLinePattern = regexp.MustCompile(`^\d+\.\s+\[([^\]]+)\].*title="([^"]*)"`)

// MockProvider is a deterministic offline llmprovider.Provider that only reads req.Messages.
type MockProvider struct {
	model string
}

// NewMockProvider constructs a MockProvider with an optional default model name.
func NewMockProvider(model string) *MockProvider {
	cleanModel := strings.TrimSpace(model)
	if cleanModel == "" {
		cleanModel = defaultMockModel
	}
	return &MockProvider{model: cleanModel}
}

func (m *MockProvider) Name() string {
	return "mock"
}

func (m *MockProvider) Capabilities() llmprovider.Capabilities {
	return llmprovider.Capabilities{
		Streaming:   false,
		ToolCalling: false,
		MaxContext:  16384,
	}
}

func (m *MockProvider) Chat(ctx context.Context, req llmprovider.ChatRequest) (llmprovider.ChatResponse, error) {
	if err := ctx.Err(); err != nil {
		return llmprovider.ChatResponse{}, err
	}
	started := time.Now()

	var (
		question   string
		totalChars int
		nodeLines  []string
	)
	for _, msg := range req.Messages {
		totalChars += utf8.RuneCountInString(msg.Content)
		if msg.Role == "user" {
			question = strings.TrimSpace(msg.Content)
			continue
		}
		for _, line := range strings.Split(msg.Content, "\n") {
			trimmed := strings.TrimSpace(line)
			if matches := mockNodeLinePattern.FindStringSubmatch(trimmed); len(matches) == 3 {
				nodeLines = append(nodeLines, fmt.Sprintf("%s (%s)", matches[1], matches[2]))
			}
		}
	}

	var answer string
	if len(nodeLines) == 0 {
		answer = fmt.Sprintf("針對提問「%s」，目前授權範圍內查無符合的決策節點。", question)
	} else {
		answer = fmt.Sprintf("依據授權上下文共檢索到 %d 筆決策節點（%s），針對「%s」摘要如上。", len(nodeLines), strings.Join(nodeLines, "、"), question)
	}

	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = m.model
	}
	latencyMs := time.Since(started).Milliseconds()
	if latencyMs <= 0 {
		latencyMs = 1
	}

	return llmprovider.ChatResponse{
		Content:          answer,
		Provider:         m.Name(),
		Model:            model,
		PromptTokens:     estimateTokens(totalChars),
		CompletionTokens: estimateTokens(utf8.RuneCountInString(answer)),
		LatencyMs:        latencyMs,
	}, nil
}

func (m *MockProvider) StreamChat(ctx context.Context, req llmprovider.ChatRequest, onDelta func(llmprovider.StreamDelta) error) (llmprovider.ChatResponse, error) {
	resp, err := m.Chat(ctx, req)
	if err != nil {
		return llmprovider.ChatResponse{}, err
	}
	if onDelta != nil {
		if err := onDelta(llmprovider.StreamDelta{Content: resp.Content, Done: false}); err != nil {
			return llmprovider.ChatResponse{}, err
		}
		if err := onDelta(llmprovider.StreamDelta{Done: true}); err != nil {
			return llmprovider.ChatResponse{}, err
		}
	}
	return resp, nil
}

func (m *MockProvider) HealthCheck(ctx context.Context) error {
	return ctx.Err()
}

func estimateTokens(runes int) int {
	if runes <= 0 {
		return 1
	}
	tok := (runes + 3) / 4
	if tok < 1 {
		return 1
	}
	return tok
}

var _ llmprovider.Provider = (*MockProvider)(nil)
