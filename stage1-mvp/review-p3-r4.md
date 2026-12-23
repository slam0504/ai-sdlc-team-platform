# stage1-mvp-p3 第 4 輪審查紀錄

基準 SHA：8e04b74758d19c2f7cfbc61c065891cc8e5bd270
受審 SHA：efcc47b4418d0d88a9507be3b02ad0328ef5cff4

**本輪未發現阻塞問題。** 第 3 輪提出的 ACL 授權識別碼權限擴張問題已修正，P3 三項指定驗收案例均有通過證據。

本輪依草案第 4.4 節進行完整差異審查，未套用 3C 確認輪的範圍限制。

## 一、問題清單

### [建議] S1. 補強資料庫端群組識別碼的異常資料測試

`backend/internal/adapters/postgres/knowledge_index.go:64,74` 仍使用 `BTRIM` 處理資料庫中的 `visibility_group`，且第 121 行將處理後的群組交給應用層。

因此，若資料庫直接存在 `" grp-alpha-core "`，SQL 會以 `"grp-alpha-core"` 判斷權限，後續 `ChunkAllowedByScope` 也無法辨識原始值曾含空白。

經反向查證：

- `backend/internal/domain/decision/aggregate.go:150` 在建立節點時已清除群組前後空白。
- `backend/internal/adapters/directory/seed_loader.go:76` 載入 BU 時亦有相同處理。
- `backend/internal/adapters/postgres/knowledge_index_test.go:140-161` 已涵蓋授權端帶空白的識別碼，但未涵蓋資料庫端異常值。

目前未找到正常寫入流程會產生上述異常資料的證據，因此未認定為已成立的權限缺陷。建議補充資料庫端異常值測試，明確界定既有資料的處理方式。

### [建議] S2. 補充 OpenAI 相容端點 URL 的初始化驗證

`backend/internal/adapters/llm/openai_compatible.go:248-257` 驗證 scheme 與 host，但接受含 query 或 fragment 的 URL。第 155、226 行直接串接 API 路徑，可能使設定錯誤直到實際請求才被發現。

建議初始化時拒絕不支援的 URL 組合，並增加對應測試。此情況會回報上游錯誤，未符合第二層重大三條件。

## 二、前輪問題複核

### R3 B1 — 授權識別碼正規化造成權限擴張

**已修正。**

| 查核項目 | 實際證據 |
|---|---|
| 既有 BU 授權語意 | `backend/internal/domain/identity/types.go:187-190` 使用 `slices.Contains` 精確比對 |
| 排除帶空白的授權識別碼 | `backend/internal/domain/collab/scope.go:33-37,108-125` |
| 指定 BU 必須具有實際授權 | `backend/internal/domain/collab/scope.go:48-59` |
| PostgreSQL 查詢前排除異常授權 | `backend/internal/adapters/postgres/knowledge_index.go:35-48,147-158` |
| 傳送模型前再次檢查 | `backend/internal/application/collab/service.go:87-96`、`backend/internal/domain/collab/scope.go:84-98` |
| 回歸測試 | `backend/internal/domain/collab/scope_test.go:215-266`、`backend/internal/adapters/postgres/knowledge_index_test.go:140-161` |

另確認 `backend/internal/adapters/httpapi/p3_collab_regression_test.go:263-301` 同時檢查引用節點、實際送出的 prompt、最終回答、越權請求的 HTTP 403，以及模型呼叫次數未增加。

既有 JUnit 紀錄亦包含 `TestP3CollabHTTP_WhitespacePaddedDirectoryGrantsDoNotEscalatePrivileges`，未記錄失敗或跳過。

### 先前重新導向及 Provider 設定修正

**未發現回歸。**

- `backend/internal/adapters/llm/openai_compatible.go:57-67,86-105` 在 HTTP Transport 層拒絕重新導向，包含注入自訂 Transport 的情況。
- `backend/internal/adapters/llm/factory.go:48-89` 保留 mock 預設模型以及 `openai_compatible` 初始化檢查。
- `.scratch/ac-runs/af49a1ab/go-junit.xml:2` 包含 HTTP、Provider 與注入 Transport 的 307／308 回歸測試，均未記錄失敗。

## 三、完成條件與變更範圍

### 1. 階段範圍

`docs/plan/stage1-mvp-plan.md:95` 定義 P3 允許修改範圍及三項完成條件。

實測 `git diff --stat 8e04b74 efcc47b`：

```text
15 files changed, 3485 insertions(+)
```

`git diff --name-status 8e04b74 efcc47b` 顯示新增 14 個 Go 檔案、修改 1 個驗收清單。所有路徑均落在 P3 允許範圍，驗收清單僅追加三個 P3 案例。

未發現修改既有階段測試、共用 Port、驗證腳本、資料庫 migration 或其他階段實作。

### 2. 驗收案例

| 案例 | 查核結果 | 程式及測試證據 |
|---|---|---|
| S1MVP_S04_1 | 符合 | `backend/internal/adapters/httpapi/p3_collab_ai_test.go:340-387`，檢查完整 prompt、HTTP 回應、引用節點及越權拒絕 |
| S1MVP_S04_2 | 符合 | 同檔第 523-594 行，透過設定切換 Provider，檢查實際 HTTP 呼叫、模型及生成內容 |
| S1MVP_S04_3 | 符合 | 同檔第 612-730 行，涵蓋逾時、502、503、服務存活、事件數量及零 BU 拒絕 |

規格依據為 `docs/acceptance/stage1-mvp.md:73-86`。

### 3. 紅燈證據及測試有效性

`../ai-sdlc-team-platform-records/stage1-mvp/red-p3.md:9-15` 記錄紅燈測試指令 exit 1，並綁定 `1e03db3`。

實測：

```text
git diff 1e03db3 efcc47b -- backend/internal/adapters/httpapi/p3_collab_ai_test.go
```

差異為將逾時模擬端點原本的空白 HTTP 200 回應，改為延遲後送出有效的模型回應。

`backend/internal/adapters/httpapi/p3_collab_ai_test.go:615-650` 顯示伺服器延遲 500 ms、Provider 逾時設定 100 ms。這項修改可避免因回應格式錯誤而誤判逾時測試通過，未刪除或放寬驗收斷言。

## 四、驗證結果

### 本輪親自執行的唯讀檢查

| 命令 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，符合指定受審版本 |
| `git merge-base 8e04b74 efcc47b` | exit 0，符合指定基準 |
| `git rev-parse origin/feat/stage1-mvp origin/feat/stage1-mvp-p3-collab-ai` | exit 0，本機遠端追蹤分支符合指定版本 |
| `git diff --check 8e04b74 efcc47b` | exit 0，無空白格式錯誤 |
| `git diff --quiet efcc47b --` | exit 0，追蹤檔案與受審版本一致 |
| `gofmt -l backend` | exit 0，無輸出 |
| `git log` 搭配 `%(trailers:...)` | exit 0，最近三筆 commit 均具正確 Refs、Phase |
| `python3 -B` 解析既有 JUnit XML | exit 0，91 個 testcase、0 failure、0 error、0 skipped |

JUnit 原始檔為 `.scratch/ac-runs/af49a1ab/go-junit.xml:2`，實際解析輸出：

```text
91 [('failure', 0), ('error', 0), ('skipped', 0)]
```

### 交接與既有驗收證據

- `../ai-sdlc-team-platform-records/stage1-mvp/handoff-p3.md:72-77` 記錄完整階段驗證 exit 0，以及針對性 race 回歸測試通過。
- `../ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p3.md:7-26,40-56` 記錄受測版本相符、指定案例 3/3 通過、測試指令 exit 0。
- `/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py:2307` 明確規定部分驗收成功回傳 exit 3。因此本次 `ac_trace.py` 的 exit 3 符合工具設計，未構成驗證失敗。

## 五、未驗證項目

| 項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | 包含 Go 編譯、快取及測試資料寫入，嚴格唯讀環境未重新執行 |
| `go vet ./...` | 可能建立 Go 建置快取，未重新執行 |
| `go test -race -count=1 ./...` | 需要建置暫存檔及測試資料庫寫入，未重新執行 |
| `ac_trace.py --run --cases S1MVP_S04_1 S1MVP_S04_2 S1MVP_S04_3` | 會建立執行目錄、JUnit 與驗收報告，僅核對既有產出 |
| 全量 19 案驗收 | P4、P5 尚未完成，交接紀錄第 79 行已揭露 |
| 外部 Ollama／vLLM 實機連線 | 本階段依核准規格採用本機模擬端點，交接紀錄第 80 行已揭露 |
| 遠端即時 SHA | 未執行會寫入 Git 狀態的 `git fetch`，僅核對本機遠端追蹤分支 |

本輪未修改檔案、未執行 Git 寫入操作。既有測試報告與本輪親自執行的檢查已分開列示。

## 六、試跑觀察

1. **規劃書與實際 base tag 有版本差異。** `docs/plan/stage1-mvp-plan.md:95` 原訂 v3，交接紀錄第 12 行採 v4。實測 `git tag -l 'stage1-mvp-base*'` 顯示 v3 指向 `0d2384f`、v4 指向 `8e04b74`，後者包含 P2 整合驗證 commit，符合本次指定基準。

2. **早期 commit 的 Refs trailer 異常已有處置紀錄。** 實測 `git log` 確認 `1e03db3`、`d070bdf` 的 Refs 未被 Git 解析，後續三筆均正常。`../ai-sdlc-team-platform-records/trial-log.md:17` 已記錄保留紅燈祖先鏈及後續改善方式。

3. **唯讀環境的 macOS Git 快取警告。** 執行 Git 查詢時出現 `couldn't create cache file '/tmp/xcrun_db-...' (errno=Operation not permitted)`，相關查詢仍正常提供結果，`git diff --check` 等核對命令均回傳 exit 0。

本輪判定 P3 已符合指定階段完成條件。部分驗收結果不得取代草案第 4.6、4.7 節的完整整合驗證，依據為 `acceptance-run-p3.md:1-3`。

審查結論：通過