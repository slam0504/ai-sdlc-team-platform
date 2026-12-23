# stage1-mvp-p2 第 10 輪獨立審查紀錄

基準 SHA：c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556
受審 SHA：987da9f8fe532c4a797e8c6ed0817f2ec5ac9a98

**本輪需修正，共 1 項阻塞、1 項建議。** R9-B1 已修正，三項新增回歸測試均有通過證據。完整審查另發現 Agent PAT 仍可直接修改已生效的 `Active` 決策節點。

P2 七項部分驗收均有通過證據。獨立解析既有 JUnit，確認共 67 筆測試，零失敗、錯誤及跳過。

本輪依 `git-branch-workflow` 草案第 4.4 節及 `bdd-acceptance` skill 執行一般審查，未採用 3C 確認輪。全程唯讀，未修改檔案或執行 Git 寫入操作。

以下程式路徑省略 `backend/internal/`，紀錄檔路徑以 `../ai-sdlc-team-platform-records/stage1-mvp/` 為基準。

## 一、問題清單

### [阻塞] R10-B1｜Agent PAT 可直接修改已生效的 Active 決策節點

屬第一層無條件硬阻塞，涉及 Agent 寫入權限及已生效決策的資料完整性。

#### 規範依據

- `docs/plan/stage1-mvp-plan.md:8、64` 將藍圖列為參考真源，並將 Agent PAT 與角色存取控制列入 P2。
- `../ai-sdlc-team-blueprint/docs/03-architecture/identity-rbac.md:89` 明定 Agent 建立及編輯草案僅限 `Proposed`，禁止靜默寫入 `Active`。
- 同文件第 90、101–106 行規定 Agent 的權限受自身允許動作及擁有者權限交集限制。

#### 程式查證

| 位置 | 實際行為 |
|---|---|
| `application/authsvc/service.go:205-217` | PAT 驗證成功後建立 `IsAgent: true` 的 Principal，帶入擁有者角色及 BU。 |
| `adapters/httpapi/auth_handler.go:85-93` | 寫入方法的額外限制針對 auditor，未禁止一般業務角色擁有的 Agent 執行 PATCH。 |
| `adapters/httpapi/decision_handler.go:124-132、168-181` | `canWriteDecision` 允許具有有效擁有者的 builder、seller、operations、bu_owner Agent。 |
| `adapters/httpapi/decision_handler.go:287-335` | PATCH 經上述授權後，直接建立 `ReviseNodeCommand`，可指定摘要、付費客戶數、規格摘要、規則等欄位。 |
| `adapters/httpapi/decision_handler.go:871-890` | `actorFromPrincipal` 保留 Agent 身分，未限制目標節點生命週期。 |
| `application/decision/service.go:357-380` | `ReviseNodeTx` 直接執行 `node.Revise`，成功後觸發下游 Stale 傳播。 |
| `application/decision/service.go:526-553` | `mutateNodeTx` 檢查節點存在及版本一致性後執行修改、寫入事件並更新投影，未檢查 Agent 是否正在修改 Active 節點。 |
| `domain/decision/aggregate.go:213-216、263-289` | `Revise` 僅拒絕終態，直接更新欄位、重新計算風險並遞增版本，未將節點退回 `Proposed`。 |
| `domain/decision/types.go:106-108` | 終態只有 `Superseded` 與 `Dropped`，不包含 `Active`。 |

#### 反向查證

已檢查其他可能阻止此操作的程式層。

1. `domain/identity/types.go:88-108` 允許具有合法擁有者的 Agent 建立 Actor。
2. `adapters/httpapi/decision_handler.go:605-655` 的冪等寫入處理負責請求標頭、指紋及交易執行，未增加生命週期授權。
3. `backend/migrations/001_stage1_mvp.up.sql:64-69` 允許 Agent 寫入事件，限制為必須具有擁有者。
4. `adapters/httpapi/p2_auth_gate_test.go:759-780、803-812` 已存在先由 seller 確認節點為 Active，再以 builder JWT 修改摘要並取得 200 的測試。
5. `adapters/httpapi/p2_auth_gate_regression_test.go:3286-3308` 已證明一般 builder 可以透過實際 HTTP API 核發 PAT。

現有程式路徑未見能阻止上述 Agent 寫入的授權檢查。

這項發現來自靜態程式追蹤。因唯讀限制，本輪未實際發送 PATCH 或寫入資料庫。

#### 建議修正與驗收條件

- 在 `ReviseNodeTx` 取得目前節點狀態後，限制 Agent 僅能修訂 `Proposed` 節點。
- 對不符合條件的 Agent 回傳 HTTP 403，並確保節點內容、版本、事件及下游狀態均未改變。
- 補上透過一般業務角色核發 PAT 的 HTTP 整合測試，涵蓋 `Proposed` 可修改、`Active` 不可修改，以及其他非 `Proposed` 狀態。
- 保留既有合法人類修訂及下游 Stale 傳播測試。

### [建議] R10-S1｜有效 Gate 查詢仍未核對目標版本

延續 R9-S1。

**證據**

- `ports/auditstore/store.go:198`
- `adapters/postgres/gate_repo.go:184-206`

`FindLatestActiveGate` 雖然讀取 `target_aggregate_version`，但介面未接收預期目標版本，SQL 第 194 行亦未將版本納入查詢條件。

實測命令：

```text
rg -n 'FindLatestActiveGate' backend/internal -g '!*test.go'
exit 0
```

僅命中介面及 PostgreSQL 實作，未找到正式授權消費端。

目前仍缺少正式操作採用過期目標版本授權的證據，未同時符合第二層重大三條件。建議在後續階段使用此查詢作為授權依據前，加入版本一致性檢查。

## 二、第 9 輪問題複核

### R9-B1｜Agent PAT 禁止讀取原始稽核事件

**判定：已修正。**

已逐項對照 `review-p2-r9.md:51-56` 的修正及驗收條件。

| 查核項目 | 結果與證據 |
|---|---|
| 分離原始稽核與一般業務讀取權限 | 通過。`adapters/authz/authorizer.go:79-95` 已拆分 `decision:read` 及 `audit:read`。 |
| 授權器拒絕 Agent | 通過。`adapters/authz/authorizer.go:35-40、88-95` 同時辨識 `is_agent` claim 及 `agent` 角色。 |
| HTTP 端點拒絕 Agent | 通過。`adapters/httpapi/decision_handler.go:149-154、511-525` 在解析 BU 及查詢事件前拒絕 Agent。 |
| 有、無 `bu_id` 均受保護 | 通過。`adapters/httpapi/p2_auth_gate_regression_test.go:3328-3348` 分別執行兩種查詢。 |
| 一般業務角色實際核發 PAT | 通過。同檔第 3286–3308 行透過 `POST /api/v1/me/tokens` 核發 builder 及 seller PAT。 |
| 驗證 403 且無原始資料洩漏 | 通過。同檔第 3310–3346 行建立含辨識字串的事件，再檢查 HTTP 403、Content-Type 及回應內容。 |
| 合法人類正向對照 | 通過。同檔第 3397–3412 行檢查 builder 與 auditor 取得 200，且回應確實包含測試資料。 |
| 保留 Agent 一般業務讀取 | 通過。同檔第 3414–3417 行檢查 builder PAT 仍可取得決策節點。 |
| 保留管理員隔離測試 | 通過。同檔第 2987、3255 行及本輪累積 diff，既有管理員隔離測試仍存在。 |

另確認 `adapters/httpapi/p2_auth_gate_test.go:330-339` 的測試伺服器確實將稽核端點置於 `AuthMiddleware` 之下。

這些測試具備有效的正向及反向對照，可排除僅因 PAT 無效、查詢沒有資料或端點全面禁止存取而取得表面通過的情況。

### 禁止 Agent 開立 role_grant 與 data_erasure

**判定：本輪新增限制已實作，具有測試證據。**

- `adapters/authz/authorizer.go:129-145` 對指定 Gate 類型拒絕 Agent。
- `adapters/httpapi/gate_handler.go:104-129` 在解碼請求後傳入實際 `gate_id` 重新授權，並額外拒絕上述兩種 Gate。
- `application/gate/service.go:219、571` 在應用服務層執行 Agent 限制。
- `adapters/httpapi/p2_auth_gate_regression_test.go:3350-3395` 實際發送兩種開立請求並檢查 403。

### R9-S1｜有效 Gate 查詢未核對目標版本

**判定：尚未修正，維持建議。** 詳見 R10-S1。

## 三、變更範圍與交接紀錄

| 查核項目 | 結果 |
|---|---|
| 工作目錄 HEAD | `git rev-parse HEAD` 與指定受審版本一致。 |
| 基準祖先關係 | `git merge-base --is-ancestor c3ef5da HEAD`，exit 0。 |
| 累積變更 | `git diff --stat c3ef5da HEAD`，25 個檔案，新增 11,116 行、刪除 28 行。 |
| 修改範圍 | `git diff --name-status c3ef5da HEAD` 對照 `docs/plan/stage1-mvp-plan.md:94`，未發現超出 P2 允許範圍的檔案。 |
| 共用契約 | `git diff --quiet c3ef5da HEAD -- docs/acceptance/stage1-mvp.md backend/internal/ports backend/internal/adapters/httpapi/problem.go`，exit 0。 |
| 追蹤檔案狀態 | `git diff --quiet HEAD`，exit 0。 |
| 本機遠端追蹤分支 | `git branch -avv` 顯示本機分支與 `origin/feat/stage1-mvp-p2-auth-gate` 均為 `987da9f`。 |
| 交接紀錄 | `handoff-p2.md:15-29` 所列 R9-B1 修正、測試名稱、部分驗收結果及執行目錄與現有證據相符。 |

本輪未執行 `git fetch`，無法從遠端伺服器重新確認分支頂端。

## 四、BDD 驗收核對

### 4.1 規格、核准紀錄與歷史鏈

**結果：通過。**

實際執行：

```text
python3 -B ~/playground/workflow/bdd-acceptance/tools/ac_trace.py \
  --verify-chain \
  ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md
```

結果為 exit 0，工具輸出「結論：通過」，v1 通過。

其他查核結果：

- 核准紀錄目錄僅有 `acceptance-approval-v1.md`。
- `git ls-files --error-unmatch acceptance-approval-v1.md`，exit 0。
- 紀錄 worktree 內的 `git diff --quiet HEAD -- acceptance-approval-v1.md`，exit 0。
- `git log --oneline -- acceptance-approval-v1.md` 顯示 `6793dae` 初次核准及 `33e8a91` 指紋表修正。
- `git rev-parse HEAD:docs/acceptance/stage1-mvp.md` 輸出 `460bb5bb1ae9951a887c8eacf29436fa33e394b2`，與 `acceptance-approval-v1.md:6`、`acceptance-run-p2.md:17` 一致。
- `acceptance-approval-v1.md:8-18` 記載 19 個新增案例，無人工例外。沒有修改後仍標為既有的案例，亦無延後驗證例外。
- 規格檔在本次累積變更中沒有差異，未發現透過非情境區段改變驗收條件的情形。

`docs/plan/stage1-mvp-plan.md:68-85` 的最終 4.6／4.7 驗收指令包含逐版核對及完整 `--run`，未附帶 `--cases`、`--regression` 或改寫結束碼的包裝。

### 4.2 七項案例與關鍵斷言

| 案例 | 核對內容 | 測試證據 |
|---|---|---|
| S1MVP_S01_1 | OIDC 登入、Session、目錄角色及 BU | `adapters/httpapi/p2_auth_gate_test.go:427-480` |
| S1MVP_S01_2 | 未登記及停用帳號拒絕登入、不派發 Session | 同檔第 481–523 行 |
| S1MVP_S01_3 | PAT 核發、雜湊儲存、撤銷及停用擁有者 | 同檔第 524–652 行 |
| S1MVP_S01_4 | 無效簽章、未驗證信箱、JWKS 500 與逾時 | 同檔第 653–703 行 |
| S1MVP_S03_1 | seller 確認生效及下游 Stale 傳播 | 同檔第 721–827 行 |
| S1MVP_S03_2 | Gate 職責分離、禁止角色、必簽角色及第二票生效 | 同檔第 828–1156 行 |
| S1MVP_S03_3 | 付費客戶數 0／1 的 Drop 風險邊界 | `domain/gate/p2_drop_boundary_test.go:33-101` |

規格依據為 `docs/acceptance/stage1-mvp.md:38-41、69-71`，測試清單為 `docs/acceptance/stage1-mvp.tests.md:8-14`。

獨立解析 `data-sources.jsonl`、JUnit 及測試清單，七案均宣告 `fake`，各自對應一筆清單及一筆 JUnit 測試。資料模式與該階段核准的本機 OIDC、PostgreSQL 測試環境及領域狀態機測試相符。

### 4.3 紅燈證據及測試變更

`red-p2.md:10-34` 記載紅燈版本 `a9be353`、測試指令 exit 1，以及七項案例失敗。

本輪獨立解析：

```text
.scratch/ac-runs/c66af09c/go-junit.xml
```

取得 4 個 testsuite、34 筆測試、9 筆 failure、0 error、0 skipped。七項指定案例均有失敗，另兩筆為 S01_2 的子測試。

原始失敗內容包括登入、Token、確認及 Gate 端點回傳 500，以及 Drop 政策尚未實作。與紅燈階段的未實作功能相符。

紅燈後測試變更查核：

- `git merge-base --is-ancestor a9be353 HEAD`，exit 0。
- `acceptance-run-p2.md:42-46` 記載 HTTP 測試檔新增 265 行、刪除 54 行。
- `git diff a9be353 HEAD -- backend/internal/adapters/httpapi/p2_auth_gate_test.go` 顯示 S01_2 展開子測試迴圈，保留原有拒絕登入斷言。S01_4 增加未派發 Session 檢查，S03_2 增加第二票立即生效及實際票數檢查。
- `git diff --quiet a9be353 HEAD -- backend/internal/domain/gate/p2_drop_boundary_test.go`，exit 0。

未發現透過刪除關鍵斷言或降低預期結果取得通過的情形。

### 4.4 本輪綠燈及 R9-B1 實測證據

`acceptance-run-p2.md:7-26` 記載七案通過，測試指令 exit 0，執行目錄與受審版本一致。

本輪使用 Python `xml.etree.ElementTree` 獨立解析：

```text
.scratch/ac-runs/5c31f661/go-junit.xml
```

| 項目 | 實測解析結果 |
|---|---:|
| testsuite | 8 |
| testcase | 67 |
| failure | 0 |
| error | 0 |
| skipped | 0 |

三項新增回歸測試均實際存在於 JUnit，且沒有 failure、error 或 skipped 子節點。

| 測試 | JUnit 結果 |
|---|---|
| `TestAuthorizer_AgentAuditReadIsolationAndForbiddenGateOpen` | 通過 |
| `TestOpenGateTx_RejectsAgentForRoleGrantAndDataErasure` | 通過 |
| `TestP2_R9B1_AgentPATCannotReadRawAuditEvents` | 通過，記錄耗時 0.2800 秒 |

`handoff-p2.md:27` 記載的 `ac_trace.py` exit 3，符合 `~/playground/workflow/bdd-acceptance/tools/ac_trace.py:2307` 對部分驗收的結束碼定義，不列為測試失敗。

七案部分驗收已達成，不能取代最終 19 案完整驗收，也未涵蓋本輪發現的 Agent 修改 Active 節點問題。

## 五、驗證結果

### 本輪獨立執行

| 命令／檢查 | 結果 |
|---|---|
| `git diff --check c3ef5da HEAD` | exit 0 |
| `git diff --quiet HEAD` | exit 0 |
| `git merge-base --is-ancestor c3ef5da HEAD` | exit 0 |
| `git merge-base --is-ancestor a9be353 HEAD` | exit 0 |
| `gofmt -l backend` | exit 0，無輸出 |
| `bash -n scripts/verify-phase.sh` | exit 0 |
| `bash -n scripts/run-acceptance-tests.sh` | exit 0 |
| `ac_trace.py --verify-chain` | exit 0，v1 通過 |
| 核准紀錄追蹤及工作目錄差異檢查 | exit 0 |
| 紅燈 JUnit 解析 | exit 0，七案均有失敗證據 |
| 綠燈 JUnit 及資料來源解析 | exit 0，67 筆測試，零失敗、錯誤及跳過 |

### 交接紀錄提供的執行結果

`handoff-p2.md:24-27` 記載：

- `bash scripts/verify-phase.sh`，exit 0。
- `go vet ./...` 通過。
- `go test -race -count=1 ./...` 通過。
- P2 七案部分驗收通過，測試指令 exit 0，驗收工具 exit 3。

上述 Go 測試結果採用交接紀錄及現存驗收產物，本輪未重新執行。

## 六、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | 包含 Go 編譯、測試快取及資料庫整合測試，超出嚴格唯讀範圍。 |
| `go vet ./...` | 可能建立或更新 Go 建置快取。 |
| `go test -race -count=1 ./...` | 需要建置產物、測試快取及資料庫 schema 寫入。 |
| `ac_trace.py --run --cases ...` | 需要建立執行目錄、JUnit、資料來源紀錄及驗收報告。 |
| R10-B1 實際 PAT PATCH 重現 | 需建立 Token、決策節點及寫入事件，違反本輪唯讀要求。 |
| 全量 19 案 `ac_trace.py --run` | `handoff-p2.md:28-29` 記載後續階段尚未完成，且完整驗收需要寫入產物。 |
| Google 正式 OIDC 環境 | 本階段核准資料模式為 fake，既有測試使用本機 OIDC/JWKS 伺服器。 |
| 遠端分支即時狀態 | 未執行會更新 Git 參考的 `git fetch`。 |

## 七、試跑觀察

- R9-B1 的 HTTP 整合測試同時檢查拒絕結果、敏感內容未洩漏及合法角色正向存取，足以支持本輪指定修正已生效。
- R9-S1 仍未找到正式授權消費端，維持建議等級。
- 七項階段驗收與新增三項回歸測試均有通過證據，但現有驗收未限制 Agent 對已生效決策內容的直接修訂。R10-B1 屬第一層權限缺陷，修正後須重新送審。

審查結論：需修正