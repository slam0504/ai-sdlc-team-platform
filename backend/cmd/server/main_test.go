package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestLoadServerConfigFromEnv_ProductionGuardrails(t *testing.T) {
	if _, err := LoadServerConfigFromEnv(func(k string) string {
		if k == "APP_ENV" {
			return "production"
		}
		return ""
	}); err == nil {
		t.Fatalf("expected error when DATABASE_URL/secrets missing in production")
	}

	if _, err := LoadServerConfigFromEnv(func(k string) string {
		switch k {
		case "APP_ENV":
			return "production"
		case "DATABASE_URL":
			return "postgres://u:p@localhost:5432/db"
		case "JWT_SECRET":
			return "short-secret"
		case "COOKIE_SECRET":
			return strings.Repeat("c", 32)
		}
		return ""
	}); err == nil {
		t.Fatalf("expected error when JWT_SECRET < 32 bytes in production")
	}

	if _, err := LoadServerConfigFromEnv(func(k string) string {
		switch k {
		case "APP_ENV":
			return "production"
		case "DATABASE_URL":
			return "postgres://u:p@localhost:5432/db"
		case "JWT_SECRET":
			return strings.Repeat("j", 32)
		case "COOKIE_SECRET":
			return ""
		}
		return ""
	}); err == nil {
		t.Fatalf("expected error when COOKIE_SECRET missing in production")
	}

	cfg, err := LoadServerConfigFromEnv(func(k string) string {
		switch k {
		case "APP_ENV":
			return "production"
		case "DATABASE_URL":
			return "postgres://u:p@localhost:5432/db"
		case "JWT_SECRET":
			return strings.Repeat("j", 32)
		case "COOKIE_SECRET":
			return strings.Repeat("c", 32)
		case "DEV_MOCK_LOGIN":
			return "true"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("valid production config failed: %v", err)
	}
	if cfg.DevMockLogin {
		t.Fatalf("DevMockLogin must be forced false in production")
	}

	for _, badEnv := range []string{"prod", "prd", "local", "dev"} {
		if _, err := LoadServerConfigFromEnv(func(k string) string {
			if k == "APP_ENV" {
				return badEnv
			}
			return ""
		}); err == nil {
			t.Fatalf("expected fail-fast error for unknown APP_ENV=%q", badEnv)
		}
	}

	if _, err := LoadServerConfigFromEnv(func(k string) string {
		if k == "APP_ENV" {
			return "staging"
		}
		return ""
	}); err == nil {
		t.Fatalf("expected error when secrets missing in staging")
	}

	stagingCfg, err := LoadServerConfigFromEnv(func(k string) string {
		switch k {
		case "APP_ENV":
			return "STAGING"
		case "JWT_SECRET":
			return strings.Repeat("j", 32)
		case "COOKIE_SECRET":
			return strings.Repeat("c", 32)
		case "DEV_MOCK_LOGIN":
			return "true"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("valid staging config failed: %v", err)
	}
	if stagingCfg.AppEnv != "staging" {
		t.Fatalf("stagingCfg.AppEnv = %q, want staging", stagingCfg.AppEnv)
	}
	if stagingCfg.DevMockLogin {
		t.Fatalf("DevMockLogin must be forced false in staging")
	}
}

func TestBuildServerHandler_HealthAndEndToEndRoutes(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	cfg, err := LoadServerConfigFromEnv(func(k string) string {
		switch k {
		case "APP_ENV":
			return "development"
		case "DEV_MOCK_LOGIN":
			return "true"
		case "GATE_MATRIX_PATH":
			return filepath.Join(repoRoot, "policy", "gate-signoff-matrix.yaml")
		case "SEED_DIRECTORY_PATH":
			return filepath.Join(repoRoot, "seed", "mock_directory.yaml")
		case "MOCK_EMAIL_ALIASES":
			return "alias.builder@gmail.com=dev.builder@example.com"
		case "LLM_PROVIDER":
			return "mock"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("LoadServerConfigFromEnv: %v", err)
	}

	handler, err := BuildServerHandler(ctx, pool, cfg)
	if err != nil {
		t.Fatalf("BuildServerHandler: %v", err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	// 1. /healthz
	respHz, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	respHz.Body.Close()
	if respHz.StatusCode != http.StatusOK {
		t.Fatalf("/healthz status = %d, want 200", respHz.StatusCode)
	}

	// 2. /readyz
	respRz, err := http.Get(srv.URL + "/readyz")
	if err != nil {
		t.Fatalf("GET /readyz: %v", err)
	}
	rzBody, _ := io.ReadAll(respRz.Body)
	respRz.Body.Close()
	if respRz.StatusCode != http.StatusOK || !strings.Contains(string(rzBody), `"postgres"`) {
		t.Fatalf("/readyz status=%d body=%s", respRz.StatusCode, string(rzBody))
	}

	// 3. /api/v1/health
	respAPIH, err := http.Get(srv.URL + "/api/v1/health")
	if err != nil {
		t.Fatalf("GET /api/v1/health: %v", err)
	}
	apiHBody, _ := io.ReadAll(respAPIH.Body)
	respAPIH.Body.Close()
	if respAPIH.StatusCode != http.StatusOK {
		t.Fatalf("/api/v1/health status=%d body=%s", respAPIH.StatusCode, string(apiHBody))
	}
	var healthOut map[string]any
	if err := json.Unmarshal(apiHBody, &healthOut); err != nil {
		t.Fatalf("unmarshal /api/v1/health: %v", err)
	}
	if healthOut["status"] != "ok" || healthOut["database"] != "connected" || healthOut["llm_provider"] != "mock" {
		t.Fatalf("/api/v1/health unexpected payload: %s", string(apiHBody))
	}
	if int(healthOut["seeded_users"].(float64)) != 10 || int(healthOut["seeded_business_units"].(float64)) != 2 {
		t.Fatalf("/api/v1/health seeded counts mismatch: %s", string(apiHBody))
	}

	// 4. Dev-login via alias -> /api/v1/business-units -> /api/v1/me/agent-profile -> /api/v1/me/tokens -> /mcp -> /api/v1/collab/ask -> /api/v1/audit/verify-chain
	loginResp, err := http.Post(srv.URL+"/api/v1/auth/dev-login", "application/json", bytes.NewBufferString(`{"email":"alias.builder@gmail.com"}`))
	if err != nil {
		t.Fatalf("dev-login: %v", err)
	}
	loginBytes, _ := io.ReadAll(loginResp.Body)
	loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("dev-login status=%d body=%s", loginResp.StatusCode, string(loginBytes))
	}
	var loginOut struct {
		AccessToken string `json:"access_token"`
	}
	_ = json.Unmarshal(loginBytes, &loginOut)

	doReq := func(method, path, bearer string, body string, extraHeaders map[string]string) (int, []byte) {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req, _ := http.NewRequest(method, srv.URL+path, rdr)
		req.Header.Set("Authorization", "Bearer "+bearer)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}

	if st, b := doReq(http.MethodGet, "/api/v1/business-units", loginOut.AccessToken, "", nil); st != http.StatusOK || !strings.Contains(string(b), "bu-alpha") {
		t.Fatalf("GET /api/v1/business-units st=%d body=%s", st, string(b))
	}
	if st, b := doReq(http.MethodPut, "/api/v1/me/agent-profile", loginOut.AccessToken, `{"agent_type":"codex"}`, nil); st != http.StatusOK || !strings.Contains(string(b), `"codex"`) {
		t.Fatalf("PUT /api/v1/me/agent-profile st=%d body=%s", st, string(b))
	}
	stPat, bPat := doReq(http.MethodPost, "/api/v1/me/tokens", loginOut.AccessToken, `{"name":"main-test","scopes":["mcp:read"]}`, nil)
	if stPat != http.StatusCreated {
		t.Fatalf("POST /api/v1/me/tokens st=%d body=%s", stPat, string(bPat))
	}
	var patOut struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(bPat, &patOut)

	stMCP, bMCP := doReq(http.MethodPost, "/mcp", patOut.Token, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"promise.read","arguments":{"bu_id":"bu-alpha"}}}`, map[string]string{
		"Accept": "application/json, text/event-stream",
	})
	if stMCP != http.StatusOK || strings.Contains(string(bMCP), `"isError":true`) {
		t.Fatalf("POST /mcp promise.read st=%d body=%s", stMCP, string(bMCP))
	}

	if st, b := doReq(http.MethodPost, "/api/v1/collab/ask", loginOut.AccessToken, `{"question":"Alpha status?"}`, nil); st != http.StatusOK || !strings.Contains(string(b), `"mock"`) {
		t.Fatalf("POST /api/v1/collab/ask st=%d body=%s", st, string(b))
	}
	if st, b := doReq(http.MethodGet, "/api/v1/audit/verify-chain", loginOut.AccessToken, "", nil); st != http.StatusOK || !strings.Contains(string(b), `"valid":true`) {
		t.Fatalf("GET /api/v1/audit/verify-chain st=%d body=%s", st, string(b))
	}
}

func TestBuildServerHandler_AgentPATCannotBypassDecisionHTTPAndRespectsGroupACL(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	cfg, err := LoadServerConfigFromEnv(func(k string) string {
		switch k {
		case "APP_ENV":
			return "development"
		case "DEV_MOCK_LOGIN":
			return "true"
		case "GATE_MATRIX_PATH":
			return filepath.Join(repoRoot, "policy", "gate-signoff-matrix.yaml")
		case "SEED_DIRECTORY_PATH":
			return filepath.Join(repoRoot, "seed", "mock_directory.yaml")
		case "LLM_PROVIDER":
			return "mock"
		}
		return ""
	})
	if err != nil {
		t.Fatalf("LoadServerConfigFromEnv: %v", err)
	}

	handler, err := BuildServerHandler(ctx, pool, cfg)
	if err != nil {
		t.Fatalf("BuildServerHandler: %v", err)
	}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)

	doReq := func(method, path, bearer, body string, extraHeaders map[string]string) (int, http.Header, []byte) {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, srv.URL+path, rdr)
		if err != nil {
			t.Fatalf("NewRequest %s %s: %v", method, path, err)
		}
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range extraHeaders {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, resp.Header, b
	}

	devLogin := func(email string) string {
		st, _, b := doReq(http.MethodPost, "/api/v1/auth/dev-login", "", fmt.Sprintf(`{"email":%q}`, email), nil)
		if st != http.StatusOK {
			t.Fatalf("dev-login %s status=%d body=%s", email, st, string(b))
		}
		var out struct {
			AccessToken string `json:"access_token"`
		}
		if err := json.Unmarshal(b, &out); err != nil || out.AccessToken == "" {
			t.Fatalf("unmarshal dev-login %s: err=%v body=%s", email, err, string(b))
		}
		return out.AccessToken
	}

	sellerJWT := devLogin("eason.seller@example.com")
	ownerJWT := devLogin("uria.buowner@example.com")
	builder2JWT := devLogin("dev2.builder@example.com")

	createAndActivatePromise := func(creatorJWT, approverJWT, approverRole, visGroup, title string) string {
		createPayload := map[string]any{
			"node_type":               "promise",
			"title":                   title,
			"summary":                 "Promise for " + visGroup,
			"visibility_group":        visGroup,
			"active_paying_customers": 0,
			"why_refs": []map[string]any{{
				"source_type":         "doc",
				"snapshot_cas_digest": "sha256:" + strings.Repeat("a", 64),
				"summary":             "Seeded promise rationale",
			}},
			"rules":        []string{"R1"},
			"corner_cases": []string{"C1"},
		}
		rawCreate, _ := json.Marshal(createPayload)
		stCreate, _, bCreate := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes", creatorJWT, string(rawCreate), map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		})
		if stCreate != http.StatusCreated {
			t.Fatalf("create promise %s status=%d body=%s", title, stCreate, string(bCreate))
		}
		var created struct {
			NodeID           string `json:"node_id"`
			AggregateVersion int64  `json:"aggregate_version"`
		}
		if err := json.Unmarshal(bCreate, &created); err != nil || created.NodeID == "" {
			t.Fatalf("unmarshal created promise %s: err=%v body=%s", title, err, string(bCreate))
		}

		openGatePayload, _ := json.Marshal(map[string]any{
			"gate_id":                  "promise_change",
			"target_aggregate_type":    "decision_node",
			"target_aggregate_id":      created.NodeID,
			"target_aggregate_version": created.AggregateVersion,
			"bindings": map[string]string{
				"promise_version_digest": "sha256:" + strings.Repeat("b", 64),
				"impact_graph_digest":    "sha256:" + strings.Repeat("c", 64),
				"why_context_snapshot":   "sha256:" + strings.Repeat("d", 64),
			},
		})
		stOpen, _, bOpen := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/gates", creatorJWT, string(openGatePayload), map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		})
		if stOpen != http.StatusCreated {
			t.Fatalf("open promise_change gate for %s status=%d body=%s", title, stOpen, string(bOpen))
		}
		var opened struct {
			GateDecisionID   string `json:"gate_decision_id"`
			AggregateVersion int64  `json:"aggregate_version"`
		}
		if err := json.Unmarshal(bOpen, &opened); err != nil || opened.GateDecisionID == "" {
			t.Fatalf("unmarshal opened gate for %s: err=%v body=%s", title, err, string(bOpen))
		}

		decidePayload, _ := json.Marshal(map[string]any{
			"decision":      "approve",
			"approver_role": approverRole,
			"mfa_verified":  true,
			"note":          "Activate promise",
		})
		stDecide, _, bDecide := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/gates/"+opened.GateDecisionID+"/decisions", approverJWT, string(decidePayload), map[string]string{
			"If-Match":        fmt.Sprintf(`"%d"`, opened.AggregateVersion),
			"Idempotency-Key": uuid.NewString(),
		})
		if stDecide != http.StatusOK {
			t.Fatalf("approve promise_change gate for %s status=%d body=%s", title, stDecide, string(bDecide))
		}
		return created.NodeID
	}

	alphaNodeID := createAndActivatePromise(sellerJWT, ownerJWT, "bu_owner", "grp-alpha-core", "ALPHA-PUBLIC-PROMISE")
	execNodeID := createAndActivatePromise(ownerJWT, sellerJWT, "seller", "grp-exec", "ALPHA-EXEC-SECRET-999")

	mintPAT := func(name string, scopes []string) string {
		payload, _ := json.Marshal(map[string]any{
			"name":   name,
			"scopes": scopes,
		})
		st, _, b := doReq(http.MethodPost, "/api/v1/me/tokens", builder2JWT, string(payload), nil)
		if st != http.StatusCreated {
			t.Fatalf("mint PAT %s status=%d body=%s", name, st, string(b))
		}
		var out struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(b, &out); err != nil || out.Token == "" {
			t.Fatalf("unmarshal PAT %s: err=%v body=%s", name, err, string(b))
		}
		return out.Token
	}

	patEmpty := mintPAT("b2-empty", []string{})
	patWriteOnly := mintPAT("b2-write-only", []string{"mcp:write"})
	patReadWrite := mintPAT("b2-read-write", []string{"mcp:read", "mcp:write"})

	assertProblem403NoSecrets := func(label, method, path, bearer string) {
		t.Helper()
		st, hdr, b := doReq(method, path, bearer, "", nil)
		if st != http.StatusForbidden {
			t.Fatalf("%s (%s %s) status=%d, want 403, body=%s", label, method, path, st, string(b))
		}
		if ct := hdr.Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
			t.Fatalf("%s (%s %s) Content-Type=%q, want application/problem+json", label, method, path, ct)
		}
		bodyStr := string(b)
		if strings.Contains(bodyStr, "ALPHA-EXEC-SECRET-999") || strings.Contains(bodyStr, "ALPHA-PUBLIC-PROMISE") {
			t.Fatalf("%s (%s %s) leaked node title in 403 body: %s", label, method, path, bodyStr)
		}
	}

	for _, patCase := range []struct {
		name  string
		token string
	}{
		{"patEmpty", patEmpty},
		{"patWriteOnly", patWriteOnly},
		{"patReadWrite", patReadWrite},
	} {
		// General human control-plane routes must reject all PATs with 403 application/problem+json and zero leakage
		assertProblem403NoSecrets(patCase.name, http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes", patCase.token)
		assertProblem403NoSecrets(patCase.name, http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/"+execNodeID, patCase.token)
		assertProblem403NoSecrets(patCase.name, http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/"+alphaNodeID, patCase.token)
		assertProblem403NoSecrets(patCase.name, http.MethodGet, "/api/v1/business-units/bu-alpha/gates", patCase.token)
		assertProblem403NoSecrets(patCase.name, http.MethodGet, "/api/v1/audit/verify-chain", patCase.token)

		// Handoff for grp-exec node must always return 403 for usr-alpha-builder-2 regardless of scopes
		assertProblem403NoSecrets(patCase.name, http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/"+execNodeID+"/handoff", patCase.token)
	}

	// Handoff for grp-alpha-core node requires mcp:read scope on PAT
	assertProblem403NoSecrets("patEmpty-alpha-handoff", http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/"+alphaNodeID+"/handoff", patEmpty)
	assertProblem403NoSecrets("patWriteOnly-alpha-handoff", http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/"+alphaNodeID+"/handoff", patWriteOnly)

	stHandoffOK, _, bHandoffOK := doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/"+alphaNodeID+"/handoff", patReadWrite, "", nil)
	if stHandoffOK != http.StatusOK || !strings.Contains(string(bHandoffOK), "ALPHA-PUBLIC-PROMISE") {
		t.Fatalf("patReadWrite alpha handoff status=%d body=%s", stHandoffOK, string(bHandoffOK))
	}

	// Collab ask with PAT must also be rejected on human control plane
	stCollabPAT, hdrCollabPAT, bCollabPAT := doReq(http.MethodPost, "/api/v1/collab/ask", patReadWrite, `{"question":"secret?"}`, nil)
	if stCollabPAT != http.StatusForbidden || !strings.Contains(hdrCollabPAT.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("patReadWrite POST /api/v1/collab/ask status=%d ct=%q body=%s", stCollabPAT, hdrCollabPAT.Get("Content-Type"), string(bCollabPAT))
	}

	// MCP promise.read with patReadWrite succeeds and only returns ALPHA-PUBLIC-PROMISE (never ALPHA-EXEC-SECRET-999)
	stMCP, _, bMCP := doReq(http.MethodPost, "/mcp", patReadWrite, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"promise.read","arguments":{"bu_id":"bu-alpha"}}}`, map[string]string{
		"Accept": "application/json, text/event-stream",
	})
	if stMCP != http.StatusOK || strings.Contains(string(bMCP), `"isError":true`) {
		t.Fatalf("patReadWrite POST /mcp promise.read status=%d body=%s", stMCP, string(bMCP))
	}
	if !strings.Contains(string(bMCP), "ALPHA-PUBLIC-PROMISE") || strings.Contains(string(bMCP), "ALPHA-EXEC-SECRET-999") {
		t.Fatalf("patReadWrite POST /mcp promise.read unexpected body: %s", string(bMCP))
	}

	// Human Web JWT (usr-alpha-builder-2) keeps normal control-plane access while handoff enforces group ACL
	if st, _, b := doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes", builder2JWT, "", nil); st != http.StatusOK {
		t.Fatalf("human JWT list decision-nodes status=%d body=%s", st, string(b))
	}
	if st, _, b := doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/"+alphaNodeID, builder2JWT, "", nil); st != http.StatusOK || !strings.Contains(string(b), "ALPHA-PUBLIC-PROMISE") {
		t.Fatalf("human JWT get alpha node status=%d body=%s", st, string(b))
	}
	if st, _, b := doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/"+alphaNodeID+"/handoff", builder2JWT, "", nil); st != http.StatusOK || !strings.Contains(string(b), "ALPHA-PUBLIC-PROMISE") {
		t.Fatalf("human JWT get alpha handoff status=%d body=%s", st, string(b))
	}
	assertProblem403NoSecrets("humanJWT-exec-handoff", http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/"+execNodeID+"/handoff", builder2JWT)
}
