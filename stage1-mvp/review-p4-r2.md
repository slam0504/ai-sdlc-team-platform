# stage1-mvp-p4 第 2 輪審查紀錄

基準 SHA：28d6e7c11f36b3b5a7e492d54a1d059e658bdd75
受審 SHA：776fb846d53b0f1baab171213389b61bce967ff4

**本輪判定需修正，共 2 項阻塞、1 項建議。** 前輪 B1、B3、B4 已有修正證據，B2 仍有明文權杖儲存及錯誤訊息回顯問題。四個指定 BDD 案例已有通過紀錄。

依 `git-branch-workflow-draft.md:131–165` 第 4.4 節審查完整階段差異，本輪未套用確認輪 3C 的限縮規則。

## 一、問題清單

### [阻塞] B1 — 明文 PAT 仍可透過特定前綴寫入個人設定

**判定依據為第一層安全缺陷，屬前輪 B2 未完全修正。**

`handoff-p4.md:16、47、95` 宣稱已全面阻擋明文 PAT（個人存取權杖），但目前的判斷仍有遺漏。

- `backend/internal/application/authsvc/service.go:273–278` 實際核發的 PAT 為 `pat_` 加上 64 個十六進位字元。
- `backend/internal/domain/agent/profile.go:17、185–187` 使用 `(?i)(?:^|[^a-z0-9])pat_[a-z0-9]`，要求 `pat_` 前方為字串起點或非英數字元。
- `backend/internal/domain/agent/profile.go:63–77、99–114` 工作目錄範本及自訂設定均依賴上述判斷。
- `backend/internal/application/agentbridge/service.go:348–363` 驗證成功後直接寫入並回傳設定。
- `backend/internal/adapters/postgres/agent_store.go:84–115` 將設定原文寫入 PostgreSQL。
- `backend/internal/adapters/httpapi/agent_handler.go:191–204` 將工作目錄及自訂設定原文放入回應。

本輪以 Perl 直接讀取程式中的正規表示式，使用符合核發格式的合成字串進行比對，exit 0。

| 測試輸入 | 實測結果 |
|---|---|
| `pat_` 加 64 個 `a` | match |
| `prefixpat_` 加 64 個 `a` | no-match |
| `compat_mode` | no-match |

第二筆輸入包含完整且符合核發格式的權杖，現行判斷仍會放行。這也違反 `docs/acceptance/stage1-mvp.md:40` 所訂明文僅回傳一次、資料庫僅儲存雜湊的安全要求。

**修正要求**

辨識完整核發格式時，不應依賴前方分隔字元。保留既有縮短測試權杖的防護及正常字詞相容性，補上工作目錄、`custom_config` 鍵和值的回歸測試，驗證 HTTP 422、回應不含原文、資料庫未被覆寫。

### [阻塞] B2 — 非法 Agent 類型及工具名稱仍會在錯誤回應中回顯明文 PAT

**判定依據為第一層安全缺陷。**

交接紀錄 `handoff-p4.md:16、95` 明確要求錯誤訊息不得回顯明文權杖，但實際錯誤處理仍會串接使用者輸入。

- `backend/internal/domain/agent/profile.go:53–56` 在明文權杖檢查之前呼叫 `ParseAgentType`。
- `backend/internal/domain/agent/types.go:31–34` 非法類型的錯誤訊息直接串接 `raw`。
- `backend/internal/domain/agent/profile.go:85–89` 非法工具名稱的錯誤訊息同樣直接串接 `raw`。
- `backend/internal/adapters/httpapi/agent_handler.go:111–122` 將驗證錯誤交給 `WriteProblem`。
- `backend/internal/adapters/httpapi/problem.go:106–113` 將 `RuleViolation.Message` 原樣放入 HTTP 回應的 `detail`。
- `backend/internal/application/agentbridge/service.go:378–383` 交接包的 `agent_type` 查詢參數也會經過相同的型別解析。

因此，將明文 PAT 誤填至 `agent_type` 或 `enabled_tools` 時，雖然請求會被拒絕，權杖仍會出現在錯誤回應中。

現有回歸測試 `backend/internal/adapters/httpapi/p4_agent_mcp_regression_test.go:498–596` 涵蓋工作目錄及自訂設定，尚未涵蓋上述錯誤路徑。

**修正要求**

避免將未經遮蔽的輸入串接至對外錯誤訊息，並補上非法 Agent 類型、工具名稱及交接包類型覆寫的回歸測試。保留既有 HTTP 狀態與業務錯誤碼。

### [建議] S1 — Cursor 指令的預設工作目錄無法展開為使用者家目錄

前輪 S2 已處理空白及單引號，但修正後會將 `~` 一併放進單引號。

- `backend/internal/adapters/agentbridge/renderer.go:50–54` 預設工作目錄為 `~/workspace/{bu_id}`。
- `backend/internal/adapters/agentbridge/renderer.go:181、200–202` 將完整路徑以單引號包覆。
- `backend/internal/adapters/agentbridge/renderer_test.go:104–129` 測試直接要求輸出含單引號的 `~` 路徑。

本輪執行以下唯讀命令，exit 0。

```sh
printf '%s\n' '~/workspace/bu-alpha' ~/workspace/bu-alpha
```

實測輸出為：

```text
~/workspace/bu-alpha
/Users/eason/workspace/bu-alpha
```

Shell 交給 Cursor 的第一個參數會保留字面上的 `~`。本輪未啟動 Cursor，無法確認該程式是否另外處理此路徑，因此列為建議。

建議對 `~/` 前綴使用安全的家目錄展開方式，其餘路徑繼續進行引號跳脫，並驗證 Shell 實際傳入的參數。

## 二、前輪問題複核

| 前輪項目 | 本輪判定 | 查證依據 |
|---|---|---|
| B1 冪等回放略過群組權限 | 已修正，靜態查證通過 | `backend/internal/application/agentbridge/service.go:612–627、787–801、939–953、1163–1187` 四項寫入均在 `ExecuteIdempotent` 前檢查目標權限。`p4_agent_mcp_regression_test.go:450–495` 驗證拒絕回放、無資料洩漏及事件數不變。 |
| B2 明文 PAT 儲存 | 部分修正 | `backend/internal/domain/agent/profile.go:17、73–77、108–110` 已補常見分隔形式，仍存在本輪 B1、B2。 |
| B3 Gate3 目標綁定不一致 | 已修正，靜態查證通過 | `backend/internal/application/agentbridge/service.go:1155–1157、1275–1291、1555–1565` 檢查衝突並由伺服器設定目標。`p4_agent_mcp_regression_test.go:680–763` 驗證拒絕錯誤綁定及合法資料庫結果。 |
| B4 `backend/cmd/server/` 越界 | 已修正 | `docs/plan/stage1-mvp-plan.md:96` 已明確授權該目錄，`git diff --stat 28d6e7c 776fb84` 列出的 17 個檔案均在允許範圍。 |
| S1 未知環境名稱套用開發設定 | 已修正 | `backend/cmd/server/main.go:71–81、100–118、127–133`，以及 `backend/cmd/server/main_test.go:81–121`。 |
| S2 Cursor 路徑跳脫 | 部分修正 | `backend/internal/adapters/agentbridge/renderer.go:181、200–202` 已處理單引號，家目錄展開問題見本輪 S1。 |
| S3 Gate 拒絕原因驗證不足 | 已補強 | `backend/internal/adapters/httpapi/p4_agent_mcp_regression_test.go:865–866、881–882、928–929、960–961、985–986、1010–1011` 已核對具體錯誤碼與訊息。 |

## 三、完成條件與交接紀錄核對

`docs/plan/stage1-mvp-plan.md:96` 要求保留紅燈證據並通過四個指定案例。

| 完成條件 | 查證結果 |
|---|---|
| 紅燈證據 | `red-p4.md:3–15` 記錄測試指令 exit 1，紅燈提交為 `ab45453`。 |
| S1MVP_S05_1 | 既有報告通過，測試位於 `backend/internal/adapters/httpapi/p4_agent_mcp_test.go:508`。 |
| S1MVP_S05_2 | 既有報告通過，測試位於同檔 `:706`。 |
| S1MVP_S06_1 | 既有報告通過，測試位於同檔 `:758`。 |
| S1MVP_S06_2 | 既有報告通過，測試位於同檔 `:880`。 |
| 測試資料與執行方式 | 同檔 `:50–72、142–158` 使用測試資料庫、PostgreSQL adapters、HTTP 路由及 MCP handler，OIDC 使用測試替身。 |
| 測試清單 | `docs/acceptance/stage1-mvp.tests.md:18–21` 追加四筆對應項目。 |
| 驗收報告版本 | `acceptance-run-p4.md:7–17、40–45` 記錄受審版本、4/4 通過、測試指令 exit 0、紅燈測試檔無差異。 |

`handoff-p4.md:77` 記錄的部分驗收 exit 3 符合 `ac_trace.py:2307` 對部分驗收成功的回傳規則，**不列為驗證失敗**。

交接紀錄對明文 PAT 防護的完成宣告則超出實際程式所能保證的範圍，須隨本輪 B1、B2 修正後更新。

## 四、本輪實際執行的驗證

以下均為唯讀操作。

| 檢查命令或項目 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | 與受審版本一致 |
| `git rev-parse origin/feat/stage1-mvp origin/feat/stage1-mvp-p4-agent-mcp` | 本機遠端追蹤參照分別符合指定基準及受審版本 |
| `git diff --stat 28d6e7c 776fb84` | 17 個檔案，新增 7,168 行 |
| `git diff --check 28d6e7c 776fb84` | exit 0 |
| `git diff --quiet 776fb84 -- backend docs` | exit 0 |
| `git diff --quiet ab45453 776fb84 -- backend/internal/adapters/httpapi/p4_agent_mcp_test.go` | exit 0，原紅燈驗收測試未變更 |
| 依 `handoff-p4.md:71` 所列禁止修改路徑執行基準至受審版本的 `git diff --quiet` | exit 0 |
| `git log` 核對 `Refs`、`Phase` trailers | 4 筆提交均為 `stage1-mvp-plan-v1`、`stage1-mvp-p4` |
| `gofmt -l backend` | exit 0，無輸出 |
| `bash -n scripts/verify-phase.sh` | exit 0 |
| `python3 -B …/ac_trace.py --verify-chain ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md` | exit 0，v1 逐版核對通過 |
| 讀取原始 PAT 正規表示式進行合成字串比對 | exit 0，重現英數前綴漏判 |
| Shell 路徑展開比對 | exit 0，確認引號內的 `~` 未展開 |

## 五、未驗證項目與原因

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:15–19` 會執行 Go 分析及測試，涉及建置快取及測試資料庫寫入。 |
| `go vet ./...` | Go 工具鏈可能建立快取及中間檔案。 |
| `go test -race -count=1 ./...` | 會建立測試執行檔、快取及資料庫測試資料。 |
| `go build -o … ./cmd/server` | 會寫入建置產物。 |
| `ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2` | 會建立執行目錄、驗收報告及測試資料。 |
| 本輪 B1、B2 HTTP 與 PostgreSQL 重現 | 嚴格唯讀限制，僅完成程式路徑及正規表示式查證。 |
| 遠端伺服器即時分支狀態 | 未執行會更新本機參照的 `git fetch`，僅核對既有遠端追蹤參照。 |
| Playwright、Docker Compose、Nginx 整合驗證 | `docs/plan/stage1-mvp-plan.md:97` 明列為 P5 範圍。 |

`handoff-p4.md:75–77` 已記載建置、全套驗證及部分驗收結果。本輪僅核閱既有紀錄，未將其列為審查者親自重跑的結果。

## 六、試跑觀察

- macOS 預設 `/usr/bin/git` 在唯讀環境下會觸發 `xcrun` 快取建立失敗訊息。後續直接使用 `/Library/Developer/CommandLineTools/usr/bin/git` 完成唯讀核對，相關差異檢查均取得明確結束碼。
- R2 已補上多項有效回歸測試，但 `p4_agent_mcp_regression_test.go:498–596` 的 `AllFields` 命名與實際涵蓋範圍仍有落差。下一輪應補足本輪兩項阻塞的反例。
- 本輪未修改任何專案或紀錄檔案，未執行 Git 寫入操作。

依草案第 4.4 節第一層判定，本輪仍有安全缺陷，不符合合併條件。修正後須以新的受審版本重新審查。

審查結論：需修正