基準 SHA：8d56a597b048a0b5c1ed4607cce12294826cd7ab
受審 SHA：79e258c4a2cbff690206e181bd77fbddf92818c4

本輪判定需修正，有三項阻塞。以下路徑除另註外，皆相對於目標工作目錄。

**問題清單**

1. **[阻塞] Ops 開 Plan 的延遲回應可在切換 BU 後回寫舊 Plan。**  
   `frontend/src/stage2/WorkspaceShell.tsx:322` 的 `OpsFeedbackPanel` 沒有隨 BU 改變的 key；`frontend/src/stage2/OpsFeedbackPanel.tsx:27` 啟動請求後，僅依 hook 的 `isCurrent()` 判斷有效性。然而 `frontend/src/hooks/useAbortableAction.ts:31` 只在卸載時取消請求，`:62` 的有效性判斷不含 BU。切換 BU 不會卸載該元件，舊回應仍會經 `WorkspaceShell.tsx:327` 設定 `activePlan` 並開啟工作台。  
   受控記憶體探測實際載入元件與 hook，模擬 BU 重繪及延遲 API，輸出 `signalAbortedAfterBuSwitch:false`，且舊 BU callback 仍被呼叫；探測 exit `0`。這是局部重現，並非瀏覽器 E2E。此項違反 `docs/plan/stage2-allwill-workspace-plan.md:272` 的競態隔離要求，屬第一層阻塞。應讓 BU 改變使舊操作失效，並補延遲 `start-plan` 的測試。

2. **[阻塞] Apply plan 自行填入沒有實際來源的簽核證據。**  
   `frontend/src/stage2/PlanWorkbench.tsx:42` 至 `:56` 直接拼接 `sha256:…`、遷移計畫摘要、`manifest://…` 與 `base_commit: plan-…`，未取得對應文件、內容摘要或 Git commit；`:185`、`:192` 將它們送入正式 Apply API。後端在 `backend/internal/application/plan/gate_mapping.go:159` 僅檢查這些字串非空，並在 `backend/internal/application/plan/apply.go:425` 傳入 Gate。  
   `policy/gate-signoff-matrix.yaml:36` 要求鎖定規格與 base commit，`:174` 要求付費客戶下架附遷移計畫；目前生成的字串無法證明這些資料存在。此項符合第二層三條件：位於核心 Apply／簽核路徑、會記錄錯誤證據、現有驗證只檢查非空而不報錯。應取得並呈現真實證據；資料不足時阻止送出。

3. **[阻塞] Mindmap 自動化驗收未達明訂完成條件。**  
   `docs/plan/stage2-allwill-workspace-plan.md:269` 明訂瀏覽器須斷言 `New`、`Stale`、`Unchanged` 節點與影響邊。但 `frontend/e2e/stage2-workspace.spec.ts:188` 至 `:195` 僅檢查三個摘要標籤存在，以及 `New` 節點至少兩個；沒有驗證 Stale／Unchanged 節點或 SVG 影響邊。摘要標籤在 `frontend/src/stage2/Mindmap.tsx:98` 即使數量為零仍會呈現，因此不能替代節點斷言。  
   此項屬第一層完成條件未達。應建立包含三類節點與影響邊的資料，逐項驗證實際渲染結果。

**驗證結果**

- `cd frontend && npm run typecheck`：exit `0`。
- `git diff --check 8d56a597..79e258c`：exit `0`。
- 指定兩端版本比較禁止修改範圍：`git diff --exit-code 8d56a597..79e258c -- frontend/e2e/race-isolation.spec.ts frontend/src/hooks backend docs/acceptance/stage2-allwill-workspace.md`：exit `0`，無差異。
- 唯讀 Python 檢查：exit `0`；13 個變更檔案均在允許範圍內，最大 482 行；原 App 的 8 個靜態 `data-testid` 均保留。
- 核對紅燈原始 JUnit：`.scratch/ac-runs/66a881a5/playwright-junit.xml:1` 記錄兩項測試、兩項失敗；`:16`、`:54` 顯示失敗於尚未存在的 Stage 2 UI，與外部交接紀錄目錄下 `red-m7.md:28`、`:29` 相符。
- 紅燈後測試修改僅增加 Seller 登入及重新開啟 Plan，沒有移除斷言；`git diff 12d88291..79e258c -- frontend/e2e/stage2-workspace.spec.ts`：exit `0`。Seller 確認低風險節點的依據可見 `backend/internal/application/plan/apply.go:138`。
- 審查前後 `git status --porcelain=v1` 均無輸出，exit `0`。

**未驗證項目與原因**

- 未執行 `npm run build`：會寫入建置產物。
- 未執行 `npm run test:e2e`：`frontend/e2e/global-setup.ts:13` 會建置；`frontend/e2e/helpers/test-server.ts:239`、`:246`、`:249`、`:255` 會刪建資料庫 schema、建立目錄與編譯程式，超出嚴格唯讀範圍。
- 未重跑 `ac_trace.py --red`：會執行上述測試並寫入證據。
- 交接宣稱的 10/10 綠燈未獨立重跑。`frontend/test-results/.last-run.json:2` 雖記錄 `passed`，仍不足以核對完整測試數與受審版本；10/10 目前屬交接紀錄主張（外部 `handoff-p7.md:29`）。
- 未向遠端查詢推送狀態，因此未獨立確認交接中的「已推送」。

**試跑觀察**

- Git 指令雖回傳 `0`，Apple 工具鏈仍回報無法建立 `/tmp/xcrun_db-*` 快取；未提升權限。
- 初次記憶體探測使用 heredoc，被 shell 的暫存檔限制拒絕，exit `1`；改為不落檔參數後執行。另一次轉譯探測設定不完整而 exit `1`，補明來源檔名及 ES2022 後重跑成功。這些是探測工具失敗，未計為產品測試失敗。

審查結論：需修正