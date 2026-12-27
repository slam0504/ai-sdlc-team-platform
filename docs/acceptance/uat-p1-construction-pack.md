# 驗收規格：營造業 UAT P1 產業範本、Gate 財務決策卡與會議共視模式（`uat-p1-construction-pack`）

- 主題：落地營造公司 UAT 報告之三項 P1 改善：可配置產業範本（Domain Pack：支援軟體研發預設與營造工程範本且不破壞既有 17 種節點與 S2 測試）、Stage 1 Gate Bindings 結構化表單化與總經理財務／毛利／工期決策卡、以及線上會議共視模式（共享 BU Quick Chat 討論串與節點即時檢視／編輯 Presence）。
- ID 前綴：UATP1

## 案例展開檢查清單

| 項目 | 是否適用 | 對應情境或不適用原因 |
|---|---|---|
| 正常流程 | 適用 | UATP1_S01_1（營造範本建立 Plan 並產出營造三階段問卷）、UATP1_S02_1（以結構化表單免手寫 JSON 開立 `promise_change` 並呈現總經理財務／毛利決策卡）、UATP1_S03_1（共享會議 Quick Chat 跨角色同步可見）、UATP1_S03_2（節點抽屜即時顯示同事檢視／編輯中 Presence） |
| 輸入邊界值 | 適用 | UATP1_S01_2（未指定或選擇預設 `software_saas` 時維持既有 SaaS 問卷選項 ID 不退化）、UATP1_S02_2（毛利率低於 12% 紅線時決策卡顯示警示標記，且折疊進階 JSON 仍維持向後相容） |
| 無效輸入 | 不適用 | 後端 `bindings` 必填鍵與型別檢查維持既有 `gate/aggregate.go` 規則，本次不放寬既有驗證 |
| 權限不足 | 適用 | UATP1_S03_1（共享會議 Quick Chat 嚴格遵守 BU 與 Group ACL，跨 BU 讀取／發送回傳 403）、UATP1_S03_2（唯讀稽核員 `auditor` 可讀取 Presence 但無法送出 `editing` 狀態，跨 BU 回傳 403） |
| 外部相依失敗 | 不適用 | 維持既有 `mock` / `openai_compatible` AI adapter 錯誤處理與前端 `ProblemAlert` 機制 |
| 重複或併發操作 | 適用 | UATP1_S03_1（兩位成員同時開啟 Quick Chat，一方提問後另一方免重整即可看到共享問答）、UATP1_S03_2（兩位工程角色同時開啟同一節點抽屜，一方進入編輯時另一方即時看到編輯中標記） |
| 狀態轉換 | 適用 | UATP1_S03_2（節點 Presence 從 `viewing` 轉為 `editing`，取消編輯或關閉抽屜後退出編輯中提示） |
| 真實入口路徑 | 適用 | UATP1_S01_1、UATP1_S01_2、UATP1_S02_1、UATP1_S02_2、UATP1_S03_1、UATP1_S03_2（全數經真實 PostgreSQL 16 + Go API + React SPA + Playwright Chromium 驗證） |

## 人工例外申請

無。

## 索取清單

無。

## UATP1_S01 可配置產業範本（Domain Pack）與營造工程三階段問卷

```gherkin
Scenario: 建立 Plan 時可選擇「營造工程（construction_epc）」或預設「軟體研發（software_saas）」範本，並依範本動態產出對應三階段問卷與節點草案
  Given 使用者已登入授權 BU 並進入 + New Plan 介面
  When 選擇「營造工程」範本建立建案計畫，或維持預設「軟體研發」範本建立計畫
  Then 營造範本於 Business、Product、Technical 三層顯示營造實務選項（統包契約、建照與連續壁、BIM 碰撞與變更設計等）且映射到既有 17 種節點型別；預設範本則完整保留原有 SaaS 問卷選項 ID 不退化
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| UATP1_S01_1 | 選擇「營造工程（`construction_epc`）」範本建立 Plan 並完成三階段營造問卷 | 在 `+ New Plan` 選擇 `data-testid="s2-domain-pack-select"` 為 `construction_epc` 後建立 Plan，Business／Product／Technical 三層分別出現營造專屬選項（如 `turnkey_epc`、`permit_diaphragm`、`bim_clash`）而非 `smb`/`canary`/`api`，完成三層作答後可正常進入 `ready` 並呈現 Impact Mindmap | 正常 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |
| UATP1_S01_2 | 預設「軟體研發（`software_saas`）」範本向後相容性 | 未切換範本（預設 `software_saas`）建立 Plan 時，三階段問卷仍產出既有 `-q-biz-1`（`smb`/`ent`）、`-q-prod-1`（`canary`/`runbook`）、`-q-tech-1`（`api`/`database`）選項 ID，確保既有測試零退化 | 邊界 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |

## UATP1_S02 Stage 1 Gate Bindings 結構化表單化與總經理財務／工期決策卡

```gherkin
Scenario: 使用者在 Stage 1 關卡簽核箱透過結構化中文欄位免手寫 JSON 開立 Gate，並於簽核卡片呈現總經理財務、毛利紅線與工期決策摘要卡
  Given 使用者已登入並存在待送審之承諾或規格決策節點
  When 在關卡簽核箱以結構化表單填入必要綁定與選填財務／工期欄位開立 Gate，並由決策者檢視關卡卡片
  Then 前端自動組裝合法 Bindings JSON 送出成功，關卡卡片顯示結構化財務與工期決策卡，且毛利率低於 12% 時顯示紅線警示；進階 JSON 區塊仍可展開編輯以維持相容
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| UATP1_S02_1 | 以結構化中文表單免手寫 JSON 開立 `promise_change` 與 `Gate1` 並顯示財務決策卡 | 在 Stage 1 `關卡簽核箱` 選擇 `promise_change` 後，無須展開 JSON 框，直接填寫結構化欄位（承諾摘要、影響摘要、Why 脈絡、合約總價 `850000000`、預估毛利率 `14.5%`、工期影響 `24個月`）並點擊 `開立關卡` 回傳 HTTP 201；關卡卡片呈現 `data-testid="gate-exec-summary-*"` 顯示合約總價、毛利率與工期 | 正常 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |
| UATP1_S02_2 | 毛利率低於 12% 紅線警示與進階 JSON 折疊區塊向後相容 | 開立 Gate 時填入預估毛利率 `9.5%`（低於 12% 底線），決策卡顯示 `data-testid="gate-margin-warning-*"` 紅線警示；同時展開 `data-testid="gate-bindings-json-toggle"` 後仍可存取 `data-testid="gate-bindings-input"` 直接檢視或覆寫 JSON | 邊界 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |

## UATP1_S03 線上會議共視模式（共享 Quick Chat 與節點即時 Presence）

```gherkin
Scenario: 線上會議期間同 BU 成員共享 Quick Chat 問答討論串，並於節點抽屜即時看到正在檢視或編輯該節點的同事
  Given 兩位同 BU 授權成員各自於獨立瀏覽器 Context 登入工作空間
  When 第一位成員在 Quick Chat 提問（共享模式），或開啟節點抽屜並進入編輯狀態；以及未授權跨 BU 成員嘗試存取
  Then 第二位成員免重整即可於 Quick Chat 看到共享問答串，於節點抽屜看到第一位成員的「編輯中」即時 Presence 標記，且跨 BU 存取回傳 403
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| UATP1_S03_1 | 共享 BU 會議 Quick Chat 討論串（跨成員同步可見＋跨 BU 403 隔離） | 使用者 A 與使用者 B 同時開啟 `Quick Chat`，A 送出提問後，回答同時寫入所屬 BU 共享會議討論串；B 免重整於輪詢週期內在 `data-testid="s2-quick-chat-thread"` 自動看到 A 的提問與 AI 回答；跨 BU 帳號呼叫 `GET/POST .../meeting-chat` 一律回傳 HTTP 403 | 正常 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright 雙 Context） |
| UATP1_S03_2 | 節點抽屜即時 Presence（檢視中／編輯中提示＋跨 BU 與唯讀邊界） | 使用者 A 與使用者 B 同時開啟同一節點的 `NodeDetailDrawer`，A 點擊「修訂內容」進入編輯後，B 免重整於 6 秒內在 `data-testid="s2-drawer-presence-bar"` 看到 A 的「編輯中」標記；A 取消編輯後狀態回退；唯讀稽核員送出 `editing` 或跨 BU 存取 Presence 回傳 HTTP 403 | 權限 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright 雙 Context） |
