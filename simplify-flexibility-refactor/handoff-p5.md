R1 實作與自驗完成，待獨立審查

# 交接紀錄：simplify-flexibility-refactor-p5-gate-agentbridge

- **一句話結論**：R1 實作與自驗完成，待獨立審查（受審 HEAD SHA：`deccc4694b62d5d160119462af6dfc550e7ef28b`），已推送至 `origin/feat/simplify-flexibility-refactor-p5-gate-agentbridge`。
- **關鍵事實（最多 5 行）**：
  1. **巨檔拆解（全檔 ≤ 330 行，遠低於 700 上限）**：`application/gate/service.go`（1,044→6 檔：`service.go` 132、`lifecycle.go` 260、`queries.go` 77、`sod_resolver.go` 128、`target_resolver.go` 330、`events_mapper.go` 169）；`application/agentbridge/service.go`（1,986→11 檔：`service.go` 79、`dto.go` 223、`profile_handoff.go` 221、`mcp_read.go` 125、`mcp_write_spec.go` 237、`mcp_write_goal.go` 160、`mcp_write_evidence.go` 242、`mcp_write_gate.go` 267、`acl_authz.go` 221、`taskrun_store.go` 175、`mappers.go` 227）；`cmd/server/main.go`（446→4 檔：`main.go` 85、`config.go` 159、`wire.go` 182、`health_handler.go` 56）。
  2. **去重與 M1/M2 契約接入**：`gate` 嵌入 `txkit.IdempotentExecutor` 並提供 `IdempotentActionResult`/`IdempotentReplayResult` 型別別名保留 `httpapi/gate_handler.go` 相容、改用 `txkit.AppendAggregateEvents`/`txkit.WrapConflict` 與 `gate.IsCompatibleGateTarget`；`agentbridge` 全面改用 `txkit.ExecuteIdempotent[T]`、`txkit.ParseIfMatchVersion`、`txkit.ParseStrictUUID`、`txkit.WrapConflict`、`txkit.CanonicalJSON`、`collab.HasReadableBusinessRole` 與 `decision.EdgeType.Semantic()`；`decision/stale_propagator.go` `downstreamTargetForEdge` 改接 `edge.EdgeType.Semantic()`；`cmd/server` 移除 `platform.New*` 薄轉發改用 `go-ddd-adapters`。
  3. **M2 Seam 預設實作與獨立驗證**：`gate/target_resolver.go` 實作 `ports/gate.TargetResolver`（維持 `LockTargetForDecision` 鎖序與鎖齊後重取 `now`），`agentbridge/taskrun_store.go` 實作 `ports/agentbridge.TaskRunStore`（維持先驗權與 ACL 再進入冪等）；新增 `gate/seam_test.go`（`TestTargetResolverSeam_SwapsTargetHandlingWithoutCoreChanges`）與 `agentbridge/seam_test.go`（`TestEventBackedTaskRunStore_LifecycleAndGuards`、`TestTaskRunStoreSeam_SwapsStorageWithoutModifyingMCPWriteFlow`）全過。
  4. **全量驗收通過**：在最新 SHA `deccc4694b62d5d160119462af6dfc550e7ef28b` 通過 `verify-phase.sh`、定向與安全回歸測試（`TestP4_B1_*`、`TestP2_R5B1*`、`TestP2_R4B2*`）、Clean Architecture/行數/去重/薄轉發靜態檢查、`frontend` `npm ci && npm run build` 及完整 `run-acceptance-tests.sh`（Go 152 tests + Playwright 8 tests，合計 160 案 0 failures / 0 errors / 0 skipped）。
  5. **驗證紀錄與工作區狀態**：JUnit XML 保留於 `/Users/eason/playground/project/ai-sdlc-team-platform-p5/.scratch/m5-junit/`（`go-junit.xml` + `playwright-junit.xml`），綁定 SHA 摘要寫入 `/Users/eason/playground/project/ai-sdlc-team-platform-p5/.scratch/m5-r1-verify.log`，`git status --porcelain` 完全乾淨。

- **目前狀態**：R1 實作與自驗完成，待獨立審查（分支：`feat/simplify-flexibility-refactor-p5-gate-agentbridge`，HEAD：`deccc4694b62d5d160119462af6dfc550e7ef28b`）
- **基準起點**：`simplify-flexibility-refactor-base-v3`（`391eb58a318d1a0dfd2f82be0b564d863b5929a5`）
- **相關連結**：規劃書 `simplify-flexibility-refactor-plan-v1` ｜ 切片規格 `/Users/eason/.gemini/antigravity-cli/brain/a20b368f-6a5c-468c-8f97-aa615a2cb659/scratch/teamwork-run/slice-m5.md` ｜ R1 驗證摘要 `/Users/eason/playground/project/ai-sdlc-team-platform-p5/.scratch/m5-r1-verify.log`

## 1. 本輪完成項目與架構決定
- **`application/gate` 拆解與 Seam 接入**：
  - `service.go` 保留 `NewService` 簽章與 `WithNow`，新增 `WithTargetResolver(r portsgate.TargetResolver)`；透過 `type IdempotentActionResult = txkit.IdempotentActionResult`、`type IdempotentReplayResult = txkit.IdempotentReplayResult` 與嵌入 `txkit.IdempotentExecutor` 消除重複 `ExecuteIdempotent`／`wrapConflictError`。
  - `lifecycle.go` 保持 `OpenGateTx`/`DecideGateTx` 既有流程、`LockTargetForDecision` 鎖序與鎖齊後重取樣 `now`，並委派 `gate.IsCompatibleGateTarget` 及 `s.targetResolver`；`target_resolver.go` 提供 Stage-1 預設 `defaultTargetResolver`（維持對 `task_run`/`erasure_request` 原版不支援錯誤訊息）。
  - `events_mapper.go` 改用 `txkit.AppendAggregateEvents` 並集中 `bindingsToPortMap`/`bindingsFromPortMap`。
  - `seam_test.go` 驗證抽換自訂 `ports/gate.TargetResolver` 支援 `task_run` 目標解析、排除作者與漂移偵測而不修改核心流程。
- **`application/agentbridge` 拆解、`txkit` 切換與 `TaskRunStore`**：
  - 依職責拆為 `dto.go`、`service.go`、`profile_handoff.go`、`mcp_read.go`、`mcp_write_spec.go`、`mcp_write_goal.go`、`mcp_write_evidence.go`、`mcp_write_gate.go`、`acl_authz.go`、`taskrun_store.go`、`mappers.go`。
  - 移除本地 `wrapConflictError`、`ifMatchPattern`、`parseIfMatchVersion`、`uuidPattern`、`parseIdempotencyUUID`、`canonicalJSON` 邏輯與 `s.decisionSvc.ExecuteIdempotent` 借道；全面改用 `txkit.WrapConflict`、`txkit.ParseIfMatchVersion`、`txkit.ParseStrictUUID`、`txkit.CanonicalJSON`、`txkit.ExecuteIdempotent[T]`。
  - `acl_authz.go` 改呼 `collab.HasReadableBusinessRole`；`profile_handoff.go` `buildEdgeSummaries` 改接 `e.EdgeType.Semantic()`；所有 MCP 寫入工具維持「先授權 → 先驗 `owner_user_id` → 先驗 BU/Group ACL → 再進入 `ExecuteIdempotent`」順序。
  - `taskrun_store.go` 提供 `EventBackedTaskRunStore` 實作 `ports/agentbridge.TaskRunStore`，`service.go` 新增 `WithTaskRunStore`；`seam_test.go` 驗證單元生命週期與抽換自訂 `TaskRunStore` 不修改核心 MCP 寫入流程。
- **`application/decision/stale_propagator.go`（僅此一檔）**：
  - `downstreamTargetForEdge` 改接 `edge.EdgeType.Semantic()`（`PropagatesStale` + `DownstreamIsSource`）。
- **`cmd/server` 拆分與移除 `platform.New*` 薄轉發**：
  - `main.go` 拆為 `main.go`、`config.go`、`wire.go`、`health_handler.go`（維持 `LoadServerConfigFromEnv`、`BuildServerHandler`、`ServerConfig` 等既有簽章與 `main_test.go` 完全相容）。
  - 直接呼叫 `go-ddd-adapters`（`slogger.New`、`pgxdb.NewTxManager`、`httpclientstd.New`、`httpstdlib.New`、`&health.Registry{}`），保留 `platform.NewHMACJWTVerifier`、`NewHMACSessionSigner`、`NewULIDGenerator`、`DBHealthCheck`。

## 2. 已驗證／未驗證
- **本輪 R1 已驗證**（綁定最新受測 SHA：`deccc4694b62d5d160119462af6dfc550e7ef28b`，`git status --porcelain` 為空）：
  1. `bash scripts/verify-phase.sh` → exit 0。
  2. `(cd backend && go test -race -count=1 ./internal/application/gate/... ./internal/application/agentbridge/... ./internal/application/decision/... ./cmd/...)` → exit 0。
  3. `(cd backend && go test -race -count=1 -run 'TestP4_B1_MCPWriteIdempotencyReplayDeniedAfterGroupRevocation|TestP2_R5B1|TestP2_R4B2' ./internal/adapters/httpapi/...)` → exit 0。
  4. `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/application/... | grep -q '/internal/adapters')` → exit 0。
  5. `find backend/internal/application/gate backend/internal/application/agentbridge backend/cmd/server -name '*.go' ! -name '*_test.go' | xargs wc -l | awk '$2!="total" && $1>700 {print; bad=1} END{exit bad}'` → exit 0（最大單檔 330 行）。
  6. `test "$(grep -rn 'func (.*) ExecuteIdempotent\|func wrapConflictError\|func canonicalJSON' backend/internal/application backend/cmd --include='*.go' | grep -v _test.go | grep -v '/txkit/' | wc -l | tr -d ' ')" = "0"` → exit 0。
  7. `! grep -rnE 'platform\.New(Logger|TxManager|HTTPClient|HTTPServer|HealthRegistry|UUID|MCPServer)\b' backend/internal/application backend/cmd --include='*.go' --exclude='*_test.go'` → exit 0。
  8. `cd frontend && npm ci && npm run build` 與 `run-acceptance-tests.sh`（不帶 `SKIP_PLAYWRIGHT=1`）→ exit 0（Go 152 tests + Playwright 8 tests，0 failures / 0 errors / 0 skipped；JUnit 保存於 `.scratch/m5-junit/`）。
  9. `git status --porcelain` → 空輸出。
- **本輪未跑項目（留待整合／最終驗收階段）**：
  - `ac_trace.py --verify-chain`／`--run --regression`（由整合者依流程執行）。

## 3. 下一步
1. 整合者於 `ai-sdlc-team-platform-records` 檢查並提交 `simplify-flexibility-refactor/handoff-p5.md`。
2. 整合者啟動獨立唯讀審查與 Auditor 審查 `feat/simplify-flexibility-refactor-p5-gate-agentbridge`（`deccc4694b62d5d160119462af6dfc550e7ef28b`）。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 測試 PostgreSQL 16：`127.0.0.1:54329`（`TEST_DATABASE_URL` 預設值）。
- 執行指令需帶入 `PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`。
