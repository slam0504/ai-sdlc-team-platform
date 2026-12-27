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

	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/authz"
	appcollab "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/collab"
	appmeeting "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/meeting"
	domaincollab "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/collab"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	domainmeeting "github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/meeting"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
)

type memMeetingStore struct {
	messages []domainmeeting.ChatMessage
	presence map[string]domainmeeting.NodePresence
}

func (m *memMeetingStore) ListChatMessages(_ context.Context, buID string, callerGroups []string, limit int) ([]domainmeeting.ChatMessage, error) {
	out := []domainmeeting.ChatMessage{}
	for _, msg := range m.messages {
		if msg.BUID == buID && slices.Contains(callerGroups, msg.VisibilityGroup) {
			out = append(out, msg)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (m *memMeetingStore) CreateChatMessage(_ context.Context, msg domainmeeting.ChatMessage) error {
	m.messages = append(m.messages, msg)
	return nil
}

func (m *memMeetingStore) ListActivePresence(_ context.Context, buID string, nodeID decision.NodeID, since time.Time) ([]domainmeeting.NodePresence, error) {
	out := []domainmeeting.NodePresence{}
	for _, p := range m.presence {
		if p.BUID == buID && p.NodeID == nodeID && !p.UpdatedAt.Before(since) {
			out = append(out, p)
		}
	}
	return out, nil
}

func (m *memMeetingStore) UpsertPresence(_ context.Context, p domainmeeting.NodePresence) error {
	if m.presence == nil {
		m.presence = make(map[string]domainmeeting.NodePresence)
	}
	m.presence[p.BUID+":"+string(p.NodeID)+":"+p.UserID] = p
	return nil
}

func (m *memMeetingStore) DeletePresence(_ context.Context, buID string, nodeID decision.NodeID, userID string) error {
	delete(m.presence, buID+":"+string(nodeID)+":"+userID)
	return nil
}

type fakeCollabAsker struct{}

func (fakeCollabAsker) Ask(_ context.Context, cmd appcollab.AskCommand) (domaincollab.Answer, error) {
	scope, err := domaincollab.NewACLScope(cmd.Principal, cmd.RequestedBUIDs)
	if err != nil {
		return domaincollab.Answer{}, err
	}
	return domaincollab.Answer{
		Answer:          "Mock grounded answer for: " + cmd.Question,
		Provider:        "mock",
		Model:           "mock-v1",
		ACLScopeApplied: scope,
		Citations: []domaincollab.Citation{
			{NodeID: "node-promise-1", BUID: "bu-alpha", NodeType: "promise", Title: "Alpha Promise"},
		},
		AnsweredAt: time.Now().UTC(),
	}, nil
}

func newTestMeetingMux(t *testing.T) (*http.ServeMux, *memMeetingStore) {
	t.Helper()
	store := &memMeetingStore{}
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
	svc := appmeeting.NewService(store, fakeCollabAsker{}, nodes, idgen.UUIDv4())
	authorizer := authz.NewAuthorizer(gate.PolicyMatrix{
		AuditorReadOnly: true,
	})
	h := NewStage2Handler(Stage2HandlerConfig{
		MeetingSvc: svc,
		Authorizer: authorizer,
	})
	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	return mux, store
}

func TestStage2MeetingHandlers_ChatAndPresenceAuthz(t *testing.T) {
	mux, _ := newTestMeetingMux(t)

	seller := identity.Principal{
		UserID:      "usr-eason-seller",
		DisplayName: "Eason (Seller)",
		Roles:       []identity.Role{identity.RoleSeller},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha-core"},
	}
	builder := identity.Principal{
		UserID:      "usr-alpha-builder",
		DisplayName: "Alex (Alpha Builder)",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha-core"},
	}
	auditor := identity.Principal{
		UserID:      "usr-audit-viewer",
		DisplayName: "Riley (Auditor)",
		Roles:       []identity.Role{identity.RoleAuditor},
		BUIDs:       []string{"bu-alpha"},
		Groups:      []string{"grp-alpha-core"},
	}
	betaUser := identity.Principal{
		UserID:      "usr-beta-builder",
		DisplayName: "Casey (Beta Builder)",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-beta"},
		Groups:      []string{"grp-beta-core"},
	}

	// 1. Seller posts shared meeting chat -> 201, Builder & Auditor can read -> 200, Cross-BU -> 403, Auditor POST -> 403
	req := httptest.NewRequest(http.MethodPost, "/api/v1/business-units/bu-alpha/meeting-chat", bytes.NewBufferString(`{"question":"What is our SLA?"}`))
	req = req.WithContext(WithPrincipal(req.Context(), seller))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST meeting-chat = %d (%s), want 201", rec.Code, rec.Body.String())
	}

	for _, tc := range []struct {
		name string
		p    identity.Principal
		want int
	}{
		{"builder_list", builder, http.StatusOK},
		{"auditor_list", auditor, http.StatusOK},
		{"cross_bu_list", betaUser, http.StatusForbidden},
	} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/business-units/bu-alpha/meeting-chat", nil)
		r = r.WithContext(WithPrincipal(r.Context(), tc.p))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("%s GET meeting-chat = %d, want %d", tc.name, w.Code, tc.want)
		}
	}

	audPost := httptest.NewRequest(http.MethodPost, "/api/v1/business-units/bu-alpha/meeting-chat", bytes.NewBufferString(`{"question":"auditor write"}`))
	audPost = audPost.WithContext(WithPrincipal(audPost.Context(), auditor))
	audPostRec := httptest.NewRecorder()
	mux.ServeHTTP(audPostRec, audPost)
	if audPostRec.Code != http.StatusForbidden {
		t.Fatalf("auditor POST meeting-chat = %d, want 403", audPostRec.Code)
	}

	// 2. Presence PUT/GET/DELETE + boundaries
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/business-units/bu-alpha/decision-nodes/node-promise-1/presence", bytes.NewBufferString(`{"mode":"editing"}`))
	putReq = putReq.WithContext(WithPrincipal(putReq.Context(), seller))
	putRec := httptest.NewRecorder()
	mux.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("seller PUT presence = %d (%s), want 200", putRec.Code, putRec.Body.String())
	}

	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/node-promise-1/presence", nil)
	getReq = getReq.WithContext(WithPrincipal(getReq.Context(), builder))
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("builder GET presence = %d, want 200", getRec.Code)
	}
	var presBody struct {
		Items []nodePresenceDTO `json:"items"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &presBody); err != nil {
		t.Fatalf("decode presence: %v", err)
	}
	if len(presBody.Items) != 1 || presBody.Items[0].Mode != "editing" || presBody.Items[0].DisplayName != "Eason (Seller)" {
		t.Fatalf("unexpected presence items: %+v", presBody.Items)
	}

	audPut := httptest.NewRequest(http.MethodPut, "/api/v1/business-units/bu-alpha/decision-nodes/node-promise-1/presence", bytes.NewBufferString(`{"mode":"editing"}`))
	audPut = audPut.WithContext(WithPrincipal(audPut.Context(), auditor))
	audPutRec := httptest.NewRecorder()
	mux.ServeHTTP(audPutRec, audPut)
	if audPutRec.Code != http.StatusForbidden {
		t.Fatalf("auditor PUT editing presence = %d, want 403", audPutRec.Code)
	}

	execGet := httptest.NewRequest(http.MethodGet, "/api/v1/business-units/bu-alpha/decision-nodes/node-exec-1/presence", nil)
	execGet = execGet.WithContext(WithPrincipal(execGet.Context(), builder))
	execGetRec := httptest.NewRecorder()
	mux.ServeHTTP(execGetRec, execGet)
	if execGetRec.Code != http.StatusForbidden {
		t.Fatalf("non-exec GET exec node presence = %d, want 403", execGetRec.Code)
	}
}
