package mcp_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	adapteragent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/agentbridge"
	mcpadapter "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/mcp"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/authsvc"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

func TestMCPHandler_AuthMiddlewareEnforcesPATOnlyAndRejectsPlatformAdmin(t *testing.T) {
	pool := testutil.NewTestDB(t)
	ctx := context.Background()

	txMgr := pgxdb.NewTxManager(pool)
	es := postgres.NewEventStore(pool)
	idem := postgres.NewIdempotencyStore(pool)
	decRepo := postgres.NewDecisionRepository(pool)
	gateRepo := postgres.NewGateRepository(pool)
	authStore := postgres.NewAuthStore(pool)
	profileStore := postgres.NewAgentProfileStore(pool)

	if err := authStore.UpsertUser(ctx, identity.DirectoryUser{
		UserID:          "usr-mcp-admin",
		Email:           "mcp.admin@example.com",
		DisplayName:     "Admin",
		Roles:           []identity.Role{identity.RolePlatformAdmin},
		BUIDs:           []string{"bu-alpha"},
		Groups:          []string{"grp-alpha-core"},
		RevocationEpoch: 1,
	}); err != nil {
		t.Fatalf("upsert admin: %v", err)
	}
	adminPAT := "pat_mcp_admin_" + strings.Repeat("1", 32)
	sum := sha256.Sum256([]byte(adminPAT))
	if err := authStore.Create(ctx, identity.AgentTokenMeta{
		TokenID:     "tok-mcp-admin",
		OwnerUserID: "usr-mcp-admin",
		Name:        "admin",
		Scopes:      []string{"mcp:read"},
		ExpiresAt:   time.Now().UTC().Add(time.Hour),
	}, hex.EncodeToString(sum[:])); err != nil {
		t.Fatalf("create admin pat: %v", err)
	}

	jwtSecret := []byte(strings.Repeat("s", 32))
	jwtVerifier, _ := platform.NewHMACJWTVerifier(jwtSecret, "test-iss")
	authSvc := authsvc.NewService(authsvc.Config{
		TxManager:     txMgr,
		Directory:     authStore,
		Tokens:        authStore,
		JWTVerifier:   jwtVerifier,
		SessionSigner: platform.NewHMACSessionSigner(jwtSecret, "test-iss"),
		Issuer:        "test-iss",
		IDGen:         platform.NewULIDGenerator(),
	})

	matrix := gate.PolicyMatrix{DefaultDecision: "deny", Rules: map[gate.GateID]gate.PolicyRule{}}
	decSvc := appdecision.NewService(txMgr, es, decRepo, platform.NewULIDGenerator(), idgen.UUIDv4())
	gateSvc := appgate.NewService(txMgr, es, gateRepo, decRepo, authStore, matrix, platform.NewULIDGenerator(), idgen.UUIDv4())
	agentSvc := appagent.NewService(profileStore, adapteragent.NewRenderer(), txMgr, es, idem, decRepo, gateRepo, decSvc, gateSvc, platform.NewULIDGenerator(), "http://localhost/mcp")

	h := mcpadapter.NewHTTPHandler(authSvc, agentSvc)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	postMCP := func(authz string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		if authz != "" {
			req.Header.Set("Authorization", authz)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("post mcp: %v", err)
		}
		resp.Body.Close()
		return resp
	}

	if r := postMCP(""); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing auth status = %d, want 401", r.StatusCode)
	}
	if r := postMCP("Bearer eyJhbGciOiJIUzI1NiJ9.e30.abc"); r.StatusCode != http.StatusUnauthorized {
		t.Fatalf("non-pat token status = %d, want 401", r.StatusCode)
	}
	if r := postMCP("Bearer " + adminPAT); r.StatusCode != http.StatusForbidden {
		t.Fatalf("platform_admin PAT status = %d, want 403", r.StatusCode)
	}
}
