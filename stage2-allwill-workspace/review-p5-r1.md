本輪發現四項權限或高風險簽核缺陷，均屬第一層硬阻塞。以下為讀檔查證結果；未將交接紀錄的自測宣告視為本輪實測。

基準 SHA：194b346dba4524d8c3dad6d67334d3ba6ccfd978
受審 SHA：49de493954850600555840ac118abf39bf15d088

**問題清單**

1. **[阻塞] 既有節點的 Gate 選擇信任草稿型別與付費客戶數，可能開錯 Gate 或略過 Gate。**  
   `backend/internal/application/plan/apply.go:281` 僅在 `drop` 時保留既有付費客戶數；`:286` 始終以 `d.NodeType` 決定 Gate，卻沒有核對目標節點型別。實際更新 `:402` 不會更改既有節點型別。因此，草稿宣稱 `spec`、實際目標為 `promise` 時，會對商業承諾開出允許 builder 簽核的 `Gate1`；既有付費 `feature` 以客戶數零的草稿更新，也會略過 Gate 並覆寫客戶數。下游 `backend/internal/application/gate/target_resolver.go:71` 只核對版本，沒有補上型別驗證。這違反 `docs/plan/stage2-allwill-workspace-plan.md:54` 的映射契約。須驗證型別一致性，並依變更前後的實際風險決定 Gate，補上兩類回歸測試。

2. **[阻塞] 更新既有 Active 高風險節點時，待簽核內容已直接成為 Active 內容。**  
   `backend/internal/application/plan/apply.go:402` 直接呼叫 `ReviseNodeTx`；`backend/internal/domain/decision/aggregate.go:263` 立即替換內容，`:279` 重新計算風險，但不改變生命週期狀態。Apply 隨後才在 `apply.go:309` 開立 pending Gate。結果是既有 Active promise／spec 的新內容在簽核前仍為 Active；Gate 被拒絕也沒有撤回該更新的流程。核准規格 `docs/acceptance/stage2-allwill-workspace.md:16` 要求高風險建立 Proposed 與 pending Gate。須保留待核准修訂，或先明確拒絕尚未支援的既有 Active 高風險更新，並測試 pending／rejected 期間的內容與狀態。

3. **[阻塞] 高風險下架提案者可能簽核自己的提案。**  
   `backend/internal/application/plan/apply.go:359` 對高風險下架直接回傳既有節點，不記錄提案者的節點修訂事件。雖然 `:318` 傳入目前使用者作為 `AuthorUserID`，實際 resolver 在 `backend/internal/application/gate/target_resolver.go:89` 改用節點歷史作者，`:297` 優先取最近的節點建立／修訂者；禁止自簽名單同樣來自節點歷史與 owner（`:159`、`:185`、`:214`）。因此，若 seller 提案者不是原節點作者、修訂者或 owner，他仍可簽自己提出的下架案，再由 bu_owner 完成雙簽。這違反 `docs/plan/stage2-allwill-workspace-plan.md:212`。須將本次下架提案者納入實際禁止自簽名單，並以「既有節點作者與下架提案者不同」驗證。

4. **[阻塞] Apply 未重新檢查目標節點及外部影響邊端點的 Group 權限。**  
   `backend/internal/application/plan/apply.go:182` 僅檢查 Plan 的 Group；`:267` 取得目標後只核對版本，`:451` 對外部邊端點直接解析 ID。下游 `backend/internal/application/decision/queries.go:22` 與 `edge_commands.go:41` 只限制 BU。相較之下，既有預覽流程會在 `backend/internal/application/plan/service.go:302` 呼叫節點 Group 檢查，`:386` 明確拒絕不可讀端點。當可發布的 Plan 引用另一 Group 的節點，而套用者僅具有 Plan 的 Group 時，Apply 仍可能修改並回傳該節點，或建立連向受限節點的邊。須在交易內重新驗證所有既有端點的當前 Group 權限，失敗時不得留下寫入。

上述反例均由實際呼叫鏈查證，尚未動態重現。

**驗證結果**

以下以 `B`、`R` 代表上列兩個版本，Git 使用 `/Library/Developer/CommandLineTools/usr/bin/git`：

- `git merge-base --is-ancestor B R`：exit 0。
- `git diff --check B R`：exit 0，無輸出。
- `git diff --name-status B R`：exit 0，僅新增六個允許檔案，符合規劃書 `:213` 的範圍；沒有刪改既有測試。
- `git diff --exit-code B R -- policy/gate-signoff-matrix.yaml backend/internal/application/plan/service.go backend/internal/domain/decision backend/internal/domain/gate backend/migrations`：exit 0，禁止修改範圍無差異。
- 六個新增檔案的 `gofmt -l`：exit 0，無輸出。
- `python3 -B -c …` 唯讀檢查：exit 0；六檔內容均與受審 commit 相同，行數分別為 45、155、537、695、214、230，全部不超過 700 行；兩個新增 application 實作檔未直接 import adapters／pgx。此項不代表完整遞迴依賴檢查。
- 審查前後 `git --no-optional-locks status --porcelain`：均 exit 0、無輸出；HEAD 與受審版本一致。

**未驗證項目與原因**

- 未執行規劃書 `docs/plan/stage2-allwill-workspace-plan.md:228` 的 `go vet`、兩組 `go test -race -count=1`，以及交接紀錄宣稱的擴大測試與 `go list` 依賴檢查。這些指令可能建立編譯快取、暫存目錄或測試產物，與本輪嚴格唯讀要求衝突。
- 未執行 PostgreSQL 原子交易、併發、HTTP 或瀏覽器驗證。新增交易測試使用自行提供快照回復的 `txFakeStore.WithinTx`（`backend/internal/application/plan/apply_test.go:65`），不能據此確認真實 PostgreSQL 行為；HTTP 整合驗證另列於 M6（規劃書 `:231`）。
- 交接紀錄 `handoff-p5.md:20` 記載自測 exit 0，但本輪未重跑，不能列為獨立驗證通過。

**試跑觀察**

初次使用 `/usr/bin/git` 時，系統啟動器嘗試建立 `/tmp/xcrun_db-*` 快取而遭唯讀限制拒絕；後續改用上述實際 Git 執行檔，檢查正常完成，未放寬權限、未修改檔案或執行 Git 寫入。

審查結論：需修正