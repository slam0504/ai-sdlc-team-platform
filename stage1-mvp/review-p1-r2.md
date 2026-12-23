# stage1-mvp-p1 第 2 輪獨立審查紀錄

基準 SHA：fa63fa0226d7a0527a6c6ef65253a6e434e68073
受審 SHA：c2ebca4001437c86b3b1a14593add6700319a1a3

**本輪需修正。** 第一輪的交易一致性、事件 ID、時間雜湊與檔案範圍問題已有實質修正，紅燈後的測試也未削弱斷言。但角色授權仍有缺口，另發現冪等請求內容判定與過期紀錄處理問題。

本輪依 `git-branch-workflow` 草案 §4.4 及 `bdd-acceptance` §9 執行完整審查，適用一般第 2 輪規則。全程唯讀，未修改檔案，未執行 Git 寫入操作。

以下程式路徑省略 `backend/internal/` 前綴，紀錄檔路徑省略 `../ai-sdlc-team-platform-records/stage1-mvp/` 前綴。

## 一、問題清單

### B7 [阻塞] Agent 未繼承擁有者的 auditor 唯讀限制

**判定依據為第一層權限缺陷。B6 尚未完全修正。**

實際核對權限契約及呼叫順序如下。

- `policy/gate-signoff-matrix.yaml:9-16` 明訂預設拒絕、Agent 繼承擁有者權限上限、auditor 唯讀，以及冪等回放時重新驗證授權。
- `domain/identity/types.go:173-184` 的 `HasRole()` 在 Agent 身分下一律只認 `RoleAgent`，另提供 `OwnerHasRole()` 查詢擁有者角色。
- `adapters/httpapi/decision_handler.go:112-120` 只檢查 `p.HasRole(identity.RoleAuditor)`。
- `adapters/httpapi/decision_handler.go:674-693` 對 Agent 略過空角色檢查，並建立 Agent actor。
- `adapters/httpapi/decision_handler.go:123-180,225-275,379-424` 的建立、修訂與建立關聯操作沒有補查擁有者是否為唯讀角色。

因此，持有 BU 存取權且擁有者為 auditor 的 Agent，仍能通過目前的寫入授權檢查。擁有者在先前操作後改為 auditor，也可能取得既有成功回應。

`adapters/httpapi/decision_regression_test.go:539-577,590-631` 分別驗證 builder 擁有的 Agent 與人類 auditor，沒有涵蓋 auditor 擁有的 Agent。

**修正要求**

在進入冪等查詢前落實擁有者權限上限，至少補測 auditor 擁有的 Agent 首次寫入，以及擁有者角色改為 auditor 後的同鍵重送。兩者均應拒絕，且不得新增事件或投影。

本項已由程式路徑確認，尚未動態重現。

### B8 [阻塞] `keep` 回放仍可能略過實際來源狀態要求的角色限制

**判定依據為第一層權限缺陷。B6 尚未完全修正。**

- `domain/decision/aggregate.go:395-410` 規定 `Stale → Active` 只允許 builder、seller，`LikelyOverturned → Active` 只允許 seller、bu_owner。
- `adapters/httpapi/decision_handler.go:708-749` 依請求提供的 `from_lifecycle_state` 判斷角色，未提供時放行 builder、seller、bu_owner 三種角色。
- `adapters/httpapi/decision_handler.go:887-896` 的來源狀態與 actor 角色均可省略。
- `application/decision/service.go:164-179` 命中冪等紀錄後直接回傳，略過後續聚合根檢查。

可由現有程式推得以下情境。

1. 使用者以 builder 身分對 Stale 節點成功執行 `keep`，請求省略 `from_lifecycle_state` 和 `actor_role`。
2. 使用者後續失去 builder 資格，只剩 bu_owner。
3. 使用相同鍵及原始內容重送。
4. HTTP 層的預設分支仍允許 bu_owner，命中快取後回放成功結果。

既有 `adapters/httpapi/decision_regression_test.go:781-825` 測試明確指定來源狀態及 `actor_role=builder`，因此能驗證指定角色遭撤銷，無法排除此情境。

**修正要求**

回放授權應能依原操作實際需要的權限判定，避免由呼叫端省略欄位放寬限制。補測省略來源狀態及角色、原角色遭撤銷後的重送情境。

### B9 [阻塞] 冪等指紋與實際業務解碼可能判定出不同的請求內容

**判定依據為第一層規格未達。**

`docs/acceptance/stage1-mvp.md:55` 要求同鍵異荷載回傳 HTTP 422。

目前存在兩套不同的 JSON 解碼方式。

- `adapters/httpapi/decision_handler.go:238-266,658-671,867-877` 將修訂請求解碼到強型別結構。
- `adapters/httpapi/decision_handler.go:633-655` 將請求解碼到 `any`，重新編碼後計算指紋。
- 本機 Go 標準函式庫 `/opt/homebrew/opt/go/libexec/src/encoding/json/decode.go:45-52,700-702` 顯示結構欄位名稱可忽略大小寫，並依輸入順序處理。
- 同目錄 `encode.go:185,793` 顯示 map 編碼會排序鍵名。

例如以下兩份 PATCH 內容。

```json
{"title":"A","Title":"B"}
```

```json
{"Title":"B","title":"A"}
```

強型別解碼得到的最終標題分別為 `B` 與 `A`，但 map 重新編碼後的內容相同。`application/decision/service.go:168-179` 因此可能將實際業務內容不同的請求判為同一請求，回放先前結果。

S5 新增的尾端 JSON 檢查無法排除此情境，因為兩份輸入各自只有一個 JSON 物件。

**修正要求**

統一業務解碼與指紋判定的內容語意，或明確拒絕能造成欄位解讀歧義的輸入。補測同鍵重送時的大小寫重複欄位及順序變化。

上述判定來自本機標準函式庫與受審程式碼，未執行動態 HTTP 測試。

### S7 [建議] 冪等紀錄過期後，重新使用原鍵會遇到主鍵衝突

- `adapters/httpapi/decision_handler.go:553-559` 設定 24 小時有效期限。
- `adapters/postgres/eventstore.go:561-572` 將過期紀錄視為不存在。
- `adapters/postgres/eventstore.go:605-624` 改為純 `INSERT`。
- `backend/migrations/001_stage1_mvp.up.sql:125-137` 的主鍵沒有包含到期時間，過期資料仍占用原鍵。

本輪 `rg -n 'idempotency_records|expires_at|principal_user_id' backend` 未找到清除過期冪等紀錄的實作。

因此，原紀錄過期但尚未清除時，業務操作完成後的 `Save` 會發生主鍵衝突，整筆交易回滾並回傳錯誤。

建議在取得相同範圍的交易鎖後處理過期紀錄，保留有效紀錄不可覆寫的保證，並補上過期重用及併發重用測試。

核准規格 `docs/acceptance/stage1-mvp.md:55` 未明訂過期後的處理語意，且此情況會明確報錯並回滾，未同時符合第二層重大三條件。

### S8 [建議] 驗鏈沿用既有交易時，仍未保證一致快照

`adapters/postgres/eventstore.go:254-292` 在沒有既有交易時，已使用 `RepeatableRead + ReadOnly`。但 `:260-268` 若偵測到既有交易，直接分兩次讀取鏈頭和事件，沒有確認外層交易隔離等級。

`adapters/postgres/eventstore_test.go:104-177` 使用 `context.Background()`，只涵蓋自行建立交易的分支。

目前 HTTP 路徑 `adapters/httpapi/decision_handler.go:496-505` 沒有額外建立交易，第一輪指出的主要情境已有修正。建議補足外層交易的隔離等級契約或測試。

### S9 [建議] HTTP 500 固定訊息尚未涵蓋所有 errorsx 錯誤

- `adapters/httpapi/problem.go:66-85` 只在 `CodeInternal` 時替換錯誤訊息。
- `go-ddd-core@v0.15.0/pkg/errorsx/httpx/mapping.go:20,28,39` 顯示 `CodeUnknown` 及未映射的代碼也可能產生 HTTP 500。
- `adapters/httpapi/decision_regression_test.go:276-324` 驗證一般 `errors.New` 的錯誤遮蔽，沒有驗證 `errorsx.CodeUnknown`。

建議依實際 HTTP 狀態判斷是否遮蔽錯誤訊息，並增加對應測試。目前未取得此分支實際洩漏敏感資料的執行證據。

## 二、第一輪 B1–B6、S1–S6 逐項複核

| 編號 | 複核結果 | 查證依據 |
|---|---|---|
| B1 冪等交易一致性 | 原問題已修正 | `application/decision/service.go:150-209` 同一交易執行鎖定、查詢、業務操作及儲存。`adapters/postgres/eventstore.go:544-548,585-624` 使用交易鎖及純 INSERT。`decision_regression_test.go:94-168,170-274,276-343` 驗證同鍵併發與回滾。另見 S7。 |
| B2 Application 依賴方向 | 原問題已修正 | `application/decision/service.go:3-18,126-146` 已注入 ID 產生器。`rg -n 'internal/adapters' backend/internal/application backend/internal/domain` exit 1，無符合項目。 |
| B3 事件 ID 一致性 | 已修正 | `application/decision/service.go:512-535,598-615` 共用事件 ID，`adapters/postgres/eventstore.go:99-104` 沿用輸入值。`decision_regression_test.go:345-428` 比對兩個節點及一條關聯的事件。 |
| B4 事件時間納入雜湊 | 已修正 | `adapters/postgres/eventstore.go:99-119,331-340,488-518` 寫入及驗鏈皆納入正規化時間。`eventstore_test.go:17-41,88-101` 驗證時間精度及時間異動後的驗鏈結果。 |
| B5 修改範圍 | 已修正 | 最新 `docs/plan/stage1-mvp-plan.md:93` 已明列 `p1_eventstore_test.go`。`git diff --stat fa63fa0 HEAD` 的 12 個檔案均符合 P1 範圍。 |
| B6 授權先於快取 | **部分修正** | `decision_handler.go:277-310,539-555,590-595` 已調整授權順序及隔離人類與 Agent。仍有 B7、B8。 |
| S1 一致快照 | 主要路徑已修正 | `adapters/postgres/eventstore.go:269-292` 和 `eventstore_test.go:104-177`。既有交易分支見 S8。 |
| S2 觸發器錯誤來源 | 已修正 | `p1_eventstore_test.go:253-270` 同時檢查 `pgconn.PgError`、SQLSTATE `42501` 及 `append-only`。 |
| S3 統一衝突錯誤模型 | 已修正 | `application/decision/service.go:443-448,628-645` 使用 `errorsx.CodeConflict` 與 `WithDetail`。`problem.go:66-73,139-143` 讀取衝突資訊。 |
| S4 HTTP 500 遮蔽 | 主要路徑已修正 | `problem.go:74-77,129-136` 與 `decision_regression_test.go:309-324`。其他 500 映射見 S9。 |
| S5 JSON 邊界 | 原要求已修正 | `decision_handler.go:597-605,658-671` 檢查額外一個位元組及 EOF。`decision_regression_test.go:828-902` 涵蓋超限、尾端物件及純量。另見 B9。 |
| S6 格式及交接紀錄 | P1 範圍已修正 | `gofmt -l backend` 僅列出四個基準檔案。`handoff-p1.md:35-37` 已改為引用環境變數及預設值來源，未附連線密碼。 |

B2 的補充觀察：`application/decision/service.go:10-13` 仍使用 `go-ddd-core/domain` 及 `pkg/idgen`，超出規劃書 `docs/plan/stage1-mvp-plan.md:36` 逐字列出的套件清單，但已消除第一輪指出的 Application 反向依賴 Adapters。建議整合者確認規劃書的套件列舉是否完整。

## 三、紅燈後測試修改專項審查

**確認 `p1_eventstore_test.go` 的修改未削弱原有斷言。**

實測命令如下。

```bash
git diff 51787fa HEAD -- backend/internal/adapters/httpapi/p1_eventstore_test.go
git diff --numstat 51787fa HEAD -- '*test.go'
```

兩者皆 exit 0。目標檔為新增 40 行、刪除 5 行，與 `acceptance-run-p1.md:40-44` 一致。

| 修改位置 | 實際變更 | 判定 |
|---|---|---|
| `p1_eventstore_test.go:4-20` | 新增錯誤型別及 ID 產生器相關 import | 測試配套 |
| `:50` | 配合建構子改為注入實際 ULID、UUID 產生器 | 未替換為 mock |
| `:214-221` | 新增 payload 型別與事件 ID 一致性檢查 | 強化 |
| `:257-260,267-270` | 保留原本錯誤不得為空的斷言，再比對 PostgreSQL 錯誤來源 | 強化 |
| `:455-469` | 異內容取得 422 後，以原始內容再次重送並比對成功回應 | 強化 |
| `:605-608` | 四行欄位空白對齊 | 純格式 |

刪除的 5 行完整對應一行建構子替換及四行格式調整。沒有刪除原有斷言、放寬預期狀態碼、跳過測試或減少案例。

其他測試檔亦已核對。

- `git diff --quiet 51787fa HEAD -- docs/acceptance/stage1-mvp.tests.md` exit 0，紅燈後未修改測試清單。
- `git diff --quiet 0bff942 HEAD -- backend/internal/domain/decision/aggregate_test.go` exit 0，第一輪已有的 Domain 測試未修改。
- `git diff --numstat 51787fa HEAD -- '*test.go'` 顯示新增 `decision_regression_test.go` 902 行、`eventstore_test.go` 177 行、`aggregate_test.go` 192 行，這三檔刪除行數均為 0。

## 四、BDD 驗收核對

### 4.1 既有七項

| 項目 | 結果與證據 |
|---|---|
| 案例是否對應實際情境 | 符合。`docs/acceptance/stage1-mvp.md:43-56` 與 `p1_eventstore_test.go:43-55` 對應真實 HTTP Server、PostgreSQL、交易及事件儲存。 |
| 關鍵斷言是否驗證預期行為 | 三案都有實際斷言，詳見下表。異荷載判定仍有 B9。 |
| 紅燈失敗原因 | 符合。`.scratch/ac-runs/6d636bab/go-junit.xml:3,6,9` 均為 `500 not implemented`。`git show 51787fa:backend/internal/adapters/httpapi/decision_handler.go` 的第 65–79 行確認當時路由指向未實作處理器。 |
| 規格與核准版本 | 符合。`acceptance-approval-v1.md:3-9`、`red-p1.md:13-16`、`acceptance-run-p1.md:15-18` 一致。逐版核對 exit 0。 |
| 資料來源宣告 | 符合可查證範圍。兩次執行的 `data-sources.jsonl:1-3` 皆為 fake，`testutil/pgtest.go:45-78` 確實建立獨立 PostgreSQL schema。伺服器版本未獨立驗證。 |
| 測試清單完整性 | P1 符合。`docs/acceptance/stage1-mvp.tests.md:5-7` 與 `p1_eventstore_test.go:94,273,479` 及兩份 JUnit 的識別一致。 |
| 紅燈後測試是否削弱 | 通過。完整差異及判定見第三節。 |

### 4.2 三案關鍵斷言

| 案例 | 實際驗證內容 | 判定 |
|---|---|---|
| `S1MVP_S02_1` | `p1_eventstore_test.go:134-170,193-270` 驗證建立、更新、14 欄信封、雜湊串接、事件 ID、鏈頭、驗鏈與 UPDATE／DELETE 觸發器。 | 指定情境符合 |
| `S1MVP_S02_2` | `p1_eventstore_test.go:370-396,417-475` 驗證單一成功、409、`current_version`、零跳號、同鍵回放、異荷載 422 及原紀錄未覆寫。 | 既有測試有效，但尚有 B9 |
| `S1MVP_S02_3` | `p1_eventstore_test.go:519-570,612-689` 驗證缺少 If-Match、萬用字元、非法類型及終態復活均不新增事件。 | 指定情境符合 |

紅燈證據的限制仍需保留。第一、二案當時停在建立節點失敗，第三案停在缺少 If-Match 的請求，不能據此認定每個後續斷言均曾獨立失敗。證據見 `.scratch/ac-runs/6d636bab/go-junit.xml:3,6,9`。

### 4.3 新增六項

| 項目 | 結果與證據 |
|---|---|
| 全部核准版本逐版核對 | 通過。紀錄目錄僅有 v1，`ac_trace.py --verify-chain .../acceptance-approval-v*.md` exit 0。 |
| 非情境區段是否改變判定 | 通過。`git diff --quiet 6195c43 HEAD -- docs/acceptance/stage1-mvp.md` exit 0，規格全文與核准版本一致。 |
| 4.6／4.7 完整驗證指令 | `docs/plan/stage1-mvp-plan.md:68-84` 包含逐版核對及完整 `--run`，未使用部分驗收或回歸模式。階段驗證腳本另有差異，見第七節。 |
| 紅燈後及跨階段測試修改 | 本輪未削弱斷言，見第三節。尚未 squash，無跨階段 Reviewed-SHA 可核對。 |
| 修改仍標為既有的案例 | 不適用。`acceptance-approval-v1.md:8-18` 為新增 19、修改 0，P1 三案皆標為新增。 |
| 核准紀錄追蹤、歷史及例外 | 通過。紀錄分支為 `workflow-records`，追蹤及 HEAD 一致性檢查 exit 0。`acceptance-approval-v1.md:11-15` 無核准例外。 |

核准紀錄歷史另行查證。

- `git log --oneline -- acceptance-approval-v1.md` 僅有 `6793dae` 與 `33e8a91`。
- `git diff 6793dae 33e8a91 -- acceptance-approval-v1.md` 確認僅修正 `S1MVP_S02_2` 指紋。
- 第一輪審查後沒有新的核准紀錄修改，現在的 v1 已通過逐版核對。

## 五、驗證結果

### 5.1 本輪實際執行的唯讀檢查

| 命令／檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD origin/feat/stage1-mvp origin/feat/stage1-mvp-p1-eventstore 'stage1-mvp-base-v1^{}'` | exit 0。HEAD 與階段追蹤分支為 `c2ebca4`，整合追蹤分支為 `fa63fa0`，起始 tag 為 `217f110`。 |
| `git status --porcelain --untracked-files=all` | 無輸出。 |
| `git diff --stat fa63fa0 HEAD` | exit 0，12 個檔案，新增 5,558 行。 |
| `git diff --check fa63fa0 HEAD` | exit 0。 |
| `git diff --quiet HEAD` | exit 0。 |
| `git merge-base --is-ancestor fa63fa0 HEAD` | exit 0。 |
| `git merge-base --is-ancestor 51787fa HEAD` | exit 0，紅燈 commit 為受審版本祖先。 |
| `git merge-base --is-ancestor 6195c43 fa63fa0` | exit 0，核准規格 commit 為基準祖先。 |
| 紀錄 worktree `git ls-files --error-unmatch -- acceptance-approval-v1.md` | exit 0。 |
| 紀錄 worktree `git diff --quiet HEAD -- acceptance-approval-v1.md` | exit 0。 |
| `git hash-object docs/acceptance/stage1-mvp.md` | `460bb5bb1ae9951a887c8eacf29436fa33e394b2`，與核准及驗收紀錄一致。 |
| `git hash-object` 核對外部 `ac_trace.py` | `2387219ccdf6e7a71a1372792325d8b18cc9857d`，與兩份報告一致。 |
| `PYTHONDONTWRITEBYTECODE=1 python3 .../ac_trace.py --verify-chain .../acceptance-approval-v*.md` | exit 0，v1 通過。 |
| Python XML 解析紅燈 JUnit | 3 個測試、3 個 failure、0 error、0 skip。 |
| Python XML 解析本輪綠燈 JUnit | 16 個測試、0 failure、0 error、0 skip。 |
| `gofmt -l backend` | exit 0，列出 4 個基準檔案。 |
| `git diff --quiet fa63fa0 HEAD -- backend/internal/domain/{agent,collab,gate}/types.go backend/internal/ports/auditstore/store.go` | exit 0，四個檔案均未由 P1 修改。 |
| `rg -n 'internal/adapters' backend/internal/application backend/internal/domain` | exit 1，無符合項目。 |

### 5.2 既有交付證據

- `red-p1.md:9-24` 記錄底層測試指令 exit 1，三案因目標行為尚未實作而失敗。
- `acceptance-run-p1.md:7-26,40-56` 記錄本輪三案全過，底層測試指令 exit 0，並綁定正確的紅燈版本。
- `.scratch/ac-runs/3f1e9448/go-junit.xml` 經本輪解析，共 16 個通過測試，涵蓋 HTTP 10 個、PostgreSQL 3 個、Domain 3 個。
- `handoff-p1.md:22-27` 記錄 `go vet`、`go test -race -count=1` 通過，部分驗收 exit 3，階段驗證腳本因既有格式問題中止。

部分驗收 exit 3 符合 `bdd-acceptance` §7.2 的成功定義，不能作為 4.6／4.7 完整驗收證據。

### 5.3 Commit 與交接紀錄

`git log --format='%h %B' fa63fa0..HEAD` 已確認：

- `51787fa` 為紅燈測試 commit。
- `0bff942` 為第一輪實作 commit。
- `503a058` 為同步整合分支的 merge commit。
- `c2ebca4` 為依第一輪審查修正的 fix commit。

三筆一般 commit 皆具有連續的 `Refs: stage1-mvp-plan-v1` 及 `Phase: stage1-mvp-p1` trailer。修正 commit 已標明 r1，但未附草案 §5.1 所列的意圖說明段落。

`handoff-p1.md:3-37` 已包含目前狀態、決策、驗證、未驗證、下一步及環境設定。`git log -1 --oneline -- handoff-p1.md` 顯示 `91581f6`，交接及部分驗收紀錄已提交。

交接紀錄所述 B1–B6、S1–S6 全數修畢，與本輪 B7、B8、S8、S9 的實際查證不完全一致。

## 六、未驗證項目與原因

| 未驗證項目 | 原因 |
|---|---|
| `cd backend && go vet ./...` | Go 工具鏈可能寫入建置快取，受嚴格唯讀限制，未重新執行。 |
| `cd backend && go test -race -count=1 ./...` | 會產生建置輸出，且 `testutil/pgtest.go:45-78` 會建立、套用 migration 及清理資料庫 schema。 |
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15-19` 包含上述會寫入的 Go 指令。本輪只獨立執行唯讀格式檢查。 |
| `ac_trace.py --red`、`--run --cases ...` | 會建立執行目錄、JUnit 與資料來源紀錄。`scripts/run-acceptance-tests.sh:11,22-28` 亦會建立暫存檔。 |
| 全量 19 案驗收 | `handoff-p1.md:28-29` 已揭露 P2–P5 尚未完成，且本輪禁止寫入。 |
| B7、B8、B9、S7 動態重現 | 需要額外 HTTP 請求及測試資料庫操作，本輪僅依實際程式路徑、資料表及本機標準函式庫核對。 |
| PostgreSQL 實際版本 | JSONL 宣告 PostgreSQL 16，既有 JUnit 未包含伺服器版本查詢結果。 |
| 最新遠端狀態 | 未執行會更新 Git 參照的 `git fetch`，僅核對本機追蹤參照。 |
| 使用者實際驗收 | 本輪為獨立程式與交付證據審查，未取得額外使用者驗收結果。 |

特別注意，`scripts/run-acceptance-tests.sh:26` 執行的是一般 `go test -json -count=1`。既有 JUnit 能證明該次測試結果，無法獨立證明 race 或 vet 的執行結果。

## 七、試跑觀察

### 1. 四個未格式化檔案確實來自整合基準

`gofmt -l backend` 實測列出：

```text
backend/internal/domain/agent/types.go
backend/internal/domain/collab/types.go
backend/internal/domain/gate/types.go
backend/internal/ports/auditstore/store.go
```

四檔與基準之間的 `git diff --quiet` 為 exit 0，且均不在 `docs/plan/stage1-mvp-plan.md:93` 的 P1 修改範圍。

依本次補充指示，由整合者於 4.5 前處理，不要求 P1 越界修正。階段驗證腳本仍須在修正後重新取得成功結果。

另應區分 `gofmt -l` 本身的 exit 0，以及 `scripts/verify-phase.sh:8-12` 偵測到非空輸出後主動回傳的 exit 1。

### 2. 第一輪缺少的階段驗證腳本已補上，但與規劃描述仍有差異

`docs/plan/stage1-mvp-plan.md:67` 說明階段腳本會執行該階段案例驗證，實際 `scripts/verify-phase.sh:7-21` 僅執行 gofmt、vet、race，沒有執行 `ac_trace.py` 案例核對。

本輪另有 `acceptance-run-p1.md:7-18` 的部分驗收證據，故沒有把這項基準腳本差異單獨列為 P1 阻塞。建議整合者在 4.6 前對齊驗證指令與規劃。

### 3. 回滾測試使用的替身未取代核心儲存流程

`adapters/httpapi/decision_regression_test.go:276-283,326-343` 僅注入冪等儲存失敗，並實際查詢事件、投影、冪等紀錄與鏈頭，確認全部回滾。

此測試有具體資料庫結果支撐，未發現足以判定過度 mock 的證據。

### 4. 下一輪仍須依一般審查規則重新送審

依草案 §4.4 第 5 項，修正授權與請求內容判定後，應以最新版本重新核對受影響的回歸測試、部分驗收報告與交接紀錄。

本輪仍有第一層硬阻塞，不適用確認輪 3C。

審查結論：需修正