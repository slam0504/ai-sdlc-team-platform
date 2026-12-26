基準 SHA：8d56a597b048a0b5c1ed4607cce12294826cd7ab
受審 SHA：54b9aaecc877f59ab7ade62e204f356f608c9519

本輪有 1 項阻塞、2 項建議。已審查完整變更範圍及交接紀錄，全程未修改檔案、未執行 git 寫入。以下程式路徑相對於目標工作目錄；紀錄路徑相對於 `/Users/eason/playground/project/ai-sdlc-team-platform-records/`。

**問題清單**

1. **[阻塞] 影響預覽尚未取得，就能提交空影響圖的簽核證據。**

   `frontend/src/stage2/PlanWorkbench.tsx:65` 在 `preview` 尚為 `null` 時即計算摘要；`frontend/src/stage2/gateEvidence.ts:60`、`:66` 將缺少的預覽當成空節點、空邊。產生雜湊後，`:126` 只檢查雜湊非空；`PlanWorkbench.tsx:277` 的 Apply 條件也未要求預覽成功或摘要對應目前預覽，`:185` 隨後直接建立送出內容。

   唯讀記憶體探測載入實際元件及證據計算程式，以合法 `upsert` 商業承諾草稿、延遲預覽 API 重現，`node -e '…'` exit `0`：

   ```text
   previewPending:true
   previewLoading:true
   applyDisabled:false
   applyCalled:true
   submittedDigestEqualsEmptyGraph:true
   ```

   這是使用受控 React hooks／API 替身的局部重現，並非瀏覽器 E2E。後端只檢查字串非空（`backend/internal/application/plan/gate_mapping.go:159`），不能辨識此錯誤。

   此項符合第二層重大三條件：位於核心高風險 Apply 路徑、會記錄不對應實際衝擊範圍的證據、後續驗證不會報錯；政策明訂商業承諾須附衝擊範圍及 `impact_graph_digest`（`policy/gate-signoff-matrix.yaml:147`、`:155`）。應在取得目前 Plan 的有效預覽並完成相應摘要前禁止 Apply，並補上延遲／失敗預覽的回歸測試。

2. **[建議] 提交訪談答案會清掉剛輸入的 Notes。**

   `frontend/src/stage2/PlanWorkbench.tsx:60` 每次 `initialPlan` 更新都把 Notes 重設為 `goal`；提交答案後，`:168` 回傳更新後的 Plan，父層 `frontend/src/stage2/WorkspaceShell.tsx:394` 更新 `activePlan`，因而觸發重設。現有測試雖填入 Notes，之後未驗證保留結果（`frontend/e2e/stage2-workspace.spec.ts:206`、`:217`）。

   建議只在切換 Plan 時初始化，並明確標示筆記是否儲存。目前規格未明訂筆記保存契約，故不列阻塞。

3. **[建議] 交接紀錄應修正上一輪問題數及檢查命令。**

   `stage2-allwill-workspace/handoff-p7.md:4`、`:13` 稱上一輪有六項阻塞，但正式 `review-p7-r1.md:4` 明載三項，問題列於 `:8`、`:12`、`:16`。此外，交接 `:40` 的 `git diff --quiet -- …` 只比較工作目錄，不能證明基準至受審版本未修改禁止範圍。應改列有明確兩端版本的檢查；本輪已獨立完成該比較。

**驗證結果**

- `cd frontend && npm run typecheck`：exit `0`。
- `git diff --check 8d56a597..54b9aae`：exit `0`。
- `git diff --exit-code 8d56a597..54b9aae -- frontend/e2e/race-isolation.spec.ts frontend/src/hooks backend docs/acceptance/stage2-allwill-workspace.md`：exit `0`，禁止範圍無差異。
- 唯讀 Python 檢查：exit `0`。14 個變更檔案均在 M7 允許範圍；最大 586 行；工作目錄變更檔案內容均符合受審 commit；原 App 的 8 個靜態 `data-testid` 均保留。範圍依據為 `docs/plan/stage2-allwill-workspace-plan.md:274`。
- `git merge-base --is-ancestor`：exit `0`；審查前後工作樹檢查無輸出。本機遠端追蹤 ref 符合受審版本，但未連線確認遠端現況。
- 上輪 Ops 競態問題已有對應修正：BU／session key 位於 `frontend/src/stage2/WorkspaceShell.tsx:357`，回呼檢查位於 `:363`；延遲 start-plan 測試位於 `frontend/e2e/stage2-workspace.spec.ts:471`。此處確認的是程式與測試內容，未重跑瀏覽器。
- Mindmap 已補實際 New／Unchanged 節點與影響邊斷言（`frontend/e2e/stage2-workspace.spec.ts:279`），以及 Stale 節點斷言（`:343`）；Workspace SVG 邊斷言位於 `:330`。比較 R1 至 R2 測試 diff，原行為斷言保留，固定等待改為等待攔截處理完成。
- 紅燈原始 JUnit 記錄兩項測試、兩項失敗（`.scratch/ac-runs/66a881a5/playwright-junit.xml:1`），與交接紅燈報告 `stage2-allwill-workspace/red-m7.md:28`、`:29` 相符。

**未驗證項目與原因**

- 未執行 `npm run build`：會寫入建置產物。
- 未執行 `npm run test:e2e`：全域準備會建置（`frontend/e2e/global-setup.ts:13`），環境準備及清理會建立／刪除資料庫 schema、建立目錄及編譯程式（`frontend/e2e/helpers/test-server.ts:239`、`:246`、`:249`、`:255`），超出嚴格唯讀範圍。
- 未重跑 `ac_trace.py --red`：會執行上述測試並寫入證據。
- 交接所稱 build／10 項 E2E 全數通過，未獨立重跑。`frontend/test-results/.last-run.json:2` 僅記錄 `passed`，不足以確認測試數及綁定版本。
- 未執行遠端查詢，未獨立確認「已推送」的即時狀態。

**試跑觀察**

Git 檢查雖回傳 `0`，Apple 工具鏈仍輸出無法建立 `/tmp/xcrun_db-*` 快取的訊息；未提升權限。記憶體探測只在程序內轉譯及執行，未產生檔案。

審查結論：需修正