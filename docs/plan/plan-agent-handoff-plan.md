# Milestones: plan-agent-handoff
Plan-Audit-Status: reviewed

## 規劃總覽

**目標**：Plan 在 `applied` 且關聯 Gate 全數為通過態後，Stage 2 `PlanWorkbench` 提供「委派給個人 Coding Agent」卡片（拉取式 MCP Pull）。包含：
- 委派紀錄與凍結快照。
- 僅含 `${SDLC_AGENT_PAT}` 等環境變數佔位符的 5 種 Agent MCP 片段與一鍵複製 Plan 層啟動指令。
- `/mcp` 新增 `plan.read_spec`、`plan.read_changes`、`plan.start_build`、`plan.submit_evidence`（嚴格 BU / `visibility_group` / `source_groups` / 擁有者隔離；R1 Spike 核准方案 A，零改動既有 `Gate2`/`TCA` 規則）。
- `plan.start_build`／`goal.start` 與 `plan.submit_evidence`／`taskrun.submit_evidence` 皆自動推進 `delegated → building → delivered`（須所有 `applied_node_ids` 皆提交證據才轉 `delivered`），Plan Reopen 標記為 `stale`，並具讀時對帳恢復機制。
- 左側 `Plans` 清單與 `Projects` 卡片即時呈現「已委派／Agent 實作中／已交付／已過期 (stale)」。

**非目標**：
- 本機 Relay / Daemon。
- 移除或重寫既有「個人 Agent 銜接」頁。
- 更動既有 6 個節點級 MCP 工具契約（保留既有 `auditor` PAT 讀取 `promise.read` 唯讀相容）。
- 自動 PR 或部署。

**已由使用者拍板之架構決策**（沿用 `domain → application → ports → adapters`）：
1. 委派是獨立 aggregate `plan_delegation`，不破壞既有 `plans` 表欄位。
2. 狀態為 `delegated | building | delivered | stale | revoked`：`delegated → building → delivered`（所有 `applied_node_ids` 皆完成證據提交才轉 `delivered`）；Plan Reopen 時非終態委派標記為 `stale`（不自動撤銷）；Plan 重新套用並通過 Gate 後可刷新快照回到 `delegated`（記錄前版快照供 `plan.read_changes` 比較）。
3. 同一 Plan 允許多位成員各自委派，同一組 `(plan_id, owner_user_id)` 同時最多一筆非終態（非 `delivered`/`revoked`）委派。
4. `application/agentbridge` 與 `application/plan` 不互相 import，只透過新 port `ports/plandelegation` 溝通；於 `backend/cmd/server/wire.go` 完成依賴注入。
5. Eligibility 以「關聯 Gate 全部為通過態」判定（排除 `pending`/`rejected`/`expired`/`stale`），不用「無 pending」。
6. Plan 與節點的對應：沿用 `buildDraftWhyRefs` 的 `WhyReference{SourceType:"plan", SourceID:planID}` 反查；建立委派時凍結 `applied_node_ids` 與 spec 快照（`snapshot_version` 遞增，支援跨次套用差異比對）。
7. 事件使用 `aggregate_type="plan_delegation"`，經 `EventStore.Append` + `ExpectedVersion`，必須通過 verify-chain。
8. 新增 migration `007_plan_delegation.up.sql`（含 `.down.sql`）；`001–006` 不可變，`migrations_test.go` 鎖定 `001` SHA-256。
9. **狀態推進與故障恢復契約**：嚴格區分「合法不處理（無對應委派、終態 `delivered`/`revoked`）」與「異常失敗（DB 寫入失敗、樂觀鎖重試耗盡）」。為保留既有 MCP 寫入契約，推進異常不回滾原 `goal.start`/`taskrun.submit_evidence`，但記錄 `sync_error` 並提供**讀時對帳（Read-Time Reconciliation）**：讀取委派或 workspace overview 時比對 `applied_node_ids` 的 `TaskRun` 事件，自動補齊落後狀態與稽核事件並清除 `sync_error`；若對帳仍失敗則於 API/UI 明確回報 `sync_degraded=true`。

**Use Case（BDD）**：

| UC | 行為 |
|---|---|
| UC-1 | 查詢委派資格（eligibility） |
| UC-2 | 建立／刷新委派與產出 5 種 Agent 交接包 |
| UC-3 | Agent 以 PAT 讀取 `plan.read_spec` 與 `plan.read_changes` |
| UC-4 | `goal.start` 推進為 `building`（含故障注入與讀時對帳恢復） |
| UC-5 | 全部 `applied_node_ids` 完成 `submit_evidence` 推進為 `delivered`；Reopen 標記 `stale` |
| UC-6 | UI 委派卡片、首次引導與 Sidebar／Projects 狀態自動更新 |

**驗證策略**：每個里程碑附自動化指令（均尚未執行，待 Phase 2 實測）。
- Go 指令需 `PATH="/opt/homebrew/bin:$PATH"`。
- DB 測試與 Playwright E2E 需先啟動 Postgres 測試庫 `postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable`。

## 介面契約與共用規範

### HTTP（Stage 2，皆需 BU 範圍 + `visibility_group` / `source_groups` 驗證）

| 方法與路徑 | 行為 | 錯誤碼 |
|---|---|---|
| `GET /api/v1/business-units/{bu_id}/plans/{plan_id}/delegation-eligibility` | 回傳 `{eligible, reasons[], has_agent_profile, has_active_pat, existing_delegation}` | 跨 BU 404、角色禁止 403 |
| `POST /api/v1/business-units/{bu_id}/plans/{plan_id}/delegations` | 建立委派（或對 `stale` 委派刷新快照），回傳委派紀錄、5 種模板對應 MCP 片段與啟動指令 | 重複 409、不合資格 422、跨 BU 404、角色禁止 403 |
| `GET /api/v1/business-units/{bu_id}/plans/{plan_id}/delegations` | 列出該使用者於此 Plan 的委派（含讀時對帳與 `sync_degraded` 欄位） | 同上 |
| `GET /api/v1/business-units/{bu_id}/workspace/overview` | `plans_summary.items[]` 擴充 `delegation_status`（`none|delegated|building|delivered|stale`）、`delegation_sync_degraded`、`delegation_completed_nodes`、`delegation_total_nodes` | 沿用既有契約 |

- Eligibility reason 列舉：`plan_not_applied`、`gate_pending`、`gate_not_passed`、`no_agent_profile`、`no_active_pat`、`role_forbidden`。
- `gate_pending` 的 UI 提示：「待簽核完成後可委派」；`gate_not_passed` 提示：「尚有未通過或已過期之審查關卡」。
- `platform_admin` 與 `auditor` 一律禁止建立委派（403）。

### MCP（`/mcp`，PAT Bearer）

- 新增 `plan.read_spec`、`plan.read_changes`（`mcp:read`）與 `plan.start_build`、`plan.submit_evidence`（`mcp:write`，R1 Spike 核准方案 A）。`ValidToolNames` 只新增、不改既有 6 個工具；保留既有 `auditor` PAT 讀取 `promise.read` 的唯讀相容。
- **`plan.start_build` 契約**（`mcp:write`，禁止 `auditor` 與 `platform_admin`）：
  - 輸入：`{bu_id, plan_id, owner_user_id, idempotency_key}`
  - 行為：驗證呼叫者為有效委派擁有者本人且具 `Plan.CheckGroupAccess`，將 `delegated` 推進至 `building`（重複呼叫冪等回傳），寫入 `PlanDelegationBuildStarted` 稽核事件；不要求 `Gate2`（因 Plan 委派前已嚴格通過該 Plan 關聯之所有 Gate）。
- **`plan.submit_evidence` 契約**（`mcp:write`，禁止 `auditor` 與 `platform_admin`）：
  - 輸入：`{bu_id, plan_id, node_id, owner_user_id, idempotency_key, commit_sha, pr_ref, summary?}`
  - 行為：驗證 `node_id ∈ applied_node_ids` 與委派擁有者身分，將 `node_id` 記錄至 `completed_node_ids` 並寫入稽核事件；當 `completed_node_ids ⊇ applied_node_ids` 時自動推進為 `delivered`，否則維持 `building`。
- **`plan.read_spec` 契約**：
  - 輸入：`{bu_id, plan_id}`
  - 輸出：`{plan_id, bu_id, title, goal, delegation_id, delegation_status, snapshot_version, applied_node_ids, nodes: [{node_id, node_type, title, summary, lifecycle_state, version, rules, corner_cases, why_refs, gates}]}`
- **`plan.read_changes` 契約**：
  - 輸入：`{bu_id, plan_id, base_snapshot_version?}`（未傳時預設使用前一次凍結快照版本；若為首次委派無前版，`base_snapshot_version=0`）
  - 輸出：`{plan_id, bu_id, base_snapshot_version, current_snapshot_version, is_stale, added_nodes[], modified_nodes[{node_id, changed_fields[]}], removed_node_ids[]}`
  - 基準規則：首次委派無前版時，`base_snapshot_version=0` 且所有 `applied_node_ids` 列於 `added_nodes`；Plan Reopen 後尚未重新套用時回報 `is_stale=true`；重新套用並刷新委派後比較新舊凍結快照。
- 授權順序：
  1. PAT 有效（`mcp:read` scope）。
  2. 非 `platform_admin`（否則 403）。
  3. 呼叫者（`OwnerUserID`）為該 Plan 有效委派（`delegated|building|delivered|stale`）擁有者本人（`auditor` 無法建立委派，故自然無法讀取）。
  4. `Plan.CheckGroupAccess`（`VisibilityGroup ∈ Groups` 且 `SourceGroups ⊆ Groups`）。
- 任一步驟失敗（步驟 3–4）：統一回傳授權／不存在錯誤，不洩漏 Plan 是否存在。
- `rejectAgentOnHumanControlPlane`（`backend/cmd/server/wire.go:207-226`）的 4 條路由白名單不擴充。

### 狀態推進與故障恢復契約

- `goal.start` 成功（目標節點屬於某有效委派的 `applied_node_ids`）→ 推進 `delegated → building`（記錄 `started_node_ids`）。
- `taskrun.submit_evidence` 成功 → 記錄該 `node_id` 至 `completed_node_ids`；當 `completed_node_ids ⊇ applied_node_ids`（全部委派範圍節點皆提交證據）時推進 `building → delivered`，否則維持 `building`。
- Plan Reopen（`applied → clarifying`）→ 將該 Plan 所有非終態委派標記為 `stale`（不自動撤銷，並寫入 `PlanDelegationMarkedStale` 稽核事件）。
- **失敗分類與恢復**：
  - 合法不處理（無對應委派、或委派已為 `delivered`/`revoked`）：靜默略過，不標記異常。
  - 異常失敗（DB 錯誤或 `ExpectedVersion` 樂觀鎖重試 1 次仍失敗）：不回滾原 MCP 寫入以維持向下相容，但標記 `sync_error`（結構化日誌 + 錯誤欄位）；後續讀取委派或 `workspace/overview` 時觸發**讀時對帳**，依 `TaskRun` 事件自動補推狀態與稽核事件；若對帳仍失敗則回傳 `sync_degraded=true` 供 UI 提示。

### 共用規範

- **零明文 PAT**：5 種模板產出的片段只含環境變數佔位符（`${SDLC_AGENT_PAT}` / `$SDLC_AGENT_PAT` / `${env:SDLC_AGENT_PAT}` / `SDLC_AGENT_PAT`）。測試以 `ContainsPlaintextPAT` 與 `pat_` 前綴掃描斷言。
- **Golden test**：`RenderPlanHandoff` 為新增方法，不改既有 `Render(...)`；`golden_equivalence_test.go` 不得破壞，且須為 `RenderPlanHandoff` 補齊 5 種 Agent 模板完整驗收測試。
- **BDD 追蹤**：新增 `docs/bdd/plan-agent-handoff.feature`，scenario 以 `@bdd-scenario` 標記並與測試綁定。
- **稽核**：所有委派事件經 `EventStore.Append` 寫入 hash chain；`actor_role='agent'` 事件必帶 `actor_owner_user_id`。
- **讀檔節制**：>300 行的檔案先 Grep，再局部讀取（單次 ≤150 行）。

## 里程碑清單

### M1: Gate2 銜接 Spike、Domain 委派聚合與 BDD 規格
- **目標**：最優先完成 R1 Spike 確認 `goal.start` 與 `ApplyPlan` Gate2 銜接可行性；建立 `plan_delegation` 聚合、狀態機、資格判定純函式與 `.feature` 行為規格。
- **前置依賴**：無
- **子任務**：
  - [x] **R1 Spike（已完成，使用者核准方案 A）**：實證確認 `ApplyPlan`（`gate_mapping.go:88-114`）不開立 `Gate2`/`TCA`，而既有 `goal.start`（`mcp_write_goal.go:114-120`）強制要求 Active `Gate2`。依使用者核准採方案 A：零改動既有 `Gate2`/`TCA` 規則，於 M4 新增 `plan.start_build` 與 `plan.submit_evidence` 供已委派 Plan Agent 直接開工回報，同時保留既有 `goal.start`/`taskrun.submit_evidence` 連動。
  - [ ] 撰寫 `docs/bdd/plan-agent-handoff.feature`，涵蓋 UC-1 到 UC-6 與邊界（Gate 未通過、角色禁止、重複委派、Reopen 標記 `stale`、多節點全部提交才 `delivered`、推進失敗讀時恢復）。
  - [ ] 實作聚合 `PlanDelegation`、狀態機（`delegated → building → delivered`，Reopen 標記 `stale`，`stale` 刷新回 `delegated`，任意非終態 → `revoked`）、`applied_node_ids`/`completed_node_ids` 追蹤與事件定義。
  - [ ] 實作純函式 `EvaluateEligibility`（輸入 Plan 狀態、完整 Gate 狀態集合、角色、Agent profile、PAT 狀態）。
  - [ ] 單元測試：非法轉移、終態不可再推進、多節點部分/全部完成判定、Reopen 標記 `stale`、Eligibility 各 reason（含 `rejected`/`expired`/`stale` Gate）。
- **允許修改檔案**：`backend/internal/domain/plan/delegation.go`, `backend/internal/domain/plan/delegation_test.go`, `backend/internal/domain/plan/delegation_events.go`, `docs/bdd/plan-agent-handoff.feature`
- **禁止修改檔案**：`domain/plan/aggregate.go` 與既有 domain 檔、`backend/migrations/*`、所有 `application/`、`adapters/`、`frontend/`。
- **建議 Builder Tier**：`high`
- **自動化驗收指令**：`PATH="/opt/homebrew/bin:$PATH" bash -c 'cd backend && go test -race ./internal/domain/plan/... -run "Delegation|Eligibility" -count=1 && go vet ./internal/domain/plan/...'`
- **對應驗收標準**：AC-1

### M2: Persistence 與 Ports
- **目標**：持久化委派、凍結 spec 快照與對帳狀態，定義 `ports/plandelegation` 並實作 Postgres 與記憶體 fake。
- **前置依賴**：M1
- **子任務**：
  - [ ] 新增 `007_plan_delegation.up.sql`（含 `.down.sql`）：`plan_delegations` 表（含 `status`, `applied_node_ids`, `completed_node_ids`, `snapshot_version`, `sync_error`）、`plan_spec_snapshots` 表、partial unique index（同 `(plan_id, owner_user_id)` 非終態唯一）。
  - [ ] 定義 `ports/plandelegation`：`Repository`、`SnapshotStore`、`GateStatusReader`、`StateAdvancer`、`Reconciler`。
  - [ ] 實作 Postgres Repository、SnapshotStore 與 GateStatusReader（查目標 Plan 關聯之**全部** Gate 狀態，非僅 `pending`），事件走 `EventStore.Append`。
  - [ ] 在 `testutil` 新增記憶體 fake `memstores_plandelegation.go`。
  - [ ] 測試：`007` migration 可套用、`001` SHA-256 鎖未破壞、並行建立同一 `(plan_id, owner_user_id)` 僅一筆成功、同 Plan 不同擁有者皆可成功。
- **允許修改檔案**：`backend/migrations/007_plan_delegation.up.sql`, `backend/migrations/007_plan_delegation.down.sql`, `backend/internal/ports/plandelegation/*`, `backend/internal/adapters/postgres/plan_delegation_repo.go`, `backend/internal/adapters/postgres/plan_delegation_repo_test.go`, `backend/internal/testutil/memstores_plandelegation.go`
- **禁止修改檔案**：`migrations/001–006`、既有 `planstore.Repository` 介面、`testutil/memstores*.go` 既有檔、`domain/`、`application/`。
- **建議 Builder Tier**：`high`
- **自動化驗收指令**：`PATH="/opt/homebrew/bin:$PATH" bash -c 'cd backend && go test -race ./internal/adapters/postgres/... ./internal/ports/... ./migrations/... -count=1'`
- **對應驗收標準**：AC-1

### M3: Application、5 種 Plan 交接模板與 HTTP 端點
- **目標**：實作委派用例、5 種 Agent 模板之 `RenderPlanHandoff`、Stage 2 HTTP 端點、`workspace/overview` 委派狀態整合與 Reopen 標記 `stale` 連動。
- **前置依賴**：M2
- **子任務**：
  - [ ] `application/plan/delegation_service.go`：`CheckEligibility`、`CreateOrRefreshDelegation`（凍結 `applied_node_ids` 與遞增 `snapshot_version`）、`ListDelegations`（觸發讀時對帳）、`MarkStaleOnPlanReopen`。
  - [ ] 於 `application/plan/service.go` 之 `RecordAnswer` Reopen 路徑（`applied → clarifying`）呼叫 `MarkStaleOnPlanReopen`。
  - [ ] `adapters/agentbridge/plan_handoff_renderer.go` 新增 `RenderPlanHandoff`，完整覆蓋 5 種 Agent 模板（`claude_code`/`codex`/`gemini_cli`/`cursor`/`custom_mcp`），僅輸出環境變數佔位符。
  - [ ] 新增 `stage2_delegation_handlers.go`、更新 `stage2_routes.go`、`stage2_plan_handlers.go`（`workspace/overview` 回傳 `delegation_status`/`delegation_sync_degraded`/節點進度）、`adapters/authz/stage2_action_rules.go`（排除 `platform_admin` 與 `auditor`）與 `cmd/server/wire.go` 接線。
  - [ ] 測試：跨 BU 404、`platform_admin`/`auditor` 403、重複 409、Gate 未通過（含 `rejected`/`expired`/`stale`）422、5 種模板逐一驗收與零明文 `pat_` 掃描、既有 `Render(...)` golden 不變。
- **允許修改檔案**：`backend/internal/application/plan/delegation_service.go`, `backend/internal/application/plan/delegation_service_test.go`, `backend/internal/application/plan/service.go`, `backend/internal/adapters/agentbridge/plan_handoff_renderer.go`, `backend/internal/adapters/agentbridge/plan_handoff_renderer_test.go`, `backend/internal/adapters/httpapi/stage2_delegation_handlers.go`, `backend/internal/adapters/httpapi/stage2_delegation_handlers_test.go`, `backend/internal/adapters/httpapi/stage2_routes.go`, `backend/internal/adapters/httpapi/stage2_plan_handlers.go`, `backend/internal/adapters/authz/stage2_action_rules.go`, `backend/cmd/server/wire.go`
- **禁止修改檔案**：`domain/`、`application/agentbridge/`、`adapters/mcp/`、`adapters/postgres/`、`migrations/`、既有 `Render(...)` 實作與 golden 檔、`frontend/`。
- **建議 Builder Tier**：`high`
- **自動化驗收指令**：`PATH="/opt/homebrew/bin:$PATH" bash -c 'cd backend && go test -race ./internal/domain/plan/... ./internal/application/plan/... ./internal/adapters/httpapi/... ./internal/adapters/agentbridge/... ./internal/adapters/authz/... -count=1'`
- **對應驗收標準**：AC-1, AC-4

### M4: Plan 層 MCP 工具與 ACL（高風險權限，獨立切片）
- **目標**：新增 `plan.read_spec`、`plan.read_changes`，實作完整資料契約與嚴格隔離（BU、`visibility_group`/`source_groups`、委派擁有者）。
- **前置依賴**：M3
- **子任務**：
  - [ ] `domain/agent/profile.go` 只新增 `ToolPlanReadSpec`、`ToolPlanReadChanges`、`ToolPlanStartBuild`、`ToolPlanSubmitEvidence` 四個工具名常數，不改既有 6 個工具常數。
  - [ ] `application/agentbridge/service.go` 注入 `plandelegation` port（於 `wire.go` 接線），不 import `application/plan`。
  - [ ] `application/agentbridge/mcp_read_plan.go` 實作 `PlanReadSpec`、`PlanReadChanges`（含首次 `base_snapshot_version=0` 全量 `added`、Reopen `is_stale=true`、跨版本欄位差異比對）與 `PlanStartBuild`、`PlanSubmitEvidence`（驗證有效委派擁有者、`mcp:write` scope、禁止 `auditor`/`platform_admin`、`node_id ∈ applied_node_ids`）。
  - [ ] `adapters/mcp/server.go` 註冊四個 Plan 層工具與 JSON Schema。
  - [ ] 測試：內容正確性測試（首次無前版、重新套用 diff、Reopen `is_stale`、`plan.start_build` → `building`、多節點 `plan.submit_evidence` 全部完成才 `delivered`）；負向 ACL 測試（非擁有者、無委派、`revoked`、跨 BU、`visibility_group`/`source_groups` 不符、`platform_admin` 403、`auditor` 寫入 403、錯誤不洩漏 Plan 存在性）；既有 6 工具與 `auditor` 讀取 `promise.read` 回歸不變。
- **允許修改檔案**：`backend/internal/domain/agent/profile.go`, `backend/internal/application/agentbridge/service.go`, `backend/internal/application/agentbridge/mcp_read_plan.go`, `backend/internal/application/agentbridge/mcp_read_plan_test.go`, `backend/internal/adapters/mcp/server.go`, `backend/internal/adapters/mcp/plan_tools_test.go`, `backend/cmd/server/wire.go`
- **禁止修改檔案**：`application/plan/`、`mcp_write_goal.go`、`mcp_write_evidence.go`、`adapters/httpapi/`、`wire.go` 的路由白名單、既有 6 個工具的實作。
- **建議 Builder Tier**：`high`
- **自動化驗收指令**：`PATH="/opt/homebrew/bin:$PATH" bash -c 'cd backend && go test -race ./internal/adapters/mcp/... ./internal/adapters/httpapi/... -run "Test.*Plan|Test.*MCP" -count=1 && go test -race ./internal/application/agentbridge/... -count=1'`
- **對應驗收標準**：AC-2

### M5: 狀態連動、故障對帳恢復與後端 E2E
- **目標**：`goal.start` 與 `taskrun.submit_evidence` 自動推進委派狀態（全部節點完成才 `delivered`），補齊故障注入與讀時對帳恢復及完整 E2E。
- **前置依賴**：M4
- **子任務**：
  - [ ] `application/plan/delegation_advancer.go` 實作 `StateAdvancer` 與 `Reconciler`（區分合法略過 vs 異常寫入失敗；`ExpectedVersion` 樂觀鎖重試一次；失敗記錄 `sync_error`；讀時對帳依 `TaskRun` 事件自動恢復並補稽核事件）。
  - [ ] 在 `mcp_write_goal.go`、`mcp_write_evidence.go` 僅加入 `StateAdvancer` hook 呼叫（不改既有驗證與錯誤語意），於 `wire.go` 接線。
  - [ ] `internal/e2e/plan_delegation_flow_test.go`：單節點與多節點 Plan 委派 → `plan.read_spec` → `goal.start`（`building`）→ 部分 `submit_evidence`（仍 `building`）→ 全部 `submit_evidence`（`delivered`），驗證 `verify-chain`。
  - [ ] 故障注入與邊界測試：模擬推進寫入失敗時原 MCP 寫入仍成功且記錄 `sync_error`，故障解除後讀取委派觸發對帳自動恢復狀態與 hash chain 一致；Reopen 後標記 `stale` 並可刷新快照讀取 `plan.read_changes`。
- **允許修改檔案**：`backend/internal/application/plan/delegation_advancer.go`, `backend/internal/application/plan/delegation_advancer_test.go`, `backend/internal/application/agentbridge/mcp_write_goal.go`, `backend/internal/application/agentbridge/mcp_write_evidence.go`, `backend/cmd/server/wire.go`, `backend/internal/e2e/plan_delegation_flow_test.go`
- **禁止修改檔案**：Gate 規則相關檔（除非 M1 Spike 後經使用者核准）、`domain/`、`migrations/`、`adapters/mcp/server.go`、`frontend/`。
- **建議 Builder Tier**：`high`
- **自動化驗收指令**：`PATH="/opt/homebrew/bin:$PATH" bash -c 'cd backend && go test -race ./internal/application/plan/... ./internal/application/agentbridge/... ./internal/e2e/... -count=1'`
- **對應驗收標準**：AC-3

### M6: 前端委派卡片、首次引導與即時狀態顯示
- **目標**：`PlanWorkbench` 顯示委派卡片與首次引導，Sidebar `Plans` 與 `Projects` 卡片即時顯示委派實作狀態（含頁面保持開啟時自動刷新）。
- **前置依賴**：M3（API 契約確定後可用 mock 與 M4/M5 並行）
- **子任務**：
  - [ ] `types/api.ts` 與 `stage2/api.ts` 新增 eligibility、委派、overview 委派狀態型別與 API 呼叫。
  - [ ] 新增 `DelegationCard.tsx`：不合資格顯示原因（`gate_pending` 顯示「待簽核完成後可委派」）；首次未設偏好或無啟用中 PAT 時顯示引導並透過 `onSelectView('agent')` 一鍵跳轉；合資格時顯示委派按鈕、MCP 片段、一鍵複製啟動指令、節點完成進度與 `sync_degraded` 警示。
  - [ ] `WorkspaceShell.tsx`：`activePlans` 過濾保留已委派（`delegated`/`building`/`delivered`/`stale`）之 `applied` Plan；頁面保持開啟且有進行中委派時啟用 15 秒低頻輪詢＋視窗 `visibilitychange`/`focus` 自動刷新。
  - [ ] `PlansListView.tsx` 與 `BuOverviewCards.tsx` 顯示「已委派／Agent 實作中／已交付／已過期」。
  - [ ] `humanize.ts` 新增狀態與錯誤文案。
  - [ ] Playwright：`e2e/plan-agent-handoff.spec.ts` 覆蓋未通過 Gate 鎖定、首次引導跳轉、建立委派複製指令、頁面不含 `pat_`、以及外部 MCP 更新狀態後頁面保持開啟自動更新顯示。
- **允許修改檔案**：`frontend/src/stage2/DelegationCard.tsx`, `frontend/src/stage2/PlanWorkbench.tsx`, `frontend/src/stage2/WorkspaceShell.tsx`, `frontend/src/stage2/PlansListView.tsx`, `frontend/src/stage2/BuOverviewCards.tsx`, `frontend/src/stage2/humanize.ts`, `frontend/src/stage2/api.ts`, `frontend/src/types/api.ts`, `frontend/e2e/plan-agent-handoff.spec.ts`
- **禁止修改檔案**：既有個人 Agent 銜接頁、`backend/`、其他 stage2 元件、既有 e2e spec。
- **建議 Builder Tier**：`default`
- **自動化驗收指令**：`cd frontend && npm run typecheck && npm run build && npm run test:e2e -- e2e/plan-agent-handoff.spec.ts`
- **對應驗收標準**：AC-3, AC-4

### M7: 全倉回歸與 BDD 追蹤
- **目標**：整合驗證，確認 `.feature` 規格與自動化測試的對應完整，無任何回歸或明文 PAT 洩漏。
- **前置依賴**：M1–M6
- **子任務**：
  - [ ] 執行全倉驗證腳本與前端完整檢查（需先啟動 Postgres 54329）。
  - [ ] 核對 `docs/bdd/plan-agent-handoff.feature` 每個 scenario 皆有 `@bdd-scenario` 綁定測試。
  - [ ] 確認 golden 與 `001` migration hash 測試通過。
  - [ ] 以 grep 掃描新增程式碼、測試輸出與 fixture，確認無 `pat_` 明文。
- **允許修改檔案**：僅限修正前述里程碑遺漏的追蹤標記與文件，不新增功能。
- **禁止修改檔案**：所有業務邏輯檔。
- **建議 Builder Tier**：`fast`
- **自動化驗收指令**：`bash scripts/verify-phase.sh && cd frontend && npm run typecheck && npm run build && npm run test:e2e`
- **對應驗收標準**：AC-5

## 平行工作軌與風險控管

### 平行工作軌

| 軌道 | 順序 | 備註 |
|---|---|---|
| 後端 | M1（先做 R1 Spike）→ M2 → M3 → M4 → M5 | M4 在 M3 的 port 穩定後可與 HTTP 部分平行 |
| 前端 | M6 | M3 API 契約確定後，以 mock 並行 |
| 匯流 | M7 | 所有軌道完成後 |

### 風險表

| # | 風險 | 影響 | 對策 |
|---|---|---|---|
| R1 | 低風險草稿無 Gate2、高風險工程草稿僅 Gate1，但 `goal.start` 要求 Active Gate2 | 委派後 Agent 無法開始 | 提前至 M1 第一子任務做 Spike；若需改 Gate 規則，停下由使用者決定 |
| R2 | Gate 判定用「無 pending」會被 rejected / expired / stale 繞過 | 未通過的 Plan 被委派 | 以「全部為通過態」判定，M1 與 M3 有負向測試 |
| R3 | `application/agentbridge` 與 `application/plan` 循環 import | 編譯失敗、違反分層 | 只透過 `ports/plandelegation`，於 `wire.go` 注入 |
| R4 | 狀態推進異常或事件版本衝突導致 Plan 停在舊狀態 | 違反 AC-3 自動更新 | 區分合法略過 vs 異常失敗；記錄 `sync_error` + 讀時對帳自動恢復 + UI `sync_degraded` 提示 |
| R5 | Reopen 後委派與規格不同步 | Agent 讀到舊規格 | Reopen 標記 `stale`（不自動撤銷），重新套用後可刷新快照並以 `plan.read_changes` 讀差異 |
| R6 | 改動破壞 golden 或 `001` migration hash | 既有測試失敗 | 只新增 `RenderPlanHandoff` 與 `007`；M2、M3、M7 跑回歸 |
| R7 | PAT 明文洩漏於片段、日誌、前端 | 資安事故 | 5 種模板僅輸出環境變數佔位符；`ContainsPlaintextPAT` 與 `pat_` 掃描測試 |
| R8 | 權限洩漏（跨 BU、`platform_admin`、非擁有者）或破壞 `auditor` 唯讀相容 | 資料外洩或回歸失敗 | M4 獨立切片，負向 ACL 測試涵蓋且保留 `auditor` 讀 `promise.read` 回歸測試 |
| R9 | Sidebar `activePlans` 過濾移除已委派 Plan 或頁面開啟未刷新 | 狀態不可見 | M6 調整過濾＋15 秒輪詢與 focus 刷新，Playwright 覆蓋 |
| R10 | Postgres 測試庫（54329）未啟動 | DB 測試與 E2E 無法執行 | 驗收前先啟動，未執行項目一律標「待驗證」 |
