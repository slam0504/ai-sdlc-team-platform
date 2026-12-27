package httpharness

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	httpclientstd "github.com/slam0504/go-ddd-adapters/httpclient/std"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	adapteragent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/directory"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/llm"
	mcpadapter "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/mcp"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/oidc"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/policy"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/authsvc"
	appcollab "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/collab"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/llmprovider"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

// RepoRoot returns the absolute path to the repository root.
func RepoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatalf("resolve caller path")
	}
	root, err := filepath.Abs(filepath.Join(filepath.Dir(file), "..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

type serverConfig struct {
	httpTimeout    time.Duration
	useHeaderAuth  bool
	loadMockDir    bool
	loadGateMatrix bool
	customMatrix   *gate.PolicyMatrix
	mountDecision  bool
	mountGate      bool
	mountCollab    bool
	mountAgentMCP  bool
	idemOverride   func(auditstore.IdempotencyStore) auditstore.IdempotencyStore
	llmRegistry    llmprovider.Registry
	activeProvider string
	defaultModel   string
}

// Option customizes ServerEnv construction.
type Option func(*serverConfig)

func WithHTTPTimeout(d time.Duration) Option {
	return func(c *serverConfig) { c.httpTimeout = d }
}

func WithHeaderAuth(enable bool) Option {
	return func(c *serverConfig) { c.useHeaderAuth = enable }
}

func WithMockDirectory(enable bool) Option {
	return func(c *serverConfig) { c.loadMockDir = enable }
}

func WithPolicyMatrix(m gate.PolicyMatrix) Option {
	return func(c *serverConfig) { c.customMatrix = &m }
}

func WithGateRoutes(enable bool) Option {
	return func(c *serverConfig) { c.mountGate = enable }
}

func WithIdemOverride(fn func(auditstore.IdempotencyStore) auditstore.IdempotencyStore) Option {
	return func(c *serverConfig) { c.idemOverride = fn }
}

func WithLLM(registry llmprovider.Registry, activeProvider, defaultModel string) Option {
	return func(c *serverConfig) {
		c.mountCollab = true
		c.llmRegistry = registry
		c.activeProvider = activeProvider
		c.defaultModel = defaultModel
	}
}

func WithAgentMCP(enable bool) Option {
	return func(c *serverConfig) { c.mountAgentMCP = enable }
}

// ServerEnv bundles an isolated Postgres schema, HTTP test server, and wired services.
type ServerEnv struct {
	Pool        *pgxpool.Pool
	Srv         *httptest.Server
	Mux         *http.ServeMux
	FakeOIDC    *FakeOIDCServer
	TxManager   database.TxManager
	ES          *postgres.EventStore
	IdemStore   auditstore.IdempotencyStore
	DecRepo     *postgres.DecisionRepository
	GateRepo    *postgres.GateRepository
	AuthStore   *postgres.AuthStore
	DecSvc      *appdecision.Service
	GateSvc     *appgate.Service
	AuthSvc     *authsvc.Service
	AgentSvc    *appagent.Service
	AuthHandler *httpapi.AuthHandler
	Authorizer  *authz.Authorizer
	JWTSecret   []byte
	Issuer      string
}

func SetupServer(t *testing.T, opts ...Option) *ServerEnv {
	t.Helper()
	cfg := serverConfig{
		httpTimeout:    5 * time.Second,
		loadMockDir:    true,
		loadGateMatrix: true,
		mountDecision:  true,
		mountGate:      true,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	pool := testutil.NewTestDB(t)
	txMgr := pgxdb.NewTxManager(pool)
	es := postgres.NewEventStore(pool)
	var idem auditstore.IdempotencyStore = postgres.NewIdempotencyStore(pool)
	if cfg.idemOverride != nil {
		idem = cfg.idemOverride(idem)
	}
	decRepo := postgres.NewDecisionRepository(pool)
	gateRepo := postgres.NewGateRepository(pool)
	authStore := postgres.NewAuthStore(pool)
	profileStore := postgres.NewAgentProfileStore(pool)

	root := RepoRoot(t)
	var matrix gate.PolicyMatrix
	if cfg.customMatrix != nil {
		matrix = *cfg.customMatrix
	} else if cfg.loadGateMatrix {
		var err error
		matrix, err = policy.LoadGateMatrix(filepath.Join(root, "policy", "gate-signoff-matrix.yaml"))
		if err != nil {
			t.Fatalf("load gate matrix: %v", err)
		}
	}
	if cfg.loadMockDir {
		if err := directory.LoadMockDirectory(context.Background(), filepath.Join(root, "seed", "mock_directory.yaml"), authStore, decRepo); err != nil {
			t.Fatalf("load mock directory: %v", err)
		}
	}

	mux := http.NewServeMux()
	srv := httptest.NewUnstartedServer(mux)
	srv.Start()
	t.Cleanup(srv.Close)

	ulidGen := platform.NewULIDGenerator()
	decSvc := appdecision.NewService(txMgr, es, decRepo, ulidGen, idgen.UUIDv4())
	gateSvc := appgate.NewService(txMgr, es, gateRepo, decRepo, authStore, matrix, ulidGen, idgen.UUIDv4())
	authorizer := authz.NewAuthorizer(matrix)

	env := &ServerEnv{
		Pool:       pool,
		Srv:        srv,
		Mux:        mux,
		TxManager:  txMgr,
		ES:         es,
		IdemStore:  idem,
		DecRepo:    decRepo,
		GateRepo:   gateRepo,
		AuthStore:  authStore,
		DecSvc:     decSvc,
		GateSvc:    gateSvc,
		Authorizer: authorizer,
		JWTSecret:  []byte("stage1-mvp-test-jwt-secret-key-at-least-32-bytes"),
		Issuer:     "https://sdlc-control-plane.local",
	}

	if cfg.useHeaderAuth {
		resolver := HeaderPrincipalResolver{}
		if cfg.mountDecision {
			httpapi.NewDecisionHandler(decSvc, idem, resolver).RegisterRoutes(mux)
		}
		if cfg.mountGate {
			httpapi.NewGateHandler(gateSvc, idem, authorizer, resolver).RegisterRoutes(mux)
		}
		return env
	}

	fakeOIDC := NewFakeOIDCServer(t)
	httpCli, err := httpclientstd.New(httpclientstd.WithTimeout(cfg.httpTimeout))
	if err != nil {
		t.Fatalf("new http client: %v", err)
	}
	oidcCli, err := oidc.NewClient(oidc.Config{
		IssuerURL:    fakeOIDC.Srv.URL,
		ClientID:     fakeOIDC.ClientID,
		ClientSecret: fakeOIDC.ClientSec,
		RedirectURL:  srv.URL + "/api/v1/auth/google/callback",
		HTTPClient:   httpCli,
	})
	if err != nil {
		t.Fatalf("new oidc client: %v", err)
	}
	jwtVerifier, err := platform.NewHMACJWTVerifier(env.JWTSecret, env.Issuer)
	if err != nil {
		t.Fatalf("new hmac jwt verifier: %v", err)
	}
	authSvc := authsvc.NewService(authsvc.Config{
		TxManager:     txMgr,
		Directory:     authStore,
		Tokens:        authStore,
		OIDC:          oidcCli,
		Authorizer:    authorizer,
		JWTVerifier:   jwtVerifier,
		SessionSigner: platform.NewHMACSessionSigner(env.JWTSecret, env.Issuer),
		Issuer:        env.Issuer,
		SessionTTL:    2 * time.Hour,
		IDGen:         ulidGen,
	})
	authHandler, err := httpapi.NewAuthHandler(authSvc, httpapi.AuthHandlerConfig{
		DevMockLogin: false,
		AppEnv:       "test",
		CookieSecret: []byte("stage1-mvp-test-cookie-secret-32bytes!"),
	})
	if err != nil {
		t.Fatalf("new auth handler: %v", err)
	}

	env.FakeOIDC = fakeOIDC
	env.AuthSvc = authSvc
	env.AuthHandler = authHandler

	authHandler.RegisterRoutes(mux)

	if cfg.mountDecision || cfg.mountGate {
		apiProtectedMux := http.NewServeMux()
		if cfg.mountDecision {
			httpapi.NewDecisionHandler(decSvc, idem, httpapi.ContextPrincipalResolver{}).RegisterRoutes(apiProtectedMux)
		}
		if cfg.mountGate {
			httpapi.NewGateHandler(gateSvc, idem, authorizer, httpapi.ContextPrincipalResolver{}).RegisterRoutes(apiProtectedMux)
		}
		mux.Handle("/api/v1/business-units/", authHandler.AuthMiddleware(apiProtectedMux))
		mux.Handle("/api/v1/audit/", authHandler.AuthMiddleware(apiProtectedMux))
	}
	if cfg.mountCollab {
		knowledgeIndex := postgres.NewKnowledgeIndex(pool)
		collabSvc := appcollab.NewService(knowledgeIndex, cfg.llmRegistry, cfg.activeProvider, cfg.defaultModel)
		httpapi.NewCollabHandler(collabSvc, httpapi.ContextPrincipalResolver{}).RegisterProtectedRoutes(mux, authHandler.AuthMiddleware)
	}
	if cfg.mountAgentMCP {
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
			ulidGen,
			srv.URL+"/mcp",
		).WithDiscussionStore(postgres.NewDiscussionRepository(pool))
		env.AgentSvc = agentSvc
		httpapi.NewAgentHandler(agentSvc, httpapi.ContextPrincipalResolver{}).RegisterProtectedRoutes(mux, authHandler.AuthMiddleware)
		mux.Handle("/mcp", mcpadapter.NewHTTPHandler(authSvc, agentSvc))
	}

	return env
}

// SetupAuthGateServer constructs an OIDC + Auth + Decision + Gate test server.
func SetupAuthGateServer(t *testing.T, httpTimeout time.Duration, opts ...Option) *ServerEnv {
	t.Helper()
	allOpts := append([]Option{WithHTTPTimeout(httpTimeout)}, opts...)
	return SetupServer(t, allOpts...)
}

// SetupDecisionServer constructs a HeaderPrincipalResolver Decision (+ optional Gate) test server.
func SetupDecisionServer(t *testing.T, opts ...Option) *ServerEnv {
	t.Helper()
	allOpts := append([]Option{
		WithHeaderAuth(true),
		WithMockDirectory(false),
		WithGateRoutes(false),
	}, opts...)
	return SetupServer(t, allOpts...)
}

// SetupCollabServer constructs an OIDC + Auth + Collab test server.
func SetupCollabServer(t *testing.T, registry llmprovider.Registry, activeProvider, defaultModel string) *ServerEnv {
	t.Helper()
	return SetupServer(t,
		func(c *serverConfig) {
			c.mountDecision = false
			c.mountGate = false
		},
		WithLLM(registry, activeProvider, defaultModel),
	)
}

// SetupAgentMCPServer constructs an OIDC + Auth + Decision + Gate + Agent + MCP test server.
func SetupAgentMCPServer(t *testing.T) *ServerEnv {
	t.Helper()
	return SetupServer(t, WithAgentMCP(true))
}

// MountCollabWithEnv rebuilds a mux with Auth + Collab configured from envMap.
func (e *ServerEnv) MountCollabWithEnv(t *testing.T, envMap map[string]string) *http.ServeMux {
	t.Helper()
	cfg := llm.ConfigFromEnv(func(k string) string { return envMap[k] })
	reg, activeProvider, defaultModel, err := llm.BuildRegistry(cfg)
	if err != nil {
		t.Fatalf("BuildRegistry: %v", err)
	}
	knowledgeIndex := postgres.NewKnowledgeIndex(e.Pool)
	collabSvc := appcollab.NewService(knowledgeIndex, reg, activeProvider, defaultModel)
	collabHandler := httpapi.NewCollabHandler(collabSvc, httpapi.ContextPrincipalResolver{})

	mux := http.NewServeMux()
	e.AuthHandler.RegisterRoutes(mux)
	collabHandler.RegisterProtectedRoutes(mux, e.AuthHandler.AuthMiddleware)
	return mux
}

func (e *ServerEnv) TestJWTForUser(t *testing.T, userID, email string, roles, buIDs []string) string {
	t.Helper()
	now := time.Now().UTC()
	tok, err := platform.SignHS256Token(e.JWTSecret, jwt.MapClaims{
		"iss":    e.Issuer,
		"sub":    userID,
		"email":  email,
		"roles":  roles,
		"bu_ids": buIDs,
		"epoch":  1,
		"iat":    now.Unix(),
		"exp":    now.Add(1 * time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign test jwt: %v", err)
	}
	return tok
}

func (e *ServerEnv) OIDCLogin(t *testing.T, id FakeOIDCIdentity) (int, http.Header, []byte) {
	t.Helper()
	e.FakeOIDC.SetUser(id)
	return e.OIDCLoginRaw(t)
}

func (e *ServerEnv) OIDCLoginRaw(t *testing.T) (int, http.Header, []byte) {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar: %v", err)
	}
	cli := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	resp, err := cli.Get(e.Srv.URL + "/api/v1/auth/google/login")
	if err != nil {
		t.Fatalf("oidc login request: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read login callback body: %v", err)
	}
	return resp.StatusCode, resp.Header, body
}

func (e *ServerEnv) LoginAs(t *testing.T, email, sub, name string) string {
	t.Helper()
	st, _, body := e.OIDCLogin(t, FakeOIDCIdentity{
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
		t.Fatalf("expected non-empty access_token for %s", email)
	}
	return out.AccessToken
}

func (e *ServerEnv) MintPAT(t *testing.T, jwtToken, name string, scopes []string) string {
	t.Helper()
	payload := map[string]any{"name": name}
	if scopes != nil {
		payload["scopes"] = scopes
	}
	st, _, body := DoBearerJSON(t, http.MethodPost, e.Srv.URL+"/api/v1/me/tokens", jwtToken, nil, payload)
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
