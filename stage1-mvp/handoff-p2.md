# 交接紀錄：stage1-mvp-p2-auth-gate

- **一句話結論**：已完成 `review-p2-r9.md` 唯一阻塞項目（R9-B1：禁止 Agent PAT 讀取原始稽核事件並分離 `audit:read` 授權）及 Agent 禁止開立 `role_grant`／`data_erasure` Gate（`ForbiddenAgentActions`）；`bash scripts/verify-phase.sh` exit 0（含 `gofmt`、`go vet`、`-race` 全數通過）、`ac_trace.py --run --cases` exit 3（7/7 P2 案例通過，JUnit 共 8 個 testsuite、67 筆測試、0 失敗／錯誤／跳過），已推送至 `origin/feat/stage1-mvp-p2-auth-gate`（HEAD：`987da9f8fe532c4a797e8c6ed0817f2ec5ac9a98`，紅燈 SHA：`a9be35389fdab0da04990b5ed9e8b495110127b0`）。
- **關鍵事實（最多 5 行）**：
  1. R9-B1（`adapters/authz/authorizer.go`）：將 `audit:read` 自 `decision:read` 分離為獨立分支，凡 `isAgent`（`claims["is_agent"] == true` 或角色含 `agent`）或含 `RolePlatformAdmin` 一律回傳 `auth.ErrForbidden`，僅放行人類業務角色（`seller`、`builder`、`operations`、`bu_owner`）與 `auditor`；`decision:read` 維持允許具合法業務擁有者角色之 Agent；並於 `gate:open` 禁止 Agent 開立 `role_grant` 與 `data_erasure` Gate（`ForbiddenAgentActions`）。
  2. R9-B1（`adapters/httpapi/decision_handler.go`）：新增 `canReadRawAuditEvents(p)`，若 `p.IsAgent` 直接回傳 `false`，其餘委由 `canReadBusinessPlaintext(p)`；`handleListAuditEvents` 改呼叫 `canReadRawAuditEvents(p)`，無論帶 `?bu_id=bu-alpha` 或省略 `bu_id` 皆立即回傳 403 `application/problem+json`。
  3. R9-B1／`ForbiddenAgentActions`（`adapters/httpapi/gate_handler.go`、`application/gate/service.go`）：`handleOpenGate` 解碼後以 `gate_id` 呼叫 `authorizeAction(..., "gate:open", ...)` 並明確拒絕 `principal.IsAgent` 開立 `role_grant`／`data_erasure`（403）；`CheckRoleGrantOpenScope` 與 `OpenGateTx` 同步拒絕 `IsAgent` 開立 `role_grant`（與 `data_erasure`）。
  4. 測試補強（`adapters/authz/authorizer_test.go`、`application/gate/service_test.go`、`adapters/httpapi/p2_auth_gate_regression_test.go`）：新增 `TestAuthorizer_AgentAuditReadIsolationAndForbiddenGateOpen`、`TestOpenGateTx_RejectsAgentForRoleGrantAndDataErasure` 與 HTTP+PG16 整合測試 `TestP2_R9B1_AgentPATCannotReadRawAuditEvents`，實測 `usr-alpha-builder` 與 `usr-eason-seller` 核發之有效 PAT 呼叫 `GET /api/v1/audit/events?bu_id=bu-alpha` 及 `GET /api/v1/audit/events` 皆回 403 `application/problem+json` 且不洩漏 `"SECRET-AUDIT-PAYLOAD-2026"`、開立 `role_grant`／`data_erasure` Gate 回 403，而人類 `usr-alpha-builder` 與 `usr-audit-viewer` 讀稽核仍為 200 且 builder PAT 讀 `/decision-nodes` 仍為 200。
  5. 下一步：整合者提交 `records` worktree（`acceptance-run-p2.md`、`handoff-p2.md`）並派發第 10 輪唯讀審查者審查 `987da9f8fe532c4a797e8c6ed0817f2ec5ac9a98`。

- **目前狀態**：待第 10 輪審查（分支：`feat/stage1-mvp-p2-auth-gate`，最新 SHA：`987da9f8fe532c4a797e8c6ed0817f2ec5ac9a98`）
- **基準起點**：`stage1-mvp-base-v3`（`0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc`），並已同步整合分支契約更新 `c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556`
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 紅燈證據 `red-p2.md` ｜ 第 1 輪審查 `review-p2-r1.md` ｜ 第 2 輪審查 `review-p2-r2.md` ｜ 第 3 輪審查 `review-p2-r3.md` ｜ 第 4 輪審查 `review-p2-r4.md` ｜ 第 5 輪審查 `review-p2-r5.md` ｜ 第 6 輪審查 `review-p2-r6.md` ｜ 第 7 輪審查 `review-p2-r7.md` ｜ 第 8 輪審查 `review-p2-r8.md` ｜ 第 9 輪審查 `review-p2-r9.md` ｜ 驗收報告 `acceptance-run-p2.md`

## 1. 第 10 輪修正摘要（R9-B1 與 ForbiddenAgentActions）
- **R9-B1（`backend/internal/adapters/authz/authorizer.go`、`adapters/httpapi/decision_handler.go`、`adapters/httpapi/gate_handler.go`、`application/gate/service.go`、`adapters/authz/authorizer_test.go`、`application/gate/service_test.go`、`adapters/httpapi/p2_auth_gate_regression_test.go`）**：
  - `Authorizer.Allow` 將 `audit:read` 自 `decision:read` 分離：`audit:read` 拒絕任何 `isAgent`（`claims["is_agent"] == true` 或角色含 `agent`）與 `RolePlatformAdmin`，僅放行人類業務角色與 `auditor`；`decision:read` 維持允許具合法業務擁有者角色之 Agent；`gate:open` 禁止 Agent 開立 `role_grant` 與 `data_erasure`。
  - `DecisionHandler` 新增 `canReadRawAuditEvents` 明確拒絕 `p.IsAgent`，並於 `handleListAuditEvents` 強制套用（涵蓋有／無 `bu_id` 查詢）。
  - `GateHandler.handleOpenGate`、`appgate.CheckRoleGrantOpenScope` 與 `appgate.Service.OpenGateTx` 同步拒絕 Agent 開立 `role_grant`（與 `data_erasure`）。
  - 新增 `TestAuthorizer_AgentAuditReadIsolationAndForbiddenGateOpen`、`TestOpenGateTx_RejectsAgentForRoleGrantAndDataErasure` 與 `TestP2_R9B1_AgentPATCannotReadRawAuditEvents`。

## 2. 已驗證／未驗證
- **已驗證**：
  - `git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go backend/internal/ports` → exit 0。
  - `gofmt -l backend` 無輸出；`grep -rn "golang-jwt\|internal/adapters" backend/internal/application backend/internal/domain` 無輸出；`git status --porcelain --untracked-files=all` 無輸出。
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過，受測 SHA：`987da9f8fe532c4a797e8c6ed0817f2ec5ac9a98`）。
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S01_1 S1MVP_S01_2 S1MVP_S01_3 S1MVP_S01_4 S1MVP_S03_1 S1MVP_S03_2 S1MVP_S03_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p2.md` → exit 3（7 案全過，測試指令 exit 0，JUnit 8 個 testsuite 共 67 筆 0 失敗／錯誤／跳過，受測 SHA：`987da9f8fe532c4a797e8c6ed0817f2ec5ac9a98`，執行目錄 `.scratch/ac-runs/5c31f661`）。
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P3–P5 尚未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交 `acceptance-run-p2.md` 與 `handoff-p2.md`。
2. 整合者依草案 4.4 派發第 10 輪唯讀審查者對 `987da9f8fe532c4a797e8c6ed0817f2ec5ac9a98` 進行審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：本機測試 PostgreSQL 16 連線字串，預設由 `backend/internal/testutil/pgtest.go` 連線 `127.0.0.1:54329` 並為每個測試自動建立與清理獨立 schema。
- `MOCK_EMAIL_ALIASES`（選填）：`alias=canonical` 逗號分隔映射，供 `adapters/directory.ParseEmailAliases` 與 `postgres.WithEmailAliases` 映射真實測試信箱至假目錄帳號。
- `DEV_MOCK_LOGIN` / `APP_ENV`：`POST /api/v1/auth/dev-login` 僅在 `DEV_MOCK_LOGIN=true` 且 `APP_ENV != production` 時啟用。
