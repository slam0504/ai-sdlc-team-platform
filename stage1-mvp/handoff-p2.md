# 交接紀錄：stage1-mvp-p2-auth-gate

- **一句話結論**：已完成 `review-p2-r6.md` 阻塞項目（R6-B1）與建議項目（R6-S2）修正；`bash scripts/verify-phase.sh` exit 0（含 `gofmt`、`go vet`、`-race` 全數通過）、`ac_trace.py --run --cases` exit 3（7/7 P2 案例通過，JUnit 共 8 個 testsuite、59 筆測試、0 失敗／錯誤／跳過），已推送至 `origin/feat/stage1-mvp-p2-auth-gate`（HEAD：`47476635f54d2c769ee8eb1310ea3da446a94dbc`，紅燈 SHA：`a9be35389fdab0da04990b5ed9e8b495110127b0`）。
- **關鍵事實（最多 5 行）**：
  1. R6-B1（`domain/gate/aggregate.go`、`domain/gate/aggregate_test.go`）：新增純函式 `ParseRequestedBUScopes(raw)`（以 `,` 切分去空白後驗證每項非空且符合 `^bu-[a-z0-9][a-z0-9-]{1,48}$`、去重且至少 1 筆，違者回傳 `INVALID_REQUESTED_BU_SCOPES` → HTTP 422）、`FindStringBinding` 與 `CoversAllBUs`；`NewGateDecision` 於 `GateRoleGrant` 時驗證 `requested_bu_scopes` 合法且必包含開單 `bu_id`（否則回傳 `REQUESTED_BU_SCOPES_MUST_INCLUDE_GATE_BU` → HTTP 422）。
  2. R6-B1（`application/gate/service.go`、`adapters/httpapi/gate_handler.go`）：新增 `CheckRoleGrantOpenScope` 與 `ResolveAndCheckDecideAuth` 並於 `handleOpenGate`／`handleDecideGate` 查詢冪等快取（`ExecuteIdempotent`）之前及 `OpenGateTx`／`DecideGateTx` 同步執行；針對 `role_grant` 且 `decision == approve` 且簽核角色為 `bu_owner`（或呼叫者非 `platform_admin`）強制核對 `caller.BUIDs` 涵蓋全部 `requested_bu_scopes`，不符即回 HTTP 403 `bu_owner does not cover all requested_bu_scopes` 且零 `GateDecisionActivated`、零投影異動、零 `idempotency_records` 寫入；開單端非 `platform_admin` 亦須涵蓋全部 `requested_bu_scopes`。
  3. R6-B1（`adapters/httpapi/p2_auth_gate_regression_test.go`、`domain/gate/aggregate_test.go`）：新增 `TestParseRequestedBUScopesAndRoleGrantGateValidation` 與 `TestP2_R6B1_RoleGrantRequestedBUScopesValidationAndApproverScope`，覆蓋非法 `requested_bu_scopes`（422）、跨 BU 開單權限不足（403）、跨 BU 雙簽時單一 `bu_owner` 遭拒（403／維持 `pending`／零 `GateDecisionActivated`／零冪等紀錄）與全範圍 `bu_owner` 核准生效（`active`），以及同 BU 單一 `bu_owner` + `platform_admin` 雙簽生效。
  4. R6-S2（`adapters/httpapi/p2_auth_gate_regression_test.go`）：為所有雙交易併發回歸測試的 `defer` 3 秒清理逾時分支補齊 `t.Errorf("cleanup timeout waiting for background tx goroutine")`。
  5. 下一步：整合者提交 `records` worktree（`acceptance-run-p2.md`、`handoff-p2.md`）並派發第 7 輪唯讀審查者審查 `47476635f54d2c769ee8eb1310ea3da446a94dbc`。

- **目前狀態**：待第 7 輪審查（分支：`feat/stage1-mvp-p2-auth-gate`，最新 SHA：`47476635f54d2c769ee8eb1310ea3da446a94dbc`）
- **基準起點**：`stage1-mvp-base-v3`（`0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc`），並已同步整合分支契約更新 `c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556`
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 紅燈證據 `red-p2.md` ｜ 第 1 輪審查 `review-p2-r1.md` ｜ 第 2 輪審查 `review-p2-r2.md` ｜ 第 3 輪審查 `review-p2-r3.md` ｜ 第 4 輪審查 `review-p2-r4.md` ｜ 第 5 輪審查 `review-p2-r5.md` ｜ 第 6 輪審查 `review-p2-r6.md` ｜ 驗收報告 `acceptance-run-p2.md`

## 1. 第 7 輪修正摘要（R6-B1、R6-S2）
- **R6-B1（`backend/internal/domain/gate/aggregate.go`、`domain/gate/aggregate_test.go`、`application/gate/service.go`、`adapters/httpapi/gate_handler.go`、`adapters/httpapi/p2_auth_gate_regression_test.go`）**：
  - 領域層新增 `ParseRequestedBUScopes`、`FindStringBinding`、`CoversAllBUs`，並於 `NewGateDecision` 當 `gate_id == GateRoleGrant` 時驗證 `requested_bu_scopes` 格式為去重且合法之 `bu-*` 清單且包含開單 `bu_id`。
  - 應用層新增 `CheckRoleGrantOpenScope`（開單端非 `platform_admin` 必須涵蓋 `requested_bu_scopes`）與 `ResolveAndCheckDecideAuth`（`role_grant` `approve` 時，簽核角色為 `bu_owner` 或呼叫者非 `platform_admin` 必須涵蓋全部 `requested_bu_scopes`，否則回傳 `errorsx.New(errorsx.CodeForbidden, "bu_owner does not cover all requested_bu_scopes")`）。
  - HTTP 層 `handleOpenGate` 與 `handleDecideGate` 於 `prepare` 階段（查詢／寫入 `idempotency_records` 之前）呼叫上述檢核，`OpenGateTx` 與 `DecideGateTx` 同步把關。
  - 補充單元與整合測試驗證 422 非法格式、403 越權開單／簽核（維持 `pending`、零 `GateDecisionActivated`、零 `idempotency_records`）與跨 BU／同 BU 合法雙簽轉 `active`。
- **R6-S2（`backend/internal/adapters/httpapi/p2_auth_gate_regression_test.go`）**：
  - 於 4 處併發測試的 `defer` 等待背景交易退出 3 秒逾時分支補上 `t.Errorf("cleanup timeout waiting for background tx goroutine")`。

## 2. 已驗證／未驗證
- **已驗證**：
  - `git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go backend/internal/ports` → exit 0。
  - `gofmt -l backend` 無輸出；`grep -rn "golang-jwt\|internal/adapters" backend/internal/application backend/internal/domain` 無輸出；`git status --porcelain --untracked-files=all` 無輸出。
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過，受測 SHA：`47476635f54d2c769ee8eb1310ea3da446a94dbc`）。
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S01_1 S1MVP_S01_2 S1MVP_S01_3 S1MVP_S01_4 S1MVP_S03_1 S1MVP_S03_2 S1MVP_S03_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p2.md` → exit 3（7 案全過，測試指令 exit 0，JUnit 8 個 testsuite 共 59 筆 0 失敗／錯誤／跳過，受測 SHA：`47476635f54d2c769ee8eb1310ea3da446a94dbc`，執行目錄 `.scratch/ac-runs/132bf7fd`）。
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P3–P5 尚未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交 `acceptance-run-p2.md` 與 `handoff-p2.md`。
2. 整合者依草案 4.4 派發第 7 輪唯讀審查者對 `47476635f54d2c769ee8eb1310ea3da446a94dbc` 進行審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：本機測試 PostgreSQL 16 連線字串，預設由 `backend/internal/testutil/pgtest.go` 連線 `127.0.0.1:54329` 並為每個測試自動建立與清理獨立 schema。
- `MOCK_EMAIL_ALIASES`（選填）：`alias=canonical` 逗號分隔映射，供 `adapters/directory.ParseEmailAliases` 與 `postgres.WithEmailAliases` 映射真實測試信箱至假目錄帳號。
- `DEV_MOCK_LOGIN` / `APP_ENV`：`POST /api/v1/auth/dev-login` 僅在 `DEV_MOCK_LOGIN=true` 且 `APP_ENV != production` 時啟用。
