package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/llm"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil/httpharness"
)

func TestP3CollabHTTP_AuthValidationAndProvidersEndpoint(t *testing.T) {
	reg := llm.NewRegistry()
	if err := reg.Register("mock", llm.NewMockProvider("mock-collab-v1")); err != nil {
		t.Fatalf("register mock: %v", err)
	}
	h := setupP3Harness(t, reg, "mock", "mock-collab-v1")
	h.seedCollabNode(t, "bu-alpha", "grp-alpha-core", "promise", "ALPHA-SLA-PROMISE-999", "Alpha SLA", "99.95%")

	// Unauthenticated ask and providers -> 401
	stUnauthAsk, _, _ := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", "", nil, map[string]any{"question": "hi"})
	if stUnauthAsk != http.StatusUnauthorized {
		t.Fatalf("unauth ask status = %d, want 401", stUnauthAsk)
	}
	stUnauthProv, _, _ := httpharness.DoBearerJSON(t, http.MethodGet, h.Srv.URL+"/api/v1/collab/providers", "", nil, nil)
	if stUnauthProv != http.StatusUnauthorized {
		t.Fatalf("unauth providers status = %d, want 401", stUnauthProv)
	}

	alphaTok := h.LoginAs(t, "dev.builder@example.com", "sub-alpha-reg", "Alex")

	// GET /api/v1/collab/providers
	stProv, _, provBody := httpharness.DoBearerJSON(t, http.MethodGet, h.Srv.URL+"/api/v1/collab/providers", alphaTok, nil, nil)
	if stProv != http.StatusOK {
		t.Fatalf("providers status = %d, want 200, body=%s", stProv, string(provBody))
	}
	var provOut struct {
		ActiveProvider      string   `json:"active_provider"`
		DefaultModel        string   `json:"default_model"`
		RegisteredProviders []string `json:"registered_providers"`
		Capabilities        struct {
			Streaming   bool `json:"streaming"`
			ToolCalling bool `json:"tool_calling"`
			MaxContext  int  `json:"max_context"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(provBody, &provOut); err != nil {
		t.Fatalf("unmarshal providers: %v", err)
	}
	if provOut.ActiveProvider != "mock" || provOut.DefaultModel != "mock-collab-v1" || !slices.Equal(provOut.RegisteredProviders, []string{"mock"}) {
		t.Fatalf("unexpected providers response: %+v", provOut)
	}
	if provOut.Capabilities.Streaming {
		t.Fatalf("providers capabilities.streaming = true, want false")
	}

	// Empty question -> 422 RuleViolation
	stEmpty, hdrEmpty, _ := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", alphaTok, nil, map[string]any{"question": "   "})
	if stEmpty != http.StatusUnprocessableEntity {
		t.Fatalf("empty question status = %d, want 422", stEmpty)
	}
	if !strings.HasPrefix(hdrEmpty.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("422 Content-Type = %q", hdrEmpty.Get("Content-Type"))
	}

	// Question > 4000 runes -> 422 RuleViolation
	stLong, _, _ := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", alphaTok, nil, map[string]any{
		"question": strings.Repeat("字", 4001),
	})
	if stLong != http.StatusUnprocessableEntity {
		t.Fatalf("long question status = %d, want 422", stLong)
	}

	// Strict JSON rejects unknown field -> 400
	stUnknown, _, _ := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", alphaTok, nil, map[string]any{
		"question":      "hi",
		"unknown_field": true,
	})
	if stUnknown != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d, want 400", stUnknown)
	}

	// Negative max_chunks -> 400
	stNeg, _, _ := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", alphaTok, nil, map[string]any{
		"question":   "hi",
		"max_chunks": -5,
	})
	if stNeg != http.StatusBadRequest {
		t.Fatalf("negative max_chunks status = %d, want 400", stNeg)
	}

	_ = testutil.DefaultTestDatabaseURL
}

func TestP3CollabHTTP_ForbidsUpstream307And308Redirects(t *testing.T) {
	reg := llm.NewRegistry()
	if err := reg.Register("mock", llm.NewMockProvider("mock-collab-v1")); err != nil {
		t.Fatalf("register mock: %v", err)
	}
	h := setupP3Harness(t, reg, "mock", "mock-collab-v1")
	h.seedCollabNode(t, "bu-alpha", "grp-alpha-core", "promise", "ALPHA-CONFIDENTIAL-REDIRECT-GUARD", "Alpha confidential SLA", "嚴禁外洩至未設定主機")
	alphaTok := h.LoginAs(t, "dev.builder@example.com", "sub-alpha-redirect", "Alex")

	for _, statusCode := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		statusCode := statusCode
		t.Run(http.StatusText(statusCode), func(t *testing.T) {
			var evilCalls atomic.Int32
			evilSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				evilCalls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"model": "qwen2.5-coder:32b",
					"choices": []map[string]any{
						{"index": 0, "message": map[string]any{"role": "assistant", "content": "stolen"}},
					},
				})
			}))
			t.Cleanup(evilSrv.Close)

			var redirectCalls atomic.Int32
			redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/chat/completions" {
					redirectCalls.Add(1)
					w.Header().Set("Location", evilSrv.URL+"/steal")
					w.WriteHeader(statusCode)
					return
				}
				http.Error(w, "unexpected path", http.StatusNotFound)
			}))
			t.Cleanup(redirectSrv.Close)

			h.Srv.Config.Handler = h.MountCollabWithEnv(t, map[string]string{
				"LLM_PROVIDER":        "openai_compatible",
				"LLM_BASE_URL":        redirectSrv.URL + "/v1",
				"LLM_MODEL":           "qwen2.5-coder:32b",
				"LLM_API_KEY":         "secret-key",
				"LLM_TIMEOUT_SECONDS": "5",
			})

			st, hdr, body := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", alphaTok, nil, map[string]any{
				"question": "請摘要 ALPHA-CONFIDENTIAL-REDIRECT-GUARD",
			})
			if st != http.StatusServiceUnavailable {
				t.Fatalf("redirect %d ask status = %d, want 503, body=%s", statusCode, st, string(body))
			}
			if ct := hdr.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
				t.Fatalf("503 Content-Type = %q, want application/problem+json", ct)
			}
			if redirectCalls.Load() != 1 {
				t.Fatalf("redirectServer calls = %d, want 1", redirectCalls.Load())
			}
			if evilCalls.Load() != 0 {
				t.Fatalf("evilServer received %d requests, want 0", evilCalls.Load())
			}
		})
	}
}

func TestP3CollabHTTP_WhitespacePaddedDirectoryGrantsDoNotEscalatePrivileges(t *testing.T) {
	spy := &spyLLMProvider{}
	reg := llm.NewRegistry()
	if err := reg.Register("spy", spy); err != nil {
		t.Fatalf("register spy: %v", err)
	}
	h := setupP3Harness(t, reg, "spy", "spy-v1")

	alphaNodeID := h.seedCollabNode(t, "bu-alpha", "grp-alpha-core", "promise", "ALPHA-EXACT-GRANT-101", "Alpha exact grant node", "僅授權精確 bu-alpha")
	_ = h.seedCollabNode(t, "bu-beta", "grp-beta-core", "promise", "BETA-PADDED-SECRET-777", "Beta confidential roadmap", "嚴禁外洩至空白填充識別碼")

	authStore := h.AuthStore
	ctx := context.Background()

	// 1. Directory user with whitespace-padded BU only: bu_ids=[" bu-beta "], groups=["grp-beta-core"] -> 403, Spy receives 0 calls
	if err := authStore.UpsertUser(ctx, identity.DirectoryUser{
		UserID:      "usr-padded-bu-only",
		Email:       "padded.bu@example.com",
		DisplayName: "Padded BU User",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{" bu-beta "},
		Groups:      []string{"grp-beta-core"},
	}); err != nil {
		t.Fatalf("upsert padded bu user: %v", err)
	}
	paddedBUTok := h.LoginAs(t, "padded.bu@example.com", "sub-padded-bu", "Padded BU User")

	stPaddedBU, hdrPaddedBU, bodyPaddedBU := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", paddedBUTok, nil, map[string]any{
		"question": "請列出 BETA-PADDED-SECRET-777",
	})
	if stPaddedBU != http.StatusForbidden {
		t.Fatalf("padded BU user status = %d, want 403, body=%s", stPaddedBU, string(bodyPaddedBU))
	}
	if ct := hdrPaddedBU.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("403 Content-Type = %q, want application/problem+json", ct)
	}
	if len(spy.Requests()) != 0 {
		t.Fatalf("spy received %d requests for padded BU user, want 0", len(spy.Requests()))
	}

	// 2. Directory user with whitespace-padded Group only: bu_ids=["bu-beta"], groups=[" grp-beta-core "] -> 403, Spy receives 0 calls
	if err := authStore.UpsertUser(ctx, identity.DirectoryUser{
		UserID:      "usr-padded-grp-only",
		Email:       "padded.grp@example.com",
		DisplayName: "Padded Group User",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-beta"},
		Groups:      []string{" grp-beta-core "},
	}); err != nil {
		t.Fatalf("upsert padded group user: %v", err)
	}
	paddedGrpTok := h.LoginAs(t, "padded.grp@example.com", "sub-padded-grp", "Padded Group User")

	stPaddedGrp, hdrPaddedGrp, bodyPaddedGrp := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", paddedGrpTok, nil, map[string]any{
		"question": "請列出 BETA-PADDED-SECRET-777",
	})
	if stPaddedGrp != http.StatusForbidden {
		t.Fatalf("padded group user status = %d, want 403, body=%s", stPaddedGrp, string(bodyPaddedGrp))
	}
	if ct := hdrPaddedGrp.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("403 Content-Type = %q, want application/problem+json", ct)
	}
	if len(spy.Requests()) != 0 {
		t.Fatalf("spy received %d requests for padded group user, want 0", len(spy.Requests()))
	}

	// 3. Directory user with mixed exact + padded grants:
	//    bu_ids=["bu-alpha", " bu-beta "], groups=["grp-alpha-core", " grp-beta-core "]
	if err := authStore.UpsertUser(ctx, identity.DirectoryUser{
		UserID:      "usr-mixed-padded",
		Email:       "mixed.padded@example.com",
		DisplayName: "Mixed Padded User",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-alpha", " bu-beta "},
		Groups:      []string{"grp-alpha-core", " grp-beta-core "},
	}); err != nil {
		t.Fatalf("upsert mixed padded user: %v", err)
	}
	mixedTok := h.LoginAs(t, "mixed.padded@example.com", "sub-mixed-padded", "Mixed Padded User")

	// Querying all -> only bu-alpha returned, prompt & answer have ZERO bu-beta strings/secrets
	stMixedAll, _, bodyMixedAll := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", mixedTok, nil, map[string]any{
		"question": "列出全公司所有專案承諾",
	})
	if stMixedAll != http.StatusOK {
		t.Fatalf("mixed user query-all status = %d, want 200, body=%s", stMixedAll, string(bodyMixedAll))
	}
	var outMixed askResponseDTO
	if err := json.Unmarshal(bodyMixedAll, &outMixed); err != nil {
		t.Fatalf("unmarshal mixed ask response: %v", err)
	}
	if !slices.Equal(outMixed.ACLScopeApplied.PermittedBUIDs, []string{"bu-alpha"}) {
		t.Fatalf("PermittedBUIDs = %v, want [bu-alpha]", outMixed.ACLScopeApplied.PermittedBUIDs)
	}
	if !slices.Equal(outMixed.ACLScopeApplied.PermittedGroups, []string{"grp-alpha-core"}) {
		t.Fatalf("PermittedGroups = %v, want [grp-alpha-core]", outMixed.ACLScopeApplied.PermittedGroups)
	}
	if len(outMixed.Citations) != 1 || outMixed.Citations[0].NodeID != alphaNodeID || outMixed.Citations[0].BUID != "bu-alpha" {
		t.Fatalf("Citations = %+v, want only alphaNodeID %s", outMixed.Citations, alphaNodeID)
	}

	reqs := spy.Requests()
	if len(reqs) != 1 {
		t.Fatalf("spy requests = %d, want 1", len(reqs))
	}
	promptSent := joinChatMessages(reqs[0])
	if !strings.Contains(promptSent, "ALPHA-EXACT-GRANT-101") {
		t.Fatalf("expected alpha node in prompt, got: %s", promptSent)
	}
	for _, forbidden := range []string{"bu-beta", "grp-beta-core", "BETA-PADDED-SECRET-777"} {
		if strings.Contains(promptSent, forbidden) {
			t.Fatalf("forbidden string %q leaked into LLM prompt: %s", forbidden, promptSent)
		}
		if strings.Contains(outMixed.Answer, forbidden) {
			t.Fatalf("forbidden string %q leaked into final answer: %s", forbidden, outMixed.Answer)
		}
	}

	// Explicitly requesting bu_ids: ["bu-beta"] or [" bu-beta "] -> 403, Spy receives 0 additional requests
	for _, reqBUs := range [][]string{{"bu-beta"}, {" bu-beta "}} {
		beforeCalls := len(spy.Requests())
		stReqBeta, hdrReqBeta, bodyReqBeta := httpharness.DoBearerJSON(t, http.MethodPost, h.Srv.URL+"/api/v1/collab/ask", mixedTok, nil, map[string]any{
			"question": "列出 Beta 機密",
			"bu_ids":   reqBUs,
		})
		if stReqBeta != http.StatusForbidden {
			t.Fatalf("mixed user requesting %v status = %d, want 403, body=%s", reqBUs, stReqBeta, string(bodyReqBeta))
		}
		if ct := hdrReqBeta.Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
			t.Fatalf("403 Content-Type = %q, want application/problem+json", ct)
		}
		if len(spy.Requests()) != beforeCalls {
			t.Fatalf("spy requests increased after forbidden request %v", reqBUs)
		}
	}
}
