# 交接紀錄：simplify-flexibility-refactor-p1-txkit-decision

- **一句話結論**：通過 — 已建立 `application/txkit`、完成 `application/decision` 拆檔與過渡相容、新增 `testutil/memstores.go` 並通過 M1 全部 8 項驗收指令，已推送至 `origin/feat/simplify-flexibility-refactor-p1-txkit-decision`（HEAD：`83343d1fb53369f55537b0f466c1490a983e5cb7`）。
- **關鍵事實（最多 5 行）**：
  1. 新增 `backend/internal/application/txkit/txkit.go`（317 行）與 `txkit_test.go`（382 行），只依賴 stdlib、`google/uuid`、`go-ddd-core`、`ports/auditstore`，提供 `IdempotentExecutor`、`ExecuteIdempotent`、`WithinTxValue[T]`、`WrapConflict`、`ParseIfMatchVersion`、`ParseIdempotencyUUID`、`AppendAggregateEvents`、`CanonicalJSON`。
  2. 拆分 `backend/internal/application/decision/service.go`（793 行 → 6 檔各 89–189 行：`service.go` 135、`node_commands.go` 189、`edge_commands.go` 99、`stale_propagator.go` 91、`queries.go` 94、`events.go` 89），透過型別別名與嵌入 `txkit.IdempotentExecutor` 零破壞保留 `httpapi`／`agentbridge` 呼叫介面。
  3. 新增執行緒安全且支援交易快照回滾之 `backend/internal/testutil/memstores.go`（455 行）與 `memstores_test.go`（156 行），不依賴 `internal/application` 或 `internal/adapters`。
  4. 實測驗證：`bash scripts/verify-phase.sh` exit 0、`SKIP_PLAYWRIGHT=1 bash scripts/run-acceptance-tests.sh` exit 0、單包 `-race` 與依賴／行數／重複符號／基線檢查全過。
  5. 下一步：整合者提交 `-records` worktree 異動後，呼叫獨立唯讀審查者審查 `83343d1fb53369f55537b0f466c1490a983e5cb7`（基準 `f9bbe1cce2c16025dbaf834793e096275111766c`）。

- **目前狀態**：待審查（分支：`feat/simplify-flexibility-refactor-p1-txkit-decision`，最新 SHA：`83343d1fb53369f55537b0f466c1490a983e5cb7`）
- **基準起點**：`simplify-flexibility-refactor-base-v1`（`f9bbe1cce2c16025dbaf834793e096275111766c`）
- **相關連結**：規劃書 `simplify-flexibility-refactor-plan-v1` ｜ 票單 `simplify-flexibility-refactor-plan-v1`

## 1. 已做的決定
- **`txkit` 依賴最小化與過渡相容**：`AppendEventsParams` 透過 `Base auditstore.AppendInput` 承接 `Actor` 與聚合中繼欄位，使 `txkit` 僅依賴 stdlib、`google/uuid`、`go-ddd-core` 與 `internal/ports/auditstore`（無額外 domain 直接相依）。`decision.Service` 嵌入 `txkit.IdempotentExecutor` 並宣告 `IdempotentActionResult`/`IdempotentReplayResult` 型別別名，讓 `httpapi` 與 `agentbridge` 無須修改即維持相容編譯，同時使 `decision` 內零重複 `ExecuteIdempotent` 函式定義。
- **`CanonicalJSON` 與 `postgres/eventstore.go` 對齊**：完整沿用 `TrimSpace` 空值回 `{}`、`json.NewDecoder` + `UseNumber()` + 尾隨 token 檢查、`SetEscapeHTML(false)` 編碼並去尾換行，並以黃金差分測試驗證與 `eventstore.go` 原實作逐位元組一致。
- **`testutil/memstores.go` 交易快照回滾**：`MemTxManager` 透過 `RollbackTarget`（`Snapshot() func()`）在 `WithinTx` 失敗時還原 `MemEventStore`、`MemIdemStore`、`MemDecisionRepo`、`MemGateRepo` 狀態，且無鎖跨過使用者回呼以維持 `-race` 安全與無死鎖。

## 2. 已驗證／未驗證
- **已驗證**（受測 SHA：`83343d1fb53369f55537b0f466c1490a983e5cb7`）：
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt -l` 無未格式化檔案、`go vet ./...`、`go test -race -count=1 ./...` 含 Postgres 16 與 Docker E2E 全過）
  - `(cd backend && go test -race -count=1 ./internal/application/txkit/... ./internal/application/decision/... ./internal/testutil/...)` → exit 0
  - `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/application/... | grep -q '/internal/adapters')` → exit 0
  - `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/testutil/... | grep -Eq '/internal/(application|adapters)')` → exit 0
  - `find backend/internal/application/decision backend/internal/application/txkit -name '*.go' ! -name '*_test.go' | xargs wc -l | awk '$2!="total" && $1>700 {print; bad=1} END{exit bad}'` → exit 0（各檔 89–317 行）
  - `test "$(grep -rn 'func (.*) ExecuteIdempotent\|func ExecuteIdempotent' backend/internal/application/decision --include='*.go' | grep -v _test.go | wc -l | tr -d ' ')" = "0"` → exit 0
  - `grep -cE '^(PROD_LINES|TEST_LINES|TEST_COUNT)=[0-9]+$' .scratch/simplify-baseline/baseline.md | grep -qx 3` → exit 0
  - `mkdir -p .scratch/tmp .scratch/junit && TMPDIR="$PWD/.scratch/tmp" SKIP_PLAYWRIGHT=1 bash scripts/run-acceptance-tests.sh .scratch/junit && rm -rf .scratch/junit .scratch/tmp` → exit 0
- **未驗證**：
  - Playwright 瀏覽器 E2E（依 M1 驗收指令使用 `SKIP_PLAYWRIGHT=1`，本階段未修改 `frontend/`）
  - `ac_trace.py --verify-chain`／`--run --regression`（留待整合／回歸階段執行）

## 3. 下一步
1. 整合者於 `ai-sdlc-team-platform-records` 提交 `simplify-flexibility-refactor/handoff-p1.md`。
2. 整合者依草案 4.4 啟動獨立唯讀審查者審查 `83343d1fb53369f55537b0f466c1490a983e5cb7`。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 測試 PostgreSQL 16：`127.0.0.1:54329`（`backend/internal/testutil/pgtest.go` 預設連線 `TEST_DATABASE_URL`）。
- 執行 Go／Git 指令需帶入 `PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`。
