本輪需修正：發現 1 項影響預覽輸出缺陷；前輪兩項阻塞已在程式中修正。本輪採一般第 3 輪範圍，審查完整差異，非確認輪 3C。

基準 SHA：b423e7fbe7d22ee689b58a7d52ddd37081ab6a6f
受審 SHA：c5c50f4627a366edfc14513368a24256eb20c927

**問題清單**

1. **[阻塞] 影響邊指向更新既有節點的兄弟草稿時，回傳的終點與預覽節點識別碼不一致。**

   `backend/internal/application/plan/service.go:374` 將草稿 ID 納入合法參照集合，`:401` 因而接受指向兄弟草稿 ID 的影響邊。但預覽節點透過 `:442`、`:535` 優先採用既有 `TargetNodeID`，影響邊卻在 `:525` 原樣保留草稿參照。

   具體反例：草稿 A 的 `ID=draft-p`、`TargetNodeID=node-p`，草稿 B 的 `ID=draft-s`，並以 `implements` 指向 `draft-p`；假設 `node-p` 是同 BU 的授權節點，這組資料會通過驗證。預覽節點的 `NodeID` 為 `node-p`、`draft-s`，回傳邊卻是 `draft-s → draft-p`，終點只對應 A 的 `DraftID`，沒有對應的節點 `NodeID`。

   此為第一層完成條件未達：M3 必須提供節點及影響邊的正確預覽，依據 `docs/plan/stage2-allwill-workspace-plan.md:154`、`docs/acceptance/stage2-allwill-workspace.md:51`。應建立草稿 ID 至實際預覽節點 ID 的對照，統一解析邊端點，並補上此混合新增／更新情境的回歸測試。

   本項由完整程式路徑確認，未動態執行反例。

2. **[建議] 一致快照測試仍未確保觸發關鍵讀寫交錯，交接說明應縮小保證範圍。**

   `backend/internal/adapters/postgres/plan_repo_test.go:338` 的暖身讀取會完整結束，再於 `:391` 同步開始後續讀寫；`:440` 僅檢查總讀取次數。這些條件仍不能保證讀者在第一次提交前讀取 metadata、提交後讀取子表；而 `grp-exec` 僅於 `:401` 首次更新加入。

   因此，交接紀錄 `../ai-sdlc-team-platform-records/stage2-allwill-workspace/handoff-p3.md:50` 所稱「確保……轉換重疊執行」超出測試保證。建議控制查詢間的同步點，再以移除一致快照的變異測試驗證。本項未證明正式實作錯誤，不列阻塞。

**前輪修正核對**

以下均為讀檔確認，未宣稱測試已獨立執行通過：

- 自訂題目已統一檢查 business 層：`backend/internal/application/plan/service.go:114`；拒絕保存的回歸斷言位於 `service_test.go:603`。
- 完成訪談已傳入 `FinalizeOnly`，Adapter 允許純草稿結果：`backend/internal/application/plan/service.go:261`、`backend/internal/adapters/planai/openai_compatible.go:177`；串接實際 Adapter 與本地 HTTP stub 的測試位於 `backend/internal/application/plan/service_test.go:645`。
- Ready 狀態的空草稿保護已加入保存前檢查：`backend/internal/application/plan/service.go:238`；拒絕保存斷言位於 `service_test.go:636`。
- 無效節點型別測試已提供有效題目，並檢查特定錯誤字串：`backend/internal/adapters/planai/planai_test.go:333`、`:338`、`:409`。
- 既有傳播邊已先檢查兩端 ACL：`backend/internal/application/plan/service.go:477`。Repository 自建讀取交易採 Repeatable Read；既有 context 交易則沿用原交易：`backend/internal/adapters/postgres/plan_repo.go:349`、`:357`。

**驗證結果**

Git 檢查使用 `/Library/Developer/CommandLineTools/usr/bin/git`；下列檢查皆 exit 0：

| 實測檢查 | 結果 |
|---|---|
| `git merge-base --is-ancestor <基準> <受審>` | 基準為受審版本祖先 |
| `git diff --check <基準> <受審>` | 無輸出 |
| `git diff --name-status <基準> <受審>` | 全部為新增檔案，共 10 檔，未修改或刪除基準既有測試 |
| `git diff --exit-code <受審>`、`git status --porcelain` | 審查前後均無輸出，工作目錄與受審版本一致 |
| `gofmt -l` 全部 10 個變更檔 | 無輸出 |
| `python3 -B -c` 唯讀範圍、行數及直接 import 檢查 | 無範圍外變更；共 3,955 行，最大檔案 690 行；Application 正式程式無禁止的直接 import |

允許範圍依據為 `docs/plan/stage2-allwill-workspace-plan.md:156`。本機遠端追蹤分支亦與受審版本一致；未連線確認遠端即時狀態。

**未驗證項目與原因**

- 未執行規劃書 `:173` 要求的 `go vet`、`go test -race -count=1`、`go list`：可能建立編譯快取或暫存檔，與嚴格唯讀限制衝突。靜態 import 檢查不替代 `go list`。
- 未執行 PostgreSQL 測試：helper 會建立 schema、套用 migration 及刪除 schema，見 `backend/internal/testutil/pgtest.go:47`、`:66`、`:75`。
- 交接紀錄 `handoff-p3.md:23` 的測試 exit 0 為執行者紀錄，本輪未獨立重現。
- 外部 LLM 連線及 M4–M7 整合未驗證；交接紀錄 `handoff-p3.md:28`、`:29` 已揭露。
- 未執行本輪阻塞反例、變異測試或瀏覽器試跑；本輪缺陷判定採上述原始碼證據。

**試跑觀察**

初始系統 Git 嘗試建立 `/tmp/xcrun_db-*` 快取遭唯讀環境拒絕；改用 CommandLineTools Git 後檢查正常。未要求提權、未修改檔案、未執行任何 Git 寫入操作。

審查結論：需修正