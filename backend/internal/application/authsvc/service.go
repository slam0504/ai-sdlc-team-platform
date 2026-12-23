package authsvc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/auth"
	"github.com/slam0504/go-ddd-core/ports/database"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/directory"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/oidc"
)

const (
	defaultSessionTTL = 24 * time.Hour
	defaultTokenTTL   = 30 * 24 * time.Hour
)

// Config configures authsvc.Service dependencies.
type Config struct {
	TxManager     database.TxManager
	Directory     directory.Store
	Tokens        agentbridge.TokenStore
	OIDC          oidc.Client
	Authorizer    auth.Authorizer
	JWTVerifier   auth.TokenVerifier
	SessionSigner oidc.SessionTokenSigner
	Issuer        string
	SessionTTL    time.Duration
	IDGen         idgen.Generator
}

// LoginResult captures an issued Web Session JWT and directory user profile.
type LoginResult struct {
	AccessToken string
	TokenType   string
	ExpiresAt   time.Time
	User        identity.DirectoryUser
}

// Service orchestrates OIDC login, directory ACL, Web JWT issuance, and Agent PAT lifecycle.
type Service struct {
	cfg Config
	now func() time.Time
}

// NewService constructs authsvc.Service via constructor injection.
func NewService(cfg Config) *Service {
	if cfg.TxManager == nil {
		panic("application/authsvc: NewService TxManager must not be nil")
	}
	if cfg.IDGen == nil {
		panic("application/authsvc: NewService IDGen must not be nil")
	}
	if cfg.SessionSigner == nil {
		panic("application/authsvc: NewService SessionSigner must not be nil")
	}
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = defaultSessionTTL
	}
	return &Service{
		cfg: cfg,
		now: func() time.Time { return time.Now().UTC().Truncate(time.Microsecond) },
	}
}

func (s *Service) StartGoogleLogin(ctx context.Context, state, codeVerifier string) (oidc.AuthStartResult, error) {
	if s.cfg.OIDC == nil {
		return oidc.AuthStartResult{}, errorsx.New(errorsx.CodeUnavailable, "oidc client not configured")
	}
	if strings.TrimSpace(state) == "" {
		var err error
		state, err = randomBase64URL(24)
		if err != nil {
			return oidc.AuthStartResult{}, errorsx.Wrap(errorsx.CodeInternal, "generate oauth state", err)
		}
	}
	if strings.TrimSpace(codeVerifier) == "" {
		var err error
		codeVerifier, err = randomBase64URL(32)
		if err != nil {
			return oidc.AuthStartResult{}, errorsx.Wrap(errorsx.CodeInternal, "generate pkce code_verifier", err)
		}
	}
	return s.cfg.OIDC.StartAuth(ctx, state, codeVerifier)
}

func (s *Service) CompleteGoogleLogin(ctx context.Context, code, codeVerifier string) (LoginResult, error) {
	if s.cfg.OIDC == nil {
		return LoginResult{}, errorsx.New(errorsx.CodeUnavailable, "oidc client not configured")
	}
	claims, err := s.cfg.OIDC.ExchangeAndVerify(ctx, code, codeVerifier)
	if err != nil {
		return LoginResult{}, err
	}
	if !claims.EmailVerified {
		return LoginResult{}, errorsx.New(errorsx.CodeUnauthorized, "oidc email is not verified")
	}
	return s.issueSessionForEmail(ctx, claims.Email)
}

func (s *Service) DevLogin(ctx context.Context, email string) (LoginResult, error) {
	email = strings.TrimSpace(email)
	if email == "" {
		return LoginResult{}, errorsx.New(errorsx.CodeInvalidArgument, "email is required")
	}
	return s.issueSessionForEmail(ctx, email)
}

func (s *Service) issueSessionForEmail(ctx context.Context, email string) (LoginResult, error) {
	user, err := s.cfg.Directory.LookupByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, directory.ErrUserNotFound) {
			return LoginResult{}, errorsx.New(errorsx.CodeForbidden, "email is not registered in directory")
		}
		return LoginResult{}, errorsx.Wrap(errorsx.CodeInternal, "directory lookup failed", err)
	}
	if user.Disabled {
		return LoginResult{}, errorsx.New(errorsx.CodeForbidden, "user account is disabled")
	}
	if len(user.Roles) == 0 {
		return LoginResult{}, errorsx.New(errorsx.CodeForbidden, "user has no assigned roles")
	}

	now := s.now()
	expiresAt := now.Add(s.cfg.SessionTTL)
	roles := make([]string, 0, len(user.Roles))
	for _, r := range user.Roles {
		roles = append(roles, string(r))
	}
	epoch := user.RevocationEpoch
	if epoch <= 0 {
		epoch = 1
	}

	signed, err := s.cfg.SessionSigner.SignSession(oidc.SessionClaims{
		Subject:         user.UserID,
		Email:           user.Email,
		Roles:           roles,
		RevocationEpoch: epoch,
		Issuer:          s.cfg.Issuer,
		IssuedAt:        now,
		ExpiresAt:       expiresAt,
	})
	if err != nil {
		return LoginResult{}, errorsx.Wrap(errorsx.CodeInternal, "sign session jwt", err)
	}

	return LoginResult{
		AccessToken: signed,
		TokenType:   "Bearer",
		ExpiresAt:   expiresAt,
		User:        user,
	}, nil
}

func (s *Service) AuthenticateBearer(ctx context.Context, token string) (identity.Principal, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return identity.Principal{}, errorsx.New(errorsx.CodeUnauthorized, "missing bearer token")
	}
	if strings.HasPrefix(token, "pat_") {
		return s.authenticatePAT(ctx, token)
	}
	return s.authenticateJWT(ctx, token)
}

func (s *Service) authenticatePAT(ctx context.Context, rawPAT string) (identity.Principal, error) {
	if s.cfg.Tokens == nil {
		return identity.Principal{}, errorsx.New(errorsx.CodeUnauthorized, "agent token store not available")
	}
	hash := hashTokenSHA256(rawPAT)
	meta, err := s.cfg.Tokens.LookupByHash(ctx, hash)
	if err != nil {
		if errors.Is(err, agentbridge.ErrNotFound) {
			return identity.Principal{}, errorsx.New(errorsx.CodeUnauthorized, "invalid agent token")
		}
		return identity.Principal{}, errorsx.Wrap(errorsx.CodeInternal, "lookup agent token", err)
	}
	if !meta.IsActive(s.now()) {
		return identity.Principal{}, errorsx.New(errorsx.CodeUnauthorized, "agent token is revoked or expired")
	}
	owner, err := s.cfg.Directory.LookupByUserID(ctx, meta.OwnerUserID)
	if err != nil {
		if errors.Is(err, directory.ErrUserNotFound) {
			return identity.Principal{}, errorsx.New(errorsx.CodeUnauthorized, "token owner no longer exists")
		}
		return identity.Principal{}, errorsx.Wrap(errorsx.CodeInternal, "lookup token owner", err)
	}
	if owner.Disabled {
		return identity.Principal{}, errorsx.New(errorsx.CodeUnauthorized, "token owner account is disabled")
	}
	return identity.Principal{
		UserID:          meta.TokenID,
		Email:           owner.Email,
		DisplayName:     fmt.Sprintf("%s (Agent: %s)", owner.DisplayName, meta.Name),
		Roles:           owner.Roles,
		BUIDs:           owner.BUIDs,
		Groups:          owner.Groups,
		IsAgent:         true,
		OwnerUserID:     owner.UserID,
		Via:             identity.ViaWeb,
		TokenID:         meta.TokenID,
		Scopes:          meta.Scopes,
		RevocationEpoch: owner.RevocationEpoch,
	}, nil
}

func (s *Service) authenticateJWT(ctx context.Context, rawJWT string) (identity.Principal, error) {
	if s.cfg.JWTVerifier == nil {
		return identity.Principal{}, errorsx.New(errorsx.CodeUnauthorized, "jwt verifier not configured")
	}
	ident, err := s.cfg.JWTVerifier.Verify(ctx, rawJWT)
	if err != nil {
		return identity.Principal{}, errorsx.Wrap(errorsx.CodeUnauthorized, "invalid or expired session token", err)
	}
	epoch, ok := extractInt64Claim(ident.Claims, "epoch")
	if !ok || epoch <= 0 {
		return identity.Principal{}, errorsx.New(errorsx.CodeUnauthorized, "missing session revocation epoch")
	}
	user, err := s.cfg.Directory.LookupByUserID(ctx, ident.Subject)
	if err != nil {
		if errors.Is(err, directory.ErrUserNotFound) {
			return identity.Principal{}, errorsx.Wrap(errorsx.CodeUnauthorized, "user not found in directory", auth.ErrTokenInvalid)
		}
		return identity.Principal{}, errorsx.Wrap(errorsx.CodeInternal, "lookup user", err)
	}
	if user.Disabled || user.RevocationEpoch != epoch {
		return identity.Principal{}, errorsx.Wrap(errorsx.CodeUnauthorized, "session has been revoked or user is disabled", auth.ErrTokenInvalid)
	}
	mfaVerified, _ := ident.Claims["mfa_verified"].(bool)
	return identity.Principal{
		UserID:          user.UserID,
		Email:           user.Email,
		DisplayName:     user.DisplayName,
		Roles:           user.Roles,
		BUIDs:           user.BUIDs,
		Groups:          user.Groups,
		IsAgent:         false,
		Via:             identity.ViaWeb,
		RevocationEpoch: user.RevocationEpoch,
		MFAVerified:     mfaVerified,
	}, nil
}

func (s *Service) IssueAgentToken(ctx context.Context, principal identity.Principal, name string, scopes []string, ttl time.Duration) (agentbridge.TokenMintResult, error) {
	if principal.IsAgent {
		return agentbridge.TokenMintResult{}, errorsx.New(errorsx.CodeForbidden, "agents cannot issue personal agent tokens")
	}
	if principal.HasRole(identity.RoleAuditor) || principal.OwnerHasRole(identity.RoleAuditor) {
		return agentbridge.TokenMintResult{}, errorsx.New(errorsx.CodeForbidden, "auditor role is strictly read-only")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return agentbridge.TokenMintResult{}, errorsx.New(errorsx.CodeInvalidArgument, "token name is required")
	}
	if ttl <= 0 {
		ttl = defaultTokenTTL
	}

	var rnd [32]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return agentbridge.TokenMintResult{}, errorsx.Wrap(errorsx.CodeInternal, "generate random token", err)
	}
	plaintext := "pat_" + hex.EncodeToString(rnd[:])
	tokenHash := hashTokenSHA256(plaintext)
	now := s.now()
	meta := identity.AgentTokenMeta{
		TokenID:     "tok-" + strings.ToLower(s.cfg.IDGen.New()),
		OwnerUserID: principal.UserID,
		Name:        name,
		Scopes:      scopes,
		ExpiresAt:   now.Add(ttl),
		CreatedAt:   now,
	}
	if err := s.cfg.Tokens.Create(ctx, meta, tokenHash); err != nil {
		return agentbridge.TokenMintResult{}, errorsx.Wrap(errorsx.CodeInternal, "persist agent token", err)
	}
	return agentbridge.TokenMintResult{
		PlaintextToken: plaintext,
		Meta:           meta,
	}, nil
}

func (s *Service) ListAgentTokens(ctx context.Context, principal identity.Principal) ([]identity.AgentTokenMeta, error) {
	if principal.IsAgent {
		return nil, errorsx.New(errorsx.CodeForbidden, "agents cannot list personal agent tokens")
	}
	items, err := s.cfg.Tokens.ListByOwner(ctx, principal.UserID)
	if err != nil {
		return nil, errorsx.Wrap(errorsx.CodeInternal, "list agent tokens", err)
	}
	return items, nil
}

func (s *Service) RevokeAgentToken(ctx context.Context, principal identity.Principal, tokenID string) error {
	if principal.IsAgent {
		return errorsx.New(errorsx.CodeForbidden, "agents cannot revoke personal agent tokens")
	}
	if principal.HasRole(identity.RoleAuditor) || principal.OwnerHasRole(identity.RoleAuditor) {
		return errorsx.New(errorsx.CodeForbidden, "auditor role is strictly read-only")
	}
	tokenID = strings.TrimSpace(tokenID)
	if tokenID == "" {
		return errorsx.New(errorsx.CodeInvalidArgument, "token_id is required")
	}
	if err := s.cfg.Tokens.Revoke(ctx, principal.UserID, tokenID, s.now()); err != nil {
		if errors.Is(err, agentbridge.ErrNotFound) {
			return errorsx.New(errorsx.CodeNotFound, "agent token not found")
		}
		return errorsx.Wrap(errorsx.CodeInternal, "revoke agent token", err)
	}
	return nil
}

func (s *Service) DisableUser(ctx context.Context, actor identity.Principal, targetUserID string) (int64, error) {
	if actor.IsAgent {
		return 0, errorsx.New(errorsx.CodeForbidden, "agents cannot disable user accounts")
	}
	if actor.HasRole(identity.RoleAuditor) || actor.OwnerHasRole(identity.RoleAuditor) {
		return 0, errorsx.New(errorsx.CodeForbidden, "auditor role is strictly read-only")
	}
	targetUserID = strings.TrimSpace(targetUserID)
	if targetUserID == "" {
		return 0, errorsx.New(errorsx.CodeInvalidArgument, "target user_id is required")
	}
	if !actor.HasRole(identity.RolePlatformAdmin) && !actor.HasRole(identity.RoleBUOwner) {
		return 0, errorsx.New(errorsx.CodeForbidden, "only platform_admin or bu_owner can disable users")
	}

	var epoch int64
	runDisable := func(txCtx context.Context) error {
		target, txErr := s.cfg.Directory.LookupByUserID(txCtx, targetUserID)
		if txErr != nil {
			if errors.Is(txErr, directory.ErrUserNotFound) {
				return errorsx.New(errorsx.CodeNotFound, "user not found")
			}
			return errorsx.Wrap(errorsx.CodeInternal, "lookup target user", txErr)
		}

		if !actor.HasRole(identity.RolePlatformAdmin) {
			if len(target.BUIDs) == 0 {
				return errorsx.New(errorsx.CodeForbidden, "bu_owner cannot disable users without business unit assignment")
			}
			for _, bu := range target.BUIDs {
				if !actor.CanAccessBU(bu) {
					return errorsx.New(errorsx.CodeForbidden, "bu_owner can only disable users within their assigned business units")
				}
			}
		}

		if s.cfg.Authorizer != nil {
			roles := make([]string, 0, len(actor.Roles))
			for _, r := range actor.Roles {
				roles = append(roles, string(r))
			}
			caller := auth.Identity{
				Subject: actor.UserID,
				Roles:   roles,
				Claims: map[string]any{
					"is_agent":      actor.IsAgent,
					"bu_ids":        actor.BUIDs,
					"target_bu_ids": target.BUIDs,
				},
			}
			if authErr := s.cfg.Authorizer.Allow(txCtx, caller, "admin:disable_user", auth.Resource{Type: "user", ID: targetUserID}); authErr != nil {
				if errors.Is(authErr, auth.ErrForbidden) {
					return errorsx.New(errorsx.CodeForbidden, "forbidden to disable user outside authorized scope")
				}
				return authErr
			}
		}

		epoch, txErr = s.cfg.Directory.SetDisabled(txCtx, targetUserID, true)
		if txErr != nil {
			if errors.Is(txErr, directory.ErrUserNotFound) {
				return errorsx.New(errorsx.CodeNotFound, "user not found")
			}
			return errorsx.Wrap(errorsx.CodeInternal, "disable user", txErr)
		}
		if s.cfg.Tokens != nil {
			if txErr := s.cfg.Tokens.RevokeAllByOwner(txCtx, targetUserID, s.now()); txErr != nil {
				return errorsx.Wrap(errorsx.CodeInternal, "revoke owner agent tokens", txErr)
			}
		}
		return nil
	}

	if err := s.cfg.TxManager.WithinTx(ctx, runDisable); err != nil {
		return 0, err
	}
	return epoch, nil
}

func hashTokenSHA256(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}

func randomBase64URL(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func extractInt64Claim(claims map[string]any, key string) (int64, bool) {
	if claims == nil {
		return 0, false
	}
	v, ok := claims[key]
	if !ok {
		return 0, false
	}
	switch n := v.(type) {
	case int64:
		return n, true
	case int:
		return int64(n), true
	case float64:
		return int64(n), true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	default:
		return 0, false
	}
}
