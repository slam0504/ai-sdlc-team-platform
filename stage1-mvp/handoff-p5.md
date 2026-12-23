# 交接紀錄：stage1-mvp-p5-web-docker

- **一句話結論**：已完成 Stage 1 MVP P5「React + TypeScript + Vite Web 控制面、Nginx 反向代理、Docker Compose 本地部署與真實入口端到端驗收（`S1MVP_S07_1`、`S1MVP_S07_2`）」實作與第 1 輪（`review-p5-r1.md` B1–B5、S1–S2）、第 2 輪（`review-p5-r2.md` B6–B7、S3–S4）、第 3 輪（`review-p5-r3.md` B8、S5–S6）及第 4 輪（`review-p5-r4.md` B9、S7–S8）審查全數修正；`cd frontend && npx tsc --noEmit && npm run build` exit 0、`bash scripts/verify-phase.sh`（`gofmt`、`go vet`、`go test -race -count=1 ./...` 含 B2/B3/B4 回歸測試）exit 0、Playwright 全套（`stage1-mvp.spec.ts` + `race-isolation.spec.ts` 共 7 案）exit 0、不帶 `--cases` 之完整 **19/19 案例** `ac_trace.py --run` exit 0（`結論：通過`，0 失敗、0 錯誤、0 跳過），並已推送至 `origin/feat/stage1-mvp-p5-web-docker`（HEAD：`6cadafaa47affcb6d77cab2005b9a0f0cc2c76aa`；紅燈 SHA：`7e25ed517e40ae47a3fd68bdb271017cb7cd186b`，初版紅燈骨架：`d39fda0c56df54426ec5fbc52465271e3ca33966`）。

- **目前狀態**：待第 5 輪審查（分支：`feat/stage1-mvp-p5-web-docker`，最新 SHA：`6cadafaa47affcb6d77cab2005b9a0f0cc2c76aa`）
- **基準起點**：`stage1-mvp-base-v6`（`45946951de832467899917faa0e05f07e04c559f`）
- **紅燈證據**：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p5.md`（HEAD：`7e25ed517e40ae47a3fd68bdb271017cb7cd186b`）
- **完整驗收報告（19/19）**：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p5.md`（HEAD：`6cadafaa47affcb6d77cab2005b9a0f0cc2c76aa`）

---

## 一（三補）、R4 審查修正摘要（B9 與 S7–S8，對應 R5 送審版本 `6cadafaa47affcb6d77cab2005b9a0f0cc2c76aa`）

1. **B9（統一 PAT 清單順序控制與取消機制，防止延遲舊清單覆蓋新核發權杖）**：
   - `frontend/src/components/AgentBridgeView.tsx`：移除獨立的 `tokensLoadEpochRef`／`tokenEpochRef` 清單版本分裂，將清單載入與核發／撤銷後更新統一由單一 `tokensListVersionRef` 與 `tokensListAbortRef`（經 `invalidateTokensList` 與 `refreshTokens`）控制；於 `handleIssueToken` 與 `handleRevokeToken` 開始執行及 `POST /api/v1/me/tokens`、`DELETE /api/v1/me/tokens/{id}` 成功後一律先呼叫 `invalidateTokensList()` 遞增 `tokensListVersionRef.current` 並中止任何進行中的清單請求，再呼叫統一的 `refreshTokens(false)` 取得最新清單；所有 `setTokens(...)` 與 `setTokensLoadStatus(...)` 寫入前嚴格檢查 `!controller.signal.aborted && tokensListVersionRef.current === reqVer`。同步將 `loadProfile` 與 `handleSaveProfile` 統一收斂至 `profileVersionRef` 與 `invalidateProfileLoad()`，於儲存開始與寫入成功後作廢任何殘留 `profileLoadAbortRef` 請求。
   - 新增 Playwright 真實 Chromium 回歸測試 `B9: delayed initial PAT list response does not overwrite newly issued PAT`（`frontend/e2e/race-isolation.spec.ts`）：以 `dev.builder@example.com` 登入並以 `page.route` 暫緩第一次 `GET /api/v1/me/tokens` 空清單回應（第二次之後放行打真實後端），於初始請求延遲中核發 `"race-b9-token"`，驗證一次性明文 `pat_...` 橫幅、清單項目與 `revoke-pat-*` 按鈕出現後再放行被暫緩的空清單回應，確認 `"race-b9-token"` 與撤銷按鈕依然存在（不出現「尚未核發任何個人權杖」），最後透過 UI 撤銷並直接呼叫真實後端 `GET /api/v1/me/tokens` 確認 `revoked_at` 非空且零殘留有效權杖、零 console/page error。
2. **S7（僅保留決策節點相容之 6 種 Gate 類型）**：
   - `frontend/src/components/GateInboxView.tsx`：將 `GATE_IDS` 調整為僅包含支援 `target_aggregate_type: 'decision_node'` 的 6 種關卡：`Gate1`、`Gate2`、`TCA`、`Gate3`、`promise_change`、`drop_paying_customer`（移除會遭後端 422 拒收的 `data_erasure` 與 `role_grant`）。
3. **S8（切換 Gate 類型時清空綁定輸入與錯誤狀態）**：
   - `frontend/src/components/GateInboxView.tsx`：於 `gate-id-select` 的 `onChange` 同步執行 `setGateId(next); setBindingsText(''); setError(null);`，確保切換關卡類型時清空先前輸入的綁定內容與表單錯誤訊息，與交接紀錄一致。

---

## 一（再補）、R3 審查修正摘要（B8 與 S5–S6，對應 R4 送審版本 `8f97e09458c52ae8de8e329315190fdb87825b73`）

1. **B8（分離偏好與 PAT 清單載入、未成功載入偏好前嚴禁儲存、提供失敗重試）**：
   - `frontend/src/components/AgentBridgeView.tsx`：完全移除耦合 `Promise.all([getAgentProfile, listAgentTokens])`，改為獨立的 `loadProfile`（管理 `profileLoadStatus: 'loading' | 'loaded' | 'error'`、`profileError: ApiProblemError | null` 與獨立 `AbortController`）與 `loadTokens`（管理 `tokensLoadStatus: 'loading' | 'loaded' | 'error'`、`tokensError: ApiProblemError | null` 與獨立 `AbortController`）。僅於 `getAgentProfile` 成功時寫入 `profile` 與表單欄位並設為 `'loaded'`；失敗時保持 `profile === null`、停用 `save-agent-profile-btn` 與表單輸入，並顯示 `agent-profile-error` 與「重新載入偏好」按鈕（`data-testid="retry-agent-profile-btn"`）。`listAgentTokens` 失敗時不影響偏好區，僅於權杖區顯示 `agent-tokens-error` 與「重新載入權杖」按鈕（`data-testid="retry-agent-tokens-btn"`）。`handleSaveProfile` 開頭嚴格防呆 `if (profileLoadStatus !== 'loaded' || !profile || enabledTools.length === 0) return;` 且儲存時保留 `custom_config: profile.custom_config ?? {}`。
   - 新增 Playwright 真實 Chromium 回歸測試 `B8: Agent profile load failure blocks save and token 500 preserves custom_config`（`frontend/e2e/race-isolation.spec.ts`）：以真實 API 為 `dev.builder@example.com` 寫入 `codex`、`~/custom-ws/{bu_id}` 與 `custom_config: {"editor_theme": "nord"}`；驗證情境 A（`GET /api/v1/me/agent-profile` 500 停用儲存並出現重試，解除攔截重試後正確還原與保留 `editor_theme === "nord"`）及情境 B（`GET /api/v1/me/tokens` 500 時顯示 `retry-agent-tokens-btn`，但偏好區仍正確載入並可切換為 `gemini_cli` 儲存且完整保留 `custom_config.editor_theme === "nord"`）。
2. **S5（禁止空 MCP 工具清單）**：
   - `frontend/src/components/AgentBridgeView.tsx`：當 `enabledTools.length === 0` 時停用 `save-agent-profile-btn` 並顯示警示 `agent-tools-empty-warning`（「至少須勾選一項 MCP 工具」），已併入 `race-isolation.spec.ts` 驗證。
3. **S6（移除 Gate 預填示意值並於簽核卡呈現實際綁定內容）**：
   - `frontend/src/components/GateInboxView.tsx`：移除 `defaultBindingsForGate` 預填邏輯，將 `bindingsText` 初值與切換關卡保持空字串，格式範例移至 `placeholder`（`bindingsPlaceholderForGate`）；送出前檢查空白、合法 JSON 物件與非空物件，不合法時顯示錯誤訊息不靜默送出；並於每張 `gate-card-*` 明確渲染 `g.bindings` 實際鍵值內容（`data-testid="gate-bindings-*"`）。

---

## 一（補）、R2 審查修正摘要（B6–B7 與 S3–S4，對應 R3 送審版本 `a408a9a3c88b06780c45d361314abf90e4e039c9`）

1. **B6（過期／無效憑證初始化遭 401 拒絕時立即結束 `bootstrapping` 並恢復可操作登入頁）**：
   - `frontend/src/App.tsx`：於 `handleLogout`（兼任 `registerUnauthorizedHandler` 401 回呼）與 `handleAuthenticated` 一律呼叫 `setBootstrapping(false)`（並重置 `setAuthError(null)`），確保啟動期 `/api/v1/me` 回傳 401 觸發登出清理後，畫面立即退出「驗證連線狀態中...」並呈現可操作 `LoginView`。
   - 新增 Playwright 瀏覽器回歸測試 `B6: expired session token recovers to interactive login without reload`（`frontend/e2e/race-isolation.spec.ts`）：注入 `expired.invalid.jwt` 至 `sessionStorage` 並重整觸發 `/api/v1/me` 回傳 401，驗證無須再次重新整理即可直接操作登入表單並以 `dev.builder@example.com` 成功登入顯示 `usr-alpha-builder` 與 `bu-alpha`（零 uncaught `pageerror`）。
2. **B7 & S4（拆分 `AgentBridgeView` 獨立忙碌狀態、取消交接包立即解除 `handoffBusy`，並於切換節點／儲存偏好時清除舊交接包）**：
   - `frontend/src/components/AgentBridgeView.tsx`：將共用 `busy` 與 `actionAbortRef` 拆分為獨立的 `profileBusy`/`profileAbortRef`/`profileEpochRef`、`tokenBusy`/`tokenAbortRef`/`tokenEpochRef` 與 `handoffBusy`/`handoffAbortRef`/`handoffEpochRef`；抽離 `cancelAndClearHandoff` 於切換 `buId`、切換 `effectiveNodeId`/`selectedNodeId`（S4）或成功儲存 Agent 偏好設定（S4）時立即遞增 `handoffEpochRef`、abort 進行中的交接包請求、呼叫 `setHandoffBusy(false)` 與 `setHandoff(null)`，互不干擾偏好儲存與 PAT 核發／撤銷。
   - 同步排查 `CollabAIView.tsx`、`AuditChainView.tsx`、`DecisionBoardView.tsx`、`GateInboxView.tsx`，均無 abort 後殘留卡死 `busy`/`loading` 風險。
   - 新增 Playwright 瀏覽器回歸測試 `B7: switching BU during delayed handoff clears busy state and prevents stale handoff leak`（`frontend/e2e/race-isolation.spec.ts`）：以 `uria.buowner@example.com` 觸發延遲之 `bu-alpha` 交接包請求，尚未完成前切換至 `bu-beta`，驗證 `save-agent-profile-btn`、`issue-pat-btn`、`generate-handoff-btn` 維持可點擊、釋放延遲回應後無 `bu-alpha` 交接包殘留、可正常產生 `bu-beta` 交接包並於同頁核發且立即撤銷測試 PAT（0 console/page error）。
3. **S3（`p5_docker_compose_regression_test.go` 使用隔離環境且不印出整份設定）**：
   - `backend/internal/e2e/p5_docker_compose_regression_test.go`：新增 `minimalComposeEnv` 僅保留最小安全 OS/Docker 執行環境變數，過濾宿主機 `DATABASE_URL`、`POSTGRES_*`、`JWT_SECRET`、`COOKIE_SECRET`、`OIDC_*`、`LLM_*` 等變數供 `TestP5_B2_ComposeProductionAndStagingFailFastWithoutSecrets` 與 `TestP5_B3_ComposeDefaultPortBindsLoopbackOnly` 使用；所有失敗斷言改為僅輸出必要欄位或長度，絕不印出整份 `cfgOut`。

---

## 一、R1 審查修正摘要（B1–B5 與 S1–S2，對應 R2 送審版本 `a069d72d37ee48f396991e3c16d3c194df3898b5`）

1. **B1（完整 19/19 案驗收完成條件）**：
   - 於推送後的新 HEAD（`a069d72d37ee48f396991e3c16d3c194df3898b5`）執行不帶 `--cases`、不帶 `--regression` 之完整 `ac_trace.py --run --tests .`，產出完整 19/19 案例報告 `/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p5.md`（exit 0，`結論：通過`，必驗 19/19 全過，執行目錄 `.scratch/ac-runs/97600e91`）。
2. **B2（移除 Compose 固定預設 `JWT_SECRET` / `COOKIE_SECRET`）**：
   - `docker-compose.yml` 將 `JWT_SECRET` 與 `COOKIE_SECRET` 改為 `${JWT_SECRET:-}` 與 `${COOKIE_SECRET:-}`，移除任何固定 32-byte 預設金鑰；`APP_ENV=development` 時由後端 `backend/cmd/server/main.go` 走開發預設，`APP_ENV=staging` 或 `production` 缺漏金鑰時由後端 fail-fast 拒絕啟動。
   - `.env.example` 清空 `JWT_SECRET=`、`COOKIE_SECRET=` 並加註 `staging / production` 必填（`>= 32 bytes`）與 fail-fast 說明。
   - 新增回歸測試 `TestP5_B2_ComposeProductionAndStagingFailFastWithoutSecrets`（`backend/internal/e2e/p5_docker_compose_regression_test.go`）：驗證 `docker compose --env-file /dev/null -f docker-compose.yml config --format json` 不含預設金鑰且 `JWT_SECRET`/`COOKIE_SECRET` 為空，並實測 `api` 容器於 `APP_ENV=production` 與 `APP_ENV=staging` 缺漏金鑰時皆以非 0 退出（fail-fast 拒絕啟動）。
3. **B3（`docker-compose.yml` 預設僅綁定 `127.0.0.1`）**：
   - `docker-compose.yml` 將 `web` 服務 `ports` 改為 `"${WEB_BIND_HOST:-127.0.0.1}:${WEB_PORT:-8080}:80"`。
   - `.env.example` 補上 `WEB_BIND_HOST=127.0.0.1` 與內網反代覆寫說明。
   - 新增回歸測試 `TestP5_B3_ComposeDefaultPortBindsLoopbackOnly`：驗證預設環境下 `docker compose config --format json` 解析出 `web` 埠綁定之 `host_ip` 嚴格為 `127.0.0.1`。
4. **B4 & S1（Docker E2E 環境與 `DATABASE_URL` 隔離及清理失敗斷言）**：
   - **強化理由與零弱化聲明**：為修正 R1 阻塞 B4（宿主機或根目錄 `.env` 之 `DATABASE_URL` 可能滲入 Docker E2E 導致寫入外部資料庫）及建議 S1（清理失敗僅 `t.Logf`），僅於 `backend/internal/e2e/p5_docker_compose_test.go` 進行隔離與清理強化，**未刪除或弱化 `TestS1MVP_S07_2_DockerComposeStackHealthAndRouting` 原有任何 healthcheck、SPA、DB/seed、dev-login、`/api/v1/me` 或 `/mcp` 401 斷言**：
     - 新增 `buildIsolatedComposeEnv(baseEnv []string, freePort int) []string` 過濾移除宿主環境之 `DATABASE_URL`、`POSTGRES_USER`、`POSTGRES_PASSWORD`、`POSTGRES_DB`、`JWT_SECRET`、`COOKIE_SECRET`、`JWT_ISSUER`、`COOKIE_SECURE`、`WEB_BIND_HOST`、`WEB_PORT`、`APP_ENV`、`DEV_MOCK_LOGIN`、`LLM_*`、`MCP_ENDPOINT`、`MOCK_EMAIL_ALIASES` 與 `OIDC_*`，並明確注入獨立測試值（`POSTGRES_USER=sdlc_e2e`、`POSTGRES_PASSWORD=sdlc_e2e_pw`、`POSTGRES_DB=sdlc_e2e`、`DATABASE_URL=postgres://sdlc_e2e:sdlc_e2e_pw@postgres:5432/sdlc_e2e?sslmode=disable`、`WEB_BIND_HOST=127.0.0.1`、`WEB_PORT=<freePort>`、`APP_ENV=development`、`DEV_MOCK_LOGIN=true`、`LLM_PROVIDER=mock`、`JWT_SECRET=`、`COOKIE_SECRET=`）。
     - 所有 `docker compose` 呼叫統一加上 `--env-file /dev/null`（避免 repo 根目錄若存在 `.env` 洩漏外部設定）。
     - `t.Cleanup` 中執行 `docker compose --env-file /dev/null -p <project> -f <composeFile> down -v --remove-orphans` 失敗時改呼叫 `t.Errorf`（S1）。
   - 新增回歸測試 `TestP5_B4_DockerE2EEnvIsolatesHostDatabaseURL`：模擬宿主環境含 `DATABASE_URL=postgres://external-prod.invalid:5432/prod?...` 與外部機密，驗證 `buildIsolatedComposeEnv` 經 `docker compose --env-file /dev/null config` 後之 `api.environment.DATABASE_URL` 嚴格指向 `postgres://sdlc_e2e:sdlc_e2e_pw@postgres:5432/sdlc_e2e?sslmode=disable` 且完全不含 `external-prod.invalid`。
5. **B5（前端登出、切換帳號與切換 BU 競態隔離）**：
   - `frontend/src/api/client.ts`：為全部 API 方法加上選填 `signal?: AbortSignal` 並傳遞給 `fetch`，於 401 處理前檢查 `init.signal?.aborted` 避免已作廢舊請求誤清目前登入 Session，並匯出 `isAbortError(err: unknown): boolean`。
   - `frontend/src/App.tsx`：維護 `sessionEpochRef`、`buEpochRef`、`currentUserIdRef`、`currentBuIdRef`、`meAbortRef`、`buListAbortRef`、`buDataAbortRef`；於 `handleLogout`（含 401 自動登出）、`handleAuthenticated`、`handleSelectBU` 立即遞增對應 epoch、呼叫 `AbortController.abort()` 並同步清空既有狀態與資料；所有非同步回應於寫入 state 前皆核對 `!controller.signal.aborted`、epoch、目前 `user_id` 與 `bu_id` 是否一致；並為子元件綁定 `key`（`DecisionBoardView` / `GateInboxView` / `AuditChainView` 使用 `${user.user_id}:${activeBuId}:${sessionEpoch}`，`CollabAIView` / `AgentBridgeView` 使用 `${user.user_id}:${sessionEpoch}`）。
   - `frontend/src/components/{CollabAIView,AgentBridgeView,AuditChainView,DecisionBoardView,GateInboxView,LoginView}.tsx`：所有元件內非同步請求皆加入 `AbortController`（及 epoch 保護），於 unmount、切換 BU 或重新查詢時取消舊請求並忽略已作廢回應。
   - 新增 Playwright 真實 Chromium 回歸測試 `frontend/e2e/race-isolation.spec.ts`：
     - `P5_B5_CrossAccountDelayedResponseRaceDoesNotLeakBetaSecret`：以 `uria.buowner@example.com` 登入後點擊 `bu-beta`（由 `page.route` 暫緩 `bu-beta/decision-nodes` 回應）→ 立即登出 → 以僅具 `bu-alpha` 之 `dev.builder@example.com` 登入並載入 `bu-alpha` → 釋放暫緩之 `bu-beta` 回應 → 驗證畫面零出現 `BETA-RACE-SECRET-777`、保留 `ALPHA-RACE-SEED-101`、0 console/page error。
     - `P5_B5_CrossBUDelayedResponseRaceDoesNotOverwriteSelectedAlpha`：以 `uria.buowner@example.com` 登入 → 切換 `bu-beta`（暫緩回應）→ 迅速切回 `bu-alpha` 並載入完成 → 釋放暫緩之 `bu-beta` 回應 → 驗證選取仍為 `bu-alpha`、零出現 `BETA-RACE-SECRET-777`、0 console/page error。
6. **S2（Playwright 執行前自動建置最新前端）**：
   - 新增 `frontend/e2e/global-setup.ts`（`npm run build`，僅於 `SKIP_FRONTEND_BUILD=1` 時略過）並於 `frontend/playwright.config.ts` 設定 `globalSetup: './e2e/global-setup.ts'`。

---

## 二、實作摘要與安全規範遵守

1. **React + TypeScript + Vite Web 控制面（`frontend/`）**：
   - 採用瑞士技術工作台視覺風格（`frontend/src/styles/workbench.css`），全繁體中文主動語氣介面與穩定的 `data-testid` 屬性。
   - **安全儲存與錯誤處理**：Web Session JWT 僅存於 `sessionStorage`（`sdlc_web_session_jwt`），登出或遇 401 立即清除；全專案零 `localStorage` 與零 `console.log`。個人 Agent PAT 一次性明文僅存於 `AgentBridgeView` React state，不寫入儲存空間且不出現在交接包。所有 API 錯誤解析 RFC 9457 `application/problem+json`（`ApiProblemError` + `ProblemAlert.tsx`）。
   - **完整六大功能介面（100% 串接真實後端 API）**：登入頁（`LoginView.tsx`）、決策圖譜與承諾（`DecisionBoardView.tsx`）、關卡簽核箱（`GateInboxView.tsx`）、共用 AI 協作（`CollabAIView.tsx`）、個人 Agent 銜接（`AgentBridgeView.tsx`）、稽核與雜湊鏈（`AuditChainView.tsx`）。

2. **Docker、Nginx 反向代理與環境組態（零雲端綁定）**：
   - `backend/Dockerfile`、`frontend/Dockerfile`、`frontend/nginx.conf`、`docker-compose.yml`、`.env.example`、`.dockerignore`。

---

## 三、變更檔案清單（全部限定於 P5 授權範圍）

- `frontend/package.json`、`frontend/package-lock.json`、`frontend/tsconfig.json`、`frontend/vite.config.ts`、`frontend/playwright.config.ts`
- `frontend/index.html`、`frontend/src/main.tsx`、`frontend/src/App.tsx`、`frontend/src/types/api.ts`、`frontend/src/api/client.ts`、`frontend/src/styles/workbench.css`
- `frontend/src/components/ProblemAlert.tsx`、`frontend/src/components/LoginView.tsx`、`frontend/src/components/DecisionBoardView.tsx`、`frontend/src/components/GateInboxView.tsx`、`frontend/src/components/CollabAIView.tsx`、`frontend/src/components/AgentBridgeView.tsx`、`frontend/src/components/AuditChainView.tsx`
- `frontend/e2e/stage1-mvp.spec.ts`（與紅燈 `7e25ed517e40ae47a3fd68bdb271017cb7cd186b` 零差異）
- `frontend/e2e/global-setup.ts`、`frontend/e2e/race-isolation.spec.ts`
- `frontend/Dockerfile`、`frontend/nginx.conf`
- `backend/Dockerfile`、`docker-compose.yml`、`.env.example`、`.dockerignore`
- `backend/internal/e2e/p5_docker_compose_test.go`、`backend/internal/e2e/p5_docker_compose_regression_test.go`
- `docs/acceptance/stage1-mvp.tests.md`（僅於初版追加 `S1MVP_S07_1` 與 `S1MVP_S07_2` 兩列，本次修正未再改動）

---

## 四、實測與驗收結果（全部於 `6cadafaa47affcb6d77cab2005b9a0f0cc2c76aa` 實測）

1. **紅燈測試與清單零弱化檢查**：
   - `git diff --quiet 7e25ed517e40ae47a3fd68bdb271017cb7cd186b -- frontend/e2e/stage1-mvp.spec.ts docs/acceptance/stage1-mvp.tests.md` → exit 0。
   - `git diff --quiet 8f97e09458c52ae8de8e329315190fdb87825b73 -- backend docker-compose.yml frontend/src/App.tsx` → exit 0。
2. **越界修改檢查**：
   - `git diff --quiet origin/feat/stage1-mvp -- backend/cmd backend/internal/domain backend/internal/application backend/internal/adapters backend/internal/ports backend/migrations scripts policy seed docs/acceptance/stage1-mvp.md docs/plan` → exit 0。
3. **Commit Trailer 檢查（`4594695..HEAD`）**：
   - 7 筆 commit（`d39fda0`、`7e25ed5`、`f5dabdf`、`a069d72`、`a408a9a`、`8f97e09`、`6cadafa`）之 trailer 皆為 `Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p5]`。
4. **安全關鍵字靜態檢查**：
   - `grep -rn "localStorage\|console\.log" frontend/src` → 零筆命中。
5. **前端型別與建置**：
   - `cd frontend && npx tsc --noEmit && npm run build` → exit 0。
6. **Playwright 瀏覽器端到端（7 案）**：
   - `cd frontend && npx playwright test`（含 `global-setup.ts` 自動執行 `npm run build`）→ 7 passed（9.5s），含 `stage1-mvp.spec.ts`（`S1MVP_S07_1`）與 `race-isolation.spec.ts`（B5 跨帳號與跨 BU 競態回歸 2 案 + B6 過期憑證恢復登入 1 案 + B7 跨 BU 延遲交接包隔離與忙碌狀態解除 1 案 + B8/S5 偏好/權杖分離載入失敗重試、`custom_config` 保護與禁止空 MCP 工具清單 1 案 + B9 延遲初始 PAT 清單不覆蓋新核發權杖 1 案），皆為 0 uncaught `pageerror`。
7. **Go 全套驗證（`bash scripts/verify-phase.sh`）**：
   - `gofmt -l backend` 無輸出、`go vet ./...` exit 0、`go test -race -count=1 ./...` 全部套件 exit 0（含 `backend/internal/e2e` 之 `S1MVP_S07_2` 與 B2/B3/B4 回歸測試）。
8. **BDD 完整 19/19 案例驗收（`ac_trace.py --run`，無 `--cases`、無 `--regression`）**：
   - Exit 0（`結論：通過`，**必驗案例 19/19 通過**、0 未通過、0 核准例外，執行目錄 `.scratch/ac-runs/0d74337b`）。
   - JUnit 統計：`go-junit.xml` 共 17 suites / 125 tests（0 failures / 0 errors / 0 skipped）；`playwright-junit.xml` 共 2 suites / 7 tests（0 failures / 0 errors / 0 skipped）。
9. **容器與工作目錄清理**：
   - `docker ps -a --filter name=sdlc-e2e` 無殘留容器；`git status --porcelain --untracked-files=all` 完全乾淨。

---

## 五、環境變數設定摘要與未驗證項目

- **環境變數設定**：執行時依 `.env.example` 設定 `POSTGRES_USER`、`POSTGRES_PASSWORD`、`POSTGRES_DB`、`WEB_BIND_HOST`（預設 `127.0.0.1`）、`WEB_PORT`、`APP_ENV`、`DEV_MOCK_LOGIN`、`COOKIE_SECURE`、`JWT_SECRET`（`staging`/`production` 必填 `>= 32 bytes`）、`COOKIE_SECRET`（`staging`/`production` 必填 `>= 32 bytes`）、`JWT_ISSUER`、`OIDC_*`、`MOCK_EMAIL_ALIASES`、`LLM_PROVIDER`（`mock` 或 `openai_compatible`）、`LLM_BASE_URL`、`LLM_API_KEY`、`LLM_MODEL`、`LLM_TIMEOUT_SECONDS`、`MCP_ENDPOINT`。
- **未驗證項目（Stage 1 MVP 範圍外 / fake 替代）**：
  - 真實 Google OIDC 外部 IdP 瀏覽器跳轉登入流程（P2 已以 fake OIDC/JWKS server 覆蓋協定驗證）。
  - 外部 Ollama / OpenAI-compatible 推論伺服器於 Docker 容器內經 `host.docker.internal` 連線實測（P3 已以本機 httptest 模擬伺服器驗證 `openai_compatible`）。
