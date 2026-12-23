# 交接紀錄：stage1-mvp-p1-eventstore

- **一句話結論**：通過；P1 EventStore 雜湊鏈、樂觀鎖、冪等快取與 DecisionNode 富聚合根已完成實作並通過 `go test -race` 及 `ac_trace.py`（SHA：`0bff942fa92d97d996f90e70441ab09cb60e3704`）。
- **關鍵事實（最多 5 行）**：
  1. 實作範圍涵蓋 `backend/internal/domain/decision/{aggregate,events,aggregate_test}.go`、`application/decision/service.go`、`adapters/postgres/{eventstore,decision_repo}.go`、`adapters/httpapi/{problem,decision_handler,p1_eventstore_test}.go` 與 `docs/acceptance/stage1-mvp.tests.md`。
  2. 紅燈證據已記錄於 `/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p1.md`（紅燈 commit `51787fa5ef06e043d66415c71868bfe21330f27a`，三案皆為真實斷言失敗）。
  3. 實測 `go vet ./... && go test -race -count=1 ./...` 通過，且 `ac_trace.py --run --cases S1MVP_S02_1 S1MVP_S02_2 S1MVP_S02_3` 回傳結束碼 `3`（報告：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p1.md`）。
  4. 關鍵決策：`Append` 與 `VerifyHashChain` 皆先以 `UseNumber()` + `SetEscapeHTML(false)` 重建 canonical JSON，避免 PostgreSQL `JSONB` 重新格式化空白或鍵順序造成雜湊／冪等比對漂移。
  5. 下一步：整合者依草案 4.4 派發唯讀審查者審查 `0bff942fa92d97d996f90e70441ab09cb60e3704`，並於整合紀錄分支 commit 紀錄檔。

- **目前狀態**：待審查（分支：`feat/stage1-mvp-p1-eventstore`，最新 SHA：`0bff942fa92d97d996f90e70441ab09cb60e3704`）
- **基準起點**：`stage1-mvp-base-v1`（`217f1102fbb4d2e91b9d13e967b85ecb7896c852`）
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 審查／免審紀錄 `待審查`

## 1. 已做的決定
- **Canonical JSON 一致化**：`EventStore.Append`、`VerifyHashChain` 與 `DecisionHandler` 冪等回應重放皆對 JSON 進行確定性序列化（`json.Decoder.UseNumber()` 搭配 `json.Encoder` 排序鍵值且關閉 HTML 跳脫），確保寫入與讀回 PostgreSQL `JSONB` 後的 SHA-256 雜湊及重放回應位元組完全一致。
- **交易彈性設計**：`EventStore` 與 `DecisionRepository` 均透過 `pgxdb.Executor(ctx, pool)` 加入 `TxManager.WithinTx`；若呼叫端未在交易中直接呼叫 `EventStore.Append`，內部會自動開啟短交易保護 `audit_chain_head ... FOR UPDATE` 鎖定與回滾零跳號。
- **可注入 PrincipalResolver**：HTTP 端點使用可注入 `PrincipalResolver` 介面（預設從 context 讀取 `identity.Principal`），並於查詢 `IdempotencyStore` 前先行驗證 Principal 與 BU 權限，預留 P2 無縫接入真實 JWT/OIDC 中介層。

## 2. 已驗證／未驗證
- **已驗證**：
  - `cd backend && go vet ./... && go test -race -count=1 ./...` → 通過（受測 SHA：`0bff942fa92d97d996f90e70441ab09cb60e3704`）
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S02_1 S1MVP_S02_2 S1MVP_S02_3 --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p1.md ...` → 通過，結束碼 `3`（受測 SHA：`0bff942fa92d97d996f90e70441ab09cb60e3704`；報告：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p1.md`）
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ 尚餘 P2–P5 案例未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者將 `records` worktree 的 `red-p1.md`、`acceptance-run-p1.md`、`handoff-p1.md` 提交至 `workflow-records` 分支。
2. 整合者執行 `invoke-reviewer.sh` 對 `0bff942fa92d97d996f90e70441ab09cb60e3704` 進行 4.4 獨立唯讀審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填，預設 `postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable`）：測試 PostgreSQL 16 連線字串，由 `testutil.NewTestDB(t)` 自動建立並清理隔離 schema。
- `PATH` 需包含 `/opt/homebrew/bin` 以使用 Go 工具鏈。
