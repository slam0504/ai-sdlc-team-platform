package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/slam0504/go-ddd-core/pkg/errorsx"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/ports/auditstore"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

type failingSaveIdempotencyStore struct {
	delegate auditstore.IdempotencyStore
	saveErr  error
}

func (f *failingSaveIdempotencyStore) LockScope(ctx context.Context, key auditstore.IdempotencyKey) error {
	return f.delegate.LockScope(ctx, key)
}

func (f *failingSaveIdempotencyStore) Get(ctx context.Context, key auditstore.IdempotencyKey) (auditstore.IdempotencyRecord, bool, error) {
	return f.delegate.Get(ctx, key)
}

func (f *failingSaveIdempotencyStore) Save(ctx context.Context, rec auditstore.IdempotencyRecord) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	return f.delegate.Save(ctx, rec)
}

func setupRegressionServerWithIdem(t *testing.T, idemOverride func(auditstore.IdempotencyStore) auditstore.IdempotencyStore) (*pgxpool.Pool, *httptest.Server) {
	t.Helper()
	pool := testutil.NewTestDB(t)
	txMgr := platform.NewTxManager(pool)
	es := postgres.NewEventStore(pool)
	var idem auditstore.IdempotencyStore = postgres.NewIdempotencyStore(pool)
	if idemOverride != nil {
		idem = idemOverride(idem)
	}
	repo := postgres.NewDecisionRepository(pool)
	svc := appdecision.NewService(txMgr, es, repo, platform.NewULIDGenerator(), idgen.UUIDv4())
	handler := httpapi.NewDecisionHandler(svc, idem, headerPrincipalResolver{})
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return pool, srv
}

func doRawRequest(t *testing.T, method, url string, principal identity.Principal, headers map[string]string, rawBody []byte) (int, http.Header, []byte) {
	t.Helper()
	req, err := http.NewRequest(method, url, bytes.NewReader(rawBody))
	if err != nil {
		t.Fatalf("new raw request: %v", err)
	}
	pBytes, err := json.Marshal(principal)
	if err != nil {
		t.Fatalf("marshal principal: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Test-Principal", string(pBytes))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do raw request %s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return resp.StatusCode, resp.Header, respBytes
}

func TestDecisionIdempotency_ConcurrentSameKeySamePayload(t *testing.T) {
	pool, srv := setupP1TestServer(t)
	principal := identity.Principal{
		UserID: "u-builder-1",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	idemKey := uuid.NewString()
	payload := map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "feature",
		"title":         "Concurrent Same Key Feature",
		"summary":       "Must create exactly one node",
		"owner_user_id": "u-builder-1",
		"owner_role":    "builder",
	}

	type respResult struct {
		status int
		body   []byte
	}
	results := make([]respResult, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			st, _, b := doJSONRequest(
				t,
				http.MethodPost,
				srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
				principal,
				map[string]string{
					"If-Match":        `"0"`,
					"Idempotency-Key": idemKey,
				},
				payload,
			)
			results[idx] = respResult{status: st, body: b}
		}(i)
	}
	close(start)
	wg.Wait()

	for i, res := range results {
		if res.status != http.StatusCreated {
			t.Fatalf("request %d status = %d, want 201, body=%s", i, res.status, string(res.body))
		}
	}
	var node0, node1 map[string]any
	if err := json.Unmarshal(results[0].body, &node0); err != nil {
		t.Fatalf("unmarshal node0: %v", err)
	}
	if err := json.Unmarshal(results[1].body, &node1); err != nil {
		t.Fatalf("unmarshal node1: %v", err)
	}
	if node0["node_id"] == "" || node0["node_id"] != node1["node_id"] {
		t.Fatalf("expected identical node_id on concurrent same-key replay, got %v vs %v", node0["node_id"], node1["node_id"])
	}

	var nodeCount, eventCount int64
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM decision_nodes_projection`).Scan(&nodeCount); err != nil {
		t.Fatalf("count nodes: %v", err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&eventCount); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if nodeCount != 1 || eventCount != 1 {
		t.Fatalf("expected exactly 1 node and 1 event, got nodes=%d events=%d", nodeCount, eventCount)
	}
}

func TestDecisionIdempotency_ConcurrentSameKeyDifferentPayload(t *testing.T) {
	pool, srv := setupP1TestServer(t)
	principal := identity.Principal{
		UserID: "u-builder-1",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	idemKey := uuid.NewString()
	payloads := []map[string]any{
		{
			"bu_id":         "bu-alpha",
			"node_type":     "feature",
			"title":         "Payload Alpha",
			"summary":       "Summary Alpha",
			"owner_user_id": "u-builder-1",
			"owner_role":    "builder",
		},
		{
			"bu_id":         "bu-alpha",
			"node_type":     "feature",
			"title":         "Payload Beta",
			"summary":       "Summary Beta",
			"owner_user_id": "u-builder-1",
			"owner_role":    "builder",
		},
	}

	type respResult struct {
		status int
		ct     string
		body   []byte
	}
	results := make([]respResult, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			st, hdr, b := doJSONRequest(
				t,
				http.MethodPost,
				srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
				principal,
				map[string]string{
					"If-Match":        `"0"`,
					"Idempotency-Key": idemKey,
				},
				payloads[idx],
			)
			results[idx] = respResult{status: st, ct: hdr.Get("Content-Type"), body: b}
		}(i)
	}
	close(start)
	wg.Wait()

	var createdCount, mismatchCount int
	var winnerIdx int
	for idx, res := range results {
		switch res.status {
		case http.StatusCreated:
			createdCount++
			winnerIdx = idx
		case http.StatusUnprocessableEntity:
			mismatchCount++
			if !strings.HasPrefix(res.ct, "application/problem+json") {
				t.Fatalf("expected application/problem+json on 422, got %q", res.ct)
			}
		}
	}
	if createdCount != 1 || mismatchCount != 1 {
		t.Fatalf("expected 1x201 and 1x422, got created=%d mismatch=%d results=(%d:%s, %d:%s)",
			createdCount, mismatchCount, results[0].status, string(results[0].body), results[1].status, string(results[1].body))
	}

	// Winner payload replay still returns original 201 and was not overwritten.
	stReplay, _, bodyReplay := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		principal,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": idemKey,
		},
		payloads[winnerIdx],
	)
	if stReplay != http.StatusCreated || string(bytes.TrimSpace(bodyReplay)) != string(bytes.TrimSpace(results[winnerIdx].body)) {
		t.Fatalf("winner replay mismatch: st=%d replay=%s winner=%s", stReplay, string(bodyReplay), string(results[winnerIdx].body))
	}

	var nodeCount, eventCount int64
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM decision_nodes_projection`).Scan(&nodeCount); err != nil {
		t.Fatalf("count nodes: %v", err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&eventCount); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if nodeCount != 1 || eventCount != 1 {
		t.Fatalf("expected 1 node and 1 event, got nodes=%d events=%d", nodeCount, eventCount)
	}
}

func TestDecisionIdempotency_SaveFailureRollsBackEntireTxAndRedacts500(t *testing.T) {
	injectedErr := errors.New("pq: password authentication failed for postgres://admin:supersecret@db:5432")
	pool, srv := setupRegressionServerWithIdem(t, func(realStore auditstore.IdempotencyStore) auditstore.IdempotencyStore {
		return &failingSaveIdempotencyStore{
			delegate: realStore,
			saveErr:  injectedErr,
		}
	})
	principal := identity.Principal{
		UserID: "u-builder-1",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	st, hdr, body := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		principal,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"bu_id":         "bu-alpha",
			"node_type":     "feature",
			"title":         "Rollback On Save Failure",
			"summary":       "Must rollback events and projection",
			"owner_user_id": "u-builder-1",
			"owner_role":    "builder",
		},
	)
	if st != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500, body=%s", st, string(body))
	}
	if !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("Content-Type = %q, want application/problem+json", hdr.Get("Content-Type"))
	}
	var pd map[string]any
	if err := json.Unmarshal(body, &pd); err != nil {
		t.Fatalf("unmarshal 500 problem: %v", err)
	}
	if pd["detail"] != "internal server error" {
		t.Fatalf("expected fixed detail 'internal server error', got %v", pd["detail"])
	}
	if strings.Contains(string(body), "supersecret") || strings.Contains(string(body), "postgres://") {
		t.Fatalf("500 response leaked internal error string: %s", string(body))
	}

	var eventCount, nodeCount, idemCount, headSeq int64
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&eventCount); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM decision_nodes_projection`).Scan(&nodeCount); err != nil {
		t.Fatalf("count nodes: %v", err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM idempotency_records`).Scan(&idemCount); err != nil {
		t.Fatalf("count idempotency_records: %v", err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT last_event_seq FROM audit_chain_head WHERE stream_id = 'global'`).Scan(&headSeq); err != nil {
		t.Fatalf("query headSeq: %v", err)
	}
	if eventCount != 0 || nodeCount != 0 || idemCount != 0 || headSeq != 0 {
		t.Fatalf("expected full rollback (0 events, 0 nodes, 0 idem, seq 0), got events=%d nodes=%d idem=%d seq=%d",
			eventCount, nodeCount, idemCount, headSeq)
	}
}

func TestDecisionEvents_ImpactEdgeAndNodeSingleEventID(t *testing.T) {
	_, srv := setupP1TestServer(t)
	principal := identity.Principal{
		UserID: "u-builder-1",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	createNode := func(title string) string {
		st, _, b := doJSONRequest(
			t,
			http.MethodPost,
			srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
			principal,
			map[string]string{
				"If-Match":        `"0"`,
				"Idempotency-Key": uuid.NewString(),
			},
			map[string]any{
				"bu_id":         "bu-alpha",
				"node_type":     "feature",
				"title":         title,
				"summary":       "Summary for " + title,
				"owner_user_id": "u-builder-1",
				"owner_role":    "builder",
			},
		)
		if st != http.StatusCreated {
			t.Fatalf("create node %s failed: st=%d body=%s", title, st, string(b))
		}
		var out map[string]any
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatalf("unmarshal node: %v", err)
		}
		return out["node_id"].(string)
	}

	srcID := createNode("Upstream Feature")
	dstID := createNode("Downstream Feature")

	st, _, edgeBody := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/impact-edges",
		principal,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"bu_id":          "bu-alpha",
			"source_node_id": dstID,
			"target_node_id": srcID,
			"edge_type":      "depends_on",
		},
	)
	if st != http.StatusCreated {
		t.Fatalf("create impact edge status=%d body=%s", st, string(edgeBody))
	}

	st, _, evBody := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/audit/events?bu_id=bu-alpha", principal, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("list events status=%d body=%s", st, string(evBody))
	}
	var evResp struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(evBody, &evResp); err != nil {
		t.Fatalf("unmarshal events: %v", err)
	}
	if len(evResp.Items) != 3 {
		t.Fatalf("expected 3 events (2 nodes + 1 edge), got %d", len(evResp.Items))
	}
	for i, item := range evResp.Items {
		payloadMap, ok := item["payload"].(map[string]any)
		if !ok {
			t.Fatalf("event[%d] payload is not object", i)
		}
		if item["event_id"] != payloadMap["event_id"] {
			t.Fatalf("event[%d] (%v) envelope event_id=%v != payload.event_id=%v",
				i, item["event_type"], item["event_id"], payloadMap["event_id"])
		}
	}
}

func TestDecisionAuthz_RoleRevocationAndHumanAgentIsolation(t *testing.T) {
	pool, srv := setupP1TestServer(t)

	sellerBuilder := identity.Principal{
		UserID: "u-shared-1",
		Roles:  []identity.Role{identity.RoleSeller, identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	// 1. Create a low-risk node
	st, _, body := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		sellerBuilder,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"bu_id":         "bu-alpha",
			"node_type":     "feature",
			"title":         "Authz Cache Isolation",
			"summary":       "Test role revocation before idempotency replay",
			"owner_user_id": "u-shared-1",
			"owner_role":    "seller",
		},
	)
	if st != http.StatusCreated {
		t.Fatalf("create node status=%d body=%s", st, string(body))
	}
	var created map[string]any
	_ = json.Unmarshal(body, &created)
	nodeID := created["node_id"].(string)

	// 2. Confirm with seller role using confirmKey
	confirmKey := uuid.NewString()
	confirmBody := map[string]any{
		"confirmed_by_role":      "seller",
		"risk_tier":              "low",
		"target_lifecycle_state": "Active",
		"confirmation_note":      "Seller approved low-risk node",
	}
	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/confirm",
		sellerBuilder,
		map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": confirmKey,
		},
		confirmBody,
	)
	if st != http.StatusOK {
		t.Fatalf("confirm status=%d body=%s", st, string(body))
	}

	// 3. Revoke seller role from principal (keep BU access and builder role) and resend same Idempotency-Key
	revokedSeller := identity.Principal{
		UserID: "u-shared-1",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}
	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/confirm",
		revokedSeller,
		map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": confirmKey,
		},
		confirmBody,
	)
	if st != http.StatusForbidden {
		t.Fatalf("expected 403 immediately after seller role revocation, got %d body=%s", st, string(body))
	}

	// 4. Human and Agent sharing the SAME OwnerUserID and SAME Idempotency-Key MUST NOT share idempotency cache
	sharedKey := uuid.NewString()
	sharedCreateBody := map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "feature",
		"title":         "Human vs Agent Isolation",
		"summary":       "Separate idempotency namespace",
		"owner_user_id": "u-shared-1",
		"owner_role":    "builder",
	}
	stHuman, _, bHuman := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		sellerBuilder,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": sharedKey,
		},
		sharedCreateBody,
	)
	if stHuman != http.StatusCreated {
		t.Fatalf("human create status=%d body=%s", stHuman, string(bHuman))
	}
	var humanNode map[string]any
	_ = json.Unmarshal(bHuman, &humanNode)

	agentPrincipal := identity.Principal{
		UserID:      "agent-bot-1",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-alpha"},
		IsAgent:     true,
		OwnerUserID: "u-shared-1",
		Via:         identity.ViaMCP,
	}
	stAgent, _, bAgent := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		agentPrincipal,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": sharedKey,
		},
		sharedCreateBody,
	)
	if stAgent != http.StatusCreated {
		t.Fatalf("agent create with same Idempotency-Key status=%d body=%s", stAgent, string(bAgent))
	}
	var agentNode map[string]any
	_ = json.Unmarshal(bAgent, &agentNode)

	if humanNode["node_id"] == agentNode["node_id"] {
		t.Fatalf("human and agent shared idempotency cache and returned same node_id %v", humanNode["node_id"])
	}

	var actorRole, ownerUserID string
	if err := pool.QueryRow(
		context.Background(),
		`SELECT actor_role, COALESCE(actor_owner_user_id, '') FROM events WHERE aggregate_id = $1`,
		agentNode["node_id"],
	).Scan(&actorRole, &ownerUserID); err != nil {
		t.Fatalf("query agent event: %v", err)
	}
	if actorRole != "agent" || ownerUserID != "u-shared-1" {
		t.Fatalf("expected agent event attribution (agent, u-shared-1), got (%q, %q)", actorRole, ownerUserID)
	}
}

func TestDecisionAuthz_AuditorReadOnlyAndLowRiskTransitionRoles(t *testing.T) {
	_, srv := setupP1TestServer(t)

	sellerBuilder := identity.Principal{
		UserID: "u-sb-1",
		Roles:  []identity.Role{identity.RoleSeller, identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}
	auditor := identity.Principal{
		UserID: "u-auditor-1",
		Roles:  []identity.Role{identity.RoleAuditor},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}
	buOwner := identity.Principal{
		UserID: "u-owner-1",
		Roles:  []identity.Role{identity.RoleBUOwner},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}
	agent := identity.Principal{
		UserID:      "agent-1",
		Roles:       []identity.Role{identity.RoleBuilder, identity.RoleSeller},
		BUIDs:       []string{"bu-alpha"},
		IsAgent:     true,
		OwnerUserID: "u-sb-1",
		Via:         identity.ViaMCP,
	}

	// Auditor cannot POST create node
	st, _, _ := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		auditor,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"bu_id":         "bu-alpha",
			"node_type":     "feature",
			"title":         "Auditor Blocked",
			"summary":       "Should return 403",
			"owner_user_id": "u-auditor-1",
			"owner_role":    "auditor",
		},
	)
	if st != http.StatusForbidden {
		t.Fatalf("auditor create node status=%d, want 403", st)
	}

	// Create + Confirm + Mark Stale a real node
	st, _, b := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		sellerBuilder,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"bu_id":         "bu-alpha",
			"node_type":     "feature",
			"title":         "Transition Role Guard",
			"summary":       "Low risk transition role checks",
			"owner_user_id": "u-sb-1",
			"owner_role":    "seller",
		},
	)
	if st != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", st, string(b))
	}
	var created map[string]any
	_ = json.Unmarshal(b, &created)
	nodeID := created["node_id"].(string)

	// Confirm -> v2 Active
	st, _, _ = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/confirm",
		sellerBuilder,
		map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"confirmed_by_role":      "seller",
			"risk_tier":              "low",
			"target_lifecycle_state": "Active",
			"confirmation_note":      "Approved",
		},
	)
	if st != http.StatusOK {
		t.Fatalf("confirm status=%d", st)
	}

	// Mark Stale -> v3 Stale
	st, _, _ = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		sellerBuilder,
		map[string]string{
			"If-Match":        `"2"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"decision_action":        "mark_stale",
			"from_lifecycle_state":   "Active",
			"target_lifecycle_state": "Stale",
			"risk_tier":              "low",
			"actor_role":             "builder",
			"confirmation_note":      "Upstream spec changed",
		},
	)
	if st != http.StatusOK {
		t.Fatalf("mark_stale status=%d", st)
	}

	// keep Stale as bu_owner -> 403 (only builder/seller allowed)
	st, _, _ = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		buOwner,
		map[string]string{
			"If-Match":        `"3"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"decision_action":        "keep",
			"from_lifecycle_state":   "Stale",
			"target_lifecycle_state": "Active",
			"risk_tier":              "low",
			"actor_role":             "bu_owner",
			"confirmation_note":      "bu_owner cannot keep Stale",
		},
	)
	if st != http.StatusForbidden {
		t.Fatalf("bu_owner keep Stale status=%d, want 403", st)
	}

	// keep LikelyOverturned as builder -> 403 (only seller/bu_owner allowed)
	st, _, _ = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		sellerBuilder,
		map[string]string{
			"If-Match":        `"3"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"decision_action":        "keep",
			"from_lifecycle_state":   "LikelyOverturned",
			"target_lifecycle_state": "Active",
			"risk_tier":              "low",
			"actor_role":             "builder",
			"confirmation_note":      "builder cannot keep LikelyOverturned",
		},
	)
	if st != http.StatusForbidden {
		t.Fatalf("builder keep LikelyOverturned status=%d, want 403", st)
	}

	// keep / drop as agent -> 403
	for _, action := range []struct {
		act    string
		target string
	}{
		{"keep", "Active"},
		{"update", "Superseded"},
		{"drop", "Dropped"},
	} {
		st, _, _ = doJSONRequest(
			t,
			http.MethodPost,
			srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
			agent,
			map[string]string{
				"If-Match":        `"3"`,
				"Idempotency-Key": uuid.NewString(),
			},
			map[string]any{
				"decision_action":        action.act,
				"from_lifecycle_state":   "Stale",
				"target_lifecycle_state": action.target,
				"risk_tier":              "low",
				"confirmation_note":      "agent must not execute keep/update/drop",
			},
		)
		if st != http.StatusForbidden {
			t.Fatalf("agent %s status=%d, want 403", action.act, st)
		}
	}

	// Successful keep Stale by builder with keepKey, then revoke builder role -> 403 on replay
	keepKey := uuid.NewString()
	keepReq := map[string]any{
		"decision_action":        "keep",
		"from_lifecycle_state":   "Stale",
		"target_lifecycle_state": "Active",
		"risk_tier":              "low",
		"actor_role":             "builder",
		"confirmation_note":      "Verified unaffected",
	}
	st, _, _ = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		sellerBuilder,
		map[string]string{
			"If-Match":        `"3"`,
			"Idempotency-Key": keepKey,
		},
		keepReq,
	)
	if st != http.StatusOK {
		t.Fatalf("builder keep Stale status=%d, want 200", st)
	}

	revokedBuilder := identity.Principal{
		UserID: "u-sb-1",
		Roles:  []identity.Role{identity.RoleSeller},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}
	st, _, _ = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		revokedBuilder,
		map[string]string{
			"If-Match":        `"3"`,
			"Idempotency-Key": keepKey,
		},
		keepReq,
	)
	if st != http.StatusForbidden {
		t.Fatalf("revoked builder keep replay status=%d, want 403", st)
	}
}

func TestDecisionHTTP_BodyLimitAndTrailingJSONRejected(t *testing.T) {
	pool, srv := setupP1TestServer(t)
	principal := identity.Principal{
		UserID: "u-builder-1",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	// 1. Oversized request body (> 1 MiB)
	hugeSummary := strings.Repeat("a", (1<<20)+100)
	oversizedBody, _ := json.Marshal(map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "feature",
		"title":         "Too Large",
		"summary":       hugeSummary,
		"owner_user_id": "u-builder-1",
		"owner_role":    "builder",
	})
	st, hdr, b := doRawRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		principal,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		oversizedBody,
	)
	if (st != http.StatusRequestEntityTooLarge && st != http.StatusBadRequest) || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("oversized body: status=%d ct=%q body=%s", st, hdr.Get("Content-Type"), string(b))
	}

	// 2. Trailing JSON tokens after first valid object
	trailingBody := []byte(`{"bu_id":"bu-alpha","node_type":"feature","title":"Trailing","summary":"Bad","owner_user_id":"u-builder-1","owner_role":"builder"}{"extra":true}`)
	st, hdr, b = doRawRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		principal,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		trailingBody,
	)
	if st != http.StatusBadRequest || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("trailing JSON object: status=%d ct=%q body=%s", st, hdr.Get("Content-Type"), string(b))
	}

	trailingScalar := []byte(`{"bu_id":"bu-alpha","node_type":"feature","title":"Trailing","summary":"Bad","owner_user_id":"u-builder-1","owner_role":"builder"} 123`)
	st, hdr, b = doRawRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		principal,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		trailingScalar,
	)
	if st != http.StatusBadRequest || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("trailing JSON scalar: status=%d ct=%q body=%s", st, hdr.Get("Content-Type"), string(b))
	}

	var eventCount int64
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&eventCount); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if eventCount != 0 {
		t.Fatalf("expected 0 events after rejected JSON requests, got %d", eventCount)
	}
}

func TestDecisionAuthz_AgentInheritsOwnerCapAndAuditorReadOnly(t *testing.T) {
	pool, srv := setupP1TestServer(t)

	auditorAgent := identity.Principal{
		UserID:      "agent-auditor-1",
		Roles:       []identity.Role{identity.RoleAuditor},
		BUIDs:       []string{"bu-alpha"},
		IsAgent:     true,
		OwnerUserID: "u-auditor-owner",
		Via:         identity.ViaMCP,
	}
	platformAdminAgent := identity.Principal{
		UserID:      "agent-admin-1",
		Roles:       []identity.Role{identity.RolePlatformAdmin},
		BUIDs:       []string{"bu-alpha"},
		IsAgent:     true,
		OwnerUserID: "u-admin-owner",
		Via:         identity.ViaMCP,
	}
	emptyRoleAgent := identity.Principal{
		UserID:      "agent-empty-1",
		Roles:       nil,
		BUIDs:       []string{"bu-alpha"},
		IsAgent:     true,
		OwnerUserID: "u-empty-owner",
		Via:         identity.ViaMCP,
	}

	// (a) Auditor-owned, platform_admin-owned, and role-less agents are rejected on create
	for _, p := range []identity.Principal{auditorAgent, platformAdminAgent, emptyRoleAgent} {
		st, hdr, body := doJSONRequest(
			t,
			http.MethodPost,
			srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
			p,
			map[string]string{
				"If-Match":        `"0"`,
				"Idempotency-Key": uuid.NewString(),
			},
			map[string]any{
				"bu_id":         "bu-alpha",
				"node_type":     "feature",
				"title":         "Blocked Agent Create",
				"summary":       "Should return 403",
				"owner_user_id": p.OwnerUserID,
				"owner_role":    "builder",
			},
		)
		if st != http.StatusForbidden || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
			t.Fatalf("expected 403 for %s create, got %d ct=%q body=%s", p.UserID, st, hdr.Get("Content-Type"), string(body))
		}
	}

	var eventCount, nodeCount int64
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&eventCount); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM decision_nodes_projection`).Scan(&nodeCount); err != nil {
		t.Fatalf("count nodes: %v", err)
	}
	if eventCount != 0 || nodeCount != 0 {
		t.Fatalf("expected 0 events and 0 nodes after rejected agent creates, got events=%d nodes=%d", eventCount, nodeCount)
	}

	// (b) Builder-owned agent creates & revises successfully, then owner becomes auditor -> 403 on same Idempotency-Key replay
	builderAgent := identity.Principal{
		UserID:      "agent-builder-1",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-alpha"},
		IsAgent:     true,
		OwnerUserID: "u-owner-b7",
		Via:         identity.ViaMCP,
	}
	createKey := uuid.NewString()
	createPayload := map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "feature",
		"title":         "Agent Owner Cap Create",
		"summary":       "Created while owner is builder",
		"owner_user_id": "u-owner-b7",
		"owner_role":    "builder",
	}
	st, _, body := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		builderAgent,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": createKey,
		},
		createPayload,
	)
	if st != http.StatusCreated {
		t.Fatalf("builder-owned agent create status=%d, want 201, body=%s", st, string(body))
	}
	var created map[string]any
	_ = json.Unmarshal(body, &created)
	nodeID := created["node_id"].(string)

	// Auditor-owned agent cannot revise existing node
	st, _, body = doJSONRequest(
		t,
		http.MethodPatch,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID,
		auditorAgent,
		map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"title": "Blocked Auditor Agent Revise",
		},
	)
	if st != http.StatusForbidden {
		t.Fatalf("auditor-owned agent revise status=%d, want 403, body=%s", st, string(body))
	}

	// Owner of agent-builder-1 is downgraded to auditor; replay with same Idempotency-Key MUST return 403, not cached 201
	downgradedAgent := identity.Principal{
		UserID:      "agent-builder-1",
		Roles:       []identity.Role{identity.RoleAuditor},
		BUIDs:       []string{"bu-alpha"},
		IsAgent:     true,
		OwnerUserID: "u-owner-b7",
		Via:         identity.ViaMCP,
	}
	st, hdr, body := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		downgradedAgent,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": createKey,
		},
		createPayload,
	)
	if st != http.StatusForbidden || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("downgraded auditor-owned agent create replay status=%d, want 403, body=%s", st, string(body))
	}
	if strings.Contains(string(body), nodeID) {
		t.Fatalf("403 response must not leak or replay cached node_id %s: %s", nodeID, string(body))
	}
}

func TestDecisionAuthz_LowRiskKeepRequiresFromStateAndEnforcesReplayRole(t *testing.T) {
	_, srv := setupP1TestServer(t)

	seller := identity.Principal{
		UserID: "u-seller-b8",
		Roles:  []identity.Role{identity.RoleSeller},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}
	buOwnerAndBuilder := identity.Principal{
		UserID: "u-b8-user",
		Roles:  []identity.Role{identity.RoleBUOwner, identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	// Setup: Create (v1) -> Confirm (v2 Active) -> MarkStale (v3 Stale)
	st, _, body := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		buOwnerAndBuilder,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"bu_id":         "bu-alpha",
			"node_type":     "feature",
			"title":         "B8 Keep Replay Guard",
			"summary":       "Require from_lifecycle_state and strict role check",
			"owner_user_id": "u-b8-user",
			"owner_role":    "builder",
		},
	)
	if st != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", st, string(body))
	}
	var created map[string]any
	_ = json.Unmarshal(body, &created)
	nodeID := created["node_id"].(string)

	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/confirm",
		seller,
		map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"confirmed_by_role":      "seller",
			"risk_tier":              "low",
			"target_lifecycle_state": "Active",
			"confirmation_note":      "Confirmed",
		},
	)
	if st != http.StatusOK {
		t.Fatalf("confirm status=%d body=%s", st, string(body))
	}

	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		buOwnerAndBuilder,
		map[string]string{
			"If-Match":        `"2"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"decision_action":        "mark_stale",
			"from_lifecycle_state":   "Active",
			"target_lifecycle_state": "Stale",
			"risk_tier":              "low",
			"actor_role":             "builder",
			"confirmation_note":      "Marked stale",
		},
	)
	if st != http.StatusOK {
		t.Fatalf("mark_stale status=%d body=%s", st, string(body))
	}

	// (a) Omitting from_lifecycle_state on keep MUST immediately return 422 INVALID_TRANSITION_STATE
	st, hdr, body := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		buOwnerAndBuilder,
		map[string]string{
			"If-Match":        `"3"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"decision_action":        "keep",
			"target_lifecycle_state": "Active",
			"risk_tier":              "low",
			"confirmation_note":      "Missing from_lifecycle_state",
		},
	)
	if st != http.StatusUnprocessableEntity || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("omitted from_lifecycle_state keep status=%d, want 422, body=%s", st, string(body))
	}
	var pd map[string]any
	_ = json.Unmarshal(body, &pd)
	if pd["code"] != "INVALID_TRANSITION_STATE" {
		t.Fatalf("expected code INVALID_TRANSITION_STATE, got %v", pd["code"])
	}

	// (b) Execute keep from Stale WITHOUT actor_role (succeeds via builder role), then revoke builder leaving only bu_owner -> replay MUST return 403
	keepKey := uuid.NewString()
	keepReq := map[string]any{
		"decision_action":        "keep",
		"from_lifecycle_state":   "Stale",
		"target_lifecycle_state": "Active",
		"risk_tier":              "low",
		"confirmation_note":      "Keep without explicit actor_role",
	}
	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		buOwnerAndBuilder,
		map[string]string{
			"If-Match":        `"3"`,
			"Idempotency-Key": keepKey,
		},
		keepReq,
	)
	if st != http.StatusOK {
		t.Fatalf("keep without actor_role status=%d, want 200, body=%s", st, string(body))
	}

	onlyBUOwner := identity.Principal{
		UserID: "u-b8-user",
		Roles:  []identity.Role{identity.RoleBUOwner},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}
	st, hdr, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		onlyBUOwner,
		map[string]string{
			"If-Match":        `"3"`,
			"Idempotency-Key": keepKey,
		},
		keepReq,
	)
	if st != http.StatusForbidden || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("keep replay after losing builder role (only bu_owner left) status=%d, want 403, body=%s", st, string(body))
	}
}

func TestDecisionHTTP_RejectsAmbiguousCaseKeysAndAlignsFingerprint(t *testing.T) {
	pool, srv := setupP1TestServer(t)
	principal := identity.Principal{
		UserID: "u-builder-b9",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	// (a) Case-insensitive duplicate key on POST MUST return 400 RFC 9457
	dupCreate := []byte(`{"bu_id":"bu-alpha","node_type":"feature","title":"A","Title":"B","summary":"S","owner_user_id":"u-builder-b9","owner_role":"builder"}`)
	st, hdr, body := doRawRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		principal,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		dupCreate,
	)
	if st != http.StatusBadRequest || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("duplicate case-insensitive JSON key create status=%d ct=%q body=%s", st, hdr.Get("Content-Type"), string(body))
	}

	// Nested duplicate case-insensitive key in why_refs MUST also return 400
	dupNested := []byte(`{"bu_id":"bu-alpha","node_type":"feature","title":"A","summary":"S","owner_user_id":"u-builder-b9","owner_role":"builder","why_refs":[{"source_type":"doc","snapshot_cas_digest":"sha256:1","summary":"x","Summary":"y","captured_at":"2026-12-23T00:00:00Z"}]}`)
	st, hdr, body = doRawRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		principal,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		dupNested,
	)
	if st != http.StatusBadRequest || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("nested duplicate case-insensitive JSON key status=%d ct=%q body=%s", st, hdr.Get("Content-Type"), string(body))
	}

	var eventCount int64
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&eventCount); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if eventCount != 0 {
		t.Fatalf("expected 0 events after rejected duplicate JSON keys, got %d", eventCount)
	}

	// Create valid node for PATCH tests
	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		principal,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"bu_id":         "bu-alpha",
			"node_type":     "feature",
			"title":         "Initial Title",
			"summary":       "Initial Summary",
			"owner_user_id": "u-builder-b9",
			"owner_role":    "builder",
		},
	)
	if st != http.StatusCreated {
		t.Fatalf("create valid node status=%d body=%s", st, string(body))
	}
	var created map[string]any
	_ = json.Unmarshal(body, &created)
	nodeID := created["node_id"].(string)

	// (b) Valid PATCH with idemKey, then same semantics (reordered/case-matched single keys) -> replay,
	// ambiguous duplicate keys -> 400, different payload -> 422
	patchKey := uuid.NewString()
	st1, _, body1 := doRawRequest(
		t,
		http.MethodPatch,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID,
		principal,
		map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": patchKey,
		},
		[]byte(`{"title":"Updated A","summary":"Summary 1"}`),
	)
	if st1 != http.StatusOK {
		t.Fatalf("initial patch status=%d body=%s", st1, string(body1))
	}

	// Reordered + single differently cased key decodes identically -> replays 200
	stReplay, _, bodyReplay := doRawRequest(
		t,
		http.MethodPatch,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID,
		principal,
		map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": patchKey,
		},
		[]byte(`{"summary":"Summary 1","Title":"Updated A"}`),
	)
	if stReplay != http.StatusOK || string(bytes.TrimSpace(bodyReplay)) != string(bytes.TrimSpace(body1)) {
		t.Fatalf("equivalent canonical replay mismatch: st=%d body=%s vs %s", stReplay, string(bodyReplay), string(body1))
	}

	// Case-colliding duplicate key with SAME Idempotency-Key -> 400 (must not replay)
	stDup, hdrDup, bodyDup := doRawRequest(
		t,
		http.MethodPatch,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID,
		principal,
		map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": patchKey,
		},
		[]byte(`{"title":"Updated A","Title":"Updated B","summary":"Summary 1"}`),
	)
	if stDup != http.StatusBadRequest || !strings.HasPrefix(hdrDup.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("ambiguous PATCH with same Idempotency-Key status=%d ct=%q body=%s", stDup, hdrDup.Get("Content-Type"), string(bodyDup))
	}

	// Different payload with SAME Idempotency-Key -> 422
	stDiff, hdrDiff, bodyDiff := doRawRequest(
		t,
		http.MethodPatch,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID,
		principal,
		map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": patchKey,
		},
		[]byte(`{"title":"Updated B","summary":"Summary 1"}`),
	)
	if stDiff != http.StatusUnprocessableEntity || !strings.HasPrefix(hdrDiff.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("different payload with same Idempotency-Key status=%d ct=%q body=%s", stDiff, hdrDiff.Get("Content-Type"), string(bodyDiff))
	}
}

func TestProblemDetails_RedactsAll5xxErrors(t *testing.T) {
	principal := identity.Principal{
		UserID: "u-builder-s9",
		Roles:  []identity.Role{identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	cases := []struct {
		name      string
		err       error
		sensitive string
	}{
		{
			name:      "CodeUnknown",
			err:       errorsx.New(errorsx.CodeUnknown, "secret db credentials leaked"),
			sensitive: "secret db credentials leaked",
		},
		{
			name:      "UnmappedCode",
			err:       errorsx.New(errorsx.Code("UNMAPPED_5XX_CODE"), "internal stack trace leaked"),
			sensitive: "internal stack trace leaked",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, srv := setupRegressionServerWithIdem(t, func(realStore auditstore.IdempotencyStore) auditstore.IdempotencyStore {
				return &failingSaveIdempotencyStore{
					delegate: realStore,
					saveErr:  tc.err,
				}
			})
			st, hdr, body := doJSONRequest(
				t,
				http.MethodPost,
				srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
				principal,
				map[string]string{
					"If-Match":        `"0"`,
					"Idempotency-Key": uuid.NewString(),
				},
				map[string]any{
					"bu_id":         "bu-alpha",
					"node_type":     "feature",
					"title":         "Redact 5xx",
					"summary":       "Check redaction",
					"owner_user_id": "u-builder-s9",
					"owner_role":    "builder",
				},
			)
			if st != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500, body=%s", st, string(body))
			}
			if !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
				t.Fatalf("Content-Type = %q, want application/problem+json", hdr.Get("Content-Type"))
			}
			var pd map[string]any
			if err := json.Unmarshal(body, &pd); err != nil {
				t.Fatalf("unmarshal 500 problem: %v", err)
			}
			if pd["detail"] != "internal server error" {
				t.Fatalf("expected detail 'internal server error', got %v", pd["detail"])
			}
			if strings.Contains(string(body), tc.sensitive) {
				t.Fatalf("500 response leaked internal error string %q: %s", tc.sensitive, string(body))
			}
		})
	}
}

func TestDecisionHTTP_MarkLikelyOverturnedAndRecover(t *testing.T) {
	pool, srv := setupP1TestServer(t)
	seller := identity.Principal{
		UserID: "u-seller-s10",
		Roles:  []identity.Role{identity.RoleSeller, identity.RoleBuilder},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}
	buOwner := identity.Principal{
		UserID: "u-buowner-s10",
		Roles:  []identity.Role{identity.RoleBUOwner},
		BUIDs:  []string{"bu-alpha"},
		Via:    identity.ViaWeb,
	}

	st, _, body := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		seller,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"bu_id":         "bu-alpha",
			"node_type":     "feature",
			"title":         "Likely Overturned Regression",
			"summary":       "Verify mark_likely_overturned HTTP to domain alignment",
			"owner_user_id": "u-seller-s10",
			"owner_role":    "seller",
		},
	)
	if st != http.StatusCreated {
		t.Fatalf("create node status=%d body=%s", st, string(body))
	}
	var created map[string]any
	_ = json.Unmarshal(body, &created)
	nodeID := created["node_id"].(string)

	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/confirm",
		seller,
		map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"confirmed_by_role":      "seller",
			"risk_tier":              "low",
			"target_lifecycle_state": "Active",
			"confirmation_note":      "Confirm Active before mark_likely_overturned",
		},
	)
	if st != http.StatusOK {
		t.Fatalf("confirm status=%d body=%s", st, string(body))
	}

	// Active -> LikelyOverturned via mark_likely_overturned
	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		seller,
		map[string]string{
			"If-Match":        `"2"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"decision_action":        "mark_likely_overturned",
			"from_lifecycle_state":   "Active",
			"target_lifecycle_state": "LikelyOverturned",
			"risk_tier":              "low",
			"actor_role":             "seller",
			"confirmation_note":      "Customer feedback contradicts assumption",
		},
	)
	if st != http.StatusOK {
		t.Fatalf("mark_likely_overturned status=%d, want 200, body=%s", st, string(body))
	}
	var overturned map[string]any
	if err := json.Unmarshal(body, &overturned); err != nil {
		t.Fatalf("unmarshal mark_likely_overturned response: %v", err)
	}
	if overturned["lifecycle_state"] != "LikelyOverturned" || overturned["aggregate_version"] != float64(3) {
		t.Fatalf("unexpected node after mark_likely_overturned: state=%v ver=%v", overturned["lifecycle_state"], overturned["aggregate_version"])
	}

	var eventType string
	if err := pool.QueryRow(
		context.Background(),
		`SELECT event_type FROM events WHERE aggregate_id = $1 AND aggregate_version = 3`,
		nodeID,
	).Scan(&eventType); err != nil {
		t.Fatalf("query DecisionNodeMarkedLikelyOverturned event: %v", err)
	}
	if eventType != "DecisionNodeMarkedLikelyOverturned" {
		t.Fatalf("event_type = %q, want DecisionNodeMarkedLikelyOverturned", eventType)
	}

	// LikelyOverturned -> Active via keep as bu_owner
	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		buOwner,
		map[string]string{
			"If-Match":        `"3"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"decision_action":        "keep",
			"from_lifecycle_state":   "LikelyOverturned",
			"target_lifecycle_state": "Active",
			"risk_tier":              "low",
			"actor_role":             "bu_owner",
			"confirmation_note":      "BU owner confirmed assumption still holds",
		},
	)
	if st != http.StatusOK {
		t.Fatalf("keep from LikelyOverturned status=%d, want 200, body=%s", st, string(body))
	}
	var kept map[string]any
	_ = json.Unmarshal(body, &kept)
	if kept["lifecycle_state"] != "Active" || kept["aggregate_version"] != float64(4) {
		t.Fatalf("unexpected node after keep from LikelyOverturned: state=%v ver=%v", kept["lifecycle_state"], kept["aggregate_version"])
	}
}

func TestDecisionIdempotency_ConcurrentReuseOfExpiredKey(t *testing.T) {
	seedExpiredRecord := func(t *testing.T, pool *pgxpool.Pool, userID, idemKey string) {
		t.Helper()
		expiredFP := "sha256:" + strings.Repeat("0", 64)
		_, err := pool.Exec(
			context.Background(),
			`INSERT INTO idempotency_records (
				principal_user_id, bu_id, operation, idempotency_key,
				request_fingerprint, response_status, response_body,
				aggregate_id, resulting_version, expires_at
			) VALUES ($1, 'bu-alpha', 'create_decision_node', $2, $3, 201, '{"node_id":"node-expired-001"}'::jsonb, 'node-expired-001', 1, NOW() - INTERVAL '5 minutes')`,
			userID,
			idemKey,
			expiredFP,
		)
		if err != nil {
			t.Fatalf("seed expired idempotency_records: %v", err)
		}
	}

	t.Run("same_payload_creates_one_node_and_replays", func(t *testing.T) {
		pool, srv := setupP1TestServer(t)
		principal := identity.Principal{
			UserID: "u-builder-s11-same",
			Roles:  []identity.Role{identity.RoleBuilder},
			BUIDs:  []string{"bu-alpha"},
			Via:    identity.ViaWeb,
		}
		idemKey := uuid.NewString()
		seedExpiredRecord(t, pool, principal.UserID, idemKey)

		payload := map[string]any{
			"bu_id":         "bu-alpha",
			"node_type":     "feature",
			"title":         "Expired Key Same Payload",
			"summary":       "Concurrent reuse after expiry must create exactly one node",
			"owner_user_id": principal.UserID,
			"owner_role":    "builder",
		}

		type respResult struct {
			status int
			body   []byte
		}
		results := make([]respResult, 2)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				st, _, b := doJSONRequest(
					t,
					http.MethodPost,
					srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
					principal,
					map[string]string{
						"If-Match":        `"0"`,
						"Idempotency-Key": idemKey,
					},
					payload,
				)
				results[idx] = respResult{status: st, body: b}
			}(i)
		}
		close(start)
		wg.Wait()

		for i, res := range results {
			if res.status != http.StatusCreated {
				t.Fatalf("request %d status = %d, want 201, body=%s", i, res.status, string(res.body))
			}
		}
		var node0, node1 map[string]any
		_ = json.Unmarshal(results[0].body, &node0)
		_ = json.Unmarshal(results[1].body, &node1)
		if node0["node_id"] == "" || node0["node_id"] == "node-expired-001" || node0["node_id"] != node1["node_id"] {
			t.Fatalf("expected fresh identical node_id on expired key concurrent replay, got %v vs %v", node0["node_id"], node1["node_id"])
		}

		var nodeCount, eventCount int64
		if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM decision_nodes_projection`).Scan(&nodeCount); err != nil {
			t.Fatalf("count nodes: %v", err)
		}
		if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&eventCount); err != nil {
			t.Fatalf("count events: %v", err)
		}
		if nodeCount != 1 || eventCount != 1 {
			t.Fatalf("expected 1 node and 1 event, got nodes=%d events=%d", nodeCount, eventCount)
		}
	})

	t.Run("different_payload_creates_one_node_and_returns_422", func(t *testing.T) {
		pool, srv := setupP1TestServer(t)
		principal := identity.Principal{
			UserID: "u-builder-s11-diff",
			Roles:  []identity.Role{identity.RoleBuilder},
			BUIDs:  []string{"bu-alpha"},
			Via:    identity.ViaWeb,
		}
		idemKey := uuid.NewString()
		seedExpiredRecord(t, pool, principal.UserID, idemKey)

		payloads := []map[string]any{
			{
				"bu_id":         "bu-alpha",
				"node_type":     "feature",
				"title":         "Expired Key Payload A",
				"summary":       "Summary A",
				"owner_user_id": principal.UserID,
				"owner_role":    "builder",
			},
			{
				"bu_id":         "bu-alpha",
				"node_type":     "feature",
				"title":         "Expired Key Payload B",
				"summary":       "Summary B",
				"owner_user_id": principal.UserID,
				"owner_role":    "builder",
			},
		}

		type respResult struct {
			status int
			ct     string
			body   []byte
		}
		results := make([]respResult, 2)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				<-start
				st, hdr, b := doJSONRequest(
					t,
					http.MethodPost,
					srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
					principal,
					map[string]string{
						"If-Match":        `"0"`,
						"Idempotency-Key": idemKey,
					},
					payloads[idx],
				)
				results[idx] = respResult{status: st, ct: hdr.Get("Content-Type"), body: b}
			}(i)
		}
		close(start)
		wg.Wait()

		var createdCount, mismatchCount, winnerIdx int
		for idx, res := range results {
			switch res.status {
			case http.StatusCreated:
				createdCount++
				winnerIdx = idx
			case http.StatusUnprocessableEntity:
				mismatchCount++
				if !strings.HasPrefix(res.ct, "application/problem+json") {
					t.Fatalf("expected application/problem+json on 422, got %q", res.ct)
				}
			}
		}
		if createdCount != 1 || mismatchCount != 1 {
			t.Fatalf("expected 1x201 and 1x422, got created=%d mismatch=%d results=(%d:%s, %d:%s)",
				createdCount, mismatchCount, results[0].status, string(results[0].body), results[1].status, string(results[1].body))
		}

		var nodeCount, eventCount int64
		if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM decision_nodes_projection`).Scan(&nodeCount); err != nil {
			t.Fatalf("count nodes: %v", err)
		}
		if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&eventCount); err != nil {
			t.Fatalf("count events: %v", err)
		}
		if nodeCount != 1 || eventCount != 1 {
			t.Fatalf("expected 1 node and 1 event, got nodes=%d events=%d", nodeCount, eventCount)
		}

		// Replaying winner payload returns the newly created 201 response (not expired record, not overwritten).
		stReplay, _, bodyReplay := doJSONRequest(
			t,
			http.MethodPost,
			srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
			principal,
			map[string]string{
				"If-Match":        `"0"`,
				"Idempotency-Key": idemKey,
			},
			payloads[winnerIdx],
		)
		if stReplay != http.StatusCreated || string(bytes.TrimSpace(bodyReplay)) != string(bytes.TrimSpace(results[winnerIdx].body)) {
			t.Fatalf("winner replay mismatch after expired key reuse: status=%d body=%s vs %s", stReplay, string(bodyReplay), string(results[winnerIdx].body))
		}
	})
}
