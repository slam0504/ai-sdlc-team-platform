本輪需修正：發現 1 項 Gate1 附件綁定錯誤，可將上一個節點的圖說雜湊送入目前節點的關卡。

基準 SHA：98c95030e19a9eab1e645beb7a5d6f9584ba0b47
受審 SHA：b17481c13079f4868c41100fccbac66ebb424855

**問題清單**

1. **[阻塞] 切換 Gate1 目標節點時，舊附件仍可被選取並送出。**  
   [GateInboxView.tsx:275](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:275) 在切換節點時只清除已選雜湊，未立即清除舊附件清單；新請求完成前，下拉選單仍顯示上一節點附件，而且只因 JSON 無效才停用（同檔第 480、489 行）。選取後會將舊附件雜湊寫入 `spec_manifest`（第 491 行），開立請求則使用目前選取的節點 ID（第 362 行）。

   重現流程：先載入 A 的附件 → 切換 B 並延遲其附件回應 → 選取仍顯示的 A 附件 → B 回傳空清單 → 開立 Gate1。直接擷取正式 effect、選取處理與開立處理程式，在純記憶體執行，`node -e …` **exit 0**，觀察到：
   ```text
   result: REPRODUCED
   target_node: node-B
   selected_attachment_node: node-A
   after_B_load_attachment_count: 0
   ```
   開立請求中的 `spec_manifest` 仍為 A 的雜湊。這是資料正確性缺陷，依第一層硬阻塞判定需修正。現有驗收只測試單一節點成功綁定，未涵蓋切換期間：[uat-p2-diff-attachments.spec.ts:470](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:470)。

   修正應讓附件清單及自動帶入的綁定與目標節點一致，載入期間避免選取舊附件，並補上上述延遲回應測試。

**本次獨立驗證**

- `node node_modules/typescript/bin/tsc --noEmit --incremental false`：**exit 0**。
- `ac_trace.py --verify-chain …/acceptance-approval-v1.md`：**exit 0**，v1 通過；核准紀錄已追蹤且與紀錄分支 HEAD 一致，僅一筆建立紀錄。
- `ac_trace.py --coverage-only …`：**exit 0**，規格 6 案例、測試清單 6 列對照通過；此項是原始碼對照，並非執行驗收。
- `git diff --check`：**exit 0**；基準為受審版本祖先。紅燈 commit 至受審版本的 E2E 測試檔無差異，規格亦未修改。
- 審查前後 `git status --porcelain --untracked-files=all` 均無輸出；未修改檔案或執行 git 寫入。

**交接與既存證據核閱**

- 六案例完整驗收報告記錄 **6/6 通過、測試指令 exit 0**：[acceptance-run-p1.md:7](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/acceptance-run-p1.md:7)。
- 原始紅燈 JUnit 顯示失敗發生於缺少歷程按鈕、缺少路由、交接包缺少留言、缺少附件區域等目標功能；不是僅因環境啟動失敗。例如：[playwright.xml:16](/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/ac-runs/95eb39ee/playwright.xml:16)。
- 附件案例以獨立計算的 SHA-256 比對 UI，並驗證重整及 Gate1 開立：[uat-p2-diff-attachments.spec.ts:440](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:440)。
- 全量紀錄包含 Go 套件成功輸出、前端建置成功及 **32 個 E2E 通過**：[test-full-p1.log:2](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log:2)、[test-full-p1.log:123](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log:123)。這些是既存執行證據，未在本輪重跑。

**未驗證項目與原因**

- 未執行 `go vet ./...`、`go test -count=1 ./...`、`npm run build`、`npm run test:e2e`、`ac_trace.py --red／--run`：會產生建置、測試或報告檔案；整合測試也會寫入資料庫，不符合本輪嚴格唯讀限制。
- 上述錯誤已重現至前端開立請求內容，未以瀏覽器及資料庫重跑持久化流程。
- 遠端已推送狀態未確認：`git ls-remote --heads origin feat/uat-p2-diff-attachments-p1` **exit 128**，DNS 解析失敗；後續唯讀查詢的提權申請遭工具拒絕，訊息為 `approval request failed`。

**試跑觀察**

系統 `/usr/bin/git` 嘗試建立暫存快取而遭唯讀限制拒絕；後續改用 Command Line Tools 的 git，完成本機唯讀檢查。首次以 heredoc 執行重現亦遭暫存檔限制拒絕，改用不落檔的 `node -e` 完成。

審查結論：需修正