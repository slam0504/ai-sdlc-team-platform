# 交接紀錄：stage1-mvp-p2-auth-gate

- **一句話結論**：已完成 `review-p2-r2.md` 全部阻塞項目（R2-B1–R2-B4）與建議（R2-S1、R2-S3、R2-S4）修正；`bash scripts/verify-phase.sh` exit 0（含 `-race` 全數通過）、`ac_trace.py --run --cases` exit 3（7/7 P2 案例通過，JUnit 共 46 筆測試、0 失敗／錯誤／跳過），已推送至 `origin/feat/stage1-mvp-p2-auth-gate`（HEAD：`a0302e86421ea85fbf2ef1bba26a291b66ff3dfc`，紅燈 SHA：`a9be35389fdab0da04990b5ed9e8b495110127b0`）。
- **關鍵事實（最多 5 行）**：
  1. R2-B1（`p2_auth_gate_test.go`）：保留 `drop_paying_customer` 三票路徑（`bu_owner_1` → `pending`、`bu_owner_2` → `pending`、`seller` → `active`，`len(approvals)==3`），並另開立獨立 `drop_paying_customer` Gate 恢復原本兩票路徑（`bu_owner` 第 1 票 `pending` 且 `len(approvals)==1`、重複投票遭拒、`seller` 第 2 票立即 `active` 且 `len(approvals)==2`）。
  2. R2-B2 + R2-S1（`application/gate/service.go`）：注入 `ports/directory.Store`；`decision_node` 目標解析作者嚴格過濾 `ev.AggregateVersion <= node.AggregateVersion`（新增 `application/gate/service_test.go` 驗證）；`role_grant` 查核目標存在（404）、`RevocationEpoch` 版本（409）、`target_principal_id == target_aggregate_id`（422）與開單人為作者；`task_run` 與 `erasure_request` 明確拒絕回傳 HTTP 422 `UNSUPPORTED_TARGET_AGGREGATE_TYPE`。
  3. R2-B3（`domain/gate/aggregate.go`）：新增 `expectedBindingKind(key)` 強制僅 `affected_paying_customer_count` 為 `BindingKindInt`（`>= 0`），其餘政策必要鍵皆要求非空 `BindingKindString`，型別不符回傳 `INVALID_BINDING_TYPE`（HTTP 422）。
  4. R2-B4 + R2-S3 + R2-S4（`adapters/authz/authorizer.go`、`application/authsvc/service.go`、`decision/service_stale_test.go`、`p2_auth_gate_regression_test.go`）：`DisableUser` 與 `admin:disable_user` 以完整角色集合拒絕含 `auditor` 之多角色帳號（403）並保留目標啟用與既有 PAT（200）；`authsvc.NewService` 強制 `TxManager != nil` 移除非交易 fallback 並補撤銷失敗回滾測試；STALE 回滾測試補齊 `upsertCount == 3`、`errors.Is(err, injectedErr)` 與 `events` 筆數未增斷言。
  5. 下一步：整合者提交 `records` worktree（`acceptance-run-p2.md`、`handoff-p2.md`）並派發第 3 輪唯讀審查者審查 `a0302e86421ea85fbf2ef1bba26a291b66ff3dfc`。

- **目前狀態**：待第 3 輪審查（分支：`feat/stage1-mvp-p2-auth-gate`，最新 SHA：`a0302e86421ea85fbf2ef1bba26a291b66ff3dfc`）
- **基準起點**：`stage1-mvp-base-v3`（`0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc`），並已同步整合分支契約更新 `92c715fcbdc62337a65131efcbf2161486dc0368`
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 紅燈證據 `red-p2.md` ｜ 第 1 輪審查 `review-p2-r1.md` ｜ 第 2 輪審查 `review-p2-r2.md` ｜ 驗收報告 `acceptance-run-p2.md`

## 1. 本輪修正摘要（R2-B1–R2-B4、R2-S1、R2-S3、R2-S4）
- **R2-B1（`backend/internal/adapters/httpapi/p2_auth_gate_test.go`）**：保留原本 3 票負向路徑並檢查 `len(approvals)`（1、2、3），另開立第二筆獨立 `drop_paying_customer` Gate 驗證 `bu_owner` 第 1 票維持 `pending`（`len(approvals)==1`）、同人重複投票遭拒、`seller` 第 2 票立即轉 `active`（`len(approvals)==2`），補上 `// AC-ASSERT: S1MVP_S03_2 ...`。
- **R2-B2／R2-S1（`backend/internal/application/gate/service.go`、`service_test.go`、`p2_auth_gate_regression_test.go`）**：`gate.NewService` 注入 `directory.Store`；`decision_node` 目標之 `resolveDecisionNodeAuthor` 過濾 `ev.AggregateVersion <= node.AggregateVersion`（由 `TestOpenGateTx_AuthorResolutionCapsAtTargetNodeVersion` 驗證）；`role_grant` 檢查目標存在（404）、`TargetAggregateVersion == targetUser.RevocationEpoch`（409）、`target_principal_id == targetID`（422）且開單人不得自審（403）；`task_run` 與 `erasure_request` 明確拒絕回傳 HTTP 422 `UNSUPPORTED_TARGET_AGGREGATE_TYPE`。
- **R2-B3（`backend/internal/domain/gate/aggregate.go`、`p2_auth_gate_regression_test.go`）**：新增 `expectedBindingKind(key)` 並於 `validateBindings` 檢查型別，僅 `affected_paying_customer_count` 允許 `BindingKindInt`，其餘必要鍵一律要求非空 `BindingKindString`，不符即回傳 `INVALID_BINDING_TYPE`（422）；補測試驗證整數 `0` 取代 `customer_migration_plan_digest`/`spec_manifest` 及字串取代 `affected_paying_customer_count` 皆遭 422 `INVALID_BINDING_TYPE` 拒絕。
- **R2-B4（`backend/internal/adapters/authz/authorizer.go`、`backend/internal/application/authsvc/service.go`、`p2_auth_gate_regression_test.go`）**：`admin:disable_user` 與 `DisableUser` 檢查完整角色集合，含 `RoleAuditor` 時一律回 403；補 `TestP2_R2B4_MultiRoleAuditorCannotDisableUser` 驗證 `[auditor, bu_owner]` 與 `[auditor, platform_admin]` 均回 403、目標維持 `disabled=false` 且既有 PAT 仍可用（200）。
- **R2-S3（`backend/internal/application/authsvc/service.go`、`p2_auth_gate_regression_test.go`）**：`authsvc.NewService` 強制 `TxManager != nil`，`DisableUser` 移除非交易路徑一律走 `WithinTx`；補 `TestP2_R2S3_DisableUserRollsBackWhenRevokeAllFails` 驗證 `RevokeAllByOwner` 失敗時目標維持 `disabled=false` 與 `revocation_epoch=1`。
- **R2-S4（`backend/internal/application/decision/service_stale_test.go`、`p2_auth_gate_regression_test.go`）**：STALE 回滾測試補齊 `errors.Is(err, injectedErr)`、`upsertCount == 3` 與 `events` 筆數／序列未增加之斷言。

## 2. 已驗證／未驗證
- **已驗證**：
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過，受測 SHA：`a0302e86421ea85fbf2ef1bba26a291b66ff3dfc`）
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S01_1 S1MVP_S01_2 S1MVP_S01_3 S1MVP_S01_4 S1MVP_S03_1 S1MVP_S03_2 S1MVP_S03_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p2.md` → exit 3（7 案全過，測試指令 exit 0，JUnit 46 筆 0 失敗／錯誤／跳過，受測 SHA：`a0302e86421ea85fbf2ef1bba26a291b66ff3dfc`，執行目錄 `.scratch/ac-runs/7d380705`）
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P3–P5 尚未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交 `acceptance-run-p2.md` 與 `handoff-p2.md`。
2. 整合者依草案 4.4 派發第 3 輪唯讀審查者對 `a0302e86421ea85fbf2ef1bba26a291b66ff3dfc` 進行審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：本機測試 PostgreSQL 16 連線字串，預設由 `backend/internal/testutil/pgtest.go` 連線 `127.0.0.1:54329` 並為每個測試自動建立與清理獨立 schema。
- `MOCK_EMAIL_ALIASES`（選填）：`alias=canonical` 逗號分隔映射，供 `adapters/directory.ParseEmailAliases` 與 `postgres.WithEmailAliases` 映射真實測試信箱至假目錄帳號。
- `DEV_MOCK_LOGIN` / `APP_ENV`：`POST /api/v1/auth/dev-login` 僅在 `DEV_MOCK_LOGIN=true` 且 `APP_ENV != production` 時啟用。
