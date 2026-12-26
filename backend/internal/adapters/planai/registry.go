package planai

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planai"
)

// Registry is a thread-safe in-memory planai.Registry.
type Registry struct {
	mu          sync.RWMutex
	consultants map[string]planai.Consultant
}

// NewRegistry constructs an empty Registry.
func NewRegistry() *Registry {
	return &Registry{
		consultants: make(map[string]planai.Consultant),
	}
}

func (r *Registry) Register(name string, consultant planai.Consultant) error {
	key := strings.TrimSpace(name)
	if key == "" {
		return errors.New("planai: consultant name must not be empty")
	}
	if consultant == nil {
		return errors.New("planai: consultant must not be nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.consultants[key]; exists {
		return fmt.Errorf("planai: consultant %q already registered", key)
	}
	r.consultants[key] = consultant
	return nil
}

func (r *Registry) Resolve(name string) (planai.Consultant, error) {
	key := strings.TrimSpace(name)
	if key == "" {
		return nil, errors.New("planai: consultant name is required")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.consultants[key]
	if !ok {
		return nil, fmt.Errorf("planai: consultant %q not registered", key)
	}
	return c, nil
}

func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.consultants))
	for k := range r.consultants {
		names = append(names, k)
	}
	slices.Sort(names)
	return names
}

// Config configures the dual-mode Plan Consultant registry.
type Config struct {
	Provider string
	BaseURL  string
	APIKey   string
	Model    string
	Timeout  time.Duration
}

// ConfigFromEnv reads PLAN_AI_* settings with fallback to LLM_* environment variables.
func ConfigFromEnv(getenv func(string) string) Config {
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	firstNonEmpty := func(keys ...string) string {
		for _, k := range keys {
			if v := strings.TrimSpace(getenv(k)); v != "" {
				return v
			}
		}
		return ""
	}
	provider := firstNonEmpty("PLAN_AI_PROVIDER", "LLM_PROVIDER")
	if provider == "" {
		provider = "mock"
	}
	timeout := defaultOpenAITimeout
	if rawTimeout := firstNonEmpty("PLAN_AI_TIMEOUT_SECONDS", "LLM_TIMEOUT_SECONDS"); rawTimeout != "" {
		if secs, err := strconv.Atoi(rawTimeout); err == nil && secs > 0 {
			timeout = time.Duration(secs) * time.Second
		}
	}
	return Config{
		Provider: provider,
		BaseURL:  firstNonEmpty("PLAN_AI_BASE_URL", "LLM_BASE_URL"),
		APIKey:   firstNonEmpty("PLAN_AI_API_KEY", "LLM_API_KEY"),
		Model:    firstNonEmpty("PLAN_AI_MODEL", "LLM_MODEL"),
		Timeout:  timeout,
	}
}

// BuildRegistry builds a Fail-Closed planai.Registry supporting mock and openai_compatible modes.
func BuildRegistry(cfg Config) (planai.Registry, string, error) {
	reg := NewRegistry()
	active := strings.TrimSpace(cfg.Provider)
	if active == "" {
		active = "mock"
	}
	model := strings.TrimSpace(cfg.Model)

	mockModel := defaultMockModel
	if active == "mock" && model != "" {
		mockModel = model
	}
	if err := reg.Register("mock", NewMockConsultant(mockModel)); err != nil {
		return nil, "", err
	}

	baseURL := strings.TrimSpace(cfg.BaseURL)
	if active == "openai_compatible" && baseURL == "" {
		return nil, "", errors.New("planai: BaseURL is required when provider=openai_compatible")
	}
	if active == "openai_compatible" && model == "" {
		return nil, "", errors.New("planai: Model is required when provider=openai_compatible")
	}
	if active == "openai_compatible" || (baseURL != "" && model != "") {
		oai, err := NewOpenAICompatibleConsultant(OpenAIConfig{
			BaseURL: baseURL,
			APIKey:  cfg.APIKey,
			Model:   model,
			Timeout: cfg.Timeout,
		})
		if err != nil {
			return nil, "", err
		}
		if err := reg.Register("openai_compatible", oai); err != nil {
			return nil, "", err
		}
	}

	if _, err := reg.Resolve(active); err != nil {
		return nil, "", err
	}
	return reg, active, nil
}

var _ planai.Registry = (*Registry)(nil)
