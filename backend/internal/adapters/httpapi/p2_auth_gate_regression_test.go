package httpapi_test

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/directory"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/policy"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/authsvc"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	portsdir "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/directory"
	portsoidc "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/oidc"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

type stubOIDCClient struct{}

func (stubOIDCClient) StartAuth(_ context.Context, state, codeVerifier string) (portsoidc.AuthStartResult, error) {
	return portsoidc.AuthStartResult{
		AuthURL:      "https://accounts.google.com/o/oauth2/v2/auth?state=" + state,
		State:        state,
		CodeVerifier: codeVerifier,
	}, nil
}

func (stubOIDCClient) ExchangeAndVerify(context.Context, string, string) (portsoidc.OIDCClaims, error) {
	return portsoidc.OIDCClaims{}, nil
}

func TestP2_B2_AuthHandlerCookieSecretAndSecureFlag(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)
	jwtSecret := []byte("stage1-mvp-p2-regression-jwt-secret-32-bytes")
	authSvc := authsvc.NewService(authsvc.Config{
		TxManager:     platform.NewTxManager(env.pool),
		Directory:     env.authStore,
		Tokens:        env.authStore,
		OIDC:          stubOIDCClient{},
		SessionSigner: platform.NewHMACSessionSigner(jwtSecret, env.issuer),
		Issuer:        env.issuer,
		IDGen:         platform.NewULIDGenerator(),
	})

	// Production without secret -> error even if AllowInsecureDevDefaults is true
	if _, err := httpapi.NewAuthHandler(authSvc, httpapi.AuthHandlerConfig{
		AppEnv:                   "production",
		AllowInsecureDevDefaults: true,
	}); err == nil {
		t.Fatalf("expected NewAuthHandler to fail in production without CookieSecret")
	}

	// Production with short secret (<32 bytes) -> error
	if _, err := httpapi.NewAuthHandler(authSvc, httpapi.AuthHandlerConfig{
		AppEnv:       "production",
		CookieSecret: []byte("too-short"),
	}); err == nil {
		t.Fatalf("expected NewAuthHandler to fail with short CookieSecret")
	}

	// Non-production without AllowInsecureDevDefaults and without secret -> error
	if _, err := httpapi.NewAuthHandler(authSvc, httpapi.AuthHandlerConfig{
		AppEnv: "development",
	}); err == nil {
		t.Fatalf("expected NewAuthHandler to fail when CookieSecret missing and AllowInsecureDevDefaults=false")
	}

	// Non-production with AllowInsecureDevDefaults=true -> succeeds and sets Secure=false over plain HTTP
	devHandler, err := httpapi.NewAuthHandler(authSvc, httpapi.AuthHandlerConfig{
		AppEnv:                   "development",
		AllowInsecureDevDefaults: true,
	})
	if err != nil {
		t.Fatalf("expected NewAuthHandler to allow explicit dev defaults: %v", err)
	}
	devMux := http.NewServeMux()
	devHandler.RegisterRoutes(devMux)

	recDevHTTP := httptest.NewRecorder()
	devMux.ServeHTTP(recDevHTTP, httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/login?format=json", nil))
	if recDevHTTP.Code != http.StatusOK {
		t.Fatalf("dev login start status=%d body=%s", recDevHTTP.Code, recDevHTTP.Body.String())
	}
	devCookies := recDevHTTP.Result().Cookies()
	if len(devCookies) == 0 || devCookies[0].Secure {
		t.Fatalf("expected PKCE cookie Secure=false on plain dev HTTP, got %+v", devCookies)
	}

	// X-Forwarded-Proto=https forces Secure=true even in development
	recDevHTTPS := httptest.NewRecorder()
	reqHTTPS := httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/login?format=json", nil)
	reqHTTPS.Header.Set("X-Forwarded-Proto", "https")
	devMux.ServeHTTP(recDevHTTPS, reqHTTPS)
	if cookies := recDevHTTPS.Result().Cookies(); len(cookies) == 0 || !cookies[0].Secure {
		t.Fatalf("expected PKCE cookie Secure=true with X-Forwarded-Proto=https, got %+v", cookies)
	}

	// r.TLS != nil forces Secure=true
	recDevTLS := httptest.NewRecorder()
	reqTLS := httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/login?format=json", nil)
	reqTLS.TLS = &tls.ConnectionState{}
	devMux.ServeHTTP(recDevTLS, reqTLS)
	if cookies := recDevTLS.Result().Cookies(); len(cookies) == 0 || !cookies[0].Secure {
		t.Fatalf("expected PKCE cookie Secure=true with TLS, got %+v", cookies)
	}

	// AppEnv=production forces Secure=true even without TLS/X-Forwarded-Proto
	prodHandler, err := httpapi.NewAuthHandler(authSvc, httpapi.AuthHandlerConfig{
		AppEnv:       "production",
		CookieSecret: []byte("prod-pkce-cookie-secret-at-least-32-bytes"),
	})
	if err != nil {
		t.Fatalf("NewAuthHandler prod: %v", err)
	}
	prodMux := http.NewServeMux()
	prodHandler.RegisterRoutes(prodMux)

	recProd := httptest.NewRecorder()
	prodMux.ServeHTTP(recProd, httptest.NewRequest(http.MethodGet, "/api/v1/auth/google/login?format=json", nil))
	if recProd.Code != http.StatusOK {
		t.Fatalf("prod login start status=%d body=%s", recProd.Code, recProd.Body.String())
	}
	if cookies := recProd.Result().Cookies(); len(cookies) == 0 || !cookies[0].Secure {
		t.Fatalf("expected PKCE cookie Secure=true in production, got %+v", cookies)
	}
}

func TestP2_B3_B4_BUOwnerDisableScopeSeedProtectAndRevokePATs(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)

	// Create a bu_owner scoped ONLY to bu-alpha, plus a cross-BU user (bu-alpha + bu-beta)
	if err := env.authStore.UpsertUser(context.Background(), identity.DirectoryUser{
		UserID:          "usr-alpha-only-owner",
		Email:           "alpha.owner@example.com",
		DisplayName:     "Alpha Only Owner",
		Roles:           []identity.Role{identity.RoleBUOwner},
		BUIDs:           []string{"bu-alpha"},
		Groups:          []string{"grp-alpha-core"},
		RevocationEpoch: 1,
	}); err != nil {
		t.Fatalf("upsert alpha owner: %v", err)
	}
	if err := env.authStore.UpsertUser(context.Background(), identity.DirectoryUser{
		UserID:          "usr-cross-bu-user",
		Email:           "cross.bu@example.com",
		DisplayName:     "Cross BU User",
		Roles:           []identity.Role{identity.RoleBuilder},
		BUIDs:           []string{"bu-alpha", "bu-beta"},
		Groups:          []string{"grp-alpha-core", "grp-beta-core"},
		RevocationEpoch: 1,
	}); err != nil {
		t.Fatalf("upsert cross bu user: %v", err)
	}

	alphaOwnerJWT := env.testJWTForUser(t, "usr-alpha-only-owner", "alpha.owner@example.com", []string{"bu_owner"}, []string{"bu-alpha"})
	alphaBuilderJWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})

	// 1. B3: bu-alpha owner CANNOT disable bu-beta user, cross-BU user, or zero-BU user
	for _, targetID := range []string{"usr-beta-builder", "usr-cross-bu-user", "usr-no-bu-guest"} {
		st, _, body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/admin/users/"+targetID+"/disable", alphaOwnerJWT, nil, nil)
		if st != http.StatusForbidden {
			t.Fatalf("bu-alpha owner disabling %s status = %d, want 403, body=%s", targetID, st, string(body))
		}
		u, err := env.authStore.LookupByUserID(context.Background(), targetID)
		if err != nil {
			t.Fatalf("lookup %s: %v", targetID, err)
		}
		if u.Disabled {
			t.Fatalf("target %s should remain enabled after rejected disable", targetID)
		}
	}

	// 2. B4: Mint PAT for usr-alpha-builder, verify valid -> same-BU bu_owner disables -> PAT returns 401 -> reload seed -> still disabled & old PAT still 401!
	st, _, patBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/me/tokens", alphaBuilderJWT, nil, map[string]any{
		"name": "pre-disable-pat",
	})
	if st != http.StatusCreated {
		t.Fatalf("mint PAT status=%d body=%s", st, string(patBody))
	}
	var minted struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(patBody, &minted); err != nil {
		t.Fatalf("unmarshal pat: %v", err)
	}
	st, _, _ = doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", minted.Token, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("PAT before disable status = %d, want 200", st)
	}

	st, _, disBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/admin/users/usr-alpha-builder/disable", alphaOwnerJWT, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("same-BU owner disable status = %d, want 200, body=%s", st, string(disBody))
	}

	// Reload mock directory seed -> disabled MUST stay true!
	if err := directory.LoadMockDirectory(context.Background(), "../../../../seed/mock_directory.yaml", env.authStore, nil); err != nil {
		t.Fatalf("reload mock directory: %v", err)
	}
	uAfterSeed, err := env.authStore.LookupByUserID(context.Background(), "usr-alpha-builder")
	if err != nil {
		t.Fatalf("lookup after seed reload: %v", err)
	}
	if !uAfterSeed.Disabled {
		t.Fatalf("usr-alpha-builder became re-enabled after seed reload!")
	}
	st, _, _ = doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", minted.Token, nil, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("old PAT after disable+seed reload status = %d, want 401", st)
	}

	// Even if disabled is manually cleared in DB, old PAT remains revoked (revoked_at IS NOT NULL)
	if _, err := env.pool.Exec(context.Background(), `UPDATE directory_users SET disabled = FALSE WHERE user_id = 'usr-alpha-builder'`); err != nil {
		t.Fatalf("manually re-enable in db: %v", err)
	}
	st, _, _ = doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", minted.Token, nil, nil)
	if st != http.StatusUnauthorized {
		t.Fatalf("old PAT issued before disable must stay 401 even if user re-enabled, got %d", st)
	}
}

func TestP2_B5_B6_B7_S1_S3_GateAuthorVersionBindingsMultiRoleAndExpiry(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)

	// Add multi-role user [platform_admin, builder]
	if err := env.authStore.UpsertUser(context.Background(), identity.DirectoryUser{
		UserID:          "usr-multi-admin-builder",
		Email:           "multi.ab@example.com",
		DisplayName:     "Multi Admin+Builder",
		Roles:           []identity.Role{identity.RolePlatformAdmin, identity.RoleBuilder},
		BUIDs:           []string{"bu-alpha"},
		Groups:          []string{"grp-alpha-core"},
		RevocationEpoch: 1,
	}); err != nil {
		t.Fatalf("upsert multi-role user: %v", err)
	}

	builder1JWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	builder2JWT := env.testJWTForUser(t, "usr-alpha-builder-2", "dev2.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	opsJWT := env.testJWTForUser(t, "usr-ops-release", "ops.release@example.com", []string{"operations"}, []string{"bu-alpha", "bu-beta"})
	ownerJWT := env.testJWTForUser(t, "usr-uria-owner", "uria.buowner@example.com", []string{"bu_owner"}, []string{"bu-alpha", "bu-beta"})
	multiAdminBuilderJWT := env.testJWTForUser(t, "usr-multi-admin-builder", "multi.ab@example.com", []string{"platform_admin", "builder"}, []string{"bu-alpha"})

	actorA, err := identity.NewActor("usr-alpha-builder", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("actorA: %v", err)
	}
	specNode, err := env.decSvc.CreateNode(context.Background(), appdecision.CreateNodeCommand{
		BUID:                  "bu-alpha",
		NodeType:              "spec",
		Title:                 "Spec For Trusted Author Test",
		Summary:               "Builder A proposes, Ops opens Gate1",
		OwnerUserID:           "usr-alpha-builder",
		OwnerRole:             "builder",
		ActivePayingCustomers: 3,
		Actor:                 actorA,
	})
	if err != nil {
		t.Fatalf("create specNode: %v", err)
	}
	nodeID := string(specNode.NodeID)

	// B6: Opening Gate1 with wrong target version -> 409
	st, _, verMismatchBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "Gate1",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      nodeID,
		"target_aggregate_version": 99,
		"bindings": map[string]any{
			"spec_manifest": "sha256:s1",
			"base_commit":   "abc123",
		},
	})
	if st != http.StatusConflict {
		t.Fatalf("wrong target version status = %d, want 409, body=%s", st, string(verMismatchBody))
	}

	// B6: Opening Gate1 missing required binding -> 422
	st, _, missingBindBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "Gate1",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      nodeID,
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"spec_manifest": "sha256:s1",
		},
	})
	if st != http.StatusUnprocessableEntity {
		t.Fatalf("missing required binding status = %d, want 422, body=%s", st, string(missingBindBody))
	}

	// B6: drop_paying_customer with mismatched affected_paying_customer_count (2 != 3) -> 422
	st, _, badCountBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "drop_paying_customer",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      nodeID,
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"promise_version_digest":         "sha256:p1",
			"affected_paying_customer_count": 2,
			"customer_migration_plan_digest": "sha256:m1",
			"why_context_snapshot":           "sha256:w1",
		},
	})
	if st != http.StatusUnprocessableEntity {
		t.Fatalf("mismatched affected_paying_customer_count status = %d, want 422, body=%s", st, string(badCountBody))
	}

	// B6: Incompatible target type (role_grant targeting decision_node) -> 422
	st, _, badTargetBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      nodeID,
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:j1",
		},
	})
	if st != http.StatusUnprocessableEntity {
		t.Fatalf("incompatible target type status = %d, want 422, body=%s", st, string(badTargetBody))
	}

	// R2-B3: Integer 0 replacing string binding -> 422 INVALID_BINDING_TYPE
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{
			name: "drop_paying_customer integer customer_migration_plan_digest",
			body: map[string]any{
				"gate_id":                  "drop_paying_customer",
				"target_aggregate_type":    "decision_node",
				"target_aggregate_id":      nodeID,
				"target_aggregate_version": 1,
				"bindings": map[string]any{
					"promise_version_digest":         "sha256:p1",
					"affected_paying_customer_count": 3,
					"customer_migration_plan_digest": 0,
					"why_context_snapshot":           "sha256:w1",
				},
			},
		},
		{
			name: "Gate1 integer spec_manifest",
			body: map[string]any{
				"gate_id":                  "Gate1",
				"target_aggregate_type":    "decision_node",
				"target_aggregate_id":      nodeID,
				"target_aggregate_version": 1,
				"bindings": map[string]any{
					"spec_manifest": 0,
					"base_commit":   "abc123",
				},
			},
		},
		{
			name: "drop_paying_customer string affected_paying_customer_count",
			body: map[string]any{
				"gate_id":                  "drop_paying_customer",
				"target_aggregate_type":    "decision_node",
				"target_aggregate_id":      nodeID,
				"target_aggregate_version": 1,
				"bindings": map[string]any{
					"promise_version_digest":         "sha256:p1",
					"affected_paying_customer_count": "3",
					"customer_migration_plan_digest": "sha256:m1",
					"why_context_snapshot":           "sha256:w1",
				},
			},
		},
	} {
		st, _, typeErrBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		}, tc.body)
		if st != http.StatusUnprocessableEntity {
			t.Fatalf("%s status = %d, want 422, body=%s", tc.name, st, string(typeErrBody))
		}
		var pd map[string]any
		_ = json.Unmarshal(typeErrBody, &pd)
		if pd["code"] != "INVALID_BINDING_TYPE" {
			t.Fatalf("%s problem code = %v, want INVALID_BINDING_TYPE, body=%s", tc.name, pd["code"], string(typeErrBody))
		}
	}

	// R2-B2: Unsupported targets without authoritative tables in Stage 1 (erasure_request, task_run) -> 422 UNSUPPORTED_TARGET_AGGREGATE_TYPE
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{
			name: "data_erasure targeting erasure_request",
			body: map[string]any{
				"gate_id":                  "data_erasure",
				"target_aggregate_type":    "erasure_request",
				"target_aggregate_id":      "erasure-req-001",
				"target_aggregate_version": 1,
				"bindings": map[string]any{
					"erasure_request_id": "erasure-req-001",
					"subject_key_id":     "key-001",
					"legal_basis_digest": "sha256:gdpr-17",
				},
			},
		},
		{
			name: "TCA targeting task_run",
			body: map[string]any{
				"gate_id":                  "TCA",
				"target_aggregate_type":    "task_run",
				"target_aggregate_id":      "task-run-001",
				"target_aggregate_version": 1,
				"bindings": map[string]any{
					"gate2_approval":   "gate-2-001",
					"base_commit":      "abc123",
					"oracle_surface":   "sha256:o1",
					"expected_red":     "sha256:r1",
					"negative_control": "sha256:n1",
					"mutation":         "sha256:m1",
				},
			},
		},
	} {
		st, _, unsupBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		}, tc.body)
		if st != http.StatusUnprocessableEntity {
			t.Fatalf("%s status = %d, want 422, body=%s", tc.name, st, string(unsupBody))
		}
		var pd map[string]any
		_ = json.Unmarshal(unsupBody, &pd)
		if pd["code"] != "UNSUPPORTED_TARGET_AGGREGATE_TYPE" {
			t.Fatalf("%s problem code = %v, want UNSUPPORTED_TARGET_AGGREGATE_TYPE, body=%s", tc.name, pd["code"], string(unsupBody))
		}
	}

	// B5: Operations opens Gate1 on Builder A's node -> AuthorUserID MUST be Builder A
	st, _, openBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "Gate1",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      nodeID,
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"spec_manifest": "sha256:s1",
			"base_commit":   "abc123",
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("ops open Gate1 status=%d body=%s", st, string(openBody))
	}
	var opened map[string]any
	if err := json.Unmarshal(openBody, &opened); err != nil {
		t.Fatalf("unmarshal opened Gate1: %v", err)
	}
	if opened["author_user_id"] != "usr-alpha-builder" {
		t.Fatalf("opened Gate1 author_user_id = %v, want usr-alpha-builder", opened["author_user_id"])
	}
	g1ID := opened["gate_decision_id"].(string)

	// B5: Builder A attempts to approve Gate1 opened by Ops -> 403 Forbidden
	st, _, selfApproveBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+g1ID+"/decisions", builder1JWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "author self-approve attempt",
	})
	if st != http.StatusForbidden {
		t.Fatalf("Builder A approving Gate1 opened by Ops status = %d, want 403, body=%s", st, string(selfApproveBody))
	}

	// B7: Multi-role [platform_admin, builder] attempts to approve Gate1 (even specifying approver_role="builder") -> 403
	for _, reqBody := range []map[string]any{
		{"decision": "approve", "note": "default role"},
		{"decision": "approve", "approver_role": "builder", "note": "explicit builder role"},
	} {
		st, _, multiBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+g1ID+"/decisions", multiAdminBuilderJWT, map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": uuid.NewString(),
		}, reqBody)
		if st != http.StatusForbidden {
			t.Fatalf("multi-role [platform_admin, builder] on Gate1 (%v) status = %d, want 403, body=%s", reqBody, st, string(multiBody))
		}
	}

	// S1: Peer builder2 sends mfa_verified=true in JSON body without MFA claim in auth context -> recorded MFAVerified MUST be false
	st, _, appBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+g1ID+"/decisions", builder2JWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision":     "approve",
		"mfa_verified": true,
		"note":         "peer builder approval",
	})
	if st != http.StatusOK {
		t.Fatalf("peer builder2 approve status=%d body=%s", st, string(appBody))
	}
	var approvedGate struct {
		State     string `json:"state"`
		Approvals []struct {
			MFAVerified bool `json:"mfa_verified"`
		} `json:"approvals"`
	}
	if err := json.Unmarshal(appBody, &approvedGate); err != nil {
		t.Fatalf("unmarshal approvedGate: %v", err)
	}
	if approvedGate.State != "active" || len(approvedGate.Approvals) != 1 || approvedGate.Approvals[0].MFAVerified {
		t.Fatalf("expected active gate with server-derived mfa_verified=false, got %+v", approvedGate)
	}

	// S3: FindLatestActiveGate ignores expired active gate
	if _, found, err := env.gateRepo.FindLatestActiveGate(context.Background(), "bu-alpha", nodeID, gate.Gate1); err != nil || !found {
		t.Fatalf("FindLatestActiveGate before expiry: found=%v err=%v", found, err)
	}
	if _, err := env.pool.Exec(context.Background(), `UPDATE gate_decisions_projection SET expires_at = NOW() - INTERVAL '1 hour' WHERE gate_decision_id = $1`, g1ID); err != nil {
		t.Fatalf("expire gate in db: %v", err)
	}
	if _, found, err := env.gateRepo.FindLatestActiveGate(context.Background(), "bu-alpha", nodeID, gate.Gate1); err != nil || found {
		t.Fatalf("FindLatestActiveGate after expiry should return found=false, got found=%v err=%v", found, err)
	}

	// R2-B2: role_grant trusted target & version checks
	// 1. Non-existent target user -> 404
	st, _, rgNotFoundBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-does-not-exist",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-does-not-exist",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:just-404",
		},
	})
	if st != http.StatusNotFound {
		t.Fatalf("role_grant unknown target user status = %d, want 404, body=%s", st, string(rgNotFoundBody))
	}

	// 2. Version mismatch against target user's revocation_epoch -> 409
	st, _, rgVerMismatchBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder",
		"target_aggregate_version": 9,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:just-409",
		},
	})
	if st != http.StatusConflict {
		t.Fatalf("role_grant wrong revocation_epoch status = %d, want 409, body=%s", st, string(rgVerMismatchBody))
	}

	// 3. target_principal_id mismatch with target_aggregate_id -> 422
	st, _, rgPrincipalMismatchBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder-2",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:just-422",
		},
	})
	if st != http.StatusUnprocessableEntity {
		t.Fatalf("role_grant mismatched target_principal_id status = %d, want 422, body=%s", st, string(rgPrincipalMismatchBody))
	}

	// B7: role_grant DOES allow platform_admin + bu_owner dual sign-off
	st, _, rgOpenBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:just-1",
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("open role_grant status=%d body=%s", st, string(rgOpenBody))
	}
	var rg map[string]any
	_ = json.Unmarshal(rgOpenBody, &rg)
	rgID := rg["gate_decision_id"].(string)

	adminJWT := env.testJWTForUser(t, "usr-platform-admin", "sys.admin@example.com", []string{"platform_admin"}, []string{"bu-alpha", "bu-beta"})
	st, _, rgVote1 := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+rgID+"/decisions", adminJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "platform_admin approves role_grant",
	})
	if st != http.StatusOK {
		t.Fatalf("platform_admin on role_grant status=%d body=%s", st, string(rgVote1))
	}
	st, _, rgVote2 := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+rgID+"/decisions", ownerJWT, map[string]string{
		"If-Match":        `"2"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "bu_owner approves role_grant",
	})
	if st != http.StatusOK {
		t.Fatalf("bu_owner on role_grant status=%d body=%s", st, string(rgVote2))
	}
	var rgActive map[string]any
	_ = json.Unmarshal(rgVote2, &rgActive)
	if rgActive["state"] != "active" {
		t.Fatalf("role_grant final state = %v, want active", rgActive["state"])
	}

	// 4. role_grant opener is recorded as author_user_id and cannot self-approve -> 403
	st, _, rgOwnerOpenBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", ownerJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:just-self",
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("owner open role_grant status=%d body=%s", st, string(rgOwnerOpenBody))
	}
	var rgOwnerOpened map[string]any
	_ = json.Unmarshal(rgOwnerOpenBody, &rgOwnerOpened)
	if rgOwnerOpened["author_user_id"] != "usr-uria-owner" {
		t.Fatalf("role_grant author_user_id = %v, want usr-uria-owner", rgOwnerOpened["author_user_id"])
	}
	rgOwnerID := rgOwnerOpened["gate_decision_id"].(string)
	st, _, rgSelfApprove := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+rgOwnerID+"/decisions", ownerJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "role_grant opener self-approval attempt",
	})
	if st != http.StatusForbidden {
		t.Fatalf("role_grant opener self-approval status = %d, want 403, body=%s", st, string(rgSelfApprove))
	}
}

var errInjectedPostgresDownstream = errors.New("injected downstream projection write failure")

type failingDownstreamDecisionRepo struct {
	auditstore.DecisionRepository
	failOnUpsert int
	upsertCount  int
}

func (f *failingDownstreamDecisionRepo) UpsertNode(ctx context.Context, node auditstore.DecisionNodeView) error {
	f.upsertCount++
	if f.upsertCount == f.failOnUpsert {
		return errInjectedPostgresDownstream
	}
	return f.DecisionRepository.UpsertNode(ctx, node)
}

func TestP2_B8_StaleDownstreamFailureRollsBackPostgresTx(t *testing.T) {
	pool := testutil.NewTestDB(t)
	txMgr := platform.NewTxManager(pool)
	es := postgres.NewEventStore(pool)
	realRepo := postgres.NewDecisionRepository(pool)

	ctx := context.Background()
	setupSvc := appdecision.NewService(txMgr, es, realRepo, platform.NewULIDGenerator(), idgen.UUIDv4())
	actor, err := identity.NewActor("usr-eason-seller", identity.RoleSeller, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new actor: %v", err)
	}

	makeActiveNode := func(title string) decision.NodeID {
		created, err := setupSvc.CreateNode(ctx, appdecision.CreateNodeCommand{
			BUID:        "bu-alpha",
			NodeType:    "feature",
			Title:       title,
			Summary:     title + " summary",
			OwnerUserID: "usr-eason-seller",
			OwnerRole:   "seller",
			Actor:       actor,
		})
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		confirmed, err := setupSvc.ConfirmLowRisk(ctx, appdecision.ConfirmLowRiskCommand{
			BUID:             "bu-alpha",
			NodeID:           created.NodeID,
			ExpectedVersion:  1,
			ConfirmationNote: "confirm",
			Actor:            actor,
		})
		if err != nil {
			t.Fatalf("confirm %s: %v", title, err)
		}
		return confirmed.NodeID
	}

	rootID := makeActiveNode("Root")
	midID := makeActiveNode("Mid")
	leafID := makeActiveNode("Leaf")

	if _, err := setupSvc.CreateImpactEdge(ctx, appdecision.CreateImpactEdgeCommand{
		BUID:         "bu-alpha",
		SourceNodeID: midID,
		TargetNodeID: rootID,
		EdgeType:     "depends_on",
		Actor:        actor,
	}); err != nil {
		t.Fatalf("edge mid->root: %v", err)
	}
	if _, err := setupSvc.CreateImpactEdge(ctx, appdecision.CreateImpactEdgeCommand{
		BUID:         "bu-alpha",
		SourceNodeID: leafID,
		TargetNodeID: midID,
		EdgeType:     "depends_on",
		Actor:        actor,
	}); err != nil {
		t.Fatalf("edge leaf->mid: %v", err)
	}

	// Upsert 1 = root revision, Upsert 2 = mid Stale, Upsert 3 = leaf Stale (fail here!)
	failingRepo := &failingDownstreamDecisionRepo{DecisionRepository: realRepo, failOnUpsert: 3}
	failingSvc := appdecision.NewService(txMgr, es, failingRepo, platform.NewULIDGenerator(), idgen.UUIDv4())

	var eventsBefore int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM events`).Scan(&eventsBefore); err != nil {
		t.Fatalf("count events before: %v", err)
	}

	revSummary := "Should roll back atomically"
	_, err = failingSvc.ReviseNode(ctx, appdecision.ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          rootID,
		ExpectedVersion: 2,
		Summary:         &revSummary,
		Actor:           actor,
	})
	if !errors.Is(err, errInjectedPostgresDownstream) {
		t.Fatalf("expected injected downstream error, got %v", err)
	}
	if failingRepo.upsertCount != 3 {
		t.Fatalf("failingRepo.upsertCount = %d, want 3", failingRepo.upsertCount)
	}
	var eventsAfter int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM events`).Scan(&eventsAfter); err != nil {
		t.Fatalf("count events after: %v", err)
	}
	if eventsAfter != eventsBefore {
		t.Fatalf("events count changed after rollback: before=%d after=%d", eventsBefore, eventsAfter)
	}

	rootAfter, err := realRepo.GetNode(ctx, "bu-alpha", rootID)
	if err != nil {
		t.Fatalf("get root after rollback: %v", err)
	}
	if rootAfter.AggregateVersion != 2 || rootAfter.Summary != "Root summary" {
		t.Fatalf("root node was not rolled back: ver=%d summary=%q", rootAfter.AggregateVersion, rootAfter.Summary)
	}
	for _, id := range []decision.NodeID{midID, leafID} {
		n, err := realRepo.GetNode(ctx, "bu-alpha", id)
		if err != nil {
			t.Fatalf("get %s after rollback: %v", id, err)
		}
		if n.LifecycleState != decision.StateActive || n.AggregateVersion != 2 {
			t.Fatalf("downstream %s was not rolled back: state=%s ver=%d", id, n.LifecycleState, n.AggregateVersion)
		}
	}
}

func TestP2_R2B4_MultiRoleAuditorCannotDisableUser(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)

	for _, u := range []identity.DirectoryUser{
		{
			UserID:          "usr-auditor-bu-owner",
			Email:           "aud.owner@example.com",
			DisplayName:     "Auditor+BUOwner",
			Roles:           []identity.Role{identity.RoleAuditor, identity.RoleBUOwner},
			BUIDs:           []string{"bu-alpha"},
			Groups:          []string{"grp-alpha-core"},
			RevocationEpoch: 1,
		},
		{
			UserID:          "usr-auditor-platform-admin",
			Email:           "aud.admin@example.com",
			DisplayName:     "Auditor+PlatformAdmin",
			Roles:           []identity.Role{identity.RoleAuditor, identity.RolePlatformAdmin},
			BUIDs:           []string{"bu-alpha", "bu-beta"},
			Groups:          []string{"grp-alpha-core", "grp-platform"},
			RevocationEpoch: 1,
		},
	} {
		if err := env.authStore.UpsertUser(context.Background(), u); err != nil {
			t.Fatalf("upsert %s: %v", u.UserID, err)
		}
	}

	targetBuilderJWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	st, _, patBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/me/tokens", targetBuilderJWT, nil, map[string]any{
		"name": "target-active-pat",
	})
	if st != http.StatusCreated {
		t.Fatalf("mint target PAT status=%d body=%s", st, string(patBody))
	}
	var minted struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(patBody, &minted); err != nil {
		t.Fatalf("unmarshal target PAT: %v", err)
	}

	auditorOwnerJWT := env.testJWTForUser(t, "usr-auditor-bu-owner", "aud.owner@example.com", []string{"auditor", "bu_owner"}, []string{"bu-alpha"})
	auditorAdminJWT := env.testJWTForUser(t, "usr-auditor-platform-admin", "aud.admin@example.com", []string{"auditor", "platform_admin"}, []string{"bu-alpha", "bu-beta"})

	for _, tc := range []struct {
		name string
		jwt  string
	}{
		{"[auditor, bu_owner]", auditorOwnerJWT},
		{"[auditor, platform_admin]", auditorAdminJWT},
	} {
		st, _, body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/admin/users/usr-alpha-builder/disable", tc.jwt, nil, nil)
		if st != http.StatusForbidden {
			t.Fatalf("%s disable status = %d, want 403, body=%s", tc.name, st, string(body))
		}
	}

	targetAfter, err := env.authStore.LookupByUserID(context.Background(), "usr-alpha-builder")
	if err != nil {
		t.Fatalf("lookup target user: %v", err)
	}
	if targetAfter.Disabled {
		t.Fatalf("target user disabled = true after rejected auditor disable attempts, want false")
	}
	st, _, meBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", minted.Token, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("target PAT after rejected auditor disable status = %d, want 200, body=%s", st, string(meBody))
	}
}

type failingRevokeTokenStore struct {
	agentbridge.TokenStore
	err error
}

func (f *failingRevokeTokenStore) RevokeAllByOwner(context.Context, string, time.Time) error {
	return f.err
}

func TestP2_R2S3_DisableUserRollsBackWhenRevokeAllFails(t *testing.T) {
	pool := testutil.NewTestDB(t)
	txMgr := platform.NewTxManager(pool)
	authStore := postgres.NewAuthStore(pool)
	repoRoot := "../../../../"
	if err := directory.LoadMockDirectory(context.Background(), repoRoot+"seed/mock_directory.yaml", authStore, nil); err != nil {
		t.Fatalf("load mock directory: %v", err)
	}
	matrix, err := policy.LoadGateMatrix(repoRoot + "policy/gate-signoff-matrix.yaml")
	if err != nil {
		t.Fatalf("load gate matrix: %v", err)
	}

	errInjectedRevoke := errors.New("injected revoke_all_by_owner failure")
	authSvc := authsvc.NewService(authsvc.Config{
		TxManager:     txMgr,
		Directory:     authStore,
		Tokens:        &failingRevokeTokenStore{TokenStore: authStore, err: errInjectedRevoke},
		Authorizer:    authz.NewAuthorizer(matrix),
		SessionSigner: platform.NewHMACSessionSigner([]byte("stage1-mvp-p2-r2s3-jwt-secret-32bytes"), "https://sdlc.local"),
		Issuer:        "https://sdlc.local",
		IDGen:         platform.NewULIDGenerator(),
	})

	adminPrincipal := identity.Principal{
		UserID: "usr-platform-admin",
		Email:  "sys.admin@example.com",
		Roles:  []identity.Role{identity.RolePlatformAdmin},
		BUIDs:  []string{"bu-alpha", "bu-beta"},
		Via:    identity.ViaWeb,
	}
	_, err = authSvc.DisableUser(context.Background(), adminPrincipal, "usr-alpha-builder")
	if !errors.Is(err, errInjectedRevoke) {
		t.Fatalf("DisableUser err = %v, want %v", err, errInjectedRevoke)
	}

	userAfter, err := authStore.LookupByUserID(context.Background(), "usr-alpha-builder")
	if err != nil {
		t.Fatalf("lookup usr-alpha-builder: %v", err)
	}
	if userAfter.Disabled {
		t.Fatalf("usr-alpha-builder disabled = true after rollback, want false")
	}
	if userAfter.RevocationEpoch != 1 {
		t.Fatalf("usr-alpha-builder revocation_epoch = %d after rollback, want 1", userAfter.RevocationEpoch)
	}
}

func TestP2_R3B1_UpsertUserDirectoryChangeBumpsRevocationEpoch(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)
	ctx := context.Background()
	opsJWT := env.testJWTForUser(t, "usr-ops-release", "ops.release@example.com", []string{"operations"}, []string{"bu-alpha", "bu-beta"})

	u0, err := env.authStore.LookupByUserID(ctx, "usr-alpha-builder")
	if err != nil {
		t.Fatalf("lookup usr-alpha-builder: %v", err)
	}
	if u0.RevocationEpoch != 1 {
		t.Fatalf("initial revocation_epoch = %d, want 1", u0.RevocationEpoch)
	}

	// Identical UpsertUser must NOT bump revocation_epoch
	if err := env.authStore.UpsertUser(ctx, u0); err != nil {
		t.Fatalf("idempotent UpsertUser: %v", err)
	}
	uSame, err := env.authStore.LookupByUserID(ctx, "usr-alpha-builder")
	if err != nil {
		t.Fatalf("lookup after identical upsert: %v", err)
	}
	if uSame.RevocationEpoch != 1 {
		t.Fatalf("unchanged UpsertUser bumped revocation_epoch to %d, want 1", uSame.RevocationEpoch)
	}

	// Modifying roles via UpsertUser MUST bump revocation_epoch to 2
	uRoleChanged := u0
	uRoleChanged.Roles = []identity.Role{identity.RoleBuilder, identity.RoleSeller}
	if err := env.authStore.UpsertUser(ctx, uRoleChanged); err != nil {
		t.Fatalf("UpsertUser role change: %v", err)
	}
	u1, err := env.authStore.LookupByUserID(ctx, "usr-alpha-builder")
	if err != nil {
		t.Fatalf("lookup after role change: %v", err)
	}
	if u1.RevocationEpoch != 2 {
		t.Fatalf("revocation_epoch after role change = %d, want 2", u1.RevocationEpoch)
	}

	// Opening role_grant with stale epoch 1 -> 409 Conflict
	st, _, staleBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder",
			"requested_role_diff":  "+bu_owner",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:r3b1-stale",
		},
	})
	if st != http.StatusConflict {
		t.Fatalf("open role_grant with stale epoch 1 status = %d, want 409, body=%s", st, string(staleBody))
	}

	// Opening role_grant with new epoch 2 -> 201 Created
	st, _, okBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder",
		"target_aggregate_version": 2,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder",
			"requested_role_diff":  "+bu_owner",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:r3b1-current",
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("open role_grant with epoch 2 status = %d, want 201, body=%s", st, string(okBody))
	}

	// Modifying BU IDs via UpsertUser MUST bump revocation_epoch to 3
	uBUChanged := u1
	uBUChanged.BUIDs = []string{"bu-alpha", "bu-beta"}
	if err := env.authStore.UpsertUser(ctx, uBUChanged); err != nil {
		t.Fatalf("UpsertUser BU change: %v", err)
	}
	u2, err := env.authStore.LookupByUserID(ctx, "usr-alpha-builder")
	if err != nil {
		t.Fatalf("lookup after BU change: %v", err)
	}
	if u2.RevocationEpoch != 3 {
		t.Fatalf("revocation_epoch after BU change = %d, want 3", u2.RevocationEpoch)
	}

	st, _, stale2Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder",
		"target_aggregate_version": 2,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha,bu-beta",
			"justification_digest": "sha256:r3b1-stale-2",
		},
	})
	if st != http.StatusConflict {
		t.Fatalf("open role_grant with stale epoch 2 status = %d, want 409, body=%s", st, string(stale2Body))
	}
}

func TestP2_R3B2_GateSoDExcludesOriginalProposerAndLastModifier(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)
	ctx := context.Background()

	if err := env.authStore.UpsertUser(ctx, identity.DirectoryUser{
		UserID:      "usr-alpha-node-owner",
		Email:       "node.owner@example.com",
		DisplayName: "Node Owner",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-eng", "grp-alpha-core"},
	}); err != nil {
		t.Fatalf("upsert node owner user: %v", err)
	}

	builderAJWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	builderBJWT := env.testJWTForUser(t, "usr-alpha-builder-2", "dev2.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	nodeOwnerJWT := env.testJWTForUser(t, "usr-alpha-node-owner", "node.owner@example.com", []string{"builder"}, []string{"bu-alpha"})
	opsJWT := env.testJWTForUser(t, "usr-ops-release", "ops.release@example.com", []string{"operations"}, []string{"bu-alpha", "bu-beta"})
	ownerJWT := env.testJWTForUser(t, "usr-uria-owner", "uria.buowner@example.com", []string{"bu_owner"}, []string{"bu-alpha", "bu-beta"})

	// Agent owned by Builder A creates v1, while node OwnerUserID is a distinct third user (usr-alpha-node-owner).
	actorA, err := identity.NewActor("tok-agent-proposer", identity.RoleAgent, identity.ViaMCP, "usr-alpha-builder")
	if err != nil {
		t.Fatalf("actorA: %v", err)
	}
	v1, err := env.decSvc.CreateNode(ctx, appdecision.CreateNodeCommand{
		BUID:        "bu-alpha",
		NodeType:    "spec",
		Title:       "Dual-Author SoD Spec",
		Summary:     "v1 proposed by Agent owned by Builder A",
		OwnerUserID: "usr-alpha-node-owner",
		OwnerRole:   "builder",
		Actor:       actorA,
	})
	if err != nil {
		t.Fatalf("create v1: %v", err)
	}

	// Builder B revises to v2
	actorB, err := identity.NewActor("usr-alpha-builder-2", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("actorB: %v", err)
	}
	newSummary := "v2 revised by Builder B"
	v2, err := env.decSvc.ReviseNode(ctx, appdecision.ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          v1.NodeID,
		ExpectedVersion: 1,
		Summary:         &newSummary,
		Actor:           actorB,
	})
	if err != nil {
		t.Fatalf("revise v2: %v", err)
	}
	if v2.AggregateVersion != 2 {
		t.Fatalf("revised version = %d, want 2", v2.AggregateVersion)
	}

	// Ops opens Gate1 on v2
	st, _, openBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "Gate1",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      string(v1.NodeID),
		"target_aggregate_version": 2,
		"bindings": map[string]any{
			"spec_manifest": "sha256:dual-sod-v2",
			"base_commit":   "deadbeef",
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("open Gate1 status=%d body=%s", st, string(openBody))
	}
	var opened map[string]any
	_ = json.Unmarshal(openBody, &opened)
	g1ID := opened["gate_decision_id"].(string)

	// Builder A (human owner of original Agent proposer, distinct from node OwnerUserID) CANNOT approve -> 403
	st, _, bodyA := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+g1ID+"/decisions", builderAJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "proposer agent owner self-approve attempt",
	})
	if st != http.StatusForbidden {
		t.Fatalf("Builder A (v1 agent proposer owner) approve status = %d, want 403, body=%s", st, string(bodyA))
	}

	// Builder B (last modifier) CANNOT approve -> 403
	st, _, bodyB := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+g1ID+"/decisions", builderBJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "reviser self-approve attempt",
	})
	if st != http.StatusForbidden {
		t.Fatalf("Builder B (v2 reviser) approve status = %d, want 403, body=%s", st, string(bodyB))
	}

	// Node Owner (distinct third user) ALSO CANNOT approve -> 403
	st, _, bodyNodeOwner := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+g1ID+"/decisions", nodeOwnerJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "node owner self-approve attempt",
	})
	if st != http.StatusForbidden {
		t.Fatalf("Node Owner approve status = %d, want 403, body=%s", st, string(bodyNodeOwner))
	}

	// Third eligible approver (bu_owner) CAN approve -> 200 active
	st, _, bodyOwner := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+g1ID+"/decisions", ownerJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "independent bu_owner approval",
	})
	if st != http.StatusOK {
		t.Fatalf("independent bu_owner approve status = %d, want 200, body=%s", st, string(bodyOwner))
	}
	var activeResp map[string]any
	_ = json.Unmarshal(bodyOwner, &activeResp)
	if activeResp["state"] != "active" {
		t.Fatalf("Gate1 final state = %v, want active", activeResp["state"])
	}

	// role_grant target user CANNOT approve their own role_grant even if they hold an eligible role -> 403
	st, _, rgOpenBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-uria-owner",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-uria-owner",
			"requested_role_diff":  "+platform_admin",
			"requested_bu_scopes":  "bu-alpha,bu-beta",
			"justification_digest": "sha256:self-grant-check",
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("open role_grant for usr-uria-owner status=%d body=%s", st, string(rgOpenBody))
	}
	var rgOpened map[string]any
	_ = json.Unmarshal(rgOpenBody, &rgOpened)
	rgID := rgOpened["gate_decision_id"].(string)

	st, _, rgSelfTargetBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+rgID+"/decisions", ownerJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "target user self-approval attempt",
	})
	if st != http.StatusForbidden {
		t.Fatalf("role_grant target user self-approval status = %d, want 403, body=%s", st, string(rgSelfTargetBody))
	}
}

func TestP2_R3B3_DecideGateTargetDriftExpiresGateAndReturns409(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)
	ctx := context.Background()

	builder1JWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	ownerJWT := env.testJWTForUser(t, "usr-uria-owner", "uria.buowner@example.com", []string{"bu_owner"}, []string{"bu-alpha", "bu-beta"})
	sellerJWT := env.testJWTForUser(t, "usr-eason-seller", "eason.seller@example.com", []string{"seller"}, []string{"bu-alpha"})

	actorA, err := identity.NewActor("usr-alpha-builder", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("actorA: %v", err)
	}
	nodeV1, err := env.decSvc.CreateNode(ctx, appdecision.CreateNodeCommand{
		BUID:                  "bu-alpha",
		NodeType:              "spec",
		Title:                 "Drift Detection Spec",
		Summary:               "v1 with 5 paying customers",
		OwnerUserID:           "usr-alpha-builder",
		OwnerRole:             "builder",
		ActivePayingCustomers: 5,
		Actor:                 actorA,
	})
	if err != nil {
		t.Fatalf("create node v1: %v", err)
	}

	// Open drop_paying_customer Gate on v1 (5 paying customers)
	st, _, openBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", builder1JWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "drop_paying_customer",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      string(nodeV1.NodeID),
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"promise_version_digest":         "sha256:promise-v1",
			"affected_paying_customer_count": 5,
			"customer_migration_plan_digest": "sha256:mig-v1",
			"why_context_snapshot":           "sha256:why-v1",
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("open drop_paying_customer status=%d body=%s", st, string(openBody))
	}
	var opened map[string]any
	_ = json.Unmarshal(openBody, &opened)
	gID := opened["gate_decision_id"].(string)

	// Vote 1: bu_owner approves -> pending (ver 2)
	st, hdrV1, v1Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gID+"/decisions", ownerJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "bu_owner vote 1",
	})
	if st != http.StatusOK {
		t.Fatalf("vote 1 status=%d body=%s", st, string(v1Body))
	}
	var v1Resp map[string]any
	_ = json.Unmarshal(v1Body, &v1Resp)
	if v1Resp["state"] != "pending" {
		t.Fatalf("state after vote 1 = %v, want pending", v1Resp["state"])
	}
	etagV1 := hdrV1.Get("ETag")
	if etagV1 == "" {
		etagV1 = `"2"`
	}

	// Upstream decision node is revised to v2 between vote 1 and vote 2!
	revSummary := "v2 revised mid-signoff"
	v2Node, err := env.decSvc.ReviseNode(ctx, appdecision.ReviseNodeCommand{
		BUID:            "bu-alpha",
		NodeID:          nodeV1.NodeID,
		ExpectedVersion: 1,
		Summary:         &revSummary,
		Actor:           actorA,
	})
	if err != nil {
		t.Fatalf("revise node to v2: %v", err)
	}
	if v2Node.AggregateVersion != 2 {
		t.Fatalf("v2Node.AggregateVersion = %d, want 2", v2Node.AggregateVersion)
	}

	// Vote 2: seller attempts to approve -> MUST return 409 Conflict (GATE_TARGET_DRIFTED, gate_state=expired)
	idemKeyDrift := uuid.NewString()
	st, hdrDrift, driftBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gID+"/decisions", sellerJWT, map[string]string{
		"If-Match":        etagV1,
		"Idempotency-Key": idemKeyDrift,
	}, map[string]any{
		"decision": "approve",
		"note":     "seller vote 2 after target drift",
	})
	if st != http.StatusConflict {
		t.Fatalf("drifted vote 2 status = %d, want 409, body=%s", st, string(driftBody))
	}
	if !strings.Contains(hdrDrift.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("drifted response content-type = %q, want application/problem+json", hdrDrift.Get("Content-Type"))
	}
	var pd map[string]any
	if err := json.Unmarshal(driftBody, &pd); err != nil {
		t.Fatalf("unmarshal drift problem: %v", err)
	}
	if pd["code"] != "GATE_TARGET_DRIFTED" || pd["gate_state"] != "expired" {
		t.Fatalf("unexpected drift problem payload: %v", pd)
	}

	// Idempotent replay of drifted 409 response returns identical 409, Content-Type, ETag, and body without writing duplicate events
	stReplay, hdrReplay, replayBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gID+"/decisions", sellerJWT, map[string]string{
		"If-Match":        etagV1,
		"Idempotency-Key": idemKeyDrift,
	}, map[string]any{
		"decision": "approve",
		"note":     "seller vote 2 after target drift",
	})
	if stReplay != http.StatusConflict {
		t.Fatalf("idempotent replay status = %d, want 409, body=%s", stReplay, string(replayBody))
	}
	if !strings.Contains(hdrReplay.Get("Content-Type"), "application/problem+json") || hdrReplay.Get("Content-Type") != hdrDrift.Get("Content-Type") {
		t.Fatalf("idempotent replay Content-Type = %q, want %q", hdrReplay.Get("Content-Type"), hdrDrift.Get("Content-Type"))
	}
	if hdrDrift.Get("ETag") == "" || hdrReplay.Get("ETag") != hdrDrift.Get("ETag") {
		t.Fatalf("idempotent replay ETag = %q, want %q", hdrReplay.Get("ETag"), hdrDrift.Get("ETag"))
	}
	if !bytes.Equal(bytes.TrimSpace(replayBody), bytes.TrimSpace(driftBody)) {
		t.Fatalf("idempotent replay body mismatch:\ngot:  %s\nwant: %s", string(replayBody), string(driftBody))
	}
	var replayPD map[string]any
	if err := json.Unmarshal(replayBody, &replayPD); err != nil {
		t.Fatalf("unmarshal replay drift problem: %v", err)
	}
	if replayPD["code"] != "GATE_TARGET_DRIFTED" || replayPD["gate_state"] != "expired" {
		t.Fatalf("unexpected replay drift problem payload: %v", replayPD)
	}

	// GET Gate confirms state == expired (NOT active)
	stGet, _, getBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gID, sellerJWT, nil, nil)
	if stGet != http.StatusOK {
		t.Fatalf("GET drifted gate status=%d body=%s", stGet, string(getBody))
	}
	var gotGate map[string]any
	_ = json.Unmarshal(getBody, &gotGate)
	if gotGate["state"] != "expired" {
		t.Fatalf("GET drifted gate state = %v, want expired", gotGate["state"])
	}

	// Event stream MUST contain exactly 1 GateExpired and MUST NOT contain GateDecisionActivated
	assertGateExpiredOnlyOnce(t, ctx, env, gID)

	// role_grant drift: open role_grant at epoch 1 -> platform_admin vote 1 -> target user's roles change (epoch becomes 2) -> bu_owner vote 2 -> 409 expired
	opsJWT := env.testJWTForUser(t, "usr-ops-release", "ops.release@example.com", []string{"operations"}, []string{"bu-alpha", "bu-beta"})
	adminJWT := env.testJWTForUser(t, "usr-platform-admin", "sys.admin@example.com", []string{"platform_admin"}, []string{"bu-alpha", "bu-beta"})
	stRGOpen, _, rgOpenBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:r3b3-rg-drift",
		},
	})
	if stRGOpen != http.StatusCreated {
		t.Fatalf("open role_grant for drift test status=%d body=%s", stRGOpen, string(rgOpenBody))
	}
	var rgOpen map[string]any
	_ = json.Unmarshal(rgOpenBody, &rgOpen)
	rgID := rgOpen["gate_decision_id"].(string)

	stRGV1, _, rgV1Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+rgID+"/decisions", adminJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "platform_admin vote 1",
	})
	if stRGV1 != http.StatusOK {
		t.Fatalf("role_grant vote 1 status=%d body=%s", stRGV1, string(rgV1Body))
	}

	targetUser, err := env.authStore.LookupByUserID(ctx, "usr-alpha-builder")
	if err != nil {
		t.Fatalf("lookup usr-alpha-builder: %v", err)
	}
	targetUser.Roles = append(targetUser.Roles, identity.RoleSeller)
	if err := env.authStore.UpsertUser(ctx, targetUser); err != nil {
		t.Fatalf("upsert usr-alpha-builder roles: %v", err)
	}

	stRGDrift, _, rgDriftBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+rgID+"/decisions", ownerJWT, map[string]string{
		"If-Match":        `"2"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "bu_owner vote 2 after epoch drift",
	})
	if stRGDrift != http.StatusConflict {
		t.Fatalf("drifted role_grant vote 2 status = %d, want 409, body=%s", stRGDrift, string(rgDriftBody))
	}
	var rgPD map[string]any
	_ = json.Unmarshal(rgDriftBody, &rgPD)
	if rgPD["code"] != "GATE_TARGET_DRIFTED" || rgPD["gate_state"] != "expired" {
		t.Fatalf("unexpected drifted role_grant problem: %v", rgPD)
	}

	// Also verify R3-S1: whitespace in binding key -> 422 INVALID_BINDING_KEY
	stWS, _, wsBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "Gate1",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      string(nodeV1.NodeID),
		"target_aggregate_version": 2,
		"bindings": map[string]any{
			" spec_manifest ": "sha256:ws-bad",
			"base_commit":     "abc123",
		},
	})
	if stWS != http.StatusUnprocessableEntity {
		t.Fatalf("whitespace binding key status = %d, want 422, body=%s", stWS, string(wsBody))
	}
	var wsPD map[string]any
	_ = json.Unmarshal(wsBody, &wsPD)
	if wsPD["code"] != "INVALID_BINDING_KEY" {
		t.Fatalf("whitespace binding key code = %v, want INVALID_BINDING_KEY", wsPD["code"])
	}
}

func assertGateExpiredOnlyOnce(t *testing.T, ctx context.Context, env *p2TestEnv, gateDecisionID string) {
	t.Helper()
	es := postgres.NewEventStore(env.pool)
	evts, err := es.ListAggregateEvents(ctx, gate.AggregateTypeGateDecision, gateDecisionID)
	if err != nil {
		t.Fatalf("list gate events: %v", err)
	}
	var expiredCount int
	var sawActivated bool
	for _, ev := range evts {
		if ev.EventType == "GateExpired" {
			expiredCount++
		}
		if ev.EventType == "GateDecisionActivated" {
			sawActivated = true
		}
	}
	if expiredCount != 1 || sawActivated {
		t.Fatalf("gate events check failed: expiredCount=%d (want 1) sawActivated=%v (want false)", expiredCount, sawActivated)
	}
}

func waitForPgLockBlockedByTx(t *testing.T, ctx context.Context, env *p2TestEnv, blockerPID int32, querySubstr string, earlyCh <-chan asyncHTTPResult) {
	t.Helper()
	for {
		var waiting int
		if err := env.pool.QueryRow(ctx, `
			SELECT COUNT(*)
			FROM pg_stat_activity
			WHERE datname = current_database()
			  AND pid <> pg_backend_pid()
			  AND wait_event_type = 'Lock'
			  AND $1 = ANY(pg_blocking_pids(pid))
			  AND query LIKE $2
		`, blockerPID, "%"+querySubstr+"%").Scan(&waiting); err != nil {
			t.Fatalf("poll pg_stat_activity for lock blocked by pid %d on %q: %v", blockerPID, querySubstr, err)
		}
		if waiting >= 1 {
			return
		}
		select {
		case res := <-earlyCh:
			t.Fatalf("request finished unexpectedly before blocking on %q (blocker pid %d): status=%d err=%v body=%s", querySubstr, blockerPID, res.status, res.err, string(res.body))
		case <-ctx.Done():
			t.Fatalf("timed out waiting for PostgreSQL lock wait blocked by pid %d on %q: %v", blockerPID, querySubstr, ctx.Err())
		case <-time.After(15 * time.Millisecond):
		}
	}
}

type asyncHTTPResult struct {
	status int
	header http.Header
	body   []byte
	err    error
}

func doBearerJSONAsync(ctx context.Context, method, targetURL, bearer string, headers map[string]string, body any) asyncHTTPResult {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return asyncHTTPResult{err: fmt.Errorf("marshal body: %w", err)}
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, targetURL, reader)
	if err != nil {
		return asyncHTTPResult{err: fmt.Errorf("new request: %w", err)}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return asyncHTTPResult{err: fmt.Errorf("do %s %s: %w", method, targetURL, err)}
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return asyncHTTPResult{err: fmt.Errorf("read response: %w", err)}
	}
	return asyncHTTPResult{status: resp.StatusCode, header: resp.Header, body: respBytes}
}

func TestP2_R4B2_ConcurrentDecisionNodeDriftSerializedByLock(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	builderJWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	ownerJWT := env.testJWTForUser(t, "usr-uria-owner", "uria.buowner@example.com", []string{"bu_owner"}, []string{"bu-alpha", "bu-beta"})
	sellerJWT := env.testJWTForUser(t, "usr-eason-seller", "eason.seller@example.com", []string{"seller"}, []string{"bu-alpha"})

	actorA, err := identity.NewActor("usr-alpha-builder", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("actorA: %v", err)
	}
	nodeV1, err := env.decSvc.CreateNode(ctx, appdecision.CreateNodeCommand{
		BUID:                  "bu-alpha",
		NodeType:              "spec",
		Title:                 "Concurrent Drift Spec",
		Summary:               "v1 with 5 paying customers",
		OwnerUserID:           "usr-alpha-builder",
		OwnerRole:             "builder",
		ActivePayingCustomers: 5,
		Actor:                 actorA,
	})
	if err != nil {
		t.Fatalf("create node v1: %v", err)
	}

	// Open drop_paying_customer Gate on v1 (5 paying customers)
	st, _, openBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", builderJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "drop_paying_customer",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      string(nodeV1.NodeID),
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"promise_version_digest":         "sha256:promise-r4b2",
			"affected_paying_customer_count": 5,
			"customer_migration_plan_digest": "sha256:mig-r4b2",
			"why_context_snapshot":           "sha256:why-r4b2",
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("open drop_paying_customer status=%d body=%s", st, string(openBody))
	}
	var opened map[string]any
	_ = json.Unmarshal(openBody, &opened)
	gID := opened["gate_decision_id"].(string)

	// Vote 1: bu_owner approves -> pending (ver 2)
	st, hdrV1, v1Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gID+"/decisions", ownerJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "bu_owner vote 1",
	})
	if st != http.StatusOK {
		t.Fatalf("vote 1 status=%d body=%s", st, string(v1Body))
	}
	etagV1 := hdrV1.Get("ETag")
	if etagV1 == "" {
		etagV1 = `"2"`
	}

	// Independent Tx B acquires audit_chain_head FOR UPDATE (simulating in-flight upstream revision)
	lockedCh := make(chan int32, 1)
	proceedCh := make(chan struct{})
	txBErrCh := make(chan error, 1)
	txBDone := make(chan struct{})
	var releaseOnce sync.Once
	releaseTxB := func() { releaseOnce.Do(func() { close(proceedCh) }) }
	defer func() {
		releaseTxB()
		select {
		case <-txBDone:
		case <-time.After(3 * time.Second):
			t.Errorf("cleanup timeout waiting for background tx goroutine")
		}
	}()

	txMgr := platform.NewTxManager(env.pool)
	go func() {
		defer close(txBDone)
		txBErrCh <- txMgr.WithinTx(ctx, func(txBCtx context.Context) error {
			var seq int64
			if err := pgxdb.Executor(txBCtx, env.pool).QueryRow(
				txBCtx,
				`SELECT last_event_seq FROM audit_chain_head WHERE stream_id = 'global' FOR UPDATE`,
			).Scan(&seq); err != nil {
				return fmt.Errorf("txB lock audit_chain_head: %w", err)
			}
			var pid int32
			if err := pgxdb.Executor(txBCtx, env.pool).QueryRow(txBCtx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
				return fmt.Errorf("txB pg_backend_pid: %w", err)
			}
			lockedCh <- pid
			select {
			case <-proceedCh:
			case <-txBCtx.Done():
				return txBCtx.Err()
			}

			revSummary := "v2 revised concurrently during gate vote 2"
			v2, err := env.decSvc.ReviseNodeTx(txBCtx, appdecision.ReviseNodeCommand{
				BUID:            "bu-alpha",
				NodeID:          nodeV1.NodeID,
				ExpectedVersion: 1,
				Summary:         &revSummary,
				Actor:           actorA,
			})
			if err != nil {
				return fmt.Errorf("txB revise node: %w", err)
			}
			if v2.AggregateVersion != 2 {
				return fmt.Errorf("txB revised version = %d, want 2", v2.AggregateVersion)
			}
			return nil
		})
	}()

	var txBPID int32
	select {
	case txBPID = <-lockedCh:
	case err := <-txBErrCh:
		t.Fatalf("Tx B failed before acquiring lock: %v", err)
	case <-ctx.Done():
		t.Fatalf("timed out waiting for Tx B lock: %v", ctx.Err())
	}

	// Goroutine sends Vote 2 (seller) -> must block on LockTargetForDecision (audit_chain_head)
	vote2Ch := make(chan asyncHTTPResult, 1)
	go func() {
		vote2Ch <- doBearerJSONAsync(ctx, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gID+"/decisions", sellerJWT, map[string]string{
			"If-Match":        etagV1,
			"Idempotency-Key": uuid.NewString(),
		}, map[string]any{
			"decision": "approve",
			"note":     "seller vote 2 racing with node revision",
		})
	}()

	waitForPgLockBlockedByTx(t, ctx, env, txBPID, "/* gate-target-lock */", vote2Ch)
	select {
	case res := <-vote2Ch:
		t.Fatalf("vote 2 finished unexpectedly while Tx B held audit_chain_head lock: status=%d err=%v body=%s", res.status, res.err, string(res.body))
	default:
	}

	// Let Tx B revise node to v2 and COMMIT
	releaseTxB()
	select {
	case err := <-txBErrCh:
		if err != nil {
			t.Fatalf("Tx B failed: %v", err)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for Tx B commit: %v", ctx.Err())
	}

	// Vote 2 unblocks, re-reads v2 under lock, expires gate, and returns 409
	var vote2Res asyncHTTPResult
	select {
	case vote2Res = <-vote2Ch:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for vote 2 response: %v", ctx.Err())
	}
	if vote2Res.err != nil {
		t.Fatalf("vote 2 request failed: %v", vote2Res.err)
	}
	if vote2Res.status != http.StatusConflict {
		t.Fatalf("concurrent drifted vote 2 status = %d, want 409, body=%s", vote2Res.status, string(vote2Res.body))
	}
	if !strings.Contains(vote2Res.header.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("vote 2 Content-Type = %q, want application/problem+json", vote2Res.header.Get("Content-Type"))
	}
	var pd map[string]any
	if err := json.Unmarshal(vote2Res.body, &pd); err != nil {
		t.Fatalf("unmarshal vote 2 problem: %v", err)
	}
	if pd["code"] != "GATE_TARGET_DRIFTED" || pd["gate_state"] != "expired" {
		t.Fatalf("unexpected concurrent drift problem payload: %v", pd)
	}

	stGet, _, getBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gID, sellerJWT, nil, nil)
	if stGet != http.StatusOK {
		t.Fatalf("GET gate status=%d body=%s", stGet, string(getBody))
	}
	var gotGate map[string]any
	_ = json.Unmarshal(getBody, &gotGate)
	if gotGate["state"] != "expired" {
		t.Fatalf("GET gate state = %v, want expired", gotGate["state"])
	}
	assertGateExpiredOnlyOnce(t, ctx, env, gID)
}

func TestP2_R4B2_ConcurrentRoleGrantDriftSerializedByLock(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	opsJWT := env.testJWTForUser(t, "usr-ops-release", "ops.release@example.com", []string{"operations"}, []string{"bu-alpha", "bu-beta"})
	adminJWT := env.testJWTForUser(t, "usr-platform-admin", "sys.admin@example.com", []string{"platform_admin"}, []string{"bu-alpha", "bu-beta"})
	ownerJWT := env.testJWTForUser(t, "usr-uria-owner", "uria.buowner@example.com", []string{"bu_owner"}, []string{"bu-alpha", "bu-beta"})

	stRGOpen, _, rgOpenBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:r4b2-rg-concurrent",
		},
	})
	if stRGOpen != http.StatusCreated {
		t.Fatalf("open role_grant status=%d body=%s", stRGOpen, string(rgOpenBody))
	}
	var rgOpen map[string]any
	_ = json.Unmarshal(rgOpenBody, &rgOpen)
	rgID := rgOpen["gate_decision_id"].(string)

	// Vote 1: platform_admin approves -> pending (ver 2)
	stRGV1, hdrV1, rgV1Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+rgID+"/decisions", adminJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "platform_admin vote 1",
	})
	if stRGV1 != http.StatusOK {
		t.Fatalf("role_grant vote 1 status=%d body=%s", stRGV1, string(rgV1Body))
	}
	etagV1 := hdrV1.Get("ETag")
	if etagV1 == "" {
		etagV1 = `"2"`
	}

	// Independent Tx B locks directory_users row FOR UPDATE (simulating in-flight user role/epoch change)
	lockedCh := make(chan int32, 1)
	proceedCh := make(chan struct{})
	txBErrCh := make(chan error, 1)
	txBDone := make(chan struct{})
	var releaseOnce sync.Once
	releaseTxB := func() { releaseOnce.Do(func() { close(proceedCh) }) }
	defer func() {
		releaseTxB()
		select {
		case <-txBDone:
		case <-time.After(3 * time.Second):
			t.Errorf("cleanup timeout waiting for background tx goroutine")
		}
	}()

	txMgr := platform.NewTxManager(env.pool)
	go func() {
		defer close(txBDone)
		txBErrCh <- txMgr.WithinTx(ctx, func(txBCtx context.Context) error {
			var lockedUID string
			if err := pgxdb.Executor(txBCtx, env.pool).QueryRow(
				txBCtx,
				`SELECT user_id FROM directory_users WHERE user_id = $1 FOR UPDATE`,
				"usr-alpha-builder",
			).Scan(&lockedUID); err != nil {
				return fmt.Errorf("txB lock directory_users: %w", err)
			}
			var pid int32
			if err := pgxdb.Executor(txBCtx, env.pool).QueryRow(txBCtx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
				return fmt.Errorf("txB pg_backend_pid: %w", err)
			}
			lockedCh <- pid
			select {
			case <-proceedCh:
			case <-txBCtx.Done():
				return txBCtx.Err()
			}

			targetUser, err := env.authStore.LookupByUserID(txBCtx, "usr-alpha-builder")
			if err != nil {
				return fmt.Errorf("txB lookup user: %w", err)
			}
			targetUser.Roles = append(targetUser.Roles, identity.RoleSeller)
			if err := env.authStore.UpsertUser(txBCtx, targetUser); err != nil {
				return fmt.Errorf("txB upsert user: %w", err)
			}
			updatedUser, err := env.authStore.LookupByUserID(txBCtx, "usr-alpha-builder")
			if err != nil {
				return fmt.Errorf("txB verify updated epoch: %w", err)
			}
			if updatedUser.RevocationEpoch != 2 {
				return fmt.Errorf("txB revocation_epoch = %d, want 2", updatedUser.RevocationEpoch)
			}
			return nil
		})
	}()

	var txBPID int32
	select {
	case txBPID = <-lockedCh:
	case err := <-txBErrCh:
		t.Fatalf("Tx B failed before acquiring lock: %v", err)
	case <-ctx.Done():
		t.Fatalf("timed out waiting for Tx B lock: %v", ctx.Err())
	}

	// Goroutine sends Vote 2 (bu_owner) -> must block on LockTargetForDecision (directory_users)
	vote2Ch := make(chan asyncHTTPResult, 1)
	go func() {
		vote2Ch <- doBearerJSONAsync(ctx, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+rgID+"/decisions", ownerJWT, map[string]string{
			"If-Match":        etagV1,
			"Idempotency-Key": uuid.NewString(),
		}, map[string]any{
			"decision": "approve",
			"note":     "bu_owner vote 2 racing with directory update",
		})
	}()

	waitForPgLockBlockedByTx(t, ctx, env, txBPID, "/* gate-target-lock */", vote2Ch)
	select {
	case res := <-vote2Ch:
		t.Fatalf("role_grant vote 2 finished unexpectedly while Tx B held directory_users lock: status=%d err=%v body=%s", res.status, res.err, string(res.body))
	default:
	}

	// Let Tx B update user roles + bump revocation_epoch to 2 and COMMIT
	releaseTxB()
	select {
	case err := <-txBErrCh:
		if err != nil {
			t.Fatalf("Tx B failed: %v", err)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for Tx B commit: %v", ctx.Err())
	}

	// Vote 2 unblocks, re-reads revocation_epoch=2 under lock, expires gate, and returns 409
	var vote2Res asyncHTTPResult
	select {
	case vote2Res = <-vote2Ch:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for role_grant vote 2 response: %v", ctx.Err())
	}
	if vote2Res.err != nil {
		t.Fatalf("role_grant vote 2 request failed: %v", vote2Res.err)
	}
	if vote2Res.status != http.StatusConflict {
		t.Fatalf("concurrent drifted role_grant vote 2 status = %d, want 409, body=%s", vote2Res.status, string(vote2Res.body))
	}
	if !strings.Contains(vote2Res.header.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("role_grant vote 2 Content-Type = %q, want application/problem+json", vote2Res.header.Get("Content-Type"))
	}
	var pd map[string]any
	if err := json.Unmarshal(vote2Res.body, &pd); err != nil {
		t.Fatalf("unmarshal role_grant vote 2 problem: %v", err)
	}
	if pd["code"] != "GATE_TARGET_DRIFTED" || pd["gate_state"] != "expired" {
		t.Fatalf("unexpected concurrent role_grant drift problem payload: %v", pd)
	}

	stGet, _, getBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+rgID, ownerJWT, nil, nil)
	if stGet != http.StatusOK {
		t.Fatalf("GET role_grant gate status=%d body=%s", stGet, string(getBody))
	}
	var gotGate map[string]any
	_ = json.Unmarshal(getBody, &gotGate)
	if gotGate["state"] != "expired" {
		t.Fatalf("GET role_grant gate state = %v, want expired", gotGate["state"])
	}
	assertGateExpiredOnlyOnce(t, ctx, env, rgID)
}

func TestP2_R5B1_GateExpiresWhileWaitingOnTargetLock(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	matrix, err := policy.LoadGateMatrix(filepath.Join(repoRoot, "policy", "gate-signoff-matrix.yaml"))
	if err != nil {
		t.Fatalf("load gate matrix: %v", err)
	}

	var clockMicro atomic.Int64
	t0 := time.Now().UTC().Truncate(time.Microsecond)
	clockMicro.Store(t0.UnixMicro())

	txMgr := platform.NewTxManager(env.pool)
	es := postgres.NewEventStore(env.pool)
	idem := postgres.NewIdempotencyStore(env.pool)
	decRepo := postgres.NewDecisionRepository(env.pool)
	gateRepo := postgres.NewGateRepository(env.pool)

	jwtVerifier, err := platform.NewHMACJWTVerifier(env.jwtSecret, env.issuer)
	if err != nil {
		t.Fatalf("new jwt verifier: %v", err)
	}
	authorizer := authz.NewAuthorizer(matrix)
	authSvc := authsvc.NewService(authsvc.Config{
		TxManager:     txMgr,
		Directory:     env.authStore,
		Tokens:        env.authStore,
		Authorizer:    authorizer,
		JWTVerifier:   jwtVerifier,
		SessionSigner: platform.NewHMACSessionSigner(env.jwtSecret, env.issuer),
		Issuer:        env.issuer,
		SessionTTL:    2 * time.Hour,
		IDGen:         platform.NewULIDGenerator(),
	})
	authHandler, err := httpapi.NewAuthHandler(authSvc, httpapi.AuthHandlerConfig{
		AppEnv:       "test",
		CookieSecret: []byte("stage1-mvp-p2-cookie-secret-32bytes!!"),
	})
	if err != nil {
		t.Fatalf("new auth handler: %v", err)
	}
	gateSvc := appgate.NewService(txMgr, es, gateRepo, decRepo, env.authStore, matrix, platform.NewULIDGenerator(), idgen.UUIDv4()).
		WithNow(func() time.Time { return time.UnixMicro(clockMicro.Load()).UTC() })
	gateHandler := httpapi.NewGateHandler(gateSvc, idem, authorizer, httpapi.ContextPrincipalResolver{})

	mux := http.NewServeMux()
	apiProtectedMux := http.NewServeMux()
	gateHandler.RegisterRoutes(apiProtectedMux)
	mux.Handle("/api/v1/business-units/", authHandler.AuthMiddleware(apiProtectedMux))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	builderJWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	ownerJWT := env.testJWTForUser(t, "usr-uria-owner", "uria.buowner@example.com", []string{"bu_owner"}, []string{"bu-alpha", "bu-beta"})
	sellerJWT := env.testJWTForUser(t, "usr-eason-seller", "eason.seller@example.com", []string{"seller"}, []string{"bu-alpha"})

	actorA, err := identity.NewActor("usr-alpha-builder", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("actorA: %v", err)
	}
	nodeV1, err := env.decSvc.CreateNode(ctx, appdecision.CreateNodeCommand{
		BUID:                  "bu-alpha",
		NodeType:              "spec",
		Title:                 "Lock Expiry Spec",
		Summary:               "target stays v1 while lock wait crosses expiry",
		OwnerUserID:           "usr-alpha-builder",
		OwnerRole:             "builder",
		ActivePayingCustomers: 5,
		Actor:                 actorA,
	})
	if err != nil {
		t.Fatalf("create node v1: %v", err)
	}

	st, _, openBody := doBearerJSON(t, http.MethodPost, srv.URL+"/api/v1/business-units/bu-alpha/gates", builderJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "drop_paying_customer",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      string(nodeV1.NodeID),
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"promise_version_digest":         "sha256:promise-r5b1",
			"affected_paying_customer_count": 5,
			"customer_migration_plan_digest": "sha256:mig-r5b1",
			"why_context_snapshot":           "sha256:why-r5b1",
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("open Gate1 status=%d body=%s", st, string(openBody))
	}
	var opened map[string]any
	if err := json.Unmarshal(openBody, &opened); err != nil {
		t.Fatalf("unmarshal open Gate1: %v", err)
	}
	gID := opened["gate_decision_id"].(string)
	expiresAt, err := time.Parse(time.RFC3339Nano, opened["expires_at"].(string))
	if err != nil {
		t.Fatalf("parse expires_at: %v", err)
	}

	// Vote 1: bu_owner approves before expiry -> pending (ver 2)
	clockMicro.Store(t0.Add(1 * time.Minute).UnixMicro())
	st, hdrV1, v1Body := doBearerJSON(t, http.MethodPost, srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gID+"/decisions", ownerJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "bu_owner vote 1 before expiry",
	})
	if st != http.StatusOK {
		t.Fatalf("vote 1 status=%d body=%s", st, string(v1Body))
	}
	etagV1 := hdrV1.Get("ETag")
	if etagV1 == "" {
		etagV1 = `"2"`
	}

	// Independent Tx B holds audit_chain_head FOR UPDATE without modifying target node
	lockedCh := make(chan int32, 1)
	proceedCh := make(chan struct{})
	txBErrCh := make(chan error, 1)
	txBDone := make(chan struct{})
	var releaseOnce sync.Once
	releaseTxB := func() { releaseOnce.Do(func() { close(proceedCh) }) }
	defer func() {
		releaseTxB()
		select {
		case <-txBDone:
		case <-time.After(3 * time.Second):
			t.Errorf("cleanup timeout waiting for background tx goroutine")
		}
	}()

	go func() {
		defer close(txBDone)
		txBErrCh <- txMgr.WithinTx(ctx, func(txBCtx context.Context) error {
			var seq int64
			if err := pgxdb.Executor(txBCtx, env.pool).QueryRow(
				txBCtx,
				`SELECT last_event_seq FROM audit_chain_head WHERE stream_id = 'global' FOR UPDATE`,
			).Scan(&seq); err != nil {
				return fmt.Errorf("txB lock audit_chain_head: %w", err)
			}
			var pid int32
			if err := pgxdb.Executor(txBCtx, env.pool).QueryRow(txBCtx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
				return fmt.Errorf("txB pg_backend_pid: %w", err)
			}
			lockedCh <- pid
			select {
			case <-proceedCh:
				return nil
			case <-txBCtx.Done():
				return txBCtx.Err()
			}
		})
	}()

	var txBPID int32
	select {
	case txBPID = <-lockedCh:
	case err := <-txBErrCh:
		t.Fatalf("Tx B failed before acquiring lock: %v", err)
	case <-ctx.Done():
		t.Fatalf("timed out waiting for Tx B lock: %v", ctx.Err())
	}

	// Vote 2 enters DecideGateTx while clock is still before expires_at, then blocks on LockTargetForDecision
	clockMicro.Store(t0.Add(2 * time.Minute).UnixMicro())
	vote2Ch := make(chan asyncHTTPResult, 1)
	go func() {
		vote2Ch <- doBearerJSONAsync(ctx, http.MethodPost, srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gID+"/decisions", sellerJWT, map[string]string{
			"If-Match":        etagV1,
			"Idempotency-Key": uuid.NewString(),
		}, map[string]any{
			"decision": "approve",
			"note":     "seller vote 2 crossing expiry while blocked on lock",
		})
	}()

	waitForPgLockBlockedByTx(t, ctx, env, txBPID, "/* gate-target-lock */", vote2Ch)
	select {
	case res := <-vote2Ch:
		t.Fatalf("vote 2 finished unexpectedly while Tx B held lock: status=%d err=%v body=%s", res.status, res.err, string(res.body))
	default:
	}

	// Cross expires_at while Vote 2 is blocked on LockTargetForDecision, then commit Tx B WITHOUT modifying target
	clockMicro.Store(expiresAt.Add(1 * time.Second).UnixMicro())
	releaseTxB()
	select {
	case err := <-txBErrCh:
		if err != nil {
			t.Fatalf("Tx B failed: %v", err)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for Tx B commit: %v", ctx.Err())
	}

	var vote2Res asyncHTTPResult
	select {
	case vote2Res = <-vote2Ch:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for vote 2 response: %v", ctx.Err())
	}
	if vote2Res.err != nil {
		t.Fatalf("vote 2 request failed: %v", vote2Res.err)
	}
	if vote2Res.status != http.StatusConflict {
		t.Fatalf("expired-while-waiting vote 2 status = %d, want 409, body=%s", vote2Res.status, string(vote2Res.body))
	}
	if !strings.Contains(vote2Res.header.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("vote 2 Content-Type = %q, want application/problem+json", vote2Res.header.Get("Content-Type"))
	}
	var pd map[string]any
	if err := json.Unmarshal(vote2Res.body, &pd); err != nil {
		t.Fatalf("unmarshal vote 2 problem: %v", err)
	}
	if pd["gate_state"] != "expired" {
		t.Fatalf("vote 2 problem gate_state = %v, want expired, body=%v", pd["gate_state"], pd)
	}

	stGet, _, getBody := doBearerJSON(t, http.MethodGet, srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gID, sellerJWT, nil, nil)
	if stGet != http.StatusOK {
		t.Fatalf("GET gate status=%d body=%s", stGet, string(getBody))
	}
	var gotGate map[string]any
	_ = json.Unmarshal(getBody, &gotGate)
	if gotGate["state"] != "expired" {
		t.Fatalf("GET gate state = %v, want expired", gotGate["state"])
	}
	assertGateExpiredOnlyOnce(t, ctx, env, gID)

	nodeAfter, err := decRepo.GetNode(ctx, "bu-alpha", nodeV1.NodeID)
	if err != nil {
		t.Fatalf("get node after: %v", err)
	}
	if nodeAfter.AggregateVersion != 1 {
		t.Fatalf("target node version = %d, want 1 (unchanged)", nodeAfter.AggregateVersion)
	}
}

type r5b2HookDirectoryStore struct {
	portsdir.Store
	targetUserID string
	triggered    atomic.Bool
	onHookErr    error
}

func (s *r5b2HookDirectoryStore) IsRevoked(ctx context.Context, userID string, tokenEpoch int64) (bool, error) {
	if userID == s.targetUserID && !s.triggered.Load() {
		return false, nil
	}
	return s.Store.IsRevoked(ctx, userID, tokenEpoch)
}

func (s *r5b2HookDirectoryStore) LookupByUserID(ctx context.Context, userID string) (identity.DirectoryUser, error) {
	if userID == s.targetUserID && s.triggered.CompareAndSwap(false, true) {
		current, err := s.Store.LookupByUserID(ctx, userID)
		if err != nil {
			s.onHookErr = err
			return identity.DirectoryUser{}, err
		}
		current.Roles = []identity.Role{identity.RoleBuilder, identity.RoleBUOwner}
		current.BUIDs = []string{"bu-alpha", "bu-beta"}
		if err := s.Store.UpsertUser(ctx, current); err != nil {
			s.onHookErr = err
			return identity.DirectoryUser{}, err
		}
	}
	return s.Store.LookupByUserID(ctx, userID)
}

func TestP2_R5B2_JWTRejectsStaleEpochWhenDirectoryUpsertedBeforeLookup(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)
	ctx := context.Background()

	repoRoot, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	matrix, err := policy.LoadGateMatrix(filepath.Join(repoRoot, "policy", "gate-signoff-matrix.yaml"))
	if err != nil {
		t.Fatalf("load gate matrix: %v", err)
	}
	jwtVerifier, err := platform.NewHMACJWTVerifier(env.jwtSecret, env.issuer)
	if err != nil {
		t.Fatalf("new jwt verifier: %v", err)
	}
	hookDir := &r5b2HookDirectoryStore{
		Store:        env.authStore,
		targetUserID: "usr-alpha-builder",
	}
	authorizer := authz.NewAuthorizer(matrix)
	authSvc := authsvc.NewService(authsvc.Config{
		TxManager:     platform.NewTxManager(env.pool),
		Directory:     hookDir,
		Tokens:        env.authStore,
		Authorizer:    authorizer,
		JWTVerifier:   jwtVerifier,
		SessionSigner: platform.NewHMACSessionSigner(env.jwtSecret, env.issuer),
		Issuer:        env.issuer,
		SessionTTL:    2 * time.Hour,
		IDGen:         platform.NewULIDGenerator(),
	})
	authHandler, err := httpapi.NewAuthHandler(authSvc, httpapi.AuthHandlerConfig{
		AppEnv:       "test",
		CookieSecret: []byte("stage1-mvp-p2-cookie-secret-32bytes!!"),
	})
	if err != nil {
		t.Fatalf("new auth handler: %v", err)
	}
	decHandler := httpapi.NewDecisionHandler(env.decSvc, postgres.NewIdempotencyStore(env.pool), httpapi.ContextPrincipalResolver{})
	mux := http.NewServeMux()
	apiProtectedMux := http.NewServeMux()
	decHandler.RegisterRoutes(apiProtectedMux)
	authHandler.RegisterRoutes(mux)
	mux.Handle("/api/v1/business-units/", authHandler.AuthMiddleware(apiProtectedMux))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Epoch 1 JWT issued before directory upgrade
	staleEpoch1JWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})

	// First request triggers concurrent UpsertUser (adding bu_owner + bu-beta, bumping epoch -> 2) before LookupByUserID returns
	stMe, _, meBody := doBearerJSON(t, http.MethodGet, srv.URL+"/api/v1/me", staleEpoch1JWT, nil, nil)
	if hookDir.onHookErr != nil {
		t.Fatalf("directory hook error: %v", hookDir.onHookErr)
	}
	if !hookDir.triggered.Load() {
		t.Fatalf("expected LookupByUserID hook to fire")
	}
	if stMe != http.StatusUnauthorized {
		t.Fatalf("GET /me with epoch 1 JWT after concurrent upgrade status = %d, want 401, body=%s", stMe, string(meBody))
	}

	// Subsequent attempt with stale epoch 1 JWT must NOT gain bu-beta access or new roles
	stBeta, _, betaBody := doBearerJSON(t, http.MethodPost, srv.URL+"/api/v1/business-units/bu-beta/decisions", staleEpoch1JWT, map[string]string{
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"node_type":     "spec",
		"title":         "Should Not Be Created",
		"summary":       "stale epoch 1 JWT must not inherit epoch 2 bu-beta access",
		"owner_user_id": "usr-alpha-builder",
		"owner_role":    "builder",
	})
	if stBeta != http.StatusUnauthorized {
		t.Fatalf("POST bu-beta/decisions with stale epoch 1 JWT status = %d, want 401, body=%s", stBeta, string(betaBody))
	}

	updatedUser, err := env.authStore.LookupByUserID(ctx, "usr-alpha-builder")
	if err != nil {
		t.Fatalf("lookup updated user: %v", err)
	}
	if updatedUser.RevocationEpoch != 2 {
		t.Fatalf("updated user revocation_epoch = %d, want 2", updatedUser.RevocationEpoch)
	}

	// Fresh epoch 2 JWT succeeds
	now := time.Now().UTC()
	freshEpoch2JWT, err := platform.SignHS256Token(env.jwtSecret, jwt.MapClaims{
		"iss":    env.issuer,
		"sub":    "usr-alpha-builder",
		"email":  "dev.builder@example.com",
		"roles":  []string{"builder", "bu_owner"},
		"bu_ids": []string{"bu-alpha", "bu-beta"},
		"epoch":  2,
		"iat":    now.Unix(),
		"exp":    now.Add(1 * time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("sign epoch 2 jwt: %v", err)
	}
	stFresh, _, freshBody := doBearerJSON(t, http.MethodGet, srv.URL+"/api/v1/me", freshEpoch2JWT, nil, nil)
	if stFresh != http.StatusOK {
		t.Fatalf("GET /me with fresh epoch 2 JWT status = %d, want 200, body=%s", stFresh, string(freshBody))
	}
}

func TestP2_R5B3_DisableUserSerializesBUExpansionUnderRowLock(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := env.authStore.UpsertUser(ctx, identity.DirectoryUser{
		UserID:          "usr-alpha-only-owner",
		Email:           "alpha.owner@example.com",
		DisplayName:     "Alpha Only Owner",
		Roles:           []identity.Role{identity.RoleBUOwner},
		BUIDs:           []string{"bu-alpha"},
		Groups:          []string{"grp-alpha-core"},
		RevocationEpoch: 1,
	}); err != nil {
		t.Fatalf("upsert alpha owner: %v", err)
	}
	if err := env.authStore.UpsertUser(ctx, identity.DirectoryUser{
		UserID:          "usr-r5b3-target",
		Email:           "r5b3.target@example.com",
		DisplayName:     "R5B3 Target",
		Roles:           []identity.Role{identity.RoleBuilder},
		BUIDs:           []string{"bu-alpha"},
		Groups:          []string{"grp-alpha-core"},
		RevocationEpoch: 1,
	}); err != nil {
		t.Fatalf("upsert r5b3 target: %v", err)
	}

	alphaOwnerJWT := env.testJWTForUser(t, "usr-alpha-only-owner", "alpha.owner@example.com", []string{"bu_owner"}, []string{"bu-alpha"})
	targetJWT := env.testJWTForUser(t, "usr-r5b3-target", "r5b3.target@example.com", []string{"builder"}, []string{"bu-alpha"})

	// Target mints an active PAT before concurrent disable attempt
	stPAT, _, patBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/me/tokens", targetJWT, nil, map[string]any{
		"name": "r5b3-active-pat",
	})
	if stPAT != http.StatusCreated {
		t.Fatalf("mint target PAT status=%d body=%s", stPAT, string(patBody))
	}
	var minted struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(patBody, &minted); err != nil {
		t.Fatalf("unmarshal PAT: %v", err)
	}
	stPre, _, preBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", minted.Token, nil, nil)
	if stPre != http.StatusOK {
		t.Fatalf("pre-disable PAT /me status=%d body=%s", stPre, string(preBody))
	}

	// Independent Tx B locks usr-r5b3-target row FOR UPDATE
	lockedCh := make(chan int32, 1)
	proceedCh := make(chan struct{})
	txBErrCh := make(chan error, 1)
	txBDone := make(chan struct{})
	var releaseOnce sync.Once
	releaseTxB := func() { releaseOnce.Do(func() { close(proceedCh) }) }
	defer func() {
		releaseTxB()
		select {
		case <-txBDone:
		case <-time.After(3 * time.Second):
			t.Errorf("cleanup timeout waiting for background tx goroutine")
		}
	}()

	txMgr := platform.NewTxManager(env.pool)
	go func() {
		defer close(txBDone)
		txBErrCh <- txMgr.WithinTx(ctx, func(txBCtx context.Context) error {
			var lockedUID string
			if err := pgxdb.Executor(txBCtx, env.pool).QueryRow(
				txBCtx,
				`SELECT user_id FROM directory_users WHERE user_id = $1 FOR UPDATE`,
				"usr-r5b3-target",
			).Scan(&lockedUID); err != nil {
				return fmt.Errorf("txB lock directory_users: %w", err)
			}
			var pid int32
			if err := pgxdb.Executor(txBCtx, env.pool).QueryRow(txBCtx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
				return fmt.Errorf("txB pg_backend_pid: %w", err)
			}
			lockedCh <- pid
			select {
			case <-proceedCh:
			case <-txBCtx.Done():
				return txBCtx.Err()
			}

			u, err := env.authStore.LookupByUserID(txBCtx, "usr-r5b3-target")
			if err != nil {
				return fmt.Errorf("txB lookup target: %w", err)
			}
			u.BUIDs = []string{"bu-alpha", "bu-beta"}
			if err := env.authStore.UpsertUser(txBCtx, u); err != nil {
				return fmt.Errorf("txB upsert target: %w", err)
			}
			updated, err := env.authStore.LookupByUserID(txBCtx, "usr-r5b3-target")
			if err != nil {
				return fmt.Errorf("txB verify updated user: %w", err)
			}
			if updated.RevocationEpoch != 2 {
				return fmt.Errorf("txB revocation_epoch = %d, want 2", updated.RevocationEpoch)
			}
			return nil
		})
	}()

	var txBPID int32
	select {
	case txBPID = <-lockedCh:
	case err := <-txBErrCh:
		t.Fatalf("Tx B failed before acquiring lock: %v", err)
	case <-ctx.Done():
		t.Fatalf("timed out waiting for Tx B lock: %v", ctx.Err())
	}

	// Goroutine calls DisableUser as bu-alpha-only owner -> must block on LookupByUserID FOR UPDATE inside WithinTx
	disableCh := make(chan asyncHTTPResult, 1)
	go func() {
		disableCh <- doBearerJSONAsync(ctx, http.MethodPost, env.srv.URL+"/api/v1/admin/users/usr-r5b3-target/disable", alphaOwnerJWT, nil, nil)
	}()

	waitForPgLockBlockedByTx(t, ctx, env, txBPID, "directory_users%FOR UPDATE", disableCh)
	select {
	case res := <-disableCh:
		t.Fatalf("disable finished unexpectedly while Tx B held directory_users lock: status=%d err=%v body=%s", res.status, res.err, string(res.body))
	default:
	}

	// Commit Tx B expanding target to [bu-alpha, bu-beta] + epoch=2
	releaseTxB()
	select {
	case err := <-txBErrCh:
		if err != nil {
			t.Fatalf("Tx B failed: %v", err)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for Tx B commit: %v", ctx.Err())
	}

	// DisableUser unblocks, reads updated bu-beta under row lock, rejects with 403 Forbidden
	var disableRes asyncHTTPResult
	select {
	case disableRes = <-disableCh:
	case <-ctx.Done():
		t.Fatalf("timed out waiting for disable response: %v", ctx.Err())
	}
	if disableRes.err != nil {
		t.Fatalf("disable request failed: %v", disableRes.err)
	}
	if disableRes.status != http.StatusForbidden {
		t.Fatalf("concurrent cross-BU disable status = %d, want 403, body=%s", disableRes.status, string(disableRes.body))
	}

	targetAfter, err := env.authStore.LookupByUserID(ctx, "usr-r5b3-target")
	if err != nil {
		t.Fatalf("lookup target after: %v", err)
	}
	if targetAfter.Disabled {
		t.Fatalf("target user disabled = true, want false after cross-BU expansion")
	}
	if targetAfter.RevocationEpoch != 2 {
		t.Fatalf("target user revocation_epoch = %d, want 2", targetAfter.RevocationEpoch)
	}

	stPost, _, postBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", minted.Token, nil, nil)
	if stPost != http.StatusOK {
		t.Fatalf("target PAT after rejected disable status = %d, want 200, body=%s", stPost, string(postBody))
	}
}

func TestP2_R6B1_RoleGrantRequestedBUScopesValidationAndApproverScope(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)
	ctx := context.Background()

	if err := env.authStore.UpsertUser(ctx, identity.DirectoryUser{
		UserID:          "usr-alpha-only-owner",
		Email:           "alpha.owner@example.com",
		DisplayName:     "Alpha Only Owner",
		Roles:           []identity.Role{identity.RoleBUOwner},
		BUIDs:           []string{"bu-alpha"},
		Groups:          []string{"grp-alpha-core"},
		RevocationEpoch: 1,
	}); err != nil {
		t.Fatalf("upsert alpha-only owner: %v", err)
	}

	opsJWT := env.testJWTForUser(t, "usr-ops-release", "ops.release@example.com", []string{"operations"}, []string{"bu-alpha", "bu-beta"})
	adminJWT := env.testJWTForUser(t, "usr-platform-admin", "sys.admin@example.com", []string{"platform_admin"}, []string{"bu-alpha", "bu-beta"})
	alphaOnlyOwnerJWT := env.testJWTForUser(t, "usr-alpha-only-owner", "alpha.owner@example.com", []string{"bu_owner"}, []string{"bu-alpha"})
	uriaOwnerJWT := env.testJWTForUser(t, "usr-uria-owner", "uria.buowner@example.com", []string{"bu_owner"}, []string{"bu-alpha", "bu-beta"})

	// 1. Invalid requested_bu_scopes -> HTTP 422
	for _, badScope := range []string{"invalid_bu", "", "bu-alpha,", "*", "bu-beta"} {
		st, _, body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		}, map[string]any{
			"gate_id":                  "role_grant",
			"target_aggregate_type":    "role_grant",
			"target_aggregate_id":      "usr-alpha-builder",
			"target_aggregate_version": 1,
			"bindings": map[string]any{
				"target_principal_id":  "usr-alpha-builder",
				"requested_role_diff":  "+seller",
				"requested_bu_scopes":  badScope,
				"justification_digest": "sha256:r6b1-invalid-scope",
			},
		})
		if st != http.StatusUnprocessableEntity {
			t.Fatalf("invalid requested_bu_scopes=%q status = %d, want 422, body=%s", badScope, st, string(body))
		}
	}

	// Non-platform_admin opener who only covers bu-alpha CANNOT open cross-BU role_grant ("bu-alpha,bu-beta") -> 403 before idempotency cache
	openBlockedKey := uuid.NewString()
	stOpenBlocked, _, openBlockedBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", alphaOnlyOwnerJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": openBlockedKey,
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha,bu-beta",
			"justification_digest": "sha256:r6b1-open-blocked",
		},
	})
	if stOpenBlocked != http.StatusForbidden {
		t.Fatalf("single-BU owner opening cross-BU role_grant status = %d, want 403, body=%s", stOpenBlocked, string(openBlockedBody))
	}

	// 2. Cross-BU role_grant ("bu-alpha,bu-beta") opened on bu-alpha by ops (who covers bu-alpha + bu-beta)
	stCrossOpen, _, crossOpenBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha,bu-beta",
			"justification_digest": "sha256:r6b1-cross-bu",
		},
	})
	if stCrossOpen != http.StatusCreated {
		t.Fatalf("open cross-BU role_grant status = %d, want 201, body=%s", stCrossOpen, string(crossOpenBody))
	}
	var crossGate map[string]any
	if err := json.Unmarshal(crossOpenBody, &crossGate); err != nil {
		t.Fatalf("unmarshal cross-BU gate: %v", err)
	}
	crossGateID := crossGate["gate_decision_id"].(string)

	// Vote 1: platform_admin approves -> pending (ver 2)
	stV1, hdrV1, v1Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+crossGateID+"/decisions", adminJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "platform_admin vote 1 on cross-BU role_grant",
	})
	if stV1 != http.StatusOK {
		t.Fatalf("platform_admin vote 1 status = %d, want 200, body=%s", stV1, string(v1Body))
	}
	etagV1 := hdrV1.Get("ETag")
	if etagV1 == "" {
		etagV1 = `"2"`
	}

	// Single-BU owner (bu-alpha only) tries to approve cross-BU role_grant -> MUST return 403, stay pending, 0 GateDecisionActivated events, no idempotency record
	rejectedIdemKey := uuid.NewString()
	stSingleOwnerReject, _, singleOwnerBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+crossGateID+"/decisions", alphaOnlyOwnerJWT, map[string]string{
		"If-Match":        etagV1,
		"Idempotency-Key": rejectedIdemKey,
	}, map[string]any{
		"decision": "approve",
		"note":     "bu-alpha-only owner tries to approve bu-alpha,bu-beta grant",
	})
	if stSingleOwnerReject != http.StatusForbidden {
		t.Fatalf("single-BU owner approving cross-BU role_grant status = %d, want 403, body=%s", stSingleOwnerReject, string(singleOwnerBody))
	}

	var idemCount int
	if err := env.pool.QueryRow(ctx, `SELECT COUNT(*) FROM idempotency_records WHERE idempotency_key IN ($1, $2)`, openBlockedKey, rejectedIdemKey).Scan(&idemCount); err != nil {
		t.Fatalf("count idempotency_records: %v", err)
	}
	if idemCount != 0 {
		t.Fatalf("idempotency_records count for rejected 403 = %d, want 0 (authz must run before idempotency store)", idemCount)
	}

	stGetPending, _, getPendingBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+crossGateID, adminJWT, nil, nil)
	if stGetPending != http.StatusOK {
		t.Fatalf("GET cross-BU gate status = %d, body=%s", stGetPending, string(getPendingBody))
	}
	var pendingGate map[string]any
	_ = json.Unmarshal(getPendingBody, &pendingGate)
	if pendingGate["state"] != "pending" {
		t.Fatalf("cross-BU gate state after rejected single-BU owner = %v, want pending", pendingGate["state"])
	}

	es := postgres.NewEventStore(env.pool)
	evtsBefore, err := es.ListAggregateEvents(ctx, gate.AggregateTypeGateDecision, crossGateID)
	if err != nil {
		t.Fatalf("list cross-BU gate events: %v", err)
	}
	for _, ev := range evtsBefore {
		if ev.EventType == "GateDecisionActivated" {
			t.Fatalf("unexpected GateDecisionActivated event after rejected single-BU owner approval")
		}
	}

	// 3. bu_owner covering both bu-alpha and bu-beta (uria.buowner) approves -> active!
	stV2, _, v2Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+crossGateID+"/decisions", uriaOwnerJWT, map[string]string{
		"If-Match":        etagV1,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "multi-BU owner approves cross-BU role_grant",
	})
	if stV2 != http.StatusOK {
		t.Fatalf("multi-BU owner vote 2 status = %d, want 200, body=%s", stV2, string(v2Body))
	}
	var activatedCross map[string]any
	_ = json.Unmarshal(v2Body, &activatedCross)
	if activatedCross["state"] != "active" {
		t.Fatalf("cross-BU role_grant state after multi-BU owner = %v, want active", activatedCross["state"])
	}

	evtsAfter, err := es.ListAggregateEvents(ctx, gate.AggregateTypeGateDecision, crossGateID)
	if err != nil {
		t.Fatalf("list cross-BU gate events after activation: %v", err)
	}
	var activatedCount int
	for _, ev := range evtsAfter {
		if ev.EventType == "GateDecisionActivated" {
			activatedCount++
		}
	}
	if activatedCount != 1 {
		t.Fatalf("cross-BU role_grant GateDecisionActivated count = %d, want 1", activatedCount)
	}

	// 4. Single-BU ("bu-alpha") role_grant approved by bu-alpha-only bu_owner + platform_admin -> active!
	stSingleOpen, _, singleOpenBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", alphaOnlyOwnerJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder-2",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder-2",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:r6b1-single-bu",
		},
	})
	if stSingleOpen != http.StatusCreated {
		t.Fatalf("open single-BU role_grant by bu-alpha owner status = %d, want 201, body=%s", stSingleOpen, string(singleOpenBody))
	}
	var singleGate map[string]any
	_ = json.Unmarshal(singleOpenBody, &singleGate)
	if singleGate["state"] != "pending" {
		t.Fatalf("single-BU role_grant initial state = %v, want pending", singleGate["state"])
	}

	// ops opens a single-BU role_grant so alphaOnlyOwnerJWT + platform_admin can dual-sign it
	stSingleOpenOps, _, singleOpenOpsBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder-2",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder-2",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:r6b1-single-bu-ops",
		},
	})
	if stSingleOpenOps != http.StatusCreated {
		t.Fatalf("ops open single-BU role_grant status = %d, want 201, body=%s", stSingleOpenOps, string(singleOpenOpsBody))
	}
	var singleOpsGate map[string]any
	_ = json.Unmarshal(singleOpenOpsBody, &singleOpsGate)
	singleOpsGateID := singleOpsGate["gate_decision_id"].(string)

	stS1, hdrS1, s1Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+singleOpsGateID+"/decisions", alphaOnlyOwnerJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "bu-alpha-only owner approves single-BU role_grant",
	})
	if stS1 != http.StatusOK {
		t.Fatalf("single-BU owner vote 1 status = %d, want 200, body=%s", stS1, string(s1Body))
	}
	etagS1 := hdrS1.Get("ETag")
	if etagS1 == "" {
		etagS1 = `"2"`
	}

	stS2, _, s2Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+singleOpsGateID+"/decisions", adminJWT, map[string]string{
		"If-Match":        etagS1,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "platform_admin vote 2 on single-BU role_grant",
	})
	if stS2 != http.StatusOK {
		t.Fatalf("platform_admin vote 2 on single-BU role_grant status = %d, want 200, body=%s", stS2, string(s2Body))
	}
	var activatedSingle map[string]any
	_ = json.Unmarshal(s2Body, &activatedSingle)
	if activatedSingle["state"] != "active" {
		t.Fatalf("single-BU role_grant state = %v, want active", activatedSingle["state"])
	}
}

func TestP2_R7B1_AuditorCannotIssueOrRevokePersonalTokens(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)
	ctx := context.Background()

	// Seed multi-role [auditor, builder] user
	if err := env.authStore.UpsertUser(ctx, identity.DirectoryUser{
		UserID:          "usr-auditor-builder",
		Email:           "aud.builder@example.com",
		DisplayName:     "Auditor+Builder",
		Roles:           []identity.Role{identity.RoleAuditor, identity.RoleBuilder},
		BUIDs:           []string{"bu-alpha"},
		Groups:          []string{"grp-alpha-core"},
		RevocationEpoch: 1,
	}); err != nil {
		t.Fatalf("upsert usr-auditor-builder: %v", err)
	}

	// Pre-seed one active token for pure auditor (usr-audit-viewer) and one for multi-role [auditor, builder]
	now := time.Now().UTC().Truncate(time.Microsecond)
	pureExistingTokID := "tok-existing-pure-auditor"
	multiExistingTokID := "tok-existing-multi-auditor"
	for _, tc := range []struct {
		tokenID string
		ownerID string
		hash    string
	}{
		{pureExistingTokID, "usr-audit-viewer", "hash-existing-pure-auditor"},
		{multiExistingTokID, "usr-auditor-builder", "hash-existing-multi-auditor"},
	} {
		if err := env.authStore.Create(ctx, identity.AgentTokenMeta{
			TokenID:     tc.tokenID,
			OwnerUserID: tc.ownerID,
			Name:        "pre-existing-token",
			Scopes:      []string{"read"},
			ExpiresAt:   now.Add(24 * time.Hour),
			CreatedAt:   now,
		}, tc.hash); err != nil {
			t.Fatalf("seed token %s: %v", tc.tokenID, err)
		}
	}

	var countBefore int
	if err := env.pool.QueryRow(ctx, `SELECT COUNT(*) FROM agent_tokens`).Scan(&countBefore); err != nil {
		t.Fatalf("count agent_tokens before: %v", err)
	}

	pureAuditorJWT := env.testJWTForUser(t, "usr-audit-viewer", "audit.viewer@example.com", []string{"auditor"}, []string{"bu-alpha", "bu-beta"})
	multiAuditorJWT := env.testJWTForUser(t, "usr-auditor-builder", "aud.builder@example.com", []string{"auditor", "builder"}, []string{"bu-alpha"})

	// 1. Pure auditor GET /api/v1/me and GET /api/v1/me/tokens MUST still return 200
	stMe, _, meBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", pureAuditorJWT, nil, nil)
	if stMe != http.StatusOK {
		t.Fatalf("pure auditor GET /api/v1/me status = %d, want 200, body=%s", stMe, string(meBody))
	}
	stList, _, listBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me/tokens", pureAuditorJWT, nil, nil)
	if stList != http.StatusOK {
		t.Fatalf("pure auditor GET /api/v1/me/tokens status = %d, want 200, body=%s", stList, string(listBody))
	}

	// 2. Both pure auditor and [auditor, builder] calling POST /api/v1/me/tokens and DELETE /api/v1/me/tokens/{token_id} MUST get 403 application/problem+json
	for _, tc := range []struct {
		name    string
		jwt     string
		tokenID string
	}{
		{"pure auditor (usr-audit-viewer)", pureAuditorJWT, pureExistingTokID},
		{"multi-role [auditor, builder]", multiAuditorJWT, multiExistingTokID},
	} {
		stCreate, hdrCreate, createBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/me/tokens", tc.jwt, nil, map[string]any{
			"name": "blocked-auditor-pat",
		})
		if stCreate != http.StatusForbidden {
			t.Fatalf("%s POST /api/v1/me/tokens status = %d, want 403, body=%s", tc.name, stCreate, string(createBody))
		}
		if ct := hdrCreate.Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
			t.Fatalf("%s POST /api/v1/me/tokens Content-Type = %q, want application/problem+json", tc.name, ct)
		}

		stDelete, hdrDelete, deleteBody := doBearerJSON(t, http.MethodDelete, env.srv.URL+"/api/v1/me/tokens/"+tc.tokenID, tc.jwt, nil, nil)
		if stDelete != http.StatusForbidden {
			t.Fatalf("%s DELETE /api/v1/me/tokens/%s status = %d, want 403, body=%s", tc.name, tc.tokenID, stDelete, string(deleteBody))
		}
		if ct := hdrDelete.Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
			t.Fatalf("%s DELETE /api/v1/me/tokens Content-Type = %q, want application/problem+json", tc.name, ct)
		}
	}

	// 3. Direct DB check: zero new rows added, and revoked_at on pre-existing tokens remains NULL
	var countAfterHTTP int
	if err := env.pool.QueryRow(ctx, `SELECT COUNT(*) FROM agent_tokens`).Scan(&countAfterHTTP); err != nil {
		t.Fatalf("count agent_tokens after HTTP: %v", err)
	}
	if countAfterHTTP != countBefore {
		t.Fatalf("agent_tokens count changed after rejected HTTP requests: before=%d after=%d", countBefore, countAfterHTTP)
	}
	for _, tokID := range []string{pureExistingTokID, multiExistingTokID} {
		var revokedAt *time.Time
		if err := env.pool.QueryRow(ctx, `SELECT revoked_at FROM agent_tokens WHERE token_id = $1`, tokID).Scan(&revokedAt); err != nil {
			t.Fatalf("query revoked_at for %s: %v", tokID, err)
		}
		if revokedAt != nil {
			t.Fatalf("token %s revoked_at = %v after rejected DELETE, want NULL", tokID, *revokedAt)
		}
	}

	// 4. Direct application-layer calls to authsvc.IssueAgentToken & RevokeAgentToken with auditor Principals MUST return CodeForbidden
	jwtVerifier, err := platform.NewHMACJWTVerifier(env.jwtSecret, env.issuer)
	if err != nil {
		t.Fatalf("NewHMACJWTVerifier: %v", err)
	}
	authSvc := authsvc.NewService(authsvc.Config{
		TxManager:     platform.NewTxManager(env.pool),
		Directory:     env.authStore,
		Tokens:        env.authStore,
		JWTVerifier:   jwtVerifier,
		SessionSigner: platform.NewHMACSessionSigner(env.jwtSecret, env.issuer),
		Issuer:        env.issuer,
		IDGen:         platform.NewULIDGenerator(),
	})

	for _, tc := range []struct {
		name      string
		principal identity.Principal
		tokenID   string
	}{
		{
			name: "pure auditor principal",
			principal: identity.Principal{
				UserID: "usr-audit-viewer",
				Email:  "audit.viewer@example.com",
				Roles:  []identity.Role{identity.RoleAuditor},
				BUIDs:  []string{"bu-alpha", "bu-beta"},
				Via:    identity.ViaWeb,
			},
			tokenID: pureExistingTokID,
		},
		{
			name: "multi-role [auditor, builder] principal",
			principal: identity.Principal{
				UserID: "usr-auditor-builder",
				Email:  "aud.builder@example.com",
				Roles:  []identity.Role{identity.RoleAuditor, identity.RoleBuilder},
				BUIDs:  []string{"bu-alpha"},
				Via:    identity.ViaWeb,
			},
			tokenID: multiExistingTokID,
		},
	} {
		if _, err := authSvc.IssueAgentToken(ctx, tc.principal, "direct-app-blocked", []string{"read"}, time.Hour); errorsx.CodeOf(err) != errorsx.CodeForbidden {
			t.Fatalf("%s authSvc.IssueAgentToken code = %v, want %v (err=%v)", tc.name, errorsx.CodeOf(err), errorsx.CodeForbidden, err)
		}
		if err := authSvc.RevokeAgentToken(ctx, tc.principal, tc.tokenID); errorsx.CodeOf(err) != errorsx.CodeForbidden {
			t.Fatalf("%s authSvc.RevokeAgentToken code = %v, want %v (err=%v)", tc.name, errorsx.CodeOf(err), errorsx.CodeForbidden, err)
		}
	}

	// Re-verify DB unchanged after direct application-layer calls
	var countAfterApp int
	if err := env.pool.QueryRow(ctx, `SELECT COUNT(*) FROM agent_tokens`).Scan(&countAfterApp); err != nil {
		t.Fatalf("count agent_tokens after app calls: %v", err)
	}
	if countAfterApp != countBefore {
		t.Fatalf("agent_tokens count changed after rejected app calls: before=%d after=%d", countBefore, countAfterApp)
	}
	for _, tokID := range []string{pureExistingTokID, multiExistingTokID} {
		var revokedAt *time.Time
		if err := env.pool.QueryRow(ctx, `SELECT revoked_at FROM agent_tokens WHERE token_id = $1`, tokID).Scan(&revokedAt); err != nil {
			t.Fatalf("query revoked_at after app calls for %s: %v", tokID, err)
		}
		if revokedAt != nil {
			t.Fatalf("token %s revoked_at = %v after rejected app RevokeAgentToken, want NULL", tokID, *revokedAt)
		}
	}

	// 5. Verify AuthMiddleware blocks auditor POST/PUT/PATCH/DELETE before downstream handler, while allowing whitelisted POST /api/v1/collab/ask
	authHandler, err := httpapi.NewAuthHandler(authSvc, httpapi.AuthHandlerConfig{
		AppEnv:       "test",
		CookieSecret: []byte("stage1-mvp-p2-r7b1-cookie-secret-32b"),
	})
	if err != nil {
		t.Fatalf("NewAuthHandler: %v", err)
	}
	var downstreamHits int32
	mwHandler := authHandler.AuthMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&downstreamHits, 1)
		w.WriteHeader(http.StatusOK)
	}))
	for _, tc := range []struct {
		method string
		path   string
		want   int
		hits   int32
	}{
		{http.MethodPost, "/api/v1/me/tokens", http.StatusForbidden, 0},
		{http.MethodPut, "/api/v1/me/agent-profile", http.StatusForbidden, 0},
		{http.MethodPatch, "/api/v1/business-units/bu-alpha/decision-nodes/node-1", http.StatusForbidden, 0},
		{http.MethodDelete, "/api/v1/me/tokens/" + pureExistingTokID, http.StatusForbidden, 0},
		{http.MethodPost, "/api/v1/collab/ask/../me/tokens", http.StatusForbidden, 0},
		{http.MethodPut, "/api/v1/collab/ask", http.StatusForbidden, 0},
		{http.MethodPatch, "/api/v1/collab/ask", http.StatusForbidden, 0},
		{http.MethodDelete, "/api/v1/collab/ask", http.StatusForbidden, 0},
		{http.MethodPost, "/api/v1/collab/ask", http.StatusOK, 1},
	} {
		atomic.StoreInt32(&downstreamHits, 0)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+pureAuditorJWT)
		mwHandler.ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Fatalf("AuthMiddleware %s %s status = %d, want %d, body=%s", tc.method, tc.path, rec.Code, tc.want, rec.Body.String())
		}
		if got := atomic.LoadInt32(&downstreamHits); got != tc.hits {
			t.Fatalf("AuthMiddleware %s %s downstream hits = %d, want %d", tc.method, tc.path, got, tc.hits)
		}
	}
}

func TestP2_R8B1_PlatformAdminBusinessPlaintextAndAuditIsolation(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)
	ctx := context.Background()

	// Seed a multi-role [platform_admin, builder] user in bu-alpha
	if err := env.authStore.UpsertUser(ctx, identity.DirectoryUser{
		UserID:          "usr-r8b1-admin-builder",
		Email:           "r8b1.admin.builder@example.com",
		DisplayName:     "R8B1 Admin+Builder",
		Roles:           []identity.Role{identity.RolePlatformAdmin, identity.RoleBuilder},
		BUIDs:           []string{"bu-alpha"},
		Groups:          []string{"grp-alpha-core"},
		RevocationEpoch: 1,
	}); err != nil {
		t.Fatalf("upsert usr-r8b1-admin-builder: %v", err)
	}

	builderJWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	opsJWT := env.testJWTForUser(t, "usr-ops-release", "ops.release@example.com", []string{"operations"}, []string{"bu-alpha", "bu-beta"})
	auditorJWT := env.testJWTForUser(t, "usr-audit-viewer", "audit.viewer@example.com", []string{"auditor"}, []string{"bu-alpha", "bu-beta"})
	adminJWT := env.testJWTForUser(t, "usr-platform-admin", "sys.admin@example.com", []string{"platform_admin"}, []string{"bu-alpha", "bu-beta"})
	multiAdminBuilderJWT := env.testJWTForUser(t, "usr-r8b1-admin-builder", "r8b1.admin.builder@example.com", []string{"platform_admin", "builder"}, []string{"bu-alpha"})

	// Also mint a PAT owned by usr-platform-admin to verify agent-owned isolation
	stPat, _, patBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/me/tokens", adminJWT, nil, map[string]any{
		"name":   "admin-agent-pat",
		"scopes": []string{"mcp:read"},
	})
	if stPat != http.StatusCreated {
		t.Fatalf("mint platform_admin PAT status = %d, want 201, body=%s", stPat, string(patBody))
	}
	var adminPatResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(patBody, &adminPatResp); err != nil {
		t.Fatalf("unmarshal admin PAT: %v", err)
	}

	const sensitivePlaintext = "SECRET-ALPHA-PROMISE-2026"
	const sensitiveBindingSecret = "SECRET-ALPHA-COMMIT-2026"

	// 1. Business account (usr-alpha-builder) creates two DecisionNodes, an ImpactEdge, and a business Gate1
	stN1, _, n1Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", builderJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "spec",
		"title":         sensitivePlaintext,
		"summary":       sensitivePlaintext + " confidential roadmap",
		"owner_user_id": "usr-alpha-builder",
		"owner_role":    "builder",
		"spec_digest":   "sha256:r8b1-secret-spec",
	})
	if stN1 != http.StatusCreated {
		t.Fatalf("create node 1 status = %d, want 201, body=%s", stN1, string(n1Body))
	}
	var node1 map[string]any
	if err := json.Unmarshal(n1Body, &node1); err != nil {
		t.Fatalf("unmarshal node 1: %v", err)
	}
	node1ID := node1["node_id"].(string)

	stN2, _, n2Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", builderJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "feature",
		"title":         "Downstream Feature Node",
		"summary":       "Linked to " + sensitivePlaintext,
		"owner_user_id": "usr-alpha-builder",
		"owner_role":    "builder",
	})
	if stN2 != http.StatusCreated {
		t.Fatalf("create node 2 status = %d, want 201, body=%s", stN2, string(n2Body))
	}
	var node2 map[string]any
	if err := json.Unmarshal(n2Body, &node2); err != nil {
		t.Fatalf("unmarshal node 2: %v", err)
	}
	node2ID := node2["node_id"].(string)

	stEdge, _, edgeBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/impact-edges", builderJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"bu_id":          "bu-alpha",
		"source_node_id": node1ID,
		"target_node_id": node2ID,
		"edge_type":      "implements",
	})
	if stEdge != http.StatusCreated {
		t.Fatalf("create impact edge status = %d, want 201, body=%s", stEdge, string(edgeBody))
	}

	stG1, _, g1Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", builderJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "Gate1",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      node1ID,
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"spec_manifest": sensitiveBindingSecret,
			"base_commit":   "0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc",
		},
	})
	if stG1 != http.StatusCreated {
		t.Fatalf("open Gate1 status = %d, want 201, body=%s", stG1, string(g1Body))
	}
	var gate1 map[string]any
	if err := json.Unmarshal(g1Body, &gate1); err != nil {
		t.Fatalf("unmarshal Gate1: %v", err)
	}
	gate1ID := gate1["gate_decision_id"].(string)

	// Also open a role_grant gate on bu-alpha so GET /gates returns role_grant only for platform_admin
	stRG, _, rgBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", opsJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "role_grant",
		"target_aggregate_type":    "role_grant",
		"target_aggregate_id":      "usr-alpha-builder",
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"target_principal_id":  "usr-alpha-builder",
			"requested_role_diff":  "+seller",
			"requested_bu_scopes":  "bu-alpha",
			"justification_digest": "sha256:r8b1-role-grant",
		},
	})
	if stRG != http.StatusCreated {
		t.Fatalf("open role_grant status = %d, want 201, body=%s", stRG, string(rgBody))
	}
	var roleGrant map[string]any
	if err := json.Unmarshal(rgBody, &roleGrant); err != nil {
		t.Fatalf("unmarshal role_grant: %v", err)
	}
	roleGrantID := roleGrant["gate_decision_id"].(string)

	// 2. Verify multi-role [platform_admin, builder] cannot write business decision nodes (consistent with business Gate sign-off)
	stWriteBlocked, hdrWriteBlocked, writeBlockedBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", multiAdminBuilderJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "feature",
		"title":         "Blocked Admin+Builder Write",
		"summary":       "Should be forbidden",
		"owner_user_id": "usr-r8b1-admin-builder",
		"owner_role":    "builder",
	})
	if stWriteBlocked != http.StatusForbidden {
		t.Fatalf("[platform_admin, builder] POST decision-nodes status = %d, want 403, body=%s", stWriteBlocked, string(writeBlockedBody))
	}
	if ct := hdrWriteBlocked.Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
		t.Fatalf("[platform_admin, builder] POST decision-nodes Content-Type = %q, want application/problem+json", ct)
	}

	// 3. Verify pure platform_admin, multi-role [platform_admin, builder], and platform_admin PAT are strictly isolated from business plaintext & raw audit events
	adminCallers := []struct {
		name  string
		token string
	}{
		{"pure platform_admin (usr-platform-admin)", adminJWT},
		{"multi-role [platform_admin, builder]", multiAdminBuilderJWT},
		{"platform_admin PAT agent", adminPatResp.Token},
	}

	blockedEndpoints := []string{
		"/api/v1/business-units/bu-alpha/decision-nodes",
		"/api/v1/business-units/bu-alpha/decision-nodes/" + node1ID,
		"/api/v1/business-units/bu-alpha/impact-edges",
		"/api/v1/audit/events?bu_id=bu-alpha",
		"/api/v1/audit/events",
		"/api/v1/business-units/bu-alpha/gates/" + gate1ID,
		"/api/v1/business-units/bu-alpha/gates?gate_id=Gate1",
	}

	for _, caller := range adminCallers {
		for _, ep := range blockedEndpoints {
			st, hdr, body := doBearerJSON(t, http.MethodGet, env.srv.URL+ep, caller.token, nil, nil)
			if st != http.StatusForbidden {
				t.Fatalf("%s GET %s status = %d, want 403, body=%s", caller.name, ep, st, string(body))
			}
			if ct := hdr.Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
				t.Fatalf("%s GET %s Content-Type = %q, want application/problem+json", caller.name, ep, ct)
			}
			bodyStr := string(body)
			if strings.Contains(bodyStr, sensitivePlaintext) || strings.Contains(bodyStr, sensitiveBindingSecret) {
				t.Fatalf("%s GET %s leaked sensitive business plaintext: %s", caller.name, ep, bodyStr)
			}
		}

		// GET /gates -> 200 containing ONLY role_grant, never Gate1 or its business bindings
		stGates, _, gatesBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", caller.token, nil, nil)
		if stGates != http.StatusOK {
			t.Fatalf("%s GET /gates status = %d, want 200, body=%s", caller.name, stGates, string(gatesBody))
		}
		gatesStr := string(gatesBody)
		if strings.Contains(gatesStr, gate1ID) || strings.Contains(gatesStr, sensitiveBindingSecret) || strings.Contains(gatesStr, "Gate1") {
			t.Fatalf("%s GET /gates leaked business Gate1 plaintext: %s", caller.name, gatesStr)
		}
		var gatesResp struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(gatesBody, &gatesResp); err != nil {
			t.Fatalf("%s unmarshal /gates: %v", caller.name, err)
		}
		if len(gatesResp.Items) != 1 || gatesResp.Items[0]["gate_id"] != "role_grant" || gatesResp.Items[0]["gate_decision_id"] != roleGrantID {
			t.Fatalf("%s GET /gates items = %+v, want only role_grant %s", caller.name, gatesResp.Items, roleGrantID)
		}

		// GET /gates/{role_grant_id} -> 200
		stRGGet, _, rgGetBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+roleGrantID, caller.token, nil, nil)
		if stRGGet != http.StatusOK {
			t.Fatalf("%s GET /gates/{role_grant_id} status = %d, want 200, body=%s", caller.name, stRGGet, string(rgGetBody))
		}

		// GET /api/v1/audit/verify-chain -> 200 (pure system metadata, no business plaintext)
		stChain, _, chainBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/audit/verify-chain", caller.token, nil, nil)
		if stChain != http.StatusOK {
			t.Fatalf("%s GET /audit/verify-chain status = %d, want 200, body=%s", caller.name, stChain, string(chainBody))
		}
		chainStr := string(chainBody)
		if strings.Contains(chainStr, sensitivePlaintext) || strings.Contains(chainStr, sensitiveBindingSecret) {
			t.Fatalf("%s GET /audit/verify-chain leaked business plaintext: %s", caller.name, chainStr)
		}
		var chainResp struct {
			Valid        bool   `json:"valid"`
			TotalEvents  int64  `json:"total_events"`
			LastEventSeq int64  `json:"last_event_seq"`
			LastHash     string `json:"last_hash"`
		}
		if err := json.Unmarshal(chainBody, &chainResp); err != nil {
			t.Fatalf("%s unmarshal verify-chain: %v", caller.name, err)
		}
		if !chainResp.Valid || chainResp.TotalEvents <= 0 || chainResp.LastEventSeq <= 0 || chainResp.LastHash == "" {
			t.Fatalf("%s unexpected verify-chain metadata: %+v", caller.name, chainResp)
		}
	}

	// 4. Verify compliant business user (usr-alpha-builder) and auditor (usr-audit-viewer) still read all endpoints with 200
	for _, reader := range []struct {
		name  string
		token string
	}{
		{"business builder (usr-alpha-builder)", builderJWT},
		{"auditor (usr-audit-viewer)", auditorJWT},
	} {
		stListNodes, _, listNodesBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", reader.token, nil, nil)
		if stListNodes != http.StatusOK || !strings.Contains(string(listNodesBody), sensitivePlaintext) {
			t.Fatalf("%s GET decision-nodes status=%d body=%s", reader.name, stListNodes, string(listNodesBody))
		}

		stGetNode, _, getNodeBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+node1ID, reader.token, nil, nil)
		if stGetNode != http.StatusOK || !strings.Contains(string(getNodeBody), sensitivePlaintext) {
			t.Fatalf("%s GET decision-nodes/{id} status=%d body=%s", reader.name, stGetNode, string(getNodeBody))
		}

		stEdges, _, edgesBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/impact-edges", reader.token, nil, nil)
		if stEdges != http.StatusOK || !strings.Contains(string(edgesBody), node1ID) {
			t.Fatalf("%s GET impact-edges status=%d body=%s", reader.name, stEdges, string(edgesBody))
		}

		for _, auditEp := range []string{"/api/v1/audit/events?bu_id=bu-alpha", "/api/v1/audit/events"} {
			stAudit, _, auditBody := doBearerJSON(t, http.MethodGet, env.srv.URL+auditEp, reader.token, nil, nil)
			if stAudit != http.StatusOK || !strings.Contains(string(auditBody), sensitivePlaintext) {
				t.Fatalf("%s GET %s status=%d body=%s", reader.name, auditEp, stAudit, string(auditBody))
			}
		}

		stGetGate1, _, getGate1Body := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gate1ID, reader.token, nil, nil)
		if stGetGate1 != http.StatusOK || !strings.Contains(string(getGate1Body), sensitiveBindingSecret) {
			t.Fatalf("%s GET gates/{gate1_id} status=%d body=%s", reader.name, stGetGate1, string(getGate1Body))
		}

		stListGates, _, listGatesBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", reader.token, nil, nil)
		if stListGates != http.StatusOK || !strings.Contains(string(listGatesBody), gate1ID) || !strings.Contains(string(listGatesBody), roleGrantID) {
			t.Fatalf("%s GET gates status=%d body=%s", reader.name, stListGates, string(listGatesBody))
		}

		stChain, _, chainBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/audit/verify-chain", reader.token, nil, nil)
		if stChain != http.StatusOK {
			t.Fatalf("%s GET verify-chain status=%d body=%s", reader.name, stChain, string(chainBody))
		}
	}
}

func TestP2_R9B1_AgentPATCannotReadRawAuditEvents(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)

	builderJWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	sellerJWT := env.testJWTForUser(t, "usr-eason-seller", "eason.seller@example.com", []string{"seller"}, []string{"bu-alpha"})
	auditorJWT := env.testJWTForUser(t, "usr-audit-viewer", "audit.viewer@example.com", []string{"auditor"}, []string{"bu-alpha", "bu-beta"})

	// 1. Mint real PATs for regular business accounts (builder & seller) via POST /api/v1/me/tokens
	mintPAT := func(ownerName, jwtToken string) string {
		st, _, body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/me/tokens", jwtToken, nil, map[string]any{
			"name":   ownerName + "-pat",
			"scopes": []string{"mcp:read", "mcp:write"},
		})
		if st != http.StatusCreated {
			t.Fatalf("mint %s PAT status = %d, want 201, body=%s", ownerName, st, string(body))
		}
		var resp struct {
			Token string `json:"token"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			t.Fatalf("unmarshal %s PAT: %v", ownerName, err)
		}
		if !strings.HasPrefix(resp.Token, "pat_") {
			t.Fatalf("expected pat_ prefix for %s, got %q", ownerName, resp.Token)
		}
		return resp.Token
	}

	builderPAT := mintPAT("builder", builderJWT)
	sellerPAT := mintPAT("seller", sellerJWT)

	// 2. Create a DecisionNode containing sensitive business plaintext so raw audit events carry it
	const sensitiveAuditPayload = "SECRET-AUDIT-PAYLOAD-2026"
	stCreate, _, createBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", builderJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "spec",
		"title":         sensitiveAuditPayload,
		"summary":       sensitiveAuditPayload + " internal decision record",
		"owner_user_id": "usr-alpha-builder",
		"owner_role":    "builder",
		"spec_digest":   "sha256:r9b1-secret-audit",
	})
	if stCreate != http.StatusCreated {
		t.Fatalf("create decision node status = %d, want 201, body=%s", stCreate, string(createBody))
	}

	// 3. Both business-owner Agent PATs MUST receive 403 application/problem+json on raw audit events (with or without bu_id)
	for _, patCaller := range []struct {
		name  string
		token string
	}{
		{"builder PAT (usr-alpha-builder)", builderPAT},
		{"seller PAT (usr-eason-seller)", sellerPAT},
	} {
		for _, auditEp := range []string{"/api/v1/audit/events?bu_id=bu-alpha", "/api/v1/audit/events"} {
			st, hdr, body := doBearerJSON(t, http.MethodGet, env.srv.URL+auditEp, patCaller.token, nil, nil)
			if st != http.StatusForbidden {
				t.Fatalf("%s GET %s status = %d, want 403, body=%s", patCaller.name, auditEp, st, string(body))
			}
			if ct := hdr.Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
				t.Fatalf("%s GET %s Content-Type = %q, want application/problem+json", patCaller.name, auditEp, ct)
			}
			if strings.Contains(string(body), sensitiveAuditPayload) {
				t.Fatalf("%s GET %s leaked sensitive audit payload: %s", patCaller.name, auditEp, string(body))
			}
		}
	}

	// 4. Verify Agent PAT is also forbidden from opening role_grant and data_erasure gates (ForbiddenAgentActions)
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{
			name: "role_grant",
			body: map[string]any{
				"gate_id":                  "role_grant",
				"target_aggregate_type":    "role_grant",
				"target_aggregate_id":      "usr-alpha-builder",
				"target_aggregate_version": 1,
				"bindings": map[string]any{
					"target_principal_id":  "usr-alpha-builder",
					"requested_role_diff":  "+seller",
					"requested_bu_scopes":  "bu-alpha",
					"justification_digest": "sha256:r9b1-agent-role-grant",
				},
			},
		},
		{
			name: "data_erasure",
			body: map[string]any{
				"gate_id":                  "data_erasure",
				"target_aggregate_type":    "erasure_request",
				"target_aggregate_id":      "erasure-req-r9b1",
				"target_aggregate_version": 1,
				"bindings": map[string]any{
					"erasure_request_id": "erasure-req-r9b1",
					"subject_key_id":     "key-r9b1",
					"legal_basis_digest": "sha256:gdpr-r9b1",
				},
			},
		},
	} {
		st, hdr, body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", builderPAT, map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		}, tc.body)
		if st != http.StatusForbidden {
			t.Fatalf("builder PAT open %s gate status = %d, want 403, body=%s", tc.name, st, string(body))
		}
		if ct := hdr.Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
			t.Fatalf("builder PAT open %s gate Content-Type = %q, want application/problem+json", tc.name, ct)
		}
	}

	// 5. Positive controls: human usr-alpha-builder and usr-audit-viewer read raw audit events with 200,
	// and builder PAT still reads business decision-nodes with 200.
	for _, human := range []struct {
		name  string
		token string
	}{
		{"human builder (usr-alpha-builder)", builderJWT},
		{"human auditor (usr-audit-viewer)", auditorJWT},
	} {
		for _, auditEp := range []string{"/api/v1/audit/events?bu_id=bu-alpha", "/api/v1/audit/events"} {
			st, _, body := doBearerJSON(t, http.MethodGet, env.srv.URL+auditEp, human.token, nil, nil)
			if st != http.StatusOK || !strings.Contains(string(body), sensitiveAuditPayload) {
				t.Fatalf("%s GET %s status=%d body=%s", human.name, auditEp, st, string(body))
			}
		}
	}

	stNodes, _, nodesBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", builderPAT, nil, nil)
	if stNodes != http.StatusOK || !strings.Contains(string(nodesBody), sensitiveAuditPayload) {
		t.Fatalf("builder PAT GET decision-nodes status=%d body=%s", stNodes, string(nodesBody))
	}
}

func TestP2_R10B1_AgentPATCanOnlyReviseProposedNodes(t *testing.T) {
	env := setupP2TestServer(t, 3*time.Second)

	builderJWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	sellerJWT := env.testJWTForUser(t, "usr-eason-seller", "eason.seller@example.com", []string{"seller"}, []string{"bu-alpha"})

	// 1. Mint a real PAT for regular business account usr-alpha-builder
	stMint, _, mintBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/me/tokens", builderJWT, nil, map[string]any{
		"name":   "r10b1-builder-pat",
		"scopes": []string{"mcp:read", "mcp:write"},
	})
	if stMint != http.StatusCreated {
		t.Fatalf("mint builder PAT status = %d, want 201, body=%s", stMint, string(mintBody))
	}
	var minted struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(mintBody, &minted); err != nil {
		t.Fatalf("unmarshal PAT: %v", err)
	}
	builderPAT := minted.Token

	// Create upstream node (Proposed) and downstream node (Active) linked via depends_on
	createNode := func(title, summary string) string {
		st, _, body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", builderJWT, map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		}, map[string]any{
			"bu_id":         "bu-alpha",
			"node_type":     "feature",
			"title":         title,
			"summary":       summary,
			"owner_user_id": "usr-alpha-builder",
			"owner_role":    "builder",
		})
		if st != http.StatusCreated {
			t.Fatalf("create %s status = %d, want 201, body=%s", title, st, string(body))
		}
		var resp struct {
			NodeID string `json:"node_id"`
		}
		if err := json.Unmarshal(body, &resp); err != nil {
			t.Fatalf("unmarshal %s: %v", title, err)
		}
		return resp.NodeID
	}

	upstreamID := createNode("R10B1 Upstream Node", "Initial Proposed summary")
	downstreamID := createNode("R10B1 Downstream Node", "Initial Downstream summary")

	stConfirmDown, _, confirmDownBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+downstreamID+"/confirm", sellerJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"confirmed_by_role": "seller",
		"risk_tier":         "low",
		"confirmation_note": "confirm downstream active",
	})
	if stConfirmDown != http.StatusOK {
		t.Fatalf("confirm downstream status = %d, want 200, body=%s", stConfirmDown, string(confirmDownBody))
	}

	stEdge, _, edgeBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/impact-edges", builderJWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"source_node_id": downstreamID,
		"target_node_id": upstreamID,
		"edge_type":      "depends_on",
	})
	if stEdge != http.StatusCreated {
		t.Fatalf("create depends_on edge status = %d, want 201, body=%s", stEdge, string(edgeBody))
	}

	// 2. While upstream is Proposed, builder PAT CAN revise it -> 200 OK
	proposedIdemKey := uuid.NewString()
	const proposedRevisedSummary = "PAT revised Proposed draft"
	stPatchProposed, _, patchProposedBody := doBearerJSON(t, http.MethodPatch, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+upstreamID, builderPAT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": proposedIdemKey,
	}, map[string]any{
		"summary": proposedRevisedSummary,
	})
	if stPatchProposed != http.StatusOK {
		t.Fatalf("builder PAT PATCH Proposed node status = %d, want 200, body=%s", stPatchProposed, string(patchProposedBody))
	}

	// 3. Seller confirms upstream node -> Active (version becomes 3), and keeps downstream Active
	//    (step 2's revision of the Proposed upstream propagated Stale to the linked Active downstream).
	stConfirmUp, _, confirmUpBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+upstreamID+"/confirm", sellerJWT, map[string]string{
		"If-Match":        `"2"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"confirmed_by_role": "seller",
		"risk_tier":         "low",
		"confirmation_note": "confirm upstream active",
	})
	if stConfirmUp != http.StatusOK {
		t.Fatalf("confirm upstream status = %d, want 200, body=%s", stConfirmUp, string(confirmUpBody))
	}
	stKeepDown, _, keepDownBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+downstreamID+"/low-risk-transitions", sellerJWT, map[string]string{
		"If-Match":        `"3"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision_action":        "keep",
		"from_lifecycle_state":   "Stale",
		"target_lifecycle_state": "Active",
		"confirmation_note":      "keep downstream active after proposed draft revision",
	})
	if stKeepDown != http.StatusOK {
		t.Fatalf("keep downstream active status = %d, want 200, body=%s", stKeepDown, string(keepDownBody))
	}

	countEvents := func() int64 {
		var cnt int64
		if err := env.pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&cnt); err != nil {
			t.Fatalf("count events: %v", err)
		}
		return cnt
	}
	assertNodeUnchanged := func(expectedSummary string, expectedVer int64, expectedState string, expectedEvents int64) {
		t.Helper()
		var gotSummary, gotState string
		var gotVer int64
		if err := env.pool.QueryRow(
			context.Background(),
			`SELECT summary, aggregate_version, lifecycle_state FROM decision_nodes_projection WHERE bu_id = 'bu-alpha' AND node_id = $1`,
			upstreamID,
		).Scan(&gotSummary, &gotVer, &gotState); err != nil {
			t.Fatalf("query upstream node: %v", err)
		}
		if gotSummary != expectedSummary || gotVer != expectedVer || gotState != expectedState {
			t.Fatalf("upstream node changed unexpectedly: summary=%q ver=%d state=%s (want summary=%q ver=%d state=%s)",
				gotSummary, gotVer, gotState, expectedSummary, expectedVer, expectedState)
		}
		if gotEvents := countEvents(); gotEvents != expectedEvents {
			t.Fatalf("events count changed: got %d, want %d", gotEvents, expectedEvents)
		}
		var downState string
		if err := env.pool.QueryRow(
			context.Background(),
			`SELECT lifecycle_state FROM decision_nodes_projection WHERE bu_id = 'bu-alpha' AND node_id = $1`,
			downstreamID,
		).Scan(&downState); err != nil {
			t.Fatalf("query downstream node: %v", err)
		}
		if downState != string(decision.StateActive) {
			t.Fatalf("downstream node state = %s, want Active", downState)
		}
	}

	eventsAfterActive := countEvents()

	// 4. Same builder PAT attempts PATCH on Active node:
	//    (a) with latest If-Match ("3") and new Idempotency-Key
	//    (b) replaying step 2's old Idempotency-Key with step 2's If-Match ("1") and payload
	//    (c) replaying step 2's old Idempotency-Key with latest If-Match ("3")
	//    All MUST return 403 application/problem+json without replaying cache or mutating DB/downstream!
	for _, attempt := range []struct {
		name    string
		ifMatch string
		idemKey string
		summary string
	}{
		{"latest If-Match + new Idempotency-Key", `"3"`, uuid.NewString(), "PAT illegal active overwrite"},
		{"old step-2 Idempotency-Key + old If-Match", `"1"`, proposedIdemKey, proposedRevisedSummary},
		{"old step-2 Idempotency-Key + latest If-Match", `"3"`, proposedIdemKey, proposedRevisedSummary},
	} {
		st, hdr, body := doBearerJSON(t, http.MethodPatch, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+upstreamID, builderPAT, map[string]string{
			"If-Match":        attempt.ifMatch,
			"Idempotency-Key": attempt.idemKey,
		}, map[string]any{
			"summary": attempt.summary,
		})
		if st != http.StatusForbidden {
			t.Fatalf("builder PAT PATCH Active (%s) status = %d, want 403, body=%s", attempt.name, st, string(body))
		}
		if ct := hdr.Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
			t.Fatalf("builder PAT PATCH Active (%s) Content-Type = %q, want application/problem+json", attempt.name, ct)
		}
		assertNodeUnchanged(proposedRevisedSummary, 3, string(decision.StateActive), eventsAfterActive)
	}

	// 5. Transition upstream node to Stale (non-Proposed), then builder PAT attempts PATCH -> 403 & no DB change
	stMarkStale, _, markStaleBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+upstreamID+"/low-risk-transitions", builderJWT, map[string]string{
		"If-Match":        `"3"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision_action":        "mark_stale",
		"from_lifecycle_state":   "Active",
		"target_lifecycle_state": "Stale",
		"reason":                 "needs human review",
	})
	if stMarkStale != http.StatusOK {
		t.Fatalf("mark upstream Stale status = %d, want 200, body=%s", stMarkStale, string(markStaleBody))
	}
	eventsAfterStale := countEvents()

	stPatchStale, hdrStale, bodyStale := doBearerJSON(t, http.MethodPatch, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+upstreamID, builderPAT, map[string]string{
		"If-Match":        `"4"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"summary": "PAT illegal stale overwrite",
	})
	if stPatchStale != http.StatusForbidden {
		t.Fatalf("builder PAT PATCH Stale node status = %d, want 403, body=%s", stPatchStale, string(bodyStale))
	}
	if ct := hdrStale.Get("Content-Type"); !strings.Contains(ct, "application/problem+json") {
		t.Fatalf("builder PAT PATCH Stale Content-Type = %q, want application/problem+json", ct)
	}
	assertNodeUnchanged(proposedRevisedSummary, 4, string(decision.StateStale), eventsAfterStale)

	// 6. Control: reactivate upstream to Active, then human usr-alpha-builder JWT revises Active node -> 200 OK & propagates Stale downstream!
	stKeep, _, keepBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+upstreamID+"/low-risk-transitions", sellerJWT, map[string]string{
		"If-Match":        `"4"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision_action":        "keep",
		"from_lifecycle_state":   "Stale",
		"target_lifecycle_state": "Active",
		"confirmation_note":      "reactivate for human revise control",
	})
	if stKeep != http.StatusOK {
		t.Fatalf("reactivate upstream status = %d, want 200, body=%s", stKeep, string(keepBody))
	}

	const humanRevisedSummary = "Human builder revised Active node"
	stHumanPatch, _, humanPatchBody := doBearerJSON(t, http.MethodPatch, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+upstreamID, builderJWT, map[string]string{
		"If-Match":        `"5"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"summary": humanRevisedSummary,
	})
	if stHumanPatch != http.StatusOK {
		t.Fatalf("human builder PATCH Active node status = %d, want 200, body=%s", stHumanPatch, string(humanPatchBody))
	}

	var downStateAfter, downReasonAfter string
	if err := env.pool.QueryRow(
		context.Background(),
		`SELECT lifecycle_state, stale_reason FROM decision_nodes_projection WHERE bu_id = 'bu-alpha' AND node_id = $1`,
		downstreamID,
	).Scan(&downStateAfter, &downReasonAfter); err != nil {
		t.Fatalf("query downstream after human revise: %v", err)
	}
	if downStateAfter != string(decision.StateStale) || !strings.Contains(downReasonAfter, upstreamID) {
		t.Fatalf("expected downstream to become Stale mentioning %s, got state=%s reason=%q", upstreamID, downStateAfter, downReasonAfter)
	}
}
