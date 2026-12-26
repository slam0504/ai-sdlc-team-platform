# Stage 2 AllWill 風格 AI-Native 決策工作空間 — 完整驗收報告（M8）

- **整合分支與基準**：`feat/stage2-allwill-workspace`（自 `main` @ `3f2a8ebeb4632c3ba56cfafa2511fcb907a186e4` 切出，最新實作合併 SHA：`40f48cea5e5d9132df58baf8cd24351404d8c660`，含 `p8b` Final Audit R1 阻塞修正）
- **驗收規格與核准**：`docs/acceptance/stage2-allwill-workspace.md`（雜湊 `126e714b2d37805426afece3eff127559038c7db`，核准紀錄 `stage2-allwill-workspace/acceptance-approval-v1.md`）
- **驗收日期**：2026-12-26

## 1. 自動化驗收總表（全部 exit 0）

| 驗收項目 | 結果 | 備註 |
|---|---|---|
| `bash scripts/verify-phase.sh`（gofmt + go vet + 全後端 `go test -race`） | **PASS**（exit 0） | 20+ Go 套件全綠，含 Stage 1 與 Stage 2 |
| AC-1 架構依賴檢查（`go list` Domain 白名單／Application 禁用 adapters & pgx） | **PASS**（exit 0） | Domain 僅依賴 stdlib 與 `go-ddd-core/domain` |
| AC-1 全量 Stage 2 新檔長度檢查（每檔 `≤ 700` 行） | **PASS**（exit 0） | 所有新增 `.go`/`.ts`/`.tsx`/`.css`/`.sql`/`.sh` 皆 `≤ 700` 行（最大 697 行） |
| 前端 `npm run typecheck && npm run build && npm run test:e2e` | **PASS**（exit 0） | 11/11 Playwright 通過（`race-isolation` 7/7、`stage1-mvp` 1/1、`stage2-plan-isolation` 1/1、`stage2-workspace` 2/2） |
| 後端 E2E `go test -race -count=1 ./internal/e2e/...` | **PASS**（exit 0） | 含 Stage 1 & Stage 2 Docker Compose 真實瀏覽器（Chromium 連線 Nginx 驗證登入／深色工作空間／多 BU 卡片與切換）與雙 Plan Gate 隔離＋舊資料降級相容測試 |
| Stage 2 `ac_trace.py --verify-chain` | **PASS**（exit 0） | `acceptance-approval-v1.md` 歷史鏈通過 |
| Stage 2 `ac_trace.py --coverage-only` | **PASS**（exit 0） | 11 案全覆蓋、零孤兒、零未登記 |
| Stage 2 `ac_trace.py --run`（綁定 `red-m6.md` + `red-m7.md`） | **PASS**（exit 0） | **11/11 必驗案例通過、0 失敗、0 例外** |
| Stage 1 `ac_trace.py --verify-chain` & `--coverage-only` | **PASS**（exit 0） | Stage 1 核准鏈與 19 案覆蓋通過 |
| Stage 1 `ac_trace.py --run --regression` | **PASS**（exit 0） | **19/19 Stage 1 BDD 案例零回歸通過** |

## 2. Stage 2 11 案 BDD 驗收對照（全通過）

| 案例 ID | 紅燈證據 | 驗收結果 | 涵蓋重點 |
|---|---|---|---|
| `S2_S01_1` | `red-m6.md`（`011fffc`） | 通過 | Workspace Overview（Seller/Builder/Operations 統計、Map/List）、Plans 進度、To Answer、Quick Chat 與 Group 隔離 |
| `S2_S02_1` | `red-m6.md`（`011fffc`） | 通過 | Plan 三層訪談（Business→Product→Technical）、多選／Other／角色接力、結構化草稿、`impact-preview`（`New`/`Stale`/`Unchanged` 節點與邊） |
| `S2_S02_2` | `red-m6.md`（`011fffc`） | 通過 | Group ACL 讀取隔離（403） |
| `S2_S02_3` | `red-m6.md`（`011fffc`） | 通過 | Group 跨角色接力 ACL |
| `S2_S02_4` | `red-m6.md`（`011fffc`） | 通過 | 撤權後重播防護（ACL 先於 `IdempotencyStore` 指紋比對，回 403） |
| `S2_S02_5` | `red-m6.md`（`011fffc`） | 通過 | 受限 Group 禁止發布（403 `RESTRICTED_GROUP_PUBLISH_FORBIDDEN`，零寫入） |
| `S2_S03_1` | `red-m6.md`（`011fffc`） | 通過 | 三組高風險 Gate 映射（`promise_change`／`Gate1` 五工程型別／`drop_paying_customer` 雙簽）、SoD 禁自簽、缺 binding Fail-Closed、單一交易原子回滾 |
| `S2_S04_1` | `red-m6.md`（`011fffc`） | 通過 | Operations 週報、一鍵開 Plan、跨 BU 403、`auditor` 權限邊界與外層交易回滾 |
| `S2_S05_1` | `red-m7.md`（`12d8829`） | 通過 | AllWill 深色工作空間 UI、Workspace Map SVG 邊、Mindmap `New`/`Stale`/`Unchanged` 節點與邊、Inline Gate 一鍵簽核、Idea/Notes AI 分析 |
| `S2_S05_2` | `red-m7.md`（`12d8829`） | 通過 | 前端競態隔離（延遲回應期間切 BU／登出換帳不覆寫狀態、storage 零 PAT） |
| `S2_S06_1` | `red-m6.md`（`011fffc`） | 通過 | Docker Compose 套用 `002_stage2_allwill_workspace.up.sql`、驗證建置 JS/CSS 資產與真實 Chromium 連線 Compose Nginx 登入／深色工作空間／多 BU 卡片與切換 |

## 3. 驗證邊界與明確揭露（誠實邊界）

- **`openai_compatible` AI Adapter**：已透過本地 `httptest.NewServer` stub 通過完整契約測試（成功、逾時、500/429 非 2xx、壞 JSON、非法 `node_type` 語意、`FinalizeOnly` 純草稿整理，全部 Fail-Closed）。**尚未驗證實際外部 LLM 供應商的線上部署連線**（需部署環境提供真實 API endpoint 與金鑰）。
- **Operations Feedback Port**：預設提供 PostgreSQL 實作與開發模式冪等種子（`APP_ENV=development`），已於單元測試驗證可透過記憶體 fake Port 抽換；未來接入公司實際 BI／工單系統時僅需實作 `ports/opsfeedback.Repository`。
- **Gate 外部證據來源**：前端提供人工輸入欄位並於缺漏時阻止送出，後端驗非空與型別；正式導入時可再串接 Git commit／Spec 檔案存在性檢核。
- **既有 Stage 1 資產零破壞**：`backend/migrations/001_stage1_mvp.up.sql` 位元不變（SHA-256 固定常數驗證）、`policy/gate-signoff-matrix.yaml` 未更動、既有 58+ `data-testid` 與 `race-isolation.spec.ts` 完整保留全綠。
