本輪判定需修正：發現 2 項阻塞問題，涉及交易原子性與建立 Plan 的版本契約。以下缺陷依原始碼追查判定，未宣稱已動態重現。

基準 SHA：fb98608efc78a9033e7479beccfb6b8208d45f84
受審 SHA：24f5f8c85c262c790d60016167826ce56b7fd7ff

**問題清單**

1. **[阻塞] 正式組裝會開啟獨立的內外交易，外層失敗無法撤回已提交的 Plan 寫入。**

   `backend/cmd/server/wire.go:148`、`:149` 將同一個 `pgxdb.TxManager` 注入 Plan 與 Apply 服務；HTTP 冪等執行器也使用它，見 `backend/internal/adapters/httpapi/stage2_routes.go:61`。

   但「使用同一個 TxManager」不代表加入既有交易：實際依賴 `/Users/eason/go/pkg/mod/github.com/slam0504/go-ddd-adapters@v0.14.0/ports/database/pgx/txmanager.go:60` 每次都呼叫 `pool.BeginTx`，並於 `:88` 獨立提交。Plan 的 `runTx` 又無條件呼叫它，見 `backend/internal/application/plan/service.go:572`；Apply 同樣另開交易，見 `backend/internal/application/plan/apply.go:147`。

   因此，`start-plan` 的外層冪等交易呼叫 Ops 服務（`backend/internal/adapters/httpapi/stage2_ops_handlers.go:139`、`:146`）後，Plan 會先在內層提交，才更新回饋連結（`backend/internal/application/ops/service.go:91`、`:110`）。若連結更新失敗，會留下未連結的 Plan。其他 Plan 寫入若在內層提交後，外層冪等紀錄儲存失敗，也無法撤回；儲存發生於 callback 完成之後，見 `backend/internal/application/txkit/txkit.go:154`、`:164`。

   這違反交接宣告的單一交易保證（`../ai-sdlc-team-platform-records/stage2-allwill-workspace/handoff-p6.md:42`），並造成錯誤回應後仍有持久副作用。屬第一層資料一致性／完成條件未達。應讓相關服務加入既有交易，補驗「回饋連結失敗」及「冪等紀錄儲存失敗」時全部撤回，並驗證原 key 重試。

   現有回滾測試只在第二筆 Gate 寫入時注入失敗，無法抓到內層提交後的外層失敗，見 `backend/internal/e2e/stage2_workspace_test.go:559`、`:568`。

2. **[阻塞] 建立 Plan 忽略 `If-Match` 的實際版本值。**

   `backend/internal/adapters/httpapi/stage2_plan_handlers.go:383` 接收 `expectedVer`，但後續建立命令及 callback 完全沒有使用它（`:392`、`:396`）。共用解析器允許任何非負整數，見 `backend/internal/application/txkit/txkit.go:248`。

   因而以新冪等 key、合法內容及 `If-Match: "99"` 建立 Plan，仍會進入建立流程並回傳 201，而非拒絕不符合建立前提的版本。這與交接契約要求 `"0"`（`../ai-sdlc-team-platform-records/stage2-allwill-workspace/handoff-p6.md:30`），以及規劃書的版本比對要求（`docs/plan/stage2-allwill-workspace-plan.md:72`）不符。既有建立節點流程有明確檢查零版本，見 `backend/internal/application/decision/node_commands.go:26`。

   屬第一層規格未達。應在未命中重播後檢查建立版本，補上非零版本不得新增 Plan 的測試。

3. **[建議] 交接紀錄不要將建立結果的 ETag 固定寫成 `"1"`。**

   `../ai-sdlc-team-platform-records/stage2-allwill-workspace/handoff-p6.md:30`、`:42` 宣告固定 `"1"`；但建立服務會設定 AI 草稿（`backend/internal/application/plan/service.go:130`），而 `SetNodeDrafts` 會增加版本（`backend/internal/domain/plan/aggregate.go:398`）。HTTP 實作回傳的是實際版本，見 `backend/internal/adapters/httpapi/stage2_plan_handlers.go:401`。建議文件改寫為「回傳建立結果的實際 ETag」。

**上一輪修正查核**

以下確認的是程式與測試內容，並非本輪動態驗收：

- 建立重播回應前已重新驗證完整 Plan ACL：`backend/internal/adapters/httpapi/stage2_routes.go:187`、`:197`；兩個建立入口分別於 `stage2_plan_handlers.go:378`、`stage2_ops_handlers.go:170` 呼叫。
- answers 已拒絕零版本；正數過期版本由應用服務比對：`stage2_plan_handlers.go:422`、`backend/internal/application/plan/service.go:220`。對應拒絕及版本不變斷言位於 `backend/internal/e2e/stage2_workspace_test.go:358`。
- Inline Gate 與 Workspace 已共用目標節點群組過濾：`stage2_gate_handlers.go:87`、`:105`、`stage2_plan_handlers.go:236`；隔離斷言位於 `stage2_workspace_test.go:322`。
- Impact 節點分類／邊端點與全部五種工程型別 Gate1 對應已加入斷言：`stage2_workspace_test.go:412`、`:417`、`:611`。SoD 查詢失敗也已改為預設不可簽核，見 `stage2_gate_handlers.go:166`。

**驗證結果**

- 使用 `/Library/Developer/CommandLineTools/usr/bin/git` 執行：
  - `merge-base --is-ancestor <基準> <受審>`：exit 0。
  - `diff --check <基準> <受審>`：exit 0，無輸出。
  - `diff --quiet <受審> --`、`status --porcelain`：exit 0，無輸出。
- 唯讀 Python 檢查：exit 0。變更恰為 M6 允許的 7 個檔案，符合 `docs/plan/stage2-allwill-workspace-plan.md:242`；全部不超過 700 行，最大為 688 行；共 9 個不同 BDD 案例標記。
- 對全部 7 個變更檔執行 `gofmt -l`：exit 0，無輸出。
- `bash -n scripts/run-stage2-acceptance.sh`：exit 0。
- 解析留存紅燈 JUnit：9 tests、9 failures、0 skipped，與 `../ai-sdlc-team-platform-records/stage2-allwill-workspace/red-m6.md:28` 起的 404 紀錄一致。這是實作前證據，不是本受審版本的測試失敗。

**未驗證項目與原因**

- 未執行 `go vet ./...`、`go test -race -count=1 ./internal/adapters/httpapi/... ./internal/e2e/... ./cmd/server/...`：會建立建置產物；E2E 另會啟動服務及寫入資料庫，不符合嚴格唯讀限制。
- 未執行 `STAGE2_SCOPE=backend bash scripts/run-stage2-acceptance.sh .scratch/junit-m6`：會建立暫存檔、JUnit，並執行 Docker 建置與資料卷操作，見 `scripts/run-stage2-acceptance.sh:10`、`:38`、`:44`、`backend/internal/e2e/stage2_docker_compose_test.go:51`、`:59`。
- 交接紀錄 `handoff-p6.md:55` 至 `:57` 宣告上述驗證成功；本輪未重跑，僅讀到留存紅燈 JUnit，故未列為獨立實測通過。
- 未動態重現本輪缺陷、未驗證遠端推送狀態，亦未執行 M7／M8 前端驗收。

**試跑觀察**

初始系統 Git 嘗試建立 xcrun 暫存快取遭拒；改用實際 Git binary 後唯讀檢查正常。Python heredoc 因 shell 嘗試建立暫存檔而遭拒（exit 1），改用 `python3 -B -c` 後檢查成功（exit 0）。未執行檔案修改或 Git 寫入操作。

審查結論：需修正