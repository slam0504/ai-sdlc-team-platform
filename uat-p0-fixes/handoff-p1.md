# 交接紀錄：uat-p0-fixes-p1

完成 UATP0 三項 P0 修復（跨分頁／抽屜即時同步、409 並排比對／合併、Stage 1 權限與 SoD 防呆）、第 2 輪審查阻塞項修正（`NodeDetailDrawer` 輪詢回應與進入編輯之競態防護與回歸 E2E），並已完成 6 項 BDD E2E 驗收及全量 E2E 驗證，已推送至遠端階段分支。

- 目前狀態：分支 `feat/uat-p0-fixes-p1` 頂端 SHA `ff98cd60d5c7dea48d94b70562614d47da1b541b`（base `cf1c519d2b38ba4358c1f4dcf47cca286f9f2dae`，紅燈 SHA `d4fe2c3c2b94f3aacf2b53fd196b7b9076d9f2ef`，r1 SHA `1ba1822897f3a5a02058e3dc40b634f98c844541`），已推送至 `origin/feat/uat-p0-fixes-p1`，worktree 工作目錄乾淨。
- 已做的決定：
  - `WorkspaceShell.tsx` 僅在 `activeView` 實質切換（或重複點擊當前分頁）至 `board`/`plans`/`to-answer`/`stage1-board`/`gates` 時靜默重抓最新資料，且維持既有 `reqEpochRef` 與 `AbortController` 競態隔離而不重設表單／狀態。
  - `NodeDetailDrawer.tsx` 開啟期間（頁面可見）每 3 秒靜默輪詢 `listNodeComments`（非編輯態同步更新 `node` 與 `gates`）；點擊「修訂內容」進入編輯模式時透過 `enterEditing` 同步更新 `isEditingRef.current = true`、立即中止進行中輪詢（`pollAbortRef.current?.abort()`）並遞增 `pollEpochRef.current` 使在途輪詢失效；且 `silentPollDetails` 收到回應後於 `setNode` / `setGates` 前再次檢查 `!isEditingRef.current` 與 `pollEpochRef.current === epoch`，確保已進入編輯態時絕不將 `node.aggregate_version` 推進至遠端版本而繞過 409 衝突檢查。
  - 新增真實瀏覽器回歸測試 `frontend/e2e/node-drawer-poll-race.spec.ts`：透過 `page.route` 延遲使用者 A 的背景輪詢 `GET .../decision-nodes/{id}` 回應，於在途期間由使用者 B 後端修訂為 v2 並讓 A 點擊 `s2-node-drawer-revise-btn` 進入編輯，放行帶 v2 的延遲輪詢後再由 A 送出修訂，驗證 `PATCH` 仍帶 `If-Match: "1"` 回傳 HTTP 409、顯示 `s2-conflict-load-latest-btn`，且資料庫仍保有 B 的 v2 內容。
  - `DecisionBoardView.tsx` 與 `GateInboxView.tsx` 依 `auditor`/`platform_admin`/`is_agent` 隱藏寫入／開立表單並顯示唯讀提示；`GateInboxView` 依唯讀、作者自審（SoD）與 `required_roles` 禁用簽核按鈕並顯示 `gate-authz-notice-*`。
- 已驗證／未驗證：
  - `ac_trace.py --red`（6/6 案例全紅）：`/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/red-p1.md`（exit 0）。
  - `cd frontend && npm run typecheck && npm run build`：通過（exit 0）。
  - `ac_trace.py --run`（6/6 必驗案例全過，紅燈 commit 到 HEAD 測試檔無差異）：`/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/acceptance-run-p1.md`（exit 0）。
  - `cd frontend && npm run test:e2e`（全部 18 支 Playwright E2E 含 `node-drawer-poll-race`、`race-isolation`、`stage1-mvp`、`stage2-plan-isolation`、`stage2-workspace`、`uat-p0-fixes`）：18 passed（32.1s，exit 0），完整輸出保存於 `/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/e2e-full-r2.log`。
  - 未驗證項目：無。
- 變更檔清單：
  - `docs/acceptance/uat-p0-fixes.tests.md`
  - `frontend/e2e/uat-p0-fixes.spec.ts`
  - `frontend/e2e/node-drawer-poll-race.spec.ts`
  - `frontend/src/stage2/WorkspaceShell.tsx`
  - `frontend/src/stage2/NodeDetailDrawer.tsx`
  - `frontend/src/stage2/node-drawer.css`
  - `frontend/src/components/DecisionBoardView.tsx`
  - `frontend/src/components/GateInboxView.tsx`
- 環境設定：測試使用本機 PostgreSQL 16（`127.0.0.1:54329`，`sdlc_test`），需含 Go 執行環境（`/opt/homebrew/bin`）與 `PYTHONDONTWRITEBYTECODE=1`；worktree 位於 `/Users/eason/playground/project/ai-sdlc-team-platform-p1`（準備時間約 1 秒）。
- 相關連結：規格 `docs/acceptance/uat-p0-fixes.md`、核准 `/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/acceptance-approval-v1.md`、紅燈 `/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/red-p1.md`、綠燈 `/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/acceptance-run-p1.md`、全量 E2E 紀錄 `/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/e2e-full-r2.log`。
- 下一步：整合者送出 `uat-p0-fixes-p1` 第 2 輪獨立唯讀審查，通過後執行 4.5 squash 合併與 4.6 整合驗證。
