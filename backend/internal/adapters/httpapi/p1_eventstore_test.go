package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/slam0504/go-ddd-core/pkg/idgen"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/platform"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/postgres"
	appdecision "github.com/slam0504/ai-sdlc-team-platform/backend/internal/application/decision"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/identity"
	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

type headerPrincipalResolver struct{}

func (headerPrincipalResolver) ResolvePrincipal(r *http.Request) (identity.Principal, error) {
	raw := r.Header.Get("X-Test-Principal")
	if raw == "" {
		return identity.Principal{}, fmt.Errorf("missing test principal")
	}
	var p identity.Principal
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return identity.Principal{}, err
	}
	return p, nil
}

func setupP1TestServer(t *testing.T) (*pgxpool.Pool, *httptest.Server) {
	t.Helper()
	pool := testutil.NewTestDB(t)
	txMgr := platform.NewTxManager(pool)
	es := postgres.NewEventStore(pool)
	idem := postgres.NewIdempotencyStore(pool)
	repo := postgres.NewDecisionRepository(pool)
	svc := appdecision.NewService(txMgr, es, repo, platform.NewULIDGenerator(), idgen.UUIDv4())
	handler := httpapi.NewDecisionHandler(svc, idem, headerPrincipalResolver{})
	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return pool, srv
}

func doJSONRequest(t *testing.T, method, url string, principal identity.Principal, headers map[string]string, body any) (int, http.Header, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("new request: %v", err)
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
		t.Fatalf("do request %s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	return resp.StatusCode, resp.Header, respBytes
}

func TestS1MVP_S02_1_EventStoreHashChainAndImmutability(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S02_1",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_1_EventStoreHashChainAndImmutability",
		"fake",
		"本機測試 PostgreSQL 16 獨立 schema + HTTP API",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	pool, srv := setupP1TestServer(t)
	principal := identity.Principal{
		UserID:      "u-builder-1",
		Email:       "builder1@example.com",
		DisplayName: "Builder One",
		Roles:       []identity.Role{identity.RoleBuilder, identity.RoleSeller},
		BUIDs:       []string{"bu-alpha"},
		Via:         identity.ViaWeb,
	}

	// 1. Create DecisionNode
	status, hdr, body := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		principal,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"bu_id":                   "bu-alpha",
			"node_type":               "feature",
			"title":                   "Offline Sync Feature",
			"summary":                 "Initial feature draft",
			"owner_user_id":           "u-builder-1",
			"owner_role":              "builder",
			"active_paying_customers": 0,
		},
	)
	// AC-ASSERT: S1MVP_S02_1 建立節點回傳 201 且初始狀態為 Proposed、版本為 1
	if status != http.StatusCreated {
		t.Fatalf("create node status = %d, want 201, body=%s", status, string(body))
	}
	if hdr.Get("ETag") != `"1"` {
		t.Fatalf("create node ETag = %q, want %q", hdr.Get("ETag"), `"1"`)
	}
	var created map[string]any
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("unmarshal created node: %v", err)
	}
	nodeID, _ := created["node_id"].(string)
	if nodeID == "" || created["lifecycle_state"] != "Proposed" || created["aggregate_version"] != float64(1) {
		t.Fatalf("unexpected created node payload: %v", created)
	}

	// 2. Revise DecisionNode
	status, hdr, body = doJSONRequest(
		t,
		http.MethodPatch,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID,
		principal,
		map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"title":   "Offline Sync Feature v2",
			"summary": "Updated feature summary",
		},
	)
	// AC-ASSERT: S1MVP_S02_1 更新節點回傳 200 且版本遞增為 2
	if status != http.StatusOK {
		t.Fatalf("revise node status = %d, want 200, body=%s", status, string(body))
	}
	if hdr.Get("ETag") != `"2"` {
		t.Fatalf("revise node ETag = %q, want %q", hdr.Get("ETag"), `"2"`)
	}

	// 3. Verify 14-field events and gapless audit_chain_head
	status, _, evBody := doJSONRequest(
		t,
		http.MethodGet,
		srv.URL+"/api/v1/audit/events?bu_id=bu-alpha",
		principal,
		nil,
		nil,
	)
	if status != http.StatusOK {
		t.Fatalf("list events status = %d, want 200, body=%s", status, string(evBody))
	}
	var evResp struct {
		LastEventSeq int64            `json:"last_event_seq"`
		LastHash     string           `json:"last_hash"`
		Items        []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(evBody, &evResp); err != nil {
		t.Fatalf("unmarshal events response: %v", err)
	}
	// AC-ASSERT: S1MVP_S02_1 events 寫入完整 14 欄信封且 seq 連續串接 SHA-256 雜湊鏈
	if len(evResp.Items) != 2 || evResp.LastEventSeq != 2 {
		t.Fatalf("expected 2 events and last_event_seq=2, got len=%d seq=%d", len(evResp.Items), evResp.LastEventSeq)
	}
	if evResp.Items[0]["prev_hash"] != "sha256:genesis" {
		t.Fatalf("first event prev_hash = %v, want sha256:genesis", evResp.Items[0]["prev_hash"])
	}
	if evResp.Items[1]["prev_hash"] != evResp.Items[0]["hash"] {
		t.Fatalf("second event prev_hash = %v, want %v", evResp.Items[1]["prev_hash"], evResp.Items[0]["hash"])
	}
	requiredEnvelopeFields := []string{
		"event_id", "aggregate_type", "aggregate_id", "aggregate_version",
		"event_type", "schema_version", "occurred_at", "actor",
		"causation_id", "correlation_id", "pii_class", "prev_hash", "hash", "payload",
	}
	for idx, item := range evResp.Items {
		for _, field := range requiredEnvelopeFields {
			if _, ok := item[field]; !ok {
				t.Fatalf("event[%d] missing 14-field envelope key %q", idx, field)
			}
		}
		// AC-ASSERT: S1MVP_S02_1 信封 event_id 與 payload 內 event_id 完全一致
		payloadMap, ok := item["payload"].(map[string]any)
		if !ok {
			t.Fatalf("event[%d] payload is not an object: %T", idx, item["payload"])
		}
		if item["event_id"] != payloadMap["event_id"] {
			t.Fatalf("event[%d] envelope event_id=%v != payload.event_id=%v", idx, item["event_id"], payloadMap["event_id"])
		}
	}

	var headSeq int64
	var headHash string
	if err := pool.QueryRow(context.Background(), `SELECT last_event_seq, last_hash FROM audit_chain_head WHERE stream_id = 'global'`).Scan(&headSeq, &headHash); err != nil {
		t.Fatalf("query audit_chain_head: %v", err)
	}
	if headSeq != 2 || headHash != evResp.Items[1]["hash"] {
		t.Fatalf("audit_chain_head mismatch: seq=%d hash=%s", headSeq, headHash)
	}

	// 4. VerifyHashChain endpoint
	status, _, verifyBody := doJSONRequest(t, http.MethodGet, srv.URL+"/api/v1/audit/verify-chain", principal, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("verify-chain status = %d, want 200, body=%s", status, string(verifyBody))
	}
	var verifyResp struct {
		Valid        bool  `json:"valid"`
		TotalEvents  int64 `json:"total_events"`
		LastEventSeq int64 `json:"last_event_seq"`
	}
	if err := json.Unmarshal(verifyBody, &verifyResp); err != nil {
		t.Fatalf("unmarshal verify-chain: %v", err)
	}
	// AC-ASSERT: S1MVP_S02_1 VerifyHashChain 回傳 valid=true 且 total_events 與 last_event_seq 一致
	if !verifyResp.Valid || verifyResp.TotalEvents != 2 || verifyResp.LastEventSeq != 2 {
		t.Fatalf("verify-chain unexpected result: %+v", verifyResp)
	}

	// 5. Direct SQL UPDATE and DELETE on events MUST be rejected by PostgreSQL trigger
	_, updateErr := pool.Exec(context.Background(), `UPDATE events SET payload = '{"tampered":true}'::jsonb WHERE event_seq = 1`)
	// AC-ASSERT: S1MVP_S02_1 直接 SQL UPDATE events 被 PostgreSQL 不可變觸發器拒絕
	if updateErr == nil {
		t.Fatalf("expected SQL UPDATE on events to fail via immutability trigger, but it succeeded")
	}
	var updatePgErr *pgconn.PgError
	if !errors.As(updateErr, &updatePgErr) || updatePgErr.Code != "42501" || !strings.Contains(updatePgErr.Message, "append-only") {
		t.Fatalf("expected pgconn 42501 append-only error on UPDATE, got %T: %v", updateErr, updateErr)
	}

	_, deleteErr := pool.Exec(context.Background(), `DELETE FROM events WHERE event_seq = 1`)
	// AC-ASSERT: S1MVP_S02_1 直接 SQL DELETE events 被 PostgreSQL 不可變觸發器拒絕
	if deleteErr == nil {
		t.Fatalf("expected SQL DELETE on events to fail via immutability trigger, but it succeeded")
	}
	var deletePgErr *pgconn.PgError
	if !errors.As(deleteErr, &deletePgErr) || deletePgErr.Code != "42501" || !strings.Contains(deletePgErr.Message, "append-only") {
		t.Fatalf("expected pgconn 42501 append-only error on DELETE, got %T: %v", deleteErr, deleteErr)
	}
}

func TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S02_2",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency",
		"fake",
		"本機測試 PostgreSQL 16 + 併發 goroutine HTTP 請求",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	pool, srv := setupP1TestServer(t)
	principal := identity.Principal{
		UserID:      "u-builder-1",
		Email:       "builder1@example.com",
		DisplayName: "Builder One",
		Roles:       []identity.Role{identity.RoleBuilder},
		BUIDs:       []string{"bu-alpha"},
		Via:         identity.ViaWeb,
	}

	// 1. Create node (v1)
	status, _, body := doJSONRequest(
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
			"title":         "Concurrent Target",
			"summary":       "v1 summary",
			"owner_user_id": "u-builder-1",
			"owner_role":    "builder",
		},
	)
	if status != http.StatusCreated {
		t.Fatalf("create node status = %d, want 201, body=%s", status, string(body))
	}
	var created map[string]any
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("unmarshal created: %v", err)
	}
	nodeID, _ := created["node_id"].(string)

	// 2. Concurrent PATCH with stale If-Match: "1"
	type patchResult struct {
		status      int
		contentType string
		body        []byte
	}
	results := make([]patchResult, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			st, hdr, respBody := doJSONRequest(
				t,
				http.MethodPatch,
				srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID,
				principal,
				map[string]string{
					"If-Match":        `"1"`,
					"Idempotency-Key": uuid.NewString(),
				},
				map[string]any{
					"title":   fmt.Sprintf("Concurrent Update %d", idx),
					"summary": fmt.Sprintf("Updated by goroutine %d", idx),
				},
			)
			results[idx] = patchResult{
				status:      st,
				contentType: hdr.Get("Content-Type"),
				body:        respBody,
			}
		}(i)
	}
	close(start)
	wg.Wait()

	var okCount, conflictCount int
	var conflictRes patchResult
	for _, res := range results {
		switch res.status {
		case http.StatusOK:
			okCount++
		case http.StatusConflict:
			conflictCount++
			conflictRes = res
		}
	}
	// AC-ASSERT: S1MVP_S02_2 併發過期 If-Match 僅一筆成功且另一筆回傳 409 application/problem+json 含 current_version=2
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("expected 1x200 and 1x409, got ok=%d conflict=%d results=(%d:%s, %d:%s)",
			okCount, conflictCount, results[0].status, string(results[0].body), results[1].status, string(results[1].body))
	}
	if !strings.HasPrefix(conflictRes.contentType, "application/problem+json") {
		t.Fatalf("409 Content-Type = %q, want application/problem+json", conflictRes.contentType)
	}
	var problem map[string]any
	if err := json.Unmarshal(conflictRes.body, &problem); err != nil {
		t.Fatalf("unmarshal 409 problem: %v", err)
	}
	if problem["status"] != float64(409) || problem["current_version"] != float64(2) || problem["expected_version"] != float64(1) || problem["aggregate_id"] != nodeID {
		t.Fatalf("unexpected 409 problem payload: %v", problem)
	}

	// Verify gapless sequence (only 2 events: create=1, winner patch=2)
	var headSeq, eventCount int64
	if err := pool.QueryRow(context.Background(), `SELECT last_event_seq FROM audit_chain_head WHERE stream_id = 'global'`).Scan(&headSeq); err != nil {
		t.Fatalf("query headSeq: %v", err)
	}
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&eventCount); err != nil {
		t.Fatalf("query eventCount: %v", err)
	}
	// AC-ASSERT: S1MVP_S02_2 版本衝突回滾後 audit_chain_head.last_event_seq 零跳號且 events 筆數無多餘新增
	if headSeq != 2 || eventCount != 2 {
		t.Fatalf("expected gapless seq=2 and count=2, got seq=%d count=%d", headSeq, eventCount)
	}

	// 3. Idempotency-Key replay (same payload) vs conflict (different payload)
	idemKey := uuid.NewString()
	payloadA := map[string]any{
		"title":   "Idempotent Title A",
		"summary": "Idempotent Summary A",
	}
	st1, _, body1 := doJSONRequest(
		t,
		http.MethodPatch,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID,
		principal,
		map[string]string{
			"If-Match":        `"2"`,
			"Idempotency-Key": idemKey,
		},
		payloadA,
	)
	if st1 != http.StatusOK {
		t.Fatalf("first idempotent patch status = %d, want 200, body=%s", st1, string(body1))
	}

	st2, _, body2 := doJSONRequest(
		t,
		http.MethodPatch,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID,
		principal,
		map[string]string{
			"If-Match":        `"2"`,
			"Idempotency-Key": idemKey,
		},
		payloadA,
	)
	// AC-ASSERT: S1MVP_S02_2 同 Idempotency-Key 同荷載重送回放原 200 回應且不重複寫入事件
	if st2 != http.StatusOK || string(bytes.TrimSpace(body2)) != string(bytes.TrimSpace(body1)) {
		t.Fatalf("idempotent replay mismatch: st2=%d body2=%s vs body1=%s", st2, string(body2), string(body1))
	}

	st3, hdr3, body3 := doJSONRequest(
		t,
		http.MethodPatch,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID,
		principal,
		map[string]string{
			"If-Match":        `"2"`,
			"Idempotency-Key": idemKey,
		},
		map[string]any{
			"title":   "Different Title B",
			"summary": "Different Summary B",
		},
	)
	// AC-ASSERT: S1MVP_S02_2 同 Idempotency-Key 異荷載重送回傳 422 RFC 9457 錯誤
	if st3 != http.StatusUnprocessableEntity || !strings.HasPrefix(hdr3.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("expected 422 problem+json on different payload, got st=%d ct=%q body=%s", st3, hdr3.Get("Content-Type"), string(body3))
	}

	// Verify 422 conflict did NOT overwrite the stored idempotency record
	st4, _, body4 := doJSONRequest(
		t,
		http.MethodPatch,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID,
		principal,
		map[string]string{
			"If-Match":        `"2"`,
			"Idempotency-Key": idemKey,
		},
		payloadA,
	)
	if st4 != http.StatusOK || string(bytes.TrimSpace(body4)) != string(bytes.TrimSpace(body1)) {
		t.Fatalf("idempotency record overwritten after 422: st4=%d body4=%s vs body1=%s", st4, string(body4), string(body1))
	}

	if err := pool.QueryRow(context.Background(), `SELECT last_event_seq FROM audit_chain_head WHERE stream_id = 'global'`).Scan(&headSeq); err != nil {
		t.Fatalf("query headSeq after idempotency: %v", err)
	}
	if headSeq != 3 {
		t.Fatalf("expected headSeq=3 after idempotent replay/422, got %d", headSeq)
	}
}

func TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection(t *testing.T) {
	if err := testutil.RecordDataSource(
		"S1MVP_S02_3",
		"github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection",
		"fake",
		"本機測試 PostgreSQL 16 + HTTP API",
	); err != nil {
		t.Fatalf("record data source: %v", err)
	}

	pool, srv := setupP1TestServer(t)
	principal := identity.Principal{
		UserID:      "u-seller-builder-1",
		Email:       "sb1@example.com",
		DisplayName: "Seller Builder",
		Roles:       []identity.Role{identity.RoleSeller, identity.RoleBuilder},
		BUIDs:       []string{"bu-alpha"},
		Via:         identity.ViaWeb,
	}

	validCreateBody := map[string]any{
		"bu_id":         "bu-alpha",
		"node_type":     "feature",
		"title":         "Guard Test Feature",
		"summary":       "Feature summary",
		"owner_user_id": "u-seller-builder-1",
		"owner_role":    "seller",
	}

	// 1. Missing If-Match -> 400
	st, hdr, body := doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		principal,
		map[string]string{
			"Idempotency-Key": uuid.NewString(),
		},
		validCreateBody,
	)
	// AC-ASSERT: S1MVP_S02_3 缺少 If-Match 標頭回傳 400 RFC 9457
	if st != http.StatusBadRequest || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("missing If-Match: status=%d ct=%q body=%s", st, hdr.Get("Content-Type"), string(body))
	}

	// 2. Wildcard If-Match: "*" -> 400
	st, hdr, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		principal,
		map[string]string{
			"If-Match":        `"*"`,
			"Idempotency-Key": uuid.NewString(),
		},
		validCreateBody,
	)
	// AC-ASSERT: S1MVP_S02_3 傳入 If-Match "*" 萬用字元回傳 400 RFC 9457
	if st != http.StatusBadRequest || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("wildcard If-Match: status=%d ct=%q body=%s", st, hdr.Get("Content-Type"), string(body))
	}

	// 3. Invalid node_type -> 400 or 422
	st, hdr, body = doJSONRequest(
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
			"node_type":     "nonexistent_node_type",
			"title":         "Bad Node Type",
			"summary":       "Invalid type",
			"owner_user_id": "u-seller-builder-1",
			"owner_role":    "seller",
		},
	)
	// AC-ASSERT: S1MVP_S02_3 非法 node_type 回傳 400 或 422 RFC 9457
	if (st != http.StatusBadRequest && st != http.StatusUnprocessableEntity) || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("invalid node_type: status=%d ct=%q body=%s", st, hdr.Get("Content-Type"), string(body))
	}

	var countBefore int64
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&countBefore); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if countBefore != 0 {
		t.Fatalf("expected 0 events after invalid requests, got %d", countBefore)
	}

	// 4. Create -> Confirm (Active) -> Stale -> Dropped (terminal), then attempt resurrection
	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes",
		principal,
		map[string]string{
			"If-Match":        `"0"`,
			"Idempotency-Key": uuid.NewString(),
		},
		validCreateBody,
	)
	if st != http.StatusCreated {
		t.Fatalf("create node status=%d body=%s", st, string(body))
	}
	var created map[string]any
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("unmarshal created: %v", err)
	}
	nodeID, _ := created["node_id"].(string)

	// Confirm Proposed -> Active (v2)
	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/confirm",
		principal,
		map[string]string{
			"If-Match":        `"1"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"confirmed_by_role":      "seller",
			"risk_tier":              "low",
			"target_lifecycle_state": "Active",
			"confirmation_note":      "Seller confirmed low-risk feature",
		},
	)
	if st != http.StatusOK {
		t.Fatalf("confirm low-risk status=%d body=%s", st, string(body))
	}

	// Transition Active -> Stale (v3)
	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		principal,
		map[string]string{
			"If-Match":        `"2"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"from_lifecycle_state":   "Active",
			"target_lifecycle_state": "Stale",
			"actor_role":             "builder",
			"confirmation_note":      "Upstream spec changed",
		},
	)
	if st != http.StatusOK {
		t.Fatalf("transition to Stale status=%d body=%s", st, string(body))
	}

	// Transition Stale -> Dropped (v4)
	st, _, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		principal,
		map[string]string{
			"If-Match":        `"3"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"from_lifecycle_state":   "Stale",
			"target_lifecycle_state": "Dropped",
			"actor_role":             "builder",
			"confirmation_note":      "Feature dropped with 0 paying customers",
		},
	)
	if st != http.StatusOK {
		t.Fatalf("transition to Dropped status=%d body=%s", st, string(body))
	}

	var eventsBeforeResurrection int64
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&eventsBeforeResurrection); err != nil {
		t.Fatalf("count events before resurrection: %v", err)
	}
	if eventsBeforeResurrection != 4 {
		t.Fatalf("expected 4 events before resurrection attempt, got %d", eventsBeforeResurrection)
	}

	// Attempt to resurrect Dropped -> Active
	st, hdr, body = doJSONRequest(
		t,
		http.MethodPost,
		srv.URL+"/api/v1/business-units/bu-alpha/decision-nodes/"+nodeID+"/low-risk-transitions",
		principal,
		map[string]string{
			"If-Match":        `"4"`,
			"Idempotency-Key": uuid.NewString(),
		},
		map[string]any{
			"from_lifecycle_state":   "Stale",
			"target_lifecycle_state": "Active",
			"actor_role":             "seller",
			"confirmation_note":      "Attempt to resurrect dropped node",
		},
	)
	// AC-ASSERT: S1MVP_S02_3 嘗試復活終態 Dropped 節點回傳 422 且不新增任何 events 列
	if st != http.StatusUnprocessableEntity || !strings.HasPrefix(hdr.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("resurrection attempt: status=%d ct=%q body=%s", st, hdr.Get("Content-Type"), string(body))
	}
	var problem map[string]any
	if err := json.Unmarshal(body, &problem); err != nil {
		t.Fatalf("unmarshal resurrection problem response: %v (body=%s)", err, string(body))
	}
	// AC-ASSERT: S1MVP_S02_3 終態節點嘗試復活必抵達領域終態保護並回傳 TERMINAL_STATE_IMMUTABLE
	if problem["code"] != "TERMINAL_STATE_IMMUTABLE" {
		t.Fatalf("expected problem code TERMINAL_STATE_IMMUTABLE, got %v (body=%s)", problem["code"], string(body))
	}

	var eventsAfterResurrection int64
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM events`).Scan(&eventsAfterResurrection); err != nil {
		t.Fatalf("count events after resurrection: %v", err)
	}
	if eventsAfterResurrection != eventsBeforeResurrection {
		t.Fatalf("expected events count to remain %d, got %d", eventsBeforeResurrection, eventsAfterResurrection)
	}
}
