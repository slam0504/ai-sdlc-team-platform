# stage1-mvp-p2 第 6 輪獨立審查紀錄

基準 SHA：c3ef5dabe9db3ddb2360144e21c4f0d7c4e83556
受審 SHA：51074b8a3cc215684ca91cefe1c034984558dea0

**本輪需修正，共 1 項阻塞、2 項建議。** 第 5 輪指定的 R5-B1、R5-B2、R5-B3、R5-S1、R5-S2 均已有實質修正。完整審查另發現 `role_grant` 的 BU 授權範圍未與實際簽核人的權限核對。

P2 七項部分驗收均有通過證據，原始 JUnit 共 57 筆，零失敗、錯誤及跳過。

本輪依 `git-branch-workflow` 草案第 4.4 節及 `bdd-acceptance` skill 執行一般審查，未採用 3C 確認輪。全程唯讀，未修改檔案或執行 Git 寫入操作。

以下程式路徑省略 `backend/internal/`，紀錄檔路徑以 `../ai-sdlc-team-platform-records/stage1-mvp/` 為基準。

## 一、問題清單

### [阻塞] R6-B1｜role_grant 未核對申請授權的 BU 與簽核人的 BU 權限

屬第一層權限缺陷。

**規範依據**

- `policy/gate-signoff-matrix.yaml:231-249` 將跨 BU 角色變更列為高風險操作，要求 `bu_owner` 與 `platform_admin` 雙簽，並綁定 `requested_bu_scopes`。
- `../ai-sdlc-team-blueprint/docs/03-architecture/identity-rbac.md:75-80、94` 將 `bu_owner` 權限限定於指定 BU。
- `../ai-sdlc-team-blueprint/docs/03-architecture/gate-authorization-matrix.md:47、62-63` 要求鎖定角色差異與 BU 範圍，由具授權的人員完成簽核。

**程式查證**

| 檢查位置 | 實際行為 |
|---|---|
| `adapters/httpapi/gate_handler.go:57-71` | 只核對呼叫者能否存取 URL 中的 BU。 |
| `adapters/httpapi/gate_handler.go:88-129` | 開單時將請求提供的 bindings 傳入應用層。 |
| `application/gate/service.go:276-303` | 查核目標帳號、撤銷版本與 `target_principal_id`，未核對申請的 BU 範圍。 |
| `domain/gate/aggregate.go:370-405、434-438` | `requested_bu_scopes` 僅須為非空字串。 |
| `application/gate/service.go:726-740` | 簽核前重新確認目標帳號狀態與撤銷版本，未核對申請的 BU 範圍。 |
| `domain/gate/aggregate.go:205-234、274-302` | 簽核人角色、作者排除、重複投票及票數符合條件後即可生效。 |

額外實測：

```text
rg -n 'requested_bu_scopes' backend/internal -g '!*test.go'
```

exit 0，唯一命中為：

```text
backend/internal/domain/gate/aggregate.go:436
```

已反向查證 HTTP 授權、應用層目標查核及領域層簽核判定，未找到其他等價的 BU 範圍防護。

**影響**

當 Gate 所屬 BU 與實際申請授權的 BU 不一致時，目前實作仍可能由僅具 Gate 所屬 BU 權限的 `bu_owner` 完成雙簽，產生超出其授權範圍的 `active` 決議。

現有正常路徑測試 `adapters/httpapi/p2_auth_gate_regression_test.go:627-675` 使用相同的 Gate BU 與申請 BU，無法辨識此缺陷。第 6 輪已提供單一 BU owner 的測試資料，見同檔 `2342-2352`。

本輪確認的是簽核決議本身的授權缺口，尚未實測後續角色異動或實際提權。

**修正與驗證要求**

1. 明確定義 `requested_bu_scopes` 的合法格式及授權範圍判定。
2. 在簽核生效前確認 `bu_owner` 的權限涵蓋其核准的 BU。
3. 補入單一 BU owner、跨 BU 申請及合法同 BU 雙簽的整合測試。
4. 被拒絕的簽核不得產生 `GateDecisionActivated`，亦不得將投影更新為 `active`。

若跨 BU 申請已有另外核准的簽核權責規則，應附上該規則及對應實作證據重新判定。

### [建議] R6-S1｜有效 Gate 查詢仍未核對目標版本

延續 R5-S3。

**證據**

- `ports/auditstore/store.go:198`
- `adapters/postgres/gate_repo.go:184-204`
- `adapters/httpapi/p2_auth_gate_regression_test.go:555-563`

`FindLatestActiveGate` 已過濾逾期資料，查詢條件仍未包含目標版本。

實測 `rg -n 'FindLatestActiveGate' backend/internal` exit 0，目前命中介面、實作、測試替身及回歸測試，未找到正式授權消費端。

建議於後續階段採用此查詢作為生效授權依據前，加入目標版本一致性檢查。目前尚無正式消費路徑的證據，維持建議。

### [建議] R6-S2｜併發測試清理逾時未留下失敗訊息

**證據**

- `adapters/httpapi/p2_auth_gate_regression_test.go:1648-1656、1827、2084、2393`

第 6 輪透過 `defer` 釋放交易，並設定等待 goroutine 退出的時間上限，已改善永久等待風險。

其中 `1652-1655` 的三秒逾時分支沒有記錄錯誤。若交易未能及時結束，測試輸出無法直接指出清理異常。

建議逾時時使用 `t.Errorf` 留下診斷資訊。現有證據未顯示已發生交易洩漏，故不列阻塞。

## 二、第 5 輪指定修正複核

### R5-B1｜鎖後重取決議時間及期限重驗

**判定通過。**

- `adapters/postgres/gate_repo.go:30-63`  
  `decision_node` 取得稽核鏈鎖，`role_grant` 依序取得目錄使用者列鎖及稽核鏈鎖。
- `application/gate/service.go:429-444`  
  `approve` 取得目標鎖後重新讀取時間，將同一時間寫入 `decideParams.Now` 並重新檢查期限。
- `application/gate/service.go:453-484`  
  到期時執行 `MarkExpired`，寫入事件及投影後返回，不會繼續執行 `gd.Decide`。
- `domain/gate/aggregate.go:195-196、238-245`  
  `CanDecide` 負責資格查核，正式決議另行檢查期限。

**回歸測試查證**

`adapters/httpapi/p2_auth_gate_regression_test.go:1952-2198`

測試於確認 PostgreSQL 鎖等待後才推進時鐘，且阻塞交易未修改目標版本。

| 驗證內容 | 行號 |
|---|---|
| 確認正在等待指定交易 | 2138-2143 |
| 等鎖期間跨過期限 | 2145-2147 |
| HTTP 409 及 Problem Details | 2166-2177 |
| 投影狀態為 `expired` | 2180-2187 |
| 僅一筆過期事件，沒有生效事件 | 2189、1500-1505 |
| 目標版本維持不變 | 2191-2197 |

既有 JUnit 中 `TestP2_R5B1_GateExpiresWhileWaitingOnTargetLock` 通過。

### R5-B2｜單次目錄快照核對 JWT 撤銷版本

**判定通過。**

`application/authsvc/service.go:221-255` 已依序完成：

1. 驗證 JWT 並取得 `epoch`。
2. 單次呼叫 `LookupByUserID`。
3. 使用同一筆使用者資料檢查 `Disabled` 及 `RevocationEpoch`。
4. 檢查通過後，以同一筆資料建立 Principal。

`adapters/postgres/auth_store.go:73-93` 的單次 SQL 同時取得角色、BU、群組、停用狀態與撤銷版本。

已確認 `authenticateJWT` 不再先呼叫 `IsRevoked`，再另行取得授權資料。

**回歸測試查證**

`adapters/httpapi/p2_auth_gate_regression_test.go:2200-2335`

- `2214-2228` 在實際目錄查詢前更新角色與 BU，透過真正的 `UpsertUser` 寫入。
- `2290-2305` 舊 JWT 存取 `/me` 與新增 BU 均須回傳 401。
- `2308-2314` 確認目錄版本已增加至 2。
- `2316-2334` 新版 JWT 可正常取得 200。

測試替身只控制目錄異動時機，仍使用實際 PostgreSQL 儲存及 JWT 驗證流程，未發現過度 mock。

既有 JUnit 中 `TestP2_R5B2_JWTRejectsStaleEpochWhenDirectoryUpsertedBeforeLookup` 通過。

### R5-B3｜DisableUser 同交易持列鎖授權與停用撤銷

**判定通過。**

| 檢查內容 | 證據 |
|---|---|
| 交易管理器為必要依賴 | `application/authsvc/service.go:59-63` |
| 交易內取得目標使用者 | `application/authsvc/service.go:337-345` |
| 交易內查詢加上 `FOR UPDATE` | `adapters/postgres/auth_store.go:73-85` |
| 核對目標的全部 BU | `application/authsvc/service.go:347-356` |
| 交易內執行 Authorizer | `application/authsvc/service.go:358-378` |
| 停用並遞增撤銷版本 | `adapters/postgres/auth_store.go:178-198` |
| 同交易撤銷所有 PAT | `application/authsvc/service.go:380-398`、`adapters/postgres/auth_store.go:321-337` |

已確認目標使用者的授權判定、停用與 PAT 撤銷均使用同一個 `txCtx`。

**回歸測試查證**

`adapters/httpapi/p2_auth_gate_regression_test.go:2337-2505`

- `2342-2352` 建立僅能管理 `bu-alpha` 的 owner。
- `2428、2458-2466` 阻塞停用交易並先提交目標使用者的 BU 擴張。
- `2486-2499` 驗證拒絕停用、帳號仍有效且撤銷版本維持 2。
- `2501-2504` 驗證原 PAT 仍能使用。

既有 JUnit 中 `TestP2_R5B3_DisableUserSerializesBUExpansionUnderRowLock` 通過。

### R5-S1｜避免併發測試失敗路徑永久等待

**原建議已落實。**

`adapters/httpapi/p2_auth_gate_regression_test.go`：

- `1579、1775、1954、2339` 設定 15 秒 context 期限。
- `1650、1827、2084、2393` 設定交易釋放與清理。
- `1543、1710、1889、2129、2455` 使用非同步 HTTP 結果傳遞。
- `1526-1532` 監聽提前返回及逾時。

剩餘的清理逾時診斷問題另列 R6-S2。

### R5-S2｜精準識別本次測試的 PostgreSQL 鎖等待

**判定通過。**

`adapters/httpapi/p2_auth_gate_regression_test.go:1508-1533` 已同時核對：

- `current_database()`
- `wait_event_type = 'Lock'`
- 指定阻塞交易 PID 是否存在於 `pg_blocking_pids(pid)`
- 指定 SQL 查詢特徵

`2138、2458` 分別針對 Gate 目標鎖及目錄使用者列鎖確認等待關係。

已排除只要資料庫存在其他鎖等待就誤判成功的原始問題。

## 三、階段範圍與交接核對

### 3.1 Git 版本與修改範圍

| 實測命令 | 結果 |
|---|---|
| `git rev-parse HEAD origin/feat/stage1-mvp origin/feat/stage1-mvp-p2-auth-gate` | exit 0，依序為 `51074b8`、`c3ef5da`、`51074b8` |
| `git merge-base --is-ancestor c3ef5da HEAD` | exit 0 |
| `git merge-base --is-ancestor stage1-mvp-base-v3 HEAD` | exit 0 |
| `git merge-base --is-ancestor a9be353 HEAD` | exit 0 |
| `git diff --stat c3ef5da HEAD` | exit 0，25 個檔案，新增 9,401 行、刪除 24 行 |
| `git diff --stat bd9c406 HEAD` | exit 0，5 個檔案，新增 790 行、刪除 99 行 |
| `git diff --check c3ef5da HEAD` | exit 0 |
| `git diff --quiet HEAD` | exit 0 |
| `git status --porcelain` | exit 0，無輸出 |
| `git diff --quiet c3ef5da HEAD -- backend/internal/ports backend/internal/adapters/httpapi/problem.go` | exit 0 |

逐項對照 `docs/plan/stage1-mvp-plan.md:94`，本次 25 個變更檔案均位於 P2 允許範圍。驗收清單為新增 7 行、刪除 0 行，未發現越界修改。

### 3.2 交接紀錄

- `handoff-p2.md:11-13` 的分支、受審版本及基準版本符合本輪 Git 查詢。
- `handoff-p2.md:15-28` 的五項修正均有對應程式及測試。
- `handoff-p2.md:33-36` 正確區分階段驗證、部分驗收及尚未執行的完整驗收。
- `git -C ../ai-sdlc-team-platform-records/stage1-mvp branch --show-current` 回傳 `workflow-records`，exit 0。

核准紀錄、紅燈證據、部分驗收報告及交接紀錄均已追蹤，且與紀錄分支 HEAD 相同，相關 `git ls-files --error-unmatch` 與 `git diff --quiet HEAD` 串接 exit 0。

## 四、BDD 驗收審查

### 4.1 七項案例與關鍵斷言

規格依據為 `docs/acceptance/stage1-mvp.md:38-41、69-71`。

下表中的 HTTP 測試位置以 `adapters/httpapi/p2_auth_gate_test.go` 為準。

| 案例 | 實際檢查內容 | 證據行號 | 結果 |
|---|---|---|---|
| S01_1 | OIDC 登入、JWT、使用者角色、BU 與群組 | 427-478 | 通過 |
| S01_2 | 未登錄及停用帳號回傳 403、Problem Details、不派發 Session | 481-521 | 通過 |
| S01_3 | PAT 核發、SHA-256、owner、撤銷及停用後 401 | 524-632 | 通過 |
| S01_4 | 無效簽章、未驗證信箱、JWKS 500 及逾時 | 653-702 | 通過 |
| S03_1 | Seller 確認生效、兩種關聯的下游 Stale 傳播及原因 | 721-825 | 通過 |
| S03_2 | 自審、禁止角色、缺少 seller、重複投票及雙簽生效 | 828-1156 | 通過 |
| S03_3 | 付費客戶數 0／1 的 Drop 邊界 | `domain/gate/p2_drop_boundary_test.go:16-100` | 通過 |

另核對 `p2_auth_gate_test.go:224-239`，`SetUser` 會重設前次故障設定，因此未驗證信箱案例不會沿用上一筆無效簽章故障。

### 4.2 紅燈證據

`red-p2.md:9-24、26-35` 記錄紅燈版本 `a9be353`、測試指令 exit 1 及七項案例失敗。

獨立解析 `.scratch/ac-runs/c66af09c/go-junit.xml`，結果為：

- 34 筆測試。
- 9 筆 failure。
- 0 筆 error。
- 0 筆 skipped。

其中包含 S01_2 的兩筆子測試。原始失敗內容可見目錄載入尚未實作、HTTP 操作未完成及 `EvaluateDropPolicy` 尚未實作。

紅燈 commit 尾端實測：

```text
Refs: stage1-mvp-plan-v1
Phase: stage1-mvp-p2
```

`git merge-base --is-ancestor a9be353 HEAD` exit 0，紅燈版本可追溯至本次受審版本。

### 4.3 紅燈後的測試修改

`git diff --stat a9be353 HEAD -- '*_test.go'` exit 0，共 7 個檔案，新增 3,974 行、刪除 54 行。

重點核對：

- S01_2 原本的子測試改為迴圈直接驗證，403、Content-Type 及禁止派發 Session 的斷言均保留，見 `p2_auth_gate_test.go:499-521`。
- S01_3 增加明文洩漏及停用後 JWT、PAT 失效檢查，見 `:620-632`。
- S01_4 增加故障情境不得派發 Session 的檢查，見 `:635-651、669-702`。
- S03_2 明確驗證第二位合規簽核人完成後立即生效，且核准筆數為 2，見 `:1142-1155`。
- `p2_drop_boundary_test.go` 未出現在紅燈後的測試差異中。

未發現刪除必要案例或削弱既有斷言。

### 4.4 資料來源、測試清單及原始產物

本輪使用 `python3 -B` 唯讀解析既有 JUnit 及 `data-sources.jsonl`，exit 0。

| 執行目錄 | 測試數 | 失敗 | 錯誤 | 跳過 | 資料來源 |
|---|---:|---:|---:|---:|---:|
| `c66af09c` | 34 | 9 | 0 | 0 | 10 |
| `23099581` | 57 | 0 | 0 | 0 | 10 |

最新報告的 10 筆資料來源均為 `fake`，逐筆核對測試清單與 JUnit 名稱均相符，包含 P1 三案及 P2 七案。

`adapters/httpapi/p2_auth_gate_test.go:241-349` 的測試環境使用本機 fake OIDC、實際 PostgreSQL repository、交易管理器、JWT 驗證及 HTTP handler。`domain/gate/p2_drop_boundary_test.go:16-100` 直接驗證領域物件，符合各自核准的資料模式。

### 4.5 核准鏈及 BDD v5 新增六項

| 項目 | 查核結果 |
|---|---|
| 完整核准版本鏈 | 紀錄目錄僅有 v1，`ac_trace.py --verify-chain` exit 0。 |
| 非情境區段變動 | `git diff --quiet 6195c43 HEAD -- docs/acceptance/stage1-mvp.md` exit 0，整份規格未變。 |
| 4.6／4.7 驗證指令 | `docs/plan/stage1-mvp-plan.md:68-85` 包含逐版核對及完整 `--run`，未使用 `--cases`、`--regression` 或改寫結束碼。 |
| 跨階段測試修改 | 對 `cddc7f3` 已有的測試檔執行 `git diff --quiet`，exit 0。P2 測試差異見 4.3。 |
| 既有案例分類 | `acceptance-approval-v1.md:8-9` 記錄 19 案均為新增，本次未修改規格或重新分類。 |
| 核准紀錄來源與歷史 | 核准檔已追蹤且與 HEAD 相同，歷史為 `6793dae`、`33e8a91`。`git log --oneline 85fd20a..HEAD -- acceptance-approval-v1.md` exit 0，無輸出。 |

`acceptance-approval-v1.md:11-15` 無核准例外，沒有需要另外核對的延後驗證案例。

核准、紅燈及部分驗收報告記載的規格雜湊一致：

```text
460bb5bb1ae9951a887c8eacf29436fa33e394b2
```

證據為 `acceptance-approval-v1.md:3-9`、`red-p2.md:13-16`、`acceptance-run-p2.md:15-18`。

## 五、驗證結果

### 5.1 本輪獨立執行

| 項目 | 實測結果 |
|---|---|
| Git 版本、祖先及修改範圍核對 | exit 0，詳見第三節 |
| `git diff --check c3ef5da HEAD` | exit 0 |
| `git diff --quiet HEAD` | exit 0 |
| `gofmt -l backend` | exit 0，無輸出 |
| 紀錄分支核准檔追蹤及內容核對 | exit 0 |
| `python3 -B …/ac_trace.py --verify-chain …/acceptance-approval-v1.md` | exit 0，v1 通過 |
| Python 唯讀解析原始 JUnit、JSONL 及測試清單 | exit 0，詳見第四節 |

### 5.2 交接紀錄提供的驗證結果

依 `handoff-p2.md:31-36` 與 `acceptance-run-p2.md:1-26`：

| 項目 | 交接結果 | 本輪核對程度 |
|---|---|---|
| `bash scripts/verify-phase.sh` | exit 0 | 已讀腳本及交接，未重跑 |
| `go vet ./...` | 通過 | 未獨立重跑 |
| `go test -race -count=1 ./...` | 通過 | 未獨立重跑 |
| `ac_trace.py --run --cases ...` | exit 3，7 案通過 | 已讀報告及原始產物 |
| 底層驗收測試指令 | exit 0 | 報告第 14 行 |
| JUnit | 57 筆全過 | 本輪獨立解析確認 |

### 5.3 階段完成條件

| 完成條件 | 判定 |
|---|---|
| P2 紅燈證據 | 通過，見 4.2 |
| S01_1 至 S01_4 | 部分驗收通過，見 4.1 |
| S03_1 至 S03_3 | 部分驗收通過，見 4.1 |
| 核准鏈及測試清單 | 通過，見 4.4、4.5 |
| 修改範圍 | 通過，見 3.1 |
| R5 指定五項修正 | 已落實，見第二節 |
| 交接版本一致性 | 通過，見 3.2 |
| 高風險角色授權的 BU 範圍一致性 | 未通過，見 R6-B1 |

## 六、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15-19` 包含 Go 建置及整合測試，涉及寫入。 |
| `go vet ./...` | 可能建立建置快取與暫存檔。 |
| `go test -race -count=1 ./...` | 涉及編譯產物、PostgreSQL 測試 schema 建立及清理。 |
| `ac_trace.py --red`、`ac_trace.py --run --cases ...` | 會建立測試目錄、JUnit 與驗收產物。 |
| 完整 19 案驗收 | P3–P5 尚未完成，且完整驗收涉及寫入，見 `handoff-p2.md:35-36`。 |
| 第 6 輪三支新增回歸測試獨立重跑 | 需要資料庫異動及交易控制，已核對程式與既有 JUnit。 |
| R6-B1 動態重現 | 需建立測試帳號、Gate 及簽核交易。本輪依實際授權與領域程式路徑判定。 |
| 真實 Google OIDC | `docs/acceptance/stage1-mvp.md:38-41` 核准使用本機 fake OIDC。 |
| 即時遠端分支狀態 | 僅核對本機遠端追蹤分支，未執行會更新 Git 狀態的 `git fetch`。 |

## 七、試跑觀察

1. **第 6 輪併發回歸測試具備實質驗證能力。** 既有 JUnit 從第 5 輪的 54 筆增加至 57 筆，三支新增測試均有執行且通過，見 `.scratch/ac-runs/23099581/go-junit.xml`。

2. **部分驗收結束碼使用正確。** `handoff-p2.md:34` 記錄部分驗收 exit 3，`acceptance-run-p2.md:14` 記錄底層測試 exit 0，符合 BDD 部分驗收定義。

3. **系統 Git 的唯讀環境限制。** 初次 Git 查詢嘗試建立 xcrun 快取，遭沙箱拒絕。後續改用 `/Library/Developer/CommandLineTools/usr/bin/git` 並設定 `GIT_OPTIONAL_LOCKS=0` 完成核對，未提升權限。

4. **目前仍不符合 3C 確認輪前提。** R6-B1 涉及角色授權範圍，依草案 `git-branch-workflow-draft.md:146-154` 屬第一層硬阻塞。修正並重新驗證後，應以最新階段分支頂端重新送審。

審查結論：需修正