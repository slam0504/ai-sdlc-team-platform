# 交接紀錄：stage1-mvp-p2-auth-gate

- **一句話結論**：已完成 `review-p2-r10.md` 唯一阻塞項目（R10-B1：限制 Agent PAT 僅能修訂 `Proposed` 狀態之決策節點，於 `handleReviseNode` 冪等查存前與 `ReviseNodeTx` 交易內雙層攔截並回傳 HTTP 403）；`bash scripts/verify-phase.sh` exit 0（含 `gofmt`、`go vet`、`-race` 全數通過）、`ac_trace.py --run --cases` exit 3（7/7 P2 案例通過，JUnit 共 8 個 testsuite、69 筆測試、0 失敗／錯誤／跳過），已推送至 `origin/feat/stage1-mvp-p2-auth-gate`（HEAD：`9ca236bed0dd58217669e5e7bb570425fd132d73`，紅燈 SHA：`a9be35389fdab0da04990b5ed9e8b495110127b0`）。
- **關鍵事實（最多 5 行）**：
  1. R10-B1（`application/decision/service.go`）：於 `ReviseNodeTx` 的 `mutateNodeTx` 回呼內取得目前 `node` 後立即檢查 `cmd.Actor.Role == identity.RoleAgent && node.LifecycleState() != domain.StateProposed`，回傳 `errorsx.New(errorsx.CodeForbidden, "agent can only revise Proposed decision nodes")`（HTTP 403）並觸發交易回滾（不寫事件、不更新投影、不觸發下游 Stale 傳播）。
  2. R10-B1（`adapters/httpapi/decision_handler.go`）：於 `handleReviseNode` 的 `prepare` 階段（進入 `ExecuteIdempotent` 之前），若 `principal.IsAgent || actor.Role == identity.RoleAgent` 則先呼叫 `h.svc.GetNode` 讀取目前節點狀態，若節點存在且 `current.LifecycleState != decision.StateProposed` 立即回傳 HTTP `403 Forbidden`（確保節點轉為 `Active` 後即使以舊 `Idempotency-Key` 重送也不回放快取）。
  3. R10-B1 測試補強（`application/decision/service_stale_test.go`、`adapters/httpapi/p2_auth_gate_regression_test.go`）：新增單元測試 `TestReviseNodeTx_RejectsAgentRevisingNonProposedNode` 與 HTTP+PG16 整合測試 `TestP2_R10B1_AgentPATCanOnlyReviseProposedNodes`，實測 `usr-alpha-builder` 核發之有效 PAT 可修訂 `Proposed`（200），節點轉為 `Active`（含最新 `If-Match` 與重送步驟 2 舊 `Idempotency-Key`）及轉為 `Stale` 後皆回傳 403 `application/problem+json` 且節點內容、版本、`events` 筆數與下游 `Active` 節點皆無異動，人類 `usr-alpha-builder` JWT 修訂 `Active` 節點仍回 200 並觸發下游 `Stale` 傳播。
  4. R9-B1 與既有閘門：`audit:read` 隔離、`ForbiddenAgentActions` 與管理員資料隔離測試全數保留並通過。
  5. 下一步：整合者提交 `records` worktree（`acceptance-run-p2.md`、`handoff-p2.md`）並派發第 11 輪唯讀審查者審查 `9ca236bed0dd58217669e5e7bb570425fd132d73`。

- **目前狀態**：待第 11 輪審查（分支：`feat/stage1-mvp-p2-auth-gate`，最新 SHA：`9ca236bed0dd58217669e5e7bb570425fd132d73`）
- **基準起點**：`stage1-mvp-base-v3`（`0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc`），並已同步整合分支契約更新 `c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556`
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 紅燈證據 `red-p2.md` ｜ 第 1 輪審查 `review-p2-r1.md` ｜ 第 2 輪審查 `review-p2-r2.md` ｜ 第 3 輪審查 `review-p2-r3.md` ｜ 第 4 輪審查 `review-p2-r4.md` ｜ 第 5 輪審查 `review-p2-r5.md` ｜ 第 6 輪審查 `review-p2-r6.md` ｜ 第 7 輪審查 `review-p2-r7.md` ｜ 第 8 輪審查 `review-p2-r8.md` ｜ 第 9 輪審查 `review-p2-r9.md` ｜ 第 10 輪審查 `review-p2-r10.md` ｜ 驗收報告 `acceptance-run-p2.md`

## 1. 第 11 輪修正摘要（R10-B1）
- **R10-B1（`backend/internal/application/decision/service.go`、`backend/internal/adapters/httpapi/decision_handler.go`、`backend/internal/application/decision/service_stale_test.go`、`backend/internal/adapters/httpapi/p2_auth_gate_regression_test.go`）**：
  - `ReviseNodeTx` 於 `mutateNodeTx` 回呼內取得 `node` 後立即檢查 `cmd.Actor.Role == identity.RoleAgent && node.LifecycleState() != domain.StateProposed`，回傳 `errorsx.CodeForbidden`（HTTP 403）並回滾整個交易。
  - `handleReviseNode` 於 `prepare` 階段（進入 `ExecuteIdempotent` 之前）檢查 Agent 目標節點是否仍為 `Proposed`，非 `Proposed` 即回傳 HTTP 403（防止以舊 `Idempotency-Key` 重放快取）。
  - 新增 `TestReviseNodeTx_RejectsAgentRevisingNonProposedNode` 與 `TestP2_R10B1_AgentPATCanOnlyReviseProposedNodes`。

## 2. 已驗證／未驗證
- **已驗證**：
  - `git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go backend/internal/ports` → exit 0。
  - `gofmt -l backend` 無輸出；`grep -rn "golang-jwt\|internal/adapters" backend/internal/application backend/internal/domain` 無輸出；`git status --porcelain --untracked-files=all` 無輸出。
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過，受測 SHA：`9ca236bed0dd58217669e5e7bb570425fd132d73`）。
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S01_1 S1MVP_S01_2 S1MVP_S01_3 S1MVP_S01_4 S1MVP_S03_1 S1MVP_S03_2 S1MVP_S03_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p2.md` → exit 3（7 案全過，測試指令 exit 0，JUnit 8 個 testsuite 共 69 筆 0 失敗／錯誤／跳過，受測 SHA：`9ca236bed0dd58217669e5e7bb570425fd132d73`，執行目錄 `.scratch/ac-runs/c31820a1`）。
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P3–P5 尚未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交 `acceptance-run-p2.md` 與 `handoff-p2.md`。
2. 整合者依草案 4.4 派發第 11 輪唯讀審查者對 `9ca236bed0dd58217669e5e7bb570425fd132d73` 進行審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：本機測試 PostgreSQL 16 連線字串，預設由 `backend/internal/testutil/pgtest.go` 連線 `127.0.0.1:54329` 並為每個測試自動建立與清理獨立 schema。
- `MOCK_EMAIL_ALIASES`（選填）：`alias=canonical` 逗號分隔映射，供 `adapters/directory.ParseEmailAliases` 與 `postgres.WithEmailAliases` 映射真實測試信箱至假目錄帳號。
- `DEV_MOCK_LOGIN` / `APP_ENV`：`POST /api/v1/auth/dev-login` 僅在 `DEV_MOCK_LOGIN=true` 且 `APP_ENV != production` 時啟用。
