R2 修正與自驗完成，待獨立審查（HEAD：`f829d83de720c043514457a09a4dfe18170fd572`）

# 交接紀錄：simplify-flexibility-refactor-p7a

- **一句話結論**：R2 修正與自驗完成，待獨立審查 — 已依 R1 審查意見修正 `DecisionBoardView.tsx`、`CreateNodeForm.tsx` 與 `GateInboxView.tsx` 在送出後立刻清空表單並將 `await onRefresh()` 納入 `action.run(...)` 忙碌期間，並於 `race-isolation.spec.ts` 新增回歸測試；`typecheck`、`build` 與全部 8 個 Playwright E2E（含 `S1MVP_S07_1_WebControlPlaneE2E` 與 `race-isolation.spec.ts` 7 案）全數通過，已推送至 `origin/feat/simplify-flexibility-refactor-p7a-frontend`（HEAD：`f829d83de720c043514457a09a4dfe18170fd572`）。
- **關鍵事實**：
  1. 變更範圍嚴格限定於 `frontend/src/**` 與 `frontend/e2e/**`（R1 22 檔 + R2 4 檔微調），未修改 `backend/**`、`docs/**`、`package.json`、`package-lock.json`、`playwright.config.ts` 或其他禁止檔案。
  2. 抽出共用 Hooks 與常數：`frontend/src/hooks/useAbortableAction.ts`（97 行）、`useAuthSession.ts`（124 行）、`useBusinessUnitResources.ts`（192 行）及 `frontend/src/constants/domain.ts`（72 行）；`App.tsx` 由 467 行瘦身至 188 行，`client.ts` 將 `writeHeaders` 併入 `requestJSON` 的 `expectedVersion?: number`（368 行）。
  3. 拆分巨型元件與收斂樣式：`AgentBridgeView.tsx`（670→42 行）拆出 `AgentProfilePanel.tsx`（227）、`AgentTokenPanel.tsx`（237）、`HandoffPanel.tsx`（131）；`DecisionBoardView.tsx`（460→139 行）拆出 `CreateNodeForm.tsx`（163）、`CreateEdgeForm.tsx`（99）、`NodeList.tsx`（86）；`GateInboxView.tsx`（350→305）、`CollabAIView.tsx`（158→136）、`AuditChainView.tsx`（153→134）、`LoginView.tsx`（143→114）皆改用共用 Hook；`workbench.css` 由 472 行收斂至 447 行；`frontend/src` 全部 `.ts`/`.tsx` 皆 ≤ 368 行（目標 ≤ 450）。
  4. 抽出 E2E 共用 Harness：`frontend/e2e/helpers/test-server.ts`（309 行），`stage1-mvp.spec.ts`（166 行）與 `race-isolation.spec.ts`（674 行，含 R2 新增回歸測試），完整保留 `S1MVP_S07_1_WebControlPlaneE2E` 與 B5–B9 所有案例與斷言。
  5. 安全與契約驗證：與 `simplify-flexibility-refactor-base-v2` 核對 `data-testid` 遺失數為 `0`；`oneTimePat` 僅存於 `AgentTokenPanel` React state；`sessionStorage` 僅保留 `client.ts` 原有的 `sdlc_web_session_jwt`（為 `race-isolation.spec.ts` B6 所測之網頁登入會話，無任何 PAT 或新增 storage 寫入）。

- **目前狀態**：待審查 R2（分支：`feat/simplify-flexibility-refactor-p7a-frontend`，最新 SHA：`f829d83de720c043514457a09a4dfe18170fd572`）
- **基準起點**：`simplify-flexibility-refactor-base-v2`（`dc36491`）
- **相關連結**：規劃書 `simplify-flexibility-refactor-plan-v1` ｜ 切片規格 `/Users/eason/.gemini/antigravity-cli/brain/a20b368f-6a5c-468c-8f97-aa615a2cb659/scratch/teamwork-run/slice-m7.md` ｜ R1 審查 `/Users/eason/playground/project/ai-sdlc-team-platform-records/simplify-flexibility-refactor/review-p7a-r1.md`

## 1. R1／R2 實作摘要與關鍵設計決策
- **R2 阻塞修正（送出＋`onRefresh` 忙碌狀態與清空時機）**：
  - `DecisionBoardView.tsx` 與 `CreateNodeForm.tsx`：`handleCreateNode` 透過 `action.run(...)` 完整包覆 `apiClient.createDecisionNode` → `isCurrent()` 檢查 → 立即呼叫 `onResetForm()`（清空 `title`、`summary`、`rulesText`、`cornerCasesText`）與 `setSuccessMsg` → `await onRefresh()`，確保重新載入期間 `action.loading`（`submitting`）維持 `true`，且新草稿不會在延遲的 `onRefresh()` 結束後被洗掉。
  - `DecisionBoardView.tsx`（`handleConfirmNode`、`handleCreateEdge`）與 `GateInboxView.tsx`（`handleOpenGate`、`handleDecide`）：皆將 `setBindingsText('')`／`setSuccessMsg(...)` 與 `await onRefresh()` 納入 `action.run(...)` 範圍內，並與 `AgentProfilePanel.tsx`／`AgentTokenPanel.tsx` 一併核對，與 `dc36491` 忙碌期間與清空時機 100% 一致。
  - `frontend/e2e/race-isolation.spec.ts`：新增 `R2: create node clears form immediately after POST and preserves draft during delayed refresh` 回歸測試，攔截建立節點後的 `GET /decision-nodes` 使其延遲，驗證期間送出按鈕維持 disabled、表單已立即清空，且在延遲重新載入期間輸入的下一筆草稿於載入完成後完整保留。
- **共用 Hooks 與競態保護（B5–B9）**：
  - `useAbortableAction.ts` 封裝 `AbortController`、`epochRef`、`mountedRef`、`loading` 與 `error`；unmount 與手動 `abort()` 皆立即遞增 epoch 並中止請求、重置 loading，確保 B7（切換 BU 取消進行中 handoff）不殘留 busy 或過期資料。
  - `useAuthSession.ts` 與 `useBusinessUnitResources.ts` 保留 `sessionEpochRef`、`buEpochRef`、`currentUserIdRef`、`currentBuIdRef` 雙重 epoch 與 `401 unauthorizedHandler` 同步重置，完整保留 B5（跨帳號／跨 BU 延遲回應隔離）與 B6（過期 JWT 免重載恢復登入）。
  - `AgentProfilePanel.tsx`、`AgentTokenPanel.tsx` 與 `HandoffPanel.tsx` 各自持有獨立 `useAbortableAction` 實例，並在儲存／核發／撤銷時先中止對應 list 請求，完整保留 B8（載入失敗鎖定儲存且保留 `custom_config`）與 B9（延遲初期 token 列表不覆蓋新核發 PAT）。
- **常數集中與 API Client 收斂**：
  - `constants/domain.ts` 集中 `NODE_TYPES`、`EDGE_TYPES`、`GATE_IDS`、`GATE_BINDINGS_PLACEHOLDERS`、`AGENT_TYPES`、`ALL_MCP_TOOLS`、`SEED_ACCOUNTS`。
  - `api/client.ts` 移除獨立 `writeHeaders`，於 `requestJSON` 支援 `expectedVersion?: number`（自動組裝 `If-Match` 與 `Idempotency-Key`），並以 `buPath`  helper 消除 BU URL 重複組裝。
- **E2E 共用 Harness**：
  - `frontend/e2e/helpers/test-server.ts` 封裝 PostgreSQL 獨立 schema 建立與清理、Go `./cmd/server` 編譯與啟動、健康檢查、靜態檔案與 API 反向代理伺服器及 `seedNodeViaAPI`。
- **關於 `sessionStorage` 檢查備忘**：
  - `! grep -rnE 'sessionStorage|localStorage' frontend/src` 若直接執行會命中 `frontend/src/api/client.ts`（第 36、43、48 行）原即存在之 `sdlc_web_session_jwt` 存取；此為 `race-isolation.spec.ts` B6 明確驗證的網頁會話 JWT 機制，非 PAT，且所有元件／Hook／PAT 流程皆未使用任何 storage。

## 2. 已驗證／未驗證
- **本輪 R2 已驗證**（受測 SHA：`f829d83de720c043514457a09a4dfe18170fd572`，`git status --porcelain` 完全乾淨）：
  1. `(cd frontend && npm run typecheck && npm run build && npm run test:e2e)` → exit 0（`tsc --noEmit` 通過、Vite build 通過、Playwright 8/8 通過，含 `S1MVP_S07_1_WebControlPlaneE2E` 與 `race-isolation.spec.ts` 7 案）
  2. `(cd frontend && npx playwright test e2e/race-isolation.spec.ts)` → exit 0（7/7 通過，含 R2 新增延遲重新載入回歸測試）
  3. `data-testid` 遺失比對（`comm -23` vs `simplify-flexibility-refactor-base-v2`）→ `0` 遺失
  4. `git diff --check` → exit 0；`git status --porcelain` → 空輸出（工作樹乾淨）
- **本輪 R2 未執行**：
  - `backend/**` 未改動，後端測試與 `ac_trace.py` 全量回歸留待整合或階段 B 執行。

## 3. 下一步
1. 整合者啟動 R2 獨立唯讀審查者審查 `f829d83de720c043514457a09a4dfe18170fd572`。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 測試 PostgreSQL 16：`127.0.0.1:54329`（Playwright E2E 自動建立與清理獨立 schema）。
- 執行 Go／Node／Git 指令需帶入 `PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`。
