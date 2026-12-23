# 交接紀錄：stage1-mvp-p5-web-docker

- **一句話結論**：已完成 Stage 1 MVP P5「React + TypeScript + Vite Web 控制面、Nginx 反向代理、Docker Compose 本地部署與真實入口端到端驗收（`S1MVP_S07_1`、`S1MVP_S07_2`）」實作與第 1 輪審查紀錄（`review-p5-r1.md`）全數 5 項阻塞（B1–B5）＋ 2 項建議（S1–S2）修正；`cd frontend && npx tsc --noEmit && npm run build` exit 0、`bash scripts/verify-phase.sh`（`gofmt`、`go vet`、`go test -race -count=1 ./...` 含新增 B2/B3/B4 回歸測試）exit 0、Playwright 全套（`stage1-mvp.spec.ts` + 新增 B5 `race-isolation.spec.ts` 共 3 案）exit 0、不帶 `--cases` 之完整 **19/19 案例** `ac_trace.py --run` exit 0（`結論：通過`，0 失敗、0 錯誤、0 跳過），並已推送至 `origin/feat/stage1-mvp-p5-web-docker`（HEAD：`a069d72d37ee48f396991e3c16d3c194df3898b5`；紅燈 SHA：`7e25ed517e40ae47a3fd68bdb271017cb7cd186b`，初版紅燈骨架：`d39fda0c56df54426ec5fbc52465271e3ca33966`）。

- **目前狀態**：待第 2 輪審查（分支：`feat/stage1-mvp-p5-web-docker`，最新 SHA：`a069d72d37ee48f396991e3c16d3c194df3898b5`）
- **基準起點**：`stage1-mvp-base-v6`（`45946951de832467899917faa0e05f07e04c559f`）
- **紅燈證據**：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p5.md`（HEAD：`7e25ed517e40ae47a3fd68bdb271017cb7cd186b`）
- **完整驗收報告（19/19）**：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p5.md`（HEAD：`a069d72d37ee48f396991e3c16d3c194df3898b5`）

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

## 四、實測與驗收結果（全部於 `a069d72d37ee48f396991e3c16d3c194df3898b5` 實測）

1. **紅燈測試與清單零弱化檢查**：
   - `git diff --quiet 7e25ed517e40ae47a3fd68bdb271017cb7cd186b -- frontend/e2e/stage1-mvp.spec.ts docs/acceptance/stage1-mvp.tests.md` → exit 0。
2. **越界修改檢查**：
   - `git diff --quiet origin/feat/stage1-mvp -- backend/cmd backend/internal/domain backend/internal/application backend/internal/adapters backend/internal/ports backend/migrations scripts policy seed docs/acceptance/stage1-mvp.md docs/plan` → exit 0。
3. **Commit Trailer 檢查（`4594695..HEAD`）**：
   - 4 筆 commit（`d39fda0`、`7e25ed5`、`f5dabdf`、`a069d72`）之 trailer 皆為 `Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p5]`。
4. **安全關鍵字靜態檢查**：
   - `grep -rn "localStorage\|console\.log" frontend/src` → 零筆命中。
5. **前端型別與建置**：
   - `cd frontend && npx tsc --noEmit && npm run build` → exit 0。
6. **Playwright 瀏覽器端到端（3 案）**：
   - `cd frontend && npx playwright test`（含 `global-setup.ts` 自動執行 `npm run build`）→ 3 passed（6.1s），含 `stage1-mvp.spec.ts`（`S1MVP_S07_1`）與 `race-isolation.spec.ts`（B5 跨帳號與跨 BU 競態回歸 2 案），皆為 0 console/page error。
7. **Go 全套驗證（`bash scripts/verify-phase.sh`）**：
   - `gofmt -l backend` 無輸出、`go vet ./...` exit 0、`go test -race -count=1 ./...` 全部套件 exit 0（含 `backend/internal/e2e` 之 `S1MVP_S07_2` 與 B2/B3/B4 回歸測試）。
8. **BDD 完整 19/19 案例驗收（`ac_trace.py --run`，無 `--cases`、無 `--regression`）**：
   - Exit 0（`結論：通過`，**必驗案例 19/19 通過**、0 未通過、0 核准例外，執行目錄 `.scratch/ac-runs/97600e91`）。
   - JUnit 統計：`go-junit.xml` 共 17 suites / 125 tests（0 failures / 0 errors / 0 skipped）；`playwright-junit.xml` 共 3 tests（0 failures / 0 errors / 0 skipped）。
9. **容器與工作目錄清理**：
   - `docker ps -a --filter name=sdlc-e2e` 無殘留容器；`git status --porcelain --untracked-files=all` 完全乾淨。

---

## 五、環境變數設定摘要與未驗證項目

- **環境變數設定**：執行時依 `.env.example` 設定 `POSTGRES_USER`、`POSTGRES_PASSWORD`、`POSTGRES_DB`、`WEB_BIND_HOST`（預設 `127.0.0.1`）、`WEB_PORT`、`APP_ENV`、`DEV_MOCK_LOGIN`、`COOKIE_SECURE`、`JWT_SECRET`（`staging`/`production` 必填 `>= 32 bytes`）、`COOKIE_SECRET`（`staging`/`production` 必填 `>= 32 bytes`）、`JWT_ISSUER`、`OIDC_*`、`MOCK_EMAIL_ALIASES`、`LLM_PROVIDER`（`mock` 或 `openai_compatible`）、`LLM_BASE_URL`、`LLM_API_KEY`、`LLM_MODEL`、`LLM_TIMEOUT_SECONDS`、`MCP_ENDPOINT`。
- **未驗證項目（Stage 1 MVP 範圍外 / fake 替代）**：
  - 真實 Google OIDC 外部 IdP 瀏覽器跳轉登入流程（P2 已以 fake OIDC/JWKS server 覆蓋協定驗證）。
  - 外部 Ollama / OpenAI-compatible 推論伺服器於 Docker 容器內經 `host.docker.internal` 連線實測（P3 已以本機 httptest 模擬伺服器驗證 `openai_compatible`）。
