# stage1-mvp-p2 第 5 輪獨立審查紀錄

基準 SHA：c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556
受審 SHA：bd9c40668e92cc9a1649d369ff20e2a0d170b4a5

**本輪需修正，共 3 項阻塞、3 項建議。** 第 4 輪指定的 R4-B1、R4-B2、R4-S1、R4-S2 均已落實。但完整審查發現簽核期限、JWT 撤銷版本與跨 BU 停用授權仍有併發一致性缺陷。

七項 P2 部分驗收均有通過證據，紅燈後的既有測試未發現斷言削弱。

本輪依 `git-branch-workflow` 草案第 4.4 節與 `bdd-acceptance` skill 執行完整審查，未採用 3C 確認輪。全程未修改檔案或執行 Git 寫入操作。

以下程式路徑省略 `backend/internal/` 前綴，紀錄檔路徑以 `../ai-sdlc-team-platform-records/stage1-mvp/` 為基準。

## 一、問題清單

### [阻塞] R5-B1｜等待目標鎖期間跨過簽核期限，仍可寫入生效事件

屬第一層規格未達及高風險授權一致性缺陷。

**證據**

- `../ai-sdlc-team-blueprint/docs/03-architecture/gate-authorization-matrix.md:64-66`
- `policy/gate-signoff-matrix.yaml:175-188、231-248`
- `application/gate/service.go:396-410、423-470`
- `domain/gate/aggregate.go:238-245、274-305、356-361`
- `adapters/postgres/gate_repo.go:32-58`

架構矩陣第 66 行要求多人簽核期間超過 `expiry` 時，尚未完成的請求轉入 `expired`。

本輪新增的 `LockTargetForDecision` 確實保護了目標版本，但時間判斷仍採用取得鎖之前的時間。

| 順序 | 簽核交易 A | 其他交易 B |
|---|---|---|
| 1 | | 持有 `audit_chain_head` 鎖 |
| 2 | 第 396 行取得 `now`，尚未到期 | |
| 3 | 第 424 行期限檢查通過 | |
| 4 | 第 427 行等待目標鎖 | 持鎖期間跨過 Gate 到期時間 |
| 5 | | 提交，目標版本未變 |
| 6 | 重新查核版本通過 | |
| 7 | 使用原先的 `decideParams.Now` 執行 `gd.Decide`，寫入 `GateDecisionActivated` | |

已另外查證領域層的防護。`domain/gate/aggregate.go:242-245` 確實再次檢查期限，但傳入的仍是第 396 行取得的時間。`normalizeTime` 只在輸入為零值時重新讀取系統時間，因此無法攔截上述情境。

`adapters/postgres/gate_repo.go:189` 的有效 Gate 查詢雖會排除逾期資料，仍無法避免錯誤的生效事件、`active` 投影及 HTTP 200 回應。

本項為靜態交易時序查證，尚未動態重現。

**要求修正**

- 在取得可能阻塞的鎖後，重新取得決議時間並檢查期限。
- 領域決議、事件時間與投影更新使用一致的決議時間。
- 補充目標版本不變、等待鎖期間跨過期限的回歸測試，驗證 `expired`、HTTP 409、恰好一筆 `GateExpired` 且沒有 `GateDecisionActivated`。
- `role_grant` 路徑亦須考慮取得目錄使用者鎖後，事件寫入仍可能等待全域稽核鏈鎖。

### [阻塞] R5-B2｜JWT 撤銷版本檢查與實際授權資料讀取分離，舊 JWT 可能取得新版權限

屬第一層安全及權限缺陷。

**證據**

- `application/authsvc/service.go:221-262`
- `adapters/postgres/auth_store.go:73-89、139-158、197-217`
- `adapters/httpapi/auth_handler.go:68-85`
- `adapters/httpapi/p2_auth_gate_regression_test.go:968-1069`

R3-B1 已正確處理角色、BU 或群組異動時遞增 `revocation_epoch`。本輪重新查核 JWT 的實際使用路徑，發現版本判斷與使用者資料讀取是兩次獨立查詢。

1. `authenticateJWT` 第 229 行取得 JWT 的 epoch。
2. 第 233 行呼叫 `IsRevoked`，查到目前 epoch 與 JWT 相同。
3. 另一交易更新角色或 BU，將 epoch 從 1 更新為 2 並提交。
4. 第 240 行 `LookupByUserID` 讀到新版使用者資料。
5. 第 247 行僅檢查 `Disabled`，未再核對 JWT 的 epoch。
6. 第 251–261 行直接以新版角色、BU、群組及 epoch 建立 `Principal`。

因此，持有 epoch 1 舊 JWT 的請求，在上述時序下可能取得 epoch 2 才授予的權限。

這項問題無法由 `IsRevoked` 內部既有版本比較排除，因為後續讀取的是另一份資料庫快照。

既有 R3-B1 回歸測試涵蓋目錄異動完成後使用舊版本的情境，未涵蓋此次發現的兩次查詢之間發生異動。

**要求修正**

- 使用同一次目錄查詢取得的 `Disabled`、`RevocationEpoch`、角色及 BU 資料完成授權判斷，或至少在建立 `Principal` 前再核對 `user.RevocationEpoch == epoch`。
- 新增可控制兩次查詢間目錄異動的測試，驗證舊 JWT 回傳 401，且無法取得新增角色或 BU 權限。

### [阻塞] R5-B3｜BU owner 停用使用者前的授權檢查與實際更新未維持交易一致性

屬第一層跨 BU 權限及資料正確性缺陷。

**證據**

- `application/authsvc/service.go:329-406`
- `adapters/postgres/auth_store.go:139-158、174-194`
- `adapters/httpapi/auth_handler.go:64、354-370`
- `adapters/httpapi/p2_auth_gate_regression_test.go:147-192`

現行程式確實有完整的 BU 範圍檢查，既有回歸測試也明確要求僅具有 `bu-alpha` 權限的 owner 不得停用跨 BU 使用者。

問題在於檢查發生在交易開始之前。

| 步驟 | 實際程式行為 |
|---|---|
| 1 | 第 344 行讀取目標使用者，目前只屬於 `bu-alpha`。 |
| 2 | 第 352–383 行通過 BU 範圍與 Authorizer 檢查。 |
| 3 | 另一交易透過 `UpsertUser` 將目標加入 `bu-beta` 並提交。 |
| 4 | 第 403 行才開始停用交易。 |
| 5 | 第 388 行執行 `SetDisabled`，SQL 僅以 `user_id` 為條件。 |
| 6 | 第 396 行撤銷該使用者名下所有 PAT。 |

此時僅有 `bu-alpha` 權限的 owner 已能停用跨 BU 使用者並撤銷其全部 PAT。

`SetDisabled` 確實會遞增 epoch，但沒有以先前核對的 epoch 或 BU 範圍作為更新條件，無法偵測授權資料已經變更。

**要求修正**

- 將目標使用者鎖定、最新 BU 資料讀取、授權判斷及停用操作置於同一交易，或採用具有同等保證的條件更新。
- 保留停用與撤銷 PAT 的交易原子性。
- 新增兩個獨立交易的回歸測試，驗證授權檢查之後目標變成跨 BU 使用者時，不會遭原 BU owner 停用或撤銷 PAT。

## 二、其他建議

### [建議] R5-S1｜併發整合測試的失敗路徑可能永久等待

**證據**

- `adapters/httpapi/p2_auth_gate_regression_test.go:1501-1523、1598-1663、1737-1804`
- `adapters/httpapi/p2_auth_gate_test.go:394-423`
- `testutil/pgtest.go:66-76`

兩支新測試都有相同的同步問題。

- Tx B 若在 `close(lockedCh)` 前失敗，主測試會一直等待 `<-lockedCh`，無法讀取已送入 `txBErrCh` 的錯誤。
- `waitForPgLockOnQuery` 呼叫 `t.Fatalf` 時，Tx B 仍可能阻塞在 `<-proceedCh`。
- HTTP goroutine 呼叫的 `doBearerJSON` 使用 `t.Fatalf`，發生錯誤時可能沒有結果送入 `vote2Ch`。

成功路徑已具備實際通過證據，因此本項列為測試可靠性建議。

建議使用具有期限的 context、同時監聽成功與錯誤的 `select`，並確保失敗清理路徑一定解除 Tx B 的等待。

### [建議] R5-S2｜鎖等待查詢應識別本次測試的交易

**證據**

- `adapters/httpapi/p2_auth_gate_regression_test.go:1501-1523、1648、1789`
- `adapters/postgres/eventstore.go:68-74`
- `adapters/postgres/gate_repo.go:35-50`

目前查詢 `pg_stat_activity` 的條件為相同資料庫、其他 PID、正在等待鎖及 SQL 包含指定表名。

其中 `audit_chain_head` 同時出現在目標鎖定與一般事件寫入 SQL。若同一資料庫有其他測試或服務正在等待相同資料表，可能提前滿足輪詢條件。

建議記錄 Tx B 的 PostgreSQL backend PID，搭配 `pg_blocking_pids` 及實際等待 SQL，確認觀察到的是本次測試所控制的阻塞關係。

本輪另核對了最終 HTTP 回應、投影及事件斷言，現有測試仍具備實質驗證能力。

### [建議] R5-S3｜有效 Gate 查詢仍未綁定目標版本

延續 R4-S3。

**證據**

- `ports/auditstore/store.go:198`
- `adapters/postgres/gate_repo.go:179-202`
- `adapters/httpapi/p2_auth_gate_regression_test.go:548-556`

實測 `rg -n 'FindLatestActiveGate' backend/internal` exit 0，找到介面、實作、測試替身及回歸測試，未找到正式授權消費端。

目前查詢已排除時間逾期的 Gate，但沒有目標版本參數或等價條件。

建議在後續階段使用它作為 `Gate2 active` 等實際授權依據前，一併加入目標版本核對。依目前取得的呼叫證據，尚未形成正式授權繞過路徑，維持建議。

## 三、第 4 輪修正逐項核對

| 項目 | 本輪判定 | 查證結果 |
|---|---|---|
| R4-B1 `problem.go` 越界修改 | 已落實 | `git diff --quiet c3ef5da HEAD -- backend/internal/adapters/httpapi/problem.go` exit 0。專用錯誤結構已移至 `adapters/httpapi/gate_handler.go:189-192、281-297`。 |
| R4-B2 決策節點目標鎖 | 已落實 | `adapters/postgres/gate_repo.go:32-43` 取得全域稽核鏈鎖後，才在 `application/gate/service.go:427-430、690-710` 重讀版本及付費客戶數。 |
| R4-B2 目錄使用者目標鎖 | 已落實 | `adapters/postgres/gate_repo.go:44-58` 鎖定目標使用者列，`application/gate/service.go:712-726` 再核對停用狀態及 epoch。 |
| R4-B2 雙交易併發測試 | 已落實 | `adapters/httpapi/p2_auth_gate_regression_test.go:1532-1688、1690-1829`，最新 JUnit 包含兩支測試且均通過。 |
| R4-S1 三位不同作者身分 | 已落實 | `application/gate/service_test.go:212-287` 與 `adapters/httpapi/p2_auth_gate_regression_test.go:1076-1200` 已分離 Agent 人類 owner、最後修改者及節點 owner。 |
| R4-S2 409 冪等重放 | 已落實 | `adapters/httpapi/p2_auth_gate_regression_test.go:1352-1392、1479-1499` 核對 HTTP 狀態、Content-Type、非空且相同的 ETag、完整回應內容及事件數量。 |
| R4-S3 有效 Gate 目標版本 | 保留建議 | 本輪未列入指定修正範圍，實際查證結果見 R5-S3。 |

### 3.1 R4-B1 修改範圍

實測 `git diff --stat c3ef5da bd9c406`，共 25 個檔案，新增 8,710 行、刪除 24 行。

逐項對照 `docs/plan/stage1-mvp-plan.md:93-94`，25 個檔案均位於 P2 允許範圍。

另外確認：

- `git diff --numstat c3ef5da HEAD -- docs/acceptance/stage1-mvp.tests.md` 輸出 `7 0`，僅追加七筆測試登記。
- `git log -4 --oneline c3ef5da` 顯示 `LockTargetForDecision` 共用契約由整合分支的 `c3ef5da` 提供。
- `git log --oneline c3ef5da..bd9c406` 顯示階段分支透過 `b173ddc` 合併同步整合分支。

未發現本輪受審差異包含越界修改。

### 3.2 R4-B2 交易與鎖序專項審查

本輪另查閱專案實際使用的交易套件，確認鎖定和後續寫入共用交易。

`backend/go.mod:11` 指定 `go-ddd-adapters v0.14.0`。

| 查證位置 | 實際行為 |
|---|---|
| `adapters/httpapi/gate_handler.go:276-299、312-325` | 將交易 context 傳入 `DecideGateTx`。 |
| `application/gate/service.go:140-189` | 冪等鎖定、決議與回應儲存在同一個 `WithinTx`。 |
| `adapters/platform/runtime.go:37-39` | 使用 pgx TxManager。 |
| `~/go/pkg/mod/github.com/slam0504/go-ddd-adapters@v0.14.0/ports/database/pgx/txmanager.go:60-93` | 建立交易、將交易放入 context，回呼成功後才提交。 |
| 同套件 `executor.go:25-30` | context 帶有交易時，`Executor` 回傳該交易。 |
| `adapters/postgres/eventstore.go:28、53-74、88-94` | 事件寫入取得相同的 `global` 稽核鏈鎖，並檢查預期版本。 |

**實際查得的鎖定順序**

| 路徑 | 鎖定與寫入順序 |
|---|---|
| 決策節點核准 | `audit_chain_head` → 重讀目標 → 同交易再次取得稽核鏈鎖 → Gate 投影 |
| `role_grant` 核准 | `directory_users` → 重讀目標 → `audit_chain_head` → Gate 投影 |
| 決策節點修訂 | `audit_chain_head` → 節點投影 → 下游事件與投影 |
| 目錄使用者異動 | `directory_users` → 更新角色、BU 或停用狀態 |

節點修訂的證據為 `application/decision/service.go:354-380、432-440、546-551`，目錄更新的證據為 `adapters/postgres/auth_store.go:139-187`。

在上述實際程式路徑中，未發現先取得投影寫入鎖再反向等待稽核鏈鎖，或持有稽核鏈鎖再反向更新目錄使用者的相反鎖序。

**R4-B2 原本的目標版本併發窗口已修正。** 目前證據支持所查核路徑的鎖序一致性。由於本輪未執行動態壓力測試，無法將此結果擴張為所有交易組合均已證明零死結。

R5-B1 為等待鎖期間的期限判斷問題，與 R4-B2 已修正的目標版本一致性分開判定。

### 3.3 雙交易測試的實質驗證能力

兩支測試均使用獨立 TxManager 交易、實際 HTTP 請求及 PostgreSQL。

| 驗證項目 | 決策節點 | `role_grant` |
|---|---|---|
| Tx B 取得鎖 | `:1604-1613` | `:1743-1753` |
| Tx A 送出第二票 | `:1636-1646` | `:1777-1787` |
| 觀察鎖等待 | `:1648-1655` | `:1789-1796` |
| Tx B 更新目標 | `:1615-1629` | `:1755-1770` |
| 等待提交結果 | `:1657-1661` | `:1798-1802` |
| HTTP 409 與錯誤內容 | `:1663-1677` | `:1804-1818` |
| 投影及事件數量 | `:1679-1688` | `:1820-1829` |

以上行號均位於 `adapters/httpapi/p2_auth_gate_regression_test.go`。

`assertGateExpiredOnlyOnce` 在同檔 `:1479-1499` 直接讀取事件串流，要求 `GateExpired` 恰好一筆，且不得出現 `GateDecisionActivated`。

未發現以 mock 取代本次核心交易行為的情況。

## 四、BDD Acceptance 完整核對

### 4.1 七項案例與關鍵斷言

規格來源為 `docs/acceptance/stage1-mvp.md:38-41、69-71`。

以下簡稱 `p2_auth_gate_test.go` 為 HTTP 驗收測試檔，位於 `adapters/httpapi/`。

| 案例 | 查證結果 | 關鍵斷言 |
|---|---|---|
| S01_1 | 有實質驗證 | `p2_auth_gate_test.go:445-478`，登入 200、有效 JWT、`/me` 使用者及角色、BU、群組。 |
| S01_2 | 有實質驗證 | `:495-520、635-651`，未登記及停用帳號 403、問題回應格式、不派發 Session。 |
| S01_3 | 有實質驗證 | `:543-631`，PAT 明文、SHA-256 雜湊、owner、撤銷、清單不洩漏明文、停用後 PAT 與 JWT 均為 401。 |
| S01_4 | 有實質驗證 | `:669-702`，無效簽章、未驗證信箱、JWKS 500 及逾時，並檢查未派發 Session。 |
| S03_1 | 有實質驗證 | `:769-823`，seller 確認後 `Active`，上游修訂使下游轉為 `Stale` 並附原因。 |
| S03_2 | 有實質驗證 | `:880-945、995-1155`，禁止身分、重複簽核、缺 seller、兩票立即生效及三票路徑。 |
| S03_3 | 有實質驗證 | `domain/gate/p2_drop_boundary_test.go:28-100`，0 與 1 位付費客戶的邊界、領域錯誤碼及狀態不變。 |

S03_3 的領域違規對應 HTTP 422，另查得 `adapters/httpapi/problem.go:106-116` 將 `ddd.RuleViolation` 映射為 `StatusUnprocessableEntity`。

### 4.2 紅燈證據

紅燈 commit 為 `a9be35389fdab0da04990b5ed9e8b495110127b0`。

實測 `git show -s --format=%B a9be353`，末段包含：

```text
Refs: stage1-mvp-plan-v1
Phase: stage1-mvp-p2
```

`red-p2.md:9-16` 記載底層測試指令 exit 1。

本輪直接讀取 `.scratch/ac-runs/c66af09c/go-junit.xml`。

| 案例 | 紅燈實際原因 | XML 行號 |
|---|---|---|
| S01_1 | 登入 500，預期 200 | 4 |
| S01_2 | 未登記及停用帳號均回傳 500，預期 403 | 10、13 |
| S01_3 | 核發 PAT 回傳 500，預期 201 | 17 |
| S01_4 | 無效簽章登入回傳 500，預期 401 | 21 |
| S03_1 | confirm 回傳 500 | 25 |
| S03_2 | 開立 Gate1 回傳 500 | 29 |
| S03_3 | `EvaluateDropPolicy` 回傳 `not implemented` | 32 |

另讀取 `a9be353:backend/internal/adapters/httpapi/auth_handler.go:41-54`，確認當時認證中介層、登入與回呼尚未實作。

紅燈具有未實作行為的實際依據。S03_1、S03_2 當時已在共同認證階段失敗，單憑該次紅燈無法證明後續領域斷言的辨識能力，本輪另行核對了受審版本的測試程式碼。

### 4.3 紅燈後測試差異

實測以下檢查。

```bash
git diff --name-status a9be353 HEAD -- '*test.go'
git diff --stat a9be353 HEAD -- '*test.go'
git diff -w a9be353 HEAD -- '*p2_auth_gate_test.go'
```

| 項目 | 實測結果 |
|---|---:|
| 有差異的測試檔 | 7 |
| 新增測試檔 | 6 |
| 修改既有測試檔 | 1 |
| 新增行數 | 3,298 |
| 刪除行數 | 54 |

既有測試檔刪除內容包含原本 seller 第二票生效的程式區塊，因此另行核對重排後的測試。

- `p2_auth_gate_test.go:1107-1117` 保留第一票 `pending` 及簽核人數 1。
- `:1132` 驗證重複簽核遭拒。
- `:1142-1155` 驗證 seller 第二票立即轉為 `active`，且簽核人數恰好 2。
- `:1035-1045` 另驗證兩位 BU owner 仍缺 seller。
- `:1061-1071` 驗證第三位 seller 加入後生效。

另實測：

| 命令 | 結果 |
|---|---|
| `git diff --quiet a9be353 HEAD -- docs/acceptance/stage1-mvp.tests.md backend/internal/domain/gate/p2_drop_boundary_test.go` | exit 0 |
| `git diff --quiet cddc7f3 HEAD -- backend/internal/adapters/httpapi/p1_eventstore_test.go` | exit 0 |

**紅燈後測試差異專項審查通過。** 未發現既有驗收斷言被削弱、刪除或以不相關測試替代。

### 4.4 測試清單、資料來源及原始產物

本輪使用 Python 標準函式庫唯讀解析 JUnit XML、`data-sources.jsonl`、測試清單及 Go 測試原始檔，程序 exit 0。

檢查包含：

- 10 筆清單登記與實際 `TestS1MVP_*` 測試名稱集合一致。
- 每筆登記均有唯一對應的 JUnit 測試。
- 每個案例均存在對應的 `AC-ASSERT`。
- 每份 JSONL 均有 10 筆資料，案例、測試識別及 `fake` 模式逐筆符合。
- 紅燈的 P2 七案均失敗，P1 三案未失敗。
- 最新部分驗收的 P1、P2 登記案例均通過。

實測原始產物如下。

| 執行目錄 | 測試數 | 失敗 | 錯誤 | 跳過 | 資料來源筆數 |
|---|---:|---:|---:|---:|---:|
| `c66af09c` | 34 | 9 | 0 | 0 | 10 |
| `be24c266` | 54 | 0 | 0 | 0 | 10 |

紅燈的 9 筆失敗包含 S01_2 的兩筆子測試。

最新 JUnit 確實包含以下兩支新增測試，且沒有失敗、錯誤或跳過：

```text
TestP2_R4B2_ConcurrentDecisionNodeDriftSerializedByLock
TestP2_R4B2_ConcurrentRoleGrantDriftSerializedByLock
```

資料模式查證依據為 `adapters/httpapi/p2_auth_gate_test.go:252-349`。測試使用本機 fake OIDC、實際 PostgreSQL repository、交易管理器、JWT 驗證器、HTTP handler 及政策矩陣。

`domain/gate/p2_drop_boundary_test.go:16-100` 則直接使用領域物件，符合該案核准的資料計畫。

### 4.5 核准歷史與 BDD v5 新增六項

| 核對項目 | 結果與證據 |
|---|---|
| 全部核准版本逐版核對 | 紀錄目錄只有 `acceptance-approval-v1.md`。`ac_trace.py --verify-chain` exit 0，輸出 v1 通過。 |
| 非情境區段是否改變判定 | `git diff --quiet 6195c43 HEAD -- docs/acceptance/stage1-mvp.md` exit 0，整份規格未變。 |
| 4.6／4.7 驗證指令 | `docs/plan/stage1-mvp-plan.md:68-85` 包含逐版核對及完整 `--run`，未帶 `--cases`、`--regression` 或改寫結束碼。 |
| 跨階段測試差異 | P1 測試與 `cddc7f3` 相同，P2 差異詳見第四節。 |
| 既有案例分類 | `acceptance-approval-v1.md:8-9` 記載 19 案均為新增，未發現此次規格修改或重新分類。 |
| 核准來源、歷史與例外 | 紀錄分支為 `workflow-records`，核准檔已追蹤且與 HEAD 一致。歷史為 `6793dae`、`33e8a91`，自 `85fd20a` 後無新修改。`acceptance-approval-v1.md:11-15` 無核准例外。 |

實測規格雜湊：

```text
460bb5bb1ae9951a887c8eacf29436fa33e394b2
```

符合 `acceptance-approval-v1.md:3-9`、`red-p2.md:13-16` 與 `acceptance-run-p2.md:15-18`。

## 五、驗證結果

### 5.1 本輪獨立執行

| 檢查命令 | 實測結果 |
|---|---|
| `git rev-parse HEAD origin/feat/stage1-mvp origin/feat/stage1-mvp-p2-auth-gate` | exit 0，依序為 `bd9c406`、`c3ef5da`、`bd9c406`，完整值符合指定版本。 |
| `git merge-base --is-ancestor c3ef5da HEAD` | exit 0 |
| `git merge-base --is-ancestor a9be353 HEAD` | exit 0 |
| `git merge-base --is-ancestor stage1-mvp-base-v3 HEAD` | exit 0 |
| `git rev-parse stage1-mvp-base-v3^{}` | `0d2384f`，符合交接紀錄。 |
| `git diff --check c3ef5da bd9c406` | exit 0 |
| `git diff --quiet HEAD` | exit 0 |
| `git status --porcelain --untracked-files=all` | exit 0，無輸出 |
| `git diff --quiet c3ef5da HEAD -- backend/internal/adapters/httpapi/problem.go` | exit 0 |
| `git diff --stat c3ef5da bd9c406` | 25 個檔案，新增 8,710 行、刪除 24 行。 |
| `gofmt -l backend` | exit 0，無輸出 |
| 紀錄 worktree `git ls-files --error-unmatch` 與 `git diff --quiet HEAD` | 串接 exit 0，核准、紅燈、部分驗收及交接紀錄均已追蹤且與 HEAD 一致。 |
| 紀錄 worktree `git log --oneline 85fd20a..HEAD -- acceptance-approval-v1.md` | exit 0，無輸出 |
| `PYTHONDONTWRITEBYTECODE=1 python3 …/ac_trace.py --verify-chain …/acceptance-approval-v1.md` | exit 0，v1 通過 |
| Python 唯讀核對 JUnit、JSONL、測試清單與 AC-ASSERT | exit 0，結果見 4.4。 |

### 5.2 交接紀錄提供的結果

`handoff-p2.md:24-31` 記載：

| 項目 | 交接結果 | 本輪核對程度 |
|---|---|---|
| `bash scripts/verify-phase.sh` | exit 0 | 已讀腳本與交接紀錄，未重跑。 |
| `gofmt -l backend` | 無輸出 | 本輪獨立重跑通過。 |
| `go vet ./...` | 通過 | 未獨立重跑。 |
| `go test -race -count=1 ./...` | 通過 | 未獨立重跑。 |
| `ac_trace.py --run --cases ...` | exit 3，七案通過 | 已核對報告及原始產物。 |
| 底層測試指令 | exit 0 | `acceptance-run-p2.md:11-15`。 |
| JUnit | 54 筆，零失敗、錯誤及跳過 | 本輪獨立解析確認。 |

`acceptance-run-p2.md:1-26` 的受測版本、七案結果、執行目錄及規格雜湊均符合交接紀錄。

### 5.3 階段完成條件

| 完成條件 | 判定 |
|---|---|
| P2 紅燈證據 | 通過，見 `red-p2.md:9-16` 及本紀錄 4.2。 |
| S01_1 至 S01_4 | 部分驗收通過，見 `acceptance-run-p2.md:9-15` 及本紀錄 4.4。 |
| S03_1 至 S03_3 | 部分驗收通過，證據同上。 |
| 紅燈後既有測試未削弱 | 通過，見本紀錄 4.3。 |
| P2 允許修改範圍 | 通過，見 `docs/plan/stage1-mvp-plan.md:94` 及本紀錄 3.1。 |
| R4 指定修正 | 已落實，見本紀錄第三節。 |
| 高風險簽核期限一致性 | 未通過，見 R5-B1。 |
| JWT 撤銷及授權一致性 | 未通過，見 R5-B2。 |
| 跨 BU 停用授權一致性 | 未通過，見 R5-B3。 |
| 交接紀錄版本 | 符合，見 `handoff-p2.md:3、11-12` 及本輪版本核對結果。 |

## 六、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15-19` 會執行 Go 工具及整合測試，涉及快取、暫存檔與資料庫寫入。 |
| `go vet ./...` | 可能建立建置快取與暫存檔，受嚴格唯讀限制。 |
| `go test -race -count=1 ./...` | 涉及編譯產物及 PostgreSQL 測試 schema 建立與清理。 |
| `ac_trace.py --red`、`ac_trace.py --run --cases ...` | 會建立測試執行目錄、JUnit 與驗收產物。 |
| 完整 19 案驗收 | `handoff-p2.md:30-31` 已揭露 P3–P5 尚未實作，且完整執行涉及寫入。 |
| R4-B2 併發測試獨立重跑及死結壓力測試 | 需要 PostgreSQL 交易、資料異動及測試環境建立。本輪完成程式、鎖序及既有 JUnit 證據查核。 |
| R5-B1 至 R5-B3 動態重現 | 需要控制交易交錯、期限或目錄資料變更。本輪依實際程式與 SQL 路徑判定。 |
| 真實 Google OIDC 串接 | `docs/acceptance/stage1-mvp.md:38-41` 核准資料計畫採本機 fake OIDC。 |
| 即時遠端分支狀態 | 僅核對本機遠端追蹤分支，未執行會更新 Git 狀態的 `git fetch`。 |

## 七、試跑觀察

1. **部分驗收結束碼使用正確。** `handoff-p2.md:29` 記載部分驗收工具 exit 3，`acceptance-run-p2.md:14` 記載底層測試指令 exit 0，兩者符合 BDD skill 的部分驗收定義。

2. **受審版本已同步共用契約。** `git log --oneline c3ef5da..bd9c406` 顯示透過 `b173ddc` 同步整合分支，且 `problem.go` 已無差異。前輪越界問題可以關閉。

3. **併發目標異動測試已有實質進展。** 最新 JUnit 從前輪記載的 52 筆增加至本輪實測的 54 筆，新增兩支目標鎖測試均通過。等待鎖期間跨過簽核期限仍須獨立驗證。

4. **系統 Git 的唯讀環境限制。** 初次查詢時系統 Git 嘗試建立 xcrun 快取，遭沙箱拒絕。後續改用 `/Library/Developer/CommandLineTools/usr/bin/git` 並設定 `GIT_OPTIONAL_LOCKS=0` 完成核對，未提升權限。

5. **本輪仍有第一層硬阻塞。** R5-B1 至 R5-B3 涉及簽核及權限一致性，依草案第 4.4 節第 3 項，須修正並重新驗證後，以最新階段分支頂端送審。目前不符合 3C 確認輪前提，不應進入 4.5 合併。

審查結論：需修正