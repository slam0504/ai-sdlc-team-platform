# 交接紀錄：simplify-flexibility-refactor-p1-txkit-decision

- **一句話結論**：通過（R2）— 已同步 `origin/feat/simplify-flexibility-refactor`（`921fc39`）、完成泛型 `txkit.ExecuteIdempotent[T]` 與 `ParseStrictUUID`、`MemTxManager` 交易序列化鎖與深拷貝隔離，並通過 M1 R2 全部 9 項驗收（含 Go 137 案與 Playwright 7 案全綠），已推送至 `origin/feat/simplify-flexibility-refactor-p1-txkit-decision`（HEAD：`84aa72e22136f5d5827f040283db10a20268fe0b`）。
- **關鍵事實（最多 5 行）**：
  1. 同步整合分支：`git merge --no-edit origin/feat/simplify-flexibility-refactor` 合併 `921fc39`（於 `9bd1357`），確認 `.scratch/simplify-baseline/baseline.md` 已含 `parseIfMatchVersion: 1` 且 `docs/plan/simplify-flexibility-refactor-plan.md` 允許 `backend/internal/testutil/memstores*.go`。
  2. 泛型契約修正（`txkit.go` 404 行、`txkit_test.go` 542 行）：新增 `TypedActionResult[T]`、`TypedReplayResult[T]` 與 `ExecuteIdempotent[T any]`（一般型別 JSON 編解碼、`json.RawMessage` 保留原始 bytes 不重排），既有 `IdempotentExecutor.ExecuteIdempotent` 委派至 `ExecuteIdempotent[json.RawMessage]` 零重複邏輯；另保留 `ParseIdempotencyUUID`（HTTP）並新增 `ParseStrictUUID`（MCP 36 字元 regex）。
  3. 記憶體交易隔離與深拷貝（`memstores.go` 604 行、`memstores_test.go` 345 行）：`MemTxManager` 新增 `txMu` 序列化鎖（鎖序 `txMu -> store.mu`），於 `Snapshot`/`Restore`、`Upsert*`/`Append`/`Save`、`Get*`/`List*` 全面套用深拷貝（含 `cloneAnyMap` 遞迴深拷貝），補齊 `TestMemTxManager_ConcurrentFailureDoesNotClobberCommittedTx` 與 `TestMemTxManager_RollbackRestoresMutatedSlicesAndMaps`。
  4. 完整實測通過：`verify-phase.sh` exit 0、`run-acceptance-tests.sh`（未設 `SKIP_PLAYWRIGHT=1`，於 `frontend/` 執行 `npm ci && npm run build` 後實跑）產出 `go-junit.xml`（`tests=137 failures=0 errors=0 skipped=0`）與 `playwright-junit.xml`（`tests=7 failures=0 errors=0 skipped=0`），詳細摘要位於 `/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/m1-r2-verify.log`。
  5. 靜態與工作樹檢查全過：單包 `-race`、架構相依、單檔 `<=700` 行、`decision` 內 `ExecuteIdempotent` 定義數 `0`、`baseline.md` 指標、`git status --porcelain` 完全乾淨。

- **目前狀態**：待審查 R2（分支：`feat/simplify-flexibility-refactor-p1-txkit-decision`，最新 SHA：`84aa72e22136f5d5827f040283db10a20268fe0b`）
- **基準起點**：`simplify-flexibility-refactor-base-v1`（`f9bbe1cce2c16025dbaf834793e096275111766c`，並已合併 `origin/feat/simplify-flexibility-refactor` `921fc39`）
- **相關連結**：規劃書 `simplify-flexibility-refactor-plan-v1` ｜ 票單 `simplify-flexibility-refactor-plan-v1`

## 1. R2 修正摘要與已做的決定
- **`ExecuteIdempotent[T any]` 泛型實作與過渡零重複**：
  - `backend/internal/application/txkit/txkit.go` 定義 `TypedActionResult[T any]`、`TypedReplayResult[T any]` 與頂層泛型函式 `ExecuteIdempotent[T any]`；透過 `encodeIdempotentResponse[T]`／`decodeIdempotentResponse[T]` 對一般可 JSON 序列化型別執行 `json.Marshal`/`json.Unmarshal`，對 `json.RawMessage` 則以 `slices.Clone` 直接保留原始 bytes 不重排。
  - `IdempotentExecutor.ExecuteIdempotent` 維持既有 `IdempotentActionResult`/`IdempotentReplayResult` 簽章供 `decision.Service` 過渡嵌入，內部直接委派 `ExecuteIdempotent[json.RawMessage]`。
  - 保留 `ParseIdempotencyUUID`（`uuid.Parse`，HTTP 契約）並新增 `ParseStrictUUID`（`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`，MCP 契約）。
- **`MemTxManager` 交易序列化與全面深拷貝**：
  - `MemTxManager` 持有 `txMu sync.Mutex`，`WithinTx` 於整個 `Snapshot() -> fn(ctx) -> restore()` 期間持有 `txMu`，維持單一鎖序 `txMu -> 各 store.mu`，徹底避免併發失敗交易回滾覆寫已提交交易。
  - 新增 `cloneEventEnvelope`、`cloneEventEnvelopes`、`cloneIdempotencyRecord`、`cloneIdemMap`、`cloneDecisionNodeView`、`cloneNodeMap`、`cloneGateDecisionView`、`cloneGateMap`、`cloneAnyMap`/`cloneAnyValue`（支援 `map[string]any` 與任意 nested slice/map），覆蓋所有 `Snapshot`、`restore`、寫入與讀取回傳路徑。
- **完整含 Playwright 驗收**：
  - 於 `frontend/` 執行 `npm ci && npm run build`（產出 `.gitignore` 內之 `node_modules/` 與 `dist/`），隨後以絕對 JUnit 路徑執行 `scripts/run-acceptance-tests.sh`，確認同時產出 `go-junit.xml` 與 `playwright-junit.xml` 且零失敗零跳過。

## 2. 已驗證／未驗證
- **已驗證**（受測 SHA：`84aa72e22136f5d5827f040283db10a20268fe0b` 對應檔案狀態，`git status --porcelain` 無待提交異動）：
  1. `bash scripts/verify-phase.sh` → exit 0（`gofmt -l` 無輸出、`go vet ./...`、`go test -race -count=1 ./...` 含 Postgres 16 與 Docker E2E 全過）
  2. `(cd backend && go test -race -count=1 ./internal/application/txkit/... ./internal/application/decision/... ./internal/testutil/...)` → exit 0
  3. `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/application/... | grep -q '/internal/adapters')` → exit 0
  4. `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/testutil/... | grep -Eq '/internal/(application|adapters)')` → exit 0
  5. `find backend/internal/application/decision backend/internal/application/txkit -name '*.go' ! -name '*_test.go' | xargs wc -l | awk '$2!="total" && $1>700 {print; bad=1} END{exit bad}'` → exit 0（`txkit.go` 404 行、`decision/*.go` 89–189 行）
  6. `test "$(grep -rn 'func (.*) ExecuteIdempotent\|func ExecuteIdempotent' backend/internal/application/decision --include='*.go' | grep -v _test.go | wc -l | tr -d ' ')" = "0"` → exit 0
  7. `grep -cE '^(PROD_LINES|TEST_LINES|TEST_COUNT)=[0-9]+$' .scratch/simplify-baseline/baseline.md | grep -qx 3 && grep -q 'parseIfMatchVersion' .scratch/simplify-baseline/baseline.md` → exit 0
  8. `mkdir -p .scratch/tmp .scratch/junit && TMPDIR="$PWD/.scratch/tmp" bash scripts/run-acceptance-tests.sh "$PWD/.scratch/junit" && rm -rf .scratch/junit .scratch/tmp` → exit 0（`go-junit.xml`: `tests=137 failures=0 errors=0 skipped=0`；`playwright-junit.xml`: `tests=7 failures=0 errors=0 skipped=0`；彙整記錄：`/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/m1-r2-verify.log`）
  9. `git status --porcelain` → exit 0（空輸出，工作樹完全乾淨）
- **未驗證**：
  - `ac_trace.py --verify-chain`／`--run --regression`（留待整合／回歸階段執行）

## 3. 下一步
1. 整合者於 `ai-sdlc-team-platform-records` 提交 `simplify-flexibility-refactor/handoff-p1.md`。
2. 整合者啟動 R2 獨立唯讀審查者與稽核者審查 `84aa72e22136f5d5827f040283db10a20268fe0b`。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 測試 PostgreSQL 16：`127.0.0.1:54329`（`backend/internal/testutil/pgtest.go` 預設連線 `TEST_DATABASE_URL`）。
- 執行 Go／Git／Node 指令需帶入 `PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`。
