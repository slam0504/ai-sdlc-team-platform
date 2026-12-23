package llmprovider

import "context"

// Capabilities declares what features a concrete LLM adapter supports.
type Capabilities struct {
	Streaming   bool
	ToolCalling bool
	MaxContext  int
}

// ChatMessage represents a single role/content turn sent to an LLM provider.
type ChatMessage struct {
	Role    string // "system" | "user" | "assistant"
	Content string
}

// ChatRequest carries the ACL-filtered prompt messages to a swappable Provider.
type ChatRequest struct {
	Model       string
	Messages    []ChatMessage
	Temperature float64
	MaxTokens   int
	Metadata    map[string]string
}

// ChatResponse carries the generated completion and Octopus-aligned usage telemetry.
type ChatResponse struct {
	Content          string
	Provider         string
	Model            string
	PromptTokens     int
	CompletionTokens int
	LatencyMs        int64
}

// StreamDelta represents a single streamed content chunk.
type StreamDelta struct {
	Content string
	Done    bool
}

// Provider is the swappable Shared Collaborative AI Agent interface.
// Implementations include deterministic mock, OpenAI-compatible (Ollama/vLLM/Octopus),
// and optional vendor adapters without changing any application logic.
type Provider interface {
	Name() string
	Capabilities() Capabilities
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
	StreamChat(ctx context.Context, req ChatRequest, onDelta func(StreamDelta) error) (ChatResponse, error)
	HealthCheck(ctx context.Context) error
}

// Registry resolves a named Provider configured via environment/config.
type Registry interface {
	Register(name string, provider Provider) error
	Resolve(name string) (Provider, error)
	Names() []string
}
