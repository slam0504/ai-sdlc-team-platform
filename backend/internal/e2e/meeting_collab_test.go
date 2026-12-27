package e2e_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestMeetingCollab_SharedChatNeverLeaksRestrictedGroupKnowledge(t *testing.T) {
	env := startStage2Server(t)

	ownerJWT := env.devLogin(t, "uria.buowner@example.com")
	builderJWT := env.devLogin(t, "dev.builder@example.com")

	coreTitle := "ALPHA-CORE-DELIVERY-BASELINE-101"
	execTitle := "CONFIDENTIAL-EXEC-MARGIN-FLOOR-999"

	stCore, _, bodyCore := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/decision-nodes",
		ownerJWT,
		writeHeaders(0, ""),
		map[string]any{
			"node_type":        "promise",
			"title":            coreTitle,
			"summary":          "Shared BU delivery milestone commitment for Alpha team.",
			"visibility_group": "grp-alpha-core",
		},
	)
	var createdCore struct {
		NodeID string `json:"node_id"`
	}
	if stCore != http.StatusCreated || json.Unmarshal(bodyCore, &createdCore) != nil || createdCore.NodeID == "" {
		t.Fatalf("create core node failed: status=%d body=%s", stCore, string(bodyCore))
	}

	stExec, _, bodyExec := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/decision-nodes",
		ownerJWT,
		writeHeaders(0, ""),
		map[string]any{
			"node_type":        "strategy",
			"title":            execTitle,
			"summary":          "Executive-only confidential pricing and acquisition floor.",
			"visibility_group": "grp-exec",
		},
	)
	var createdExec struct {
		NodeID string `json:"node_id"`
	}
	if stExec != http.StatusCreated || json.Unmarshal(bodyExec, &createdExec) != nil || createdExec.NodeID == "" {
		t.Fatalf("create exec node failed: status=%d body=%s", stExec, string(bodyExec))
	}

	// Control check: BU Owner's personal /collab/ask still includes grp-exec knowledge.
	stPersonal, _, bodyPersonal := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/collab/ask",
		ownerJWT,
		nil,
		map[string]any{
			"question": "ALPHA",
			"bu_ids":   []string{"bu-alpha"},
		},
	)
	if stPersonal != http.StatusOK || !strings.Contains(string(bodyPersonal), createdExec.NodeID) {
		t.Fatalf("expected personal /collab/ask for BU Owner to include exec node %s; status=%d body=%s", createdExec.NodeID, stPersonal, string(bodyPersonal))
	}

	// Shared meeting chat by BU Owner (who holds both grp-exec and grp-alpha-core)
	// must strictly scope AI retrieval to bu-alpha + grp-alpha-core.
	stChat, _, bodyChat := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/meeting-chat",
		ownerJWT,
		nil,
		map[string]any{
			"question": "請彙整 bu-alpha 目前已核准的專案決策與承諾節點",
		},
	)
	if stChat != http.StatusCreated {
		t.Fatalf("POST meeting-chat failed: status=%d body=%s", stChat, string(bodyChat))
	}

	var chatResp struct {
		MessageID       string `json:"message_id"`
		VisibilityGroup string `json:"visibility_group"`
		Answer          string `json:"answer"`
		ACLScopeApplied struct {
			PermittedBUIDs  []string `json:"permitted_bu_ids"`
			PermittedGroups []string `json:"permitted_groups"`
		} `json:"acl_scope_applied"`
		Citations []struct {
			NodeID string `json:"node_id"`
			Title  string `json:"title"`
		} `json:"citations"`
	}
	if err := json.Unmarshal(bodyChat, &chatResp); err != nil {
		t.Fatalf("decode meeting-chat response: %v body=%s", err, string(bodyChat))
	}
	if chatResp.VisibilityGroup != "grp-alpha-core" {
		t.Fatalf("visibility_group = %q, want grp-alpha-core", chatResp.VisibilityGroup)
	}
	if !slices.Equal(chatResp.ACLScopeApplied.PermittedBUIDs, []string{"bu-alpha"}) {
		t.Fatalf("permitted_bu_ids = %v, want [bu-alpha]", chatResp.ACLScopeApplied.PermittedBUIDs)
	}
	if !slices.Equal(chatResp.ACLScopeApplied.PermittedGroups, []string{"grp-alpha-core"}) {
		t.Fatalf("permitted_groups = %v, want [grp-alpha-core]", chatResp.ACLScopeApplied.PermittedGroups)
	}
	if strings.Contains(chatResp.Answer, createdExec.NodeID) || strings.Contains(chatResp.Answer, execTitle) {
		t.Fatalf("shared meeting answer leaked restricted grp-exec node: %s", chatResp.Answer)
	}
	if !strings.Contains(chatResp.Answer, createdCore.NodeID) || !strings.Contains(chatResp.Answer, coreTitle) {
		t.Fatalf("shared meeting answer missing authorized grp-alpha-core node (%s / %s): %s", createdCore.NodeID, coreTitle, chatResp.Answer)
	}
	for _, c := range chatResp.Citations {
		if c.NodeID == createdExec.NodeID || c.Title == execTitle {
			t.Fatalf("shared meeting citations leaked restricted grp-exec node: %+v", c)
		}
	}

	// Verify persisted DB record read by Builder (who only holds grp-alpha-core, not grp-exec).
	stList, _, bodyList := env.doJSON(
		t,
		http.MethodGet,
		"/api/v1/business-units/bu-alpha/meeting-chat",
		builderJWT,
		nil,
		nil,
	)
	if stList != http.StatusOK {
		t.Fatalf("builder GET meeting-chat failed: status=%d body=%s", stList, string(bodyList))
	}
	var listResp struct {
		Items []struct {
			MessageID       string `json:"message_id"`
			VisibilityGroup string `json:"visibility_group"`
			Answer          string `json:"answer"`
		} `json:"items"`
	}
	if err := json.Unmarshal(bodyList, &listResp); err != nil {
		t.Fatalf("decode meeting-chat list: %v", err)
	}
	if len(listResp.Items) != 1 || listResp.Items[0].MessageID != chatResp.MessageID {
		t.Fatalf("unexpected persisted meeting-chat items: %+v", listResp.Items)
	}
	persistedAnswer := listResp.Items[0].Answer
	if strings.Contains(persistedAnswer, createdExec.NodeID) || strings.Contains(persistedAnswer, execTitle) {
		t.Fatalf("persisted DB meeting answer leaked restricted grp-exec node: %s", persistedAnswer)
	}
	if !strings.Contains(persistedAnswer, createdCore.NodeID) || !strings.Contains(persistedAnswer, coreTitle) {
		t.Fatalf("persisted DB meeting answer missing grp-alpha-core node: %s", persistedAnswer)
	}
}
