package httpapi_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/directory"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/oidc"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/policy"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/authsvc"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

type fakeOIDCIdentity struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

type fakeOIDCServer struct {
	srv        *httptest.Server
	privKey    *rsa.PrivateKey
	rogueKey   *rsa.PrivateKey
	kid        string
	clientID   string
	clientSec  string
	mu         sync.Mutex
	nextUser   fakeOIDCIdentity
	codes      map[string]string // code -> code_challenge
	useRogue   bool
	jwksStatus int
	jwksDelay  time.Duration
}

func newFakeOIDCServer(t *testing.T) *fakeOIDCServer {
	t.Helper()
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	rogueKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rogue rsa key: %v", err)
	}
	f := &fakeOIDCServer{
		privKey:   privKey,
		rogueKey:  rogueKey,
		kid:       "test-rsa-key-1",
		clientID:  "test-google-client-id",
		clientSec: "test-google-client-secret",
		codes:     make(map[string]string),
		nextUser: fakeOIDCIdentity{
			Subject:       "google-sub-default",
			Email:         "eason.seller@example.com",
			EmailVerified: true,
			Name:          "Eason",
		},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer":                 f.srv.URL,
			"authorization_endpoint": f.srv.URL + "/authorize",
			"token_endpoint":         f.srv.URL + "/token",
			"jwks_uri":               f.srv.URL + "/jwks",
		})
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != f.clientID {
			http.Error(w, "invalid client_id", http.StatusBadRequest)
			return
		}
		if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
			http.Error(w, "pkce S256 required", http.StatusBadRequest)
			return
		}
		code := "auth-code-" + uuid.NewString()
		f.mu.Lock()
		f.codes[code] = q.Get("code_challenge")
		f.mu.Unlock()

		redir, err := url.Parse(q.Get("redirect_uri"))
		if err != nil {
			http.Error(w, "bad redirect_uri", http.StatusBadRequest)
			return
		}
		rq := redir.Query()
		rq.Set("code", code)
		rq.Set("state", q.Get("state"))
		redir.RawQuery = rq.Encode()
		http.Redirect(w, r, redir.String(), http.StatusFound)
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		code := r.FormValue("code")
		verifier := r.FormValue("code_verifier")

		f.mu.Lock()
		expectedChallenge, ok := f.codes[code]
		if ok {
			delete(f.codes, code)
		}
		user := f.nextUser
		useRogue := f.useRogue
		f.mu.Unlock()

		if !ok {
			http.Error(w, "unknown code", http.StatusBadRequest)
			return
		}
		sum := sha256.Sum256([]byte(verifier))
		actualChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
		if actualChallenge != expectedChallenge {
			http.Error(w, "pkce code_verifier mismatch", http.StatusBadRequest)
			return
		}

		signingKey := f.privKey
		if useRogue {
			signingKey = f.rogueKey
		}
		now := time.Now().UTC()
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss":            f.srv.URL,
			"aud":            f.clientID,
			"sub":            user.Subject,
			"email":          user.Email,
			"email_verified": user.EmailVerified,
			"name":           user.Name,
			"iat":            now.Unix(),
			"exp":            now.Add(10 * time.Minute).Unix(),
		})
		tok.Header["kid"] = f.kid
		idToken, err := tok.SignedString(signingKey)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "oidc-access-token",
			"token_type":   "Bearer",
			"expires_in":   600,
			"id_token":     idToken,
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		status := f.jwksStatus
		delay := f.jwksDelay
		f.mu.Unlock()

		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
		if status >= 400 {
			http.Error(w, "jwks injected error", status)
			return
		}
		nBytes := f.privKey.PublicKey.N.Bytes()
		eBytes := big.NewInt(int64(f.privKey.PublicKey.E)).Bytes()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"keys": []map[string]any{
				{
					"kty": "RSA",
					"kid": f.kid,
					"alg": "RS256",
					"use": "sig",
					"n":   base64.RawURLEncoding.EncodeToString(nBytes),
					"e":   base64.RawURLEncoding.EncodeToString(eBytes),
				},
			},
		})
	})

	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeOIDCServer) SetUser(id fakeOIDCIdentity) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextUser = id
	f.useRogue = false
	f.jwksStatus = 0
	f.jwksDelay = 0
}

func (f *fakeOIDCServer) SetFault(useRogue bool, jwksStatus int, jwksDelay time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.useRogue = useRogue
	f.jwksStatus = jwksStatus
	f.jwksDelay = jwksDelay
}

type p2TestEnv struct {
	pool      *pgxpool.Pool
	srv       *httptest.Server
	fakeOIDC  *fakeOIDCServer
	decSvc    *appdecision.Service
	authStore *postgres.AuthStore
	gateRepo  *postgres.GateRepository
	jwtSecret []byte
	issuer    string
}

func setupP2TestServer(t *testing.T, httpTimeout time.Duration) *p2TestEnv {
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

	if err := directory.LoadMockDirectory(context.Background(), filepath.Join(repoRoot, "seed", "mock_directory.yaml"), authStore, decRepo); err != nil {
		t.Fatalf("load mock directory: %v", err)
	}

	httpCli, err := platform.NewHTTPClient(httpTimeout)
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
		t.Fatalf("new oidc client with redirect: %v", err)
	}

	jwtSecret := []byte("stage1-mvp-p2-test-jwt-secret-key-at-least-32-bytes")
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

	authHandler, err := httpapi.NewAuthHandler(authSvc, httpapi.AuthHandlerConfig{
		DevMockLogin: false,
		AppEnv:       "test",
		CookieSecret: []byte("stage1-mvp-p2-cookie-secret-32bytes!!"),
	})
	if err != nil {
		t.Fatalf("new auth handler: %v", err)
	}
	decHandler := httpapi.NewDecisionHandler(decSvc, idem, httpapi.ContextPrincipalResolver{})
	gateHandler := httpapi.NewGateHandler(gateSvc, idem, authorizer, httpapi.ContextPrincipalResolver{})

	apiProtectedMux := http.NewServeMux()
	decHandler.RegisterRoutes(apiProtectedMux)
	gateHandler.RegisterRoutes(apiProtectedMux)

	authHandler.RegisterRoutes(mux)
	mux.Handle("/api/v1/business-units/", authHandler.AuthMiddleware(apiProtectedMux))
	mux.Handle("/api/v1/audit/", authHandler.AuthMiddleware(apiProtectedMux))

	return &p2TestEnv{
		pool:      pool,
		srv:       srv,
		fakeOIDC:  fakeOIDC,
		decSvc:    decSvc,
		authStore: authStore,
		gateRepo:  gateRepo,
		jwtSecret: jwtSecret,
		issuer:    issuer,
	}
}

func (e *p2TestEnv) testJWTForUser(t *testing.T, userID, email string, roles, buIDs []string) string {
	t.Helper()
	now := time.Now().UTC()
	tok, err := platform.SignHS256Token(e.jwtSecret, jwt.MapClaims{
		"iss":    e.issuer,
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

func (e *p2TestEnv) oidcLogin(t *testing.T, id fakeOIDCIdentity) (int, http.Header, []byte) {
	t.Helper()
	e.fakeOIDC.SetUser(id)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar: %v", err)
	}
	cli := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	resp, err := cli.Get(e.srv.URL + "/api/v1/auth/google/login")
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

func doBearerJSON(t *testing.T, method, targetURL, bearer string, headers map[string]string, body any) (int, http.Header, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, targetURL, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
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
		t.Fatalf("do %s %s: %v", method, targetURL, err)
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return resp.StatusCode, resp.Header, respBytes
}

func TestS1MVP_S01_1_GmailOIDCLoginAndMockDirectorySession(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S01_1",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_1_GmailOIDCLoginAndMockDirectorySession",
		"fake",
		"本機 httptest 啟動 fake OIDC/JWKS server 簽發真實 RS256 ID Token",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := setupP2TestServer(t, 3*time.Second)

	status, _, body := env.oidcLogin(t, fakeOIDCIdentity{
		Subject:       "google-sub-eason",
		Email:         "eason.seller@example.com",
		EmailVerified: true,
		Name:          "Eason Seller",
	})
	// AC-ASSERT: S1MVP_S01_1 目錄內有效 Gmail 完成 PKCE OIDC 登入回傳 200 與 Web Session JWT
	if status != http.StatusOK {
		t.Fatalf("oidc login status = %d, want 200, body=%s", status, string(body))
	}
	var loginResp struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
	}
	if err := json.Unmarshal(body, &loginResp); err != nil || loginResp.AccessToken == "" {
		t.Fatalf("missing access_token in login response: %s", string(body))
	}

	meStatus, _, meBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", loginResp.AccessToken, nil, nil)
	// AC-ASSERT: S1MVP_S01_1 /api/v1/me 回傳與 mock_directory.yaml 一致的角色、BU 清單與群組
	if meStatus != http.StatusOK {
		t.Fatalf("/api/v1/me status = %d, want 200, body=%s", meStatus, string(meBody))
	}
	var me struct {
		UserID string   `json:"user_id"`
		Email  string   `json:"email"`
		Roles  []string `json:"roles"`
		BUIDs  []string `json:"bu_ids"`
		Groups []string `json:"groups"`
	}
	if err := json.Unmarshal(meBody, &me); err != nil {
		t.Fatalf("unmarshal /me: %v", err)
	}
	if me.UserID != "usr-eason-seller" || me.Email != "eason.seller@example.com" {
		t.Fatalf("unexpected /me user: %+v", me)
	}
	if !slices.Equal(me.Roles, []string{"seller"}) || !slices.Equal(me.BUIDs, []string{"bu-alpha"}) ||
		!slices.Contains(me.Groups, "grp-sales") || !slices.Contains(me.Groups, "grp-alpha-core") {
		t.Fatalf("unexpected /me ACL claims: %+v", me)
	}
}

func TestS1MVP_S01_2_UnknownOrDisabledGmailRejected403(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S01_2",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_2_UnknownOrDisabledGmailRejected403",
		"fake",
		"本機 httptest fake OIDC server 回傳未登記或已停用之 email claim",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := setupP2TestServer(t, 3*time.Second)

	for _, tc := range []struct {
		name  string
		email string
	}{
		{"unknown email", "unregistered.stranger@gmail.com"},
		{"disabled user", "former.emp@example.com"},
	} {
		status, hdr, body := env.oidcLogin(t, fakeOIDCIdentity{
			Subject:       "sub-" + tc.email,
			Email:         tc.email,
			EmailVerified: true,
			Name:          tc.name,
		})
		// AC-ASSERT: S1MVP_S01_2 非目錄或停用 Gmail 回傳 403 application/problem+json 且不派發 Session
		if status != http.StatusForbidden {
			t.Fatalf("%s status = %d, want 403, body=%s", tc.name, status, string(body))
		}
		if !strings.Contains(hdr.Get("Content-Type"), "application/problem+json") {
			t.Fatalf("%s content-type = %q, want application/problem+json", tc.name, hdr.Get("Content-Type"))
		}
		var pd map[string]any
		if err := json.Unmarshal(body, &pd); err != nil {
			t.Fatalf("unmarshal problem: %v", err)
		}
		if _, hasTok := pd["access_token"]; hasTok {
			t.Fatalf("rejected login unexpectedly returned access_token")
		}
		assertNoSessionIssued(t, hdr, body)
	}
}

func TestS1MVP_S01_3_AgentPATIssuanceHashingAndImmediateRevocation(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S01_3",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_3_AgentPATIssuanceHashingAndImmediateRevocation",
		"fake",
		"本機測試 PostgreSQL schema + HTTP API",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := setupP2TestServer(t, 3*time.Second)
	builderJWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	adminJWT := env.testJWTForUser(t, "usr-platform-admin", "sys.admin@example.com", []string{"platform_admin"}, []string{"bu-alpha", "bu-beta"})

	// 1. Mint first PAT
	st, _, body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/me/tokens", builderJWT, nil, map[string]any{
		"name":   "codex-local",
		"scopes": []string{"mcp:read", "mcp:write"},
	})
	// AC-ASSERT: S1MVP_S01_3 核發 PAT 回傳明文 pat_... 一次並綁定 owner_user_id
	if st != http.StatusCreated {
		t.Fatalf("create token status = %d, want 201, body=%s", st, string(body))
	}
	var created struct {
		TokenID     string `json:"token_id"`
		Token       string `json:"token"`
		OwnerUserID string `json:"owner_user_id"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("unmarshal created token: %v", err)
	}
	if !strings.HasPrefix(created.Token, "pat_") || len(created.Token) < 68 || created.OwnerUserID != "usr-alpha-builder" {
		t.Fatalf("unexpected minted token payload: %+v", created)
	}

	// 2. Verify DB stores SHA-256 hash only, never plaintext
	var storedHash, storedOwner string
	if err := env.pool.QueryRow(context.Background(), `SELECT token_hash, owner_user_id FROM agent_tokens WHERE token_id = $1`, created.TokenID).Scan(&storedHash, &storedOwner); err != nil {
		t.Fatalf("query agent_tokens: %v", err)
	}
	sum := sha256.Sum256([]byte(created.Token))
	wantHash := hex.EncodeToString(sum[:])
	// AC-ASSERT: S1MVP_S01_3 agent_tokens 僅存 SHA-256 雜湊且不含明文
	if storedHash == created.Token || storedHash != wantHash || storedOwner != "usr-alpha-builder" {
		t.Fatalf("stored token mismatch: hash=%q want=%q owner=%q", storedHash, wantHash, storedOwner)
	}

	// 3. Use PAT to call /api/v1/me -> 200
	st, _, meBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", created.Token, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("PAT /me status = %d, want 200, body=%s", st, string(meBody))
	}

	// 4. Revoke PAT -> immediately 401
	st, _, delBody := doBearerJSON(t, http.MethodDelete, env.srv.URL+"/api/v1/me/tokens/"+created.TokenID, builderJWT, nil, nil)
	if st != http.StatusOK && st != http.StatusNoContent {
		t.Fatalf("revoke PAT status = %d, body=%s", st, string(delBody))
	}
	st, _, _ = doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", created.Token, nil, nil)
	// AC-ASSERT: S1MVP_S01_3 撤銷 PAT 後再次攜帶該 Token 呼叫受保護端點立即回傳 401
	if st != http.StatusUnauthorized {
		t.Fatalf("revoked PAT /me status = %d, want 401", st)
	}

	// 5. Mint second PAT, verify it works and token list never leaks plaintext, then disable owner -> both PAT and owner JWT immediately 401
	st, _, body2 := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/me/tokens", builderJWT, nil, map[string]any{
		"name": "claude-local",
	})
	if st != http.StatusCreated {
		t.Fatalf("create second PAT status = %d, body=%s", st, string(body2))
	}
	var created2 struct {
		TokenID string `json:"token_id"`
		Token   string `json:"token"`
	}
	if err := json.Unmarshal(body2, &created2); err != nil {
		t.Fatalf("unmarshal second PAT: %v", err)
	}
	if !strings.HasPrefix(created2.Token, "pat_") || len(created2.Token) < 68 {
		t.Fatalf("unexpected second PAT payload: %+v", created2)
	}
	stPreDisable, _, preDisableBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", created2.Token, nil, nil)
	if stPreDisable != http.StatusOK {
		t.Fatalf("second PAT /me before disable status = %d, want 200, body=%s", stPreDisable, string(preDisableBody))
	}
	stList, _, listBody := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me/tokens", builderJWT, nil, nil)
	if stList != http.StatusOK {
		t.Fatalf("GET /api/v1/me/tokens status = %d, want 200, body=%s", stList, string(listBody))
	}
	var listResp struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(listBody, &listResp); err != nil || len(listResp.Items) < 2 {
		t.Fatalf("unexpected GET /api/v1/me/tokens payload: %s (err=%v)", string(listBody), err)
	}
	if strings.Contains(string(listBody), "pat_") || strings.Contains(string(listBody), created.Token) || strings.Contains(string(listBody), created2.Token) {
		t.Fatalf("GET /api/v1/me/tokens leaked plaintext PAT: %s", string(listBody))
	}

	st, _, disBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/admin/users/usr-alpha-builder/disable", adminJWT, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("disable user status = %d, want 200, body=%s", st, string(disBody))
	}
	stPat2, _, _ := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", created2.Token, nil, nil)
	stJwt, _, _ := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/me", builderJWT, nil, nil)
	// AC-ASSERT: S1MVP_S01_3 停用 owner 後該 owner 之 PAT 與 Web JWT 立即失效回傳 401
	if stPat2 != http.StatusUnauthorized || stJwt != http.StatusUnauthorized {
		t.Fatalf("after disable: pat2=%d jwt=%d, want both 401", stPat2, stJwt)
	}
}

func assertNoSessionIssued(t *testing.T, hdr http.Header, body []byte) {
	t.Helper()
	for _, sc := range hdr.Values("Set-Cookie") {
		if strings.Contains(strings.ToLower(sc), "session") {
			t.Fatalf("rejected OIDC login unexpectedly set session cookie: %q", sc)
		}
	}
	var pd map[string]any
	if err := json.Unmarshal(body, &pd); err == nil {
		if _, has := pd["access_token"]; has {
			t.Fatalf("rejected OIDC login unexpectedly returned access_token: %s", string(body))
		}
		if _, has := pd["token"]; has {
			t.Fatalf("rejected OIDC login unexpectedly returned token: %s", string(body))
		}
	}
}

func TestS1MVP_S01_4_OIDCInvalidSignatureUnverifiedEmailAndJWKSFailure(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S01_4",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_4_OIDCInvalidSignatureUnverifiedEmailAndJWKSFailure",
		"fake",
		"本機 fake OIDC server 注入竄改簽章、未驗證 email 與 500/逾時故障",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := setupP2TestServer(t, 250*time.Millisecond)

	// 1. Tampered/rogue RS256 signature -> 401
	env.fakeOIDC.SetUser(fakeOIDCIdentity{Subject: "s1", Email: "eason.seller@example.com", EmailVerified: true, Name: "Eason"})
	env.fakeOIDC.SetFault(true, 0, 0)
	st, hdr, body := oidcLoginRaw(t, env)
	// AC-ASSERT: S1MVP_S01_4 ID Token 簽章無效 fail-closed 回傳 401
	if st != http.StatusUnauthorized {
		t.Fatalf("invalid signature status = %d, want 401, body=%s", st, string(body))
	}
	assertNoSessionIssued(t, hdr, body)

	// 2. email_verified=false -> 401
	env.fakeOIDC.SetUser(fakeOIDCIdentity{Subject: "s2", Email: "eason.seller@example.com", EmailVerified: false, Name: "Eason"})
	st, hdr, body = oidcLoginRaw(t, env)
	// AC-ASSERT: S1MVP_S01_4 email_verified=false fail-closed 回傳 401
	if st != http.StatusUnauthorized {
		t.Fatalf("unverified email status = %d, want 401, body=%s", st, string(body))
	}
	assertNoSessionIssued(t, hdr, body)

	// 3. JWKS HTTP 500 -> 503
	env.fakeOIDC.SetUser(fakeOIDCIdentity{Subject: "s3", Email: "eason.seller@example.com", EmailVerified: true, Name: "Eason"})
	env.fakeOIDC.SetFault(false, http.StatusInternalServerError, 0)
	st, hdr, body = oidcLoginRaw(t, env)
	// AC-ASSERT: S1MVP_S01_4 JWKS 端點回傳 500 時 fail-closed 回傳 503
	if st != http.StatusServiceUnavailable {
		t.Fatalf("jwks 500 status = %d, want 503, body=%s", st, string(body))
	}
	assertNoSessionIssued(t, hdr, body)

	// 4. JWKS timeout -> 503
	env.fakeOIDC.SetUser(fakeOIDCIdentity{Subject: "s4", Email: "eason.seller@example.com", EmailVerified: true, Name: "Eason"})
	env.fakeOIDC.SetFault(false, 0, 500*time.Millisecond)
	st, hdr, body = oidcLoginRaw(t, env)
	// AC-ASSERT: S1MVP_S01_4 JWKS 端點逾時時 fail-closed 回傳 503
	if st != http.StatusServiceUnavailable {
		t.Fatalf("jwks timeout status = %d, want 503, body=%s", st, string(body))
	}
	assertNoSessionIssued(t, hdr, body)
}

func oidcLoginRaw(t *testing.T, env *p2TestEnv) (int, http.Header, []byte) {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("cookiejar: %v", err)
	}
	cli := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	resp, err := cli.Get(env.srv.URL + "/api/v1/auth/google/login")
	if err != nil {
		t.Fatalf("oidc login raw: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, body
}

func TestS1MVP_S03_1_LowRiskSellerConfirmAndUpstreamStalePropagation(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S03_1",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S03_1_LowRiskSellerConfirmAndUpstreamStalePropagation",
		"fake",
		"本機測試 PostgreSQL 16 + 種子 BU 與節點",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := setupP2TestServer(t, 3*time.Second)
	builderJWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	sellerJWT := env.testJWTForUser(t, "usr-eason-seller", "eason.seller@example.com", []string{"seller"}, []string{"bu-alpha"})

	createNode := func(title string) string {
		actor, err := identity.NewActor("usr-alpha-builder", identity.RoleBuilder, identity.ViaWeb, "")
		if err != nil {
			t.Fatalf("new actor: %v", err)
		}
		view, err := env.decSvc.CreateNode(context.Background(), appdecision.CreateNodeCommand{
			BUID:        "bu-alpha",
			NodeType:    "feature",
			Title:       title,
			Summary:     title + " summary",
			OwnerUserID: "usr-alpha-builder",
			OwnerRole:   "builder",
			Actor:       actor,
		})
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		return string(view.NodeID)
	}

	upstreamID := createNode("Upstream Feature")
	downDependsID := createNode("Downstream Depends")
	downImplID := createNode("Downstream Implements")

	// Confirm all 3 by seller -> Active
	for _, id := range []string{upstreamID, downDependsID, downImplID} {
		st, _, body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+id+"/confirm", sellerJWT, map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": uuid.NewString(),
		}, map[string]any{
			"confirmed_by_role": "seller",
			"risk_tier":         "low",
			"confirmation_note": "approved by seller",
		})
		// AC-ASSERT: S1MVP_S03_1 seller 呼叫 POST .../confirm 將低風險草案轉為 Active
		if st != http.StatusOK {
			t.Fatalf("confirm %s status=%d body=%s", id, st, string(body))
		}
		var confirmResp map[string]any
		if err := json.Unmarshal(body, &confirmResp); err != nil {
			t.Fatalf("unmarshal confirm %s response: %v", id, err)
		}
		if confirmResp["lifecycle_state"] != "Active" {
			t.Fatalf("confirm %s lifecycle_state = %v, want Active", id, confirmResp["lifecycle_state"])
		}
	}

	// Link downstream -> upstream via depends_on and implements
	for _, edge := range []struct {
		src      string
		edgeType string
	}{
		{downDependsID, "depends_on"},
		{downImplID, "implements"},
	} {
		st, _, body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/impact-edges", builderJWT, map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		}, map[string]any{
			"source_node_id": edge.src,
			"target_node_id": upstreamID,
			"edge_type":      edge.edgeType,
		})
		if st != http.StatusCreated {
			t.Fatalf("create edge %s status=%d body=%s", edge.edgeType, st, string(body))
		}
	}

	// Revise upstream node -> must propagate Stale to downstream Active nodes in same tx
	st, _, revBody := doBearerJSON(t, http.MethodPatch, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+upstreamID, builderJWT, map[string]string{
		"If-Match":        `"2"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"summary": "Upstream contract revised",
	})
	if st != http.StatusOK {
		t.Fatalf("revise upstream status=%d body=%s", st, string(revBody))
	}

	for _, id := range []string{downDependsID, downImplID} {
		st, _, body := doBearerJSON(t, http.MethodGet, env.srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+id, builderJWT, nil, nil)
		if st != http.StatusOK {
			t.Fatalf("get downstream %s status=%d body=%s", id, st, string(body))
		}
		var node map[string]any
		_ = json.Unmarshal(body, &node)
		// AC-ASSERT: S1MVP_S03_1 上游修訂後透過 depends_on/implements 相連之下游節點自動轉為 Stale 並寫入 stale_reason
		if node["lifecycle_state"] != "Stale" || strings.TrimSpace(fmt.Sprint(node["stale_reason"])) == "" || !strings.Contains(fmt.Sprint(node["stale_reason"]), upstreamID) {
			t.Fatalf("downstream %s not stale as expected: %v", id, node)
		}
	}
}

func TestS1MVP_S03_2_HighRiskGateSoDAndDropPayingCustomerApproval(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S03_2",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S03_2_HighRiskGateSoDAndDropPayingCustomerApproval",
		"fake",
		"本機測試 PostgreSQL 16 + 多角色真實 Session JWT 與 PAT",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	env := setupP2TestServer(t, 3*time.Second)
	builder1JWT := env.testJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	builder2JWT := env.testJWTForUser(t, "usr-alpha-builder-2", "dev2.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	sellerJWT := env.testJWTForUser(t, "usr-eason-seller", "eason.seller@example.com", []string{"seller"}, []string{"bu-alpha"})
	ownerJWT := env.testJWTForUser(t, "usr-uria-owner", "uria.buowner@example.com", []string{"bu_owner"}, []string{"bu-alpha", "bu-beta"})
	auditorJWT := env.testJWTForUser(t, "usr-audit-viewer", "audit.viewer@example.com", []string{"auditor"}, []string{"bu-alpha", "bu-beta"})
	adminJWT := env.testJWTForUser(t, "usr-platform-admin", "sys.admin@example.com", []string{"platform_admin"}, []string{"bu-alpha", "bu-beta"})

	// Create a high-risk spec node as builder1
	actor, err := identity.NewActor("usr-alpha-builder", identity.RoleBuilder, identity.ViaWeb, "")
	if err != nil {
		t.Fatalf("new actor: %v", err)
	}
	nodeView, err := env.decSvc.CreateNode(context.Background(), appdecision.CreateNodeCommand{
		BUID:                  "bu-alpha",
		NodeType:              "spec",
		Title:                 "Billing Engine Spec",
		Summary:               "High risk spec with paying customers",
		OwnerUserID:           "usr-alpha-builder",
		OwnerRole:             "builder",
		ActivePayingCustomers: 5,
		Actor:                 actor,
	})
	if err != nil {
		t.Fatalf("create spec node: %v", err)
	}
	nodeID := string(nodeView.NodeID)

	// 1. Open Gate1 as builder1 with policy-required bindings
	st, _, g1Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", builder1JWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "Gate1",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      nodeID,
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"spec_manifest": "sha256:spec-billing-v1",
			"base_commit":   "0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc",
		},
	})
	// AC-ASSERT: S1MVP_S03_2 開立高風險 Gate1 送審單回傳 201 與 pending 狀態
	if st != http.StatusCreated {
		t.Fatalf("open Gate1 status=%d body=%s", st, string(g1Body))
	}
	var g1 map[string]any
	if err := json.Unmarshal(g1Body, &g1); err != nil {
		t.Fatalf("unmarshal Gate1 response: %v", err)
	}
	if g1["state"] != "pending" {
		t.Fatalf("open Gate1 state = %v, want pending", g1["state"])
	}
	g1ID, _ := g1["gate_decision_id"].(string)
	if g1ID == "" {
		t.Fatalf("open Gate1 missing gate_decision_id: %s", string(g1Body))
	}

	// Mint agent PAT for builder2
	st, _, patBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/me/tokens", builder2JWT, nil, map[string]any{
		"name": "peer-agent",
	})
	if st != http.StatusCreated {
		t.Fatalf("mint PAT status=%d body=%s", st, string(patBody))
	}
	var patOut struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(patBody, &patOut)

	// Forbidden sign-offs on Gate1: author self-approval, agent, auditor, platform_admin
	for _, tc := range []struct {
		name  string
		token string
	}{
		{"author self-approval", builder1JWT},
		{"agent principal", patOut.Token},
		{"auditor", auditorJWT},
		{"platform_admin", adminJWT},
	} {
		st, _, body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+g1ID+"/decisions", tc.token, map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": uuid.NewString(),
		}, map[string]any{
			"decision": "approve",
			"note":     "attempt " + tc.name,
		})
		// AC-ASSERT: S1MVP_S03_2 作者自審、agent、auditor 與 platform_admin 業務簽核一律回傳 403
		if st != http.StatusForbidden {
			t.Fatalf("%s on Gate1 status = %d, want 403, body=%s", tc.name, st, string(body))
		}
	}

	// Peer builder approves Gate1 -> active
	st, _, g1AppBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+g1ID+"/decisions", builder2JWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "peer builder sign-off",
	})
	if st != http.StatusOK {
		t.Fatalf("peer builder Gate1 approve status=%d body=%s", st, string(g1AppBody))
	}
	var g1Active map[string]any
	_ = json.Unmarshal(g1AppBody, &g1Active)
	if g1Active["state"] != "active" {
		t.Fatalf("Gate1 state = %v, want active", g1Active["state"])
	}

	// Register a second bu_owner in bu-alpha to verify min_approvers=2 without mandatory seller still stays pending
	if err := env.authStore.UpsertUser(context.Background(), identity.DirectoryUser{
		UserID:          "usr-alpha-owner-2",
		Email:           "owner2.alpha@example.com",
		DisplayName:     "Alpha Co-Owner",
		Roles:           []identity.Role{identity.RoleBUOwner},
		BUIDs:           []string{"bu-alpha"},
		Groups:          []string{"grp-exec", "grp-alpha-core"},
		RevocationEpoch: 1,
	}); err != nil {
		t.Fatalf("upsert second bu_owner: %v", err)
	}
	owner2JWT := env.testJWTForUser(t, "usr-alpha-owner-2", "owner2.alpha@example.com", []string{"bu_owner"}, []string{"bu-alpha"})

	// 2. Open drop_paying_customer Gate as builder1 with policy-required bindings
	st, _, gDropBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", builder1JWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "drop_paying_customer",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      nodeID,
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"promise_version_digest":         "sha256:promise-billing-v1",
			"affected_paying_customer_count": 5,
			"customer_migration_plan_digest": "sha256:migration-plan-v1",
			"why_context_snapshot":           "sha256:why-context-v1",
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("open drop_paying_customer status=%d body=%s", st, string(gDropBody))
	}
	var gDrop map[string]any
	if err := json.Unmarshal(gDropBody, &gDrop); err != nil {
		t.Fatalf("unmarshal drop_paying_customer: %v", err)
	}
	gDropID := gDrop["gate_decision_id"].(string)

	// Vote 1: bu_owner alone -> stays pending (needs min_approvers=2 and mandatory seller)
	st, hdr, v1Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gDropID+"/decisions", ownerJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "bu_owner approval",
	})
	// AC-ASSERT: S1MVP_S03_2 drop_paying_customer 僅 1 票或缺 seller 時維持 pending
	if st != http.StatusOK {
		t.Fatalf("bu_owner vote status=%d body=%s", st, string(v1Body))
	}
	var v1 map[string]any
	if err := json.Unmarshal(v1Body, &v1); err != nil {
		t.Fatalf("unmarshal v1 response: %v", err)
	}
	if v1["state"] != "pending" {
		t.Fatalf("drop_paying_customer after 1 bu_owner vote state = %v, want pending", v1["state"])
	}
	if apps, _ := v1["approvals"].([]any); len(apps) != 1 {
		t.Fatalf("drop_paying_customer after 1 vote len(approvals) = %d, want 1", len(apps))
	}

	// Duplicate vote by same bu_owner -> 409/422
	etagAfterV1 := hdr.Get("ETag")
	if etagAfterV1 == "" {
		etagAfterV1 = fmt.Sprintf(`"%v"`, v1["aggregate_version"])
	}
	stDup, _, dupBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gDropID+"/decisions", ownerJWT, map[string]string{
		"If-Match":        etagAfterV1,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "duplicate vote",
	})
	if stDup != http.StatusConflict && stDup != http.StatusUnprocessableEntity {
		t.Fatalf("duplicate vote status = %d, want 409 or 422, body=%s", stDup, string(dupBody))
	}

	// Vote 2: second distinct bu_owner (2 approvals >= min_approvers=2, still missing mandatory seller) -> MUST stay pending
	st, hdrV2, v2OwnerBody := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gDropID+"/decisions", owner2JWT, map[string]string{
		"If-Match":        etagAfterV1,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "second bu_owner approval without seller",
	})
	if st != http.StatusOK {
		t.Fatalf("second bu_owner vote status=%d body=%s", st, string(v2OwnerBody))
	}
	var v2Owner map[string]any
	if err := json.Unmarshal(v2OwnerBody, &v2Owner); err != nil {
		t.Fatalf("unmarshal v2Owner response: %v", err)
	}
	if v2Owner["state"] != "pending" {
		t.Fatalf("drop_paying_customer after 2 bu_owner votes without seller state = %v, want pending", v2Owner["state"])
	}
	if apps, _ := v2Owner["approvals"].([]any); len(apps) != 2 {
		t.Fatalf("drop_paying_customer after 2 bu_owner votes len(approvals) = %d, want 2", len(apps))
	}

	// Vote 3: mandatory seller -> active
	etagAfterV2 := hdrV2.Get("ETag")
	if etagAfterV2 == "" {
		etagAfterV2 = fmt.Sprintf(`"%v"`, v2Owner["aggregate_version"])
	}
	st, _, v3Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gDropID+"/decisions", sellerJWT, map[string]string{
		"If-Match":        etagAfterV2,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "seller customer migration confirmed",
	})
	if st != http.StatusOK {
		t.Fatalf("seller vote status=%d body=%s", st, string(v3Body))
	}
	var v3 map[string]any
	if err := json.Unmarshal(v3Body, &v3); err != nil {
		t.Fatalf("unmarshal v3 response: %v", err)
	}
	if v3["state"] != "active" {
		t.Fatalf("drop_paying_customer after 2 bu_owner + seller state = %v, want active", v3["state"])
	}
	if apps, _ := v3["approvals"].([]any); len(apps) != 3 {
		t.Fatalf("drop_paying_customer 3-vote path len(approvals) = %d, want 3", len(apps))
	}

	// 3. Independent drop_paying_customer Gate: verify 2-vote immediate activation (bu_owner -> pending, seller -> active with 2 approvals)
	st, _, gDrop2Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates", builder1JWT, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "drop_paying_customer",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      nodeID,
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"promise_version_digest":         "sha256:promise-billing-v2",
			"affected_paying_customer_count": 5,
			"customer_migration_plan_digest": "sha256:migration-plan-v2",
			"why_context_snapshot":           "sha256:why-context-v2",
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("open second drop_paying_customer status=%d body=%s", st, string(gDrop2Body))
	}
	var gDrop2 map[string]any
	if err := json.Unmarshal(gDrop2Body, &gDrop2); err != nil {
		t.Fatalf("unmarshal second drop_paying_customer: %v", err)
	}
	gDrop2ID := gDrop2["gate_decision_id"].(string)

	st, hdr2, twoV1Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gDrop2ID+"/decisions", ownerJWT, map[string]string{
		"If-Match":        `"1"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "bu_owner vote 1 of 2",
	})
	if st != http.StatusOK {
		t.Fatalf("2-vote path bu_owner vote status=%d body=%s", st, string(twoV1Body))
	}
	var twoV1 map[string]any
	if err := json.Unmarshal(twoV1Body, &twoV1); err != nil {
		t.Fatalf("unmarshal twoV1 response: %v", err)
	}
	if twoV1["state"] != "pending" {
		t.Fatalf("2-vote path after bu_owner vote state = %v, want pending", twoV1["state"])
	}
	if apps, _ := twoV1["approvals"].([]any); len(apps) != 1 {
		t.Fatalf("2-vote path after bu_owner vote len(approvals) = %d, want 1", len(apps))
	}

	etagTwoV1 := hdr2.Get("ETag")
	if etagTwoV1 == "" {
		etagTwoV1 = fmt.Sprintf(`"%v"`, twoV1["aggregate_version"])
	}
	stDup2, _, dup2Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gDrop2ID+"/decisions", ownerJWT, map[string]string{
		"If-Match":        etagTwoV1,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "duplicate bu_owner vote on 2-vote gate",
	})
	if stDup2 != http.StatusConflict && stDup2 != http.StatusUnprocessableEntity {
		t.Fatalf("2-vote path duplicate vote status = %d, want 409 or 422, body=%s", stDup2, string(dup2Body))
	}

	st, _, twoV2Body := doBearerJSON(t, http.MethodPost, env.srv.URL+"/api/v1/business-units/bu-alpha/gates/"+gDrop2ID+"/decisions", sellerJWT, map[string]string{
		"If-Match":        etagTwoV1,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"decision": "approve",
		"note":     "seller vote 2 of 2 activates immediately",
	})
	// AC-ASSERT: S1MVP_S03_2 補齊 2 位合規不同簽核人含 seller 後於第 2 票立即轉為 active
	if st != http.StatusOK {
		t.Fatalf("2-vote path seller vote status=%d body=%s", st, string(twoV2Body))
	}
	var twoV2 map[string]any
	if err := json.Unmarshal(twoV2Body, &twoV2); err != nil {
		t.Fatalf("unmarshal twoV2 response: %v", err)
	}
	if twoV2["state"] != "active" {
		t.Fatalf("drop_paying_customer after bu_owner + seller 2nd vote state = %v, want active", twoV2["state"])
	}
	if apps, _ := twoV2["approvals"].([]any); len(apps) != 2 {
		t.Fatalf("drop_paying_customer 2-vote path len(approvals) = %d, want 2", len(apps))
	}
}
