package httpharness

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// FakeOIDCIdentity describes the user claims returned by FakeOIDCServer.
type FakeOIDCIdentity struct {
	Subject       string
	Email         string
	EmailVerified bool
	Name          string
}

// FakeOIDCServer simulates a Google OIDC Discovery + PKCE + Token + JWKS provider.
type FakeOIDCServer struct {
	Srv        *httptest.Server
	privKey    *rsa.PrivateKey
	rogueKey   *rsa.PrivateKey
	kid        string
	ClientID   string
	ClientSec  string
	mu         sync.Mutex
	nextUser   FakeOIDCIdentity
	codes      map[string]string
	useRogue   bool
	jwksStatus int
	jwksDelay  time.Duration
}

// NewFakeOIDCServer starts a fake OIDC server registered for cleanup on t.
func NewFakeOIDCServer(t *testing.T) *FakeOIDCServer {
	t.Helper()
	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rsa key: %v", err)
	}
	rogueKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate rogue rsa key: %v", err)
	}
	f := &FakeOIDCServer{
		privKey:   privKey,
		rogueKey:  rogueKey,
		kid:       "test-rsa-key-1",
		ClientID:  "test-google-client-id",
		ClientSec: "test-google-client-secret",
		codes:     make(map[string]string),
		nextUser: FakeOIDCIdentity{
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
			"issuer":                 f.Srv.URL,
			"authorization_endpoint": f.Srv.URL + "/authorize",
			"token_endpoint":         f.Srv.URL + "/token",
			"jwks_uri":               f.Srv.URL + "/jwks",
		})
	})
	mux.HandleFunc("GET /authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("client_id") != f.ClientID {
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
			"iss":            f.Srv.URL,
			"aud":            f.ClientID,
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

	f.Srv = httptest.NewServer(mux)
	t.Cleanup(f.Srv.Close)
	return f
}

// SetUser configures the identity returned on the next OIDC login and clears fault flags.
func (f *FakeOIDCServer) SetUser(id FakeOIDCIdentity) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextUser = id
	f.useRogue = false
	f.jwksStatus = 0
	f.jwksDelay = 0
}

// SetFault injects signature, JWKS HTTP status, or latency faults.
func (f *FakeOIDCServer) SetFault(useRogue bool, jwksStatus int, jwksDelay time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.useRogue = useRogue
	f.jwksStatus = jwksStatus
	f.jwksDelay = jwksDelay
}
