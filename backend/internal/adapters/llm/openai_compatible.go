package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	httpclientstd "github.com/slam0504/go-ddd-adapters/httpclient/std"
	"github.com/slam0504/go-ddd-core/ports/httpclient"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/llmprovider"
)

const (
	defaultOpenAITimeout   = 30 * time.Second
	maxOpenAIResponseBytes = 4 << 20
)

// OpenAIConfig configures the OpenAI-compatible HTTP LLM adapter.
type OpenAIConfig struct {
	BaseURL   string
	APIKey    string
	Model     string
	Transport http.RoundTripper
	Timeout   time.Duration
}

// OpenAICompatibleProvider implements llmprovider.Provider against /chat/completions and /models.
type OpenAICompatibleProvider struct {
	baseURL string
	apiKey  string
	model   string
	client  httpclient.Client
}

// NewOpenAICompatibleProvider constructs a fail-closed OpenAICompatibleProvider.
func NewOpenAICompatibleProvider(cfg OpenAIConfig) (*OpenAICompatibleProvider, error) {
	baseURL, parsedURL, err := normalizeBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, errors.New("llm: Model is required for openai_compatible provider")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultOpenAITimeout
	}
	baseTransport := cfg.Transport
	if baseTransport == nil {
		baseTransport = http.DefaultTransport
	}
	cli, cliErr := httpclientstd.New(
		httpclientstd.WithTimeout(timeout),
		httpclientstd.WithTransport(&noRedirectRoundTripper{
			allowedScheme: parsedURL.Scheme,
			allowedHost:   parsedURL.Host,
			base:          baseTransport,
		}),
	)
	if cliErr != nil {
		return nil, fmt.Errorf("llm: create http client: %w", cliErr)
	}
	return &OpenAICompatibleProvider{
		baseURL: baseURL,
		apiKey:  strings.TrimSpace(cfg.APIKey),
		model:   model,
		client:  cli,
	}, nil
}

type noRedirectRoundTripper struct {
	allowedScheme string
	allowedHost   string
	base          http.RoundTripper
}

func (rt *noRedirectRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil ||
		!strings.EqualFold(req.URL.Scheme, rt.allowedScheme) ||
		!strings.EqualFold(req.URL.Host, rt.allowedHost) {
		return nil, errors.New("llm upstream host mismatch")
	}
	base := rt.base
	if base == nil {
		base = http.DefaultTransport
	}
	resp, err := base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 && resp.StatusCode <= 399 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("llm upstream redirect forbidden: status %d", resp.StatusCode)
	}
	return resp, nil
}

func (p *OpenAICompatibleProvider) Name() string {
	return "openai_compatible"
}

func (p *OpenAICompatibleProvider) Capabilities() llmprovider.Capabilities {
	return llmprovider.Capabilities{
		Streaming:   false,
		ToolCalling: false,
		MaxContext:  32768,
	}
}

func (p *OpenAICompatibleProvider) Chat(ctx context.Context, req llmprovider.ChatRequest) (llmprovider.ChatResponse, error) {
	if len(req.Messages) == 0 {
		return llmprovider.ChatResponse{}, errors.New("llm: chat messages must not be empty")
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = p.model
	}
	if model == "" {
		return llmprovider.ChatResponse{}, errors.New("llm: model is required for openai_compatible provider")
	}

	payload := openAIChatRequest{
		Model:    model,
		Messages: make([]openAIMessage, 0, len(req.Messages)),
	}
	for _, m := range req.Messages {
		payload.Messages = append(payload.Messages, openAIMessage{
			Role:    m.Role,
			Content: m.Content,
		})
	}
	if req.Temperature > 0 {
		t := req.Temperature
		payload.Temperature = &t
	}
	if req.MaxTokens > 0 {
		mt := req.MaxTokens
		payload.MaxTokens = &mt
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return llmprovider.ChatResponse{}, fmt.Errorf("llm: marshal chat request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(rawBody))
	if err != nil {
		return llmprovider.ChatResponse{}, fmt.Errorf("llm: build chat request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}

	started := time.Now()
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return llmprovider.ChatResponse{}, fmt.Errorf("llm: upstream request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOpenAIResponseBytes))
	if err != nil {
		return llmprovider.ChatResponse{}, fmt.Errorf("llm: read upstream response: %w", err)
	}
	if resp.StatusCode >= 300 && resp.StatusCode <= 399 {
		return llmprovider.ChatResponse{}, fmt.Errorf("llm: upstream redirect forbidden: status %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return llmprovider.ChatResponse{}, fmt.Errorf("llm: upstream returned HTTP %d", resp.StatusCode)
	}

	var parsed openAIChatResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return llmprovider.ChatResponse{}, fmt.Errorf("llm: decode upstream json: %w", err)
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return llmprovider.ChatResponse{}, errors.New("llm: upstream returned empty completion choices")
	}

	respModel := strings.TrimSpace(parsed.Model)
	if respModel == "" {
		respModel = model
	}
	latencyMs := time.Since(started).Milliseconds()
	if latencyMs <= 0 {
		latencyMs = 1
	}

	return llmprovider.ChatResponse{
		Content:          parsed.Choices[0].Message.Content,
		Provider:         p.Name(),
		Model:            respModel,
		PromptTokens:     parsed.Usage.PromptTokens,
		CompletionTokens: parsed.Usage.CompletionTokens,
		LatencyMs:        latencyMs,
	}, nil
}

func (p *OpenAICompatibleProvider) StreamChat(ctx context.Context, req llmprovider.ChatRequest, onDelta func(llmprovider.StreamDelta) error) (llmprovider.ChatResponse, error) {
	resp, err := p.Chat(ctx, req)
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

func (p *OpenAICompatibleProvider) HealthCheck(ctx context.Context) error {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/models", nil)
	if err != nil {
		return fmt.Errorf("llm: build health request: %w", err)
	}
	if p.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	resp, err := p.client.Do(httpReq)
	if err != nil {
		return fmt.Errorf("llm: health check request failed: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxOpenAIResponseBytes))
	if resp.StatusCode >= 300 && resp.StatusCode <= 399 {
		return fmt.Errorf("llm: health check redirect forbidden: status %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("llm: health check returned HTTP %d", resp.StatusCode)
	}
	return nil
}

func normalizeBaseURL(raw string) (string, *url.URL, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", nil, errors.New("llm: BaseURL is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", nil, fmt.Errorf("llm: invalid BaseURL %q: must be http or https URL", raw)
	}
	return trimmed, u, nil
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIChatRequest struct {
	Model       string          `json:"model"`
	Messages    []openAIMessage `json:"messages"`
	Temperature *float64        `json:"temperature,omitempty"`
	MaxTokens   *int            `json:"max_tokens,omitempty"`
}

type openAIChatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Index   int           `json:"index"`
		Message openAIMessage `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

var _ llmprovider.Provider = (*OpenAICompatibleProvider)(nil)
