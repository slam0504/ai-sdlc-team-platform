package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/meeting"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestMeetingRepository_And_PlanDomainPackPersistence(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()
	seedPlanTestBUs(t, ctx, pool)

	// 1. Verify Plan domain_pack persistence
	planRepo := postgres.NewPlanRepository(pool)
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	p, err := plan.NewPlan(plan.NewPlanParams{
		ID:              "plan-epc-pg-1",
		BUID:            "bu-alpha",
		Title:           "EPC Construction Plan",
		Goal:            "Test domain_pack persistence",
		DomainPack:      plan.DomainPackConstructionEPC,
		VisibilityGroup: "grp-alpha-core",
		CallerGroups:    []string{"grp-alpha-core"},
		CreatedBy:       "usr-eason-seller",
		Questions: []plan.Question{
			{
				ID:         "plan-epc-pg-1-q-1",
				Layer:      plan.LayerBusiness,
				Prompt:     "Contract mode",
				Options:    []plan.Option{{ID: "turnkey_epc", Label: "EPC"}},
				TargetRole: "seller",
				Required:   true,
			},
		},
		Now: now,
	})
	if err != nil {
		t.Fatalf("NewPlan: %v", err)
	}
	if err := planRepo.Create(ctx, p); err != nil {
		t.Fatalf("planRepo.Create: %v", err)
	}
	loaded, err := planRepo.GetByID(ctx, "bu-alpha", "plan-epc-pg-1")
	if err != nil {
		t.Fatalf("planRepo.GetByID: %v", err)
	}
	if loaded.DomainPack != plan.DomainPackConstructionEPC {
		t.Fatalf("loaded.DomainPack = %q, want %q", loaded.DomainPack, plan.DomainPackConstructionEPC)
	}

	// 2. Verify MeetingRepository chat messages & presence TTL
	meetingRepo := postgres.NewMeetingRepository(pool)
	msg, err := meeting.NewChatMessage(meeting.NewChatMessageParams{
		MessageID:         "msg-pg-1",
		BUID:              "bu-alpha",
		VisibilityGroup:   "grp-alpha-core",
		AuthorUserID:      "usr-eason-seller",
		AuthorDisplayName: "Eason (Seller)",
		AuthorRole:        identity.RoleSeller,
		Question:          "What is the slab schedule?",
		Answer:            "Q2 milestone.",
		Provider:          "mock",
		CreatedAt:         now,
	})
	if err != nil {
		t.Fatalf("NewChatMessage: %v", err)
	}
	if err := meetingRepo.CreateChatMessage(ctx, msg); err != nil {
		t.Fatalf("CreateChatMessage: %v", err)
	}
	msgs, err := meetingRepo.ListChatMessages(ctx, "bu-alpha", []string{"grp-alpha-core"}, 50)
	if err != nil {
		t.Fatalf("ListChatMessages: %v", err)
	}
	if len(msgs) != 1 || msgs[0].MessageID != "msg-pg-1" {
		t.Fatalf("unexpected chat msgs: %+v", msgs)
	}

	presOld, err := meeting.NewNodePresence(meeting.NewNodePresenceParams{
		BUID:        "bu-alpha",
		NodeID:      decision.NodeID("node-01"),
		UserID:      "usr-old",
		DisplayName: "Old Viewer",
		Role:        identity.RoleBuilder,
		Mode:        meeting.ModeViewing,
		UpdatedAt:   now.Add(-30 * time.Second),
	})
	if err != nil {
		t.Fatalf("NewNodePresence old: %v", err)
	}
	presActive, err := meeting.NewNodePresence(meeting.NewNodePresenceParams{
		BUID:        "bu-alpha",
		NodeID:      decision.NodeID("node-01"),
		UserID:      "usr-active",
		DisplayName: "Active Editor",
		Role:        identity.RoleSeller,
		Mode:        meeting.ModeEditing,
		UpdatedAt:   now.Add(-5 * time.Second),
	})
	if err != nil {
		t.Fatalf("NewNodePresence active: %v", err)
	}
	if err := meetingRepo.UpsertPresence(ctx, presOld); err != nil {
		t.Fatalf("UpsertPresence old: %v", err)
	}
	if err := meetingRepo.UpsertPresence(ctx, presActive); err != nil {
		t.Fatalf("UpsertPresence active: %v", err)
	}

	activeList, err := meetingRepo.ListActivePresence(ctx, "bu-alpha", decision.NodeID("node-01"), now.Add(-15*time.Second))
	if err != nil {
		t.Fatalf("ListActivePresence: %v", err)
	}
	if len(activeList) != 1 || activeList[0].UserID != "usr-active" || activeList[0].Mode != meeting.ModeEditing {
		t.Fatalf("unexpected active presence list: %+v", activeList)
	}

	if err := meetingRepo.DeletePresence(ctx, "bu-alpha", decision.NodeID("node-01"), "usr-active"); err != nil {
		t.Fatalf("DeletePresence: %v", err)
	}
	afterDelete, err := meetingRepo.ListActivePresence(ctx, "bu-alpha", decision.NodeID("node-01"), now.Add(-15*time.Second))
	if err != nil {
		t.Fatalf("ListActivePresence after delete: %v", err)
	}
	if len(afterDelete) != 0 {
		t.Fatalf("expected 0 active presence after delete, got %+v", afterDelete)
	}
}
