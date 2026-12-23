# 交接紀錄：stage1-mvp-p2-auth-gate

- **一句話結論**：已完成 `review-p2-r7.md` 阻塞項目（R7-B1）與建議項目（R7-S1）修正；`bash scripts/verify-phase.sh` exit 0（含 `gofmt`、`go vet`、`-race` 全數通過）、`ac_trace.py --run --cases` exit 3（7/7 P2 案例通過，JUnit 共 8 個 testsuite、62 筆測試、0 失敗／錯誤／跳過），已推送至 `origin/feat/stage1-mvp-p2-auth-gate`（HEAD：`fba9d577ccc58970323e306623b33f26682229df`，紅燈 SHA：`a9be35389fdab0da04990b5ed9e8b495110127b0`）。
- **關鍵事實（最多 5 行）**：
  1. R7-B1（`adapters/httpapi/auth_handler.go`、`adapters/httpapi/gate_handler.go`）：於 `AuthMiddleware` 驗證取得 `principal` 後，針對所有狀態變更 HTTP 方法（`POST`/`PUT`/`PATCH`/`DELETE`，僅排除唯讀查詢白名單 `path.Clean(r.URL.Path) == "/api/v1/collab/ask"`）且 `principal.HasRole(identity.RoleAuditor) || principal.OwnerHasRole(identity.RoleAuditor)` 一律於中介層攔截回傳 RFC 9457 `403 Forbidden`（`auditor role is strictly read-only`），不進入下游 handler；`GET /api/v1/me`、`GET /api/v1/me/tokens` 與所有 `GET` 端點維持放行；`gate_handler.go` `handleDecideGate` 同步補齊 `OwnerHasRole(identity.RoleAuditor)` 檢查。
  2. R7-B1（`application/authsvc/service.go`、`application/gate/service.go`）：雙層防禦於應用層 `authsvc.IssueAgentToken`、`authsvc.RevokeAgentToken`、`authsvc.DisableUser` 及 `gate.OpenGateTx`、`gate.DecideGateTx` 全面強制拒絕 `HasRole(identity.RoleAuditor) || OwnerHasRole(identity.RoleAuditor)`（並於 `OpenGateTx` 額外檢查 `Actor.Role == RoleAuditor`），回傳 `errorsx.CodeForbidden`。
  3. R7-B1（`adapters/httpapi/p2_auth_gate_regression_test.go`、`application/gate/service_test.go`）：新增 `TestP2_R7B1_AuditorCannotIssueOrRevokePersonalTokens` 與 `TestOpenGateTxAndDecideGateTx_RejectAuditorPrincipal`，驗證純 `auditor`（`usr-audit-viewer`）與多角色 `[auditor, builder]` 呼叫 `POST /api/v1/me/tokens` 及 `DELETE /api/v1/me/tokens/{token_id}` 皆回 403 `application/problem+json`、PostgreSQL `agent_tokens` 筆數不變且原 `revoked_at` 維持 `NULL`、`GET /api/v1/me` 與 `GET /api/v1/me/tokens` 維持 200、直接呼叫 `authsvc.IssueAgentToken`/`RevokeAgentToken` 及 `gate.OpenGateTx`/`DecideGateTx` 皆回 `CodeForbidden`，以及 `AuthMiddleware` 在下游前攔截寫入並放行 `/api/v1/collab/ask`。
  4. R7-S1（`application/gate/service.go`、`application/gate/service_test.go`）：於 `CheckRoleGrantOpenScope` 最前方強制檢核 `strings.TrimSpace(principal.UserID) == ""`，立即回傳 `errorsx.New(errorsx.CodeForbidden, "authenticated principal is required for role_grant")`（`default_decision: deny`），並新增單元測試 `TestOpenGateTx_RoleGrantRejectsEmptyPrincipalUserID` 直接呼叫 `OpenGateTx` 驗證 `CodeForbidden` 拒絕與零寫入。
  5. 下一步：整合者提交 `records` worktree（`acceptance-run-p2.md`、`handoff-p2.md`）並派發第 8 輪唯讀審查者審查 `fba9d577ccc58970323e306623b33f26682229df`。

- **目前狀態**：待第 8 輪審查（分支：`feat/stage1-mvp-p2-auth-gate`，最新 SHA：`fba9d577ccc58970323e306623b33f26682229df`）
- **基準起點**：`stage1-mvp-base-v3`（`0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc`），並已同步整合分支契約更新 `c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556`
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 紅燈證據 `red-p2.md` ｜ 第 1 輪審查 `review-p2-r1.md` ｜ 第 2 輪審查 `review-p2-r2.md` ｜ 第 3 輪審查 `review-p2-r3.md` ｜ 第 4 輪審查 `review-p2-r4.md` ｜ 第 5 輪審查 `review-p2-r5.md` ｜ 第 6 輪審查 `review-p2-r6.md` ｜ 第 7 輪審查 `review-p2-r7.md` ｜ 驗收報告 `acceptance-run-p2.md`

## 1. 第 8 輪修正摘要（R7-B1、R7-S1）
- **R7-B1（`backend/internal/adapters/httpapi/auth_handler.go`、`gate_handler.go`、`application/authsvc/service.go`、`application/gate/service.go`、`adapters/httpapi/p2_auth_gate_regression_test.go`、`application/gate/service_test.go`）**：
  - `AuthMiddleware` 於驗證取得 `principal` 後檢查 `isStateChangingMethod(r.Method)`（`POST`/`PUT`/`PATCH`/`DELETE`）且 `(principal.HasRole(identity.RoleAuditor) || principal.OwnerHasRole(identity.RoleAuditor))` 且非唯讀白名單路徑（`path.Clean(r.URL.Path) == "/api/v1/collab/ask"`）時立即以 `WriteProblem` 回傳 HTTP 403 `auditor role is strictly read-only`。
  - 應用層 `authsvc.IssueAgentToken`、`authsvc.RevokeAgentToken`、`authsvc.DisableUser` 及 `gate.OpenGateTx`、`gate.DecideGateTx` 均加上 `HasRole(identity.RoleAuditor) || OwnerHasRole(identity.RoleAuditor)` 拒絕回 `errorsx.CodeForbidden`。
  - 新增 HTTP + PostgreSQL + 應用層整合測試 `TestP2_R7B1_AuditorCannotIssueOrRevokePersonalTokens` 及應用層單元測試 `TestOpenGateTxAndDecideGateTx_RejectAuditorPrincipal`。
- **R7-S1（`backend/internal/application/gate/service.go`、`application/gate/service_test.go`）**：
  - `CheckRoleGrantOpenScope` 新增 `strings.TrimSpace(principal.UserID) == ""` 檢查，直接回傳 `errorsx.New(errorsx.CodeForbidden, "authenticated principal is required for role_grant")`。
  - 新增 `TestOpenGateTx_RoleGrantRejectsEmptyPrincipalUserID` 直接呼叫 `OpenGateTx` 驗證零寫入且回傳 `CodeForbidden`。

## 2. 已驗證／未驗證
- **已驗證**：
  - `git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go backend/internal/ports` → exit 0。
  - `gofmt -l backend` 無輸出；`grep -rn "golang-jwt\|internal/adapters" backend/internal/application backend/internal/domain` 無輸出；`git status --porcelain --untracked-files=all` 無輸出。
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過，受測 SHA：`fba9d577ccc58970323e306623b33f26682229df`）。
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S01_1 S1MVP_S01_2 S1MVP_S01_3 S1MVP_S01_4 S1MVP_S03_1 S1MVP_S03_2 S1MVP_S03_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p2.md` → exit 3（7 案全過，測試指令 exit 0，JUnit 8 個 testsuite 共 62 筆 0 失敗／錯誤／跳過，受測 SHA：`fba9d577ccc58970323e306623b33f26682229df`，執行目錄 `.scratch/ac-runs/9634ea31`）。
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P3–P5 尚未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交 `acceptance-run-p2.md` 與 `handoff-p2.md`。
2. 整合者依草案 4.4 派發第 8 輪唯讀審查者對 `fba9d577ccc58970323e306623b33f26682229df` 進行審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：本機測試 PostgreSQL 16 連線字串，預設由 `backend/internal/testutil/pgtest.go` 連線 `127.0.0.1:54329` 並為每個測試自動建立與清理獨立 schema。
- `MOCK_EMAIL_ALIASES`（選填）：`alias=canonical` 逗號分隔映射，供 `adapters/directory.ParseEmailAliases` 與 `postgres.WithEmailAliases` 映射真實測試信箱至假目錄帳號。
- `DEV_MOCK_LOGIN` / `APP_ENV`：`POST /api/v1/auth/dev-login` 僅在 `DEV_MOCK_LOGIN=true` 且 `APP_ENV != production` 時啟用。
