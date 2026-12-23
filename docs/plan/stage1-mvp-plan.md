# 第一階段 MVP 實作規劃書（DDD / Clean Architecture + BDD → TDD）

- 主題：`stage1-mvp`
- 規劃書 Tag：`stage1-mvp-plan-v1`
- 驗收規格：`docs/acceptance/stage1-mvp.md`（ID 前綴：`S1MVP`，7 情境 19 案例）
- 測試清單：`docs/acceptance/stage1-mvp.tests.md`
- 核准紀錄：`../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md`
- 藍圖真源（唯讀參考）：`../ai-sdlc-team-blueprint`（`db/ddl/event_store.sql`、`policy/gate-signoff-matrix.yaml`、`api/openapi.yaml`、`mcp/tools.json`）

---

## 一、架構與工程紀律（DDD + Clean Architecture + `go-ddd-core` / `go-ddd-adapters`）

本服務後端嚴格遵循 **DDD + Clean Architecture** 依賴反轉原則，直接建構於既有的：
- `github.com/slam0504/go-ddd-core v0.15.0`（Domain 基型、Ports、Application CQRS、EventSourcing、Bootstrap、Errorsx）
- `github.com/slam0504/go-ddd-adapters v0.14.0`（pgx `TxManager`、stdlib HTTP Server & Health & AuthMW、JWT `TokenVerifier`、stdlib `httpclient`、`slogger`）

### 分層與依賴方向（內層絕不依賴外層）

1. **Domain 層（`backend/internal/domain/`）** — 零 DB／HTTP／ORM 標籤，僅依賴 Go 標準函式庫與 `go-ddd-core/domain`：
   - `domain/decision`：富聚合根 `DecisionNode`（嵌入 `domain.BaseAggregate[NodeID]`）、`ImpactEdge`、值物件（17 種 `NodeType`、6 種 `LifecycleState`、5 種 `EdgeType`、`RiskTier`、`WhyReference`）。所有狀態轉移與不變量皆封裝於聚合方法，違規一律回傳 `domain.NewRuleViolation(code, msg)`，成功一律以過去式事件（`DecisionNodeProposed`、`DecisionNodeActivated`、`DecisionNodeMarkedStale`、`DecisionNodeSuperseded`、`DecisionNodeDropped`、`DecisionNodeRevised`）呼叫 `Record(...)`。嚴禁任意 setter。
   - `domain/gate`：富聚合根 `GateDecision`（嵌入 `domain.BaseAggregate[GateDecisionID]`），鎖定 8 個核定 `GateID`、6 種全小寫 `GateState`、職責分離（`forbid_author_approval`）、禁止 `agent`/`auditor`/`platform_admin` 業務簽核、`min_approvers` 與 `mandatory_roles`（如 `drop_paying_customer` 必含 `seller` 且至少 2 位不同核准人）。
   - `domain/identity`：值物件 `Role`（7 角色）、`Principal`、`DirectoryUser`、`AgentTokenMeta`、`BUID`、`GroupID`。
   - `domain/agent`：值物件 `AgentType`（`claude_code`、`codex`、`gemini_cli`、`cursor`、`custom_mcp`）、`AgentProfile`、`HandoffPackage`。
   - `domain/collab`：值物件 `ACLScope`、`KnowledgeChunk`、`CollabAnswer`、`Citation`。

2. **Ports 層（`backend/internal/ports/`）** — 純介面契約：
   - 直接複用 `go-ddd-core` 既有契約：`auth.TokenVerifier`、`auth.Authorizer`、`database.TxManager`、`health.Check`、`httpclient.Client`、`logger.Logger`、`eventsourcing.EventStore`。
   - 領域專屬 Port：
     - `ports/llmprovider`：可抽換共用 AI 介面 `Provider`（`Name`、`Capabilities`、`Chat`、`StreamChat`、`HealthCheck`）與 `Registry`。
     - `ports/directory`：可抽換員工目錄與群組／BU 權限介面 `Store`（`LookupByEmail`、`LookupByUserID`、`ListUsers`、`IsRevoked`、`SetDisabled`）。
     - `ports/auditstore`：集中式 14 欄事件信封、零跳號 `audit_chain_head` SHA-256 雜湊鏈、樂觀鎖、冪等快取與 CQRS 投影儲存契約。
     - `ports/agentbridge`：`ProfileStore`、`TokenStore`、`HandoffRenderer`。

3. **Application 層（`backend/internal/application/`）** — 用例與 CQRS 編排：
   - 依賴 `internal/domain`、`internal/ports` 與 `go-ddd-core/{application,domain,pkg/errorsx,pkg/idgen,ports}`。
   - 全部採建構子注入（嚴禁 Service Locator 或靜態 Facade）；查詢與修訂全採強型別結構（嚴禁 `map[string]any`）。
   - 統一錯誤模型：`go-ddd-core/pkg/errorsx.Error`（含 `WithDetail("current_version", ...)` 供 RFC 9457 `409 Conflict` 映射）。
   - 子模組：`application/decision`、`application/gate`、`application/authsvc`、`application/collab`、`application/agentbridge`。

4. **Adapters / Infrastructure 層（`backend/internal/adapters/`）**：
   - 複用 `go-ddd-adapters`：`ports/database/pgx`、`transport/http/stdlib`、`transport/http/stdlib/health`、`transport/http/stdlib/authmw`、`auth/jwt`、`httpclient/std`、`logger/slogger`。
   - 專案專屬實作：
     - `adapters/postgres`：PostgreSQL 16 `pgxpool` 實作（`audit_chain_head FOR UPDATE` 零跳號、`events` 防竄改觸發器、14 欄信封、`idempotency_records`、CQRS 投影、`agent_tokens`、`agent_profiles`）。
     - `adapters/oidc`：Google OAuth 2.0 / OIDC Authorization Code + PKCE + JWKS RS256 驗證（支援 `OIDC_ISSUER_URL` 覆寫供本機 fake OIDC 測試）。
     - `adapters/directory`：`seed/mock_directory.yaml` 載入器 + PostgreSQL 實作（支援 `MOCK_EMAIL_ALIASES` 環境變數映射真實 Gmail）。
     - `adapters/authz`：`auth.Authorizer` 實作（`default_decision: deny`、角色／BU／群組 ACL、載入 `policy/gate-signoff-matrix.yaml`）。
     - `adapters/llm`：`mock` 與 `openai_compatible`（相容 Ollama／vLLM／LM Studio `/v1/chat/completions`）Provider 實作。
     - `adapters/agentbridge`：5 種個人 Agent（`claude_code`、`codex`、`gemini_cli`、`cursor`、`custom_mcp`）設定檔與 `/goal` 交接包產生器。
     - `adapters/httpapi`：REST 端點、RFC 9457 `application/problem+json` 錯誤轉換器、`If-Match`／`Idempotency-Key` 中介層（嚴格保證先驗證授權再查冪等快取）。
     - `adapters/mcp`：Streamable HTTP `/mcp` 端點（`github.com/modelcontextprotocol/go-sdk`），驗證個人 `pat_...` 並強制 `owner_user_id` 權限上限與 6 項工具 Gate 規則。

5. **Bootstrap 組合根（`backend/cmd/server/main.go`）**：
   - 使用 `go-ddd-core/bootstrap.App` 依序啟動資料庫、Migration／Seed、HTTP/MCP Server 並支援優雅關閉。

6. **Web 前端（`frontend/`）**：
   - React + TypeScript + Vite SPA，由 Nginx 反向代理統一掛載於 `http://localhost:8080`（`/api/*` 與 `/mcp` 轉發至 Go API），附 Playwright E2E 測試。

---

## 二、規劃審查包（純事實＋邊界）

- **目標範圍**：單一新專案 `/Users/eason/playground/project/ai-sdlc-team-platform`；不動 `../ai-software-engineering` 與 `../ai-sdlc-team-blueprint`。
- **高風險獨立切片**：`P2` 單獨承載所有身分驗證（Google OIDC PKCE）、假目錄、Web JWT / Agent PAT 派發與即時撤銷、RBAC 與 8 Gate 職責分離（SoD）簽核引擎，獨立送審與整合驗證。
- **共用契約（4.2 `stage1-mvp-base-v1`）**：由整合者先定稿並 commit `backend/go.mod`、`backend/migrations/`、`policy/gate-signoff-matrix.yaml`、`seed/mock_directory.yaml`、`backend/internal/domain/` 基礎值物件、`backend/internal/ports/` 全部 Port 介面、`backend/internal/testutil/`（`RecordDataSource` + PostgreSQL 測試 helper）、`scripts/run-acceptance-tests.sh`（Go + Playwright JUnit XML 轉換器），打 `stage1-mvp-base-v1` tag。
- **完整驗證指令（`<驗證指令>`）**：
  - 階段 P1–P4 整合驗證：`PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --verify-chain ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md && bash scripts/verify-phase.sh`（執行 `gofmt`、`go vet ./...`、`go test -race -count=1 ./...`，並輔以 `ac_trace.py --run --cases ...` 確認階段案例綠燈；4.6 完整驗收時於所有階段完成後執行不帶 `--cases`/`--regression` 的完整 `ac_trace.py --run`）。
  - 最終完整驗收（4.6 / 4.7）：
    ```bash
    PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py \
      --verify-chain ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md \
    && PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py \
      --run \
      --spec docs/acceptance/stage1-mvp.md \
      --approval ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md \
      --manifest docs/acceptance/stage1-mvp.tests.md \
      --tests backend frontend/e2e \
      --red-evidence ../ai-sdlc-team-platform-records/stage1-mvp/red-p1.md \
      --red-evidence ../ai-sdlc-team-platform-records/stage1-mvp/red-p2.md \
      --red-evidence ../ai-sdlc-team-platform-records/stage1-mvp/red-p3.md \
      --red-evidence ../ai-sdlc-team-platform-records/stage1-mvp/red-p4.md \
      --red-evidence ../ai-sdlc-team-platform-records/stage1-mvp/red-p5.md \
      --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" \
      --report ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-final.md
    ```

---

## 三、五階段拆解表（P1–P5）

| 階段 | 範圍（允許修改檔案／模組） | 前置階段 | 共用檔案負責者 | 允許開始條件 | 完成條件（對應驗收案例 ID） |
|---|---|---|---|---|---|
| **P1** (`feat/stage1-mvp-p1-eventstore`) | `backend/internal/domain/decision/`、`backend/internal/application/decision/`、`backend/internal/adapters/postgres/eventstore*.go`、`backend/internal/adapters/postgres/decision*.go`、`backend/internal/adapters/httpapi/problem.go`、`backend/internal/adapters/httpapi/decision*.go`、`backend/internal/adapters/httpapi/p1_eventstore_test.go`、`docs/acceptance/stage1-mvp.tests.md`（追加 P1 列） | 無 | `docs/acceptance/stage1-mvp.tests.md` 依序整合；共用契約由整合者在 4.2 定案 | `stage1-mvp-base-v1` 已建立且 `acceptance-approval-v1.md` 通過 `--verify-chain` | 留下 `red-p1.md` 紅燈證據，完成實作後通過 `S1MVP_S02_1`、`S1MVP_S02_2`、`S1MVP_S02_3` 與 `go test -race ./...` |
| **P2** (`feat/stage1-mvp-p2-auth-gate`，**高風險獨立切片**) | `backend/internal/domain/gate/`、`backend/internal/domain/identity/`、`backend/internal/domain/decision/`、`backend/internal/application/decision/`、`backend/internal/application/authsvc/`、`backend/internal/application/gate/`、`backend/internal/adapters/oidc/`、`backend/internal/adapters/directory/`、`backend/internal/adapters/authz/`、`backend/internal/adapters/postgres/auth*.go`、`backend/internal/adapters/postgres/gate*.go`、`backend/internal/adapters/httpapi/auth*.go`、`backend/internal/adapters/httpapi/gate*.go`、`backend/internal/adapters/httpapi/decision_handler.go`、`backend/internal/adapters/httpapi/p2_*_test.go`、`docs/acceptance/stage1-mvp.tests.md`（追加 P2 列） | P1 | 整合者於 P1 合併後更新 base tag | P1 已整合至 `feat/stage1-mvp` 並通過 4.6 驗證且最新 base tag 已建立 | 留下 `red-p2.md` 紅燈證據，完成實作後通過 `S1MVP_S01_1`、`S1MVP_S01_2`、`S1MVP_S01_3`、`S1MVP_S01_4`、`S1MVP_S03_1`、`S1MVP_S03_2`、`S1MVP_S03_3` |
| **P3** (`feat/stage1-mvp-p3-collab-ai`) | `backend/internal/domain/collab/`、`backend/internal/application/collab/`、`backend/internal/adapters/llm/`、`backend/internal/adapters/postgres/knowledge*.go`、`backend/internal/adapters/httpapi/collab*.go`、`backend/internal/adapters/httpapi/p3_*_test.go`、`docs/acceptance/stage1-mvp.tests.md`（追加 P3 列） | P2 | 整合者於 P2 合併後更新 `stage1-mvp-base-v3` | P2 已整合至 `feat/stage1-mvp` 並通過 4.6 驗證且 `stage1-mvp-base-v3` 已建立 | 留下 `red-p3.md` 紅燈證據，完成實作後通過 `S1MVP_S04_1`、`S1MVP_S04_2`、`S1MVP_S04_3` |
| **P4** (`feat/stage1-mvp-p4-agent-mcp`) | `backend/internal/domain/agent/`、`backend/internal/application/agentbridge/`、`backend/internal/adapters/agentbridge/`、`backend/internal/adapters/postgres/agent*.go`、`backend/internal/adapters/mcp/`、`backend/internal/adapters/httpapi/agent*.go`、`backend/internal/adapters/httpapi/p4_*_test.go`、`backend/cmd/server/`（含 `main.go` 與 `main_test.go`）、`docs/acceptance/stage1-mvp.tests.md`（追加 P4 列） | P3 | 整合者於 P3 合併後更新 `stage1-mvp-base-v5` | P3 已整合至 `feat/stage1-mvp` 並通過 4.6 驗證且 `stage1-mvp-base-v5` 已建立 | 留下 `red-p4.md` 紅燈證據，完成實作後通過 `S1MVP_S05_1`、`S1MVP_S05_2`、`S1MVP_S06_1`、`S1MVP_S06_2` |
| **P5** (`feat/stage1-mvp-p5-web-docker`) | `frontend/`、`docker-compose.yml`、`backend/Dockerfile`、`frontend/Dockerfile`、`frontend/nginx.conf`、`.env.example`、`.dockerignore`、`backend/internal/e2e/`、`docs/acceptance/stage1-mvp.tests.md`（追加 P5 列） | P4 | 整合者於 P4 合併後更新 `stage1-mvp-base-v6` | P4 已整合至 `feat/stage1-mvp` 並通過 4.6 驗證且 `stage1-mvp-base-v6` 已建立 | 留下 `red-p5.md` 紅燈證據，完成實作後通過 `S1MVP_S07_1`、`S1MVP_S07_2` 與全量 19 案例 `ac_trace.py --run` 綠燈 |
