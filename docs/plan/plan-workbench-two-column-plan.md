# 規劃書：PlanWorkbench 簡化為雙欄版面（`plan-workbench-two-column`）

- 主題：`plan-workbench-two-column`
- 規劃書 Tag：`plan-workbench-two-column-plan-v1`
- 整合分支：`feat/plan-workbench-two-column`
- 驗收規格：[docs/acceptance/plan-workbench-two-column.md](../acceptance/plan-workbench-two-column.md)（ID 前綴：`PWTC`）
- 核准紀錄：`workflow-records/plan-workbench-two-column/acceptance-approval-v1.md`（於規格核准後建立）
- 紀錄目錄：`/Users/eason/playground/project/ai-sdlc-team-platform-records/plan-workbench-two-column/`

## 目標與事實範圍

1. **移除左欄與兩塊冗餘區塊**：
   - 移除 `frontend/src/stage2/PlanWorkbench.tsx` 左欄 `<aside>`，不再於 `PlanWorkbench` 內渲染「對話與脈絡筆記」（`plan-idea-notes`）與「AI 即時閱讀與分析」（`plan-ai-progress`），並清理其不再使用的前端 state 與 handler（保留 `PlanCreateForm.tsx` 建立計畫時的 `plan-ai-progress` 行為不變）。
   - 將 `frontend/src/stage2/stage2.css` 的 `.s2-workbench-grid` 從三欄（`260px minmax(0, 1.15fr) minmax(320px, 1fr)`）調整為雙欄（`minmax(0, 1.15fr) minmax(320px, 1fr)`）。
2. **搬移進度與對話紀錄至右欄下方**：
   - 將「三階段釐清進度」（保留 `data-testid="s2-plan-layers"` 與各層 `data-layer="business|product|technical"`）與「已確認對話紀錄」（加上 `data-testid="s2-answered-history"`）移至右欄（Spec 欄）最下方、位於「發佈確認與審查簽核」卡片之後。
3. **既有測試與 BDD 驗收測試對齊**：
   - 新增 `frontend/e2e/plan-workbench-two-column.spec.ts` 與測試清單 `docs/acceptance/plan-workbench-two-column.tests.md`，對應 `PWTC_S01_1`、`PWTC_S01_2`。
   - 更新 `frontend/e2e/stage2-workspace.spec.ts` 中針對 `PlanWorkbench` 內已移除的 `plan-idea-notes`／`plan-ai-progress` 舊斷言，確保全量 Playwright E2E 通過。

## 驗證指令

```bash
# 1. 前端型別檢查與正式建置
cd frontend && npm run typecheck && npm run build

# 2. BDD 完整驗收（含紅燈證據與逐版核對）
PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py \
  --run \
  --spec docs/acceptance/plan-workbench-two-column.md \
  --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/plan-workbench-two-column/acceptance-approval-v1.md \
  --manifest docs/acceptance/plan-workbench-two-column.tests.md \
  --tests frontend/e2e \
  --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/plan-workbench-two-column/red-p1.md \
  --cmd "cd frontend && PLAYWRIGHT_JUNIT_OUTPUT_NAME={junit_dir}/playwright.xml npx playwright test e2e/plan-workbench-two-column.spec.ts" \
  --report /Users/eason/playground/project/ai-sdlc-team-platform-records/plan-workbench-two-column/acceptance-run-p1.md

# 3. 前端全量 E2E 回歸（含 stage2-workspace、plan-optional-skip-reopen、stage2-plan-isolation）
cd frontend && npm run test:e2e
```

## 階段切分（單階段批次實作）

本變更屬純前端版面簡化與對應 E2E 測試調整，無跨服務契約或高風險權限／資料遷移異動，合併規劃為單一階段 `p1`。

### 階段 `p1`：`feat/plan-workbench-two-column-p1-layout`

| 欄位 | 說明 |
|---|---|
| 範圍（允許修改檔案） | `frontend/src/stage2/PlanWorkbench.tsx`、`frontend/src/stage2/stage2.css`、`frontend/e2e/stage2-workspace.spec.ts`、`frontend/e2e/plan-workbench-two-column.spec.ts`、`docs/acceptance/plan-workbench-two-column.tests.md` |
| 前置階段 | 無 |
| 共用檔案負責者 | `p1` 單一階段獨占上述所有檔案 |
| 允許開始條件 | `plan-workbench-two-column-base-v1` 已建立，且 `acceptance-approval-v1.md` 已完成使用者核准與 `--verify-chain` 通過 |
| 完成條件 | 1. 留存 `PWTC_S01_1`、`PWTC_S01_2` 紅燈證據（`red-p1.md`，紅燈 commit 含 `Phase: plan-workbench-two-column-p1`）<br>2. `PWTC_S01_1`、`PWTC_S01_2` 經 `ac_trace.py --run` 全數通過（`acceptance-run-p1.md`）<br>3. `frontend` `typecheck`、`build` 與全量 `test:e2e` 通過且零 Console/Page Error<br>4. 不修改規格檔、後端程式碼或 `PlanCreateForm.tsx` |
