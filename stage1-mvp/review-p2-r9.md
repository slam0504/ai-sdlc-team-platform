# stage1-mvp-p2 第 9 輪獨立審查紀錄

基準 SHA：c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556
受審 SHA：e462392b2cfaa47e2a0abb5290fdba0bb0df7482

**本輪需修正，共 1 項阻塞、1 項建議。** 第 8 輪指定的 R8-B1、R8-S1 均已修正。完整審查另發現一般業務角色核發的 Agent PAT 仍可讀取原始稽核事件。

P2 七項部分驗收均有通過證據。獨立解析既有 JUnit，共 64 筆測試，零失敗、錯誤及跳過。

本輪依 `git-branch-workflow` 草案第 4.4 節及 `bdd-acceptance` skill 執行一般審查，未採用 3C 確認輪。全程唯讀，未修改檔案或執行 Git 寫入操作。

以下程式路徑省略 `backend/internal/`，紀錄檔路徑以 `../ai-sdlc-team-platform-records/stage1-mvp/` 為基準。

## 一、問題清單

### [阻塞] R9-B1｜一般業務角色核發的 Agent PAT 可讀取原始稽核事件

屬第一層無條件硬阻塞，涉及 Agent 資料存取權限。

#### 規範依據

- `docs/plan/stage1-mvp-plan.md:8、64` 將藍圖列為參考真源，並將 Agent PAT 與角色存取控制列入 P2。
- `../ai-sdlc-team-blueprint/docs/03-architecture/identity-rbac.md:95-96` 規定 Agent 禁止讀取原始 `restricted_pii`，稽核資料僅能讀取授權範圍內的 `Active` 脫敏摘要。
- 同文件第 101–105 行規定 Agent 有效權限須受自身允許動作與擁有者權限交集限制。

#### 程式查證

| 位置 | 實際行為 |
|---|---|
| `application/authsvc/service.go:180-218` | PAT 驗證後建立 `IsAgent: true` 的 Principal，直接帶入擁有者的 `Roles`、`BUIDs` 及 Token scopes。 |
| `domain/identity/types.go:174-185` | `HasRole` 對 Agent 有特殊處理，`OwnerHasRole` 則直接檢查擁有者角色。 |
| `adapters/httpapi/decision_handler.go:135-147` | `canReadBusinessPlaintext` 拒絕管理員與缺少擁有者的 Agent，但允許擁有者為 builder、seller、operations、bu_owner 的 Agent。 |
| `adapters/httpapi/decision_handler.go:504-528` | 原始稽核事件端點使用上述判斷，未另外禁止 Agent。 |
| `application/decision/service.go:656-661` | 將查詢交給事件儲存層，未傳入呼叫者以執行資料遮罩。 |
| `adapters/postgres/eventstore.go:191-211` | SQL 取得原始 `payload`，僅依 BU 與筆數限制查詢。 |
| `adapters/httpapi/decision_handler.go:546-557、1266-1289` | 回應直接包含 `ev.Payload`、`PIIClass`、Actor 等原始事件欄位。 |
| `adapters/authz/authorizer.go:78-85、203-209` | `audit:read` 與 `decision:read` 共用角色判斷，未針對 `is_agent` 限制原始稽核資料。 |

#### 反向查證

已檢查其他可能阻止此存取的程式層。

1. `adapters/httpapi/p2_auth_gate_test.go:330-339` 顯示稽核路由由 `AuthMiddleware` 包裝。
2. `adapters/httpapi/auth_handler.go:85-93` 的額外限制針對 auditor 寫入操作，未限制一般業務角色 Agent 的 GET 請求。
3. `adapters/httpapi/p2_auth_gate_test.go:524-575` 已證明 builder 可以取得有效 PAT，並使用該 PAT 通過受保護端點驗證。
4. `adapters/httpapi/p2_auth_gate_regression_test.go:3232-3259` 明確驗證 builder 人類帳號可從原始稽核事件取得測試業務明文。
5. `adapters/authz/authorizer_test.go:60-69` 測試了管理員擁有的 Agent，以及沒有業務角色的 Agent，未涵蓋實際 PAT 驗證後具備 builder 等擁有者角色的 Agent。

因此，具備有效 builder PAT 的 Agent 可以通過現有授權判斷，取得原始稽核事件。此判定來自完整程式路徑查證，本輪尚未實際發送 HTTP 請求重現。

#### 建議修正與驗收條件

- 將原始稽核事件的讀取權限與一般業務明文讀取權限分開判斷。
- `Authorizer.Allow` 的 `audit:read` 與 `handleListAuditEvents` 均須拒絕 Agent 取得原始事件。
- 補上由一般業務角色實際核發 PAT 的 HTTP 整合測試，涵蓋有、無 `bu_id` 兩種查詢，確認回傳 403 且不含原始事件內容。
- 保留已授權人類角色的正向測試，以及既有管理員隔離測試。

### [建議] R9-S1｜有效 Gate 查詢仍未核對目標版本

延續 R8-S2。

**證據**

- `ports/auditstore/store.go:198`
- `adapters/postgres/gate_repo.go:184-204`

`FindLatestActiveGate` 的介面未接收目標版本，查詢條件亦未核對 `target_aggregate_version`。

實測命令：

```text
rg -n 'FindLatestActiveGate' backend/internal -g '!*test.go'
exit 0
```

僅命中介面與 PostgreSQL 實作，未找到正式授權消費端。

目前無法證明已有正式操作使用不符版本的 Gate 授權，未同時符合第二層重大三條件，維持建議。後續階段使用此查詢執行授權前，應加入目標版本一致性檢查。

## 二、第 8 輪指定修正複核

### R8-B1｜platform_admin 業務明文與原始稽核事件隔離

**複核結果：通過。**

第 8 輪問題見 `review-p2-r8.md:16-45`，本輪交接說明見 `handoff-p2.md:15-20`。

#### Authorizer

| 檢查項目 | 查證結果 |
|---|---|
| `decision:read`、`audit:read` | `adapters/authz/authorizer.go:78-85`，優先拒絕管理員。 |
| `audit:verify_chain` | 同檔第 87–91 行，允許管理員驗證雜湊鏈。 |
| `gate:read` | 同檔第 93–105 行，管理員僅允許 `role_grant`，缺少及非法 Gate ID 均拒絕。 |
| `decision:write`、`gate:open` | 同檔第 107–117 行，拒絕含管理員角色的多角色身分。 |
| `decision:confirm_low_risk` | 同檔第 119–129 行，拒絕 Agent、auditor 與管理員。 |
| Agent 擁有者角色 | 同檔第 195–201 行，檢查角色清單及 `owner_roles`。 |

`adapters/authz/authorizer_test.go:43-148` 已涵蓋純管理員、多角色管理員、管理員擁有的 Agent、業務角色、auditor，以及各類 Gate 的允許與拒絕結果。

#### Decision HTTP handler

| 檢查項目 | 證據 |
|---|---|
| 共用明文讀取及寫入權限 | `adapters/httpapi/decision_handler.go:113-175` |
| 節點清單 | 同檔第 238–244 行 |
| 單筆節點 | 同檔第 260–266 行 |
| 影響關係清單 | 同檔第 486–491 行 |
| 有、無 BU 參數的原始稽核事件 | 同檔第 504–528 行 |
| 雜湊鏈驗證回應 | 同檔第 560–586 行 |

管理員及其 PAT 會在取得原始事件前遭拒。雜湊鏈驗證回應未包含原始事件 `payload`。

另核對 `adapters/postgres/eventstore.go:292-354` 的 `FailureNote` 產生位置，未發現直接將完整業務事件內容放入驗證回應的程式碼。

#### Gate HTTP handler

- `adapters/httpapi/gate_handler.go:146-181` 將管理員未指定 Gate 類型的清單查詢限定為 `role_grant`，並拒絕指定業務 Gate。
- 同檔第 192–199 行再次排除非 `role_grant` 項目。
- 同檔第 202–231 行在回傳單筆 Gate 前核對實際 Gate 類型及授權。
- 同檔第 88–102 行在開立 Gate 前執行寫入權限檢查。

#### 回歸測試

`adapters/httpapi/p2_auth_gate_regression_test.go:2987-3277` 已涵蓋：

- 純 `platform_admin`、`[platform_admin, builder]` 及管理員 PAT。
- 建立含業務明文的節點、業務 Gate 與 `role_grant`。
- 拒絕業務節點、影響關係、原始稽核事件及業務 Gate 讀取。
- 管理員 Gate 清單僅含指定的 `role_grant`。
- 雜湊鏈驗證成功且未洩漏測試明文。
- builder 人類帳號及 auditor 的正向讀取。

既有 JUnit 確實包含以下兩筆測試，均無 failure、error 或 skipped：

```text
TestAuthorizer_PlatformAdminPlaintextAndAuditIsolation
TestP2_R8B1_PlatformAdminBusinessPlaintextAndAuditIsolation
```

R8-B1 原先指出的管理員隔離問題已修正。R9-B1 涉及另一項 Agent 權限限制。

### R8-S1｜auditor 唯讀查詢例外限定 POST

**複核結果：通過。**

`adapters/httpapi/auth_handler.go:85-106` 已同時檢查 HTTP 方法與路徑。

```go
return method == http.MethodPost &&
    path.Clean(rawPath) == "/api/v1/collab/ask"
```

`adapters/httpapi/p2_auth_gate_regression_test.go:2944-2985` 已驗證：

| 請求 | 預期結果 |
|---|---|
| `POST /api/v1/collab/ask` | 200，下游執行一次 |
| `PUT /api/v1/collab/ask` | 403，下游未執行 |
| `PATCH /api/v1/collab/ask` | 403，下游未執行 |
| `DELETE /api/v1/collab/ask` | 403，下游未執行 |
| `POST /api/v1/collab/ask/../me/tokens` | 403，下游未執行 |

既有 JUnit 包含 `TestP2_R7B1_AuditorCannotIssueOrRevokePersonalTokens`，無失敗、錯誤或跳過紀錄。

## 三、變更範圍與交接紀錄

### Git 及修改範圍

| 檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | 與指定受審版本一致 |
| `git rev-parse origin/feat/stage1-mvp` | 與指定基準版本一致 |
| `git rev-parse origin/feat/stage1-mvp-p2-auth-gate` | 與指定受審版本一致 |
| `git merge-base --is-ancestor c3ef5da e462392` | exit 0 |
| `git diff --check c3ef5da e462392` | exit 0 |
| `git diff --quiet HEAD` | exit 0 |
| `git status --porcelain --untracked-files=all` | exit 0，無輸出 |
| `git diff --stat c3ef5da e462392` | 25 個檔案，新增 10,825 行、刪除 28 行 |
| `git diff --stat fba9d57 e462392` | 6 個檔案，新增 550 行、刪除 14 行 |

依 `docs/plan/stage1-mvp-plan.md:94` 核對，25 個變更檔案均在 P2 允許範圍內。

另執行：

```text
git diff --quiet c3ef5da e462392 -- \
  backend/internal/ports \
  backend/internal/adapters/httpapi/problem.go \
  docs/acceptance/stage1-mvp.md
exit 0
```

共用介面、`problem.go` 及已核准規格未變更。

最新 commit subject 為 `fix: 依審查 r8 落實 platform_admin 業務明文與原始稽核事件隔離及限定 auditor 查詢方法`，符合草案第 4.4 節修正輪次要求。

### 交接紀錄

- `handoff-p2.md:11-23` 記載的版本、分支與兩項修正內容，均與本輪讀取結果一致。
- `handoff-p2.md:25-32` 已區分階段驗證、七案部分驗收及尚未執行的完整驗收。
- `handoff-p2.md:38-41` 已記載 PostgreSQL、目錄別名及開發登入設定。

本輪核對的是本機既有遠端追蹤參照，未執行 `git fetch`，未向遠端伺服器重新確認最新狀態。

## 四、BDD 驗收審查

### 1. 七項完成條件

規格依據為 `docs/acceptance/stage1-mvp.md:38-41、69-71`，測試登記見 `docs/acceptance/stage1-mvp.tests.md:8-14`。

| 案例 | 關鍵斷言與測試內容 | 既有執行結果 |
|---|---|---|
| S01_1 | `adapters/httpapi/p2_auth_gate_test.go:427-479`，登入 JWT、`/me` 身分、角色、BU、群組 | 通過 |
| S01_2 | 同檔第 481–521 行，未登錄及停用帳號、403、Problem Details、不派發 Session | 通過 |
| S01_3 | 同檔第 524–633 行，PAT 核發、資料庫雜湊、擁有者、清單無明文、撤銷及停用 | 通過 |
| S01_4 | 同檔第 653–719 行，無效簽章、未驗證信箱、JWKS 500 及逾時 | 通過 |
| S03_1 | 同檔第 721–826 行，seller 確認生效、上游修訂、下游 Stale 與原因 | 通過 |
| S03_2 | 同檔第 828–1156 行，禁止自審與禁止角色簽核、缺票、重複投票及合法雙簽 | 通過 |
| S03_3 | `domain/gate/p2_drop_boundary_test.go:16-101`，付費客戶數 0、1 的政策與狀態轉移 | 通過 |

上述結果來自測試原始碼與既有執行產物，未重新執行測試。

### 2. 紅燈證據

`red-p2.md:9-34` 記載紅燈 commit `a9be353`、測試指令 exit 1 及七案失敗原因。

實際讀取紅燈 commit：

- `git show a9be353:backend/internal/adapters/directory/seed_loader.go` 顯示 `LoadMockDirectory` 回傳 `not implemented`。
- `git show a9be353:backend/internal/domain/gate/policy_evaluator.go` 顯示 `EvaluateDropPolicy` 回傳 `not implemented`。
- `git log -1 --format=%B a9be353` 包含 `Phase: stage1-mvp-p2`。

獨立解析 `.scratch/ac-runs/c66af09c/go-junit.xml`：

```text
testsuites=4
testcases=34
failures=9
errors=0
skipped=0
```

九筆失敗包含七個登記案例，以及 S01_2 的兩個子測試。

六項 HTTP 案例在共用目錄載入骨架處失敗，S03_3 在 Drop 政策骨架處失敗。報告與當時程式碼相符。前六案的紅燈證據只能證明共同前置實作尚未完成，無法單獨證明各項後續業務斷言當時皆曾執行失敗。

### 3. 核准版本及逐版核對

紀錄目錄目前只有 `acceptance-approval-v1.md`。

| 命令 | 結果 |
|---|---|
| `git ls-files --error-unmatch -- acceptance-approval-v1.md` | exit 0 |
| `git diff --quiet HEAD -- acceptance-approval-v1.md` | exit 0 |
| `git log --oneline -- acceptance-approval-v1.md` | `6793dae` 建立、`33e8a91` 修正指紋表 |
| `ac_trace.py --verify-chain .../acceptance-approval-v1.md` | exit 0，v1 通過 |

指紋表修正先於 P1 第一輪審查紀錄 commit `d562ad0`。未發現該次審查後修改核准紀錄的 commit。

紅燈、綠燈及本輪 ID 對照使用的規格雜湊一致：

```text
460bb5bb1ae9951a887c8eacf29436fa33e394b2
```

規格檔在本次基準至受審版本間無差異，未發現透過非情境區段修改案例判定，亦無本輪變更行為卻沿用既有案例分類的情形。

### 4. 測試清單、資料來源與關鍵斷言

使用 Python 唯讀解析以下產物，exit 0。

- `.scratch/ac-runs/c66af09c/go-junit.xml`
- `.scratch/ac-runs/c66af09c/data-sources.jsonl`
- `.scratch/ac-runs/a02a8b68/go-junit.xml`
- `.scratch/ac-runs/a02a8b68/data-sources.jsonl`

逐案核對 `docs/acceptance/stage1-mvp.tests.md:8-14`，紅燈及綠燈均有七筆符合登記名稱的測試、對應的 `fake` 資料來源及測試原始檔 `AC-ASSERT` 標記。

綠燈原始 JUnit 統計：

```text
testsuites=8
testcases=64
failures=0
errors=0
skipped=0
7 matched
exit 0
```

資料來源宣告涵蓋本機 OIDC/JWKS、HTTP API、PostgreSQL 測試 schema 及直接呼叫領域狀態機。與上述測試內容相符。

### 5. 紅燈後的測試變更

執行：

```text
git diff --numstat a9be353 e462392 -- '*test.go'
exit 0
```

既有 P2 HTTP 驗收測試新增 265 行、刪除 54 行。主要涉及測試環境初始化、建構函式參數、失敗處理、子測試改寫及額外斷言。

核對結果：

- S01_2 仍檢查未登錄與停用帳號，並增加 Session 未派發檢查，見 `p2_auth_gate_test.go:481-521`。
- S01_3 保留雜湊、撤銷與停用斷言，並檢查 Token 清單不洩漏明文，見同檔第 555–631 行。
- S03_2 保留禁止角色、缺票及雙簽結果檢查，見同檔第 880–1156 行。
- S03_3 原始測試檔未出現在紅燈後的差異清單中。

基準至受審版本的測試差異為八個檔案、6,095 行新增，未見刪改 P1 既有測試。

### 6. 部分驗收與完整驗收

`acceptance-run-p2.md:1-26` 記載：

- 指定七案，通過七案。
- 核准例外零案。
- 測試指令 exit 0。
- 報告 HEAD 與本輪受審版本一致。

`handoff-p2.md:30` 記載部分驗收 exit 3，符合 `bdd-acceptance` skill 第 7.2 節。

本輪另執行全規格 `ac_trace.py --coverage-only`，**exit 1**。實際列出缺少測試的案例為：

```text
S1MVP_S04_1、S1MVP_S04_2、S1MVP_S04_3
S1MVP_S05_1、S1MVP_S05_2
S1MVP_S06_1、S1MVP_S06_2
S1MVP_S07_1、S1MVP_S07_2
```

以上九案均不屬於 `docs/plan/stage1-mvp-plan.md:94` 指定的 P2 完成條件，因此未將此項全規格對照結果另列為 P2 阻塞。

`docs/plan/stage1-mvp-plan.md:68-85` 的最終完整驗收指令包含 `--verify-chain` 及完整 `--run`，未使用 `--cases`、`--regression` 或改寫結束碼的包裝。現有七案部分驗收不可代替最終完整驗收。

## 五、本輪驗證結果彙整

| 驗證項目 | 結果 |
|---|---|
| 指定 SHA、分支參照及祖先關係 | 通過 |
| `git diff --check` | exit 0 |
| 工作目錄與 HEAD 一致 | exit 0 |
| `gofmt -l backend` | exit 0，無輸出 |
| 共用契約與核准規格差異 | exit 0，無差異 |
| 核准紀錄追蹤與內容一致性 | exit 0 |
| `ac_trace.py --verify-chain` | exit 0 |
| 全規格 `--coverage-only` | exit 1，後續九案尚未登記 |
| 紅燈及綠燈 JUnit、資料來源、測試名稱比對 | exit 0，七案相符 |
| 第 8 輪 R8-B1 | 修正通過 |
| 第 8 輪 R8-S1 | 修正通過 |
| 一般業務角色 Agent 原始稽核事件隔離 | 未達，見 R9-B1 |

## 六、未驗證項目與原因

| 項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | 包含 Go 編譯、測試快取及資料庫測試操作，嚴格唯讀下未執行。 |
| `go vet ./...` | 可能建立編譯及快取檔案，未獨立重跑。 |
| `go test -race -count=1 ./...` | 會建立測試產物，整合測試亦會操作 PostgreSQL schema。 |
| `ac_trace.py --run --cases ...` | 會建立 JUnit、資料來源及驗收執行目錄，改為讀取既有產物。 |
| 全量 19 案 `ac_trace.py --run` | 後續九案尚未完成，且執行會產生檔案。 |
| R8-B1、R8-S1 新增測試獨立重跑 | 已查核原始碼及既有 JUnit，未重新執行。 |
| R9-B1 實際 HTTP 重現 | 需要啟動測試環境、建立業務事件及核發 PAT，超出嚴格唯讀限制。 |
| 遠端分支即時狀態 | 未執行會更新本機參照的 `git fetch`。 |

交接紀錄所述 `verify-phase.sh` exit 0 為階段執行者提供的結果，見 `handoff-p2.md:29`，本輪未獨立重跑。

## 七、試跑觀察

1. macOS 系統 Git 啟動時嘗試建立 `/tmp/xcrun_db-*` 快取，遭唯讀沙箱拒絕。後續改用 `/Library/Developer/CommandLineTools/usr/bin/git` 執行唯讀核對，相關檢查均取得實際結束碼，未要求提高權限。
2. 既有紅燈回放的六項 HTTP 案例共用同一個未實作的目錄載入前置條件，見 `red-p2.md:28-33`。日後若要提高紅燈證據的辨識能力，可讓各案例執行至其個別目標行為。
3. 本輪新增管理員隔離測試已具備正反向對照，但 Agent 測試仍需補上一般業務角色擁有者的實際 PAT，見 `adapters/authz/authorizer_test.go:60-69` 及 `adapters/httpapi/p2_auth_gate_regression_test.go:3150-3157`。

依草案第 4.4 節，R9-B1 屬第一層權限缺陷。即使七項指定案例均有通過證據，仍須修正並以更新後的受審版本重新送審。

審查結論：需修正