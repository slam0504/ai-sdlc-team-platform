package platform

import (
	"context"
	"crypto/rand"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/oklog/ulid"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/oidc"
	authjwt "github.com/slam0504/go-ddd-adapters/auth/jwt"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/auth"
	corehealth "github.com/slam0504/go-ddd-core/ports/health"
)

// NewHMACJWTVerifier constructs a go-ddd-adapters/auth/jwt TokenVerifier locked to HS256.
func NewHMACJWTVerifier(secret []byte, issuer string) (auth.TokenVerifier, error) {
	opts := []authjwt.Option{
		authjwt.WithHMACSecret(secret),
		authjwt.WithAllowedAlgorithms("HS256"),
	}
	if issuer != "" {
		opts = append(opts, authjwt.WithIssuer(issuer))
	}
	return authjwt.New(opts...)
}

// SignHS256Token mints a signed HS256 JWT using golang-jwt/jwt v5.
func SignHS256Token(secret []byte, claims jwt.MapClaims) (string, error) {
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return tok.SignedString(secret)
}

type hmacSessionSigner struct {
	secret []byte
	issuer string
}

// NewHMACSessionSigner returns an oidc.SessionTokenSigner backed by HS256 JWT.
func NewHMACSessionSigner(secret []byte, issuer string) oidc.SessionTokenSigner {
	cp := append([]byte(nil), secret...)
	return &hmacSessionSigner{secret: cp, issuer: issuer}
}

func (s *hmacSessionSigner) SignSession(c oidc.SessionClaims) (string, error) {
	iss := c.Issuer
	if iss == "" {
		iss = s.issuer
	}
	claims := jwt.MapClaims{
		"sub":   c.Subject,
		"email": c.Email,
		"roles": c.Roles,
		"epoch": c.RevocationEpoch,
		"iss":   iss,
		"iat":   c.IssuedAt.UTC().Unix(),
		"exp":   c.ExpiresAt.UTC().Unix(),
	}
	return SignHS256Token(s.secret, claims)
}

// NewULID generates a 26-char Crockford Base32 ULID matching chk_events_event_id_ulid.
func NewULID(now time.Time) string {
	return ulid.MustNew(ulid.Timestamp(now.UTC()), rand.Reader).String()
}

// NewULIDGenerator adapts NewULID to go-ddd-core/pkg/idgen.Generator for constructor injection.
func NewULIDGenerator() idgen.Generator {
	return idgen.GeneratorFunc(func() string {
		return NewULID(time.Now().UTC())
	})
}

// DBHealthCheck wraps a pgxpool.Pool ping as a go-ddd-core/ports/health.Check.
func DBHealthCheck(pool *pgxpool.Pool) corehealth.Check {
	return corehealth.NewCheck("postgres", func(ctx context.Context) error {
		return pool.Ping(ctx)
	})
}
