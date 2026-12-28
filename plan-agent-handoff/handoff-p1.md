# Handoff: plan-agent-handoff-p1 (M1 Domain 委派聚合與 BDD 規格)

M1 第 2 輪修正完成，已收斂 `RefreshSnapshot` 僅限 `stale` 狀態、Gate 通過態嚴格對齊 canonical `active` 並補齊測試與 commit trailers，目前頂端 SHA 為 `a2c4486acd500746a0cec0890bd5f9fd1f27b175`。

## 目前狀態（階段識別）
- **Phase**: `plan-agent-handoff-p1`
- **Branch**: `feat/plan-agent-handoff-p1-domain-bdd`
- **Base Tag**: `plan-agent-handoff-base-v1`（`75504f9454f4cded59b3f5320cc3712c80c40c63`）
- **Head SHA**: `a2c4486acd500746a0cec0890bd5f9fd1f27b175`（r1 受審 SHA：`c98aea1735c72d2429a938944d28737a99eaf233`）
- **Worktree**: `/Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M1-Domain-BDD-Builder-self-d85ace45`

## 變更摘要與已做的決定（關鍵決定理由）
- `docs/bdd/plan-agent-handoff.feature`: 定義 16 個 `@bdd-scenario`（涵蓋 UC-1 至 UC-6 與邊界條件）；r2 對齊 `PAH_UC1_1`/`PAH_UC1_3` 為 canonical `active` 並更新 `PAH_UC2_3` 為僅允許 `stale` 刷新。
- `backend/internal/domain/plan/delegation.go`: 實作 `PlanDelegation` 聚合根、`DelegationStatus` 狀態機（`delegated`/`building`/`delivered`/`stale`/`revoked`）與 `EvaluateEligibility` 純函式。
  - **關鍵決定 1（r1 修正）**：`RefreshSnapshot` 嚴格限定僅能在 `stale` 狀態執行（拒絕直接刷新 `delegated` 或其他非 `stale` 狀態且不改動任何欄位），嚴格遵守規劃書 `stale → delegated` 契約，避免略過 Reopen 生命週期。
  - **關鍵決定 2（r1 修正）**：`EvaluateEligibility` 僅將 canonical `gate.StateActive`（`"active"`）視為 Gate 通過態，移除虛構別名 `"approved"`，其餘非 `pending` 且非 `active` 狀態一律歸為 `gate_not_passed`，對齊 `backend/internal/domain/gate/types.go` 定義。
  - **關鍵決定 3**：`PlanDelegation` 維持獨立聚合，透過 `AppliedNodeIDs`/`StartedNodeIDs`/`CompletedNodeIDs` 追蹤多節點進度，僅在所有委派節點完成時才進入終態 `delivered`。
- `backend/internal/domain/plan/delegation_events.go`: 定義 7 種委派領域事件常數與 payload struct。
- `backend/internal/domain/plan/delegation_test.go`: 8 個頂層單元測試（含子測試共 21 個測試個案），綁定 11 個 `@bdd-scenario`，r2 新增驗證 `delegated` 拒絕 `RefreshSnapshot` 且欄位不變、及非 canonical `"approved"` Gate 狀態回傳 `gate_not_passed`。

## 已驗證項目（實測驗證結果）
- `PATH="/opt/homebrew/bin:$PATH" bash -c 'gofmt -l backend/internal/domain/plan/delegation*.go && cd backend && go test -race -v ./internal/domain/plan/... -run "Delegation|Eligibility" -count=1 && go vet ./internal/domain/plan/...'`：PASS（exit 0，8 個頂層測試全數通過、`gofmt -l` 無輸出、`go vet` 無錯誤）。
- `PATH="/opt/homebrew/bin:$PATH" bash -c 'cd backend && go test -race ./internal/domain/plan/... -count=1'`：PASS（exit 0，`internal/domain/plan` 全套件通過）。
- `git show -s --format=%B HEAD | git interpret-trailers --parse`：PASS（exit 0，正確讀出 `Refs: plan-agent-handoff-plan-v1` 與 `Phase: plan-agent-handoff-p1`）。
- `git diff --check`：PASS（exit 0）。

## 未驗證項目與原因
- Postgres Migration（`007_plan_delegation`）與 Repository／並行唯一索引持久化測試：屬 M2 範圍，待 M2 實作後於測試庫實測。
- Application 用例、5 種 Agent 交接模板 `RenderPlanHandoff` 與 Stage 2 HTTP API：屬 M3 範圍，本階段未實作。
- Plan 層 MCP 工具（`plan.read_spec`、`plan.read_changes`、`plan.start_build`、`plan.submit_evidence`）與 ACL 隔離、`goal.start`/`taskrun.submit_evidence` 狀態推進與讀時對帳：屬 M4–M5 範圍，本階段未實作。
- Frontend PlanWorkbench 委派卡片、首次引導與 Playwright E2E：屬 M6 範圍，本階段未實作。

## 下一步與驗證點
1. 進入 `plan-agent-handoff-p1` r2 唯讀審查（驗證 `a2c4486acd500746a0cec0890bd5f9fd1f27b175` 之 `RefreshSnapshot`、Gate `active` 對齊、commit trailers 與交接紀錄完整性）。
2. r2 審查通過後，由整合者依 5.2 格式 squash 合併回 `feat/plan-agent-handoff` 並執行整合驗證（`chore(verify)`）。
3. 啟動 M2（`007_plan_delegation` migration、`ports/plandelegation`、Postgres store 與記憶體 fake）。

## 環境設定（來源）
- **Go 工具鏈**：`/opt/homebrew/bin/go`（需將 `/opt/homebrew/bin` 置於 `PATH` 前端）。
- **資料庫／外部服務**：M1 為純記憶體領域層與單元測試，不需連線 Postgres DB 或啟動任何外部服務。

## 相關連結
- **規劃書**：`plan-agent-handoff-plan-v1` — [plan-agent-handoff-plan.md](file:///Users/eason/playground/project/ai-sdlc-team-platform/docs/plan/plan-agent-handoff-plan.md)（worktree 路徑：`docs/plan/plan-agent-handoff-plan.md`）
- **r1 審查紀錄**：[review-p1-r1.md](file:///Users/eason/playground/project/ai-sdlc-team-platform-records/plan-agent-handoff/review-p1-r1.md)
- **BDD 規格**：`docs/bdd/plan-agent-handoff.feature`
