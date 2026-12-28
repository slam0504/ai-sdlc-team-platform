# Handoff: plan-agent-handoff-p5 (M5 MCP 狀態連動推進器、讀時對帳恢復與後端 E2E 驗證)

M5 第 2 輪實作已依 `review-p5-r1.md` 修正所有阻塞與建議項目、通過無 `-skip` 之完整後端單元與 E2E（含 Docker Compose SPA）驗收，並推送至遠端 `feat/plan-agent-handoff-p5-advancer-e2e`（最新頂端 SHA：`15e25683452c896c8031bb417ead8b6d88bf5803`）。

## 目前狀態（階段識別）
- **Phase**: `plan-agent-handoff-p5`
- **Branch**: `feat/plan-agent-handoff-p5-advancer-e2e`（已推送至 `origin/feat/plan-agent-handoff-p5-advancer-e2e`）
- **Base Tag**: `plan-agent-handoff-base-v5`（`c30b324b624d0eb5d75e6da283fc8c208a348046`）
- **Head SHA**: `15e25683452c896c8031bb417ead8b6d88bf5803`（第 1 輪審查基準 `1f47f462482e207d80832f88684e3dca1c3712d4` + 第 2 輪修正 `15e25683452c896c8031bb417ead8b6d88bf5803`）
- **Worktree**: `/Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M5-Advancer---E2E-Builder-self-be3497b3`

## 整合者核定範圍擴充依據（對應 review-p5-r1.md 阻塞 2）
- 整合者（Host）於第 2 輪指示正式核定將 `backend/internal/application/agentbridge/service.go` 納入 M5 允許修改清單：僅限新增 `delegationAdvancer plandelegation.StateAdvancer` 欄位與 `WithDelegationAdvancer` setter，不改動既有 `NewService` 建構函式簽章與其他 MCP 工具驗證邏輯，以完成 `cmd/server/wire.go` 對 `mcp_write_goal.go` 與 `mcp_write_evidence.go` 的狀態推進器接線。

## 第 2 輪修正項目（對應 review-p5-r1.md）
1. **[阻塞 1] `OnEvidenceSubmitted` 補齊遺漏的開工進度與 `PlanDelegationBuildStarted` 事件**：
   - 於 `backend/internal/application/plan/delegation_advancer.go` 提取共用轉換輔助函式 `startNodeIfPending` 與 `completeNodeIfPending`，在 `OnEvidenceSubmitted` 同一交易內呼叫 `RecordNodeCompleted` 之前先檢查 `!slices.Contains(cur.StartedNodeIDs, trimmedNodeID) || cur.Status == domain.DelegationStatusDelegated`；若尚未記錄開工，先呼叫 `cur.MarkBuilding(trimmedNodeID, ts)` 並產生 `PlanDelegationBuildStarted` 稽核事件，再繼續 `RecordNodeCompleted`、`PlanDelegationNodeCompleted`（及 `PlanDelegationDelivered`）並清空 `SyncError`。
   - 於 `delegation_advancer_test.go` 新增 `TestDelegationAdvancer_OnEvidenceSubmittedBackfillsMissedStart`（單節點 `OnGoalStarted` 失敗記下 `sync_error` 後不經讀取對帳直接呼叫 `OnEvidenceSubmitted`，驗證 `started_node_ids`、`PlanDelegationBuildStarted` → `PlanDelegationNodeCompleted` → `PlanDelegationDelivered` 順序及 `sync_error` 清空；另覆蓋多節點部分節點補齊）。
   - 於 `plan_delegation_flow_test.go` 新增 Part C 真實 Postgres 觸發器故障注入案例：單節點委派在 `goal.start` 推進寫入失敗並記下 `sync_error` 後解除觸發器，**不先呼叫任何讀取對帳**直接呼叫 `taskrun.submit_evidence`，直接查 DB 確認 `status='delivered'`、`started_node_ids` 補齊、事件流為 `PlanDelegated` → `PlanDelegationBuildStarted` → `PlanDelegationNodeCompleted` → `PlanDelegationDelivered`、`sync_error` 為空，且 `verify-chain` 通過。
2. **[建議 4] E2E 在讀取對帳前直接查 DB 驗證寫入 hook 與冪等重播**：
   - 於 `plan_delegation_flow_test.go` 在 `goal.start` 與各階段 `taskrun.submit_evidence` 後、呼叫 `ListDelegations` / `workspace/overview` 之前，先直接以 `postgres.NewPlanDelegationRepository(env.pool).GetByID` 與 `postgres.NewEventStore(env.pool).ListAggregateEvents` 驗證資料庫狀態與事件已由寫入 hook 寫入；並以相同 `idempotency_key` 重播 `goal.start` 與 `taskrun.submit_evidence`，斷言版本與事件數量皆未重複增加。
3. **[阻塞 2] 補齊整合者核定 `service.go` 範圍依據**：見上節「整合者核定範圍擴充依據」。
4. **[阻塞 3] 備妥 worktree `frontend/node_modules` 並通過無 `-skip` 完整驗收**：
   - 已於 worktree 執行 `cd frontend && npm ci`（`node_modules` 已於 `.gitignore`，不產生未追蹤檔案），並以完整工具鏈執行**不帶 `-skip`** 之完整 M5 驗收指令（含 `TestS2_S06_1_DockerComposeStage2MigrationAPIAndSPA`）。

## 變更摘要與已做的決定（關鍵決定理由）
- `backend/internal/application/plan/delegation_advancer.go`：
  - 實作 `DelegationAdvancer`（`NewDelegationAdvancer`），同時滿足 `plandelegation.StateAdvancer` 與 `plandelegation.Reconciler` 介面，維持 `application/plan` 不反向依賴 `application/agentbridge` 的單向依賴邊界。
  - `OnGoalStarted` / `OnEvidenceSubmitted`：
    - 嚴格以 `d.OwnerUserID == ownerUserID` 查詢非終態委派，確保多擁有者提交互不連動。
    - `stale` / `delivered` / `revoked`、未包含 `nodeID` 或查無委派屬「合法不處理」，靜默回傳 `nil` 且不寫入 `sync_error`。
    - 查詢當前 `SpecSnapshot` 凍結時間（無快照時退回 `d.DelegatedAt`），略過早於凍結時間的舊紀錄。
    - `OnEvidenceSubmitted` 若發現該節點尚未記錄開工（`!slices.Contains(cur.StartedNodeIDs, trimmedNodeID) || cur.Status == domain.DelegationStatusDelegated`），於同交易內先補推 `MarkBuilding` 與 `PlanDelegationBuildStarted`，再記錄節點完成與 `PlanDelegationDelivered`。
    - 透過 `ExpectedVersion` 樂觀鎖推進狀態（遇 `ErrConflict` / `ConcurrencyConflictError` 重試 1 次），同交易內更新委派、清空 `SyncError` 並以 `EventStore.Append` 寫入稽核事件（`actor_role='agent'`、`actor_via='mcp'`、`actor_owner_user_id=ownerUserID`）。
    - 重試耗盡或寫入失敗時以獨立短交易最佳努力記錄 `sync_error` 並回傳錯誤供呼叫端記結構化警告日誌。
  - `ReconcileDelegation`：
    - 僅對 `delegated` / `building` 委派執行對帳，以當前快照 `CreatedAt`（或 `DelegatedAt`）為基準讀取 `EventStore` 內 `buID` 之 `GoalTaskRunStarted` 與 `TaskRunEvidenceSubmitted` 事件，僅採計 `OwnerUserID == d.OwnerUserID`、`NodeID ∈ d.AppliedNodeIDs` 且事件時間 `>= since`。
    - 當實際進度超前或 `d.SyncError != ""` 時，於交易內重讀最新委派、依序補推狀態（含 `CommitSHA` / `PRRef` / `Summary`）、清空 `SyncError` 並補寫稽核事件（樂觀鎖重試 1 次）；若對帳寫入本身失敗則回傳錯誤由 `DelegationService` 標記 `sync_degraded=true`。
- `backend/internal/application/agentbridge/service.go`、`mcp_write_goal.go`、`mcp_write_evidence.go`：
  - `Service` 僅新增 `delegationAdvancer plandelegation.StateAdvancer` 與 `WithDelegationAdvancer` setter（已由整合者核定納入 M5 範圍），維持 `NewService` 簽章與既有 Gate2 / TCA / 驗證邏輯完全不變。
  - `GoalStart` 與 `TaskRunSubmitEvidence` 於 `ExecuteIdempotent` 成功且 `!replay.Replayed` 後非侵入呼叫 `OnGoalStarted` / `OnEvidenceSubmitted`（使用 `replay.Response.NodeID` 與 `StartedAt`/`SubmittedAt`），推進錯誤僅以 `slog.WarnContext` 記錄，不影響原 MCP 成功回傳。
- `backend/cmd/server/wire.go`：
  - 建構 `appplan.NewDelegationAdvancer`（使用 `reentrantTxMgr`），接線至 `delegationSvc.WithReconciler(delegationAdvancer)` 與 `agentSvc.WithDelegationAdvancer(delegationAdvancer)`。
- `backend/internal/application/plan/delegation_advancer_test.go`：
  - 綁定 `@bdd-scenario:PAH_UC4_1`、`@bdd-scenario:PAH_UC4_2`、`@bdd-scenario:PAH_UC5_1`，驗證多節點推進與冪等、多擁有者隔離、快照時間截斷與合法略過、樂觀鎖重試成功／耗盡記錄 `sync_error`、EventStore 故障注入降級（`sync_degraded=true`）、讀時對帳自動恢復，以及 `OnEvidenceSubmitted` 直接補回遺漏開工進度與 `PlanDelegationBuildStarted` 事件。
- `backend/internal/e2e/plan_delegation_flow_test.go`：
  - 綁定 `@bdd-scenario:PAH_UC2_2`、`@bdd-scenario:PAH_UC2_3`、`@bdd-scenario:PAH_UC3_1`、`@bdd-scenario:PAH_UC4_1`、`@bdd-scenario:PAH_UC4_2`、`@bdd-scenario:PAH_UC5_1`、`@bdd-scenario:PAH_UC5_2`，對真實 `cmd/server` binary 與 PostgreSQL 16 驗證完整生命週期、寫入 hook 直接查 DB 驗證與冪等重播、故障注入讀時對帳與不經對帳直接送證補齊開工、Reopen `stale` 與快照刷新（`SnapshotVersion=2`）及 `verify-chain` 通過。

## 已驗證項目（實測驗證結果）
- **無 `-skip` 完整 M5 驗收**（Postgres 54329 + Docker Compose + Playwright Chromium，於最終 commit 前之最終程式碼實測）：
  ```bash
  PATH="/opt/homebrew/bin:/usr/local/bin:/Users/eason/.local/bin:$PATH" bash -c 'cd backend && go test -race ./internal/application/plan/... ./internal/application/agentbridge/... ./internal/e2e/... ./cmd/server/... -count=1 && go vet ./internal/application/plan/... ./internal/application/agentbridge/... ./internal/e2e/... ./cmd/server/...'
  ```
  - 結果：PASS（exit 0，`application/plan` 1.291s、`application/agentbridge` 1.241s、`internal/e2e` 43.191s 含 `TestS2_S06_1_DockerComposeStage2MigrationAPIAndSPA` 與全部 `TestPlanDelegationFlow_*`、`cmd/server` 2.192s、`go vet` 全數通過）。
- **MCP adapter 回歸**：`PATH="/opt/homebrew/bin:/usr/local/bin:/Users/eason/.local/bin:$PATH" bash -c 'cd backend && go test -race ./internal/adapters/mcp/... -count=1'`：PASS（2.791s）。
- **格式與工作區清潔檢查**：`gofmt -l`（全部 7 個變更檔）與 `git diff --check`、`git status --porcelain`：PASS（exit 0，無輸出）。
- **Commit trailer 驗證**：`git show -s --format=%B HEAD | git interpret-trailers --parse`：PASS（`Refs: plan-agent-handoff-plan-v1`、`Phase: plan-agent-handoff-p5`）。

## 未驗證項目與原因
- 無。所有指定測試（含 `TestS2_S06_1_DockerComposeStage2MigrationAPIAndSPA`、DB 寫入 hook 驗證與故障補回案例）皆於第 2 輪實測通過。

## 下一步與驗證點
1. 進入 `plan-agent-handoff-p5` 第 2 輪唯讀審查（受審 SHA：`15e25683452c896c8031bb417ead8b6d88bf5803`，基準 SHA：`c30b324b624d0eb5d75e6da283fc8c208a348046`）。
2. 審查通過後由整合者將 `feat/plan-agent-handoff-p5-advancer-e2e` 合併回整合分支。

## 環境設定（來源）
- **Go 工具鏈**：`/opt/homebrew/bin/go`。
- **Docker CLI**：`/usr/local/bin/docker`。
- **資料庫連線**：本機 PostgreSQL 16 於 `127.0.0.1:54329` 啟動中。
- **前端依賴**：worktree `frontend/node_modules` 已透過 `npm ci` 安裝（gitignored）。

## 相關連結
- **規劃書**：`plan-agent-handoff-plan-v1` — [plan-agent-handoff-plan.md](file:///Users/eason/playground/project/ai-sdlc-team-platform/docs/plan/plan-agent-handoff-plan.md)
- **第 1 輪審查紀錄**：[review-p5-r1.md](file:///Users/eason/playground/project/ai-sdlc-team-platform-records/plan-agent-handoff/review-p5-r1.md)
- **前階段交接紀錄**：[handoff-p4.md](file:///Users/eason/playground/project/ai-sdlc-team-platform-records/plan-agent-handoff/handoff-p4.md)
- **M5 變更檔案**：
  - [delegation_advancer.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M5-Advancer---E2E-Builder-self-be3497b3/backend/internal/application/plan/delegation_advancer.go)
  - [delegation_advancer_test.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M5-Advancer---E2E-Builder-self-be3497b3/backend/internal/application/plan/delegation_advancer_test.go)
  - [service.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M5-Advancer---E2E-Builder-self-be3497b3/backend/internal/application/agentbridge/service.go)
  - [mcp_write_goal.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M5-Advancer---E2E-Builder-self-be3497b3/backend/internal/application/agentbridge/mcp_write_goal.go)
  - [mcp_write_evidence.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M5-Advancer---E2E-Builder-self-be3497b3/backend/internal/application/agentbridge/mcp_write_evidence.go)
  - [wire.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M5-Advancer---E2E-Builder-self-be3497b3/backend/cmd/server/wire.go)
  - [plan_delegation_flow_test.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M5-Advancer---E2E-Builder-self-be3497b3/backend/internal/e2e/plan_delegation_flow_test.go)
