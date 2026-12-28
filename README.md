# GhostLink · 神經網路協作節點 (ai-sdlc-team-platform)

GhostLink（神經網路協作節點）是供跨部門團隊集中管理專案承諾、權限隔離 AI 協作與銜接個人 AI Agent 的網頁平台。

狀態：開發中

## 畫面

![GhostLink 系統架構圖：呈現瀏覽器與個人 AI Agent 經 Nginx 1.27 反向代理進入 Go 1.26 四大核心模組，並連結 PostgreSQL 16、推論端點與 Google OIDC IdP](docs/images/architecture.png)

整個系統採本機 Docker Compose 優先部署，將請求經由 Nginx 1.27 代理至採用 Clean Architecture（`go-ddd-core`）的 Go 1.26 控制面核心，並以 PostgreSQL 16 保存不可變事件與稽核雜湊鏈。

![GhostLink 跨部門協作與治理流程圖：呈現從登入權限載入、承諾與 8-Gate SoD 簽核、SQL Pre-Prompt AI 協作、個人 AI Agent 銜接到 SHA-256 稽核驗證的五個步驟](docs/images/workflow.png)

跨部門團隊從身分授權與商業承諾簽核出發，依部門權限邊界安全使用共用 AI 並產出交接包給個人 AI Agent，決策節點異動、Gate 簽核與 MCP 寫入事件皆寫入可即時驗證的不可變稽核軌跡。

## 功能

- [x] 透過 Google OIDC PKCE 或本機假目錄登入並載入跨部門（BU）與 7 種 RBAC 角色權限
- [x] 管理 17 種決策節點與 5 種影響邊，提供樂觀鎖（`If-Match`）與上游異動自動標記 `Stale`
- [x] 執行 8 個高風險 Gate 職責分離（SoD）簽核，禁止作者自審與平台管理員越權簽核
- [x] 查詢權限隔離的共用 AI 協作問答，經 SQL Pre-Prompt 依提問者 BU 與群組過濾知識庫
- [x] 設定 5 種個人 AI Agent 偏好並核發明文僅顯示一次、到期或撤銷前可重複使用的 `pat_...` 權杖，產出無明文憑證的 `/goal` 交接包與 `/mcp` 閘道存取
- [x] 瀏覽不可變事件流並即時驗證 SHA-256 稽核雜湊鏈完整性
- [ ] 串接正式企業人員與群組目錄系統以取代本機種子檔（開發中）

唯讀開發測試帳號（僅於本機 `DEV_MOCK_LOGIN=true` 開發模式生效）：

- `audit.viewer@example.com`：角色為唯讀稽核者 `auditor`，涵蓋 `bu-alpha` 與 `bu-beta`，可檢視決策圖譜與驗證 SHA-256 稽核雜湊鏈，無法修改資料或簽核業務決策。

## 使用技術

- React 19
- TypeScript 5
- Vite 6
- Go 1.26
- PostgreSQL 16
- Nginx 1.27
- Docker Compose
- Playwright 1

## 安裝與執行

### 環境需求

- Docker Compose（於本機一鍵啟動 PostgreSQL 16、後端 API 與 Nginx 1.27）
- Node.js 22（本機執行前端型別檢查、建置與 Playwright 測試時需要）
- npm（隨 Node.js 22 附帶，搭配 `frontend/package-lock.json`）
- Go 1.26（本機執行後端 `go vet` 與 `go test` 時需要）
- PostgreSQL 16（預設由 Docker Compose 啟動，或由外部提供連線字串）

### 安裝步驟

```bash
git clone git@github.com:slam0504/ai-sdlc-team-platform.git
cd ai-sdlc-team-platform
cp .env.example .env
docker compose up -d --build
```

打開 http://127.0.0.1:8080，看到登入畫面即啟動成功。

### 執行測試

後端與 Playwright E2E 測試預設連線至 `TEST_DATABASE_URL`（未設定時為本機 `127.0.0.1:54329` 的 `sdlc_test` 資料庫，需先啟動獨立測試用 PostgreSQL 16 容器）：

```bash
docker run -d --name sdlc-test-pg -e POSTGRES_USER=sdlc -e POSTGRES_PASSWORD=sdlc -e POSTGRES_DB=sdlc_test -p 127.0.0.1:54329:5432 postgres:16-alpine
bash scripts/verify-phase.sh
cd frontend
npm ci
npm run typecheck
npm run build
npm run test:e2e
docker rm -f sdlc-test-pg
```

## 環境變數

| 名稱 | 必填 | 用途 | 去哪裡拿 |
| ---- | ---- | ---- | ---- |
| `POSTGRES_USER` | 否 | PostgreSQL 資料庫使用者名稱，預設為 `sdlc` | 參考 `.env.example` 預設值或依需求設定 |
| `POSTGRES_PASSWORD` | 否 | PostgreSQL 資料庫密碼 | 本機開發自行設定，正式環境向團隊機密庫取得 |
| `POSTGRES_DB` | 否 | PostgreSQL 資料庫名稱，預設為 `sdlc_control_plane` | 參考 `.env.example` 預設值或依需求命名 |
| `DATABASE_URL` | 否 | 外部 PostgreSQL 完整連線字串，`production` 環境必填 | 外部資料庫管理員提供或參考 `.env.example` 註解格式 |
| `WEB_BIND_HOST` | 否 | Web 入口綁定主機位址，預設僅綁定 `127.0.0.1` | 依部署需求維持 `127.0.0.1` 或設為內網介面位址 |
| `WEB_PORT` | 否 | Web 入口對外監聽埠號，預設為 `8080` | 依本機或主機可用埠號設定 |
| `APP_ENV` | 否 | 執行環境模式，可選 `development`、`test`、`staging`、`production` | 依部署環境選擇，預設 `development` |
| `DEV_MOCK_LOGIN` | 否 | 控制是否啟用本機假目錄登入，`staging` 與 `production` 強制停用 | 本機開發設為 `true`，正式環境設為 `false` |
| `COOKIE_SECURE` | 否 | 控制 OIDC PKCE Cookie 是否加上 `Secure` 旗標 | 本機 HTTP 設為 `false`，HTTPS 環境設為 `true` |
| `JWT_SECRET` | 否 | Session JWT 簽章金鑰，`staging` 與 `production` 必填且至少 32 bytes | 以隨機金鑰產生器生成後存入團隊機密庫 |
| `COOKIE_SECRET` | 否 | OIDC PKCE Cookie 簽章金鑰，`staging` 與 `production` 必填且至少 32 bytes | 以隨機金鑰產生器生成後存入團隊機密庫 |
| `JWT_ISSUER` | 否 | JWT 簽發者識別網址，預設為 `https://sdlc-control-plane.local` | 依部署網域或 `.env.example` 預設值設定 |
| `OIDC_ISSUER_URL` | 否 | Google OIDC 發行者網址，啟用企業 SSO 時設定 | 使用 `.env.example` 預設的 `https://accounts.google.com` |
| `OIDC_CLIENT_ID` | 否 | Google OAuth 2.0 用戶端 ID，啟用企業 SSO 時必填 | 至 Google Cloud Console 憑證頁面申請 |
| `OIDC_CLIENT_SECRET` | 否 | Google OAuth 2.0 用戶端密鑰，啟用企業 SSO 時必填 | 至 Google Cloud Console 憑證頁面取得 |
| `OIDC_REDIRECT_URL` | 否 | Google OAuth 登入完成後的回呼網址 | 需與 Google Cloud Console 授權重新導向 URI 一致 |
| `MOCK_EMAIL_ALIASES` | 否 | 測試期將 Gmail 別名對應至假目錄帳號，例如 `a@gmail.com=b@example.com` | 依測試帳號與 `seed/mock_directory.yaml` 對照填寫 |
| `LLM_PROVIDER` | 否 | 共用 AI 供應者，支援 `mock` 或 `openai_compatible` | 本機免模型測試填 `mock`，接真實推論填 `openai_compatible` |
| `LLM_BASE_URL` | 否 | 相容 OpenAI API 的推論端點基底網址，使用 `openai_compatible` 時必填 | 依 Ollama、vLLM 或企業推論閘道位址填寫 |
| `LLM_API_KEY` | 否 | 呼叫推論端點的 API 金鑰，連接本機 Ollama 可填占位字串 | 向 LLM 服務提供方申請或向團隊機密庫取得 |
| `LLM_MODEL` | 否 | 預設推論模型名稱，使用 `openai_compatible` 時必填 | 依 Ollama 已下載模型或端點支援模型填寫 |
| `LLM_TIMEOUT_SECONDS` | 否 | 呼叫外部推論端點的逾時秒數，預設為 `30` | 依推論服務回應時間調整 |
| `MCP_ENDPOINT` | 否 | 輸出於 `/goal` 交接包的個人 Agent MCP 閘道網址 | 依本機或內網反向代理的 `/mcp` 位址設定 |

## 資料夾結構

```text
backend/             Go 1.26 後端服務（Clean Architecture：domain、application、ports、adapters 與 migrations）
frontend/            React 19 + TypeScript 5 前端 SPA、Nginx 設定與 Playwright E2E 測試
docs/                專案規劃文件、BDD 驗收規格與 README 圖檔（docs/images/）
policy/              高風險 8-Gate 簽核矩陣與職責分離策略檔（gate-signoff-matrix.yaml）
seed/                本機開發員工目錄與跨 BU 隔離測試種子資料（mock_directory.yaml）
scripts/             自動化驗證與測試報告腳本（verify-phase.sh、run-acceptance-tests.sh）
docker-compose.yml   本機一鍵啟動 PostgreSQL 16、後端 API 與 Nginx 入口之服務編排
.env.example         環境變數範本（複製為 .env 後使用）
```

## 作者與聯絡

平台工程團隊｜有問題請至 [GitHub Issues](https://github.com/slam0504/ai-sdlc-team-platform/issues) 提報。
