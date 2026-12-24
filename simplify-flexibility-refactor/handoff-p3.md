R2 修正與自驗完成，待獨立復審

# 交接紀錄：simplify-flexibility-refactor-p3-authz-httpapi

- **一句話結論**：R2 已修正審查阻塞項 B1 與建議項 S1 並完成全量自驗（最新受審 HEAD SHA：`7a6e810d00bc5a8707a551e0c634547fe5d658ee`），已推送至 `origin/feat/simplify-flexibility-refactor-p3-authz-httpapi`。
- **關鍵事實（最多 5 行）**：
  1. **[R2 修正 B1] `PlatformAdminAllowedGates` 不再早退跳過後續檢查**：`backend/internal/adapters/authz/action_rules.go` 改以 `platformAdminGateAllowed := false` 旗標紀錄 `platform_admin` 命中 `PlatformAdminAllowedGates`（不符合或解析失敗仍回 `auth.ErrForbidden`），僅在 `!platformAdminGateAllowed` 時執行 `UseGateMatrix` 與 `AllowedRoles`，確保 `AgentForbiddenGates`、`evaluateTargetBUCoverage` 與 `rule.CustomCheck` 一律執行；`backend/internal/adapters/authz/action_rules_test.go` 新增 `TestActionRules_PlatformAdminAllowedGatesStillRunsCustomCheck` 驗證 `gate:read` 掛載 `CustomCheck` 時 `role_grant` 依 `CustomCheck` 回傳受阻或放行、非 `role_grant`（`gate1`）仍遭拒絕。
  2. **[R2 修正 S1] 補齊 `Save` 零呼叫斷言**：`backend/internal/adapters/httpapi/security_invariants_test.go` 於 `TestSecurityInvariants_IdempotencyReplayDeniedAfterPermissionRevocation` 同時比較 `lockBefore, getBefore, saveBefore` 與 `lockAfter, getAfter, saveAfter`，確認 `LockScope`、`Get`、`Save` 皆未增加。
  3. **變動邊界嚴格維持**：`git diff --name-only 391eb58a318d1a0dfd2f82be0b564d863b5929a5` 僅涵蓋 `authz/**`、`httpapi/**`、`mcp/**`，未修改任何既有測試檔或目標外目錄。
  4. **全量驗收通過（綁定 SHA `7a6e810d00bc5a8707a551e0c634547fe5d658ee`）**：`gofmt`、`verify-phase.sh`（含 Postgres 16 與 `e2e` Docker Compose 測試）、targeted `-race` 回歸測試及完整 `run-acceptance-tests.sh`（不帶 `SKIP_PLAYWRIGHT=1`）全綠；Go 156 測試（18 個 `S1MVP_*`）+ Playwright 8 測試（1 個 `S1MVP_*`）共 164 測試 0 failures / 0 errors / 0 skipped；JUnit 保存於 `.scratch/m3-junit/`，摘要寫入 `.scratch/m3-r2-verify.log`。
  5. **工作區狀態乾淨**：`git status --porcelain` 為空。

- **目前狀態**：R2 修正與自驗完成，待獨立復審（分支：`feat/simplify-flexibility-refactor-p3-authz-httpapi`，HEAD：`7a6e810d00bc5a8707a551e0c634547fe5d658ee`）
- **基準起點**：`simplify-flexibility-refactor-base-v3`（`391eb58a318d1a0dfd2f82be0b564d863b5929a5`）
- **相關連結**：規劃書 `simplify-flexibility-refactor-plan-v1` ｜ 切片規格 `/Users/eason/.gemini/antigravity-cli/brain/a20b368f-6a5c-468c-8f97-aa615a2cb659/scratch/teamwork-run/slice-m3.md` ｜ R2 驗證摘要 `/Users/eason/playground/project/ai-sdlc-team-platform-p3/.scratch/m3-r2-verify.log`

## 1. 本輪（R2）修正與既定拆檔結構
- **R2 修正檔案**：
  - `backend/internal/adapters/authz/action_rules.go`（B1：改設 `platformAdminGateAllowed` 旗標，保留 `platform_admin` 讀取 `role_grant` 原有語意並續跑 `AgentForbiddenGates`、`evaluateTargetBUCoverage` 與 `CustomCheck`）
  - `backend/internal/adapters/authz/action_rules_test.go`（B1 回歸測試：`TestActionRules_PlatformAdminAllowedGatesStillRunsCustomCheck`）
  - `backend/internal/adapters/httpapi/security_invariants_test.go`（S1：`TestSecurityInvariants_IdempotencyReplayDeniedAfterPermissionRevocation` 補齊 `saveBefore`/`saveAfter` 斷言）
- **R1 既有結構（未更動）**：
  - `backend/internal/adapters/authz/`：`authorizer.go`
  - `backend/internal/adapters/httpapi/`：`principal.go`、`http_codec.go`、`idempotency_http.go`、`problem.go`、`decision_handler.go`、`decision_commands.go`、`decision_queries.go`、`decision_dto.go`、`gate_handler.go`、`gate_dto.go`、`auth_handler.go`、`auth_middleware.go`、`pkce_cookie.go`、`agent_handler.go`、`collab_handler.go`
  - `backend/internal/adapters/mcp/`：`handler.go`、`server.go`

## 2. 已驗證／未驗證
- **本輪 R2 已驗證**（綁定最新受測 SHA：`7a6e810d00bc5a8707a551e0c634547fe5d658ee`，`git status --porcelain` 為空）：
  1. `gofmt -l backend/internal/adapters/authz backend/internal/adapters/httpapi` → exit 0（空輸出）
  2. `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet`、`go test -race -count=1 ./...` 含 Postgres 16 與 `internal/e2e` Docker Compose 測試）
  3. `(cd backend && go test -race -count=1 ./internal/adapters/authz/... ./internal/adapters/httpapi/... ./internal/adapters/mcp/...)` → exit 0
  4. `(cd backend && go test -race -count=1 -run 'TestP4_B1_MCPWriteIdempotencyReplayDeniedAfterGroupRevocation|TestSecurityInvariants_|TestActionRules' ./internal/adapters/authz/... ./internal/adapters/httpapi/...)` → exit 0
  5. `scripts/run-acceptance-tests.sh "$PWD/.scratch/m3-junit"`（不帶 `SKIP_PLAYWRIGHT=1`）→ exit 0；JUnit 解析結果：`.scratch/m3-junit/go-junit.xml` tests=156 / failures=0 / errors=0 / skipped=0 / s1mvp_count=18；`.scratch/m3-junit/playwright-junit.xml` tests=8 / failures=0 / errors=0 / skipped=0 / s1mvp_count=1（合計 164 測試、19 案全綠）；原始 JUnit 保存於 `.scratch/m3-junit/`，摘要寫入 `.scratch/m3-r2-verify.log`。
  6. `git diff --name-only 391eb58a318d1a0dfd2f82be0b564d863b5929a5` → exit 0（僅 `authz/**`、`httpapi/**`、`mcp/**`，未改既有測試檔）
  7. `git status --porcelain` → 空輸出（工作區乾淨）。
- **本輪未跑項目（留待整合／最終驗收階段）**：
  - `ac_trace.py --verify-chain`／`--run --regression`（由整合者依流程執行）。

## 3. 下一步
1. 整合者啟動獨立唯讀復審 `feat/simplify-flexibility-refactor-p3-authz-httpapi`（`7a6e810d00bc5a8707a551e0c634547fe5d658ee`）。
2. 復審通過後依流程進行整合驗證。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 測試 PostgreSQL 16：`127.0.0.1:54329`（`TEST_DATABASE_URL` 預設值）。
- 執行指令需帶入 `PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`。
