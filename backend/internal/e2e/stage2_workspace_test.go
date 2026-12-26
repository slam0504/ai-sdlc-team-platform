package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/slam0504/ai-sdlc-team-platform/backend/internal/testutil"
)

var (
	s2BinOnce sync.Once
	s2BinPath string
	s2BinErr  error
)

func buildStage2ServerBinary(t *testing.T) string {
	t.Helper()
	s2BinOnce.Do(func() {
		binPath := filepath.Join(os.TempDir(), fmt.Sprintf("sdlc-stage2-e2e-%d", os.Getpid()))
		cmd := exec.Command("go", "build", "-o", binPath, "./cmd/server")
		cmd.Dir = filepath.Join(repoRootDir(t), "backend")
		if out, err := cmd.CombinedOutput(); err != nil {
			s2BinErr = fmt.Errorf("go build ./cmd/server failed: %v\n%s", err, string(out))
			return
		}
		s2BinPath = binPath
	})
	if s2BinErr != nil {
		t.Fatalf("%v", s2BinErr)
	}
	return s2BinPath
}

type s2Env struct {
	pool    *pgxpool.Pool
	baseURL string
	client  *http.Client
}

func startStage2Server(t *testing.T) *s2Env {
	t.Helper()
	bin, pool, port, root := buildStage2ServerBinary(t), testutil.NewTestDB(t), allocateFreePort(t), repoRootDir(t)
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, bin)
	cmd.Dir = root
	var logs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	cmd.Env = append(os.Environ(),
		"APP_ENV=development", "DEV_MOCK_LOGIN=true", "LLM_PROVIDER=mock", "PLAN_AI_PROVIDER=mock",
		fmt.Sprintf("HTTP_ADDR=127.0.0.1:%d", port), "DATABASE_URL="+pool.Config().ConnString(),
		"GATE_MATRIX_PATH="+filepath.Join(root, "policy", "gate-signoff-matrix.yaml"),
		"SEED_DIRECTORY_PATH="+filepath.Join(root, "seed", "mock_directory.yaml"),
	)
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start stage2 server: %v", err)
	}
	t.Cleanup(func() { cancel(); _ = cmd.Process.Kill(); _ = cmd.Wait() })

	baseURL, cli := fmt.Sprintf("http://127.0.0.1:%d", port), &http.Client{Timeout: 10 * time.Second}
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if resp, err := cli.Get(baseURL + "/healthz"); err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return &s2Env{pool: pool, baseURL: baseURL, client: cli}
			}
		}
	}
	t.Fatalf("stage2 server did not become healthy at %s/healthz\nlogs:\n%s", baseURL, logs.String())
	return nil
}

func recordS2Source(t *testing.T, caseID, testName, detail string) {
	t.Helper()
	if err := testutil.RecordDataSource(caseID, "github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::"+testName, "fake", detail); err != nil {
		t.Fatalf("record data source %s: %v", caseID, err)
	}
}

func (e *s2Env) doJSON(t *testing.T, method, path, bearer string, headers map[string]string, body any) (int, http.Header, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal %s %s: %v", method, path, err)
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.baseURL+path, rdr)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, path, err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := e.client.Do(req)
	if err != nil {
		t.Fatalf("do %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, b
}

func (e *s2Env) devLogin(t *testing.T, email string) string {
	t.Helper()
	st, _, b := e.doJSON(t, http.MethodPost, "/api/v1/auth/dev-login", "", nil, map[string]string{"email": email})
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if st != http.StatusOK || json.Unmarshal(b, &out) != nil || out.AccessToken == "" {
		t.Fatalf("dev-login %s failed: status=%d body=%s", email, st, string(b))
	}
	return out.AccessToken
}

func writeHeaders(ver int, idemKey string) map[string]string {
	if idemKey == "" {
		idemKey = uuid.NewString()
	}
	return map[string]string{"If-Match": fmt.Sprintf(`"%d"`, ver), "Idempotency-Key": idemKey}
}

type s2PlanResp struct {
	PlanID           string   `json:"plan_id"`
	Status           string   `json:"status"`
	Layer            string   `json:"layer"`
	SourceGroups     []string `json:"source_groups"`
	SourceFeedbackID string   `json:"source_feedback_id"`
	Version          int      `json:"version"`
	Questions        []struct {
		ID       string                `json:"id"`
		Layer    string                `json:"layer"`
		Required bool                  `json:"required"`
		Status   string                `json:"status"`
		Options  []struct{ ID string } `json:"options"`
	} `json:"questions"`
	Answers    []json.RawMessage `json:"answers"`
	NodeDrafts []json.RawMessage `json:"node_drafts"`
}

func shaDigest(ch string) string { return "sha256:" + strings.Repeat(ch, 64) }

func defaultGateBindings() map[string]any {
	return map[string]any{
		"default_bindings": map[string]any{
			"promise_version_digest": shaDigest("1"), "impact_graph_digest": shaDigest("2"),
			"why_context_snapshot": shaDigest("3"), "spec_manifest": shaDigest("4"), "base_commit": "deadbeef",
		},
	}
}

func queryOne[T any](t *testing.T, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	return v
}

func (e *s2Env) createPlan(t *testing.T, jwt, buID string, payload map[string]any) s2PlanResp {
	t.Helper()
	st, _, b := e.doJSON(t, http.MethodPost, "/api/v1/business-units/"+buID+"/plans", jwt, writeHeaders(0, ""), payload)
	var out s2PlanResp
	if st != http.StatusCreated || json.Unmarshal(b, &out) != nil {
		t.Fatalf("create plan failed: status=%d body=%s", st, string(b))
	}
	return out
}

func (e *s2Env) findRequiredQuestion(t *testing.T, p s2PlanResp, layer string) (string, []string) {
	t.Helper()
	for _, q := range p.Questions {
		if q.Layer == layer && q.Required && q.Status == "pending" {
			opts := make([]string, 0, len(q.Options))
			for _, o := range q.Options {
				opts = append(opts, o.ID)
			}
			return q.ID, opts
		}
	}
	t.Fatalf("no pending required question for layer %q in plan %s", layer, p.PlanID)
	return "", nil
}

func (e *s2Env) answerAndDecode(t *testing.T, jwt, buID, planID string, ver int, payload map[string]any) s2PlanResp {
	t.Helper()
	st, _, b := e.doJSON(t, http.MethodPost, "/api/v1/business-units/"+buID+"/plans/"+planID+"/answers", jwt, writeHeaders(ver, ""), payload)
	var out s2PlanResp
	if st != http.StatusOK || json.Unmarshal(b, &out) != nil {
		t.Fatalf("answer question failed: status=%d body=%s", st, string(b))
	}
	return out
}

func (e *s2Env) advanceAllLayers(t *testing.T, jwt, role, buID string, p s2PlanResp) s2PlanResp {
	t.Helper()
	for _, layer := range []string{"business", "product", "technical"} {
		qID, opts := e.findRequiredQuestion(t, p, layer)
		p = e.answerAndDecode(t, jwt, buID, p.PlanID, p.Version, map[string]any{
			"question_id": qID, "selected_options": opts[:1], "answered_role": role,
		})
	}
	return p
}

func (e *s2Env) mustExec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

func (e *s2Env) decideGate(t *testing.T, jwt, buID, gateID string, ver int64, role, note string) (int, []byte) {
	t.Helper()
	st, _, b := e.doJSON(t, http.MethodPost, "/api/v1/business-units/"+buID+"/gates/"+gateID+"/decisions", jwt, writeHeaders(int(ver), ""), map[string]any{
		"decision": "approve", "approver_role": role, "mfa_verified": true, "note": note,
	})
	return st, b
}

func (e *s2Env) createNode(t *testing.T, jwt, buID, nodeType, title, summary, visGroup string, paying int) string {
	t.Helper()
	payload := map[string]any{
		"node_type": nodeType, "title": title, "summary": summary, "visibility_group": visGroup,
		"why_refs": []map[string]any{{"source_type": "doc", "snapshot_cas_digest": shaDigest("a"), "summary": "seed"}},
	}
	if paying > 0 {
		payload["active_paying_customers"] = paying
	}
	st, _, b := e.doJSON(t, http.MethodPost, "/api/v1/business-units/"+buID+"/decision-nodes", jwt, writeHeaders(0, ""), payload)
	var created struct {
		NodeID string `json:"node_id"`
	}
	if st != http.StatusCreated || json.Unmarshal(b, &created) != nil {
		t.Fatalf("create node %s failed: status=%d body=%s", title, st, string(b))
	}
	return created.NodeID
}

func (e *s2Env) runWithFailTrigger(t *testing.T, table, event string, fn func()) {
	t.Helper()
	e.mustExec(t, fmt.Sprintf(`CREATE OR REPLACE FUNCTION fail_s2_trg() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'simulated fail'; END; $$;
		CREATE TRIGGER trg_s2_fail BEFORE %s ON %s FOR EACH ROW EXECUTE FUNCTION fail_s2_trg();`, event, table))
	fn()
	e.mustExec(t, fmt.Sprintf(`DROP TRIGGER IF EXISTS trg_s2_fail ON %s; DROP FUNCTION IF EXISTS fail_s2_trg();`, table))
}

// @bdd-scenario S2_S01_1
func TestS2_S01_1_WorkspaceMapPlansToAnswerAndQuickChat(t *testing.T) {
	recordS2Source(t, "S2_S01_1", "TestS2_S01_1_WorkspaceMapPlansToAnswerAndQuickChat", "本機測試 PostgreSQL 16 + HTTP API + mock AI provider")
	env := startStage2Server(t)
	sellerJWT, builderJWT, betaJWT := env.devLogin(t, "eason.seller@example.com"), env.devLogin(t, "dev.builder@example.com"), env.devLogin(t, "beta.builder@example.com")
	env.createNode(t, sellerJWT, "bu-alpha", "goal", "ALPHA-WS-GOAL", "Alpha goal summary", "grp-alpha-core", 0)
	env.createNode(t, betaJWT, "bu-beta", "goal", "BETA-SECRET-NODE", "Beta secret summary", "grp-beta-core", 0)
	planResp := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{"title": "Alpha Q1 Launch Plan", "goal": "Align enterprise SLA"})
	salesNodeID := env.createNode(t, sellerJWT, "bu-alpha", "promise", "SALES-ONLY-PROMISE", "Sales restricted SLA", "grp-sales", 0)
	stGate, _, bodyGate := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/gates", sellerJWT, writeHeaders(0, ""), map[string]any{
		"gate_id": "promise_change", "target_aggregate_type": "decision_node", "target_aggregate_id": salesNodeID, "target_aggregate_version": 1,
		"bindings": map[string]any{"promise_version_digest": shaDigest("1"), "impact_graph_digest": shaDigest("2"), "why_context_snapshot": shaDigest("3")},
	})
	var salesGate struct {
		GateDecisionID string `json:"gate_decision_id"`
	}
	if stGate != http.StatusCreated || json.Unmarshal(bodyGate, &salesGate) != nil {
		t.Fatalf("open sales restricted gate failed: status=%d body=%s", stGate, string(bodyGate))
	}
	var ov, bov struct {
		BUID   string `json:"bu_id"`
		Blocks struct {
			Seller struct {
				NodeCount    int `json:"node_count"`
				PendingGates int `json:"pending_gates"`
			} `json:"seller"`
			Operations struct {
				OpenFeedbackCount int `json:"open_feedback_count"`
			} `json:"operations"`
		} `json:"blocks"`
		Map struct {
			Nodes []json.RawMessage `json:"nodes"`
		} `json:"map"`
		PlansSummary struct {
			Total            int `json:"total"`
			PendingQuestions int `json:"pending_questions"`
			PendingGates     int `json:"pending_gates"`
		} `json:"plans_summary"`
		ToAnswer struct {
			PendingQuestions []json.RawMessage `json:"pending_questions"`
			PendingGates     []json.RawMessage `json:"pending_gates"`
		} `json:"to_answer"`
	}
	st, _, body := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/workspace/overview", sellerJWT, nil, nil)
	// AC-ASSERT: S2_S01_1 Workspace Overview 回傳授權 BU 的 seller/builder/operations 統計、Map/List 節點、Plans 進度與 To Answer 待辦，且不洩漏跨 BU 資料
	if st != http.StatusOK || strings.Contains(string(body), "BETA-SECRET-NODE") || json.Unmarshal(body, &ov) != nil ||
		ov.BUID != "bu-alpha" || ov.Blocks.Seller.NodeCount < 1 || ov.Blocks.Operations.OpenFeedbackCount < 1 ||
		len(ov.Map.Nodes) < 1 || ov.PlansSummary.Total < 1 || len(ov.ToAnswer.PendingQuestions) < 1 ||
		ov.PlansSummary.PendingGates != 1 || ov.Blocks.Seller.PendingGates != 1 || len(ov.ToAnswer.PendingGates) != 1 {
		t.Fatalf("incomplete seller overview for plan %s: status=%d ov=%+v", planResp.PlanID, st, ov)
	}
	stBGate, _, bodyBGate := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/gates/inline", builderJWT, nil, nil)
	stBOv, _, bodyBOv := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/workspace/overview", builderJWT, nil, nil)
	// AC-ASSERT: S2_S01_1 同 BU 不同 Group 使用者在 /gates/inline 與 /workspace/overview 不得看到受限節點 Gate 或其統計計數
	if stBGate != http.StatusOK || strings.Contains(string(bodyBGate), salesGate.GateDecisionID) ||
		stBOv != http.StatusOK || json.Unmarshal(bodyBOv, &bov) != nil ||
		strings.Contains(string(bodyBOv), salesGate.GateDecisionID) || strings.Contains(string(bodyBOv), salesNodeID) ||
		bov.PlansSummary.PendingGates != 0 || bov.Blocks.Seller.PendingGates != 0 || len(bov.ToAnswer.PendingGates) != 0 {
		t.Fatalf("group gate isolation failed: gates=%d (%s) ov=%d (%+v)", stBGate, string(bodyBGate), stBOv, bov)
	}
	stAsk, _, bodyAsk := env.doJSON(t, http.MethodPost, "/api/v1/collab/ask", sellerJWT, nil, map[string]any{
		"question": "Summarize Alpha workspace status", "bu_ids": []string{"bu-alpha"},
	})
	// AC-ASSERT: S2_S01_1 Quick Chat 僅引用授權 BU 脈絡且不洩漏未授權 BU 資料
	if stAsk != http.StatusOK || strings.Contains(string(bodyAsk), "BETA-SECRET-NODE") {
		t.Fatalf("POST /api/v1/collab/ask status=%d body=%s", stAsk, string(bodyAsk))
	}
}

// @bdd-scenario S2_S02_1
func TestS2_S02_1_PlanThreeTierInterviewAndImpactPreview(t *testing.T) {
	recordS2Source(t, "S2_S02_1", "TestS2_S02_1_PlanThreeTierInterviewAndImpactPreview", "本機測試 PostgreSQL 16 + HTTP API + mock PlanAI")

	env := startStage2Server(t)
	sellerJWT, opsJWT, builderJWT := env.devLogin(t, "eason.seller@example.com"), env.devLogin(t, "ops.release@example.com"), env.devLogin(t, "dev.builder@example.com")
	// AC-ASSERT: S2_S02_1 POST /plans 拒絕非零 If-Match 回 409 且不建立 Plan
	stBadVer, _, bBadVer := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans", sellerJWT, writeHeaders(99, ""), map[string]any{"title": "Reject Non-Zero If-Match"})
	if stBadVer != http.StatusConflict || queryOne[int](t, env.pool, `SELECT count(*) FROM plans WHERE bu_id = 'bu-alpha'`) != 0 {
		t.Fatalf("CreatePlan If-Match 99 must return 409 with 0 plans: status=%d body=%s", stBadVer, string(bBadVer))
	}
	unchangedID := env.createNode(t, sellerJWT, "bu-alpha", "goal", "Existing Unchanged Goal", "Unchanged summary", "grp-alpha-core", 0)
	staleID := env.createNode(t, sellerJWT, "bu-alpha", "goal", "Existing Stale Goal", "Original summary", "grp-alpha-core", 0)
	p := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{"title": "Three-Tier Enterprise Plan", "goal": "Clarify all 3 layers"})
	if p.Layer != "business" || p.Status != "clarifying" {
		t.Fatalf("initial plan layer=%s status=%s", p.Layer, p.Status)
	}
	bizQ, bizOpts := env.findRequiredQuestion(t, p, "business")
	p = env.answerAndDecode(t, sellerJWT, "bu-alpha", p.PlanID, p.Version, map[string]any{
		"question_id": bizQ, "selected_options": bizOpts[:2], "other_text": "Custom enterprise SLA", "answered_role": "seller",
	})
	prodQ, prodOpts := env.findRequiredQuestion(t, p, "product")
	ansBody := map[string]any{"question_id": prodQ, "selected_options": prodOpts[:1], "answered_role": "operations"}
	stZero, _, bZero := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/answers", opsJWT, writeHeaders(0, ""), ansBody)
	stStale, _, bStale := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/answers", opsJWT, writeHeaders(p.Version-1, ""), ansBody)
	verAfterConflict := queryOne[int](t, env.pool, `SELECT version FROM plans WHERE plan_id = $1`, p.PlanID)
	// AC-ASSERT: S2_S02_1 answers 嚴格拒絕 If-Match "0" 與過期版本回 409 且不修改 Plan
	if stZero != http.StatusConflict || stStale != http.StatusConflict || verAfterConflict != p.Version {
		t.Fatalf("version conflict guard failed: zero=%d (%s) stale=%d (%s) ver=%d want=%d", stZero, string(bZero), stStale, string(bStale), verAfterConflict, p.Version)
	}
	p = env.answerAndDecode(t, opsJWT, "bu-alpha", p.PlanID, p.Version, map[string]any{
		"question_id": prodQ, "selected_options": prodOpts[:1], "other_text": "Ops playbook updated", "answered_role": "operations",
	})
	techQ, techOpts := env.findRequiredQuestion(t, p, "technical")
	p = env.answerAndDecode(t, builderJWT, "bu-alpha", p.PlanID, p.Version, map[string]any{
		"question_id": techQ, "selected_options": techOpts[:2], "answered_role": "builder",
	})
	// AC-ASSERT: S2_S02_1 三層訪談支援多選、Other 與跨角色接力，完成後推進為 ready 並產出結構化 NodeDraft
	if p.Status != "ready" || len(p.NodeDrafts) < 3 || len(p.Answers) < 3 {
		t.Fatalf("expected ready plan with >=3 drafts/answers: status=%s drafts=%d answers=%d", p.Status, len(p.NodeDrafts), len(p.Answers))
	}

	env.mustExec(t, `INSERT INTO plan_node_drafts (draft_id, plan_id, title, node_type, summary, why_context, operation, target_node_id, target_version, active_paying_customers, impact_edges, sort_order) VALUES
		($1, $2, 'Existing Unchanged Goal', 'goal', 'Unchanged summary', 'same', 'upsert', $3, 1, 0, '[]'::jsonb, 100),
		($4, $2, 'Existing Stale Goal', 'goal', 'Modified summary', 'changed', 'upsert', $5, 1, 0, '[]'::jsonb, 101)`,
		p.PlanID+"-unchanged", p.PlanID, unchangedID, p.PlanID+"-stale", staleID)

	stPrev, _, bodyPrev := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/impact-preview", sellerJWT, nil, nil)
	var prev struct {
		Nodes []struct {
			NodeID         string `json:"node_id"`
			Classification string `json:"classification"`
		} `json:"nodes"`
		Edges []struct {
			SourceNodeID string `json:"source_node_id"`
			TargetNodeID string `json:"target_node_id"`
			EdgeType     string `json:"edge_type"`
		} `json:"edges"`
		Summary struct{ New, Stale, Unchanged int } `json:"summary"`
	}
	if stPrev != http.StatusOK || json.Unmarshal(bodyPrev, &prev) != nil {
		t.Fatalf("GET impact-preview status=%d body=%s", stPrev, string(bodyPrev))
	}
	nodeClass := make(map[string]string, len(prev.Nodes))
	newCount := 0
	for _, n := range prev.Nodes {
		nodeClass[n.NodeID] = n.Classification
		if n.Classification == "New" && n.NodeID != "" {
			newCount++
		}
	}
	// AC-ASSERT: S2_S02_1 GET .../impact-preview 明確回傳 nodes 的 ID 與 New/Stale/Unchanged 分類及有效 edges 端點對應
	if prev.Summary.New < 1 || prev.Summary.Stale < 1 || prev.Summary.Unchanged < 1 || len(prev.Edges) < 1 ||
		nodeClass[unchangedID] != "Unchanged" || nodeClass[staleID] != "Stale" || newCount < 1 {
		t.Fatalf("impact-preview node classification mismatch: summary=%+v classes=%v body=%s", prev.Summary, nodeClass, string(bodyPrev))
	}
	for _, e := range prev.Edges {
		if e.SourceNodeID == "" || e.TargetNodeID == "" || e.EdgeType == "" || nodeClass[e.SourceNodeID] == "" || nodeClass[e.TargetNodeID] == "" {
			t.Fatalf("impact-preview edge endpoint missing from nodes: edge=%+v nodes=%v", e, nodeClass)
		}
	}
}

// @bdd-scenario S2_S02_2
func TestS2_S02_2_GroupACLReadIsolation(t *testing.T) {
	recordS2Source(t, "S2_S02_2", "TestS2_S02_2_GroupACLReadIsolation", "本機測試 PostgreSQL 16 + 多群組使用者 JWT")
	env := startStage2Server(t)
	sellerJWT, builderJWT := env.devLogin(t, "eason.seller@example.com"), env.devLogin(t, "dev.builder@example.com")
	p := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{"title": "Sales Confidential Plan", "goal": "Restricted to grp-sales", "visibility_group": "grp-sales"})
	stGet, _, bodyGet := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID, builderJWT, nil, nil)
	stPrev, _, bodyPrev := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/impact-preview", builderJWT, nil, nil)
	stList, _, bodyList := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/plans", builderJWT, nil, nil)
	// AC-ASSERT: S2_S02_2 非授權 Group 使用者讀取 Plan 與 impact-preview 回傳 403 且清單不洩漏該 Plan
	if stGet != http.StatusForbidden || stPrev != http.StatusForbidden || stList != http.StatusOK || strings.Contains(string(bodyList), p.PlanID) {
		t.Fatalf("Group ACL read isolation failed: get=%d (%s) prev=%d (%s) list=%d", stGet, string(bodyGet), stPrev, string(bodyPrev), stList)
	}
}

// @bdd-scenario S2_S02_3
func TestS2_S02_3_GroupCrossRoleHandoffACL(t *testing.T) {
	recordS2Source(t, "S2_S02_3", "TestS2_S02_3_GroupCrossRoleHandoffACL", "本機測試 PostgreSQL 16 + 多群組多角色 JWT")
	env := startStage2Server(t)
	sellerJWT, builderJWT := env.devLogin(t, "eason.seller@example.com"), env.devLogin(t, "dev.builder@example.com")
	shared := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{"title": "Shared Plan", "visibility_group": "grp-alpha-core"})
	qShared, optsShared := env.findRequiredQuestion(t, shared, "business")
	stOK, _, bodyOK := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+shared.PlanID+"/answers", builderJWT, writeHeaders(shared.Version, ""), map[string]any{
		"question_id": qShared, "selected_options": optsShared[:1], "answered_role": "builder",
	})

	restricted := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{"title": "Sales-Only Plan", "visibility_group": "grp-sales"})
	qRestr, optsRestr := env.findRequiredQuestion(t, restricted, "business")
	stDeny, _, bodyDeny := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+restricted.PlanID+"/answers", builderJWT, writeHeaders(restricted.Version, ""), map[string]any{
		"question_id": qRestr, "selected_options": optsRestr[:1], "answered_role": "builder",
	})
	// AC-ASSERT: S2_S02_3 同授權 Group 不同角色可接力作答回傳 200，缺 Group 權限之角色提交答案回傳 403
	if stOK != http.StatusOK || stDeny != http.StatusForbidden {
		t.Fatalf("handoff ACL failed: shared=%d (%s) restricted=%d (%s)", stOK, string(bodyOK), stDeny, string(bodyDeny))
	}
}

// @bdd-scenario S2_S02_4
func TestS2_S02_4_RevokedPermissionBlocksIdempotencyReplay(t *testing.T) {
	recordS2Source(t, "S2_S02_4", "TestS2_S02_4_RevokedPermissionBlocksIdempotencyReplay", "本機測試 PostgreSQL 16 + HTTP API + 撤權變更")
	env := startStage2Server(t)
	sellerJWT := env.devLogin(t, "eason.seller@example.com")
	p := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{"title": "Revocation Guard", "visibility_group": "grp-sales"})
	qID, opts := env.findRequiredQuestion(t, p, "business")
	ansKey := uuid.NewString()
	ansPayload := map[string]any{"question_id": qID, "selected_options": opts[:1], "answered_role": "seller"}
	if st, _, b := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/answers", sellerJWT, writeHeaders(p.Version, ansKey), ansPayload); st != http.StatusOK {
		t.Fatalf("initial answer status=%d body=%s", st, string(b))
	}
	// Create Plan with omitted visibility_group/source_groups that auto-accumulates grp-sales from retrieval, plus StartPlanFromFeedback.
	env.createNode(t, sellerJWT, "bu-alpha", "goal", "AUTOACCUM-SALES-CTX", "AUTOACCUM-SALES-CTX details", "grp-sales", 0)
	autoKey := uuid.NewString()
	stAuto, _, bAuto := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans", sellerJWT, writeHeaders(0, autoKey), map[string]any{"title": "AUTOACCUM-SALES-CTX Plan", "goal": "AUTOACCUM-SALES-CTX"})
	var autoPlan s2PlanResp
	if stAuto != http.StatusCreated || json.Unmarshal(bAuto, &autoPlan) != nil || !slices.Contains(autoPlan.SourceGroups, "grp-sales") {
		t.Fatalf("expected auto-accumulated grp-sales in source_groups: status=%d groups=%v body=%s", stAuto, autoPlan.SourceGroups, string(bAuto))
	}
	fbKey := uuid.NewString()
	if st, _, b := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/ops/feedback/fb-bu-alpha-001/start-plan", sellerJWT, writeHeaders(0, fbKey), map[string]any{}); st != http.StatusCreated {
		t.Fatalf("initial start-plan status=%d body=%s", st, string(b))
	}
	// Revoke grp-sales: answers replay AND CreatePlan replay with DIFFERENT payload (title modified) must return 403 (NOT 409/422 IDEMPOTENCY_PAYLOAD_MISMATCH).
	env.mustExec(t, `UPDATE directory_users SET groups = '["grp-alpha-core"]'::jsonb WHERE user_id = 'usr-eason-seller'`)
	stAnsReplay, _, bAns := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/answers", sellerJWT, writeHeaders(p.Version, ansKey), ansPayload)
	stAutoDiff, _, bAutoDiff := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans", sellerJWT, writeHeaders(0, autoKey), map[string]any{"title": "AUTOACCUM-SALES-CTX Modified Title", "goal": "AUTOACCUM-SALES-CTX"})
	// Revoke default BU group grp-alpha-core: StartPlanFromFeedback replay must also return 403.
	env.mustExec(t, `UPDATE directory_users SET groups = '["grp-other"]'::jsonb WHERE user_id = 'usr-eason-seller'`)
	stFBReplay, _, bFB := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/ops/feedback/fb-bu-alpha-001/start-plan", sellerJWT, writeHeaders(0, fbKey), map[string]any{})
	// AC-ASSERT: S2_S02_4 撤除預設或自動累積來源群組後重送（含修改 payload），一律優先回傳 403 而非 IDEMPOTENCY_PAYLOAD_MISMATCH
	if stAnsReplay != http.StatusForbidden || stAutoDiff != http.StatusForbidden || stFBReplay != http.StatusForbidden {
		t.Fatalf("revoked replay failed: ans=%d (%s) autoDiff=%d (%s) fb=%d (%s)", stAnsReplay, string(bAns), stAutoDiff, string(bAutoDiff), stFBReplay, string(bFB))
	}
}

// @bdd-scenario S2_S02_5
func TestS2_S02_5_RestrictedGroupPublishForbidden(t *testing.T) {
	recordS2Source(t, "S2_S02_5", "TestS2_S02_5_RestrictedGroupPublishForbidden", "本機測試 PostgreSQL 16 + HTTP API")
	env := startStage2Server(t)
	sellerJWT := env.devLogin(t, "eason.seller@example.com")
	p := env.advanceAllLayers(t, sellerJWT, "seller", "bu-alpha", env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{"title": "Restricted Publish Test", "visibility_group": "grp-sales"}))

	stApply, _, bodyApply := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/apply", sellerJWT, writeHeaders(p.Version, ""), defaultGateBindings())
	var prob struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(bodyApply, &prob)
	nodeCount := queryOne[int](t, env.pool, `SELECT count(*) FROM decision_nodes_projection WHERE bu_id = 'bu-alpha'`)
	gateCount := queryOne[int](t, env.pool, `SELECT count(*) FROM gate_decisions_projection WHERE bu_id = 'bu-alpha'`)

	// AC-ASSERT: S2_S02_5 受限 Group Plan 套用回傳 403 RESTRICTED_GROUP_PUBLISH_FORBIDDEN 且不寫入任何 decision_nodes 或 Gate
	if stApply != http.StatusForbidden || prob.Code != "RESTRICTED_GROUP_PUBLISH_FORBIDDEN" || nodeCount != 0 || gateCount != 0 {
		t.Fatalf("restricted publish failed: status=%d code=%q nodes=%d gates=%d body=%s", stApply, prob.Code, nodeCount, gateCount, string(bodyApply))
	}
}

// @bdd-scenario S2_S03_1
func TestS2_S03_1_HighRiskGateMappingSoDAndAtomicApply(t *testing.T) {
	recordS2Source(t, "S2_S03_1", "TestS2_S03_1_HighRiskGateMappingSoDAndAtomicApply", "本機測試 PostgreSQL 16 + HTTP API + policy/gate-signoff-matrix.yaml")

	env := startStage2Server(t)
	sellerJWT, ownerJWT, builderJWT := env.devLogin(t, "eason.seller@example.com"), env.devLogin(t, "uria.buowner@example.com"), env.devLogin(t, "dev.builder@example.com")
	p := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{"title": "High-Risk Mapping Plan", "goal": "Deliver promise and spec"})
	p = env.advanceAllLayers(t, sellerJWT, "seller", "bu-alpha", p)
	// Add remaining 4 engineering node types (api, database, integration, build) alongside mock's spec/promise drafts.
	env.mustExec(t, `INSERT INTO plan_node_drafts (draft_id, plan_id, title, node_type, summary, why_context, operation, active_paying_customers, impact_edges, sort_order) VALUES
		($1, $5, 'Contract API', 'api', 'OpenAPI contract', 'eng', 'upsert', 0, '[]'::jsonb, 201),
		($2, $5, 'Schema Migration', 'database', 'Postgres schema', 'eng', 'upsert', 0, '[]'::jsonb, 202),
		($3, $5, 'Payment Webhook', 'integration', 'External adapter', 'eng', 'upsert', 0, '[]'::jsonb, 203),
		($4, $5, 'Release Pipeline', 'build', 'CI/CD build spec', 'eng', 'upsert', 0, '[]'::jsonb, 204)`,
		p.PlanID+"-api", p.PlanID+"-db", p.PlanID+"-int", p.PlanID+"-build", p.PlanID)

	stMissing, _, bodyMissing := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/apply", sellerJWT, writeHeaders(p.Version, ""), map[string]any{})
	// AC-ASSERT: S2_S03_1 缺必要 Gate bindings 時 Fail-Closed 拒絕套用
	if stMissing != http.StatusUnprocessableEntity && stMissing != http.StatusBadRequest {
		t.Fatalf("missing bindings status=%d body=%s", stMissing, string(bodyMissing))
	}

	validBindings := defaultGateBindings()

	env.mustExec(t, `CREATE OR REPLACE FUNCTION fail_second_gate_insert() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF (SELECT count(*) FROM gate_decisions_projection WHERE bu_id = NEW.bu_id) >= 1 THEN RAISE EXCEPTION 'simulated mid-tx failure'; END IF; RETURN NEW; END; $$;
		CREATE TRIGGER trg_fail_second_gate BEFORE INSERT ON gate_decisions_projection FOR EACH ROW EXECUTE FUNCTION fail_second_gate_insert();`)
	stFail, _, _ := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/apply", sellerJWT, writeHeaders(p.Version, ""), validBindings)
	env.mustExec(t, `DROP TRIGGER IF EXISTS trg_fail_second_gate ON gate_decisions_projection; DROP FUNCTION IF EXISTS fail_second_gate_insert();`)
	rbNodes := queryOne[int](t, env.pool, `SELECT count(*) FROM decision_nodes_projection WHERE bu_id = 'bu-alpha'`)
	rbGates := queryOne[int](t, env.pool, `SELECT count(*) FROM gate_decisions_projection WHERE bu_id = 'bu-alpha'`)
	statusAfterFail := queryOne[string](t, env.pool, `SELECT status FROM plans WHERE plan_id = $1`, p.PlanID)
	// AC-ASSERT: S2_S03_1 單一資料庫交易中途失敗全筆回滾（無部分節點或孤兒 Gate），Plan 維持 ready
	if stFail < 500 || rbNodes != 0 || rbGates != 0 || statusAfterFail != "ready" {
		t.Fatalf("atomic rollback failed: status=%d nodes=%d gates=%d plan_status=%s", stFail, rbNodes, rbGates, statusAfterFail)
	}

	stApply, _, bodyApply := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+p.PlanID+"/apply", sellerJWT, writeHeaders(p.Version, ""), validBindings)
	var applyOut struct {
		AppliedNodes []struct {
			Node struct {
				NodeID   string `json:"node_id"`
				NodeType string `json:"node_type"`
			} `json:"node"`
		} `json:"applied_nodes"`
		OpenedGates []struct {
			GateDecisionID    string         `json:"gate_decision_id"`
			GateID            string         `json:"gate_id"`
			TargetAggregateID string         `json:"target_aggregate_id"`
			AggregateVersion  int64          `json:"aggregate_version"`
			Bindings          map[string]any `json:"bindings"`
		} `json:"opened_gates"`
	}
	if stApply != http.StatusOK || json.Unmarshal(bodyApply, &applyOut) != nil {
		t.Fatalf("apply retry status=%d body=%s", stApply, string(bodyApply))
	}
	nodeTypeByID := make(map[string]string, len(applyOut.AppliedNodes))
	for _, an := range applyOut.AppliedNodes {
		nodeTypeByID[an.Node.NodeID] = an.Node.NodeType
	}
	var promiseGateID string
	var promiseGateVer int64
	gate1Types := make(map[string]bool)
	for _, g := range applyOut.OpenedGates {
		nt := nodeTypeByID[g.TargetAggregateID]
		if nt == "promise" && g.GateID == "promise_change" {
			promiseGateID, promiseGateVer = g.GateDecisionID, g.AggregateVersion
		}
		if g.GateID == "Gate1" && g.Bindings["spec_manifest"] != nil && g.Bindings["base_commit"] != nil && g.TargetAggregateID != "" {
			gate1Types[nt] = true
		}
	}
	// AC-ASSERT: S2_S03_1 promise 開 promise_change，全部五種工程型別（spec/api/database/integration/build）皆對應 Gate1 且帶 spec_manifest/base_commit 與實際目標 ID
	if promiseGateID == "" {
		t.Fatalf("expected promise_change gate for promise node, got: %s", string(bodyApply))
	}
	for _, engType := range []string{"spec", "api", "database", "integration", "build"} {
		if !gate1Types[engType] {
			t.Fatalf("missing Gate1 with spec_manifest/base_commit for engineering node_type %q: got=%v body=%s", engType, gate1Types, string(bodyApply))
		}
	}

	stInline, _, bodyInline := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/gates/inline", sellerJWT, nil, nil)
	if stInline != http.StatusOK || !strings.Contains(string(bodyInline), promiseGateID) {
		t.Fatalf("GET gates/inline status=%d body=%s", stInline, string(bodyInline))
	}
	stSelf, _ := env.decideGate(t, sellerJWT, "bu-alpha", promiseGateID, promiseGateVer, "seller", "self")
	stBuilder, _ := env.decideGate(t, builderJWT, "bu-alpha", promiseGateID, promiseGateVer, "builder", "wrong-role")
	stOwner, bodyOwner := env.decideGate(t, ownerJWT, "bu-alpha", promiseGateID, promiseGateVer, "bu_owner", "approved")
	// AC-ASSERT: S2_S03_1 SoD 禁作者自簽與 builder 越權簽核 promise_change，非作者 bu_owner 簽核通過轉 active
	if stSelf != http.StatusForbidden || stBuilder != http.StatusForbidden || stOwner != http.StatusOK || !strings.Contains(string(bodyOwner), `"state":"active"`) {
		t.Fatalf("SoD/role check failed: self=%d builder=%d owner=%d body=%s", stSelf, stBuilder, stOwner, string(bodyOwner))
	}

	payingNodeID := env.createNode(t, sellerJWT, "bu-alpha", "promise", "Paying SLA Promise", "25 paying accounts", "grp-alpha-core", 25)
	dropPlan := env.createPlan(t, sellerJWT, "bu-alpha", map[string]any{"title": "Sunset Legacy SLA", "goal": "Drop paying promise"})
	dropPlan = env.advanceAllLayers(t, sellerJWT, "seller", "bu-alpha", dropPlan)
	env.mustExec(t, `DELETE FROM plan_node_drafts WHERE plan_id = $1`, dropPlan.PlanID)
	env.mustExec(t, `INSERT INTO plan_node_drafts (draft_id, plan_id, title, node_type, summary, why_context, operation, target_node_id, target_version, active_paying_customers, impact_edges, sort_order) VALUES ($1, $2, 'Drop Paying SLA Promise', 'promise', 'Retire legacy SLA', 'sunset', 'drop', $3, 1, 25, '[]'::jsonb, 1)`, dropPlan.PlanID+"-drop", dropPlan.PlanID, payingNodeID)
	stDrop, _, bodyDrop := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans/"+dropPlan.PlanID+"/apply", sellerJWT, writeHeaders(dropPlan.Version, ""), map[string]any{
		"default_bindings": map[string]any{
			"promise_version_digest": shaDigest("5"), "affected_paying_customer_count": 25,
			"customer_migration_plan_digest": shaDigest("6"), "why_context_snapshot": shaDigest("7"),
		},
	})
	var dropOut struct {
		OpenedGates []struct {
			GateID         string   `json:"gate_id"`
			MinApprovers   int      `json:"min_approvers"`
			MandatoryRoles []string `json:"mandatory_roles"`
		} `json:"opened_gates"`
	}
	// AC-ASSERT: S2_S03_1 付費節點下架開立 drop_paying_customer 雙簽 Gate 且必含 seller
	if stDrop != http.StatusOK || json.Unmarshal(bodyDrop, &dropOut) != nil || len(dropOut.OpenedGates) != 1 ||
		dropOut.OpenedGates[0].GateID != "drop_paying_customer" || dropOut.OpenedGates[0].MinApprovers != 2 ||
		!slices.Contains(dropOut.OpenedGates[0].MandatoryRoles, "seller") {
		t.Fatalf("drop_paying_customer mapping failed: status=%d body=%s", stDrop, string(bodyDrop))
	}
}

// @bdd-scenario S2_S04_1
func TestS2_S04_1_OpsWeeklyReportOneClickPlanAndCrossBU403(t *testing.T) {
	recordS2Source(t, "S2_S04_1", "TestS2_S04_1_OpsWeeklyReportOneClickPlanAndCrossBU403", "本機測試 PostgreSQL 16 + SeedOperationsFeedback + HTTP API")
	env := startStage2Server(t)
	sellerJWT, auditorJWT := env.devLogin(t, "eason.seller@example.com"), env.devLogin(t, "audit.viewer@example.com")

	stRep, _, bodyRep := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-alpha/ops/feedback", sellerJWT, nil, nil)
	// AC-ASSERT: S2_S04_1 授權 BU 回傳開發模式種子週報與市場回饋列表
	if stRep != http.StatusOK || !strings.Contains(string(bodyRep), "fb-bu-alpha-001") {
		t.Fatalf("GET ops/feedback status=%d body=%s", stRep, string(bodyRep))
	}

	// Verify If-Match enforcement (missing -> 4xx, "99" -> 409) with zero Plan created.
	startPath := "/api/v1/business-units/bu-alpha/ops/feedback/fb-bu-alpha-001/start-plan"
	stNoIfMatch, _, bNoIfMatch := env.doJSON(t, http.MethodPost, startPath, sellerJWT, map[string]string{"Idempotency-Key": uuid.NewString()}, map[string]any{})
	stVer99, _, bVer99 := env.doJSON(t, http.MethodPost, startPath, sellerJWT, writeHeaders(99, ""), map[string]any{})
	// AC-ASSERT: S2_S04_1 start-plan 省略 If-Match 回傳 4xx 且 If-Match "99" 回傳 409，兩者皆不建立 Plan
	if stNoIfMatch < 400 || stNoIfMatch >= 500 || stVer99 != http.StatusConflict || queryOne[int](t, env.pool, `SELECT count(*) FROM plans WHERE bu_id = 'bu-alpha'`) != 0 {
		t.Fatalf("start-plan If-Match guard failed: missing=%d (%s) ver99=%d (%s)", stNoIfMatch, string(bNoIfMatch), stVer99, string(bVer99))
	}
	// Verify outer-tx rollback atomicity: feedback link failure & idempotency save failure both roll back inner Plan, and same-key retry/replay succeeds.
	fbKey, idemKey := uuid.NewString(), uuid.NewString()
	var stLinkFail, stIdemFail int
	env.runWithFailTrigger(t, "ops_feedback", "UPDATE", func() {
		stLinkFail, _, _ = env.doJSON(t, http.MethodPost, startPath, sellerJWT, writeHeaders(0, fbKey), map[string]any{})
	})
	if stLinkFail < 500 || queryOne[int](t, env.pool, `SELECT count(*) FROM plans WHERE bu_id = 'bu-alpha'`) != 0 {
		t.Fatalf("outer-tx rollback on feedback link fail leaked plan: status=%d", stLinkFail)
	}
	stStart, _, bodyStart := env.doJSON(t, http.MethodPost, startPath, sellerJWT, writeHeaders(0, fbKey), map[string]any{})
	var started s2PlanResp
	_ = json.Unmarshal(bodyStart, &started)
	stReplay, _, bodyReplay := env.doJSON(t, http.MethodPost, startPath, sellerJWT, writeHeaders(0, fbKey), map[string]any{})
	// AC-ASSERT: S2_S04_1 一鍵從回饋發起 Plan 外層失敗完整回滾無殘留，原 key 重試成功並帶入 source_feedback_id，同 key 重播正常通過
	if stStart != http.StatusCreated || started.SourceFeedbackID != "fb-bu-alpha-001" || stReplay != http.StatusCreated || !strings.Contains(string(bodyReplay), started.PlanID) {
		t.Fatalf("start-plan retry/replay status=%d/%d source_feedback_id=%q body=%s", stStart, stReplay, started.SourceFeedbackID, string(bodyReplay))
	}
	env.runWithFailTrigger(t, "idempotency_records", "INSERT", func() {
		stIdemFail, _, _ = env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans", sellerJWT, writeHeaders(0, idemKey), map[string]any{"title": "Idem Rollback Plan"})
	})
	if stIdemFail < 500 || queryOne[int](t, env.pool, `SELECT count(*) FROM plans WHERE bu_id = 'bu-alpha'`) != 1 {
		t.Fatalf("outer-tx rollback on idem save fail leaked plan: status=%d", stIdemFail)
	}
	if stRetry, _, bRetry := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/plans", sellerJWT, writeHeaders(0, idemKey), map[string]any{"title": "Idem Rollback Plan"}); stRetry != http.StatusCreated {
		t.Fatalf("same-key CreatePlan retry after idem rollback failed: status=%d body=%s", stRetry, string(bRetry))
	}

	stCrossGet, _, _ := env.doJSON(t, http.MethodGet, "/api/v1/business-units/bu-beta/ops/feedback", sellerJWT, nil, nil)
	stCrossPost, _, _ := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-beta/ops/feedback/fb-bu-beta-001/start-plan", sellerJWT, writeHeaders(0, ""), map[string]any{})
	stAudWrite, _, _ := env.doJSON(t, http.MethodPost, "/api/v1/business-units/bu-alpha/ops/feedback/fb-bu-alpha-002/start-plan", auditorJWT, writeHeaders(0, ""), map[string]any{})
	stAudAsk, _, _ := env.doJSON(t, http.MethodPost, "/api/v1/collab/ask", auditorJWT, nil, map[string]any{"question": "Audit check?", "bu_ids": []string{"bu-alpha"}})
	// AC-ASSERT: S2_S04_1 跨 BU 讀取/發起 Plan 回傳 403，auditor 寫入被拒且白名單維持僅 POST /api/v1/collab/ask
	if stCrossGet != http.StatusForbidden || stCrossPost != http.StatusForbidden || stAudWrite != http.StatusForbidden || stAudAsk != http.StatusOK {
		t.Fatalf("RBAC/BU boundary failed: crossGet=%d crossPost=%d audWrite=%d audAsk=%d", stCrossGet, stCrossPost, stAudWrite, stAudAsk)
	}
}
