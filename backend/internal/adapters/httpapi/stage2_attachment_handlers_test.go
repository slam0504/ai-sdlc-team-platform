package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	appattachment "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/attachment"
	domainatt "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/attachment"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

type memAttachmentStore struct {
	items []domainatt.Attachment
}

func (m *memAttachmentStore) ListByNode(_ context.Context, buID string, nodeID decision.NodeID, callerGroups []string) ([]domainatt.Attachment, error) {
	out := []domainatt.Attachment{}
	for _, a := range m.items {
		if a.BUID == buID && a.NodeID == nodeID && slices.Contains(callerGroups, a.VisibilityGroup) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (m *memAttachmentStore) Create(_ context.Context, att domainatt.Attachment) error {
	m.items = append([]domainatt.Attachment{att}, m.items...)
	return nil
}

func newTestAttachmentMux(t *testing.T) *http.ServeMux {
	t.Helper()
	store := &memAttachmentStore{}
	nodes := &memNodeReader{
		bus: map[string]auditstore.BusinessUnitView{
			"bu-alpha": {BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core"},
		},
		nodes: map[string]auditstore.DecisionNodeView{
			"bu-alpha:node-spec-1": {
				NodeID:          "node-spec-1",
				BUID:            "bu-alpha",
				VisibilityGroup: "grp-alpha-core",
			},
			"bu-alpha:node-exec-1": {
				NodeID:          "node-exec-1",
				BUID:            "bu-alpha",
				VisibilityGroup: "grp-exec",
			},
		},
	}

	seq := 0
	gen := idgen.GeneratorFunc(func() string {
		seq++
		return "01JGQZ9Y8X7W6V5T4S3R2Q1A0" + string(rune('0'+seq))
	})

	svc := appattachment.NewService(store, nodes, gen)
	h := NewStage2Handler(Stage2HandlerConfig{
		TxManager:     noopTxManager{},
		AttachmentSvc: svc,
		IdemStore:     newMemIdempotencyStore(),
		Authorizer:    authz.NewAuthorizer(gate.PolicyMatrix{}),
		Resolver:      ContextPrincipalResolver{},
	})

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	return mux
}

func TestStage2AttachmentHandlers_CRUD_Validation_And_ACL(t *testing.T) {
	t.Parallel()
	mux := newTestAttachmentMux(t)

	builder := identity.Principal{
		UserID: "usr-alpha-builder",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
		Via:    identity.ViaWeb,
	}
	auditor := identity.Principal{
		UserID: "usr-audit-viewer",
		Roles:  []identity.Role{identity.RoleAuditor},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
		Via:    identity.ViaWeb,
	}
	betaBuilder := identity.Principal{
		UserID: "usr-beta-builder",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-beta"},
		Groups: []string{"grp-beta-core"},
		Via:    identity.ViaWeb,
	}

	validSHA := "sha256:" + strings.Repeat("c", 64)
	doReq := func(method, path string, p identity.Principal, payload any) *httptest.ResponseRecorder {
		var body bytes.Buffer
		if payload != nil {
			_ = json.NewEncoder(&body).Encode(payload)
		}
		req := httptest.NewRequest(method, path, &body)
		req = req.WithContext(WithPrincipal(req.Context(), p))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. Authorized POST -> 201
	rec := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/node-spec-1/attachments", builder, map[string]any{
		"file_name":     "foundation-s101.pdf",
		"doc_revision":  "Rev.B",
		"sha256_digest": validSHA,
		"mime_type":     "application/pdf",
		"size_bytes":    2048,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST attachment status = %d, want 201, body=%s", rec.Code, rec.Body.String())
	}

	// 2. Authorized GET -> 200 with 1 item
	rec = doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/node-spec-1/attachments", builder, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET attachments status = %d, want 200", rec.Code)
	}
	var listResp struct {
		Items []nodeAttachmentDTO `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil || len(listResp.Items) != 1 {
		t.Fatalf("GET attachments items = %+v, err=%v", listResp.Items, err)
	}

	// 3. Invalid SHA256 -> 400
	rec = doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/node-spec-1/attachments", builder, map[string]any{
		"file_name":     "plan.pdf",
		"doc_revision":  "Rev.A",
		"sha256_digest": "invalid",
		"mime_type":     "application/pdf",
		"size_bytes":    10,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid sha256 status = %d, want 400", rec.Code)
	}

	// 4. Disallowed extension -> 400
	rec = doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/node-spec-1/attachments", builder, map[string]any{
		"file_name":     "bad.exe",
		"doc_revision":  "Rev.A",
		"sha256_digest": validSHA,
		"mime_type":     "application/octet-stream",
		"size_bytes":    10,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad ext status = %d, want 400", rec.Code)
	}

	// 5. Read-only auditor GET -> 200, POST -> 403
	if rec = doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/node-spec-1/attachments", auditor, nil); rec.Code != http.StatusOK {
		t.Fatalf("auditor GET status = %d, want 200", rec.Code)
	}
	if rec = doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/node-spec-1/attachments", auditor, map[string]any{
		"file_name":     "plan.pdf",
		"doc_revision":  "Rev.A",
		"sha256_digest": validSHA,
		"mime_type":     "application/pdf",
		"size_bytes":    10,
	}); rec.Code != http.StatusForbidden {
		t.Fatalf("auditor POST status = %d, want 403", rec.Code)
	}

	// 6. Cross-BU and missing visibility_group -> 403
	if rec = doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/node-spec-1/attachments", betaBuilder, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-BU GET status = %d, want 403", rec.Code)
	}
	if rec = doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/node-exec-1/attachments", builder, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("missing group GET status = %d, want 403", rec.Code)
	}

	// 7. Missing node -> 404
	if rec = doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/node-missing/attachments", builder, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing node GET status = %d, want 404", rec.Code)
	}
}
