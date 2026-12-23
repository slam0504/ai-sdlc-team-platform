# 交接紀錄：stage1-mvp-p3-collab-ai

- **一句話結論**：已完成 Stage 1 MVP P3「可抽換共用 AI Agent 介面與 SQL-level Pre-Prompt BU/Group ACL（`S1MVP_S04_1`、`S1MVP_S04_2`、`S1MVP_S04_3`）」實作與 R2 審查修正（完整解決 `review-p3-r1.md` B1、B2、B3、S1、S2）；`bash scripts/verify-phase.sh` exit 0（含 `gofmt`、`go vet`、`-race` 全數通過）、`ac_trace.py --run --cases S1MVP_S04_1 S1MVP_S04_2 S1MVP_S04_3` exit 3（3/3 P3 案例通過，測試指令 exit 0），已推送至 `origin/feat/stage1-mvp-p3-collab-ai`（HEAD：`83249bca42d40cbae4efcc6764232b46183a0f59`，紅燈 SHA：`1e03db36cb72a018ae52bef17dcd75e8a3bfb038`）。
- **關鍵事實（最多 5 行）**：
  1. Domain／Application／PostgreSQL 層：`NewACLScope`（阻擋 `platform_admin`、未綁定 owner 之 Agent、零 BU／零 Group 及越權 `requestedBUIDs`）、`Service.Ask`（送入 LLM 前執行 `ChunkAllowedByScope` 二次檢查，上游故障回傳 503 且零寫入 DB）、`KnowledgeIndex`（SQL-level `bu_id` 與 `visibility_group` 過濾並跳脫 `ILIKE`）。
  2. R2 安全修正（B1）：`OpenAICompatibleProvider` 改以 `httpclientstd.New` 搭配 `noRedirectRoundTripper`（檢查 `Scheme`/`Host` 一致並於收到 3xx 立即關閉回應本文回傳 `llm upstream redirect forbidden`），且 `Chat` 與 `HealthCheck` 亦對 3xx 明文拒絕；於單元與 HTTP 整合測試以雙 `httptest` Server 驗證 307/308 回傳 503 且第二台主機收到 0 次請求。
  3. R2 驗收有效性與實作改善（B2、S1、S2）：逾時模擬伺服器（`provider_test.go` 與 `p3_collab_ai_test.go`）於延遲結束後回傳合法 HTTP 200 OpenAI completion JSON（`LATE-COMPLETION-SHOULD-HAVE-TIMED-OUT`），單元測試並驗證 `DeadlineExceeded`／`net.Error.Timeout()` 語意；`BuildRegistry` 與 `NewOpenAICompatibleProvider` 對 `openai_compatible` 缺 `Model` fail-fast（S1）；`MockProvider` 與 `OpenAICompatibleProvider` 如實宣告 `Streaming: false`（S2）。
  4. R2 Commit Trailer 與歷史保留（B3）：保留既有 `1e03db3`、`d070bdf` 完整祖先鏈不改寫（整合者已於 `workflow-records` 根目錄 `trial-log.md` 留痕）；R2 commit `83249bc` 使用 `--trailer` 旗標建立並實測通過 `Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p3]`。
  5. 下一步：整合者提交 `records` worktree（`acceptance-run-p3.md`、`handoff-p3.md`）並派發唯讀審查者對 `83249bca42d40cbae4efcc6764232b46183a0f59` 進行 R2 審查。

- **目前狀態**：待審查（R2）（分支：`feat/stage1-mvp-p3-collab-ai`，最新 SHA：`83249bca42d40cbae4efcc6764232b46183a0f59`）
- **基準起點**：`stage1-mvp-base-v4`（`8e04b74758d19c2f7cfbc61c065891cc8e5bd270`）
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ R1 審查 `review-p3-r1.md` ｜ 試跑紀錄 `trial-log.md` ｜ 紅燈證據 `red-p3.md` ｜ 驗收報告 `acceptance-run-p3.md`

## 1. R2 修正與實作變更清單
### R2 修正摘要（對應 `review-p3-r1.md`）
- **B1（禁止 LLM Client 跟隨重新導向）**：
  - `backend/internal/adapters/llm/openai_compatible.go`：實作 `noRedirectRoundTripper`，驗證 `req.URL.Scheme`／`Host` 與設定的 `baseURL` 一致（否則回傳 `llm upstream host mismatch`），並在收到任何 3xx 回應時關閉 body 並回傳 `llm upstream redirect forbidden: status <code>`；預設 client 由 `httpclientstd.New(httpclientstd.WithTimeout(timeout), httpclientstd.WithTransport(...))` 建構；`Chat` 與 `HealthCheck` 對自訂注入 client 收到的 3xx 亦回傳 `redirect forbidden` 錯誤。
  - `backend/internal/adapters/llm/provider_test.go`（`TestOpenAICompatibleProvider_ForbidsRedirects307And308`、`TestOpenAICompatibleProvider_InjectedClientRejects3xx`）與 `backend/internal/adapters/httpapi/p3_collab_regression_test.go`（`TestP3CollabHTTP_ForbidsUpstream307And308Redirects`）：以雙本機 `httptest.NewServer` 驗證 307／308 重導向至第二台伺服器時，API 回傳 HTTP 503 `application/problem+json`，且第二台伺服器收到 **0 次請求**。
- **B2（逾時測試有效性）**：
  - `backend/internal/adapters/httpapi/p3_collab_ai_test.go`（`TestS1MVP_S04_3_UpstreamLLMFailure503AndZeroBUForbidden403`）：**僅將逾時模擬伺服器從空白 HTTP 200 加強為回傳完整合法的 HTTP 200 OpenAI completion JSON**（含 `id`、`model`、`choices[0].message.content = "LATE-COMPLETION-SHOULD-HAVE-TIMED-OUT"`、`usage`），未刪除或弱化任何既有斷言（保留 HTTP 503、`application/problem+json`、`/api/v1/me` 存活檢查與 `events` 筆數零變動斷言）。若移除 client 逾時設定，測試將收到 HTTP 200 而明確失敗。
  - `backend/internal/adapters/llm/provider_test.go`（`TestOpenAICompatibleProvider_SuccessAndFailClosedErrors`）：逾時模擬伺服器改回傳完整合法 200 OpenAI completion JSON，並額外驗證錯誤具備 `errors.Is(err, context.DeadlineExceeded)` 或 `net.Error.Timeout()` 語意。
- **B3（Commit Trailer 規範）**：
  - 不改寫已推送之 `1e03db3` 與 `d070bdf`（保留 `red-p3.md` 祖先鏈綁定，並由整合者於 `workflow-records` 根目錄 `trial-log.md` 記錄處置）。
  - R2 修正 commit `83249bca42d40cbae4efcc6764232b46183a0f59` 使用 `--trailer "Refs: stage1-mvp-plan-v1" --trailer "Phase: stage1-mvp-p3"` 提交，驗證輸出：
    ```text
    83249bc Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p3]
    ```
- **S1（`openai_compatible` 初始化驗證 `Model`）**：
  - `backend/internal/adapters/llm/factory.go`（`BuildRegistry`）與 `backend/internal/adapters/llm/openai_compatible.go`（`NewOpenAICompatibleProvider`）：於初始化即檢查 `strings.TrimSpace(cfg.Model) == ""` 並 fail-fast 回報錯誤；於 `provider_test.go` 新增測試確認缺 `Model` 時回報錯誤。
- **S2（如實宣告 `Streaming` 能力）**：
  - `backend/internal/adapters/llm/mock_provider.go` 與 `backend/internal/adapters/llm/openai_compatible.go`：`Capabilities()` 將 `Streaming` 設為 `false`（符合目前 `StreamChat` 緩衝整段回覆之實作），並於 `provider_test.go` 與 `p3_collab_regression_test.go` 驗證 `Capabilities().Streaming == false`。

### 實作與變更檔案清單
- **Domain**：`backend/internal/domain/collab/scope.go`、`backend/internal/domain/collab/scope_test.go`
- **Application**：`backend/internal/application/collab/service.go`、`backend/internal/application/collab/service_test.go`
- **Adapters (LLM)**：`backend/internal/adapters/llm/registry.go`、`backend/internal/adapters/llm/mock_provider.go`、`backend/internal/adapters/llm/openai_compatible.go`、`backend/internal/adapters/llm/factory.go`、`backend/internal/adapters/llm/provider_test.go`
- **Adapters (PostgreSQL)**：`backend/internal/adapters/postgres/knowledge_index.go`、`backend/internal/adapters/postgres/knowledge_index_test.go`
- **Adapters (HTTP & Tests)**：`backend/internal/adapters/httpapi/collab_handler.go`、`backend/internal/adapters/httpapi/p3_collab_ai_test.go`、`backend/internal/adapters/httpapi/p3_collab_regression_test.go`
- **Acceptance Manifest**：`docs/acceptance/stage1-mvp.tests.md`（僅維持既有追加 `S1MVP_S04_1`、`S1MVP_S04_2`、`S1MVP_S04_3`）

## 2. 已驗證／未驗證
- **已驗證**：
  - `git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go backend/internal/ports backend/internal/adapters/authz backend/internal/adapters/platform backend/migrations` → exit 0；`git diff --quiet HEAD -- docs/acceptance/stage1-mvp.tests.md` → exit 0（維持既有追加 3 行未再變動）。
  - `gofmt -l backend` 無輸出；`grep -rn "golang-jwt\|internal/adapters" backend/internal/application backend/internal/domain` 無輸出；`git status --porcelain --untracked-files=all` 無輸出。
  - `git log -1 --format='%h Refs=[%(trailers:key=Refs,valueonly,separator=%x2c)] Phase=[%(trailers:key=Phase,valueonly,separator=%x2c)]'` → `83249bc Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p3]`。
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過）。
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S04_1 S1MVP_S04_2 S1MVP_S04_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p3.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p3.md` → exit 3（3/3 案全過，測試指令 exit 0，受測 SHA：`83249bca42d40cbae4efcc6764232b46183a0f59`，執行目錄：`/Users/eason/playground/project/ai-sdlc-team-platform-p3/.scratch/ac-runs/91fd3fe9`）。
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P4–P5 尚未實作，留待後續階段整合完成後執行。
  - 實際外部 Ollama／vLLM 端點實機連線 → 本階段以本機 `httptest` OpenAI `/v1/chat/completions` 相容模擬伺服器驗證。

## 3. 下一步
1. 整合者於 `records` worktree 提交更新後的 `acceptance-run-p3.md` 與 `handoff-p3.md`。
2. 整合者派發唯讀審查者對 `83249bca42d40cbae4efcc6764232b46183a0f59` 進行 R2 審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `LLM_PROVIDER`（選填，預設 `mock`）：支援 `mock` 或 `openai_compatible`。
- `LLM_BASE_URL`（選用 `openai_compatible` 時必填）：OpenAI 相容推論端點基礎 URL（如本地 Ollama／vLLM `/v1` 端點）。
- `LLM_MODEL`（**條件式必填**：`LLM_PROVIDER=openai_compatible` 時必填，缺漏於初始化即 fail-fast 回報錯誤；`LLM_PROVIDER=mock` 時選填，預設 `mock-collab-v1`）。
- `LLM_API_KEY`（選填）：若設定則以 Bearer Token 傳送至 `openai_compatible` 端點（切勿寫入實際金鑰）。
- `LLM_TIMEOUT_SECONDS`（選填，預設 `30`）：上游 LLM HTTP 請求逾時秒數。
