# Handoff: plan-agent-handoff-p3 (M3 Application、5 種 Plan 交接模板與 Stage 2 HTTP 端點)

M3 第 3 輪依 `review-p3-r2.md` 修正僅剩的 1 項阻塞（Plan 交易級排他鎖與雙向並發交錯時序測試）並推送至遠端，目前頂端 SHA 為 `46a4e04b7ca110be64ef9eede5f2698af6bc3524`。

## 目前狀態（階段識別）
- **Phase**: `plan-agent-handoff-p3`
- **Branch**: `feat/plan-agent-handoff-p3-app-http-handoff`（已推送至 `origin/feat/plan-agent-handoff-p3-app-http-handoff`）
- **Base Tag**: `plan-agent-handoff-base-v3`（`227e6d8577526a94b8729a9fa8119d5d7db465d1`）
- **Head SHA**: `46a4e04b7ca110be64ef9eede5f2698af6bc3524`（r1 受審 SHA：`49f5e645f8db381bdde8a3c7099367831625fdd6`；r2 受審 SHA：`80004271d4f40e64758f13f776d2b9c160a2893b`）
- **Worktree**: `/Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M3-App---HTTP-Handoff-Builder-self-537bdcc6`

## 第 3 輪修正摘要（對應 review-p3-r2.md）
1. **Plan 交易級排他鎖（唯一阻塞）**：
   - `backend/internal/application/plan/delegation_service.go` 新增 `type PlanTxLocker func(ctx context.Context, buID, planID string) error` 與 `(*DelegationService).WithPlanTxLocker`，並於 `CreateOrRefreshDelegation` 之 `WithinTx` 第一步呼叫 `s.lockPlan(txCtx, buID, trimmedPlanID)` 後才讀取 Plan、評估資格與建立／刷新委派。
   - `backend/internal/application/plan/service.go` 新增 `(*Service).WithPlanTxLocker`，並於 `AnswerQuestion` 之 `WithinTx` 第一步呼叫 `s.lockPlan(txCtx, cmd.BUID, p.ID)` 後才更新 Plan 與執行 `onPlanReopen`。
   - `backend/cmd/server/wire.go` 建立 PostgreSQL 交易級排他鎖 closure（`pgxdb.Executor(txCtx, pool).Exec(txCtx, "SELECT pg_advisory_xact_lock(hashtext($1))", "plan:"+buID+":"+planID)`）並同時注入 `planSvc` 與 `delegationSvc`，於交易提交或回滾時自動釋放，徹底消除 `READ COMMITTED` 下 Reopen 與建立委派交錯競態。
   - `backend/internal/application/plan/delegation_service_test.go` 新增 `TestDelegationService_ConcurrentCreateAndReopen_SerializedByPlanTxLocker`（以無全域鎖的 `concurrentTxManager` 搭配交易級 `memPlanTxLocker` 與 channel 明確控制交錯時序），驗證：
     - **時序 A（Reopen 先鎖）**：`CreateOrRefreshDelegation` 阻塞於鎖上，Reopen 提交 `applied → clarifying` 釋放鎖後，建立流程讀到 `clarifying` 並回傳 422（`plan_not_applied`），不建立委派。
     - **時序 B（Create 先鎖）**：Reopen 阻塞於鎖上，建立流程提交 `delegated` 釋放鎖後，Reopen 取得鎖將 Plan 改為 `clarifying` 並將剛建立之委派標記 `stale`（且依序寫入 `PlanDelegated`、`PlanDelegationMarkedStale` 兩筆事件）。

## 第 2 輪修正摘要（對應 review-p3-r1.md）
1. **Shell 引號安全（阻塞 1）**：`backend/internal/adapters/agentbridge/plan_handoff_renderer.go` 全面以 `posixShellQuote(...)` 包裹 Claude、Codex、Gemini、Cursor（並將 comment 中的 `\r`/`\n` 轉為空白避免斷行逸出）與 Custom MCP 指令之動態參數（`title`/`prompt`、`bu_id`、`plan_id`、`endpoint`），移除所有 Go `%q` shell 拼字；`plan_handoff_renderer_test.go` 補上 `TestRenderer_RenderPlanHandoff_ShellInjectionSafe` 驗證 `$(rm -rf /)`、`` `id` ``、`'quoted'` 與含換行標題皆安全包裹。
2. **交易內一致性檢查（阻塞 2）**：`backend/internal/application/plan/delegation_service.go` 將 `CreateOrRefreshDelegation` 之讀取 Plan、檢核 `CheckGroupAccess`、`ListAllGateStatesForPlan`、`EvaluateEligibility`、解析 `applied_node_ids`/節點快照、建立／刷新委派與寫入事件全數收斂至同一個 `txManager.WithinTx` 內；`delegation_service_test.go` 補上 `TestDelegationService_CreateOrRefresh_RejectsReopenedPlanInsideTx` 驗證交易前 `applied` 但交易內已 Reopen 為 `clarifying` 時回傳 422（`plan_not_applied`）且不建立委派。
3. **交易提交前完成 RenderPlanHandoff（阻塞 3）**：`CreateOrRefreshDelegation` 於 `WithinTx` 回傳 `nil` 提交前呼叫 `RenderPlanHandoff`，失敗即自動回滾委派、快照與事件；`delegation_service_test.go` 補上 `TestDelegationService_CreateOrRefresh_RendererFailureRollsBackAndAllowsRetry`（含明文 `pat_` endpoint、注入失敗 renderer 與 `stale` 刷新失敗）驗證不殘留紀錄且重試不會變 409。
4. **`auditor` 資格查詢回 403（阻塞 4）**：`stage2_delegation_handlers.go` `handleGetPlanDelegationEligibility` 改用 `authorizeDelegationWrite`、`delegation_service.go` `CheckEligibility` 改用 `validateDelegationWritePrincipal`，對齊 BDD `PAH_UC1_4` 對 `auditor` 回傳 403 Forbidden；同步更新 `stage2_delegation_handlers_test.go` 與 `delegation_service_test.go` 斷言。
5. **Reopen 失敗原子回復測試（建議 5）**：`delegation_service_test.go` 新增 `rollbackPlanRepo` 納入 `MemTxManager`，並於 `TestDelegationService_ReopenRollbackOnFailure` 驗證委派更新失敗或 `EventStore.Append` 失敗時，Plan 與所有委派及事件皆原子性回滾不變。

## 變更摘要與已做的決定（關鍵決定理由）
- `backend/internal/adapters/agentbridge/plan_handoff_renderer.go` & `plan_handoff_renderer_test.go`：
  - 新增 `PlanHandoffInput`、`PlanHandoffPackage` 與 `(*Renderer).RenderPlanHandoff`，復用既有 `TemplateRegistry` 產出 `ConfigFileName` 與僅含環境變數佔位符（`${SDLC_AGENT_PAT}` / `$SDLC_AGENT_PAT` / `${env:SDLC_AGENT_PAT}` / `SDLC_AGENT_PAT`）之 `ConfigSnippet`，並對齊 Plan 層 MCP 工作流產出 5 種 Agent（`claude_code`、`codex`、`gemini_cli`、`cursor`、`custom_mcp`）之 `CommandTemplate` 與 Markdown/JSON `WorkBrief`。
  - 嚴格以 `agent.ContainsPlaintextPAT` 擋下 endpoint、設定片段、指令範本與工作簡報中任何 `pat_` 明文，且完全未修改既有 `Render(...)` 與 `testdata/golden/*`。
- `backend/internal/application/plan/delegation_service.go` & `delegation_service_test.go`：
  - 依 Clean Architecture 於 `application/plan` 定義 `PlanHandoffRenderer` 介面與 `PlanHandoffPackage`/`PlanHandoffInput` DTO（避免 `application` 反向依賴 `adapters`），由 `cmd/server/wire.go` 之 `planHandoffRendererAdapter` 橋接。
  - 實作 `CheckEligibility`、`CreateOrRefreshDelegation`、`ListDelegations`、`MarkStaleOnPlanReopen` 與 `GetOverviewDelegationSummary`：
    - 跨 BU 與未通過 `Plan.CheckGroupAccess` 統一回傳 404 不洩漏 Plan 存在性；`platform_admin`／`agent` 一律 403；`auditor` 禁止查詢資格與建立委派（403，對齊 `PAH_UC1_4`）。
    - Gate 未通過（含 `pending`/`rejected`/`expired`/`stale`）或缺 Profile／PAT 時回傳 `DelegationIneligibleError`（422 並附 `reasons[]`）。
    - 從 `decisionRepo.ListNodes` 比對 `why_refs`（`SourceType=="plan"`）與 `node_drafts` `TargetNodeID` 解析去重排序的 `applied_node_ids`（空集合回 422）。
    - 同一 `(plan_id, owner_user_id)` 已有 `delegated`/`building` 委派回 409 Conflict；已有 `stale` 委派則執行 `RefreshSnapshot` 遞增 `SnapshotVersion`、清空舊節點進度、保存新 `SpecSnapshot` 並寫入 `PlanDelegationRefreshed`；新建委派寫入 v1 `SpecSnapshot` 與 `PlanDelegated` 稽核事件。
    - 寫入事件前透過 `eventStoreAppendDelegation` 查詢該 `plan_delegation` 聚合當前最大事件版本，避免 `SyncError` 或多事件交付後造成 `EventStore.Append` 版本漂移衝突。
    - `ListDelegations` 與 `GetOverviewDelegationSummary` 於 `reconciler != nil` 時對非終態委派觸發讀時對帳，對帳失敗不阻斷讀取並回傳 `sync_degraded=true`。
- `backend/internal/application/plan/service.go`：
  - 新增可選欄位 `onPlanReopen` 與 `WithPlanReopenHook`（nil 為安全 no-op），於 `AnswerQuestion` 觸發 `applied → clarifying` Reopen 時在同交易內呼叫 `MarkStaleOnPlanReopen`，將非終態委派標記 `stale` 並保留終態（`delivered`/`revoked`）委派不動。
- `backend/internal/adapters/authz/stage2_action_rules.go`：
  - 新增 `planDelegationActionRules`（`plan_delegation:read` 禁 `platform_admin`/`agent`；`plan_delegation:write` 禁 `platform_admin`/`auditor`/`agent`）並於 `init()` 註冊進 `defaultActionRules`，維持既有 `Stage2ActionRules()` 回傳 6 條不破壞既有 `stage2_action_rules_test.go`。
- `backend/internal/adapters/httpapi/stage2_delegation_handlers.go`、`stage2_delegation_handlers_test.go`、`stage2_routes.go`、`stage2_plan_handlers.go` & `backend/cmd/server/wire.go`：
  - 註冊並實作 `GET .../delegation-eligibility`、`POST .../delegations`（新建 201、刷新 `stale` 200）、`GET .../delegations`。
  - 先檢核角色（403）再檢核 BU 歸屬（跨 BU 回 404，避免 `authorizer.Allow` 對 `bu-*` 短路回 403）。
  - `stage2_plan_handlers.go` 新增 `WorkspacePlanSummaryItem` 結構並擴充 `delegation_status`、`delegation_sync_degraded`、`delegation_completed_nodes`、`delegation_total_nodes`。
  - `wire.go` 組裝 `PlanDelegationRepository`、`DelegationService`，掛接 `WithPlanReopenHook` 與 `Stage2HandlerConfig.DelegationSvc`。

## 已驗證項目（實測驗證結果）
- `PATH="/opt/homebrew/bin:$PATH" gofmt -l ...`（全部 4 個 r3 修改檔）：PASS（exit 0，無未格式化檔案）。
- `PATH="/opt/homebrew/bin:$PATH" bash -c 'cd backend && go test -race ./internal/domain/plan/... ./internal/application/plan/... ./internal/adapters/httpapi/... ./internal/adapters/agentbridge/... ./internal/adapters/authz/... ./cmd/server/... -count=1 && go vet ./internal/application/plan/... ./internal/adapters/httpapi/... ./internal/adapters/agentbridge/... ./internal/adapters/authz/... ./cmd/server/...'`：PASS（exit 0，`domain/plan` 1.144s、`application/plan` 1.168s、`adapters/httpapi` 33.039s、`adapters/agentbridge` 1.166s、`adapters/authz` 1.063s、`cmd/server` 2.224s、`go vet` 全數通過）。
- `git show -s --format=%B HEAD | git interpret-trailers --parse` & `git diff --check`：PASS（exit 0，正確解析 `Refs: plan-agent-handoff-plan-v1` 與 `Phase: plan-agent-handoff-p3`，工作區乾淨）。

## 未驗證項目與原因
- Plan 層 MCP 工具（`plan.read_spec`、`plan.read_changes`、`plan.start_build`、`plan.submit_evidence`）與 `StateAdvancer`/`Reconciler` 實作：屬 M4–M5 範圍，本階段未實作。
- 前端 UI 元件與 Playwright E2E：屬 M6–M7 範圍，本階段未實作。

## 下一步與驗證點
1. 進入 `plan-agent-handoff-p3` 第 3 輪唯讀審查（驗證 commit `46a4e04b7ca110be64ef9eede5f2698af6bc3524`）。
2. 審查通過後由整合者合併回 `feat/plan-agent-handoff` 並執行整合驗證（`chore(verify)`）。
3. 啟動 M4（Plan 層 MCP 工具）。

## 環境設定（來源）
- **Go 工具鏈**：`/opt/homebrew/bin/go`。
- **資料庫連線**：本機 PostgreSQL 16 於 `127.0.0.1:54329` 啟動中。

## 相關連結
- **規劃書**：`plan-agent-handoff-plan-v1` — [plan-agent-handoff-plan.md](file:///Users/eason/playground/project/ai-sdlc-team-platform/docs/plan/plan-agent-handoff-plan.md)
- **前階段交接紀錄**：[handoff-p2.md](file:///Users/eason/playground/project/ai-sdlc-team-platform-records/plan-agent-handoff/handoff-p2.md)
- **M3 變更檔案**：
  - [plan_handoff_renderer.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M3-App---HTTP-Handoff-Builder-self-537bdcc6/backend/internal/adapters/agentbridge/plan_handoff_renderer.go)
  - [plan_handoff_renderer_test.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M3-App---HTTP-Handoff-Builder-self-537bdcc6/backend/internal/adapters/agentbridge/plan_handoff_renderer_test.go)
  - [delegation_service.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M3-App---HTTP-Handoff-Builder-self-537bdcc6/backend/internal/application/plan/delegation_service.go)
  - [delegation_service_test.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M3-App---HTTP-Handoff-Builder-self-537bdcc6/backend/internal/application/plan/delegation_service_test.go)
  - [service.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M3-App---HTTP-Handoff-Builder-self-537bdcc6/backend/internal/application/plan/service.go)
  - [stage2_action_rules.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M3-App---HTTP-Handoff-Builder-self-537bdcc6/backend/internal/adapters/authz/stage2_action_rules.go)
  - [stage2_delegation_handlers.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M3-App---HTTP-Handoff-Builder-self-537bdcc6/backend/internal/adapters/httpapi/stage2_delegation_handlers.go)
  - [stage2_delegation_handlers_test.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M3-App---HTTP-Handoff-Builder-self-537bdcc6/backend/internal/adapters/httpapi/stage2_delegation_handlers_test.go)
  - [stage2_routes.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M3-App---HTTP-Handoff-Builder-self-537bdcc6/backend/internal/adapters/httpapi/stage2_routes.go)
  - [stage2_plan_handlers.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M3-App---HTTP-Handoff-Builder-self-537bdcc6/backend/internal/adapters/httpapi/stage2_plan_handlers.go)
  - [wire.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M3-App---HTTP-Handoff-Builder-self-537bdcc6/backend/cmd/server/wire.go)
