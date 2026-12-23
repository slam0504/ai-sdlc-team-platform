package mcp

import (
	"encoding/json"
	"net/http"
	"strings"

	mcpSDK "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/authsvc"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

const problemBaseURI = "https://sdlc-control-plane.internal/problems/"

// NewHTTPHandler builds the Streamable HTTP /mcp handler wrapped with strict PAT-only authentication.
func NewHTTPHandler(authSvc *authsvc.Service, agentSvc *appagent.Service) http.Handler {
	srv := NewServer(agentSvc)
	streamable := mcpSDK.NewStreamableHTTPHandler(func(*http.Request) *mcpSDK.Server {
		return srv
	}, &mcpSDK.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
	})
	return patAuthMiddleware(authSvc, streamable)
}

func patAuthMiddleware(authSvc *authsvc.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, err := extractBearerPAT(r)
		if err != nil {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeProblem(w, r, http.StatusUnauthorized, string(errorsx.CodeUnauthorized), err.Error())
			return
		}
		if authSvc == nil {
			writeProblem(w, r, http.StatusInternalServerError, string(errorsx.CodeInternal), "internal server error")
			return
		}

		principal, err := authSvc.AuthenticateBearer(r.Context(), token)
		if err != nil {
			code := errorsx.CodeOf(err)
			if code == errorsx.CodeUnauthorized || code == errorsx.CodeUnknown {
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
				writeProblem(w, r, http.StatusUnauthorized, string(errorsx.CodeUnauthorized), "invalid or revoked personal agent token")
				return
			}
			if code == errorsx.CodeForbidden {
				writeProblem(w, r, http.StatusForbidden, string(errorsx.CodeForbidden), err.Error())
				return
			}
			writeProblem(w, r, http.StatusInternalServerError, string(errorsx.CodeInternal), "internal server error")
			return
		}

		principal.Via = identity.ViaMCP
		if !principal.IsAgent || strings.TrimSpace(principal.OwnerUserID) == "" {
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			writeProblem(w, r, http.StatusUnauthorized, string(errorsx.CodeUnauthorized), "MCP endpoint requires an owner-bound personal agent token")
			return
		}
		if principal.HasRole(identity.RolePlatformAdmin) || principal.OwnerHasRole(identity.RolePlatformAdmin) {
			writeProblem(w, r, http.StatusForbidden, string(errorsx.CodeForbidden), "platform_admin-owned PAT cannot access MCP")
			return
		}

		ctx := WithPrincipal(r.Context(), principal)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func extractBearerPAT(r *http.Request) (string, error) {
	vals := r.Header.Values("Authorization")
	if len(vals) != 1 {
		return "", errorsx.New(errorsx.CodeUnauthorized, "missing or ambiguous Authorization header")
	}
	parts := strings.SplitN(vals[0], " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", errorsx.New(errorsx.CodeUnauthorized, "Authorization header must use Bearer scheme")
	}
	tok := parts[1]
	if tok == "" || strings.ContainsAny(tok, " \t\r\n") {
		return "", errorsx.New(errorsx.CodeUnauthorized, "invalid bearer token format")
	}
	if !strings.HasPrefix(tok, "pat_") {
		return "", errorsx.New(errorsx.CodeUnauthorized, "MCP endpoint accepts personal agent tokens (pat_...) only")
	}
	return tok, nil
}

func writeProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string) {
	instance := ""
	if r != nil && r.URL != nil {
		instance = r.URL.Path
	}
	w.Header().Set("Content-Type", "application/problem+json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":     problemBaseURI + code,
		"title":    http.StatusText(status),
		"status":   status,
		"detail":   detail,
		"instance": instance,
		"code":     code,
	})
}
