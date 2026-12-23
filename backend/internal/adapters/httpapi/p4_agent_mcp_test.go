package httpapi_test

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
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	adapteragent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/directory"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi"
	mcpadapter "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/mcp"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/oidc"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/policy"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/authsvc"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

type p4TestEnv struct {
	pool      *pgxpool.Pool
	srv       *httptest.Server
	fakeOIDC  *fakeOIDCServer
	es        *postgres.EventStore
	decSvc    *appdecision.Service
	gateSvc   *appgate.Service
	authStore *postgres.AuthStore
}

func setupP4Harness(t *testing.T) *p4TestEnv {
	t.Helper()
	pool := testutil.NewTestDB(t)
	fakeOIDC := newFakeOIDCServer(t)

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	matrix, err := policy.LoadGateMatrix(filepath.Join(repoRoot, "policy", "gate-signoff-matrix.yaml"))
	if err != nil {
		t.Fatalf("load gate matrix: %v", err)
	}

	txMgr := platform.NewTxManager(pool)
	es := postgres.NewEventStore(pool)
	idem := postgres.NewIdempotencyStore(pool)
	decRepo := postgres.NewDecisionRepository(pool)
	gateRepo := postgres.NewGateRepository(pool)
	authStore := postgres.NewAuthStore(pool)
	profileStore := postgres.NewAgentProfileStore(pool)

	if err := directory.LoadMockDirectory(context.Background(), filepath.Join(repoRoot, "seed", "mock_directory.yaml"), authStore, decRepo); err != nil {
		t.Fatalf("load mock directory: %v", err)
	}

	httpCli, err := platform.NewHTTPClient(5 * time.Second)
	if err != nil {
		t.Fatalf("new http client: %v", err)
	}

	mux := http.NewServeMux()
	srv := httptest.NewUnstartedServer(mux)
	srv.Start()
	t.Cleanup(srv.Close)

	oidcCli, err := oidc.NewClient(oidc.Config{
		IssuerURL:    fakeOIDC.srv.URL,
		ClientID:     fakeOIDC.clientID,
		ClientSecret: fakeOIDC.clientSec,
		RedirectURL:  srv.URL + "/api/v1/auth/google/callback",
		HTTPClient:   httpCli,
	})
	if err != nil {
		t.Fatalf("new oidc client: %v", err)
	}

	jwtSecret := []byte("stage1-mvp-p4-test-jwt-secret-key-at-least-32-bytes")
	issuer := "https://sdlc-control-plane.local"
	jwtVerifier, err := platform.NewHMACJWTVerifier(jwtSecret, issuer)
	if err != nil {
		t.Fatalf("new hmac jwt verifier: %v", err)
	}

	authorizer := authz.NewAuthorizer(matrix)
	authSvc := authsvc.NewService(authsvc.Config{
		TxManager:     txMgr,
		Directory:     authStore,
		Tokens:        authStore,
		OIDC:          oidcCli,
		Authorizer:    authorizer,
		JWTVerifier:   jwtVerifier,
		SessionSigner: platform.NewHMACSessionSigner(jwtSecret, issuer),
		Issuer:        issuer,
		SessionTTL:    2 * time.Hour,
		IDGen:         platform.NewULIDGenerator(),
	})

	decSvc := appdecision.NewService(txMgr, es, decRepo, platform.NewULIDGenerator(), idgen.UUIDv4())
	gateSvc := appgate.NewService(txMgr, es, gateRepo, decRepo, authStore, matrix, platform.NewULIDGenerator(), idgen.UUIDv4())
	agentSvc := appagent.NewService(
		profileStore,
		adapteragent.NewRenderer(),
		txMgr,
		es,
		idem,
		decRepo,
		gateRepo,
		decSvc,
		gateSvc,
		platform.NewULIDGenerator(),
		srv.URL+"/mcp",
	)

	authHandler, err := httpapi.NewAuthHandler(authSvc, httpapi.AuthHandlerConfig{
		DevMockLogin: false,
		AppEnv:       "test",
		CookieSecret: []byte("stage1-mvp-p4-cookie-secret-32bytes!!"),
	})
	if err != nil {
		t.Fatalf("new auth handler: %v", err)
	}
	decHandler := httpapi.NewDecisionHandler(decSvc, idem, httpapi.ContextPrincipalResolver{})
	gateHandler := httpapi.NewGateHandler(gateSvc, idem, authorizer, httpapi.ContextPrincipalResolver{})
	agentHandler := httpapi.NewAgentHandler(agentSvc, httpapi.ContextPrincipalResolver{})

	apiProtectedMux := http.NewServeMux()
	decHandler.RegisterRoutes(apiProtectedMux)
	gateHandler.RegisterRoutes(apiProtectedMux)

	authHandler.RegisterRoutes(mux)
	agentHandler.RegisterProtectedRoutes(mux, authHandler.AuthMiddleware)
	mux.Handle("/api/v1/business-units/", authHandler.AuthMiddleware(apiProtectedMux))
	mux.Handle("/api/v1/audit/", authHandler.AuthMiddleware(apiProtectedMux))
	mux.Handle("/mcp", mcpadapter.NewHTTPHandler(authSvc, agentSvc))

	return &p4TestEnv{
		pool:      pool,
		srv:       srv,
		fakeOIDC:  fakeOIDC,
		es:        es,
		decSvc:    decSvc,
		gateSvc:   gateSvc,
		authStore: authStore,
	}
}

func (e *p4TestEnv) loginAs(t *testing.T, email, sub, name string) string {
	t.Helper()
	p2 := &p2TestEnv{srv: e.srv, fakeOIDC: e.fakeOIDC}
	st, _, body := p2.oidcLogin(t, fakeOIDCIdentity{
		Subject:       sub,
		Email:         email,
		EmailVerified: true,
		Name:          name,
	})
	if st != http.StatusOK {
		t.Fatalf("oidc login %s status = %d, body=%s", email, st, string(body))
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("unmarshal login response: %v", err)
	}
	if out.AccessToken == "" {
		t.Fatalf("expected non-empty access_token")
	}
	return out.AccessToken
}

func (e *p4TestEnv) mintPAT(t *testing.T, jwtToken, name string, scopes []string) string {
	t.Helper()
	st, _, body := doBearerJSON(t, http.MethodPost, e.srv.URL+"/api/v1/me/tokens", jwtToken, nil, map[string]any{
		"name":   name,
		"scopes": scopes,
	})
	if st != http.StatusCreated {
		t.Fatalf("mint PAT status = %d, body=%s", st, string(body))
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatalf("unmarshal mint PAT: %v", err)
	}
	if !strings.HasPrefix(out.Token, "pat_") {
		t.Fatalf("minted token = %q, want pat_ prefix", out.Token)
	}
	return out.Token
}

func (e *p4TestEnv) seedActivePromise(t *testing.T, buID, visGroup, title, summary string) auditstore.DecisionNodeView {
	t.Helper()
	ctx := context.Background()
	sellerActor, err := identity.NewActor("usr-eason-seller", identity.RoleSeller, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new seller actor: %v", err)
	}
	if buID == "bu-beta" {
		sellerActor, err = identity.NewActor("usr-beta-builder", identity.RoleBuilder, identity.ViaWeb, "")
		if err != nil {
			t.Fatalf("new beta builder actor: %v", err)
		}
	}
	node, err := e.decSvc.CreateNode(ctx, appdecision.CreateNodeCommand{
		BUID:            buID,
		ExpectedVersion: 0,
		NodeType:        "promise",
		Title:           title,
		Summary:         summary,
		OwnerUserID:     sellerActor.UserID,
		OwnerRole:       string(sellerActor.Role),
		VisibilityGroup: visGroup,
		WhyRefs: []decision.WhyReference{{
			SourceType:        "meeting",
			SnapshotCASDigest: "sha256:" + strings.Repeat("a", 64),
			SourceID:          "meet-001",
			Summary:           "Customer SLA commitment agreed in Q4 review",
			CapturedAt:        time.Now().UTC().Truncate(time.Microsecond),
		}},
		Rules:       []string{"99.95% uptime SLA", "No unannounced breaking schema changes"},
		CornerCases: []string{"Graceful degradation during region failover"},
		Actor:       sellerActor,
	})
	if err != nil {
		t.Fatalf("seed promise (%s): %v", buID, err)
	}
	return e.activateNodeViaGate(t, buID, node.NodeID, node.AggregateVersion, gate.GatePromiseChange, map[string]string{
		"promise_version_digest": "sha256:promise-v1",
		"impact_graph_digest":    "sha256:graph-v1",
		"why_context_snapshot":   "sha256:why-v1",
	}, sellerActor.UserID, "usr-uria-owner", identity.RoleBUOwner)
}

func (e *p4TestEnv) seedNode(t *testing.T, buID, visGroup, nodeType, title, summary, authorUserID string, authorRole identity.Role) auditstore.DecisionNodeView {
	t.Helper()
	actor, err := identity.NewActor(authorUserID, authorRole, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new actor: %v", err)
	}
	node, err := e.decSvc.CreateNode(context.Background(), appdecision.CreateNodeCommand{
		BUID:            buID,
		ExpectedVersion: 0,
		NodeType:        nodeType,
		Title:           title,
		Summary:         summary,
		OwnerUserID:     authorUserID,
		OwnerRole:       string(authorRole),
		VisibilityGroup: visGroup,
		SpecDigest:      "sha256:" + strings.Repeat("b", 64),
		WhyRefs: []decision.WhyReference{{
			SourceType:        "doc",
			SnapshotCASDigest: "sha256:" + strings.Repeat("c", 64),
			SourceID:          "adr-010",
			Summary:           "Why: align spec with customer SLA promise",
			CapturedAt:        time.Now().UTC().Truncate(time.Microsecond),
		}},
		Rules:       []string{"Rule: fail closed on missing ACL", "Rule: idempotent writes"},
		CornerCases: []string{"Corner: stale upstream invalidates task run"},
		Actor:       actor,
	})
	if err != nil {
		t.Fatalf("create node: %v", err)
	}
	return node
}

func (e *p4TestEnv) openAndApproveGate(
	t *testing.T,
	buID string,
	gateID gate.GateID,
	targetNodeID decision.NodeID,
	targetVer int64,
	bindingsMap map[string]string,
	openerUserID string,
	openerRoles []identity.Role,
	approverUserID string,
	approverRole identity.Role,
) auditstore.GateDecisionView {
	t.Helper()
	ctx := context.Background()
	var openerRole identity.Role
	if len(openerRoles) > 0 {
		openerRole = openerRoles[0]
	} else {
		openerRole = identity.RoleBuilder
	}
	openerActor, err := identity.NewActor(openerUserID, openerRole, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("opener actor: %v", err)
	}
	openerPrincipal := identity.Principal{
		UserID: openerUserID,
		Roles:  openerRoles,
		BUIDs:  []string{buID},
		Groups: []string{"grp-alpha-core"},
	}
	var bindings []gate.BindingEntry
	for k, v := range bindingsMap {
		bindings = append(bindings, gate.BindingEntry{Key: k, Kind: gate.BindingKindString, StringValue: v})
	}
	var gd auditstore.GateDecisionView
	if err := platform.NewTxManager(e.pool).WithinTx(ctx, func(txCtx context.Context) error {
		var openErr error
		gd, openErr = e.gateSvc.OpenGateTx(txCtx, appgate.OpenGateCommand{
			BUID:                   buID,
			ExpectedVersion:        0,
			GateID:                 string(gateID),
			TargetAggregateType:    decision.AggregateTypeDecisionNode,
			TargetAggregateID:      string(targetNodeID),
			TargetAggregateVersion: targetVer,
			Bindings:               bindings,
			AuthorUserID:           openerUserID,
			Actor:                  openerActor,
			Principal:              openerPrincipal,
		})
		return openErr
	}); err != nil {
		t.Fatalf("open gate %s: %v", gateID, err)
	}

	approverPrincipal := identity.Principal{
		UserID:      approverUserID,
		Roles:       []identity.Role{approverRole},
		BUIDs:       []string{buID},
		Groups:      []string{"grp-alpha-core"},
		MFAVerified: true,
	}
	var res appgate.DecideGateResult
	if err := platform.NewTxManager(e.pool).WithinTx(ctx, func(txCtx context.Context) error {
		var decErr error
		res, decErr = e.gateSvc.DecideGateTx(txCtx, appgate.DecideGateCommand{
			BUID:            buID,
			GateDecisionID:  gd.GateDecisionID,
			ExpectedVersion: gd.AggregateVersion,
			Decision:        "approve",
			ApproverRole:    string(approverRole),
			MFAVerified:     true,
			Note:            "approved for test",
			Principal:       approverPrincipal,
		})
		return decErr
	}); err != nil {
		t.Fatalf("approve gate %s: %v", gateID, err)
	}
	if res.View.State != gate.StateActive {
		t.Fatalf("gate %s state = %s, want active", gateID, res.View.State)
	}
	return res.View
}

func (e *p4TestEnv) activateNodeViaGate(
	t *testing.T,
	buID string,
	nodeID decision.NodeID,
	nodeVer int64,
	gateID gate.GateID,
	bindingsMap map[string]string,
	authorUserID string,
	approverUserID string,
	approverRole identity.Role,
) auditstore.DecisionNodeView {
	t.Helper()
	e.openAndApproveGate(t, buID, gateID, nodeID, nodeVer, bindingsMap, authorUserID, []identity.Role{identity.RoleBuilder, identity.RoleSeller}, approverUserID, approverRole)
	ctx := context.Background()
	node, err := e.decSvc.GetNode(ctx, buID, nodeID)
	if err != nil {
		t.Fatalf("get node for activation: %v", err)
	}
	// Mark Active in projection + event stream via direct Domain event if still Proposed, or confirm via builder/seller?
	// High-risk nodes cannot use ConfirmLowRisk; in Stage 1, let's check how high-risk nodes become Active:
	// Wait: gate approval activates the gate; let's transition via EventStore/DecisionRepo or check if DecisionNodeActivated is emitted!
	// Let's check: DecisionNode has no public ActivateHighRisk method in aggregate.go, or wait - let's update projection/event cleanly via Rehydrate+Event or helper:
	actor, _ := identity.NewActor(approverUserID, approverRole, identity.ViaWeb, "")
	if node.LifecycleState == decision.StateProposed {
		payload, _ := json.Marshal(map[string]any{
			"node_id": string(nodeID),
			"state":   "Active",
		})
		env, err := e.es.Append(ctx, auditstore.AppendInput{
			BUID:            buID,
			AggregateType:   decision.AggregateTypeDecisionNode,
			AggregateID:     string(nodeID),
			ExpectedVersion: node.AggregateVersion,
			EventType:       "DecisionNodeActivated",
			SchemaVersion:   1,
			Actor:           actor,
			PIIClass:        "none",
			Payload:         payload,
		})
		if err != nil {
			t.Fatalf("append DecisionNodeActivated: %v", err)
		}
		node.LifecycleState = decision.StateActive
		node.AggregateVersion = env.AggregateVersion
		node.LastEventSeq = env.EventSeq
		if err := postgres.NewDecisionRepository(e.pool).UpsertNode(ctx, node); err != nil {
			t.Fatalf("upsert activated node: %v", err)
		}
	}
	return node
}

type mcpRPCResponse struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id"`
	Result  *struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		StructuredContent json.RawMessage `json:"structuredContent"`
		IsError           bool            `json:"isError"`
	} `json:"result,omitempty"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func callMCPTool(t *testing.T, serverURL, bearer, toolName string, args map[string]any) (int, mcpRPCResponse, []byte) {
	t.Helper()
	payload := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal mcp request: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, serverURL+"/mcp", bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("new mcp http request: %v", err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post /mcp (%s): %v", toolName, err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	var rpcResp mcpRPCResponse
	if resp.StatusCode == http.StatusOK {
		if err := json.Unmarshal(body, &rpcResp); err != nil {
			t.Fatalf("unmarshal mcp rpc response (%s): %v, body=%s", toolName, err, string(body))
		}
	}
	return resp.StatusCode, rpcResp, body
}

func mcpErrorText(rpc mcpRPCResponse) string {
	if rpc.Error != nil {
		return rpc.Error.Message
	}
	if rpc.Result != nil {
		var parts []string
		for _, c := range rpc.Result.Content {
			if c.Text != "" {
				parts = append(parts, c.Text)
			}
		}
		return strings.Join(parts, "; ")
	}
	return ""
}

func countEvents(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	var n int64
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&n); err != nil {
		t.Fatalf("count events: %v", err)
	}
	return n
}

// @bdd-scenario S1MVP_S05_1
func TestS1MVP_S05_1_SwitchFiveAgentTypesAndRenderHandoffPackage(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S05_1",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_1_SwitchFiveAgentTypesAndRenderHandoffPackage",
		"fake",
		"本機測試 PostgreSQL 16 + HTTP API",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := setupP4Harness(t)
	ctx := context.Background()

	promiseNode := env.seedActivePromise(t, "bu-alpha", "grp-alpha-core", "ALPHA-PROMISE-HANDOFF", "99.95% SLA commitment for billing")
	specNode := env.seedNode(t, "bu-alpha", "grp-alpha-core", "spec", "ALPHA-BILLING-SPEC", "Implement idempotent billing retries", "usr-alpha-builder", identity.RoleBuilder)

	builderActor, _ := identity.NewActor("usr-alpha-builder", identity.RoleBuilder, identity.ViaWeb, "")
	if _, err := env.decSvc.CreateImpactEdge(ctx, appdecision.CreateImpactEdgeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		SourceNodeID:    specNode.NodeID,
		TargetNodeID:    promiseNode.NodeID,
		EdgeType:        "implements",
		Actor:           builderActor,
	}); err != nil {
		t.Fatalf("create implements edge: %v", err)
	}
	gate1View := env.openAndApproveGate(t, "bu-alpha", gate.Gate1, specNode.NodeID, specNode.AggregateVersion, map[string]string{
		"spec_manifest": "sha256:spec-manifest-v1",
		"base_commit":   strings.Repeat("1", 40),
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	builderJWT := env.loginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")

	// Verify permitted BUs endpoint returns bu-alpha only
	stBU, _, buBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units", builderJWT, nil, nil)
	if stBU != http.StatusOK {
		t.Fatalf("GET /api/v1/business-units status = %d, body=%s", stBU, string(buBody))
	}
	if !strings.Contains(string(buBody), "bu-alpha") || strings.Contains(string(buBody), "bu-beta") {
		t.Fatalf("GET /api/v1/business-units leaked or missed BU: %s", string(buBody))
	}

	cases := []struct {
		agentType       string
		wantFile        string
		wantSnippetMust []string
		wantCmdPrefix   string
		validateJSON    bool
	}{
		{
			agentType:       "claude_code",
			wantFile:        ".mcp.json",
			wantSnippetMust: []string{"mcpServers", "ai-sdlc-control-plane", "http", "/mcp", "SDLC_AGENT_PAT"},
			wantCmdPrefix:   "claude ",
			validateJSON:    true,
		},
		{
			agentType:       "codex",
			wantFile:        "config.toml",
			wantSnippetMust: []string{"[mcp_servers.ai_sdlc_control_plane]", "bearer_token_env_var = \"SDLC_AGENT_PAT\"", "/mcp"},
			wantCmdPrefix:   "codex ",
			validateJSON:    false,
		},
		{
			agentType:       "gemini_cli",
			wantFile:        "settings.json",
			wantSnippetMust: []string{"mcpServers", "httpUrl", "/mcp", "$SDLC_AGENT_PAT"},
			wantCmdPrefix:   "gemini ",
			validateJSON:    true,
		},
		{
			agentType:       "cursor",
			wantFile:        ".cursor/mcp.json",
			wantSnippetMust: []string{"mcpServers", "ai-sdlc-control-plane", "/mcp", "Bearer ${env:SDLC_AGENT_PAT}"},
			wantCmdPrefix:   "cursor ",
			validateJSON:    true,
		},
		{
			agentType:       "custom_mcp",
			wantFile:        "mcp-client-config.json",
			wantSnippetMust: []string{"streamable-http", "SDLC_AGENT_PAT", "enabled_tools", "/mcp"},
			wantCmdPrefix:   "mcp-client ",
			validateJSON:    true,
		},
	}

	for _, tc := range cases {
		// 1. Update agent profile
		stPut, _, putBody := doBearerJSON(t, http.MethodPut, env.srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, map[string]any{
			"agent_type":              tc.agentType,
			"workspace_path_template": "~/workspace/{bu_id}",
			"output_format":           "markdown",
		})
		// AC-ASSERT: S1MVP_S05_1 更新 5 種支援 Agent 類型皆回傳 200
		if stPut != http.StatusOK {
			t.Fatalf("PUT /api/v1/me/agent-profile (%s) status = %d, want 200, body=%s", tc.agentType, stPut, string(putBody))
		}

		// 2. Verify persistence via GET /api/v1/me/agent-profile
		stGet, _, getBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, nil)
		if stGet != http.StatusOK {
			t.Fatalf("GET /api/v1/me/agent-profile (%s) status = %d, body=%s", tc.agentType, stGet, string(getBody))
		}
		var profResp map[string]any
		if err := json.Unmarshal(getBody, &profResp); err != nil {
			t.Fatalf("unmarshal profile response: %v", err)
		}
		if profResp["agent_type"] != tc.agentType {
			t.Fatalf("persisted agent_type = %v, want %s", profResp["agent_type"], tc.agentType)
		}

		// 3. Fetch handoff package
		stHandoff, _, handoffBody := doBearerJSON(t, http.MethodGet, fmt.Sprintf("%s/api/v1/business-units/bu-alpha/decision-nodes/%s/handoff", env.srv.URL, specNode.NodeID), builderJWT, nil, nil)
		// AC-ASSERT: S1MVP_S05_1 取得對應設定格式與完整工作參數交接包
		if stHandoff != http.StatusOK {
			t.Fatalf("GET handoff (%s) status = %d, body=%s", tc.agentType, stHandoff, string(handoffBody))
		}

		var hp struct {
			AgentType        string   `json:"agent_type"`
			ConfigFileName   string   `json:"config_file_name"`
			ConfigSnippet    string   `json:"config_snippet"`
			CommandTemplate  string   `json:"command_template"`
			BUID             string   `json:"bu_id"`
			NodeID           string   `json:"node_id"`
			Title            string   `json:"title"`
			Summary          string   `json:"summary"`
			LifecycleState   string   `json:"lifecycle_state"`
			AggregateVersion int64    `json:"aggregate_version"`
			WhySummaries     []string `json:"why_summaries"`
			Rules            []string `json:"rules"`
			CornerCases      []string `json:"corner_cases"`
			RelatedEdges     []struct {
				Direction  string `json:"direction"`
				EdgeType   string `json:"edge_type"`
				PeerNodeID string `json:"peer_node_id"`
				PeerTitle  string `json:"peer_title"`
			} `json:"related_edges"`
			Gates []struct {
				GateDecisionID string `json:"gate_decision_id"`
				GateID         string `json:"gate_id"`
				State          string `json:"state"`
			} `json:"gates"`
			WorkBrief string `json:"work_brief"`
		}
		if err := json.Unmarshal(handoffBody, &hp); err != nil {
			t.Fatalf("unmarshal handoff (%s): %v", tc.agentType, err)
		}
		if hp.AgentType != tc.agentType {
			t.Fatalf("handoff agent_type = %q, want %q", hp.AgentType, tc.agentType)
		}
		if hp.ConfigFileName != tc.wantFile {
			t.Fatalf("handoff config_file_name = %q, want %q", hp.ConfigFileName, tc.wantFile)
		}
		for _, sub := range tc.wantSnippetMust {
			if !strings.Contains(hp.ConfigSnippet, sub) {
				t.Fatalf("handoff (%s) config_snippet missing %q: %s", tc.agentType, sub, hp.ConfigSnippet)
			}
		}
		if tc.validateJSON {
			var js any
			if err := json.Unmarshal([]byte(hp.ConfigSnippet), &js); err != nil {
				t.Fatalf("handoff (%s) config_snippet is not valid JSON: %v\n%s", tc.agentType, err, hp.ConfigSnippet)
			}
		}
		if tc.agentType == "cursor" {
			var cursorCfg struct {
				MCPServers map[string]struct {
					URL     string            `json:"url"`
					Headers map[string]string `json:"headers"`
				} `json:"mcpServers"`
			}
			if err := json.Unmarshal([]byte(hp.ConfigSnippet), &cursorCfg); err != nil {
				t.Fatalf("handoff (cursor) config_snippet structured unmarshal failed: %v\n%s", err, hp.ConfigSnippet)
			}
			srv, ok := cursorCfg.MCPServers["ai-sdlc-control-plane"]
			if !ok {
				t.Fatalf("handoff (cursor) missing mcpServers[\"ai-sdlc-control-plane\"]: %s", hp.ConfigSnippet)
			}
			if got := srv.Headers["Authorization"]; got != "Bearer ${env:SDLC_AGENT_PAT}" {
				t.Fatalf("handoff (cursor) mcpServers[\"ai-sdlc-control-plane\"].headers.Authorization = %q, want %q", got, "Bearer ${env:SDLC_AGENT_PAT}")
			}
		}
		if !strings.HasPrefix(hp.CommandTemplate, tc.wantCmdPrefix) {
			t.Fatalf("handoff (%s) command_template = %q, want prefix %q", tc.agentType, hp.CommandTemplate, tc.wantCmdPrefix)
		}
		if !strings.Contains(hp.CommandTemplate, string(specNode.NodeID)) {
			t.Fatalf("handoff (%s) command_template missing node_id %s: %q", tc.agentType, specNode.NodeID, hp.CommandTemplate)
		}
		if strings.Contains(hp.ConfigSnippet, "pat_") || strings.Contains(hp.WorkBrief, "pat_") {
			t.Fatalf("handoff (%s) leaked plaintext pat_ token!", tc.agentType)
		}
		if hp.Title != "ALPHA-BILLING-SPEC" || hp.AggregateVersion != specNode.AggregateVersion {
			t.Fatalf("handoff node metadata mismatch: title=%q ver=%d", hp.Title, hp.AggregateVersion)
		}
		if len(hp.WhySummaries) == 0 || len(hp.Rules) == 0 || len(hp.CornerCases) == 0 {
			t.Fatalf("handoff missing why/rules/corner_cases: %+v", hp)
		}
		if len(hp.RelatedEdges) == 0 || hp.RelatedEdges[0].PeerNodeID != string(promiseNode.NodeID) {
			t.Fatalf("handoff missing related edge to promise %s: %+v", promiseNode.NodeID, hp.RelatedEdges)
		}
		if len(hp.Gates) == 0 || hp.Gates[0].GateDecisionID != string(gate1View.GateDecisionID) || hp.Gates[0].State != "active" {
			t.Fatalf("handoff missing Gate1 active status: %+v", hp.Gates)
		}
		if !strings.Contains(hp.WorkBrief, "ALPHA-BILLING-SPEC") || !strings.Contains(hp.WorkBrief, "99.95%") && !strings.Contains(hp.WorkBrief, "Why:") {
			// Ensure work_brief renders Why, Rules, and CornerCases
			t.Fatalf("handoff work_brief missing expected details: %s", hp.WorkBrief)
		}
		if !strings.Contains(hp.WorkBrief, "Rule: fail closed on missing ACL") || !strings.Contains(hp.WorkBrief, "Corner: stale upstream invalidates task run") {
			t.Fatalf("handoff work_brief missing rules/corner_cases: %s", hp.WorkBrief)
		}
	}
}

// @bdd-scenario S1MVP_S05_2
func TestS1MVP_S05_2_InvalidAgentType422AndCrossBUHandoff403(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S05_2",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_2_InvalidAgentType422AndCrossBUHandoff403",
		"fake",
		"本機測試 PostgreSQL 16 + HTTP API",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := setupP4Harness(t)
	alphaSpec := env.seedNode(t, "bu-alpha", "grp-alpha-core", "spec", "ALPHA-SPEC-S052", "Alpha spec summary", "usr-alpha-builder", identity.RoleBuilder)
	betaSecret := env.seedNode(t, "bu-beta", "grp-beta-core", "spec", "BETA-SECRET-HANDOFF-999", "Beta top secret summary", "usr-beta-builder", identity.RoleBuilder)

	builderJWT := env.loginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")

	// 1. PUT invalid agent_type -> 422 application/problem+json
	stInvalidPut, hdrInvalidPut, bodyInvalidPut := doBearerJSON(t, http.MethodPut, env.srv.URL+"/api/v1/me/agent-profile", builderJWT, nil, map[string]any{
		"agent_type": "unknown_bot",
	})
	// AC-ASSERT: S1MVP_S05_2 非法 agent_type 回傳 HTTP 422 application/problem+json
	if stInvalidPut != http.StatusUnprocessableEntity {
		t.Fatalf("PUT invalid agent_type status = %d, want 422, body=%s", stInvalidPut, string(bodyInvalidPut))
	}
	if !strings.Contains(hdrInvalidPut.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("PUT invalid agent_type Content-Type = %q, want application/problem+json", hdrInvalidPut.Get("Content-Type"))
	}

	// 2. GET handoff with ?agent_type=unknown_bot -> 422 application/problem+json
	stInvalidQuery, hdrInvalidQuery, bodyInvalidQuery := doBearerJSON(t, http.MethodGet, fmt.Sprintf("%s/api/v1/business-units/bu-alpha/decision-nodes/%s/handoff?agent_type=unknown_bot", env.srv.URL, alphaSpec.NodeID), builderJWT, nil, nil)
	if stInvalidQuery != http.StatusUnprocessableEntity {
		t.Fatalf("GET handoff invalid agent_type query status = %d, want 422, body=%s", stInvalidQuery, string(bodyInvalidQuery))
	}
	if !strings.Contains(hdrInvalidQuery.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("GET handoff invalid agent_type Content-Type = %q, want application/problem+json", hdrInvalidQuery.Get("Content-Type"))
	}

	// 3. Cross-BU handoff request (bu-alpha builder requests bu-beta node) -> 403 zero leak
	stCross, hdrCross, bodyCross := doBearerJSON(t, http.MethodGet, fmt.Sprintf("%s/api/v1/business-units/bu-beta/decision-nodes/%s/handoff", env.srv.URL, betaSecret.NodeID), builderJWT, nil, nil)
	// AC-ASSERT: S1MVP_S05_2 跨 BU 請求交接包回傳 HTTP 403 且零洩漏他部機密
	if stCross != http.StatusForbidden {
		t.Fatalf("cross-BU handoff status = %d, want 403, body=%s", stCross, string(bodyCross))
	}
	if !strings.Contains(hdrCross.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("cross-BU handoff Content-Type = %q, want application/problem+json", hdrCross.Get("Content-Type"))
	}
	if strings.Contains(string(bodyCross), "BETA-SECRET-HANDOFF-999") {
		t.Fatalf("cross-BU handoff leaked beta secret: %s", string(bodyCross))
	}
}

// @bdd-scenario S1MVP_S06_1
func TestS1MVP_S06_1_MCPReadToolsAndSpecProposeWithOwnerAttribution(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S06_1",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_1_MCPReadToolsAndSpecProposeWithOwnerAttribution",
		"fake",
		"本機測試 PostgreSQL 16 + HTTP /mcp JSON-RPC 請求",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := setupP4Harness(t)
	ctx := context.Background()

	promiseNode := env.seedActivePromise(t, "bu-alpha", "grp-alpha-core", "ALPHA-CORE-PROMISE-S061", "Alpha promise for MCP S06_1")
	existingSpec := env.seedNode(t, "bu-alpha", "grp-alpha-core", "spec", "ALPHA-EXISTING-SPEC-S061", "Existing spec snapshot target", "usr-alpha-builder", identity.RoleBuilder)
	env.openAndApproveGate(t, "bu-alpha", gate.Gate1, existingSpec.NodeID, existingSpec.AggregateVersion, map[string]string{
		"spec_manifest": "sha256:existing-spec-v1",
		"base_commit":   strings.Repeat("2", 40),
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	builderJWT := env.loginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")
	pat := env.mintPAT(t, builderJWT, "local-codex-agent", []string{"mcp:read", "mcp:write"})

	// 1. promise.read
	st1, rpc1, raw1 := callMCPTool(t, env.srv.URL, pat, "promise.read", map[string]any{
		"bu_id": "bu-alpha",
	})
	if st1 != http.StatusOK || rpc1.Error != nil || rpc1.Result == nil || rpc1.Result.IsError {
		t.Fatalf("promise.read failed: status=%d body=%s", st1, string(raw1))
	}
	var promiseOut appagent.PromiseReadResult
	if err := json.Unmarshal(rpc1.Result.StructuredContent, &promiseOut); err != nil {
		t.Fatalf("unmarshal promise.read structuredContent: %v", err)
	}
	if len(promiseOut.Promises) == 0 || promiseOut.Promises[0].NodeID != string(promiseNode.NodeID) || len(promiseOut.Promises[0].WhyRefs) == 0 {
		t.Fatalf("promise.read unexpected result: %+v", promiseOut)
	}

	// 2. goal.get_snapshot
	st2, rpc2, raw2 := callMCPTool(t, env.srv.URL, pat, "goal.get_snapshot", map[string]any{
		"bu_id":     "bu-alpha",
		"plan_link": fmt.Sprintf("bu://bu-alpha/nodes/%s", existingSpec.NodeID),
	})
	if st2 != http.StatusOK || rpc2.Error != nil || rpc2.Result == nil || rpc2.Result.IsError {
		t.Fatalf("goal.get_snapshot failed: status=%d body=%s", st2, string(raw2))
	}
	var snapOut appagent.NodeSnapshot
	if err := json.Unmarshal(rpc2.Result.StructuredContent, &snapOut); err != nil {
		t.Fatalf("unmarshal goal.get_snapshot structuredContent: %v", err)
	}
	if snapOut.NodeID != string(existingSpec.NodeID) || snapOut.AggregateVersion != 1 || len(snapOut.Rules) == 0 || len(snapOut.CornerCases) == 0 || len(snapOut.Gates) == 0 {
		t.Fatalf("goal.get_snapshot missing expected fields: %+v", snapOut)
	}

	// 3. spec.propose
	st3, rpc3, raw3 := callMCPTool(t, env.srv.URL, pat, "spec.propose", map[string]any{
		"bu_id":             "bu-alpha",
		"target_promise_id": string(promiseNode.NodeID),
		"node_type":         "spec",
		"initial_state":     "Proposed",
		"title":             "MCP-PROPOSED-SPEC-S061",
		"summary":           "Proposed by local agent over MCP",
		"rules":             []string{"Must pass independent TCA before evidence"},
		"corner_cases":      []string{"Reject when upstream promise is stale"},
		"why_refs": []map[string]any{{
			"source_type":         "doc",
			"snapshot_cas_digest": "sha256:" + strings.Repeat("d", 64),
			"source_id":           "spec-why-01",
			"summary":             "Aligns with ALPHA-CORE-PROMISE-S061",
		}},
		"spec_digest":     "sha256:" + strings.Repeat("e", 64),
		"base_commit":     strings.Repeat("a", 40),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        `"0"`,
		"idempotency_key": uuid.NewString(),
	})
	// AC-ASSERT: S1MVP_S06_1 spec.propose 建立 Proposed 節點與 Gate1 pending
	if st3 != http.StatusOK || rpc3.Error != nil || rpc3.Result == nil || rpc3.Result.IsError {
		t.Fatalf("spec.propose failed: status=%d body=%s", st3, string(raw3))
	}
	var propOut appagent.SpecProposeResult
	if err := json.Unmarshal(rpc3.Result.StructuredContent, &propOut); err != nil {
		t.Fatalf("unmarshal spec.propose structuredContent: %v", err)
	}
	if propOut.Node.LifecycleState != "Proposed" || propOut.Node.NodeID == "" {
		t.Fatalf("spec.propose node = %+v, want Proposed with non-empty node_id", propOut.Node)
	}
	if propOut.Edge.EdgeType != "implements" || propOut.Edge.TargetNodeID != string(promiseNode.NodeID) {
		t.Fatalf("spec.propose edge = %+v, want implements -> %s", propOut.Edge, promiseNode.NodeID)
	}
	if propOut.Gate.GateID != "Gate1" || propOut.Gate.State != "pending" || propOut.Gate.AuthorUserID != "usr-alpha-builder" {
		t.Fatalf("spec.propose gate = %+v, want Gate1 pending authored by usr-alpha-builder", propOut.Gate)
	}

	// 4. Directly verify DB events have actor_role='agent', actor_via='mcp', actor_owner_user_id='usr-alpha-builder' & VALID hash chain
	for _, agg := range []struct {
		aggType string
		aggID   string
	}{
		{decision.AggregateTypeDecisionNode, propOut.Node.NodeID},
		{decision.AggregateTypeImpactEdge, propOut.Edge.EdgeID},
		{gate.AggregateTypeGateDecision, propOut.Gate.GateDecisionID},
	} {
		evts, err := env.es.ListAggregateEvents(ctx, agg.aggType, agg.aggID)
		if err != nil || len(evts) == 0 {
			t.Fatalf("list events for %s/%s: len=%d err=%v", agg.aggType, agg.aggID, len(evts), err)
		}
		for _, ev := range evts {
			// AC-ASSERT: S1MVP_S06_1 events 紀錄 actor_role='agent', actor_via='mcp', actor_owner_user_id='usr-alpha-builder'
			if ev.Actor.Role != identity.RoleAgent || ev.Actor.Via != identity.ViaMCP || ev.Actor.OwnerUserID != "usr-alpha-builder" {
				t.Fatalf("event %s actor = %+v, want role=agent via=mcp owner=usr-alpha-builder", ev.EventID, ev.Actor)
			}
		}
	}

	chainRes, err := env.es.VerifyHashChain(ctx)
	if err != nil || !chainRes.Valid {
		t.Fatalf("VerifyHashChain valid=%v err=%v note=%s", chainRes.Valid, err, chainRes.FailureNote)
	}
}

// @bdd-scenario S1MVP_S06_2
func TestS1MVP_S06_2_MCPFailClosedCrossBUApproveGateMissingGate2AndStaleEvidence(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S06_2",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_2_MCPFailClosedCrossBUApproveGateMissingGate2AndStaleEvidence",
		"fake",
		"本機測試 PostgreSQL 16 + HTTP /mcp JSON-RPC 請求",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := setupP4Harness(t)
	ctx := context.Background()

	// Seed bu-beta secret
	betaPromise := env.seedActivePromise(t, "bu-beta", "grp-beta-core", "BETA-SECRET-MCP-888", "Beta confidential promise")

	// Seed bu-alpha nodes
	// (a) Active spec WITHOUT Gate2
	specNoGate2 := env.seedNode(t, "bu-alpha", "grp-alpha-core", "spec", "SPEC-NO-GATE2", "No Gate2", "usr-alpha-builder", identity.RoleBuilder)
	specNoGate2 = env.activateNodeViaGate(t, "bu-alpha", specNoGate2.NodeID, specNoGate2.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:no-g2",
		"base_commit":   strings.Repeat("3", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)

	// (b) Active spec with Gate2 at v1, then revised to v2 -> Gate2 version mismatch!
	specStaleGate2 := env.seedNode(t, "bu-alpha", "grp-alpha-core", "spec", "SPEC-VERSION-DRIFT-GATE2", "Gate2 v1 only", "usr-alpha-builder", identity.RoleBuilder)
	specStaleGate2 = env.activateNodeViaGate(t, "bu-alpha", specStaleGate2.NodeID, specStaleGate2.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:drift-g2-1",
		"base_commit":   strings.Repeat("4", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	env.openAndApproveGate(t, "bu-alpha", gate.Gate2, specStaleGate2.NodeID, specStaleGate2.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:drift-g2-1",
		"plan":                "plan-v1",
		"base_commit":         strings.Repeat("4", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp-read-write",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)
	// Revise specStaleGate2 so its version increments past Gate2's TargetAggregateVersion
	builderActor, _ := identity.NewActor("usr-alpha-builder", identity.RoleBuilder, identity.ViaWeb, "")
	newSum := "Revised summary bumping version without re-approving Gate2"
	if _, err := env.decSvc.ReviseNode(ctx, appdecision.ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          specStaleGate2.NodeID,
		ExpectedVersion: specStaleGate2.AggregateVersion,
		Summary:         &newSum,
		Actor:           builderActor,
	}); err != nil {
		t.Fatalf("revise specStaleGate2: %v", err)
	}

	// (c) Upstream node + downstream Active spec with Gate2 active & TCA active (will be marked Stale after goal.start)
	upstreamPlan := env.seedNode(t, "bu-alpha", "grp-alpha-core", "plan", "UPSTREAM-PLAN-FOR-STALE", "Upstream plan", "usr-alpha-builder", identity.RoleBuilder)
	specForStaleTest := env.seedNode(t, "bu-alpha", "grp-alpha-core", "spec", "SPEC-WILL-GO-STALE", "Spec with Gate2 and TCA", "usr-alpha-builder", identity.RoleBuilder)
	if _, err := env.decSvc.CreateImpactEdge(ctx, appdecision.CreateImpactEdgeCommand{
		BUID:            "bu-alpha",
		ExpectedVersion: 0,
		SourceNodeID:    specForStaleTest.NodeID,
		TargetNodeID:    upstreamPlan.NodeID,
		EdgeType:        "depends_on",
		Actor:           builderActor,
	}); err != nil {
		t.Fatalf("create depends_on edge: %v", err)
	}
	specForStaleTest = env.activateNodeViaGate(t, "bu-alpha", specForStaleTest.NodeID, specForStaleTest.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:stale-test",
		"base_commit":   strings.Repeat("5", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	g2ForStale := env.openAndApproveGate(t, "bu-alpha", gate.Gate2, specForStaleTest.NodeID, specForStaleTest.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:stale-test",
		"plan":                "plan-v1",
		"base_commit":         strings.Repeat("5", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp-read-write",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)
	env.openAndApproveGate(t, "bu-alpha", gate.GateTCA, specForStaleTest.NodeID, specForStaleTest.AggregateVersion, map[string]string{
		"gate2_approval":   string(g2ForStale.GateDecisionID),
		"base_commit":      strings.Repeat("5", 40),
		"oracle_surface":   "sha256:" + strings.Repeat("f", 64),
		"expected_red":     "sha256:" + strings.Repeat("1", 64),
		"negative_control": "sha256:" + strings.Repeat("2", 64),
		"mutation":         "sha256:" + strings.Repeat("3", 64),
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	// (d) Active spec with Gate2 active but NO TCA (for missing TCA check on submit_evidence & gate.request_approval)
	specMissingTCA := env.seedNode(t, "bu-alpha", "grp-alpha-core", "spec", "SPEC-NO-TCA", "Spec with Gate2 only", "usr-alpha-builder", identity.RoleBuilder)
	specMissingTCA = env.activateNodeViaGate(t, "bu-alpha", specMissingTCA.NodeID, specMissingTCA.AggregateVersion, gate.Gate1, map[string]string{
		"spec_manifest": "sha256:no-tca",
		"base_commit":   strings.Repeat("6", 40),
	}, "usr-alpha-builder", "usr-alpha-builder-2", identity.RoleBuilder)
	env.openAndApproveGate(t, "bu-alpha", gate.Gate2, specMissingTCA.NodeID, specMissingTCA.AggregateVersion, map[string]string{
		"spec_manifest":       "sha256:no-tca",
		"plan":                "plan-v1",
		"base_commit":         strings.Repeat("6", 40),
		"risk_policy":         "high",
		"permission_manifest": "mcp-read-write",
	}, "usr-alpha-builder", []identity.Role{identity.RoleBuilder}, "usr-alpha-builder-2", identity.RoleBuilder)

	// Open a pending Gate1 for HTTP PAT approve rejection check
	pendingGate := env.seedNode(t, "bu-alpha", "grp-alpha-core", "spec", "SPEC-PENDING-GATE", "Pending gate target", "usr-alpha-builder-2", identity.RoleBuilder)
	var pendingG1 auditstore.GateDecisionView
	if err := platform.NewTxManager(env.pool).WithinTx(ctx, func(txCtx context.Context) error {
		b2Actor, _ := identity.NewActor("usr-alpha-builder-2", identity.RoleBuilder, identity.ViaWeb, "")
		var err error
		pendingG1, err = env.gateSvc.OpenGateTx(txCtx, appgate.OpenGateCommand{
			BUID:                   "bu-alpha",
			ExpectedVersion:        0,
			GateID:                 string(gate.Gate1),
			TargetAggregateType:    decision.AggregateTypeDecisionNode,
			TargetAggregateID:      string(pendingGate.NodeID),
			TargetAggregateVersion: pendingGate.AggregateVersion,
			Bindings: []gate.BindingEntry{
				{Key: "spec_manifest", Kind: gate.BindingKindString, StringValue: "sha256:pending"},
				{Key: "base_commit", Kind: gate.BindingKindString, StringValue: strings.Repeat("7", 40)},
			},
			AuthorUserID: "usr-alpha-builder-2",
			Actor:        b2Actor,
			Principal: identity.Principal{
				UserID: "usr-alpha-builder-2",
				Roles:  []identity.Role{identity.RoleBuilder},
				BUIDs:  []string{"bu-alpha"},
				Groups: []string{"grp-alpha-core"},
			},
		})
		return err
	}); err != nil {
		t.Fatalf("open pending Gate1: %v", err)
	}

	builderJWT := env.loginAs(t, "dev.builder@example.com", "sub-alpha-builder", "Alex")
	pat := env.mintPAT(t, builderJWT, "local-agent-s062", []string{"mcp:read", "mcp:write"})

	// 1. Cross-BU reads fail closed with zero leak
	stCross1, rpcCross1, rawCross1 := callMCPTool(t, env.srv.URL, pat, "promise.read", map[string]any{"bu_id": "bu-beta"})
	if stCross1 != http.StatusOK || rpcCross1.Result == nil || !rpcCross1.Result.IsError {
		t.Fatalf("cross-BU promise.read should return tool error: status=%d body=%s", stCross1, string(rawCross1))
	}
	errTxt1 := mcpErrorText(rpcCross1)
	if strings.Contains(errTxt1, "not implemented") || strings.Contains(string(rawCross1), "BETA-SECRET-MCP-888") {
		t.Fatalf("cross-BU promise.read invalid error or leak: %s", string(rawCross1))
	}

	stCross2, rpcCross2, rawCross2 := callMCPTool(t, env.srv.URL, pat, "goal.get_snapshot", map[string]any{
		"bu_id":     "bu-beta",
		"plan_link": fmt.Sprintf("bu://bu-beta/nodes/%s", betaPromise.NodeID),
	})
	if stCross2 != http.StatusOK || rpcCross2.Result == nil || !rpcCross2.Result.IsError {
		t.Fatalf("cross-BU goal.get_snapshot should return tool error: status=%d body=%s", stCross2, string(rawCross2))
	}
	if strings.Contains(mcpErrorText(rpcCross2), "not implemented") || strings.Contains(string(rawCross2), "BETA-SECRET-MCP-888") {
		t.Fatalf("cross-BU goal.get_snapshot invalid error or leak: %s", string(rawCross2))
	}

	// 2. Attempting to approve Gate via MCP (unregistered gate.approve / gate.decide + invalid target_gate on gate.request_approval + HTTP PAT decide)
	beforeGateAttempt := countEvents(t, env.pool)
	_, rpcApprove, rawApprove := callMCPTool(t, env.srv.URL, pat, "gate.approve", map[string]any{
		"bu_id":            "bu-alpha",
		"gate_decision_id": string(pendingG1.GateDecisionID),
	})
	if rpcApprove.Error == nil && (rpcApprove.Result == nil || !rpcApprove.Result.IsError) {
		t.Fatalf("gate.approve must not succeed: %s", string(rawApprove))
	}

	_, rpcReqG2, rawReqG2 := callMCPTool(t, env.srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate2",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      string(specNoGate2.NodeID),
		"target_aggregate_version": specNoGate2.AggregateVersion,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings": map[string]string{
			"taskrun_snapshot":            "sha256:1",
			"implementation_evidence_set": "sha256:2",
			"required_check_manifest":     "sha256:3",
			"review_section":              "sha256:4",
			"oracle_surface":              "sha256:5",
		},
	})
	if rpcReqG2.Result == nil || !rpcReqG2.Result.IsError || strings.Contains(mcpErrorText(rpcReqG2), "not implemented") {
		t.Fatalf("gate.request_approval with non-Gate3 must fail closed cleanly: %s", string(rawReqG2))
	}

	stHTTPDecide, _, bodyHTTPDecide := doBearerJSON(t, http.MethodPost, fmt.Sprintf("%s/api/v1/business-units/bu-alpha/gates/%s/decisions", env.srv.URL, pendingG1.GateDecisionID), pat, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "agent PAT must be rejected",
	})
	if stHTTPDecide != http.StatusForbidden {
		t.Fatalf("PAT HTTP gate decide status = %d, want 403, body=%s", stHTTPDecide, string(bodyHTTPDecide))
	}
	if after := countEvents(t, env.pool); after != beforeGateAttempt {
		t.Fatalf("gate approval attempts mutated events table: before=%d after=%d", beforeGateAttempt, after)
	}

	// 3. goal.start without Gate2 active AND with stale-version Gate2 -> fail closed, 0 events
	beforeGoalStart := countEvents(t, env.pool)
	_, rpcNoG2, rawNoG2 := callMCPTool(t, env.srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(specNoGate2.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specNoGate2.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if rpcNoG2.Result == nil || !rpcNoG2.Result.IsError || strings.Contains(mcpErrorText(rpcNoG2), "not implemented") {
		t.Fatalf("goal.start without Gate2 must fail closed cleanly: %s", string(rawNoG2))
	}

	_, rpcDriftG2, rawDriftG2 := callMCPTool(t, env.srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(specStaleGate2.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specStaleGate2.AggregateVersion+1),
		"idempotency_key": uuid.NewString(),
	})
	if rpcDriftG2.Result == nil || !rpcDriftG2.Result.IsError || strings.Contains(mcpErrorText(rpcDriftG2), "not implemented") {
		t.Fatalf("goal.start with version-mismatched Gate2 must fail closed cleanly: %s", string(rawDriftG2))
	}
	if after := countEvents(t, env.pool); after != beforeGoalStart {
		t.Fatalf("rejected goal.start calls mutated events table: before=%d after=%d", beforeGoalStart, after)
	}

	// 4. Start valid task_run on specForStaleTest, then propagate Stale via upstream revision, then submit_evidence -> fail closed, 0 events
	stStartOK, rpcStartOK, rawStartOK := callMCPTool(t, env.srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       fmt.Sprintf("bu://bu-alpha/nodes/%s", specForStaleTest.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specForStaleTest.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if stStartOK != http.StatusOK || rpcStartOK.Error != nil || rpcStartOK.Result == nil || rpcStartOK.Result.IsError {
		t.Fatalf("goal.start setup for stale test failed: status=%d body=%s", stStartOK, string(rawStartOK))
	}
	var trStale appagent.TaskRunPayloadV1
	if err := json.Unmarshal(rpcStartOK.Result.StructuredContent, &trStale); err != nil {
		t.Fatalf("unmarshal TaskRunPayloadV1: %v", err)
	}

	// Revise upstreamPlan -> specForStaleTest becomes Stale
	upSummary := "Upstream plan changed, downstream must freeze"
	if _, err := env.decSvc.ReviseNode(ctx, appdecision.ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          upstreamPlan.NodeID,
		ExpectedVersion: upstreamPlan.AggregateVersion,
		Summary:         &upSummary,
		Actor:           builderActor,
	}); err != nil {
		t.Fatalf("revise upstream plan: %v", err)
	}
	staleView, err := env.decSvc.GetNode(ctx, "bu-alpha", specForStaleTest.NodeID)
	if err != nil || staleView.LifecycleState != decision.StateStale {
		t.Fatalf("expected specForStaleTest to be Stale, got state=%s err=%v", staleView.LifecycleState, err)
	}

	beforeStaleSubmit := countEvents(t, env.pool)
	_, rpcStaleEv, rawStaleEv := callMCPTool(t, env.srv.URL, pat, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            trStale.TaskRunID,
		"target_node_id":        string(specForStaleTest.NodeID),
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("a", 40),
		"pr_ref":                "PR-101",
		"oracle_surface_digest": "sha256:" + strings.Repeat("b", 64),
	})
	if rpcStaleEv.Result == nil || !rpcStaleEv.Result.IsError || strings.Contains(mcpErrorText(rpcStaleEv), "not implemented") {
		t.Fatalf("taskrun.submit_evidence on Stale node must fail closed cleanly: %s", string(rawStaleEv))
	}
	if after := countEvents(t, env.pool); after != beforeStaleSubmit {
		t.Fatalf("stale taskrun.submit_evidence mutated events table: before=%d after=%d", beforeStaleSubmit, after)
	}

	// Also verify Active node without TCA active cannot submit_evidence or request Gate3
	stStartNoTCA, rpcStartNoTCA, rawStartNoTCA := callMCPTool(t, env.srv.URL, pat, "goal.start", map[string]any{
		"bu_id":           "bu-alpha",
		"plan_link":       string(specMissingTCA.NodeID),
		"owner_user_id":   "usr-alpha-builder",
		"if_match":        fmt.Sprintf(`"%d"`, specMissingTCA.AggregateVersion),
		"idempotency_key": uuid.NewString(),
	})
	if stStartNoTCA != http.StatusOK || rpcStartNoTCA.Error != nil || rpcStartNoTCA.Result == nil || rpcStartNoTCA.Result.IsError {
		t.Fatalf("goal.start on specMissingTCA failed: status=%d body=%s", stStartNoTCA, string(rawStartNoTCA))
	}
	var trNoTCA appagent.TaskRunPayloadV1
	if err := json.Unmarshal(rpcStartNoTCA.Result.StructuredContent, &trNoTCA); err != nil {
		t.Fatalf("unmarshal trNoTCA: %v", err)
	}

	beforeNoTCA := countEvents(t, env.pool)
	_, rpcNoTCAEv, rawNoTCAEv := callMCPTool(t, env.srv.URL, pat, "taskrun.submit_evidence", map[string]any{
		"bu_id":                 "bu-alpha",
		"taskrun_id":            trNoTCA.TaskRunID,
		"owner_user_id":         "usr-alpha-builder",
		"if_match":              `"1"`,
		"idempotency_key":       uuid.NewString(),
		"commit_sha":            strings.Repeat("c", 40),
		"pr_ref":                "PR-102",
		"oracle_surface_digest": "sha256:" + strings.Repeat("d", 64),
	})
	if rpcNoTCAEv.Result == nil || !rpcNoTCAEv.Result.IsError || strings.Contains(mcpErrorText(rpcNoTCAEv), "not implemented") {
		t.Fatalf("taskrun.submit_evidence without TCA must fail closed cleanly: %s", string(rawNoTCAEv))
	}

	_, rpcNoTCAG3, rawNoTCAG3 := callMCPTool(t, env.srv.URL, pat, "gate.request_approval", map[string]any{
		"bu_id":                    "bu-alpha",
		"target_gate":              "Gate3",
		"target_aggregate_type":    "task_run",
		"target_aggregate_id":      trNoTCA.TaskRunID,
		"target_aggregate_version": 1,
		"owner_user_id":            "usr-alpha-builder",
		"if_match":                 `"0"`,
		"idempotency_key":          uuid.NewString(),
		"bindings": map[string]string{
			"taskrun_snapshot":            "sha256:1",
			"implementation_evidence_set": "sha256:2",
			"required_check_manifest":     "sha256:3",
			"review_section":              "sha256:4",
			"oracle_surface":              "sha256:5",
		},
	})
	if rpcNoTCAG3.Result == nil || !rpcNoTCAG3.Result.IsError || strings.Contains(mcpErrorText(rpcNoTCAG3), "not implemented") {
		t.Fatalf("gate.request_approval without TCA must fail closed cleanly: %s", string(rawNoTCAG3))
	}
	if after := countEvents(t, env.pool); after != beforeNoTCA {
		t.Fatalf("missing TCA calls mutated events table: before=%d after=%d", beforeNoTCA, after)
	}
}
