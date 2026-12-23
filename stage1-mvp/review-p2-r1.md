# stage1-mvp-p2 第 1 輪獨立審查紀錄

基準 SHA：0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc
受審 SHA：4d7165fd39e8839c1cbc1847d627b9379416d1ae

**本輪需修正。** BDD 七案的綠燈紀錄與原始 JUnit 相符，但發現身分驗證、撤權、Gate 職責分離、資料一致性及驗收斷言缺漏，符合草案第 4.4 節第一層硬阻塞條件。

本次以獨立 Reviewer 身分進行嚴格唯讀審查，未修改檔案、未執行 Git 寫入操作。

以下程式路徑以專案根目錄為基準，紀錄檔路徑以 `../ai-sdlc-team-platform-records/stage1-mvp/` 為基準。

## 一、問題清單

### [阻塞] B1｜OIDC 未將身分提供者固定於設定的 Issuer

**證據**

- `backend/internal/adapters/oidc/client.go:138-143`
- `backend/internal/adapters/oidc/client.go:146-170`
- `backend/internal/adapters/oidc/client.go:239-252`

`ExchangeAndVerify` 直接採用 Discovery 回傳的 `doc.Issuer` 作為 JWT 的預期簽發者，只有該欄位空白時才使用設定值。`fetchDiscovery` 也沒有核對兩者是否一致。

因此即使 Discovery 回傳的簽發者與設定不同，後續仍可能接受該簽發者的 Token。

應固定以設定的 Issuer 驗證，Discovery 宣告不一致或缺少必要欄位時拒絕登入，並補上負向測試。

### [阻塞] B2｜PKCE Cookie 未設定密鑰時仍使用公開固定值

**證據**

- `backend/internal/adapters/httpapi/auth_handler.go:35-40`
- `backend/internal/adapters/httpapi/auth_handler.go:99-131`
- `backend/internal/adapters/httpapi/auth_handler.go:142-158`

未提供 `CookieSecret` 時，建構子會採用原始碼內固定的開發密鑰，未限制執行環境。該密鑰用於保護包含 OAuth state、PKCE verifier 與有效期限的 Cookie。

此外，Cookie 未設定 `Secure`，即使部署於正式環境也相同。

應在正式環境拒絕缺少合格密鑰的設定，並依 HTTPS 部署條件啟用安全 Cookie。現有本機 HTTP 測試可保留明確的測試設定。

### [阻塞] B3｜BU Owner 可以停用其他 BU 的帳號

**證據**

- `backend/internal/application/authsvc/service.go:329-360`
- `backend/internal/adapters/authz/authorizer.go:41-56`
- `backend/internal/adapters/postgres/auth_store.go:166-179`

停用帳號只檢查操作人是否具有 `platform_admin` 或 `bu_owner` 角色。傳入授權器的資源 ID 是使用者 ID，而授權器僅對 `bu-` 開頭的資源執行 BU 檢查。

服務沒有查詢目標使用者的 BU 歸屬，隨後直接依 `user_id` 更新帳號。

因此，僅具有單一 BU 管理權限的人員也能停用其他 BU 的帳號。應明確限制 BU Owner 的管理範圍，並補跨 BU 拒絕測試。

### [阻塞] B4｜重新載入假目錄可能恢復已停用帳號及舊 PAT

**證據**

- `backend/internal/adapters/directory/seed_loader.go:83-104`
- `backend/internal/adapters/postgres/auth_store.go:141-151`
- `backend/internal/adapters/postgres/auth_store.go:166-179`
- `backend/internal/application/authsvc/service.go:182-220`
- `policy/gate-signoff-matrix.yaml:15`

`SetDisabled` 會增加撤權版本，Web JWT 也有核對版本。但假目錄重新載入時，`UpsertUser` 會以 YAML 的 `disabled` 覆寫資料庫現況。

PAT 驗證只檢查 Token 自身的撤銷及到期狀態，以及 owner 當下是否停用，沒有核對核發時的撤權版本。

因此，在既有資料庫重新載入原本為啟用狀態的 seed 後，已停用帳號可能恢復啟用，尚未到期的舊 PAT 也可能重新有效。

應避免一般 seed 載入覆寫管理操作造成的停用狀態，並確保停用前核發的 PAT 不會因帳號重新啟用而自行恢復。

此項為程式路徑確認，尚未實際重啟服務重現。

### [阻塞] B5｜Gate 將開單人視為提案作者，無法可靠禁止自審

**證據**

- `backend/internal/adapters/httpapi/gate_handler.go:110-119`
- `backend/internal/application/gate/service.go:199-232`
- `backend/internal/domain/gate/aggregate.go:211-217`
- `backend/internal/adapters/httpapi/p2_auth_gate_test.go:785-815`
- `docs/acceptance/stage1-mvp.md:70`

HTTP 層直接將開單人的 `EffectiveOwnerID()` 寫入 `AuthorUserID`。Application 層雖查詢目標節點是否存在，卻丟棄查詢結果，沒有取得目標版本的實際提案作者。

當節點作者與 Gate 開單人不同時，領域層會比對錯誤的作者身分，導致原作者可能通過自審檢查。

現有測試讓同一位 builder 建立節點及開立 Gate，無法辨識這個差異。

應由可信任的目標版本或提案紀錄解析作者，包括 Agent 對應的 owner，並增加作者、開單人不同的案例。

### [阻塞] B6｜Gate 未驗證目標版本及政策要求的簽核內容

**證據**

- `backend/internal/application/gate/service.go:199-235`
- `backend/internal/domain/gate/aggregate.go:97-111、126-141`
- `backend/internal/adapters/policy/loader.go:22-33、82-92`
- `policy/gate-signoff-matrix.yaml:44-46、171-188、231-249`
- `backend/internal/adapters/httpapi/p2_auth_gate_test.go:805-814、875-884`

目前開立 Gate 時：

- 目標版本只要求大於零，未核對實際節點版本。
- 只有目標類型為 `decision_node` 時才查詢存在性。
- 政策載入器沒有解析 `bindings`，領域層直接保存請求內容。

例如 `drop_paying_customer` 政策要求付費客戶數量及客戶遷移計畫等資料，但現有驗收測試完全未提供這些資料，仍可完成簽核。

這使高風險簽核無法證明核准的是哪一版內容及必要證據。

應依 Gate 類型驗證可信任的目標、版本與必要簽核資料，並拒絕與目標不符的請求。

### [阻塞] B7｜具備 platform_admin 的多角色帳號仍可業務簽核

**證據**

- `policy/gate-signoff-matrix.yaml:9-16`
- `docs/acceptance/stage1-mvp.md:70`
- `backend/internal/adapters/authz/authorizer.go:91-105`
- `backend/internal/application/gate/service.go:386-412`
- `backend/internal/adapters/httpapi/p2_auth_gate_test.go:839-844`

授權器明確允許同時具有其他合格業務角色的 `platform_admin` 通過。後續角色解析也可以選擇其他角色完成簽核。

核准規格要求 `platform_admin` 嘗試業務簽核一律回傳 403，現有測試只包含單一角色帳號。

應在選擇簽核角色前，依帳號完整角色集合檢查禁止條件，並保留政策明定的 `role_grant` 例外。

### [阻塞] B8｜STALE 傳播超過 32 層時會無聲停止

**證據**

- `backend/internal/application/decision/service.go:377-383、396-405、428-444`
- `backend/internal/application/decision/service_stale_test.go:125-198`
- `docs/acceptance/stage1-mvp.md:69`

目前 BFS 使用 `visited` 避免循環，但到達深度 32 後直接 `continue`，最後仍回傳成功。

當合法相依鏈超過 32 層，前段節點會寫入 `Stale`，後段節點仍維持 `Active`，整筆交易卻可正常提交。

規格未定義這項截斷例外，現有測試也未涵蓋深度邊界。

應完整走訪可達節點，或在超出明確限制時回傳錯誤並回滾整筆交易。另補深度 32、33 及下游寫入失敗的交易測試。

### [阻塞] B9｜部分 AC-ASSERT 未實際驗證核准規格的完整結果

**證據**

| 案例 | 缺漏 | 路徑與行號 |
|---|---|---|
| S01_3 | 第二枚 PAT 忽略 JSON 解析錯誤，停用前未確認該 PAT 可用，空 Token 同樣可能得到預期的 401。也未驗證清單不再回傳明文。 | `backend/internal/adapters/httpapi/p2_auth_gate_test.go:579-599` |
| S01_4 | 四種錯誤僅檢查 HTTP 狀態，未檢查回應是否夾帶 Session。 | `backend/internal/adapters/httpapi/p2_auth_gate_test.go:615-648` |
| S03_1 | 註解宣稱確認節點轉為 `Active`，實際只檢查 HTTP 200。 | `backend/internal/adapters/httpapi/p2_auth_gate_test.go:705-719` |
| S03_2 | 未分別驗證兩位不同合格簽核人但缺少 seller 時仍維持 `pending`，移除 mandatory seller 邏輯後，現有投票順序仍可能通過。 | `backend/internal/adapters/httpapi/p2_auth_gate_test.go:892-943` |
| S03_2 | 開立 Gate1 的斷言宣稱檢查 `pending`，實際只檢查 201。 | `backend/internal/adapters/httpapi/p2_auth_gate_test.go:815-821` |

對照核准規格 `docs/acceptance/stage1-mvp.md:40-41、69-70`，這些缺漏會讓部分違反預期的實作仍得到綠燈。

其中 seller 必要角色檢查目前確實存在於 `backend/internal/domain/gate/aggregate.go:253、297-310`。本項指出的是測試無法可靠防止該規則遭移除。

### [阻塞] B10｜Application 層違反規劃書的依賴及強型別限制

**證據**

- `docs/plan/stage1-mvp-plan.md:35-37、41-45`
- `backend/internal/application/authsvc/service.go:15、38、144-158`
- `backend/internal/application/gate/service.go:22-31`

Application 層直接依賴 `github.com/golang-jwt/jwt/v5`，持有 JWT 簽章密鑰並執行具體簽章操作。`OpenGateCommand.Bindings` 也使用規劃書明文禁止的 `map[string]any`。

交接紀錄的反向依賴 grep 確實沒有命中，但該檢查無法涵蓋這兩項規劃限制。

應將 Session 簽發移至透過介面注入的實作，並依 Gate 所需資料定義強型別輸入。此項依已核定架構規範判定。

## 二、其他建議

### [建議] S1｜避免直接採信請求中的 MFA 驗證結果

`backend/internal/adapters/httpapi/gate_handler.go:238-246、302-306`、`backend/internal/domain/gate/aggregate.go:227-235、259-269`

目前 `mfa_verified` 由請求提供並寫入簽核紀錄。建議由可信任的驗證結果產生，避免稽核資料將使用者自行宣告的值視為系統驗證事實。目前未查到 P2 核准案例要求強制 MFA，因此未另列為完成條件阻塞。

### [建議] S2｜釐清 PAT scopes 的實際授權語意

`backend/internal/application/authsvc/service.go:207-220、284-292`、`backend/internal/adapters/authz/authorizer.go:123-142`、`backend/internal/adapters/httpapi/decision_handler.go:124-135`

PAT 儲存並還原 scopes，但現有 HTTP 授權主要依 owner 角色與 BU 判定，未使用 scopes 限制操作。建議在 P4 MCP 串接前明確定義作用範圍與執行位置。

### [建議] S3｜查詢有效 Gate 時明確處理有效期限及目標版本

`backend/internal/adapters/postgres/gate_repo.go:145-158`、`backend/internal/domain/gate/aggregate.go:195-198`

領域層會拒絕過期後的新簽核，但查詢最新 `active` Gate 的 SQL 未限制 `expires_at` 或目標版本。建議在後續使用該結果授權前，明確定義有效期限是否同時適用於已核准 Gate，避免呼叫端誤用。

### [建議] S4｜假目錄載入失敗應直接中止測試

`backend/internal/adapters/httpapi/p2_auth_gate_test.go:271-273`

目前使用 `t.Logf` 後繼續執行，導致紅燈報告優先顯示假目錄錯誤，掩蓋真正的 HTTP 失敗原因。正式綠燈測試應讓必要的初始化失敗清楚中止。

## 三、BDD Acceptance 完整核對

### 既有七項

| 項目 | 判定 | 實證 |
|---|---|---|
| 1. 案例對應使用情境 | 符合 | `docs/acceptance/stage1-mvp.md:27-41、58-71`，涵蓋登入、撤權、Gate、STALE 與 Drop 邊界。 |
| 2. AC-ASSERT 實際檢查預期 | 需修正 | 見 B9。另 S01_1 的角色、BU、群組確有檢查，見 `p2_auth_gate_test.go:437-470`。 |
| 3. 紅燈失敗確因尚未實作 | 部分成立 | `red-p2.md:28-34`、`.scratch/ac-runs/c66af09c/go-junit.xml:3-32`。七案均失敗，但 S03_1、S03_2 在共用認證階段即被拒絕，未直接證明 STALE 或 SoD 缺失。 |
| 4. 規格與核准版本一致 | 通過 | `acceptance-approval-v1.md:3-9`、`acceptance-run-p2.md:15-18`。實測 `--verify-chain` exit 0。 |
| 5. 資料來源宣告相符 | 通過 | `.scratch/ac-runs/a1a3c444/data-sources.jsonl:1、5-10`、`p2_auth_gate_test.go:128-159、250-271、303-333`，確實使用本機假 OIDC、PostgreSQL 與 HTTP。 |
| 6. 測試清單完整性 | P2 通過 | `docs/acceptance/stage1-mvp.tests.md:8-14`。原始 JUnit 與 JSONL 比對，P2 七項均有對應。 |
| 7. 紅燈後測試是否削弱 | 通過 | `git diff -w a9be353 HEAD -- '*p2*test.go'` exit 0，差異僅移除 S01_2 的 `t.Run` 包裝，保留兩組輸入與斷言。 |

### 新增六項

| 項目 | 判定 | 實證 |
|---|---|---|
| 1. 逐版核對完整 | 通過 | 紀錄目錄僅有 v1，`ac_trace.py --verify-chain .../acceptance-approval-v1.md` exit 0。 |
| 2. 非情境區段未帶入判定規則 | 通過 | `docs/acceptance/stage1-mvp.md:1-26`，僅含說明、檢查清單及空白例外、索取清單。 |
| 3. 4.6／4.7 指令完整 | 指令符合，尚未執行 | `docs/plan/stage1-mvp-plan.md:68-85`，包含逐版核對與完整 `--run`，未使用 `--cases`、`--regression` 或改寫結束碼。 |
| 4. 跨階段測試未削弱 | 通過 | `git diff --quiet 0d2384f 4d7165f -- docs/acceptance/stage1-mvp.md backend/internal/adapters/httpapi/p1_eventstore_test.go` exit 0。P2 測試差異同既有第 7 項。 |
| 5. 既有案例未變更行為 | 通過 | `acceptance-approval-v1.md:8-9、22-40`，19 案均為新增，本階段未修改規格。 |
| 6. 核准紀錄來源與歷史 | 通過 | 紀錄 worktree 的 `git ls-files --error-unmatch`、`git diff --quiet HEAD` 均 exit 0。`git log` 顯示 `6793dae`、`33e8a91`，自 P1 通過紀錄 `85fd20a` 後無變更。`acceptance-approval-v1.md:11-15` 無延後驗證例外。 |

### 紅燈證據補充

查閱原始 JUnit 後，確認 `red-p2.md` 顯示的 `load mock directory: not implemented` 是測試紀錄中的第一則訊息。初始化使用 `t.Logf`，後續請求仍有執行。

| 案例 | 原始紅燈結果 | JUnit 行號 |
|---|---|---|
| S01_1 | 登入 500，預期 200 | 4 |
| S01_2 | 未登錄及停用帳號均為 500，預期 403 | 10、13 |
| S01_3 | 建立 PAT 500，預期 201 | 17 |
| S01_4 | 無效簽章 500，預期 401 | 21 |
| S03_1 | confirm 500 | 25 |
| S03_2 | 開立 Gate1 500 | 29 |
| S03_3 | `EvaluateDropPolicy` 尚未實作 | 32 |

來源為 `.scratch/ac-runs/c66af09c/go-junit.xml`，另核對 `a9be353:backend/internal/adapters/httpapi/auth_handler.go:41-53`，當時認證中介層與登入端點確實直接回傳尚未實作錯誤。

七案紅燈紀錄成立，但其診斷能力有限。尤其兩項 Gate／STALE 案例，不能單憑這份紅燈證據認定核心業務規則已受到充分測試。

## 四、驗證結果

### 本輪直接執行

| 檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，符合指定受審版本 |
| `git merge-base --is-ancestor 0d2384f a9be353` 及 `git merge-base --is-ancestor a9be353 4d7165f` | exit 0，祖先關係成立 |
| `git diff --check 0d2384f 4d7165f` | exit 0 |
| `git diff --quiet HEAD -- backend docs policy seed scripts` | exit 0，受查工作目錄內容與 HEAD 一致 |
| `git diff --stat 0d2384f 4d7165f` | 20 個檔案，新增 5,126 行、刪除 23 行 |
| `gofmt -l backend` | exit 0，無輸出 |
| `rg 'internal/adapters' backend/internal/{domain,application}` | exit 1，無符合項目 |
| `python3 -B .../ac_trace.py --verify-chain .../acceptance-approval-v1.md` | exit 0，v1 通過 |
| Python 唯讀解析兩份 JUnit、JSONL 與測試清單 | exit 0，紅燈 34 筆、9 筆失敗含兩筆子測試。綠燈 36 筆，無失敗、錯誤或跳過。兩次各 10 筆資料來源均能對應登記測試。 |
| 紀錄 worktree 的核准紀錄與交接檔差異檢查 | exit 0，與紀錄分支 HEAD 一致 |

變更檔案位於 `docs/plan/stage1-mvp-plan.md:94` 列出的 P2 範圍內。未發現修改 P1 既有驗收測試或更動核准規格。

### 重點程式審查中確認成立的部分

- **PKCE 與 JWT 基本檢查**：S256 challenge、state 比對、RS256 限制、audience、有效期限及 `email_verified` 均有實作。見 `backend/internal/adapters/oidc/client.go:95-105、239-265`、`backend/internal/adapters/httpapi/auth_handler.go:176-198`。仍受 B1、B2 影響。
- **PAT 雜湊及直接撤銷**：使用 32 bytes 隨機值、SHA-256 雜湊，撤銷 SQL 同時限制 Token 與 owner。見 `backend/internal/application/authsvc/service.go:277-298、370-373`、`backend/internal/adapters/postgres/auth_store.go:241-249、290-298`。
- **Gate 基本職責分離**：Agent、auditor、重複投票及必要角色檢查均有領域邏輯。見 `backend/internal/domain/gate/aggregate.go:191-224、253-276、297-310`。仍受 B5–B7 影響。
- **STALE 同交易編排**：上游修訂、下游事件寫入與投影更新沿用同一交易 context，錯誤會向上回傳。見 `backend/internal/application/decision/service.go:340-378、421-439`、`backend/internal/adapters/postgres/decision_repo.go:279-298`。B8 的深度截斷仍會造成不完整結果。
- **Drop 邊界**：0 與 1 位付費客戶的領域測試確有檢查狀態、必要 Gate 與錯誤代碼。見 `backend/internal/domain/gate/p2_drop_boundary_test.go:25-100`。領域規則錯誤的 HTTP 422 映射見 `backend/internal/adapters/httpapi/problem.go:106-111`。

### 交接紀錄提供的結果

`handoff-p2.md:22-28` 記載：

- `bash scripts/verify-phase.sh` exit 0。
- 紅燈驗證 exit 0。
- 指定七案部分驗收 exit 3，底層測試指令 exit 0。

`acceptance-run-p2.md:5-26、48-70` 與原始綠燈 JUnit 相符。

上述結果屬於交付證據。本輪沒有重新執行 Go 測試，無法獨立確認 `-race` 與 `go vet` 的執行結果。

## 五、未驗證項目與原因

| 項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15-19` 會執行 Go 工具及整合測試，涉及快取、測試產物及資料庫寫入，不符合本輪嚴格唯讀限制。 |
| `go vet ./...`、`go test -race -count=1 ./...` | Go 工具可能建立建置快取及暫存檔，整合測試需建立 PostgreSQL schema。 |
| `ac_trace.py --red`、`ac_trace.py --run --cases ...` | 會建立執行目錄及報告，測試包裝腳本也會寫入暫存檔與 JUnit，見 `scripts/run-acceptance-tests.sh:11、22-28`。 |
| 全量 19 案驗收 | `handoff-p2.md:27-28` 已揭露 P3–P5 尚未實作，現階段不能以七案部分驗收取代最終驗收。 |
| 真實 Google OIDC、帳號停用後重新載入 seed、跨 BU 停用及 STALE 回滾 | 需要執行服務、外部請求或修改資料庫。本輪僅完成程式路徑與既有證據核對。 |

未執行項目均未列為本輪實測通過。

## 六、試跑觀察

1. **紅燈報告的摘要可能掩蓋真正失敗原因。** `red-p2.md:28-33` 與原始 JUnit 的差異顯示，需要保留完整測試輸出供獨立審查使用。
2. **部分驗收的 exit 3 使用正確。** `acceptance-run-p2.md:1-14` 已清楚標示只驗七案，未冒充完整驗收。
3. **唯讀環境的系統 Git 會嘗試建立 xcrun 快取。** 初次查詢出現 `Operation not permitted`，改用 `/Library/Developer/CommandLineTools/usr/bin/git` 完成後續唯讀核對，未使用提升權限或寫入操作。

建議修正 B1–B10 後，以新受審版本重新執行階段驗證及七案驗收，補上上述權限與交易失敗情境，再送第 2 輪獨立審查。

審查結論：需修正