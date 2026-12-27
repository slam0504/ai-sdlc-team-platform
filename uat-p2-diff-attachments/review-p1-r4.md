本輪需修正：R3 的 JSON 語法修復問題已排除，但取消附件選取後再切換節點，仍會送出舊節點的附件雜湊。

基準 SHA：98c95030e19a9eab1e645beb7a5d6f9584ba0b47
受審 SHA：934b01261539e56748f1865bd42ff9c4d347f382

**審查範圍與問題清單**

本輪為一般第 4 輪，審查完整差異，未套用 3C。實測變更共 26 檔，與 [handoff-p1.md:15](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/handoff-p1.md:15) 清單一致；檔案集合比對成功，exit 0。

1. **[阻塞] 取消附件選取會遺失來源追蹤，切換節點後仍送出舊雜湊。**

   重現步驟：在 Gate1 選取節點 A 的附件 → 填入 `base_commit` → 將附件選單改回「-- 選擇已登記圖說／BIM 附件 --」→ 切換節點 B → 開立關卡。過程中不修改 `spec_manifest` 或進階 JSON。

   [GateInboxView.tsx:623](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:623) 在空白選項分支清除兩個來源追蹤 ref，卻保留草稿內的 `spec_manifest`。切換節點時，[第 309 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:309) 因來源已空而不執行清除，也不建立失效雜湊紀錄；[第 453 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:453) 的送出檢查因此無法攔截。

   本輪以 `node -e` 在記憶體中轉譯受審元件，替代 React hooks 與 API，呼叫原始事件處理程式並擷取送出內容。檢查 **exit 1**，輸出摘要如下：

   ```text
   直接切換節點：stale=false
   修復 JSON 語法後切換：stale=false
   還原無效 JSON：stale=false
   手動覆寫雜湊：保留手動值
   取消附件選取後切換：stale=true
   request.target_aggregate_id=B
   request.bindings.spec_manifest=sha256:（64 個 a，來自 A）
   ```

   後端現有綁定驗證只檢查型別、非空值及必要欄位：[aggregate.go:383](/Users/eason/playground/project/ai-sdlc-team-platform-p1/backend/internal/domain/gate/aggregate.go:383)；決策節點目標解析亦未比對附件歸屬：[target_resolver.go:64](/Users/eason/playground/project/ai-sdlc-team-platform-p1/backend/internal/application/gate/target_resolver.go:64)。因此不能依賴後端排除此錯綁。此項屬資料正確性缺陷，且反例檢查失敗，依第一層判定需修正。

   修正應在取消選取時同步清除仍由附件自動帶入的值，或保留來源追蹤直到使用者實際覆寫；補上上述操作順序的回歸測試。現有第四筆測試涵蓋 JSON 修復，未涵蓋取消附件選取：[gate1-attachment-switch-race.spec.ts:395](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/gate1-attachment-switch-race.spec.ts:395)。

本輪無另列建議項目。

**完成條件與既存證據核閱**

- R3 指出的語法修復反例已排除：新邏輯會移除失效雜湊，[GateInboxView.tsx:393](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:393)；新增測試檢查清除後的表單、JSON、請求內容及 HTTP 422，[gate1-attachment-switch-race.spec.ts:426](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/gate1-attachment-switch-race.spec.ts:426)。本輪記憶體檢查亦通過此路徑。
- 六項 BDD 測試有實質斷言：版本差異與 ACL：[uat-p2-diff-attachments.spec.ts:219](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:219)；留言內容與群組隔離：[第 333 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:333)、[第 398 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:398)；獨立計算雜湊、重整持久化與 Gate1 開立：[第 440 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:440)。
- 最新驗收報告記錄受審版本 **6/6 通過、測試 exit 0**：[acceptance-run-p1.md:7](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/acceptance-run-p1.md:7)。本輪解析其原始 JUnit，確認 **6 tests、0 failures、0 errors、0 skipped**；紅燈 JUnit 為 **6 tests、5 failures、1 error、0 skipped**。兩次資料來源紀錄各六筆，均宣告 `fake`。
- 全量紀錄含 32 個 Go 套件成功輸出及 **36 個 E2E 通過**，包含四筆附件回歸：[test-full-p1.log:2](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log:2)、[第 93 行](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log:93)、[第 128 行](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log:128)。以上為既存證據核閱，未於本輪重跑。

**本輪獨立驗證**

- `node node_modules/typescript/bin/tsc --noEmit --incremental false`：**exit 0**。
- `ac_trace.py --verify-chain …/acceptance-approval-v1.md`：**exit 0**，v1 通過；核准檔已追蹤且與紀錄分支 HEAD 相同，兩項 git 檢查皆 **exit 0**。
- `ac_trace.py --coverage-only … --tests frontend/e2e`：**exit 0**，六個案例與六列測試清單一致；此為原始碼對照，並非執行驗收。
- `git diff --check 98c9503 934b012`、`git merge-base --is-ancestor 98c9503 934b012`：各 **exit 0**。
- 紅燈 commit 至受審版本的六案例 E2E 檔案，以及基準至受審版本的規格、renderer 與 agentbridge port，`git diff --exit-code` 均 **exit 0，無差異**。
- 審查前後工作樹檢查均 **exit 0、無輸出**；結束時 `git diff --exit-code HEAD` 為 **exit 0**。

**未驗證項目與原因**

- 未執行 `go vet ./...`、`go test -count=1 ./...`、`npm run build`、`npm run test:e2e`、`ac_trace.py --red／--run`：會產生快取、建置或報告檔案，整合測試亦會寫入資料庫，不符合嚴格唯讀限制。
- 本輪反例驗證至前端送出請求；使用替代 hooks 與 API，未以實際 React runtime、瀏覽器及資料庫驗證持久化結果。
- 未連線確認遠端推送；僅確認本機 `origin/feat/uat-p2-diff-attachments-p1` 追蹤參照等於受審版本。

**試跑觀察**

系統 git 嘗試建立暫存快取遭拒，後續改用 Command Line Tools git 完成檢查。首次記憶體檢查使用 heredoc，被 shell 因無法建立暫存檔而拒絕，exit 1；改用 `node -e` 後完成檢查。這些環境錯誤未列為產品缺陷；全程未修改檔案或執行 git 寫入。

審查結論：需修正