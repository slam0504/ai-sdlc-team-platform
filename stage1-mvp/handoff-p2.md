# 交接紀錄：stage1-mvp-p2-auth-gate

- **一句話結論**：已完成 `review-p2-r4.md` 全部阻塞項目（R4-B1、R4-B2）與建議項目（R4-S1、R4-S2）修正；`bash scripts/verify-phase.sh` exit 0（含 `gofmt`、`go vet`、`-race` 全數通過）、`ac_trace.py --run --cases` exit 3（7/7 P2 案例通過，JUnit 共 54 筆測試、0 失敗／錯誤／跳過），已推送至 `origin/feat/stage1-mvp-p2-auth-gate`（HEAD：`bd9c40668e92cc9a1649d369ff20e2a0d170b4a5`，紅燈 SHA：`a9be35389fdab0da04990b5ed9e8b495110127b0`）。
- **關鍵事實（最多 5 行）**：
  1. R4-B1（`adapters/httpapi/problem.go`、`gate_handler.go`）：執行 `git checkout origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go` 還原 P1 檔案至與 `origin/feat/stage1-mvp`（`c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556`）零差異；於 P2 範圍內之 `gate_handler.go` 定義 `gateDriftProblemDetails`（嵌入 `ProblemDetails` 並附加 `gate_state`）輸出 409 `application/problem+json`。
  2. R4-B2（`adapters/postgres/gate_repo.go`、`application/gate/service.go`、`p2_auth_gate_regression_test.go`）：同步整合分支 `ports/auditstore.GateRepository.LockTargetForDecision` 契約並實作嚴格鎖序 DAG（`directory_users` < `audit_chain_head` < projections）：`decision_node` 鎖定 `audit_chain_head`（`FOR UPDATE`）、`role_grant` 鎖定目標 `directory_users` 列（`FOR UPDATE`）。`DecideGateTx` 於核准重驗 `checkGateTargetDrift` 前呼叫 `LockTargetForDecision` 並持鎖至 `COMMIT`。
  3. R4-B2 併發測試（`p2_auth_gate_regression_test.go`）：新增 `TestP2_R4B2_ConcurrentDecisionNodeDriftSerializedByLock` 與 `TestP2_R4B2_ConcurrentRoleGrantDriftSerializedByLock`，以雙獨立 PostgreSQL 交易與 `pg_stat_activity` 鎖等待驗證第 2 票確實阻塞於 `LockTargetForDecision`，待 Tx B 更新目標版本／`revocation_epoch` 並提交後，第 2 票偵測漂移立即轉為 `expired` 並回傳 HTTP 409（`GATE_TARGET_DRIFTED`、`gate_state: "expired"`）。
  4. R4-S1／R4-S2（`application/gate/service_test.go`、`p2_auth_gate_regression_test.go`）：雙作者 SoD 測試已將原始提案 Agent 人類 owner、最後修改者與節點 `OwnerUserID` 設為三位不同使用者；409 冪等重放測試已完整比對 HTTP 409、`Content-Type`、`ETag`、完整回應 body 與 `GateExpired` 事件恰好 1 筆。
  5. 下一步：整合者提交 `records` worktree（`acceptance-run-p2.md`、`handoff-p2.md`）並派發第 5 輪唯讀審查者審查 `bd9c40668e92cc9a1649d369ff20e2a0d170b4a5`。

- **目前狀態**：待第 5 輪審查（分支：`feat/stage1-mvp-p2-auth-gate`，最新 SHA：`bd9c40668e92cc9a1649d369ff20e2a0d170b4a5`）
- **基準起點**：`stage1-mvp-base-v3`（`0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc`），並已同步整合分支契約更新 `c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556`
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 紅燈證據 `red-p2.md` ｜ 第 1 輪審查 `review-p2-r1.md` ｜ 第 2 輪審查 `review-p2-r2.md` ｜ 第 3 輪審查 `review-p2-r3.md` ｜ 第 4 輪審查 `review-p2-r4.md` ｜ 驗收報告 `acceptance-run-p2.md`

## 1. 第 5 輪修正摘要（R4-B1、R4-B2、R4-S1、R4-S2）
- **R4-B1（`backend/internal/adapters/httpapi/problem.go`、`gate_handler.go`）**：還原 `problem.go` 至與 `origin/feat/stage1-mvp`（`c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556`）零差異（`git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go` exit 0）；於 `gate_handler.go` 定義 `gateDriftProblemDetails`（嵌入 `ProblemDetails` 並保留 `gate_state` JSON 欄位），維持 409 `application/problem+json` 回應契約不變。
- **R4-B2（`backend/internal/adapters/postgres/gate_repo.go`、`application/gate/service.go`、`service_test.go`、`p2_auth_gate_regression_test.go`）**：
  - `GateRepository.LockTargetForDecision` 透過 `pgxdb.Executor(ctx, r.pool)` 加入交易：`decision_node` 對 `audit_chain_head`（`stream_id = 'global'`）執行 `FOR UPDATE`（與 `EventStore.Append` 同鎖，同交易重入零死結）；`role_grant` 對 `directory_users`（`user_id = $1`）執行 `FOR UPDATE`（若目標使用者不存在則放行交由 `checkGateTargetDrift` 標記逾期）。
  - `Service.DecideGateTx` 於 `approve` 分支呼叫 `checkGateTargetDrift` 前先執行 `s.gateRepo.LockTargetForDecision(ctx, gd.TargetAggregateType(), gd.TargetAggregateID())`，確保目標重驗至寫入 `GateDecisionActivated`／`GateExpired` 與投影更新期間維持交易原子互斥。
  - 新增 `TestP2_R4B2_ConcurrentDecisionNodeDriftSerializedByLock` 與 `TestP2_R4B2_ConcurrentRoleGrantDriftSerializedByLock`，使用獨立 `TxManager.WithinTx` 交易（Tx B）預先持鎖並確認 HTTP 簽核交易（Tx A）實際阻塞於對應資料表鎖後，再完成目標版本／`revocation_epoch` 更新並提交，驗證 Tx A 解除阻塞後正確偵測漂移、標記 `expired`、僅寫入 1 筆 `GateExpired` 且不寫入 `GateDecisionActivated`，並回傳 HTTP 409。
- **R4-S1（`backend/internal/application/gate/service_test.go`、`adapters/httpapi/p2_auth_gate_regression_test.go`）**：將 `TestResolveExcludedAuthors_CollectsProposerAndLastModifierWithAgentOwnerResolution` 與 `TestP2_R3B2_GateSoDExcludesOriginalProposerAndLastModifier` 中「原始提案 Agent 之人類 owner」、「最後修改者」及「節點 `OwnerUserID`」設為三位互異使用者，獨立驗證移除 `OwnerUserID` 重疊後仍正確解析並排除原始提案事件之 Agent 人類 owner。
- **R4-S2（`backend/internal/adapters/httpapi/p2_auth_gate_regression_test.go`）**：強化 `TestP2_R3B3_DecideGateTargetDriftExpiresGateAndReturns409` 的 409 冪等重放驗證，完整比對重放之 HTTP 409、`Content-Type`（`application/problem+json`）、`ETag`、回應 JSON body（`code == "GATE_TARGET_DRIFTED"`、`gate_state == "expired"`），並透過 `assertGateExpiredOnlyOnce` 驗證 `events` 中 `GateExpired` 恰好僅 1 筆且無 `GateDecisionActivated`。

## 2. 已驗證／未驗證
- **已驗證**：
  - `git diff --quiet origin/feat/stage1-mvp -- backend/internal/adapters/httpapi/problem.go` → exit 0。
  - `gofmt -l backend` 無輸出；`grep -rn "golang-jwt\|internal/adapters" backend/internal/application backend/internal/domain` 無輸出；`git status --porcelain --untracked-files=all` 無輸出。
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過，受測 SHA：`bd9c40668e92cc9a1649d369ff20e2a0d170b4a5`）。
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S01_1 S1MVP_S01_2 S1MVP_S01_3 S1MVP_S01_4 S1MVP_S03_1 S1MVP_S03_2 S1MVP_S03_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p2.md` → exit 3（7 案全過，測試指令 exit 0，JUnit 54 筆 0 失敗／錯誤／跳過，受測 SHA：`bd9c40668e92cc9a1649d369ff20e2a0d170b4a5`，執行目錄 `.scratch/ac-runs/be24c266`）。
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P3–P5 尚未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交 `acceptance-run-p2.md` 與 `handoff-p2.md`。
2. 整合者依草案 4.4 派發第 5 輪唯讀審查者對 `bd9c40668e92cc9a1649d369ff20e2a0d170b4a5` 進行審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：本機測試 PostgreSQL 16 連線字串，預設由 `backend/internal/testutil/pgtest.go` 連線 `127.0.0.1:54329` 並為每個測試自動建立與清理獨立 schema。
- `MOCK_EMAIL_ALIASES`（選填）：`alias=canonical` 逗號分隔映射，供 `adapters/directory.ParseEmailAliases` 與 `postgres.WithEmailAliases` 映射真實測試信箱至假目錄帳號。
- `DEV_MOCK_LOGIN` / `APP_ENV`：`POST /api/v1/auth/dev-login` 僅在 `DEV_MOCK_LOGIN=true` 且 `APP_ENV != production` 時啟用。
