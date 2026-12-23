package llm

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/llmprovider"
)

// Config holds LLM provider selection and connection settings.
type Config struct {
	Provider string
	BaseURL  string
	APIKey   string
	Model    string
	Timeout  time.Duration
}

// ConfigFromEnv reads LLM_* configuration using getenv.
func ConfigFromEnv(getenv func(string) string) Config {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	provider := strings.TrimSpace(getenv("LLM_PROVIDER"))
	if provider == "" {
		provider = "mock"
	}
	timeout := defaultOpenAITimeout
	if rawTimeout := strings.TrimSpace(getenv("LLM_TIMEOUT_SECONDS")); rawTimeout != "" {
		if secs, err := strconv.Atoi(rawTimeout); err == nil && secs > 0 {
			timeout = time.Duration(secs) * time.Second
		}
	}
	return Config{
		Provider: provider,
		BaseURL:  strings.TrimSpace(getenv("LLM_BASE_URL")),
		APIKey:   strings.TrimSpace(getenv("LLM_API_KEY")),
		Model:    strings.TrimSpace(getenv("LLM_MODEL")),
		Timeout:  timeout,
	}
}

// BuildRegistry constructs a Registry with configured providers and returns active provider and model.
func BuildRegistry(cfg Config) (llmprovider.Registry, string, string, error) {
	reg := NewRegistry()

	activeProvider := strings.TrimSpace(cfg.Provider)
	if activeProvider == "" {
		activeProvider = "mock"
	}
	defaultModel := strings.TrimSpace(cfg.Model)

	mockModel := defaultMockModel
	if activeProvider == "mock" && defaultModel != "" {
		mockModel = defaultModel
	}
	if err := reg.Register("mock", NewMockProvider(mockModel)); err != nil {
		return nil, "", "", err
	}

	baseURL := strings.TrimSpace(cfg.BaseURL)
	if activeProvider == "openai_compatible" && baseURL == "" {
		return nil, "", "", fmt.Errorf("llm: BaseURL is required when LLM_PROVIDER=openai_compatible")
	}
	if activeProvider == "openai_compatible" && defaultModel == "" {
		return nil, "", "", fmt.Errorf("llm: Model is required when LLM_PROVIDER=openai_compatible")
	}
	if activeProvider == "openai_compatible" || (baseURL != "" && defaultModel != "") {
		oai, err := NewOpenAICompatibleProvider(OpenAIConfig{
			BaseURL: baseURL,
			APIKey:  cfg.APIKey,
			Model:   defaultModel,
			Timeout: cfg.Timeout,
		})
		if err != nil {
			return nil, "", "", err
		}
		if err := reg.Register("openai_compatible", oai); err != nil {
			return nil, "", "", err
		}
	}

	if _, err := reg.Resolve(activeProvider); err != nil {
		return nil, "", "", err
	}
	if defaultModel == "" && activeProvider == "mock" {
		defaultModel = defaultMockModel
	}

	return reg, activeProvider, defaultModel, nil
}
