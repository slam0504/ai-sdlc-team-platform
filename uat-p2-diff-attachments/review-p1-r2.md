本輪需修正：一般切換路徑已改善，但無效 JSON 還原流程仍可將 A 節點附件雜湊送入 B 節點的 Gate1。

基準 SHA：98c95030e19a9eab1e645beb7a5d6f9584ba0b47
受審 SHA：9ff3e201532553f93b3d3666f6cba6d2cb05045b

**問題清單**

1. **[阻塞] 無效 JSON 阻止清除舊附件綁定，還原表單後可送往其他節點。**

   [GateInboxView.tsx:291](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:291) 先清除附件來源追蹤，再呼叫草稿合併函式；但該函式遇到無效 JSON 會直接保留原狀（[第 197 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:197)），因此 `structuredValues.spec_manifest` 仍保留 A 的雜湊。[第 333 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:333) 的還原按鈕會將這個值重新組成有效 JSON，開立處理則使用目前選取的 B 節點及該份綁定（[第 397 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/src/components/GateInboxView.tsx:397)）。

   重現步驟：選取 A 附件並填入 `base_commit` → 刪除進階 JSON 最後的 `}` → 切換 B → 按「捨棄無效 JSON 並還原為表單值」→ 開立 Gate1。

   本輪以 `node -e …` 將受審元件原始碼轉譯後，在記憶體中替代 React hooks 與 API，執行上述處理程式，**exit 0，確認擷取到錯誤請求**：

   ```text
   target_aggregate_id: node-B
   bindings.spec_manifest: sha256:aaaaaaaa…（64 個 a）
   old_attachment_dropdown_hidden: true
   ```

   同一測試工具執行正常 JSON 路徑時，切換 B 後 `spec_manifest` 為空。這表示下拉選單隔離已有作用，但草稿還原仍有資料正確性缺陷，依第一層硬阻塞判定需修正。

   修正須保留無效 JSON 草稿保護，同時確保還原或修復 JSON 後，不能恢復已切離節點的自動綁定。新增回歸測試目前涵蓋正常草稿及延遲回應，未涵蓋上述還原流程：[gate1-attachment-switch-race.spec.ts:177](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/gate1-attachment-switch-race.spec.ts:177)、[第 250 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/gate1-attachment-switch-race.spec.ts:250)。交接紀錄關於殘留問題已修正的敘述亦須隨修正更新：[handoff-p1.md:7](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/handoff-p1.md:7)。

2. **[建議] 修正 commit 缺少流程追蹤欄位。**

   `git show --format=fuller --no-patch 9ff3e20` **exit 0**，訊息只有 subject，缺少 `Refs:`、`Phase:`，也未標明審查輪次。格式依據：[草案:478](/Users/eason/playground/workflow/git-branch-workflow/git-branch-workflow-draft.md:478)。此項未達第二層重大三條件，不單獨阻擋。

**本輪獨立驗證**

- `node node_modules/typescript/bin/tsc --noEmit --incremental false`：**exit 0**。
- `ac_trace.py --verify-chain …/acceptance-approval-v1.md`：**exit 0**，v1 通過。核准檔的 `git ls-files --error-unmatch`、與 HEAD 差異檢查皆成功，歷史僅一筆建立紀錄。
- `ac_trace.py --coverage-only … --tests frontend/e2e`：**exit 0**，規格 6 案例與測試清單 6 列一致；這是原始碼對照，並非執行驗收。
- `git diff --check 98c9503 9ff3e20`、`git merge-base --is-ancestor 98c9503 9ff3e20`：各 **exit 0**。
- 紅燈 commit 至受審版本的六案例 E2E 原始檔差異檢查：**exit 0，無差異**；規格及 renderer／golden 所在目錄亦無變更。
- 審查前後 `git status --porcelain --untracked-files=all`：**exit 0，無輸出**。未修改檔案或執行 git 寫入。

**交接與完成條件證據核閱**

- 六案例斷言涵蓋版本前後差異、BU／群組隔離、留言及角色、獨立計算附件雜湊、重整持久化與 Gate1 開立：[uat-p2-diff-attachments.spec.ts:219](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:219)、[第 263 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:263)、[第 333 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:333)、[第 440 行](/Users/eason/playground/project/ai-sdlc-team-platform-p1/frontend/e2e/uat-p2-diff-attachments.spec.ts:440)。
- 原始紅燈 JUnit 為 **5 failures、1 error**；內容分別指向缺少歷程按鈕、路由、留言及附件功能，符合目標功能尚未實作：[playwright.xml:1](/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/ac-runs/95eb39ee/playwright.xml:1)。資料來源宣告與測試採本機資料庫、Go API 及瀏覽器的方式一致。
- 綠燈報告綁定本輪版本，記錄 **6/6 通過、測試指令 exit 0**：[acceptance-run-p1.md:7](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/acceptance-run-p1.md:7)；原始 JUnit 亦為 **6 tests、0 failures、0 errors**：[playwright.xml:1](/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/ac-runs/62e47047/playwright.xml:1)。
- 全量紀錄包含 Go 測試成功、前端建置成功及 **34 個 E2E 通過**，含本輪兩筆競態測試：[test-full-p1.log:2](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log:2)、[第 93 行](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log:93)、[第 126 行](/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log:126)。以上為既存證據核閱，未於本輪重跑。

**未驗證項目與原因**

- 未執行 `go vet ./...`、`go test -count=1 ./...`、`npm run build`、`npm run test:e2e`、`ac_trace.py --red／--run`：會產生快取、建置、測試或報告檔案；整合測試亦會寫入資料庫，不符合嚴格唯讀限制。
- 缺陷已重現至前端 API 請求內容，未以實際 React runtime、瀏覽器及資料庫驗證持久化結果。
- 未連線確認遠端已推送；僅確認本機 `origin/feat/uat-p2-diff-attachments-p1` 追蹤參照與受審版本相同。

**試跑觀察**

系統 git 嘗試建立暫存快取遭唯讀環境拒絕，後續改用 Command Line Tools git 完成檢查。首次記憶體測試工具因遍歷函式錯誤而失敗，修正工具後完成正常路徑對照及缺陷重現；未將該次工具錯誤視為產品測試失敗。

審查結論：需修正