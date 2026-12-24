R1 實作與自驗完成，待獨立審查

# 交接紀錄：simplify-flexibility-refactor-p3-authz-httpapi

- **一句話結論**：R1 實作與自驗完成，待獨立審查（最新受審 HEAD SHA：`6a68467675f4c191c0f28c72f989d89efc704f8e`），已推送至 `origin/feat/simplify-flexibility-refactor-p3-authz-httpapi`。
- **關鍵事實（最多 5 行）**：
  1. **`adapters/authz` 宣告式規則表**：新增 `action_rules.go`（`DefaultActionRules` 涵蓋全部 9 個 action、`default_decision: deny`、8-Gate SoD、多角色否決、`bu_owner` 目標 BU 覆蓋與 `CustomCheck`），`authorizer.go` 新增 `NewAuthorizerWithRules(matrix, rules)`（保留 `NewAuthorizer(matrix)` 簽章），並新增 `action_rules_test.go` 窮舉 action × role × agent/disabled/multi-role 及規則表替換／擴充測試。
  2. **`httpapi` 巨檔拆分與去重**：`decision_handler.go`（1,306→66 行）、`gate_handler.go`（520→352 行）、`auth_handler.go`（450→318 行）拆為高內聚檔案群（所有非測試 `.go` ≤ 355 行）；`principal.go` 收斂單一 `PrincipalResolver` 與共用授權 helper；`http_codec.go` 改接 `txkit.ParseIfMatchVersion`、`txkit.ParseIdempotencyUUID`、`txkit.CanonicalJSON`；`idempotency_http.go` 直接以 `txkit.IdempotentActionResult`/`IdempotentReplayResult` 提供 `serveIdempotentWrite`，消除 `decision_handler` 與 `gate_handler` 兩份 `handleWriteWithIdempotency`；`decision_commands.go` 的 `authorizeLowRiskTransition` 改查 M2 `domain/decision.TransitionRule`。
  3. **`adapters/mcp` 去重與移除薄轉發**：`mcp/handler.go` 改複用 `httpapi.WriteProblem` 與 `httpapi.ExtractBearerToken`，消除重複 `problemBaseURI` 與 `writeProblem`；`mcp/server.go` 移除 `platform.NewMCPServer`，改直接呼叫 `mcpSDK.NewServer`。
  4. **先驗權再查冪等與安全不變量**：新增 `security_invariants_test.go`，以 `spyIdempotencyStore` 驗證未授權與權限撤銷重送請求絕不呼叫 `IdempotencyStore.LockScope`/`Get`/`Save`（0 次），並驗證 409 `current_version`、嚴格 JSON（大小寫重複鍵／尾隨 token／未知欄位）與多角色否決（`platform_admin+seller`、`auditor+seller`）。
  5. **全量驗收通過（綁定 SHA `6a68467675f4c191c0f28c72f989d89efc704f8e`）**：`verify-phase.sh`（含 Postgres 16 與 `e2e` Docker 測試）、所有靜態門檻檢查及完整 `run-acceptance-tests.sh`（不帶 `SKIP_PLAYWRIGHT=1`）全綠；Go 155 測試（18 個 `S1MVP_*`）+ Playwright 8 測試（1 個 `S1MVP_*`）共 163 測試 0 failures / 0 errors / 0 skipped；JUnit 保存於 `.scratch/m3-junit/`，摘要記錄於 `.scratch/m3-r1-verify.log`，`git status --porcelain` 完全乾淨。

- **目前狀態**：R1 實作與自驗完成，待獨立審查（分支：`feat/simplify-flexibility-refactor-p3-authz-httpapi`，HEAD：`6a68467675f4c191c0f28c72f989d89efc704f8e`）
- **基準起點**：`simplify-flexibility-refactor-base-v3`（`391eb58a318d1a0dfd2f82be0b564d863b5929a5`）
- **相關連結**：規劃書 `simplify-flexibility-refactor-plan-v1` ｜ 切片規格 `/Users/eason/.gemini/antigravity-cli/brain/a20b368f-6a5c-468c-8f97-aa615a2cb659/scratch/teamwork-run/slice-m3.md` ｜ R1 驗證摘要 `/Users/eason/playground/project/ai-sdlc-team-platform-p3/.scratch/m3-r1-verify.log`

## 1. 本輪完成項目與拆檔結構
- **`backend/internal/adapters/authz/`**：
  - `action_rules.go`（255 行）、`authorizer.go`（150 行）、`action_rules_test.go`（新增窮舉與替換／擴充測試）
- **`backend/internal/adapters/httpapi/`**：
  - `principal.go`（216 行）、`http_codec.go`（150 行）、`idempotency_http.go`（107 行）、`problem.go`（174 行）
  - `decision_handler.go`（66 行）、`decision_commands.go`（355 行）、`decision_queries.go`（150 行）、`decision_dto.go`（233 行）
  - `gate_handler.go`（352 行）、`gate_dto.go`（157 行）
  - `auth_handler.go`（318 行）、`auth_middleware.go`（69 行）、`pkce_cookie.go`（76 行）
  - `agent_handler.go`（273 行）、`collab_handler.go`（172 行）
  - `security_invariants_test.go`（新增安全不變量與 `spyIdempotencyStore` 測試）
- **`backend/internal/adapters/mcp/`**：
  - `handler.go`（82 行，複用 `httpapi.WriteProblem` 與 `httpapi.ExtractBearerToken`）
  - `server.go`（199 行，改直接用 `mcpSDK.NewServer`）

## 2. 已驗證／未驗證
- **本輪 R1 已驗證**（綁定最新受測 SHA：`6a68467675f4c191c0f28c72f989d89efc704f8e`，`git status --porcelain` 為空）：
  1. `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet`、`go test -race -count=1 ./...` 含 Postgres 16 與 `internal/e2e` Docker Compose 測試）
  2. `(cd backend && go test -race -count=1 ./internal/adapters/authz/... ./internal/adapters/httpapi/... ./internal/adapters/mcp/...)` → exit 0
  3. `(cd backend && go test -race -count=1 -run 'TestP4_B1_MCPWriteIdempotencyReplayDeniedAfterGroupRevocation|TestDecisionAuthz_LowRiskKeepRequiresFromStateAndEnforcesReplayRole|TestDecisionHTTP_RejectsAmbiguousCaseKeysAndAlignsFingerprint|TestSecurityInvariants' ./internal/adapters/httpapi/...)` → exit 0
  4. `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/application/... | grep -q '/internal/adapters')` → exit 0
  5. `find backend/internal/adapters/httpapi backend/internal/adapters/authz backend/internal/adapters/mcp -name '*.go' ! -name '*_test.go' | xargs wc -l | awk '$2!="total" && $1>700 {print; bad=1} END{exit bad}'` → exit 0（最大 355 行）
  6. `test "$(grep -rn 'func handleWriteWithIdempotency\|func wrapConflictError\|func canonicalJSON\|func parseIfMatchVersion' backend/internal/adapters/httpapi backend/internal/adapters/mcp --include='*.go' | grep -v _test.go | wc -l | tr -d ' ')" = "0"` → exit 0
  7. `! grep -rnE 'platform\.New(Logger|TxManager|HTTPClient|HTTPServer|HealthRegistry|UUID|MCPServer)\b' backend/internal/adapters/authz backend/internal/adapters/httpapi backend/internal/adapters/mcp --include='*.go' --exclude='*_test.go'` → exit 0
  8. `frontend/` 執行 `npm ci && npm run build` 與完整 `scripts/run-acceptance-tests.sh`（不帶 `SKIP_PLAYWRIGHT=1`）→ exit 0；JUnit 解析結果：`go-junit.xml` tests=155 / failures=0 / errors=0 / skipped=0 / s1mvp_count=18；`playwright-junit.xml` tests=8 / failures=0 / errors=0 / skipped=0 / s1mvp_count=1（合計 163 測試、19 案全綠）；原始 JUnit 保存於 `.scratch/m3-junit/`，摘要寫入 `.scratch/m3-r1-verify.log`。
  9. `git status --porcelain` → 空輸出（工作區乾淨）。
- **本輪未跑項目（留待整合／最終驗收階段）**：
  - `ac_trace.py --verify-chain`／`--run --regression`（由整合者依流程執行）。

## 3. 下一步
1. 整合者啟動獨立唯讀審查與安全審查 `feat/simplify-flexibility-refactor-p3-authz-httpapi`（`6a68467675f4c191c0f28c72f989d89efc704f8e`）。
2. 審查通過後依流程進行整合驗證。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 測試 PostgreSQL 16：`127.0.0.1:54329`（`TEST_DATABASE_URL` 預設值）。
- 執行指令需帶入 `PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`。
