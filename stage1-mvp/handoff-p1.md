# 交接紀錄：stage1-mvp-p1-eventstore

- **一句話結論**：R4 修正完成待複審；已依 `review-p1-r3.md` 修畢 B10 與 S10、S11（SHA：`cddc7f317c6615b6c3a935757480ac621b244da7`），`bash scripts/verify-phase.sh` exit 0、`ac_trace.py --run --cases` exit 3，並已推送至 `origin/feat/stage1-mvp-p1-eventstore`。
- **關鍵事實（最多 5 行）**：
  1. B10 修正：`p1_eventstore_test.go` 之 `S1MVP_S02_3` 終態復活請求補齊 `"from_lifecycle_state": "Stale"`，使請求通過 HTTP 來源狀態與角色檢核抵達 `Service.TransitionLowRiskTx` 與 `DecisionNode.TransitionLowRisk` 終態保護，保留原 422／RFC 9457／事件數不變斷言並新增 `code == "TERMINAL_STATE_IMMUTABLE"` 斷言。
  2. S10 修正：`domain/decision/events.go` 新增 `DecisionNodeMarkedLikelyOverturned`，`DecisionNode.TransitionLowRisk` 補上 `case StateLikelyOverturned:`（僅允許 `StateActive -> StateLikelyOverturned`、允許 `seller`/`operations`/`agent`、要求非空說明並更新狀態與版本），使 HTTP `mark_likely_overturned` 與領域層對齊，並補上領域單元與 HTTP 成功轉移回歸測試。
  3. S11 修正：`decision_regression_test.go` 新增 `TestDecisionIdempotency_ConcurrentReuseOfExpiredKey`，預先直接寫入已過期之 `idempotency_records` 後以 2 個併發 goroutine 重用同一 `Idempotency-Key` 建立節點，驗證僅建立 1 筆節點且同內容回放 201／異內容回 422。
  4. 實測驗證：`bash scripts/verify-phase.sh` 通過（exit 0：`gofmt -l backend` 無輸出、`go vet ./...`、`go test -race -count=1 ./...` 全過）；`ac_trace.py --run --cases S1MVP_S02_1 S1MVP_S02_2 S1MVP_S02_3` 回傳結束碼 `3`（JUnit 共 25 測試全過：`httpapi` 16、`postgres` 5、`domain/decision` 4；報告：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p1.md`）。
  5. 下一步：整合者將 `records` worktree 異動提交並依草案 4.4 派發第 4 輪唯讀審查者複審 `cddc7f317c6615b6c3a935757480ac621b244da7`。

- **目前狀態**：待第 4 輪審查（分支：`feat/stage1-mvp-p1-eventstore`，最新 SHA：`cddc7f317c6615b6c3a935757480ac621b244da7`）
- **基準起點**：`stage1-mvp-base-v1`（`217f1102fbb4d2e91b9d13e967b85ecb7896c852`，已 merge `origin/feat/stage1-mvp`）
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 審查紀錄 `review-p1-r3.md`

## 1. 已做的決定
- **寫入權限上限（B7）**：`authenticateAndAuthorizeWrite` 統一檢查 `canWriteDecision(p)`，禁止人類或 Agent 擁有者帶 `auditor` 角色，且必須持有 `{seller, builder, operations, bu_owner}` 至少一項業務寫入角色，方能進入 `handleWriteWithIdempotency`。
- **低風險轉移來源狀態與角色嚴格綁定（B8／B10）**：`authorizeLowRiskTransition` 強制驗證 `from_lifecycle_state` 非空且符合該 `decision_action` 的合法非終態來源集合；`S1MVP_S02_3` 終態復活請求補上 `from_lifecycle_state="Stale"` 確保貫穿應用層與領域層終態保護並驗證 `code == "TERMINAL_STATE_IMMUTABLE"`，獨立的缺少來源狀態回歸測試保留於 `decision_regression_test.go`。
- **JSON 歧義拒絕與指紋對齊（B9）**：`validateStrictJSONObject` 拒絕重複鍵及僅大小寫不同之鍵；通過後以 `DisallowUnknownFields()` 解碼至強型別結構並重新 marshal 為 canonical JSON 計算 SHA-256 指紋。
- **LikelyOverturned 領域對齊（S10）**：`DecisionNode.TransitionLowRisk` 新增 `case StateLikelyOverturned:`，對齊 `decision_handler.go` 的 `mark_likely_overturned`（來源 `Active`、角色 `seller`/`operations`/`agent`、非空說明），記錄 `DecisionNodeMarkedLikelyOverturned` 並遞增版本。
- **過期冪等鍵回收與併發驗證（S7／S11）**：`IdempotencyStore.Save` 先刪除同作用域過期列再純 `INSERT`；新增 `TestDecisionIdempotency_ConcurrentReuseOfExpiredKey` 驗證過期鍵併發同內容與異內容情境。
- **一致快照與 5xx 遮蔽（S8／S9）**：`VerifyHashChain` 永遠向 `s.pool` 啟用 `RepeatableRead + ReadOnly` 獨立快照交易；`problem.go` 將所有 HTTP `>= 500` 之 `errorsx.Error` detail 固定為 `"internal server error"`。

## 2. 已驗證／未驗證
- **已驗證**：
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt -l backend` 空輸出、`go vet ./...`、`go test -race -count=1 ./...` 通過，受測 SHA：`cddc7f317c6615b6c3a935757480ac621b244da7`）
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S02_1 S1MVP_S02_2 S1MVP_S02_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p1.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p1.md` → exit 3（指定 3 案全過、測試指令 exit 0、JUnit 25 測試 0 失敗，執行目錄 `.scratch/ac-runs/32718f7e`；受測 SHA：`cddc7f317c6615b6c3a935757480ac621b244da7`）
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ 尚餘 P2–P5 案例未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交更新後的 `acceptance-run-p1.md` 與 `handoff-p1.md`。
2. 整合者依草案 4.4 呼叫 `invoke-reviewer.sh` 對 `cddc7f317c6615b6c3a935757480ac621b244da7` 進行第 4 輪唯讀審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：測試 PostgreSQL 16 連線字串；未設定時由 `backend/internal/testutil/pgtest.go` 使用該檔定義之本機測試預設值，並為每個測試自動建立與清理獨立 schema。
- `PATH` 需包含 `/opt/homebrew/bin` 以使用 Go 工具鏈。
