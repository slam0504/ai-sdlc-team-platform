# 交接紀錄：stage2-allwill-workspace-p7（M7: AllWill 暗黑前端工作空間 — R3 修正）

## 1. 狀態與 SHA
- **結論**：已完成 M7 R2 審查全數 2 項阻塞修正（`review-p7-r2.md` 1 項＋`audit-m7-r2.md` 1 項）與建議項目，全量前端驗收（`typecheck`、`build`、10/10 Playwright E2E、行數上限 `≤ 700` 與兩端點禁止修改檔檢查）全部 exit `0` 並推送遠端分支。
- **分支**：`feat/stage2-allwill-workspace-p7`
- **Worktree**：`/Users/eason/playground/project/ai-sdlc-team-platform-p7`
- **基準 SHA**：`8d56a597b048a0b5c1ed4607cce12294826cd7ab`
- **紅燈 Commit 1 SHA**：`12d88291c99cad23f19569888180274a82dfd6e1`
- **綠燈 R1 Commit 2 SHA**：`79e258c4a2cbff690206e181bd77fbddf92818c4`
- **R2 Commit 3 SHA**：`54b9aaecc877f59ab7ade62e204f356f608c9519`
- **主受審 SHA（R3 Commit 4）**：`3c7dbd68eb2ef4e5a436f9b08bd8ec4c74c7f364`
- **紅燈證據路徑**：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/red-m7.md`

## 2. R3 修正摘要（對應 R2 2 項阻塞）
1. **R2 阻塞 1（`review-p7-r2`：`impact-preview` 載入完成且摘要對應目前預覽前禁止 Apply）**：
   - `frontend/src/stage2/gateEvidence.ts`：`computePlanDigests` 於 `preview` 為 `null` 或 `preview.plan_id !== plan.plan_id` 時直接回傳 `null`，不再以空節點／空邊計算假 `impact_graph_digest`；新增 `buildPreviewKey(plan, preview)` 產生 `${plan.plan_id}:${plan.version}:${preview.nodes.length}:${preview.edges.length}`。
   - `frontend/src/stage2/PlanWorkbench.tsx`：於 `loadPreviewAndGates` 啟動時清除既有預覽與摘要狀態，並追蹤 `previewForKey` 與 `digestsForPreviewKey`；僅在 `preview !== null && !previewAction.loading && !previewAction.error && preview.plan_id === plan.plan_id && digestsReady` 且證據齊全時啟用 Apply Plan 按鈕並允許送出。
   - `frontend/e2e/stage2-workspace.spec.ts`（`S2_S05_1`）：攔截並延遲 `/impact-preview` 回應，驗證即使已填妥 Gate1 欄位，Apply 按鈕在預覽回應前仍為 `disabled`，預覽完成後才啟用。
2. **R2 阻塞 2（`audit-m7-r2`：Idea／Notes 真正接入 AI 分析脈絡且作答後不重設）**：
   - `frontend/src/stage2/PlanWorkbench.tsx`：將 `ideaNotes` 初始化的 `useEffect` 依賴改為 `[initialPlan?.plan_id]`，避免送出訪談答案更新 `plan.version` 時清空筆記；抽出 `PlanCreateForm.tsx` 供建立新 Plan 時選擇性填寫筆記並併入 `goal`，送出期間於 `plan-ai-progress` 顯示 `Analyzing idea & generating Business questions...`；左欄 `plan-idea-notes` 旁新增 `Analyze notes` 按鈕（`data-testid="plan-analyze-notes-btn"`），呼叫真實 `POST /api/v1/collab/ask`（帶 `bu_ids: [buId]`、`question: ideaNotes`），於 `plan-ai-progress` 顯示 `Reading notes & context...` 與 `data-testid="plan-ai-analysis-result"` 脈絡摘要。
   - `frontend/e2e/stage2-workspace.spec.ts`（`S2_S05_1`）：驗證輸入筆記並點擊 `plan-analyze-notes-btn` 送出真實 `POST /api/v1/collab/ask` 並顯示 `plan-ai-analysis-result`；驗證送出訪談答案切換至 `product` 層後 `plan-idea-notes-input` 仍保留原輸入文字；驗證建立新 Plan 填寫筆記時於 `plan-ai-progress` 顯示分析進度並將筆記併入 `goal`。

## 3. 前輪（R2）修正摘要（對應 R1：`review-p7-r1` 3 項阻塞＋`audit-m7-r1` 6 項阻塞）
1. **B1（競態隔離）**：`WorkspaceShell.tsx` 為所有 BU 相依子面板加上含 BU 與 `sessionEpoch` 的唯一 `key`，並在 callback 與 `handleOpenPlanById` 加上 `AbortController` 及 `currentBuIdRef`/`currentSessionEpochRef` 檢查；`S2_S05_2` 新增延遲 `start-plan` 切 BU 隔離測試。
2. **B2（Gate 映射與真實證據）**：`gateEvidence.ts` 1:1 對齊 `backend/internal/application/plan/gate_mapping.go:104-114` 優先序並以 `crypto.subtle.digest('SHA-256', ...)` 計算內容雜湊。
3. **B3（WorkspaceMap SVG 關聯邊）**：`WorkspaceMap.tsx` 繪製具方向箭頭與型別標籤的 SVG `<path>` 關聯邊。
4. **B4（S2_S05_1 三分類節點與 SVG 邊斷言）**：`Mindmap.tsx` 為每條影響邊加上 `data-testid="mindmap-edge-..."`，`S2_S05_1` 實測斷言 `New`/`Stale`/`Unchanged` 節點與邊及 `WorkspaceMap` SVG 邊。
5. **B5（401 session reset 復原）**：`stage2/api.ts` 與 `App.tsx` 註冊 `auth.handleLogout` 於 401 時同步復原登出。
6. **B6（左欄 Idea／Notes 與 AI 分析進度）**：左欄補齊 `plan-idea-notes` 與 `plan-ai-progress`（並於 R3 完成真實 AI 接線與筆記保留）。

## 4. 變更檔案與行數（全數 ≤ 700 行）
- `frontend/e2e/stage2-workspace.spec.ts`（668 行）
- `frontend/src/stage2/PlanWorkbench.tsx`（665 行）
- `frontend/src/stage2/api.ts`（489 行）
- `frontend/src/stage2/WorkspaceShell.tsx`（444 行）
- `frontend/src/stage2/stage2.css`（404 行）
- `frontend/src/stage2/WorkspaceMap.tsx`（277 行）
- `frontend/src/stage2/Mindmap.tsx`（213 行）
- `frontend/src/stage2/gateEvidence.ts`（176 行，新增）
- `frontend/src/stage2/OpsFeedbackPanel.tsx`（130 行）
- `frontend/src/App.tsx`（121 行）
- `frontend/src/stage2/ToAnswerView.tsx`（115 行）
- `frontend/src/stage2/InlineGateCard.tsx`（112 行）
- `frontend/src/stage2/PlanCreateForm.tsx`（105 行，新增）
- `frontend/src/stage2/QuickChatView.tsx`（88 行）
- `frontend/src/stage2/PlansListView.tsx`（83 行）

## 5. 驗證結果
- `(cd frontend && TEST_DATABASE_URL="postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable" npm run typecheck && npm run build && TEST_DATABASE_URL="postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable" npm run test:e2e)`：exit `0`（10/10 通過：`race-isolation.spec.ts` 7/7、`stage1-mvp.spec.ts` 1/1、`stage2-workspace.spec.ts` 2/2）。
- 行數檢查（`≤ 700`）：exit `0`（最大 `stage2-workspace.spec.ts` 668 行、`PlanWorkbench.tsx` 665 行）。
- 兩端點禁止修改檔案檢查（`git diff --exit-code 8d56a597b048a0b5c1ed4607cce12294826cd7ab..HEAD -- frontend/e2e/race-isolation.spec.ts frontend/src/hooks backend docs/acceptance/stage2-allwill-workspace.md`）：exit `0`。
