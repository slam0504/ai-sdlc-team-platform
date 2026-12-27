package e2e_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

func TestS2_NodeDiscussions_RBAC_GroupACL_CrossBU_And_Idempotency(t *testing.T) {
	env := startStage2Server(t)

	sellerJWT := env.devLogin(t, "eason.seller@example.com")
	builderJWT := env.devLogin(t, "dev.builder@example.com")
	ownerJWT := env.devLogin(t, "uria.buowner@example.com")
	auditorJWT := env.devLogin(t, "audit.viewer@example.com")
	adminJWT := env.devLogin(t, "sys.admin@example.com")
	betaBuilderJWT := env.devLogin(t, "beta.builder@example.com")

	// Mint a real personal agent token owned by seller to verify agent denial on human discussion endpoints.
	stTok, _, bodyTok := env.doJSON(t, http.MethodPost, "/api/v1/me/tokens", sellerJWT, nil, map[string]any{
		"name":   "discussion-test-agent",
		"scopes": []string{"read:goal"},
	})
	var tokResp struct {
		Token string `json:"token"`
	}
	if stTok != http.StatusCreated || json.Unmarshal(bodyTok, &tokResp) != nil || tokResp.Token == "" {
		t.Fatalf("mint agent token failed: status=%d body=%s", stTok, string(bodyTok))
	}
	agentToken := tokResp.Token

	// Create a core-group decision node in bu-alpha.
	stCreate, _, bodyCreate := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/decision-nodes",
		sellerJWT,
		writeHeaders(0, ""),
		map[string]any{
			"node_type": "goal",
			"title":     "Q1 Enterprise Onboarding Goal",
			"summary":   "Reduce onboarding time from 14 days to 3 days.",
		},
	)
	var createdCore struct {
		NodeID string `json:"node_id"`
	}
	if stCreate != http.StatusCreated || json.Unmarshal(bodyCreate, &createdCore) != nil || createdCore.NodeID == "" {
		t.Fatalf("create core node failed: status=%d body=%s", stCreate, string(bodyCreate))
	}
	coreNodeID := createdCore.NodeID

	// Create an exec-restricted decision node in bu-alpha with visibility_group = grp-exec.
	stExecCreate, _, bodyExecCreate := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/decision-nodes",
		ownerJWT,
		writeHeaders(0, ""),
		map[string]any{
			"node_type":        "strategy",
			"title":            "Confidential Q1 Margin Floor",
			"summary":          "Executive margin floor discussion.",
			"visibility_group": "grp-exec",
		},
	)
	var createdExec struct {
		NodeID string `json:"node_id"`
	}
	if stExecCreate != http.StatusCreated || json.Unmarshal(bodyExecCreate, &createdExec) != nil || createdExec.NodeID == "" {
		t.Fatalf("create exec node failed: status=%d body=%s", stExecCreate, string(bodyExecCreate))
	}
	execNodeID := createdExec.NodeID

	type commentResp struct {
		CommentID    string `json:"comment_id"`
		BUID         string `json:"bu_id"`
		NodeID       string `json:"node_id"`
		AuthorUserID string `json:"author_user_id"`
		AuthorRole   string `json:"author_role"`
		Body         string `json:"body"`
		CreatedAt    string `json:"created_at"`
	}

	// 1. Seller & Builder post comments; verify 201 Created and chronological GET order.
	idemSeller := uuid.NewString()
	st1, _, b1 := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/decision-nodes/"+coreNodeID+"/comments",
		sellerJWT,
		map[string]string{"Idempotency-Key": idemSeller},
		map[string]any{"body": "First note from Seller"},
	)
	var c1 commentResp
	if st1 != http.StatusCreated || json.Unmarshal(b1, &c1) != nil || c1.CommentID == "" {
		t.Fatalf("seller POST comment failed: status=%d body=%s", st1, string(b1))
	}
	if c1.AuthorRole != "seller" || c1.Body != "First note from Seller" {
		t.Fatalf("unexpected seller comment: %+v", c1)
	}

	st2, _, b2 := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/decision-nodes/"+coreNodeID+"/comments",
		builderJWT,
		map[string]string{"Idempotency-Key": uuid.NewString()},
		map[string]any{"body": "Follow-up from Builder"},
	)
	var c2 commentResp
	if st2 != http.StatusCreated || json.Unmarshal(b2, &c2) != nil || c2.CommentID == "" {
		t.Fatalf("builder POST comment failed: status=%d body=%s", st2, string(b2))
	}

	// 2. Idempotent replay with same key & body returns exact same comment without duplicating.
	stReplay, _, bReplay := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/decision-nodes/"+coreNodeID+"/comments",
		sellerJWT,
		map[string]string{"Idempotency-Key": idemSeller},
		map[string]any{"body": "First note from Seller"},
	)
	var cReplay commentResp
	if stReplay != http.StatusCreated || json.Unmarshal(bReplay, &cReplay) != nil || cReplay.CommentID != c1.CommentID {
		t.Fatalf("idempotent replay mismatch: status=%d body=%s", stReplay, string(bReplay))
	}

	// Same key + different body -> 422 Unprocessable Entity (IDEMPOTENCY_PAYLOAD_MISMATCH).
	stConflict, _, bConflict := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/decision-nodes/"+coreNodeID+"/comments",
		sellerJWT,
		map[string]string{"Idempotency-Key": idemSeller},
		map[string]any{"body": "Mutated payload with reused key"},
	)
	if stConflict != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 Unprocessable Entity on mutated idempotent payload, got %d body=%s", stConflict, string(bConflict))
	}

	// 3. Auditor can read (200 OK, sees 2 comments in chronological order) and is blocked from writing (403).
	stAudGet, _, bAudGet := env.doJSON(
		t,
		http.MethodGet,
		"/api/v1/business-units/bu-alpha/decision-nodes/"+coreNodeID+"/comments",
		auditorJWT,
		nil,
		nil,
	)
	var listOut struct {
		Items []commentResp `json:"items"`
	}
	if stAudGet != http.StatusOK || json.Unmarshal(bAudGet, &listOut) != nil {
		t.Fatalf("auditor GET comments failed: status=%d body=%s", stAudGet, string(bAudGet))
	}
	if len(listOut.Items) != 2 || listOut.Items[0].CommentID != c1.CommentID || listOut.Items[1].CommentID != c2.CommentID {
		t.Fatalf("unexpected comment list order/count: %+v", listOut.Items)
	}
	if st, _, _ := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/decision-nodes/"+coreNodeID+"/comments",
		auditorJWT,
		map[string]string{"Idempotency-Key": uuid.NewString()},
		map[string]any{"body": "Auditor should not post"},
	); st != http.StatusForbidden {
		t.Fatalf("expected auditor POST 403, got %d", st)
	}

	// 4. platform_admin and agent are forbidden on both GET and POST.
	for _, tc := range []struct {
		name  string
		token string
	}{
		{name: "platform_admin", token: adminJWT},
		{name: "agent", token: agentToken},
	} {
		if st, _, _ := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/"+coreNodeID+"/comments", tc.token, nil, nil); st != http.StatusForbidden {
			t.Fatalf("%s GET expected 403, got %d", tc.name, st)
		}
		if st, _, _ := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/"+coreNodeID+"/comments", tc.token, map[string]string{"Idempotency-Key": uuid.NewString()}, map[string]any{"body": "denied"}); st != http.StatusForbidden {
			t.Fatalf("%s POST expected 403, got %d", tc.name, st)
		}
	}

	// 5. Cross-BU isolation: beta.builder cannot GET or POST on bu-alpha node.
	if st, _, _ := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/"+coreNodeID+"/comments", betaBuilderJWT, nil, nil); st != http.StatusForbidden {
		t.Fatalf("cross-BU GET expected 403, got %d", st)
	}
	if st, _, _ := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/"+coreNodeID+"/comments", betaBuilderJWT, map[string]string{"Idempotency-Key": uuid.NewString()}, map[string]any{"body": "cross-bu"}); st != http.StatusForbidden {
		t.Fatalf("cross-BU POST expected 403, got %d", st)
	}

	// 6. Cross-Group ACL: owner (has grp-exec) posts on exec node; seller (lacks grp-exec) gets 403 on GET & POST.
	idemExec := uuid.NewString()
	stExecPost, _, bExecPost := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/decision-nodes/"+execNodeID+"/comments",
		ownerJWT,
		map[string]string{"Idempotency-Key": idemExec},
		map[string]any{"body": "Exec-only margin target"},
	)
	if stExecPost != http.StatusCreated {
		t.Fatalf("owner POST on grp-exec node failed: status=%d body=%s", stExecPost, string(bExecPost))
	}
	if st, _, _ := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/"+execNodeID+"/comments", sellerJWT, nil, nil); st != http.StatusForbidden {
		t.Fatalf("cross-group GET expected 403, got %d", st)
	}
	if st, _, _ := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/"+execNodeID+"/comments", sellerJWT, map[string]string{"Idempotency-Key": uuid.NewString()}, map[string]any{"body": "cross-group"}); st != http.StatusForbidden {
		t.Fatalf("cross-group POST expected 403, got %d", st)
	}

	// 7. Replay after revoking owner's grp-exec membership in directory MUST be blocked with 403 Forbidden.
	if _, err := env.pool.Exec(
		context.Background(),
		`UPDATE directory_users SET groups = '["grp-alpha-core", "grp-beta-core"]'::jsonb WHERE user_id = 'usr-uria-owner'`,
	); err != nil {
		t.Fatalf("revoke grp-exec from usr-uria-owner: %v", err)
	}
	if st, _, b := env.doJSON(
		t,
		http.MethodPost,
		"/api/v1/business-units/bu-alpha/decision-nodes/"+execNodeID+"/comments",
		ownerJWT,
		map[string]string{"Idempotency-Key": idemExec},
		map[string]any{"body": "Exec-only margin target"},
	); st != http.StatusForbidden {
		t.Fatalf("revoked-group idempotent replay expected 403, got %d body=%s", st, string(b))
	}
}
