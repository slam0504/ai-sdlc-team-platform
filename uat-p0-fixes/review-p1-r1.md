本輪發現 1 項阻塞：背景輪詢可能在使用者開始修訂後更新版本號，使舊草稿略過衝突偵測。

基準 SHA：cf1c519d2b38ba4358c1f4dcf47cca286f9f2dae
受審 SHA：1ba1822897f3a5a02058e3dc40b634f98c844541

**問題清單**

1. **[阻塞] 輪詢回應未重新檢查編輯狀態，可能造成他人修改被覆寫。**  
   [NodeDetailDrawer.tsx:162](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/stage2/NodeDetailDrawer.tsx:162) 只在請求開始時判斷編輯狀態；非編輯分支收到回應後，只檢查請求序號便更新 `node`（同檔:173–176）。使用者點擊修訂時並未取消既有輪詢（同檔:417–424）。

   可發生的順序是：畫面顯示 v1 → 輪詢取得同事的 v2、回應尚未送達 → 使用者開始編輯 v1 → 輪詢回應把 `node` 更新為 v2，草稿仍來自 v1。儲存時使用 `node.aggregate_version`（同檔:263），並轉成 `If-Match`（[api.ts:545](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/stage2/api.ts:545)），因此可能以 v2 版本號送出舊內容，略過應有的衝突提示。

   本輪抽出受審檔的實際輪詢 callback，以延遲 Promise 控制時序，結果為：

   ```text
   對照組：請求開始前已編輯 → nodeVersion=1
   競態組：請求期間開始編輯 → nodeVersion=2，仍保留 v1 草稿
   編輯版本不得前進的斷言失敗，exit 1
   ```

   這是第一層資料正確性缺陷；實際資料庫覆寫未於本輪執行。請在進入編輯時使既有輪詢失效，並在套用回應前重新檢查編輯狀態，補上此時序的回歸測試。

2. **[建議] 分別驗證 To Answer 的獨立重新載入能力。**  
   [uat-p0-fixes.spec.ts:199](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p0-fixes.spec.ts:199) 先進入 Plans，再於同檔:207 切換 To Answer；Plans 的重新載入已包含待答資料（[WorkspaceShell.tsx:224](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/stage2/WorkspaceShell.tsx:224)）。因此，即使 To Answer 自己沒有重新載入，這段測試仍可能通過。建議在 Plans 載入完成後再產生新的待答資料，直接切換 To Answer 驗證。

**驗證結果**

| 檢查 | 本輪結果 |
|---|---|
| `node frontend/node_modules/typescript/bin/tsc --noEmit -p frontend/tsconfig.json` | exit 0 |
| 指定範圍 `git diff --check` | exit 0 |
| `git merge-base --is-ancestor` | exit 0，基準為受審版本祖先 |
| 紅燈 commit 至受審版本的新增測試與清單 `git diff --exit-code` | exit 0，無差異 |
| 基準至受審版本的核准規格與四支既有 E2E `git diff --exit-code` | exit 0，無差異 |
| 實際輪詢 callback 的記憶體競態檢查 | exit 1，重現上述版本不一致 |
| `git status --porcelain` | exit 0，無輸出 |

七個變更檔案與 [handoff-p1.md:16](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/handoff-p1.md:16) 的清單一致。規格的 `git hash-object` 結果也符合 [acceptance-approval-v1.md:6](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/acceptance-approval-v1.md:6)。

已直接核對既存原始 JUnit：紅燈為 6 案失敗、無 errors／skips；綠燈為 6 案通過、無 failures／errors／skips。證據分別為 [.scratch/ac-runs/71e2abf9/playwright.xml:1](/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/ac-runs/71e2abf9/playwright.xml:1) 與 [.scratch/ac-runs/6964e1ff/playwright.xml:1](/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/ac-runs/6964e1ff/playwright.xml:1)。這些是既存執行證據，不能涵蓋本輪新增辨識的競態。

**未驗證項目與原因**

- 未重跑 `npm run build`、`npm run test:e2e`、`ac_trace.py --red／--run`：建置會寫入產物；E2E 也會建立資料庫 schema、編譯檔案及清理資料，違反本輪唯讀限制。依據：[global-setup.ts:13](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/global-setup.ts:13)、[test-server.ts:239](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/helpers/test-server.ts:239)、同檔:246–255。
- 交接聲稱的完整 **17 passed**，本輪僅取得 [handoff-p1.md:14](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/handoff-p1.md:14) 的敘述，未取得對應完整原始輸出，未獨立確認。
- 未實測瀏覽器與資料庫中的競態覆寫；目前證據是實際 callback 的受控記憶體重現及儲存程式路徑。

**試跑觀察**

系統 `git` 包裝程式曾出現建立 `/tmp/xcrun_db-*` 快取遭拒的訊息；後續改用 CommandLineTools 的實體 Git 執行唯讀檢查，未再出現該訊息。未修改檔案或執行 Git 寫入。

審查結論：需修正