# 交接紀錄：readme-update-p1-docs

- **一句話結論**：通過（R2 修正完成）— 已依 `review-p1-r1.md` 逐項完成 B1、B2、S3 修正、通過 `readme-guide` 檢查（0 errors, 0 warnings）並推送至 `origin/feat/readme-update-p1-docs`，最新頂端 SHA 為 `ba88214a48eefc20a88df3af3b5ebd773b6f91df`。
- **關鍵事實（最多 5 行）**：
  1. 變更檔案（僅 3 個）：`README.md`、`docs/images/architecture.png`、`docs/images/workflow.png`（`git diff --name-status readme-update-base-v1` 已確認）。
  2. 已完成 R1 審查全部項目：B1（PAT 明文僅顯示一次與到期／撤銷前可重複使用）、B2（不可變 Event Store 限定為決策節點、影響邊、Gate 簽核與 MCP 寫入事件）、S3（補齊 `TEST_DATABASE_URL` 與測試 PostgreSQL 16 容器啟動／移除指令）。
  3. `npx --yes readme-guide@latest` JSON 與文字模式實測均為 `0 errors, 0 warnings`、`skippedRules: []`，最終摘要行：`✔ 沒有發現問題（0 個錯誤、0 個警告）`。
  4. 兩張 2x Retina PNG（`architecture.png` 2560×1520、`workflow.png` 2560×1280）皆以 `read_file` 高解析檢核，字體銳利、無截斷或重疊。
  5. 暫存繪圖腳本依規範放於 `/Users/eason/.gemini/antigravity-cli/brain/2a464379-bd7a-4726-b1c0-97bb389cef07/scratch/render-readme-diagrams.mjs`，執行完成後已刪除，worktree 完全乾淨。

- **目前狀態**：待 R2 審查（分支：`feat/readme-update-p1-docs`，最新 SHA：`ba88214a48eefc20a88df3af3b5ebd773b6f91df`）
- **基準起點**：`readme-update-base-v1`（`2ea462b53dc79db9492ac6115091f6aae36fe5b4`）
- **相關連結**：規劃書 `readme-update-plan-v1` ｜ 票單 `readme-update-plan-v1` ｜ 審查／免審紀錄 `review-p1-r1.md`（R1 需修正，待 R2 複審）

## 1. 已做的決定
- **專案識別與保密設定**：依私有庫遠端與無 `LICENSE`、`frontend/package.json` `"private": true` 等事實，省略 `## 授權` 與 `## 線上展示`，`## 作者與聯絡` 採平台工程團隊與 GitHub Issues 連結，不列個人聯絡資訊。
- **版本與測試指令對齊實作**：環境需求明列 `Docker Compose`、`Node.js 22`、`npm`、`Go 1.26`、`PostgreSQL 16`；使用技術僅列主版號（含 `Playwright 1`），不列 patch 版號；測試區塊僅含實際存在於 `scripts/verify-phase.sh` 與 `frontend/package.json` 的指令。
- **兩張圖表視覺風格**：依 `frontend/src/styles/workbench.css` 色彩系統（`#F7F9FB` / `#FFFFFF` / `#DCE3EC` / `#0F2038` / `#1A56DB` / `#0F766E` / `#B45309`）製作 2x Retina 圖檔並嵌入 `## 畫面`。

## 2. 已驗證／未驗證
- **R1 逐項修正摘要（R2 commit `ba88214a48eefc20a88df3af3b5ebd773b6f91df`）**：
  - **B1（PAT 顯示與重複使用語意）**：
    - `README.md` `## 功能`：改為「設定 5 種個人 AI Agent 偏好並核發明文僅顯示一次、到期或撤銷前可重複使用的 `pat_...` 權杖，產出無明文憑證的 `/goal` 交接包與 `/mcp` 閘道存取」。
    - `docs/images/architecture.png` Layer 3「1. 身分與權限」：改為「`pat_...` 明文僅顯示一次（到期／撤銷前可重用，DB 存 SHA-256）」。
    - `docs/images/workflow.png` Step 04「組態與憑證」：改為「設定 5 種個人 Agent 偏好，並核發明文僅顯示一次、到期或撤銷前可重複使用的 `pat_...`（DB 只存 SHA-256）。」。
  - **B2（不可變 Event Store 事件範圍）**：
    - `README.md` `## 畫面` 第二張圖下方說明句：改寫為「跨部門團隊從身分授權與商業承諾簽核出發，依部門權限邊界安全使用共用 AI 並產出交接包給個人 AI Agent，決策節點異動、Gate 簽核與 MCP 寫入事件皆寫入可即時驗證的不可變稽核軌跡。」。
    - `docs/images/workflow.png` Step 05：說明句改為「決策節點異動、Gate 簽核與 MCP 寫入事件皆留下可密碼學驗證的軌跡。」；「寫入 EVENT STORE」卡片改為「決策節點、影響邊、Gate 簽核與 MCP 寫入事件寫入不可變 `events`（DB trigger 阻擋 UPDATE / DELETE / TRUNCATE）。」。
  - **S3（測試資料庫前置準備）**：
    - 依 `backend/internal/testutil/pgtest.go` 與 `frontend/e2e/stage1-mvp.spec.ts:17,197`，於 `README.md` `### 執行測試` 區塊上方補充 `TEST_DATABASE_URL` 預設連線 `127.0.0.1:54329` `sdlc_test` 說明，並於 `bash` 區塊開頭／結尾加上獨立測試 PostgreSQL 16 容器啟動（`docker run -d --name sdlc-test-pg ...`）與移除（`docker rm -f sdlc-test-pg`）指令；已確認不觸發 `ENV004` 或 `CMD008`。
- **已驗證（R2 最新）**：
  - `npx --yes readme-guide@latest check /Users/eason/playground/project/ai-sdlc-team-platform-readme-p1/README.md --type web-app --lang zh-TW --json` → exit 0（`summary.errors: 0`, `summary.warnings: 0`, `projectFilesFound: true`, `skippedRules: []`）
  - `npx --yes readme-guide@latest check /Users/eason/playground/project/ai-sdlc-team-platform-readme-p1/README.md --type web-app --lang zh-TW` → exit 0，最終摘要行：`✔ 沒有發現問題（0 個錯誤、0 個警告）`
  - 視覺檢核（`read_file` `MediaResolution: "high"`）：
    - `docs/images/architecture.png`（2560×1520 / 1280×760 @2x，774K）：4 層架構、Layer 3「1. 身分與權限」`pat_...` 兩行對齊折行清晰，無重疊、無截斷、無模糊。
    - `docs/images/workflow.png`（2560×1280 / 1280×640 @2x，662K）：5 步協作流程、Step 04「組態與憑證」與 Step 05「寫入 EVENT STORE」文字完整清晰，無重疊、無截斷、無模糊。
  - Git 狀態與推送：`git status --porcelain` 為空、`git diff --name-status readme-update-base-v1` 僅含 `README.md`、`docs/images/architecture.png`、`docs/images/workflow.png`；新 commit `ba88214a48eefc20a88df3af3b5ebd773b6f91df` 含連續無空行 `Refs: readme-update-plan-v1` 與 `Phase: readme-update-p1`，已推送至 `origin/feat/readme-update-p1-docs`。
- **未驗證**：
  - `bash scripts/verify-phase.sh` 與 `frontend` `npm run test:e2e` → 本階段僅修改 `README.md` 與 `docs/images/*.png`，未改動程式或建置設定，故未重跑全套後端／瀏覽器測試（留待整合階段確認）。

## 3. 盤點來源清單
| README 內容項目 | 對應專案來源檔案 |
| --- | --- |
| 儲存庫遠端 URL 與專案名稱 | `git remote -v`（`git@github.com:slam0504/ai-sdlc-team-platform.git`）、既有 `README.md` |
| 前端架構、套件管理器與 npm scripts | `frontend/package.json`（React 19、TypeScript 5、Vite 6、Playwright 1、`"private": true`）、`frontend/package-lock.json` |
| Node.js 與 Nginx 主版號及代理規則 | `frontend/Dockerfile`（`node:22-alpine`、`nginx:1.27-alpine`）、`frontend/nginx.conf`（`/`、`/api/`、`/mcp`、`/healthz`、`/readyz`）、`frontend/vite.config.ts` |
| Go 主版號、模組與執行環境設定邏輯 | `backend/go.mod`（`go 1.26.0`、`go-ddd-core v0.15.0`、`go-ddd-adapters v0.14.0`）、`backend/Dockerfile`（`golang:1.26-alpine`）、`backend/cmd/server/main.go` |
| 本機服務編排與 PostgreSQL 版號 | `docker-compose.yml`（`postgres:16-alpine`、預設綁定 `127.0.0.1:8080`） |
| 全量 23 個環境變數與說明 | `.env.example`（含被註解的 `DATABASE_URL` 與 22 個有效變數）、`backend/internal/adapters/llm/factory.go` |
| 後端驗證腳本指令 | `scripts/verify-phase.sh` |
| 8-Gate SoD 與 7 種 RBAC 角色規格 | `policy/gate-signoff-matrix.yaml` |
| 不可變 `events`、17 節點、5 邊與知識庫結構 | `backend/migrations/001_stage1_mvp.up.sql`、`frontend/src/components/AuditChainView.tsx` |
| 5 種個人 AI Agent 與 6 個 `/mcp` 工具 | `backend/internal/domain/agent/types.go`、`backend/internal/adapters/mcp/server.go`、`frontend/src/components/AgentBridgeView.tsx` |
| 唯讀開發測試帳號與假目錄設計 | `seed/mock_directory.yaml`（`audit.viewer@example.com`）、`frontend/src/components/LoginView.tsx` |
| 共用 AI Pre-Prompt ACL 說明 | `frontend/src/components/CollabAIView.tsx` |
| UI 視覺配色系統 | `frontend/src/styles/workbench.css` |
| 資料夾結構 top 2 層項目 | `find ... -maxdepth 2` 實際目錄列舉 |

## 4. 下一步
1. 整合者使用 `./scripts/invoke-reviewer.sh` 針對受審 SHA `ba88214a48eefc20a88df3af3b5ebd773b6f91df` 進行第 2 輪獨立唯讀審查。
2. 審查通過後依工作流 4.5–4.8 執行 squash 合併、驗證紀錄與分支清理。

## 5. 環境設定（嚴禁寫入密碼或 Token）
- 本機執行流程只需複製 `.env.example` 為 `.env`，正式環境才需設定至少 32 bytes 的 `JWT_SECRET`、`COOKIE_SECRET` 及 Google OAuth / LLM 服務組態；所有敏感值須由團隊機密庫取得，不得寫入版控。
