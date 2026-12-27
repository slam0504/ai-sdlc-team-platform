package planai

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

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planai"
)

const (
	defaultOpenAITimeout   = 30 * time.Second
	maxOpenAIResponseBytes = 4 << 20
)

// OpenAIConfig configures the OpenAI-compatible HTTP Plan Consultant adapter.
type OpenAIConfig struct {
	BaseURL   string
	APIKey    string
	Model     string
	Transport http.RoundTripper
	Timeout   time.Duration
}

// OpenAICompatibleConsultant calls <baseURL>/chat/completions and strictly validates JSON & domain semantics Fail-Closed.
type OpenAICompatibleConsultant struct {
	baseURL string
	apiKey  string
	model   string
	client  httpclient.Client
}

// NewOpenAICompatibleConsultant constructs a fail-closed OpenAICompatibleConsultant.
func NewOpenAICompatibleConsultant(cfg OpenAIConfig) (*OpenAICompatibleConsultant, error) {
	baseURL, parsedURL, err := normalizeBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return nil, errors.New("planai: Model is required for openai_compatible consultant")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultOpenAITimeout
	}
	baseTransport := cfg.Transport
	if baseTransport == nil {
		baseTransport = http.DefaultTransport
	}
	cli, err := httpclientstd.New(
		httpclientstd.WithTimeout(timeout),
		httpclientstd.WithTransport(&noRedirectRoundTripper{
			allowedScheme: parsedURL.Scheme,
			allowedHost:   parsedURL.Host,
			base:          baseTransport,
		}),
	)
	if err != nil {
		return nil, fmt.Errorf("planai: create http client: %w", err)
	}
	return &OpenAICompatibleConsultant{
		baseURL: baseURL,
		apiKey:  strings.TrimSpace(cfg.APIKey),
		model:   model,
		client:  cli,
	}, nil
}

func (c *OpenAICompatibleConsultant) Generate(ctx context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
	if !req.Layer.IsValid() {
		return planai.GenerateResult{}, fmt.Errorf("planai: invalid interview layer %q", req.Layer)
	}
	domainPack, err := plan.ParseDomainPack(string(req.DomainPack))
	if err != nil {
		return planai.GenerateResult{}, fmt.Errorf("planai: %w", err)
	}
	req.DomainPack = domainPack

	payload := openAIChatRequest{
		Model: c.model,
		Messages: []openAIMessage{
			{Role: "system", Content: buildConsultantSystemPrompt()},
			{Role: "user", Content: buildConsultantUserPrompt(req)},
		},
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return planai.GenerateResult{}, fmt.Errorf("planai: marshal chat request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(rawBody))
	if err != nil {
		return planai.GenerateResult{}, fmt.Errorf("planai: build chat request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return planai.GenerateResult{}, fmt.Errorf("planai: upstream request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOpenAIResponseBytes))
	if err != nil {
		return planai.GenerateResult{}, fmt.Errorf("planai: read upstream response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return planai.GenerateResult{}, fmt.Errorf("planai: upstream returned HTTP %d", resp.StatusCode)
	}

	var outer openAIChatResponse
	if err := json.Unmarshal(body, &outer); err != nil {
		return planai.GenerateResult{}, fmt.Errorf("planai: decode upstream envelope json: %w", err)
	}
	if len(outer.Choices) == 0 || strings.TrimSpace(outer.Choices[0].Message.Content) == "" {
		return planai.GenerateResult{}, errors.New("planai: upstream returned empty completion choices")
	}

	questions, drafts, err := parseAndValidateContent(outer.Choices[0].Message.Content, req)
	if err != nil {
		return planai.GenerateResult{}, err
	}

	modelName := strings.TrimSpace(outer.Model)
	if modelName == "" {
		modelName = c.model
	}
	return planai.GenerateResult{
		Questions:  questions,
		NodeDrafts: drafts,
		Provider:   "openai_compatible",
		Model:      modelName,
	}, nil
}

func parseAndValidateContent(rawContent string, req planai.GenerateRequest) ([]plan.Question, []plan.NodeDraft, error) {
	var parsed aiGeneratePayload
	if err := json.Unmarshal([]byte(strings.TrimSpace(rawContent)), &parsed); err != nil {
		return nil, nil, fmt.Errorf("planai: decode consultant output json: %w", err)
	}
	if len(parsed.Questions) == 0 && len(parsed.NodeDrafts) == 0 {
		return nil, nil, errors.New("planai: consultant output must contain at least one question or node_draft")
	}

	seenQ := make(map[string]struct{}, len(req.ExistingQuestions)+len(parsed.Questions))
	for _, eq := range req.ExistingQuestions {
		seenQ[eq.ID] = struct{}{}
	}
	questions := make([]plan.Question, 0, len(parsed.Questions))
	hasTargetLayerQuestion := false
	for _, rawQ := range parsed.Questions {
		q, err := validateAIQuestion(rawQ, req.Layer)
		if err != nil {
			return nil, nil, err
		}
		if _, dup := seenQ[q.ID]; dup {
			return nil, nil, fmt.Errorf("planai: duplicate question id %q", q.ID)
		}
		seenQ[q.ID] = struct{}{}
		if q.Layer == req.Layer {
			hasTargetLayerQuestion = true
		}
		questions = append(questions, q)
	}
	if !req.FinalizeOnly && !hasTargetLayerQuestion {
		return nil, nil, fmt.Errorf("planai: consultant output must contain at least one question for layer %q", req.Layer)
	}

	seenDrafts := make(map[string]struct{}, len(parsed.NodeDrafts))
	drafts := make([]plan.NodeDraft, 0, len(parsed.NodeDrafts))
	for i, rawD := range parsed.NodeDrafts {
		d, err := validateAINodeDraft(rawD, req.PlanID, i)
		if err != nil {
			return nil, nil, err
		}
		if _, dup := seenDrafts[d.ID]; dup {
			return nil, nil, fmt.Errorf("planai: duplicate node_draft id %q", d.ID)
		}
		seenDrafts[d.ID] = struct{}{}
		drafts = append(drafts, d)
	}
	if req.FinalizeOnly && len(drafts)+len(req.ExistingDrafts) == 0 {
		return nil, nil, errors.New("planai: finalize output must contain at least one node_draft")
	}
	return questions, drafts, nil
}

func validateAIQuestion(raw aiQuestionPayload, minLayer plan.Layer) (plan.Question, error) {
	id := strings.TrimSpace(raw.ID)
	if id == "" {
		return plan.Question{}, errors.New("planai: question id is required")
	}
	layerStr := strings.TrimSpace(raw.Layer)
	if layerStr == "" {
		layerStr = string(minLayer)
	}
	layer, err := plan.ParseLayer(layerStr)
	if err != nil {
		return plan.Question{}, fmt.Errorf("planai: invalid question layer: %w", err)
	}
	if layer.Order() < minLayer.Order() {
		return plan.Question{}, fmt.Errorf("planai: question %q layer %q precedes current layer %q", id, layer, minLayer)
	}
	prompt := strings.TrimSpace(raw.Prompt)
	if prompt == "" {
		return plan.Question{}, fmt.Errorf("planai: question %q prompt is required", id)
	}
	targetRole := strings.TrimSpace(raw.TargetRole)
	if targetRole != "" {
		role, err := identity.ParseRole(targetRole)
		if err != nil {
			return plan.Question{}, fmt.Errorf("planai: question %q invalid target_role: %w", id, err)
		}
		if !role.CanApproveBusinessGate() {
			return plan.Question{}, fmt.Errorf("planai: question %q target_role %q cannot participate in business interview", id, role)
		}
		targetRole = string(role)
	}

	opts := make([]plan.Option, 0, len(raw.Options))
	seenOpts := make(map[string]struct{}, len(raw.Options))
	for _, o := range raw.Options {
		oid := strings.TrimSpace(o.ID)
		label := strings.TrimSpace(o.Label)
		if oid == "" || label == "" {
			return plan.Question{}, fmt.Errorf("planai: question %q option id and label are required", id)
		}
		if _, dup := seenOpts[oid]; dup {
			return plan.Question{}, fmt.Errorf("planai: question %q duplicate option id %q", id, oid)
		}
		seenOpts[oid] = struct{}{}
		opts = append(opts, plan.Option{
			ID:          oid,
			Label:       label,
			Description: strings.TrimSpace(o.Description),
		})
	}
	if len(opts) == 0 && !raw.AllowOther {
		return plan.Question{}, fmt.Errorf("planai: question %q must provide options or allow_other", id)
	}

	return plan.Question{
		ID:               id,
		Layer:            layer,
		Prompt:           prompt,
		Options:          opts,
		AllowMultiSelect: raw.AllowMultiSelect,
		AllowOther:       raw.AllowOther,
		TargetRole:       targetRole,
		Required:         raw.Required,
		Status:           plan.QuestionPending,
	}, nil
}

func validateAINodeDraft(raw aiNodeDraftPayload, planID string, idx int) (plan.NodeDraft, error) {
	opStr := strings.TrimSpace(raw.Operation)
	if opStr == "" {
		opStr = string(plan.OperationUpsert)
	}
	op, err := plan.ParseDraftOperation(opStr)
	if err != nil {
		return plan.NodeDraft{}, fmt.Errorf("planai: node_draft[%d] invalid operation: %w", idx, err)
	}
	nodeType, err := decision.ParseNodeType(raw.NodeType)
	if err != nil {
		return plan.NodeDraft{}, fmt.Errorf("planai: node_draft[%d] invalid node_type: %w", idx, err)
	}

	edges := make([]plan.DraftEdge, 0, len(raw.ImpactEdges))
	for _, e := range raw.ImpactEdges {
		edgeType, err := decision.ParseEdgeType(e.EdgeType)
		if err != nil {
			return plan.NodeDraft{}, fmt.Errorf("planai: node_draft[%d] invalid edge_type: %w", idx, err)
		}
		edges = append(edges, plan.DraftEdge{
			TargetNodeID: strings.TrimSpace(e.TargetNodeID),
			EdgeType:     edgeType,
		})
	}

	id := strings.TrimSpace(raw.ID)
	if id == "" {
		prefix := strings.TrimSpace(planID)
		if prefix == "" {
			prefix = "plan"
		}
		id = fmt.Sprintf("%s-draft-%d", prefix, idx+1)
	}

	draft := plan.NodeDraft{
		ID:                    id,
		Title:                 strings.TrimSpace(raw.Title),
		NodeType:              nodeType,
		Summary:               strings.TrimSpace(raw.Summary),
		WhyContext:            strings.TrimSpace(raw.WhyContext),
		Operation:             op,
		TargetNodeID:          strings.TrimSpace(raw.TargetNodeID),
		TargetVersion:         raw.TargetVersion,
		ActivePayingCustomers: raw.ActivePayingCustomers,
		ImpactEdges:           edges,
	}
	if err := plan.ValidateNodeDraft(draft); err != nil {
		return plan.NodeDraft{}, fmt.Errorf("planai: node_draft[%d] semantic validation failed: %w", idx, err)
	}
	for _, e := range draft.ImpactEdges {
		if e.TargetNodeID == draft.ID {
			return plan.NodeDraft{}, fmt.Errorf("planai: node_draft[%d] impact edge self-loop on draft id %q", idx, draft.ID)
		}
	}
	return draft, nil
}

func buildConsultantSystemPrompt() string {
	return "You are a strict SDLC planning consultant. Respond with valid JSON only (no markdown fences) matching {\"questions\":[...],\"node_drafts\":[...]}."
}

func buildConsultantUserPrompt(req planai.GenerateRequest) string {
	questions := make([]aiPromptQuestion, 0, len(req.ExistingQuestions))
	for _, q := range req.ExistingQuestions {
		opts := make([]aiOptionPayload, 0, len(q.Options))
		for _, o := range q.Options {
			opts = append(opts, aiOptionPayload{ID: o.ID, Label: o.Label, Description: o.Description})
		}
		questions = append(questions, aiPromptQuestion{
			ID: q.ID, Layer: string(q.Layer), Prompt: q.Prompt, Options: opts,
			AllowMultiSelect: q.AllowMultiSelect, AllowOther: q.AllowOther,
			TargetRole: q.TargetRole, Required: q.Required, Status: string(q.Status),
		})
	}
	answers := make([]aiPromptAnswer, 0, len(req.ExistingAnswers))
	for _, a := range req.ExistingAnswers {
		sel := a.SelectedOptions
		if sel == nil {
			sel = []string{}
		}
		answers = append(answers, aiPromptAnswer{
			QuestionID: a.QuestionID, SelectedOptions: sel, OtherText: a.OtherText,
			AnsweredBy: a.AnsweredBy, AnsweredRole: a.AnsweredRole, AnsweredAt: a.AnsweredAt.UTC().Format(time.RFC3339),
		})
	}
	drafts := make([]aiNodeDraftPayload, 0, len(req.ExistingDrafts))
	for _, d := range req.ExistingDrafts {
		edges := make([]aiDraftEdgePayload, 0, len(d.ImpactEdges))
		for _, e := range d.ImpactEdges {
			edges = append(edges, aiDraftEdgePayload{TargetNodeID: e.TargetNodeID, EdgeType: string(e.EdgeType)})
		}
		drafts = append(drafts, aiNodeDraftPayload{
			ID: d.ID, Title: d.Title, NodeType: string(d.NodeType), Summary: d.Summary,
			WhyContext: d.WhyContext, Operation: string(d.Operation), TargetNodeID: d.TargetNodeID,
			TargetVersion: d.TargetVersion, ActivePayingCustomers: d.ActivePayingCustomers, ImpactEdges: edges,
		})
	}
	chunks := make([]aiPromptContextChunk, 0, len(req.ApprovedContext))
	for _, ch := range req.ApprovedContext {
		chunks = append(chunks, aiPromptContextChunk{
			NodeID: ch.NodeID, BUID: ch.BUID, VisibilityGroup: ch.VisibilityGroup,
			NodeType: ch.NodeType, LifecycleState: ch.LifecycleState, Title: ch.Title,
			Summary: ch.Summary, Rules: nonNilPromptStrings(ch.Rules), CornerCases: nonNilPromptStrings(ch.CornerCases),
		})
	}

	domainPack, err := plan.ParseDomainPack(string(req.DomainPack))
	if err != nil {
		domainPack = plan.DomainPackSoftwareSaaS
	}
	var domainGuidance string
	if domainPack == plan.DomainPackConstructionEPC {
		domainGuidance = "Construction / EPC domain pack (營造工程統包): generate three-tier interview questions tailored to construction/EPC delivery across business (統包 EPC / 公共工程標案 / 聯合承攬、合約總價與 12% 毛利紅線控管), product (建照審查與連續壁開挖、主體鋼構與機電管線、綠建築標章與使照驗收、分包計價與工地抽驗), and technical (BIM 3D 結構機電碰撞檢討、耐震結構計算與監測、變更設計 VO 與分包界面) layers. Map all node_drafts strictly to the existing 17 canonical NodeTypes (e.g., goal, promise, mechanism, spec) without inventing new node types."
	}

	b, _ := json.Marshal(struct {
		PlanID            string                 `json:"plan_id"`
		BUID              string                 `json:"bu_id"`
		Title             string                 `json:"title"`
		Goal              string                 `json:"goal"`
		DomainPack        string                 `json:"domain_pack"`
		DomainGuidance    string                 `json:"domain_guidance,omitempty"`
		Layer             string                 `json:"layer"`
		FinalizeOnly      bool                   `json:"finalize_only,omitempty"`
		SourceFeedbackID  string                 `json:"source_feedback_id,omitempty"`
		ExistingQuestions []aiPromptQuestion     `json:"existing_questions"`
		ExistingAnswers   []aiPromptAnswer       `json:"existing_answers"`
		ExistingDrafts    []aiNodeDraftPayload   `json:"existing_drafts"`
		ApprovedContext   []aiPromptContextChunk `json:"approved_context"`
	}{
		PlanID: req.PlanID, BUID: req.BUID, Title: req.Title, Goal: req.Goal,
		DomainPack: string(domainPack), DomainGuidance: domainGuidance,
		Layer: string(req.Layer), FinalizeOnly: req.FinalizeOnly, SourceFeedbackID: req.SourceFeedbackID,
		ExistingQuestions: questions, ExistingAnswers: answers, ExistingDrafts: drafts, ApprovedContext: chunks,
	})
	return string(b)
}

func nonNilPromptStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	return in
}

func normalizeBaseURL(raw string) (string, *url.URL, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", nil, errors.New("planai: BaseURL is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", nil, fmt.Errorf("planai: invalid BaseURL %q: must be http or https URL", raw)
	}
	return trimmed, u, nil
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
		return nil, errors.New("planai: upstream host mismatch")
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
		return nil, fmt.Errorf("planai: upstream redirect forbidden: status %d", resp.StatusCode)
	}
	return resp, nil
}

type openAIMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type openAIChatRequest struct {
	Model    string          `json:"model"`
	Messages []openAIMessage `json:"messages"`
}

type openAIChatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message openAIMessage `json:"message"`
	} `json:"choices"`
}

type aiGeneratePayload struct {
	Questions  []aiQuestionPayload  `json:"questions"`
	NodeDrafts []aiNodeDraftPayload `json:"node_drafts"`
}

type aiOptionPayload struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type aiQuestionPayload struct {
	ID               string            `json:"id"`
	Layer            string            `json:"layer"`
	Prompt           string            `json:"prompt"`
	Options          []aiOptionPayload `json:"options"`
	AllowMultiSelect bool              `json:"allow_multi_select"`
	AllowOther       bool              `json:"allow_other"`
	TargetRole       string            `json:"target_role"`
	Required         bool              `json:"required"`
}

type aiDraftEdgePayload struct {
	TargetNodeID string `json:"target_node_id"`
	EdgeType     string `json:"edge_type"`
}

type aiNodeDraftPayload struct {
	ID                    string               `json:"id"`
	Title                 string               `json:"title"`
	NodeType              string               `json:"node_type"`
	Summary               string               `json:"summary"`
	WhyContext            string               `json:"why_context"`
	Operation             string               `json:"operation"`
	TargetNodeID          string               `json:"target_node_id"`
	TargetVersion         int                  `json:"target_version"`
	ActivePayingCustomers int                  `json:"active_paying_customers"`
	ImpactEdges           []aiDraftEdgePayload `json:"impact_edges"`
}

type aiPromptQuestion struct {
	ID               string            `json:"id"`
	Layer            string            `json:"layer"`
	Prompt           string            `json:"prompt"`
	Options          []aiOptionPayload `json:"options"`
	AllowMultiSelect bool              `json:"allow_multi_select"`
	AllowOther       bool              `json:"allow_other"`
	TargetRole       string            `json:"target_role"`
	Required         bool              `json:"required"`
	Status           string            `json:"status"`
}

type aiPromptAnswer struct {
	QuestionID      string   `json:"question_id"`
	SelectedOptions []string `json:"selected_options"`
	OtherText       string   `json:"other_text"`
	AnsweredBy      string   `json:"answered_by"`
	AnsweredRole    string   `json:"answered_role"`
	AnsweredAt      string   `json:"answered_at"`
}

type aiPromptContextChunk struct {
	NodeID          string   `json:"node_id"`
	BUID            string   `json:"bu_id"`
	VisibilityGroup string   `json:"visibility_group"`
	NodeType        string   `json:"node_type"`
	LifecycleState  string   `json:"lifecycle_state"`
	Title           string   `json:"title"`
	Summary         string   `json:"summary"`
	Rules           []string `json:"rules"`
	CornerCases     []string `json:"corner_cases"`
}

var _ planai.Consultant = (*OpenAICompatibleConsultant)(nil)
