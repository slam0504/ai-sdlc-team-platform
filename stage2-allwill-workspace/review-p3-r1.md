本輪發現 4 項阻塞問題，M3 尚未達到完成條件。以下問題均由原始碼路徑確認；未執行會寫入檔案或資料庫的測試。

基準 SHA：b423e7fbe7d22ee689b58a7d52ddd37081ab6a6f
受審 SHA：11f7a40fc1fe092a22caf6d444947df242100a90

**問題清單**

1. **[阻塞] 影響預覽會洩漏未授權節點的 ID 與關聯。**  
   `backend/internal/application/plan/service.go:464` 會排除未授權的下游節點，但 `service.go:499` 已將其連線加入 `propagated`，之後 `service.go:535` 未檢查端點權限便全部回傳。反例：可讀節點 A 被修改，而受限節點 B 以 `implements` 指向 A；B 雖不出現在 `Nodes`，`Edges` 仍包含 B 的 ID 與關係。此方向確實會傳播，依據為 `backend/internal/domain/decision/edge_semantics.go:18`、`:32`。  
   既有草稿端點檢查只檢查 `NodeDraft.ImpactEdges`（`service.go:412`），無法保護這批既有圖形連線。應對回傳連線的兩端執行 ACL 檢查，並補上跨群組下游節點案例。這是第一層權限缺陷，也違反 `docs/plan/stage2-allwill-workspace-plan.md:65`。

2. **[阻塞] 真實 AI 模式沒有收到訪談答案或授權知識內容。**  
   `backend/internal/adapters/planai/openai_compatible.go:319` 建立的 prompt 只包含基本欄位、`answer_count` 與 `context_node_count`；`ExistingQuestions`、`ExistingAnswers`、`ExistingDrafts`、`ApprovedContext` 的內容均未送出。呼叫端其實已提供這些資料（`backend/internal/application/plan/service.go:275`）。因此，相同 Plan、相同答案數量但完全不同的作答內容，會形成相同的上游請求，AI 無從依答案整理草稿。  
   成功契約測試僅檢查 Authorization、路徑與固定回應（`backend/internal/adapters/planai/planai_test.go:110`、`:166`），未檢查 request body，不能反證此缺陷。應傳送已授權內容並驗證答案、Other 與知識內容確實進入請求。這是第一層規格未達，依據為 `docs/plan/stage2-allwill-workspace-plan.md:151`、`:154`。

3. **[阻塞] AI 未產生當前層問題時，會保存無法繼續訪談的 Plan。**  
   `backend/internal/adapters/planai/openai_compatible.go:153` 只拒絕「問題與草稿同時為空」，所以「零問題＋一筆合法草稿」會成功。`backend/internal/application/plan/service.go:117` 接收空問題後，仍會建立及保存 Plan（`:125`、`:138`）。後續推進只發生於回答當前層問題時（`:235`、`:242`），此時卻沒有題目可答。下一層生成也有相同缺口（`:283`）。  
   領域層沒有補救：`backend/internal/domain/plan/aggregate.go:121` 允許空問題，`:255` 對新增空問題直接成功。應依目前訪談狀態驗證生成結果，缺少必要問題時拒絕保存或明確處理推進。這是第一層三層訪談完成條件未達，依據為 `docs/plan/stage2-allwill-workspace-plan.md:154`。

4. **[阻塞] Plan 的 ACL 與內容可能讀到不同版本，造成並行更新時越權讀取。**  
   `backend/internal/adapters/postgres/plan_repo.go:59` 先讀 `source_groups`，`:75` 再分別讀取問題、答案、草稿；這條讀取路徑未建立一致快照。`ListByBU` 亦分開讀取（`:115`、`:123`）。Application 隨後直接依組合出的舊 ACL 判斷權限（`backend/internal/application/plan/service.go:153`、`:170`）。  
   可成立的交錯順序為：讀者取得僅含 core 群組的 metadata → 寫者提交新增受限群組及其生成內容 → 讀者取得新版子資料 → 以舊 `source_groups` 通過檢查並回傳新版內容。寫入交易與樂觀鎖（`plan_repo.go:151`）不能保證這批分開執行的讀取一致。應讓 ACL 與子資料來自同一快照，或以版本重驗並重試，並加入可控制交錯順序的測試。這是第一層權限缺陷；本輪未實跑並行重現。

5. **[建議] 交接紀錄應使用測試實際讀取的資料庫環境變數。**  
   `../ai-sdlc-team-platform-records/stage2-allwill-workspace/handoff-p3.md:23`、`:35` 使用 `DATABASE_URL`，但測試 helper 讀取的是 `TEST_DATABASE_URL`（`backend/internal/testutil/pgtest.go:25`）。目前預設網址恰好相同，尚不足以判定原測試失敗；換環境時卻可能連到非預期資料庫。

**驗證結果**

以下均為本輪實測：

- `git merge-base --is-ancestor`：exit 0，基準為受審版本的祖先。
- `git diff --name-status`、`--numstat`：exit 0，共新增 10 檔、3,375 行，未修改或刪除既有測試。對照規劃書 `:156–170`，修改範圍符合 M3。
- `git diff --check`：exit 0，無差異空白錯誤。
- `gofmt -l` 檢查全部 10 檔：exit 0，無輸出。
- Python 唯讀檢查：exit 0；範圍外檔案為空、超過 700 行檔案為空，最大 681 行；Application 正式程式的直接 import 未包含禁止依賴。這是靜態檢查，未替代 `go list`。
- `git diff --exit-code` 對受審版本：exit 0；審查前後 `git status --porcelain` 均為空。
- 本機遠端追蹤分支指向受審版本；未連線確認遠端目前狀態。

**未驗證項目與原因**

- 未執行 `go vet`、`go test -race -count=1`、`go list`：Go 可能建立編譯快取與暫存檔，與本次嚴格唯讀限制衝突。
- 未執行 PostgreSQL 測試及上述並行反例：測試會建立 schema、套用 migration、寫入及刪除資料，見 `backend/internal/testutil/pgtest.go:47`、`:66`、`:75`。
- 交接紀錄 `:23–25` 的 exit 0 為執行者自述，本輪未重現，不列為獨立驗證通過。
- 外部 LLM 連線及 M4–M7 整合未驗證；交接紀錄 `:27–28` 已揭露，規劃書 `:26` 亦明訂外部連線驗證邊界。

**試跑觀察**

初始 `/usr/bin/git` 出現嘗試建立 `/tmp/xcrun_db-*` 快取遭拒的訊息；改用 `/Library/Developer/CommandLineTools/usr/bin/git` 後，唯讀檢查正常完成。未要求提權、未修改檔案、未執行 git 寫入。

審查結論：需修正