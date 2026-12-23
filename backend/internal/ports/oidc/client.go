package oidc

import "context"

// OIDCClaims represents verified identity claims extracted from an OIDC ID Token.
type OIDCClaims struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
	Issuer        string
}

// AuthStartResult carries the authorization URL, state, and PKCE verifier.
type AuthStartResult struct {
	AuthURL      string
	State        string
	CodeVerifier string
}

// Client abstracts Google (Gmail) OAuth 2.0 / OIDC Authorization Code + PKCE flows.
type Client interface {
	StartAuth(ctx context.Context, state, codeVerifier string) (AuthStartResult, error)
	ExchangeAndVerify(ctx context.Context, code, codeVerifier string) (OIDCClaims, error)
}
