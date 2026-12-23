# 交接紀錄：stage1-mvp-p2-auth-gate

- **一句話結論**：已完成 `review-p2-r8.md` 阻塞項目（R8-B1）與建議項目（R8-S1）修正；`bash scripts/verify-phase.sh` exit 0（含 `gofmt`、`go vet`、`-race` 全數通過）、`ac_trace.py --run --cases` exit 3（7/7 P2 案例通過，JUnit 共 8 個 testsuite、64 筆測試、0 失敗／錯誤／跳過），已推送至 `origin/feat/stage1-mvp-p2-auth-gate`（HEAD：`e462392b2cfaa47e2a0abb5290fdba0bb0df7482`，紅燈 SHA：`a9be35389fdab0da04990b5ed9e8b495110127b0`）。
- **關鍵事實（最多 5 行）**：
  1. R8-B1（`adapters/authz/authorizer.go`）：更新 `Allow`：`decision:read`、`audit:read`、`decision:write`、`gate:open`、`decision:confirm_low_risk` 一律拒絕含 `platform_admin`（純角色、多角色或 Agent 擁有者）回傳 `auth.ErrForbidden`；`audit:verify_chain` 允許 `platform_admin`、業務角色與 `auditor`；`gate:read` 對 `platform_admin` 僅放行 `gate_id == "role_grant"`，拒絕所有業務 Gate 與缺少 `gate_id` 之請求。
  2. R8-B1（`adapters/httpapi/decision_handler.go`、`adapters/httpapi/gate_handler.go`）：新增 `canReadBusinessPlaintext(p)` 拒絕任何含 `platform_admin` 呼叫者並要求至少持有 `{seller, builder, operations, bu_owner, auditor}` 之一；`handleListNodes`、`handleGetNode`、`handleListImpactEdges` 與 `handleListAuditEvents`（含指定 `?bu_id=` 與省略 `bu_id`）皆強制呼叫並回 403 `application/problem+json`；`handleVerifyChain` 維持放行 `platform_admin` 僅回系統中繼指標；`canWriteDecision` 同步拒絕含 `platform_admin` 多角色寫入業務節點；`GateHandler` `handleGetGate` 拒絕 `platform_admin` 讀取非 `role_grant` Gate、`handleListGates` 僅回傳 `gate_id == "role_grant"` 並拒絕 `?gate_id=Gate1` 等業務 Gate 查詢。
  3. R8-S1（`adapters/httpapi/auth_handler.go`）：將 `isAuditorReadOnlyAllowedWritePath` 改為 `isAuditorReadOnlyAllowedRequest(method, rawPath)`，嚴格限定 `method == http.MethodPost && path.Clean(rawPath) == "/api/v1/collab/ask"`。
  4. 測試補強（`adapters/authz/authorizer_test.go`、`adapters/httpapi/p2_auth_gate_regression_test.go`）：新增 `TestAuthorizer_PlatformAdminPlaintextAndAuditIsolation` 與 `TestP2_R8B1_PlatformAdminBusinessPlaintextAndAuditIsolation`，實測純 `platform_admin`、多角色 `[platform_admin, builder]` 與 `platform_admin` PAT 遭拒 403（僅 `GET /gates` 回 `role_grant` 及 `GET /audit/verify-chain` 回 200 系統中繼指標）、不外洩 `"SECRET-ALPHA-PROMISE-2026"`／`"SECRET-ALPHA-COMMIT-2026"`，同時驗證 `usr-alpha-builder` 與 `usr-audit-viewer` 讀取皆為 200；並於 `TestP2_R7B1_AuditorCannotIssueOrRevokePersonalTokens` 補測 `auditor` 對 `/api/v1/collab/ask` 發出 `PUT`/`PATCH`/`DELETE` 皆回 403。
  5. 下一步：整合者提交 `records` worktree（`acceptance-run-p2.md`、`handoff-p2.md`）並派發第 9 輪唯讀審查者審查 `e462392b2cfaa47e2a0abb5290fdba0bb0df7482`。

- **目前狀態**：待第 9 輪審查（分支：`feat/stage1-mvp-p2-auth-gate`，最新 SHA：`e462392b2cfaa47e2a0abb5290fdba0bb0df7482`）
- **基準起點**：`stage1-mvp-base-v3`（`0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc`），並已同步整合分支契約更新 `c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556`
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 紅燈證據 `red-p2.md` ｜ 第 1 輪審查 `review-p2-r1.md` ｜ 第 2 輪審查 `review-p2-r2.md` ｜ 第 3 輪審查 `review-p2-r3.md` ｜ 第 4 輪審查 `review-p2-r4.md` ｜ 第 5 輪審查 `review-p2-r5.md` ｜ 第 6 輪審查 `review-p2-r6.md` ｜ 第 7 輪審查 `review-p2-r7.md` ｜ 第 8 輪審查 `review-p2-r8.md` ｜ 驗收報告 `acceptance-run-p2.md`

## 1. 第 9 輪修正摘要（R8-B1、R8-S1）
- **R8-B1（`backend/internal/adapters/authz/authorizer.go`、`adapters/httpapi/decision_handler.go`、`adapters/httpapi/gate_handler.go`、`adapters/authz/authorizer_test.go`、`adapters/httpapi/p2_auth_gate_regression_test.go`）**：
  - `Authorizer.Allow` 於 `decision:read`、`audit:read`、`decision:write`、`gate:open`、`decision:confirm_low_risk` 全面拒絕 `RolePlatformAdmin`（含多角色與 Agent 擁有者）；`audit:verify_chain` 放行 `platform_admin`、業務角色與 `auditor`；`gate:read` 僅允許 `platform_admin` 檢視 `role_grant`。
  - `DecisionHandler` 新增 `canReadBusinessPlaintext` 與 `canVerifyAuditChain`，於 `handleListNodes`、`handleGetNode`、`handleListImpactEdges`、`handleListAuditEvents`（有／無 `bu_id`）全面攔截 `platform_admin` 並回 403 `application/problem+json`；`canWriteDecision` 同步拒絕含 `platform_admin` 多角色寫入；`handleVerifyChain` 僅回系統雜湊鏈中繼指標。
  - `GateHandler` 於 `handleGetGate` 攔截 `platform_admin` 讀取非 `role_grant` Gate（403）；`handleListGates` 對 `platform_admin` 僅回傳 `gate_id == "role_grant"` 並拒絕業務 `gate_id` 查詢參數。
  - 新增單元測試 `TestAuthorizer_PlatformAdminPlaintextAndAuditIsolation` 與 HTTP+PG16 整合測試 `TestP2_R8B1_PlatformAdminBusinessPlaintextAndAuditIsolation`。
- **R8-S1（`backend/internal/adapters/httpapi/auth_handler.go`、`adapters/httpapi/p2_auth_gate_regression_test.go`）**：
  - 將 `isAuditorReadOnlyAllowedWritePath` 改為 `isAuditorReadOnlyAllowedRequest(method, rawPath)`，僅允許 `POST /api/v1/collab/ask`。
  - 於 `TestP2_R7B1_AuditorCannotIssueOrRevokePersonalTokens` 補測 `PUT`/`PATCH`/`DELETE /api/v1/collab/ask` 皆回 403。

## 2. 已驗證／未驗證
- **已驗證**：
  - `git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go backend/internal/ports` → exit 0。
  - `gofmt -l backend` 無輸出；`grep -rn "golang-jwt\|internal/adapters" backend/internal/application backend/internal/domain` 無輸出；`git status --porcelain --untracked-files=all` 無輸出。
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過，受測 SHA：`e462392b2cfaa47e2a0abb5290fdba0bb0df7482`）。
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S01_1 S1MVP_S01_2 S1MVP_S01_3 S1MVP_S01_4 S1MVP_S03_1 S1MVP_S03_2 S1MVP_S03_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p2.md` → exit 3（7 案全過，測試指令 exit 0，JUnit 8 個 testsuite 共 64 筆 0 失敗／錯誤／跳過，受測 SHA：`e462392b2cfaa47e2a0abb5290fdba0bb0df7482`，執行目錄 `.scratch/ac-runs/a02a8b68`）。
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P3–P5 尚未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交 `acceptance-run-p2.md` 與 `handoff-p2.md`。
2. 整合者依草案 4.4 派發第 9 輪唯讀審查者對 `e462392b2cfaa47e2a0abb5290fdba0bb0df7482` 進行審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：本機測試 PostgreSQL 16 連線字串，預設由 `backend/internal/testutil/pgtest.go` 連線 `127.0.0.1:54329` 並為每個測試自動建立與清理獨立 schema。
- `MOCK_EMAIL_ALIASES`（選填）：`alias=canonical` 逗號分隔映射，供 `adapters/directory.ParseEmailAliases` 與 `postgres.WithEmailAliases` 映射真實測試信箱至假目錄帳號。
- `DEV_MOCK_LOGIN` / `APP_ENV`：`POST /api/v1/auth/dev-login` 僅在 `DEV_MOCK_LOGIN=true` 且 `APP_ENV != production` 時啟用。
