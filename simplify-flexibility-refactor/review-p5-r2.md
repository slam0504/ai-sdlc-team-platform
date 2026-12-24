本輪可通過：前輪兩項阻塞已依更新後契約處理，未發現新增阻塞；動態驗證依據為保存的測試產物，本次未獨立重跑。

基準 SHA：5e64f560a0c52699e51ce4477fe26e650e2ca9b1
受審 SHA：40a4a829ec1d274e5b22fab967fc0c1bd4311d58

**審查結果與問題清單**

1. **WhyRef 單一定義符合本輪決議。** 唯一 JSON struct 位於 `backend/internal/application/txkit/whyref.go:10`；agentbridge 與 HTTP 分別採別名（`agentbridge/dto.go:35`、`adapters/httpapi/decision_dto.go:12`）。HTTP 使用無 fallback 轉換，MCP 使用帶時間的轉換（`decision_dto.go:15`、`agentbridge/mcp_write_spec.go:230`）；Domain 維持無 JSON tag（`domain/decision/types.go:164`）。
   - JSON 等價測試直接比較新舊序列化位元組，涵蓋零值、非零值及時區；轉換測試驗證時間保留、補值與 UTC 正規化，並非只驗證呼叫次數。證據：`txkit/whyref_test.go:20、73、103、156、174`。
   - MCP 的 `captured_at,omitempty` 保留於 `txkit/whyref.go:15`，輸入仍引用該別名（`adapters/mcp/server.go:32`）；本次未動態比對生成的 JSON Schema。

2. **Gate bindings 符合更新後 Port 邊界契約。** 本輪規劃明確允許保留 Port 的 `map[string]any`（`docs/plan/simplify-flexibility-refactor-plan.md:91–93`），因此前輪「仍有 map 往返」不再構成未達規格。集中轉換見 `gate/events_mapper.go:114、134`；新增測試實際斷言空值、排序、往返、支援型別及錯誤拒絕，見 `gate/events_mapper_test.go:11、56、82`。

3. **原 M5 範圍與安全流程未見回歸。**
   - TaskRunStore 預設實作保留 BU、版本檢查及事件 append：`agentbridge/taskrun_store.go:59、77、81、92、121`；替換測試實際經過 GoalStart、SubmitEvidence 與 GateRequestApproval：`agentbridge/seam_test.go:257、271、288`。
   - TargetResolver 已接入開啟、作者排除與漂移流程：`gate/lifecycle.go:71、167、219`；替換後確實驗證 Gate 轉為 Expired：`gate/seam_test.go:135–151`。
   - 四個 MCP 寫入入口仍在冪等操作前執行授權與 ACL：`mcp_write_spec.go:24、68、83`、`mcp_write_goal.go:25、60、74`、`mcp_write_evidence.go:23、49、63`、`mcp_write_gate.go:25、67、95`。
   - Gate 核准仍先取得目標鎖，再重新取樣時間、檢查到期與漂移：`gate/lifecycle.go:204、212、216、219`。
   - 共用角色判斷、邊語意及直接建構已接入：`agentbridge/acl_authz.go:40、166`、`decision/stale_propagator.go:80`、`cmd/server/wire.go:50、71、138`。

4. **[建議] 縮小交接紀錄對「非整數拒絕」的描述。** `handoff-p5.md:8` 寫成非整數皆拒絕，但測試只涵蓋 `json.Number("3.14")`（`gate/events_mapper_test.go:90`）；`float64` 仍直接執行 `int(v)`（`gate/events_mapper.go:162–163`）。已比對基準，這是沿用行為，並非本輪新增回歸；建議改寫為「拒絕非整數 json.Number 與不支援型別」，避免擴大證據宣稱。

**本次實測驗證**

- 唯讀 `python3 -B -c …` 檢查：exit 0。HEAD 相符、工作樹乾淨；28 個變更檔案均在核准範圍，既有測試檔沒有修改或刪除。
- 同一來源檢查：exit 0。指定三個目錄共 21 個正式程式檔案，最大 330 行；來源依賴、指定重複符號及薄轉發掃描通過。來源掃描未取代 `go list`。
- `/opt/homebrew/bin/gofmt -l backend`：exit 0，無輸出。
- `git diff --check <基準> <受審>`：exit 0，無差異格式錯誤；另有下述系統快取警告。
- XML parser 核對：exit 0。`.scratch/m5-junit/go-junit.xml` 實際含 166 案，Playwright XML 含 8 案，均無 failure、error 或 skipped；包含新增 WhyRef、bindings、替換介面測試，以及權限撤銷與 Docker E2E 案例。這是**既有產物核對**。
- `.scratch/m5-r2-verify.log:2–18` 自述綁定本輪版本，記錄品質檢查、定向 race 與全量驗收成功；與交接紀錄第 35–42 行及 XML 數量相符。

**未驗證項目與原因**

- 未執行 `verify-phase.sh`、`go test -race`、`go vet`、`go list`：可能建立編譯快取、暫存，測試亦可能寫入資料庫或啟動外部環境，不符合嚴格唯讀限制。
- 未執行前端 typecheck／build、Playwright、`run-acceptance-tests.sh`：會產生建置、測試報告或暫存檔。
- 未執行 `ac_trace.py --verify-chain`／完整 regression；交接紀錄第 43–44 行亦明列留待整合階段。本次未獨立確認完整 BDD 追蹤鏈。
- 未連線確認遠端推送現況，也未進行使用者驗收。

**試跑觀察**

系統 Git 嘗試建立 `/tmp/xcrun_db-*` 快取時遭唯讀環境拒絕，但查詢仍取得結果，獨立執行的 `diff --check` 回傳 exit 0。全程未修改檔案、未執行 git 寫入，亦未解除唯讀限制。

審查結論：通過