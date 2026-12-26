# 交接紀錄：stage2-allwill-workspace-p8b

- 階段：`stage2-allwill-workspace-p8b`（Final Success Audit R1 B1／B2／B3 收尾修正）
- 分支：`feat/stage2-allwill-workspace-p8b`（已推送至 `origin`）
- 基準 SHA：`680ce9491bee9b3947f31a684a991be36ed977ff`
- 最新 SHA（R3）：`d31f8e73510ae1a55b1c4ff86036309f86354fe1`
- Worktree：`/Users/eason/playground/project/ai-sdlc-team-platform-p8b`

## 修正摘要
1. **B1（多 BU 結構化卡片總覽＋數值斷言）**：
   - 新增 `frontend/src/stage2/BuOverviewCards.tsx` 與 `stage2.css` 卡片樣式，並在 `WorkspaceShell.tsx` 登入後以獨立 `buCardsEpochRef`＋`AbortController` 平行載入所有授權 BU 的 `/workspace/overview`，在 `Projects` 頁面上方呈現 `workspace-bu-cards` 與各 BU 的 `workspace-bu-card-${bu.bu_id}`（含 Seller／Builder／Operations 統計與點擊切換 `activeBuId`）。
   - `frontend/e2e/stage2-workspace.spec.ts`（`S2_S05_1`）新增多 BU 帳號（`uria.buowner@example.com`）同時顯示 `bu-alpha` 與 `bu-beta` 卡片與數值斷言，並補上 `s2-block-seller`／`s2-block-builder`／`s2-block-operations` 數值斷言。
2. **B2（各 Plan 待簽 Gate 數＋重新開啟 Plan 隔離）**：
   - `backend/internal/application/plan/gate_mapping.go` 新增 `WithPlanIDBinding`，於 `apply.go` 開立高風險 Gate 時將權威 `plan_id` 寫入 `bindings["plan_id"]`（不改 `001` migration）。
   - `stage2_gate_handlers.go` 於 `inlineGateResponse` 輸出 `plan_id` 並支援 `GET /gates/inline?plan_id=<id>` 篩選；`stage2_plan_handlers.go` 於 `plans_summary.items` 新增 `pending_gate_count` 與 `pending_gate_ids`。
   - `PlansListView.tsx` 顯示 `plan-pending-gates-${p.plan_id}`；`PlanWorkbench.tsx` 移除記憶體 `appliedGateIds` 改呼叫 `listInlineGates(buId, plan.plan_id)`。
   - 新增同 BU 雙 Plan 隔離測試：`backend/internal/e2e/stage2_plan_isolation_test.go` 與 `frontend/e2e/stage2-plan-isolation.spec.ts`。
3. **B3（Docker Compose 真實入口資產與 Playwright Chromium 驗證）**：
   - `backend/internal/e2e/stage2_docker_compose_test.go`（`S2_S06_1`）解析 `index.html` 的 `/assets/*.js` 與 `/assets/*.css` 並 HTTP GET 驗證 HTTP 200 非空，且以本機 Node＋`@playwright/test` Chromium 連線真實 Compose Nginx URL 驗證登入後 `s2-workspace-shell`（暗黑背景 `rgb(14, 16, 21)`）、`workspace-bu-cards`、BU 切換、`s2-workspace-map` 與零 `console.error`／`pageerror`。

## 驗證結果（全部 exit 0）
- 後端：`go vet ./...` 與 `go test -race -count=1 ./internal/application/plan/... ./internal/adapters/httpapi/... ./internal/e2e/...` exit 0（含 `TestResolveGatePlanID_PrecedenceAndLegacyFallbacks`、`TestS2_PlanPendingGateCountAndIsolation`、`TestS2_LegacyPendingGateWithoutPlanBindingUpgradeCompatibility` 與 `TestS2_S06_1_DockerComposeStage2MigrationAPIAndSPA`）。
- 前端：`npm run typecheck`、`npm run build`、`npm run test:e2e` exit 0（11 passed，含 Stage 1、`race-isolation.spec.ts`、`stage2-plan-isolation.spec.ts`、`stage2-workspace.spec.ts`）。
- 檔案行數檢查：所有規範路徑檔案皆 `<= 700` 行，exit 0。

## R2 修正摘要（針對 review-p8b-r1.md）
1. **阻塞項（舊版未帶 `bindings["plan_id"]` 之 pending Gate 升級相容）**：
   - `backend/internal/ports/planstore/store.go`（`DecisionNodeSnapshot.WhyRefs`）與 `backend/internal/adapters/postgres/plan_repo.go`（`ListDecisionNodes` 讀取 `why_refs`）補齊目標節點證據載入。
   - `backend/internal/adapters/httpapi/stage2_gate_handlers.go` 新增 `resolveGatePlanID`（優先 `bindings["plan_id"]`，否則解析目標節點 `WhyReference` 的 `plan:<plan_id>` / `SourceType=="plan"`，最後必要時比對 `plan_node_drafts.target_node_id` 唯一對應 Plan ID，絕不回退回傳整個 BU Gates），並由 `stage2_plan_handlers.go` 傳入已載入的 `allNodes` 與 `plans` 共用同一解析邏輯。
   - `backend/internal/e2e/stage2_plan_isolation_test.go` 新增 `TestS2_LegacyPendingGateWithoutPlanBindingUpgradeCompatibility`（SQL 移除 `bindings['plan_id']` 模擬舊版資料，驗證 `workspace/overview` 計數與 `gates/inline?plan_id=<planA>`／`<planB>` 隔離），並新增 `backend/internal/adapters/httpapi/stage2_gate_handlers_test.go` 單元測試。
2. **建議項（非當前 BU 總覽失敗不卡在 `Loading...`）**：
   - `frontend/src/stage2/WorkspaceShell.tsx` 記錄 `buOverviewErrors: Record<string, string>` 並傳入 `onRetry`，`frontend/src/stage2/BuOverviewCards.tsx` 在無快取且 `!loading`（或該 BU 有錯誤）時顯示 `Failed to load` 錯誤訊息與 `Retry` 按鈕（以無巢狀 `<button>` 的 `<div role="button">` 卡片呈現）。

## R3 修正摘要（針對 review-p8b-r2.md）
1. **阻塞項（舊版 `drop_paying_customer` Gate 優先以 `plan_node_drafts` `operation='drop'` 歸屬下架 Plan B）**：
   - `backend/internal/ports/planstore/store.go` 新增 `DropPlanTargetLookup` 介面（`LookupUniqueDropPlanIDByTargetNode`），並於 `backend/internal/adapters/postgres/plan_repo_lookup.go` 實作查詢 `plan_node_drafts` 內 `operation = 'drop' AND target_node_id = $2` 且 `plans.status = 'applied'` 的唯一 Plan ID（無匹配或超過 1 筆歧義皆回傳空字串），並於 `plan_repo_test.go` 補上單元測試。
   - `backend/internal/adapters/httpapi/stage2_gate_handlers.go` 的 `resolveGatePlanID` 與 `buildInlineGatesWithScope` 對缺 `bindings["plan_id"]` 的 `drop_paying_customer` Gate 僅查詢 `DropPlanTargetLookup`／`buildUniqueDropPlanByTargetNodeID`，找不到或歧義時回傳空字串，絕不回退原節點 `WhyRefs` 的建節點 Plan A；非 `drop_paying_customer` Gate 維持 `bindings["plan_id"]` → `WhyRefs` → `plan_node_drafts.target_node_id` 順序。
   - `backend/internal/adapters/httpapi/stage2_gate_handlers_test.go` 與 `backend/internal/e2e/stage2_plan_isolation_test.go`（`TestS2_LegacyDropPayingCustomerGateAttributesToDropPlanNotCreatorPlan`）補齊「Plan A 建付費節點 A、Plan B 提出下架並剝除 `bindings['plan_id']`」反例回歸測試，驗證 `workspace/overview` 與 `gates/inline?plan_id=<planB>`／`<planA>` 皆正確歸屬 Plan B 且排除 Plan A。
2. **建議項（`BuOverviewCards.tsx` 已有快取時刷新失敗仍顯示錯誤與 Retry）**：
   - `frontend/src/stage2/BuOverviewCards.tsx` 在 `errMsg` 非空時（即使 `ov` 已有快取統計）保留統計卡片並顯示 `Refresh failed: ${errMsg}` 提示與 `Retry` 按鈕（`bu-card-error-${bu.bu_id}` / `bu-card-retry-${bu.bu_id}`）。
3. **R3 驗收結果（全部 exit 0）**：
   - 後端 `go vet ./...` 與 `go test -race -count=1 ./internal/application/plan/... ./internal/adapters/postgres/... ./internal/adapters/httpapi/... ./internal/e2e/...`：exit 0。
   - 前端 `npm run typecheck`、`npm run build`、`npm run test:e2e`（11 passed）：exit 0。
   - 檔案行數檢查（`<= 700` 行）：exit 0。
