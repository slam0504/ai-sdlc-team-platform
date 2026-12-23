# 交接紀錄：stage1-mvp-p4-agent-mcp

- **一句話結論**：已完成 Stage 1 MVP P4「員工個人 AI Agent 設定與 `/goal` 交接包（`S1MVP_S05_1`、`S1MVP_S05_2`）、個人 Agent Streamable HTTP `/mcp` 6 大工具（`S1MVP_S06_1`、`S1MVP_S06_2`）以及完整可執行 `backend/cmd/server/main.go`（`go-ddd-core/bootstrap.App` 組合根）」實作；`go build ./cmd/server`、`bash scripts/verify-phase.sh`（`gofmt`、`go vet`、`go test -race ./...` 全數通過）exit 0，`ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2` exit 3（4/4 P4 案例通過，測試指令 exit 0），已推送至 `origin/feat/stage1-mvp-p4-agent-mcp`（HEAD：`2428d9f8e416beccc0c34aa860b0f32b7ab76e3f`，紅燈 SHA：`ab45453c6415b73fec81d85abc7cb91a1a0f17ed`）。

- **目前狀態**：待審查（R1）（分支：`feat/stage1-mvp-p4-agent-mcp`，最新 SHA：`2428d9f8e416beccc0c34aa860b0f32b7ab76e3f`）
- **基準起點**：`stage1-mvp-base-v5`（`374407caec19ab26be26feb25c7c745aeb429108`）
- **紅燈證據**：`red-p4.md`（紅燈 commit：`ab45453c6415b73fec81d85abc7cb91a1a0f17ed`）
- **部分驗收報告**：`acceptance-run-p4.md`

---

## 一、關鍵實作與安全設計摘要

1. **Domain 層（`backend/internal/domain/agent/`）**：
   - `profile.go` 定義 6 個法定 MCP 工具常數與 `ValidToolNames()`，實作 `ValidateProfile`（驗證 `user_id`、`agent_type`、`output_format`、不含控制字元與長度 `<= 256` 之 `workspace_path_template`、合法去重 `enabled_tools`、`custom_config` 最多 20 項且嚴禁含控制字元或 `pat_` 明文 token）與 `ParsePlanLink`（支援 `node-<id>`、`bu://<bu>/nodes/<id>`、`bu://<bu>/specs/<id>`，跨 BU 回傳 `PLAN_LINK_BU_MISMATCH`）。
2. **PostgreSQL & Handoff Renderer Adapters**：
   - `backend/internal/adapters/postgres/agent_store.go`：實作 `agentbridge.ProfileStore`（`Get` 查無資料回傳 `ErrNotFound`；`Upsert` 透過 `ON CONFLICT (user_id) DO UPDATE` 寫入 `agent_profiles`）。
   - `backend/internal/adapters/agentbridge/renderer.go`：實作 `agentbridge.HandoffRenderer`，支援 `claude_code`（`.mcp.json`）、`codex`（`config.toml`，`bearer_token_env_var = "SDLC_AGENT_PAT"`）、`gemini_cli`（`settings.json`）、`cursor`（`.cursor/mcp.json`）、`custom_mcp`（`mcp-client-config.json`），僅內嵌 `SDLC_AGENT_PAT` 環境變數佔位符（嚴禁 `pat_` 明文），依 `markdown`/`json` 輸出含節點標題、Summary、LifecycleState、`aggregate_version`、Why、Rules、Corner Cases、關聯 Edge 與 Gate 狀態之 `WorkBrief`。
3. **PAT Scopes 定義與權限邊界（`backend/internal/application/agentbridge/service.go`、`backend/internal/adapters/mcp/`）**：
   - **PAT-only `/mcp` 認證**：`adapters/mcp/handler.go` 僅接受單一 `Authorization: Bearer pat_...`；缺漏、格式錯誤或傳入人類 JWT 一律回傳 HTTP 401 `application/problem+json` + `WWW-Authenticate: Bearer`；撤銷 PAT 或停用 owner 立即回傳 401；`platform_admin`-owned PAT 回傳 HTTP 403。設定 `principal.Via = identity.ViaMCP`。
   - **PAT Scopes 矩陣（default-deny）**：
     - 唯讀工具（`promise.read`、`goal.get_snapshot`）必須精確包含 `"mcp:read"`。
     - 寫入工具（`spec.propose`、`goal.start`、`taskrun.submit_evidence`、`gate.request_approval`）必須精確包含 `"mcp:write"`。
     - 空 `scopes`（`[]`）對所有 MCP 工具一律拒絕。
     - `auditor`-owned PAT 對所有寫入工具一律拒絕（嚴格唯讀）。
   - **Owner Role 上限與反偽造**：
     - `spec.propose` 限 `seller`/`builder`/`bu_owner`；`goal.start` 限 `builder`；`taskrun.submit_evidence` 與 `gate.request_approval` 限 `builder`/`operations`。
     - 所有寫入工具之 `owner_user_id` 必須嚴格等於 `principal.OwnerUserID`；所有寫入先完成授權、Scope、Owner Role、BU/Group ACL、ETag 與 UUID 檢查後，才以 `mcp:<owner_user_id>:<token_id>` 進入 `IdempotencyStore` 交易。
     - 交易內事件統一標記 `Actor{Role: RoleAgent, Via: ViaMCP, OwnerUserID: principal.OwnerUserID}`。
   - **精確 BU / Visibility Group ACL**：不對 `Principal.BUIDs`／`Principal.Groups` 呼叫 `TrimSpace`，要求精確比對且有效群組（先取 `node.VisibilityGroup`，空則取 `bu.VisibilityGroup`；兩者皆空則 fail-closed 拒絕）精確存在於 `principal.Groups`。
4. **Gate 版本比對、有效期與 STALE 凍結實作**：
   - `GoalStart`：交易內先呼叫 `gates.LockTargetForDecision(txCtx, "decision_node", nodeID)`，驗證群組 ACL、`node.AggregateVersion == expectedVer`、`node.LifecycleState == StateActive`，並檢查 `gates.ListGatesForTarget` 存在 `GateID == Gate2 && State == active && TargetAggregateType == decision_node && TargetAggregateVersion == node.AggregateVersion && ExpiresAt.After(now)`；缺漏／過期／版本不符一律 fail-closed 拒絕（零寫入）。
   - `TaskRunSubmitEvidence`：反查 `task_run` 聚合 `GoalTaskRunStarted` 事件驗證 `bu_id`、`target_node_id` 與 `task_run` 版本，鎖定目標節點後驗證 `node.LifecycleState == StateActive`（`Stale`/非 `Active` 立即凍結拒絕！）並要求存在符合同 `node.AggregateVersion` 與有效期之 `GateTCA active`。
   - `GateRequestApproval`：僅允許 `target_gate == "Gate3"`（絕不核准 Gate），支援 `decision_node` 與 `task_run` 目標反查與版本核對，鎖定目標節點後驗證 `StateActive` 與符合同 `node.AggregateVersion` 與有效期之 `GateTCA active`，呼叫 `gateSvc.OpenGateTx` 開立 `Gate3 pending`（目標設為 `decision_node` 並於 `Bindings` 附上 `requested_target_type` 與 `taskrun_id`）。
   - *備註（Gate2 vs TCA 關卡分工）*：依 SDLC 流程與 `S1MVP_S06_2` 驗收契約，`GoalStart` 嚴格檢核 `Gate2` 版本與有效期，而獨立測試契約 `TCA` 則於 `TaskRunSubmitEvidence` 與 `GateRequestApproval` 嚴格檢核，使建立後尚未取得 `TCA` 之 `Active` 節點可依預期進入 `goal.start` 並於提交證據／送審 `Gate3` 階段因缺 `TCA` 而被 fail-closed 攔截。
5. **Bootstrap 組合根（`backend/cmd/server/main.go`）**：
   - 使用 `go-ddd-core/bootstrap.New` + `app.Use` + `app.Run` 串接 `pgxpool`、`migrations.ApplyAll`、`policy.LoadGateMatrix`、`directory.LoadMockDirectory`（含 `MOCK_EMAIL_ALIASES`）、`llm.BuildRegistry`、`/healthz`、`/readyz`、`/api/v1/health`、`AuthHandler`、`DecisionHandler`、`GateHandler`、`CollabHandler`、`AgentHandler` 與 `/mcp`。
   - `APP_ENV=production` 時嚴格要求 `DATABASE_URL`、`JWT_SECRET`（`>= 32 bytes`）、`COOKIE_SECRET`（`>= 32 bytes`）並強制停用 `DEV_MOCK_LOGIN`。

---

## 二、變更檔案清單

- `backend/internal/domain/agent/profile.go`、`backend/internal/domain/agent/profile_test.go`
- `backend/internal/adapters/postgres/agent_store.go`、`backend/internal/adapters/postgres/agent_store_test.go`
- `backend/internal/adapters/agentbridge/renderer.go`、`backend/internal/adapters/agentbridge/renderer_test.go`
- `backend/internal/application/agentbridge/service.go`、`backend/internal/application/agentbridge/service_test.go`
- `backend/internal/adapters/mcp/server.go`、`backend/internal/adapters/mcp/handler.go`、`backend/internal/adapters/mcp/handler_test.go`
- `backend/internal/adapters/httpapi/agent_handler.go`、`backend/internal/adapters/httpapi/p4_agent_mcp_test.go`、`backend/internal/adapters/httpapi/p4_agent_mcp_regression_test.go`
- `backend/cmd/server/main.go`、`backend/cmd/server/main_test.go`
- `docs/acceptance/stage1-mvp.tests.md`（僅追加 `S1MVP_S05_1`、`S1MVP_S05_2`、`S1MVP_S06_1`、`S1MVP_S06_2` 共 4 列）

---

## 三、實測與檢核結果

- **禁止修改檔案檢查**：`git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go backend/internal/ports backend/internal/adapters/authz backend/internal/adapters/httpapi/auth_handler.go backend/internal/adapters/httpapi/decision_handler.go backend/internal/adapters/httpapi/gate_handler.go backend/internal/adapters/httpapi/collab_handler.go backend/migrations` → exit 0。
- **紅燈測試檔未變更檢查**：`git diff --quiet ab45453c6415b73fec81d85abc7cb91a1a0f17ed -- backend/internal/adapters/httpapi/p4_agent_mcp_test.go` → exit 0。
- **Clean Architecture 依賴檢查**：`grep -rn "golang-jwt\|internal/adapters\|modelcontextprotocol/go-sdk" backend/internal/application backend/internal/domain` → 無輸出（exit 1）。
- **二進位建置**：`cd backend && go build -o /tmp/sdlc-server ./cmd/server && rm -f /tmp/sdlc-server` → exit 0。
- **全套驗證**：`bash scripts/verify-phase.sh`（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...`）→ exit 0（含 `cmd/server`、`domain/agent`、`application/agentbridge`、`adapters/agentbridge`、`adapters/postgres`、`adapters/mcp`、`adapters/httpapi` 等全部套件通過）。
- **部分 BDD 驗收**：`ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2` → exit 3（4/4 P4 案例通過，測試指令 exit 0，紅燈證據綁定通過）。
- **Commit Trailer 檢查（基準 `374407c` 後全部 2 筆）**：
  - `ab45453c6415b73fec81d85abc7cb91a1a0f17ed`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `2428d9f8e416beccc0c34aa860b0f32b7ab76e3f`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`

---

## 四、未驗證項目與環境變數設定

- **未驗證項目**：
  - `S1MVP_S07_1`（Playwright 瀏覽器 E2E）與 `S1MVP_S07_2`（Docker Compose 容器編排啟動與 Nginx 反向代理驗證）屬於 **P5** 範圍，本階段未實作或執行。
- **環境變數設定（無任何實值機密）**：
  - `APP_ENV`（`development` / `production`）、`HTTP_ADDR` 或 `PORT`、`DATABASE_URL`、`JWT_SECRET`（production 必填 `>= 32` bytes）、`COOKIE_SECRET`（production 必填 `>= 32` bytes）、`JWT_ISSUER`、`DEV_MOCK_LOGIN`（production 強制停用）、`COOKIE_SECURE`
  - `OIDC_ISSUER_URL`、`OIDC_CLIENT_ID`、`OIDC_CLIENT_SECRET`、`OIDC_REDIRECT_URL`
  - `GATE_MATRIX_PATH`、`SEED_DIRECTORY_PATH`、`MOCK_EMAIL_ALIASES`、`MCP_ENDPOINT`
  - `LLM_PROVIDER`、`LLM_BASE_URL`、`LLM_API_KEY`、`LLM_MODEL`、`LLM_TIMEOUT_SECONDS`
  - 本機 Agent MCP 認證環境變數佔位符：`SDLC_AGENT_PAT`（僅供產出設定檔範本參照，後端不存放或回顯明文 Token）
