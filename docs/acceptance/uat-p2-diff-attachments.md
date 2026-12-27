# 驗收規格：營造業 UAT P2 版本歷程 Diff、交接包討論整合與圖說附件綁定（`uat-p2-diff-attachments`）

- 主題：落地營造公司 UAT 報告之 P2 深度工程協作功能：決策節點版本歷程與欄位級 Diff 檢視、`/goal` 交接包納入授權會議討論留言（零破壞既有 12 筆 golden 測試）、以及工程圖說／BIM 附件 SHA-256 雜湊登記與 `Gate1` `spec_manifest` 一鍵綁定。
- ID 前綴：UATP2

## 案例展開檢查清單

| 項目 | 是否適用 | 對應情境或不適用原因 |
|---|---|---|
| 正常流程 | 適用 | UATP2_S01_1（節點修訂後於抽屜展開版本歷程與欄位級 Diff）、UATP2_S02_1（`/goal` 交接包自動納入該節點授權討論留言）、UATP2_S03_1（於抽屜上傳登記工程圖說計算 SHA-256 並於 `Gate1` 一鍵帶入 `spec_manifest`） |
| 輸入邊界值 | 適用 | UATP2_S02_2（無討論留言之節點產出 `/goal` 交接包維持原格式不退化，且嚴格維持 Group ACL 不外洩受限群組留言） |
| 無效輸入 | 適用 | UATP2_S03_2（拒絕非法 `sha256_digest` 格式或未允許副檔名之附件登記，回傳 HTTP 400） |
| 權限不足 | 適用 | UATP2_S01_2（跨 BU 或未授權群組讀取版本歷程回傳 403）、UATP2_S02_2（受限群組留言不洩漏至無權限者之交接包）、UATP2_S03_2（唯讀稽核員 `auditor` 隱藏附件上傳表單且 API 寫入回傳 403，跨 BU 回傳 403） |
| 外部相依失敗 | 不適用 | 本次不串接外部雲端儲存或外部推論端點，附件採瀏覽器 Web Crypto SHA-256 計算與 PostgreSQL metadata 登記 |
| 重複或併發操作 | 不適用 | 節點版本序號已由既有 `events` 樂觀鎖與 P0/P1 測試保障 |
| 狀態轉換 | 適用 | UATP2_S01_1（節點由 `v1` 修訂至 `v2` 後，歷程清單完整呈現 `v1` 與 `v2` 及變更欄位對照） |
| 真實入口路徑 | 適用 | UATP2_S01_1、UATP2_S01_2、UATP2_S02_1、UATP2_S02_2、UATP2_S03_1、UATP2_S03_2（全數經真實 PostgreSQL 16 + Go API + React SPA + Playwright Chromium 驗證） |

## 人工例外申請

無。

## 索取清單

無。

## UATP2_S01 決策節點版本歷程與欄位級 Diff 檢視

```gherkin
Scenario: 決策節點經修訂產生多版本後，授權成員可在節點抽屜展開版本歷程並檢視欄位級差異，未授權成員存取遭拒
  Given 授權 BU 內存在一筆已由 v1 修訂至 v2 之決策節點
  When 授權成員開啟 NodeDetailDrawer 並展開版本歷程面板，或跨 BU 成員嘗試呼叫版本歷程 API
  Then 授權成員可看到 v1 與 v2 的修訂者、時間與標題／摘要／規範之欄位級前後對照差異；跨 BU 呼叫回傳 HTTP 403
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| UATP2_S01_1 | 節點由 v1 修訂至 v2 後於 `NodeDetailDrawer` 檢視版本歷程與欄位級 Diff | 在 `NodeDetailDrawer` 點擊 `data-testid="s2-drawer-history-toggle"` 展開 `data-testid="s2-drawer-history-panel"`，列出 v1 與 v2 歷程項目，並於 `data-testid="s2-revision-diff-2"` 清楚呈現 v1 舊值與 v2 新值之摘要／規範欄位級差異 | 正常 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |
| UATP2_S01_2 | 版本歷程 API 權限隔離（跨 BU 與未授權群組回傳 403） | 僅具 `bu-beta` 權限之帳號呼叫 `GET /api/v1/business-units/bu-alpha/decision-nodes/{id}/revisions` 回傳 HTTP 403；無受限群組權限之同 BU 帳號存取受限群組節點歷程亦回傳 HTTP 403 | 權限 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + Playwright Chromium API 請求） |

## UATP2_S02 `/goal` 交接包納入節點會議討論留言與 Group ACL 保護

```gherkin
Scenario: 產生決策節點 /goal 交接包時自動納入授權範圍內的團隊討論留言，同時確保無留言節點零退化且不外洩受限群組留言
  Given 決策節點已有團隊成員於 NodeDetailDrawer 留下會議討論紀錄
  When 工程角色於個人 Agent 銜接頁產生該節點之 /goal 交接包，或於無留言節點與受限群組情境下產生交接包
  Then 交接包工作簡報包含授權討論留言區段與留言內容；無留言節點維持原有格式；未授權群組留言絕不出現在交接包內
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| UATP2_S02_1 | `/goal` 交接包工作簡報自動包含該節點授權討論留言 | 在節點新增會議討論留言後，於 Stage 1 `個人 Agent 銜接` 產生該節點交接包，`data-testid="handoff-work-brief"` 包含 `## Discussion Notes` 區段與留言內容及發言角色 | 正常 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |
| UATP2_S02_2 | 無留言節點格式向後相容與受限群組留言 ACL 隔離 | 無留言之節點產出 `/goal` 交接包不含多餘空白 `## Discussion Notes` 區段；在含 `grp-exec` 受限群組留言之節點上，僅具 `grp-alpha-core` 權限者產出之交接包絕不包含 `grp-exec` 留言內容 | 邊界 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |

## UATP2_S03 工程圖說／BIM 附件 SHA-256 雜湊登記與 `Gate1` 一鍵綁定

```gherkin
Scenario: 工程師於節點抽屜上傳工程圖說自動計算 SHA-256 雜湊並登記版次，於 Gate1 開立時一鍵帶入 spec_manifest，同時拒絕非法輸入與唯讀越權
  Given 授權 BU 存在一筆工程規格節點
  When 工務主管於 NodeDetailDrawer 選擇工程圖說檔案與版次並登記，再前往 Stage 1 關卡簽核箱開立 Gate1；或由唯讀稽核員／無效格式嘗試登記
  Then 系統以 SHA-256 雜湊登記附件並於抽屜清單顯示，Gate1 頁面提供一鍵帶入該附件雜湊至 spec_manifest 並成功開立關卡；無效雜湊／未允許副檔名回傳 400，唯讀稽核員隱藏上傳表單且 API 寫入回傳 403
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| UATP2_S03_1 | 抽屜上傳圖說計算 SHA-256 雜湊登記，並於 `Gate1` 一鍵帶入 `spec_manifest` 開立關卡 | 於 `NodeDetailDrawer` 附件區（`s2-drawer-attachments-section`）選取 `.pdf` 檔案並填版次 `Rev.B` 送出，成功登記並顯示檔名、版次與 `sha256:` 雜湊（重整後持久化）；切換至 Stage 1 `關卡簽核箱` 選 `Gate1` 與該節點後，從 `data-testid="gate1-attachment-select"` 選取該圖說即自動填入 `spec_manifest` 並成功開立 `Gate1` | 正常 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |
| UATP2_S03_2 | 附件登記防呆（非法 SHA-256／禁止副檔名回傳 400；唯讀稽核員與跨 BU 回傳 403） | 呼叫 `POST .../attachments` 傳入非法 `sha256_digest` 或 `.exe` 副檔名回傳 HTTP 400；`audit.viewer` 開啟抽屜不顯示 `s2-attachment-submit-btn` 且直接呼叫 `POST .../attachments` 回傳 HTTP 403；跨 BU 存取回傳 HTTP 403 | 權限 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |
