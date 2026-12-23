# 交接紀錄：stage1-mvp-p2-auth-gate

- **一句話結論**：已完成 `review-p2-r5.md` 全部阻塞項目（R5-B1、R5-B2、R5-B3）與併發測試強化建議（R5-S1、R5-S2）修正；`bash scripts/verify-phase.sh` exit 0（含 `gofmt`、`go vet`、`-race` 全數通過）、`ac_trace.py --run --cases` exit 3（7/7 P2 案例通過，JUnit 共 57 筆測試、0 失敗／錯誤／跳過），已推送至 `origin/feat/stage1-mvp-p2-auth-gate`（HEAD：`51074b8a3cc215684ca91cefe1c034984558dea0`，紅燈 SHA：`a9be35389fdab0da04990b5ed9e8b495110127b0`）。
- **關鍵事實（最多 5 行）**：
  1. R5-B1（`adapters/postgres/gate_repo.go`、`application/gate/service.go`、`p2_auth_gate_regression_test.go`）：`LockTargetForDecision` 為 `decision_node` 與 `role_grant` 加上 `/* gate-target-lock */` 註解，且 `role_grant` 依嚴格 `directory_users < audit_chain_head` 鎖序同時鎖定全域稽核鏈頭；`DecideGateTx` 於 `approve` 路徑先取得所有阻塞鎖後才重取 `now = s.now().UTC().Truncate(time.Microsecond)` 並檢核期限與目標漂移，新增 `TestP2_R5B1_GateExpiresWhileWaitingOnTargetLock` 驗證目標版本不變下等鎖逾期必回 409、轉為 `expired` 且僅寫入 1 筆 `GateExpired`、無 `GateDecisionActivated`。
  2. R5-B2（`application/authsvc/service.go`、`p2_auth_gate_regression_test.go`）：`authenticateJWT` 改以單一次 `LookupByUserID` 取得目錄使用者快照並於同一筆資料同時檢查 `user.Disabled || user.RevocationEpoch != epoch`（不符回傳 `errorsx.CodeUnauthorized` 包裹 `auth.ErrTokenInvalid` → HTTP 401），徹底消滅雙次查詢窗口；新增 `TestP2_R5B2_JWTRejectsStaleEpochWhenDirectoryUpsertedBeforeLookup` 驗證舊 epoch 1 JWT 必回 401 且無法取得新版角色或 BU 權限。
  3. R5-B3（`adapters/postgres/auth_store.go`、`application/authsvc/service.go`、`p2_auth_gate_regression_test.go`）：`AuthStore.LookupByUserID` 於 `pgxdb.TxFromContext(ctx)` 為真時加上 `FOR UPDATE`（維持 `directory_users < audit_chain_head` 偏序）；`DisableUser` 將目標使用者讀取／鎖定、BU 範圍與 `Authorizer` 判定、`SetDisabled` 與 `RevokeAllByOwner` 全數納入同一個 `WithinTx`，新增 `TestP2_R5B3_DisableUserSerializesBUExpansionUnderRowLock` 驗證等鎖期間目標擴增 `bu-beta` 後原 BU owner 必遭 403 拒絕且 PAT 未撤銷。
  4. R5-S1／R5-S2（`p2_auth_gate_regression_test.go`）：重構所有雙交易併發測試（R4-B2、R5-B1、R5-B3），全面採用 `15s` `context.WithTimeout`、`defer` 釋放 Tx B 並等待退出、`doBearerJSONAsync` 非 fatal goroutine 回傳，以及記錄 Tx B `pg_backend_pid()` 搭配 `pg_blocking_pids(pid)` 與 `/* gate-target-lock */`／`directory_users%FOR UPDATE` 精準識別測試鎖等待。
  5. 下一步：整合者提交 `records` worktree（`acceptance-run-p2.md`、`handoff-p2.md`）並派發第 6 輪唯讀審查者審查 `51074b8a3cc215684ca91cefe1c034984558dea0`。

- **目前狀態**：待第 6 輪審查（分支：`feat/stage1-mvp-p2-auth-gate`，最新 SHA：`51074b8a3cc215684ca91cefe1c034984558dea0`）
- **基準起點**：`stage1-mvp-base-v3`（`0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc`），並已同步整合分支契約更新 `c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556`
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 紅燈證據 `red-p2.md` ｜ 第 1 輪審查 `review-p2-r1.md` ｜ 第 2 輪審查 `review-p2-r2.md` ｜ 第 3 輪審查 `review-p2-r3.md` ｜ 第 4 輪審查 `review-p2-r4.md` ｜ 第 5 輪審查 `review-p2-r5.md` ｜ 驗收報告 `acceptance-run-p2.md`

## 1. 第 6 輪修正摘要（R5-B1、R5-B2、R5-B3、R5-S1、R5-S2）
- **R5-B1（`backend/internal/adapters/postgres/gate_repo.go`、`application/gate/service.go`、`httpapi/p2_auth_gate_regression_test.go`）**：
  - `LockTargetForDecision`：`decision_node` 執行 `SELECT /* gate-target-lock */ last_event_seq FROM audit_chain_head WHERE stream_id = 'global' FOR UPDATE`；`role_grant` 先鎖 `directory_users`（`SELECT /* gate-target-lock */ user_id FROM directory_users WHERE user_id = $1 FOR UPDATE`）再鎖 `audit_chain_head`（`SELECT /* gate-target-lock */ last_event_seq FROM audit_chain_head WHERE stream_id = 'global' FOR UPDATE`），確保嚴格 `directory_users < audit_chain_head` 鎖序且返回後至 `COMMIT` 不再阻塞於任何鎖。
  - `DecideGateTx`：於 `approve` 分支先呼叫 `LockTargetForDecision`，取得鎖之後才重取 `now := s.now().UTC().Truncate(time.Microsecond)`，並以該 `now` 一致執行 `!now.Before(gd.ExpiresAt())` 檢查、`checkGateTargetDrift`、`gd.MarkExpired`／`gd.Decide`、事件與投影更新；新增 `Service.WithNow` 與 `TestP2_R5B1_GateExpiresWhileWaitingOnTargetLock`。
- **R5-B2（`backend/internal/application/authsvc/service.go`、`httpapi/p2_auth_gate_regression_test.go`）**：
  - `authenticateJWT` 移除分離的 `IsRevoked` 查詢，改以單一次 `LookupByUserID` 快照同時檢核 `user.Disabled || user.RevocationEpoch != epoch`，不符即回傳 `errorsx.Wrap(errorsx.CodeUnauthorized, ..., auth.ErrTokenInvalid)`（HTTP 401）。
  - 新增 `TestP2_R5B2_JWTRejectsStaleEpochWhenDirectoryUpsertedBeforeLookup`，透過 `r5b2HookDirectoryStore` 包裝 `directory.Store` 於 `LookupByUserID` 前升級角色／BU 與 `revocation_epoch` 至 2，驗證舊 epoch 1 JWT 必回 401 且無法取得新版角色或 `bu-beta` 權限。
- **R5-B3（`backend/internal/adapters/postgres/auth_store.go`、`application/authsvc/service.go`、`httpapi/p2_auth_gate_regression_test.go`）**：
  - `AuthStore.LookupByUserID` 依 `pgxdb.TxFromContext(ctx)` 於交易內自動加上 `FOR UPDATE`，非交易查詢維持普通 `SELECT`。
  - `DisableUser` 將 `LookupByUserID`、BU 範圍檢查、`Authorizer.Allow`、`SetDisabled` 與 `RevokeAllByOwner` 全數移入同一個 `WithinTx`。
  - 新增 `TestP2_R5B3_DisableUserSerializesBUExpansionUnderRowLock`，以雙獨立 PostgreSQL 交易驗證等鎖期間目標使用者擴充為 `["bu-alpha","bu-beta"]`（epoch 2）後，僅具 `bu-alpha` 的 `bu_owner` 請求回傳 403、目標保持未停用且原 PAT 仍有效。
- **R5-S1／R5-S2（`backend/internal/adapters/httpapi/p2_auth_gate_regression_test.go`）**：
  - 所有雙交易併發測試改用 `context.WithTimeout(..., 15*time.Second)`、`select` 同時監聽鎖定／錯誤／逾時、`defer` 保證解除 Tx B 阻塞並回收 goroutine、`doBearerJSONAsync` 回傳結構化錯誤取代 goroutine 內 `t.Fatalf`，並透過 Tx B `pg_backend_pid()`、`pg_blocking_pids(pid)` 與 `/* gate-target-lock */`／`directory_users%FOR UPDATE` 精準確認鎖等待關係。

## 2. 已驗證／未驗證
- **已驗證**：
  - `git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go backend/internal/ports` → exit 0。
  - `gofmt -l backend` 無輸出；`grep -rn "golang-jwt\|internal/adapters" backend/internal/application backend/internal/domain` 無輸出；`git status --porcelain --untracked-files=all` 無輸出。
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過，受測 SHA：`51074b8a3cc215684ca91cefe1c034984558dea0`）。
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S01_1 S1MVP_S01_2 S1MVP_S01_3 S1MVP_S01_4 S1MVP_S03_1 S1MVP_S03_2 S1MVP_S03_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p2.md` → exit 3（7 案全過，測試指令 exit 0，JUnit 8 個 testsuite 共 57 筆 0 失敗／錯誤／跳過，受測 SHA：`51074b8a3cc215684ca91cefe1c034984558dea0`，執行目錄 `.scratch/ac-runs/23099581`）。
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P3–P5 尚未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交 `acceptance-run-p2.md` 與 `handoff-p2.md`。
2. 整合者依草案 4.4 派發第 6 輪唯讀審查者對 `51074b8a3cc215684ca91cefe1c034984558dea0` 進行審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：本機測試 PostgreSQL 16 連線字串，預設由 `backend/internal/testutil/pgtest.go` 連線 `127.0.0.1:54329` 並為每個測試自動建立與清理獨立 schema。
- `MOCK_EMAIL_ALIASES`（選填）：`alias=canonical` 逗號分隔映射，供 `adapters/directory.ParseEmailAliases` 與 `postgres.WithEmailAliases` 映射真實測試信箱至假目錄帳號。
- `DEV_MOCK_LOGIN` / `APP_ENV`：`POST /api/v1/auth/dev-login` 僅在 `DEV_MOCK_LOGIN=true` 且 `APP_ENV != production` 時啟用。
