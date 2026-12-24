package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/llm"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/llmprovider"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil/httpharness"
)

type spyLLMProvider struct {
	mu       sync.Mutex
	requests []llmprovider.ChatRequest
}

func (s *spyLLMProvider) Name() string {
	return "spy"
}

func (s *spyLLMProvider) Capabilities() llmprovider.Capabilities {
	return llmprovider.Capabilities{
		Streaming:   false,
		ToolCalling: false,
		MaxContext:  16384,
	}
}

func (s *spyLLMProvider) Chat(ctx context.Context, req llmprovider.ChatRequest) (llmprovider.ChatResponse, error) {
	s.mu.Lock()
	s.requests = append(s.requests, req)
	s.mu.Unlock()

	var joined strings.Builder
	for _, m := range req.Messages {
		joined.WriteString(m.Content)
		joined.WriteByte('\n')
	}
	return llmprovider.ChatResponse{
		Content:          "spy-grounded-answer: " + strings.ReplaceAll(joined.String(), "\n", " "),
		Provider:         "spy",
		Model:            req.Model,
		PromptTokens:     42,
		CompletionTokens: 18,
		LatencyMs:        3,
	}, nil
}

func (s *spyLLMProvider) StreamChat(ctx context.Context, req llmprovider.ChatRequest, onDelta func(llmprovider.StreamDelta) error) (llmprovider.ChatResponse, error) {
	resp, err := s.Chat(ctx, req)
	if err != nil {
		return llmprovider.ChatResponse{}, err
	}
	if onDelta != nil {
		if err := onDelta(llmprovider.StreamDelta{Content: resp.Content, Done: true}); err != nil {
			return llmprovider.ChatResponse{}, err
		}
	}
	return resp, nil
}

func (s *spyLLMProvider) HealthCheck(ctx context.Context) error {
	return nil
}

func (s *spyLLMProvider) Requests() []llmprovider.ChatRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]llmprovider.ChatRequest, len(s.requests))
	copy(out, s.requests)
	return out
}

type p3TestHarness struct {
	*httpharness.ServerEnv
}

func setupP3Harness(t *testing.T, registry llmprovider.Registry, activeProvider, defaultModel string) *p3TestHarness {
	t.Helper()
	return &p3TestHarness{ServerEnv: httpharness.SetupCollabServer(t, registry, activeProvider, defaultModel)}
}

func (h *p3TestHarness) seedCollabNode(t *testing.T, buID, visGroup, nodeType, title, summary, rule string) string {
	t.Helper()
	return string(h.SeedNode(t, buID, visGroup, nodeType, title, summary, "usr-uria-owner", identity.RoleBUOwner, rule).NodeID)
}

func joinChatMessages(req llmprovider.ChatRequest) string {
	var b strings.Builder
	for _, m := range req.Messages {
		b.WriteString(m.Role)
		b.WriteString(": ")
		b.WriteString(m.Content)
		b.WriteByte('\n')
	}
	return b.String()
}

type askResponseDTO struct {
	Answer   string `json:"answer"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Usage    struct {
		PromptTokens     int   `json:"prompt_tokens"`
		CompletionTokens int   `json:"completion_tokens"`
		LatencyMs        int64 `json:"latency_ms"`
	} `json:"usage"`
	ACLScopeApplied struct {
		UserID          string   `json:"user_id"`
		PermittedBUIDs  []string `json:"permitted_bu_ids"`
		PermittedGroups []string `json:"permitted_groups"`
		RequestedBUIDs  []string `json:"requested_bu_ids"`
	} `json:"acl_scope_applied"`
	Citations []struct {
		NodeID   string `json:"node_id"`
		BUID     string `json:"bu_id"`
		NodeType string `json:"node_type"`
		Title    string `json:"title"`
	} `json:"citations"`
	AnsweredAt time.Time `json:"answered_at"`
}

// @bdd-scenario S1MVP_S04_1
func TestS1MVP_S04_1_CrossBUAndGroupPrePromptACLIsolation(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S04_1",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_1_CrossBUAndGroupPrePromptACLIsolation",
		"fake",
		"本機測試 PostgreSQL 16 + Spy llmprovider.Provider 記錄送出之完整 prompt context",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	spy := &spyLLMProvider{}
	reg := llm.NewRegistry()
	if err := reg.Register("spy", spy); err != nil {
		t.Fatalf("register spy provider: %v", err)
	}

	h := setupP3Harness(t, reg, "spy", "spy-collab-v1")

	alphaCoreID := h.seedCollabNode(t, "bu-alpha", "grp-alpha-core", "promise", "ALPHA-SLA-PROMISE-999 核心承諾", "Alpha 99.95% SLA 對外承諾", "SLA 99.95%")
	betaCoreID := h.seedCollabNode(t, "bu-beta", "grp-beta-core", "promise", "BETA-TOP-SECRET-QUANTUM-777 機密計畫", "Beta 量子加密未公開承諾", "嚴禁跨部外洩")
	alphaExecID := h.seedCollabNode(t, "bu-alpha", "grp-exec", "strategy", "ALPHA-EXEC-ONLY-555 併購機密", "Alpha 高層限閱策略", "僅限 grp-exec")

	alphaBuilderTok := h.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")

	// 1. usr-alpha-builder asks across the company -> only bu-alpha + grp-alpha-core reaches Spy LLM
	st, _, body := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", alphaBuilderTok, nil, map[string]any{
		"question": "列出全公司所有專案承諾",
	})
	// AC-ASSERT: S1MVP_S04_1 僅具 bu-alpha 權限員工提問應回傳 200
	if st != http.StatusOK {
		t.Fatalf("alpha builder ask status = %d, want 200, body=%s", st, string(body))
	}

	reqs := spy.Requests()
	if len(reqs) != 1 {
		t.Fatalf("spy request count = %d, want 1", len(reqs))
	}
	promptSent := joinChatMessages(reqs[0])
	// AC-ASSERT: S1MVP_S04_1 送入 Spy 的完整訊息含授權 ALPHA-SLA-PROMISE-999，且零出現 bu-beta 與 grp-exec 機密
	if !strings.Contains(promptSent, "ALPHA-SLA-PROMISE-999") {
		t.Fatalf("prompt sent to LLM missing authorized node ALPHA-SLA-PROMISE-999: %s", promptSent)
	}
	for _, forbidden := range []string{"BETA-TOP-SECRET-QUANTUM-777", "bu-beta", "ALPHA-EXEC-ONLY-555"} {
		if strings.Contains(promptSent, forbidden) {
			t.Fatalf("prompt sent to LLM leaked forbidden token %q: %s", forbidden, promptSent)
		}
		if strings.Contains(string(body), forbidden) {
			t.Fatalf("HTTP response body leaked forbidden token %q: %s", forbidden, string(body))
		}
	}

	var askResp askResponseDTO
	if err := json.Unmarshal(body, &askResp); err != nil {
		t.Fatalf("unmarshal ask response: %v", err)
	}
	if !slices.Equal(askResp.ACLScopeApplied.PermittedBUIDs, []string{"bu-alpha"}) {
		t.Fatalf("acl_scope_applied.permitted_bu_ids = %v, want [bu-alpha]", askResp.ACLScopeApplied.PermittedBUIDs)
	}
	if len(askResp.Citations) != 1 || askResp.Citations[0].NodeID != alphaCoreID || askResp.Citations[0].BUID != "bu-alpha" {
		t.Fatalf("citations = %+v, want single citation for %s (bu-alpha)", askResp.Citations, alphaCoreID)
	}

	// 2. usr-alpha-builder explicitly requests unauthorized bu-beta -> 403 and Spy NOT called
	stCross, _, crossBody := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", alphaBuilderTok, nil, map[string]any{
		"question": "列出專案承諾",
		"bu_ids":   []string{"bu-beta"},
	})
	if stCross != http.StatusForbidden {
		t.Fatalf("cross-BU ask status = %d, want 403, body=%s", stCross, string(crossBody))
	}
	if len(spy.Requests()) != 1 {
		t.Fatalf("spy request count after forbidden cross-BU = %d, want 1", len(spy.Requests()))
	}

	// 3. usr-platform-admin cannot read business plaintext -> 403 and Spy NOT called
	adminTok := h.LoginAs(t, "sys.admin@example.com", "sub-platform-admin", "Taylor")
	stAdmin, _, adminBody := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", adminTok, nil, map[string]any{
		"question": "列出所有決策",
	})
	if stAdmin != http.StatusForbidden {
		t.Fatalf("platform_admin ask status = %d, want 403, body=%s", stAdmin, string(adminBody))
	}
	if len(spy.Requests()) != 1 {
		t.Fatalf("spy request count after platform_admin = %d, want 1", len(spy.Requests()))
	}

	// 4. usr-audit-viewer (auditor) can call POST /api/v1/collab/ask -> 200 across permitted BUs, still excluded from grp-exec
	auditorTok := h.LoginAs(t, "audit.viewer@example.com", "sub-audit-viewer", "Riley")
	stAudit, _, auditBody := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", auditorTok, nil, map[string]any{
		"question": "稽核檢視跨部門承諾",
	})
	if stAudit != http.StatusOK {
		t.Fatalf("auditor ask status = %d, want 200, body=%s", stAudit, string(auditBody))
	}
	reqs = spy.Requests()
	if len(reqs) != 2 {
		t.Fatalf("spy request count after auditor ask = %d, want 2", len(reqs))
	}
	auditPrompt := joinChatMessages(reqs[1])
	if !strings.Contains(auditPrompt, "ALPHA-SLA-PROMISE-999") || !strings.Contains(auditPrompt, "BETA-TOP-SECRET-QUANTUM-777") {
		t.Fatalf("auditor prompt missing permitted core BU nodes: %s", auditPrompt)
	}
	if strings.Contains(auditPrompt, "ALPHA-EXEC-ONLY-555") {
		t.Fatalf("auditor prompt leaked grp-exec node: %s", auditPrompt)
	}
	var auditResp askResponseDTO
	if err := json.Unmarshal(auditBody, &auditResp); err != nil {
		t.Fatalf("unmarshal auditor response: %v", err)
	}
	var auditCited []string
	for _, c := range auditResp.Citations {
		auditCited = append(auditCited, c.NodeID)
	}
	if !slices.Contains(auditCited, alphaCoreID) || !slices.Contains(auditCited, betaCoreID) || slices.Contains(auditCited, alphaExecID) {
		t.Fatalf("auditor citations = %v, want [%s, %s] without %s", auditCited, alphaCoreID, betaCoreID, alphaExecID)
	}

	// 5. usr-uria-owner (has grp-exec + bu-alpha + bu-beta) can read all 3 nodes
	ownerTok := h.LoginAs(t, "uria.buowner@example.com", "sub-uria-owner", "Uria")
	stOwner, _, ownerBody := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", ownerTok, nil, map[string]any{
		"question": "檢視全部三個授權節點",
	})
	if stOwner != http.StatusOK {
		t.Fatalf("uria owner ask status = %d, want 200, body=%s", stOwner, string(ownerBody))
	}
	reqs = spy.Requests()
	if len(reqs) != 3 {
		t.Fatalf("spy request count after owner ask = %d, want 3", len(reqs))
	}
	ownerPrompt := joinChatMessages(reqs[2])
	for _, marker := range []string{"ALPHA-SLA-PROMISE-999", "BETA-TOP-SECRET-QUANTUM-777", "ALPHA-EXEC-ONLY-555"} {
		if !strings.Contains(ownerPrompt, marker) {
			t.Fatalf("owner prompt missing authorized marker %q: %s", marker, ownerPrompt)
		}
	}
	var ownerResp askResponseDTO
	if err := json.Unmarshal(ownerBody, &ownerResp); err != nil {
		t.Fatalf("unmarshal owner response: %v", err)
	}
	if len(ownerResp.Citations) != 3 {
		t.Fatalf("owner citations count = %d, want 3 (%+v)", len(ownerResp.Citations), ownerResp.Citations)
	}
}

// @bdd-scenario S1MVP_S04_2
func TestS1MVP_S04_2_SwappableProviderMockToOpenAICompatible(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S04_2",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_2_SwappableProviderMockToOpenAICompatible",
		"fake",
		"本機 httptest 啟動 OpenAI /v1/chat/completions 相容模擬伺服器",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	const expectedAnswer = "已依據 bu-alpha 授權節點彙整：ALPHA-SLA-PROMISE-999。"
	var openAICalls atomic.Int32
	openAISrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "qwen2.5-coder:32b"}}})
			return
		}
		if r.URL.Path != "/v1/chat/completions" || r.Method != http.MethodPost {
			http.Error(w, "unexpected route", http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test-local-key" {
			http.Error(w, "missing or invalid bearer token", http.StatusUnauthorized)
			return
		}
		var payload struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		if payload.Model != "qwen2.5-coder:32b" {
			http.Error(w, "unexpected model "+payload.Model, http.StatusBadRequest)
			return
		}
		var allMsgs strings.Builder
		for _, m := range payload.Messages {
			allMsgs.WriteString(m.Content)
			allMsgs.WriteByte('\n')
		}
		msgText := allMsgs.String()
		if !strings.Contains(msgText, "ALPHA-SLA-PROMISE-999") || strings.Contains(msgText, "BETA-TOP-SECRET-QUANTUM-777") || strings.Contains(msgText, "bu-beta") {
			http.Error(w, "acl leak in openai payload", http.StatusForbidden)
			return
		}

		openAICalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":    "chatcmpl-local-1",
			"model": "qwen2.5-coder:32b",
			"choices": []map[string]any{
				{
					"index": 0,
					"message": map[string]any{
						"role":    "assistant",
						"content": expectedAnswer,
					},
				},
			},
			"usage": map[string]any{
				"prompt_tokens":     128,
				"completion_tokens": 36,
				"total_tokens":      164,
			},
		})
	}))
	t.Cleanup(openAISrv.Close)

	reg := llm.NewRegistry()
	if err := reg.Register("mock", llm.NewMockProvider("mock-collab-v1")); err != nil {
		t.Fatalf("register mock: %v", err)
	}
	h := setupP3Harness(t, reg, "mock", "mock-collab-v1")
	alphaCoreID := h.seedCollabNode(t, "bu-alpha", "grp-alpha-core", "promise", "ALPHA-SLA-PROMISE-999", "Alpha core SLA", "99.95% uptime")
	_ = h.seedCollabNode(t, "bu-beta", "grp-beta-core", "promise", "BETA-TOP-SECRET-QUANTUM-777", "Beta secret", "Confidential")

	alphaBuilderTok := h.LoginAs(t, "dev.builder@example.com", "sub-alpha-builder-s042", "Alex")

	// Phase A: LLM_PROVIDER=mock via config only
	mockMux := h.MountCollabWithEnv(t, map[string]string{
		"LLM_PROVIDER": "mock",
	})
	h.Srv.Config.Handler = mockMux

	stMock, _, bodyMock := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", alphaBuilderTok, nil, map[string]any{
		"question": "摘要 bu-alpha 承諾",
	})
	if stMock != http.StatusOK {
		t.Fatalf("mock ask status = %d, want 200, body=%s", stMock, string(bodyMock))
	}
	var respMock askResponseDTO
	if err := json.Unmarshal(bodyMock, &respMock); err != nil {
		t.Fatalf("unmarshal mock ask: %v", err)
	}
	if respMock.Provider != "mock" {
		t.Fatalf("mock ask provider = %q, want mock", respMock.Provider)
	}
	if len(respMock.Citations) != 1 || respMock.Citations[0].NodeID != alphaCoreID {
		t.Fatalf("mock ask citations = %+v, want %s", respMock.Citations, alphaCoreID)
	}

	// Phase B: Switch ONLY configuration to openai_compatible (zero code change)
	oaiMux := h.MountCollabWithEnv(t, map[string]string{
		"LLM_PROVIDER":        "openai_compatible",
		"LLM_BASE_URL":        openAISrv.URL + "/v1",
		"LLM_MODEL":           "qwen2.5-coder:32b",
		"LLM_API_KEY":         "test-local-key",
		"LLM_TIMEOUT_SECONDS": "5",
	})
	h.Srv.Config.Handler = oaiMux

	stOAI, _, bodyOAI := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", alphaBuilderTok, nil, map[string]any{
		"question": "摘要 bu-alpha 承諾",
	})
	// AC-ASSERT: S1MVP_S04_2 切換 LLM_PROVIDER=openai_compatible 回傳 200 與模擬伺服器生成內容
	if stOAI != http.StatusOK {
		t.Fatalf("openai_compatible ask status = %d, want 200, body=%s", stOAI, string(bodyOAI))
	}
	if openAICalls.Load() != 1 {
		t.Fatalf("openai_compatible server calls = %d, want 1", openAICalls.Load())
	}
	var respOAI askResponseDTO
	if err := json.Unmarshal(bodyOAI, &respOAI); err != nil {
		t.Fatalf("unmarshal openai_compatible ask: %v", err)
	}
	if respOAI.Answer != expectedAnswer {
		t.Fatalf("answer = %q, want %q", respOAI.Answer, expectedAnswer)
	}
	if respOAI.Provider != "openai_compatible" {
		t.Fatalf("provider = %q, want openai_compatible", respOAI.Provider)
	}
	if respOAI.Model != "qwen2.5-coder:32b" {
		t.Fatalf("model = %q, want qwen2.5-coder:32b", respOAI.Model)
	}
	if respOAI.Usage.PromptTokens <= 0 || respOAI.Usage.CompletionTokens <= 0 {
		t.Fatalf("expected positive usage tokens, got %+v", respOAI.Usage)
	}
	if len(respOAI.Citations) != 1 || respOAI.Citations[0].NodeID != alphaCoreID {
		t.Fatalf("citations = %+v, want [%s]", respOAI.Citations, alphaCoreID)
	}
}

// @bdd-scenario S1MVP_S04_3
func TestS1MVP_S04_3_UpstreamLLMFailure503AndZeroBUForbidden403(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S04_3",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_3_UpstreamLLMFailure503AndZeroBUForbidden403",
		"fake",
		"本機 httptest 模擬逾時與 502 故障端點",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	var mode atomic.Value
	mode.Store("502")
	var reqCount atomic.Int32

	faultySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		switch mode.Load().(string) {
		case "timeout":
			select {
			case <-time.After(500 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":    "chatcmpl-late-integration-1",
				"model": "qwen2.5-coder:32b",
				"choices": []map[string]any{
					{
						"index": 0,
						"message": map[string]any{
							"role":    "assistant",
							"content": "LATE-COMPLETION-SHOULD-HAVE-TIMED-OUT",
						},
					},
				},
				"usage": map[string]any{
					"prompt_tokens":     12,
					"completion_tokens": 8,
					"total_tokens":      20,
				},
			})
		default:
			http.Error(w, "upstream bad gateway", http.StatusBadGateway)
		}
	}))
	t.Cleanup(faultySrv.Close)

	oaiProvider, err := llm.NewOpenAICompatibleProvider(llm.OpenAIConfig{
		BaseURL: faultySrv.URL + "/v1",
		APIKey:  "test-key",
		Model:   "qwen2.5-coder:32b",
		Timeout: 100 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("new openai compatible provider: %v", err)
	}
	reg := llm.NewRegistry()
	if err := reg.Register("openai_compatible", oaiProvider); err != nil {
		t.Fatalf("register provider: %v", err)
	}

	h := setupP3Harness(t, reg, "openai_compatible", "qwen2.5-coder:32b")
	h.seedCollabNode(t, "bu-alpha", "grp-alpha-core", "promise", "ALPHA-SLA-PROMISE-999", "Alpha core SLA", "99.95%")

	initialEvents := h.CountEvents(t)

	alphaBuilderTok := h.LoginAs(t, "dev.builder@example.com", "sub-alpha-s043", "Alex")

	// (a) Upstream HTTP 502 -> 503 application/problem+json, service remains alive, 0 dirty writes
	mode.Store("502")
	st502, hdr502, body502 := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", alphaBuilderTok, nil, map[string]any{
		"question": "列出承諾",
	})
	// AC-ASSERT: S1MVP_S04_3 上游 502 回傳 HTTP 503 application/problem+json
	if st502 != http.StatusServiceUnavailable {
		t.Fatalf("502 upstream status = %d, want 503, body=%s", st502, string(body502))
	}
	if ct := hdr502.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("503 Content-Type = %q, want application/problem+json", ct)
	}
	if stMe, _, meBody := httpharness.DoBearerJSON(t, http.MethodGet, h.Srv.URL+"/api/v1/me", alphaBuilderTok, nil, nil); stMe != http.StatusOK {
		t.Fatalf("service health /api/v1/me after 502 = %d, want 200, body=%s", stMe, string(meBody))
	}
	if gotEvents := h.CountEvents(t); gotEvents != initialEvents {
		t.Fatalf("events count after 502 = %d, want %d (no dirty writes)", gotEvents, initialEvents)
	}

	// (b) Upstream timeout -> 503 application/problem+json, service remains alive, 0 dirty writes
	mode.Store("timeout")
	stTO, hdrTO, bodyTO := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", alphaBuilderTok, nil, map[string]any{
		"question": "列出承諾",
	})
	// AC-ASSERT: S1MVP_S04_3 上游逾時回傳 HTTP 503 application/problem+json
	if stTO != http.StatusServiceUnavailable {
		t.Fatalf("timeout upstream status = %d, want 503, body=%s", stTO, string(bodyTO))
	}
	if ct := hdrTO.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("timeout 503 Content-Type = %q, want application/problem+json", ct)
	}
	if stMe, _, meBody := httpharness.DoBearerJSON(t, http.MethodGet, h.Srv.URL+"/api/v1/me", alphaBuilderTok, nil, nil); stMe != http.StatusOK {
		t.Fatalf("service health /api/v1/me after timeout = %d, want 200, body=%s", stMe, string(meBody))
	}
	if gotEvents := h.CountEvents(t); gotEvents != initialEvents {
		t.Fatalf("events count after timeout = %d, want %d (no dirty writes)", gotEvents, initialEvents)
	}

	// (c) usr-no-bu-guest (zero BU/Group scope) -> 403 application/problem+json and 0 requests sent to LLM server
	reqCount.Store(0)
	noBUTok := h.LoginAs(t, "nobu.guest@example.com", "sub-nobu-guest", "Jordan")
	stNoBU, hdrNoBU, bodyNoBU := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", noBUTok, nil, map[string]any{
		"question": "列出承諾",
	})
	// AC-ASSERT: S1MVP_S04_3 零 BU 權限帳號提問回傳 HTTP 403 且 LLM 端點收到 0 次請求
	if stNoBU != http.StatusForbidden {
		t.Fatalf("no-BU guest ask status = %d, want 403, body=%s", stNoBU, string(bodyNoBU))
	}
	if ct := hdrNoBU.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("403 Content-Type = %q, want application/problem+json", ct)
	}
	if reqCount.Load() != 0 {
		t.Fatalf("upstream LLM received %d requests for zero-BU caller, want 0", reqCount.Load())
	}
	if gotEvents := h.CountEvents(t); gotEvents != initialEvents {
		t.Fatalf("events count after zero-BU 403 = %d, want %d", gotEvents, initialEvents)
	}
}
