本輪需修正：工具清單擴充後，既有持久化測試的斷言已與實作衝突。以下為第 1 輪完整審查紀錄。

基準 SHA：9fba12d1744f491d50b2b2e3ecd9e728a04b79de
受審 SHA：eb60445b9103f6290d276d5e3182896e7431951a

**問題清單**

1. **[阻塞] 工具數量變更造成既有測試回歸，不能延後至整合後處理。**  
   `backend/internal/domain/agent/profile.go:42` 將工具清單擴充為 10 個；`backend/internal/adapters/postgres/agent_store_test.go:63` 將 `ValidToolNames()` 全部存入，卻於同檔 `:73` 要求讀回數量必須為 6。實際儲存路徑會完整序列化清單（`backend/internal/adapters/postgres/agent_store.go:80`），讀取時完整還原（同檔 `:63`），沒有縮減為 6 個的邏輯。  
   本輪以唯讀 Python 原始碼一致性檢查得到 `ValidToolNames count = 10 existing persistence assertion = 6`，exit 1；這是靜態查證，**不是 PostgreSQL 測試實跑結果**。交接紀錄 `handoff-p4.md:37` 已揭露此問題，但限制修改範圍不能使已知回歸成為可接受結果。依草案 4.4 第一層規則，應先由整合者核定必要的測試修正範圍，保留持久化完整性的測試意圖，再送審。

2. **[建議] 補齊快照差異欄位的獨立測試。**  
   `backend/internal/application/agentbridge/mcp_read_plan.go:688` 比對八種欄位；目前單元測試明確斷言 `title/version/rules`（`mcp_read_plan_test.go:353`），整合測試另斷言 `summary/version`（`backend/internal/adapters/mcp/plan_tools_test.go:437`）。建議補上 `lifecycle_state`、`corner_cases`、`why_refs`、`gates` 各自改變的案例，讓移除任一比對分支時都有對應測試失敗。此項屬覆蓋強化，未據此認定現有實作錯誤。

**驗證結果**

- **版本與範圍核對：** HEAD 與本機 `origin/feat/plan-agent-handoff-p4-mcp-acl` 追蹤參照均符合受審版本；`git merge-base --is-ancestor` exit 0。diff 共 7 個檔案，全部落在 `docs/plan/plan-agent-handoff-plan.md:157` 的允許清單，沒有刪改既有測試。
- **格式與空白：** 對全部 7 個變更檔執行 `/opt/homebrew/bin/gofmt -l …`，exit 0、無輸出；指定版本區間的 `git diff --check` exit 0，未回報 diff 空白問題。
- **提交格式：** `git show -s --format=%B … | git interpret-trailers --parse` exit 0，解析出正確的 `Refs: plan-agent-handoff-plan-v1` 與 `Phase: plan-agent-handoff-p4`。
- **靜態實作核對：** 四項工具均已註冊（`backend/internal/adapters/mcp/server.go:213`）；寫入操作在冪等快取處理前先檢查委派及群組授權（`mcp_read_plan.go:245`、`:352`），並於交易內更新委派與追加事件（同檔 `:262`、`:368`）。這些是讀檔結果，未宣稱執行驗證通過。
- **工作樹：** 審查前後 `git status --porcelain` 均無變更輸出；未修改檔案或執行 git 寫入。

**未驗證項目與原因**

本輪未執行下列指令：

- 規劃書 M4 驗收：
  ```sh
  cd backend
  go test -race ./internal/adapters/mcp/... ./internal/adapters/httpapi/... -run 'Test.*Plan|Test.*MCP' -count=1
  go test -race ./internal/application/agentbridge/... -count=1
  ```
- 回歸問題的實跑：
  ```sh
  go test -race ./internal/adapters/postgres/... -run '^TestAgentProfileStore_GetUpsertAndNotFound$' -count=1
  ```
- 交接紀錄列出的其他 Go 測試、golden 回歸與 `go vet`。

原因：Go 建置／測試會產生暫存與快取檔案；資料庫測試另會建立 schema、套用 migration 並清除資料（`backend/internal/testutil/pgtest.go:47`、`:66`、`:75`），不符合本次嚴格唯讀要求。交接紀錄 `handoff-p4.md:31`–`:32` 的 PASS 屬執行者回報，本輪未獨立重現。

未 fetch 遠端，因此追蹤參照相符僅證明本機狀態，未確認遠端即時頂端。M5 狀態連動及讀時對帳依規劃書 `docs/plan/plan-agent-handoff-plan.md:163` 留待後續階段，不列為本輪缺漏。

**試跑觀察**

macOS 的 git 啟動程序曾嘗試建立 `/tmp/xcrun_db-*` 快取，遭唯讀環境拒絕；上述 git 檢查仍回傳 exit 0 並取得結果。本輪未提權或重試寫入。

審查結論：需修正