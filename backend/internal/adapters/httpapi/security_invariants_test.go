package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	appgate "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

type spyIdempotencyStore struct {
	inner     auditstore.IdempotencyStore
	lockCalls atomic.Int64
	getCalls  atomic.Int64
	saveCalls atomic.Int64
}

func (s *spyIdempotencyStore) LockScope(ctx context.Context, key auditstore.IdempotencyKey) error {
	s.lockCalls.Add(1)
	return s.inner.LockScope(ctx, key)
}

func (s *spyIdempotencyStore) Get(ctx context.Context, key auditstore.IdempotencyKey) (auditstore.IdempotencyRecord, bool, error) {
	s.getCalls.Add(1)
	return s.inner.Get(ctx, key)
}

func (s *spyIdempotencyStore) Save(ctx context.Context, rec auditstore.IdempotencyRecord) error {
	s.saveCalls.Add(1)
	return s.inner.Save(ctx, rec)
}

func (s *spyIdempotencyStore) counts() (lock, get, save int64) {
	return s.lockCalls.Load(), s.getCalls.Load(), s.saveCalls.Load()
}

func setupSecurityInvariantServer(t *testing.T) (*spyIdempotencyStore, *httptest.Server) {
	t.Helper()
	pool := testutil.NewTestDB(t)
	txMgr := platform.NewTxManager(pool)
	es := postgres.NewEventStore(pool)
	realIdem := postgres.NewIdempotencyStore(pool)
	spyIdem := &spyIdempotencyStore{inner: realIdem}
	decRepo := postgres.NewDecisionRepository(pool)
	gateRepo := postgres.NewGateRepository(pool)
	authStore := postgres.NewAuthStore(pool)

	matrix := gate.PolicyMatrix{
		DefaultDecision:              "deny",
		AuditorReadOnly:              true,
		AgentCanApproveGate:          false,
		PlatformAdminBusinessSignoff: false,
		Rules: map[gate.GateID]gate.PolicyRule{
			gate.Gate1: {
				GateID:               gate.Gate1,
				RequiredRoles:        []identity.Role{identity.RoleBuilder, identity.RoleBUOwner},
				MinApprovers:         1,
				ForbidAuthorApproval: true,
			},
			gate.GateDropCustomer: {
				GateID:               gate.GateDropCustomer,
				RequiredRoles:        []identity.Role{identity.RoleSeller, identity.RoleBUOwner},
				MandatoryRoles:       []identity.Role{identity.RoleSeller},
				MinApprovers:         2,
				ForbidAuthorApproval: true,
			},
		},
	}

	decSvc := appdecision.NewService(txMgr, es, decRepo, platform.NewULIDGenerator(), idgen.UUIDv4())
	gateSvc := appgate.NewService(txMgr, es, gateRepo, decRepo, authStore, matrix, platform.NewULIDGenerator(), idgen.UUIDv4())
	authorizer := authz.NewAuthorizer(matrix)

	decHandler := httpapi.NewDecisionHandler(decSvc, spyIdem, headerPrincipalResolver{})
	gateHandler := httpapi.NewGateHandler(gateSvc, spyIdem, authorizer, headerPrincipalResolver{})

	mux := http.NewServeMux()
	decHandler.RegisterRoutes(mux)
	gateHandler.RegisterRoutes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return spyIdem, srv
}

func TestSecurityInvariants_UnauthorizedWriteNeverTouchesIdempotencyStore(t *testing.T) {
	spyIdem, srv := setupSecurityInvariantServer(t)

	builder := identity.Principal{
		UserID: "usr-sec-builder",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	// Seed a valid Proposed node and a pending Gate1 so target endpoints exist.
	st, _, body := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", builder, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "feature",
		"title":         "Invariant Node",
		"summary":       "Pre-authz guard test",
		"owner_user_id": "usr-sec-builder",
		"owner_role":    "builder",
	})
	if st != http.StatusCreated {
		t.Fatalf("seed create node failed: st=%d body=%s", st, string(body))
	}
	var nodeResp map[string]any
	_ = json.Unmarshal(body, &nodeResp)
	nodeID := nodeResp["node_id"].(string)

	st, _, body = doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/business-units/bu-alpha/gates", builder, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"gate_id":                  "Gate1",
		"target_aggregate_type":    "decision_node",
		"target_aggregate_id":      nodeID,
		"target_aggregate_version": 1,
		"bindings": map[string]any{
			"spec_manifest": "sha256:inv-1",
			"base_commit":   strings.Repeat("a", 40),
		},
	})
	if st != http.StatusCreated {
		t.Fatalf("seed open gate failed: st=%d body=%s", st, string(body))
	}
	var gateResp map[string]any
	_ = json.Unmarshal(body, &gateResp)
	gateDecisionID := gateResp["gate_decision_id"].(string)

	lockBefore, getBefore, saveBefore := spyIdem.counts()

	// All unauthorized/forbidden write attempts MUST NOT call LockScope/Get/Save.
	deniedCalls := []struct {
		name      string
		method    string
		path      string
		principal identity.Principal
		ifMatch   string
		payload   any
	}{
		{
			name:   "cross-BU create node",
			method: http.MethodPost,
			path:   "/api/v1/business-units/bu-beta/decision-nodes",
			principal: identity.Principal{
				UserID: "usr-sec-builder",
				Roles:  []identity.Role{identity.RoleBuilder},
				BUIDs:  []string{"bu-alpha"},
				Via:    identity.ViaWeb,
			},
			ifMatch: `"0"`,
			payload: map[string]any{"bu_id": "bu-beta", "node_type": "feature", "title": "X", "summary": "S"},
		},
		{
			name:   "builder cannot confirm_low_risk",
			method: http.MethodPost,
			path:   "/api/v1/business-units/bu-alpha/decision-nodes/" + nodeID + "/confirm",
			principal: identity.Principal{
				UserID: "usr-sec-builder",
				Roles:  []identity.Role{identity.RoleBuilder},
				BUIDs:  []string{"bu-alpha"},
				Via:    identity.ViaWeb,
			},
			ifMatch: `"1"`,
			payload: map[string]any{"confirmation_note": "no"},
		},
		{
			name:   "agent cannot keep low-risk transition",
			method: http.MethodPost,
			path:   "/api/v1/business-units/bu-alpha/decision-nodes/" + nodeID + "/low-risk-transitions",
			principal: identity.Principal{
				UserID:      "agt-1",
				OwnerUserID: "usr-sec-builder",
				IsAgent:     true,
				Roles:       []identity.Role{identity.RoleBuilder},
				BUIDs:       []string{"bu-alpha"},
				Via:         identity.ViaMCP,
			},
			ifMatch: `"1"`,
			payload: map[string]any{
				"decision_action":        "keep",
				"from_lifecycle_state":   "Stale",
				"target_lifecycle_state": "Active",
				"risk_tier":              "low",
				"confirmation_note":      "denied",
			},
		},
		{
			name:   "agent cannot open role_grant gate",
			method: http.MethodPost,
			path:   "/api/v1/business-units/bu-alpha/gates",
			principal: identity.Principal{
				UserID:      "agt-1",
				OwnerUserID: "usr-sec-builder",
				IsAgent:     true,
				Roles:       []identity.Role{identity.RoleBUOwner},
				BUIDs:       []string{"bu-alpha"},
				Via:         identity.ViaMCP,
			},
			ifMatch: `"0"`,
			payload: map[string]any{
				"gate_id":                  "role_grant",
				"target_aggregate_type":    "decision_node",
				"target_aggregate_id":      nodeID,
				"target_aggregate_version": 1,
				"bindings":                 map[string]any{"role_grant": "seller"},
			},
		},
		{
			name:   "author self-approval rejected before idempotency",
			method: http.MethodPost,
			path:   "/api/v1/business-units/bu-alpha/gates/" + gateDecisionID + "/decisions",
			principal: identity.Principal{
				UserID: "usr-sec-builder",
				Roles:  []identity.Role{identity.RoleBuilder},
				BUIDs:  []string{"bu-alpha"},
				Via:    identity.ViaWeb,
			},
			ifMatch: `"1"`,
			payload: map[string]any{
				"decision":      "approve",
				"approver_role": "builder",
				"note":          "self-approve attempt",
			},
		},
	}

	for _, tc := range deniedCalls {
		st, hdr, respBody := doJSONRequest(t, tc.method, srv.URL+tc.path, tc.principal, map[string]string{
			"If-Match":        tc.ifMatch,
			"Idempotency-Key": uuid.NewString(),
		}, tc.payload)
		if st != http.StatusForbidden || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
			t.Fatalf("%s: status=%d ct=%q body=%s, want 403 problem+json", tc.name, st, hdr.Get("Content-Type"), string(respBody))
		}
	}

	lockAfter, getAfter, saveAfter := spyIdem.counts()
	if lockAfter != lockBefore || getAfter != getBefore || saveAfter != saveBefore {
		t.Fatalf("unauthorized writes must not touch IdempotencyStore: lock %d->%d, get %d->%d, save %d->%d",
			lockBefore, lockAfter, getBefore, getAfter, saveBefore, saveAfter)
	}
}

func TestSecurityInvariants_IdempotencyReplayDeniedAfterPermissionRevocation(t *testing.T) {
	spyIdem, srv := setupSecurityInvariantServer(t)

	seller := identity.Principal{
		UserID: "usr-sec-seller",
		Roles:  []identity.Role{identity.RoleSeller},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	idemKey := uuid.NewString()
	createPayload := map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "feature",
		"title":         "Revocation Replay Guard",
		"summary":       "Authorized write then role revocation",
		"owner_user_id": "usr-sec-seller",
		"owner_role":    "seller",
	}

	st, _, body := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", seller, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": idemKey,
	}, createPayload)
	if st != http.StatusCreated {
		t.Fatalf("initial authorized create status=%d body=%s", st, string(body))
	}

	lockBefore, getBefore, saveBefore := spyIdem.counts()

	// Replay with same Idempotency-Key after BU access revoked and role changed to auditor -> 403, 0 idempotency calls.
	revoked := identity.Principal{
		UserID: "usr-sec-seller",
		Roles:  []identity.Role{identity.RoleAuditor},
		BUIDs:  []string{},
		Via:    identity.ViaWeb,
	}
	st, hdr, body := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", revoked, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": idemKey,
	}, createPayload)
	if st != http.StatusForbidden || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("replayed request after revocation status=%d, want 403, body=%s", st, string(body))
	}

	lockAfter, getAfter, saveAfter := spyIdem.counts()
	if lockAfter != lockBefore || getAfter != getBefore || saveAfter != saveBefore {
		t.Fatalf("revoked replay must not touch IdempotencyStore: lock %d->%d, get %d->%d, save %d->%d",
			lockBefore, lockAfter, getBefore, getAfter, saveBefore, saveAfter)
	}
}

func TestSecurityInvariants_IfMatchConflictAndStrictJSONAndMultiRoleVeto(t *testing.T) {
	spyIdem, srv := setupSecurityInvariantServer(t)

	builder := identity.Principal{
		UserID: "usr-sec-b",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	// 1. Create node at v1, then PATCH with stale If-Match "0" -> 409 with current_version=1.
	st, _, body := doJSONRequest(t, http.MethodPost, srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", builder, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "feature",
		"title":         "Conflict Target",
		"summary":       "v1",
		"owner_user_id": "usr-sec-b",
		"owner_role":    "builder",
	})
	if st != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", st, string(body))
	}
	var created map[string]any
	_ = json.Unmarshal(body, &created)
	nodeID := created["node_id"].(string)

	st, hdr, body := doJSONRequest(t, http.MethodPatch, srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID, builder, map[string]string{
		"If-Match":        `"0"`,
		"Idempotency-Key": uuid.NewString(),
	}, map[string]any{
		"title": "Stale Version Patch",
	})
	if st != http.StatusConflict || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("If-Match conflict status=%d, want 409, body=%s", st, string(body))
	}
	var conflictPD map[string]any
	_ = json.Unmarshal(body, &conflictPD)
	if int64(conflictPD["current_version"].(float64)) != 1 {
		t.Fatalf("409 problem current_version=%v, want 1", conflictPD["current_version"])
	}

	// 2. Strict JSON rejects case-insensitive duplicate keys, trailing tokens, and unknown fields.
	strictCases := []struct {
		name string
		raw  string
	}{
		{"case-insensitive duplicate key", `{"bu_id":"bu-alpha","node_type":"feature","title":"A","Title":"B","summary":"S"}`},
		{"trailing JSON token", `{"bu_id":"bu-alpha","node_type":"feature","title":"A","summary":"S"}{"extra":1}`},
		{"unknown field", `{"bu_id":"bu-alpha","node_type":"feature","title":"A","summary":"S","unexpected_field":true}`},
	}
	for _, tc := range strictCases {
		st, hdr, respBody := doRawRequest(t, http.MethodPost, srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes", builder, map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		}, []byte(tc.raw))
		if st != http.StatusBadRequest || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
			t.Fatalf("strict JSON %s: status=%d body=%s, want 400", tc.name, st, string(respBody))
		}
	}

	// 3. Multi-role vetoes: platform_admin+seller and auditor+seller MUST be denied.
	lockBefore, getBefore, _ := spyIdem.counts()
	for _, tc := range []struct {
		name   string
		method string
		path   string
		roles  []identity.Role
		body   any
	}{
		{
			name:   "platform_admin+seller denied read",
			method: http.MethodGet,
			path:   "/api/v1/business-units/bu-alpha/decision-nodes/" + nodeID,
			roles:  []identity.Role{identity.RolePlatformAdmin, identity.RoleSeller},
		},
		{
			name:   "platform_admin+seller denied confirm",
			method: http.MethodPost,
			path:   "/api/v1/business-units/bu-alpha/decision-nodes/" + nodeID + "/confirm",
			roles:  []identity.Role{identity.RolePlatformAdmin, identity.RoleSeller},
			body:   map[string]any{"confirmation_note": "veto"},
		},
		{
			name:   "auditor+seller denied write",
			method: http.MethodPost,
			path:   "/api/v1/business-units/bu-alpha/decision-nodes",
			roles:  []identity.Role{identity.RoleAuditor, identity.RoleSeller},
			body:   map[string]any{"bu_id": "bu-alpha", "node_type": "feature", "title": "X", "summary": "S"},
		},
		{
			name:   "auditor+seller denied confirm",
			method: http.MethodPost,
			path:   "/api/v1/business-units/bu-alpha/decision-nodes/" + nodeID + "/confirm",
			roles:  []identity.Role{identity.RoleAuditor, identity.RoleSeller},
			body:   map[string]any{"confirmation_note": "veto"},
		},
	} {
		hdrs := map[string]string{}
		if tc.method != http.MethodGet {
			hdrs["If-Match"] = `"1"`
			hdrs["Idempotency-Key"] = uuid.NewString()
		}
		p := identity.Principal{
			UserID: "usr-multi-veto",
			Roles:  tc.roles,
			BUIDs:  []string{"bu-alpha"},
			Via:    identity.ViaWeb,
		}
		st, _, respBody := doJSONRequest(t, tc.method, srv.URL+tc.path, p, hdrs, tc.body)
		if st != http.StatusForbidden {
			t.Fatalf("%s: status=%d, want 403, body=%s", tc.name, st, string(respBody))
		}
	}
	lockAfter, getAfter, _ := spyIdem.counts()
	if lockAfter != lockBefore || getAfter != getBefore {
		t.Fatalf("multi-role veto must not touch IdempotencyStore: lock %d->%d, get %d->%d", lockBefore, lockAfter, getBefore, getAfter)
	}
}
