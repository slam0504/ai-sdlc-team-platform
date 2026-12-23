# stage1-mvp-p3 第 3 輪審查紀錄

基準 SHA：8e04b74758d19c2f7cfbc61c065891cc8e5bd270
受審 SHA：df67404f62fad990c9890f771d54e83b481e639a

**本輪發現 1 項阻塞問題。** 第 2 輪的重新導向漏洞與 mock 設定相容性問題均已修正，但完整審查發現，協作 AI 的權限判斷與既有身分授權邏輯不一致，可能擴大使用者的 BU／群組存取權限。

本輪依草案第 4.4 節執行完整審查，未套用 3C 確認輪的範圍限制。

## 一、問題清單

### [阻塞] B1. ACL 正規化可能將未授權的 BU／群組識別碼轉為有效授權

**判定依據為第一層權限缺陷。**

經追查目錄資料載入、身分驗證、既有授權判斷及 P3 檢索流程，確認以下程式路徑。

1. `backend/internal/adapters/directory/seed_loader.go:93-99` 直接使用 `u.BUIDs`、`u.Groups`，未清除識別碼前後空白。
2. `backend/internal/adapters/postgres/auth_store.go:130-134,368-373` 與 `backend/internal/adapters/postgres/decision_repo.go:409-417` 原樣序列化及還原這些識別碼。
3. `backend/internal/application/authsvc/service.go:244-251` 將目錄中的 BU 與群組直接放入已驗證的 `Principal`。
4. `backend/internal/domain/identity/types.go:128-135,187-190` 使用 `slices.Contains` 精確比對 BU／群組。`backend/internal/adapters/httpapi/decision_handler.go:104-109` 亦依此判斷 BU 存取權限。
5. P3 的 `backend/internal/domain/collab/scope.go:33-34,107-125` 卻對已授權識別碼執行 `strings.TrimSpace`，改變識別碼後才建立 ACL。
6. `backend/internal/adapters/postgres/knowledge_index.go:70-71,87-88` 使用上述變更後的權限集合查詢資料，`backend/internal/application/collab/service.go:87-114` 的第二次檢查也使用相同集合，無法攔截這類權限擴張。

**具體反例**

假設目錄中的 Builder 帳號具有以下資料。

```yaml
bu_ids: [" bu-beta "]
groups: ["grp-beta-core"]
```

| 判斷路徑 | 對 `bu-beta` 的結果 |
|---|---|
| 既有 `Principal.CanAccessBU("bu-beta")` | 拒絕，識別碼不完全相符 |
| P3 `NewACLScope` | 清除空白後取得 `bu-beta` |
| P3 `SearchPermitted` | 可檢索符合群組的 `bu-beta` 節點 |
| P3 `ChunkAllowedByScope` | 使用相同正規化結果，允許送入 LLM |

群組識別碼亦存在相同問題。

此反例由實際程式邏輯推導，未在資料庫動態重現。觸發前提是目錄存有帶前後空白的授權識別碼，未發現一般使用者能自行修改目錄權限。

既有測試 `backend/internal/domain/collab/scope_test.go:31-57` 涵蓋空白項目、重複項目與請求參數正規化，未涵蓋已授權識別碼經正規化後取得額外權限的情況。

**修正要求**

- 已驗證身分的 BU／群組授權識別碼應遵循既有精確比對語意。對不符合格式的授權項目，可拒絕或排除，避免轉換成另一個有效識別碼。
- 保留請求參數的正規化，但正規化後仍須與原始有效授權集合比對。
- 新增 BU 與群組兩種回歸測試，確認帶空白的授權識別碼無法取得對應正式識別碼的資料，並確認未授權內容不會送入 LLM。

此項涉及 `docs/acceptance/stage1-mvp.md:79-84` 的跨 BU／群組隔離要求，依草案第 4.4 節第一層規則判定為阻塞。

## 二、前輪問題複核

| 項目 | 複核結果 | 證據 |
|---|---|---|
| R2 B1 自訂 HTTP Client 可跟隨重新導向 | 已修正 | `backend/internal/adapters/llm/openai_compatible.go:27-33,57-68,86-104` |
| R2 B1 預設及注入 Transport 的 307／308 回歸測試 | 已補足 | `backend/internal/adapters/llm/provider_test.go:294-346,350-406,416-439` |
| R2 S1 mock 殘留 BaseURL 且未設定 Model 時初始化失敗 | 已修正 | `backend/internal/adapters/llm/factory.go:63-89`、`backend/internal/adapters/llm/provider_test.go:258-284` |
| R1 逾時測試可能誤判 | 修正仍有效 | `backend/internal/adapters/httpapi/p3_collab_ai_test.go:618-639,694-709` |

重新導向部分已確認建構函式統一建立 HTTP Client，預設及注入的 Transport 都經過 `noRedirectRoundTripper`。該層在收到 3xx 時關閉回應本文並回傳錯誤，避免標準 HTTP Client 繼續跟隨重新導向。

另以 Python 唯讀解析既有 `.scratch/ac-runs/88052188/go-junit.xml`，確認上述兩組重新導向測試與 Factory 測試均有執行紀錄，未記錄失敗或跳過。

## 三、完成條件與交接紀錄核對

### 3.1 變更範圍

`docs/plan/stage1-mvp-plan.md:95` 規定 P3 可修改的目錄與檔案。

實測 `git diff --stat 8e04b74 df67404` 顯示共 15 個檔案、3,121 行新增，均在 P3 允許範圍內。

`docs/acceptance/stage1-mvp.tests.md:15-17` 僅追加三個 P3 驗收案例。未發現修改既有共用契約、migration 或其他階段程式的情況。

### 3.2 驗收案例

| 案例 | 核對結果 | 證據 |
|---|---|---|
| S1MVP_S04_1 | 既有案例通過，但未涵蓋本輪 B1 | `backend/internal/adapters/httpapi/p3_collab_ai_test.go:336-351,428-444` |
| S1MVP_S04_2 | 既有案例通過，涵蓋設定切換與實際 HTTP 呼叫 | 同檔 `533-578` |
| S1MVP_S04_3 | 既有案例通過，涵蓋 502、逾時、服務存活、事件筆數及零 BU 拒絕 | 同檔 `679-730` |

紀錄分支 `stage1-mvp/acceptance-run-p3.md:7-15,48-56` 記載三案均通過，測試指令 exit 0，受測版本符合本輪指定版本。

另核對 `/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py:2305-2307`，確認指定案例的部分驗收成功時回傳 exit 3。此次 exit 3 符合工具定義，不構成驗證失敗。

### 3.3 紅燈證據與測試完整性

- `stage1-mvp/red-p3.md:3-16` 記載紅燈 commit `1e03db36cb72a018ae52bef17dcd75e8a3bfb038`，測試指令 exit 1。
- `stage1-mvp/acceptance-run-p3.md:48-56` 記錄三案原始失敗原因及後續通過結果。
- `git log 8e04b74..df67404` 確認紅燈 commit 位於本輪歷史中。
- `git diff 1e03db3 df67404 -- backend/internal/adapters/httpapi/p3_collab_ai_test.go` 顯示原驗收測試的變更為補完整合法的逾時回應，未刪除或弱化原斷言。

本次未發現假測試、過度 mock 或刪減既有驗收斷言的證據。

### 3.4 交接紀錄

`stage1-mvp/handoff-p3.md:3-12,47-65` 的受審版本、變更清單、前輪修正說明及驗收結果，與本次取得的程式碼及既有驗收報告一致。

交接所列完整 `go vet` 與 `go test -race` 結果未由本輪獨立重跑，列於未驗證項目。

## 四、驗證結果

以下為本輪實際執行的唯讀檢查。

| 命令／檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，符合指定受審版本 |
| `git rev-parse stage1-mvp-base-v4^{} 1e03db3^` | exit 0，兩者均符合指定基準 |
| `git rev-parse origin/feat/stage1-mvp origin/feat/stage1-mvp-p3-collab-ai` | exit 0，本機遠端追蹤參照符合指定版本 |
| `git diff --check 8e04b74 df67404` | exit 0，無空白格式錯誤 |
| `git diff --exit-code df67404 --` | exit 0，追蹤檔案與受審版本一致 |
| `gofmt -l backend` | exit 0，無輸出 |
| `git log -4 --format` 核對 `Refs`、`Phase` | 最新兩筆均正確，前兩筆既有例外已留痕 |
| `python3 -B` 解析既有 JUnit XML | 88 個 testcase，0 failure、0 error、0 skipped |

JUnit 解析結果為既有執行產物的獨立核對，未將其列為本輪重新執行的測試。

## 五、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | 包含 `go vet` 與 `go test -race`，可能建立編譯快取、測試產物及資料庫測試資料，不符合本輪嚴格唯讀限制 |
| `go vet ./...`、`go test -race -count=1 ./...` | 同上，僅核對 `handoff-p3.md:60-61` 所載結果 |
| `ac_trace.py --run --cases S1MVP_S04_1 S1MVP_S04_2 S1MVP_S04_3` | 會建立執行目錄與報告，且 `scripts/run-acceptance-tests.sh:9-11,22-28` 會寫入暫存檔及 JUnit |
| B1 權限反例動態重現 | 需要新增測試或建立測試目錄資料，未執行 |
| `git fetch origin` | 會更新 Git 參照，僅核對現有遠端追蹤參照 |
| 全量 19 案驗收、外部 Ollama／vLLM 實機連線 | `handoff-p3.md:63-65` 已明列尚未執行，非本階段三案的完成條件 |

## 六、試跑觀察

1. **基準 tag 版本差異**  
   `docs/plan/stage1-mvp-plan.md:95` 原訂 `stage1-mvp-base-v3`，`handoff-p3.md:12` 使用 `stage1-mvp-base-v4`。實測 v3 指向 `0d2384f`，v4 指向 `8e04b74`，且 `git log -5 --oneline 8e04b74` 確認後者已包含 P2 整合驗證。本輪依指定基準審查，不列為越界修改。

2. **既有 commit trailer 例外**  
   實測 `1e03db3`、`d070bdf` 的 `Refs` 仍為空，`83249bc`、`df67404` 均已正確提供 `Refs` 與 `Phase`。`../ai-sdlc-team-platform-records/trial-log.md:17` 已記錄保留歷史與後續處置，本輪不重複列為新增阻塞。

3. **本輪不符合直接進入 3C 的條件**  
   依 `git-branch-workflow-draft.md:148-155`，確認輪須先排除第一層硬阻塞。本輪 B1 涉及權限擴張，須先完成修正及相應驗證，再依最新版本送審。

審查結論：需修正