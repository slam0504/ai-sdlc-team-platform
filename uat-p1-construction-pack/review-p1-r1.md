本輪需修正：發現群組資料外洩、正式 AI 路徑忽略產業範本，以及財務金額被無聲覆寫三項阻塞問題。

基準 SHA：71d115ab8a303731e778faa93b1b08533de5e784
受審 SHA：9d43ecb301e50d7057dce0c02e8754806f2e8ddd

以下程式路徑相對於目標工作目錄；紀錄路徑相對於 `../ai-sdlc-team-platform-records/uat-p1-construction-pack/`。

**1. 問題清單**

1. **[阻塞] 共享問答將受限群組內容發布到 BU 共用群組。**  
   `backend/internal/application/meeting/service.go:126` 將提問者完整 Principal 傳給 AI；`backend/internal/domain/collab/scope.go:34` 保留其全部群組，檢索因此可以包含 `grp-exec` 等受限資料。但 `meeting/service.go:138` 將整份回答標記為 BU 的 `VisibilityGroup`，歷史查詢只檢查這個標記（`backend/internal/adapters/postgres/meeting_repo.go:44`）。
   
   具體反例：具備 `grp-exec` 與 `grp-alpha-core` 的 BU Owner 提問後，只具備 `grp-alpha-core` 的 Builder 就能讀到回答。現有 mock provider 也會把檢索節點的 ID、標題放進回答，並非只有正式模型才可能發生（`backend/internal/adapters/llm/mock_provider.go:63`、`:73`；帳號群組見 `seed/mock_directory.yaml:30`、`:44`）。
   
   **判定：第一層權限硬阻塞。** 應限制共享回答的檢索範圍，或保留來源群組限制並在讀取時完整檢查；補上同 BU、不同群組的自動化反例。

2. **[阻塞] `construction_epc` 僅在 mock adapter 生效，正式 AI adapter 收不到選擇。**  
   新欄位已由應用層傳入（`backend/internal/application/plan/service.go:111`、`:268`），但 `backend/internal/adapters/planai/openai_compatible.go:374–389` 手動建立的模型輸入完全沒有 `DomainPack`。因此其他輸入相同、只改產業範本時，送給模型的內容仍完全相同；營造問卷與草案的分支目前只存在於 `mock.go:66`、`:313`。
   
   `openai_compatible` 是實際可選的執行路徑（`backend/internal/adapters/planai/registry.go:135`），規格要求依所選範本產生問卷與草案（`docs/acceptance/uat-p1-construction-pack.md:30–38`）。
   
   **判定：第一層規格未達。** 應將範本及必要指引傳入正式 adapter，並以擷取模型請求的契約測試確認選擇確實影響輸入。

3. **[阻塞] 編輯結構化欄位會撤銷已覆寫的財務金額。**  
   JSON 編輯只更新 `bindingsText`（`frontend/src/components/GateInboxView.tsx:385`）；之後修改任何結構化欄位，卻從舊的 `structuredValues` 重建整份 JSON（`:192–196`）。
   
   已用原始函式在記憶體內重現：
   
   ```text
   JSON 手動覆寫追加減帳金額：30000000
   再修改工期：18個月 → 19個月
   最終追加減帳金額：25000000
   ```
   
   提交使用的正是被覆蓋後的 JSON（`:217–233`）；後端綁定驗證只檢查格式、型別及必填鍵，無法辨識金額遭撤銷（`backend/internal/domain/gate/aggregate.go:383–419`）。
   
   **判定：符合第二層重大三條件**：涉及金額、跳過使用者明確覆寫、無錯誤提示且現有測試未涵蓋。應統一欄位與 JSON 的資料來源，或明確隔離編輯模式，並新增交替編輯的回歸測試。

4. **[建議] 加強共享答案及 Presence 的測試斷言。**  
   共享聊天測試只確認 B 看見提問與作者，沒有比對 AI 回答（`frontend/e2e/uat-p1-construction-pack.spec.ts:407–413`）；Presence 則分別確認作者與「編輯中」文字，未限定兩者屬於同一成員標記（`:508–513`）。建議以訊息／成員為單位驗證，避免其他內容讓測試誤判通過。

**2. 驗證結果**

- 前端型別檢查：於 `frontend` 執行 `node node_modules/typescript/bin/tsc --noEmit --incremental false`，**exit 0**。
- Git 差異檢查：`git diff --check 71d115ab 9d43ecb3`，**exit 0**；祖先關係檢查亦為 **exit 0**。
- 測試保留：紅燈 commit 至受審版本的新增 E2E 與測試清單無差異，`git diff --exit-code 61c4493a 9d43ecb3 -- …` 為 **exit 0**。
- 相容性靜態檢查：既有三份 migration、`decision/types.go`、`gate/binding_policy.go` 均無差異，對應 `git diff --exit-code` 為 **exit 0**。
- 核准規格雜湊：以 Node 重新計算 Git blob SHA-1，符合核准紀錄的 `5396fc99aabcf9209e279edf6db6b4265f5b7c82`，**exit 0**。
- 財務覆寫探針：抽取原始函式並於記憶體執行，**exit 0，成功重現問題 3**。同時確認 `9.5%／12%／14.5%` 的警示判斷分別為 `true／false／false`；此結果限函式層級。
- 既有證據核對：紅燈 XML 為 5 failures、1 error；綠燈 XML 為 6 tests、0 failures/errors/skipped（`.scratch/ac-runs/6610d178/playwright.xml:1`、`.scratch/ac-runs/978e655a/playwright.xml:1`）。全量日誌記載 24 passed（紀錄 `test-full-p1.log:110`）。**這些是本輪讀取的既有結果，不是本輪重跑結果。**
- 審查前後 `git status --porcelain=v1` 均無狀態項目，**exit 0**。

**3. 未驗證項目與原因**

- 未執行 `go vet ./...`、`go test ./...`：Go 工具需要編譯暫存；整合測試亦會建立、移除資料庫 schema（`backend/internal/testutil/pgtest.go:47`、`:75`）。
- 未執行 `npm run build`、`npm run test:e2e`、`ac_trace.py --red／--run`：會產生建置、測試報告及驗收檔案；E2E 另會編譯伺服器並修改資料庫（`frontend/e2e/global-setup.ts:13`；`frontend/e2e/helpers/test-server.ts:246–255`）。
- 群組外洩與正式 AI 範本問題完成程式路徑查核，未進行會寫入資料的 HTTP 重現或外部模型呼叫。
- 未取得獨立階段規劃書及逐檔允許修改清單；本輪依核准規格與交接清單核對，不能據此確認完整範圍授權。交接列出的 27 檔與實際差異一致（紀錄 `handoff-p1.md:28–44`）。

**4. 交接核對與試跑觀察**

交接記載的六案例通過有既有 XML 支持，但「未驗證：無」不足以涵蓋上述群組差異、正式 provider 與交替編輯情境，應隨修正更新（紀錄 `handoff-p1.md:20–26`）。

系統 Git 啟動時嘗試建立 `/tmp/xcrun_db-*` 快取，被唯讀環境拒絕；各項 Git 查核仍回傳 exit 0。首次記憶體探針使用 here-document，也因 shell 需要暫存檔而以 exit 1 停止；改用不建立檔案的 `node -e` 後完成。全程未提升權限、未修改檔案、未執行 Git 寫入操作。

審查結論：需修正