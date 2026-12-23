# 交接紀錄：stage1-mvp-p2-auth-gate

- **一句話結論**：已完成 `review-p2-r3.md` 全部阻塞項目（R3-B1–R3-B3）與建議項目（R3-S1、R3-S3、R3-S4）修正；`bash scripts/verify-phase.sh` exit 0（含 `gofmt`、`go vet`、`-race` 全數通過）、`ac_trace.py --run --cases` exit 3（7/7 P2 案例通過，JUnit 共 52 筆測試、0 失敗／錯誤／跳過），已推送至 `origin/feat/stage1-mvp-p2-auth-gate`（HEAD：`a5873b8d03683ae7c9001f5a971a98c240686a49`，紅燈 SHA：`a9be35389fdab0da04990b5ed9e8b495110127b0`）。
- **關鍵事實（最多 5 行）**：
  1. R3-B1（`adapters/postgres/auth_store.go`、`p2_auth_gate_regression_test.go`）：`UpsertUser` 僅於 `roles`、`bu_ids`、`groups` 異動或 `disabled` 由 `false` 轉 `true` 時遞增 `revocation_epoch`（重複無異動 upsert 不變）；整合測試驗證角色／BU 異動後舊 epoch 開立 `role_grant` 回 409、新 epoch 回 201。
  2. R3-B2（`domain/gate/aggregate.go`、`application/gate/service.go`、`adapters/httpapi/gate_handler.go`）：新增 `ResolveExcludedAuthors` 收集 `decision_node` 原始 `DecisionNodeProposed` 作者、目標版本上限內最後一筆 `DecisionNodeRevised`/`DecisionNodeProposed` 修改者（Agent 解析 `OwnerUserID`）、`node.OwnerUserID` 與開單作者（`role_grant` 另排除目標使用者 `targetID`），於 HTTP 冪等查詢前與領域 `CanDecide`/`Decide` 同步強制 403 拒絕（`AUTHOR_CANNOT_APPROVE` / `AUTHOR_SELF_APPROVAL_FORBIDDEN`）。
  3. R3-B3（`domain/gate/aggregate.go`、`events.go`、`application/gate/service.go`、`adapters/httpapi/gate_handler.go`、`decision_handler.go`、`problem.go`）：新增 `MarkExpired` 與 `GateExpired` 事件；`DecideGateTx` 於核准前在同交易內重查權威目標版本／`active_paying_customers`（或 `role_grant` `RevocationEpoch`／`Disabled`）與 `expires_at`，若漂移或逾期則持久化 `state = 'expired'` 與 `GateExpired` 並正常提交交易（含 409 冪等紀錄），HTTP 回傳 `409 Conflict` RFC 9457（`code: "GATE_TARGET_DRIFTED"`, `gate_state: "expired"`）。
  4. R3-S1／R3-S3／R3-S4（`domain/gate/aggregate.go`、`gate_handler.go`、`authz/authorizer.go`、`p2_auth_gate_test.go`）：拒絕含前後空白之 binding key（422 `INVALID_BINDING_KEY`）；`decision:confirm_low_risk` 同步拒絕含 `auditor` 角色；`S1MVP_S01_2` 呼叫 `assertNoSessionIssued` 強化未派發 Session 斷言。
  5. 下一步：整合者提交 `records` worktree（`acceptance-run-p2.md`、`handoff-p2.md`）並派發第 4 輪唯讀審查者審查 `a5873b8d03683ae7c9001f5a971a98c240686a49`。

- **目前狀態**：待第 4 輪審查（分支：`feat/stage1-mvp-p2-auth-gate`，最新 SHA：`a5873b8d03683ae7c9001f5a971a98c240686a49`）
- **基準起點**：`stage1-mvp-base-v3`（`0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc`），並已同步整合分支契約更新 `92c715fcbdc62337a65131efcbf2161486dc0368`
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 紅燈證據 `red-p2.md` ｜ 第 1 輪審查 `review-p2-r1.md` ｜ 第 2 輪審查 `review-p2-r2.md` ｜ 第 3 輪審查 `review-p2-r3.md` ｜ 驗收報告 `acceptance-run-p2.md`

## 1. 第 4 輪修正摘要（R3-B1–R3-B3、R3-S1、R3-S3、R3-S4）
- **R3-B1（`backend/internal/adapters/postgres/auth_store.go`、`p2_auth_gate_regression_test.go`）**：`UpsertUser` 以 `IS DISTINCT FROM` 比對 `roles`/`bu_ids`/`groups` 及 `(NOT directory_users.disabled AND EXCLUDED.disabled)` 條件遞增 `revocation_epoch`；補 `TestP2_R3B1_UpsertUserDirectoryChangeBumpsRevocationEpoch` 驗證無異動重寫不變、改角色/BU 後舊 epoch 回 409、新 epoch 回 201。
- **R3-B2（`backend/internal/domain/gate/aggregate.go`、`application/gate/service.go`、`service_test.go`、`adapters/httpapi/gate_handler.go`、`p2_auth_gate_regression_test.go`）**：`DecideGateParams` 接收 `ExcludedAuthorIDs`，`CanDecide`/`Decide` 強制排除原提案作者與目標版本範圍內最後修改者（`AUTHOR_CANNOT_APPROVE` → HTTP 403），`handleDecideGate` 於冪等查存前即呼叫 `ResolveExcludedAuthors`；補單元與整合測試涵蓋 Agent `OwnerUserID` 解析、雙作者（v1+v2）皆回 403、第三位 `bu_owner` 通過及 `role_grant` 目標使用者自審 403。
- **R3-B3（`backend/internal/domain/gate/aggregate.go`、`events.go`、`application/gate/service.go`、`adapters/httpapi/gate_handler.go`、`decision_handler.go`、`problem.go`、`p2_auth_gate_regression_test.go`）**：新增 `GateDecision.MarkExpired` 與 `GateExpired`；`DecideGateTx` 於核准前重讀權威 `DecisionNodeView`（版本與 `active_paying_customers`）或 `DirectoryUser`（`RevocationEpoch` 與 `Disabled`）及檢查 `expires_at`，漂移時轉 `expired` 並寫入 `GateExpired` 且正常提交交易（含 409 `application/problem+json` 冪等紀錄），回傳 HTTP 409（`code: "GATE_TARGET_DRIFTED"`, `gate_state: "expired"`）；補 `TestP2_R3B3_DecideGateTargetDriftExpiresGateAndReturns409` 涵蓋 `drop_paying_customer` 與 `role_grant` 漂移與冪等重放。
- **R3-S1／R3-S3／R3-S4**：
  - `domain/gate/aggregate.go`、`adapters/httpapi/gate_handler.go`：拒絕含前後空白之 binding key（422 `INVALID_BINDING_KEY`）。
  - `adapters/authz/authorizer.go`、`authorizer_test.go`：`decision:confirm_low_risk` 拒絕任何含 `auditor` 之呼叫者（含 `[auditor, seller]`）。
  - `adapters/httpapi/p2_auth_gate_test.go`：`TestS1MVP_S01_2_UnknownOrDisabledGmailRejected403` 保留原有斷言並補呼叫 `assertNoSessionIssued`。

## 2. 已驗證／未驗證
- **已驗證**：
  - `gofmt -l backend` 無輸出；`grep -rn "golang-jwt\|internal/adapters" backend/internal/application backend/internal/domain` 無輸出。
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過，受測 SHA：`a5873b8d03683ae7c9001f5a971a98c240686a49`）。
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S01_1 S1MVP_S01_2 S1MVP_S01_3 S1MVP_S01_4 S1MVP_S03_1 S1MVP_S03_2 S1MVP_S03_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p2.md` → exit 3（7 案全過，測試指令 exit 0，JUnit 52 筆 0 失敗／錯誤／跳過，受測 SHA：`a5873b8d03683ae7c9001f5a971a98c240686a49`，執行目錄 `.scratch/ac-runs/55d106cd`）。
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P3–P5 尚未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交 `acceptance-run-p2.md` 與 `handoff-p2.md`。
2. 整合者依草案 4.4 派發第 4 輪唯讀審查者對 `a5873b8d03683ae7c9001f5a971a98c240686a49` 進行審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：本機測試 PostgreSQL 16 連線字串，預設由 `backend/internal/testutil/pgtest.go` 連線 `127.0.0.1:54329` 並為每個測試自動建立與清理獨立 schema。
- `MOCK_EMAIL_ALIASES`（選填）：`alias=canonical` 逗號分隔映射，供 `adapters/directory.ParseEmailAliases` 與 `postgres.WithEmailAliases` 映射真實測試信箱至假目錄帳號。
- `DEV_MOCK_LOGIN` / `APP_ENV`：`POST /api/v1/auth/dev-login` 僅在 `DEV_MOCK_LOGIN=true` 且 `APP_ENV != production` 時啟用。
