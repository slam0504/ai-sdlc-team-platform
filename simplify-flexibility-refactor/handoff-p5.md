R2 修正與全量自驗完成，待獨立審查

# 交接紀錄：simplify-flexibility-refactor-p5-gate-agentbridge

- **一句話結論**：R2 修正與全量自驗完成，已落實整合者針對 `review-p5-r1.md` 與 `audit-m5-r1.md` 兩項阻塞之邊界決議（新基準 SHA：`5e64f560a0c52699e51ce4477fe26e650e2ca9b1`；新受審 HEAD SHA：`40a4a829ec1d274e5b22fab967fc0c1bd4311d58`），已推送至 `origin/feat/simplify-flexibility-refactor-p5-gate-agentbridge`。
- **關鍵事實（最多 5 行）**：
  1. **決議 1（WhyRef 單一 JSON DTO 收斂）**：新增 `application/txkit/whyref.go`（`WhyRefDTO`、`ToDomainWhyRefs(in, fallbackNow)`、`FromDomainWhyRefs(in)`）與 `whyref_test.go`（驗證 Go 1.26 `encoding/json` 與舊版 REST DTO 逐字元等價且維持 `domain/decision.WhyReference` 零 JSON tag 與 MCP `omitempty` 語意）；`agentbridge/dto.go`（`type WhyRefInput = txkit.WhyRefDTO`）、`agentbridge/mappers.go`、`agentbridge/mcp_write_spec.go` 與 `adapters/httpapi/decision_dto.go`（`type whyRefDTO = txkit.WhyRefDTO`）統一共用之。
  2. **決議 2（Gate Bindings Port 邊界契約文件化與單元測試）**：於 `application/gate/events_mapper.go` 補齊 `bindingsToPortMap`／`bindingsFromPortMap` 之 Port 邊界契約註解（`domain/gate` 不引入 `encoding/json`，`ports/auditstore.GateDecisionView.Bindings` 維持 `map[string]any` 相容 Postgres JSONB 與 REST 回應），並新增 `application/gate/events_mapper_test.go` 驗證 round-trip、鍵名排序、`string`/`int`/`int64`/`float64`/`json.Number` 解碼及非整數 `json.Number` 與不支援型別 fail-closed 拒絕。
  3. **R1 核心成果延續（全檔 ≤ 330 行 + Seam 抽換）**：`application/gate/service.go`（6 檔）、`application/agentbridge/service.go`（11 檔）、`cmd/server/main.go`（4 檔）維持 ≤330 行；保留 `txkit` 共用、`EdgeSemantic` 與 `collab.HasReadableBusinessRole` 接入、`TargetResolver` 與 `EventBackedTaskRunStore` 預設實作及「先驗權再冪等」／Gate 鎖序不變量。
  4. **R2 全量驗收通過（綁定 `40a4a829ec1d274e5b22fab967fc0c1bd4311d58`）**：通過 `verify-phase.sh`、定向 `-race` 測試、Clean Architecture／行數／重複符號／薄轉發／`WhyRef` 定義掃描，以及完整 `run-acceptance-tests.sh`（Go 166 tests + Playwright 8 tests，合計 **174 案**，0 failures / 0 errors / 0 skipped）。
  5. **驗證紀錄與工作區狀態**：JUnit XML 保留於 `/Users/eason/playground/project/ai-sdlc-team-platform-p5/.scratch/m5-junit/`（`go-junit.xml` + `playwright-junit.xml`），驗證摘要寫入 `/Users/eason/playground/project/ai-sdlc-team-platform-p5/.scratch/m5-r2-verify.log`，`git status --porcelain` 完全乾淨，`git diff --name-only 5e64f560a0c52699e51ce4477fe26e650e2ca9b1` 全部在允許修改清單內。

- **目前狀態**：R2 修正與全量自驗完成，待獨立審查（分支：`feat/simplify-flexibility-refactor-p5-gate-agentbridge`，HEAD：`40a4a829ec1d274e5b22fab967fc0c1bd4311d58`）
- **新基準起點**：`5e64f560a0c52699e51ce4477fe26e650e2ca9b1`（`docs(plan): clarify simplify-flexibility-refactor p5 WhyRef single DTO and Gate Bindings port boundary`，含 M3、M4 與更新後規劃書）
- **相關連結**：規劃書 `simplify-flexibility-refactor-plan-v1` ｜ 切片規格 `/Users/eason/.gemini/antigravity-cli/brain/a20b368f-6a5c-468c-8f97-aa615a2cb659/scratch/teamwork-run/slice-m5.md` ｜ R2 驗證摘要 `/Users/eason/playground/project/ai-sdlc-team-platform-p5/.scratch/m5-r2-verify.log`

## 1. 本輪（R2）邊界決議與實作細節
- **決議 1：`WhyRef` 單一 JSON DTO 收斂**
  - 新增 `backend/internal/application/txkit/whyref.go`（未修改 `txkit.go` 與 `txkit_test.go`）：
    - `WhyRefDTO` 採 `json:"captured_at,omitempty"` 以維持 MCP JSON Schema 選填語意。
    - `ToDomainWhyRefs(in []WhyRefDTO, fallbackNow *time.Time) []decision.WhyReference`：`len(in) == 0` 回傳 `nil`（已核對 `agentbridge/mcp_write_spec.go` 先檢 `len(cmd.WhyRefs) == 0` 才呼叫）；`fallbackNow != nil` 時將零值 `CapturedAt` 補為 `*fallbackNow` 並轉 `.UTC()`（維持原 `agentbridge` 行為）；`fallbackNow == nil` 時保留 `CapturedAt` 原值（維持原 `httpapi` 行為）。
    - `FromDomainWhyRefs(in []decision.WhyReference) []WhyRefDTO`：`len(in) == 0` 回傳 `nil`。
  - 新增 `backend/internal/application/txkit/whyref_test.go`：`TestWhyRefDTO_JSONEquivalenceWithLegacyHTTPDTO` 證明在 Go 1.26 `encoding/json` 下 `WhyRefDTO` 與舊版無 `omitempty` 的 `legacyHTTPWhyRefDTO` 序列化／反序列化逐字元一致（涵蓋零值／非零值時間、`SourceID` 空／非空及省略 `captured_at` 鍵）；`TestToDomainWhyRefs_And_FromDomainWhyRefs` 驗證兩種 `fallbackNow` 模式與 round-trip。
  - `backend/internal/application/agentbridge/dto.go` 改為 `type WhyRefInput = txkit.WhyRefDTO`；`mappers.go` 刪除本地 `toDomainWhyRefs`/`fromDomainWhyRefs` 並改呼 `txkit.FromDomainWhyRefs`；`mcp_write_spec.go` 改呼 `txkit.ToDomainWhyRefs(cmd.WhyRefs, &now)`；`adapters/mcp` 零修改即可編譯。
  - `backend/internal/adapters/httpapi/decision_dto.go`（`httpapi` 唯一修改檔）改為 `type whyRefDTO = txkit.WhyRefDTO`，改呼 `txkit.ToDomainWhyRefs(in, nil)` 與 `txkit.FromDomainWhyRefs(v.WhyRefs)`，刪除重複 struct 與逐欄搬運。
  - `backend/internal/domain/decision/types.go` 維持不動（零 JSON tag）。
- **決議 2：Gate Bindings Port 邊界契約文件化與單元測試**
  - `backend/internal/application/gate/events_mapper.go` 補上文件註解，明確說明 `bindingsToPortMap` 與 `bindingsFromPortMap` 為 Domain 型別化 `[]gate.BindingEntry`（保持 `domain/gate` 零 `encoding/json` 依賴）與 `ports/auditstore.GateDecisionView.Bindings`（`map[string]any`，相容 Postgres JSONB、REST 回應與既有測試）之間的唯一集中 Port 邊界轉換。
  - 新增 `backend/internal/application/gate/events_mapper_test.go`：`TestBindingsPortBoundary_RoundTripAndEmpty`（`BindingKindString`/`BindingKindInt`、確定性鍵名排序、空與 nil 處理）、`TestBindingsFromPortMap_DecodesSupportedTypes`（`string`、`int`、`int64`、`float64`、`json.Number` 整數）、`TestBindingsFromPortMap_RejectsInvalidValuesFailClosed`（拒絕 `json.Number("3.14")`、無效數字字串、`bool`、`map[string]any`、`[]string`、`nil`）。

## 2. 已驗證／未驗證
- **本輪 R2 已驗證**（綁定最新受審 SHA：`40a4a829ec1d274e5b22fab967fc0c1bd4311d58`，`git status --porcelain` 為空）：
  1. `gofmt -l backend` → 空輸出（exit 0）。
  2. `grep -rn "type .*WhyRef" backend/internal/ --exclude='*_test.go'` → 僅 `domain/decision.WhyReference`、`txkit.WhyRefDTO`、`agentbridge.WhyRefInput = txkit.WhyRefDTO`、`httpapi.whyRefDTO = txkit.WhyRefDTO`。
  3. `bash scripts/verify-phase.sh` → exit 0（含 `gofmt`、`go vet`、`go test -race -count=1 ./...` 含 Docker E2E）。
  4. `(cd backend && go test -race -count=1 ./internal/application/txkit/... ./internal/application/gate/... ./internal/application/agentbridge/... ./internal/application/decision/... ./internal/adapters/httpapi/... ./internal/adapters/mcp/... ./cmd/...)` → exit 0。
  5. `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/application/... | grep -q '/internal/adapters')` 與 `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/domain/... | grep -Eq '/internal/(adapters|application|ports)')` → exit 0。
  6. `find backend/internal/application/gate backend/internal/application/agentbridge backend/cmd/server -name '*.go' ! -name '*_test.go' | xargs wc -l | awk '$2!="total" && $1>700 {print; bad=1} END{exit bad}'` → exit 0。
  7. `test "$(grep -rn 'func (.*) ExecuteIdempotent\|func wrapConflictError\|func canonicalJSON' backend/internal/application backend/cmd --include='*.go' | grep -v _test.go | grep -v '/txkit/' | wc -l | tr -d ' ')" = "0"` → exit 0。
  8. `! grep -rnE 'platform\.New(Logger|TxManager|HTTPClient|HTTPServer|HealthRegistry|UUID|MCPServer)\b' backend/internal/application backend/cmd --include='*.go' --exclude='*_test.go'` → exit 0。
  9. `TMPDIR="$PWD/.scratch/tmp" bash scripts/run-acceptance-tests.sh "$PWD/.scratch/m5-junit"`（未帶 `SKIP_PLAYWRIGHT=1`）→ exit 0（`go-junit.xml`: 166 tests / 0 failures / 0 errors / 0 skipped；`playwright-junit.xml`: 8 tests / 0 failures / 0 errors / 0 skipped；合計 174 案全綠）。
  10. `git diff --name-only 5e64f560a0c52699e51ce4477fe26e650e2ca9b1` → 28 檔全數在允許修改清單內；`git status --porcelain` → 空輸出。
- **本輪未跑項目（留待整合／最終驗收階段）**：
  - `ac_trace.py --verify-chain`／`--run --regression`（由整合者依流程執行）。

## 3. 下一步
1. 整合者於 `ai-sdlc-team-platform-records` 檢查並提交 `simplify-flexibility-refactor/handoff-p5.md`。
2. 整合者啟動獨立唯讀審查與 Auditor R2 審查 `feat/simplify-flexibility-refactor-p5-gate-agentbridge`（`40a4a829ec1d274e5b22fab967fc0c1bd4311d58`）。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 測試 PostgreSQL 16：`127.0.0.1:54329`（`TEST_DATABASE_URL` 預設值）。
- 執行指令需帶入 `PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`。
