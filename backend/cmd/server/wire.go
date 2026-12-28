package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	httpclientstd "github.com/slam0504/go-ddd-adapters/httpclient/std"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	"github.com/slam0504/go-ddd-adapters/transport/http/stdlib/health"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	adapteragent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/directory"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/llm"
	mcpadapter "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/mcp"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/oidc"
	adapterops "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/opsfeedback"
	adapterplanai "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/planai"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/policy"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	appattachment "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/attachment"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/authsvc"
	appcollab "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/collab"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appdiscussion "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/discussion"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	appmeeting "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/meeting"
	appops "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/ops"
	appplan "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/plan"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/agent"
	portsoidc "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/oidc"
	"github.com/slam0504/ai-sdlc-team-platform/backend/migrations"
)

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

	txMgr := pgxdb.NewTxManager(pool)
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
		httpCli, err := httpclientstd.New(httpclientstd.WithTimeout(10 * time.Second))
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

	planRepo := postgres.NewPlanRepository(pool)
	planDelegationRepo := postgres.NewPlanDelegationRepository(pool)
	planAIReg, activePlanAI, err := adapterplanai.BuildRegistry(adapterplanai.ConfigFromEnv(os.Getenv))
	if err != nil {
		return nil, fmt.Errorf("server: build planai registry: %w", err)
	}
	reentrantTxMgr := reentrantTxManager{base: txMgr}
	planSvc := appplan.NewService(reentrantTxMgr, planRepo, planRepo, knowledgeIndex, planAIReg, activePlanAI, platform.NewULIDGenerator())
	applySvc := appplan.NewApplyService(reentrantTxMgr, planRepo, planRepo, decSvc, gateSvc)
	delegationSvc := appplan.NewDelegationService(appplan.DelegationServiceConfig{
		TxManager:      reentrantTxMgr,
		PlanRepo:       planRepo,
		DelegationRepo: planDelegationRepo,
		SnapshotStore:  planDelegationRepo,
		GateReader:     planDelegationRepo,
		DecisionRepo:   decRepo,
		EventStore:     es,
		ProfileStore:   profileStore,
		TokenStore:     authStore,
		PlanRenderer:   planHandoffRendererAdapter{inner: adapteragent.NewRenderer()},
		IDGen:          platform.NewULIDGenerator(),
		MCPEndpoint:    cfg.MCPEndpoint,
		GateRepo:       gateRepo,
	})
	planLocker := func(txCtx context.Context, buID, planID string) error {
		_, err := pgxdb.Executor(txCtx, pool).Exec(
			txCtx,
			`SELECT pg_advisory_xact_lock(hashtext($1))`,
			"plan:"+buID+":"+planID,
		)
		return err
	}
	planSvc.WithPlanReopenHook(delegationSvc.MarkStaleOnPlanReopen).WithPlanTxLocker(planLocker)
	delegationSvc.WithPlanTxLocker(planLocker)
	delegationAdvancer := appplan.NewDelegationAdvancer(appplan.DelegationAdvancerConfig{
		TxManager:      reentrantTxMgr,
		DelegationRepo: planDelegationRepo,
		SnapshotStore:  planDelegationRepo,
		EventStore:     es,
		IDGen:          platform.NewULIDGenerator(),
	})
	delegationSvc.WithReconciler(delegationAdvancer)

	opsRepo := adapterops.NewPostgresRepository(pool)
	if cfg.AppEnv == "development" {
		if err := adapterops.SeedOperationsFeedback(ctx, opsRepo); err != nil {
			return nil, fmt.Errorf("server: seed operations feedback: %w", err)
		}
	}
	opsSvc := appops.NewService(opsRepo, appops.NewPlanServiceCreator(planSvc))
	discussionRepo := postgres.NewDiscussionRepository(pool)
	discussionSvc := appdiscussion.NewService(discussionRepo, decRepo, platform.NewULIDGenerator())
	agentSvc.WithDiscussionStore(discussionRepo)
	agentSvc.WithPlanDelegation(planRepo, planDelegationRepo, planDelegationRepo)
	agentSvc.WithDelegationAdvancer(delegationAdvancer)
	attachmentRepo := postgres.NewAttachmentRepository(pool)
	attachmentSvc := appattachment.NewService(attachmentRepo, decRepo, platform.NewULIDGenerator())
	meetingRepo := postgres.NewMeetingRepository(pool)
	meetingSvc := appmeeting.NewService(meetingRepo, collabSvc, decRepo, platform.NewULIDGenerator())
	stage2Handler := httpapi.NewStage2Handler(httpapi.Stage2HandlerConfig{
		TxManager:     txMgr,
		PlanSvc:       planSvc,
		ApplySvc:      applySvc,
		OpsSvc:        opsSvc,
		GateSvc:       gateSvc,
		DiscussionSvc: discussionSvc,
		AttachmentSvc: attachmentSvc,
		MeetingSvc:    meetingSvc,
		DelegationSvc: delegationSvc,
		Snapshots:     planRepo,
		IdemStore:     idem,
		Authorizer:    authorizer,
		Resolver:      httpapi.ContextPrincipalResolver{},
	})

	healthReg := &health.Registry{}
	healthReg.MustRegister(platform.DBHealthCheck(pool))

	mux := http.NewServeMux()
	mux.Handle("/healthz", healthReg.LivenessHandler())
	mux.Handle("/readyz", healthReg.ReadinessHandler())
	mux.HandleFunc("GET /api/v1/health", newAPIHealthHandler(pool, activeProvider, defaultModel))

	humanControlPlaneMux := http.NewServeMux()
	decHandler.RegisterRoutes(humanControlPlaneMux)
	gateHandler.RegisterRoutes(humanControlPlaneMux)
	collabHandler.RegisterRoutes(humanControlPlaneMux)
	stage2Handler.RegisterRoutes(humanControlPlaneMux)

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

type reentrantTxManager struct {
	base database.TxManager
}

func (m reentrantTxManager) WithinTx(ctx context.Context, fn database.TxFunc) error {
	if tx, ok := pgxdb.TxFromContext(ctx); ok && tx != nil {
		return fn(ctx)
	}
	return m.base.WithinTx(ctx, fn)
}

type planHandoffRendererAdapter struct {
	inner *adapteragent.Renderer
}

func (a planHandoffRendererAdapter) RenderPlanHandoff(profile agent.Profile, in appplan.PlanHandoffInput, mcpEndpoint string, now time.Time) (appplan.PlanHandoffPackage, error) {
	pkg, err := a.inner.RenderPlanHandoff(profile, adapteragent.PlanHandoffInput{
		BUID:            in.BUID,
		PlanID:          in.PlanID,
		DelegationID:    in.DelegationID,
		SnapshotVersion: in.SnapshotVersion,
		Title:           in.Title,
		Goal:            in.Goal,
		AppliedNodeIDs:  in.AppliedNodeIDs,
		Nodes:           in.Nodes,
	}, mcpEndpoint, now)
	if err != nil {
		return appplan.PlanHandoffPackage{}, err
	}
	return appplan.PlanHandoffPackage{
		AgentType:       pkg.AgentType,
		ConfigFileName:  pkg.ConfigFileName,
		ConfigSnippet:   pkg.ConfigSnippet,
		CommandTemplate: pkg.CommandTemplate,
		BUID:            pkg.BUID,
		PlanID:          pkg.PlanID,
		DelegationID:    pkg.DelegationID,
		SnapshotVersion: pkg.SnapshotVersion,
		Title:           pkg.Title,
		Goal:            pkg.Goal,
		AppliedNodeIDs:  pkg.AppliedNodeIDs,
		MCPEndpoint:     pkg.MCPEndpoint,
		OutputFormat:    pkg.OutputFormat,
		WorkBrief:       pkg.WorkBrief,
		GeneratedAt:     pkg.GeneratedAt,
	}, nil
}
