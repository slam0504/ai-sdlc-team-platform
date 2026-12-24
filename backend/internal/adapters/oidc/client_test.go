package oidc_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	httpclientstd "github.com/slam0504/go-ddd-adapters/httpclient/std"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/oidc"
)

func TestClient_RejectsDiscoveryIssuerMismatchAndMissingEndpoints(t *testing.T) {
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}

	var srvURL string
	var mode string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			switch mode {
			case "mismatch_issuer":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"issuer":                 "https://evil-idp.example.com",
					"authorization_endpoint": srvURL + "/authorize",
					"token_endpoint":         srvURL + "/token",
					"jwks_uri":               srvURL + "/jwks",
				})
			case "missing_jwks":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"issuer":                 srvURL,
					"authorization_endpoint": srvURL + "/authorize",
					"token_endpoint":         srvURL + "/token",
				})
			case "missing_token_endpoint":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"issuer":                 srvURL,
					"authorization_endpoint": srvURL + "/authorize",
					"jwks_uri":               srvURL + "/jwks",
				})
			case "invalid_auth_scheme":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"issuer":                 srvURL,
					"authorization_endpoint": "javascript:alert(1)",
					"token_endpoint":         srvURL + "/token",
					"jwks_uri":               srvURL + "/jwks",
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{
					"issuer":                 srvURL,
					"authorization_endpoint": srvURL + "/authorize",
					"token_endpoint":         srvURL + "/token",
					"jwks_uri":               srvURL + "/jwks",
				})
			}
		case "/token":
			now := time.Now().UTC()
			iss := srvURL
			if mode == "wrong_token_issuer" {
				iss = "https://other-issuer.example.com"
			}
			tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
				"iss":            iss,
				"aud":            "client-1",
				"sub":            "sub-1",
				"email":          "eason.seller@example.com",
				"email_verified": true,
				"iat":            now.Unix(),
				"exp":            now.Add(5 * time.Minute).Unix(),
			})
			tok.Header["kid"] = "k1"
			signed, err := tok.SignedString(privKey)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "acc",
				"id_token":     signed,
			})
		case "/jwks":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{{
					"kty": "RSA",
					"kid": "k1",
					"alg": "RS256",
					"use": "sig",
					"n":   base64.RawURLEncoding.EncodeToString(privKey.PublicKey.N.Bytes()),
					"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(privKey.PublicKey.E)).Bytes()),
				}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	httpCli, err := httpclientstd.New(httpclientstd.WithTimeout(2 * time.Second))
	if err != nil {
		t.Fatalf("new http client: %v", err)
	}
	cli, err := oidc.NewClient(oidc.Config{
		IssuerURL:   srvURL,
		ClientID:    "client-1",
		RedirectURL: "http://localhost:8080/callback",
		HTTPClient:  httpCli,
	})
	if err != nil {
		t.Fatalf("new oidc client: %v", err)
	}

	for _, tc := range []struct {
		mode     string
		wantCode errorsx.Code
	}{
		{"mismatch_issuer", errorsx.CodeUnavailable},
		{"missing_jwks", errorsx.CodeUnavailable},
		{"missing_token_endpoint", errorsx.CodeUnavailable},
		{"invalid_auth_scheme", errorsx.CodeUnavailable},
		{"wrong_token_issuer", errorsx.CodeUnauthorized},
	} {
		mode = tc.mode
		if _, err := cli.StartAuth(context.Background(), "state-1", "verifier-1"); tc.mode != "wrong_token_issuer" && err == nil {
			t.Fatalf("%s: StartAuth expected error, got nil", tc.mode)
		}
		_, err := cli.ExchangeAndVerify(context.Background(), "code-1", "verifier-1")
		if err == nil {
			t.Fatalf("%s: ExchangeAndVerify expected error, got nil", tc.mode)
		}
		if errorsx.CodeOf(err) != tc.wantCode {
			t.Fatalf("%s: error code = %s, want %s (err=%v)", tc.mode, errorsx.CodeOf(err), tc.wantCode, err)
		}
	}
}
