# 交接紀錄：stage1-mvp-p4-agent-mcp

- **一句話結論**：已完成 Stage 1 MVP P4「員工個人 AI Agent 設定與 `/goal` 交接包（`S1MVP_S05_1`、`S1MVP_S05_2`）、個人 Agent Streamable HTTP `/mcp` 6 大工具（`S1MVP_S06_1`、`S1MVP_S06_2`）以及完整可執行 `backend/cmd/server/main.go`（`go-ddd-core/bootstrap.App` 組合根）」實作，歷經 R2～R7 修正後，再於 R8 修正完成 `review-p4-r7.md` 唯一阻塞（B1：Cursor `.cursor/mcp.json` 環境變數插值語法改為 `Bearer ${env:SDLC_AGENT_PAT}`，先修訂測試並留存紅燈證據，再修正 `renderer.go` 轉綠）；`go build -o ../.scratch/sdlc-server ./cmd/server`（並刪除 `.scratch/sdlc-server`）、`bash scripts/verify-phase.sh`（`gofmt`、`go vet`、`go test -race -count=1 ./...` 全數通過）exit 0，`ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2` exit 3（4/4 P4 案例通過，測試指令 exit 0），已推送至 `origin/feat/stage1-mvp-p4-agent-mcp`（HEAD：`a412488b845fbe8744bbfcfd087762b45364a053`，紅燈 SHA：`ab45453c6415b73fec81d85abc7cb91a1a0f17ed`）。

- **目前狀態**：待審查（R8）（分支：`feat/stage1-mvp-p4-agent-mcp`，最新 SHA：`a412488b845fbe8744bbfcfd087762b45364a053`）
- **基準起點**：`origin/feat/stage1-mvp`（`28d6e7c11f36b3b5a7e492d54a1d059e658bdd75`，已於 `4c27afb35a69e7d234ee22afc148111efe2f6c54` 同步整合分支規劃書對 `backend/cmd/server/` 之範圍授權與 base tag 修正；原始起點為 `stage1-mvp-base-v5` `374407caec19ab26be26feb25c7c745aeb429108`）
- **紅燈證據**：`red-p4.md`（紅燈 commit：`ab45453c6415b73fec81d85abc7cb91a1a0f17ed`）
- **部分驗收報告**：`acceptance-run-p4.md`

---

## 一、關鍵實作與安全設計摘要

1. **Domain 層（`backend/internal/domain/agent/`）**：
   - `types.go` 與 `profile.go` 定義 6 個法定 MCP 工具常數與 `ValidToolNames()`，實作 `ParseAgentType`、`ValidateProfile`（驗證 `user_id`、`agent_type`、`output_format`、不含控制字元與長度 `<= 256` 之 `workspace_path_template`、合法去重 `enabled_tools`、`custom_config` 最多 20 項且不含控制字元）與 `ParsePlanLink`（支援 `node-<id>`、`bu://<bu>/nodes/<id>`、`bu://<bu>/specs/<id>`，跨 BU 回傳 `PLAN_LINK_BU_MISMATCH`）。
   - **全欄位明文 PAT 阻擋與錯誤訊息零回顯（R2 B2 ＋ R3 B1/B2 ＋ R4 B1 修正）**：`domain/agent` 匯出 `ContainsPlaintextPAT`（結合 `fullIssuedPATPattern` `(?i)pat_[0-9a-f]{32,}` 與 `plaintextPATPattern` `(?i)(?:^|[^a-z0-9])pat_[a-z0-9]`），檢查 `workspace_path_template` 及 `custom_config` 的每一個 key 與 value，違反時一律回傳 `SECRET_IN_PROFILE`（HTTP 422 `application/problem+json`）且絕不回顯原始輸入；同時正常放行環境變數佔位符 `SDLC_AGENT_PAT`、`${SDLC_AGENT_PAT}` 及一般字詞 `compat_mode`、`~/workspace/{bu_id}`。所有 Domain `RuleViolation` 錯誤訊息（包含 `INVALID_AGENT_TYPE`、`INVALID_MCP_TOOL`、`INVALID_CUSTOM_CONFIG`、`INVALID_PLAN_LINK`、`PLAN_LINK_BU_MISMATCH`）及 HTTP handler `AgentHandler.handleUpdateProfile` 的 JSON 嚴格解析失敗錯誤皆為固定字串（`invalid agent profile JSON payload`，HTTP 400 `invalid_argument`），嚴格不回顯重複 JSON 欄位名稱、未知頂層欄位名稱或未遮蔽的使用者輸入。
2. **PostgreSQL & Handoff Renderer Adapters**：
   - `backend/internal/adapters/postgres/agent_store.go`：實作 `agentbridge.ProfileStore`（`Get` 查無資料回傳 `ErrNotFound`；`Upsert` 透過 `ON CONFLICT (user_id) DO UPDATE` 寫入 `agent_profiles`）。
   - `backend/internal/adapters/agentbridge/renderer.go`：實作 `agentbridge.HandoffRenderer`，支援 `claude_code`（`.mcp.json`）、`codex`（`config.toml`，`bearer_token_env_var = "SDLC_AGENT_PAT"`）、`gemini_cli`（`settings.json`）、`cursor`（`.cursor/mcp.json`，Authorization header 依 Cursor 官方 Config interpolation 規範使用 `"Bearer ${env:SDLC_AGENT_PAT}"`，並以 `posixShellPathExpr` 搭配 `posixShellQuote` 對 `CommandTemplate` 內的工作目錄路徑進行處理：`~/` 前綴保留開頭未引號 `~/` 讓 POSIX shell 展開 `$HOME` 並安全引號保護其餘字元，非家目錄路徑則完整單引號跳脫，回應 R2 S2 與 R3 S1）、`custom_mcp`（`mcp-client-config.json`），僅內嵌 `SDLC_AGENT_PAT` 環境變數佔位符並改以 `agent.ContainsPlaintextPAT` 取代一般 `"pat_"` 子字串檢查（避免誤拒 `compat_mode` 等正常節點文字並持續攔截實際 `pat_`／`prefixpat_<64hex>`），依 `markdown`/`json` 輸出含節點標題、Summary、LifecycleState、`aggregate_version`、Why、Rules、Corner Cases、關聯 Edge 與 Gate 狀態之 `WorkBrief`。
3. **PAT Scopes 定義與權限邊界（`backend/internal/application/agentbridge/service.go`、`backend/internal/adapters/mcp/`）**：
   - **PAT-only `/mcp` 認證**：`adapters/mcp/handler.go` 僅接受單一 `Authorization: Bearer pat_...`；缺漏、格式錯誤或傳入人類 JWT 一律回傳 HTTP 401 `application/problem+json` + `WWW-Authenticate: Bearer`；撤銷 PAT 或停用 owner 立即回傳 401；`platform_admin`-owned PAT 回傳 HTTP 403。設定 `principal.Via = identity.ViaMCP`。
   - **PAT Scopes 矩陣與 HTTP 讀取權限邊界（default-deny，R6 S2 強化）**：
     - 唯讀 MCP 工具（`promise.read`、`goal.get_snapshot`）必須精確包含 `"mcp:read"`。
     - **HTTP 交接包／BU 清單／設定檔讀取端點**（`GET /api/v1/business-units`、`GET /api/v1/me/agent-profile`、`GET /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/handoff`，對應 `ListPermittedBusinessUnits`、`GetProfile`、`BuildHandoff`）：人類 Web Session（`!principal.IsAgent`）維持原本角色、BU 與群組權限不受影響；當透過 Agent PAT（`principal.IsAgent == true`）存取時，透過 `ensureProfileReadablePrincipal` 同步強制要求 `principal.Scopes` 精確包含 `"mcp:read"`（缺漏回傳 HTTP 403 `application/problem+json` `"agent token lacks required mcp:read scope"`）。
     - 寫入工具（`spec.propose`、`goal.start`、`taskrun.submit_evidence`、`gate.request_approval`）必須精確包含 `"mcp:write"`；且 `spec.propose` 交易內先鎖定目標 Promise 並強制要求 `targetPromise.LifecycleState == StateActive`（`Stale` 回傳 `TARGET_PROMISE_STALE`，其餘非 `Active` 回傳 `TARGET_PROMISE_NOT_ACTIVE`）。
     - 空 `scopes`（`[]`）對所有 MCP 工具與 Agent HTTP 讀取端點一律拒絕。
     - `auditor`-owned PAT 對所有寫入工具一律拒絕（嚴格唯讀）。
   - **Owner Role 上限、冪等前 ACL 預檢與反偽造（B1 修正）**：
     - `spec.propose` 限 `seller`/`builder`/`bu_owner`；`goal.start` 限 `builder`；`taskrun.submit_evidence` 與 `gate.request_approval` 限 `builder`/`operations`。
     - 所有寫入工具之 `owner_user_id` 必須嚴格等於 `principal.OwnerUserID`；授權、Scope、Owner Role、ETag、UUID 與 **最新目標節點群組 ACL 預檢（`ensureNodeGroupPermitted`／`precheckTaskRunNodeGroupACL`）皆於呼叫 `ExecuteIdempotent` 之前完成**，確保使用者失去可見群組後重送相同 `idempotency_key` 與荷載時立即回傳 `CodeForbidden`（零快取洩漏、零事件新增），同時保留合法持有群組權限者之冪等回放語意，並於交易回呼內保留 `checkNodeGroupACL` 作為併發雙重防禦。
     - 交易內事件統一標記 `Actor{Role: RoleAgent, Via: ViaMCP, OwnerUserID: principal.OwnerUserID}`。
   - **精確 BU / Visibility Group ACL**：不對 `Principal.BUIDs`／`Principal.Groups` 呼叫 `TrimSpace`，要求精確比對且有效群組（先取 `node.VisibilityGroup`，空則取 `bu.VisibilityGroup`；兩者皆空則 fail-closed 拒絕）精確存在於 `principal.Groups`。
4. **Gate 版本比對、有效期、STALE 凍結與 Gate3 權威綁定（B3 修正）**：
   - `GoalStart`：預檢與交易內鎖定 `decision_node` 驗證群組 ACL、`node.AggregateVersion == expectedVer`、`node.LifecycleState == StateActive`，並檢查 `gates.ListGatesForTarget` 存在 `GateID == Gate2 && State == active && TargetAggregateType == decision_node && TargetAggregateVersion == node.AggregateVersion && ExpiresAt.After(now)`；缺漏／過期／版本不符一律 fail-closed 拒絕（回傳 `MISSING_ACTIVE_GATE2`，零寫入）。
   - `TaskRunSubmitEvidence`：預檢並於交易內反查 `task_run` 聚合 `GoalTaskRunStarted` 事件驗證 `bu_id`、`target_node_id` 與 `task_run` 版本，鎖定目標節點後驗證 `node.LifecycleState == StateActive`（`Stale`/非 `Active` 立即凍結拒絕並回傳 `NODE_STALE_OR_INACTIVE`），檢查 TaskRun `LeaseExpiresAt` 租約期限（到期即回傳 `TASKRUN_LEASE_EXPIRED` 且零寫入），並透過 `findMatchingActiveTCA` 要求存在符合同 `node.AggregateVersion`、有效期、精確匹配 `oracle_surface` 且 `gate2_approval` 等於 `startedPayload.Gate2DecisionID` 之 `GateTCA active`（缺失回傳 `MISSING_ACTIVE_TCA`、摘要不符回傳 `TCA_ORACLE_SURFACE_MISMATCH`、Gate2 綁定不符回傳 `TCA_GATE2_BINDING_MISMATCH`）。
   - `GateRequestApproval`：僅允許 `target_gate == "Gate3"`（非 `Gate3` 回傳 `ONLY_GATE3_ALLOWED`，絕不核准 Gate），強制要求 `bindings.oracle_surface` 非空（缺失即回傳 `TCA_ORACLE_SURFACE_MISMATCH`），支援 `decision_node` 與 `task_run` 目標反查與版本核對；當目標為 `task_run` 時亦強制檢查 `LeaseExpiresAt` 租約期限（到期回傳 `TASKRUN_LEASE_EXPIRED`）。鎖定目標節點後驗證 `StateActive` 與透過 `findMatchingActiveTCA` 驗證符合同 `node.AggregateVersion`、有效期、精確匹配 `oracle_surface`（以及 `task_run` 目標時同時匹配 `gate2_approval == taskRunMeta.Gate2DecisionID`）之 `GateTCA active`，若 caller 夾帶 `tca_approval` 亦核對等於匹配之 `tcaGate.GateDecisionID`（不符回傳 `BINDING_TARGET_MISMATCH`）。**伺服器權威綁定驗證（B3/R4-B1）**：拒絕任何與驗證後目標不一致的 `bindings.requested_target_type`、`bindings.taskrun_id`（`decision_node` 目標亦禁止夾帶 `taskrun_id`）或 `bindings.target_node_id`（回傳 `BINDING_TARGET_MISMATCH`），驗證通過後強制由伺服器寫入／覆寫 `bindings["oracle_surface"]`、`bindings["requested_target_type"]` 與 `bindings["taskrun_id"]`（`task_run` 目標時），再呼叫 `gateSvc.OpenGateTx` 開立 `Gate3 pending`。
5. **Bootstrap 組合根（`backend/cmd/server/main.go`）與環境白名單（S1 修正）**：
   - 使用 `go-ddd-core/bootstrap.New` + `app.Use` + `app.Run` 串接 `pgxpool`、`migrations.ApplyAll`、`policy.LoadGateMatrix`、`directory.LoadMockDirectory`（含 `MOCK_EMAIL_ALIASES`）、`llm.BuildRegistry`、`/healthz`、`/readyz`、`/api/v1/health`、`AuthHandler`、`DecisionHandler`、`GateHandler`、`CollabHandler`、`AgentHandler` 與 `/mcp`。
   - `LoadServerConfigFromEnv` 僅允許 `APP_ENV` 為 `"development"`（預設）、`"test"`、`"staging"`、`"production"`（大小寫正規化），任何未知值（如 `prod`、`prd`）一律 fail-fast 拒絕啟動；`"staging"` 與 `"production"` 強制停用 `DEV_MOCK_LOGIN`、停用不安全開發預設、啟用 `CookieSecure` 並要求正式 `JWT_SECRET` 與 `COOKIE_SECRET`（`>= 32 bytes`），`"production"` 另強制要求 `DATABASE_URL`。

---

## 二、R1／R2／R3／R4／R5／R6／R7 問題修正對照與實測結果

### R8 修正（對照 `review-p4-r7.md`）

| 編號 | 修正摘要 | 回歸測試與驗證結果 |
|---|---|---|
| B1 | 依 `review-p4-r7.md` 與 Cursor 官方 MCP Config interpolation 規範，先於測試修訂 Cursor 期望格式並實測紅燈，再修正實作：<br>1. **測試修訂原因**：既有 `backend/internal/adapters/httpapi/p4_agent_mcp_test.go`（`TestS1MVP_S05_1_SwitchFiveAgentTypesAndRenderHandoffPackage`）原先將 Cursor CLI 語法 `${SDLC_AGENT_PAT}` 寫為 `.cursor/mcp.json` 預期值且未精確檢查 JSON 欄位結構；依 `review-p4-r7.md` B1 要求將 Cursor 預期字串修正為 `Bearer ${env:SDLC_AGENT_PAT}` 並新增 JSON 結構解析精確核對 `mcpServers["ai-sdlc-control-plane"].headers.Authorization == "Bearer ${env:SDLC_AGENT_PAT}"`（不刪除或弱化任何既有斷言），同時於 `backend/internal/adapters/agentbridge/renderer_test.go` 新增 `TestRenderer_CursorMCPConfigUsesEnvInterpolationSyntax`。<br>2. **實作修正**：`backend/internal/adapters/agentbridge/renderer.go` 將 `AgentCursor` 之 `.cursor/mcp.json` `headers.Authorization` 改為 `"Bearer ${env:SDLC_AGENT_PAT}"`。 | **修正前紅燈實測輸出**（執行 `cd backend && go test -v -count=1 ./internal/adapters/agentbridge ./internal/adapters/httpapi -run 'TestRenderer_Cursor\|TestS1MVP_S05_1'`，exit 1）：<br>`TestRenderer_CursorMCPConfigUsesEnvInterpolationSyntax`：`renderer_test.go:301: mcpServers["ai-sdlc-control-plane"].headers.Authorization = "Bearer ${SDLC_AGENT_PAT}", want "Bearer ${env:SDLC_AGENT_PAT}"`<br>`TestS1MVP_S05_1_SwitchFiveAgentTypesAndRenderHandoffPackage`：`p4_agent_mcp_test.go:665: handoff (cursor) config_snippet missing "Bearer ${env:SDLC_AGENT_PAT}": { "mcpServers": { "ai-sdlc-control-plane": { "headers": { "Authorization": "Bearer ${SDLC_AGENT_PAT}" }, "url": "http://127.0.0.1:56587/mcp" } } }`<br>**修正後轉綠實測**：`bash scripts/verify-phase.sh`（exit 0）與 `ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2`（exit 3，4/4 通過）皆全數通過 |

### R7 修正（對照 `review-p4-r6.md`）

| 編號 | 修正摘要 | 回歸測試與驗證結果 |
|---|---|---|
| B1 | `backend/cmd/server/main.go` 新增 `rejectAgentOnHumanControlPlane(next http.Handler) http.Handler`（從 `httpapi.PrincipalFromContext` 取得 `principal`，若 `principal.IsAgent` 為真即呼叫 `httpapi.WriteProblem` 回傳 HTTP 403 `application/problem+json` `"agent tokens must access project data via /mcp or authorized handoff endpoints"`），並於 `BuildServerHandler` 將路由拆分為 `humanControlPlaneMux`（`DecisionHandler`、`GateHandler`、`CollabHandler` 掛 `authHandler.AuthMiddleware(rejectAgentOnHumanControlPlane(humanControlPlaneMux))`，服務 `/api/v1/business-units/`、`/api/v1/audit/`、`/api/v1/collab/`）與 `agentAwareMux`（`AgentHandler` 明確註冊 `GET /api/v1/business-units`、`GET /api/v1/me/agent-profile`、`PUT /api/v1/me/agent-profile`、`GET /api/v1/business-units/{bu_id}/decision-nodes/{node_id}/handoff`，利用 Go 1.22+ `http.ServeMux` 具體路徑優先權精確分流），同時維持 `/api/v1/me` 與 `/mcp` 既有行為 | `TestBuildServerHandler_AgentPATCannotBypassDecisionHTTPAndRespectsGroupACL`（`backend/cmd/server/main_test.go`，真實 PG16 + `BuildServerHandler`：建立 `bu-alpha` 兩個 Active Promise 節點 `alphaNode`（`grp-alpha-core`）與 `execNode`（`grp-exec`），以無 `grp-exec` 之 `usr-alpha-builder-2` 核發 `patEmpty`、`patWriteOnly`、`patReadWrite` 三把 PAT，實測全數 3 把 PAT 呼叫一般控制面 HTTP 路由 `/decision-nodes`、`/decision-nodes/{execNode}`、`/decision-nodes/{alphaNode}`、`/gates`、`/audit/verify-chain`、`/collab/ask` 一律回 HTTP 403 `application/problem+json` 且零洩漏標題；`execNode/handoff` 全數 403；`alphaNode/handoff` 僅 `patReadWrite` 回 200；`POST /mcp` `promise.read` 僅回 `alphaNode`；人類 JWT 正常 200 存取一般控制面且 `execNode/handoff` 仍強制 403）通過 |

### R6 修正（對照 `review-p4-r5.md`）

| 編號 | 修正摘要 | 回歸測試與驗證結果 |
|---|---|---|
| B1 | `application/agentbridge/service.go` `SpecPropose` 交易內先呼叫 `s.gates.LockTargetForDecision(txCtx, decision.AggregateTypeDecisionNode, string(targetPromiseID))`（遵守 `directory_users < audit_chain_head < projections` 鎖序），再讀取 `bu` 與 `targetPromise` 並強制要求 `targetPromise.LifecycleState == decision.StateActive`：`StateStale` 回傳 `TARGET_PROMISE_STALE`、其餘非 `Active` 狀態回傳 `TARGET_PROMISE_NOT_ACTIVE` | `TestP4_R5B1_SpecProposeRejectsStaleAndNonActivePromise`（PG16 + `/mcp`：驗證對 `Stale` Promise 回 `TARGET_PROMISE_STALE`、對 `Proposed` Promise 回 `TARGET_PROMISE_NOT_ACTIVE`，且 `events`、`decision_nodes_projection`、`impact_edges_projection`、`gate_decisions_projection` 筆數全為零新增；將同 Promise 確認為 `Active` 後呼叫 `spec.propose` 成功建立 `Proposed` 節點與 `Gate1 pending`）通過 |
| S1 | `application/agentbridge/service.go` 抽取 `loadTaskRunAtVersion`，於 `GateRequestApproval` 交易內先反查 `nodeIDStr` 並取得 `LockTargetForDecision(txCtx, decision.AggregateTypeDecisionNode, nodeIDStr)` 鎖後，**重新讀取** `events.ListAggregateEvents(txCtx, "task_run", targetID)` 並重新核對最新事件版本等於 `TargetAggregateVersion` 與 `bu_id`、`node_id` 一致性（併發升版即回傳 `CodeConflict` 樂觀鎖衝突，不沿用鎖前檢查結果） | `TestService_GateRequestApprovalRejectsConcurrentTaskRunVersionBumpAfterLock`（於 `memGateRepo.LockTargetForDecision` 模擬併發 `TaskRunEvidenceSubmitted` 升版，驗證 `GateRequestApproval` 回傳 `errorsx.CodeConflict` 且未開立 Gate3）通過 |
| S2 | `application/agentbridge/service.go` `ensureProfileReadablePrincipal`（涵蓋 `GetProfile`、`ListPermittedBusinessUnits`、`BuildHandoff`）當 `principal.IsAgent` 為真時同步強制要求 `principal.Scopes` 精確包含 `"mcp:read"`（缺漏回傳 `CodeForbidden` `"agent token lacks required mcp:read scope"`），人類 Web Session（`!principal.IsAgent`）維持原本權限不受影響 | `TestP4_R5S2_HTTPHandoffEnforcesPATReadScope`（PG16 + HTTP：核發 `scopes: []` 與 `scopes: ["mcp:write"]` PAT 呼叫 `GET .../handoff`、`GET /api/v1/business-units`、`GET /api/v1/me/agent-profile` 皆回傳 HTTP 403 `application/problem+json`；`scopes: ["mcp:read"]` PAT 與人類 JWT 皆回傳 HTTP 200）通過 |

### R5 修正（對照 `review-p4-r4.md`）

| 編號 | 修正摘要 | 回歸測試與驗證結果 |
|---|---|---|
| B1 | `application/agentbridge/service.go` 新增 `stringBinding` 與 `findMatchingActiveTCA`：收集符合 `GateTCA && active && decision_node && targetID && targetVer && ExpiresAt.After(now)` 之有效 TCA（無則維持回傳 `MISSING_ACTIVE_TCA`），進而嚴格核對 `oracle_surface` 與 `gate2_approval`，區分 `TCA_ORACLE_SURFACE_MISMATCH` 與 `TCA_GATE2_BINDING_MISMATCH`（不回顯敏感輸入）。`TaskRunSubmitEvidence` 強制傳入 `input.OracleSurfaceDigest` 與 `startedPayload.Gate2DecisionID`；`GateRequestApproval` 強制要求非空 `bindings.oracle_surface`（缺失即回 `TCA_ORACLE_SURFACE_MISMATCH`）、`task_run` 目標強制核對 `taskRunMeta.Gate2DecisionID`、`tca_approval` 不一致回傳 `BINDING_TARGET_MISMATCH`，並由伺服器權威寫入 `bindings["oracle_surface"]` | `TestP4_R4B1_TCABindingOracleSurfaceAndGate2Verification`（PG16 + `/mcp`：驗證不一致 `oracle_surface_digest`、不一致／省略 `bindings.oracle_surface`、`TCA` 綁定不同 `gate2_approval`、不一致 `tca_approval` 皆 fail-closed 拒絕且 DB `events` 與 `gate_decisions_projection` 筆數不變，並驗證合法組合成功提交證據與建立 `Gate3 pending`）＋ `service_test.go` 既有測試補齊 TCA `oracle_surface`／`gate2_approval` 綁定後全數通過 |
| S1 | `application/agentbridge/service.go` 新增 `WithNow` 測試時鐘注入，並於 `TaskRunSubmitEvidence` 與 `GateRequestApproval`（`target_aggregate_type == "task_run"`）解析 `GoalTaskRunStarted` 之 `LeaseExpiresAt`，當 `!LeaseExpiresAt.IsZero() && !now.Before(LeaseExpiresAt)` 時 fail-closed 回傳 `TASKRUN_LEASE_EXPIRED`（零事件寫入） | `TestService_TaskRunLeaseExpiration`（透過 `svc.WithNow` 模擬時鐘抵達及超過 `LeaseExpiresAt`，驗證 `TaskRunSubmitEvidence` 與 `GateRequestApproval` 皆回傳 `TASKRUN_LEASE_EXPIRED` 且零事件寫入）通過 |
| S2 | 本次修正 commit subject 明確標註 `R4` 審查輪次（`fix(stage1-mvp-p4): 修正 R4 審查 B1（TCA 摘要與 Gate2 綁定核對）與 S1（TaskRun 租約檢查）`）並附帶法定 `Refs` 與 `Phase` trailer | `git log --format='%H %s %(trailers:only,unfold)' 28d6e7c..HEAD` 實測全部 7 筆 commit 均含正確 trailer |

### R4 修正（對照 `review-p4-r3.md`）

| 編號 | 修正摘要 | 回歸測試與驗證結果 |
|---|---|---|
| B1 | `adapters/httpapi/agent_handler.go` `handleUpdateProfile` 於 `decodeStrictJSON` 失敗時改以固定、不回顯輸入之 `errorsx.New(errorsx.CodeInvalidArgument, "invalid agent profile JSON payload")` 交給 `WriteProblem`（保留 HTTP 400 與 `invalid_argument` 錯誤碼），並確認 `agent_handler.go` 全數 `WriteProblem` 路徑均無未遮蔽原始輸入回顯 | `TestP4_B2_AgentProfileRejectsPlaintextPATInAllFields` 新增原始 JSON 字串回歸測試：(a) `custom_config` 含重複 `pat_<64 hex>` 欄位名稱；(b) 頂層含未知 `pat_<64 hex>` 欄位名稱；兩者皆驗證 HTTP 400 `application/problem+json`、`code == "invalid_argument"`、完整回應不含 PAT 且 DB `agent_profiles` 未被覆寫，全數通過 |
| S1 | `domain/agent/profile.go` 匯出 `ContainsPlaintextPAT(s string) bool`，並於 `adapters/agentbridge/renderer.go` 將所有 `strings.Contains(strings.ToLower(...), "pat_")` 改呼叫 `agent.ContainsPlaintextPAT(...)` | `TestRenderer_AllowsNormalCompatModeTextAndRejectsPlaintextPAT`（驗證節點標題含 `"Enable compat_mode fallback"`、規則含 `"Preserve compat_mode header"`、Corner Case 含 `"compat_mode disabled"` 時 `markdown` 與 `json` 皆正常產出交接包；同時驗證標題／規則／endpoint 含真實 `prefixpat_<64 hex>` 仍以 `PLAINTEXT_TOKEN_FORBIDDEN` 攔截且不回顯）通過 |

### R3 修正（對照 `review-p4-r2.md`）

| 編號 | 修正摘要 | 回歸測試與驗證結果 |
|---|---|---|
| B1 | `domain/agent/profile.go` 新增 `fullIssuedPATPattern`（`(?i)pat_[0-9a-f]{32,}`），使 `containsPlaintextPAT` 不依賴前方分隔字元即攔截完整核發格式，同時保留縮短測試 token 防護並放行 `SDLC_AGENT_PAT`/`${SDLC_AGENT_PAT}`/`compat_mode` | `profile_test.go` ＋ `TestP4_B2_AgentProfileRejectsPlaintextPATInAllFields`（PG16 整合：驗證 `prefixpat_` + 64 hex 置於 `workspace_path_template`、`custom_config` key、`custom_config` value 皆回 HTTP 422 `application/problem+json` `SECRET_IN_PROFILE`、body 不含原字串、DB `agent_profiles` 未被覆寫）通過 |
| B2 | `domain/agent/types.go` `ParseAgentType`、`domain/agent/profile.go` 全部 `RuleViolation`（含 `INVALID_MCP_TOOL`、`INVALID_CUSTOM_CONFIG`、`INVALID_PLAN_LINK`、`PLAN_LINK_BU_MISMATCH`）及 `renderer.go` 皆改為固定錯誤訊息，絕不串接未遮蔽的使用者輸入 | `profile_test.go` ＋ `TestP4_B2_AgentProfileRejectsPlaintextPATInAllFields`（驗證 `PUT /api/v1/me/agent-profile` 帶 `agent_type: "pat_<64 hex>"`、`enabled_tools: ["pat_<64 hex>"]` 與 `GET .../handoff?agent_type=pat_<64 hex>` 皆回 HTTP 422、對應業務碼、body 不含該 token 且 DB 未被覆寫）通過 |
| S1 | `adapters/agentbridge/renderer.go` 新增 `posixShellPathExpr` 處理 `~` 與 `~/` 前綴安全家目錄展開，其餘路徑與子路徑維持單引號跳脫，並套用於 `cursor` 指令範本 | `TestRenderer_CursorCommandQuotesSpacesAndSingleQuotes`（驗證 `~/workspace/bu-alpha` 產出 `~/'workspace/bu-alpha'`、`~/my workspace/team's repo/bu-alpha` 產出 `~/'my workspace/team'"'"'s repo/bu-alpha'`，並以 `/bin/sh -c "printf '%s' ..."` 搭配 `HOME=/tmp/test-home` 實測取得精確展開路徑）通過 |

### R2 修正（對照 `review-p4-r1.md`）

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

- `backend/internal/domain/agent/types.go`、`backend/internal/domain/agent/profile.go`、`backend/internal/domain/agent/profile_test.go`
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
- **紅燈測試檔變更說明**：`git diff --stat ab45453c6415b73fec81d85abc7cb91a1a0f17ed..a412488b845fbe8744bbfcfd087762b45364a053 -- backend/internal/adapters/httpapi/p4_agent_mcp_test.go` 僅包含依 `review-p4-r7.md` B1 修訂 Cursor `.cursor/mcp.json` 期望值之 `+19/-1` 變更（將 `Bearer ${SDLC_AGENT_PAT}` 修正為 `Bearer ${env:SDLC_AGENT_PAT}` 並補充 JSON 結構欄位精確斷言，未刪除或弱化任何其他斷言）。
- **Clean Architecture 依賴檢查**：`grep -rn "golang-jwt\|internal/adapters\|modelcontextprotocol/go-sdk" backend/internal/application backend/internal/domain` → 無輸出（exit 1）。
- **格式化與空白檢查**：`gofmt -l backend` 無輸出；`git diff --check` → exit 0。
- **二進位建置**：`mkdir -p .scratch && (cd backend && go build -o ../.scratch/sdlc-server ./cmd/server) && rm -f .scratch/sdlc-server`（改放工作目錄內 `.scratch/` 並隨即刪除，不使用 `/tmp`）→ exit 0。
- **全套驗證**：`bash scripts/verify-phase.sh`（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...`）→ exit 0（含 `cmd/server`、`domain/agent`、`application/agentbridge`、`adapters/agentbridge`、`adapters/postgres`、`adapters/mcp`、`adapters/httpapi` 等全部套件通過）。
- **部分 BDD 驗收**：`ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2`（於 HEAD `a412488b845fbe8744bbfcfd087762b45364a053` 重跑）→ exit 3（4/4 P4 案例通過，測試指令 exit 0，紅燈證據綁定通過）。
- **Commit Trailer 檢查（基準 `28d6e7c11f36b3b5a7e492d54a1d059e658bdd75` 後全部 10 筆 P4 commit）**：
  - `ab45453c6415b73fec81d85abc7cb91a1a0f17ed`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `2428d9f8e416beccc0c34aa860b0f32b7ab76e3f`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `4c27afb35a69e7d234ee22afc148111efe2f6c54`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `776fb846d53b0f1baab171213389b61bce967ff4`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `9cf07cd0517b41d35d032d9b4b83a3dcc9c0fb03`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `28c38e0b9117241622490e73486a1683c7eb4226`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `e2174f16c555ff4af2ec1105859ca96e677f0e8c`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `df51c7d0fd29b5caee0de312cd38268253f15678`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `f71178ce96e06f952ed1449ad61f0ff070d562f6`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`
  - `a412488b845fbe8744bbfcfd087762b45364a053`：`Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p4]`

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
