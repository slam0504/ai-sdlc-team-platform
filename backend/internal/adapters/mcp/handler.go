package mcp

import (
	"net/http"
	"strings"

	mcpSDK "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi"
	appagent "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/agentbridge"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/authsvc"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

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
			httpapi.WriteProblem(w, r, err)
			return
		}
		if authSvc == nil {
			httpapi.WriteProblem(w, r, errorsx.New(errorsx.CodeInternal, "internal server error"))
			return
		}

		principal, err := authSvc.AuthenticateBearer(r.Context(), token)
		if err != nil {
			code := errorsx.CodeOf(err)
			if code == errorsx.CodeUnauthorized || code == errorsx.CodeUnknown {
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
				httpapi.WriteProblem(w, r, errorsx.New(errorsx.CodeUnauthorized, "invalid or revoked personal agent token"))
				return
			}
			if code == errorsx.CodeForbidden {
				httpapi.WriteProblem(w, r, err)
				return
			}
			httpapi.WriteProblem(w, r, errorsx.New(errorsx.CodeInternal, "internal server error"))
			return
		}

		principal.Via = identity.ViaMCP
		if !principal.IsAgent || strings.TrimSpace(principal.OwnerUserID) == "" {
			w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			httpapi.WriteProblem(w, r, errorsx.New(errorsx.CodeUnauthorized, "MCP endpoint requires an owner-bound personal agent token"))
			return
		}
		if principal.HasRole(identity.RolePlatformAdmin) || principal.OwnerHasRole(identity.RolePlatformAdmin) {
			httpapi.WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "platform_admin-owned PAT cannot access MCP"))
			return
		}

		ctx := WithPrincipal(r.Context(), principal)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func extractBearerPAT(r *http.Request) (string, error) {
	tok, err := httpapi.ExtractBearerToken(r)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(tok, "pat_") {
		return "", errorsx.New(errorsx.CodeUnauthorized, "MCP endpoint accepts personal agent tokens (pat_...) only")
	}
	return tok, nil
}
