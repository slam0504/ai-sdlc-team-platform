package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/slam0504/go-ddd-core/bootstrap"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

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
	portsoidc "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/oidc"
	"github.com/slam0504/ai-sdlc-team-platform/backend/migrations"
)

const (
	defaultDevDatabaseURL  = "postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable"
	defaultDevJWTSecret    = "dev-only-insecure-jwt-secret-change-me-32b"
	defaultDevCookieSecret = "dev-only-insecure-cookie-secret-key-32b"
	defaultIssuer          = "https://sdlc-control-plane.local"
)

// ServerConfig holds runtime configuration loaded from environment variables.
type ServerConfig struct {
	AppEnv          string
	HTTPAddr        string
	DatabaseURL     string
	JWTSecret       []byte
	CookieSecret    []byte
	JWTIssuer       string
	DevMockLogin    bool
	CookieSecure    bool
	OIDCIssuerURL   string
	OIDCClientID    string
	OIDCClientSec   string
	OIDCRedirectURL string
	GateMatrixPath  string
	SeedDirPath     string
	MockEmailAlias  string
	MCPEndpoint     string
	LLMConfig       llm.Config
}

// LoadServerConfigFromEnv parses and validates runtime configuration using getenv.
func LoadServerConfigFromEnv(getenv func(string) string) (ServerConfig, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	appEnv := strings.ToLower(strings.TrimSpace(getenv("APP_ENV")))
	if appEnv == "" {
		appEnv = "development"
	}
	switch appEnv {
	case "development", "test", "staging", "production":
	default:
		return ServerConfig{}, fmt.Errorf("invalid APP_ENV %q: must be one of development, test, staging, production", appEnv)
	}
	isProd := appEnv == "production"
	isStrictEnv := appEnv == "staging" || appEnv == "production"

	httpAddr := strings.TrimSpace(getenv("HTTP_ADDR"))
	if httpAddr == "" {
		if port := strings.TrimSpace(getenv("PORT")); port != "" {
			httpAddr = ":" + strings.TrimPrefix(port, ":")
		} else {
			httpAddr = ":8080"
		}
	}

	dbURL := strings.TrimSpace(getenv("DATABASE_URL"))
	if dbURL == "" {
		if isProd {
			return ServerConfig{}, errors.New("DATABASE_URL is required in production")
		}
		dbURL = defaultDevDatabaseURL
	}

	jwtSecret := strings.TrimSpace(getenv("JWT_SECRET"))
	if jwtSecret == "" {
		if isStrictEnv {
			return ServerConfig{}, fmt.Errorf("JWT_SECRET (>= 32 bytes) is required in %s", appEnv)
		}
		jwtSecret = defaultDevJWTSecret
	}
	if len(jwtSecret) < 32 {
		return ServerConfig{}, errors.New("JWT_SECRET must be at least 32 bytes")
	}

	cookieSecret := strings.TrimSpace(getenv("COOKIE_SECRET"))
	if cookieSecret == "" {
		if isStrictEnv {
			return ServerConfig{}, fmt.Errorf("COOKIE_SECRET (>= 32 bytes) is required in %s", appEnv)
		}
		cookieSecret = defaultDevCookieSecret
	}
	if len(cookieSecret) < 32 {
		return ServerConfig{}, errors.New("COOKIE_SECRET must be at least 32 bytes")
	}

	jwtIssuer := strings.TrimSpace(getenv("JWT_ISSUER"))
	if jwtIssuer == "" {
		jwtIssuer = defaultIssuer
	}

	devMockLogin := false
	if !isStrictEnv {
		rawDev := strings.ToLower(strings.TrimSpace(getenv("DEV_MOCK_LOGIN")))
		devMockLogin = rawDev == "" || rawDev == "true" || rawDev == "1"
	}

	cookieSecure := strings.EqualFold(strings.TrimSpace(getenv("COOKIE_SECURE")), "true") || isStrictEnv

	gateMatrixPath := strings.TrimSpace(getenv("GATE_MATRIX_PATH"))
	if gateMatrixPath == "" {
		gateMatrixPath = resolveExistingPath("policy/gate-signoff-matrix.yaml", "../policy/gate-signoff-matrix.yaml", "../../policy/gate-signoff-matrix.yaml")
	}
	seedDirPath := strings.TrimSpace(getenv("SEED_DIRECTORY_PATH"))
	if seedDirPath == "" {
		seedDirPath = resolveExistingPath("seed/mock_directory.yaml", "../seed/mock_directory.yaml", "../../seed/mock_directory.yaml")
	}

	mcpEndpoint := strings.TrimSpace(getenv("MCP_ENDPOINT"))
	if mcpEndpoint == "" {
		mcpEndpoint = "http://localhost:8080/mcp"
	}

	return ServerConfig{
		AppEnv:          appEnv,
		HTTPAddr:        httpAddr,
		DatabaseURL:     dbURL,
		JWTSecret:       []byte(jwtSecret),
		CookieSecret:    []byte(cookieSecret),
		JWTIssuer:       jwtIssuer,
		DevMockLogin:    devMockLogin,
		CookieSecure:    cookieSecure,
		OIDCIssuerURL:   strings.TrimSpace(getenv("OIDC_ISSUER_URL")),
		OIDCClientID:    strings.TrimSpace(getenv("OIDC_CLIENT_ID")),
		OIDCClientSec:   strings.TrimSpace(getenv("OIDC_CLIENT_SECRET")),
		OIDCRedirectURL: strings.TrimSpace(getenv("OIDC_REDIRECT_URL")),
		GateMatrixPath:  gateMatrixPath,
		SeedDirPath:     seedDirPath,
		MockEmailAlias:  strings.TrimSpace(getenv("MOCK_EMAIL_ALIASES")),
		MCPEndpoint:     mcpEndpoint,
		LLMConfig:       llm.ConfigFromEnv(getenv),
	}, nil
}

// BuildServerHandler wires migrations, seeds, services, HTTP routes, health checks, and MCP gateway.
func BuildServerHandler(ctx context.Context, pool *pgxpool.Pool, cfg ServerConfig) (http.Handler, error) {
	if pool == nil {
		return nil, errors.New("server: pgxpool must not be nil")
	}
	if err := migrations.ApplyAll(ctx, pool); err != nil {
		return nil, err
	}

	matrix, err := policy.LoadGateMatrix(cfg.GateMatrixPath)
	if err != nil {
		return nil, fmt.Errorf("server: load gate matrix: %w", err)
	}

	txMgr := platform.NewTxManager(pool)
	es := postgres.NewEventStore(pool)
	idem := postgres.NewIdempotencyStore(pool)
	decRepo := postgres.NewDecisionRepository(pool)
	gateRepo := postgres.NewGateRepository(pool)
	knowledgeIndex := postgres.NewKnowledgeIndex(pool)
	profileStore := postgres.NewAgentProfileStore(pool)

	aliases := directory.ParseEmailAliases(cfg.MockEmailAlias)
	authStore := postgres.NewAuthStore(pool, postgres.WithEmailAliases(aliases))
	if err := directory.LoadMockDirectory(ctx, cfg.SeedDirPath, authStore, decRepo); err != nil {
		return nil, fmt.Errorf("server: load mock directory: %w", err)
	}

	llmReg, activeProvider, defaultModel, err := llm.BuildRegistry(cfg.LLMConfig)
	if err != nil {
		return nil, fmt.Errorf("server: build llm registry: %w", err)
	}

	var oidcCli portsoidc.Client
	if cfg.OIDCIssuerURL != "" && cfg.OIDCClientID != "" {
		httpCli, err := platform.NewHTTPClient(10 * time.Second)
		if err != nil {
			return nil, fmt.Errorf("server: build oidc http client: %w", err)
		}
		oidcCli, err = oidc.NewClient(oidc.Config{
			IssuerURL:    cfg.OIDCIssuerURL,
			ClientID:     cfg.OIDCClientID,
			ClientSecret: cfg.OIDCClientSec,
			RedirectURL:  cfg.OIDCRedirectURL,
			HTTPClient:   httpCli,
		})
		if err != nil {
			return nil, fmt.Errorf("server: build oidc client: %w", err)
		}
	}

	jwtVerifier, err := platform.NewHMACJWTVerifier(cfg.JWTSecret, cfg.JWTIssuer)
	if err != nil {
		return nil, fmt.Errorf("server: build jwt verifier: %w", err)
	}
	authorizer := authz.NewAuthorizer(matrix)

	authSvc := authsvc.NewService(authsvc.Config{
		TxManager:     txMgr,
		Directory:     authStore,
		Tokens:        authStore,
		OIDC:          oidcCli,
		Authorizer:    authorizer,
		JWTVerifier:   jwtVerifier,
		SessionSigner: platform.NewHMACSessionSigner(cfg.JWTSecret, cfg.JWTIssuer),
		Issuer:        cfg.JWTIssuer,
		SessionTTL:    24 * time.Hour,
		IDGen:         platform.NewULIDGenerator(),
	})

	decSvc := appdecision.NewService(txMgr, es, decRepo, platform.NewULIDGenerator(), idgen.UUIDv4())
	gateSvc := appgate.NewService(txMgr, es, gateRepo, decRepo, authStore, matrix, platform.NewULIDGenerator(), idgen.UUIDv4())
	collabSvc := appcollab.NewService(knowledgeIndex, llmReg, activeProvider, defaultModel)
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
		cfg.MCPEndpoint,
	)

	authHandler, err := httpapi.NewAuthHandler(authSvc, httpapi.AuthHandlerConfig{
		DevMockLogin:             cfg.DevMockLogin,
		AppEnv:                   cfg.AppEnv,
		CookieSecret:             cfg.CookieSecret,
		CookieSecure:             cfg.CookieSecure,
		AllowInsecureDevDefaults: cfg.AppEnv == "development" || cfg.AppEnv == "test",
	})
	if err != nil {
		return nil, fmt.Errorf("server: init auth handler: %w", err)
	}
	decHandler := httpapi.NewDecisionHandler(decSvc, idem, httpapi.ContextPrincipalResolver{})
	gateHandler := httpapi.NewGateHandler(gateSvc, idem, authorizer, httpapi.ContextPrincipalResolver{})
	collabHandler := httpapi.NewCollabHandler(collabSvc, httpapi.ContextPrincipalResolver{})
	agentHandler := httpapi.NewAgentHandler(agentSvc, httpapi.ContextPrincipalResolver{})

	healthReg := platform.NewHealthRegistry(platform.DBHealthCheck(pool))

	mux := http.NewServeMux()
	mux.Handle("/healthz", healthReg.LivenessHandler())
	mux.Handle("/readyz", healthReg.ReadinessHandler())
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{
				"status":       "unhealthy",
				"database":     "disconnected",
				"llm_provider": activeProvider,
				"llm_model":    defaultModel,
				"error":        "database ping failed",
			})
			return
		}
		var userCount, buCount int64
		if err := pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM directory_users`).Scan(&userCount); err != nil {
			writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{
				"status":       "unhealthy",
				"database":     "error",
				"llm_provider": activeProvider,
				"llm_model":    defaultModel,
			})
			return
		}
		if err := pool.QueryRow(r.Context(), `SELECT COUNT(*) FROM business_units_projection`).Scan(&buCount); err != nil {
			writeJSONStatus(w, http.StatusServiceUnavailable, map[string]any{
				"status":       "unhealthy",
				"database":     "error",
				"llm_provider": activeProvider,
				"llm_model":    defaultModel,
			})
			return
		}
		writeJSONStatus(w, http.StatusOK, map[string]any{
			"status":                "ok",
			"database":              "connected",
			"seeded_users":          userCount,
			"seeded_business_units": buCount,
			"llm_provider":          activeProvider,
			"llm_model":             defaultModel,
		})
	})

	humanControlPlaneMux := http.NewServeMux()
	decHandler.RegisterRoutes(humanControlPlaneMux)
	gateHandler.RegisterRoutes(humanControlPlaneMux)
	collabHandler.RegisterRoutes(humanControlPlaneMux)

	agentAwareMux := http.NewServeMux()
	agentHandler.RegisterRoutes(agentAwareMux)

	humanControlPlaneHandler := authHandler.AuthMiddleware(rejectAgentOnHumanControlPlane(humanControlPlaneMux))
	agentAwareHandler := authHandler.AuthMiddleware(agentAwareMux)

	authHandler.RegisterRoutes(mux)
	mux.Handle("GET /api/v1/business-units", agentAwareHandler)
	mux.Handle("GET /api/v1/me/agent-profile", agentAwareHandler)
	mux.Handle("PUT /api/v1/me/agent-profile", agentAwareHandler)
	mux.Handle("GET /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/handoff", agentAwareHandler)
	mux.Handle("/api/v1/business-units/", humanControlPlaneHandler)
	mux.Handle("/api/v1/audit/", humanControlPlaneHandler)
	mux.Handle("/api/v1/collab/", humanControlPlaneHandler)
	mux.Handle("/mcp", mcpadapter.NewHTTPHandler(authSvc, agentSvc))

	return mux, nil
}

func rejectAgentOnHumanControlPlane(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, ok := httpapi.PrincipalFromContext(r.Context())
		if ok && principal.IsAgent {
			httpapi.WriteProblem(w, r, errorsx.New(
				errorsx.CodeForbidden,
				"agent tokens must access project data via /mcp or authorized handoff endpoints",
			))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func resolveExistingPath(candidates ...string) string {
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			abs, err := filepath.Abs(c)
			if err == nil {
				return abs
			}
			return c
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}

func writeJSONStatus(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func run(ctx context.Context) error {
	cfg, err := LoadServerConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	log := platform.NewLogger(slog.LevelInfo)

	var pool *pgxpool.Pool
	var rootHandler http.Handler

	app := bootstrap.New(bootstrap.Options{
		Logger:          log,
		ShutdownTimeout: 15 * time.Second,
	})

	app.Use(bootstrap.ModuleFunc{
		ModuleName: "postgres-and-routes",
		StartFn: func(startCtx context.Context, _ *bootstrap.App) error {
			p, err := pgxpool.New(startCtx, cfg.DatabaseURL)
			if err != nil {
				return fmt.Errorf("connect postgres: %w", err)
			}
			if err := p.Ping(startCtx); err != nil {
				p.Close()
				return fmt.Errorf("ping postgres: %w", err)
			}
			h, err := BuildServerHandler(startCtx, p, cfg)
			if err != nil {
				p.Close()
				return err
			}
			pool = p
			rootHandler = h
			return nil
		},
		StopFn: func(context.Context) error {
			if pool != nil {
				pool.Close()
			}
			return nil
		},
	})

	app.Use(bootstrap.ModuleFunc{
		ModuleName: "http-server",
		StartFn: func(startCtx context.Context, a *bootstrap.App) error {
			srv := platform.NewHTTPServer(cfg.HTTPAddr, rootHandler, log)
			a.Set("http.server", srv)
			return srv.Module().Start(startCtx, a)
		},
		StopFn: func(stopCtx context.Context) error {
			if v, ok := app.Get("http.server"); ok {
				if srv, ok := v.(interface{ Module() bootstrap.ModuleFunc }); ok {
					return srv.Module().Stop(stopCtx)
				}
			}
			return nil
		},
	})

	return app.Run(ctx)
}

func main() {
	if err := run(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "server exited with error: %v\n", err)
		os.Exit(1)
	}
}
