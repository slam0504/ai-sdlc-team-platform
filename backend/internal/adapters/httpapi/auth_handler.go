package httpapi

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/authsvc"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// AuthHandlerConfig configures auth HTTP endpoints and PKCE state signing.
type AuthHandlerConfig struct {
	DevMockLogin             bool
	AppEnv                   string
	CookieSecret             []byte
	CookieSecure             bool
	AllowInsecureDevDefaults bool
}

// AuthHandler serves OIDC login, /me, personal Agent PATs, and admin user disable endpoints.
type AuthHandler struct {
	svc *authsvc.Service
	cfg AuthHandlerConfig
}

// NewAuthHandler constructs an AuthHandler and enforces a strong CookieSecret unless explicit dev defaults are allowed.
func NewAuthHandler(svc *authsvc.Service, cfg AuthHandlerConfig) (*AuthHandler, error) {
	appEnv := strings.ToLower(strings.TrimSpace(cfg.AppEnv))
	if len(cfg.CookieSecret) == 0 {
		if cfg.AllowInsecureDevDefaults && appEnv != "production" {
			cfg.CookieSecret = []byte("default-dev-pkce-cookie-secret-key-32b")
		} else {
			return nil, errors.New("httpapi: AuthHandler CookieSecret (>= 32 bytes) is required")
		}
	} else if len(cfg.CookieSecret) < 32 {
		return nil, errors.New("httpapi: AuthHandler CookieSecret must be >= 32 bytes")
	} else {
		cfg.CookieSecret = slices.Clone(cfg.CookieSecret)
	}
	return &AuthHandler{svc: svc, cfg: cfg}, nil
}

// RegisterRoutes registers all P2 auth and token routes on mux.
func (h *AuthHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth/google/login", h.handleGoogleLogin)
	mux.HandleFunc("GET /api/v1/auth/google/callback", h.handleGoogleCallback)
	mux.HandleFunc("POST /api/v1/auth/dev-login", h.handleDevLogin)
	mux.Handle("GET /api/v1/me", h.AuthMiddleware(http.HandlerFunc(h.handleGetMe)))
	mux.Handle("POST /api/v1/me/tokens", h.AuthMiddleware(http.HandlerFunc(h.handleCreateToken)))
	mux.Handle("GET /api/v1/me/tokens", h.AuthMiddleware(http.HandlerFunc(h.handleListTokens)))
	mux.Handle("DELETE /api/v1/me/tokens/{token_id}", h.AuthMiddleware(http.HandlerFunc(h.handleRevokeToken)))
	mux.Handle("POST /api/v1/admin/users/{user_id}/disable", h.AuthMiddleware(http.HandlerFunc(h.handleDisableUser)))
}

func (h *AuthHandler) handleGoogleLogin(w http.ResponseWriter, r *http.Request) {
	res, err := h.svc.StartGoogleLogin(r.Context(), "", "")
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	cookieVal, err := h.signPKCECookie(pkceCookiePayload{
		State:    res.State,
		Verifier: res.CodeVerifier,
		Exp:      time.Now().UTC().Add(10 * time.Minute).Unix(),
	})
	if err != nil {
		WriteProblem(w, r, errorsx.Wrap(errorsx.CodeInternal, "sign pkce cookie", err))
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     pkceCookieName,
		Value:    cookieVal,
		Path:     "/api/v1/auth/google",
		HttpOnly: true,
		Secure:   h.isCookieSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   600,
	})
	if r.URL.Query().Get("format") == "json" {
		writeJSON(w, http.StatusOK, map[string]any{
			"auth_url": res.AuthURL,
			"state":    res.State,
		})
		return
	}
	http.Redirect(w, r, res.AuthURL, http.StatusFound)
}

func (h *AuthHandler) handleGoogleCallback(w http.ResponseWriter, r *http.Request) {
	clearPKCECookie(w, h.isCookieSecure(r))

	if errParam := strings.TrimSpace(r.URL.Query().Get("error")); errParam != "" {
		WriteProblem(w, r, errorsx.New(errorsx.CodeUnauthorized, "oidc login rejected: "+errParam))
		return
	}
	cookie, err := r.Cookie(pkceCookieName)
	if err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeUnauthorized, "missing oidc state cookie"))
		return
	}
	pkceData, err := h.verifyPKCECookie(cookie.Value)
	if err != nil {
		WriteProblem(w, r, errorsx.New(errorsx.CodeUnauthorized, "invalid oidc state cookie"))
		return
	}

	state := r.URL.Query().Get("state")
	if subtle.ConstantTimeCompare([]byte(state), []byte(pkceData.State)) != 1 {
		WriteProblem(w, r, errorsx.New(errorsx.CodeUnauthorized, "oidc state mismatch"))
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		WriteProblem(w, r, errorsx.New(errorsx.CodeUnauthorized, "missing oidc authorization code"))
		return
	}

	loginRes, err := h.svc.CompleteGoogleLogin(r.Context(), code, pkceData.Verifier)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toLoginResponse(loginRes))
}

func (h *AuthHandler) handleDevLogin(w http.ResponseWriter, r *http.Request) {
	if !h.cfg.DevMockLogin || strings.EqualFold(strings.TrimSpace(h.cfg.AppEnv), "production") {
		WriteProblem(w, r, errorsx.New(errorsx.CodeNotFound, "dev-login endpoint is disabled"))
		return
	}
	rawBody, err := readLimitedBody(r.Body)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	var req devLoginRequest
	if _, err := decodeStrictJSON(rawBody, &req); err != nil {
		WriteProblem(w, r, err)
		return
	}
	loginRes, err := h.svc.DevLogin(r.Context(), req.Email)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toLoginResponse(loginRes))
}

func (h *AuthHandler) handleGetMe(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		WriteProblem(w, r, errorsx.New(errorsx.CodeUnauthorized, "authentication required"))
		return
	}
	roles := make([]string, 0, len(principal.Roles))
	for _, role := range principal.Roles {
		roles = append(roles, string(role))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":       principal.UserID,
		"email":         principal.Email,
		"display_name":  principal.DisplayName,
		"roles":         roles,
		"bu_ids":        nonNilStrings(principal.BUIDs),
		"groups":        nonNilStrings(principal.Groups),
		"is_agent":      principal.IsAgent,
		"owner_user_id": principal.OwnerUserID,
		"token_id":      principal.TokenID,
	})
}

func (h *AuthHandler) handleCreateToken(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		WriteProblem(w, r, errorsx.New(errorsx.CodeUnauthorized, "authentication required"))
		return
	}
	rawBody, err := readLimitedBody(r.Body)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	var req createTokenRequest
	if _, err := decodeStrictJSON(rawBody, &req); err != nil {
		WriteProblem(w, r, err)
		return
	}
	var ttl time.Duration
	if req.ExpiresInHours > 0 {
		ttl = time.Duration(req.ExpiresInHours) * time.Hour
	}
	minted, err := h.svc.IssueAgentToken(r.Context(), principal, req.Name, req.Scopes, ttl)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"token_id":      minted.Meta.TokenID,
		"token":         minted.PlaintextToken,
		"owner_user_id": minted.Meta.OwnerUserID,
		"name":          minted.Meta.Name,
		"scopes":        minted.Meta.Scopes,
		"expires_at":    minted.Meta.ExpiresAt,
		"created_at":    minted.Meta.CreatedAt,
	})
}

func (h *AuthHandler) handleListTokens(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		WriteProblem(w, r, errorsx.New(errorsx.CodeUnauthorized, "authentication required"))
		return
	}
	items, err := h.svc.ListAgentTokens(r.Context(), principal)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	respItems := make([]tokenMetaResponse, 0, len(items))
	for _, it := range items {
		respItems = append(respItems, toTokenMetaResponse(it))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": respItems})
}

func (h *AuthHandler) handleRevokeToken(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		WriteProblem(w, r, errorsx.New(errorsx.CodeUnauthorized, "authentication required"))
		return
	}
	tokenID := r.PathValue("token_id")
	if err := h.svc.RevokeAgentToken(r.Context(), principal, tokenID); err != nil {
		WriteProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"revoked":  true,
		"token_id": tokenID,
	})
}

func (h *AuthHandler) handleDisableUser(w http.ResponseWriter, r *http.Request) {
	principal, ok := PrincipalFromContext(r.Context())
	if !ok {
		WriteProblem(w, r, errorsx.New(errorsx.CodeUnauthorized, "authentication required"))
		return
	}
	targetUserID := r.PathValue("user_id")
	epoch, err := h.svc.DisableUser(r.Context(), principal, targetUserID)
	if err != nil {
		WriteProblem(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user_id":          targetUserID,
		"disabled":         true,
		"revocation_epoch": epoch,
	})
}

type devLoginRequest struct {
	Email string `json:"email"`
}

type createTokenRequest struct {
	Name           string   `json:"name"`
	Scopes         []string `json:"scopes"`
	ExpiresInHours int      `json:"expires_in_hours"`
}

type tokenMetaResponse struct {
	TokenID     string     `json:"token_id"`
	OwnerUserID string     `json:"owner_user_id"`
	Name        string     `json:"name"`
	Scopes      []string   `json:"scopes,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	ExpiresAt   time.Time  `json:"expires_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

func toTokenMetaResponse(m identity.AgentTokenMeta) tokenMetaResponse {
	return tokenMetaResponse{
		TokenID:     m.TokenID,
		OwnerUserID: m.OwnerUserID,
		Name:        m.Name,
		Scopes:      m.Scopes,
		RevokedAt:   m.RevokedAt,
		ExpiresAt:   m.ExpiresAt,
		CreatedAt:   m.CreatedAt,
	}
}

func toLoginResponse(res authsvc.LoginResult) map[string]any {
	roles := make([]string, 0, len(res.User.Roles))
	for _, r := range res.User.Roles {
		roles = append(roles, string(r))
	}
	return map[string]any{
		"access_token": res.AccessToken,
		"token_type":   res.TokenType,
		"expires_at":   res.ExpiresAt,
		"user": map[string]any{
			"user_id":      res.User.UserID,
			"email":        res.User.Email,
			"display_name": res.User.DisplayName,
			"roles":        roles,
			"bu_ids":       nonNilStrings(res.User.BUIDs),
			"groups":       nonNilStrings(res.User.Groups),
		},
	}
}
