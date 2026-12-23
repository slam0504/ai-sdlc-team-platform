# stage1-mvp-p2 第 2 輪獨立審查紀錄

基準 SHA：92c715fcbdc62337a65131efcbf2161486dc0368
受審 SHA：a88a1213d7a04ad395507ac3d62a240dfc58d0e3

**本輪需修正。** 首輪多數問題已改善，七案部分驗收報告也與原始 JUnit 相符，但仍有 4 項阻塞問題。其中 `S03_2` 確實削弱了紅燈版既有的 API 驗收斷言，未符合本輪要求。

本次依 `git-branch-workflow` 草案第 4.4 節及 `bdd-acceptance` skill 執行獨立唯讀審查，未修改檔案、未執行 Git 寫入操作。

以下程式路徑以專案根目錄為基準，紀錄檔路徑以 `../ai-sdlc-team-platform-records/stage1-mvp/` 為基準。

## 一、問題清單

### [阻塞] R2-B1｜S03_2 移除了第二票即生效的 API 驗收斷言

對應首輪 B9，屬第一層硬阻塞。

**證據**

- `docs/acceptance/stage1-mvp.md:70`
- `policy/gate-signoff-matrix.yaml:175-188`
- `a9be353:backend/internal/adapters/httpapi/p2_auth_gate_test.go:928-944`
- `backend/internal/adapters/httpapi/p2_auth_gate_test.go:986-1064`
- `backend/internal/domain/gate/aggregate_test.go:29-35、94-132`

核准規格要求兩位不同合格簽核人包含 seller 時，Gate 即轉為 `active`。

實際比對紅燈 commit 至本輪受審版本：

| 投票順序 | 紅燈版 | 本輪版本 |
|---|---|---|
| 第一票 | bu_owner → pending | bu_owner → pending |
| 重複投票 | 拒絕 | 拒絕 |
| 第二票 | seller → **active** | 另一位 bu_owner → pending |
| 第三票 | 無 | seller → active |

本輪新增了兩位 bu_owner 仍缺 seller 的負向情境，卻同時移除了第二票由 seller 簽核立即生效的正向情境。

目前第 1053 行的 `AC-ASSERT` 仍宣稱驗證兩位簽核人，實際執行時已有三位。

反向查證後，領域單元測試確實保留兩票生效的檢查，但該測試自行建立 `MinApprovers: 2` 的規則，沒有經過正式 YAML 載入、HTTP 與 PostgreSQL。若政策載入或 API 編排誤將門檻提高至三票，目前兩組測試仍可能全部通過。

**要求修正**

保留現有三票情境，另建立獨立 Gate，恢復原本 `bu_owner → seller` 第二票即 `active` 的 API 斷言。兩條路徑應分別檢查實際簽核人數及狀態。

### [阻塞] R2-B2｜非 decision_node 的 Gate 仍未驗證可信任目標與版本

對應首輪 B5、B6，屬第一層權限及資料正確性缺陷。

**證據**

- `backend/internal/application/gate/service.go:201-265、470-483`
- `backend/internal/adapters/httpapi/gate_handler.go:117-128`
- `backend/internal/domain/gate/aggregate.go:97-114`
- `backend/internal/adapters/httpapi/p2_auth_gate_regression_test.go:438-486`
- `policy/gate-signoff-matrix.yaml:231-249`

本輪已針對 `decision_node` 查詢實際節點並比對版本，但其他允許的目標類型仍直接使用請求提供的 ID 與版本。

包括：

- `task_run`
- `erasure_request`
- `role_grant`

這些類型僅要求版本大於零，作者也仍取自開單人或其 owner。

例如 `role_grant` 的回歸測試直接提供目標使用者 ID、版本 1 與授權內容，即可經兩人簽核轉為 `active`。程式沒有核對目標版本，也沒有確認 `target_principal_id` 與目標 ID 一致。

因此，首輪提出的可信任目標及作者問題只在部分 Gate 類型完成修正。現有程式可產生已核准但缺乏可信任目標依據的紀錄。本輪未發現該紀錄已實際觸發角色異動，影響範圍目前限定於簽核及稽核資料。

**要求修正**

逐類型取得可信任目標、版本與提案作者。尚無對應資料來源的類型應拒絕開單，並補不存在目標、版本不符及目標與簽核內容不一致的測試。

### [阻塞] R2-B3｜必要簽核資料仍可使用不符合欄位語意的型別

對應首輪 B6，屬第一層高風險簽核資料正確性缺陷。

**證據**

- `policy/gate-signoff-matrix.yaml:174-188`
- `backend/internal/adapters/policy/loader.go:27、89`
- `backend/internal/adapters/httpapi/gate_handler.go:309-349`
- `backend/internal/domain/gate/aggregate.go:330-359`
- `backend/internal/application/gate/service.go:239-250`

本輪已解析 `RequiredBindings` 並檢查必要欄位，但通用驗證允許所有欄位使用非空字串或非負整數。

除了 `affected_paying_customer_count`，其他必要欄位沒有依其資料語意限制型別。

因此，客戶遷移計畫摘要、承諾版本摘要或其他要求具體內容的欄位，即使收到整數 `0`，仍符合目前的通用驗證。

這使 `drop_paying_customer` 政策要求的必要證據可能只具備欄位名稱，沒有可供核對的內容。

**要求修正**

依既有政策欄位定義驗證必要資料型別，至少拒絕以數字取代摘要、識別碼及文字資料，並補上錯誤型別的負向測試。摘要的具體編碼格式若尚未定案，應另由整合者確認。

### [阻塞] R2-B4｜兼具 auditor 與管理角色的帳號仍可停用使用者

屬第一層權限缺陷。

**證據**

- `policy/gate-signoff-matrix.yaml:9-16`
- `backend/internal/domain/identity/types.go:174-189`
- `backend/internal/application/authsvc/service.go:326-375`
- `backend/internal/adapters/authz/authorizer.go:48-73`
- `backend/internal/adapters/httpapi/auth_handler.go:354-370`
- `backend/internal/adapters/httpapi/decision_handler.go:124-135`

全域政策明定 `auditor_read_only: true`。

本輪已在 Gate 業務簽核路徑檢查完整角色集合，但停用帳號時，Application 層只拒絕 Agent，之後檢查是否具備 `platform_admin` 或 `bu_owner`。

授權器的 `admin:disable_user` 分支也沒有拒絕 auditor。

因此，兼具 `auditor` 與管理角色的帳號仍能進行符合其管理範圍的停用操作及撤銷憑證，違反既有唯讀政策。

同專案的 `canWriteDecision` 已採用完整角色集合拒絕 auditor，證實已有可沿用的處理方式。

**要求修正**

在停用服務與授權器一致執行 auditor 唯讀限制，補上 `auditor + bu_owner`、`auditor + platform_admin` 回傳 403，並確認目標帳號及既有憑證狀態均未變更。

## 二、其他建議

### [建議] R2-S1｜Gate 作者解析應限制在目標版本以內

`backend/internal/application/gate/service.go:225-255、494-515`  
`backend/internal/adapters/postgres/decision_repo.go:179-189`  
`backend/internal/adapters/postgres/eventstore.go:220-229`

目前先查詢節點投影、比對版本，再另一次查詢完整事件歷史，倒序取得最新提案或修訂作者。

作者解析未限制 `event.AggregateVersion <= node.AggregateVersion`。若兩次讀取取得不同版本的資料，可能產生目標版本與作者不一致的結果。

本輪未實測併發重現，建議限制事件版本範圍並補併發修訂測試。

### [建議] R2-S2｜有效 Gate 查詢已過濾期限，仍未限制目標版本

`backend/internal/adapters/postgres/gate_repo.go:143-158`  
`backend/internal/adapters/httpapi/p2_auth_gate_regression_test.go:427-436`

首輪 S3 的期限問題已修正，SQL 已加入 `expires_at > NOW()`。

目前查詢仍依 BU、目標 ID、Gate 類型及狀態篩選，沒有比對目標版本。建議後續使用該查詢進行授權時，明確要求比對核准版本。

### [建議] R2-S3｜停用與全面撤銷仍保留非交易執行路徑

`backend/internal/application/authsvc/service.go:59-74、379-406`  
`backend/internal/adapters/httpapi/p2_auth_gate_test.go:305-317`

目前測試環境確實注入 `TxManager`，但建構子仍允許缺少該依賴。`DisableUser` 在未配置時會直接依序執行停用及撤銷。

若第二步失敗，第一步可能已經提交。建議將交易管理器列為此服務的必要依賴，並補撤銷失敗時的交易回滾測試。

目前沒有取得正式組裝環境採用該非交易路徑的證據，因此列為建議。

### [建議] R2-S4｜STALE 回滾測試應確認實際命中指定故障

`backend/internal/adapters/httpapi/p2_auth_gate_regression_test.go:489-501、565-596`  
`backend/internal/application/decision/service_stale_test.go:374-398`

回歸測試設定第三次 `UpsertNode` 失敗，但只檢查 `ReviseNode` 回傳非空錯誤及投影回復原狀。

若服務提前因其他原因失敗，測試也可能通過。建議另外檢查 `upsertCount == 3`、指定錯誤及事件儲存回滾結果。

## 三、首輪 B1–B10、S1／S3／S4 逐項核對

以下判定以實際程式及測試內容為準。

| 首輪項目 | 本輪判定 | 查證結果及證據 |
|---|---|---|
| B1 OIDC Issuer | 已落實 | 固定以設定值驗證 ID Token，Discovery 比對 Issuer 並檢查端點。`adapters/oidc/client.go:138、162-168、259-272`，`client_test.go:127-148`。 |
| B2 PKCE Cookie | 已落實 | 正式環境拒絕缺少密鑰及短密鑰，HTTPS 與正式環境設 Secure。`adapters/httpapi/auth_handler.go:38-51、163-168、219-231`，`p2_auth_gate_regression_test.go:57-137`。 |
| B3 跨 BU 停用 | 已落實原問題 | 已查詢目標並檢查全部 BU，涵蓋跨 BU、多 BU、無 BU 拒絕測試。`application/authsvc/service.go:338-375`，`p2_auth_gate_regression_test.go:140-183`。另見 R2-B4。 |
| B4 seed 與撤權 | 已落實主要路徑 | seed 保留停用狀態，撤銷全部 PAT，並測試手動重新啟用後舊 PAT 仍為 401。`adapters/postgres/auth_store.go:140-151、309-324`，`application/authsvc/service.go:379-406`，`p2_auth_gate_regression_test.go:185-232`。另見 R2-S3。 |
| B5 可信任作者 | 部分落實 | decision_node 已依事件及 Agent owner 解析，另有開單人與作者不同測試。`application/gate/service.go:251-265、494-522`，`p2_auth_gate_regression_test.go:350-386`。其他目標見 R2-B2。 |
| B6 目標版本與 bindings | 部分落實 | 節點版本、必要鍵值及付費客戶數已檢查。`application/gate/service.go:212-250`，`domain/gate/aggregate.go:330-359`，`p2_auth_gate_regression_test.go:289-348`。仍有 R2-B2、R2-B3。 |
| B7 多角色平台管理員 | 已落實 | 授權器、Application 及 Domain 均拒絕業務簽核，保留 role_grant 例外。`adapters/authz/authorizer.go:96-120`，`application/gate/service.go:328-348、438-455`，`domain/gate/aggregate.go:202-210`。 |
| B8 STALE 深度 | 已落實 | 移除深度 32 截斷，使用 visited 防循環，超過 1000 個下游節點回錯。34 層逐層檢查及 PostgreSQL 回滾測試已加入。`application/decision/service.go:377-445`，`service_stale_test.go:203-272`，`p2_auth_gate_regression_test.go:565-596`。 |
| B9 驗收斷言 | 部分落實 | 五項缺漏均有新增檢查，但 S03_2 移除原有第二票即生效的 API 斷言。詳見 R2-B1。 |
| B10 分層依賴 | 已落實原指摘 | Session 簽發經介面注入，OpenGateCommand 改用 `[]gate.BindingEntry`。`application/authsvc/service.go:31-42、145-155`，`application/gate/service.go:24-35`。 |
| S1 MFA | 已落實 | 取自經驗證 JWT 的 Principal，不採信請求自行宣告。`application/authsvc/service.go:247-259`，`application/gate/service.go:342-349`，`p2_auth_gate_regression_test.go:402-425`。 |
| S3 Gate 期限及版本 | 部分落實 | 已處理期限，版本仍待補。見 R2-S2。 |
| S4 seed 載入失敗 | 已落實 | 改為 `t.Fatalf`。`adapters/httpapi/p2_auth_gate_test.go:273-275`。 |

表內程式路徑省略 `backend/internal/` 前綴。

B10 另經查證，`ports/auditstore/store.go:153` 仍使用既有 `map[string]any` 契約，Application 在 `application/gate/service.go:659-706` 執行邊界轉換。該共用契約不在本階段允許修改範圍內，見 `docs/plan/stage1-mvp-plan.md:94`。本輪不將保留該契約本身列為越界或未修正。

## 四、紅燈後測試變更專項審查

實測命令：

```bash
git diff -w a9be353 a88a121 -- backend/internal/adapters/httpapi/p2_auth_gate_test.go
git diff --numstat a9be353 a88a121 -- backend/internal/adapters/httpapi/p2_auth_gate_test.go
```

均 exit 0。後者輸出新增 171 行、刪除 52 行。

| 變更 | 本輪判定 | 證據 |
|---|---|---|
| 測試環境注入交易管理器及 SessionSigner | 保留原行為 | `p2_auth_gate_test.go:252-339` |
| seed 載入失敗直接終止 | 強化 | `p2_auth_gate_test.go:273-275` |
| S01_1 有效登入與目錄資料 | 未削弱 | `p2_auth_gate_test.go:445-478` |
| S01_2 移除 `t.Run` | 兩組輸入與原有斷言均保留 | `p2_auth_gate_test.go:495-520` |
| S01_3 第二枚 PAT 解析、停用前可用及清單無明文 | 強化 | `p2_auth_gate_test.go:587-630` |
| S01_4 四種錯誤均檢查未派發 Session | 強化 | `p2_auth_gate_test.go:634-701` |
| S03_1 confirm 回應檢查 Active | 強化 | `p2_auth_gate_test.go:768-778` |
| S03_2 Gate1 必要資料、pending、ID 及 JSON 解析 | 強化 | `p2_auth_gate_test.go:865-893` |
| S03_2 新增兩位 bu_owner 仍 pending | 強化負向情境 | `p2_auth_gate_test.go:947-959、1022-1039` |
| S03_2 seller 第二票改為第三票 | **削弱既有正向斷言** | 紅燈版 `:928-944`，本輪 `:1041-1063` |
| S03_3 Drop 邊界 | 檔案未變更 | `git diff --quiet a9be353 a88a121 -- backend/internal/domain/gate/p2_drop_boundary_test.go` exit 0 |

**專項結論：無法確認「只強化、未削弱任何斷言」。** 已確認一處具體削弱，列為 R2-B1。

## 五、BDD Acceptance 完整核對

### 5.1 既有七項

| 核對項目 | 判定與證據 |
|---|---|
| 1. 案例對應實際情境 | 符合。登入、撤權、Gate、STALE、Drop 邊界均對應核准規格。`docs/acceptance/stage1-mvp.md:27-41、58-71`。 |
| 2. AC-ASSERT 是否實際驗證預期 | 部分未達。S03_2 存在 R2-B1；其他指定補強見第四節。 |
| 3. 紅燈是否因尚未實作而失敗 | 七案均有真實失敗紀錄。S03_1、S03_2 的失敗發生於共用認證尚未實作階段，未直接證明核心業務判定。見下節。 |
| 4. 規格與核准版本一致 | 通過。`git diff --quiet 6195c43 a88a121 -- docs/acceptance/stage1-mvp.md` exit 0，規格雜湊與 `acceptance-approval-v1.md:3-9` 相符。 |
| 5. 資料來源宣告符合程式 | 通過。兩次執行各 10 筆 JSONL 均登記 fake，實測解析 exit 0。測試實際建立本機 OIDC、PostgreSQL 及 HTTP 路徑，見 `p2_auth_gate_test.go:67-115、252-275、319-339`。 |
| 6. 測試清單完整 | P2 通過。`docs/acceptance/stage1-mvp.tests.md:8-14`，七案均對應原始 JUnit 及 JSONL。 |
| 7. 紅燈後修改未削弱斷言 | **未通過**。見第四節及 R2-B1。 |

### 5.2 新增六項

| 核對項目 | 判定與證據 |
|---|---|
| 1. 核准歷史逐版核對 | 通過。紀錄目錄僅有 v1，`ac_trace.py --verify-chain` exit 0。 |
| 2. 非情境區段未改變判定 | 通過。`docs/acceptance/stage1-mvp.md:1-26`，且與基準及核准規格的 diff 均為空。 |
| 3. 4.6／4.7 使用完整驗收 | 指令符合，尚未執行。`docs/plan/stage1-mvp-plan.md:68-85` 包含逐版核對及完整 `--run`，未使用 `--cases`、`--regression` 或改寫結束碼。 |
| 4. 跨階段測試未削弱 | P1 驗收檔未變更。`git diff --quiet cddc7f3 a88a121 -- backend/internal/adapters/httpapi/p1_eventstore_test.go` exit 0。P2 自身測試仍有 R2-B1。 |
| 5. 既有案例未變更行為 | 通過。`acceptance-approval-v1.md:8-9` 記載 19 案全部新增，本階段未修改規格。 |
| 6. 核准紀錄來源與歷史 | 通過。紀錄 worktree 的 `git ls-files --error-unmatch`、`git diff --quiet HEAD` 均 exit 0；歷史僅 `6793dae`、`33e8a91`，自 P1 通過紀錄 `85fd20a` 後 diff exit 0。`acceptance-approval-v1.md:11-15` 無延後驗證例外。 |

### 5.3 紅燈原始證據

紅燈 commit 為 `a9be35389fdab0da04990b5ed9e8b495110127b0`。

`git show -s --format=%B a9be353` 輸出包含：

```text
Refs: stage1-mvp-plan-v1
Phase: stage1-mvp-p2
```

`red-p2.md:12-13` 記載底層測試指令 exit 1，與原始 JUnit 一致。

| 案例 | 實際紅燈原因 | `.scratch/ac-runs/c66af09c/go-junit.xml` |
|---|---|---|
| S01_1 | 登入 500，預期 200 | 第 4 行 |
| S01_2 | 未登錄及停用帳號均為 500，預期 403 | 第 10、13 行 |
| S01_3 | 建立 PAT 500，預期 201 | 第 17 行 |
| S01_4 | 無效簽章登入 500，預期 401 | 第 21 行 |
| S03_1 | confirm 回傳 500 | 第 25 行 |
| S03_2 | 開立 Gate1 回傳 500 | 第 29 行 |
| S03_3 | `EvaluateDropPolicy` 尚未實作 | 第 32 行 |

另讀取 `a9be353:backend/internal/adapters/httpapi/auth_handler.go:41-54`，確認當時認證中介層及登入端點直接回傳尚未實作錯誤。

紅燈紀錄具有未實作依據，惟 S03_1、S03_2 的紅燈無法單獨證明 STALE 或簽核規則的測試敏感度。

### 5.4 綠燈原始證據

唯讀解析兩次執行的 JUnit XML、`data-sources.jsonl` 及測試清單，Python exit 0。

| 執行目錄 | JUnit 測試數 | 失敗 | 錯誤 | 跳過 | 資料來源筆數 |
|---|---:|---:|---:|---:|---:|
| `c66af09c` | 34 | 9 | 0 | 0 | 10 |
| `9818b586` | 43 | 0 | 0 | 0 | 10 |

紅燈 9 筆失敗包含 S01_2 的兩筆子測試。兩次執行各 10 筆資料來源均與清單逐筆相符，每個登記測試識別均能唯一對應 JUnit。

`acceptance-run-p2.md:1-26、50-68` 記錄指定七案全部通過，底層測試指令 exit 0，與原始資料一致。

但這份報告不能排除 R2-B1 的斷言削弱。

## 六、驗證結果

### 6.1 本輪直接執行

| 檢查命令 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，符合指定版本 |
| `git rev-parse origin/feat/stage1-mvp-p2-auth-gate` | exit 0，本機遠端追蹤分支符合指定版本 |
| `git rev-parse --short origin/feat/stage1-mvp` | exit 0，輸出 `92c715f` |
| `git merge-base --is-ancestor 92c715f a88a121` | exit 0 |
| `git merge-base --is-ancestor a9be353 a88a121` | exit 0 |
| `git diff --check 92c715f a88a121` | exit 0 |
| `git diff --quiet HEAD` | exit 0 |
| `git status --porcelain --untracked-files=all` | exit 0，無輸出 |
| `git diff --stat 92c715f a88a121` | 23 個檔案，新增 6,538 行、刪除 23 行 |
| `gofmt -l backend` | exit 0，無輸出 |
| `rg 'internal/adapters\|golang-jwt' backend/internal/{application,domain}` | exit 1，無符合項目 |
| `git hash-object docs/acceptance/stage1-mvp.md` | exit 0，輸出 `460bb5bb1ae9951a887c8eacf29436fa33e394b2` |
| `PYTHONDONTWRITEBYTECODE=1 python3 .../ac_trace.py --verify-chain .../acceptance-approval-v1.md` | exit 0，v1 通過 |
| 紀錄 worktree 的核准檔、交接及驗收報告差異檢查 | exit 0，與紀錄分支 HEAD 一致 |
| Python 唯讀解析兩份 JUnit、JSONL 及測試清單 | exit 0，結果見第五節 |

版本控制的變更檔案均位於 `docs/plan/stage1-mvp-plan.md:94` 允許的 P2 範圍。未發現跨階段修改 P1 驗收檔或變更核准規格。

### 6.2 交接紀錄提供的執行結果

`handoff-p2.md:27-32` 記載：

- `bash scripts/verify-phase.sh` exit 0。
- `go vet ./...` 通過。
- `go test -race -count=1 ./...` 通過。
- `ac_trace.py --run --cases ...` exit 3，七案全部通過。
- 底層測試指令 exit 0，JUnit 43 筆無失敗。

本輪已獨立核對部分驗收報告與原始 JUnit，但未重新執行 Go 測試、`go vet` 或競態檢查。

交接紀錄 `handoff-p2.md:3、15-25` 所稱全部修正已完成，與本輪 R2-B1 至 R2-B4 的實際查證結果不完全相符。

## 七、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15-19` 會執行 Go 工具及整合測試，涉及建置快取與資料庫寫入。 |
| `go vet ./...` | Go 工具可能建立快取及暫存檔，不符合嚴格唯讀限制。 |
| `go test -race -count=1 ./...` | 涉及編譯產物、測試環境及 PostgreSQL schema 建立與清理。 |
| `ac_trace.py --red`、`ac_trace.py --run --cases ...` | 會建立執行目錄及測試報告。`scripts/run-acceptance-tests.sh:11、22-28` 亦會建立暫存檔及 JUnit。 |
| 全量 19 案完整驗收 | `handoff-p2.md:31-32` 已揭露 P3–P5 尚未完成，不屬本輪七案部分驗收結果。 |
| 真實 Google OIDC 整合 | 本階段核准資料計畫使用 fake OIDC，未向外部服務發送請求。 |
| 本輪新發現的權限、版本及錯誤型別情境 | 需執行服務、建立測試資料或修改測試，僅完成靜態程式路徑查證。 |
| 最新遠端分支狀態 | 僅核對本機遠端追蹤分支，未執行會更新 Git 狀態的 `git fetch`。 |

## 八、試跑觀察

1. **部分驗收報告無法辨識斷言語意削弱。** `acceptance-run-p2.md:42-45、65` 已列出測試變更及通過結果，但仍須逐段比對紅燈版，才能辨識第二票改成第三票的差異。
2. **部分驗收 exit 3 使用正確。** `acceptance-run-p2.md:1-14` 明確區分七案部分驗收與完整驗收。
3. **共用契約同步方式符合本階段需求。** `git log --oneline 92c715f..a88a121` 可見 `6104d55` 合併整合分支，紅燈 commit 仍為受審版本祖先。
4. **唯讀環境的系統 Git 會嘗試建立 xcrun 快取。** 初次查詢出現 `Operation not permitted`，後續改用 `/Library/Developer/CommandLineTools/usr/bin/git` 完成唯讀核對，未提升權限。

本輪應先修正 R2-B1 至 R2-B4，重新執行階段驗證與七案部分驗收，再以更新後的分支頂端送第 3 輪獨立審查。

審查結論：需修正