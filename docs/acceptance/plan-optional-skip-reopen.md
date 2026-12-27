# 驗收規格：Plan 選答題略過鎖定、`ready`/`applied` 補答退回重算與手動推進（`plan-optional-skip-reopen`）

- 主題：落地 Stage 2 Plan 釐清問卷的兩項核心生命週期行為：選答題（`required == false`）於 `clarifying`/`ready`/`applied` 皆可略過並永久鎖定（不改變 `Status`/`Layer`、不可補答或重略過、`pending_questions` 排除已略過題目）；以及於 `ready`/`applied` 補答題目時退回 `clarifying` 至該題所屬層級並由 AI 重算草案、不自動跳回 `ready`，由使用者手動逐層推進回 `ready` 並支援重新 Apply（upsert 正常且不破壞既有決策節點／Gate 關聯）。
- ID 前綴：POSR

## 案例展開檢查清單

| 項目 | 是否適用 | 對應情境或不適用原因 |
|---|---|---|
| 正常流程 | 適用 | POSR_S01_1（選答題於 `clarifying`/`ready`/`applied` 略過鎖定與 Overview 計數）、POSR_S02_1（`ready` 補答退回 `clarifying`、AI 重算草案與手動逐層推進）、POSR_S03_1（`applied` 補答退回、手動推進回 `ready` 並重新 Apply 不破壞既有節點／Gate）、POSR_S05_1（工作台 Playwright 完整流程） |
| 輸入邊界值 | 適用 | POSR_S01_2（必答題不可略過 `422 REQUIRED_QUESTION_CANNOT_SKIP`，已略過題目不可補答／重略過 `422 QUESTION_ALREADY_SKIPPED`） |
| 無效輸入 | 適用 | POSR_S01_2（略過必答題、補答或重略過已鎖定題目回傳 422；`archived` 狀態拒絕略過／補答 `422 PLAN_ARCHIVED`） |
| 權限不足 | 適用 | POSR_S04_1（唯讀 `auditor`、非授權 Group 成員與跨 BU 呼叫 `skip`/`advance-layer` 一律回傳 403） |
| 外部相依失敗 | 不適用 | 維持既有 `mock` / `openai_compatible` AI adapter 錯誤處理與前端 `ProblemAlert` 機制 |
| 重複或併發操作 | 適用 | POSR_S04_1（`skip` 與 `advance-layer` 缺失或過期 `If-Match` 回傳 `409 CONCURRENCY_CONFLICT`，同 `Idempotency-Key` 重播回傳一致 ETag 與結果） |
| 狀態轉換 | 適用 | POSR_S01_1（`pending -> skipped` 不改變 `Plan.Status`/`Layer`）、POSR_S02_1（`ready -> clarifying(layer) -> ... -> ready`）、POSR_S03_1（`applied -> clarifying(layer) -> ... -> ready -> applied`） |
| 真實入口路徑 | 適用 | POSR_S01_1、POSR_S01_2、POSR_S02_1、POSR_S03_1、POSR_S04_1（真實 PostgreSQL 16 + Go HTTP API）、POSR_S05_1（真實 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |

## 人工例外申請

無。

## 索取清單

無。

## POSR_S01 選答題於 `clarifying`/`ready`/`applied` 略過與鎖定、必答題不可略過

```gherkin
Scenario: 選答題於 clarifying、ready 與 applied 狀態皆可略過並鎖定，必答題不可略過
  Given 授權 BU 內存在包含必答題與選答題的 Plan
  When 使用者對 pending 選答題呼叫 POST .../questions/{question_id}/skip，或嘗試略過必答題與重複操作已略過題目
  Then 選答題於 clarifying/ready/applied 皆轉為 skipped 且不改動 Plan.Status 與 Plan.Layer，Overview pending_questions 排除已略過題目；已略過題目不可補答或重略過（422 QUESTION_ALREADY_SKIPPED），必答題回傳 422 REQUIRED_QUESTION_CANNOT_SKIP
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| POSR_S01_1 | 選答題於 `clarifying` / `ready` / `applied` 略過並鎖定，且 Overview 計數正確排除 | 於 `clarifying` 略過 `q-biz-2`、`ready` 略過 `q-prod-2`、`applied` 略過 `q-tech-2` 均回傳 HTTP 200，各題 `status` 成為 `skipped` 且 `Plan.Status` 與 `Plan.Layer` 不變；`workspace/overview` 中 `pending_questions` 排除已略過題目、`skipped_questions` 正確累計；對已略過題目補答或重略過皆回傳 422 `QUESTION_ALREADY_SKIPPED` | 正常 | 新增 | 後端整合測試 | fake（本機獨立測試 PostgreSQL 16 + Go HTTP API + mock PlanAI） |
| POSR_S01_2 | 必答題不可略過與已略過鎖定不可突破（含 `archived` 拒絕） | 對 `required == true` 題目呼叫 `POST .../skip` 回傳 HTTP 422 且錯誤碼為 `REQUIRED_QUESTION_CANNOT_SKIP`，資料庫狀態維持 `pending`；已略過題目呼叫 `POST .../answers` 或重複 `POST .../skip` 回傳 HTTP 422 `QUESTION_ALREADY_SKIPPED`；封存後呼叫 `POST .../skip` 回傳 HTTP 422 `PLAN_ARCHIVED` | 邊界 | 新增 | 後端整合測試 | fake（本機獨立測試 PostgreSQL 16 + Go HTTP API） |

## POSR_S02 `ready` 狀態補答退回 `clarifying`、AI 重算草案與手動逐層推進

```gherkin
Scenario: ready 狀態補答題目退回 clarifying 至所屬層級並由 AI 重算草案，不自動跳回 ready，由使用者手動逐層推進
  Given 一筆已完成三層必答並進入 ready 狀態的 Plan
  When 使用者於 ready 狀態補答 business 層級題目，再逐次點選或呼叫手動推進（advance-layer）
  Then 補答後回傳 200，Plan 退回 clarifying 且 Layer 切回 business 並重算 NodeDrafts，不會自動跳回 ready；後續補答同層選答題仍留在 business，須手動呼叫三次 advance-layer（business -> product -> technical -> ready）才回到 ready
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| POSR_S02_1 | `ready` 補答選答題退回 `clarifying` 所屬層級、AI 重算草案與手動逐層推進回 `ready` | 於 `ready` 狀態補答 `business` 選答題 `q-biz-2`，回傳 HTTP 200、`status == "clarifying"`、`layer == "business"` 且 `node_drafts` 反映最新回答重算內容；繼續編輯同層題目不自動跳層；依序呼叫三次 `POST .../advance-layer` 分別推進為 `clarifying/product`、`clarifying/technical`、`ready/technical` | 正常 | 新增 | 後端整合測試 | fake（本機獨立測試 PostgreSQL 16 + Go HTTP API + mock PlanAI） |

## POSR_S03 `applied` 狀態補答退回、手動推進與重新 Apply Upsert 不破壞既有關聯

```gherkin
Scenario: applied 狀態補答選答題退回 clarifying，手動推進回 ready 後重新 Apply 正常更新且不破壞既有決策節點與 Gate
  Given 一筆已套用（applied）並已寫入決策節點、Impact Edges 與 pending Gates 的 Plan
  When 使用者於 applied 狀態補答 technical 層級選答題，手動推進回 ready 後重新呼叫 Apply（含針對既有低風險節點之 upsert）
  Then 補答不報 PLAN_NOT_CLARIFYING 並退回 clarifying/technical，手動 advance-layer 回到 ready；重新 Apply 回傳 HTTP 200 與 status == "applied"，既有決策節點、Impact Edges 與 Gate 關聯皆保持完整不破壞
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| POSR_S03_1 | `applied` 補答選答題退回 `clarifying`、手動推進回 `ready` 並重新 Apply upsert 保留既有節點與 Gate | 初次 `Apply` 寫入節點、邊與 Gate 後，於 `applied` 補答 `q-tech-2` 回傳 HTTP 200（`clarifying/technical`），手動 `advance-layer` 回到 `ready`；重新 `POST .../apply` 成功回傳 HTTP 200（`status == "applied"`），原有高風險 Gate、Impact Edges 與決策節點全數完整保留；再次退回並以 `target_node_id` 執行 upsert 重套用可正常升版既有低風險節點而不破壞既有關聯 | 正常 | 新增 | 後端整合測試 | fake（本機獨立測試 PostgreSQL 16 + Go HTTP API + mock PlanAI） |

## POSR_S04 ETag 樂觀鎖 `409` 與 Group ACL / Role `403` 防護

```gherkin
Scenario: skip 與 advance-layer 嚴格執行 ETag 樂觀鎖與 Group ACL / 寫入權限防護
  Given 授權 BU 內存在受限群組（grp-sales）的 Plan
  When 缺權限角色、缺群組權限成員或跨 BU 成員呼叫 skip 或 advance-layer，或合法成員帶入錯誤 If-Match 版本號
  Then 權限或群組不足一律回傳 403 Forbidden；If-Match "0" 或過期版本號一律回傳 409 CONCURRENCY_CONFLICT 且不更動資料庫狀態；同 Idempotency-Key 重播回傳一致結果與 ETag
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| POSR_S04_1 | `skip` 與 `advance-layer` 之 ETag `409 CONCURRENCY_CONFLICT`、Idempotency 重播與 Group ACL / Role `403` 防護 | `auditor`、缺 `grp-sales` 之同 BU `builder`、及跨 BU `beta.builder` 呼叫 `POST .../skip` 或 `POST .../advance-layer` 均回傳 HTTP 403；帶入 `If-Match: "0"` 或過期版本號皆回傳 HTTP 409 `CONCURRENCY_CONFLICT` 且 `plans.version` 不變；同 `Idempotency-Key` 重播回傳相同 HTTP 200 與 `ETag` | 權限 | 新增 | 後端整合測試 | fake（本機獨立測試 PostgreSQL 16 + Go HTTP API） |

## POSR_S05 前端工作台完整互動路徑（Playwright Chromium E2E）

```gherkin
Scenario: 使用者在 AllWill 工作台略過選答題鎖定、進入 ready/applied 後補答退回 clarifying，並手動點擊推進回到 ready 與重新套用
  Given 使用者登入 AllWill 工作空間並建立新 Plan
  When 略過商業層選答題確認鎖定標記、完成三層必答進入 ready 後補答技術層選答題，並點擊「確認完成釐清」推進回 ready 與套用後再次補答退回推進
  Then 畫面呈現 s2-question-skipped-* 鎖定卡片且無再作答控制項；ready 與 applied 補答皆不報 PLAN_NOT_CLARIFYING 並退回 clarifying 對應階段；點擊 s2-advance-layer-btn 逐層推進回 ready 且無任何 Console/Page Error
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| POSR_S05_1 | 工作台略過選答題鎖定、`ready`/`applied` 補答退回 `clarifying`、手動點擊 `s2-advance-layer-btn` 推進回 `ready` 與重套用 | 在工作台對必答題不顯示略過鈕，點擊 `s2-q-skip-*` 略過 `q-biz-2` 後出現 `s2-question-skipped-*` 鎖定卡片；完成三層必答進入 `ready` 後補答 `q-tech-2`（HTTP 200，無 `PLAN_NOT_CLARIFYING`）退回 `clarifying/technical`；點擊 `s2-advance-layer-btn` 回到 `ready` 並套用進入 `applied`；於 `applied` 補答 `q-prod-2` 退回 `clarifying/product`、兩度點擊 `s2-advance-layer-btn` 回到 `ready` 並重新套用成功，全程零 Console/Page Error | 正常 | 新增 | 瀏覽器自動化 | fake（本機獨立測試 PostgreSQL 16 + Go API + React SPA + Playwright Chromium） |
