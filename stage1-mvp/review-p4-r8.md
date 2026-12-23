# stage1-mvp-p4 第 8 輪審查紀錄

基準 SHA：28d6e7c11f36b3b5a7e492d54a1d059e658bdd75
受審 SHA：a412488b845fbe8744bbfcfd087762b45364a053

**本輪通過。** R7 唯一阻塞項目已修正，P4 四項完成條件均有對應驗收證據，未發現其他阻塞問題。

本輪依 `git-branch-workflow-draft.md:131-165` 執行完整差異審查，未採用 3C 確認輪。

## 一、問題清單

### [建議] S1　補齊 S1MVP_S06_2 的關鍵斷言標記

`acceptance-run-p4.md:57` 顯示該案例通過，但缺少關鍵斷言標記。

實際查閱測試，已有下列行為驗證：

- `backend/internal/adapters/httpapi/p4_agent_mcp_test.go:1031-1047`：跨 BU 讀取遭拒及資料外洩檢查。
- 同檔 `1051-1092`：禁止 Agent 核准 Gate，並核對事件數量。
- 同檔 `1149-1170`：確認節點進入 Stale 狀態後，提交證據遭拒且事件數量不變。
- `backend/internal/adapters/httpapi/p4_agent_mcp_regression_test.go:1047-1048,1110-1111`：精確核對缺少 Gate2 與 Stale 的拒絕原因。

建議補上 `AC-ASSERT: S1MVP_S06_2`，改善驗收報告的追溯性。現有測試具備實質斷言，未達阻塞條件。

## 二、前輪問題複驗

### R7 B1　Cursor MCP 環境變數語法

**判定已修正。**

- `backend/internal/adapters/agentbridge/renderer.go:170-181` 已使用 `Bearer ${env:SDLC_AGENT_PAT}`。
- `backend/internal/adapters/agentbridge/renderer_test.go:276-302` 解析 JSON，精確核對設定檔名稱、伺服器 URL 與 Authorization 欄位。
- `backend/internal/adapters/httpapi/p4_agent_mcp_test.go:580-583,674-691` 同步驗證 HTTP 交接包的實際 JSON 結構。
- [Cursor MCP 文件原網址](https://cursor.com/docs/context/mcp)目前重新導向的文件，其 Config interpolation 段落明列 `headers` 支援 `${env:NAME}`，並提供相同的 Bearer 寫法。

另實際執行 `git diff ab45453..a412488 -- backend/internal/adapters/httpapi/p4_agent_mcp_test.go`，exit 0。差異為修正 Cursor 預期值及新增結構化斷言，與 `handoff-p4.md:49,118` 記載一致。

該測試檔於本階段新增，並未刪改基準版本既有測試。此次修訂有明確規格依據，也未弱化其他斷言，因此不構成第一層硬阻塞。

## 三、完成條件核對

依據 `docs/plan/stage1-mvp-plan.md:96`，P4 必須保留紅燈證據並通過以下四項案例。

| 案例 | 核對結果 | 證據 |
|---|---|---|
| S1MVP_S05_1 | 通過 | `backend/internal/adapters/httpapi/p4_agent_mcp_test.go:508-721`、`acceptance-run-p4.md:48-50` |
| S1MVP_S05_2 | 通過 | `backend/internal/adapters/httpapi/p4_agent_mcp_test.go:740-772`、`acceptance-run-p4.md:51-53` |
| S1MVP_S06_1 | 通過 | `backend/internal/adapters/httpapi/p4_agent_mcp_test.go:776-895`、`acceptance-run-p4.md:54-56` |
| S1MVP_S06_2 | 通過 | `backend/internal/adapters/httpapi/p4_agent_mcp_test.go:898-1227`、`acceptance-run-p4.md:57-59` |

以上為測試原始碼與既有驗收報告交叉核對結果，本輪未重新執行整合測試。

### 權限與資料正確性

- **PAT 認證與權限上限**：`backend/internal/adapters/mcp/handler.go:29-72`、`backend/internal/application/agentbridge/service.go:1666-1714`，涵蓋 PAT 身分、owner 角色、scope、auditor 唯讀及 BU 授權。
- **群組權限與冪等重送**：`backend/internal/application/agentbridge/service.go:620,807,959,1202-1210,1542-1605`，寫入前重新檢查目標群組權限。
- **Gate 與 Stale 限制**：同檔 `851-867,1046-1055,1291-1329`，檢查節點狀態、Gate2、租約與 TCA 綁定。
- **HTTP 權限隔離**：`backend/cmd/server/main.go:318-353`，人類控制端點與允許 Agent 存取的端點分開註冊，並拒絕 Agent 進入人類控制端點。
- **事件歸屬**：`backend/internal/adapters/httpapi/p4_agent_mcp_test.go:870-894`，直接查詢持久化事件，核對角色、來源、owner 及事件鏈完整性。

上述範圍未發現足以構成硬阻塞的缺陷。

## 四、驗證結果

### 本輪實際執行

| 檢查命令 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，符合指定受審版本 |
| `git rev-parse origin/feat/stage1-mvp origin/feat/stage1-mvp-p4-agent-mcp` | exit 0，本機遠端追蹤參照均符合指定版本 |
| `git diff --quiet a412488 -- backend docs scripts` | exit 0，受檢追蹤檔案與受審版本一致 |
| `git diff --stat 28d6e7c a412488` | exit 0，18 個檔案，新增 8,735 行、刪除 1 行 |
| `git diff --name-status 28d6e7c a412488` | exit 0，16 個新增、2 個修改，均在規劃書允許範圍 |
| `git diff --check 28d6e7c a412488` | exit 0 |
| `gofmt -l backend` | exit 0，無輸出 |
| `rg -n 'internal/adapters\|golang-jwt\|modelcontextprotocol/go-sdk' backend/internal/application backend/internal/domain` | exit 1，無匹配，符合相依方向檢查預期 |

另以 `git log 28d6e7c..a412488 --format='%h %(trailers:key=Refs,key=Phase,valueonly,separator=%x20)'` 核對全部 10 筆 commit，exit 0，每筆均包含 `stage1-mvp-plan-v1` 與 `stage1-mvp-p4`，符合 `handoff-p4.md:124-134`。

### 既有驗收證據

- `red-p4.md:3-15` 記錄紅燈測試指令 exit 1。
- `acceptance-run-p4.md:7-15,40-44` 記錄受審版本四案全數通過、測試指令 exit 0，並完成紅燈 commit 祖先關係核對。
- `handoff-p4.md:121-123` 記錄建置與完整階段驗證 exit 0，部分驗收 exit 3。
- `../../workflow/bdd-acceptance/tools/ac_trace.py:2307` 明確定義部分驗收執行成功時回傳 3，因此本次 exit 3 不屬於驗證失敗。

## 五、未驗證項目與原因

| 項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | 包含會寫入快取及測試資料的操作，嚴格唯讀限制下未重跑 |
| `go vet ./...` | 可能寫入 Go 建置快取 |
| `go test -race -count=1 ./...` | 需要建置暫存檔及 PostgreSQL 測試資料 |
| `go build -o ../.scratch/sdlc-server ./cmd/server` | 需要寫入二進位檔案 |
| `ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2` | 需要產生驗收報告、JUnit 檔案及測試資料 |
| Cursor 桌面版實際連線 | 僅完成設定格式與文件核對，未啟動客戶端 |
| 遠端即時分支狀態 | 未執行 `git fetch`，僅核對現有遠端追蹤參照 |
| Playwright、Docker Compose | `handoff-p4.md:140-141` 列為 P5 範圍 |

## 六、試跑觀察

1. macOS 預設 Git 啟動時嘗試建立 `/tmp/xcrun_db-*` 快取，遭唯讀沙箱拒絕。後續直接使用 `/Library/Developer/CommandLineTools/usr/bin/git` 執行唯讀查詢，`git diff --check` 再次取得 exit 0。
2. 部分驗收報告的 exit 3 與工具定義一致，整合者應保留部分驗收的適用範圍。`acceptance-run-p4.md:1-3` 明確限制該報告不得替代 4.6／4.7 完整驗收。
3. 本輪未修改任何檔案，未執行任何 Git 寫入操作。

審查結論：通過