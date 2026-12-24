package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/llm"
)

const (
	defaultDevDatabaseURL  = "postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable"
	defaultDevJWTSecret    = "dev-only-insecure-jwt-secret-change-me-32b"
	defaultDevCookieSecret = "dev-only-insecure-cookie-secret-key-32b"
	defaultIssuer          = "https://sdlc-control-plane.local"
)

// ServerConfig holds runtime configuration loaded from environment variables.
type ServerConfig struct {
	AppEnv          string
	HTTPAddr        string
	DatabaseURL     string
	JWTSecret       []byte
	CookieSecret    []byte
	JWTIssuer       string
	DevMockLogin    bool
	CookieSecure    bool
	OIDCIssuerURL   string
	OIDCClientID    string
	OIDCClientSec   string
	OIDCRedirectURL string
	GateMatrixPath  string
	SeedDirPath     string
	MockEmailAlias  string
	MCPEndpoint     string
	LLMConfig       llm.Config
}

// LoadServerConfigFromEnv parses and validates runtime configuration using getenv.
func LoadServerConfigFromEnv(getenv func(string) string) (ServerConfig, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	appEnv := strings.ToLower(strings.TrimSpace(getenv("APP_ENV")))
	if appEnv == "" {
		appEnv = "development"
	}
	switch appEnv {
	case "development", "test", "staging", "production":
	default:
		return ServerConfig{}, fmt.Errorf("invalid APP_ENV %q: must be one of development, test, staging, production", appEnv)
	}
	isProd := appEnv == "production"
	isStrictEnv := appEnv == "staging" || appEnv == "production"

	httpAddr := strings.TrimSpace(getenv("HTTP_ADDR"))
	if httpAddr == "" {
		if port := strings.TrimSpace(getenv("PORT")); port != "" {
			httpAddr = ":" + strings.TrimPrefix(port, ":")
		} else {
			httpAddr = ":8080"
		}
	}

	dbURL := strings.TrimSpace(getenv("DATABASE_URL"))
	if dbURL == "" {
		if isProd {
			return ServerConfig{}, errors.New("DATABASE_URL is required in production")
		}
		dbURL = defaultDevDatabaseURL
	}

	jwtSecret := strings.TrimSpace(getenv("JWT_SECRET"))
	if jwtSecret == "" {
		if isStrictEnv {
			return ServerConfig{}, fmt.Errorf("JWT_SECRET (>= 32 bytes) is required in %s", appEnv)
		}
		jwtSecret = defaultDevJWTSecret
	}
	if len(jwtSecret) < 32 {
		return ServerConfig{}, errors.New("JWT_SECRET must be at least 32 bytes")
	}

	cookieSecret := strings.TrimSpace(getenv("COOKIE_SECRET"))
	if cookieSecret == "" {
		if isStrictEnv {
			return ServerConfig{}, fmt.Errorf("COOKIE_SECRET (>= 32 bytes) is required in %s", appEnv)
		}
		cookieSecret = defaultDevCookieSecret
	}
	if len(cookieSecret) < 32 {
		return ServerConfig{}, errors.New("COOKIE_SECRET must be at least 32 bytes")
	}

	jwtIssuer := strings.TrimSpace(getenv("JWT_ISSUER"))
	if jwtIssuer == "" {
		jwtIssuer = defaultIssuer
	}

	devMockLogin := false
	if !isStrictEnv {
		rawDev := strings.ToLower(strings.TrimSpace(getenv("DEV_MOCK_LOGIN")))
		devMockLogin = rawDev == "" || rawDev == "true" || rawDev == "1"
	}

	cookieSecure := strings.EqualFold(strings.TrimSpace(getenv("COOKIE_SECURE")), "true") || isStrictEnv

	gateMatrixPath := strings.TrimSpace(getenv("GATE_MATRIX_PATH"))
	if gateMatrixPath == "" {
		gateMatrixPath = resolveExistingPath("policy/gate-signoff-matrix.yaml", "../policy/gate-signoff-matrix.yaml", "../../policy/gate-signoff-matrix.yaml")
	}
	seedDirPath := strings.TrimSpace(getenv("SEED_DIRECTORY_PATH"))
	if seedDirPath == "" {
		seedDirPath = resolveExistingPath("seed/mock_directory.yaml", "../seed/mock_directory.yaml", "../../seed/mock_directory.yaml")
	}

	mcpEndpoint := strings.TrimSpace(getenv("MCP_ENDPOINT"))
	if mcpEndpoint == "" {
		mcpEndpoint = "http://localhost:8080/mcp"
	}

	return ServerConfig{
		AppEnv:          appEnv,
		HTTPAddr:        httpAddr,
		DatabaseURL:     dbURL,
		JWTSecret:       []byte(jwtSecret),
		CookieSecret:    []byte(cookieSecret),
		JWTIssuer:       jwtIssuer,
		DevMockLogin:    devMockLogin,
		CookieSecure:    cookieSecure,
		OIDCIssuerURL:   strings.TrimSpace(getenv("OIDC_ISSUER_URL")),
		OIDCClientID:    strings.TrimSpace(getenv("OIDC_CLIENT_ID")),
		OIDCClientSec:   strings.TrimSpace(getenv("OIDC_CLIENT_SECRET")),
		OIDCRedirectURL: strings.TrimSpace(getenv("OIDC_REDIRECT_URL")),
		GateMatrixPath:  gateMatrixPath,
		SeedDirPath:     seedDirPath,
		MockEmailAlias:  strings.TrimSpace(getenv("MOCK_EMAIL_ALIASES")),
		MCPEndpoint:     mcpEndpoint,
		LLMConfig:       llm.ConfigFromEnv(getenv),
	}, nil
}

func resolveExistingPath(candidates ...string) string {
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			abs, err := filepath.Abs(c)
			if err == nil {
				return abs
			}
			return c
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return ""
}
