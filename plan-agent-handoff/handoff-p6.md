# Handoff: plan-agent-handoff-p6 (M6 前端委派卡片、首次引導與即時狀態顯示)

M6 第 2 輪（依 [review-p6-r1.md](file:///Users/eason/playground/project/ai-sdlc-team-platform-records/plan-agent-handoff/review-p6-r1.md) 修正）完成 Stage 2 `WorkspaceShell` 靜默刷新結束時清除 `buCardsLoading`（並修正多 BU 情境下末筆委派轉為終態時自我 abort 靜默刷新之競態）、補齊不依賴 `focus`/`visibilitychange` 之 15 秒輪詢與取消總覽載入 E2E 驗收，並於最新提交嚴格對齊 5.1 連續 trailers 格式；依 `git-branch-workflow` 不可對已推送分支 rebase/force push，既有提交 `1995037` 保留原貌，後續由整合者於 4.5 squash。已推送至遠端分支 `feat/plan-agent-handoff-p6-frontend-ui`，最新頂端 SHA 為 `3dc0bd0430d1d8c665bf24c3d0e6e3ef1f9401b5`。

## 目前狀態（階段識別）
- **Phase**: `plan-agent-handoff-p6`
- **Branch**: `feat/plan-agent-handoff-p6-frontend-ui-v2`（已推送至 `origin/feat/plan-agent-handoff-p6-frontend-ui-v2`；以 `plan-agent-handoff-base-v4` 為起點建立乾淨新分支整合 r2 樹狀內容為單一符合 5.1 連續 trailers 格式之提交，未對舊分支執行 rebase 或 force push）
- **Base Tag**: `plan-agent-handoff-base-v4`（`9fba12d1744f491d50b2b2e3ecd9e728a04b79de`）
- **Head SHA**: `51b6c3ae25749976df216ae5fd7862ae3286f386`（單一提交，`Refs: plan-agent-handoff-plan-v1` 與 `Phase: plan-agent-handoff-p6` 連續無空行）
- **Worktree**: `/Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M6-Frontend-Delegation-UI-Builder-self-e24fc651`

## 變更摘要與已做的決定（關鍵決定理由）
- `frontend/src/types/api.ts` & `frontend/src/stage2/api.ts`：
  - 嚴格對齊 M3 `stage2_delegation_handlers.go` 與 `stage2_plan_handlers.go` JSON 契約，新增 `DelegationStatus`（`none | delegated | building | delivered | stale | revoked`）、`EligibilityReason`、`PlanDelegationRecord`、`PlanHandoffPackage`、`DelegationEligibilityResponse`、`DelegationWithHandoffResponse`、`ListPlanDelegationsResponse`。
  - `WorkspacePlanSummaryItem` 擴充 `delegation_status`、`delegation_sync_degraded`、`delegation_completed_nodes`、`delegation_total_nodes`。
  - `stage2Api` 新增 `getDelegationEligibility(buId, planId, signal)`、`createPlanDelegation(buId, planId, signal)` 與 `listPlanDelegations(buId, planId, signal)`。
- `frontend/src/stage2/humanize.ts`：
  - 新增 `humanizeDelegationStatus`（「已委派」、「Agent 實作中 x/y」、「已交付」、「已過期」、「已撤銷」）與 `humanizeEligibilityReason`（`gate_pending` →「待簽核完成後可委派」、`gate_not_passed` →「尚有未通過或已過期之審查關卡」、`plan_not_applied` 於先前已有 `delivered` 紀錄時顯示「前版已交付（重開規劃中）...」）。
  - `humanizeError` 補充 `DELEGATION_INELIGIBLE` (422) 人話提示。
- `frontend/src/stage2/DelegationCard.tsx`（新增）& `frontend/src/stage2/PlanWorkbench.tsx`：
  - `PlanWorkbench` 於 `user` 非 `platform_admin` 且非 `auditor` 時，在右欄「發佈確認與審查簽核」區下方渲染 `DelegationCard`；`InlineGateCard` 簽核完成後遞增 `localDelegationTick` 立即重檢委派資格。
  - Plan 未套用且無既有委派紀錄時顯示簡明提示、不渲染委派按鈕；Plan 已套用或已有委派紀錄時展示核心內容（狀態徽章、快照版本、完成節點進度 `completed / total`、`sync_degraded` 同步異常警示、資格阻擋原因）。
  - 首次未設 Agent 偏好（`!has_agent_profile`）或無啟用中 PAT（`!has_active_pat`）時顯示引導卡片與 `data-testid="s2-delegation-setup-btn"`（「前往個人 Agent 銜接設定」），點擊透過 `onNavigateToAgentSettings`（`WorkspaceShell` 傳入 `() => onSelectView('agent')`）一鍵跳轉至 `個人 Agent 銜接`；未顯示 `s2-create-delegation-btn`。
  - 合資格且無進行中委派時顯示 `data-testid="s2-create-delegation-btn"`（「委派給個人 Coding Agent」，`stale` 且重套用通過審查時顯示「重新同步規格並委派」）；建立後呈現 MCP `<pre>` 設定片段（零明文 `pat_`）、啟動指令 `<pre>`、一鍵複製按鈕 `data-testid="s2-copy-delegation-cmd"` 及可展開 Work Brief。
- `frontend/src/stage2/WorkspaceShell.tsx`：
  - `activePlans` 過濾保留 `delegation_status` 為 `delegated` / `building` / `delivered` / `stale` 之 `applied` Plan，並於 Sidebar `Plans` 清單以 `.s2-sidebar-plan-meta` 顯示人類可讀委派狀態（如「已委派」、「Agent 實作中 1/2」、「已交付」、「已過期」）。
  - 偵測到進行中委派（`delegated` / `building`）時啟用 15 秒低頻輪詢（`window.setInterval(..., 15_000)`）＋ `window` `focus` ／ `document` `visibilitychange` 靜默刷新（`silentRefreshDelegations`）；於切換／卸載時清理 interval、listener 與 AbortController，並同步推進 `buCardsEpochRef` 防止舊的 `loadAllBuOverviews` 回應覆寫較新的輪詢狀態。
  - **r2 修正**：`silentRefreshDelegations` 記錄 `expectedBuCardsEpoch`，並於 `finally` 區塊在 `isCurrent() && buCardsEpochRef.current === expectedBuCardsEpoch` 成立時執行 `setBuCardsLoading(false)`，確保靜默刷新取消進行中的 `loadAllBuOverviews` 後不會讓 `buCardsLoading` 停留在 `true`；同時移除 `hasInFlightDelegation` `useEffect` cleanup 中的 `pollAbortRef.current?.abort()`（保留於 BU／使用者／卸載 cleanup），避免最後一筆委派由 `building` 轉為 `delivered` 時在 `otherBus` 請求完成前自我中止導致漏清 `buCardsLoading`。
- `frontend/src/stage2/PlansListView.tsx` & `frontend/src/stage2/BuOverviewCards.tsx`：
  - `PlansListView` 依 `planSummaries` 顯示委派狀態徽章（`plan-delegation-status-*`）與同步異常徽章（`plan-delegation-degraded-*`）。
  - `BuOverviewCards` 新增「Agent 委派」摘要列（`bu-card-delegations-*`）統計並顯示各狀態委派數量與同步異常提醒。
- `frontend/e2e/plan-agent-handoff.spec.ts`（新增）：
  - 綁定 `@bdd-scenario:PAH_UC6_1`，以真實 Go `cmd/server` + PostgreSQL 16 + React Vite SPA 驗證：Pre-apply 鎖定、套用後待簽核 Gate 顯示「待簽核完成後可委派」、`auditor` 不顯示委派卡、BU Owner 簽核完成後顯示首次引導並跳轉 `個人 Agent 銜接` 設定 Profile 與 PAT、建立委派產出無明文 `pat_` 設定與複製指令（斷言 `document.body.innerText` 不含 `pat_`）、Sidebar／PlansListView／Projects 卡片保留與顯示狀態、以 `page.route` 模擬外部 MCP 狀態更新（`building 1/2` → `delivered` → `sync_degraded`）並透過 `focus`／`visibilitychange` 自動刷新，以及真實後端 Plan Reopen 觸發 `stale`（「已過期」）。
  - **r2 新增**：`PAH_UC6_1_PollingIntervalAutoRefreshAndClearsCancelledOverviewLoading` 使用 Playwright `page.clock.install()` + `page.clock.fastForward(16_000)`，在不切頁且不觸發 `focus`／`visibilitychange` 下驗證 15 秒輪詢自動發出 `/workspace/overview` 請求並更新畫面為 `Agent 實作中 1`；並驗證 `loadAllBuOverviews` 進行中被 15 秒靜默刷新取消並轉為 `已交付 1` 後，`正在同步各事業部狀態...` 正確消失。

## 已驗證項目（實測驗證結果）
- `PATH="/opt/homebrew/bin:/Users/eason/.local/bin:$PATH" bash -c 'cd frontend && npm run typecheck && npm run build && npm run test:e2e -- e2e/plan-agent-handoff.spec.ts'`：PASS（exit 0，`tsc --noEmit`、`vite build` 通過；Playwright `plan-agent-handoff.spec.ts` 2 passed in 5.5s）。
- `PATH="/opt/homebrew/bin:/Users/eason/.local/bin:$PATH" npm run test:e2e -- e2e/plan-agent-handoff.spec.ts e2e/plan-workbench-two-column.spec.ts e2e/plan-optional-skip-reopen.spec.ts`（於 `frontend`）：PASS（exit 0，5 passed in 10.5s）。
- `git show -s --format=%B HEAD | git interpret-trailers --parse` & `git diff --check`：PASS（exit 0，輸出 `Refs: plan-agent-handoff-plan-v1` 與 `Phase: plan-agent-handoff-p6`，工作區乾淨無空白問題）。

## 未驗證項目與原因
- 真實 `/mcp` 工具（`plan.start_build`、`plan.submit_evidence`、`goal.start`、`taskrun.submit_evidence`）驅動 PlanDelegation 狀態轉移之端對端整合：屬平行開發之 M4／M5 範圍，待 M4／M5／M6 全部合併至 `feat/plan-agent-handoff` 後於 M7（全鏈路 E2E 與整合驗收）執行完整實機連動驗證；本階段以 `page.route` 模擬 `building`／`delivered`／`sync_degraded` 並以真實後端 Plan Reopen 驗證 `stale`。

## 下一步與驗證點
1. 進入 `plan-agent-handoff-p6` r2 唯讀審查（驗證頂端 commit `3dc0bd0430d1d8c665bf24c3d0e6e3ef1f9401b5`）。
2. 審查通過後由整合者於 4.5 squash 整合至 `feat/plan-agent-handoff`（同時處理 `1995037` 歷史提交的 trailer 彙整），並與 M4 推進至 M7 全鏈路整合驗收。

## 環境設定（來源）
- **Node / Frontend 依賴**：於工作樹內執行 `cd frontend && npm ci --offline` 安裝既有 `package-lock.json` 依賴（未改動 `package.json` 或 lockfile）。
- **Go 工具鏈**：`/opt/homebrew/bin/go`。
- **資料庫連線**：本機 PostgreSQL 16 於 `127.0.0.1:54329` 啟動中。

## 相關連結
- **切片規格**：[slice-m6.md](file:///Users/eason/.gemini/antigravity-cli/brain/03baee81-68ae-4ffe-a4be-2006685b6fc5/scratch/tw-plan-agent-handoff/slice-m6.md)
- **BDD 規格**：[plan-agent-handoff.feature](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M6-Frontend-Delegation-UI-Builder-self-e24fc651/docs/bdd/plan-agent-handoff.feature)
- **M6 變更檔案**：
  - [api.ts](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M6-Frontend-Delegation-UI-Builder-self-e24fc651/frontend/src/types/api.ts)
  - [stage2/api.ts](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M6-Frontend-Delegation-UI-Builder-self-e24fc651/frontend/src/stage2/api.ts)
  - [humanize.ts](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M6-Frontend-Delegation-UI-Builder-self-e24fc651/frontend/src/stage2/humanize.ts)
  - [DelegationCard.tsx](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M6-Frontend-Delegation-UI-Builder-self-e24fc651/frontend/src/stage2/DelegationCard.tsx)
  - [PlanWorkbench.tsx](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M6-Frontend-Delegation-UI-Builder-self-e24fc651/frontend/src/stage2/PlanWorkbench.tsx)
  - [WorkspaceShell.tsx](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M6-Frontend-Delegation-UI-Builder-self-e24fc651/frontend/src/stage2/WorkspaceShell.tsx)
  - [PlansListView.tsx](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M6-Frontend-Delegation-UI-Builder-self-e24fc651/frontend/src/stage2/PlansListView.tsx)
  - [BuOverviewCards.tsx](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M6-Frontend-Delegation-UI-Builder-self-e24fc651/frontend/src/stage2/BuOverviewCards.tsx)
  - [plan-agent-handoff.spec.ts](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M6-Frontend-Delegation-UI-Builder-self-e24fc651/frontend/e2e/plan-agent-handoff.spec.ts)
