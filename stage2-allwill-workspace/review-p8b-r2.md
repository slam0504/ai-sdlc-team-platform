本輪需修正：舊 Gate 的相容處理仍會將付費客戶下架 Gate 歸到錯誤的 Plan，未達各 Plan 待簽數與重新開啟隔離的完成條件。

基準 SHA：680ce9491bee9b3947f31a684a991be36ed977ff
受審 SHA：a64e74c089e25a425720005afc0f03f822974786

以下程式路徑均相對於指定工作目錄；交接紀錄指指定的 `handoff-p8b.md`。

**問題清單**

1. **[阻塞] 舊版付費客戶下架 Gate 會被歸入原節點的來源 Plan。**

   `resolveGatePlanID` 在沒有 `bindings["plan_id"]` 時，直接優先回傳目標節點的 Plan 來源，不再檢查草稿關聯（`backend/internal/adapters/httpapi/stage2_gate_handlers.go:43–52`）。

   但付費客戶下架的正式路徑會建立另一個提案節點，並將 Gate 綁定於**原付費節點**；下架 Plan 的來源引用寫在提案節點，原節點保持不變（`backend/internal/application/plan/apply.go:413–425、472–473、553–569`）。既有測試也明確要求原節點版本不變、Gate 綁原節點（`backend/internal/application/plan/apply_test.go:381–394`）。

   因此可構成以下反例：原付費節點由 Plan A 建立，保留指向 A 的來源引用；基準版本再以 Plan B 提出下架並留下 pending Gate。升級後，解析器會把 B 的 Gate 歸入 A。B 工作台的篩選將排除它，摘要則把待簽數計入 A（`backend/internal/adapters/httpapi/stage2_gate_handlers.go:124–131`、`backend/internal/adapters/httpapi/stage2_plan_handlers.go:266–270、292–301`）。

   新增升級測試只建立兩份一般 Plan，再移除其中一份 Gate 的 binding，未涵蓋「下架 Gate 綁原節點，而原節點已有其他 Plan 來源」的情境（`backend/internal/e2e/stage2_plan_isolation_test.go:137–170`）。

   此為第一層「完成條件未達」，須修正。請以能辨識該 Gate 建立來源的證據還原關聯，並補上上述升級回歸測試。本項為基準及受審程式路徑的靜態查證，未執行資料庫重現。

2. **[建議] 已有快取總覽時，刷新失敗仍不顯示錯誤或重試按鈕。**

   載入失敗會保留舊總覽並記錄錯誤（`frontend/src/stage2/WorkspaceShell.tsx:124–137`），但元件先判斷 `ov`，有快取便直接顯示統計，略過錯誤區塊（`frontend/src/stage2/BuOverviewCards.tsx:72–99、114–131`）。

   已使用實際元件在記憶體內轉譯及 React 靜態渲染確認：無快取時顯示錯誤與 Retry；同時有快取及錯誤時，兩者均不顯示，命令 exit 0。建議保留統計時仍提示刷新失敗。交接第 32 行「或該 BU 有錯誤」的描述也應對齊實際行為。此項未證明符合第二層重大三條件，列為建議。

**完成條件與交接核對**

- 多 BU 卡片包含 Seller／Builder／Operations 統計及切換操作，瀏覽器測試新增兩個 BU 的數值與切換斷言；屬讀檔核對，未重跑瀏覽器測試（`frontend/src/stage2/BuOverviewCards.tsx:40–95`、`frontend/e2e/stage2-workspace.spec.ts:455–469`）。
- 新建 Gate 已由伺服器寫入權威 Plan ID；前端測試包含重新載入後開啟另一份 Plan，檢查 Gate 隔離。舊資料下架情境仍有上述阻塞（`backend/internal/application/plan/apply.go:399`、`backend/internal/application/plan/gate_mapping.go:218–235`、`frontend/e2e/stage2-plan-isolation.spec.ts:131–152`）。
- Compose 測試確實取得建置資產，並以 Chromium 連線 Compose URL，檢查登入、深色背景、BU 切換及瀏覽器錯誤；此為測試程式核對，未實跑（`backend/internal/e2e/stage2_docker_compose_test.go:99–114、182–230`）。
- 交接第 6 行版本與目前 HEAD 相符；第 22–24 行的成功結果屬執行者回報，本輪未視為獨立重驗證據。

**本輪實測驗證**

- `git merge-base --is-ancestor <基準> <受審>`：exit 0。
- `git diff --check <基準> <受審>`：exit 0。
- `frontend` 下執行 `npm run typecheck`：exit 0。
- 對全部 9 個變更 Go 檔執行 `gofmt -l`：exit 0，無輸出。
- 依規劃書路徑檢查行數：exit 0；54 個檔案，最大 697 行，無超過 700 行。
- 上述 BU 卡片記憶體內渲染檢查：exit 0；僅驗證元件輸出。
- 開始與結束的 `git status --porcelain=v1` 均僅列出既有 `?? frontend/node_modules`；未修改檔案或執行 git 寫入。

**未驗證項目與原因**

- 未執行 `go vet ./...`、交接所列 `go test -race -count=1 ...`：Go 工具會建立建置暫存，E2E 另會建置執行檔及建立資料庫測試資料，不符合嚴格唯讀限制（`backend/internal/e2e/stage2_workspace_test.go:31–57`）。
- 未執行 `npm run build`、`npm run test:e2e`：會寫入建置與測試產物，測試環境另會建立 schema 及執行檔（`frontend/e2e/global-setup.ts:13`、`frontend/e2e/helpers/test-server.ts:244–255`）。
- 未啟動 Compose／Chromium 整合測試：會建立容器、volume 與瀏覽器執行期檔案（`backend/internal/e2e/stage2_docker_compose_test.go:50–61、188–189`）。
- 未連線確認遠端推送狀態；未取得交接所稱 Final Success Audit 原始報告，無法獨立核對完整授權檔案清單。

**試跑觀察**

系統 Git 嘗試建立 `/tmp/xcrun_db-*` 時遭唯讀沙箱拒絕，但上述 Git 讀取與檢查仍回傳 exit 0；未放寬權限。React 檢查全程於記憶體內完成。

審查結論：需修正