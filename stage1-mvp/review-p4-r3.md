# stage1-mvp-p4 第 3 輪審查紀錄

基準 SHA：28d6e7c11f36b3b5a7e492d54a1d059e658bdd75
受審 SHA：9cf07cd0517b41d35d032d9b4b83a3dcc9c0fb03

**本輪判定需修正，共 1 項阻塞、1 項建議。** 前輪指定的修正已有實作與回歸測試證據，但仍存在 JSON 驗證階段回顯明文 PAT 的安全缺陷。

依 `git-branch-workflow-draft.md:131–165` 第 4.4 節審查完整階段差異。本輪為一般第 3 輪，未套用確認輪 3C 的限縮規則。

## 一、問題清單

### [阻塞] B1 — 重複的 JSON 欄位名稱仍會在錯誤回應中回顯明文 PAT

**判定依據為第一層安全缺陷。**

`handoff-p4.md:16、106` 宣稱禁止於錯誤訊息回顯明文 PAT（個人存取權杖）。本輪修正已處理領域層的錯誤訊息，但 HTTP 請求解析階段仍有遺漏。

**程式路徑證據**

| 位置 | 實際行為 |
|---|---|
| `backend/internal/adapters/httpapi/agent_handler.go:100–111` | 更新個人設定時先呼叫 `decodeStrictJSON`，解析失敗直接交給 `WriteProblem`。 |
| `backend/internal/adapters/httpapi/decision_handler.go:861–864` | 在反序列化及領域驗證前呼叫 `validateStrictJSONObject`。 |
| `backend/internal/adapters/httpapi/decision_handler.go:810–827、842–844` | 遞迴檢查巢狀 JSON 物件。重複欄位會以 `fmt.Sprintf("duplicate or ambiguous JSON key %q", key)` 將原始欄位名稱寫入錯誤訊息。 |
| `backend/internal/adapters/httpapi/problem.go:66–85` | 將 `ex.Message` 放入回應的 `detail`，只有伺服器內部錯誤才遮蔽訊息。 |
| `backend/internal/domain/agent/profile.go:99–115` | 個人設定的 PAT 檢查位於上述解析程序之後，無法攔截這條錯誤路徑。 |

**重現條件**

使用具有合法登入身分的使用者更新個人設定，原始 JSON 的 `custom_config` 內含兩個相同、符合核發格式的 PAT 欄位名稱。

依上述程式路徑，重複欄位檢查會先拒絕請求，並將完整欄位名稱放入錯誤回應。即使資料未寫入 PostgreSQL，仍違反交接紀錄承諾的錯誤訊息保密要求。

現有回歸測試 `backend/internal/adapters/httpapi/p4_agent_mcp_regression_test.go:498–715` 已涵蓋一般設定欄位、英數前綴、非法 Agent 類型、工具名稱及查詢參數，但未涵蓋重複 JSON 欄位名稱。

**修正要求**

- 在 P4 允許修改的 HTTP handler 範圍內，避免直接回傳含原始欄位名稱的解析錯誤，保留既有 HTTP 狀態與錯誤碼。
- 補上使用原始 JSON 字串的回歸測試，驗證重複欄位遭拒、完整回應不含 PAT，且既有設定未被覆寫。
- 若選擇修改共用 JSON 驗證函式，須先處理 `docs/plan/stage1-mvp-plan.md:96` 的階段範圍授權。

本項已完成靜態程式路徑查證，受嚴格唯讀限制，未實際送出 HTTP 請求。

### [建議] S1 — 交接包對一般 `pat_` 子字串的判斷仍可能誤拒合法內容

`backend/internal/domain/agent/profile.go:17–18、187–188` 已使用兩組正規表示式區分完整 PAT 與一般字詞，但 `backend/internal/adapters/agentbridge/renderer.go:46–48、96–98` 仍使用不分大小寫的 `strings.Contains(..., "pat_")`。

例如節點標題或規則包含 `compat_mode`，就可能在產生交接包時被判定為明文 PAT。

`backend/internal/adapters/agentbridge/renderer.go:237、251` 顯示 JSON 與 Markdown 兩種格式都會將節點標題寫入工作摘要。

本輪以 Python 直接讀取原始碼中的正規表示式，並比較子字串判斷，exit 0。

| 合成輸入 | 領域層正規表示式 | Renderer 子字串判斷 |
|---|---|---|
| `prefixpat_` 加 64 個十六進位字元 | 命中 | 命中 |
| `compat_mode` | 未命中 | 命中 |
| `${SDLC_AGENT_PAT}` | 未命中 | 未命中 |

建議統一明文 PAT 的辨識規則，並補上節點標題、規則包含正常字詞的交接包測試。

此項會明確回傳錯誤，未符合第二層重大三條件中的「錯了不報錯」，因此列為建議。

## 二、前輪問題複核

逐項重新讀取受審版本的程式與測試後，判定如下。

| 前輪項目 | 本輪判定 | 證據 |
|---|---|---|
| R2 B1 英數前綴 PAT 漏判 | 已修正 | `backend/internal/domain/agent/profile.go:17–18、75、110、187–188`，以及 `p4_agent_mcp_regression_test.go:596–650`。本輪正規表示式比對亦命中完整前綴案例。 |
| R2 B2 非法 Agent 類型及工具名稱回顯 | 原指定路徑已修正，另發現本輪 B1 | `backend/internal/domain/agent/types.go:31–35`、`profile.go:84–94`、`p4_agent_mcp_regression_test.go:651–715`。 |
| R2 S1 Cursor 家目錄展開 | 已修正 | `backend/internal/adapters/agentbridge/renderer.go:181、200–210`、`renderer_test.go:105–171`。本輪另以 `/bin/sh` 實測三組路徑均符合預期。 |
| R1 B1 冪等重送群組權限 | 保留修正 | `backend/internal/application/agentbridge/service.go:612–627、787–801、1492–1541`、`p4_agent_mcp_regression_test.go:302–497`。 |
| R1 B3 Gate3 目標綁定 | 保留修正 | `backend/internal/application/agentbridge/service.go:1275–1318、1555–1565`、`p4_agent_mcp_regression_test.go:717–885`。 |
| R1 B4 伺服器組合根範圍 | 已取得授權 | `docs/plan/stage1-mvp-plan.md:96` 已包含 `backend/cmd/server/`。 |
| R1 S3 拒絕原因驗證 | 已補強 | `p4_agent_mcp_regression_test.go:985–986、1001–1002、1048–1049、1080–1081、1105–1106、1130–1131` 明確檢查錯誤碼及原因。 |

## 三、完成條件與交接紀錄核對

依 `docs/plan/stage1-mvp-plan.md:67、96`，P4 須保留紅燈證據並通過四個指定案例。

| 完成條件 | 核對結果 | 證據 |
|---|---|---|
| 階段修改範圍 | 符合 | `git diff --numstat 28d6e7c 9cf07cd` 共 18 檔，符合規劃書第 96 行及 `handoff-p4.md:66–75`。 |
| 紅燈證據 | 符合 | `red-p4.md:7–16、27–30` 記錄四案失敗。紅燈驗收測試檔與受審版本比對 exit 0。 |
| S1MVP_S05_1 | 已有通過紀錄 | `p4_agent_mcp_test.go:602–700`，檢查五種 Agent、設定格式及交接包內容。 |
| S1MVP_S05_2 | 已有通過紀錄 | `p4_agent_mcp_test.go:726–753`，檢查非法類型 422 與跨 BU 403。 |
| S1MVP_S06_1 | 已有通過紀錄 | `p4_agent_mcp_test.go:834–870`，檢查 Proposed、Gate1 pending 及事件身分歸屬。 |
| S1MVP_S06_2 | 已有通過紀錄 | `p4_agent_mcp_test.go:1017–1209` 及 `p4_agent_mcp_regression_test.go:973–1133`，檢查越權、Gate 前置條件與 Stale 拒絕。 |
| 部分驗收版本 | 符合 | `acceptance-run-p4.md:7–18、47–58`，受測 HEAD 一致，4/4 通過，測試指令 exit 0。 |
| 交接紀錄安全宣告 | 未完全符合 | `handoff-p4.md:16、106` 的明文 PAT 零回顯宣告仍受本輪 B1 影響。 |

`ac_trace.py --run --cases` 的 exit 3 已核對工具原始碼 `~/playground/workflow/bdd-acceptance/tools/ac_trace.py:2307`，為指定案例部分驗收的預期結束碼，本輪不將其判定為驗證失敗。

## 四、本輪實際執行的驗證

以下均為本輪獨立執行的唯讀檢查。

| 檢查命令 | 實測結果 |
|---|---|
| `git rev-parse HEAD origin/feat/stage1-mvp origin/feat/stage1-mvp-p4-agent-mcp` | HEAD、整合分支與階段分支的本機遠端追蹤參照均符合指定版本。 |
| `git merge-base --is-ancestor 28d6e7c 9cf07cd` | exit 0 |
| `git diff --quiet HEAD --` | exit 0，追蹤檔案與 HEAD 一致。 |
| `git diff --check 28d6e7c 9cf07cd` | exit 0 |
| `git diff --stat 28d6e7c 9cf07cd` | 18 檔，新增 7,378 行、刪除 1 行。 |
| `git diff --quiet ab45453 9cf07cd -- backend/internal/adapters/httpapi/p4_agent_mcp_test.go` | exit 0，紅燈驗收測試檔未變更。 |
| `git log` 核對 `Phase`、`Refs` trailers | 5 筆提交均為 `stage1-mvp-p4`、`stage1-mvp-plan-v1`。 |
| `gofmt -l backend` | exit 0，無輸出。 |
| `python3 -B …/ac_trace.py --verify-chain …/acceptance-approval-v1.md` | exit 0，輸出「結論：通過」，v1 核准紀錄通過。 |
| Python 讀取 PAT 正規表示式並比較三組合成輸入 | exit 0，結果詳見 S1。 |
| Python 讀取 Renderer 測試案例並呼叫 `/bin/sh` 展開路徑 | exit 0，3/3 符合預期。 |

本輪 shell 路徑實測輸出如下。

```text
/tmp/test-home/workspace/bu-alpha True
/tmp/test-home/my workspace/team's repo/bu-alpha True
/tmp/my workspace/bu-alpha True
```

## 五、未驗證項目與原因

本輪遵守嚴格唯讀限制，未執行下列可能寫入檔案、測試資料庫或建置快取的操作。

| 未執行項目 | 原因與現有證據 |
|---|---|
| `go build ./cmd/server` | 會產生建置輸出及快取。交接紀錄 `handoff-p4.md:85` 記載 exit 0。 |
| `go vet ./...` | 可能寫入 Go 建置快取。交接紀錄第 86 行記載通過。 |
| `go test -race -count=1 ./...` | 會建置測試程式，整合測試亦會寫入 PostgreSQL。交接紀錄第 86 行記載通過。 |
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:7–20` 包含上述 vet 與 race 測試，本輪僅獨立執行格式檢查。 |
| `ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2` | 會建立驗收執行目錄及測試產出。已核對既有部分驗收報告。 |
| 本輪 B1 的 HTTP 與 PostgreSQL 重現 | 需要執行服務及建立測試資料。本輪僅完成完整靜態錯誤傳遞路徑查證。 |
| `git fetch origin` | 會更新 Git 參照。本輪僅核對現有遠端追蹤參照，未即時查詢遠端。 |
| Playwright、Docker Compose、完整 19 案驗收 | 屬 P5 與後續整合驗收，依 `docs/plan/stage1-mvp-plan.md:97` 不列為本階段缺失。 |

## 六、試跑觀察

- **唯讀環境**：macOS 預設 Git 啟動時嘗試建立 `xcrun_db` 快取，遭沙箱拒絕。改用 `/Library/Developer/CommandLineTools/usr/bin/git` 後完成唯讀核對，相關檢查均正常回傳。
- **驗收報告**：`acceptance-run-p4.md:56` 顯示 S06_2 缺少關鍵斷言標記，但實際測試檔與補充回歸測試已有拒絕原因及事件數量檢查，未據此判定為假測試。
- **確認輪適用性**：本輪仍有第一層安全阻塞，依草案第 4.4 節第 3 點，尚不符合進入單次確認輪 3C 的條件。

本輪未修改任何檔案，未執行 Git 寫入操作。

審查結論：需修正