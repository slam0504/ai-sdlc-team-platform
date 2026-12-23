package llm_test

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/llm"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/llmprovider"
)

func TestRegistry_ConcurrencyAndValidation(t *testing.T) {
	reg := llm.NewRegistry()
	if err := reg.Register("", llm.NewMockProvider("")); err == nil {
		t.Fatal("expected empty name registration error")
	}
	if err := reg.Register("nil", nil); err == nil {
		t.Fatal("expected nil provider registration error")
	}
	if err := reg.Register("mock", llm.NewMockProvider("m1")); err != nil {
		t.Fatalf("register mock: %v", err)
	}
	if err := reg.Register("mock", llm.NewMockProvider("m2")); err == nil {
		t.Fatal("expected duplicate registration error")
	}
	if err := reg.Register("alpha", llm.NewMockProvider("a1")); err != nil {
		t.Fatalf("register alpha: %v", err)
	}

	if !slices.Equal(reg.Names(), []string{"alpha", "mock"}) {
		t.Fatalf("Names() = %v, want [alpha mock]", reg.Names())
	}
	if _, err := reg.Resolve("missing"); err == nil {
		t.Fatal("expected missing resolve error")
	}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := reg.Resolve("mock"); err != nil {
				t.Errorf("concurrent resolve: %v", err)
			}
			_ = reg.Names()
		}()
	}
	wg.Wait()
}

func TestMockProvider_DeterministicAndStreaming(t *testing.T) {
	p := llm.NewMockProvider("")
	if p.Name() != "mock" {
		t.Fatalf("Name() = %q, want mock", p.Name())
	}
	if p.Capabilities().Streaming {
		t.Fatal("MockProvider.Capabilities().Streaming = true, want false")
	}
	if err := p.HealthCheck(context.Background()); err != nil {
		t.Fatalf("HealthCheck: %v", err)
	}

	resp, err := p.Chat(context.Background(), llmprovider.ChatRequest{
		Messages: []llmprovider.ChatMessage{
			{Role: "system", Content: "1. [node-alpha-1] bu_id=bu-alpha title=\"Alpha SLA\""},
			{Role: "user", Content: "列出 SLA"},
		},
	})
	if err != nil {
		t.Fatalf("MockProvider.Chat: %v", err)
	}
	if resp.Model != "mock-collab-v1" || !strings.Contains(resp.Content, "node-alpha-1") {
		t.Fatalf("unexpected mock response: %+v", resp)
	}
	if resp.PromptTokens <= 0 || resp.CompletionTokens <= 0 || resp.LatencyMs <= 0 {
		t.Fatalf("expected positive usage metrics, got %+v", resp)
	}

	var deltas []llmprovider.StreamDelta
	_, err = p.StreamChat(context.Background(), llmprovider.ChatRequest{
		Messages: []llmprovider.ChatMessage{{Role: "user", Content: "hello"}},
	}, func(d llmprovider.StreamDelta) error {
		deltas = append(deltas, d)
		return nil
	})
	if err != nil {
		t.Fatalf("MockProvider.StreamChat: %v", err)
	}
	if len(deltas) != 2 || !deltas[1].Done {
		t.Fatalf("unexpected stream deltas: %+v", deltas)
	}

	// Propagates onDelta error
	_, err = p.StreamChat(context.Background(), llmprovider.ChatRequest{
		Messages: []llmprovider.ChatMessage{{Role: "user", Content: "hello"}},
	}, func(d llmprovider.StreamDelta) error {
		return errors.New("stream aborted")
	})
	if err == nil {
		t.Fatal("expected StreamChat to propagate onDelta error")
	}
}

func TestOpenAICompatibleProvider_SuccessAndFailClosedErrors(t *testing.T) {
	if _, err := llm.NewOpenAICompatibleProvider(llm.OpenAIConfig{BaseURL: "ftp://bad", Model: "qwen2.5"}); err == nil {
		t.Fatal("expected invalid BaseURL scheme error")
	}
	if _, err := llm.NewOpenAICompatibleProvider(llm.OpenAIConfig{BaseURL: "http://127.0.0.1:11434/v1"}); err == nil {
		t.Fatal("expected missing Model error")
	}

	var mode atomic.Value
	mode.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load().(string) {
		case "health_500":
			http.Error(w, "down", http.StatusInternalServerError)
			return
		case "status_502":
			http.Error(w, "bad gateway", http.StatusBadGateway)
			return
		case "invalid_json":
			_, _ = w.Write([]byte("{not-json"))
			return
		case "empty_choices":
			_ = json.NewEncoder(w).Encode(map[string]any{"model": "m", "choices": []any{}})
			return
		case "timeout":
			select {
			case <-time.After(300 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":    "chatcmpl-late-unit-1",
				"model": "qwen2.5",
				"choices": []map[string]any{
					{"index": 0, "message": map[string]any{"role": "assistant", "content": "LATE-COMPLETION-SHOULD-HAVE-TIMED-OUT"}},
				},
				"usage": map[string]any{"prompt_tokens": 5, "completion_tokens": 7},
			})
			return
		}
		if r.URL.Path == "/v1/models" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{}})
			return
		}
		if r.Header.Get("Authorization") != "Bearer secret-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "qwen2.5",
			"choices": []map[string]any{
				{"index": 0, "message": map[string]any{"role": "assistant", "content": "ok-content"}},
			},
			"usage": map[string]any{"prompt_tokens": 11, "completion_tokens": 7},
		})
	}))
	t.Cleanup(srv.Close)

	p, err := llm.NewOpenAICompatibleProvider(llm.OpenAIConfig{
		BaseURL: srv.URL + "/v1/",
		APIKey:  "secret-key",
		Model:   "qwen2.5",
		Timeout: 80 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatibleProvider: %v", err)
	}
	if p.Capabilities().Streaming {
		t.Fatal("OpenAICompatibleProvider.Capabilities().Streaming = true, want false")
	}

	if err := p.HealthCheck(context.Background()); err != nil {
		t.Fatalf("HealthCheck: %v", err)
	}

	req := llmprovider.ChatRequest{
		Messages: []llmprovider.ChatMessage{{Role: "user", Content: "hi"}},
	}
	resp, err := p.Chat(context.Background(), req)
	if err != nil {
		t.Fatalf("Chat success case failed: %v", err)
	}
	if resp.Content != "ok-content" || resp.Provider != "openai_compatible" || resp.PromptTokens != 11 {
		t.Fatalf("unexpected Chat response: %+v", resp)
	}

	var streamed strings.Builder
	if _, err := p.StreamChat(context.Background(), req, func(d llmprovider.StreamDelta) error {
		streamed.WriteString(d.Content)
		return nil
	}); err != nil || streamed.String() != "ok-content" {
		t.Fatalf("StreamChat = (%q, %v)", streamed.String(), err)
	}

	for _, tc := range []string{"status_502", "invalid_json", "empty_choices"} {
		mode.Store(tc)
		if _, err := p.Chat(context.Background(), req); err == nil {
			t.Fatalf("expected error for mode %s, got nil", tc)
		}
	}

	mode.Store("timeout")
	_, err = p.Chat(context.Background(), req)
	if err == nil {
		t.Fatal("expected error for mode timeout, got nil")
	}
	var netErr net.Error
	if !errors.Is(err, context.DeadlineExceeded) && !(errors.As(err, &netErr) && netErr.Timeout()) {
		t.Fatalf("expected timeout error (context.DeadlineExceeded or net.Error.Timeout), got %v", err)
	}

	mode.Store("health_500")
	if err := p.HealthCheck(context.Background()); err == nil {
		t.Fatal("expected HealthCheck error on HTTP 500")
	}
}

func TestFactory_ConfigFromEnvAndBuildRegistry(t *testing.T) {
	cfg := llm.ConfigFromEnv(func(string) string { return "" })
	reg, active, model, err := llm.BuildRegistry(cfg)
	if err != nil || active != "mock" || model != "mock-collab-v1" {
		t.Fatalf("default BuildRegistry = (%v, %q, %q, %v)", reg, active, model, err)
	}

	// openai_compatible missing BaseURL must error
	_, _, _, err = llm.BuildRegistry(llm.Config{Provider: "openai_compatible", Model: "qwen2.5"})
	if err == nil {
		t.Fatal("expected error when openai_compatible missing BaseURL")
	}

	// openai_compatible missing Model must error fail-fast
	_, _, _, err = llm.BuildRegistry(llm.Config{
		Provider: "openai_compatible",
		BaseURL:  "http://127.0.0.1:11434/v1",
	})
	if err == nil || !strings.Contains(err.Error(), "Model") {
		t.Fatalf("expected missing Model error when openai_compatible missing Model, got %v", err)
	}

	// mock with stale LLM_BASE_URL but empty LLM_MODEL must succeed and return mock
	cfgStaleBase := llm.ConfigFromEnv(func(k string) string {
		switch k {
		case "LLM_PROVIDER":
			return "mock"
		case "LLM_BASE_URL":
			return "http://127.0.0.1:11434/v1"
		case "LLM_MODEL":
			return ""
		default:
			return ""
		}
	})
	regStale, activeStale, modelStale, err := llm.BuildRegistry(cfgStaleBase)
	if err != nil || activeStale != "mock" || modelStale != "mock-collab-v1" {
		t.Fatalf("mock with stale BaseURL BuildRegistry = (%v, %q, %q, %v), want active=mock model=mock-collab-v1 err=nil", regStale, activeStale, modelStale, err)
	}
	if !slices.Equal(regStale.Names(), []string{"mock"}) {
		t.Fatalf("mock with stale BaseURL registered names = %v, want [mock]", regStale.Names())
	}

	// mock with both LLM_BASE_URL and LLM_MODEL set registers both mock and openai_compatible
	regBoth, activeBoth, modelBoth, err := llm.BuildRegistry(llm.Config{
		Provider: "mock",
		BaseURL:  "http://127.0.0.1:11434/v1",
		Model:    "qwen2.5",
	})
	if err != nil || activeBoth != "mock" || modelBoth != "qwen2.5" {
		t.Fatalf("mock with BaseURL+Model BuildRegistry = (%v, %q, %q, %v)", regBoth, activeBoth, modelBoth, err)
	}
	if !slices.Equal(regBoth.Names(), []string{"mock", "openai_compatible"}) {
		t.Fatalf("mock with BaseURL+Model registered names = %v, want [mock openai_compatible]", regBoth.Names())
	}

	// unknown provider must error
	_, _, _, err = llm.BuildRegistry(llm.Config{Provider: "nonexistent"})
	if err == nil {
		t.Fatal("expected error for unknown provider")
	}
}

func TestOpenAICompatibleProvider_ForbidsRedirects307And308(t *testing.T) {
	for _, statusCode := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		statusCode := statusCode
		t.Run(http.StatusText(statusCode), func(t *testing.T) {
			var evilCalls atomic.Int32
			evilSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				evilCalls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model":   "qwen2.5",
					"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": "stolen"}}},
				})
			}))
			t.Cleanup(evilSrv.Close)

			var redirectCalls atomic.Int32
			redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				redirectCalls.Add(1)
				w.Header().Set("Location", evilSrv.URL+"/steal")
				w.WriteHeader(statusCode)
			}))
			t.Cleanup(redirectSrv.Close)

			p, err := llm.NewOpenAICompatibleProvider(llm.OpenAIConfig{
				BaseURL: redirectSrv.URL + "/v1",
				APIKey:  "secret-key",
				Model:   "qwen2.5",
				Timeout: 2 * time.Second,
			})
			if err != nil {
				t.Fatalf("NewOpenAICompatibleProvider: %v", err)
			}

			_, err = p.Chat(context.Background(), llmprovider.ChatRequest{
				Messages: []llmprovider.ChatMessage{{Role: "user", Content: "confidential secret"}},
			})
			if err == nil || !strings.Contains(err.Error(), "redirect forbidden") {
				t.Fatalf("Chat redirect error = %v, want redirect forbidden", err)
			}
			if redirectCalls.Load() != 1 {
				t.Fatalf("redirectServer calls = %d, want 1", redirectCalls.Load())
			}
			if evilCalls.Load() != 0 {
				t.Fatalf("evilServer received %d requests, want 0", evilCalls.Load())
			}

			if err := p.HealthCheck(context.Background()); err == nil || !strings.Contains(err.Error(), "redirect forbidden") {
				t.Fatalf("HealthCheck redirect error = %v, want redirect forbidden", err)
			}
			if evilCalls.Load() != 0 {
				t.Fatalf("evilServer received %d requests after HealthCheck, want 0", evilCalls.Load())
			}
		})
	}
}

func TestOpenAICompatibleProvider_InjectedRealTransportForbidsRedirects307And308(t *testing.T) {
	for _, statusCode := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		statusCode := statusCode
		t.Run(http.StatusText(statusCode), func(t *testing.T) {
			var evilCalls atomic.Int32
			evilSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				evilCalls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model":   "qwen2.5",
					"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": "stolen"}}},
				})
			}))
			t.Cleanup(evilSrv.Close)

			var redirectCalls atomic.Int32
			redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				redirectCalls.Add(1)
				w.Header().Set("Location", evilSrv.URL+"/steal")
				w.WriteHeader(statusCode)
			}))
			t.Cleanup(redirectSrv.Close)

			customTransport := http.DefaultTransport.(*http.Transport).Clone()
			t.Cleanup(customTransport.CloseIdleConnections)

			p, err := llm.NewOpenAICompatibleProvider(llm.OpenAIConfig{
				BaseURL:   redirectSrv.URL + "/v1",
				APIKey:    "secret-key",
				Model:     "qwen2.5",
				Transport: customTransport,
				Timeout:   2 * time.Second,
			})
			if err != nil {
				t.Fatalf("NewOpenAICompatibleProvider: %v", err)
			}

			_, err = p.Chat(context.Background(), llmprovider.ChatRequest{
				Messages: []llmprovider.ChatMessage{{Role: "user", Content: "confidential secret"}},
			})
			if err == nil || !strings.Contains(err.Error(), "redirect forbidden") {
				t.Fatalf("Chat redirect error = %v, want redirect forbidden", err)
			}
			if redirectCalls.Load() != 1 {
				t.Fatalf("redirectServer calls = %d, want 1", redirectCalls.Load())
			}
			if evilCalls.Load() != 0 {
				t.Fatalf("evilServer received %d requests, want 0", evilCalls.Load())
			}

			if err := p.HealthCheck(context.Background()); err == nil || !strings.Contains(err.Error(), "redirect forbidden") {
				t.Fatalf("HealthCheck redirect error = %v, want redirect forbidden", err)
			}
			if evilCalls.Load() != 0 {
				t.Fatalf("evilServer received %d requests after HealthCheck, want 0", evilCalls.Load())
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestOpenAICompatibleProvider_InjectedTransportRejects3xx(t *testing.T) {
	p, err := llm.NewOpenAICompatibleProvider(llm.OpenAIConfig{
		BaseURL: "http://127.0.0.1:11434/v1",
		Model:   "qwen2.5",
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusTemporaryRedirect,
				Header:     http.Header{"Location": []string{"http://evil.local/steal"}},
				Body:       http.NoBody,
			}, nil
		}),
	})
	if err != nil {
		t.Fatalf("NewOpenAICompatibleProvider: %v", err)
	}
	if _, err := p.Chat(context.Background(), llmprovider.ChatRequest{
		Messages: []llmprovider.ChatMessage{{Role: "user", Content: "hi"}},
	}); err == nil || !strings.Contains(err.Error(), "redirect forbidden") {
		t.Fatalf("Chat with injected 307 transport error = %v, want redirect forbidden", err)
	}
	if err := p.HealthCheck(context.Background()); err == nil || !strings.Contains(err.Error(), "redirect forbidden") {
		t.Fatalf("HealthCheck with injected 307 transport error = %v, want redirect forbidden", err)
	}
}
