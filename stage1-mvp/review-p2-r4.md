# stage1-mvp-p2 第 4 輪獨立審查紀錄

基準 SHA：92c715fcbdc62337a65131efcbf2161486dc0368
受審 SHA：a5873b8d03683ae7c9001f5a971a98c240686a49

**本輪需修正，共 2 項阻塞、3 項建議。** R3-B1、R3-B2、R3-S1、R3-S3、R3-S4 已落實。R3-B3 已處理兩次簽核之間完成的目標異動，但簽核交易內仍存在併發更新風險。另發現一項超出 P2 核准修改範圍的變更。

紅燈後測試差異專項審查通過，未發現既有斷言遭削弱。

本輪依 `git-branch-workflow` 草案第 4.4 節與 `bdd-acceptance` skill 執行完整第 4 輪審查，未採用 3C 確認輪的縮限範圍。全程未修改檔案或執行 Git 寫入操作。

以下程式路徑省略 `backend/internal/` 前綴，紀錄檔路徑以 `../ai-sdlc-team-platform-records/stage1-mvp/` 為基準。

## 一、問題清單

### [阻塞] R4-B1｜修改 `problem.go` 超出 P2 核准範圍

屬草案第 4.4 節第一層越界修改。

**證據**

- `docs/plan/stage1-mvp-plan.md:93-94`
- `adapters/httpapi/problem.go:27-39`
- `adapters/httpapi/gate_handler.go:276-290`
- `handoff-p2.md:7、18`

規劃書第 93 行明列 `adapters/httpapi/problem.go` 為 P1 可修改檔案。第 94 行的 P2 範圍允許 HTTP adapter 修改 `auth*.go`、`gate*.go`、`decision_handler.go` 與 `p2_*_test.go`，未包含 `problem.go`。

實測 `git diff 92c715f HEAD -- backend/internal/adapters/httpapi/problem.go` exit 0，確認新增以下欄位。

```go
GateState string `json:"gate_state,omitempty"`
```

該欄位供 Gate 目標異動時的 HTTP 409 回應使用。交接紀錄已揭露修改，但本輪查閱的規劃書、交接紀錄及試跑紀錄未提供擴大 P2 修改範圍的核准依據。

**要求修正**

可在 P2 允許修改的 `gate_handler.go` 內，以專用錯誤回應結構嵌入 `ProblemDetails` 並附加 `gate_state`，還原 `problem.go` 的變更。若確定共用錯誤契約需要擴充，應由整合者處理並留下範圍調整依據。

### [阻塞] R4-B2｜Gate 重驗目標後至簽核寫入前仍存在併發異動窗口

對應 R3-B3，屬第一層高風險授權及資料正確性缺陷。

**證據**

- `../ai-sdlc-team-blueprint/docs/03-architecture/gate-authorization-matrix.md:64-66`
- `application/gate/service.go:140-179、423-467、681-723、816-822`
- `adapters/postgres/decision_repo.go:179-198`
- `adapters/postgres/auth_store.go:73-89、139-159`
- `adapters/postgres/eventstore.go:68-94、529-535`
- `adapters/platform/runtime.go:37-39`
- `adapters/httpapi/p2_auth_gate_regression_test.go:1286-1309`

本輪確實新增 `checkGateTargetDrift`，在簽核交易內重讀決策節點版本、付費客戶數或目錄使用者版本。對於第二票送出前已完成的上游修訂，新的處理方式符合前輪要求。

但實際查閱 PostgreSQL 路徑後，仍有以下問題。

1. `GetNode` 與 `LookupByUserID` 均採一般 `SELECT`，沒有鎖定目標資料列。
2. `LockScope` 的鎖定範圍由使用者、BU、操作及冪等鍵組成，無法使不同操作的上游修訂與 Gate 簽核互斥。
3. `audit_chain_head` 的 `FOR UPDATE` 在事件寫入時才取得，晚於目標重驗。
4. `appendGateEvents` 傳入事件儲存層的版本條件僅綁定 Gate 本身，未包含目標節點版本或目錄使用者版本。

因此，現行程式允許下列交易順序。

| 順序 | 簽核交易 A | 上游修訂交易 B |
|---|---|---|
| 1 | 第二票讀到目標版本 1，重驗通過 | |
| 2 | | 將目標更新為版本 2，完成提交 |
| 3 | `gd.Decide` 達到簽核門檻 | |
| 4 | 寫入 Gate 生效事件及 `active` 投影 | |

即使事件寫入時取得全域稽核鏈鎖，步驟 2 已完成，後續也沒有再次核對目標版本。

`role_grant` 同樣存在目錄使用者於重驗後被停用或變更角色的窗口。

本項為靜態交易路徑查證，尚未動態重現併發時序。

**要求修正**

- 使目標版本核對與 Gate 生效寫入具備交易上的一致性保證，並涵蓋決策節點與目錄使用者兩種目標。
- 若採資料列鎖定，須一併核對既有事件寫入順序，避免引入死結。
- 補充使用兩個獨立 PostgreSQL 交易的併發整合測試，控制目標重驗與 Gate 寫入之間的執行順序，驗證舊版本不會取得有效簽核。

## 二、其他建議

### [建議] R4-S1｜雙作者回歸測試應區分原始提案作者與節點 owner

**證據**

- `application/gate/service.go:615-643、662-670`
- `application/gate/service_test.go:208-279`
- `adapters/httpapi/p2_auth_gate_regression_test.go:1081-1117、1148-1179`

目前單元測試中的 Agent 人類 owner 為 `usr-human-a`，節點 `OwnerUserID` 也是 `usr-human-a`。回歸測試中的原始作者與節點 owner 同樣是 `usr-alpha-builder`。

由於 `ResolveExcludedAuthors` 另外會加入節點 owner，即使日後移除原始提案事件的解析，這兩組測試仍可能通過。

本輪已讀取實作，確認目前確實解析原始提案事件，因此不將此測試辨識能力不足判為現存權限缺陷。

建議將原始作者、最後修改者、節點 owner 設為不同使用者，單獨驗證 Agent 人類 owner 的排除效果。

### [建議] R4-S2｜409 冪等重放測試應核對完整回應與事件數量

**證據**

- `adapters/httpapi/p2_auth_gate_regression_test.go:1311-1365`
- `application/gate/service.go:145-160`
- `adapters/httpapi/decision_handler.go:606-615`

首次目標異動回應已有 HTTP 409、Content-Type 與問題內容檢查。重放測試在第 1333 行只判斷 HTTP 409。

若後續改動使重放回應變成另一種 409，例如版本衝突，現有重放斷言仍可能通過。

建議核對首次與重放的回應內容、ETag、Content-Type，並確認 `GateExpired` 恰好寫入一次。

### [建議] R4-S3｜有效 Gate 查詢仍缺少目標版本條件

延續 R3-S2。

**證據**

- `ports/auditstore/store.go:197`
- `adapters/postgres/gate_repo.go:143-158`
- `adapters/httpapi/p2_auth_gate_regression_test.go:545-553`

實測 `rg -n 'FindLatestActiveGate' backend` exit 0，目前找到介面、實作、測試替身及回歸測試，未找到正式授權消費端。

查詢已排除逾期 Gate，但契約仍沒有目標版本參數。建議在後續使用這個查詢作為實際授權依據前補齊版本約束。

## 三、R3 修正逐項核對

| 前輪項目 | 本輪判定 | 查證結果 |
|---|---|---|
| R3-B1 授權資料異動版本 | 已落實 | `adapters/postgres/auth_store.go:144-158` 使用 `IS DISTINCT FROM` 比對角色、BU、群組，並於停用時遞增版本。`adapters/httpapi/p2_auth_gate_regression_test.go:968-1069` 驗證無異動重寫、角色變更、BU 變更、舊版本 409 與新版本 201。 |
| R3-B2 原始作者與最後修改者 | 已落實 | `application/gate/service.go:615-678、760-765` 解析原始作者、版本範圍內最後修改者及 Agent 人類 owner。`domain/gate/aggregate.go:216-225` 執行排除。HTTP 層於 `adapters/httpapi/gate_handler.go:212-238` 在冪等查詢前檢查。測試辨識能力另見 R4-S1。 |
| R3-B3 簽核時重驗目標 | 部分落實 | `application/gate/service.go:423-452、681-723` 已重新讀取目標，異動時轉為 `expired`。`adapters/httpapi/p2_auth_gate_regression_test.go:1286-1425` 涵蓋兩次投票之間完成的目標異動。交易內併發風險見 R4-B2。 |
| R3-S1 binding 鍵名 | 已落實 | `domain/gate/aggregate.go:370-381`、`adapters/httpapi/gate_handler.go:361-362` 均拒絕前後空白。`adapters/httpapi/p2_auth_gate_regression_test.go:1428-1449` 驗證 422 與 `INVALID_BINDING_KEY`。 |
| R3-S3 auditor 低風險確認 | 已落實 | `adapters/authz/authorizer.go:90-100` 在 seller 放行前排除 auditor。`adapters/authz/authorizer_test.go:14-41` 驗證 auditor、auditor 加 seller、Agent 加 seller 及單獨 seller。 |
| R3-S4 未派發 Session | 已落實 | `adapters/httpapi/p2_auth_gate_test.go:495-520、635-651` 保留原 403、Content-Type、`access_token` 斷言，加入 Session Cookie 與其他 Token 欄位檢查。 |

R3-S2 未列入本輪指定修正清單，依實際程式路徑保留為 R4-S3。

## 四、紅燈後測試差異專項審查

### 4.1 差異範圍

本輪直接執行以下唯讀檢查。

```bash
git diff --name-status a9be353 HEAD -- '*test.go'
git diff --stat a9be353 HEAD -- '*test.go'
git diff -w a9be353 HEAD -- backend/internal/adapters/httpapi/p2_auth_gate_test.go
git diff --numstat a9be353 HEAD -- backend/internal/adapters/httpapi/p2_auth_gate_test.go
```

均 exit 0。

| 項目 | 實測結果 |
|---|---|
| 紅燈後有差異的測試檔 | 7 個 |
| 新增測試檔 | 6 個 |
| 修改既有測試檔 | 1 個 |
| 既有 `p2_auth_gate_test.go` | 新增 265 行、刪除 54 行 |
| 全部測試檔差異 | 新增 2,911 行、刪除 54 行 |

### 4.2 既有斷言比對

以下 `p2_auth_gate_test.go` 位於 `adapters/httpapi/`。

| 案例 | 判定 | 受審版本證據 |
|---|---|---|
| S01_1 | 保留 | `p2_auth_gate_test.go:445-478`，登入 200、有效 Token、`/me` 使用者、角色、BU、群組。 |
| S01_2 | 強化 | `:495-520、635-651`，兩組拒絕案例仍保留，另檢查未派發 Session。 |
| S01_3 | 強化 | `:543-630`，保留 PAT 雜湊、owner 綁定、撤銷與停用 401，補上第二枚 PAT 停用前可用及清單不洩漏明文。 |
| S01_4 | 強化 | `:669-702`，保留簽章錯誤、未驗證信箱、JWKS 500 與逾時，補上未派發 Session。 |
| S03_1 | 強化 | `:769-778、821-823`，補上確認後 `Active`，保留下游 `Stale` 與原因檢查。 |
| S03_2 | 保留並強化 | `:880-945、995-1155`，保留四種禁止簽核及兩票立即生效，另驗證兩位 BU owner 仍缺 seller。 |
| S03_3 | 完全相同 | `git diff --quiet a9be353 HEAD -- backend/internal/domain/gate/p2_drop_boundary_test.go` exit 0。 |

### 4.3 S03_2 兩票生效斷言

紅燈版原有的 seller 第二票生效程式區塊確實出現在刪除差異中，因此另外核對後續新增的獨立 Gate 測試。

| 驗證項目 | 受審版本證據 |
|---|---|
| 第一票 `bu_owner` 後維持 `pending`，簽核數 1 | `p2_auth_gate_test.go:1107-1117` |
| 同一人重複簽核遭拒 | `:1132` |
| 第二票 seller 回傳 HTTP 200 | `:1142-1145` |
| 第二票立即轉為 `active` | `:1150-1152` |
| 生效時簽核數恰好為 2 | `:1153-1155` |
| 另一路徑兩位 `bu_owner` 仍維持 `pending` | `:1035-1045` |
| 第三位 seller 加入後轉為 `active` | `:1061-1071` |

對照 `docs/acceptance/stage1-mvp.md:70` 及 `policy/gate-signoff-matrix.yaml:175-188`，原有兩票生效要求仍有獨立斷言。

**專項審查通過。** 本輪未發現紅燈後的既有驗收行為斷言遭刪除或削弱。

## 五、BDD Acceptance 完整核對

### 5.1 既有七項

| 項目 | 核對結果 |
|---|---|
| 案例對應實際使用情境 | 七案涵蓋登入、撤權、低風險確認、下游失效、高風險簽核及 Drop 邊界。見 `docs/acceptance/stage1-mvp.md:38-41、69-71`。 |
| 關鍵斷言驗證預期 | 七案主要行為均有對應斷言，詳見第四節。新增回歸測試仍有 R4-S1、R4-S2 所述補強空間。 |
| 紅燈失敗原因 | 七案均可追溯至未實作行為。S03_1、S03_2 的紅燈停在共用認證階段，限制詳見 5.3。 |
| 規格與核准版本 | `git diff --quiet 6195c43 HEAD -- docs/acceptance/stage1-mvp.md` exit 0，規格雜湊符合 `acceptance-approval-v1.md:3-9`。 |
| 資料來源宣告 | 兩份 JSONL 各 10 筆，均為 fake，逐筆符合測試清單。HTTP、PostgreSQL 與 Gate 服務組裝見 `adapters/httpapi/p2_auth_gate_test.go:252-349`。 |
| 測試清單完整性 | `docs/acceptance/stage1-mvp.tests.md:5-14` 的現有 10 筆登記均能對應原始檔、唯一 JUnit 測試、案例 ID 與關鍵斷言。 |
| 紅燈後修改未削弱斷言 | 通過，詳見第四節。 |

### 5.2 新增六項

| 項目 | 核對結果 |
|---|---|
| 核准歷史逐版核對 | 紀錄目錄僅有 `acceptance-approval-v1.md`，`ac_trace.py --verify-chain` exit 0。 |
| 非情境區段未改變判定 | `git diff --quiet 92c715f HEAD -- docs/acceptance/stage1-mvp.md` exit 0。 |
| 4.6／4.7 完整驗收指令 | `docs/plan/stage1-mvp-plan.md:68-85` 包含逐版核對及完整 `--run`，沒有 `--cases`、`--regression` 或改寫結束碼。尚未執行完整驗收。 |
| 跨階段測試未削弱 | `git diff --quiet cddc7f3 HEAD -- backend/internal/adapters/httpapi/p1_eventstore_test.go` exit 0。P2 詳見第四節。 |
| 既有案例行為分類 | `acceptance-approval-v1.md:8-9` 記載 19 案均為新增，本階段沒有修改規格或重新分類案例。 |
| 核准紀錄來源、歷史與例外 | 紀錄分支為 `workflow-records`，核准檔已追蹤且與 HEAD 一致。歷史僅 `6793dae`、`33e8a91`，自 `85fd20a` 後無新修改。`acceptance-approval-v1.md:11-15` 無核准例外。 |

### 5.3 紅燈原始證據

紅燈 commit 為 `a9be35389fdab0da04990b5ed9e8b495110127b0`。

`git show -s --format=%B a9be353` exit 0，末段包含以下 trailer。

```text
Refs: stage1-mvp-plan-v1
Phase: stage1-mvp-p2
```

`red-p2.md:9-16` 記載底層測試指令 exit 1。

| 案例 | 實際失敗原因 | `.scratch/ac-runs/c66af09c/go-junit.xml` |
|---|---|---|
| S01_1 | 登入 500，預期 200 | 第 4 行 |
| S01_2 | 未登記及停用帳號均為 500，預期 403 | 第 10、13 行 |
| S01_3 | 建立 PAT 500，預期 201 | 第 17 行 |
| S01_4 | 無效簽章登入 500，預期 401 | 第 21 行 |
| S03_1 | confirm 回傳 500 | 第 25 行 |
| S03_2 | 開立 Gate1 回傳 500 | 第 29 行 |
| S03_3 | `EvaluateDropPolicy` 尚未實作 | 第 32 行 |

另實際讀取 `a9be353:backend/internal/adapters/httpapi/auth_handler.go:41-54`，當時認證中介層及登入端點確實直接回傳 `not implemented`。

紅燈具有未實作依據。S03_1 與 S03_2 在認證階段已失敗，無法單憑當次紅燈證明後續 STALE、職責分離與簽核門檻的測試辨識能力。

### 5.4 綠燈與原始測試產物

本輪以 Python 標準函式庫唯讀解析 JUnit XML、JSONL、測試清單及測試原始檔。檢查程式確認每個登記測試具有唯一對應結果、符合資料模式，且 P1、P2 的紅綠燈狀態符合預期。exit 0。

實測輸出如下。

```text
c66af09c 34 [9, 0, 0] 10 []
55d106cd 52 [0, 0, 0] 10 [
  TestP2_R3B1_UpsertUserDirectoryChangeBumpsRevocationEpoch,
  TestP2_R3B2_GateSoDExcludesOriginalProposerAndLastModifier,
  TestP2_R3B3_DecideGateTargetDriftExpiresGateAndReturns409
]
```

| 執行目錄 | 測試數 | 失敗 | 錯誤 | 跳過 | 資料來源 |
|---|---:|---:|---:|---:|---:|
| `c66af09c` | 34 | 9 | 0 | 0 | 10 |
| `55d106cd` | 52 | 0 | 0 | 0 | 10 |

紅燈 9 筆失敗包含 S01_2 的兩筆子測試。最新綠燈產物包含 R3-B1、R3-B2、R3-B3 三支新增回歸測試。

`acceptance-run-p2.md:1-26` 的受測版本、七案結果、測試指令結束碼與執行目錄均符合原始產物。

**七案部分驗收有相應原始證據。** 現有測試未涵蓋 R4-B2 所述交易內併發時序。

## 六、驗證結果

### 6.1 本輪獨立執行

| 檢查命令 | 實測結果 |
|---|---|
| `git rev-parse HEAD origin/feat/stage1-mvp origin/feat/stage1-mvp-p2-auth-gate` | exit 0，依序為 `a5873b8`、`92c715f`、`a5873b8`，完整值符合指定版本。 |
| `git merge-base --is-ancestor 92c715f HEAD` | exit 0 |
| `git merge-base --is-ancestor a9be353 HEAD` | exit 0 |
| `git diff --check 92c715f HEAD` | exit 0 |
| `git diff --quiet HEAD` | exit 0 |
| `git status --porcelain --untracked-files=all` | exit 0，無輸出 |
| `git diff --stat 92c715f HEAD` | exit 0，26 個檔案，新增 8,278 行、刪除 24 行。 |
| `git diff --quiet a9be353 HEAD -- docs/acceptance/stage1-mvp.tests.md` | exit 0 |
| `gofmt -l backend` | exit 0，無輸出 |
| `git hash-object docs/acceptance/stage1-mvp.md` | exit 0，輸出 `460bb5bb1ae9951a887c8eacf29436fa33e394b2`。 |
| 紀錄 worktree `git ls-files --error-unmatch` | exit 0，核准、紅燈、部分驗收及交接紀錄均已追蹤。 |
| 紀錄 worktree `git diff --quiet HEAD`，限定上述四份紀錄 | exit 0 |
| 紀錄 worktree `git log --oneline 85fd20a..HEAD -- acceptance-approval-v1.md` | exit 0，無輸出。 |
| `PYTHONDONTWRITEBYTECODE=1 python3 …/ac_trace.py --verify-chain …/acceptance-approval-v1.md` | exit 0，v1 通過。 |
| Python 唯讀核對 JUnit、JSONL、測試清單及 AC-ASSERT | exit 0，結果見 5.4。 |

26 個變更檔案中，`adapters/httpapi/problem.go` 超出規劃書明列的 P2 修改範圍，詳見 R4-B1。

### 6.2 交接紀錄提供的結果

`handoff-p2.md:24-30` 記載以下執行結果。

- `bash scripts/verify-phase.sh` exit 0。
- `go vet ./...` 通過。
- `go test -race -count=1 ./...` 通過。
- `ac_trace.py --run --cases ...` exit 3，指定七案全部通過。
- 底層測試指令 exit 0，JUnit 52 筆，無失敗、錯誤或跳過。

本輪已獨立核對格式檢查與部分驗收產物。Go vet 及競態檢查結果沿用交接紀錄，未獨立重跑。

### 6.3 階段完成條件

| 完成條件 | 判定 |
|---|---|
| P2 紅燈證據 | 通過，見 `red-p2.md:9-16` 與 5.3。 |
| S01_1 至 S01_4 | 部分驗收通過，見 `acceptance-run-p2.md:9-15` 與 5.4。 |
| S03_1 至 S03_3 | 部分驗收通過，見 `acceptance-run-p2.md:9-15` 與 5.4。 |
| 紅燈後未削弱既有斷言 | 通過，見第四節。 |
| 修改範圍符合規劃書 | 未通過，見 R4-B1。 |
| 高風險 Gate 授權一致性 | 未通過，見 R4-B2。 |
| 交接紀錄頂端版本 | 符合，見 `handoff-p2.md:11-12` 及本輪 `git rev-parse` 結果。 |

## 七、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15-19` 會執行 Go 工具及整合測試，涉及建置快取、暫存檔與資料庫寫入。 |
| `go vet ./...` | 可能建立建置快取及暫存檔，受嚴格唯讀限制。 |
| `go test -race -count=1 ./...` | 涉及編譯產物與 PostgreSQL 測試 schema 建立及清理。 |
| `ac_trace.py --red`、`ac_trace.py --run --cases ...` | 會建立執行目錄、JUnit 與驗收產物，不符合唯讀要求。 |
| 完整 19 案驗收 | `handoff-p2.md:29-30` 已揭露 P3–P5 尚未實作，完整執行亦涉及寫入。 |
| R4-B2 併發交易重現 | 需要兩個獨立資料庫交易及測試資料異動，本輪僅完成交易和 SQL 路徑查證。 |
| 真實 Google OIDC 整合 | `docs/acceptance/stage1-mvp.md:38-41` 的核准資料計畫採本機 fake OIDC。 |
| 最新遠端分支狀態 | 僅核對本機遠端追蹤分支，未執行會更新 Git 狀態的 `git fetch`。 |

## 八、試跑觀察

1. **部分驗收結束碼使用正確。** `handoff-p2.md:28` 與 `acceptance-run-p2.md:1-15` 清楚區分七案部分驗收及完整驗收，底層測試指令 exit 0 與部分驗收工具 exit 3 並無矛盾。

2. **既有測試的重排需要逐段比對。** `git diff --numstat a9be353 HEAD -- backend/internal/adapters/httpapi/p2_auth_gate_test.go` 顯示刪除 54 行，但 seller 第二票立即生效的斷言已移至獨立 Gate 路徑，見該檔 `:1107-1155`。

3. **交易內重新讀取資料仍需查證併發保證。** `application/gate/service.go:423-467` 與 `adapters/postgres/eventstore.go:68-94` 顯示目標重驗與事件鎖定存在先後差距。現有依序執行的整合測試無法排除這個風險。

4. **唯讀環境的系統 Git 嘗試建立 xcrun 快取。** 初次查詢出現 `Operation not permitted`，後續改用 `/Library/Developer/CommandLineTools/usr/bin/git` 並設定 `GIT_OPTIONAL_LOCKS=0` 完成核對，未提升權限。

5. **本輪仍有第一層硬阻塞。** 依草案第 4.4 節第 3 項，須先處理 R4-B1、R4-B2，重新驗證後以最新階段分支頂端送審，不符合僅縮限修正差異的 3C 前提。

審查結論：需修正