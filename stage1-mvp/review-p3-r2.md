# stage1-mvp-p3 第 2 輪審查紀錄

基準 SHA：8e04b74758d19c2f7cfbc61c065891cc8e5bd270  
受審 SHA：83249bca42d40cbae4efcc6764232b46183a0f59

**本輪發現 1 項阻塞問題、1 項建議。** R1 的逾時測試及預設 HTTP Client 已修正，但注入自訂 HTTP Client 時仍可能將機密知識內容送往未授權主機。

## 一、問題清單

### [阻塞] B1. 注入自訂 HTTP Client 時仍可繞過重新導向限制

**判定依據為第一層安全缺陷。**

本輪重新追查建構函式、實際 HTTP Client 實作與 Go 標準函式庫，確認以下執行路徑。

1. `backend/internal/adapters/llm/openai_compatible.go:53-71` 僅在 `cfg.HTTPClient == nil` 時建立具有 `noRedirectRoundTripper` 的 Client。注入自訂 Client 時會直接沿用。
2. `backend/internal/adapters/llm/openai_compatible.go:155-176` 使用 `bytes.NewReader` 建立 POST 請求，直到 `p.client.Do()` 完成後才檢查 3xx。
3. `backend/internal/adapters/platform/runtime.go:42-44` 與 `~/go/pkg/mod/github.com/slam0504/go-ddd-adapters@v0.14.0/httpclient/std/client.go:41-50` 顯示專案既有 HTTP Client 使用標準 `http.Client.Do`，沒有設定禁止重新導向的策略。
4. `/opt/homebrew/opt/go/libexec/src/net/http/request.go:942-948` 與 `client.go:528-539,686-694` 顯示 `bytes.Reader` 會建立 `GetBody`，HTTP 307／308 可重新傳送原始請求本文。

因此，若將專案既有的 `platform.NewHTTPClient()` 注入 Provider，上游仍可透過 307／308 將完整 prompt 重新送往其他主機。目的地主機若回傳合法 HTTP 200，Provider 甚至不會看到原始的 3xx。

現有 `backend/internal/adapters/llm/provider_test.go:324-349` 使用直接回傳 307 的 `stubHTTPClient`，未涵蓋 Client 自動跟隨重新導向的情況。

**影響範圍**：目前 `factory.go:71-76` 使用預設安全建構路徑，未發現正式 Factory 已觸發此缺陷。但 Provider 公開建構介面仍接受上述不安全設定。

**修正要求**

- 移除不受限制的 HTTP Client 注入，或改為注入底層 Transport，由 Provider 統一控制重新導向策略。
- 使用具備真實自動重新導向行為的 Client 與兩台 `httptest.Server` 驗證 307／308，確認第二台伺服器收到零次請求。
- 保留目前預設 Client 的回歸測試。

本項依實際原始碼及標準函式庫判定，未執行動態外送測試。

### [建議] S1. 使用 mock 時，殘留的 BaseURL 可能導致初始化失敗

`backend/internal/adapters/llm/factory.go:63-80` 在 `baseURL != ""` 時，即使啟用的是 `mock`，仍會建立 OpenAI Compatible Provider。

配合 `backend/internal/adapters/llm/openai_compatible.go:49-52` 新增的 Model 必填檢查，以下設定會導致初始化失敗。

```dotenv
LLM_PROVIDER=mock
LLM_BASE_URL=http://127.0.0.1:11434/v1
LLM_MODEL=
```

這與 `handoff-p3.md:58-60` 所述 mock 模式下 Model 選填的行為有落差。

建議僅在啟用 `openai_compatible` 時要求完整設定，或在交接紀錄明確說明額外註冊 Provider 的必要條件，並補上對應測試。

此情況會明確回報初始化錯誤，未符合第二層重大三條件，不列為阻塞。

## 二、R1 問題重新查證

| R1 項目 | 本輪判定 | 查證證據 |
|---|---|---|
| B1 重新導向外洩 | 部分修正 | `openai_compatible.go:53-104,155-176`，預設路徑已攔截，自訂 Client 仍有缺口 |
| B2 逾時測試有效性 | 已修正 | `p3_collab_ai_test.go:612-650,700-709`、`provider_test.go:148,176,221-222`，延遲後回傳合法 completion，並檢查逾時錯誤語意 |
| B3 Commit trailer | 已留痕處置 | `trial-log.md:17`、`handoff-p3.md:23-28`，最新 commit 的兩個 trailer 均可由 Git 正確解析 |
| S1 缺少 Model | 已修正 | `factory.go:64-69`、`openai_compatible.go:49-52`、`provider_test.go:114-119,242-251` |
| S2 Streaming 能力宣告 | 已修正 | `mock_provider.go:35-40`、`openai_compatible.go:111-116`、`provider_test.go:65-66,181-182` |

B3 的歷史格式缺失仍存在。實測 `git log -3 --format=...` exit 0，解析結果如下。

```text
83249bc Refs=[stage1-mvp-plan-v1] Phase=[stage1-mvp-p3]
d070bdf Refs=[]                    Phase=[stage1-mvp-p3]
1e03db3 Refs=[]                    Phase=[stage1-mvp-p3]
```

考量整合者已於 `trial-log.md:17` 記錄保留紅燈祖先鏈及後續處置，且最新提交符合規範，本輪不重複列為阻塞。歷史缺失未被改寫消除。

## 三、變更範圍與完成條件

| 檢查項目 | 結果與證據 |
|---|---|
| 允許修改範圍 | 符合。`git diff --name-status 8e04b747 83249bca` exit 0，14 個新增 Go 檔案及 1 個驗收清單均符合 `docs/plan/stage1-mvp-plan.md:95` |
| 驗收清單 | 符合。`docs/acceptance/stage1-mvp.tests.md:15-17` 追加三項 P3 案例 |
| SQL 層權限過濾 | `backend/internal/adapters/postgres/knowledge_index.go:34-45,59-90` 同時限制 BU、群組及指定 BU 交集 |
| 送入模型前再次檢查 | `backend/internal/application/collab/service.go:65-69,87-116` 在呼叫 Provider 前逐筆檢查檢索結果 |
| 權限不足處理 | `backend/internal/domain/collab/scope.go:18-37,48-58` 拒絕平台管理員、未綁定代理人、空白權限及越權 BU |
| 紅燈證據 | `red-p3.md:12-15,28-30` 記錄三案失敗，`git merge-base --is-ancestor 1e03db3 83249bc` exit 0 |
| P3 三案驗收 | `acceptance-run-p3.md:7-15` 記錄三案通過、測試指令 exit 0，HEAD 與本輪受審版本一致 |
| 交接紀錄 | `handoff-p3.md:11-13,42-62` 包含目前狀態、驗證結果、未驗證項目、下一步及環境設定 |

P3 三項指定驗收案例已有通過證據，但仍須處理本輪 B1 安全缺陷。

## 四、驗證結果

### 本輪獨立執行

| 命令／檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，符合受審版本 |
| `git rev-parse stage1-mvp-base-v4^{} origin/feat/stage1-mvp origin/feat/stage1-mvp-p3-collab-ai` | exit 0，本機追蹤參照與指定版本一致 |
| `git diff --check 8e04b747 83249bca` | exit 0，無格式錯誤 |
| `git diff --exit-code HEAD --` | exit 0，追蹤檔案與 HEAD 一致 |
| `/opt/homebrew/bin/gofmt -l backend` | exit 0，無輸出 |
| `git merge-base --is-ancestor 1e03db3 83249bc` | exit 0，紅燈提交為受審版本祖先 |
| Python `xml.etree.ElementTree` 唯讀解析既有 JUnit XML | exit 0，共 87 筆 testcase，failure 0、error 0、skipped 0 |

JUnit 原始檔位於 `.scratch/ac-runs/91fd3fe9/go-junit.xml:2`，實際包含三項 P3 驗收案例、重新導向測試、自訂 Client 測試及逾時測試。

### 既有驗證紀錄核對

- `handoff-p3.md:47` 記錄 `bash scripts/verify-phase.sh` exit 0。
- `acceptance-run-p3.md:7-15,25-26` 記錄三案通過及對應執行目錄。
- `~/playground/workflow/bdd-acceptance/tools/ac_trace.py:2307` 明確將成功的部分驗收回傳碼設為 3，因此交接紀錄中的 exit 3 符合工具定義。

以上為既有執行證據，未重新執行測試。

## 五、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15-19` 包含 Go 編譯、測試及可能寫入快取的操作，受嚴格唯讀限制 |
| `go vet ./...` | 可能建立編譯快取及暫存檔 |
| `go test -race -count=1 ./...` | 需要編譯產物、暫存檔與測試資料庫寫入 |
| `ac_trace.py --run --cases S1MVP_S04_1 S1MVP_S04_2 S1MVP_S04_3` | 會建立驗收執行目錄、JUnit 與報告 |
| 自訂 HTTP Client 重新導向動態重現 | 需要建立或執行額外測試，超出唯讀審查授權 |
| 實際 Ollama／vLLM 連線、全量 19 案驗收 | `handoff-p3.md:49-51` 已列為後續驗證項目 |
| `git fetch` | 會更新 Git 參照，本輪僅核對現有本機追蹤參照 |

## 六、試跑觀察

1. **基準標籤與規劃書版本有落差。** `docs/plan/stage1-mvp-plan.md:95-96` 原訂 P3 使用 v3、P4 使用 v4。實測 v3 指向 `0d2384f`，v4 指向 `8e04b74`，而 `git log -6 --oneline 8e04b747` 顯示後者為 P2 整合驗證提交。本輪依指定版本及 `handoff-p3.md:12` 審查，建議整合者同步更新後續標籤安排。
2. **macOS 唯讀環境的 Git 啟動警告。** 初次透過系統 Git 執行時，`xcrun` 嘗試建立快取並遭沙箱拒絕。後續直接使用 `/Library/Developer/CommandLineTools/usr/bin/git` 完成唯讀核對，未取得額外寫入權限。
3. **部分驗收結果的適用範圍。** `acceptance-run-p3.md:1-3` 已明確限制本次三案報告不得代替第 4.6／4.7 節完整整合驗收。

本輪未修改任何專案檔案，未執行任何 Git 寫入操作。

審查結論：需修正