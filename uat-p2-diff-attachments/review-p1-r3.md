本輪需修正：還原按鈕已修好，但切換節點後只修復 JSON 語法，仍會將舊節點附件雜湊送往新節點。

基準 SHA：98c95030e19a9eab1e645beb7a5d6f9584ba0b47
受審 SHA：0bb86c20c92a76c45beb11110350e3933681eff5

**審查範圍與問題清單**

本輪為一般第 3 輪，審查基準至受審版本的完整差異，未套用 3C 限縮範圍。`git diff --numstat 98c9503 0bb86c2`：exit 0，26 檔，與 [handoff-p1.md:15](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/handoff-p1.md:15) 清單相符。

1. **[阻塞] 修復無效 JSON 仍會恢復已切離節點的自動綁定。**

   [GateInboxView.tsx:240](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:240) 在 JSON 無效時清除結構化欄位，但保留含舊雜湊的文字；切換節點又在 [第 311 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:311) 清除來源追蹤。之後只要補回 `}`，[第 384 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:384) 僅清除追蹤，仍於第 389–394 行將舊雜湊同步回表單。送出則使用目前選取的節點及該份 JSON：[第 423 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:423)。

   重現步驟：選 A 的附件 → 填入 `base_commit` → 刪除進階 JSON 最後的 `}` → 切換 B → **只補回 `}`，不修改雜湊** → 開立 Gate1。

   本輪以 `node -e` 從受審原始碼擷取清除、還原、文字變更及送出函式，在記憶體中轉譯執行；替代狀態 setter 與 API，擷取請求。檢查 **exit 1**：

   ```text
   還原按鈕：target=node-B，spec_manifest=null，檢查通過
   補回右括號：target=node-B，spec_manifest=sha256:（64 個 a），檢查失敗
   ```

   兩條路徑均確認切換後已清除結構化雜湊並保留無效草稿，因此反例針對的是修復語法後重新帶回舊值。這仍屬資料正確性缺陷，依第一層硬阻塞判定。

   新增測試只走還原按鈕：[gate1-attachment-switch-race.spec.ts:332](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/gate1-attachment-switch-race.spec.ts:332)，尚未涵蓋補回括號的路徑。上一輪已明列「還原或修復 JSON」均不得恢復舊自動綁定：[review-p1-r2.md:24](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/review-p1-r2.md:24)。

   修正應保留無效草稿，同時避免單純修復語法就恢復失效的自動綁定，補上對應回歸測試，並更新 [handoff-p1.md:7](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/handoff-p1.md:7) 的修正敘述。

本輪無另列建議項目。

**本輪獨立驗證**

- `node node_modules/typescript/bin/tsc --noEmit --incremental false`：**exit 0**。
- `ac_trace.py --verify-chain …/acceptance-approval-v1.md`：**exit 0**，v1 通過。核准檔的 `git ls-files --error-unmatch`、`git diff --exit-code HEAD` 均成功；歷史僅一筆建立紀錄。
- `ac_trace.py --coverage-only … --tests frontend/e2e`：**exit 0**，6 個規格案例與測試清單 6 列一致；這是原始碼對照，並非執行驗收。
- `git diff --check 98c9503 0bb86c2`、`git merge-base --is-ancestor 98c9503 0bb86c2`：各 **exit 0**。
- 紅燈 commit 至受審版本的六案例 E2E 檔案，以及基準至受審版本的規格、renderer／port 目錄，`git diff --exit-code` 均 **exit 0，無差異**。
- `git show --format=fuller --no-patch 0bb86c2`：**exit 0**，最新 commit 已補上 `Refs:`、`Phase:`，內文標明 R3。
- 審查前後 `git status --porcelain --untracked-files=all`：**exit 0，無輸出**。

**完成條件與既存證據核閱**

- 六案例斷言實際檢查版本差異、BU／群組隔離、留言內容與角色、獨立計算雜湊、重整持久化及 Gate1 開立：[uat-p2-diff-attachments.spec.ts:219](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:219)、[第 263 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:263)、[第 333 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:333)、[第 440 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:440)。
- 解析既存紅燈 JUnit：**6 tests、5 failures、1 error**；失敗內容對應缺少歷程按鈕、API、留言及附件功能：[playwright.xml:1](/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/ac-runs/95eb39ee/playwright.xml:1)。紅、綠兩次資料來源各 6 筆，均宣告 `fake`，與測試建立本機資料及使用測試環境的方式相符。
- 最新驗收報告記錄本次受審版本、6/6 通過及測試 exit 0：[acceptance-run-p1.md:7](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/acceptance-run-p1.md:7)。原始 JUnit 為 **6 tests、0 failures、0 errors、0 skipped**：[playwright.xml:1](/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/ac-runs/2e94cf1b/playwright.xml:1)。
- 全量紀錄包含 Go 套件成功、前端建置成功及 **35 個 E2E 通過**，含三筆附件切換回歸：[test-full-p1.log:2](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log:2)、[第 70 行](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log:70)、[第 93 行](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log:93)、[第 127 行](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log:127)。以上為既存證據核閱，未於本輪重跑。

**未驗證項目與原因**

- 未執行 `go vet ./...`、`go test -count=1 ./...`、`npm run build`、`npm run test:e2e`、`ac_trace.py --red／--run`：會產生快取、建置、測試或報告檔案；整合測試亦會寫入資料庫，不符合嚴格唯讀限制。
- 本輪反例驗證至前端送出請求內容；未以實際 React runtime、瀏覽器及資料庫確認持久化結果。
- 未連線確認遠端推送狀態；僅確認本機遠端追蹤參照等於受審版本。

**試跑觀察**

系統 git 嘗試建立暫存快取遭拒，後續改用 Command Line Tools git 完成唯讀檢查。首次記憶體檢查工具誤將 `setError(null)` 當成例外，exit 2；修正工具後完成還原路徑對照與語法修復反例。另一次搜尋使用不存在的檔名而 exit 2，已改依實際檔案清單查核。這些工具錯誤未列為產品缺陷；全程未修改檔案或執行 git 寫入。

審查結論：需修正