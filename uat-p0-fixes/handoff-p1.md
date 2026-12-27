# 交接紀錄：uat-p0-fixes-p1

完成 UATP0 三項 P0 修復（跨分頁／抽屜即時同步、409 並排比對／合併、Stage 1 權限與 SoD 防呆）與 6 項 BDD E2E 紅燈／綠燈驗收，並已推送至遠端階段分支。

- 目前狀態：分支 `feat/uat-p0-fixes-p1` 頂端 SHA `1ba1822897f3a5a02058e3dc40b634f98c844541`（base `cf1c519d2b38ba4358c1f4dcf47cca286f9f2dae`，紅燈 SHA `d4fe2c3c2b94f3aacf2b53fd196b7b9076d9f2ef`），已推送至 `origin/feat/uat-p0-fixes-p1`，worktree 工作目錄乾淨。
- 已做的決定：
  - `WorkspaceShell.tsx` 僅在 `activeView` 實質切換（或重複點擊當前分頁）至 `board`/`plans`/`to-answer`/`stage1-board`/`gates` 時靜默重抓最新資料，且維持既有 `reqEpochRef` 與 `AbortController` 競態隔離而不重設表單／狀態。
  - `NodeDetailDrawer.tsx` 開啟期間（頁面可見）每 3 秒靜默輪詢 `listNodeComments`（非編輯態同步更新 `node` 與 `gates`），編輯態不更新 `node` 版本號與草稿欄位以保留 409 衝突偵測與輸入；遇 409/412 顯示 `s2-conflict-load-latest-btn`，載入最新版後更新 `node.aggregate_version` 並於 `s2-conflict-diff-panel` 並排對照且支援 `s2-conflict-adopt-latest-btn` 一鍵覆寫草稿。
  - `DecisionBoardView.tsx` 與 `GateInboxView.tsx` 依 `auditor`/`platform_admin`/`is_agent` 隱藏寫入／開立表單並顯示唯讀提示；`GateInboxView` 依唯讀、作者自審（SoD）與 `required_roles` 禁用簽核按鈕並顯示 `gate-authz-notice-*`。
- 已驗證／未驗證：
  - `ac_trace.py --red`（6/6 案例全紅）：`/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/red-p1.md`（exit 0）。
  - `npm run typecheck && npm run build`：通過（exit 0）。
  - `ac_trace.py --run`（6/6 必驗案例全過，紅燈無差異）：`/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/acceptance-run-p1.md`（exit 0）。
  - `cd frontend && npm run test:e2e`（全部 17 支 Playwright E2E 含 `race-isolation`、`stage1-mvp`、`stage2-plan-isolation`、`stage2-workspace`、`uat-p0-fixes`）：17 passed（26.5s，exit 0）。
  - 未驗證項目：無。
- 變更檔清單：
  - `docs/acceptance/uat-p0-fixes.tests.md`
  - `frontend/e2e/uat-p0-fixes.spec.ts`
  - `frontend/src/stage2/WorkspaceShell.tsx`
  - `frontend/src/stage2/NodeDetailDrawer.tsx`
  - `frontend/src/stage2/node-drawer.css`
  - `frontend/src/components/DecisionBoardView.tsx`
  - `frontend/src/components/GateInboxView.tsx`
- 環境設定：測試使用本機 PostgreSQL 16（`127.0.0.1:54329`，`sdlc_test`），需含 Go 執行環境（`/opt/homebrew/bin`）與 `PYTHONDONTWRITEBYTECODE=1`；worktree 位於 `/Users/eason/playground/project/ai-sdlc-team-platform-p1`（準備時間約 1 秒）。
- 相關連結：規格 `docs/acceptance/uat-p0-fixes.md`、核准 `/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/acceptance-approval-v1.md`、紅燈 `/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/red-p1.md`、綠燈 `/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/acceptance-run-p1.md`。
- 下一步：整合者送出 `uat-p0-fixes-p1` 獨立唯讀審查（4.4），通過後執行 4.5 squash 合併與 4.6 整合驗證。
