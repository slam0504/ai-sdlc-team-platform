# stage1-mvp-p1 第 4 輪獨立審查紀錄

基準 SHA：7afad9e5a289af805a3ff3c8355483f397a8285f
受審 SHA：cddc7f317c6615b6c3a935757480ac621b244da7

**本輪通過。** 第 3 輪 B10 已修正，S10、S11 的實作及回歸測試亦已補齊。完整審查範圍內未發現符合草案第 4.4 節阻塞條件的問題，另有三項改善建議。

本輪依 `git-branch-workflow` 草案 §4.4、`bdd-acceptance` §9 執行一般第 4 輪完整審查，未採用確認輪 3C。全程唯讀，未修改檔案，未執行 Git 寫入操作。

以下程式路徑省略 `backend/internal/` 前綴，紀錄檔路徑省略 `../ai-sdlc-team-platform-records/stage1-mvp/` 前綴。

## 一、問題清單

### S12 [建議] PATCH 無法透過空陣列清除既有 `why_refs`

**查證依據**

- `adapters/httpapi/decision_handler.go:263-266` 在請求提供 `why_refs` 時呼叫 `toDomainWhyRefs`。
- `adapters/httpapi/decision_handler.go:983-986` 將長度為零的陣列轉成 `nil`。
- `application/decision/service.go:355-372` 將轉換結果傳入聚合根。
- `domain/decision/aggregate.go:257-270` 以 `nil` 判定欄位未提供，僅在非 `nil` 時更新既有資料。

因此，傳入 `{"why_refs":[]}` 會被視為未提供修改欄位。若同時修改標題，請求可以成功，但既有 `why_refs` 仍會保留。

相鄰的 `rules`、`corner_cases` 則直接傳遞陣列，保留空陣列與未提供欄位的差異，見 `decision_handler.go:277-279`、`aggregate.go:272-277`。

**建議**保留明確提供的空陣列，補測單獨清除及與其他欄位一起修改的行為。

P1 核准規格 `docs/acceptance/stage1-mvp.md:54-56` 未明定清除引用資料的語意，目前亦無證據證明此操作屬高頻核心路徑，因此列為建議。

### S13 [建議] 未指定 BU 時，稽核事件查詢先套用筆數限制再過濾權限

**查證依據**

- `adapters/httpapi/decision_handler.go:474-496` 允許省略 `bu_id`，直接將 `limit` 傳給應用層。
- `adapters/postgres/eventstore.go:191-209` 在沒有指定 BU 時，依全部事件的 `event_seq` 排序並套用 SQL `LIMIT`。
- `adapters/httpapi/decision_handler.go:502-508` 取得查詢結果後，才排除無權存取的 BU。

例如前十筆事件均屬其他 BU，第十一筆才屬目前使用者可存取的 BU，此時 `limit=10` 會取得空清單。

**對抗查證結果**：第 504–506 行確實會排除未授權事件，未發現事件內容直接越權回傳的證據。問題在於結果筆數及完整性。

建議先依可存取的 BU 範圍篩選，再套用筆數限制，並補跨 BU 測試。核准案例未定義此查詢的分頁語意，故列為建議。

### S14 [建議] S11 同內容併發測試可加強回應內容斷言

`adapters/httpapi/decision_regression_test.go:1627-1632` 忽略兩次 `json.Unmarshal` 的錯誤，並直接比較 `map[string]any` 中的 `node_id`。

若兩份回應都缺少 `node_id`，兩側取值皆為 `nil`，現有比較條件可能無法識別。

但以下檢查仍然有效：

- `decision_regression_test.go:1622-1626` 確認兩份回應均為 HTTP 201。
- `decision_regression_test.go:1634-1643` 實際查詢資料庫，確認只有一筆節點及一筆事件。
- `decision_regression_test.go:1735-1749` 異內容情境另有成功請求的完整回應重送比對。

因此 S11 的主要併發驗證成立，尚無證據顯示目前實作回傳錯誤資料。

建議補上 JSON 解碼錯誤檢查、非空字串型別斷言，以及兩份回應的完整內容比對。

## 二、第 3 輪問題逐項複核

### B10：已修正

核准規格 `docs/acceptance/stage1-mvp.md:56` 要求嘗試復活終態節點時，回傳 RFC 9457 錯誤且不新增事件。

本輪重新追查完整請求路徑。

| 查證項目 | 實際證據 |
|---|---|
| 建立真實終態節點 | `adapters/httpapi/p1_eventstore_test.go:573-655` 依序建立節點並完成 `Proposed → Active → Stale → Dropped` |
| 確認復活前事件數 | `p1_eventstore_test.go:657-663` 查詢 PostgreSQL，要求已有四筆事件 |
| 提供有效版本及來源狀態 | `p1_eventstore_test.go:665-681` 使用 `If-Match: "4"`、新冪等鍵、`from_lifecycle_state=Stale`、目標 `Active`、角色 `seller` |
| 通過 HTTP 來源及角色檢查 | `decision_handler.go:946-966` 允許 `Stale` 來源的 `seller` 執行 `keep` |
| 讀取實際節點並核對版本 | `application/decision/service.go:440-456` 從資料庫取得節點並比對版本 |
| 實際終態交由領域層判定 | `application/decision/service.go:413-420` 對終態節點略過非終態來源不符檢查，呼叫 `TransitionLowRisk` |
| 領域層拒絕復活 | `domain/decision/aggregate.go:373-376` 回傳 `TERMINAL_STATE_IMMUTABLE` |
| RFC 9457 錯誤轉換 | `adapters/httpapi/problem.go:106-115` 回傳 HTTP 422 並保留規則錯誤碼 |
| 驗證指定錯誤碼 | `p1_eventstore_test.go:682-693` 檢查 HTTP 422、Content-Type、JSON 解碼及 `TERMINAL_STATE_IMMUTABLE` |
| 確認沒有新增事件 | `p1_eventstore_test.go:695-701` 再次查詢事件筆數，要求與復活前相同 |

**對抗查證結果**

第 3 輪所指出的提前拒絕路徑仍存在，而且另有獨立測試保護。

- `decision_handler.go:946-948` 缺少來源狀態時回傳 `INVALID_TRANSITION_STATE`。
- `decision_regression_test.go:1135-1159` 明確驗證該錯誤碼。
- `p1_eventstore_test.go:690-693` 現在要求不同的 `TERMINAL_STATE_IMMUTABLE`。

若移除本輪補上的來源狀態，既有的 HTTP 422 仍可能成立，但新增的錯誤碼斷言會失敗。因此原本的假通過路徑已排除。

另以 `git diff 8a4c678 HEAD -- backend/internal/adapters/httpapi/p1_eventstore_test.go` 核對，本輪只有新增來源欄位、解碼檢查及指定錯誤碼斷言，未刪除原有驗證。

B10 修正要求均已達成。

### S10：已修正

| 查證項目 | 實際證據 |
|---|---|
| HTTP 操作及授權 | `adapters/httpapi/decision_handler.go:925-933` 指定 `Active → LikelyOverturned`，允許 seller、operations 及符合條件的 Agent |
| 領域轉移分支 | `domain/decision/aggregate.go:381-388` 新增 `StateLikelyOverturned` 分支 |
| 來源、角色及理由限制 | `aggregate.go:397-409` 檢查 Active、允許角色及非空說明 |
| 狀態、版本及事件 | `aggregate.go:410-421` 更新狀態、遞增版本並記錄事件 |
| 新事件定義 | `domain/decision/events.go:71-78` 定義 `DecisionNodeMarkedLikelyOverturned` |
| 恢復 Active | `aggregate.go:423-458` 限制低風險節點及合規角色 |
| 領域回歸測試 | `domain/decision/aggregate_test.go:194-241` 涵蓋來源錯誤、角色錯誤、空說明、成功轉移、事件及恢復 |
| HTTP 整合測試 | `adapters/httpapi/decision_regression_test.go:1422-1551` 驗證實際 HTTP 狀態轉移、版本、資料庫事件及恢復 |

既有 JUnit 實際包含 `TestDecisionHTTP_MarkLikelyOverturnedAndRecover` 與 `TestDecisionNode_MarkLikelyOverturned`，所屬測試套件均為零失敗。

第 3 輪指出的 HTTP 與領域層支援範圍不一致已排除。

### S11：已修正

重新核對測試預先建立的過期資料是否與正式請求使用相同作用範圍。

- `decision_regression_test.go:1553-1571` 直接寫入已過期五分鐘的紀錄，包含使用者、`bu-alpha`、`create_decision_node`、冪等鍵。
- `decision_handler.go:145,565-570,609-614` 正式建立節點路徑使用相同操作名稱及作用範圍。
- `application/decision/service.go:159-209` 在同一交易內取得鎖、讀取紀錄、執行業務寫入並儲存結果。
- `adapters/postgres/eventstore.go:529-537` 使用 PostgreSQL 交易層級 advisory lock。
- `eventstore.go:548-551,590-607` 讀取時排除過期紀錄，儲存前清除同作用範圍的過期紀錄，再執行新增。

測試涵蓋兩種情境：

| 情境 | 實際斷言 |
|---|---|
| 過期鍵、同內容併發 | `decision_regression_test.go:1573-1644` 同步啟動兩個 goroutine，要求兩次 201、相同新節點 ID、資料庫僅一筆節點及一筆事件 |
| 過期鍵、異內容併發 | `decision_regression_test.go:1646-1750` 要求一次 201、一次 422、RFC 9457 Content-Type、僅一筆節點及事件，且成功內容仍能回放 |

既有 JUnit 包含 `TestDecisionIdempotency_ConcurrentReuseOfExpiredKey`，所屬 HTTP 套件零失敗、零跳過。

S11 原要求的併發情境已涵蓋。回應斷言的額外改善另列 S14。

## 三、完整變更範圍與完成條件

### 3.1 Git 範圍及階段邊界

| 實測命令 | 結果 |
|---|---|
| `git rev-parse HEAD` | 與指定受審版本一致，exit 0 |
| `git rev-parse origin/feat/stage1-mvp` | 與指定基準版本一致，exit 0 |
| `git rev-parse origin/feat/stage1-mvp-p1-eventstore` | 與受審版本一致，exit 0 |
| `git merge-base --is-ancestor 7afad9e HEAD` | exit 0 |
| `git rev-parse stage1-mvp-base-v1^{}` | `217f1102fbb4d2e91b9d13e967b85ecb7896c852`，exit 0 |
| `git diff --check 7afad9e cddc7f3` | 無輸出，exit 0 |
| `git diff --quiet HEAD` | exit 0 |
| `git status --porcelain` | 無輸出，exit 0 |

`git diff --stat 7afad9e cddc7f3` 共 12 個檔案、6,850 行新增。

`git diff --name-status 7afad9e HEAD` 顯示 11 個新增 Go 檔案，以及一個修改的驗收測試清單。逐一對照 `docs/plan/stage1-mvp-plan.md:93`，均在 P1 允許範圍內。

`git log --no-merges --format='%h %s%n%(trailers)' 7afad9e..HEAD` 顯示五筆一般 commit 均具有：

- `Refs: stage1-mvp-plan-v1`
- `Phase: stage1-mvp-p1`

本輪修正 commit 的 subject 亦明確標示 `r3`，符合草案 §4.4、§5.1 的輪次及 trailer 要求。

### 3.2 P1 三個核准案例

| 案例 | 審查結果 | 主要證據 |
|---|---|---|
| `S1MVP_S02_1` | 通過 | `p1_eventstore_test.go:134-269` 驗證建立、更新、14 欄事件信封、事件 ID、前後雜湊、鏈頭、驗鏈及 SQL UPDATE／DELETE 的 42501 拒絕 |
| `S1MVP_S02_2` | 通過 | `p1_eventstore_test.go:320-475` 驗證併發衝突、409、current_version、事件序號、同內容回放、異內容 422 及原紀錄未遭覆寫 |
| `S1MVP_S02_3` | 通過 | `p1_eventstore_test.go:479-701` 驗證缺少 If-Match、萬用字元、非法節點型別、終態復活及事件筆數 |

核准條件見 `docs/acceptance/stage1-mvp.md:54-56`。

實作方面，`adapters/postgres/eventstore.go:68-100` 在鎖定鏈頭後檢查聚合版本，衝突時先回傳錯誤，成功後才計算下一個序號。`eventstore.go:254-364` 使用一致快照驗證事件鏈。

上述實作與三案驗收意圖一致。

## 四、BDD 驗收證據複核

依 `bdd-acceptance` §9 的既有七項及新增六項逐項核對。

### 4.1 既有七項

| 項目 | 複核結果 |
|---|---|
| 案例對應實際情境 | `docs/acceptance/stage1-mvp.md:54-56` 與三個 HTTP／PostgreSQL 測試一致 |
| 關鍵斷言有效性 | `p1_eventstore_test.go:193-269,370-475,519-701` 實際檢查事件、資料庫、錯誤與回應內容。B10 已補強 |
| 紅燈原因 | 歷史 JUnit 三案均收到 HTTP 500 `not implemented`，與紅燈 commit 的 `decision_handler.go:79`、`problem.go:30` 一致 |
| 核准規格一致 | `acceptance-approval-v1.md:3-9`、`acceptance-run-p1.md:15-18` 及本輪 `git hash-object` 結果一致 |
| 資料來源宣告 | `.scratch/ac-runs/32718f7e/data-sources.jsonl:1-3` 與 `p1_eventstore_test.go:43-56`、`testutil/pgtest.go:22-47` 一致 |
| 測試清單完整性 | `docs/acceptance/stage1-mvp.tests.md:5-7` 三列皆對應實際測試函式及 JUnit 名稱 |
| 紅燈後測試修改 | `git diff --stat 51787fa HEAD -- backend/internal/adapters/httpapi/p1_eventstore_test.go` 顯示新增 51 行、刪除 5 行。逐段比對未發現削弱斷言 |

紅燈測試的原始輸出位於 `.scratch/ac-runs/6d636bab/go-junit.xml`。本輪以 Python XML parser 實際讀取，結果為：

- `S1MVP_S02_1` 建立節點取得 500，預期 201。
- `S1MVP_S02_2` 建立節點取得 500，預期 201。
- `S1MVP_S02_3` 缺少 If-Match 取得 500，預期 400。

三案失敗均可追溯至當時尚未實作的 HTTP handler，未見資料庫連線、測試探索或編譯錯誤造成的假紅燈。

### 4.2 新增六項

| 項目 | 複核結果 |
|---|---|
| 全部核准版本逐版核對 | 紀錄目錄只有 v1，`python3 -B ac_trace.py --verify-chain …/acceptance-approval-v1.md` exit 0 |
| 非情境區段 | `acceptance-approval-v1.md:8-18` 核准全部 19 個新增案例與四個區段。本階段未修改規格檔 |
| 4.6／4.7 正式驗證指令 | `docs/plan/stage1-mvp-plan.md:68-85` 包含逐版核對及完整 `--run`，未使用 `--cases`、`--regression` 或改寫結束碼 |
| 跨階段修改測試 | 本輪為 P1，尚無前階段 squash 追溯需求。已比對紅燈 commit 至目前版本的測試差異 |
| 修改既有案例 | `acceptance-approval-v1.md:9,18` 全部為新增案例，無修改既有案例 |
| 核准紀錄追蹤與歷史 | `git ls-files --error-unmatch`、`git diff --quiet HEAD` 均 exit 0。核准紀錄最後一次修改 `33e8a91` 早於第一輪審查紀錄 `d562ad0` |

`acceptance-approval-v1.md:11-15` 未登記人工或延後驗證例外，`acceptance-run-p1.md:32-34` 亦記錄無例外。

本輪實測規格雜湊為 `460bb5bb1ae9951a887c8eacf29436fa33e394b2`，與核准及驗收紀錄相符。

## 五、驗證結果

### 5.1 本輪獨立執行

| 檢查 | 實測結果 |
|---|---|
| Git 版本、祖先、工作目錄及變更範圍 | 通過，詳見 §3.1 |
| `gofmt -l backend` | exit 0，無輸出 |
| `bash -n scripts/verify-phase.sh` | exit 0 |
| `bash -n scripts/run-acceptance-tests.sh` | exit 0 |
| `ac_trace.py --verify-chain` | exit 0，v1 通過 |
| 核准紀錄追蹤及工作目錄一致性 | exit 0 |
| 交接、紅燈及部分驗收紀錄與紀錄分支 HEAD 比對 | `git diff --quiet HEAD -- handoff-p1.md acceptance-run-p1.md red-p1.md`，exit 0 |
| 歷史紅燈 JUnit XML 解析 | 3 項測試、3 項失敗、0 跳過，符合紅燈目的 |
| 最新 JUnit XML 解析 | 25 項測試、0 失敗、0 跳過 |
| `ac_trace.py --coverage-only` | exit 1，全量 19 案中其餘 16 案尚未登記，P1 三案沒有列入缺失 |

`--coverage-only` 的結果須依階段範圍解讀。實測列出的缺項全部屬於 `S01`、`S03` 至 `S07`，分別由 `docs/plan/stage1-mvp-plan.md:94-97` 指派給 P2–P5。

此項是全量原始碼對照檢查，未執行測試。P1 的完成條件由規劃書第 93 行明定為 S02 三案，因此未將後續階段尚未交付的案例列為本輪阻塞。

另曾嘗試將 `--coverage-only` 搭配 `--cases`，工具回傳 exit 2，明確表示 `--cases` 只能搭配 `--run`。已改用合法的全量唯讀對照指令。

### 5.2 既有執行證據

`handoff-p1.md:25-26` 記錄階段執行者已在本輪受審版本完成以下驗證：

| 驗證項目 | 紀錄結果 |
|---|---|
| `bash scripts/verify-phase.sh` | exit 0 |
| `go vet ./...` | 通過 |
| `go test -race -count=1 ./...` | 通過 |
| `ac_trace.py --run --cases S1MVP_S02_1 S1MVP_S02_2 S1MVP_S02_3` | exit 3，指定三案全部通過 |
| 部分驗收內部測試指令 | exit 0 |

`acceptance-run-p1.md:7-26` 記錄受測版本、三案通過、零例外及執行目錄，與本輪受審版本一致。

本輪另直接解析該目錄的 `.scratch/ac-runs/32718f7e/go-junit.xml`，取得以下結果：

| 套件 | 測試數 | 失敗 | 跳過 |
|---|---:|---:|---:|
| `adapters/httpapi` | 16 | 0 | 0 |
| `adapters/postgres` | 5 | 0 | 0 |
| `domain/decision` | 4 | 0 | 0 |
| **合計** | **25** | **0** | **0** |

部分驗收 exit 3 符合 `bdd-acceptance` 對指定案例全部通過的定義。`acceptance-run-p1.md:1-3` 已明確標示其適用範圍。

## 六、交接紀錄審查

`handoff-p1.md` 已包含草案第 6 節要求的內容。

| 欄位 | 證據 |
|---|---|
| 目前狀態及分支版本 | `handoff-p1.md:11-13` |
| 已做決定 | `handoff-p1.md:15-21` |
| B10、S10、S11 修正內容 | `handoff-p1.md:17,19-20` |
| 已驗證項目及結果 | `handoff-p1.md:23-26` |
| 未驗證項目及原因 | `handoff-p1.md:27-28` |
| 下一步 | `handoff-p1.md:30-32` |
| 環境設定 | `handoff-p1.md:34-36` |

紀錄分支最新 commit 為 `7613ada`，內容為第 4 輪交接及部分驗收紀錄更新。相關檔案與紀錄分支 HEAD 比對 exit 0。

交接記載的修正內容與受審程式碼相符，未發現以舊版驗收結果代替目前版本的情形。

## 七、未驗證項目與原因

以下項目未由本輪審查者重新執行。

| 項目 | 原因及現有證據 |
|---|---|
| `bash scripts/verify-phase.sh` | 包含 Go 工具鏈建置快取及資料庫整合測試，與嚴格唯讀要求衝突。已有 `handoff-p1.md:25` 的執行紀錄 |
| `go vet ./...` | 可能建立 Go 建置快取。本輪僅核對既有結果 |
| `go test -race -count=1 ./...` | 涉及建置產物與資料庫 schema 建立及清理，見 `testutil/pgtest.go:22-47`。本輪未獨立重跑 race detector |
| `ac_trace.py --run --cases …` | 會建立執行目錄、JUnit 及資料來源紀錄。`scripts/run-acceptance-tests.sh:9-28` 亦會建立暫存檔，故僅核對現存報告及 XML |
| 全量 19 案驗收 | P2–P5 尚未交付，見 `handoff-p1.md:27-28`、`docs/plan/stage1-mvp-plan.md:94-97` |
| PostgreSQL 實際伺服器版本 | 已核對測試連線及獨立 schema 程式碼，未另外連線執行版本查詢 |
| 遠端即時分支狀態 | 未執行會更新 Git 引用的 `git fetch`。本輪已核對本機遠端追蹤引用與指定版本一致 |

上述限制不影響本輪對既有驗收產物及程式執行路徑的查證，但本輪未取得獨立重跑 race detector 的結果。

## 八、試跑觀察

1. **錯誤碼斷言有效區分不同失敗原因。** `p1_eventstore_test.go:682-693` 與 `decision_regression_test.go:1135-1159` 分別保護終態不可復活及缺少來源狀態兩條路徑，已排除第 3 輪的假通過問題。

2. **部分驗收與全量對照的結束碼需要分開解讀。** `acceptance-run-p1.md:1-14` 的部分驗收通過，與本輪全量 `--coverage-only` exit 1 可以同時成立。規劃書第 93–97 行已明確分配各階段案例。

3. **嚴格唯讀審查可以利用原始 JUnit 加強證據。** 本輪透過歷史及最新 XML 核對失敗原因、實際測試名稱、測試數與跳過數。race detector 的獨立執行輸出仍只有交接摘要，後續若保留完整階段驗證日誌，可提高唯讀審查的可追溯性。

## 九、最終判定

依 `git-branch-workflow-draft.md:148-161` 的雙層阻塞規則：

- 第 3 輪 B10 已排除，S10、S11 已完成主要修正及測試。
- P1 指定三案具有一致的核准、紅燈、部分驗收及 JUnit 證據。
- 本輪未發現越界修改、削弱既有斷言、未實作 stub 或已證實的安全、權限及資料損毀缺陷。
- S12–S14 未同時符合第二層重大三條件，保留為改善建議。

本輪通過範圍為指定的 P1 受審版本。整合者可依草案 §4.5 使用本輪受審版本作為 `Reviewed-SHA`，後續仍須依規劃執行整合驗證。

審查結論：通過