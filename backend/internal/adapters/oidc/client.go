package oidc

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/ports/httpclient"

	portsoidc "github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/oidc"
)

const maxOIDCResponseBytes = 1 << 20

// Config configures the OIDC Authorization Code + PKCE + JWKS client.
type Config struct {
	IssuerURL    string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	HTTPClient   httpclient.Client
}

// Client implements ports/oidc.Client using OIDC Discovery, PKCE S256, and RS256 JWKS verification.
type Client struct {
	cfg Config
}

// NewClient constructs an OIDC Client.
func NewClient(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.IssuerURL) == "" {
		return nil, errors.New("oidc: IssuerURL is required")
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		return nil, errors.New("oidc: ClientID is required")
	}
	if cfg.HTTPClient == nil {
		return nil, errors.New("oidc: HTTPClient is required")
	}
	cfg.IssuerURL = strings.TrimRight(strings.TrimSpace(cfg.IssuerURL), "/")
	return &Client{cfg: cfg}, nil
}

type discoveryDoc struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	IDToken     string `json:"id_token"`
	Error       string `json:"error"`
	ErrorDesc   string `json:"error_description"`
}

type jwkKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Alg string `json:"alg"`
	Use string `json:"use"`
	N   string `json:"n"`
	E   string `json:"e"`
}

type jwksDoc struct {
	Keys []jwkKey `json:"keys"`
}

func (c *Client) StartAuth(ctx context.Context, state, codeVerifier string) (portsoidc.AuthStartResult, error) {
	if strings.TrimSpace(state) == "" || strings.TrimSpace(codeVerifier) == "" {
		return portsoidc.AuthStartResult{}, errorsx.New(errorsx.CodeInvalidArgument, "state and code_verifier are required")
	}
	doc, err := c.fetchDiscovery(ctx)
	if err != nil {
		return portsoidc.AuthStartResult{}, err
	}
	authURL, err := url.Parse(doc.AuthorizationEndpoint)
	if err != nil || doc.AuthorizationEndpoint == "" {
		return portsoidc.AuthStartResult{}, errorsx.New(errorsx.CodeUnavailable, "invalid oidc authorization_endpoint")
	}

	sum := sha256.Sum256([]byte(codeVerifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	q := authURL.Query()
	q.Set("response_type", "code")
	q.Set("client_id", c.cfg.ClientID)
	q.Set("redirect_uri", c.cfg.RedirectURL)
	q.Set("scope", "openid email profile")
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	authURL.RawQuery = q.Encode()

	return portsoidc.AuthStartResult{
		AuthURL:      authURL.String(),
		State:        state,
		CodeVerifier: codeVerifier,
	}, nil
}

func (c *Client) ExchangeAndVerify(ctx context.Context, code, codeVerifier string) (portsoidc.OIDCClaims, error) {
	if strings.TrimSpace(code) == "" || strings.TrimSpace(codeVerifier) == "" {
		return portsoidc.OIDCClaims{}, errorsx.New(errorsx.CodeUnauthorized, "missing authorization code or code_verifier")
	}

	doc, err := c.fetchDiscovery(ctx)
	if err != nil {
		return portsoidc.OIDCClaims{}, err
	}

	tokResp, err := c.exchangeCode(ctx, doc.TokenEndpoint, code, codeVerifier)
	if err != nil {
		return portsoidc.OIDCClaims{}, err
	}
	if strings.TrimSpace(tokResp.IDToken) == "" {
		return portsoidc.OIDCClaims{}, errorsx.New(errorsx.CodeUnauthorized, "oidc token response missing id_token")
	}

	jwks, err := c.fetchJWKS(ctx, doc.JWKSURI)
	if err != nil {
		return portsoidc.OIDCClaims{}, err
	}

	return verifyIDToken(tokResp.IDToken, jwks, c.cfg.IssuerURL, c.cfg.ClientID)
}

func (c *Client) fetchDiscovery(ctx context.Context) (discoveryDoc, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.IssuerURL+"/.well-known/openid-configuration", nil)
	if err != nil {
		return discoveryDoc{}, errorsx.Wrap(errorsx.CodeUnavailable, "build oidc discovery request", err)
	}
	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		return discoveryDoc{}, errorsx.Wrap(errorsx.CodeUnavailable, "oidc discovery endpoint unreachable", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOIDCResponseBytes))
	if err != nil {
		return discoveryDoc{}, errorsx.Wrap(errorsx.CodeUnavailable, "read oidc discovery response", err)
	}
	if resp.StatusCode != http.StatusOK {
		return discoveryDoc{}, errorsx.New(errorsx.CodeUnavailable, fmt.Sprintf("oidc discovery returned HTTP %d", resp.StatusCode))
	}
	var doc discoveryDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return discoveryDoc{}, errorsx.Wrap(errorsx.CodeUnavailable, "invalid oidc discovery json", err)
	}
	docIssuer := strings.TrimRight(strings.TrimSpace(doc.Issuer), "/")
	if docIssuer == "" || docIssuer != c.cfg.IssuerURL {
		return discoveryDoc{}, errorsx.New(errorsx.CodeUnavailable, "oidc discovery issuer mismatch")
	}
	if !isValidHTTPURL(doc.AuthorizationEndpoint) || !isValidHTTPURL(doc.TokenEndpoint) || !isValidHTTPURL(doc.JWKSURI) {
		return discoveryDoc{}, errorsx.New(errorsx.CodeUnavailable, "oidc discovery missing or invalid required endpoints")
	}
	return doc, nil
}

func isValidHTTPURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

func (c *Client) exchangeCode(ctx context.Context, tokenEndpoint, code, codeVerifier string) (tokenResponse, error) {
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", c.cfg.RedirectURL)
	form.Set("client_id", c.cfg.ClientID)
	if c.cfg.ClientSecret != "" {
		form.Set("client_secret", c.cfg.ClientSecret)
	}
	form.Set("code_verifier", codeVerifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return tokenResponse{}, errorsx.Wrap(errorsx.CodeUnavailable, "build token exchange request", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		return tokenResponse{}, errorsx.Wrap(errorsx.CodeUnavailable, "oidc token endpoint unreachable", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOIDCResponseBytes))
	if err != nil {
		return tokenResponse{}, errorsx.Wrap(errorsx.CodeUnavailable, "read oidc token response", err)
	}
	if resp.StatusCode >= 500 {
		return tokenResponse{}, errorsx.New(errorsx.CodeUnavailable, fmt.Sprintf("oidc token endpoint returned HTTP %d", resp.StatusCode))
	}
	if resp.StatusCode != http.StatusOK {
		return tokenResponse{}, errorsx.New(errorsx.CodeUnauthorized, "oidc authorization code exchange rejected")
	}
	var tokResp tokenResponse
	if err := json.Unmarshal(body, &tokResp); err != nil {
		return tokenResponse{}, errorsx.Wrap(errorsx.CodeUnauthorized, "invalid oidc token json", err)
	}
	return tokResp, nil
}

func (c *Client) fetchJWKS(ctx context.Context, jwksURI string) (jwksDoc, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return jwksDoc{}, errorsx.Wrap(errorsx.CodeUnavailable, "build oidc jwks request", err)
	}
	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		return jwksDoc{}, errorsx.Wrap(errorsx.CodeUnavailable, "oidc jwks endpoint unreachable", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOIDCResponseBytes))
	if err != nil {
		return jwksDoc{}, errorsx.Wrap(errorsx.CodeUnavailable, "read oidc jwks response", err)
	}
	if resp.StatusCode != http.StatusOK {
		return jwksDoc{}, errorsx.New(errorsx.CodeUnavailable, fmt.Sprintf("oidc jwks endpoint returned HTTP %d", resp.StatusCode))
	}
	var doc jwksDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		return jwksDoc{}, errorsx.Wrap(errorsx.CodeUnavailable, "invalid oidc jwks json", err)
	}
	if len(doc.Keys) == 0 {
		return jwksDoc{}, errorsx.New(errorsx.CodeUnavailable, "oidc jwks contains no keys")
	}
	return doc, nil
}

func verifyIDToken(idToken string, jwks jwksDoc, expectedIssuer, expectedAudience string) (portsoidc.OIDCClaims, error) {
	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(
		idToken,
		claims,
		func(tok *jwt.Token) (any, error) {
			kid, _ := tok.Header["kid"].(string)
			return selectRSAPublicKey(jwks, kid)
		},
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(expectedIssuer),
		jwt.WithAudience(expectedAudience),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !parsed.Valid {
		return portsoidc.OIDCClaims{}, errorsx.Wrap(errorsx.CodeUnauthorized, "invalid oidc id_token", err)
	}

	sub, _ := claims["sub"].(string)
	email, _ := claims["email"].(string)
	name, _ := claims["name"].(string)
	emailVerified, ok := claims["email_verified"].(bool)
	if !ok || !emailVerified {
		return portsoidc.OIDCClaims{}, errorsx.New(errorsx.CodeUnauthorized, "oidc id_token email_verified must be true")
	}
	if strings.TrimSpace(sub) == "" || strings.TrimSpace(email) == "" {
		return portsoidc.OIDCClaims{}, errorsx.New(errorsx.CodeUnauthorized, "oidc id_token missing sub or email")
	}

	return portsoidc.OIDCClaims{
		Subject:       sub,
		Email:         strings.TrimSpace(email),
		EmailVerified: true,
		Name:          name,
		Issuer:        expectedIssuer,
	}, nil
}

func selectRSAPublicKey(jwks jwksDoc, kid string) (*rsa.PublicKey, error) {
	var candidates []jwkKey
	for _, k := range jwks.Keys {
		if k.Kty != "RSA" {
			continue
		}
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if kid != "" && k.Kid != kid {
			continue
		}
		candidates = append(candidates, k)
	}
	if len(candidates) == 0 {
		return nil, errors.New("no matching RSA JWK found")
	}
	if kid == "" && len(candidates) > 1 {
		return nil, errors.New("ambiguous JWKS without kid header")
	}
	return parseRSAPublicKey(candidates[0])
}

func parseRSAPublicKey(k jwkKey) (*rsa.PublicKey, error) {
	nBytes, err := base64.RawURLEncoding.DecodeString(k.N)
	if err != nil || len(nBytes) == 0 {
		return nil, errors.New("invalid JWK modulus")
	}
	eBytes, err := base64.RawURLEncoding.DecodeString(k.E)
	if err != nil || len(eBytes) == 0 {
		return nil, errors.New("invalid JWK exponent")
	}
	n := new(big.Int).SetBytes(nBytes)
	e := int(new(big.Int).SetBytes(eBytes).Int64())
	if n.BitLen() < 2048 || e < 3 || e%2 == 0 {
		return nil, errors.New("RSA JWK does not meet minimum security parameters")
	}
	return &rsa.PublicKey{N: n, E: e}, nil
}

var _ portsoidc.Client = (*Client)(nil)
