# 交接紀錄：stage1-mvp-p3-collab-ai

- **一句話結論**：已完成 Stage 1 MVP P3「可抽換共用 AI Agent 介面與 SQL-level Pre-Prompt BU/Group ACL（`S1MVP_S04_1`、`S1MVP_S04_2`、`S1MVP_S04_3`）」實作與 R4 審查修正（完整解決 `review-p3-r3.md` 唯一阻塞項目 B1：ACL 權限改採精確比對並排除空白填充授權識別碼）；`bash scripts/verify-phase.sh` exit 0（含 `gofmt`、`go vet`、`-race` 全數通過）、`ac_trace.py --run --cases S1MVP_S04_1 S1MVP_S04_2 S1MVP_S04_3` exit 3（3/3 P3 案例通過，測試指令 exit 0），已推送至 `origin/feat/stage1-mvp-p3-collab-ai`（HEAD：`efcc47b4418d0d88a9507be3b02ad0328ef5cff4`，紅燈 SHA：`1e03db36cb72a018ae52bef17dcd75e8a3bfb038`）。
- **關鍵事實（最多 5 行）**：
  1. Domain／Application／PostgreSQL 層：`NewACLScope`（阻擋 `platform_admin`、未綁定 owner 之 Agent、零 BU／零 Group 及越權 `requestedBUIDs`）、`Service.Ask`（送入 LLM 前執行 `ChunkAllowedByScope` 二次檢查，上游故障回傳 503 且零寫入 DB）、`KnowledgeIndex`（SQL-level `bu_id` 與 `visibility_group` 過濾並跳脫 `ILIKE`）。
  2. R4 ACL 精確比對修正（`review-p3-r3.md` B1）：`backend/internal/domain/collab/scope.go` 移除對 `p.BUIDs`／`p.Groups` 的 `TrimSpace` 轉換，改以 `exactUniqueSorted` 排除空字串與含前後空白項目（`strings.TrimSpace(v) != v`）；`requestedBUIDs` 正規化後同時要求在 `permittedBUs` 與 `p.CanAccessBU(bu)` 皆為真；`ChunkAllowedByScope` 與 `backend/internal/adapters/postgres/knowledge_index.go`（`SearchPermitted` 透過 `filterExactIdentifiers`）全面維持精確比對並排除空白填充項目，並於 Domain／Application／PG16／HTTP 補齊 BU 與群組雙向回歸測試。
  3. R3 安全與設定修正（`review-p3-r2.md` B1／S1）：`NewOpenAICompatibleProvider` 統一以 `noRedirectRoundTripper` 封裝預設與注入 `Transport`；`BuildRegistry` 於 `LLM_PROVIDER=mock` 時忽略僅殘留 `LLM_BASE_URL` 而 `LLM_MODEL` 為空之設定。
  4. R2／R3／R4 Commit Trailer 與歷史保留：`efcc47b` 使用 `--trailer` 旗標建立並實測通過 `Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p3]`；保留既有紅燈與歷史祖先鏈不改寫。
  5. 下一步：整合者提交 `records` worktree（`acceptance-run-p3.md`、`handoff-p3.md`）並派發唯讀審查者對 `efcc47b4418d0d88a9507be3b02ad0328ef5cff4` 進行 R4 審查。

- **目前狀態**：待審查（R4）（分支：`feat/stage1-mvp-p3-collab-ai`，最新 SHA：`efcc47b4418d0d88a9507be3b02ad0328ef5cff4`）
- **基準起點**：`stage1-mvp-base-v4`（`8e04b74758d19c2f7cfbc61c065891cc8e5bd270`）
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ R1 審查 `review-p3-r1.md` ｜ R2 審查 `review-p3-r2.md` ｜ R3 審查 `review-p3-r3.md` ｜ 試跑紀錄 `trial-log.md` ｜ 紅燈證據 `red-p3.md` ｜ 驗收報告 `acceptance-run-p3.md`

## 1. R4、R3 與 R2 修正與實作變更清單
### R4 修正摘要（對應 `review-p3-r3.md`）
- **B1（ACL 正規化不得將帶空白之授權 BU／群組識別碼轉為有效授權）**：
  - `backend/internal/domain/collab/scope.go`：將 `normalizeNonEmptyUniqueSorted` 替換為 `exactUniqueSorted`，對 `p.BUIDs` 與 `p.Groups` 跳過空字串與 `strings.TrimSpace(v) != v` 之異常項目（不再將 `" bu-beta "` 或 `" grp-beta-core "` 轉為有效授權）；呼叫端 `requestedBUIDs` 保留 `strings.TrimSpace` 正規化，並要求同時滿足 `slices.Contains(permittedBUs, bu)` 與 `p.CanAccessBU(bu)`；`ChunkAllowedByScope` 改為精確比對，不對 `scope.PermittedBUIDs`、`scope.PermittedGroups`、`chunk.BUID`、`chunk.VisibilityGroup` 做 `TrimSpace` 轉換，遇空值或前後空白直接回傳 `false`。
  - `backend/internal/adapters/postgres/knowledge_index.go`：`SearchPermitted` 新增 `filterExactIdentifiers` 過濾 `scope.PermittedBUIDs`、`scope.PermittedGroups` 與 `scope.RequestedBUIDs` 中之空字串或含前後空白項目（若無有效授權項目直接回空 slice），確保 SQL 層僅以精確識別碼查詢。
  - 回歸測試覆蓋（BU 與群組雙向）：
    - `backend/internal/domain/collab/scope_test.go`（`TestNewACLScope_RejectsWhitespacePaddedPrincipals`、`TestValidateQuestionAndChunkAllowedByScope`）：驗證僅具 `[" bu-beta "]` 或 `[" grp-beta-core "]` 被 `NewACLScope` 以 `EMPTY_ACL_SCOPE` 拒絕；混合 `["bu-alpha", " bu-beta "]` 與 `["grp-alpha-core", " grp-beta-core "]` 僅保留 `["bu-alpha"]` 與 `["grp-alpha-core"]` 且拒絕 `requestedBUIDs: ["bu-beta"]`／`[" bu-beta "]`；保留 `requestedBUIDs: [" bu-alpha "]` 對應精確 `"bu-alpha"` 測試；驗證 `ChunkAllowedByScope` 拒絕空白填充之 chunk 與 scope。
    - `backend/internal/adapters/postgres/knowledge_index_test.go`（`TestKnowledgeIndex_PrePromptACLAndLikeEscaping`）：新增 SQL 層對 `PermittedBUIDs: [" bu-beta "]`、`PermittedGroups: [" grp-beta-core "]` 回傳 0 筆，以及混合 scope 僅回傳 `bu-alpha` 節點之測試。
    - `backend/internal/application/collab/service_test.go`（`TestServiceAsk_RejectsWhitespacePaddedPrincipalsBeforeIndexAndLLM`）：驗證帶空白 BU、帶空白 Group、及混合權限要求 `bu-beta` 皆於呼叫 `KnowledgeIndex` 與 `LLMProvider` 前回傳 `CodeForbidden`（`idx.calls == 0`、`provider.calls == 0`），混合查詢全部時送入 index 之 `ACLScope` 僅含精確 `"bu-alpha"`／`"grp-alpha-core"`。
    - `backend/internal/adapters/httpapi/p3_collab_regression_test.go`（`TestP3CollabHTTP_WhitespacePaddedDirectoryGrantsDoNotEscalatePrivileges`）：於真實 PG16 `directory_users` 寫入帶空白 `bu_ids: [" bu-beta "]` 及 `groups: [" grp-beta-core "]` 帳號，經完整 OIDC 登入呼叫 `POST /api/v1/collab/ask` 取得 HTTP 403 `application/problem+json` 且 Spy LLM 收到 **0 次請求**；另驗證混合帳號查詢全部僅回傳 `bu-alpha`、送入 Spy LLM 之 prompt 與最終回答**零出現** `bu-beta`／`grp-beta-core`／`BETA-PADDED-SECRET-777`，且帶 `bu_ids: ["bu-beta"]` 或 `[" bu-beta "]` 回傳 403 並使 Spy LLM 額外請求為 **0 次**。
- **R4 Commit Trailer 驗證**：
  - R4 commit `efcc47b4418d0d88a9507be3b02ad0328ef5cff4`（無改寫歷史）實測輸出：
    ```text
    efcc47b Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p3]
    ```

### R3 修正摘要（對應 `review-p3-r2.md`）
- **B1（移除不受限制的 `HTTPClient` 注入，改以 `Transport` 統一封裝防重導向策略）**：
  - `backend/internal/adapters/llm/openai_compatible.go`：移除 `OpenAIConfig.HTTPClient`，改為選填 `Transport http.RoundTripper`（若為 `nil` 則預設 `http.DefaultTransport`）；`NewOpenAICompatibleProvider` 一律以 `httpclientstd.New(httpclientstd.WithTimeout(timeout), httpclientstd.WithTransport(&noRedirectRoundTripper{allowedScheme: parsedURL.Scheme, allowedHost: parsedURL.Host, base: baseTransport}))` 建構內部 `p.client`（型別維持 `httpclient.Client`），並保留 `Chat` 與 `HealthCheck` 內的 3xx 狀態碼防禦檢查。
  - `backend/internal/adapters/llm/provider_test.go`：保留預設 Transport 307/308 測試（`TestOpenAICompatibleProvider_ForbidsRedirects307And308`）；新增 `TestOpenAICompatibleProvider_InjectedRealTransportForbidsRedirects307And308` 注入真實 `http.DefaultTransport.(*http.Transport).Clone()` 至 `OpenAIConfig.Transport`，驗證對兩台 `httptest.NewServer`（307 與 308 指向 `evilServer`）呼叫 `Chat` 與 `HealthCheck` 均回傳 `redirect forbidden` 錯誤且 `evilServer` 收到 **0 次請求**；將原 `TestOpenAICompatibleProvider_InjectedClientRejects3xx` 更新為 `TestOpenAICompatibleProvider_InjectedTransportRejects3xx`（透過 `roundTripFunc` 注入 `OpenAIConfig.Transport` 驗證同樣條件）。
- **S1（`LLM_PROVIDER=mock` 時忽略不完整的殘留 `LLM_BASE_URL`）**：
  - `backend/internal/adapters/llm/factory.go`（`BuildRegistry`）：永遠註冊 `"mock"`；`activeProvider == "openai_compatible"` 時維持 `baseURL != ""` 與 `model != ""` fail-fast 驗證；`activeProvider == "mock"` 時僅在 `baseURL != "" && defaultModel != ""` 同時具備才額外註冊 `"openai_compatible"`，僅殘留 `LLM_BASE_URL` 而 `LLM_MODEL` 為空時不報錯且正常回傳 `mock`。
  - `backend/internal/adapters/llm/provider_test.go`（`TestFactory_ConfigFromEnvAndBuildRegistry`）：新增測試驗證 `LLM_PROVIDER=mock`、`LLM_BASE_URL=http://127.0.0.1:11434/v1`、`LLM_MODEL=""` 時 `BuildRegistry` 成功回傳 `mock` 且僅註冊 `["mock"]`，以及同時提供 `BaseURL` 與 `Model` 時註冊 `["mock", "openai_compatible"]`。
- **R3 Commit Trailer 驗證**：
  - R3 commit `df67404f62fad990c9890f771d54e83b481e639a`（無改寫歷史）實測輸出：
    ```text
    df67404 Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p3]
    ```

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
  - `git diff --quiet df67404f62fad990c9890f771d54e83b481e639a -- backend/internal/adapters/httpapi/p3_collab_ai_test.go docs/acceptance/stage1-mvp.tests.md` → exit 0；`git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go backend/internal/ports backend/internal/adapters/authz backend/internal/adapters/platform backend/migrations` → exit 0。
  - `gofmt -l backend` 無輸出；`grep -rn "golang-jwt\|internal/adapters" backend/internal/application backend/internal/domain` 無輸出；`git status --porcelain --untracked-files=all` 無輸出。
  - `git log -1 --format='%h Refs=[%(trailers:key=Refs,valueonly,separator=%x2c)] Phase=[%(trailers:key=Phase,valueonly,separator=%x2c)]'` → `efcc47b Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p3]`。
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過）。
  - 針對性 `-race` 回歸測試：`go test -v -race -count=1 ./internal/domain/collab/... ./internal/application/collab/... ./internal/adapters/postgres/...`（全數通過）與 `go test -v -race -count=1 ./internal/adapters/httpapi/... -run TestP3CollabHTTP_WhitespacePaddedDirectoryGrantsDoNotEscalatePrivileges`（通過）。
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S04_1 S1MVP_S04_2 S1MVP_S04_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p3.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p3.md` → exit 3（3/3 案全過，測試指令 exit 0，受測 SHA：`efcc47b4418d0d88a9507be3b02ad0328ef5cff4`，執行目錄：`/Users/eason/playground/project/ai-sdlc-team-platform-p3/.scratch/ac-runs/af49a1ab`）。
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P4–P5 尚未實作，留待後續階段整合完成後執行。
  - 實際外部 Ollama／vLLM 端點實機連線 → 本階段以本機 `httptest` OpenAI `/v1/chat/completions` 相容模擬伺服器驗證。

## 3. 下一步
1. 整合者於 `records` worktree 提交更新後的 `acceptance-run-p3.md` 與 `handoff-p3.md`。
2. 整合者派發唯讀審查者對 `efcc47b4418d0d88a9507be3b02ad0328ef5cff4` 進行 R4 審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `LLM_PROVIDER`（選填，預設 `mock`）：支援 `mock` 或 `openai_compatible`。
- `LLM_BASE_URL`（選用 `openai_compatible` 時必填）：OpenAI 相容推論端點基礎 URL（如本地 Ollama／vLLM `/v1` 端點）。
- `LLM_MODEL`（**條件式必填**：`LLM_PROVIDER=openai_compatible` 時必填，缺漏於初始化即 fail-fast 回報錯誤；`LLM_PROVIDER=mock` 時選填，預設 `mock-collab-v1`）。
- `LLM_API_KEY`（選填）：若設定則以 Bearer Token 傳送至 `openai_compatible` 端點（切勿寫入實際金鑰）。
- `LLM_TIMEOUT_SECONDS`（選填，預設 `30`）：上游 LLM HTTP 請求逾時秒數。
