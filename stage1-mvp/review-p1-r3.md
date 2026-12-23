# stage1-mvp-p1 第 3 輪獨立審查紀錄

基準 SHA：7afad9e5a289af805a3ff3c8355483f397a8285f
受審 SHA：8a4c67896defe8d612253a8aaa3be537da72d732

**本輪需修正。** 第二輪 B7–B9 與 S7–S9 的主要實作均已修正，但 B8 新增的必填欄位使 `S1MVP_S02_3` 終態復活測試提前取得 422，未實際驗證原本要求的終態保護。此項屬第一層硬阻塞。

本輪依 `git-branch-workflow` 草案 §4.4 與 `bdd-acceptance` §9 執行一般第 3 輪完整審查，非確認輪 3C。全程唯讀，未修改檔案，未執行 Git 寫入操作。

以下程式路徑省略 `backend/internal/` 前綴，紀錄檔路徑省略 `../ai-sdlc-team-platform-records/stage1-mvp/` 前綴。

## 一、問題清單

### B10 [阻塞] 終態復活驗收測試因缺少必填欄位提前通過

**判定依據為第一層硬阻塞，驗收測試未實際驗證指定行為。**

核准規格 `docs/acceptance/stage1-mvp.md:56` 要求嘗試復活終態節點時，回傳 HTTP 400 或 422 RFC 9457 錯誤，且不得新增事件。

逐段核對實際執行路徑如下。

1. `adapters/httpapi/p1_eventstore_test.go:573-663` 建立節點，依序完成 `Proposed → Active → Stale → Dropped`，並確認已有四筆事件。
2. `adapters/httpapi/p1_eventstore_test.go:665-680` 的復活請求只提供 `target_lifecycle_state=Active`、`actor_role=seller` 和 `confirmation_note`，缺少 `from_lifecycle_state`。
3. `adapters/httpapi/decision_handler.go:361-370,862-865` 將該請求判定為 `keep`，呼叫 `authorizeLowRiskTransition`。
4. `adapters/httpapi/decision_handler.go:946-948` 因來源狀態為空，直接回傳 `INVALID_TRANSITION_STATE`。
5. `adapters/httpapi/decision_handler.go:559-563` 在準備請求失敗時立即回傳，尚未進入第 572 行的 `ExecuteIdempotent`。
6. `adapters/httpapi/problem.go:106-115` 將這個規則錯誤轉為 HTTP 422。
7. `adapters/httpapi/p1_eventstore_test.go:681-692` 只檢查 422、Content-Type 與事件筆數不變，因此上述提前拒絕即可滿足全部斷言。

這條請求不會執行以下真正的終態保護路徑。

- `application/decision/service.go:413-420,440-456`，讀取實際節點、核對版本並執行狀態轉移。
- `domain/decision/aggregate.go:373-376`，對終態節點回傳 `TERMINAL_STATE_IMMUTABLE`。

另有直接佐證。新增的 `adapters/httpapi/decision_regression_test.go:1135-1159` 已明確驗證省略來源狀態會取得 422 與 `INVALID_TRANSITION_STATE`。這正是目前驗收測試會遇到的錯誤。

**對抗查證結果**

`domain/decision/aggregate_test.go:159-170` 確實另有終態不可復活的單元測試，並檢查 `TERMINAL_STATE_IMMUTABLE`。因此本項沒有判定領域實作本身允許復活。

但即使 HTTP 至應用層的終態保護接線失效，目前登記的 API 驗收案例仍可能通過。領域單元測試無法補足這項 API 驗收缺口。

**修正要求**

- 保留既有建立、狀態轉移、422、RFC 9457 與事件筆數斷言。
- 在復活請求提供能通過 HTTP 來源狀態及角色檢查的來源值，例如 `from_lifecycle_state=Stale`，並以資料庫實際為 `Dropped` 的節點及正確版本發送請求。
- 明確斷言回應 `code == "TERMINAL_STATE_IMMUTABLE"`，確認請求到達實際終態判斷。
- 保留缺少來源狀態的獨立回歸測試。
- 重新取得階段驗證與三案部分驗收證據。

依目前 `application/decision/service.go:416-419` 的設計，實際節點為終態時會交由聚合根拒絕，故上述測試方式可以區分缺少欄位與終態不可復活兩種失敗原因。

### S10 [建議] HTTP 層接受 `mark_likely_overturned`，領域層未支援對應轉移

- `adapters/httpapi/decision_handler.go:872-873,925-933` 明確接受 `mark_likely_overturned`，設定來源為 `Active`，目標為 `LikelyOverturned`，並配置允許角色。
- `application/decision/service.go:413-420` 將該目標直接傳給 `TransitionLowRisk`。
- `domain/decision/aggregate.go:381-392` 的目標狀態分支只有 `Stale`、`Active`、`Superseded`、`Dropped`，其餘一律回傳 `INVALID_STATE_TRANSITION`。

因此，即使請求內容、角色、來源狀態及版本均正確，該操作仍會遭拒絕。

`handoff-p1.md:17` 將此操作列入已完成的來源狀態與角色檢核，但目前沒有相應的成功轉移證據。

建議確認此操作是否屬預定公開能力，再統一 HTTP 與領域層支援範圍並補測。

P1 核准案例 `docs/acceptance/stage1-mvp.md:54-56` 未明列此操作，失敗時也會明確回傳錯誤，未同時符合第二層重大三條件。

### S11 [建議] 過期冪等鍵尚缺併發重用的專項測試

`adapters/postgres/eventstore_test.go:263-355` 已涵蓋過期紀錄不可讀取、取得交易鎖後重新使用，以及未過期紀錄不可覆寫。

但該測試為循序執行。

`adapters/httpapi/decision_regression_test.go:95-275` 另有同鍵同內容與異內容的併發測試，未預先建立過期紀錄。

第二輪 S7 建議的過期後併發重用情境仍未直接涵蓋。建議補測兩個併發請求重用同一過期鍵，確認只發生一次業務寫入，且同內容回放或異內容拒絕符合預期。

現有實作已具備交易鎖與過期清除機制，未取得實際併發錯誤證據，故列為建議。

## 二、第二輪 B7–B9、S7–S9 逐項複核

| 編號 | 複核結果 | 實際查證依據 |
|---|---|---|
| B7 | 原權限缺陷已修正 | `adapters/httpapi/decision_handler.go:113-135` 在冪等處理前檢查本人及擁有者的 auditor 角色、Agent 擁有者 ID 與業務角色。`domain/identity/types.go:173-184` 確認 `OwnerHasRole` 會查詢實際角色集合。`decision_regression_test.go:905-1048` 涵蓋 auditor、platform_admin、空角色 Agent，以及撤銷權限後重送。 |
| B8 | 原回放授權缺陷已修正，衍生 B10 | `decision_handler.go:793-847,883-966` 強制合法來源狀態，依來源與操作選取角色，省略角色時仍須符合允許集合。`application/decision/service.go:413-420` 核對非終態實際來源。`decision_regression_test.go:1051-1205` 涵蓋省略來源、未指定角色及撤銷 builder 後重送。 |
| B9 | 原指紋與業務解碼不一致問題已修正 | `decision_handler.go:677-769` 遞迴檢查重複鍵，再以強型別解碼結果重新編碼並計算指紋。`decision_regression_test.go:1207-1349` 涵蓋大小寫重複鍵、巢狀重複鍵、等價內容回放及異內容 422。 |
| S7 | 原過期主鍵衝突已修正 | `adapters/postgres/eventstore.go:528-535,546-552,590-620` 使用交易鎖、互補的到期條件及純 INSERT。`eventstore_test.go:263-355` 實際檢查過期重用與有效紀錄不得覆寫。併發補測見 S11。 |
| S8 | 原快照一致性問題已修正 | `eventstore.go:254-276` 一律開啟獨立的 `RepeatableRead + ReadOnly` 交易，並以同一交易讀取鏈頭與事件。`eventstore_test.go:183-261` 涵蓋外層預設交易、12 個寫入者及 8 個讀取者。 |
| S9 | 原 5xx 訊息遮蔽問題已修正 | `adapters/httpapi/problem.go:66-85,129-136` 依實際映射狀態遮蔽所有 5xx detail。`decision_regression_test.go:1351-1420` 包含 `CodeUnknown` 等錯誤類型與敏感訊息檢查。 |

上述六項新增回歸測試均可在 `.scratch/ac-runs/43703d98/go-junit.xml` 找到對應測試識別。此檔經本輪 XML 解析，未發現 failure、error 或 skipped。

## 三、紅燈後測試修改專項審查

**文字差異沒有刪除原有斷言，但第三案的實際驗證能力已削弱。**

### 3.1 紅燈版本至本輪差異

實測 `git diff --numstat 51787fa HEAD -- '*test.go'`，exit 0。

| 測試檔 | 新增 | 刪除 |
|---|---:|---:|
| `adapters/httpapi/decision_regression_test.go` | 1,420 | 0 |
| `adapters/httpapi/p1_eventstore_test.go` | 42 | 5 |
| `adapters/postgres/eventstore_test.go` | 355 | 0 |
| `domain/decision/aggregate_test.go` | 192 | 0 |

實測 `git diff 51787fa HEAD -- backend/internal/adapters/httpapi/p1_eventstore_test.go`，exit 0。

| 修改位置 | 實際變更 | 判定 |
|---|---|---|
| `p1_eventstore_test.go:4-20,50` | 增加錯誤型別及 ID 產生器依賴，注入實際產生器 | 未削弱 |
| `:214-221` | 增加事件信封與 payload 的事件 ID 一致性檢查 | 強化 |
| `:254-270` | 增加 PostgreSQL SQLSTATE `42501` 與 append-only 訊息檢查 | 強化 |
| `:455-469` | 異內容 422 後再次回放原內容，確認原紀錄未被覆寫 | 強化 |
| `:605-608` | 四行欄位空白對齊 | 純格式 |
| `:626,647` | 為兩個成功的前置轉移補上來源狀態 | 必要配合 |
| `:665-692` | 最後的復活請求沒有同步補齊來源狀態 | **實際驗證能力削弱，見 B10** |

刪除的五行可完整對應一行建構子替換及四行格式調整，未發現刪除原始斷言。

### 3.2 本輪修正差異

實測 `git diff --numstat 9ae793e HEAD -- '*test.go'`，exit 0。

```text
518  0  backend/internal/adapters/httpapi/decision_regression_test.go
2    0  backend/internal/adapters/httpapi/p1_eventstore_test.go
178  0  backend/internal/adapters/postgres/eventstore_test.go
```

實測 `git diff 9ae793e HEAD -- backend/internal/adapters/httpapi/p1_eventstore_test.go`，exit 0，確認該檔本輪只有兩行新增。

`handoff-p1.md:8` 所述新增兩個前置來源狀態，與實際差異一致。但「未削弱任何斷言」只符合文字差異，未涵蓋新增必填檢查造成的執行路徑改變。

另實測 `git diff --quiet 51787fa HEAD -- docs/acceptance/stage1-mvp.tests.md`，exit 0，紅燈後測試清單未修改。

## 四、P1 完成條件與 BDD 驗收核對

### 4.1 階段完成條件

依 `docs/plan/stage1-mvp-plan.md:93`。

| 完成條件 | 結果 | 證據 |
|---|---|---|
| 修改範圍符合 P1 | 符合 | `git diff --stat 7afad9e HEAD`，exit 0，12 個檔案均在允許範圍內 |
| 紅燈證據 | 符合 | `red-p1.md:3-24`、`.scratch/ac-runs/6d636bab/go-junit.xml:3,6,9` |
| `S1MVP_S02_1` | 既有執行通過，斷言有效 | `p1_eventstore_test.go:134-270` |
| `S1MVP_S02_2` | 既有執行通過，斷言有效 | `p1_eventstore_test.go:332-475` |
| `S1MVP_S02_3` | **既有執行通過，終態驗收不足** | `p1_eventstore_test.go:665-692`、`decision_handler.go:946-948`，見 B10 |
| `go test -race ./...` | 交接紀錄載明通過，本輪未獨立重跑 | `handoff-p1.md:24`、`scripts/verify-phase.sh:15-19` |

### 4.2 BDD 既有七項

| 核對項目 | 結果與證據 |
|---|---|
| 案例是否對應實際情境 | `docs/acceptance/stage1-mvp.md:43-56` 與 `p1_eventstore_test.go:45-54` 使用實際 HTTP Server、PostgreSQL、事件儲存與交易。第三案最後請求有 B10 問題。 |
| 關鍵斷言是否真的驗證預期結果 | 第一、二案符合。第三案的缺少標頭、萬用字元及非法類型檢查有效，終態復活部分不符合，見 `p1_eventstore_test.go:519-570,665-692`。 |
| 紅燈失敗原因 | `.scratch/ac-runs/6d636bab/go-junit.xml:3,6,9` 皆為 `500 not implemented`。`git show 51787fa:backend/internal/adapters/httpapi/decision_handler.go` 第 65–79 行確認當時路由指向未實作處理器。 |
| 規格與核准版本 | `acceptance-approval-v1.md:3-9`、`red-p1.md:13-16`、`acceptance-run-p1.md:15-18` 一致，逐版核對 exit 0。 |
| 資料來源宣告 | 兩次 `data-sources.jsonl:1-3` 均為 fake，與 `testutil/pgtest.go:45-78` 的獨立 PostgreSQL schema 及 HTTP 測試方式相符。 |
| 測試清單完整性 | `docs/acceptance/stage1-mvp.tests.md:5-7` 三個測試識別與兩次 JUnit、JSONL 一致。Python 比對 exit 0。 |
| 紅燈後測試修改 | 無原始斷言刪除，但第三案因實作前置條件改變失去終態辨識能力，見 B10。 |

紅燈證據仍有原有限制。第一、二案當時停在建立節點失敗，第三案停在缺少 If-Match 的請求，不能據此認定全部後續斷言曾各自失敗。證據為 `.scratch/ac-runs/6d636bab/go-junit.xml:3,6,9`。

### 4.3 BDD 新增六項

| 核對項目 | 結果與證據 |
|---|---|
| 全部核准版本逐版核對 | 紀錄目錄僅有 v1，`ac_trace.py --verify-chain .../acceptance-approval-v*.md` exit 0。 |
| 非情境區段是否改變判定 | `git diff --quiet 6195c43 HEAD -- docs/acceptance/stage1-mvp.md` exit 0，全文與核准規格一致。 |
| 4.6／4.7 最終驗證指令 | `docs/plan/stage1-mvp-plan.md:68-84` 含逐版核對與完整 `--run`，未使用 `--cases`、`--regression` 或改寫結束碼的包裝。 |
| 紅燈後及跨階段修改 | 紅燈至本輪差異已核對，發現 B10。尚未 squash，無跨階段 `Reviewed-SHA` 可核對。 |
| 修改仍標為既有的案例 | 不適用。`acceptance-approval-v1.md:8-18` 為新增 19、修改 0。 |
| 核准紀錄的追蹤、歷史與例外 | 紀錄分支為 `workflow-records`，追蹤及 HEAD 一致性檢查 exit 0。`git log --oneline -- acceptance-approval-v1.md` 僅有 `33e8a91`、`6793dae`。`acceptance-approval-v1.md:11-15` 無核准例外。 |

### 4.4 主要實作與既有修正複核

| 項目 | 複核結果與證據 |
|---|---|
| 交易一致性 | `application/decision/service.go:150-210` 將鎖定、查詢、業務操作與冪等紀錄儲存放在同一交易。`adapters/postgres/eventstore.go:528-535,590-620` 使用交易鎖及 INSERT。 |
| 樂觀鎖與事件序號 | `adapters/postgres/eventstore.go:68-104,128-157` 先鎖定鏈頭再檢查版本，版本不符時在更新鏈頭前回傳。`p1_eventstore_test.go:370-396` 檢查 409、目前版本、鏈頭及事件筆數。 |
| 事件 ID 與時間 | `application/decision/service.go:602-631` 沿用領域事件 ID 與正規化時間。`adapters/postgres/eventstore.go:99-120,316-332` 寫入及驗鏈均納入事件時間。 |
| 衝突錯誤映射 | `application/decision/service.go:642-650` 使用 `CodeConflict` 與版本資訊，`adapters/httpapi/problem.go:66-73,139-148` 讀取衝突明細。 |
| 分層依賴 | `rg 'internal/adapters' backend/internal/{domain,application}` exit 1，無符合項目。`docs/plan/stage1-mvp-plan.md:35-38` 已納入上一輪提到的 `domain` 與 `pkg/idgen` 依賴。 |
| 測試資料隔離 | `testutil/pgtest.go:45-78` 為測試建立獨立 schema、套用 migration 並於結束清理。`p1_eventstore_test.go:45-54` 使用實際儲存實作。 |

## 五、驗證結果

### 5.1 本輪實際執行的唯讀檢查

| 命令／檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD origin/feat/stage1-mvp origin/feat/stage1-mvp-p1-eventstore 'stage1-mvp-base-v1^{}'` | exit 0。HEAD 與階段追蹤分支為 `8a4c678`，整合追蹤分支為 `7afad9e`，起始 tag 為 `217f110`。 |
| `git status --porcelain --untracked-files=all` | exit 0，無異動輸出。 |
| `git diff --stat 7afad9e HEAD` | exit 0，12 個檔案，新增 6,425 行。 |
| `git diff --check 7afad9e HEAD` | exit 0。 |
| `git diff --quiet HEAD` | exit 0。 |
| `git merge-base --is-ancestor 7afad9e HEAD` | exit 0。 |
| `git merge-base --is-ancestor 51787fa HEAD` | exit 0，紅燈 commit 為受審版本祖先。 |
| `git merge-base --is-ancestor 6195c43 7afad9e` | exit 0，核准規格 commit 為基準祖先。 |
| `git diff --quiet 6195c43 HEAD -- docs/acceptance/stage1-mvp.md` | exit 0。 |
| 紀錄 worktree `git ls-files --error-unmatch -- acceptance-approval-v1.md` | exit 0。 |
| 紀錄 worktree `git diff --quiet HEAD -- acceptance-approval-v1.md` | exit 0。 |
| 紀錄 worktree `git diff --quiet HEAD -- handoff-p1.md red-p1.md acceptance-run-p1.md` | exit 0。 |
| `git hash-object docs/acceptance/stage1-mvp.md` | `460bb5bb1ae9951a887c8eacf29436fa33e394b2`，與核准及驗收紀錄一致。 |
| `git hash-object` 核對外部 `ac_trace.py` | `2387219ccdf6e7a71a1372792325d8b18cc9857d`，與兩份報告一致。 |
| `PYTHONDONTWRITEBYTECODE=1 python3 .../ac_trace.py --verify-chain .../acceptance-approval-v*.md` | exit 0，v1 通過。 |
| `/opt/homebrew/bin/gofmt -l backend` | exit 0，無輸出。 |
| `rg 'internal/adapters' backend/internal/{domain,application}` | exit 1，無符合項目。 |
| Python 解析紅燈及本輪 JUnit，並比對 JSONL、測試清單 | exit 0，三個登記測試於各次 JUnit 均恰好出現一次。 |

### 5.2 既有測試執行證據

本輪直接解析既有 XML，結果如下。

| 執行目錄 | 測試數 | failure | error | skipped |
|---|---:|---:|---:|---:|
| `.scratch/ac-runs/6d636bab/` | 3 | 3 | 0 | 0 |
| `.scratch/ac-runs/43703d98/` | 22 | 0 | 0 | 0 |

本輪綠燈 JUnit 包含 HTTP 14 個、PostgreSQL 5 個、Domain 3 個，與 `handoff-p1.md:7` 一致。

- `red-p1.md:9-24` 記錄紅燈底層測試指令 exit 1。
- `acceptance-run-p1.md:7-26,40-56` 記錄本輪三案通過、底層測試指令 exit 0，綁定正確的紅燈版本。
- `handoff-p1.md:24-25` 記錄階段驗證 exit 0、部分驗收 exit 3。

部分驗收 exit 3 符合 `bdd-acceptance` §7.2 的成功定義。既有 JUnit 的 22 個測試均通過，但 B10 顯示測試通過仍不足以確認全部驗收意圖。

### 5.3 Commit 與交接紀錄

實測 `git log --format='%h %B' 7afad9e..HEAD`，exit 0。

| Commit | 內容 |
|---|---|
| `51787fa` | P1 紅燈測試與測試清單 |
| `0bff942` | 第一輪實作 |
| `503a058` | 同步整合分支 |
| `c2ebca4` | 依第一輪審查修正 |
| `9ae793e` | 再次同步整合分支 |
| `8a4c678` | 依第二輪審查修正 |

本輪修正 commit 已標明 r2，包含意圖說明及連續的 `Refs: stage1-mvp-plan-v1`、`Phase: stage1-mvp-p1` trailer。

`git log -1 --oneline -- handoff-p1.md` 顯示紀錄 commit `fa8f3fc`。

`handoff-p1.md:3-35` 包含目前狀態、修正決策、驗證、未驗證、下一步與環境設定。其驗證數字與本輪取得的 XML 一致，但第 8 行的測試未削弱結論須依 B10 修正。

## 六、未驗證項目與原因

| 未驗證項目 | 原因 |
|---|---|
| `cd backend && go vet ./...` | Go 工具鏈可能寫入建置快取，受嚴格唯讀限制，本輪未重新執行。 |
| `cd backend && go test -race -count=1 ./...` | 會產生建置輸出，並透過 `testutil/pgtest.go:45-78` 建立及清除資料庫 schema。 |
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15-19` 包含上述 Go 指令。本輪只獨立執行唯讀格式檢查。 |
| `ac_trace.py --red`、`--run --cases ...` | 會建立執行目錄、JUnit 及資料來源紀錄。`scripts/run-acceptance-tests.sh:11,22-28` 亦會建立暫存檔。 |
| 全量 19 案完整驗收 | `handoff-p1.md:26-27` 已揭露 P2–P5 尚未實作，且本輪禁止寫入。 |
| B10 動態重現及測試變異驗證 | 需要發送寫入請求、建立資料庫測試資料或修改測試。本輪依實際分支順序、錯誤映射及既有回歸測試交叉確認。 |
| S10、S11 動態驗證 | 需要額外 HTTP 及 PostgreSQL 操作，本輪僅核對實作與既有測試。 |
| PostgreSQL 實際版本 | JSONL 宣告 PostgreSQL 16，既有 JUnit 未提供伺服器版本查詢結果。 |
| 最新遠端狀態 | 未執行會更新 Git 參照的 `git fetch`，只核對本機追蹤參照。 |
| 使用者實際驗收 | 本輪為獨立程式與交付證據審查，未取得額外使用者驗收結果。 |

`scripts/run-acceptance-tests.sh:26` 執行一般 `go test -json -count=1`。因此既有 JUnit 可以證明該次測試結果，無法獨立證明 race 與 vet 的執行結果。

## 七、試跑觀察

### 1. 第二輪的基準格式問題已排除

本輪 `/opt/homebrew/bin/gofmt -l backend` 實測 exit 0 且無輸出。

第二輪紀錄所列四個未格式化檔案已不再出現，且本輪相對整合基準的 12 個變更檔案均符合 `docs/plan/stage1-mvp-plan.md:93`。

### 2. 紅燈後測試審查必須同時追蹤實作前置條件

本輪 `git diff 9ae793e HEAD -- backend/internal/adapters/httpapi/p1_eventstore_test.go` 只有兩行新增，沒有刪除斷言。

但 `decision_handler.go:946-948` 新增的必填檢查改變了原始測試的失敗原因。若只核對測試檔的新增及刪除行數，將無法發現 B10。

### 3. 階段驗證與完整驗收仍須分開判讀

`docs/plan/stage1-mvp-plan.md:67-84` 將階段案例驗證列為輔助檢查，最終完整驗收另列不帶 `--cases` 的 `--run`。

`scripts/verify-phase.sh:7-21` 實際執行 gofmt、vet 與 race。`handoff-p1.md:24-25` 也分別列出階段驗證與部分驗收結果，兩者應繼續分別留存。

### 4. 本輪不符合確認輪 3C 的前提

依 `git-branch-workflow-draft.md:148-157` 的雙層阻塞與確認輪規則，B10 屬第一層驗收缺陷，尚未滿足「已無第一層硬阻塞」的前提。

修正後應依草案 §4.4 第 5 項，以新的受審版本重新核對測試執行路徑、階段驗證、部分驗收報告及交接紀錄。

審查結論：需修正