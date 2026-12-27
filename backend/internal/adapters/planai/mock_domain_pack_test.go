package planai_test

import (
	"context"
	"testing"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/planai"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	portsplanai "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/planai"
)

func TestMockConsultant_ConstructionEPCDomainPack(t *testing.T) {
	c := planai.NewMockConsultant("")
	ctx := context.Background()

	expectedByLayer := map[plan.Layer][]string{
		plan.LayerBusiness:  {"turnkey_epc", "public_bid", "joint_venture"},
		plan.LayerProduct:   {"permit_diaphragm", "steel_mep", "green_cert_handover"},
		plan.LayerTechnical: {"bim_clash", "seismic_structure", "change_order_subcontract"},
	}

	var allQ []plan.Question
	for _, layer := range []plan.Layer{plan.LayerBusiness, plan.LayerProduct, plan.LayerTechnical} {
		res, err := c.Generate(ctx, portsplanai.GenerateRequest{
			PlanID:            "plan-epc-1",
			BUID:              "bu-alpha",
			Title:             "信義區商辦統包",
			Goal:              "建照與連續壁規劃",
			DomainPack:        plan.DomainPackConstructionEPC,
			Layer:             layer,
			ExistingQuestions: allQ,
		})
		if err != nil {
			t.Fatalf("Generate(%s): %v", layer, err)
		}
		if len(res.Questions) == 0 {
			t.Fatalf("expected questions for layer %s", layer)
		}
		optIDs := make(map[string]bool)
		for _, opt := range res.Questions[0].Options {
			optIDs[opt.ID] = true
		}
		for _, wantID := range expectedByLayer[layer] {
			if !optIDs[wantID] {
				t.Fatalf("layer %s missing expected option %q in %+v", layer, wantID, res.Questions[0].Options)
			}
		}
		for _, d := range res.NodeDrafts {
			if err := plan.ValidateNodeDraft(d); err != nil {
				t.Fatalf("invalid node draft %s: %v", d.ID, err)
			}
		}
		allQ = append(allQ, res.Questions...)
	}
}
