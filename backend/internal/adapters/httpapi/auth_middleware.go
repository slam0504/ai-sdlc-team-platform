package httpapi

import (
	"net/http"
	"path"
	"strings"

	"github.com/slam0504/go-ddd-core/pkg/errorsx"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
)

// AuthMiddleware verifies Bearer JWT or pat_... tokens and attaches identity.Principal to the request context.
func (h *AuthHandler) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, err := ExtractBearerToken(r)
		if err != nil {
			w.Header().Set("WWW-Authenticate", "Bearer")
			WriteProblem(w, r, err)
			return
		}
		principal, err := h.svc.AuthenticateBearer(r.Context(), token)
		if err != nil {
			if errorsx.CodeOf(err) == errorsx.CodeUnauthorized {
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
			}
			WriteProblem(w, r, err)
			return
		}
		if isStateChangingMethod(r.Method) &&
			(principal.HasRole(identity.RoleAuditor) || principal.OwnerHasRole(identity.RoleAuditor)) &&
			!isAuditorReadOnlyAllowedRequest(r.Method, r.URL.Path) {
			WriteProblem(w, r, errorsx.New(errorsx.CodeForbidden, "auditor role is strictly read-only"))
			return
		}
		ctx := WithPrincipal(r.Context(), principal)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func isStateChangingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func isAuditorReadOnlyAllowedRequest(method, rawPath string) bool {
	return method == http.MethodPost && path.Clean(rawPath) == "/api/v1/collab/ask"
}

// ExtractBearerToken parses a single Authorization: Bearer <token> header value.
func ExtractBearerToken(r *http.Request) (string, error) {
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
	return tok, nil
}
