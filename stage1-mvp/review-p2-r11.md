# stage1-mvp-p2 第 11 輪審查紀錄

基準 SHA：c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556
受審 SHA：9ca236bed0dd58217669e5e7bb570425fd132d73

## 一、審查結果

**本輪通過，無阻塞項目，保留 2 項建議。**

依 `git-branch-workflow-draft.md:131-165` 第 4.4 節執行完整審查。本輪為第 11 輪一般審查，適用完整變更範圍。

第 10 輪 R10-B1 已修正。P2 七項完成條件均有通過證據，既有 JUnit 結果與交接紀錄相符。未發現符合第一層硬阻塞或第二層重大三條件的問題。

以下程式路徑省略 `backend/internal/`，紀錄路徑省略 `../ai-sdlc-team-platform-records/stage1-mvp/`。

## 二、問題清單

### [建議] R11-S1｜有效 Gate 查詢尚未核對目標版本

重新查證第 10 輪 R10-S1，問題仍存在。

- `adapters/postgres/gate_repo.go:184-195` 的 `FindLatestActiveGate` 依 BU、目標 ID、Gate ID、狀態與有效期限查詢，未比對目標目前版本。
- `application/gate/service.go:775-817` 已在簽核時檢查目標版本與綁定資料是否變動，但該檢查未涵蓋上述查詢。
- `adapters/httpapi/p2_auth_gate_regression_test.go:556-564` 驗證到期前後的查詢結果，尚未涵蓋目標版本變動。

執行 `rg -n 'ActiveGate|HasActive|FindActive|GetActive' backend`，目前僅找到介面、實作、測試替身及回歸測試，未找到正式授權呼叫端。

**判定**：尚無正式操作採用過期目標版本授權的證據，未同時符合第二層重大三條件。建議後續階段使用此查詢判斷授權前，加入目標版本一致性檢查及回歸測試。

### [建議] R11-S2｜明確定義 PAT scopes 的授權範圍

重新查證第 1 輪 S2，現有實作仍保留此疑義。

- `adapters/httpapi/auth_handler.go:319-336` 接受並回傳 Token scopes。
- `application/authsvc/service.go:205-218、280-288` 保存 scopes，驗證 PAT 後亦將其帶入 Principal。
- `adapters/httpapi/decision_handler.go:124-132、168-181` 的寫入授權依據為角色、擁有者與 BU，未判斷 scopes。
- `docs/plan/stage1-mvp-plan.md:94、96` 將 PAT 派發撤銷列入 P2，MCP 實作則列入 P4。

**判定**：現有規格尚未明定 `mcp:read` 等 scopes 對一般 HTTP API 的限制，因此證據不足以認定 P2 已違反明確授權契約。

建議於 P4 串接前定義 scopes 的適用端點、空值語意及讀寫限制，並加入對應負向測試。

## 三、前輪阻塞項目複查

### R10-B1｜Agent PAT 僅能修訂 Proposed 決策節點

**判定：已修正。**

| 查證項目 | 實際證據 | 結果 |
|---|---|---|
| PAT 身分識別 | `application/authsvc/service.go:205-218`、`domain/identity/types.go:163-171` | PAT 建立 Agent Principal，主要角色為 `RoleAgent` |
| 冪等回放前授權 | `adapters/httpapi/decision_handler.go:300-318、635-648` | 在查詢冪等紀錄之前檢查目前節點狀態 |
| 交易內再次檢查 | `application/decision/service.go:357-383` | 非 Proposed 的 Agent 修訂回傳 `CodeForbidden`，不進入後續傳播 |
| 單元測試 | `application/decision/service_stale_test.go:481-539` | 驗證合法修訂、拒絕修訂、事件數及上下游版本 |
| 實際 PAT 核發及正向修訂 | `adapters/httpapi/p2_auth_gate_regression_test.go:3420-3440、3494-3505` | 透過 HTTP 核發 PAT，驗證 Proposed 修訂成功 |
| Active 及舊冪等鍵重送 | 同檔 `3584-3601` | 三種請求均要求 403，並檢查資料未異動 |
| Stale 修訂 | 同檔 `3618-3630` | 要求 403 與 `application/problem+json` |
| 人類合法修訂 | 同檔 `3646-3667` | 保留人類修訂 Active 及下游 Stale 傳播行為 |

另以 Python 唯讀解析既有 JUnit，確認下列兩項測試均存在，且未記錄失敗、錯誤或跳過。

- `TestReviseNodeTx_RejectsAgentRevisingNonProposedNode`
- `TestP2_R10B1_AgentPATCanOnlyReviseProposedNodes`

## 四、變更範圍與完成條件

### 4.1 變更範圍

依 `docs/plan/stage1-mvp-plan.md:94` 核對 P2 允許修改範圍。

`git diff --stat c3ef5dab 9ca236be` 實測結果為 25 個檔案、11,509 行新增、28 行刪除。

- 變更路徑均位於規劃書允許範圍。
- `git diff --name-status c3ef5dab 9ca236be -- '*_test.go'` 顯示 8 個測試檔均為新增，未刪改基準版本既有測試。
- `docs/acceptance/stage1-mvp.tests.md:8-14` 追加七項 P2 案例，實測差異為新增 7 行、刪除 0 行。
- 紅燈版本至受審版本的 `p2_auth_gate_test.go` 有調整。重新核對 `481-521、653-703、1004-1155`，原拒絕登入、OIDC 異常及雙人簽核斷言均保留，並補強負向案例。

未發現越界修改或透過刪除原驗收斷言取得通過結果。

### 4.2 七項驗收條件

規格依據為 `docs/acceptance/stage1-mvp.md:38-41、69-71`。

| 案例 | 查證內容 | 測試證據 | 既有結果 |
|---|---|---|---|
| S1MVP_S01_1 | OIDC 登入、JWT、角色及 BU | `adapters/httpapi/p2_auth_gate_test.go:427-480` | 通過 |
| S1MVP_S01_2 | 未登錄及停用帳號拒絕登入 | 同檔 `481-523` | 通過 |
| S1MVP_S01_3 | PAT 雜湊保存、撤銷及停用失效 | 同檔 `524-633` | 通過 |
| S1MVP_S01_4 | 無效簽章、未驗證信箱及 JWKS 異常 | 同檔 `635-720` | 通過 |
| S1MVP_S03_1 | Seller 確認及下游 Stale 傳播 | 同檔 `721-827` | 通過 |
| S1MVP_S03_2 | Gate 職責分離、禁止自審及必要簽核角色 | 同檔 `828-1156` | 通過 |
| S1MVP_S03_3 | 付費客戶數 0／1 的 Drop 邊界 | `domain/gate/p2_drop_boundary_test.go:16-101` | 通過 |

另核對核心實作：

- `adapters/oidc/client.go:251-285` 驗證 RS256、Issuer、Audience、期限及已驗證信箱。
- `application/authsvc/service.go:180-218` 檢查 PAT 有效性及擁有者停用狀態。
- `domain/gate/aggregate.go:209-247` 拒絕禁止角色、自審及重複簽核。
- `application/gate/service.go:692-772` 納入原提案者、最後修訂者、節點擁有者與 Agent 擁有者的自審排除判斷。
- `application/decision/service.go:403-459` 檢查傳播方向、循環、節點數上限及 Active 下游狀態。

### 4.3 交接與紅燈證據

| 項目 | 證據 | 判定 |
|---|---|---|
| 分支及審查版本 | `handoff-p2.md:3、11-12` | 與本機 Git 參考一致 |
| 本輪修正摘要 | `handoff-p2.md:15-19` | 與實作及回歸測試一致 |
| 紅燈證據 | `red-p2.md:5-15` | 測試指令 exit 1，符合預期失敗 |
| 紅燈版本祖先關係 | `git merge-base --is-ancestor a9be3538 9ca236be` | exit 0 |
| 部分驗收 | `acceptance-run-p2.md:7-26` | 七案通過，測試指令 exit 0 |
| 尚未驗證事項 | `handoff-p2.md:27-28` | 已揭露全量驗收待後續階段執行 |

## 五、驗證結果

### 5.1 本輪獨立執行的唯讀檢查

| 命令 | 實測結果 |
|---|---|
| `git rev-parse HEAD origin/feat/stage1-mvp origin/feat/stage1-mvp-p2-auth-gate` | exit 0，三項分別符合受審版本、基準版本及受審版本 |
| `git merge-base --is-ancestor c3ef5dab 9ca236be` | exit 0 |
| `git merge-base --is-ancestor a9be3538 9ca236be` | exit 0 |
| `git diff --check c3ef5dab 9ca236be` | exit 0，無輸出 |
| `git diff --quiet 9ca236be --` | exit 0，追蹤中的工作目錄檔案與受審版本一致 |
| `gofmt -l backend` | exit 0，無輸出 |
| `python3 -B` 解析既有 `go-junit.xml` | exit 0，8 個 testsuite、69 筆測試、0 failure、0 error、0 skipped |

JUnit 來源為 `.scratch/ac-runs/c31820a1/go-junit.xml`，與 `acceptance-run-p2.md:26` 記載的執行目錄相符。

### 5.2 階段執行者既有驗證證據

`handoff-p2.md:21-26` 記載：

- `bash scripts/verify-phase.sh` exit 0。
- `go vet ./...` 與 `go test -race -count=1 ./...` 通過。
- `ac_trace.py --run --cases ...` exit 3，指定七案全部通過。

另直接查閱 `/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py:2307`：

```python
return 3 if executing and mode == "partial" else 0
```

因此本次 exit 3 符合部分驗收成功的工具語意，不構成驗證失敗。`acceptance-run-p2.md:1-3` 亦明確限制該報告不得用於 4.6／4.7 完整合併驗收。

## 六、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | 包含 Go 建置快取、測試及資料庫寫入，超出本輪唯讀範圍。 |
| `go vet ./...` | 可能建立或更新 Go 建置快取。 |
| `go test -race -count=1 ./...` | 需要編譯產物及 PostgreSQL 測試 schema 寫入。 |
| `ac_trace.py --run --cases ...` | 需要建立執行目錄、JUnit、資料來源紀錄及驗收報告。 |
| R10-B1 實際 HTTP 與 PostgreSQL 重現 | 需建立 PAT、節點、事件及投影資料。 |
| 全量 19 案驗收 | `handoff-p2.md:27-28` 記載 P3–P5 尚未完成，且執行會寫入產物。 |
| Google 正式 OIDC 環境 | 本階段核准的測試模式為本機模擬 OIDC/JWKS，見 `docs/acceptance/stage1-mvp.md:38-41`。 |
| 遠端分支即時狀態 | 未執行會更新 Git 參考的 `git fetch`，僅核對本機遠端追蹤參考。 |

本輪僅獨立執行唯讀檢查及解析既有驗收產物，未將階段執行者的測試結果列為本輪重新執行的結果。

## 七、試跑觀察

- R10-B1 同時補上冪等回放前與交易內的狀態檢查，回歸測試涵蓋合法操作、拒絕操作及資料未異動，證據足以支持前輪阻塞解除。
- `git` 系統包裝程式曾因唯讀環境無法建立 `xcrun` 快取而輸出警告。後續改用已安裝的 `/Library/Developer/CommandLineTools/usr/bin/git` 執行唯讀核對，相關檢查均取得 exit 0。
- 本輪判定限於 P2 階段送審。完整整合驗證仍須依草案第 4.6 節執行。

審查結論：通過