package llm

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/llmprovider"
)

// Registry is a thread-safe llmprovider.Registry implementation.
type Registry struct {
	mu        sync.RWMutex
	providers map[string]llmprovider.Provider
}

// NewRegistry constructs an empty Registry.
func NewRegistry() *Registry {
	return &Registry{
		providers: make(map[string]llmprovider.Provider),
	}
}

// Register adds a named provider to the registry, rejecting empty names, nil providers, and duplicates.
func (r *Registry) Register(name string, provider llmprovider.Provider) error {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return errors.New("llm: provider name is required")
	}
	if provider == nil {
		return errors.New("llm: provider must not be nil")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.providers[cleanName]; exists {
		return fmt.Errorf("llm: provider %q already registered", cleanName)
	}
	r.providers[cleanName] = provider
	return nil
}

// Resolve retrieves a registered provider by name.
func (r *Registry) Resolve(name string) (llmprovider.Provider, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" {
		return nil, errors.New("llm: provider name is required")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.providers[cleanName]
	if !ok {
		return nil, fmt.Errorf("llm: provider %q not registered", cleanName)
	}
	return p, nil
}

// Names returns all registered provider names in sorted order.
func (r *Registry) Names() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.providers))
	for name := range r.providers {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

var _ llmprovider.Registry = (*Registry)(nil)
