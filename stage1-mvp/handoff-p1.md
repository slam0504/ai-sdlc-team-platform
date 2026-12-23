# 交接紀錄：stage1-mvp-p1-eventstore

- **一句話結論**：R3 修正完成待複審；已同步整合分支並逐項修畢 B7–B9 與 S7–S9（SHA：`8a4c67896defe8d612253a8aaa3be537da72d732`），`bash scripts/verify-phase.sh` exit 0、`ac_trace.py --run --cases` exit 3，並已推送至 `origin/feat/stage1-mvp-p1-eventstore`。
- **關鍵事實（最多 5 行）**：
  1. B7–B9 修正：寫入授權引入 `canWriteDecision` 強制 default-deny（禁止 `auditor` 及僅具系統／空角色之人類或 Agent 寫入）；`POST .../low-risk-transitions` 強制必填且非終態之 `from_lifecycle_state`，依 `(action, from_lifecycle_state)` 嚴格檢核角色並於應用層比對實際節點狀態；新增 `validateStrictJSONObject` 拒絕大小寫重複鍵並以強型別解碼重編碼之 canonical JSON 計算冪等指紋。
  2. S7–S9 修正：`IdempotencyStore.Save` 於交易鎖內先行清理同鍵已過期紀錄（`expires_at <= NOW()`）同時保留未過期純 `INSERT` 不覆寫保證；`VerifyHashChain` 一律向 `s.pool` 開啟 `RepeatableRead + ReadOnly` 快照交易；`translateProblem` 對所有 HTTP `>= 500` 之 `errorsx.Error` 一律遮蔽為 `"internal server error"`。
  3. 實測驗證：`bash scripts/verify-phase.sh` 通過（exit 0：`gofmt -l backend` 無輸出、`go vet ./...` 與 `go test -race -count=1 ./...` 全過）；`ac_trace.py --run --cases S1MVP_S02_1 S1MVP_S02_2 S1MVP_S02_3` 回傳結束碼 `3`（JUnit 共 22 測試全過：`httpapi` 14、`postgres` 5、`domain/decision` 3；報告：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p1.md`）。
  4. 紅燈後測試補充：`p1_eventstore_test.go` 僅於 `S1MVP_S02_3` 前置轉移補齊必填之 `from_lifecycle_state`（未削弱任何斷言），並於 `decision_regression_test.go` 與 `eventstore_test.go` 補齊 B7–B9 與 S7–S9 回歸測試。
  5. 下一步：整合者將 `records` worktree 異動提交並依草案 4.4 派發第 3 輪唯讀審查者複審 `8a4c67896defe8d612253a8aaa3be537da72d732`。

- **目前狀態**：待第 3 輪審查（分支：`feat/stage1-mvp-p1-eventstore`，最新 SHA：`8a4c67896defe8d612253a8aaa3be537da72d732`）
- **基準起點**：`stage1-mvp-base-v1`（`217f1102fbb4d2e91b9d13e967b85ecb7896c852`，已 merge `origin/feat/stage1-mvp`）
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 審查紀錄 `review-p1-r2.md`

## 1. 已做的決定
- **寫入權限上限（B7）**：`authenticateAndAuthorizeWrite` 統一檢查 `canWriteDecision(p)`，禁止人類或 Agent 擁有者帶 `auditor` 角色，且必須持有 `{seller, builder, operations, bu_owner}` 至少一項業務寫入角色，方能進入 `handleWriteWithIdempotency`。
- **低風險轉移來源狀態與角色嚴格綁定（B8）**：`authorizeLowRiskTransition` 強制驗證 `from_lifecycle_state` 非空且符合該 `decision_action` 的合法非終態來源集合（`keep`: `Stale`/`LikelyOverturned`；`update`: `Stale`；`drop`: `Stale`/`LikelyOverturned`；`mark_stale`/`mark_likely_overturned`: `Active`），省略 `actor_role` 時亦須持有該 `(action, fromState)` 嚴格集合內角色；`Service.TransitionLowRiskTx` 並驗證 `cmd.FromState` 與節點實際狀態一致。
- **JSON 歧義拒絕與指紋對齊（B9）**：`validateStrictJSONObject` 以 `json.NewDecoder` token 遍歷所有物件層級，若出現重複鍵或僅大小寫不同之鍵（如 `title`/`Title`）立即回 HTTP 400；通過後以 `DisallowUnknownFields()` 解碼至強型別結構並重新 marshal 為 canonical JSON 計算 SHA-256 指紋。
- **過期回收、一致快照與 5xx 遮蔽（S7/S8/S9）**：`IdempotencyStore.Save` 先刪除同作用域過期列再純 `INSERT`；`VerifyHashChain` 永遠向 `s.pool` 啟用 `RepeatableRead + ReadOnly` 獨立快照交易；`problem.go` 將所有 HTTP `>= 500` 之 `errorsx.Error` detail 固定為 `"internal server error"`。

## 2. 已驗證／未驗證
- **已驗證**：
  - `grep -rn "internal/adapters" backend/internal/application backend/internal/domain` → 無輸出（零違規依賴）
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt -l backend` 空輸出、`go vet ./...`、`go test -race -count=1 ./...` 通過，受測 SHA：`8a4c67896defe8d612253a8aaa3be537da72d732`）
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S02_1 S1MVP_S02_2 S1MVP_S02_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p1.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p1.md` → exit 3（指定 3 案全過、測試指令 exit 0、JUnit 22 測試 0 失敗；受測 SHA：`8a4c67896defe8d612253a8aaa3be537da72d732`）
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ 尚餘 P2–P5 案例未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交更新後的 `acceptance-run-p1.md` 與 `handoff-p1.md`。
2. 整合者依草案 4.4 呼叫 `invoke-reviewer.sh` 對 `8a4c67896defe8d612253a8aaa3be537da72d732` 進行第 3 輪唯讀審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：測試 PostgreSQL 16 連線字串；未設定時由 `backend/internal/testutil/pgtest.go` 使用該檔定義之本機測試預設值，並為每個測試自動建立與清理獨立 schema。
- `PATH` 需包含 `/opt/homebrew/bin` 以使用 Go 工具鏈。
