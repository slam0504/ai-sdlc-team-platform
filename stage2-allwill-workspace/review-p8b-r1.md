基準 SHA：680ce9491bee9b3947f31a684a991be36ed977ff
受審 SHA：f0f023ebd6810762c6d2e8e200312e1b1aac7673

本輪需修正：新建 Plan 的隔離路徑已補齊，但既有 Plan 的待簽 Gate 缺少相容處理，會被新篩選排除。

以下路徑均相對於受審工作目錄；交接紀錄指指定的 `handoff-p8b.md`。

**問題清單**

1. **[阻塞] 舊版建立的待簽 Gate，升級後會在 Plan 工作台消失，清單待簽數也會顯示為 0。**

   已讀取基準版本：`backend/internal/application/plan/apply.go:392–399、418–425` 只驗證並傳遞原始 bindings，未補入 `plan_id`；前端產生的 bindings 同樣沒有該欄位（`frontend/src/stage2/gateEvidence.ts:144–173`）。

   本次僅在新開立 Gate 時加入 `plan_id`（`backend/internal/application/plan/apply.go:399`）。讀取端遇到沒有該欄位的 Gate 會得到空字串，再被指定 Plan 的篩選排除（`backend/internal/adapters/httpapi/stage2_gate_handlers.go:27–36、56–63`）；摘要也直接略過這些 Gate（`backend/internal/adapters/httpapi/stage2_plan_handlers.go:266–270、292–301`）。工作台現在一律帶 Plan ID 查詢（`frontend/src/stage2/PlanWorkbench.tsx:115`）。

   因此，反例是「基準版本套用 Plan 並留下 pending Gate，保留資料升級後重新開啟該 Plan」：Gate 仍存在，但工作台不顯示、Plan 摘要計數為零。新增測試全部在新版建立 Plan，未涵蓋此情境（`backend/internal/e2e/stage2_plan_isolation_test.go:14–41`）。這屬於待簽數及重新開啟 Plan 的完成條件未達，適用第一層硬阻塞。請補上可驗證的舊資料關聯處理及升級回歸測試；不能以回傳整個 BU 的 Gates 作為替代。

2. **[建議] 非目前 BU 的總覽請求失敗後，卡片會持續顯示 Loading，沒有失敗提示。**

   `Promise.allSettled` 的 rejected 結果被略過，之後仍結束 loading（`frontend/src/stage2/WorkspaceShell.tsx:109–128`）；卡片只要沒有 overview，就顯示 `Loading...`（`frontend/src/stage2/BuOverviewCards.tsx:64–82`）。

   已用實際元件進行記憶體內轉譯及 React 靜態渲染：`loading=false`、overview 缺席時，仍產生三個 `Loading...`，命令 exit 0。建議保存各 BU 的失敗狀態並提供重試。此項未證明符合第二層重大三條件，列為建議。

**完成條件與交接核對**

- 多 BU 卡片已有 Seller／Builder／Operations 統計及切換 callback；新增瀏覽器斷言涵蓋兩個 BU 與數值（`frontend/src/stage2/BuOverviewCards.tsx:36–82`、`frontend/e2e/stage2-workspace.spec.ts:455–469`）。此為讀檔核對，瀏覽器測試未重跑。
- 新版 Plan 關聯使用伺服器端的權威 Plan ID，並覆蓋同名輸入 binding（`backend/internal/application/plan/gate_mapping.go:218–235`）；後端測試比對兩份 Plan 的 Gate ID，前端測試包含重新載入後開啟另一份 Plan（`backend/internal/e2e/stage2_plan_isolation_test.go:57–118`、`frontend/e2e/stage2-plan-isolation.spec.ts:131–152`）。舊資料缺口如阻塞項所述。
- Compose 測試確實取得建置資產，並啟動 Chromium 連線 Compose URL，檢查登入、暗黑背景及 BU 切換，沒有以攔截回應代替入口（`backend/internal/e2e/stage2_docker_compose_test.go:99–114、182–230`）。
- 交接記載的版本與目前 HEAD 相符。交接第 22–24 行所列測試成功屬執行者回報，本輪未將其視為獨立重驗結果。

**本輪實測驗證**

- `git diff --check <基準> <受審>`：exit 0。
- `frontend` 下執行 `npm run typecheck`：exit 0。
- 六個變更 Go 檔執行 `gofmt -l`：exit 0，無輸出。
- 依規劃書路徑檢查行數：exit 0，共 53 個檔案，最大 697 行，無超過 700 行。
- 上述 BU 卡片記憶體內渲染反例：exit 0；僅證明元件輸出，不代表完整瀏覽器驗證。
- 開始及結束的 `git status --porcelain=v1` 均僅列出既有的 `?? frontend/node_modules`。

**未驗證項目與原因**

- 未執行 `go vet ./...`、交接所列 `go test -race ...`：Go 工具需建立建置暫存，E2E 另會建置執行檔及建立資料庫測試資料，不符合本輪嚴格唯讀限制。相關路徑見 `backend/internal/e2e/stage2_workspace_test.go:31–57`。
- 未執行 `npm run build`、`npm run test:e2e`：會寫入 `dist`、測試產物，且測試環境會建立 schema 與執行檔（`frontend/e2e/global-setup.ts:13`、`frontend/e2e/helpers/test-server.ts:244–255`）。
- 未啟動 Compose／Chromium 整合測試：會建立容器、volume 及瀏覽器執行期檔案。
- 舊資料升級反例為基準與受審程式路徑的靜態查證，未建立資料庫重現。
- 未連線確認遠端推送狀態；也未取得交接所稱 Final Success Audit 原始報告，無法獨立核對其完整授權檔案清單。

**試跑觀察**

系統 Git 嘗試建立 `/tmp/xcrun_db-*` 時遭唯讀沙箱拒絕，但本輪 Git 讀取與 diff 檢查仍回傳 exit 0。元件試驗首次使用 heredoc 時因 shell 暫存寫入遭拒，已改用不建立檔案的 `node -e` 完成。未要求放寬權限，也未執行 git 寫入。

審查結論：需修正