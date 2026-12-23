# 交接紀錄：stage1-mvp-p1-eventstore

- **一句話結論**：R2 修正完成待複審；已同步整合分支並逐項修畢 B1–B6 與 S1–S6（SHA：`c2ebca4001437c86b3b1a14593add6700319a1a3`），`go vet ./...`、`go test -race -count=1 ./...` 與 `ac_trace.py --run --cases` 皆通過；`scripts/verify-phase.sh` 因基準分支原有 4 個非 P1 檔案未 `gofmt` 而擋下，待整合者於整合分支處理。
- **關鍵事實（最多 5 行）**：
  1. B1–B6 修正：`ExecuteIdempotent` 單一 `WithinTx`（`LockScope` advisory lock → `Get` → 業務寫入 → 純 `INSERT` `Save`）；`application/decision` 改注入 `idgen.Generator` 零 `adapters` 依賴；單一 EventID 貫穿信封與 payload；`occurred_at` UTC 微秒正規化納入 `computeEventHash`；寫入端點完成角色授權（含 `auditor` 阻擋與 `low-risk-transitions` 分流、人類與 Agent 冪等鍵隔離）後才查詢冪等快取。
  2. S1–S6 修正：`VerifyHashChain` 採 `RepeatableRead + ReadOnly` 快照交易；`S1MVP_S02_1` 強化斷言 SQLSTATE `42501`＋`append-only` 及信封/payload `event_id` 一致；`ConcurrencyConflictError` 於 Application 邊界轉為 `errorsx.Error`；500 固定回傳 `"internal server error"`；拒絕 >1 MiB 與尾端多餘 JSON token；P1 檔案皆已 `gofmt` 並移除交接紀錄連線字串密碼。
  3. 實測驗證：`cd backend && go vet ./... && go test -race -count=1 ./...` 全數通過（`httpapi` 10 測試、`postgres` 3 測試、`domain/decision` 3 測試）；`ac_trace.py --run --cases S1MVP_S02_1 S1MVP_S02_2 S1MVP_S02_3` 回傳結束碼 `3`（報告：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p1.md`）。
  4. 試跑擋下觀察：`bash scripts/verify-phase.sh` 於 `gofmt -l backend` 回傳 exit 1，列出 4 個來自 `origin/feat/stage1-mvp` 且不屬 P1 允許範圍的檔案（`domain/agent/types.go`、`domain/collab/types.go`、`domain/gate/types.go`、`ports/auditstore/store.go`）；因嚴守禁止越界修改規定，未於 P1 改動該 4 檔。
  5. 下一步：整合者於 `feat/stage1-mvp` 補齊上述 4 檔 `gofmt` 或依草案 4.4 派發唯讀審查者複審 `c2ebca4001437c86b3b1a14593add6700319a1a3`。

- **目前狀態**：待第 2 輪審查（分支：`feat/stage1-mvp-p1-eventstore`，最新 SHA：`c2ebca4001437c86b3b1a14593add6700319a1a3`）
- **基準起點**：`stage1-mvp-base-v1`（`217f1102fbb4d2e91b9d13e967b85ecb7896c852`，已 merge `origin/feat/stage1-mvp` `fa63fa0226d7a0527a6c6ef65253a6e434e68073`）
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 審查紀錄 `review-p1-r1.md`

## 1. 已做的決定
- **單一交易冪等執行（B1）**：`application/decision.Service.ExecuteIdempotent` 以單次 `txManager.WithinTx` 包住 `LockScope`（`pg_advisory_xact_lock(hashtextextended($1, 0))`）→ `Get` → `*Tx` 業務寫入 → 純 `INSERT` `Save`；`DecisionHandler` 不再另開交易，亦絕不觸發 `pgxdb` 雙層交易。
- **分層依賴與單一 EventID（B2/B3）**：`Service` 改由建構子注入 `eventIDGen`（ULID）與 `entityIDGen`（UUIDv4），完全移除 `internal/adapters` 依賴；每個事件僅產生一次 ULID 同時寫入 `ddd.BaseEvent.ID` 與 `auditstore.AppendInput.EventID`。
- **時間正規化與一致快照（B4/S1）**：`occurred_at` 統一以 `UTC().Truncate(time.Microsecond)` 持久化並以 `2006-01-02T15:04:05.000000Z` 格式納入 `computeEventHash`；`VerifyHashChain` 以單一 `RepeatableRead + ReadOnly` 交易同時讀取 `audit_chain_head` 與 `events`。
- **先授權後查冪等與 HTTP 安全邊界（B6/S3/S4/S5）**：寫入端點先完成 `auditor` 阻擋、角色授權與請求體驗證（拒絕 >1 MiB 與尾端多餘 JSON token），才以區隔人類／Agent 的 `PrincipalUserID`（`principal.UserID` vs `"agent:" + OwnerUserID + ":" + UserID`）查詢冪等快取；`ConcurrencyConflictError` 於 Application 邊界轉為 `errorsx.Error`；未分類 500 固定回傳 `"internal server error"`。

## 2. 已驗證／未驗證
- **已驗證**：
  - `grep -rn "internal/adapters" backend/internal/application backend/internal/domain` → 無輸出（零違規依賴）
  - `cd backend && go vet ./... && go test -race -count=1 ./...` → 通過（受測 SHA：`c2ebca4001437c86b3b1a14593add6700319a1a3`；涵蓋 `httpapi` 10 測試、`postgres` 3 測試、`domain/decision` 3 測試）
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S02_1 S1MVP_S02_2 S1MVP_S02_3 --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p1.md ...` → 通過，結束碼 `3`（受測 SHA：`c2ebca4001437c86b3b1a14593add6700319a1a3`；報告：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p1.md`）
- **未通過／擋下**：
  - `bash scripts/verify-phase.sh` → `gofmt -l` 回傳 exit 1，因 `origin/feat/stage1-mvp` 原有 4 個非 P1 檔案（`backend/internal/domain/agent/types.go`、`backend/internal/domain/collab/types.go`、`backend/internal/domain/gate/types.go`、`backend/internal/ports/auditstore/store.go`）未格式化；所有 P1 範圍內檔案 `gofmt -l` 皆為空。
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ 尚餘 P2–P5 案例未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者評估於 `feat/stage1-mvp` 補齊 4 個共用契約／領域檔之 `gofmt`（並通知 P1 merge 或於 4.6 前處理），再以 `invoke-reviewer.sh` 對最新受審 SHA 進行 4.4 第 2 輪唯讀審查。
2. 整合者將 `records` worktree 更新後的 `acceptance-run-p1.md` 與 `handoff-p1.md` 提交至 `workflow-records` 分支。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：測試 PostgreSQL 16 連線字串；未設定時由 `backend/internal/testutil/pgtest.go` 使用該檔定義之本機測試預設值，並為每個測試自動建立與清理獨立 schema。
- `PATH` 需包含 `/opt/homebrew/bin` 以使用 Go 工具鏈。
