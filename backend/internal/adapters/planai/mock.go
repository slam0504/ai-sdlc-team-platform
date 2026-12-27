package planai

import (
	"context"
	"fmt"
	"strings"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planai"
)

const defaultMockModel = "mock-plan-consultant-v1"

// MockConsultant provides deterministic offline three-tier Plan interview questions and NodeDrafts.
type MockConsultant struct {
	model string
}

// NewMockConsultant constructs a deterministic MockConsultant.
func NewMockConsultant(model string) *MockConsultant {
	clean := strings.TrimSpace(model)
	if clean == "" {
		clean = defaultMockModel
	}
	return &MockConsultant{model: clean}
}

func (m *MockConsultant) Generate(ctx context.Context, req planai.GenerateRequest) (planai.GenerateResult, error) {
	if err := ctx.Err(); err != nil {
		return planai.GenerateResult{}, err
	}
	if !req.Layer.IsValid() {
		return planai.GenerateResult{}, fmt.Errorf("planai mock: invalid layer %q", req.Layer)
	}

	prefix := strings.TrimSpace(req.PlanID)
	if prefix == "" {
		prefix = "plan"
	}
	existingQ := make(map[string]bool, len(req.ExistingQuestions))
	for _, q := range req.ExistingQuestions {
		existingQ[q.ID] = true
	}

	var questions []plan.Question
	if !req.FinalizeOnly {
		questions = buildMockQuestions(prefix, req.Layer, req.Title, req.DomainPack, existingQ)
	}
	drafts := buildMockDrafts(prefix, req)

	return planai.GenerateResult{
		Questions:  questions,
		NodeDrafts: drafts,
		Provider:   "mock",
		Model:      m.model,
	}, nil
}

func buildMockQuestions(prefix string, layer plan.Layer, title string, domainPack plan.DomainPack, existing map[string]bool) []plan.Question {
	topic := strings.TrimSpace(title)
	if topic == "" {
		topic = "planned initiative"
	}

	if domainPack == plan.DomainPackConstructionEPC {
		return buildConstructionEPCQuestions(prefix, layer, topic, existing)
	}

	var candidates []plan.Question
	switch layer {
	case plan.LayerBusiness:
		candidates = []plan.Question{
			{
				ID:     fmt.Sprintf("%s-q-biz-1", prefix),
				Layer:  plan.LayerBusiness,
				Prompt: fmt.Sprintf("Which customer segments and revenue commitments are impacted by %s?", topic),
				Options: []plan.Option{
					{ID: "smb", Label: "SMB Self-Serve", Description: "Standard self-serve tier"},
					{ID: "ent", Label: "Enterprise Contract", Description: "Custom SLA & committed accounts"},
					{ID: "trial", Label: "Free / Trial", Description: "Non-paying evaluation accounts"},
				},
				AllowMultiSelect: true,
				AllowOther:       true,
				TargetRole:       "seller",
				Required:         true,
				Status:           plan.QuestionPending,
			},
			{
				ID:     fmt.Sprintf("%s-q-biz-2", prefix),
				Layer:  plan.LayerBusiness,
				Prompt: "Which business outcome priority governs this change?",
				Options: []plan.Option{
					{ID: "retention", Label: "Retention & SLA Trust", Description: "Protect active customer guarantees"},
					{ID: "expansion", Label: "New Revenue Expansion", Description: "Unlock new tier adoption"},
				},
				AllowMultiSelect: false,
				AllowOther:       true,
				TargetRole:       "bu_owner",
				Required:         false,
				Status:           plan.QuestionPending,
			},
		}
	case plan.LayerProduct:
		candidates = []plan.Question{
			{
				ID:     fmt.Sprintf("%s-q-prod-1", prefix),
				Layer:  plan.LayerProduct,
				Prompt: fmt.Sprintf("Which rollout channels and operational safeguards are needed for %s?", topic),
				Options: []plan.Option{
					{ID: "canary", Label: "Canary Opt-In", Description: "Gradual cohort activation"},
					{ID: "ga", Label: "General Availability", Description: "Full BU rollout"},
					{ID: "runbook", Label: "Ops Support Runbook", Description: "Updated weekly ops playbook"},
				},
				AllowMultiSelect: true,
				AllowOther:       true,
				TargetRole:       "operations",
				Required:         true,
				Status:           plan.QuestionPending,
			},
			{
				ID:     fmt.Sprintf("%s-q-prod-2", prefix),
				Layer:  plan.LayerProduct,
				Prompt: "How should customer-facing offer packaging be updated?",
				Options: []plan.Option{
					{ID: "keep_tier", Label: "Keep Current Tiers", Description: "No pricing table changes"},
					{ID: "new_addon", Label: "Add-On Packaging", Description: "Introduce optional capability pack"},
				},
				AllowMultiSelect: false,
				AllowOther:       true,
				TargetRole:       "bu_owner",
				Required:         false,
				Status:           plan.QuestionPending,
			},
		}
	case plan.LayerTechnical:
		candidates = []plan.Question{
			{
				ID:     fmt.Sprintf("%s-q-tech-1", prefix),
				Layer:  plan.LayerTechnical,
				Prompt: fmt.Sprintf("Which technical components must change to deliver %s?", topic),
				Options: []plan.Option{
					{ID: "api", Label: "HTTP / API Contract", Description: "Versioned REST endpoint changes"},
					{ID: "database", Label: "PostgreSQL Schema", Description: "Idempotent migration and indexes"},
					{ID: "integration", Label: "External Integration", Description: "Webhook or downstream sync"},
				},
				AllowMultiSelect: true,
				AllowOther:       true,
				TargetRole:       "builder",
				Required:         true,
				Status:           plan.QuestionPending,
			},
			{
				ID:     fmt.Sprintf("%s-q-tech-2", prefix),
				Layer:  plan.LayerTechnical,
				Prompt: "Select verification strategy before release:",
				Options: []plan.Option{
					{ID: "contract_test", Label: "Contract + E2E Tests", Description: "Automated regression and race suite"},
					{ID: "shadow_rollout", Label: "Shadow Validation", Description: "Verify telemetry without user impact"},
				},
				AllowMultiSelect: true,
				AllowOther:       false,
				TargetRole:       "builder",
				Required:         false,
				Status:           plan.QuestionPending,
			},
		}
	}

	out := make([]plan.Question, 0, len(candidates))
	for _, q := range candidates {
		if !existing[q.ID] {
			out = append(out, q)
		}
	}
	return out
}

func buildConstructionEPCQuestions(prefix string, layer plan.Layer, topic string, existing map[string]bool) []plan.Question {
	var candidates []plan.Question
	switch layer {
	case plan.LayerBusiness:
		candidates = []plan.Question{
			{
				ID:     fmt.Sprintf("%s-q-biz-1", prefix),
				Layer:  plan.LayerBusiness,
				Prompt: fmt.Sprintf("「%s」屬於哪一類營造承攬契約模式與業主責任範圍？", topic),
				Options: []plan.Option{
					{ID: "turnkey_epc", Label: "統包工程 EPC", Description: "設計、採購與施工一體化統包契約"},
					{ID: "public_bid", Label: "公共工程標案", Description: "依政府採購法與公共工程規範辦理"},
					{ID: "joint_venture", Label: "聯合承攬", Description: "多家營造或機電廠商共同承攬履約"},
				},
				AllowMultiSelect: true,
				AllowOther:       true,
				TargetRole:       "seller",
				Required:         true,
				Status:           plan.QuestionPending,
			},
			{
				ID:     fmt.Sprintf("%s-q-biz-2", prefix),
				Layer:  plan.LayerBusiness,
				Prompt: "本建案優先控管的商業指標為何？",
				Options: []plan.Option{
					{ID: "margin_guard", Label: "守住 12% 毛利底線", Description: "嚴控大宗建材漲幅與發包預算"},
					{ID: "milestone_bonus", Label: "確保關鍵工期里程碑", Description: "避免逾期罰款並爭取提前獎勵"},
				},
				AllowMultiSelect: false,
				AllowOther:       true,
				TargetRole:       "bu_owner",
				Required:         false,
				Status:           plan.QuestionPending,
			},
		}
	case plan.LayerProduct:
		candidates = []plan.Question{
			{
				ID:     fmt.Sprintf("%s-q-prod-1", prefix),
				Layer:  plan.LayerProduct,
				Prompt: fmt.Sprintf("「%s」目前須納入排程與品管管控的核心工程階段為何？", topic),
				Options: []plan.Option{
					{ID: "permit_diaphragm", Label: "建照審查與連續壁開挖", Description: "都市設計審議、建照核發與地下室開挖支撐"},
					{ID: "steel_mep", Label: "主體鋼構與機電管線", Description: "鋼構吊裝、空調消防與給排水界面整合"},
					{ID: "green_cert_handover", Label: "綠建築標章與使照驗收", Description: "綠建築標章取證與使照點交驗收"},
				},
				AllowMultiSelect: true,
				AllowOther:       true,
				TargetRole:       "operations",
				Required:         true,
				Status:           plan.QuestionPending,
			},
			{
				ID:     fmt.Sprintf("%s-q-prod-2", prefix),
				Layer:  plan.LayerProduct,
				Prompt: "現場分包介面與工地自主檢查模式為何？",
				Options: []plan.Option{
					{ID: "bim_field_signoff", Label: "工地日誌與抽驗簽核", Description: "每週工務所進度會議搭配分段查驗"},
					{ID: "vendor_milestone", Label: "分包里程碑計價綁定", Description: "完成查驗表單才核發當期估驗款"},
				},
				AllowMultiSelect: false,
				AllowOther:       true,
				TargetRole:       "bu_owner",
				Required:         false,
				Status:           plan.QuestionPending,
			},
		}
	case plan.LayerTechnical:
		candidates = []plan.Question{
			{
				ID:     fmt.Sprintf("%s-q-tech-1", prefix),
				Layer:  plan.LayerTechnical,
				Prompt: fmt.Sprintf("「%s」在設計與現場施工階段需解決哪些工程技術與界面議題？", topic),
				Options: []plan.Option{
					{ID: "bim_clash", Label: "BIM 3D 結構機電碰撞檢討", Description: "管線穿樑與淨高衝突檢核及圖說修正"},
					{ID: "seismic_structure", Label: "耐震結構計算與監測", Description: "結構外審與深開挖安全監測儀表"},
					{ID: "change_order_subcontract", Label: "變更設計 VO 與分包界面", Description: "追加減帳數量核算與分包合約介面"},
				},
				AllowMultiSelect: true,
				AllowOther:       true,
				TargetRole:       "builder",
				Required:         true,
				Status:           plan.QuestionPending,
			},
			{
				ID:     fmt.Sprintf("%s-q-tech-2", prefix),
				Layer:  plan.LayerTechnical,
				Prompt: "施工圖說與結構變更的審查驗證方式：",
				Options: []plan.Option{
					{ID: "shop_drawing_review", Label: "施工圖送審＋結構技師簽證", Description: "確保施工圖說與結構計算一致"},
					{ID: "commissioning_test", Label: "機電設備試運轉 TAB 測試", Description: "竣工前完成系統整合試車"},
				},
				AllowMultiSelect: true,
				AllowOther:       false,
				TargetRole:       "builder",
				Required:         false,
				Status:           plan.QuestionPending,
			},
		}
	}

	out := make([]plan.Question, 0, len(candidates))
	for _, q := range candidates {
		if !existing[q.ID] {
			out = append(out, q)
		}
	}
	return out
}

func buildMockDrafts(prefix string, req planai.GenerateRequest) []plan.NodeDraft {
	topic := strings.TrimSpace(req.Title)
	if topic == "" {
		topic = "Planned Initiative"
	}
	why := fmt.Sprintf("Derived from %s layer clarification (%d answers, %d context nodes)",
		req.Layer, len(req.ExistingAnswers), len(req.ApprovedContext))
	if req.SourceFeedbackID != "" {
		why += fmt.Sprintf(" linked to feedback %s", req.SourceFeedbackID)
	}

	goalDraftID := fmt.Sprintf("%s-draft-goal", prefix)
	promiseDraftID := fmt.Sprintf("%s-draft-promise", prefix)
	specDraftID := fmt.Sprintf("%s-draft-spec", prefix)

	goalEdges := []plan.DraftEdge{}
	if len(req.ApprovedContext) > 0 && strings.TrimSpace(req.ApprovedContext[0].NodeID) != "" {
		goalEdges = append(goalEdges, plan.DraftEdge{
			TargetNodeID: req.ApprovedContext[0].NodeID,
			EdgeType:     decision.EdgeSupports,
		})
	}

	// Always include one low-risk node and one high-risk node; add technical spec in technical layer.
	if req.DomainPack == plan.DomainPackConstructionEPC {
		drafts := []plan.NodeDraft{
			{
				ID:                    goalDraftID,
				Title:                 fmt.Sprintf("%s 工程交付與毛利目標", topic),
				NodeType:              decision.NodeGoal,
				Summary:               fmt.Sprintf("建立「%s」關鍵工期里程碑與毛利控管基準。", topic),
				WhyContext:            why,
				Operation:             plan.OperationUpsert,
				ActivePayingCustomers: 0,
				ImpactEdges:           goalEdges,
			},
			{
				ID:                    promiseDraftID,
				Title:                 fmt.Sprintf("%s 統包合約承諾與工期保證", topic),
				NodeType:              decision.NodePromise,
				Summary:               fmt.Sprintf("承諾「%s」契約完工工期、建築品質標準與業主交付責任。", topic),
				WhyContext:            why,
				Operation:             plan.OperationUpsert,
				ActivePayingCustomers: 1,
				ImpactEdges: []plan.DraftEdge{
					{TargetNodeID: goalDraftID, EdgeType: decision.EdgeSupports},
				},
			},
		}
		if req.Layer == plan.LayerProduct || req.Layer == plan.LayerTechnical {
			drafts = append(drafts, plan.NodeDraft{
				ID:                    fmt.Sprintf("%s-draft-mechanism", prefix),
				Title:                 fmt.Sprintf("%s 工務品管與進度查驗機制", topic),
				NodeType:              decision.NodeMechanism,
				Summary:               fmt.Sprintf("建立「%s」建照、連續壁與分包查驗控制點。", topic),
				WhyContext:            why,
				Operation:             plan.OperationUpsert,
				ActivePayingCustomers: 0,
				ImpactEdges: []plan.DraftEdge{
					{TargetNodeID: promiseDraftID, EdgeType: decision.EdgeSupports},
				},
			})
		}
		if req.Layer == plan.LayerTechnical {
			drafts = append(drafts, plan.NodeDraft{
				ID:                    specDraftID,
				Title:                 fmt.Sprintf("%s 施工圖說與 BIM 技術規格", topic),
				NodeType:              decision.NodeSpec,
				Summary:               fmt.Sprintf("定義「%s」BIM 碰撞檢討、耐震結構與變更設計 VO 技術基準。", topic),
				WhyContext:            why,
				Operation:             plan.OperationUpsert,
				ActivePayingCustomers: 0,
				ImpactEdges: []plan.DraftEdge{
					{TargetNodeID: promiseDraftID, EdgeType: decision.EdgeImplements},
				},
			})
		}
		return drafts
	}

	drafts := []plan.NodeDraft{
		{
			ID:                    goalDraftID,
			Title:                 fmt.Sprintf("%s Delivery Goal", topic),
			NodeType:              decision.NodeGoal,
			Summary:               fmt.Sprintf("Establish measurable milestones for %s.", topic),
			WhyContext:            why,
			Operation:             plan.OperationUpsert,
			ActivePayingCustomers: 0,
			ImpactEdges:           goalEdges,
		},
		{
			ID:                    promiseDraftID,
			Title:                 fmt.Sprintf("%s Customer SLA Promise", topic),
			NodeType:              decision.NodePromise,
			Summary:               fmt.Sprintf("Commit customer-facing availability and rollout guarantees for %s.", topic),
			WhyContext:            why,
			Operation:             plan.OperationUpsert,
			ActivePayingCustomers: 12,
			ImpactEdges: []plan.DraftEdge{
				{TargetNodeID: goalDraftID, EdgeType: decision.EdgeSupports},
			},
		},
	}

	if req.Layer == plan.LayerProduct || req.Layer == plan.LayerTechnical {
		drafts = append(drafts, plan.NodeDraft{
			ID:                    fmt.Sprintf("%s-draft-feature", prefix),
			Title:                 fmt.Sprintf("%s Rollout Mechanism", topic),
			NodeType:              decision.NodeFeature,
			Summary:               fmt.Sprintf("Configure progressive rollout controls for %s.", topic),
			WhyContext:            why,
			Operation:             plan.OperationUpsert,
			ActivePayingCustomers: 0,
			ImpactEdges: []plan.DraftEdge{
				{TargetNodeID: promiseDraftID, EdgeType: decision.EdgeSupports},
			},
		})
	}
	if req.Layer == plan.LayerTechnical {
		drafts = append(drafts, plan.NodeDraft{
			ID:                    specDraftID,
			Title:                 fmt.Sprintf("%s Technical Spec", topic),
			NodeType:              decision.NodeSpec,
			Summary:               fmt.Sprintf("Define API contracts, persistence invariants, and verification gates for %s.", topic),
			WhyContext:            why,
			Operation:             plan.OperationUpsert,
			ActivePayingCustomers: 0,
			ImpactEdges: []plan.DraftEdge{
				{TargetNodeID: promiseDraftID, EdgeType: decision.EdgeImplements},
			},
		})
	}

	return drafts
}

var _ planai.Consultant = (*MockConsultant)(nil)
