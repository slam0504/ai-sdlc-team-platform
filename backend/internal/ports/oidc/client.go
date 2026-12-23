package oidc

import (
	"context"
	"time"
)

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

// SessionClaims carries the strongly-typed claims minted into a Web Session token.
type SessionClaims struct {
	Subject         string
	Email           string
	Roles           []string
	RevocationEpoch int64
	Issuer          string
	IssuedAt        time.Time
	ExpiresAt       time.Time
}

// SessionTokenSigner abstracts signing Web Session tokens so application/authsvc
// never imports concrete JWT libraries.
type SessionTokenSigner interface {
	SignSession(claims SessionClaims) (string, error)
}
