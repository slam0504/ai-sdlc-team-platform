# stage1-mvp-p4 第 7 輪審查紀錄

基準 SHA：28d6e7c11f36b3b5a7e492d54a1d059e658bdd75
受審 SHA：f71178ce96e06f952ed1449ad61f0ff070d562f6

**本輪需修正。** R6 的權限阻塞已有對應修正，但 Cursor 交接包的認證設定仍與桌面版支援的環境變數語法不符。

本輪依草案第 4.4 節執行完整差異審查，未採用 3C 確認輪。

## 一、問題清單

### [阻塞] B1　Cursor MCP 設定使用錯誤的環境變數語法

**判定依據**為第一層硬阻塞，`S1MVP_S05_1` 要求產出五種 Agent 各自適用的設定格式。

- `docs/acceptance/stage1-mvp.md:99` 要求切換五種 Agent 並產出對應設定。
- `backend/internal/adapters/agentbridge/renderer.go:170-181` 產生 `.cursor/mcp.json`，Authorization 使用 `Bearer ${SDLC_AGENT_PAT}`，搭配 `cursor` 桌面版啟動指令。
- `backend/internal/adapters/httpapi/p4_agent_mcp_test.go:580-583` 將相同語法寫成預期結果。
- `backend/internal/adapters/agentbridge/renderer_test.go:79-89` 僅檢查環境變數名稱與 JSON 格式，未驗證 Cursor 能否解析該變數。

[Cursor MCP 設定文件](https://cursor.com/docs/context/mcp) 的 Config interpolation 章節指定環境變數使用 `${env:NAME}`，Authorization 範例亦採此格式。[Cursor 官方論壇的相容性說明](https://forum.cursor.com/t/cursor-agent-does-not-inherit-from-direnv/154356) 另指出桌面版與 `cursor-agent` CLI 的解析行為存在差異。

目前產生器針對桌面版輸出 CLI 使用的語法，可能使 Cursor 無法代入 PAT，導致 `/mcp` 認證失敗。現有驗收測試會接受這份錯誤設定。

**修正要求**

1. Cursor 桌面版設定改用 `Bearer ${env:SDLC_AGENT_PAT}`。
2. 補充 Cursor 專屬測試，解析 JSON 後精確核對 Authorization 欄位。
3. 現有驗收測試已將錯誤語法列為預期值，應依 BDD 流程處理測試修訂與紅燈證據，避免直接放寬斷言。

本項已完成程式碼及文件交叉查證，未實際啟動 Cursor 驗證。

## 二、前輪修正複核

### R6 B1　一般 HTTP 控制面拒絕 Agent PAT — 已修正

重新追蹤正式伺服器的路由與認證流程，確認原先指出的存取路徑已加入權限檢查。

| 查核項目 | 證據 |
|---|---|
| Decision、Gate、Collab 分離至人類控制面 | `backend/cmd/server/main.go:318-326` |
| 一般 BU、Audit、Collab 路由套用拒絕 Agent 的處理器 | `backend/cmd/server/main.go:329-337` |
| 已認證的 Agent 回傳 Forbidden | `backend/cmd/server/main.go:342-353` |
| 認證成功後將 Principal 放入請求 Context | `backend/internal/adapters/httpapi/auth_handler.go:69-93` |
| 交接包仍檢查 BU 與節點群組權限 | `backend/internal/application/agentbridge/service.go:374-410` |
| 正式伺服器回歸測試涵蓋權限拒絕及敏感內容外洩 | `backend/cmd/server/main_test.go:452-522` |

上述為本輪靜態複核結果。回歸測試未在本輪重新執行。

## 三、完成條件與交接紀錄

| 項目 | 判定與證據 |
|---|---|
| 修改範圍 | 符合。`git diff --name-status 28d6e7c f71178c` 列出 16 個新增檔案、2 個修改檔案，均在 `docs/plan/stage1-mvp-plan.md:96` 授權範圍內。 |
| 分支版本 | 符合。本機 `HEAD` 與兩個 `origin` 遠端追蹤參照均符合指定版本，亦與 `handoff-p4.md:3-7` 一致。 |
| Commit trailer | 符合。實測 9 筆 commit 均具備 `Phase: stage1-mvp-p4`、`Refs: stage1-mvp-plan-v1`，與 `handoff-p4.md:118-127` 一致。 |
| 紅燈證據 | 符合。`red-p4.md:11-15,26-31` 記載測試指令 exit 1，四個案例均有實際失敗紀錄。 |
| 測試檔完整性 | 符合。`git diff ab45453 f71178c -- backend/internal/adapters/httpapi/p4_agent_mcp_test.go` 無差異，與 `acceptance-run-p4.md:40-43` 一致。 |
| P4 部分驗收 | 報告記載 4/4 通過，測試指令 exit 0，版本相符。見 `acceptance-run-p4.md:7-17,45-58`。惟 S05_1 存在 B1 所述驗證缺口。 |
| P4 完成條件 | **未完全達成**。Cursor 設定相容性仍需修正，依據 `docs/plan/stage1-mvp-plan.md:49,96`、`docs/acceptance/stage1-mvp.md:99`。 |

另核對測試確實使用 PostgreSQL Repository、HTTP 測試伺服器及既有 Gate 政策，並有實際狀態斷言，見 `backend/internal/adapters/httpapi/p4_agent_mcp_test.go:55-94,834-849,1104-1152`。

## 四、驗證結果

### 本輪實際執行

| 命令 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，符合指定受審版本 |
| `git rev-parse origin/feat/stage1-mvp origin/feat/stage1-mvp-p4-agent-mcp` | exit 0，兩個參照均相符 |
| `git diff --stat 28d6e7c f71178c` | exit 0，18 files changed、8670 insertions、1 deletion |
| `git diff --check 28d6e7c f71178c` | exit 0，無格式差異警告 |
| `git diff --exit-code f71178c -- backend docs` | exit 0，工作目錄追蹤內容與受審版本一致 |
| `gofmt -l backend` | exit 0，無輸出 |
| `git log` 搭配 `Phase`、`Refs` trailer 格式查詢 | exit 0，9 筆均符合 |

### 交接紀錄所載結果

以下結果已讀取紀錄，未由本輪獨立重跑。

- `go build` 成功，exit 0。見 `handoff-p4.md:115`。
- `bash scripts/verify-phase.sh` 成功，exit 0。見 `handoff-p4.md:116`。
- `ac_trace.py --run --cases ...` 回傳 exit 3，部分驗收報告記載四案通過、底層測試指令 exit 0。見 `handoff-p4.md:117`、`acceptance-run-p4.md:1-15`。此結果不得代替完整合併驗收。

## 五、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `go build ./cmd/server` | 會產生建置檔案與快取，違反本輪嚴格唯讀限制。 |
| `go vet ./...` | Go 工具鏈可能寫入快取及暫存檔。 |
| `go test -race -count=1 ./...` | 會建立測試執行檔、暫存資料及 PostgreSQL 測試資料。 |
| `bash scripts/verify-phase.sh` | 包含上述 `go vet` 與 `go test`，見 `scripts/verify-phase.sh:15-19`。 |
| `ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2` | 會建立驗收報告、JUnit 與測試執行目錄。 |
| Cursor 實機認證 | `ls -d /Applications/Cursor.app` 回報找不到該路徑，且本輪禁止建立設定檔。 |
| 遠端即時版本 | 未執行會更新本機參照的 `git fetch`，僅核對現有遠端追蹤參照。 |
| Playwright、Docker Compose E2E | 屬 P5 範圍，見 `handoff-p4.md:133-134`。 |

## 六、試跑觀察

- macOS 預設 Git 啟動時嘗試建立 `/tmp/xcrun_db-*` 快取，遭唯讀沙箱拒絕。改用 `/Library/Developer/CommandLineTools/usr/bin/git` 完成後續唯讀查核，未放寬權限。
- `handoff-p4.md:115` 記載建置驗證曾使用 `/tmp/sdlc-server`，與全域暫存目錄規則不一致。後續建議改用工作目錄內的 `.scratch/`。此項屬流程觀察，不影響本輪程式判定。
- 部分驗收報告能證明既定測試通過，但 Cursor 案例亦顯示，測試預期值本身仍需與外部工具契約交叉查證。

審查結論：需修正