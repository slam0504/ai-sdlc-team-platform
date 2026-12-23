# stage1-mvp-p2 第 7 輪獨立審查紀錄

基準 SHA：c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556
受審 SHA：47476635f54d2c769ee8eb1310ea3da446a94dbc

**本輪需修正，共 1 項阻塞、2 項建議。** 第 6 輪指定的 R6-B1、R6-S2 均已落實修正。完整審查另發現 `auditor` 仍可核發及撤銷個人 Agent Token，違反全域唯讀權限規則。

P2 七項部分驗收均有通過證據，本輪獨立解析既有 JUnit 共 59 筆，零失敗、錯誤及跳過。

本輪依 `git-branch-workflow` 草案第 4.4 節及 `bdd-acceptance` skill 執行一般審查，未採用 3C 確認輪。全程唯讀，未修改檔案或執行 Git 寫入操作。

以下程式路徑省略 `backend/internal/`，紀錄檔路徑以 `../ai-sdlc-team-platform-records/stage1-mvp/` 為基準。

## 一、問題清單

### [阻塞] R7-B1｜auditor 可核發及撤銷個人 Agent Token

屬第一層無條件硬阻塞，涉及明確的權限規則未落實。

**規範依據**

- `policy/gate-signoff-matrix.yaml:9-16` 將 `auditor_read_only: true` 列為全域身分與授權不變量。
- `../ai-sdlc-team-blueprint/docs/03-architecture/identity-rbac.md:115-117` 明確要求在路由中介層封鎖 auditor 的所有狀態變更 HTTP 方法，包括 POST、PUT、PATCH、DELETE。
- `seed/mock_directory.yaml:93-105` 已提供啟用中的純 auditor 帳號 `usr-audit-viewer`。

**程式查證**

| 位置 | 實際行為 |
|---|---|
| `adapters/httpapi/auth_handler.go:60-64` | 核發及撤銷 Token 路由僅套用 `AuthMiddleware`。 |
| `adapters/httpapi/auth_handler.go:67-86` | 中介層驗證 Bearer Token、建立 Principal，未限制 auditor 的寫入方法。 |
| `application/authsvc/service.go:221-255` | 有效 auditor JWT 可取得包含目錄角色的 Principal。 |
| `adapters/httpapi/auth_handler.go:283-316` | 核發端點直接呼叫 `IssueAgentToken`。 |
| `application/authsvc/service.go:258-291` | 僅拒絕 Agent 核發 Token，未拒絕 auditor，之後呼叫 `Tokens.Create`。 |
| `adapters/httpapi/auth_handler.go:337-352` | 撤銷端點直接呼叫 `RevokeAgentToken`。 |
| `application/authsvc/service.go:305-319` | 僅拒絕 Agent 撤銷 Token，未拒絕 auditor。 |
| `adapters/postgres/auth_store.go:236-250、298-318` | 實際執行 `INSERT INTO agent_tokens` 及 `UPDATE agent_tokens`。 |

**反向查證**

已檢查是否有其他授權層阻止上述操作。

- `adapters/httpapi/p2_auth_gate_test.go:333-339` 顯示 AuthHandler 直接向主 mux 註冊路由，另行包裝的業務 API 不涵蓋 `/api/v1/me/tokens`。
- `application/authsvc/service.go:322-328` 的 `DisableUser` 已明確拒絕 auditor，這項限制沒有套用至個人 Token 核發與撤銷。
- `adapters/httpapi/p2_auth_gate_regression_test.go:846-908` 既有多角色 auditor 回歸測試驗證停用帳號遭拒，未涵蓋個人 Token 寫入。
- `adapters/httpapi/p2_auth_gate_test.go:539-583` 的既有 Token 正常流程使用 builder 身分。

本輪亦查閱個人憑證與 auditor 相關規範，未找到允許 auditor 管理個人 PAT 的明文例外。

**影響**

依目前程式路徑，有效 auditor 身分可進入下列狀態變更操作。

- `POST /api/v1/me/tokens`
- `DELETE /api/v1/me/tokens/{token_id}`

這已違反全域唯讀規則。本輪未動態執行上述請求，也沒有證據顯示新核發的 PAT 能取得超出 owner 的業務權限。

**修正與驗證要求**

1. 在個人 Token 核發及撤銷路徑落實 auditor 唯讀限制，應用層亦須拒絕未授權寫入。
2. 補入純 auditor 及兼具其他角色的 auditor 回歸測試，驗證兩個寫入端點回傳 HTTP 403。
3. 直接核對資料庫，確認遭拒的核發不新增 Token，遭拒的撤銷不修改原有 `revoked_at`。
4. 保留一般員工核發、撤銷與立即失效的既有驗收案例。

### [建議] R7-S1｜role_grant 開單檢核應拒絕缺少身分的 Principal

**證據**

- `application/gate/service.go:301-307`
- `application/gate/service.go:561-587`
- `adapters/httpapi/gate_handler.go:118-137`

`CheckRoleGrantOpenScope` 第 584 行使用以下條件。

```go
if principal.UserID != "" &&
    !principal.HasRole(identity.RolePlatformAdmin) &&
    !gate.CoversAllBUs(principal.BUIDs, scopes) {
    return errorsx.New(errorsx.CodeForbidden, ...)
}
```

當 `principal.UserID` 為空字串時，開單人的 BU 覆蓋檢查會直接略過。`OpenGateTx` 後續仍可從 `Actor` 或 `AuthorUserID` 取得作者。

反向查證目前正式 HTTP 呼叫端確實傳入已驗證的 Principal，見 `adapters/httpapi/gate_handler.go:88-110、123-137`。

實測 `rg -n 'OpenGateTx\(|OpenGateCommand\{' backend/internal` exit 0，正式呼叫端為 GateHandler，其餘為應用層定義與測試。

目前沒有已證實可由外部請求觸發的繞過路徑，因此列為建議。建議讓應用層遇到缺少身分的 `role_grant` 開單命令時直接拒絕，並補入直接呼叫 `OpenGateTx` 的測試。

### [建議] R7-S2｜有效 Gate 查詢仍未核對目標版本

延續 R6-S1。

**證據**

- `ports/auditstore/store.go:198`
- `adapters/postgres/gate_repo.go:184-204`
- `adapters/httpapi/p2_auth_gate_regression_test.go:555-563`

`FindLatestActiveGate` 已檢查 `state = 'active'` 與有效期限，但查詢條件仍未包含 `target_aggregate_version`。

實測 `rg -n 'FindLatestActiveGate' backend/internal` exit 0，命中介面、實作、測試替身及回歸測試，未找到正式授權消費端。

建議於後續階段採用此查詢作為授權依據前，加入目標版本一致性檢查。目前未達第二層重大三條件，維持建議。

## 二、第 6 輪指定修正複核

### R6-B1｜requested_bu_scopes 格式及開單、簽核人 BU 權限

**判定通過，限目前正式 HTTP 呼叫路徑。** 應用層缺少 Principal 的情形另列 R7-S1。

#### 2.1 格式與必要欄位

| 檢查項目 | 證據 | 判定 |
|---|---|---|
| 以逗號切分、去除前後空白 | `domain/gate/aggregate.go:457-464` | 通過 |
| 拒絕空項目及不合法 BU ID | `domain/gate/aggregate.go:462-470` | 通過 |
| 重複 BU 去重 | `domain/gate/aggregate.go:470-478` | 通過 |
| 必須包含 Gate 所屬 BU | `domain/gate/aggregate.go:117-129` | 通過 |
| 必要 binding、型別及重複鍵檢查 | `domain/gate/aggregate.go:383-420` | 通過 |
| 領域規則違反對應 HTTP 422 | `adapters/httpapi/problem.go:106-111` | 通過 |

`domain/gate/aggregate_test.go:323-386` 實際檢查去重結果、空字串、萬用字元、格式錯誤、空白項目、大小寫，以及缺少 Gate 所屬 BU 的規則錯誤碼。

#### 2.2 開單與簽核授權

| 檢查項目 | 證據 | 判定 |
|---|---|---|
| HTTP 開單前核對全部申請 BU | `adapters/httpapi/gate_handler.go:114-133` | 通過 |
| 開單交易內再次核對 | `application/gate/service.go:295-307` | 通過 |
| HTTP 簽核前解析實際簽核角色 | `adapters/httpapi/gate_handler.go:249-265` | 通過 |
| 簽核交易內再次確認角色及 BU | `application/gate/service.go:387-397` | 通過 |
| `bu_owner` 須涵蓋全部申請 BU | `application/gate/service.go:604-619` | 通過 |
| 指定角色須由呼叫者實際持有 | `application/gate/service.go:622-651` | 通過 |
| 權限檢核早於冪等紀錄查詢 | `adapters/httpapi/decision_handler.go:570-590` | 通過 |

另核對 `policy/gate-signoff-matrix.yaml:231-249`，`role_grant` 仍要求 `bu_owner`、`platform_admin` 兩種必要角色、至少兩名簽核人及禁止作者自審。

`application/gate/service.go:604-606` 亦涵蓋同時持有兩種角色、實際以 `bu_owner` 身分簽核的情形，未因持有 `platform_admin` 而略過該次 owner 簽核的 BU 檢查。

#### 2.3 整合測試

檔案為 `adapters/httpapi/p2_auth_gate_regression_test.go`。

| 情境 | 行號 | 實際斷言 |
|---|---:|---|
| 建立僅具 bu-alpha 權限的 owner | 2511-2530 | 寫入目錄並建立使用者身分 |
| 非法 BU 清單 | 2532-2550 | HTTP 422 |
| 單一 BU owner 開立跨 BU 申請 | 2556-2572 | HTTP 403 |
| 合法跨 BU 開單及管理員第一票 | 2576-2614 | HTTP 201、200 |
| 單一 BU owner 嘗試核准跨 BU 申請 | 2616-2626 | HTTP 403 |
| 遭拒後的冪等紀錄 | 2630-2634 | 資料庫筆數為 0 |
| 遭拒後的投影 | 2637-2644 | 維持 `pending` |
| 遭拒後的事件 | 2649-2655 | 不得有 `GateDecisionActivated` |
| 涵蓋兩個 BU 的 owner 合法核准 | 2658-2686 | `active`，且生效事件恰好一筆 |
| 同 BU 的合法雙簽 | 2714-2766 | 第二票後為 `active` |

本輪獨立核對 `.scratch/ac-runs/132bf7fd/go-junit.xml:2`，以下兩支新增測試均存在且通過。

- `TestParseRequestedBUScopesAndRoleGrantGateValidation`
- `TestP2_R6B1_RoleGrantRequestedBUScopesValidationAndApproverScope`

上述測試使用實際 HTTP、PostgreSQL、目錄及事件儲存元件，組裝證據見 `adapters/httpapi/p2_auth_gate_test.go:252-275、319-339`。

### R6-S2｜併發測試清理逾時診斷

**判定通過。**

實測以下命令 exit 0。

```bash
rg -n 'cleanup timeout|time.After\(3' backend/internal
```

在 `adapters/httpapi/p2_auth_gate_regression_test.go` 查得四組對應位置。

| 三秒逾時分支 | `t.Errorf` |
|---:|---:|
| 1654 | 1655 |
| 1832 | 1833 |
| 2090 | 2091 |
| 2400 | 2401 |

四處皆已補上：

```go
t.Errorf("cleanup timeout waiting for background tx goroutine")
```

清理逾時將使測試失敗並留下診斷訊息。未實際注入逾時故障。

## 三、完整變更範圍與交接紀錄

### 3.1 Git 版本及修改範圍

| 檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | 符合受審版本 |
| `git rev-parse origin/feat/stage1-mvp` | 符合指定基準 |
| `git rev-parse origin/feat/stage1-mvp-p2-auth-gate` | 符合受審版本 |
| `git merge-base --is-ancestor c3ef5da HEAD` | exit 0 |
| `git merge-base --is-ancestor a9be353 HEAD` | exit 0 |
| `git diff --shortstat c3ef5da HEAD` | 25 files changed, 9857 insertions(+), 24 deletions(-) |
| `git diff --check c3ef5da HEAD` | exit 0 |
| `git diff --quiet HEAD` | exit 0 |
| `git --no-optional-locks status --porcelain` | exit 0，無輸出 |

依 `docs/plan/stage1-mvp-plan.md:94` 逐項對照 25 個變更檔案，均位於 P2 允許範圍。

另執行：

```bash
git diff --quiet c3ef5da HEAD -- \
  backend/internal/ports \
  backend/internal/adapters/httpapi/problem.go \
  docs/acceptance/stage1-mvp.md
```

exit 0。共用 ports、`problem.go` 及核准規格均未在本階段差異中變更。

`git diff --name-status c3ef5da HEAD` 顯示既有檔案修改集中於 Decision handler、Decision 應用層及領域層、Identity 型別與驗收測試清單，未發現刪除既有測試檔案。

### 3.2 交接與歷程

- `handoff-p2.md:3-13` 所載分支、受審版本與本機遠端追蹤分支一致。
- `handoff-p2.md:15-22` 的 R6-B1、R6-S2 修正說明與本輪原始碼查證結果一致。
- `handoff-p2.md:24-31` 已區分階段驗證、部分驗收及未執行的完整驗收。
- `git log --format='%h %s%n%(trailers:key=Phase)' c3ef5da..HEAD` 顯示紅燈 commit `a9be353`、主要實作及各輪修正 commit 均有 `Phase: stage1-mvp-p2`。
- 紀錄分支最新提交為 `bc2b9c8`，已包含本輪交接與部分驗收紀錄。`git diff --quiet HEAD -- handoff-p2.md acceptance-run-p2.md red-p2.md` 於紀錄目錄執行 exit 0。

## 四、BDD 驗收證據審查

### 4.1 核准版本及歷史鏈

本輪獨立執行：

```bash
python3 -B /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py \
  --verify-chain \
  ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md
```

exit 0，輸出：

```text
# 逐版核對
結論：通過
- v1：通過
```

另完成下列查核。

| 項目 | 結果 |
|---|---|
| 核准紀錄版本清單 | 紀錄目錄僅有 `acceptance-approval-v1.md` |
| `git ls-files --error-unmatch acceptance-approval-v1.md` | exit 0 |
| `git diff --quiet HEAD -- acceptance-approval-v1.md` | exit 0 |
| `git log --oneline -- acceptance-approval-v1.md` | `33e8a91`、`6793dae` |
| `git hash-object docs/acceptance/stage1-mvp.md` | `460bb5bb1ae9951a887c8eacf29436fa33e394b2` |

規格雜湊與 `red-p2.md:13-16`、`acceptance-run-p2.md:15-18` 一致。

本階段未修改驗收規格，沒有新增非情境區段規則或將行為變更標為既有案例的差異。七項 P2 案例均為新增案例，見 `docs/acceptance/stage1-mvp.md:38-41、69-71`。

### 4.2 紅燈證據

`red-p2.md:9-24、26-34` 記載紅燈測試指令 exit 1，紅燈 commit 為 `a9be353`。

本輪以 Python 唯讀解析原始檔：

```text
.scratch/ac-runs/c66af09c/go-junit.xml
```

實測結果為 4 個 testsuite、34 筆測試、9 筆 failure、0 error、0 skipped。

| 案例 | 原始 JUnit 所示失敗原因 |
|---|---|
| S01_1 | OIDC 登入回傳 500，預期 200 |
| S01_2 | 未登記及停用帳號均回傳 500，預期 403 |
| S01_3 | 核發 Token 回傳 500，預期 201 |
| S01_4 | 無效簽章回傳 500，預期 401 |
| S03_1 | 低風險確認回傳 500 |
| S03_2 | 高風險 Gate 開單回傳 500 |
| S03_3 | `EvaluateDropPolicy(0, builder)` 回傳 `not implemented` |

9 筆 failure 包含 S01_2 的父測試與兩個子測試。核對原始輸出後，可辨識六項 HTTP 案例的實際失敗位置，避免僅以報告摘要中的 `load mock directory: not implemented` 判定。

紅燈證據足以證明當時七項案例尚未通過，但無法逐一證明各案例內所有後續斷言都曾獨立失敗。

### 4.3 案例、關鍵斷言與資料來源

| 案例 | 實際驗證內容 | 證據 |
|---|---|---|
| S01_1 | OIDC 登入、Session JWT、目錄角色與 BU、群組 | `adapters/httpapi/p2_auth_gate_test.go:427-479` |
| S01_2 | 未登記及停用帳號、403、Problem Details、未派發 Token | 同檔 `481-522` |
| S01_3 | PAT 核發、雜湊與 owner、撤銷、owner 停用後 JWT/PAT 失效 | 同檔 `524-632` |
| S01_4 | 無效簽章、未驗證 email、JWKS 500 與逾時、未派發 Session | 同檔 `635-703` |
| S03_1 | 低風險確認、兩種關聯下游 Stale、原因包含上游 ID | 同檔 `721-826` |
| S03_2 | 禁止自審、Agent、auditor、platform_admin 業務簽核，票數與必要角色 | 同檔 `828-1156` |
| S03_3 | 付費客戶數 0/1、領域轉移、必要 Gate、拒絕後狀態不變 | `domain/gate/p2_drop_boundary_test.go:16-101` |

S01_4 額外反向確認 `adapters/httpapi/p2_auth_gate_test.go:224-230` 的 `SetUser` 會重設錯誤注入狀態，第二次未驗證 email 的測試不會沿用第一次的錯誤簽章。

S03_3 依核准資料計畫採領域單元測試。第 92-99 行檢查規則錯誤碼及狀態不變，HTTP 422 對應另見 `adapters/httpapi/problem.go:106-111`，本輪未將其視為已動態測得 HTTP 回應。

### 4.4 測試清單與原始產物

本輪透過 Python `xml.etree.ElementTree`、`json` 與 `collections.Counter` 唯讀解析：

- `.scratch/ac-runs/132bf7fd/go-junit.xml`
- `.scratch/ac-runs/132bf7fd/data-sources.jsonl`
- `docs/acceptance/stage1-mvp.tests.md:8-14`

實測 exit 0。

| 項目 | 結果 |
|---|---:|
| testsuite | 8 |
| testcase | 59 |
| failure | 0 |
| error | 0 |
| skipped | 0 |
| 資料來源宣告 | 10 筆，包含 P1 三案及 P2 七案 |
| P2 測試名稱與 JUnit 一對一對應 | 7/7 |
| P2 資料模式 | 7/7 為 fake |

測試實作使用本機 fake OIDC、實際 PostgreSQL 測試環境及領域物件，與核准資料模式相符。組裝證據見 `adapters/httpapi/p2_auth_gate_test.go:67-83、252-295、315-339` 及 `domain/gate/p2_drop_boundary_test.go:16-33`。

`acceptance-run-p2.md:9-10、28-34` 記錄七案通過，核准例外為零，沒有延後驗證案例需要另外追查。

### 4.5 紅燈後的測試修改

實測：

```bash
git diff a9be353 HEAD --stat -- \
  '*p2_auth_gate_test.go' \
  '*p2_drop_boundary_test.go'
```

輸出：

```text
p2_auth_gate_test.go | 319
1 file changed, 265 insertions(+), 54 deletions(-)
```

核對差異後：

- S01_2 將子測試展開，仍逐一檢查兩種拒絕情境，見 `p2_auth_gate_test.go:481-522`。
- S01_3 保留雜湊及 owner 驗證，補強第二枚 PAT 與 owner 停用後的失效檢查，見 `:561-632`。
- S01_4 增加沒有派發 Session 的檢查，見 `:635-703`。
- S03_2 補強缺少 seller 與第二票立即生效的驗證，見 `:995-1156`。
- `p2_drop_boundary_test.go` 自紅燈版本起無差異。

未發現藉刪除關鍵斷言、跳過案例或降低預期結果取得綠燈的情形。

### 4.6 部分驗收與完整驗收界線

`docs/plan/stage1-mvp-plan.md:67-85` 將階段部分驗收與最終驗收分開；最終指令包含 `--verify-chain` 及完整 `--run`，未帶 `--cases`、`--regression`，亦未包裝成忽略失敗結束碼的指令。

`handoff-p2.md:29` 記錄部分驗收 exit 3，底層測試指令 exit 0，符合 `bdd-acceptance/SKILL.md:67、247` 的部分驗收定義。

## 五、驗證結果

### 5.1 本輪獨立執行

| 檢查項目 | 結果 |
|---|---|
| Git 版本、祖先、修改範圍及工作目錄 | 通過，見第三節 |
| `git diff --check c3ef5da HEAD` | exit 0 |
| `gofmt -l backend` | exit 0，無輸出 |
| 核准紀錄追蹤、內容及歷程核對 | 通過，見第四節 |
| `ac_trace.py --verify-chain` | exit 0，v1 通過 |
| 原始紅燈 JUnit 解析 | exit 0，七案失敗原因已核對 |
| 原始綠燈 JUnit、JSONL、測試清單解析 | exit 0，59 筆全過 |
| R6-B1、R6-S2 原始碼與回歸測試核對 | 指定修正通過，見第二節 |

### 5.2 交接紀錄提供的驗證結果

依 `handoff-p2.md:24-31` 及 `acceptance-run-p2.md:9-26`。

| 項目 | 交接結果 | 本輪核對程度 |
|---|---|---|
| `bash scripts/verify-phase.sh` | exit 0 | 已讀腳本及交接，未重跑 |
| `go vet ./...` | 通過 | 未獨立重跑 |
| `go test -race -count=1 ./...` | 通過 | 未獨立重跑 |
| `ac_trace.py --run --cases ...` | exit 3，7/7 通過 | 已讀報告及原始產物 |
| 底層驗收指令 | exit 0 | 報告第 14 行 |
| JUnit | 59 筆全過 | 本輪獨立解析確認 |

### 5.3 階段完成條件

| 完成條件 | 判定 |
|---|---|
| P1 已完成前置整合驗證 | 基準歷程包含 `fc63145 chore(verify)` |
| P2 紅燈證據 | 通過 |
| S01_1 至 S01_4 | 部分驗收通過 |
| S03_1 至 S03_3 | 部分驗收通過 |
| 核准版本及測試清單 | 通過 |
| 修改範圍 | 通過 |
| 交接版本一致性 | 通過 |
| R6-B1、R6-S2 | 指定修正通過 |
| 全域 auditor 唯讀權限 | **未通過，見 R7-B1** |

## 六、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15-19` 包含會建立快取、編譯及執行資料庫測試的指令。 |
| `go vet ./...` | 可能寫入 Go 建置快取及暫存檔。 |
| `go test -race -count=1 ./...` | 涉及編譯產物及 PostgreSQL 測試 schema 建立與清理。 |
| `ac_trace.py --red`、`ac_trace.py --run --cases ...` | 會建立 JUnit、資料來源紀錄及驗收報告。 |
| 全量 19 案驗收 | P3–P5 尚未完成，且驗收指令涉及寫入，見 `handoff-p2.md:30-31`。 |
| R6-B1 新增測試獨立重跑 | 需建立目錄帳號、Gate、事件及簽核交易，已核對既有 JUnit。 |
| R6-S2 清理逾時故障注入 | 需執行併發測試及交易控制。 |
| R7-B1 動態重現 | 核發及撤銷 PAT 會修改資料庫，本輪依實際路由、授權及 SQL 路徑判定。 |
| 真實 Google OIDC | 核准驗收資料計畫採用本機 fake OIDC，見 `docs/acceptance/stage1-mvp.md:38-41`。 |
| 即時遠端分支狀態 | 僅核對本機遠端追蹤分支，未執行會更新 Git 狀態的 `git fetch`。 |

## 七、試跑觀察

1. **本輪新增兩支回歸測試確實有執行。** 第 6 輪紀錄為 57 筆，本輪獨立解析 `.scratch/ac-runs/132bf7fd/go-junit.xml:2` 為 59 筆，兩支新增測試皆存在且通過。

2. **原始紅燈 JUnit 有助於辨識真正失敗原因。** `red-p2.md:28-33` 多筆摘要只呈現目錄尚未實作，原始 JUnit 另包含登入、Token 核發、確認及 Gate 開單的具體 HTTP 失敗。

3. **唯讀環境的 Git 工具限制。** 系統 Git 初次查詢嘗試建立 xcrun 快取，遭沙箱拒絕。後續改用 `/Library/Developer/CommandLineTools/usr/bin/git` 並設定 `GIT_OPTIONAL_LOCKS=0` 完成查核，未提升權限。

4. **本輪仍不符合 3C 確認輪前提。** R7-B1 涉及全域唯讀權限，依 `git-branch-workflow-draft.md:146-154` 屬第一層硬阻塞。修正並重新驗證後，應以最新階段分支頂端重新送審，暫不可進入第 4.5 節合併。

審查結論：需修正