# stage1-mvp-p2 第 8 輪獨立審查紀錄

基準 SHA：c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556
受審 SHA：fba9d577ccc58970323e306623b33f26682229df

**本輪需修正，共 1 項阻塞、2 項建議。** 第 7 輪指定的 R7-B1、R7-S1 均已修正。完整審查另發現 `platform_admin` 仍可讀取業務節點明文及原始稽核事件內容。

P2 七項部分驗收均有通過證據。本輪獨立解析既有 JUnit，共 62 筆測試，零失敗、錯誤及跳過。

本輪依 `git-branch-workflow` 草案第 4.4 節及 `bdd-acceptance` skill 執行一般審查，未採用 3C 確認輪。全程唯讀，未修改檔案或執行 Git 寫入操作。

以下程式路徑省略 `backend/internal/`，紀錄檔路徑以 `../ai-sdlc-team-platform-records/stage1-mvp/` 為基準。

## 一、問題清單

### [阻塞] R8-B1｜platform_admin 可讀取業務節點明文及原始稽核事件

屬第一層無條件硬阻塞，涉及角色權限隔離未落實。

#### 規範依據

- `docs/plan/stage1-mvp-plan.md:8、64` 將藍圖列為參考真源，並將身分驗證及 RBAC（角色存取控制）列為 P2 的獨立高風險工作。
- `../ai-sdlc-team-blueprint/docs/03-architecture/identity-rbac.md:86-88` 明定 `platform_admin` 讀取 BU 的 Active 基準與圖譜時，僅能取得系統中繼指標，不得取得業務明文。
- 同文件第 95–96 行限制原始敏感資料及稽核內容的存取範圍。
- `seed/mock_directory.yaml:107-119` 提供啟用中的 `usr-platform-admin`，角色為 `platform_admin`，具有 `bu-alpha`、`bu-beta` 的 BU 範圍。

#### 程式查證

| 位置 | 實際行為 |
|---|---|
| `application/authsvc/service.go:243-255` | JWT 驗證完成後，將目錄中的角色及 BU 清單放入 Principal。 |
| `adapters/httpapi/auth_handler.go:77-92` | 驗證身分後，將 Principal 傳入下游。 |
| `adapters/authz/authorizer.go:41-46、78-79` | 通過 BU 檢查後，`decision:read`、`gate:read` 直接允許，沒有區分管理員的明文讀取權限。 |
| `adapters/httpapi/decision_handler.go:96-110` | 業務節點共用授權僅檢查身分、BU 格式及 BU 成員資格。 |
| `adapters/httpapi/decision_handler.go:198-237` | 節點清單及單筆查詢通過 BU 檢查後，直接回傳節點內容。 |
| `adapters/postgres/decision_repo.go:179-211` | SQL 直接讀取 `title`、`summary`、`why_refs`、`rules`、`corner_cases` 等欄位。 |
| `adapters/httpapi/decision_handler.go:1141-1164` | 回應完整包含上述業務欄位，沒有依呼叫者角色遮蔽。 |
| `adapters/httpapi/decision_handler.go:464-513、1217-1239` | 稽核事件僅依 BU 過濾，原樣回傳 `ev.Payload`。 |
| `adapters/postgres/eventstore.go:191-211` | 查詢直接取得原始事件 `payload`。 |

#### 反向查證

已檢查其他可能限制存取的程式層。

1. `adapters/httpapi/p2_auth_gate_test.go:330-339` 顯示節點與稽核路由均使用 `AuthMiddleware` 包裝，未另套用管理員明文隔離中介層。
2. `adapters/httpapi/decision_handler.go:55-60` 的 `ContextPrincipalResolver` 僅確認 Principal 存在及具有使用者 ID。
3. `application/decision/service.go:282-319、656-665` 的節點及事件查詢未另依角色限制回傳內容。
4. 實測 `rg -n 'platform_admin|PlatformAdmin' backend/internal/adapters/httpapi/decision_handler.go backend/internal/application/decision/service.go` 無命中。
5. `backend/migrations/001_stage1_mvp.up.sql:64` 將 `platform_admin` 列為有效事件角色。另查專案 SQL，未找到可補足此限制的 `CREATE POLICY` 或 `ROW LEVEL SECURITY` 設定。

目前已有禁止 `platform_admin` 業務簽核的判斷，見 `adapters/authz/authorizer.go:114-116`。該判斷位於 `gate:decide` 分支，無法限制上述讀取操作。

雖然節點查詢的部分程式源自 P1，本次 P2 新增了實際身分驗證、角色授權及 HTTP 串接，且規劃書第 64 行明確將 RBAC 納入 P2，因此仍屬本階段應處理的權限缺陷。

#### 影響

依目前程式路徑，具有有效 JWT 的純 `platform_admin` 可透過下列端點取得其 BU 範圍內的業務內容。

- `GET /api/v1/business-units/bu-alpha/decision-nodes`
- `GET /api/v1/business-units/bu-alpha/decision-nodes/{node_id}`
- `GET /api/v1/audit/events?bu_id=bu-alpha`
- `GET /api/v1/audit/events`，省略 BU 時仍會保留其可存取 BU 的事件。

本輪依授權、SQL 及回應序列化程式判定，未動態發送上述請求，也未確認實際資料庫中是否已有敏感業務資料。

#### 修正與驗證要求

1. 落實 `platform_admin` 的業務明文隔離，涵蓋節點清單、單筆節點及稽核事件查詢。
2. 同步核對共用授權器及實際 HTTP 呼叫路徑，避免只修改未被呼叫的授權分支。
3. 使用現有 `usr-platform-admin` 與具有可辨識業務內容的 PostgreSQL 測試資料，驗證管理員無法取得業務明文及原始事件內容。
4. 同時驗證指定 BU 與省略 BU 的稽核查詢，保留一般合規使用者及 auditor 的合法讀取能力。
5. 若要保留管理員的系統中繼指標查詢，須依核定契約明確界定可回傳欄位。

### [建議] R8-S1｜auditor 唯讀查詢例外應同時限制 HTTP 方法

**證據**

- `adapters/httpapi/auth_handler.go:85-107`
- `adapters/httpapi/p2_auth_gate_regression_test.go:2944-2982`

目前例外判斷為：

```go
func isAuditorReadOnlyAllowedWritePath(rawPath string) bool {
    return path.Clean(rawPath) == "/api/v1/collab/ask"
}
```

此判斷只有路徑條件，導致 `POST`、`PUT`、`PATCH`、`DELETE` 在該路徑均能通過中介層。

新增測試第 2963–2968 行已驗證一般寫入遭拒及 `POST /api/v1/collab/ask` 可通過，但未驗證同一路徑的其他方法。

反向查證目前 P2 尚未實作該查詢端點，未找到可利用此例外進行實際資料異動的正式處理函式。因此列為建議，不影響 R7-B1 指定修正的通過判定。

建議將例外限定為已確認無副作用的 HTTP 方法及路徑組合，並補上相同路徑其他寫入方法遭拒的測試。

### [建議] R8-S2｜有效 Gate 查詢仍未核對目標版本

延續 R7-S2。

**證據**

- `ports/auditstore/store.go:198`
- `adapters/postgres/gate_repo.go:184-204`
- `adapters/httpapi/p2_auth_gate_regression_test.go:555-563`

`FindLatestActiveGate` 已檢查 Gate 狀態與期限，查詢條件仍未包含 `target_aggregate_version`。

實測：

```text
rg -n 'FindLatestActiveGate' backend/internal --glob '!**/*test.go'
exit 0
```

僅命中介面及 PostgreSQL 實作，未找到正式授權消費端。

建議在後續階段使用該查詢作為操作授權依據前，加入目標版本一致性檢查。目前尚未證實正式操作會採用過期版本的授權，維持建議。

## 二、第 7 輪指定修正複核

### R7-B1｜全域 auditor 唯讀限制

**判定通過。**

#### 2.1 HTTP 中介層及應用層

| 檢查項目 | 證據 | 判定 |
|---|---|---|
| 個人 Token 核發、撤銷均經過驗證中介層 | `adapters/httpapi/auth_handler.go:61-65` | 通過 |
| 驗證完成後攔截 auditor 寫入 | `adapters/httpapi/auth_handler.go:77-92` | 通過 |
| 涵蓋 POST、PUT、PATCH、DELETE | `adapters/httpapi/auth_handler.go:96-103` | 通過 |
| 核發 PAT 前拒絕 auditor | `application/authsvc/service.go:258-264` | 通過 |
| 撤銷 PAT 前拒絕 auditor | `application/authsvc/service.go:308-314` | 通過 |
| 停用使用者前拒絕 auditor | `application/authsvc/service.go:328-334` | 通過 |
| Gate 開單拒絕 auditor 及 auditor 所屬 Agent | `application/gate/service.go:205-208` | 通過 |
| Gate 簽核拒絕 Agent 及 auditor | `application/gate/service.go:364-369` | 通過 |
| Gate HTTP 簽核同步核對 Owner 角色 | `adapters/httpapi/gate_handler.go:207-214` | 通過 |

另確認 `application/authsvc/service.go:180-219` 會重新取得 PAT Owner 的目錄角色；`domain/identity/types.go:174-185` 的 `OwnerHasRole` 直接核對 Owner 角色清單，能補足 Agent 的 `HasRole` 僅辨識 `RoleAgent` 的限制。

#### 2.2 新增測試是否實際驗證權限

`adapters/httpapi/p2_auth_gate_regression_test.go:2770-2982` 已涵蓋下列情境。

- 純 auditor 及兼具 builder 的 auditor。
- 核發與撤銷個人 Token 回傳 HTTP 403。
- PostgreSQL 的 Token 筆數不變，原有 Token 的 `revoked_at` 維持 `NULL`。
- 直接呼叫 `authsvc.IssueAgentToken`、`RevokeAgentToken` 回傳 `CodeForbidden`，再次查詢資料庫確認沒有異動。
- 中介層阻擋請求時，下游處理函式執行次數為零。
- 合法讀取及指定唯讀查詢仍可通過。

其中資料庫狀態斷言位於第 2856–2873、2926–2942 行，直接應用層拒絕斷言位於第 2918–2923 行，下游呼叫次數斷言位於第 2975–2980 行。

`application/gate/service_test.go:409-468` 另涵蓋純 auditor、多角色 auditor 及 auditor 所屬 Agent，直接呼叫 `OpenGateTx` 與 `DecideGateTx`，檢查 `CodeForbidden`。

原有一般員工 PAT 核發、雜湊儲存、撤銷及立即失效測試仍存在，見 `adapters/httpapi/p2_auth_gate_test.go:535-639`。

### R7-S1｜role_grant 缺少 Principal 時拒絕開單

**判定通過。**

- `application/gate/service.go:564-567` 在解析申請範圍前，使用 `strings.TrimSpace(principal.UserID) == ""` 拒絕空值及純空白身分。
- 同檔第 590–592 行已移除原有 `principal.UserID != ""` 的條件，非管理員須符合全部申請 BU 的涵蓋要求。
- 同檔第 304–309 行先檢核身分及範圍，再處理作者身分。
- `adapters/httpapi/gate_handler.go:118-137` 保留 HTTP 層及交易內的雙重檢核。
- `application/gate/service_test.go:328-407` 直接呼叫 `OpenGateTx`，提供有效 Actor、AuthorUserID 與申請資料，分別檢查缺少身分及純空白身分。
- 測試第 399–404 行同時核對 `CodeForbidden`、事件零新增及 Gate 零儲存。

即使呼叫端提供作者資料，也無法再藉此略過 `role_grant` 開單人的身分檢查。

## 三、BDD 驗收證據審查

### 3.1 七項案例與關鍵斷言

規格依據為 `docs/acceptance/stage1-mvp.md:38-41、69-71`，測試登記位於 `docs/acceptance/stage1-mvp.tests.md:8-14`。

下表的 HTTP 測試檔為 `adapters/httpapi/p2_auth_gate_test.go`。

| 案例 | 實際核對內容 | 證據 | 判定 |
|---|---|---|---|
| S01_1 | OIDC 登入、JWT、角色、BU 與群組 | HTTP 測試第 445–477 行 | 通過 |
| S01_2 | 未登錄及停用帳號遭拒、問題回應格式、不派發 Session | HTTP 測試第 488–519 行 | 通過 |
| S01_3 | PAT 核發、SHA-256、Owner、撤銷及停用立即失效 | HTTP 測試第 539–639 行 | 通過 |
| S01_4 | 無效簽章、未驗證信箱、JWKS 500 及逾時 | HTTP 測試第 669–701 行 | 通過 |
| S03_1 | seller 確認生效、兩種關聯的下游 Stale 與原因 | HTTP 測試第 769–823 行 | 通過 |
| S03_2 | 自審及禁止角色遭拒、缺 seller 維持 pending、第二票立即生效 | HTTP 測試第 880–945、995–1155 行 | 通過 |
| S03_3 | 付費客戶數 0 與 1 的 Drop 邊界及狀態不變 | `domain/gate/p2_drop_boundary_test.go:31-99` | 通過 |

以上判定來自測試原始碼及既有執行產物，本輪未重新執行測試。

### 3.2 紅燈原因

紅燈紀錄為 `red-p2.md:14-24、28-34`，原始產物位於 `.scratch/ac-runs/c66af09c/go-junit.xml`。

本輪使用 Python `xml.etree.ElementTree` 唯讀解析，exit 0。

```text
testsuite = 4
testcase  = 34
failure   = 9
error     = 0
skipped   = 0
```

逐項檢查失敗內容，包含以下結果。

| 案例 | 原始紅燈原因 |
|---|---|
| S01_1 | Google 登入端點回傳 500 |
| S01_2 | 目錄尚未實作，兩個登入子案例均失敗 |
| S01_3 | 個人 Token 核發端點回傳 500 |
| S01_4 | OIDC 登入流程尚未實作 |
| S03_1 | 節點確認端點回傳 500 |
| S03_2 | Gate 開單端點回傳 500 |
| S03_3 | `EvaluateDropPolicy` 回傳 `not implemented` |

九筆失敗包含 S01_2 的父測試及兩個子測試。七項案例均可追溯至目標功能尚未實作的紅燈證據。

### 3.3 紅燈後測試修改

實測：

```text
git diff --stat a9be353 HEAD -- '*p2_auth_gate_test.go' '*p2_drop_boundary*'
exit 0

p2_auth_gate_test.go | 319
1 file changed, 265 insertions(+), 54 deletions(-)
```

核對結果如下。

- S01_2 展開子測試後，仍保留兩種拒絕情境及不派發 Token 的斷言，見 HTTP 測試第 488–519 行。
- S03_2 增加兩名 BU Owner 仍缺 seller、第三票 seller 生效，以及獨立兩票立即生效的驗證，見第 1035–1071、1091–1155 行。
- S03_3 的原始測試檔未出現在上述差異中。
- `git diff --diff-filter=MD --name-only c3ef5da HEAD -- '*_test.go'` 無輸出，未發現基準版本既有測試遭修改或刪除。

未發現為取得綠燈而削弱上述關鍵斷言的情形。

### 3.4 核准版本、資料來源及測試清單

| 檢查項目 | 實測結果 |
|---|---|
| 核准版本 | 紀錄目錄僅有 `acceptance-approval-v1.md` |
| 核准範圍 | `acceptance-approval-v1.md:8-18`，新增 19 案、修改 0 案、無人工例外 |
| 核准紀錄追蹤 | `git ls-files --error-unmatch acceptance-approval-v1.md` exit 0 |
| 核准紀錄一致性 | `git diff --quiet HEAD -- acceptance-approval-v1.md` exit 0 |
| 核准歷程 | `git log --oneline -- acceptance-approval-v1.md` 顯示 `33e8a91`、`6793dae` |
| 逐版核對 | `python3 -B ac_trace.py --verify-chain .../acceptance-approval-v1.md` exit 0，v1 通過 |
| 規格一致性 | 基準至受審版本的規格檔 `git diff --quiet` exit 0 |
| 資料來源 | `.scratch/ac-runs/9634ea31/data-sources.jsonl`，七案均為核定的 `fake` 模式 |
| 測試清單 | `stage1-mvp.tests.md:8-14` 七案均找到對應測試、資料來源及 `AC-ASSERT` |
| 非情境區段變動 | 本階段未修改規格檔 |
| 修改後仍標為既有的案例 | v1 無修改案例，本項不適用 |
| 延後驗證例外 | v1 未登記例外，本項不適用 |

另以 Python 逐列比對清單、JUnit 名稱、`data-sources.jsonl` 與原始檔斷言標記，exit 0，七案各有一筆符合名稱的測試及資料來源紀錄。

### 3.5 完整驗收指令與目前階段範圍

`docs/plan/stage1-mvp-plan.md:67-84` 的最終驗收指令包含 `--verify-chain`、完整 `--run` 及 P1–P5 紅燈證據，未使用 `--cases`、`--regression` 或覆寫結束碼的包裝。

本輪實測全規格 `--coverage-only`，**exit 1**，列出九項缺少測試的案例。

```text
S04_1、S04_2、S04_3
S05_1、S05_2
S06_1、S06_2
S07_1、S07_2
```

上述案例均屬規劃書第 95–97 行的後續階段，未列出 P2 案例缺漏。此結果揭露目前不具備完整 19 案驗收條件，不構成 P2 七項指定案例的驗證失敗。

另曾嘗試 `--coverage-only --cases ...`，工具回傳 exit 2，明確表示 `--cases` 僅能搭配 `--run`。其後已使用合法的全規格對照及獨立逐案解析完成查核。

## 四、驗證結果與交接紀錄

### 4.1 本輪獨立執行的唯讀檢查

| 命令／檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | 與指定受審版本一致 |
| `git rev-parse origin/feat/stage1-mvp origin/feat/stage1-mvp-p2-auth-gate` | 本機遠端追蹤分支與指定版本一致 |
| `git merge-base --is-ancestor c3ef5da HEAD` | exit 0 |
| `git merge-base --is-ancestor stage1-mvp-base-v3 HEAD` | exit 0 |
| `git diff --check c3ef5da HEAD` | exit 0 |
| `git diff --shortstat c3ef5da HEAD` | 25 個檔案，新增 10,285 行、刪除 24 行 |
| `git diff --quiet c3ef5da HEAD -- backend/internal/ports docs/acceptance/stage1-mvp.md backend/internal/adapters/httpapi/problem.go` | exit 0 |
| `git status --porcelain` | 無輸出 |
| `gofmt -l backend` | exit 0，無輸出 |
| 核准紀錄 `--verify-chain` | exit 0 |
| 全規格 `--coverage-only` | exit 1，僅缺後續階段九案 |
| 紅燈與綠燈 JUnit 解析 | exit 0 |
| P2 七案清單、來源及斷言交叉比對 | exit 0 |
| 紀錄 worktree 的交接、驗收及紅燈檔案 `git diff --quiet HEAD` | exit 0 |

完整差異的檔案範圍符合 `docs/plan/stage1-mvp-plan.md:94`。未發現越界修改共用 ports、規格或 `problem.go`。

### 4.2 既有驗收產物獨立核對

`acceptance-run-p2.md:7-24` 記錄七案通過、底層測試指令 exit 0，受測版本與本輪一致。

本輪解析 `.scratch/ac-runs/9634ea31/go-junit.xml` 的結果如下。

```text
testsuite = 8
testcase  = 62
failure   = 0
error     = 0
skipped   = 0
```

確認包含以下三支新增測試。

```text
TestP2_R7B1_AuditorCannotIssueOrRevokePersonalTokens
TestOpenGateTxAndDecideGateTx_RejectAuditorPrincipal
TestOpenGateTx_RoleGrantRejectsEmptyPrincipalUserID
```

`handoff-p2.md:25-31` 記錄 `verify-phase.sh` exit 0、P2 部分驗收 exit 3，與既有驗收產物相符。

依 `bdd-acceptance` skill 的部分驗收規則，指定案例全部通過時 exit 3 為預期結果。

### 4.3 階段完成條件

| 完成條件 | 判定與證據 |
|---|---|
| P1 前置整合驗證 | 通過，基準歷程包含 `fc63145 chore(verify)` |
| 最新共用契約同步 | 通過，基準為受審版本祖先 |
| P2 修改範圍 | 通過，規劃書第 94 行及完整差異清單 |
| P2 紅燈證據 | 通過，`red-p2.md:14-34` 及原始 JUnit |
| S01_1 至 S01_4 | 部分驗收通過 |
| S03_1 至 S03_3 | 部分驗收通過 |
| 核准版本及測試清單 | 通過，逐版核對 exit 0 |
| 交接版本一致性 | 通過，`handoff-p2.md:3、11-13、28-29` |
| R7-B1 | 通過，見第二節 |
| R7-S1 | 通過，見第二節 |
| RBAC 業務明文隔離 | **未通過，見 R8-B1** |

## 五、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15-19` 會執行 Go 編譯及資料庫測試，可能建立快取與測試資料。 |
| `go vet ./...` | 可能寫入 Go 建置快取及暫存檔。 |
| `go test -race -count=1 ./...` | 需要建立編譯產物、測試 PostgreSQL schema 及執行資料異動。 |
| `ac_trace.py --red` | 會建立紅燈執行目錄及驗收產物。 |
| `ac_trace.py --run --cases ...` | 會產生 JUnit、資料來源紀錄及驗收報告。 |
| 完整 19 案驗收 | 後續九案尚未實作，且完整驗收涉及寫入。 |
| R7-B1、R7-S1 新增測試獨立重跑 | 受嚴格唯讀限制，已改為查核測試原始碼及既有 JUnit。 |
| R8-B1 動態重現 | 完整重現需要建立測試業務資料及登入環境，本輪以授權路徑、SQL 與回應欄位查證。 |
| 真實 Google OIDC | 核准資料計畫使用本機 fake OIDC，見 `docs/acceptance/stage1-mvp.md:38-41`。 |
| 即時遠端分支狀態 | 未執行會更新 Git 狀態的 `git fetch`，僅核對本機遠端追蹤分支。 |

## 六、試跑觀察

1. **第 7 輪修正測試確實有執行。** 第 7 輪紀錄為 59 筆，本輪獨立解析 `.scratch/ac-runs/9634ea31/go-junit.xml` 為 62 筆，三支新增測試均存在且通過。

2. **部分驗收無法涵蓋所有角色隔離規則。** `docs/acceptance/stage1-mvp.md:70` 明確驗證管理員不得進行業務簽核，但未驗證管理員不得讀取業務明文。本輪七案通過仍無法排除 R8-B1。

3. **Git 唯讀環境限制。** 系統 Git 初次查詢嘗試建立 xcrun 快取時遭沙箱拒絕。後續改用 `/Library/Developer/CommandLineTools/usr/bin/git` 並設定 `GIT_OPTIONAL_LOCKS=0` 完成查核，未提升權限。

4. **本輪不符合 3C 確認輪前提。** R8-B1 涉及權限缺陷，依 `git-branch-workflow-draft.md:146-154` 屬第一層硬阻塞。應修正並重新驗證，再以最新階段分支頂端送審，暫不可進入第 4.5 節合併。

審查結論：需修正