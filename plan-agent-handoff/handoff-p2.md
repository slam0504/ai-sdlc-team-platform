# Handoff: plan-agent-handoff-p2 (M2 Persistence 與 Ports)

M2 第 2 輪（依 `review-p2-r1.md` 修正）實作完成，已補齊 `UpdateWithVersion` 之 BU 隔離、記憶體 fake BU 核對、跨 BU 更新拒絕測試與交易失敗回滾原子性測試，並推送至遠端，目前頂端 SHA 為 `2b1a5b348631d9d4050302377647b9c147b49b0d`。

## 目前狀態（階段識別）
- **Phase**: `plan-agent-handoff-p2`
- **Branch**: `feat/plan-agent-handoff-p2-persistence-ports`（已推送至 `origin/feat/plan-agent-handoff-p2-persistence-ports`）
- **Base Tag**: `plan-agent-handoff-base-v2`（`3c208f5803762b428fcefe0987b63d557cd1b298`）
- **Head SHA**: `2b1a5b348631d9d4050302377647b9c147b49b0d`（r1: `8f228274cc4db3bd8e563ffb8ef98a35977f47fd`）
- **Worktree**: `/Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M2-Persistence---Ports-Builder-self-d315b0a3`

## 變更摘要與已做的決定（關鍵決定理由）
- `backend/migrations/007_plan_delegation.up.sql` & `007_plan_delegation.down.sql`：
  - 建立 `plan_delegations`（含狀態/版本/非空陣列 CHECK 約束）、部分唯一索引 `uq_plan_delegations_active_owner ON plan_delegations (plan_id, owner_user_id) WHERE status NOT IN ('delivered', 'revoked')`、輔助索引 `(bu_id, plan_id, owner_user_id)` / `(bu_id, status)` / `GIN (applied_node_ids)`，以及 `plan_spec_snapshots`（`PRIMARY KEY (delegation_id, snapshot_version)`）。
  - 所有 DDL 採用 `IF NOT EXISTS`，`.down.sql` 依相依順序乾淨還原，確保重跑冪等且未修改 `001`–`006`。
- `backend/internal/ports/plandelegation/ports.go`：
  - 定義 `ErrNotFound`、`ErrConflict`、`ErrDuplicateActiveDelegation`、`VersionConflictError`（同時 `Unwrap` 為 `ErrConflict` 與 `*auditstore.ConcurrencyConflictError` 以相容 HTTP 409 RFC 9457 映射）。
  - 定義 `SpecSnapshot`、`SpecNodeSnapshot`、`Repository`（`UpdateWithVersion` 使用 `int64` 對齊 `PlanDelegation.Version`）、`SnapshotStore`、`GateStatusReader`、`StateAdvancer` 與 `Reconciler`，避免 `application/agentbridge` 與 `application/plan` 循環 import。
- `backend/internal/adapters/postgres/plan_delegation_repo.go`：
  - 透過 `pgxdb.Executor(ctx, r.pool)` 支援加入呼叫端交易（`TxFromContext`）或獨立執行於 pool。
  - `Create` 僅將 `uq_plan_delegations_active_owner` 之 SQLSTATE `23505` 轉為 `ErrDuplicateActiveDelegation`；`UpdateWithVersion` 依 `WHERE delegation_id = $1 AND bu_id = $2 AND version = $3` 更新，0 rows affected 時亦限定 `WHERE delegation_id = $1 AND bu_id = $2` 查詢目前版本，區分 `ErrNotFound`（含跨 BU）與 `ErrConflict`。
  - `ListAllGateStatesForPlan` 查詢 `gate_decisions_projection` 中 `bindings->>'plan_id' = $2`，或 `bindings->>'plan_id'` 為空時回退檢查 `decision_nodes_projection.why_refs` 含 `plan:$2` / `{SourceType:"plan", SourceID:$2}` 的**全部** Gate 狀態（涵蓋 `pending`/`active`/`rejected`/`expired`/`stale`/`superseded`），絕不以 `pending` 過濾。
- `backend/internal/testutil/memstores_plandelegation.go`：
  - 實作線程安全之 `MemPlanDelegationRepo`（實作 `Repository`、`SnapshotStore`、`GateStatusReader` 與 `RollbackTarget.Snapshot()`），具非終態部分唯一索引檢查、BU 隔離（`UpdateWithVersion` 亦核對 `cur.BUID == d.BUID`）與樂觀鎖，並可串接 `MemGateRepo`/`MemDecisionRepo` 或直接 seed Gate 狀態。
- `backend/internal/adapters/postgres/plan_delegation_repo_test.go`：
  - 覆蓋 `007` up/down 冪等、交易內整合 `EventStore.Append` 與 `VerifyHashChain`、交易失敗回滾原子性（`TestPlanDelegationRepository_TxRollbackAtomicity` 驗證委派／快照／事件三者全數回滾）、CRUD/樂觀鎖衝突、跨 BU `UpdateWithVersion` 拒絕（Postgres 與 `MemPlanDelegationRepo` 皆回傳 `ErrNotFound` 且不改動原 BU 資料）、Snapshot v1/v2、全 6 種 Gate 狀態讀取、12 goroutine 同擁有者競態僅 1 筆成功（其餘回 `ErrDuplicateActiveDelegation`）與 6 位不同擁有者並行皆成功，以及 `MemPlanDelegationRepo` 對等驗證。

## 已驗證項目（實測驗證結果）
- `PATH="/opt/homebrew/bin:$PATH" bash -c 'gofmt -l backend/internal/adapters/postgres/plan_delegation_repo*.go backend/internal/testutil/memstores_plandelegation.go && cd backend && go vet ./internal/adapters/postgres/... ./internal/ports/... ./internal/testutil/...'`：PASS（exit 0，`gofmt -l` 無輸出、`go vet` 無錯誤）。
- `PATH="/opt/homebrew/bin:$PATH" bash -c 'cd backend && go test -race ./internal/adapters/postgres/... ./internal/ports/... ./migrations/... ./internal/testutil/... -count=1'`：PASS（exit 0，`postgres` 7.509s、`migrations` 1.888s、`testutil` 1.084s、`testutil/httpharness` 2.007s、`ports` 無測試檔）。
- `PATH="/opt/homebrew/bin:$PATH" bash -c 'cd backend && go test -race -v ./internal/adapters/postgres/... -run "TestPlanDelegation|TestMemPlanDelegation" -count=1'`：PASS（exit 0，7 個 Postgres/Mem 測試全數通過，2.810s，含 `TestPlanDelegationRepository_TxRollbackAtomicity` 與跨 BU 更新拒絕測試）。
- `git show -s --format=%B HEAD | git interpret-trailers --parse` & `git diff --check plan-agent-handoff-base-v2..HEAD`：PASS（exit 0，正確解析 `Refs: plan-agent-handoff-plan-v1` 與 `Phase: plan-agent-handoff-p2`）。

## 未驗證項目與原因
- Application 用例（`CheckEligibility`、`CreateOrRefreshDelegation`、`MarkStaleOnPlanReopen`）、5 種 Agent 模板 `RenderPlanHandoff` 與 Stage 2 HTTP 端點：屬 M3 範圍，本階段未實作。
- Plan 層 MCP 工具（`plan.read_spec`、`plan.read_changes`、`plan.start_build`、`plan.submit_evidence`）與 `StateAdvancer`/`Reconciler` 實作：屬 M4–M5 範圍，本階段未實作。
- 前端元件與 Playwright E2E：屬 M6–M7 範圍，本階段未實作。

## 下一步與驗證點
1. 進入 `plan-agent-handoff-p2` 第 2 輪唯讀審查（驗證 commit `2b1a5b348631d9d4050302377647b9c147b49b0d` 之 `UpdateWithVersion` BU 隔離修正、跨 BU 拒絕測試與交易回滾原子性測試）。
2. 審查通過後由整合者 squash 合併回 `feat/plan-agent-handoff` 並執行整合驗證（`chore(verify)`）。
3. 啟動 M3（Application 用例、5 種 Plan 交接模板與 Stage 2 HTTP 端點）。

## 環境設定（來源）
- **Go 工具鏈**：`/opt/homebrew/bin/go`（執行時將 `/opt/homebrew/bin` 置於 `PATH` 前端）。
- **資料庫連線**：本機 PostgreSQL 16 已於 `127.0.0.1:54329` 啟動（預設 `TEST_DATABASE_URL=postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable`，`testutil.NewTestDB` 與 `migrations_test.go` 各建立隔離 schema 並於 cleanup 刪除）。

## 相關連結
- **規劃書**：`plan-agent-handoff-plan-v1` — [plan-agent-handoff-plan.md](file:///Users/eason/playground/project/ai-sdlc-team-platform/docs/plan/plan-agent-handoff-plan.md)
- **前階段交接紀錄**：[handoff-p1.md](file:///Users/eason/playground/project/ai-sdlc-team-platform-records/plan-agent-handoff/handoff-p1.md)
- **M2 變更檔案**：
  - [007_plan_delegation.up.sql](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M2-Persistence---Ports-Builder-self-d315b0a3/backend/migrations/007_plan_delegation.up.sql)
  - [007_plan_delegation.down.sql](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M2-Persistence---Ports-Builder-self-d315b0a3/backend/migrations/007_plan_delegation.down.sql)
  - [ports.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M2-Persistence---Ports-Builder-self-d315b0a3/backend/internal/ports/plandelegation/ports.go)
  - [plan_delegation_repo.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M2-Persistence---Ports-Builder-self-d315b0a3/backend/internal/adapters/postgres/plan_delegation_repo.go)
  - [plan_delegation_repo_test.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M2-Persistence---Ports-Builder-self-d315b0a3/backend/internal/adapters/postgres/plan_delegation_repo_test.go)
  - [memstores_plandelegation.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M2-Persistence---Ports-Builder-self-d315b0a3/backend/internal/testutil/memstores_plandelegation.go)
