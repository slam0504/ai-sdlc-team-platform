package planai_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/planai"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	portsplanai "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planai"
)

func TestMockConsultant_DeterministicThreeTierOutput(t *testing.T) {
	c := planai.NewMockConsultant("")
	ctx := context.Background()

	var allQuestions []plan.Question
	layers := []plan.Layer{plan.LayerBusiness, plan.LayerProduct, plan.LayerTechnical}
	for _, layer := range layers {
		res1, err := c.Generate(ctx, portsplanai.GenerateRequest{
			PlanID:            "plan-mock-1",
			BUID:              "bu-alpha",
			Title:             "SLA Upgrade",
			Goal:              "Raise enterprise uptime SLA",
			Layer:             layer,
			ExistingQuestions: allQuestions,
			ApprovedContext: []collab.KnowledgeChunk{
				{NodeID: "node-alpha-1", BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core", Title: "Alpha Core"},
			},
		})
		if err != nil {
			t.Fatalf("MockConsultant.Generate(%s): %v", layer, err)
		}
		res2, err := c.Generate(ctx, portsplanai.GenerateRequest{
			PlanID:            "plan-mock-1",
			BUID:              "bu-alpha",
			Title:             "SLA Upgrade",
			Goal:              "Raise enterprise uptime SLA",
			Layer:             layer,
			ExistingQuestions: allQuestions,
			ApprovedContext: []collab.KnowledgeChunk{
				{NodeID: "node-alpha-1", BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core", Title: "Alpha Core"},
			},
		})
		if err != nil {
			t.Fatalf("MockConsultant.Generate second call(%s): %v", layer, err)
		}
		if len(res1.Questions) == 0 || len(res1.NodeDrafts) == 0 {
			t.Fatalf("layer %s returned empty questions=%d or drafts=%d", layer, len(res1.Questions), len(res1.NodeDrafts))
		}
		if len(res1.Questions) != len(res2.Questions) || res1.Questions[0].ID != res2.Questions[0].ID {
			t.Fatalf("layer %s output not deterministic", layer)
		}

		hasMultiSelect := false
		hasAllowOther := false
		hasTargetRole := false
		for _, q := range res1.Questions {
			if q.Layer != layer {
				t.Fatalf("question %s has layer %s, want %s", q.ID, q.Layer, layer)
			}
			if q.AllowMultiSelect {
				hasMultiSelect = true
			}
			if q.AllowOther {
				hasAllowOther = true
			}
			if q.TargetRole != "" {
				hasTargetRole = true
			}
		}
		if !hasMultiSelect || !hasAllowOther || !hasTargetRole {
			t.Fatalf("layer %s missing multi-select(%v), allow_other(%v), or target_role(%v)", layer, hasMultiSelect, hasAllowOther, hasTargetRole)
		}

		hasLowRisk := false
		hasHighRisk := false
		hasEdge := false
		for _, d := range res1.NodeDrafts {
			if err := plan.ValidateNodeDraft(d); err != nil {
				t.Fatalf("layer %s draft %s invalid: %v", layer, d.ID, err)
			}
			if decision.ComputeRiskTier(d.NodeType, d.ActivePayingCustomers) == decision.RiskLow {
				hasLowRisk = true
			} else {
				hasHighRisk = true
			}
			if len(d.ImpactEdges) > 0 {
				hasEdge = true
			}
		}
		if !hasLowRisk || !hasHighRisk || !hasEdge {
			t.Fatalf("layer %s drafts missing low(%v), high(%v), or impact_edges(%v)", layer, hasLowRisk, hasHighRisk, hasEdge)
		}
		allQuestions = append(allQuestions, res1.Questions...)
	}
}

func TestOpenAICompatibleConsultant_SuccessAndFailClosed(t *testing.T) {
	t.Run("success_serializes_full_interview_context", func(t *testing.T) {
		var gotAuth string
		var gotPath string
		var gotUserPrompt string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			gotPath = r.URL.Path
			var reqBody struct {
				Messages []struct {
					Role    string `json:"role"`
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			if len(reqBody.Messages) > 1 {
				gotUserPrompt = reqBody.Messages[1].Content
			}
			content, _ := json.Marshal(map[string]any{
				"questions": []map[string]any{
					{
						"id":                 "q-oai-1",
						"layer":              "product",
						"prompt":             "Which rollout channel applies?",
						"options":            []map[string]any{{"id": "canary", "label": "Canary"}},
						"allow_multi_select": true,
						"allow_other":        true,
						"target_role":        "bu_owner",
						"required":           true,
					},
				},
				"node_drafts": []map[string]any{
					{
						"id":                      "draft-oai-1",
						"title":                   "Enterprise SLA Promise",
						"node_type":               "promise",
						"summary":                 "99.95% uptime SLA",
						"why_context":             "Q1 customer commitment",
						"operation":               "upsert",
						"active_paying_customers": 8,
						"impact_edges":            []map[string]any{{"target_node_id": "node-goal-1", "edge_type": "supports"}},
					},
				},
			})
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "qwen2.5-test",
				"choices": []map[string]any{
					{"message": map[string]any{"role": "assistant", "content": string(content)}},
				},
			})
		}))
		defer srv.Close()

		c, err := planai.NewOpenAICompatibleConsultant(planai.OpenAIConfig{
			BaseURL: srv.URL,
			APIKey:  "secret-key",
			Model:   "qwen2.5-test",
			Timeout: 2 * time.Second,
		})
		if err != nil {
			t.Fatalf("NewOpenAICompatibleConsultant: %v", err)
		}
		res, err := c.Generate(context.Background(), portsplanai.GenerateRequest{
			PlanID:           "plan-1",
			BUID:             "bu-alpha",
			Title:            "SLA",
			Goal:             "Raise enterprise SLA",
			Layer:            plan.LayerProduct,
			SourceFeedbackID: "fb-99",
			ExistingQuestions: []plan.Question{{
				ID: "q-biz-1", Layer: plan.LayerBusiness, Prompt: "Target segment?",
				Options: []plan.Option{{ID: "ent", Label: "Enterprise"}}, AllowOther: true, Required: true, Status: plan.QuestionAnswered,
			}},
			ExistingAnswers: []plan.Answer{{
				QuestionID: "q-biz-1", SelectedOptions: []string{"ent"}, OtherText: "Top-5 strategic accounts",
				AnsweredBy: "usr-seller", AnsweredRole: "seller", AnsweredAt: time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC),
			}},
			ExistingDrafts: []plan.NodeDraft{{
				ID: "draft-prev-1", Title: "Prior Draft", NodeType: decision.NodeGoal,
				Summary: "Prior summary", Operation: plan.OperationUpsert,
			}},
			ApprovedContext: []collab.KnowledgeChunk{{
				NodeID: "node-alpha-core", BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core",
				NodeType: "promise", LifecycleState: "active", Title: "Approved Core SLA",
				Summary: "Authorized SLA baseline", Rules: []string{"R1: 99.9% minimum"},
			}},
		})
		if err != nil {
			t.Fatalf("Generate success failed: %v", err)
		}
		if gotAuth != "Bearer secret-key" || gotPath != "/chat/completions" {
			t.Fatalf("unexpected request auth=%q path=%q", gotAuth, gotPath)
		}
		for _, expected := range []string{
			`"source_feedback_id":"fb-99"`,
			`"q-biz-1"`,
			`"selected_options":["ent"]`,
			`"other_text":"Top-5 strategic accounts"`,
			`"draft-prev-1"`,
			`"Authorized SLA baseline"`,
			`"R1: 99.9% minimum"`,
		} {
			if !strings.Contains(gotUserPrompt, expected) {
				t.Fatalf("user prompt missing %s; got: %s", expected, gotUserPrompt)
			}
		}
		if len(res.Questions) != 1 || len(res.NodeDrafts) != 1 || res.NodeDrafts[0].NodeType != decision.NodePromise {
			t.Fatalf("unexpected result: %+v", res)
		}
	})

	t.Run("finalize_only_allows_empty_questions_and_requires_drafts", func(t *testing.T) {
		var gotUserPrompt string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var reqBody struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			if len(reqBody.Messages) > 1 {
				gotUserPrompt = reqBody.Messages[1].Content
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"model": "qwen2.5-test",
				"choices": []map[string]any{{
					"message": map[string]any{
						"content": `{"questions":[],"node_drafts":[{"id":"draft-final-1","title":"Final Tech Spec","node_type":"spec","summary":"Finalized contract","operation":"upsert"}]}`,
					},
				}},
			})
		}))
		defer srv.Close()

		c, err := planai.NewOpenAICompatibleConsultant(planai.OpenAIConfig{BaseURL: srv.URL, Model: "qwen2.5-test", Timeout: time.Second})
		if err != nil {
			t.Fatalf("NewOpenAICompatibleConsultant: %v", err)
		}
		res, err := c.Generate(context.Background(), portsplanai.GenerateRequest{
			PlanID: "plan-fin", BUID: "bu-alpha", Title: "Finalize", Layer: plan.LayerTechnical, FinalizeOnly: true,
		})
		if err != nil {
			t.Fatalf("FinalizeOnly Generate failed: %v", err)
		}
		if !strings.Contains(gotUserPrompt, `"finalize_only":true`) {
			t.Fatalf("expected finalize_only:true in user prompt, got: %s", gotUserPrompt)
		}
		if len(res.Questions) != 0 || len(res.NodeDrafts) != 1 || res.NodeDrafts[0].ID != "draft-final-1" {
			t.Fatalf("unexpected finalize result: %+v", res)
		}

		// FinalizeOnly with 0 drafts (and no ExistingDrafts) must fail closed even when questions are returned.
		srvNoDraft := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{
					"message": map[string]any{
						"content": `{"questions":[{"id":"q-extra","layer":"technical","prompt":"Extra?","options":[{"id":"a","label":"A"}]}],"node_drafts":[]}`,
					},
				}},
			})
		}))
		defer srvNoDraft.Close()
		cNoDraft, err := planai.NewOpenAICompatibleConsultant(planai.OpenAIConfig{BaseURL: srvNoDraft.URL, Model: "qwen2.5-test", Timeout: time.Second})
		if err != nil {
			t.Fatalf("NewOpenAICompatibleConsultant no-draft: %v", err)
		}
		if _, err := cNoDraft.Generate(context.Background(), portsplanai.GenerateRequest{
			PlanID: "plan-fin-empty", BUID: "bu-alpha", Title: "Finalize Empty", Layer: plan.LayerTechnical, FinalizeOnly: true,
		}); err == nil || !strings.Contains(err.Error(), "at least one node_draft") {
			t.Fatalf("FinalizeOnly with 0 drafts err = %v, want error containing 'at least one node_draft'", err)
		}
	})

	failCases := []struct {
		name          string
		timeout       time.Duration
		wantErrSubstr string
		handler       http.HandlerFunc
	}{
		{
			name:    "timeout",
			timeout: 40 * time.Millisecond,
			handler: func(w http.ResponseWriter, r *http.Request) {
				time.Sleep(150 * time.Millisecond)
				_, _ = w.Write([]byte(`{}`))
			},
		},
		{
			name:    "http 500",
			timeout: time.Second,
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
			},
		},
		{
			name:    "http 429",
			timeout: time.Second,
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusTooManyRequests)
			},
		},
		{
			name:    "http 302 redirect forbidden",
			timeout: time.Second,
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://127.0.0.1:1/evil", http.StatusFound)
			},
		},
		{
			name:    "bad outer json",
			timeout: time.Second,
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`not-json`))
			},
		},
		{
			name:    "bad inner json",
			timeout: time.Second,
			handler: func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{"message": map[string]any{"content": "{broken"}}},
				})
			},
		},
		{
			name:          "invalid node_type semantic",
			timeout:       time.Second,
			wantErrSubstr: "invalid node_type",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{
						"message": map[string]any{
							"content": `{"questions":[{"id":"q-valid-biz","layer":"business","prompt":"Valid biz question","options":[{"id":"a","label":"A"}]}],"node_drafts":[{"id":"d1","title":"Bad","node_type":"arbitrary_magic","summary":"bad","operation":"upsert"}]}`,
						},
					}},
				})
			},
		},
		{
			name:    "invalid question structure",
			timeout: time.Second,
			handler: func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{
						"message": map[string]any{
							"content": `{"questions":[{"id":"q1","layer":"business","prompt":"No choices","options":[],"allow_other":false,"target_role":"auditor"}],"node_drafts":[]}`,
						},
					}},
				})
			},
		},
		{
			name:          "zero questions with valid draft rejected",
			timeout:       time.Second,
			wantErrSubstr: "at least one question for layer",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{
						"message": map[string]any{
							"content": `{"questions":[],"node_drafts":[{"id":"d1","title":"Valid Draft","node_type":"goal","summary":"Valid summary","operation":"upsert"}]}`,
						},
					}},
				})
			},
		},
		{
			name:          "wrong layer question only rejected",
			timeout:       time.Second,
			wantErrSubstr: "at least one question for layer",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"choices": []map[string]any{{
						"message": map[string]any{
							"content": `{"questions":[{"id":"q-wrong","layer":"technical","prompt":"Wrong tier","options":[{"id":"a","label":"A"}]}],"node_drafts":[{"id":"d1","title":"Valid Draft","node_type":"goal","summary":"Valid summary","operation":"upsert"}]}`,
						},
					}},
				})
			},
		},
	}

	for _, tc := range failCases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.handler)
			defer srv.Close()

			c, err := planai.NewOpenAICompatibleConsultant(planai.OpenAIConfig{
				BaseURL: srv.URL,
				Model:   "qwen2.5-test",
				Timeout: tc.timeout,
			})
			if err != nil {
				t.Fatalf("NewOpenAICompatibleConsultant: %v", err)
			}
			_, err = c.Generate(context.Background(), portsplanai.GenerateRequest{
				PlanID: "plan-fail",
				BUID:   "bu-alpha",
				Title:  "Fail Test",
				Layer:  plan.LayerBusiness,
			})
			if err == nil {
				t.Fatalf("expected Fail-Closed error for %s, got nil", tc.name)
			}
			if tc.wantErrSubstr != "" && !strings.Contains(err.Error(), tc.wantErrSubstr) {
				t.Fatalf("case %s error = %q, want substring %q", tc.name, err.Error(), tc.wantErrSubstr)
			}
		})
	}
}

func TestBuildRegistry_DualModeValidation(t *testing.T) {
	if _, _, err := planai.BuildRegistry(planai.Config{Provider: "openai_compatible", Model: "m"}); err == nil {
		t.Fatal("expected error when openai_compatible missing BaseURL")
	}
	if _, _, err := planai.BuildRegistry(planai.Config{Provider: "openai_compatible", BaseURL: "http://127.0.0.1:8080/v1"}); err == nil {
		t.Fatal("expected error when openai_compatible missing Model")
	}
	reg, active, err := planai.BuildRegistry(planai.Config{
		Provider: "mock",
		BaseURL:  "http://127.0.0.1:8080/v1",
		Model:    "test-model",
	})
	if err != nil {
		t.Fatalf("BuildRegistry: %v", err)
	}
	if active != "mock" || !slices.Equal(reg.Names(), []string{"mock", "openai_compatible"}) {
		t.Fatalf("unexpected registry state active=%q names=%v", active, reg.Names())
	}
	if !strings.Contains(reg.Names()[0], "mock") {
		t.Fatalf("unexpected names: %v", reg.Names())
	}
}
