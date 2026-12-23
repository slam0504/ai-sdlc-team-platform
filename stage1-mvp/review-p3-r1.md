# stage1-mvp-p3 第 1 輪審查紀錄

基準 SHA：8e04b74758d19c2f7cfbc61c065891cc8e5bd270
受審 SHA：d070bdfaca8b78af0817ed6ee582afabf15f3108

**本輪發現 3 項阻塞問題、2 項建議。** P3 三項驗收案例已有通過紀錄，但仍存在機密資料外送風險、逾時測試可能誤判通過，以及 commit 格式不符規範的問題。

## 一、問題清單

### [阻塞] B1. HTTP 重新導向可能將機密知識內容送往未設定的主機

**判定依據：第一層，安全缺陷。**

- `backend/internal/adapters/llm/openai_compatible.go:49-56,117-127`
- `backend/internal/adapters/platform/runtime.go:42-44`
- `~/go/pkg/mod/github.com/slam0504/go-ddd-adapters@v0.14.0/httpclient/std/client.go:41,48-50`
- `/opt/homebrew/opt/go/libexec/src/net/http/client.go:528-539,686-692,845-850`
- `/opt/homebrew/opt/go/libexec/src/net/http/request.go:942-948`

實際追查 HTTP Client 建構與 Go 標準函式庫後，確認預設 Client 沒有限制重新導向目的地。請求使用 `bytes.NewReader`，因此具備重新傳送完整請求本文的能力。

若設定的推論端點回傳 HTTP 307 或 308，並將 `Location` 指向其他主機，Client 可以將原始 POST 本文重新送出，包括已取得授權的專案機密、規則及問題內容。

即使跨主機時移除 Authorization Header，請求本文仍有外洩風險。

**修正要求**

限制 LLM Client 的重新導向行為，至少禁止跨來源重新導向，並以兩個本機 `httptest` Server 驗證第二個 Server 收到零次請求、提問端回傳 503。

本項依實際程式碼及標準函式庫判定，未執行動態外送測試。

### [阻塞] B2. 逾時測試無法辨別逾時與空白回應造成的錯誤

**判定依據：第一層，驗收測試無法驗證指定行為。**

- `docs/acceptance/stage1-mvp.md:86`
- `backend/internal/adapters/httpapi/p3_collab_ai_test.go:612-625,632,675-692`
- `backend/internal/adapters/llm/provider_test.go:130-135,159,188-193`
- `backend/internal/adapters/llm/openai_compatible.go:141-146`

整合測試設定 100 ms 逾時，模擬伺服器等待 500 ms 後回傳沒有本文的 HTTP 200。單元測試亦有相同問題。

假設移除 Client 的逾時設定，請求等待伺服器正常結束後，依然會因空白 JSON 解碼失敗而回傳 503，現有斷言仍可能全部通過。

這表示 `S1MVP_S04_3` 的逾時分支無法有效偵測逾時機制失效。現有實作有設定逾時，本項針對驗收證據的有效性。

**修正要求**

- 模擬伺服器延遲結束後回傳合法且可成功解析的 completion。
- 單元測試確認實際錯誤具有逾時語意。
- 驗證移除逾時設定後，對應測試確實失敗。

### [阻塞] B3. 兩筆階段 commit 的 `Refs` 均未被 Git 辨識

**判定依據：第一層，階段完成條件未達。**

規範依據為 `git-branch-workflow-draft.md:119,478-492`，要求 trailer 連續放置於最後一段。

實測命令 exit 0：

```bash
git log --format='%h Refs=[%(trailers:key=Refs,valueonly,separator=%x2c)] Phase=[%(trailers:key=Phase,valueonly,separator=%x2c)]' 8e04b747..d070bdfa
```

輸出：

```text
d070bdf Refs=[] Phase=[stage1-mvp-p3]
1e03db3 Refs=[] Phase=[stage1-mvp-p3]
```

兩筆 commit 的原始訊息都有 `Refs: stage1-mvp-plan-v1`，但 `Refs` 與 `Phase` 之間存在空行，因此 Git 僅辨識 `Phase`。

**修正要求**

由整合者依草案處理既有 commit 格式違規。考量兩筆 commit 已推送，且紅燈證據綁定原始 commit，應避免直接改寫歷史造成證據失效。本輪未執行任何 Git 寫入。

### [建議] S1. OpenAI 相容模式缺少模型名稱時應於初始化階段回報

- `backend/internal/adapters/llm/factory.go:63-89`
- `backend/internal/adapters/llm/openai_compatible.go:85-91`
- `handoff-p3.md:39-43`

交接紀錄將 `LLM_MODEL` 列為選填，但使用 `openai_compatible` 且未設定模型時，`BuildRegistry` 仍能成功，直到首次提問才回傳錯誤。

建議補充交接紀錄的條件式必填說明，並於初始化時驗證。現有路徑會明確回報錯誤，未符合第二層重大三條件。

### [建議] S2. Provider 宣告支援串流，但目前須等待完整回答

- `backend/internal/adapters/llm/openai_compatible.go:73-78,168-182`
- `backend/internal/adapters/llm/mock_provider.go:36-42,94-108`

`Capabilities()` 宣告 `Streaming: true`，但 `StreamChat` 先等待 `Chat` 完成，再一次傳送完整內容與結束訊號。

建議依實際能力調整宣告，或後續實作真正的逐段串流。P3 三項驗收案例未要求即時串流，因此列為建議。

## 二、完成條件與交接紀錄核對

| 檢查項目 | 結果 | 證據 |
|---|---|---|
| 變更範圍 | 符合 | `docs/plan/stage1-mvp-plan.md:95`，`git diff --name-status 8e04b747 d070bdfa` 顯示新增 14 檔、修改 1 檔，均在允許範圍 |
| P2 前置整合 | 符合 | `git log -4 --oneline 8e04b747` 顯示基準為 P2 整合驗證 commit |
| SQL 層 BU／群組過濾 | 靜態檢查符合 | `backend/internal/adapters/postgres/knowledge_index.go:59-90` |
| 送入模型前二次權限檢查 | 靜態檢查符合 | `backend/internal/application/collab/service.go:87-114` |
| 跨 BU 與同 BU 不同群組隔離測試 | 有實質斷言 | `backend/internal/adapters/httpapi/p3_collab_ai_test.go:319-363` |
| 設定抽換 Provider | 有實質測試 | `backend/internal/adapters/httpapi/p3_collab_ai_test.go:250-258,533-570` |
| 502、零 BU 與逾時驗收 | 部分不足 | `backend/internal/adapters/httpapi/p3_collab_ai_test.go:656-712`，逾時分支見 B2 |
| 紅燈證據 | 已取得 | `red-p3.md:9-13,26-30`，三案均記錄失敗 |
| 部分驗收報告 | 已取得 | `acceptance-run-p3.md:7-15,25-30`，指定三案均通過 |
| 交接紀錄 | 已列狀態、驗證、下一步及環境設定 | `handoff-p3.md:11-13,23-43`，模型設定說明見 S1 |

另核對規劃書與交接紀錄的 base tag 差異。規劃書第 95 行原訂 `stage1-mvp-base-v3`，交接紀錄第 12 行使用 `stage1-mvp-base-v4`。實測 `git rev-parse` 顯示 v4 指向本次指定基準，且基準已包含 P2 整合驗證，因此本輪採指定 SHA 審查，未將版本差異列為越界修改。

## 三、驗證結果

### 本輪親自執行

| 命令／檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，符合指定受審版本 |
| `git rev-parse origin/feat/stage1-mvp origin/feat/stage1-mvp-p3-collab-ai` | exit 0，本機遠端追蹤參照符合指定版本 |
| `git diff --check 8e04b747 d070bdfa` | exit 0，無空白格式錯誤 |
| `git diff --exit-code HEAD --stat` | exit 0，追蹤檔案無工作目錄差異 |
| `gofmt -l backend` | exit 0，無輸出 |
| `git diff --quiet 1e03db3 d070bdfa -- backend/internal/adapters/httpapi/p3_collab_ai_test.go docs/acceptance/stage1-mvp.tests.md` | exit 0，紅燈後未修改原始驗收測試及清單 |
| Git trailer 解析 | exit 0，兩筆 `Refs` 均為空，見 B3 |
| Python `-B` 解析既有 JUnit XML | exit 0，三項 S04 測試均存在，無 failure、error 或 skipped 節點 |

### 既有驗收證據

讀取 `.scratch/ac-runs/5a90a2e9/go-junit.xml` 的實際結果：

| 案例 | 執行時間 | 紀錄結果 |
|---|---:|---|
| S1MVP_S04_1 | 0.2800 秒 | 通過 |
| S1MVP_S04_2 | 0.1900 秒 | 通過 |
| S1MVP_S04_3 | 0.7300 秒 | 通過，測試有效性見 B2 |

另查核 `~/playground/workflow/bdd-acceptance/tools/ac_trace.py:2307`，確認部分驗收成功時回傳 exit 3。交接紀錄所載 exit 3 符合工具定義，不列為驗證失敗。

## 四、未驗證項目與原因

本輪嚴格唯讀，以下項目未重新執行。

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15-19` 包含 Go 編譯、快取與競態測試，可能產生檔案及測試資料庫寫入 |
| `go vet ./...`、`go test -race -count=1 ./...` | 可能建立編譯快取及暫存檔。交接紀錄第 27 行記載通過，本輪未獨立重跑 |
| `ac_trace.py --red`、`ac_trace.py --run --cases ...` | 會產生驗收目錄、報告及測試資料；`scripts/run-acceptance-tests.sh:9-28` 明確包含目錄建立與檔案寫入 |
| B1 重新導向動態測試、B2 移除逾時設定的變異測試 | 需要新增或修改測試與實作，超出唯讀權限 |
| 全部 19 案驗收、實際 Ollama／vLLM 連線 | 交接紀錄第 30-32 行已列為未驗證，亦非本輪 P3 指定驗收範圍 |
| `git fetch origin` | 會更新 Git 參照，本輪僅核對本機既有遠端追蹤參照 |

## 五、試跑觀察

- **部分驗收結束碼容易誤判。** `acceptance-run-p3.md:3-14` 與 `ac_trace.py:2307` 可交叉確認部分驗收成功的 exit 3 語意。
- **紅燈失敗位置集中在 Provider 註冊。** `red-p3.md:28-30` 顯示三案均因 `register ...: not implemented` 中止，尚未抵達各自的業務斷言。後續應加強對測試能否偵測目標行為失效的查核，尤其是 B2。
- **Git 執行環境。** 系統 `/usr/bin/git` 嘗試建立 xcrun 快取時遭唯讀沙箱拒絕，後續改用 `/Library/Developer/CommandLineTools/usr/bin/git` 完成唯讀核對，未放寬權限。
- **本輪未修改任何專案檔案，未執行任何 Git 寫入操作。**

審查結論：需修正