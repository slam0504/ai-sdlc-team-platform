# stage1-mvp-p2 第 3 輪獨立審查紀錄

基準 SHA：92c715fcbdc62337a65131efcbf2161486dc0368
受審 SHA：a0302e86421ea85fbf2ef1bba26a291b66ff3dfc

**本輪需修正。** R2-B1 的兩票生效斷言已恢復，紅燈後測試差異未發現其他既有斷言遭削弱。R2-B3、R2-B4、R2-S1、R2-S3、R2-S4 已落實。R2-B2 仍有可信任版本問題，另發現兩項高風險 Gate 授權缺陷。

本輪依 `git-branch-workflow` 草案第 4.4 節及 `bdd-acceptance` skill 執行完整第 3 輪審查，未採用 3C 確認輪的縮限範圍。全程未修改檔案或執行 Git 寫入操作。

以下程式路徑省略 `backend/internal/` 前綴。紀錄檔路徑以 `../ai-sdlc-team-platform-records/stage1-mvp/` 為基準。藍圖依 `docs/plan/stage1-mvp-plan.md:8` 引用 `../ai-sdlc-team-blueprint/`。

## 一、問題清單

### [阻塞] R3-B1｜role_grant 使用的版本無法反映角色與 BU 異動

對應 R2-B2，屬第一層權限與資料正確性缺陷。

**證據**

- `application/gate/service.go:261-288`
- `adapters/postgres/auth_store.go:134-159、166-179`
- `adapters/directory/seed_loader.go:83-104`
- `adapters/httpapi/p2_auth_gate_regression_test.go:555-614`
- `policy/gate-signoff-matrix.yaml:231-249`

本輪確實新增目標使用者存在性、版本及 `target_principal_id` 一致性檢查。問題在於版本依據採用 `targetUser.RevocationEpoch`。

實際核對 PostgreSQL 寫入路徑後，發現：

1. `SetDisabled` 會遞增 `revocation_epoch`。
2. `UpsertUser` 更新既有使用者時，會覆寫 `roles`、`bu_ids`、`groups`，但不會遞增 `revocation_epoch`。
3. 假目錄重新載入也會經過上述 `UpsertUser` 路徑。

因此，同一使用者的角色或 BU 已改變，舊版本仍可能通過 Gate 開單檢查。

現有回歸測試以版本 9 對照版本 1，能驗證數值不相等時回傳 409，無法驗證授權資料異動後舊版本確實失效。

本輪未發現 Gate 已實際執行角色異動的證據，影響範圍目前為簽核依據與稽核紀錄。

**要求修正**

採用能反映授權資料異動的可信任版本，或確保授權相關欄位異動時同步更新目前使用的版本。補上角色或 BU 異動後，舊版本開單遭拒的整合測試。

若需修改共用資料表或 Port 契約，應由整合者處理共用契約範圍。

### [阻塞] R3-B2｜決策節點修訂後，原始提案作者仍可參與自審

屬第一層職責分離與權限缺陷。

**證據**

- `../ai-sdlc-team-blueprint/docs/03-architecture/gate-authorization-matrix.md:53-56`
- `policy/gate-signoff-matrix.yaml:38-43、175-183`
- `application/gate/service.go:539-566`
- `adapters/postgres/eventstore.go:220-230`
- `adapters/httpapi/gate_handler.go:211-221`
- `domain/gate/aggregate.go:215-225`
- `application/gate/service_test.go:131-205`

藍圖明定簽核人須同時不同於原始提案作者及最後修改者。

本輪作者解析已加入目標版本上限，確實修正 R2-S1。但解析函式仍倒序尋找第一筆 `DecisionNodeRevised` 或 `DecisionNodeProposed`，取得一位作者後立即回傳。

HTTP 與領域層也都只比對單一 `AuthorUserID`。

依目前程式路徑：

| 操作 | 實際判定 |
|---|---|
| Builder A 建立版本 1 | 提案作者為 A |
| Builder B 修訂至版本 2 | 最新修訂者為 B |
| 對版本 2 開立 Gate1 | `AuthorUserID` 解析為 B |
| Builder A 簽核 | 未被現有單一作者檢查拒絕 |

現有新增測試驗證版本 1 不會誤採版本 2 的作者，沒有涵蓋版本 2 同時排除 A、B 的情境。

**要求修正**

簽核時同時排除原始提案作者及目標版本範圍內的最後修改者，Agent 提交時亦應解析其人類 owner。補上兩位不同作者均遭拒、第三位合格簽核人可通過的測試。

### [阻塞] R3-B3｜Gate 簽核時未重新核對目標版本及綁定資料

屬第一層高風險授權缺陷。

**證據**

- `../ai-sdlc-team-blueprint/docs/03-architecture/gate-authorization-matrix.md:64-66`
- `application/gate/service.go:230-259、349-410`
- `application/decision/service.go:357-378`
- `domain/gate/aggregate.go:195-202、257-265`
- `adapters/postgres/gate_repo.go:143-158`

藍圖要求每位簽核者核准時重新驗證綁定資源，避免多人簽核期間上游內容變更後仍放行。

本輪開單時確實檢查決策節點版本與受影響付費客戶數，但 `DecideGateTx` 只重新取得 Gate 投影並核對 Gate 自身版本。

未重新讀取目標決策節點，也未重新比對 `TargetAggregateVersion` 或付費客戶數。

因此，依現有程式可形成以下狀況：

1. 對版本 1、付費客戶數 5 的節點開立 Gate。
2. 第一位 `bu_owner` 完成簽核。
3. 上游節點修訂至版本 2，付費客戶數或規格內容改變。
4. `seller` 對原 Gate 完成第二票。
5. Gate 仍可依原有票數轉為 `active`。

這與 R2-S2 的查詢建議有關，但本次查證已延伸至實際寫入簽核結果的路徑。即使尚未使用 `FindLatestActiveGate` 執行後續授權，仍可能產生失去原始依據的有效簽核紀錄。

**要求修正**

在簽核交易中重新核對可信任目標及必要綁定資料，目標已變更時不得轉為 `active`。補上兩次簽核之間發生目標修訂的整合測試，確認失效處理與事件紀錄符合既有契約。

---

## 二、其他建議

### [建議] R3-S1｜必要 binding 的驗證鍵名與儲存鍵名應一致

`domain/gate/aggregate.go:144、324-359`  
`application/gate/service.go:711-724`  
`adapters/httpapi/gate_handler.go:323-350`

`validateBindings` 使用 `strings.TrimSpace(b.Key)` 判斷必要欄位，但儲存時保留原始 `e.Key`。

因此，帶有前後空白的鍵名可以通過必要欄位檢查，儲存後卻無法以政策定義的原始鍵名直接取得。

建議拒絕非標準鍵名，或在驗證與儲存前統一正規化。目前未取得後續消費者因此錯誤放行的證據，列為建議。

### [建議] R3-S2｜有效 Gate 查詢仍未限制目標版本

延續 R2-S2。

`adapters/postgres/gate_repo.go:143-158`  
`ports/auditstore/store.go:197`  
`adapters/httpapi/p2_auth_gate_regression_test.go:544-553`

SQL 已排除超過期限的 Gate，但查詢契約仍沒有目標版本參數。

實測 `rg -n 'FindLatestActiveGate' backend`，目前找到介面、實作及測試，未找到正式授權消費端。建議在後續使用該查詢前完成版本約束。

### [建議] R3-S3｜低風險確認的共用授權器應統一拒絕 auditor

`adapters/authz/authorizer.go:90-97`  
`adapters/httpapi/decision_handler.go:118-135、293-303`

共用授權器的 `decision:confirm_low_risk` 分支只排除 Agent，持有 seller 角色就會通過。

目前 HTTP 路徑先執行 `authenticateAndAuthorizeWrite`，由 `canWriteDecision` 排除 auditor，故未確認現行端點存在繞過情形。

建議補齊共用授權器的多角色限制，以維持與 HTTP 層一致的授權判定。

### [建議] R3-S4｜S01_2 可補強未派發 Session 的斷言

`adapters/httpapi/p2_auth_gate_test.go:506-519、634-650`  
`application/authsvc/service.go:122-135`

S01_2 保留紅燈版的 HTTP 403、Content-Type 與 `access_token` 不存在檢查。S01_4 已新增 `assertNoSessionIssued`，同時檢查 Session Cookie 與其他 Token 欄位。

建議 S01_2 共用該 helper，強化未派發 Session 的驗證。現有實作對未知及停用帳號均在簽發前拒絕，未發現實際派發憑證的情形。

---

## 三、R2 修正逐項核對

| 前輪項目 | 本輪判定 | 實際證據 |
|---|---|---|
| R2-B1 兩票立即生效 | 已落實 | `adapters/httpapi/p2_auth_gate_test.go:1069-1155`，獨立 Gate 第二票由 seller 簽核，檢查 HTTP 200、`active`、簽核數 2。 |
| R2-B2 可信任目標與版本 | 部分落實 | `application/gate/service.go:261-300`，目標存在性、epoch 比對、principal 一致性及不支援類型拒絕均已加入。版本可靠性仍見 R3-B1。 |
| R2-B3 binding 型別 | 已落實原指摘 | `domain/gate/aggregate.go:331-399`，僅付費客戶數允許整數，其餘要求非空字串。`adapters/httpapi/p2_auth_gate_regression_test.go:353-414` 驗證錯誤型別回傳 422 與指定錯誤碼。 |
| R2-B4 多角色 auditor 停用帳號 | 已落實 | `application/authsvc/service.go:329-335`、`adapters/authz/authorizer.go:48-55`，兩層均檢查 auditor。`adapters/httpapi/p2_auth_gate_regression_test.go:830-899` 驗證兩組角色均為 403、目標未停用及 PAT 可用。 |
| R2-S1 作者解析版本上限 | 已落實 | `application/gate/service.go:545-564`，兩段事件搜尋均排除較新版本。`application/gate/service_test.go:145-205` 驗證版本 1 不採用版本 2 作者。 |
| R2-S3 停用與撤銷交易 | 已落實原指摘 | `application/authsvc/service.go:60-63、385-406`，強制注入 TxManager 且一律透過交易執行。`adapters/httpapi/p2_auth_gate_regression_test.go:910-956` 驗證指定撤銷錯誤、停用狀態及 epoch 回復。 |
| R2-S4 STALE 回滾測試 | 已落實 | `application/decision/service_stale_test.go:379-408`、`adapters/httpapi/p2_auth_gate_regression_test.go:794-828`，檢查指定錯誤、第三次寫入、事件數量及節點投影回滾。 |

R2-S2 未列入本輪指定修正清單，另依實際查詢路徑保留為 R3-S2。

## 四、紅燈後測試差異專項審查

本輪直接執行：

```bash
git diff -w a9be353 HEAD -- backend/internal/adapters/httpapi/p2_auth_gate_test.go
git diff --numstat a9be353 HEAD -- backend/internal/adapters/httpapi/p2_auth_gate_test.go
```

均 exit 0。實際差異為新增 264 行、刪除 54 行。

### 4.1 S03_2 兩票立即生效斷言

| 驗證項目 | 紅燈版本 | 本輪受審版本 |
|---|---|---|
| 第一位 bu_owner | pending | pending，另檢查簽核數 1 |
| 同一人重複投票 | 409 或 422 | 409 或 422 |
| 第二位 seller | HTTP 200、active | HTTP 200、active，另檢查簽核數 2 |
| 兩位 bu_owner 但缺 seller | 未涵蓋 | pending，簽核數 2 |
| 第三位 seller | 未涵蓋 | active，簽核數 3 |

具體證據：

- 紅燈版 `a9be353:backend/internal/adapters/httpapi/p2_auth_gate_test.go:883-944`
- 三票路徑 `adapters/httpapi/p2_auth_gate_test.go:961-1067`
- 獨立兩票路徑 `adapters/httpapi/p2_auth_gate_test.go:1069-1155`
- 政策門檻 `policy/gate-signoff-matrix.yaml:175-188`
- 核准規格 `docs/acceptance/stage1-mvp.md:70`

**確認兩票即生效的原始 API 斷言已恢復。** 若正式政策或服務誤將最低票數提高至三票，獨立兩票路徑的 `active` 斷言將失敗。

### 4.2 其餘測試變更

| 變更項目 | 判定 | 證據 |
|---|---|---|
| 測試環境注入交易及服務依賴 | 保留實際服務組裝 | `p2_auth_gate_test.go:252-349` |
| 假目錄載入失敗 | 強化，改為直接終止測試 | `p2_auth_gate_test.go:273-275` |
| S01_1 登入及目錄權限 | 未削弱 | `p2_auth_gate_test.go:445-478` |
| S01_2 移除子測試包裝 | 保留兩組輸入及原有斷言 | `p2_auth_gate_test.go:495-520` |
| S01_3 第二枚 PAT 及明文檢查 | 強化 | `p2_auth_gate_test.go:587-630` |
| S01_4 四種 OIDC 故障 | 強化，新增未派發 Session 檢查 | `p2_auth_gate_test.go:634-701` |
| S03_1 確認後生命週期 | 強化，新增 Active 回應檢查 | `p2_auth_gate_test.go:768-778` |
| S03_2 Gate1 開立及禁止簽核 | 保留並強化 | `p2_auth_gate_test.go:865-945` |
| S03_3 Drop 邊界 | 原始檔完全相同 | `git diff --quiet a9be353 HEAD -- backend/internal/domain/gate/p2_drop_boundary_test.go` exit 0 |

表內 `p2_auth_gate_test.go` 位於 `backend/internal/adapters/httpapi/`。

**專項審查通過。** 完整比對紅燈版本至本輪受審版本後，未發現原有行為斷言遭刪除或削弱。

## 五、BDD Acceptance 完整核對

### 5.1 既有七項

| 項目 | 核對結果 |
|---|---|
| 1. 案例符合實際使用情境 | 七案涵蓋登入、撤權、低風險確認、STALE、高風險簽核及 Drop 邊界。見 `docs/acceptance/stage1-mvp.md:27-41、58-71`。 |
| 2. 關鍵斷言驗證預期 | 指定七案主要斷言已落實，S03_2 已恢復兩票驗證。S01_2 尚有 R3-S4 的補強空間。見第四節及 `domain/gate/p2_drop_boundary_test.go:28-100`。 |
| 3. 紅燈源自尚未實作 | 七案均有失敗紀錄。S03_1、S03_2 在共用認證階段即失敗，無法單獨證明後續業務判定的敏感度。見 5.3。 |
| 4. 規格與核准版本一致 | `git diff --quiet 6195c43 HEAD -- docs/acceptance/stage1-mvp.md` exit 0，規格雜湊符合 `acceptance-approval-v1.md:3-9`。 |
| 5. 資料來源符合測試 | 兩次執行各 10 筆 JSONL 皆為 fake，與清單逐筆相符。本機 PKCE 比對與 RS256 簽發見 `adapters/httpapi/p2_auth_gate_test.go:135-175`，PostgreSQL 及 HTTP 組裝見 `:252-339`。 |
| 6. 測試清單完整 | P2 七案均已登記，逐筆對應唯一 JUnit 測試及資料來源。見 `docs/acceptance/stage1-mvp.tests.md:8-14` 與 5.4 實測。 |
| 7. 紅燈後測試未削弱 | 通過，詳見第四節完整差異審查。 |

### 5.2 新增六項

| 項目 | 核對結果 |
|---|---|
| 1. 核准歷史逐版核對 | 通過。紀錄目錄僅有 v1，`ac_trace.py --verify-chain` exit 0。 |
| 2. 非情境區段未改變判定 | 通過。`git diff --quiet 92c715f HEAD -- docs/acceptance/stage1-mvp.md` exit 0。 |
| 3. 4.6／4.7 完整驗收指令 | `docs/plan/stage1-mvp-plan.md:68-85` 含逐版核對及完整 `--run`，未使用 `--cases`、`--regression` 或改寫結束碼。尚未實際執行。 |
| 4. 跨階段測試未削弱 | `git diff --quiet cddc7f3 HEAD -- backend/internal/adapters/httpapi/p1_eventstore_test.go` exit 0。P2 測試另見第四節。 |
| 5. 既有案例行為未被重新分類 | `acceptance-approval-v1.md:8-9` 記載全部 19 案均為新增，本階段未修改規格。 |
| 6. 核准紀錄來源、歷史及例外 | 紀錄分支為 `workflow-records`，核准檔已追蹤且與 HEAD 一致。歷史僅 `6793dae`、`33e8a91`，自 P1 通過紀錄 `85fd20a` 後檔案差異為空。`acceptance-approval-v1.md:11-15` 無例外。 |

### 5.3 紅燈原始證據

紅燈 commit 為 `a9be35389fdab0da04990b5ed9e8b495110127b0`。

`git show -s --format=%B a9be353` exit 0，包含：

```text
Refs: stage1-mvp-plan-v1
Phase: stage1-mvp-p2
```

`red-p2.md:9-16` 記載底層測試指令 exit 1。

| 案例 | 實際紅燈原因 | `.scratch/ac-runs/c66af09c/go-junit.xml` |
|---|---|---|
| S01_1 | 登入 500，預期 200 | 第 4 行 |
| S01_2 | 未登記及停用帳號均為 500，預期 403 | 第 10、13 行 |
| S01_3 | 建立 PAT 500，預期 201 | 第 17 行 |
| S01_4 | 無效簽章登入 500，預期 401 | 第 21 行 |
| S03_1 | confirm 回傳 500 | 第 25 行 |
| S03_2 | 開立 Gate1 回傳 500 | 第 29 行 |
| S03_3 | `EvaluateDropPolicy` 尚未實作 | 第 32 行 |

另讀取 `a9be353:backend/internal/adapters/httpapi/auth_handler.go:41-54`，當時的認證中介層與登入端點確實直接回傳尚未實作錯誤。

紅燈具備實際未實作依據。S03_1、S03_2 未執行至 STALE 與簽核核心判定，這項證據限制仍須保留。

### 5.4 綠燈與原始測試產物

本輪使用 Python 標準函式庫唯讀解析兩份 JUnit XML、兩份 `data-sources.jsonl`、測試清單及對應測試原始檔，exit 0。

實測輸出：

```text
c66af09c 34 [9, 0, 0] 10 10
7d380705 46 [0, 0, 0] 10 10
```

| 執行目錄 | 測試數 | 失敗 | 錯誤 | 跳過 | 資料來源 | 登記測試 |
|---|---:|---:|---:|---:|---:|---:|
| `c66af09c` | 34 | 9 | 0 | 0 | 10 | 10 |
| `7d380705` | 46 | 0 | 0 | 0 | 10 | 10 |

紅燈 9 筆失敗包含 S01_2 的兩筆子測試。逐筆核對結果符合 P1 三案通過、P2 七案紅燈失敗及本輪綠燈全部通過。

`acceptance-run-p2.md:1-26、42-68` 的受測版本、七案結果及執行目錄與原始產物相符。

**確認七案部分驗收報告有相應原始證據。** 本輪新增的 R3-B1 至 R3-B3 情境未包含於這七案的既有斷言，不能由該報告排除。

## 六、驗證結果

### 6.1 本輪直接執行

| 檢查命令 | 實測結果 |
|---|---|
| `git rev-parse HEAD origin/feat/stage1-mvp origin/feat/stage1-mvp-p2-auth-gate` | exit 0，依序為 `a0302e8`、`92c715f`、`a0302e8`，完整值符合指定版本。 |
| `git merge-base --is-ancestor 92c715f HEAD` | exit 0 |
| `git merge-base --is-ancestor a9be353 HEAD` | exit 0 |
| `git diff --check 92c715f HEAD` | exit 0 |
| `git diff --quiet HEAD` | exit 0 |
| `git status --porcelain --untracked-files=all` | exit 0，無輸出 |
| `git diff --stat 92c715f HEAD` | exit 0，24 個檔案，新增 7,301 行、刪除 23 行 |
| `git diff --numstat a9be353 HEAD -- backend/internal/adapters/httpapi/p2_auth_gate_test.go` | exit 0，新增 264 行、刪除 54 行 |
| `git diff --quiet a9be353 HEAD -- docs/acceptance/stage1-mvp.tests.md` | exit 0 |
| `gofmt -l backend` | exit 0，無輸出 |
| `git hash-object docs/acceptance/stage1-mvp.md` | exit 0，輸出 `460bb5bb1ae9951a887c8eacf29436fa33e394b2` |
| 紀錄 worktree `git ls-files --error-unmatch` | exit 0，核准、紅燈、部分驗收與交接紀錄均已追蹤 |
| 紀錄 worktree `git diff --quiet HEAD`，限定上述四份紀錄 | exit 0 |
| 紀錄 worktree `git diff --quiet 85fd20a HEAD -- acceptance-approval-v1.md` | exit 0 |
| `PYTHONDONTWRITEBYTECODE=1 python3 …/ac_trace.py --verify-chain …/acceptance-approval-v1.md` | exit 0，v1 通過 |
| Python 唯讀解析 JUnit、JSONL、測試清單及 AC-ASSERT | exit 0，結果見 5.4 |

24 個變更檔案均符合 `docs/plan/stage1-mvp-plan.md:94` 的 P2 修改範圍。未發現越界修改 P1 驗收測試或核准規格。

### 6.2 交接紀錄提供的結果

`handoff-p2.md:23-28` 記載：

- `bash scripts/verify-phase.sh` exit 0。
- `go vet ./...` 通過。
- `go test -race -count=1 ./...` 通過。
- `ac_trace.py --run --cases ...` exit 3，指定七案全部通過。
- 底層測試指令 exit 0，JUnit 共 46 筆，無失敗、錯誤或跳過。

本輪已獨立核對部分驗收原始產物及格式檢查。Go vet 與競態檢查結果沿用交接紀錄，未獨立重跑。

`handoff-p2.md:3、15-21` 所稱 R2-B2 已完成，仍須依 R3-B1 補正可信任版本的判定。

## 七、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15-19` 包含 Go 工具及整合測試，會涉及建置快取與資料庫寫入。 |
| `go vet ./...` | 可能建立建置快取及暫存檔，受嚴格唯讀限制。 |
| `go test -race -count=1 ./...` | 涉及編譯產物及 PostgreSQL 測試 schema 建立與清理。 |
| `ac_trace.py --red`、`ac_trace.py --run --cases ...` | 會建立執行目錄及報告，`scripts/run-acceptance-tests.sh:11、22-28` 亦會建立暫存檔與 JUnit。 |
| 完整 19 案驗收 | `handoff-p2.md:27-28` 已揭露 P3–P5 尚未實作，且完整執行涉及寫入。 |
| 真實 Google OIDC 整合 | `docs/acceptance/stage1-mvp.md:38-41` 核准資料計畫採用本機 fake OIDC。 |
| R3-B1 至 R3-B3 實際重現 | 需建立或異動測試資料、執行服務及簽核交易。本輪完成靜態程式路徑與規範交叉查證，未做動態重現。 |
| 真實併發修訂 | `application/gate/service_test.go:145-205` 使用固定事件與投影模擬不同版本，未取得實際 PostgreSQL 併發執行證據。 |
| 最新遠端分支狀態 | 僅核對本機遠端追蹤分支，未執行會更新 Git 狀態的 `git fetch`。 |

## 八、試跑觀察

1. **本輪已恢復遭削弱的驗收斷言。** `acceptance-run-p2.md:42-45` 提供差異範圍，實際逐段比對後確認兩票與三票情境均保留。

2. **部分驗收結束碼使用正確。** `acceptance-run-p2.md:1-14` 與 `handoff-p2.md:26` 均清楚區分七案部分驗收及完整驗收。

3. **版本數值比對需要搭配實際寫入路徑審查。** `application/gate/service.go:272-278` 已有版本比較，但 `adapters/postgres/auth_store.go:144-151` 的授權資料更新未同步更新該版本。現行測試無法辨識此差異。

4. **唯讀環境的系統 Git 會嘗試建立 xcrun 快取。** 初次查詢出現 `Operation not permitted`，後續改用 `/Library/Developer/CommandLineTools/usr/bin/git` 完成核對，未提升權限。另一次核准檔查詢因 shell 萬用字元展開失敗，已改用實際檔名重驗通過。

5. **本輪不符合 3C 前提。** R3-B1 至 R3-B3 仍屬第一層權限或資料正確性缺陷。依草案第 4.4 節第 3 項，應先完成修正、補充回歸測試並重新驗證，再以最新階段分支頂端送審。

審查結論：需修正