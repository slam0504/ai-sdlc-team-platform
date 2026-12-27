package planai_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/planai"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	portsplanai "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planai"
)

func TestOpenAICompatibleConsultant_DomainPackPayloadContract(t *testing.T) {
	type capturedUserPrompt struct {
		PlanID         string `json:"plan_id"`
		BUID           string `json:"bu_id"`
		Title          string `json:"title"`
		Goal           string `json:"goal"`
		DomainPack     string `json:"domain_pack"`
		DomainGuidance string `json:"domain_guidance"`
		Layer          string `json:"layer"`
	}

	capturePayload := func(t *testing.T, dp plan.DomainPack) (capturedUserPrompt, string) {
		t.Helper()
		var rawUserPrompt string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var reqBody struct {
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
				t.Fatalf("decode request body: %v", err)
			}
			if len(reqBody.Messages) < 2 {
				t.Fatalf("expected system and user messages, got %d", len(reqBody.Messages))
			}
			rawUserPrompt = reqBody.Messages[1].Content

			content, _ := json.Marshal(map[string]any{
				"questions": []map[string]any{
					{
						"id":          "q-contract-1",
						"layer":       "business",
						"prompt":      "Contract mode?",
						"options":     []map[string]any{{"id": "turnkey_epc", "label": "EPC"}},
						"target_role": "seller",
						"required":    true,
					},
				},
				"node_drafts": []map[string]any{
					{
						"id":          "draft-contract-1",
						"title":       "Delivery Goal",
						"node_type":   "goal",
						"summary":     "Canonical node type preserved",
						"why_context": "Contract test",
						"operation":   "upsert",
					},
				},
			})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "qwen2.5-contract",
				"choices": []map[string]any{
					{"message": map[string]any{"role": "assistant", "content": string(content)}},
				},
			})
		}))
		defer srv.Close()

		c, err := planai.NewOpenAICompatibleConsultant(planai.OpenAIConfig{
			BaseURL: srv.URL,
			APIKey:  "contract-key",
			Model:   "qwen2.5-contract",
			Timeout: 2 * time.Second,
		})
		if err != nil {
			t.Fatalf("NewOpenAICompatibleConsultant: %v", err)
		}

		_, err = c.Generate(context.Background(), portsplanai.GenerateRequest{
			PlanID:     "plan-contract-1",
			BUID:       "bu-alpha",
			Title:      "信義商辦統包工程",
			Goal:       "建照與連續壁工期控管",
			DomainPack: dp,
			Layer:      plan.LayerBusiness,
		})
		if err != nil {
			t.Fatalf("Generate(%q): %v", dp, err)
		}

		var parsed capturedUserPrompt
		if err := json.Unmarshal([]byte(rawUserPrompt), &parsed); err != nil {
			t.Fatalf("unmarshal user prompt JSON: %v; raw=%s", err, rawUserPrompt)
		}
		return parsed, rawUserPrompt
	}

	t.Run("construction_epc_includes_domain_pack_and_guidance", func(t *testing.T) {
		parsed, raw := capturePayload(t, plan.DomainPackConstructionEPC)
		if parsed.DomainPack != string(plan.DomainPackConstructionEPC) {
			t.Fatalf("domain_pack = %q, want %q", parsed.DomainPack, plan.DomainPackConstructionEPC)
		}
		for _, wantSub := range []string{
			"Construction / EPC",
			"營造",
			"NodeType",
			"BIM",
			"連續壁",
		} {
			if !strings.Contains(parsed.DomainGuidance, wantSub) {
				t.Fatalf("construction domain_guidance missing %q; got: %s", wantSub, raw)
			}
		}
	})

	t.Run("software_saas_and_empty_normalize_to_software_saas_without_construction_guidance", func(t *testing.T) {
		for _, dp := range []plan.DomainPack{plan.DomainPackSoftwareSaaS, ""} {
			parsed, raw := capturePayload(t, dp)
			if parsed.DomainPack != string(plan.DomainPackSoftwareSaaS) {
				t.Fatalf("dp=%q normalized domain_pack = %q, want %q", dp, parsed.DomainPack, plan.DomainPackSoftwareSaaS)
			}
			if parsed.DomainGuidance != "" || strings.Contains(raw, "domain_guidance") {
				t.Fatalf("software_saas payload should omit construction domain_guidance, got: %s", raw)
			}
		}
	})

	t.Run("invalid_domain_pack_rejected_fail_closed", func(t *testing.T) {
		called := false
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		c, err := planai.NewOpenAICompatibleConsultant(planai.OpenAIConfig{
			BaseURL: srv.URL,
			Model:   "qwen2.5-contract",
			Timeout: time.Second,
		})
		if err != nil {
			t.Fatalf("NewOpenAICompatibleConsultant: %v", err)
		}
		if _, err := c.Generate(context.Background(), portsplanai.GenerateRequest{
			PlanID:     "plan-bad-dp",
			BUID:       "bu-alpha",
			Title:      "Bad Pack",
			DomainPack: plan.DomainPack("healthcare_custom"),
			Layer:      plan.LayerBusiness,
		}); err == nil {
			t.Fatal("expected fail-closed error for invalid domain_pack, got nil")
		}
		if called {
			t.Fatal("upstream LLM server must not be called when domain_pack is invalid")
		}
	})
}
