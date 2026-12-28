# 驗收規格：PlanWorkbench 簡化為雙欄版面（`plan-workbench-two-column`）

- 主題：簡化 Stage 2 `PlanWorkbench` 工作台版面結構，完全移除原本三欄中的左欄，隱藏／移除工作台內的「對話與脈絡筆記」與「AI 即時閱讀與分析」區塊，改為雙欄配置（左欄「釐清問卷」、右欄「規格樹與影響範圍／發佈審查」），並將「三階段釐清進度」與「已確認對話紀錄」移至右欄最下方呈現。
- ID 前綴：PWTC

## 案例展開檢查清單

| 項目 | 是否適用 | 對應情境或不適用原因 |
|---|---|---|
| 正常流程 | 適用 | PWTC_S01_1（工作台以雙欄呈現，隱藏「對話與脈絡筆記」與「AI 即時閱讀與分析」）、PWTC_S01_2（「三階段釐清進度」與「已確認對話紀錄」位於右欄下方並隨作答更新） |
| 輸入邊界值 | 適用 | PWTC_S01_2（尚未有任何已確認回答時不渲染空的「已確認對話紀錄」區塊；送出第一筆回答後立即於右欄下方呈現） |
| 無效輸入 | 不適用 | 本變更為純版面重排與區塊移除，不新增或改變表單輸入欄位與後端驗證規則 |
| 權限不足 | 不適用 | 本變更不影響 RBAC、Group ACL 或 BU 隔離規則，既有權限防護維持不變 |
| 外部相依失敗 | 不適用 | 本變更不新增外部 API 呼叫，移除工作台內 `askCollab` 筆記分析入口後減少外部依賴 |
| 重複或併發操作 | 不適用 | 回答送出之 ETag 樂觀鎖與 Idempotency 行為維持不變 |
| 狀態轉換 | 適用 | PWTC_S01_2（送出商業層必答後，右欄下方的「三階段釐清進度」即時由 `business` 推進為 `product` 並列出已確認對話紀錄） |
| 真實入口路徑 | 適用 | PWTC_S01_1、PWTC_S01_2（真實本機 PostgreSQL 16 + Go HTTP API + React SPA + Playwright Chromium 瀏覽器端到端驗證） |

## 人工例外申請

無。

## 索取清單

無。

## PWTC_S01 PlanWorkbench 雙欄版面配置與右欄下方進度／對話紀錄

```gherkin
Scenario: PlanWorkbench 移除左欄與筆記／AI 狀態區塊，改為雙欄配置並將三階段釐清進度與已確認對話紀錄置於右欄下方
  Given 使用者登入 AllWill 工作空間並建立或開啟一個釐清中的 Plan
  When 瀏覽器渲染 PlanWorkbench（桌面寬度 1280px 以上）並送出商業層釐清問卷的回答
  Then 工作台僅呈現雙欄（左欄為釐清問卷、右欄為規格樹與發佈審查），畫面上不出現「對話與脈絡筆記」與「AI 即時閱讀與分析」；「三階段釐清進度」與送出後的「已確認對話紀錄」皆位於右欄下方（在發佈確認區塊之後）並正確反映目前階段與回答內容
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| PWTC_S01_1 | 工作台改為雙欄版面並移除左欄「對話與脈絡筆記」與「AI 即時閱讀與分析」 | 於桌面視窗寬度（>= 1280px）檢視 `s2-plan-workbench` 時，`.s2-workbench-grid` 僅有 2 個直接子欄（左欄釐清問卷、右欄規格樹與發佈審查），且兩欄水平並排（右欄 `x` 座標大於左欄）；`plan-idea-notes` 與 `plan-ai-progress` 在工作台內計數為 0（不存在於 DOM）；全程零 Console/Page Error | 正常 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |
| PWTC_S01_2 | 「三階段釐清進度」與「已確認對話紀錄」移至右欄下方並隨作答即時更新 | 尚未作答時，`s2-plan-layers` 位於右欄內且垂直位置低於 `s2-plan-inline-gates`（發佈確認區），`s2-answered-history` 不存在；送出商業層必答題後，`s2-plan-layers` 顯示商業層已完成且進入產品層，`s2-answered-history` 出現於右欄下方（位於 `s2-plan-layers` 之後）並顯示剛送出的回答內容，全程零 Console/Page Error | 正常 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |
