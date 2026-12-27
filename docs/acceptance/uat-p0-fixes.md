# 驗收規格：營造業 UAT P0 協作與防呆修復（`uat-p0-fixes`）

- 主題：修復營造公司多角色線上會議實測發現之三項 P0 問題：全站跨分頁／抽屜即時同步、409 樂觀鎖衝突「一鍵載入最新版並並排比對／合併」、以及 Stage 1 進階治理畫面之權限與 SoD 前端防呆統一。
- ID 前綴：UATP0

## 案例展開檢查清單

| 項目 | 是否適用 | 對應情境或不適用原因 |
|---|---|---|
| 正常流程 | 適用 | UATP0_S01_1（切頁自動重抓 Plans / To Answer / 關卡簽核箱）、UATP0_S01_2（抽屜開啟期間自動輪詢同步同事新留言）、UATP0_S02_1（409 衝突後點擊一鍵載入最新版並並排比對，以新版號成功重送） |
| 輸入邊界值 | 適用 | UATP0_S02_2（衝突載入最新版時使用者草稿欄位不得被覆寫清空，且可一鍵改採最新版） |
| 無效輸入 | 不適用 | 本次不變更表單驗證規則與後端欄位格式，既有表單空白／格式驗證由 S1MVP／S2 測試涵蓋 |
| 權限不足 | 適用 | UATP0_S03_1（唯讀稽核員 `auditor` 在 Stage 1 決策板隱藏建立表單並顯示唯讀提示，在關卡簽核箱禁用開立與核准／拒絕按鈕）、UATP0_S03_2（Stage 1 關卡簽核箱對作者自審與未授權角色禁用核准／拒絕按鈕並顯示中文原因） |
| 外部相依失敗 | 不適用 | 本次不變更錯誤重試協定或外部服務介面，網路與 API 異常處理維持既有 `ProblemAlert`／`humanizeError` 機制 |
| 重複或併發操作 | 適用 | UATP0_S01_2（兩位使用者同步開啟同一節點抽屜，一人留言後另一人免重整即可看到）、UATP0_S02_1（兩位工程角色並發編輯同一節點觸發 409 後完成並排合併重送） |
| 狀態轉換 | 適用 | UATP0_S02_1（409 衝突態 → 載入最新版並排比對態 → 以新版號 `If-Match` 成功儲存清除衝突態） |
| 真實入口路徑 | 適用 | UATP0_S01_1、UATP0_S01_2、UATP0_S02_1、UATP0_S02_2、UATP0_S03_1、UATP0_S03_2（全部經 Playwright Chromium 多 Context 端到端驗證真實 React SPA + Go API + PostgreSQL 16） |

## 人工例外申請

無。

## 索取清單

無。

## UATP0_S01 線上會議全站跨分頁與節點抽屜免 F5 即時同步

```gherkin
Scenario: 多位與會者同時登入系統，一方建立計畫、指派問題、開立關卡或張貼留言後，另一方免按 F5 重整即可於切換分頁或已開啟的節點抽屜看到最新資料
  Given 兩位同事業部成員已各自在獨立瀏覽器 Context 登入工作空間
  When 第一位成員建立新 Plan、推進問題至下一層、開立高風險關卡，或在已開啟的節點抽屜張貼新留言
  Then 第二位成員無須重整瀏覽器，切換至 Plans、To Answer 或關卡簽核箱時自動重新載入並顯示最新項目，且已開啟的節點抽屜會於輪詢週期內自動顯示新留言而不清空草稿
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| UATP0_S01_1 | 跨分頁免 F5 自動同步（`Plans`、`To Answer`、`關卡簽核箱` 與側邊欄進行中 Plans） | 使用者 A 登入中由使用者 B 新建 Plan、推進問卷或開立 Gate 後，使用者 A 不重整頁面，直接點擊 `Plans`、`To Answer` 或 `關卡簽核箱` 即可自動觸發重抓並顯示最新建立的 Plan、待答問題與關卡卡片 | 正常 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright 雙 Context） |
| UATP0_S01_2 | 節點抽屜開啟期間自動輪詢同步同事新留言（且不覆寫本地草稿） | 使用者 A 與使用者 B 同時開啟同一節點的 `NodeDetailDrawer`，使用者 A 保留未送出留言草稿，使用者 B 送出新留言後，使用者 A 免關閉抽屜與免重整即可於 6 秒內自動看到 B 的新留言，且本地未送出輸入框文字不受影響 | 正常 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright 雙 Context） |

## UATP0_S02 409 樂觀鎖衝突「一鍵載入最新版並並排比對／合併」

```gherkin
Scenario: 兩位工程角色並發編輯同一節點觸發 HTTP 409 衝突後，第二位使用者可點擊一鍵載入最新版並並排比對，保留草稿並以最新 aggregate_version 重新送出
  Given 兩位具編輯權限的成員同時開啟同一決策節點的修訂表單（相同版本）
  When 第一位成員先儲存修訂成功，第二位成員隨後送出修訂觸發 409 衝突，並操作衝突橫幅中的一鍵載入最新版並排比對按鈕
  Then 系統保留第二位成員的草稿、顯示並排比對面板（最新版本 vs 我的草稿），並允許保留草稿以新版號成功重送，或一鍵採用最新版內容
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| UATP0_S02_1 | 409 衝突觸發「載入最新版並並排比對」按鈕並以最新 `aggregate_version` 重送成功 | 第二位成員送出修訂遭後端回傳 409 後，抽屜衝突提示呈現實體按鈕 `data-testid="s2-conflict-load-latest-btn"`；點擊後背景載入最新版節點並顯示 `data-testid="s2-conflict-diff-panel"` 並排對照（含第一位成員之最新摘要與本地草稿），本地編輯輸入框內容保持不變；再按 `儲存修訂` 時自動帶入最新 `If-Match` 版本並回傳 HTTP 200 成功儲存 | 正常 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright 雙 Context） |
| UATP0_S02_2 | 衝突並排面板支援「一鍵採用最新版」覆蓋本地草稿 | 在 `s2-conflict-diff-panel` 顯示狀態下，點擊 `data-testid="s2-conflict-adopt-latest-btn"` 後，編輯表單欄位立即更新為遠端最新版內容並關閉衝突提示面板 | 邊界 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright 雙 Context） |

## UATP0_S03 統一 Stage 1 進階治理權限與 SoD 前端防呆

```gherkin
Scenario: Stage 1 進階治理之決策節點控制面板與關卡簽核箱對唯讀稽核員、提案作者自審與未授權角色實施前端防呆，與 Stage 2 行為一致
  Given 系統已存在由工務角色建立之決策節點與高風險關卡 Gate1
  When 唯讀稽核員、該關卡作者與未授權角色分別進入 Stage 1 決策圖譜與關卡簽核箱
  Then 唯讀稽核員於決策板看不到建立節點／建立邊表單且看到唯讀提示，於關卡簽核箱看不到開立表單且核准／拒絕按鈕禁用；關卡作者與未授權角色之核准／拒絕按鈕亦為禁用並顯示明確中文阻擋原因
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| UATP0_S03_1 | 唯讀稽核員（`auditor`）於 Stage 1 決策板與關卡簽核箱之前端唯讀防呆 | `audit.viewer@example.com` 進入 Stage 1 `決策圖譜與承諾` 時，不顯示 `create-node-btn` 與建立關聯邊表單並顯示 `data-testid="board-readonly-notice"`；進入 `關卡簽核箱` 時，不顯示 `open-gate-btn` 並顯示 `data-testid="gate-readonly-notice"`，且關卡卡片之 `approve-gate-*` 與 `reject-gate-*` 按鈕皆為 `disabled` 並附原因提示 | 權限 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |
| UATP0_S03_2 | Stage 1 關卡簽核箱之作者自審（SoD）與未授權角色防呆，且授權跨角色維持可簽核 | `Gate1` 作者（`dev.builder@example.com`）檢視自己開立的關卡時，`approve-gate-*`／`reject-gate-*` 按鈕為 `disabled` 且顯示 `data-testid="gate-authz-notice-*"`（含「職責分離」）；未授權角色（`eason.seller@example.com`）檢視 `Gate1` 時按鈕亦為 `disabled` 且顯示權限不足提示；具資格之非作者（`uria.buowner@example.com`）按鈕保持啟用並可核准成功 | 權限 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright 多 Context） |
