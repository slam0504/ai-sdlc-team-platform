# stage1-mvp-p1 第 1 輪獨立審查紀錄

基準 SHA：217f1102fbb4d2e91b9d13e967b85ecb7896c852
受審 SHA：0bff942fa92d97d996f90e70441ab09cb60e3704

**本輪需修正。** 三項 P1 驗收案例均有綠燈紀錄，核准鏈也已實測通過，但存在冪等性、事件資料一致性、Clean Architecture 依賴方向及修改範圍等阻塞問題，目前不符合合併條件。

本輪依草案 §4.4 執行一般審查，採雙層阻塞判定。全程唯讀，未修改檔案，未執行任何 Git 寫入操作。

以下程式路徑省略 `backend/internal/` 前綴，紀錄檔路徑省略 `../ai-sdlc-team-platform-records/stage1-mvp/` 前綴。

## 一、問題清單

### B1 [阻塞] 冪等紀錄與業務寫入分屬不同交易，併發重送可能重複建立節點

**判定依據：第一層，規格未達及資料正確性缺陷。**

查證實際執行順序如下。

1. `adapters/httpapi/decision_handler.go:514-534` 先查詢冪等紀錄。
2. `adapters/httpapi/decision_handler.go:536-540` 執行業務操作。
3. `application/decision/service.go:130-166` 產生新節點 ID，於 `WithinTx` 內完成事件與投影寫入並提交。
4. `adapters/httpapi/decision_handler.go:549-561` 在業務交易結束後才儲存冪等紀錄。
5. `adapters/postgres/eventstore.go:551-563` 遇到相同鍵時以 `ON CONFLICT DO UPDATE` 覆寫原紀錄。

兩個相同 `Idempotency-Key` 的建立請求若同時查無紀錄，就能各自產生不同節點 ID、各自提交事件，最後互相覆寫冪等紀錄。即使第二個請求使用不同內容，也可能避開預期的 422。

此外，業務交易提交後若 `Save` 失敗，呼叫端收到錯誤，但資料已經寫入，重試仍可能再次建立節點。

現有測試沒有涵蓋此情境。`adapters/httpapi/p1_eventstore_test.go:310-338` 的併發請求各自產生不同 UUID，同鍵測試則在 `:380-440` 依序執行。

**修正要求：** 讓同一冪等鍵的競爭處理、業務寫入與回應紀錄具備一致的交易保證。補測同鍵同內容併發、同鍵不同內容併發，以及冪等紀錄儲存失敗時的回滾。

### B2 [阻塞] Application 直接依賴 Adapters，違反既定 Clean Architecture

**判定依據：第一層，明訂架構要求未達。**

- `docs/plan/stage1-mvp-plan.md:18-21,35-38` 明訂內層不得依賴外層，Application 的依賴範圍為 Domain、Ports 與指定的 core 契約。
- `application/decision/service.go:14` 直接 import `internal/adapters/platform`。
- `application/decision/service.go:131,148,240,249,256,321,343,367,417-419` 直接呼叫 `platform.NewULID`、`platform.NewUUID`。
- `adapters/platform/runtime.go:3-27,76-83` 顯示該套件同時依賴 pgx、HTTP、JWT、MCP 及多個基礎設施 adapter。

即使目前只呼叫 ID 產生函式，Go 的套件依賴仍然由 Application 指向 Adapters。

**修正要求：** 透過建構子注入 ID 產生能力，或採用符合既有分層規範的內層契約，移除 Application 對 `internal/adapters` 的直接依賴。

### B3 [阻塞] 同一事件的信封與 payload 使用不同事件 ID

**判定依據：第一層，事件資料一致性缺陷。**

- `application/decision/service.go:148` 建立領域事件時已產生事件 ID。
- `domain/decision/events.go:98-106` 將該 ID 寫入 `ddd.BaseEvent.ID`。
- `go-ddd-core@v0.15.0/domain/event.go:18-25` 定義該欄位序列化為 `event_id`。
- `application/decision/service.go:422-440` 將整個領域事件序列化成 payload。
- `adapters/postgres/eventstore.go:98-100,166-182` 又產生獨立的 ULID 作為事件信封 ID。
- `application/decision/service.go:341-370` 的 ImpactEdge 寫入也有相同情況。

因此同一筆事件會帶有兩個各自產生的 `event_id`。讀取信封與讀取 payload 的消費端無法可靠地以同一事件識別碼追蹤或去重。

現有 `adapters/httpapi/p1_eventstore_test.go:200-211` 只檢查信封欄位存在，沒有比對兩個 ID。

**修正要求：** 指定唯一事件 ID 來源，避免同一事件重複產生識別碼，並補上節點與 ImpactEdge 的持久化一致性測試。若需調整 `ports/auditstore` 共用契約，應由整合者處理範圍與契約同步。

### B4 [阻塞] 雜湊鏈未涵蓋事件信封的 `occurred_at`

**判定依據：第一層，稽核資料完整性缺陷。**

- `ports/auditstore/store.go:29-47` 將 `OccurredAt` 納入事件信封。
- `backend/migrations/001_stage1_mvp.up.sql:39-57` 將 `occurred_at` 獨立持久化。
- `adapters/postgres/eventstore.go:100-115,297-312,448-484` 寫入與驗證所使用的 `computeEventHash` 皆未納入信封的 `OccurredAt`。

即使 payload 內另有領域事件時間，信封的 `occurred_at` 仍是獨立欄位。僅該欄位發生異動時，目前的重新計算無法辨識。

資料庫確實另有不可變觸發器，見 `backend/migrations/001_stage1_mvp.up.sql:95-105`，但這不能補足驗鏈本身的欄位缺口。

**修正要求：** 將信封時間納入一致的雜湊輸入，處理 PostgreSQL 時間精度與 UTC 正規化，補測事件時間不一致時的驗鏈結果。

### B5 [阻塞] 新增的驗收測試檔超出 P1 允許修改範圍

**判定依據：第一層，越界修改。**

`docs/plan/stage1-mvp-plan.md:91-93` 明列 HTTP 層允許修改的檔案為：

- `backend/internal/adapters/httpapi/problem.go`
- `backend/internal/adapters/httpapi/decision*.go`

實際新增 `backend/internal/adapters/httpapi/p1_eventstore_test.go:1-656`，不符合上述檔名範圍。`handoff-p1.md:5` 也列出該檔，但未提供額外授權依據。

`git diff --name-status 217f110..0bff942` 實測顯示此檔為新增。

**修正要求：** 由整合者正式確認並補足允許範圍，或將測試移至符合規劃的檔名，同步更新測試清單及重新核對紅燈證據。不得直接刪除測試規避範圍限制。

### B6 [阻塞] 查詢冪等快取前尚未完成操作角色授權

**判定依據：第一層，權限缺陷及明訂授權順序未達。**

- `docs/plan/stage1-mvp-plan.md:50` 要求先驗證授權再查冪等快取。
- `adapters/httpapi/decision_handler.go:95-109` 只檢查身分、BU 格式與 BU 存取權。
- `adapters/httpapi/decision_handler.go:273-296,317-340` 將操作角色檢查放在業務回呼內。
- `adapters/httpapi/decision_handler.go:514-536` 命中快取後直接回應，不會執行該回呼。
- `domain/decision/aggregate.go:309-314,474-476` 確認及 Drop 操作具有明確角色限制。
- `domain/identity/types.go:154-159,174-179` 顯示 Agent 可以與本人共用 `EffectiveOwnerID()`，但兩者可使用的角色不同。

同一使用者在角色被撤銷、仍保有 BU 權限時，重送原操作可能直接取得先前的成功回應。本人與 Agent 共用快取識別範圍時也有相同風險。

這項問題可直接由目前的 P1 呼叫順序判定，不必等 P2 的 JWT 或 OIDC 實作完成。

**修正要求：** 在快取查詢前完成當次操作所需的授權，並確認不同身分類型的冪等範圍符合權限模型。補測角色撤銷及本人／Agent 重送情境。

## 二、建議事項

### S1 [建議] 驗鏈應使用一致的資料庫快照

`adapters/postgres/eventstore.go:249-259,327-335` 先讀鏈頭，再讀全部事件。兩次讀取之間若有其他交易提交事件，可能得到舊鏈頭與新事件集合，將正常資料誤判為鏈頭不一致。

建議使用一致的讀取快照，補上寫入與驗鏈同時進行的測試。此問題會明確回報驗鏈失敗，未同時符合第二層重大三條件。

### S2 [建議] 不可變觸發器測試應確認實際錯誤來源

`adapters/httpapi/p1_eventstore_test.go:240-251` 確實送出 SQL UPDATE 與 DELETE，但只檢查 `err != nil`。

`backend/migrations/001_stage1_mvp.up.sql:95-105` 已明訂觸發器錯誤內容與 `insufficient_privilege`。建議比對 PostgreSQL 錯誤碼及觸發器訊息，排除其他資料庫錯誤造成的誤判。

目前有實際 SQL 操作與真實觸發器，沒有證據支持將此測試判定為假測試。

### S3 [建議] 統一 Application 的錯誤模型

`docs/plan/stage1-mvp-plan.md:38` 要求使用 `errorsx.Error` 搭配 `WithDetail("current_version", ...)`。

目前 `application/decision/service.go:286-292` 直接回傳 `auditstore.ConcurrencyConflictError`，HTTP 層在 `adapters/httpapi/problem.go:46-87` 分別處理多種錯誤型別。

既有 `ports/auditstore/store.go:18-27` 確實定義了此契約，因此建議保留 Port 錯誤，於 Application 邊界轉換為規劃所定的統一錯誤模型。此做法也符合 `go-ddd-core@v0.15.0/docs/anti-patterns.md:196-228` 的方向。

### S4 [建議] HTTP 500 不應直接回傳底層錯誤字串

`adapters/httpapi/problem.go:100-110` 將未分類錯誤的 `err.Error()` 直接放入回應。`adapters/postgres/eventstore.go:138-147` 等位置會保留 PostgreSQL 原始錯誤。

建議將完整錯誤留在伺服器紀錄，對外使用固定訊息。目前未取得實際敏感資料外洩的執行證據。

### S5 [建議] 補齊 JSON 請求邊界檢查

`adapters/httpapi/decision_handler.go:500,597-613,622-632` 使用 `LimitReader` 截取內容，且 JSON 解碼成功一次後未確認後續是否為 EOF。

建議明確拒絕超過大小限制及包含多個 JSON 值的請求，並確保冪等指紋與實際接受的完整內容一致。

### S6 [建議] 修正測試格式與交接紀錄

- `gofmt -l` 實測只列出 `backend/internal/adapters/httpapi/p1_eventstore_test.go`，`gofmt -d` 顯示 `:567-574` 等位置有格式差異。
- `handoff-p1.md:31-32` 在禁止寫入密碼的章節附上含帳密的本機預設連線字串。該值與 `testutil/pgtest.go:18` 一致，建議改為引用環境變數及預設值來源。

## 三、BDD 驗收核對

### 既有七項

| 項目 | 結果 | 查證依據 |
|---|---|---|
| 1. 案例對應實際情境 | 通過 | `docs/acceptance/stage1-mvp.md:43-56` 涵蓋事件鏈、併發、冪等及無效輸入。測試透過實際 HTTP Server 與 PostgreSQL adapter，見 `adapters/httpapi/p1_eventstore_test.go:40-53`。 |
| 2. AC-ASSERT 是否驗證預期結果 | 部分符合 | 三案均有實際斷言，詳見下表。併發同鍵缺口見 B1，觸發器斷言精度見 S2。 |
| 3. 紅燈失敗原因 | 通過，證據範圍有限 | `.scratch/ac-runs/6d636bab/go-junit.xml:3,6,9` 三案均收到 `500 not implemented`。紅燈 commit 的 `decision_handler.go:65-79` 確實全部路由指向未實作處理器。 |
| 4. 規格與核准版本 | 通過 | `acceptance-approval-v1.md:3-9`、`red-p1.md:13-16`、`acceptance-run-p1.md:15-18` 一致，規格雜湊及逐版核對均已實測。 |
| 5. 資料來源宣告 | 符合，版本另列未驗證 | `.scratch/ac-runs/6d636bab/data-sources.jsonl:1-3` 與 `c1528c3d/data-sources.jsonl:1-3` 均宣告 fake。實作使用本機 PostgreSQL 隔離 schema 與測試身分，見 `testutil/pgtest.go:22-78`、`p1_eventstore_test.go:28-53`。 |
| 6. 測試清單完整性 | P1 登記符合 | `docs/acceptance/stage1-mvp.tests.md:5-7` 與 `p1_eventstore_test.go:91,254,444` 三個測試識別及 JUnit 相符。其餘 16 案屬後續階段。 |
| 7. 紅燈後是否削弱測試 | 通過 | `git diff --quiet 51787fa 0bff942 -- backend/internal/adapters/httpapi/p1_eventstore_test.go docs/acceptance/stage1-mvp.tests.md` exit 0。 |

#### 三案關鍵斷言逐案核對

| 案例 | 實際驗證內容 | 判定 |
|---|---|---|
| `S1MVP_S02_1` | `p1_eventstore_test.go:131-167,190-251` 檢查建立、更新、ETag、14 欄、前後雜湊、鏈頭、驗鏈結果、SQL UPDATE／DELETE。 | 已涵蓋主要成功情境，尚未證明所有事件欄位受保護，見 B3、B4、S2。 |
| `S1MVP_S02_2` | `p1_eventstore_test.go:310-377,380-440` 檢查一筆成功、一筆 409、`current_version=2`、事件筆數、同鍵回放及異內容 422。 | 已驗證不同鍵併發與同鍵依序重送，未涵蓋 B1。 |
| `S1MVP_S02_3` | `p1_eventstore_test.go:484-535,550-654` 檢查缺少 If-Match、萬用字元、非法類型、終態復活及事件筆數不變。 | 指定情境有實際 HTTP 與資料庫斷言。 |

紅燈的限制需要保留在紀錄中。原始 JUnit 證明三案確實因未實作而失敗，但第一、二案停在建立節點，第三案停在缺少 If-Match。這份證據無法分別證明後續每個業務斷言都曾獨立失敗。

### 新增六項

| 項目 | 結果 | 查證依據 |
|---|---|---|
| 1. 全部核准版本逐版核對 | 通過 | 紀錄目錄只有 v1，`python3 -B .../ac_trace.py --verify-chain .../acceptance-approval-v*.md` exit 0，輸出 v1 通過。 |
| 2. 非情境區段是否改變判定 | 通過 | `docs/acceptance/stage1-mvp.md:1-25` 為主題、檢查清單及空白例外／索取清單。`git diff --quiet 217f110 0bff942 -- docs/acceptance/stage1-mvp.md` exit 0。 |
| 3. 4.6／4.7 完整驗證指令 | 部分符合 | `docs/plan/stage1-mvp-plan.md:68-84` 最終指令包含逐版核對及完整 `--run`，未使用 `--cases`、`--regression`。但 `:67` 引用的階段驗證腳本不存在，詳見試跑觀察。 |
| 4. 紅燈後及跨階段測試異動 | 本輪符合 | `acceptance-run-p1.md:40-43` 與實測差異一致。尚未 squash，沒有跨階段 `Reviewed-SHA` 可核對。 |
| 5. 修改仍標為既有的案例 | 不適用 | `acceptance-approval-v1.md:8-18` 記錄新增 19、修改 0，三個 P1 案例皆標為新增，見規格 `:54-56`。 |
| 6. 核准紀錄追蹤、歷史及延後驗證 | 通過 | 紀錄分支為 `workflow-records`，核准檔追蹤及 HEAD 一致性檢查皆 exit 0。歷史核對如下，無延後驗證例外。 |

核准紀錄歷史另行查證：

- `git log --oneline -- stage1-mvp/acceptance-approval-v1.md` 顯示 `6793dae`、`33e8a91` 兩筆。
- `git diff 6793dae 33e8a91 -- stage1-mvp/acceptance-approval-v1.md` 確認只有 `:55` 的 `S1MVP_S02_2` 指紋修正，未修改核准原話或案例範圍。
- 修正後的 v1 已通過本輪 `--verify-chain`。
- `acceptance-approval-v1.md:11-15`、`acceptance-run-p1.md:32-34` 均無核准例外。

## 四、go-ddd-core 與反模式檢查

依 `backend/go.mod:11-12` 鎖定的 `go-ddd-core v0.15.0`、`go-ddd-adapters v0.14.0` 及本機對應版本原始碼核對。

| 檢查項目 | 判定與證據 |
|---|---|
| 富聚合根 | 符合。`domain/decision/aggregate.go:76-99,213-298,302-339,373-393,464-495` 使用 `BaseAggregate`、私有狀態、規則驗證與 `Record`。 |
| Domain 隔離 | 未發現 DB、HTTP、ORM 依賴。`domain/decision/aggregate.go:3-11`、`events.go:3-9`。 |
| 建構子注入 | 部分符合。`application/decision/service.go:107-115` 注入交易與儲存契約，但 ID 產生依賴違反分層，見 B2。 |
| 強型別查詢與修訂 | 符合。`application/decision/service.go:20-106,186-245` 使用 command／query 結構。HTTP 回應使用 map 不直接構成 Application 的 map patch 反模式。 |
| 統一錯誤模型 | 尚未完全符合，見 S3。 |
| 事件與投影交易 | 節點及邊的事件和投影共用交易，見 `service.go:156-166,278-308,327-378`。冪等紀錄仍在交易外，見 B1。 |
| 樂觀鎖與零跳號 | `adapters/postgres/eventstore.go:67-97,123-164` 先鎖鏈頭、核對版本再寫入及更新鏈頭，與 `S02_2` 的綠燈證據相符。 |
| 過度 mock／未實作 stub | 受審版本使用實際 HTTP handler、pgx repository 與 EventStore，見 `p1_eventstore_test.go:40-53`、`decision_handler.go:81-93`。未發現紅燈版本的 `notImplemented` 路由殘留。 |

因此無法認定本版已完全符合 Clean Architecture 或不存在反模式。

## 五、驗證結果

### 本輪實際執行的唯讀檢查

| 命令或檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD`、`git rev-parse --abbrev-ref HEAD` | 與指定受審版本一致，分支為 `feat/stage1-mvp-p1-eventstore`。 |
| `git rev-parse stage1-mvp-base-v1^{} origin/feat/stage1-mvp origin/feat/stage1-mvp-p1-eventstore` | 本機 tag、整合分支追蹤參照與階段分支追蹤參照均符合指定版本。 |
| `git diff --stat 217f110 0bff942` | 10 個檔案，新增 3,986 行。 |
| `git diff --check 217f110 0bff942` | exit 0。 |
| `git diff --quiet 0bff942 --` | exit 0，追蹤檔與受審版本一致。 |
| `git merge-base --is-ancestor 6195c43 217f110` | exit 0，規格 commit 為基準祖先。 |
| `git merge-base --is-ancestor 51787fa 0bff942` | exit 0，紅燈 commit 為受審版本祖先。 |
| 紀錄 worktree `git ls-files --error-unmatch -- stage1-mvp/acceptance-approval-v1.md` | exit 0。 |
| 紀錄 worktree `git diff --quiet HEAD -- stage1-mvp` | exit 0。 |
| `git hash-object docs/acceptance/stage1-mvp.md` | `460bb5bb1ae9951a887c8eacf29436fa33e394b2`，與兩份報告及核准紀錄相符。 |
| `git hash-object` 對外部 `ac_trace.py` | `2387219ccdf6e7a71a1372792325d8b18cc9857d`，與紅綠燈報告相符。 |
| `python3 -B .../ac_trace.py --verify-chain` | exit 0，v1 通過。 |
| Python XML 解析兩份 JUnit | 紅燈 HTTP 3 測試、3 失敗、0 skip。綠燈 HTTP 3 測試、Domain 3 測試，共 6 通過、0 失敗、0 skip。 |
| `gofmt -l`、`gofmt -d` | 命令 exit 0，但列出 1 個未格式化檔案，見 S6。 |
| `git ls-files --error-unmatch scripts/verify-phase.sh` | exit 1，規劃引用的腳本不存在。 |

另核對兩筆階段 commit，`git log --format='%h %B' 217f110..0bff942` 顯示 `51787fa test`、`0bff942 feat` 均附連續的 `Refs: stage1-mvp-plan-v1` 與 `Phase: stage1-mvp-p1`，符合草案 §5.1 的 trailer 格式。

### 既有執行紀錄

- `red-p1.md:9-24,26-30` 記錄測試指令 exit 1，三案失敗。
- `acceptance-run-p1.md:1-18,40-55` 記錄指定三案全過，底層測試指令 exit 0。
- `handoff-p1.md:22-25` 記錄 `go vet`、`go test -race` 通過，以及部分驗收 exit 3。

部分驗收 exit 3 符合 `bdd-acceptance` 的定義，不能當成 4.6／4.7 的完整驗收結果。

## 六、未驗證項目與原因

| 未驗證項目 | 原因 |
|---|---|
| `cd backend && go vet ./...` | Go 工具鏈可能寫入建置快取，受嚴格唯讀限制，未重新執行。 |
| `cd backend && go test -race -count=1 ./...` | 會產生建置輸出，且 `testutil/pgtest.go:47-75` 會建立、修改及刪除 PostgreSQL schema。 |
| `ac_trace.py --red`、`--run --cases ...` | 會建立執行目錄、JUnit 及資料來源紀錄。`scripts/run-acceptance-tests.sh:11,22-28` 也會建立暫存檔。 |
| 全量 19 案驗收 | P2–P5 尚未完成，且本輪禁止寫入。`handoff-p1.md:24-25` 已揭露。 |
| PostgreSQL 實際伺服器版本 | JSONL 宣告 PostgreSQL 16，現存 JUnit 未提供伺服器版本查詢結果。 |
| B1、B3、B4、B6 的動態重現 | 本輪以程式執行路徑及契約查證，未建立額外測試或修改資料庫。 |
| 最新遠端分支狀態 | 未執行會更新 Git 參照的 `git fetch`，僅核對本機既有追蹤參照。 |
| 使用者實際驗收 | 本輪為獨立程式與交付證據審查，未取得額外使用者驗收結果。 |

交接紀錄所述的 race／vet 結果未由本輪重跑。現存 JUnit 來自 `scripts/run-acceptance-tests.sh:26` 的一般 `go test -json -count=1`，無法獨立證明 race 檢查結果。

## 七、交接紀錄與試跑觀察

1. **交接欄位基本完整。** `handoff-p1.md:3-33` 包含狀態、版本、決策、驗證、未驗證、下一步與環境設定。紀錄分支 `8e0f2a6` 已提交紅燈、綠燈與交接紀錄，與交接撰寫當時的待提交狀態有時間差。

2. **階段整合驗證指令目前無法照規劃執行。** `docs/plan/stage1-mvp-plan.md:67` 引用 `scripts/verify-phase.sh`，但 `git ls-files --error-unmatch scripts/verify-phase.sh` exit 1。此問題已存在於基準，且腳本不屬 P1 允許修改範圍，應由整合者於 4.6 前處理，不要求 P1 越界新增。

3. **紅綠燈報告標示事後回放有工具依據。** `red-p1.md:19-24`、`acceptance-run-p1.md:21-26` 均標示事後回放。查閱 `ac_trace.py:2269`，工具會依執行腳本位於工作目錄外而設定該標記，不能僅憑此標記判定偽造紅燈。

4. **原始失敗訊息應保留。** `scripts/go-test-junit.py:73-76` 將實際測試輸出放在 XML failure 內文，摘要訊息僅為測試名稱加上 failed。本輪透過 `.scratch/ac-runs/6d636bab/go-junit.xml:3,6,9` 才確認三案實際失敗原因，建議後續紀錄保留可持久追溯的失敗摘要。

5. **修正後必須重新送審。** 依草案 §4.4 第 5 項，以修正後的最新版本重新核對受影響測試及證據。本輪尚有第一層硬阻塞，不適用 3C。

審查結論：需修正