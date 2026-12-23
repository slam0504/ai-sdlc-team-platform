# 交接紀錄：stage1-mvp-p5-web-docker

- **一句話結論**：已完成 Stage 1 MVP P5「React + TypeScript + Vite Web 控制面、Nginx 反向代理、Docker Compose 本地部署與真實入口端到端驗收（`S1MVP_S07_1`、`S1MVP_S07_2`）」實作，嚴格遵循 BDD → TDD 紅燈先行；`cd frontend && npx tsc --noEmit && npm run build` exit 0、`bash scripts/verify-phase.sh`（`gofmt`、`go vet`、`go test -race -count=1 ./...` 含 `backend/internal/e2e` Docker 測試）exit 0、`ac_trace.py --run --cases S1MVP_S07_1 S1MVP_S07_2` exit 3（2/2 案通過，測試指令 exit 0，紅燈測試檔無差異），並已推送至 `origin/feat/stage1-mvp-p5-web-docker`（HEAD：`f5dabdff8f6e39676a5fe349c1c3114a5cd0095a`；紅燈 SHA：`7e25ed517e40ae47a3fd68bdb271017cb7cd186b`，初版紅燈骨架：`d39fda0c56df54426ec5fbc52465271e3ca33966`）。

- **目前狀態**：待審查（分支：`feat/stage1-mvp-p5-web-docker`，最新 SHA：`f5dabdff8f6e39676a5fe349c1c3114a5cd0095a`）
- **基準起點**：`stage1-mvp-base-v6`（`45946951de832467899917faa0e05f07e04c559f`）
- **紅燈證據**：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p5.md`（HEAD：`7e25ed517e40ae47a3fd68bdb271017cb7cd186b`）
- **部分驗收報告**：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p5.md`（HEAD：`f5dabdff8f6e39676a5fe349c1c3114a5cd0095a`）

---

## 一、實作摘要與安全規範遵守

1. **React + TypeScript + Vite Web 控制面（`frontend/`）**：
   - 採用瑞士技術工作台視覺風格（`frontend/src/styles/workbench.css`）：冷白灰底 `#F7F9FB`、純白面板 `#FFFFFF`、結構線條 `#DCE3EC`、深墨藍主字 `#0F2038`、鈷藍主按鈕 `#1A56DB`、語意狀態色（`Active`/`VALID` `#0F766E`、`Stale`/`pending` `#B45309`、`Rejected`/錯誤 `#B91C1C`），全繁體中文主動語氣介面與穩定的 `data-testid` 屬性。
   - **安全儲存與錯誤處理（`frontend/src/api/client.ts`、`frontend/src/components/AgentBridgeView.tsx`）**：
     - Web Session JWT 僅存於 `sessionStorage`（`sdlc_web_session_jwt`），登出或遇 HTTP 401 立即清除；全專案零 `localStorage` 與零 `console.log`。
     - 個人 Agent PAT（`POST /api/v1/me/tokens`）回傳的一次性明文 `pat_...` 僅存於 `AgentBridgeView` React 元件記憶體 state，顯示「此明文權杖僅顯示一次，請立即複製保存」警告橫幅與關閉／複製按鈕，不寫入任何瀏覽器儲存空間且絕不出現在交接包片段中。
     - 所有 API 錯誤解析 RFC 9457 `application/problem+json`（`ApiProblemError` + `ProblemAlert.tsx`），無未捕獲之 console/page error。
   - **完整六大功能介面（100% 串接真實後端 API）**：
     1. 登入頁（`LoginView.tsx`）：Google OAuth（`/api/v1/auth/google/login?format=json` ＋ `/auth/google/callback` 回呼處理）與本機假目錄登入（`POST /api/v1/auth/dev-login` ＋ 快速填入 4 組種子帳號）。
     2. 決策圖譜與承諾（`DecisionBoardView.tsx`）：BU 切換、節點與影響關聯邊清單、建立節點（`If-Match: "0"` + `Idempotency-Key` UUID）、低風險 `Proposed` 節點確認生效（`POST .../confirm`）與導向交接包。
     3. 關卡簽核箱（`GateInboxView.tsx`）：列出關卡、開立 8 種核定 Gate 與核准／拒絕簽核（帶 `If-Match` 與 `Idempotency-Key`）。
     4. 共用 AI 協作（`CollabAIView.tsx`）：顯示 `GET /api/v1/collab/providers`、`POST /api/v1/collab/ask` 回答、Token/延遲統計、`acl_scope_applied` 與 `citations`。
     5. 個人 Agent 銜接（`AgentBridgeView.tsx`）：支援全部 5 種 `agent_type`（`claude_code`、`codex`、`gemini_cli`、`cursor`、`custom_mcp`）讀取／更新／重讀確認持久化、PAT 核發與立即撤銷、`/goal` 工作參數交接包即時產出（含 `config_file_name`、`config_snippet`、`command_template`、`work_brief`）。
     6. 稽核與雜湊鏈（`AuditChainView.tsx`）：`GET /api/v1/audit/verify-chain` 呈現 **`VALID`**／`INVALID`、`total_events`、`last_event_seq`、`last_hash`，並列出 `GET /api/v1/audit/events` 事件明細。

2. **Docker、Nginx 反向代理與環境組態（零雲端綁定，可原封不動搬移公司主機）**：
   - `backend/Dockerfile`：Multi-stage build（`golang:1.26-alpine` 編譯靜態 `cmd/server` → `alpine:3.21` 建立非 root `appuser`，含 `ca-certificates`、`wget`，複製 `seed/mock_directory.yaml` 與 `policy/gate-signoff-matrix.yaml`，`EXPOSE 8080`）。
   - `frontend/nginx.conf`：監聽 `80`，提供 SPA 靜態檔與安全標頭（`X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: no-referrer`），反向代理 `/healthz`、`/readyz`、`/api/`（無 SPA fallback）與 `/mcp`（`proxy_http_version 1.1`、`proxy_buffering off`、`proxy_read_timeout 120s`）至 `http://api:8080`。
   - `frontend/Dockerfile`：Multi-stage build（`node:22-alpine` 執行 `npm ci && npm run build` → `nginx:1.27-alpine` 複製 `dist/` 與 `nginx.conf`，`EXPOSE 80`）。
   - `docker-compose.yml`：編排 `postgres`（`postgres:16-alpine`，僅內部網路無宿主埠綁定，具 `pg_isready` healthcheck 與 named volume `pgdata`）、`api`（`depends_on: postgres: service_healthy`，具 `/healthz` healthcheck 與 `host.docker.internal` 支援）與 `web`（`depends_on: api: service_healthy`，映射 `${WEB_PORT:-8080}:80`）。
   - `.env.example` & `.dockerignore`：列舉全部可設定環境變數與安全佔位符，排除 `.git`、`.scratch`、`frontend/node_modules`、`frontend/dist`、`.env` 等建置暫存。

---

## 二、變更檔案清單（全部限定於 P5 授權範圍）

- `frontend/package.json`、`frontend/package-lock.json`、`frontend/tsconfig.json`、`frontend/vite.config.ts`、`frontend/playwright.config.ts`
- `frontend/index.html`、`frontend/src/main.tsx`、`frontend/src/App.tsx`、`frontend/src/types/api.ts`、`frontend/src/api/client.ts`、`frontend/src/styles/workbench.css`
- `frontend/src/components/ProblemAlert.tsx`、`frontend/src/components/LoginView.tsx`、`frontend/src/components/DecisionBoardView.tsx`、`frontend/src/components/GateInboxView.tsx`、`frontend/src/components/CollabAIView.tsx`、`frontend/src/components/AgentBridgeView.tsx`、`frontend/src/components/AuditChainView.tsx`
- `frontend/e2e/stage1-mvp.spec.ts`
- `frontend/Dockerfile`、`frontend/nginx.conf`
- `backend/Dockerfile`、`docker-compose.yml`、`.env.example`、`.dockerignore`
- `backend/internal/e2e/p5_docker_compose_test.go`
- `docs/acceptance/stage1-mvp.tests.md`（僅於尾端追加 `S1MVP_S07_1` 與 `S1MVP_S07_2` 兩列）

---

## 三、實測與驗收結果

1. **越界修改檢查**：`git diff --quiet origin/feat/stage1-mvp -- backend/cmd backend/internal/domain backend/internal/application backend/internal/adapters backend/internal/ports backend/migrations scripts policy seed docs/acceptance/stage1-mvp.md docs/plan` → exit 0。
2. **安全關鍵字靜態檢查**：`grep -rn "localStorage\|console\.log" frontend/src` → 零筆命中。
3. **前端型別與建置**：`cd frontend && npx tsc --noEmit && npm run build` → exit 0。
4. **Go 全套驗證**：`bash scripts/verify-phase.sh`（含 `gofmt -l backend` 無輸出、`go vet ./...`、`go test -race -count=1 ./...` 含 `backend/internal/e2e`）→ exit 0。
5. **Playwright 瀏覽器端到端（`S1MVP_S07_1`）**：真實 Go `cmd/server` + PostgreSQL 16 獨立 schema + React Vite 建置產物 + Chromium headless 實測登入（`dev.builder@example.com`）、建立 `promise` 節點、共用 AI 跨 BU 零洩漏（無 `BETA-E2E-SECRET-999` / `bu-beta`）、切換 `codex`（`config.toml` / `bearer_token_env_var`）與 `claude_code`（`.mcp.json`）、核發與立即撤銷 PAT（交接包與瀏覽器儲存皆零明文 PAT）、稽核雜湊鏈顯示 `VALID` 且事件清單含 `DecisionNodeProposed`，全程 **0 console error & 0 page error**。
6. **Docker Compose 端到端（`S1MVP_S07_2`）**：獨立隨機 project name（`sdlc-e2e-*`）與隨機 `WEB_PORT` 執行 `docker compose up -d --build`，實測 `/healthz` 200、`/` 載入建置後 React SPA、`/api/v1/health` 回傳 `status=="ok"` / `database=="connected"` / `seeded_users>=10` / `seeded_business_units>=2`、`POST /api/v1/auth/dev-login` + `GET /api/v1/me` 回傳 `usr-alpha-builder`、未認證 `POST /mcp` 回傳 `401`（非 SPA fallback），測試結束自動執行 `down -v --remove-orphans`。
7. **BDD 部分驗收（`ac_trace.py --run --cases S1MVP_S07_1 S1MVP_S07_2`）**：exit 3（指定 2 案全數通過，測試指令 exit 0，紅燈測試檔對照 `7e25ed517e40ae47a3fd68bdb271017cb7cd186b` 無差異）。
8. **容器與工作目錄清理**：`docker ps -a --filter name=sdlc-e2e` 無殘留容器；`git status --porcelain --untracked-files=all` 完全乾淨。

---

## 四、環境變數設定摘要與未驗證項目

- **環境變數設定**：執行時依 `.env.example` 設定 `POSTGRES_USER`、`POSTGRES_PASSWORD`、`POSTGRES_DB`、`WEB_PORT`、`APP_ENV`、`DEV_MOCK_LOGIN`、`COOKIE_SECURE`、`JWT_SECRET`、`COOKIE_SECRET`、`JWT_ISSUER`、`OIDC_*`、`MOCK_EMAIL_ALIASES`、`LLM_PROVIDER`（`mock` 或 `openai_compatible`）、`LLM_BASE_URL`、`LLM_API_KEY`、`LLM_MODEL`、`LLM_TIMEOUT_SECONDS`、`MCP_ENDPOINT`。
- **未驗證項目（Stage 1 MVP 範圍外 / fake 替代）**：
  - 真實 Google OIDC 外部 IdP 瀏覽器跳轉登入流程（待取得正式 `OIDC_CLIENT_ID` / `OIDC_CLIENT_SECRET` 後於實機環境驗證；P2 已以 fake OIDC/JWKS server 覆蓋協定驗證）。
  - 外部 Ollama / OpenAI-compatible 推論伺服器於 Docker 容器內經 `host.docker.internal` 連線實測（P3 已以本機 httptest 模擬伺服器驗證 `openai_compatible`）。
