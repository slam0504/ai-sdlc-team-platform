本輪需修正：目前有一項修改範圍違規，以及記憶體交易快照可能遺失資料的問題。後者為讀檔確認的邏輯缺陷，尚未執行 Go 重現測試。

基準 SHA：f9bbe1cce2c16025dbaf834793e096275111766c
受審 SHA：83343d1fb53369f55537b0f466c1490a983e5cb7

**審查結論與問題清單**

1. **[阻塞] 新增測試檔超出目前列明的 p1 範圍。**  
   `docs/plan/simplify-flexibility-refactor-plan.md:82` 僅允許修改 `application/txkit/**`、`application/decision/**` 與 `testutil/memstores.go`，本次另新增 `backend/internal/testutil/memstores_test.go:1`。本輪範圍檢查輸出唯一越界檔案為該測試檔，exit 1。交接紀錄雖有記載新增測試，未提供範圍調整的授權依據（`../ai-sdlc-team-platform-records/simplify-flexibility-refactor/handoff-p1.md:7`）。應保留必要測試，由整合者補齊範圍授權依據後重新送審；依第一層「越界修改」判定需修正。

2. **[阻塞] 快照還原不能保全已成功交易及含參照欄位的資料。**  
   `backend/internal/testutil/memstores.go:33` 在取得快照後直接執行回呼，失敗時將整個儲存庫還原，沒有交易之間的隔離。
   
   - 可構成交錯順序：交易 A 取得空快照並等待；交易 B 寫入節點且成功返回；A 接著失敗。A 的還原會把 B 已成功寫入的節點一併刪除。整張 map 被覆寫的位置是 `backend/internal/testutil/memstores.go:255`；事件與冪等紀錄也採相同模式（`:79`、`:201`）。
   - 快照使用淺層複製，亦不能還原回呼對既有 slice／map 的原地修改。例如 `GetNode` 回傳的 `Rules` 與儲存值共用底層資料，修改 `Rules[0]` 後返回錯誤，快照中的值也已被修改。證據為 `backend/internal/testutil/memstores.go:249`、`:306`，以及欄位定義 `backend/internal/ports/auditstore/store.go:129`。Gate 的 `Bindings` map 有同樣問題（`memstores.go:378`、`:416`；`store.go:153`）。

   現有測試只驗證單筆失敗交易，以及並行呼叫 `UpsertNode`，未涵蓋上述情境（`backend/internal/testutil/memstores_test.go:61`、`:143`）。個別方法使用 mutex 能避免部分資料競爭，無法證明交易隔離或快照正確。應修正交易與複製語意並補上對應測試；依第一層資料正確性缺陷判定需修正。影響目前限於新增測試工具，未據此宣稱正式資料庫會遺失資料。

**驗證結果**

以下均為本輪實際執行或讀檔核對：

- `gofmt -l backend`：exit 0，無輸出。
- `git diff --check <基準> <受審>`：exit 0，無 diff 格式錯誤。
- `git status --porcelain`、`git diff --quiet HEAD`：exit 0，工作目錄無變更；HEAD 符合受審版本。
- 唯讀 Python 靜態檢查：15 個 decision 函式在僅替換 `wrapConflictError`／`appendNodeEvents` 名稱後，與基準內容一致；`CanonicalJSON` 函式內容與 postgres 原實作完全一致。
- 同一靜態檢查確認：application 的 11 個正式程式檔未直接 import adapters；testutil 的 3 個正式程式檔未直接 import application／adapters。此項未取代 Go 編譯驗證。
- decision 正式程式檔最大 189 行，txkit 為 317 行；decision 內 `ExecuteIdempotent` 定義數為 0；基線三個必要欄位均存在。
- diff 共 10 個檔案，未修改或刪除既有測試檔。上述綜合靜態檢查最終 exit 1，原因僅為問題 1 的範圍檢查。
- 過渡入口可由型別別名、嵌入與建構子確認存在（`backend/internal/application/decision/service.go:95`、`:103`、`:127`）；實際呼叫端仍使用該入口（`backend/internal/adapters/httpapi/decision_handler.go:699`、`backend/internal/application/agentbridge/service.go:635`）。本輪未驗證編譯相容性。

**未驗證項目與原因**

- 未執行 `bash scripts/verify-phase.sh`、指定三套件的 `go test -race -count=1 ...`、全套 `go vet`／`go test`：會建立編譯暫存或測試產物；全套測試另會建立及刪除 PostgreSQL schema（`backend/internal/testutil/pgtest.go:47`、`:75`），不符合本輪嚴格唯讀限制。
- 未執行 acceptance runner：會建立目錄、暫存及 JUnit 檔案（`scripts/run-acceptance-tests.sh:11`、`:22`、`:28`）。
- 未執行 Playwright、Docker E2E、BDD 追蹤鏈與回歸指令，也未執行問題 2 的 Go 重現測試。
- 交接紀錄所述完整驗證 exit 0，僅視為執行者回報，未當成本輪實測結果（`../ai-sdlc-team-platform-records/simplify-flexibility-refactor/handoff-p1.md:22` 至 `:32`）。因此本輪不確認「M1 全部驗收通過」。

**試跑觀察**

- 系統 Git 嘗試建立 `/tmp/xcrun_db-*` 快取時被唯讀環境拒絕；上述讀取指令仍取得輸出並返回 exit 0。未提升權限。
- `/opt/homebrew/bin/git` 不存在，呼叫 exit 127，後續改用系統 Git。
- 初次 Python here-document 因 shell 需要建立暫存檔而 exit 1；改用 `python3 -B -c` 後完成靜態檢查。未建立檔案或執行任何 Git 寫入。

審查結論：需修正