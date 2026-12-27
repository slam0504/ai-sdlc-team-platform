package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/slam0504/go-ddd-core/pkg/idgen"
	"github.com/slam0504/go-ddd-core/ports/database"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	appdiscussion "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/discussion"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	domaindiscussion "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/discussion"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

type noopTxManager struct{}

func (noopTxManager) WithinTx(ctx context.Context, fn database.TxFunc) error {
	return fn(ctx)
}

type memIdempotencyStore struct {
	records map[auditstore.IdempotencyKey]auditstore.IdempotencyRecord
}

func newMemIdempotencyStore() *memIdempotencyStore {
	return &memIdempotencyStore{
		records: make(map[auditstore.IdempotencyKey]auditstore.IdempotencyRecord),
	}
}

func (m *memIdempotencyStore) LockScope(_ context.Context, _ auditstore.IdempotencyKey) error {
	return nil
}

func (m *memIdempotencyStore) Get(_ context.Context, key auditstore.IdempotencyKey) (auditstore.IdempotencyRecord, bool, error) {
	rec, ok := m.records[key]
	return rec, ok, nil
}

func (m *memIdempotencyStore) Save(_ context.Context, rec auditstore.IdempotencyRecord) error {
	m.records[rec.Scope] = rec
	return nil
}

type memDiscussionStore struct {
	items []domaindiscussion.Comment
}

func (m *memDiscussionStore) ListByNode(_ context.Context, buID string, nodeID decision.NodeID, callerGroups []string) ([]domaindiscussion.Comment, error) {
	out := []domaindiscussion.Comment{}
	for _, c := range m.items {
		if c.BUID == buID && c.NodeID == nodeID && slices.Contains(callerGroups, c.VisibilityGroup) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (m *memDiscussionStore) Create(_ context.Context, comment domaindiscussion.Comment) error {
	m.items = append(m.items, comment)
	return nil
}

type memNodeReader struct {
	nodes map[string]auditstore.DecisionNodeView
	bus   map[string]auditstore.BusinessUnitView
}

func (m *memNodeReader) GetNode(_ context.Context, buID string, nodeID decision.NodeID) (auditstore.DecisionNodeView, error) {
	n, ok := m.nodes[buID+":"+string(nodeID)]
	if !ok {
		return auditstore.DecisionNodeView{}, auditstore.ErrNotFound
	}
	return n, nil
}

func (m *memNodeReader) GetBusinessUnit(_ context.Context, buID string) (auditstore.BusinessUnitView, error) {
	bu, ok := m.bus[buID]
	if !ok {
		return auditstore.BusinessUnitView{}, auditstore.ErrNotFound
	}
	return bu, nil
}

func newTestDiscussionMux(t *testing.T) (*http.ServeMux, *memDiscussionStore, *memNodeReader) {
	t.Helper()
	store := &memDiscussionStore{}
	nodes := &memNodeReader{
		bus: map[string]auditstore.BusinessUnitView{
			"bu-alpha": {BUID: "bu-alpha", VisibilityGroup: "grp-alpha-core"},
		},
		nodes: map[string]auditstore.DecisionNodeView{
			"bu-alpha:node-promise-1": {
				NodeID:          "node-promise-1",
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

	ulids := []string{
		"01JGQZ9Y8X7W6V5T4S3R2Q1P01",
		"01JGQZ9Y8X7W6V5T4S3R2Q1P02",
		"01JGQZ9Y8X7W6V5T4S3R2Q1P03",
	}
	idx := 0
	gen := idgen.GeneratorFunc(func() string {
		id := ulids[idx%len(ulids)]
		idx++
		return id
	})

	svc := appdiscussion.NewService(store, nodes, gen)
	authorizer := authz.NewAuthorizer(gate.PolicyMatrix{})
	h := NewStage2Handler(Stage2HandlerConfig{
		TxManager:     noopTxManager{},
		DiscussionSvc: svc,
		IdemStore:     newMemIdempotencyStore(),
		Authorizer:    authorizer,
		Resolver:      ContextPrincipalResolver{},
	})

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	return mux, store, nodes
}

func TestStage2DiscussionHandlers_CRUD_RBAC_GroupACL_And_IdempotencyReplayACL(t *testing.T) {
	t.Parallel()
	mux, store, _ := newTestDiscussionMux(t)

	seller := identity.Principal{
		UserID: "usr-eason-seller",
		Roles:  []identity.Role{identity.RoleSeller},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core", "grp-sales"},
	}
	owner := identity.Principal{
		UserID: "usr-uria-owner",
		Roles:  []identity.Role{identity.RoleBUOwner},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core", "grp-exec"},
	}
	auditor := identity.Principal{
		UserID: "usr-audit-viewer",
		Roles:  []identity.Role{identity.RoleAuditor},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core"},
	}
	admin := identity.Principal{
		UserID: "usr-platform-admin",
		Roles:  []identity.Role{identity.RolePlatformAdmin},
		BUIDs:  []string{"bu-alpha"},
		Groups: []string{"grp-alpha-core", "grp-exec"},
	}

	doReq := func(method, path string, p identity.Principal, idemKey string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req = req.WithContext(WithPrincipal(req.Context(), p))
		if idemKey != "" {
			req.Header.Set("Idempotency-Key", idemKey)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. Missing Idempotency-Key -> 400.
	rec := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/node-promise-1/comments", seller, "", map[string]string{"body": "hello"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing Idempotency-Key: got %d want 400 body=%s", rec.Code, rec.Body.String())
	}

	// 2. Seller posts comment -> 201 Created.
	idem1 := uuid.NewString()
	rec = doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/node-promise-1/comments", seller, idem1, map[string]string{"body": "Please double-check SLA metric."})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST comment: got %d want 201 body=%s", rec.Code, rec.Body.String())
	}
	var created nodeCommentDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created comment: %v", err)
	}
	if created.CommentID == "" || created.AuthorUserID != "usr-eason-seller" || created.AuthorRole != "seller" || created.Body != "Please double-check SLA metric." {
		t.Fatalf("unexpected created DTO: %+v", created)
	}

	// 3. Idempotent replay with same key + same body -> 201 with exact same CommentID, no duplicate stored.
	recReplay := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/node-promise-1/comments", seller, idem1, map[string]string{"body": "Please double-check SLA metric."})
	if recReplay.Code != http.StatusCreated {
		t.Fatalf("POST replay: got %d want 201 body=%s", recReplay.Code, recReplay.Body.String())
	}
	var replayed nodeCommentDTO
	if err := json.Unmarshal(recReplay.Body.Bytes(), &replayed); err != nil {
		t.Fatalf("decode replayed comment: %v", err)
	}
	if replayed.CommentID != created.CommentID || len(store.items) != 1 {
		t.Fatalf("replay created duplicate or mismatched ID: replayed=%+v count=%d", replayed, len(store.items))
	}

	// 4. Auditor can GET (200) but cannot POST (403).
	recGet := doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/node-promise-1/comments", auditor, "", nil)
	if recGet.Code != http.StatusOK {
		t.Fatalf("auditor GET: got %d want 200 body=%s", recGet.Code, recGet.Body.String())
	}
	var listResp struct {
		Items []nodeCommentDTO `json:"items"`
	}
	if err := json.Unmarshal(recGet.Body.Bytes(), &listResp); err != nil || len(listResp.Items) != 1 {
		t.Fatalf("auditor GET items mismatch: err=%v body=%s", err, recGet.Body.String())
	}
	recAudPost := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/node-promise-1/comments", auditor, uuid.NewString(), map[string]string{"body": "blocked"})
	if recAudPost.Code != http.StatusForbidden {
		t.Fatalf("auditor POST: got %d want 403 body=%s", recAudPost.Code, recAudPost.Body.String())
	}

	// 5. Platform admin denied both GET and POST.
	if rec := doReq(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/node-promise-1/comments", admin, "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("admin GET: got %d want 403", rec.Code)
	}
	if rec := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/node-promise-1/comments", admin, uuid.NewString(), map[string]string{"body": "no"}); rec.Code != http.StatusForbidden {
		t.Fatalf("admin POST: got %d want 403", rec.Code)
	}

	// 6. Group ACL + Idempotent replay after group revocation -> 403 Forbidden.
	idemExec := uuid.NewString()
	recExec := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/node-exec-1/comments", owner, idemExec, map[string]string{"body": "Exec-only note"})
	if recExec.Code != http.StatusCreated {
		t.Fatalf("owner POST exec: got %d want 201 body=%s", recExec.Code, recExec.Body.String())
	}
	ownerRevoked := owner
	ownerRevoked.Groups = []string{"grp-alpha-core"} // grp-exec revoked!
	recRevokedReplay := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/node-exec-1/comments", ownerRevoked, idemExec, map[string]string{"body": "Exec-only note"})
	if recRevokedReplay.Code != http.StatusForbidden {
		t.Fatalf("revoked-group idempotent replay MUST be 403 Forbidden, got %d body=%s", recRevokedReplay.Code, recRevokedReplay.Body.String())
	}

	// 7. Empty body -> 422 Unprocessable Entity.
	recEmpty := doReq(http.MethodPost, "/api/v1/business-units/bu-alpha/decision-nodes/node-promise-1/comments", seller, uuid.NewString(), map[string]string{"body": "   "})
	if recEmpty.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty body: got %d want 422 body=%s", recEmpty.Code, recEmpty.Body.String())
	}

	_ = time.UTC
}
