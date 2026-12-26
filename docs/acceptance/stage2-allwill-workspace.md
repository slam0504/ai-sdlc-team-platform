# 驗收規格：第二階段 AllWill 風格 AI-Native 決策工作空間

- 主題：驗證 Stage 2 AllWill 暗黑決策工作空間（Workspace Map、三欄 Plan/Clarify 顧問訪談與 Decisions Impact 預覽、Group ACL 與高風險 8-Gate SoD、Operations 營運週報閉環、前端競態隔離與 Docker Compose 端到端）
- ID 前綴：S2

## 案例展開檢查清單

| 項目 | 是否適用 | 對應情境或不適用原因 |
|---|---|---|
| 正常流程 | 適用 | S2_S01_1、S2_S02_1、S2_S04_1、S2_S05_1、S2_S06_1 |
| 輸入邊界值 | 適用 | S2_S03_1（`active_paying_customers > 0` 升格與下架多簽邊界，以及 `apply_plan` 交易重試邊界） |
| 無效輸入 | 適用 | S2_S03_1（缺必要 Gate bindings 時 Fail-Closed 拒絕套用） |
| 權限不足 | 適用 | S2_S02_2（Group ACL 讀取隔離）、S2_S02_3（Group 跨角色接力 ACL）、S2_S02_4（撤權後重播防護）、S2_S02_5（受限 Group 禁止發布 403）、S2_S03_1（SoD 禁作者自簽與錯誤角色簽核）、S2_S04_1（跨 BU 讀取與開 Plan 回傳 403） |
| 外部相依失敗 | 適用 | S2_S03_1（Plan 套用單一資料庫交易中途失敗全筆回滾且無重複副作用；PlanAI `openai_compatible` adapter 逾時與 5xx 失敗於契約測試驗證 Fail-Closed，E2E 預設以 `mock` 模式運作） |
| 重複或併發操作 | 適用 | S2_S02_4（撤權後以原 `Idempotency-Key` 重送寫入被 ACL 先行阻擋）、S2_S05_2（切換 BU 或登出時延遲回應之競態隔離） |
| 狀態轉換 | 適用 | S2_S02_1（Plan 三層訪談 `Business -> Product -> Technical` 與 Decisions Impact `New`/`Stale`/`Unchanged` 分類）、S2_S03_1（高風險建立 `Proposed` + `pending` Gate 並依 SoD 簽核轉 `active`） |
| 真實入口路徑 | 適用 | S2_S05_1（Playwright Chromium 瀏覽器端到端驗證 AllWill UI）、S2_S06_1（Docker Compose 套用 002 migration、Stage 2 API 與 SPA 入口端到端驗證） |

## 人工例外申請

無。

## 索取清單

無。

## S2_S01 Workspace Map、Plans 進度、To Answer 與 Quick Chat

```gherkin
Scenario: 檢視授權 BU 的 Workspace Architecture 統計、Plans 進度、To Answer 待辦與 Quick Chat
  Given 系統已載入授權 BU 的決策節點、待簽 Gate、Plan 訪談與 Operations 營運回饋
  When 已登入使用者切換 Workspace Map/List 視圖並查詢 Plans、To Answer 與 Quick Chat
  Then 僅回傳授權 BU 與授權 Group 內的 Seller/Builder/Operations 統計、Plan 進度與待決數、待辦項目及 ACL 隔離問答結果
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S2_S01_1 | 查詢 Workspace Map（Seller/Builder/Operations 統計、Map/List 切換資料）、Plans 進度與待決數、To Answer 與 Quick Chat | Workspace API 回傳授權 BU 之 `seller`/`builder`/`operations` 三區塊統計與關聯摘要，Plans 清單含階段進度與待決問題／Gate 數，To Answer 列出待答問卷與待簽 Gate，Quick Chat 僅引用授權 BU/Group 脈絡且不洩漏未授權資料 | 正常 | 新增 | API | fake（本機測試 PostgreSQL 16 + HTTP API + `mock` AI provider） |

## S2_S02 Plan 三層訪談、Decisions Impact 預覽與 Group ACL 防線

```gherkin
Scenario: 執行三層 Plan/Clarify 顧問訪談與 Decisions Impact 預覽，並嚴格執行 Group ACL 隔離與受限發布禁止
  Given 使用者於授權 BU 建立綁定單一 visibility_group 的 Plan 並進行訪談
  When 依序完成 Business、Product、Technical 訪談（含多選、Other 與跨角色接力）、預覽 Decisions Impact，或由無權限／遭撤權／受限群組操作
  Then 合法操作產出結構化節點草稿與 New/Stale/Unchanged 預覽，未授權 Group 遭拒，ACL 先於 IdempotencyStore 執行，受限 Group 禁止發布回傳 403
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S2_S02_1 | Plan 三層訪談（Business→Product→Technical）、多選、Other、角色接力、結構化節點草稿與 Decisions Impact 預覽 | 訪談依序推進三層並支援複選選項、`other_text` 與角色接力作答，產出結構化 `NodeDraft`（含影響邊），`GET .../impact-preview` 回傳分類為 `New`/`Stale`/`Unchanged` 的影響節點、影響邊與 summary 計數 | 正常 | 新增 | API | fake（本機測試 PostgreSQL 16 + HTTP API + `mock` PlanAI） |
| S2_S02_2 | Group ACL 讀取隔離（非授權 Group 使用者查詢 Plan 或生成脈絡） | 非 Plan `visibility_group` 或含未授權 `source_groups` 之使用者讀取 Plan／預覽回傳 HTTP 403，且 AI 顧問脈絡檢索絕不含未授權 Group 節點內容 | 權限 | 新增 | API | fake（本機測試 PostgreSQL 16 + 多群組使用者 JWT） |
| S2_S02_3 | Group 跨角色接力 ACL（同授權 Group 不同角色接力作答，缺 Group 者遭拒） | 具 Plan `visibility_group` 與 `source_groups` 權限之不同角色（如 `seller`、`builder`）可接力作答，具該 BU 但缺對應 Group 權限之角色提交答案回傳 HTTP 403 | 權限 | 新增 | API | fake（本機測試 PostgreSQL 16 + 多群組多角色 JWT） |
| S2_S02_4 | 撤權後重播防護（ACL 檢核先於 `IdempotencyStore` 重播查詢） | 先以有效權限與 `Idempotency-Key` 完成寫入並留下冪等紀錄，將使用者或 Group 撤權後以同一 `Idempotency-Key` 重送請求，回傳 HTTP 403 且絕不重播先前成功回應 | 權限 | 新增 | API | fake（本機測試 PostgreSQL 16 + HTTP API + 撤權變更） |
| S2_S02_5 | 受限 Group 禁止發布（`visibility_group != bu.VisibilityGroup` 或 `source_groups` 含受限群組） | 對受限 Group Plan 執行套用發布時，一律 Fail-Closed 回傳 HTTP 403 `RESTRICTED_GROUP_PUBLISH_FORBIDDEN`，不寫入任何 `decision_nodes` 或開啟 Gate | 權限 | 新增 | API | fake（本機測試 PostgreSQL 16 + HTTP API） |

## S2_S03 高風險套用、三組 Gate 映射與 SoD 單一交易原子性

```gherkin
Scenario: 套用高風險 Plan 時依節點型別開立對應 Gate、嚴格執行 SoD 與缺失 binding Fail-Closed，並確保單一資料庫交易原子回滾
  Given Plan 產生包含 promise、工程規格或付費客戶下架草稿且所屬 Group 允許發布
  When 執行 Plan 套用並進行 Gate 簽核或模擬中途交易失敗
  Then 依映射表分別開立 promise_change、Gate1 或 drop_paying_customer，強制禁作者自簽與缺 binding 拒絕，交易失敗時全筆回滾不留殘餘資料
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S2_S03_1 | 高風險套用三組 Gate 映射（`promise_change` / `Gate1` / `drop_paying_customer`）、SoD 禁作者自簽、缺 binding Fail-Closed 與單一交易原子回滾 | `promise` 開 `promise_change`（非 `Gate1`，`builder` 簽核回 403、非作者 `seller`/`bu_owner` 可簽）；`spec`/`api`/`database`/`integration`/`build` 開 `Gate1` 並帶 `spec_manifest` 與 `base_commit`；`active_paying_customers > 0` 下架開 `drop_paying_customer` 雙簽且必含 `seller`（`affected_paying_customer_count` 為整數）；作者自簽與缺必要 binding 皆回傳 403/422；單一交易任一步失敗全筆回滾（無部分節點或孤兒 Gate），修復後重試無重複副作用 | 權限 | 新增 | API | fake（本機測試 PostgreSQL 16 + HTTP API + `policy/gate-signoff-matrix.yaml`） |

## S2_S04 Operations 營運週報、一鍵開 Plan 與跨 BU 403

```gherkin
Scenario: 查詢授權 BU 的 Operations 營運週報與市場回饋並一鍵發起 Plan，同時阻擋跨 BU 越權存取
  Given 系統於開發模式種子化授權 BU 與未授權 BU 的 Operations 週報與回饋項目
  When 授權使用者讀取週報並從回饋一鍵開立 Plan，或嘗試讀取／開立未授權 BU 的回饋
  Then 授權 BU 回傳週報與回饋並建立帶來源引用之 Plan，跨 BU 操作一律回傳 HTTP 403 且維持 auditor 寫入白名單
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S2_S04_1 | Operations 週報查詢、一鍵從回饋發起 Plan、跨 BU 403 與 `auditor` 權限邊界 | 授權 BU 回傳最新週報指標與市場回饋列表，一鍵開 Plan 建立新 Plan 並自動帶入回饋來源引用與初始上下文；跨 BU 查詢回饋或發起 Plan 回傳 HTTP 403；`auditor` 嘗試發起 Plan 回傳 403（寫入白名單維持僅 `POST /api/v1/collab/ask`） | 正常 | 新增 | API | fake（本機測試 PostgreSQL 16 + `SeedOperationsFeedback` + HTTP API） |

## S2_S05 AllWill 深色工作空間 UI 與前端競態隔離

```gherkin
Scenario: 於真實瀏覽器操作 AllWill 深色工作空間完成訪談、Mindmap 檢視與 Inline Gate 簽核，並驗證切 BU／登出競態不覆寫狀態
  Given 真實瀏覽器連線至含 Stage 2 API 與 React 前端的測試環境
  When 使用者操作左側導覽、Workspace Map/List、三欄訪談、Mindmap、Inline Gate，或在延遲回應期間切換 BU 與登出
  Then 所有 AllWill UI 互動與一鍵簽核正確完成且保留既有 58 個 data-testid，延遲舊回應不覆寫新狀態且 PAT 不寫入 storage
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S2_S05_1 | AllWill 深色 UI 端到端操作（Workspace 統計／Map-List、Plans、To Answer、Quick Chat、Plan 三欄訪談、Mindmap `New`/`Stale`/`Unchanged` 渲染與 Inline Gate 一鍵簽核） | 瀏覽器驗證深色工作空間顯示授權 BU 之 Seller/Builder/Operations 統計與 Map/List 切換、Plans 進度與待決數、To Answer 與 Quick Chat、Plan 三欄訪談（多選／Other／角色接力）、Mindmap 清晰渲染 `New`/`Stale`/`Unchanged` 節點與影響邊、Inline Gate 一鍵簽核推進狀態，既有 58 個 `data-testid` 完整保留且零 console/page error | 入口 | 新增 | 瀏覽器自動化 | fake（本機啟動真實 Go API + PostgreSQL 16 + React Vite SPA + Playwright Chromium） |
| S2_S05_2 | 前端競態隔離（延遲回應期間切換 BU 或登出再以其他帳號登入，舊回應不覆寫當前狀態） | 透過 `page.route` 延遲 `bu-beta` 回應後迅速切換回 `bu-alpha` 或登出改登入僅具 `bu-alpha` 權限帳號，待延遲回應抵達後當前畫面與狀態完全不被 `bu-beta` 資料覆寫、操作按鈕不卡死，且 PAT 僅存於 React state 不寫入 `localStorage`/`sessionStorage` | 邊界 | 新增 | 瀏覽器自動化 | fake（Playwright Chromium + `page.route` 延遲攔截與真實 Go API） |

## S2_S06 Docker Compose 套用 002、Stage 2 API 與 SPA 入口端到端

```gherkin
Scenario: 透過 Docker Compose 啟動 PostgreSQL、Go API 與 Nginx SPA 並驗證 Stage 2 migration 與端到端路由
  Given 使用獨立測試 project name 與暫時 port 啟動 docker-compose.yml 全棧服務
  When 系統啟動完成並執行 002_stage2_allwill_workspace.up.sql
  Then SPA 入口、/healthz 與 Stage 2 Workspace/Plans/Impact Preview/Ops Feedback API 皆正常回應且測試結束自動清除容器與 volume
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S2_S06_1 | Docker Compose 套用 `002_stage2_allwill_workspace.up.sql`、Stage 2 API 與 SPA 入口端到端驗證 | `docker compose up -d --build` 後成功套用 001 與 002 migration，GET `/` 回傳 HTTP 200 載入前端 SPA，登入後呼叫 Workspace、Plans（含 `impact-preview`）與 Operations Feedback API 皆回應正確且資料一致，teardown 自動清除測試容器與 volume | 入口 | 新增 | integration | fake（本機 Docker Compose 以獨立測試 project name 與暫時 port 啟動並於 teardown 清除） |
