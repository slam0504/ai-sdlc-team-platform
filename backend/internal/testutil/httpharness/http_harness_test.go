package httpharness_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil/httpharness"
)

func TestSetupAuthGateServer_HealthAndJWT(t *testing.T) {
	env := httpharness.SetupAuthGateServer(t, 3*time.Second)
	tok := env.TestJWTForUser(t, "usr-alpha-builder", "dev.builder@example.com", []string{"builder"}, []string{"bu-alpha"})
	st, _, body := httpharness.DoBearerJSON(t, http.MethodGet, env.Srv.URL+"/api/v1/me", tok, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("GET /api/v1/me status = %d, want 200, body=%s", st, string(body))
	}
	me := httpharness.DecodeMap(t, body)
	if me["user_id"] != "usr-alpha-builder" {
		t.Fatalf("unexpected /api/v1/me user_id = %v", me["user_id"])
	}
}

func TestSetupDecisionServer_HeaderPrincipalAndSpyIdempotency(t *testing.T) {
	var spy *httpharness.SpyIdempotencyStore
	env := httpharness.SetupDecisionServer(t, httpharness.WithIdemOverride(func(inner auditstore.IdempotencyStore) auditstore.IdempotencyStore {
		spy = httpharness.NewSpyIdempotencyStore(inner)
		return spy
	}))
	principal := identity.Principal{
		UserID: "usr-harness-builder",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}
	st, _, body := httpharness.DoJSON(t, http.MethodPost, env.Srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", principal, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "feature",
		"title":         "Harness Smoke Node",
		"summary":       "Verify DoJSON and SpyIdempotencyStore",
		"owner_user_id": "usr-harness-builder",
		"owner_role":    "builder",
	})
	if st != http.StatusCreated {
		t.Fatalf("POST decision-nodes status = %d, want 201, body=%s", st, string(body))
	}
	lockCalls, _, saveCalls := spy.Counts()
	if lockCalls != 1 || saveCalls != 1 {
		t.Fatalf("spy counts = (%d, _, %d), want (1, _, 1)", lockCalls, saveCalls)
	}
}
