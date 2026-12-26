本輪需修正：發現 1 項高風險套用的併發缺陷，以及 1 項既有測試斷言遭刪除的問題。以下為讀檔與唯讀檢查結果，未將交接紀錄的自測宣告視為獨立實測。

基準 SHA：194b346dba4524d8c3dad6d67334d3ba6ccfd978
受審 SHA：b3d52101d799850a92630ca71faee87c24742d3f

**問題清單**

1. **[阻塞] 另建高風險提案後，原目標在預檢至提交之間的版本漂移不再受到保護。**

   `backend/internal/application/plan/apply.go:301` 只在預檢核對原目標版本；`:477`、`:557` 隨後改為建立新提案，`:412` 的 Gate 也指向新提案。原節點僅透過關聯邊連結，沒有再次核對版本。

   已查核可能的下游保護：

   - `backend/internal/adapters/postgres/decision_repo.go:110` 的讀取沒有鎖定。
   - `backend/internal/adapters/postgres/eventstore.go:68` 雖會取得事件鎖，但 `:78` 只核對當次寫入 aggregate 的版本；建立提案時核對的是新節點。
   - `backend/internal/application/decision/edge_commands.go:47` 只確認原目標存在。
   - `backend/internal/application/gate/target_resolver.go:242` 核對的是 Gate 所指向的新提案版本。
   - `backend/cmd/server/wire.go:50` 使用預設交易設定；已讀取的 `go-ddd-adapters@v0.14.0/ports/database/pgx/txmanager.go:26` 明載預設為 Read Committed。

   因此，依程式路徑可構造：Apply 預檢讀到原節點 vN、42 位付費客戶；另一交易先提交 vN+1、50 位客戶；Apply 隨後仍以舊快照建立提案及客戶數為 42 的下架 Gate，並將 Plan 標為 applied，沒有回傳 409。事件鎖取得後沒有重驗原目標，無法補救。

   這是原始碼推導出的交錯執行情境，尚未以 PostgreSQL 重現。它使交接紀錄 `handoff-p5.md:17` 宣稱的目標版本漂移防護不完整，並影響規劃書 `docs/plan/stage2-allwill-workspace-plan.md:56` 的付費客戶下架審核資料。屬第一層高風險資料正確性缺陷。應在適當交易鎖取得後重驗原目標，並補上可控制交錯順序的回歸測試。

2. **[阻塞] R2 刪除了版本衝突測試對 Plan 狀態的既有斷言。**

   `backend/internal/application/plan/apply_test.go:661` 的 `TestApplyPlan_TargetVersionDriftConflictRollsBack` 現在只檢查 Conflict 與節點數，於 `:684` 結束；R1 原有的「失敗後 Plan 必須保持 ready」斷言已移除，且本案例沒有重試可間接覆蓋此條件。

   唯讀比較命令 `python3 -B -c …`：**exit 0**，輸出：

   ```text
   R1 drift test checks Plan remains ready: True
   R2 drift test checks Plan remains ready: False
   ```

   依本輪明定的第一層「刪改既有測試」規則列為阻塞。應恢復該斷言，保留原有回滾驗證範圍。

3. **[建議] 交接紀錄的主要受審版本欄位仍指向 R1。**

   `/Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/handoff-p5.md:7` 保留舊版本，`:26` 才列最新版本。本輪可依使用者指定版本及 R2 段落辨識，未因此審錯版本；建議更新主要欄位，將舊版本移入歷史紀錄。

**前輪問題的查證**

前輪四項問題已有對應修正，並非照抄既有評語：

- 型別一致性與較高風險取值：`apply.go:308`、`:374`。
- 既有 Active 高風險內容隔離：`apply.go:477`、`:557`。
- 下架提案者納入作者自簽防線：`apply.go:563`；回歸案例見 `apply_test.go:443`。
- 目標及外部邊端點的 Group ACL 預檢：`apply.go:295`、`:319`、`:331`。

上述為靜態查證；不能據此宣稱相關測試已在本輪通過。

**驗證結果**

以下 `B`、`R` 分別代表本報告列出的基準與受審版本；Git 使用 `/Library/Developer/CommandLineTools/usr/bin/git`。

| 檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，等於受審版本 |
| `git merge-base --is-ancestor B R` | exit 0 |
| `git diff --check B R` | exit 0，無輸出 |
| `git diff --name-status B R` | exit 0，僅新增規劃書 `:213–219` 允許的六個檔案 |
| `git diff --exit-code B R -- policy/gate-signoff-matrix.yaml backend/internal/application/plan/service.go backend/internal/domain/decision backend/internal/domain/gate backend/migrations` | exit 0，禁止修改範圍無差異 |
| 六個變更檔案的 `gofmt -l` | exit 0，無輸出 |
| `python3 -B -c …` 內容與行數檢查 | exit 0；六檔均與受審 commit 相同，行數為 45、155、693、684、214、230，皆不超過 700 行 |
| 兩個新增 application 實作檔的直接依賴檢查 | 未發現 adapters／pgx import；不代表完整遞迴依賴檢查 |
| 審查前後 `git --no-optional-locks status --porcelain` | 均 exit 0，無輸出 |

**未驗證項目與原因**

- 未執行規劃書 `docs/plan/stage2-allwill-workspace-plan.md:228` 的 `go vet`、`go test -race -count=1 -run 'Mapping|Apply|SoD|Restricted'` 與 domain 測試，也未執行交接紀錄所述的擴大測試、`go list`。這些指令可能建立快取或暫存產物，與嚴格唯讀要求衝突。
- 未執行 PostgreSQL 併發、原子回滾、HTTP 或瀏覽器驗證。`apply_test.go:63` 的交易替身自行保存與恢復記憶體快照，不能作為 PostgreSQL 交易行為的證明。
- `handoff-p5.md:36` 記載的自測 exit 0 未由本輪重跑確認。

**試跑觀察**

系統 Git 啟動器嘗試建立 `/tmp/xcrun_db-*` 快取而遭拒；改用實際 Git 執行檔後正常完成檢查。另一次 heredoc 命令在 shell 建立暫存檔時遭拒，exit 1；改用 `python3 -B -c` 完成同一檢查，未放寬權限。未修改檔案或執行 Git 寫入。

審查結論：需修正