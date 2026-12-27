本輪需修正：第 1 輪的權限與正式 AI 範本問題已有對應修正，但 Gate 表單仍會在 JSON 格式錯誤時，無聲撤銷財務金額覆寫。

基準 SHA：71d115ab8a303731e778faa93b1b08533de5e784
受審 SHA：632a91a2d17c2c10d0ba0c4ef883b6be39f7a195

以下程式路徑相對於目標工作目錄；「紀錄」相對於 `../ai-sdlc-team-platform-records/uat-p1-construction-pack/`。本輪審查完整基準差異，非 3C 確認輪。

**1. 問題清單**

1. **[阻塞] JSON 尚有格式錯誤時，修改結構化欄位會無聲恢復舊金額。**

   `frontend/src/components/GateInboxView.tsx:275` 遇到無效 JSON，只保留新文字，結構化資料仍是舊值；接著修改工期時，`:224` 至 `:232` 從舊資料重建整份 JSON，覆蓋使用者正在編輯的內容。

   本輪抽取實際函式，在記憶體執行以下反例，`node -e` **exit 0，成功重現**：

   ```text
   原始追加減帳金額：25000000
   JSON 改成：30000000，另加入 custom_override_tag，但留下尾逗號
   再修改工期：18個月 → 19個月

   結果：
   change_order_amount = 25000000
   schedule_days = 19個月
   custom_override_tag 遺失
   JSON 重新變成合法物件
   ```

   探針同時確認：修改工期前，`parseBindingsJSON` 回傳格式錯誤；修改後卻回傳含舊金額的合法物件。提交正是使用這份物件（同檔 `:305`、`:321`），後端只驗證型別、值與必填鍵，無法辨識使用者的覆寫遭撤銷（`backend/internal/domain/gate/aggregate.go:383`）。

   **判定：符合第二層重大三條件**：涉及財務金額、撤銷使用者明確輸入、無錯誤提示且既有回歸測試只涵蓋合法 JSON（`frontend/e2e/gate-bindings-sync.spec.ts:84` 至 `:99`）。

   應保留無效 JSON 草稿並明確阻止衝突編輯，或要求明確處理後才重建資料；新增獨立回歸測試，確認格式錯誤不會被轉成可提交的舊金額。

2. **[建議] 第 1 輪的共享答案與 Presence 斷言建議仍適用。**

   共享聊天只斷言另一位使用者看到提問與作者，沒有比對該訊息的 AI 回答（`frontend/e2e/uat-p1-construction-pack.spec.ts:407` 至 `:413`）；Presence 分別比對作者與「編輯中」，未限定為同一成員（`:508` 至 `:513`）。可另加獨立測試強化，不必修改已凍結的紅燈測試檔。此項未證明實際功能錯誤，維持建議。

**2. 第 1 輪修正與交接核對**

- **共享問答權限修正成立於程式路徑。** 呼叫 AI 前已將 BU 與群組縮限為目標 BU 的共用範圍（`backend/internal/application/meeting/service.go:128` 至 `:135`）；下游仍檢查檢索結果不得超出範圍（`backend/internal/application/collab/service.go:92`）。新增整合測試包含個人查詢可見機密節點的對照，以及共享回答、引用、持久化紀錄不得包含機密節點的斷言（`backend/internal/e2e/meeting_collab_test.go:60`、`:117`、`:154`）。本輪未重跑該測試。
- **正式 AI 範本傳遞修正成立於程式路徑。** `Generate` 會驗證範本，模型輸入包含 `domain_pack` 與營造指引（`backend/internal/adapters/planai/openai_compatible.go:87`、`:384`、`:404`）；新增測試經 HTTP 擷取請求內容（`backend/internal/adapters/planai/openai_compatible_test.go:31`、`:106`）。此證據不代表線上模型輸出品質已驗收。
- **合法 JSON 交替編輯已修正，無效 JSON 分支尚未完成。** 本輪探針確認合法覆寫會保留金額與自訂鍵；上述阻塞反例仍成立。因此交接的「全部 3 項阻塞問題修正」需隨後續修正更新（紀錄 `handoff-p1.md:3`）。
- 實際差異為 32 檔，與交接清單相符（`git diff --numstat 71d115ab 632a91a2`，exit 0；紀錄 `handoff-p1.md:31` 至 `:48`）。

**3. 驗證結果**

本輪實際執行：

- 前端：`node node_modules/typescript/bin/tsc --noEmit --incremental false`，**exit 0**。
- 差異：`git diff --check 71d115ab 632a91a2`，**exit 0**。
- 祖先關係：`git merge-base --is-ancestor 71d115ab 632a91a2`，**exit 0**。
- 紅燈測試保留：`git diff --exit-code 61c4493a 632a91a2 -- docs/acceptance/uat-p1-construction-pack.tests.md frontend/e2e/uat-p1-construction-pack.spec.ts`，**exit 0**。
- 相容性：既有 001／002／003 migration、`decision/types.go`、`gate/binding_policy.go` 與核准規格的差異檢查均 **exit 0**。
- 規格雜湊：Node 重算 Git blob SHA-1 為 `5396fc99aabcf9209e279edf6db6b4265f5b7c82`，符合核准紀錄 `acceptance-approval-v1.md:6`，**exit 0**。
- 財務編輯探針：合法 JSON 保留覆寫；含尾逗號的 JSON 則恢復舊金額，兩次探針均 **exit 0**。
- 審查前後 `git status --porcelain=v1` 均無狀態項目。

另已讀取既有結果，**不是本輪重跑**：

- 驗收 XML：6 tests、0 failures／errors／skipped（`.scratch/ac-runs/d77e0dae/playwright.xml:1`）；報告標示受測版本為本輪受審版本（紀錄 `acceptance-run-p1.md:12`）。
- 全量日誌列出 Go 套件通過、前端建置完成及 25 個 E2E 通過（紀錄 `test-full-p1.log:1`、`:64`、`:111`）。這些通過紀錄未涵蓋本輪發現的無效 JSON 反例。

**4. 未驗證項目與原因**

- 未執行 `go vet ./...`、`go test -count=1 ./...`：需要編譯暫存；整合測試亦會建立、刪除資料庫 schema（`backend/internal/testutil/pgtest.go:47`、`:75`）。
- 未執行 `npm run build`、`npm run test:e2e`、`ac_trace.py --red／--run`：會寫入建置或驗收產出；E2E 另會建立 schema 與編譯伺服器（`frontend/e2e/global-setup.ts:13`；`frontend/e2e/helpers/test-server.ts:246`、`:255`）。依嚴格唯讀要求未執行。
- 未進行真實外部 LLM 呼叫；交接亦明列此限制（紀錄 `handoff-p1.md:28`）。
- 未取得獨立階段規劃書及逐檔授權清單，因此只能核對核准規格與交接，不能確認完整範圍授權；亦未即時查證遠端推送狀態。

**5. 試跑觀察**

系統 Git 啟動時嘗試建立 `/tmp/xcrun_db-*` 快取，被唯讀環境拒絕；上述 Git 查核仍回傳 exit 0。全程未提升權限、未修改檔案、未執行 Git 寫入操作。

審查結論：需修正