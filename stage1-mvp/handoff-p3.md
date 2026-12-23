# 交接紀錄：stage1-mvp-p3-collab-ai

- **一句話結論**：已完成 Stage 1 MVP P3「可抽換共用 AI Agent 介面與 SQL-level Pre-Prompt BU/Group ACL（`S1MVP_S04_1`、`S1MVP_S04_2`、`S1MVP_S04_3`）」實作與測試；`bash scripts/verify-phase.sh` exit 0（含 `gofmt`、`go vet`、`-race` 全數通過）、`ac_trace.py --run --cases S1MVP_S04_1 S1MVP_S04_2 S1MVP_S04_3` exit 3（3/3 P3 案例通過，測試指令 exit 0），已推送至 `origin/feat/stage1-mvp-p3-collab-ai`（HEAD：`d070bdfaca8b78af0817ed6ee582afabf15f3108`，紅燈 SHA：`1e03db36cb72a018ae52bef17dcd75e8a3bfb038`）。
- **關鍵事實（最多 5 行）**：
  1. Domain 層（`backend/internal/domain/collab/scope.go`、`scope_test.go`）：實作 `NewACLScope`（嚴格阻擋 `platform_admin`、未綁定 owner 之 Agent、缺可讀業務角色、零 BU／零 Group，以及 `requestedBUIDs` 任一越權 fail-closed 拒絕）、`ValidateQuestion`（Trim 後非空且上限 4000 runes）與 `ChunkAllowedByScope`。
  2. Application 層（`backend/internal/application/collab/service.go`、`service_test.go`）：實作 `Service.Ask` 與 `ProviderStatus`；最先執行 ACL 與問題驗證（HTTP 403／422），對回傳之知識片段執行 `ChunkAllowedByScope` 防禦性二次過濾（越權直接回 `CodeForbidden` 不送 LLM），組裝嚴格受限上下文送往 `llmprovider.Registry` 解析的 Provider，上游故障回傳 `CodeUnavailable`（HTTP 503）且零寫入 DB。
  3. Adapters PostgreSQL KnowledgeIndex（`backend/internal/adapters/postgres/knowledge_index.go`、`knowledge_index_test.go`）：實作 `auditstore.KnowledgeIndex`，以 `LEFT JOIN business_units_projection` 與 `COALESCE(NULLIF(BTRIM(n.visibility_group), ''), NULLIF(BTRIM(b.visibility_group), '')) = ANY($2)` 進行 SQL-level Pre-Prompt ACL 過濾，對 `ILIKE` 跳脫 `\`、`%`、`\_`，並確保 `NULL`/空字串 group 嚴格 fail-closed。
  4. Adapters LLM 與 HTTP（`backend/internal/adapters/llm/`、`backend/internal/adapters/httpapi/collab_handler.go`）：實作執行緒安全 `Registry`、純 `req.Messages` 離線 `MockProvider`、使用注入 `httpclient.Client` 並 fail-closed 的 `OpenAICompatibleProvider`、`ConfigFromEnv`／`BuildRegistry` 工廠，以及 `POST /api/v1/collab/ask` 與 `GET /api/v1/collab/providers` 端點。
  5. 下一步：整合者提交 `records` worktree（`red-p3.md`、`acceptance-run-p3.md`、`handoff-p3.md`）並派發唯讀審查者審查 `d070bdfaca8b78af0817ed6ee582afabf15f3108`。

- **目前狀態**：待審查（分支：`feat/stage1-mvp-p3-collab-ai`，最新 SHA：`d070bdfaca8b78af0817ed6ee582afabf15f3108`）
- **基準起點**：`stage1-mvp-base-v4`（`8e04b74758d19c2f7cfbc61c065891cc8e5bd270`）
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 紅燈證據 `red-p3.md` ｜ 驗收報告 `acceptance-run-p3.md`

## 1. 實作與變更檔案清單
- **Domain**：`backend/internal/domain/collab/scope.go`、`backend/internal/domain/collab/scope_test.go`
- **Application**：`backend/internal/application/collab/service.go`、`backend/internal/application/collab/service_test.go`
- **Adapters (LLM)**：`backend/internal/adapters/llm/registry.go`、`backend/internal/adapters/llm/mock_provider.go`、`backend/internal/adapters/llm/openai_compatible.go`、`backend/internal/adapters/llm/factory.go`、`backend/internal/adapters/llm/provider_test.go`
- **Adapters (PostgreSQL)**：`backend/internal/adapters/postgres/knowledge_index.go`、`backend/internal/adapters/postgres/knowledge_index_test.go`
- **Adapters (HTTP & Tests)**：`backend/internal/adapters/httpapi/collab_handler.go`、`backend/internal/adapters/httpapi/p3_collab_ai_test.go`、`backend/internal/adapters/httpapi/p3_collab_regression_test.go`
- **Acceptance Manifest**：`docs/acceptance/stage1-mvp.tests.md`（僅追加 `S1MVP_S04_1`、`S1MVP_S04_2`、`S1MVP_S04_3`）

## 2. 已驗證／未驗證
- **已驗證**：
  - `git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go backend/internal/ports backend/internal/adapters/authz backend/internal/adapters/httpapi/auth_handler.go backend/internal/adapters/httpapi/decision_handler.go backend/internal/adapters/httpapi/gate_handler.go backend/migrations` → exit 0。
  - `gofmt -l backend` 無輸出；`grep -rn "golang-jwt\|internal/adapters" backend/internal/application backend/internal/domain` 無輸出；`git status --porcelain --untracked-files=all` 無輸出。
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過）。
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --red S1MVP_S04_1 S1MVP_S04_2 S1MVP_S04_3 --phase stage1-mvp-p3 ...` → exit 0（紅燈 SHA：`1e03db36cb72a018ae52bef17dcd75e8a3bfb038`，報告：`red-p3.md`）。
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S04_1 S1MVP_S04_2 S1MVP_S04_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p3.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p3.md` → exit 3（3/3 案全過，測試指令 exit 0，受測 SHA：`d070bdfaca8b78af0817ed6ee582afabf15f3108`，執行目錄：`/Users/eason/playground/project/ai-sdlc-team-platform-p3/.scratch/ac-runs/5a90a2e9`）。
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P4–P5 尚未實作，留待後續階段整合完成後執行。
  - 實際外部 Ollama／vLLM 端點實機連線 → 本階段以本機 `httptest` OpenAI `/v1/chat/completions` 相容模擬伺服器驗證。

## 3. 下一步
1. 整合者於 `records` worktree 提交 `red-p3.md`、`acceptance-run-p3.md` 與 `handoff-p3.md`。
2. 整合者派發唯讀審查者對 `d070bdfaca8b78af0817ed6ee582afabf15f3108` 進行審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `LLM_PROVIDER`（選填，預設 `mock`）：支援 `mock` 或 `openai_compatible`。
- `LLM_BASE_URL`（選用 `openai_compatible` 時必填）：OpenAI 相容推論端點基礎 URL（如本地 Ollama／vLLM `/v1` 端點）。
- `LLM_MODEL`（選填）：預設模型名稱（`mock` 預設為 `mock-collab-v1`）。
- `LLM_API_KEY`（選填）：若設定則以 Bearer Token 傳送至 `openai_compatible` 端點（切勿寫入實際金鑰）。
- `LLM_TIMEOUT_SECONDS`（選填，預設 `30`）：上游 LLM HTTP 請求逾時秒數。
