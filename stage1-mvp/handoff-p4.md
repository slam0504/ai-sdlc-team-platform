# 交接紀錄：stage1-mvp-p4-agent-mcp

- **一句話結論**：已完成 Stage 1 MVP P4「員工個人 AI Agent 設定與 `/goal` 交接包（`S1MVP_S05_1`、`S1MVP_S05_2`）、個人 Agent Streamable HTTP `/mcp` 6 大工具（`S1MVP_S06_1`、`S1MVP_S06_2`）以及完整可執行 `backend/cmd/server/main.go`（`go-ddd-core/bootstrap.App` 組合根）」實作，並於 R2 修正完成 `review-p4-r1.md` 全部阻塞項目（B1、B2、B3、B4）與建議項目（S1、S2、S3）；`go build ./cmd/server`、`bash scripts/verify-phase.sh`（`gofmt`、`go vet`、`go test -race -count=1 ./...` 全數通過）exit 0，`ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2` exit 3（4/4 P4 案例通過，測試指令 exit 0），已推送至 `origin/feat/stage1-mvp-p4-agent-mcp`（HEAD：`776fb846d53b0f1baab171213389b61bce967ff4`，紅燈 SHA：`ab45453c6415b73fec81d85abc7cb91a1a0f17ed`）。

- **目前狀態**：待審查（R2）（分支：`feat/stage1-mvp-p4-agent-mcp`，最新 SHA：`776fb846d53b0f1baab171213389b61bce967ff4`）
- **基準起點**：`origin/feat/stage1-mvp`（`28d6e7c11f36b3b5a7e492d54a1d059e658bdd75`，已於 `4c27afb35a69e7d234ee22afc148111efe2f6c54` 同步整合分支規劃書對 `backend/cmd/server/` 之範圍授權與 base tag 修正；原始起點為 `stage1-mvp-base-v5` `374407caec19ab26be26feb25c7c745aeb429108`）
- **紅燈證據**：`red-p4.md`（紅燈 commit：`ab45453c6415b73fec81d85abc7cb91a1a0f17ed`）
- **部分驗收報告**：`acceptance-run-p4.md`

---

## 一、關鍵實作與安全設計摘要

1. **Domain 層（`backend/internal/domain/agent/`）**：
   - `profile.go` 定義 6 個法定 MCP 工具常數與 `ValidToolNames()`，實作 `ValidateProfile`（驗證 `user_id`、`agent_type`、`output_format`、不含控制字元與長度 `<= 256` 之 `workspace_path_template`、合法去重 `enabled_tools`、`custom_config` 最多 20 項且不含控制字元）與 `ParsePlanLink`（支援 `node-<id>`、`bu://<bu>/nodes/<id>`、`bu://<bu>/specs/<id>`，跨 BU 回傳 `PLAN_LINK_BU_MISMATCH`）。
   - **全欄位明文 PAT 阻擋（B2 修正）**：統一透過 `containsPlaintextPAT`（正則 `(?i)(?:^|[^a-z0-9])pat_[a-z0-9]`）檢查 `workspace_path_template` 及 `custom_config` 的每一個 key 與 value，攔截空格、冒號、`=`、`/`、引號、底線前綴及大小寫變化（如 `pat_abc`、`token=pat_TEST_ONLY`、`key:pat_123`、`Bearer pat_123`、`~/work/pat_secret`、`"pat_123"`、`my_pat_123`、`PAT_ABC123`），違反時一律回傳 `SECRET_IN_PROFILE`（HTTP 422 `application/problem+json`）且絕不於錯誤訊息回顯原始輸入；同時正常放行環境變數佔位符 `SDLC_AGENT_PAT`、`${SDLC_AGENT_PAT}` 及一般字詞 `compat_mode`、`~/workspace/{bu_id}`。
2. **PostgreSQL & Handoff Renderer Adapters**：
   - `backend/internal/adapters/postgres/agent_store.go`：實作 `agentbridge.ProfileStore`（`Get` 查無資料回傳 `ErrNotFound`；`Upsert` 透過 `ON CONFLICT (user_id) DO UPDATE` 寫入 `agent_profiles`）。
   - `backend/internal/adapters/agentbridge/renderer.go`：實作 `agentbridge.HandoffRenderer`，支援 `claude_code`（`.mcp.json`）、`codex`（`config.toml`，`bearer_token_env_var = "SDLC_AGENT_PAT"`）、`gemini_cli`（`settings.json`）、`cursor`（`.cursor/mcp.json`，以 `posixShellQuote` 對 `CommandTemplate` 內的工作目錄路徑進行安全 POSIX shell 引號跳脫，回應 S2）、`custom_mcp`（`mcp-client-config.json`），僅內嵌 `SDLC_AGENT_PAT` 環境變數佔位符（嚴禁 `pat_` 明文），依 `markdown`/`json` 輸出含節點標題、Summary、LifecycleState、`aggregate_version`、Why、Rules、Corner Cases、關聯 Edge 與 Gate 狀態之 `WorkBrief`。
3. **PAT Scopes 定義與權限邊界（`backend/internal/application/agentbridge/service.go`、`backend/internal/adapters/mcp/`）**：
   - **PAT-only `/mcp` 認證**：`adapters/mcp/handler.go` 僅接受單一 `Authorization: Bearer pat_...`；缺漏、格式錯誤或傳入人類 JWT 一律回傳 HTTP 401 `application/problem+json` + `WWW-Authenticate: Bearer`；撤銷 PAT 或停用 owner 立即回傳 401；`platform_admin`-owned PAT 回傳 HTTP 403。設定 `principal.Via = identity.ViaMCP`。
   - **PAT Scopes 矩陣（default-deny）**：
     - 唯讀工具（`promise.read`、`goal.get_snapshot`）必須精確包含 `"mcp:read"`。
     - 寫入工具（`spec.propose`、`goal.start`、`taskrun.submit_evidence`、`gate.request_approval`）必須精確包含 `"mcp:write"`。
     - 空 `scopes`（`[]`）對所有 MCP 工具一律拒絕。
     - `auditor`-owned PAT 對所有寫入工具一律拒絕（嚴格唯讀）。
   - **Owner Role 上限、冪等前 ACL 預檢與反偽造（B1 修正）**：
     - `spec.propose` 限 `seller`/`builder`/`bu_owner`；`goal.start` 限 `builder`；`taskrun.submit_evidence` 與 `gate.request_approval` 限 `builder`/`operations`。
     - 所有寫入工具之 `owner_user_id` 必須嚴格等於 `principal.OwnerUserID`；授權、Scope、Owner Role、ETag、UUID 與 **最新目標節點群組 ACL 預檢（`ensureNodeGroupPermitted`／`precheckTaskRunNodeGroupACL`）皆於呼叫 `ExecuteIdempotent` 之前完成**，確保使用者失去可見群組後重送相同 `idempotency_key` 與荷載時立即回傳 `CodeForbidden`（零快取洩漏、零事件新增），同時保留合法持有群組權限者之冪等回放語意，並於交易回呼內保留 `checkNodeGroupACL` 作為併發雙重防禦。
     - 交易內事件統一標記 `Actor{Role: RoleAgent, Via: ViaMCP, OwnerUserID: principal.OwnerUserID}`。
   - **精確 BU / Visibility Group ACL**：不對 `Principal.BUIDs`／`Principal.Groups` 呼叫 `TrimSpace`，要求精確比對且有效群組（先取 `node.VisibilityGroup`，空則取 `bu.VisibilityGroup`；兩者皆空則 fail-closed 拒絕）精確存在於 `principal.Groups`。
4. **Gate 版本比對、有效期、STALE 凍結與 Gate3 權威綁定（B3 修正）**：
   - `GoalStart`：預檢與交易內鎖定 `decision_node` 驗證群組 ACL、`node.AggregateVersion == expectedVer`、`node.LifecycleState == StateActive`，並檢查 `gates.ListGatesForTarget` 存在 `GateID == Gate2 && State == active && TargetAggregateType == decision_node && TargetAggregateVersion == node.AggregateVersion && ExpiresAt.After(now)`；缺漏／過期／版本不符一律 fail-closed 拒絕（回傳 `MISSING_ACTIVE_GATE2`，零寫入）。
   - `TaskRunSubmitEvidence`：預檢並於交易內反查 `task_run` 聚合 `GoalTaskRunStarted` 事件驗證 `bu_id`、`target_node_id` 與 `task_run` 版本，鎖定目標節點後驗證 `node.LifecycleState == StateActive`（`Stale`/非 `Active` 立即凍結拒絕並回傳 `NODE_STALE_OR_INACTIVE`）並要求存在符合同 `node.AggregateVersion` 與有效期之 `GateTCA active`（缺失回傳 `MISSING_ACTIVE_TCA`）。
   - `GateRequestApproval`：僅允許 `target_gate == "Gate3"`（非 `Gate3` 回傳 `ONLY_GATE3_ALLOWED`，絕不核准 Gate），支援 `decision_node` 與 `task_run` 目標反查與版本核對，鎖定目標節點後驗證 `StateActive` 與符合同 `node.AggregateVersion` 與有效期之 `GateTCA active`。**伺服器權威綁定驗證（B3）**：拒絕任何與驗證後目標不一致的 `bindings.requested_target_type`、`bindings.taskrun_id`（`decision_node` 目標亦禁止夾帶 `taskrun_id`）或 `bindings.target_node_id`（回傳 `BINDING_TARGET_MISMATCH`），驗證通過後強制由伺服器寫入／覆寫 `bindings["requested_target_type"]` 與 `bindings["taskrun_id"]`（`task_run` 目標時），再呼叫 `gateSvc.OpenGateTx` 開立 `Gate3 pending`。
5. **Bootstrap 組合根（`backend/cmd/server/main.go`）與環境白名單（S1 修正）**：
   - 使用 `go-ddd-core/bootstrap.New` + `app.Use` + `app.Run` 串接 `pgxpool`、`migrations.ApplyAll`、`policy.LoadGateMatrix`、`directory.LoadMockDirectory`（含 `MOCK_EMAIL_ALIASES`）、`llm.BuildRegistry`、`/healthz`、`/readyz`、`/api/v1/health`、`AuthHandler`、`DecisionHandler`、`GateHandler`、`CollabHandler`、`AgentHandler` 與 `/mcp`。
   - `LoadServerConfigFromEnv` 僅允許 `APP_ENV` 為 `"development"`（預設）、`"test"`、`"staging"`、`"production"`（大小寫正規化），任何未知值（如 `prod`、`prd`）一律 fail-fast 拒絕啟動；`"staging"` 與 `"production"` 強制停用 `DEV_MOCK_LOGIN`、停用不安全開發預設、啟用 `CookieSecure` 並要求正式 `JWT_SECRET` 與 `COOKIE_SECRET`（`>= 32 bytes`），`"production"` 另強制要求 `DATABASE_URL`。

---

## 二、R1 問題修正對照與實測結果

| 編號 | 修正摘要 | 回歸測試與驗證結果 |
|---|---|---|
| B1 | 4 個 MCP 寫入工具於 `ExecuteIdempotent` 前預檢最新節點群組 ACL（保留交易內雙重檢查與合法重送冪等語意） | `TestService_MCPWriteIdempotencyReplayDeniedOnGroupRemoval`（單元）＋ `TestP4_B1_MCPWriteIdempotencyReplayDeniedAfterGroupRevocation`（PG16 整合：移除 `grp-alpha-core` 後以原 PAT + 原 `idempotency_key` 重送全數 4 工具皆拒、零快取洩漏、零新增事件）通過 |
| B2 | `ValidateProfile` 統一以 `containsPlaintextPAT` 檢查 `workspace_path_template` 與 `custom_config` key/value，回傳 `SECRET_IN_PROFILE` 且不回顯原文 | `profile_test.go`（涵蓋 `=`, `:`, `Bearer `, `/`, `"`, `_`, 大寫與放行佔位符/`compat_mode`）＋ `TestP4_B2_AgentProfileRejectsPlaintextPATInAllFields`（API 422 + `application/problem+json` + PG16 `agent_profiles` 未被覆寫）通過 |
| B3 | `GateRequestApproval` 嚴格拒絕衝突的 `requested_target_type`/`taskrun_id`/`target_node_id` 並強制覆寫伺服器驗證後之目標綁定 | `TestP4_B3_Gate3RequestRejectsMismatchedBindingsAndSetsServerAuthoritativeFields`（偽造 `taskrun_id`、矛盾 `requested_target_type`、`decision_node` 夾帶 `taskrun_id` 皆回 `BINDING_TARGET_MISMATCH` 且零事件；合法送審於 DB `gate_decisions_projection.bindings` 寫入正確權威鍵）通過 |
| B4 | 依草案 4.3 merge `origin/feat/stage1-mvp`（`28d6e7c11f36b3b5a7e492d54a1d059e658bdd75`）同步 `docs/plan/stage1-mvp-plan.md` 對 `backend/cmd/server/` 之範圍授權 | 合併提交 `4c27afb35a69e7d234ee22afc148111efe2f6c54`，全部 P4 變更皆在最新規劃書允許範圍內 |
| S1 | `LoadServerConfigFromEnv` 限制 `APP_ENV` 白名單並於 `staging`/`production` 強制密鑰與停用 `DEV_MOCK_LOGIN` | `TestLoadServerConfigFromEnv_ProductionGuardrails`（驗證 `APP_ENV=prod/prd/local/dev` fail-fast、`APP_ENV=staging` 要求密鑰並強制停用 `DEV_MOCK_LOGIN`）通過 |
| S2 | `renderer.go` 新增 `posixShellQuote` 對 `cursor` `CommandTemplate` 工作目錄路徑進行 shell 引號跳脫 | `TestRenderer_CursorCommandQuotesSpacesAndSingleQuotes`（驗證含空白與單引號路徑 `~/my workspace/team's repo/{bu_id}` 跳脫輸出）通過 |
| S3 | 於回歸測試補齊明確拒絕原因與錯誤碼驗證（不動紅燈驗收檔 `p4_agent_mcp_test.go`） | `TestP4_S3_MCPGateAndStateRejectionSpecificReasons`（驗證缺 `Gate2`、升版 `Gate2` 版本不符、`Stale` 凍結、缺 `TCA` 與非 `Gate3` 五情境具體錯誤碼與訊息）通過 |

---

## 三、變更檔案清單

- `backend/internal/domain/agent/profile.go`、`backend/internal/domain/agent/profile_test.go`
- `backend/internal/adapters/postgres/agent_store.go`、`backend/internal/adapters/postgres/agent_store_test.go`
- `backend/internal/adapters/agentbridge/renderer.go`、`backend/internal/adapters/agentbridge/renderer_test.go`
- `backend/internal/application/agentbridge/service.go`、`backend/internal/application/agentbridge/service_test.go`
- `backend/internal/adapters/mcp/server.go`、`backend/internal/adapters/mcp/handler.go`、`backend/internal/adapters/mcp/handler_test.go`
- `backend/internal/adapters/httpapi/agent_handler.go`、`backend/internal/adapters/httpapi/p4_agent_mcp_test.go`、`backend/internal/adapters/httpapi/p4_agent_mcp_regression_test.go`
- `backend/cmd/server/main.go`、`backend/cmd/server/main_test.go`
- `docs/acceptance/stage1-mvp.tests.md`（僅於 R1 前追加 `S1MVP_S05_1`、`S1MVP_S05_2`、`S1MVP_S06_1`、`S1MVP_S06_2` 共 4 列，R2 未再變動）

---

## 四、實測與檢核結果

- **禁止修改檔案檢查**：`git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go backend/internal/ports backend/internal/adapters/authz backend/internal/adapters/httpapi/auth_handler.go backend/internal/adapters/httpapi/decision_handler.go backend/internal/adapters/httpapi/gate_handler.go backend/internal/adapters/httpapi/collab_handler.go backend/migrations` → exit 0。
- **紅燈測試檔未變更檢查**：`git diff --quiet ab45453c6415b73fec81d85abc7cb91a1a0f17ed -- backend/internal/adapters/httpapi/p4_agent_mcp_test.go` → exit 0。
- **Clean Architecture 依賴檢查**：`grep -rn "golang-jwt\|internal/adapters\|modelcontextprotocol/go-sdk" backend/internal/application backend/internal/domain` → 無輸出（exit 1）。
- **格式化與空白檢查**：`gofmt -l backend` 無輸出；`git diff --check` → exit 0。
- **二進位建置**：`cd backend && go build -o /tmp/sdlc-server ./cmd/server && rm -f /tmp/sdlc-server` → exit 0。
- **全套驗證**：`bash scripts/verify-phase.sh`（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...`）→ exit 0（含 `cmd/server`、`domain/agent`、`application/agentbridge`、`adapters/agentbridge`、`adapters/postgres`、`adapters/mcp`、`adapters/httpapi` 等全部套件通過）。
- **部分 BDD 驗收**：`ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2`（於 HEAD `776fb846d53b0f1baab171213389b61bce967ff4` 重跑）→ exit 3（4/4 P4 案例通過，測試指令 exit 0，紅燈證據綁定通過）。
- **Commit Trailer 檢查（基準 `28d6e7c11f36b3b5a7e492d54a1d059e658bdd75` 後全部 4 筆 P4 commit）**：
  - `ab45453c6415b73fec81d85abc7cb91a1a0f17ed`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `2428d9f8e416beccc0c34aa860b0f32b7ab76e3f`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `4c27afb35a69e7d234ee22afc148111efe2f6c54`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `776fb846d53b0f1baab171213389b61bce967ff4`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`

---

## 五、未驗證項目與環境變數設定

- **未驗證項目**：
  - `S1MVP_S07_1`（Playwright 瀏覽器 E2E）與 `S1MVP_S07_2`（Docker Compose 容器編排啟動與 Nginx 反向代理驗證）屬於 **P5** 範圍，本階段未實作或執行。
- **環境變數設定（無任何實值機密）**：
  - `APP_ENV`（僅允許 `development` / `test` / `staging` / `production`）、`HTTP_ADDR` 或 `PORT`、`DATABASE_URL`（`production` 必填）、`JWT_SECRET`（`staging`/`production` 必填 `>= 32` bytes）、`COOKIE_SECRET`（`staging`/`production` 必填 `>= 32` bytes）、`JWT_ISSUER`、`DEV_MOCK_LOGIN`（僅 `development`/`test` 允許，`staging`/`production` 強制停用）、`COOKIE_SECURE`
  - `OIDC_ISSUER_URL`、`OIDC_CLIENT_ID`、`OIDC_CLIENT_SECRET`、`OIDC_REDIRECT_URL`
  - `GATE_MATRIX_PATH`、`SEED_DIRECTORY_PATH`、`MOCK_EMAIL_ALIASES`、`MCP_ENDPOINT`
  - `LLM_PROVIDER`、`LLM_BASE_URL`、`LLM_API_KEY`、`LLM_MODEL`、`LLM_TIMEOUT_SECONDS`
  - 本機 Agent MCP 認證環境變數佔位符：`SDLC_AGENT_PAT`（僅供產出設定檔範本參照，後端禁止於設定檔欄位存放或於錯誤訊息回顯明文 `pat_` Token）
