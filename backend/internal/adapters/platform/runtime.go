package platform

import (
	"context"
	"crypto/rand"
	"log/slog"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	mcpSDK "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/oklog/ulid"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/oidc"
	authjwt "github.com/slam0504/go-ddd-adapters/auth/jwt"
	httpclientstd "github.com/slam0504/go-ddd-adapters/httpclient/std"
	"github.com/slam0504/go-ddd-adapters/logger/slogger"
	pgxdb "github.com/slam0504/go-ddd-adapters/ports/database/pgx"
	httpstdlib "github.com/slam0504/go-ddd-adapters/transport/http/stdlib"
	"github.com/slam0504/go-ddd-adapters/transport/http/stdlib/health"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/auth"
	"github.com/slam0504/go-ddd-core/ports/database"
	corehealth "github.com/slam0504/go-ddd-core/ports/health"
	"github.com/slam0504/go-ddd-core/ports/httpclient"
	"github.com/slam0504/go-ddd-core/ports/logger"
)

// NewLogger creates the structured slogger backed by go-ddd-adapters/logger/slogger.
func NewLogger(level slog.Level) logger.Logger {
	return slogger.New(slogger.Config{Level: level, Format: "json"})
}

// NewTxManager creates the pgx TxManager backed by go-ddd-adapters/ports/database/pgx.
func NewTxManager(pool *pgxpool.Pool) database.TxManager {
	return pgxdb.NewTxManager(pool)
}

// NewHTTPClient creates an outbound HTTP client backed by go-ddd-adapters/httpclient/std.
func NewHTTPClient(timeout time.Duration) (httpclient.Client, error) {
	return httpclientstd.New(httpclientstd.WithTimeout(timeout))
}

// NewHTTPServer creates the stdlib HTTP server module backed by go-ddd-adapters/transport/http/stdlib.
func NewHTTPServer(addr string, handler http.Handler, log logger.Logger) *httpstdlib.Server {
	return httpstdlib.New(addr, handler, httpstdlib.WithLogger(log))
}

// NewHealthRegistry creates the /healthz and /readyz registry backed by go-ddd-adapters.
func NewHealthRegistry(checks ...corehealth.Check) *health.Registry {
	reg := &health.Registry{}
	for _, c := range checks {
		reg.MustRegister(c)
	}
	return reg
}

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

// NewUUID returns a random UUIDv4 string.
func NewUUID() string {
	return uuid.NewString()
}

// NewMCPServer constructs a base MCP server via github.com/modelcontextprotocol/go-sdk/mcp.
func NewMCPServer(name, version string) *mcpSDK.Server {
	return mcpSDK.NewServer(&mcpSDK.Implementation{Name: name, Version: version}, nil)
}

// DBHealthCheck wraps a pgxpool.Pool ping as a go-ddd-core/ports/health.Check.
func DBHealthCheck(pool *pgxpool.Pool) corehealth.Check {
	return corehealth.NewCheck("postgres", func(ctx context.Context) error {
		return pool.Ping(ctx)
	})
}
