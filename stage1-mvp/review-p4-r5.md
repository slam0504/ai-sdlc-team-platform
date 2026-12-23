# stage1-mvp-p4 第 5 輪審查紀錄

基準 SHA：28d6e7c11f36b3b5a7e492d54a1d059e658bdd75
受審 SHA：e2174f16c555ff4af2ec1105859ca96e677f0e8c

**本輪判定需修正，共 1 項阻塞、2 項建議。** 第 4 輪提出的 TCA 摘要核對問題已有修正。本輪發現 `spec.propose` 仍允許對 `Stale` 狀態的 Promise 建立提案。

依 `git-branch-workflow-draft.md:131–165` 審查完整階段差異。本輪為一般第 5 輪，未套用 `3C` 限縮規則。

## 一、問題清單

### [阻塞] B1 — `spec.propose` 未拒絕 Stale Promise

判定依據為第一層規格未達。

| 位置 | 查證結果 |
|---|---|
| `docs/acceptance/stage1-mvp.md:105–108` | 明定 STALE 寫入皆須拒絕。 |
| `backend/internal/adapters/mcp/server.go:24–26` | `target_promise_id` 的工具契約明定目標為 Active Promise。 |
| `backend/internal/application/agentbridge/service.go:650–658` | 僅拒絕 `Dropped`、`Superseded`，允許 `Stale`、`Proposed`、`LikelyOverturned` 繼續執行。 |
| `backend/internal/application/agentbridge/service.go:669–718` | 後續建立 Spec、ImpactEdge 與 Gate1 送審單。 |
| `backend/internal/application/decision/service.go:592–603` | 建立關聯時僅確認來源與目標存在，未補做生命週期檢查。 |

**對抗查證結果**

已排除「下游 Domain 或 Application 會再次攔截」的可能性。`backend/internal/domain/decision/aggregate.go:341–373` 允許 Active 節點進入 Stale，沒有排除 Promise 類型。

現有成功案例使用 Active Promise（`backend/internal/adapters/httpapi/p4_agent_mcp_test.go:771`），Stale 拒絕案例則測試 `taskrun.submit_evidence`（同檔 `1131–1152`），無法涵蓋此缺口。

**修正要求**

- `SpecPropose` 在交易內要求 `targetPromise.LifecycleState == decision.StateActive`。
- 新增 PostgreSQL 與 MCP 整合回歸測試，至少涵蓋 Stale Promise，並確認拒絕原因及事件、節點、關聯、Gate 零新增。
- 保留既有 Active Promise 成功案例及紅燈驗收檔。

本項為靜態程式路徑確認，未在唯讀環境實際送出寫入請求。

### [建議] S1 — TaskRun 版本檢查與 Gate3 建立之間存在併發空窗

`backend/internal/application/agentbridge/service.go:1230–1266` 先讀取 TaskRun 事件並核對版本，之後才取得目標鎖。

`backend/internal/adapters/postgres/gate_repo.go:32–43` 使用全域事件鏈列鎖，而 `backend/internal/adapters/postgres/eventstore.go:529–535` 的冪等鎖依操作名稱及冪等鍵區分，無法保證提交證據與申請 Gate3 共用同一把冪等鎖。

若另一筆提交證據在版本檢查後、取得目標鎖前完成，Gate3 申請可能沿用舊版 TaskRun 的檢查結果。後續 `service.go:1367–1378` 傳給 `OpenGateTx` 的版本是決策節點版本。

建議取得目標鎖後重新核對 TaskRun 版本，並補併發整合測試。本輪未實測交易交錯結果，未列為阻塞。

### [建議] S2 — HTTP 交接包與 MCP 的 PAT 讀取權限邊界應明確化

- `backend/cmd/server/main.go:321–326` 將 Agent HTTP 端點接至共用認證中介層。
- `backend/internal/application/authsvc/service.go:205–217` 允許 PAT 建立具備 owner 角色與群組的 Principal。
- `backend/internal/application/agentbridge/service.go:374–442、1474–1503` 的交接包讀取檢查角色、BU 與群組，但未檢查 PAT scope。
- 同檔 `1637–1650` 的 MCP 唯讀工具明確要求 `mcp:read`。

因此，缺少 `mcp:read` 的 PAT 仍可能透過 HTTP 交接包取得節點內容。

交接紀錄 `handoff-p4.md:22–26` 將 scope 限制明列於 MCP 工具，目前證據不足以認定相同限制必須適用於 HTTP。建議明定 HTTP 交接包是否僅供人類 Session 使用，或同步限制 PAT 讀取權限，並建立對應測試。

## 二、第 4 輪修正複核

| 前輪項目 | 複核結果 | 證據 |
|---|---|---|
| B1：TCA 核准摘要未核對 | 已修正 | `backend/internal/application/agentbridge/service.go:1044–1073、1764–1822` |
| Gate3 摘要與核准單綁定 | 已補強 | 同檔 `1202–1205、1297–1345` |
| TaskRun 租約到期拒絕 | 已補強 | 同檔 `1044–1051、1299–1306` |
| 摘要及 Gate2 不符的回歸測試 | 已建立 | `backend/internal/adapters/httpapi/p4_agent_mcp_regression_test.go:1254–1317、1319–1395` |
| 租約到期邊界測試 | 已建立 | `backend/internal/application/agentbridge/service_test.go:797–822` |

上述結果來自實作與測試內容複核，未自行重跑測試。

## 三、驗證結果

### 本輪實際執行

| 檢查項目 | 實測結果 |
|---|---|
| `git rev-parse HEAD` 與兩個遠端追蹤分支 | 與指定版本一致，exit 0 |
| `git diff --stat 28d6e7c e2174f1` | 18 個檔案，新增 8,056 行、刪除 1 行，exit 0 |
| `git diff --check 28d6e7c e2174f1` | exit 0 |
| `git diff --quiet HEAD --` | exit 0，追蹤檔案與受審版本一致 |
| `git diff --quiet ab45453 e2174f1 -- backend/internal/adapters/httpapi/p4_agent_mcp_test.go` | exit 0，紅燈驗收檔未變更 |
| `gofmt -l backend` | 無輸出，exit 0 |
| `ac_trace.py --verify-chain ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md` | v1 核准紀錄通過，exit 0 |
| `git log` 解析 `Refs`、`Phase` | 7 筆 commit 均為 `stage1-mvp-plan-v1`、`stage1-mvp-p4` |

### 範圍與交接紀錄

- **修改範圍符合規劃書。** `docs/plan/stage1-mvp-plan.md:96` 授權的路徑涵蓋本次 18 個變更檔案，與 `handoff-p4.md:81–90` 相符。
- **驗收清單符合追加限制。** `git diff 28d6e7c e2174f1 -- docs/acceptance/stage1-mvp.tests.md` 僅新增指定的 4 筆案例。
- **紅燈證據存在。** `red-p4.md:1–14` 記錄紅燈測試指令 exit 1，且紅燈驗收檔比對未變更。
- **部分驗收報告與受審版本一致。** `acceptance-run-p4.md:7–18、47–58` 記錄指定案例 4/4 通過，測試指令 exit 0。
- **部分驗收 exit 3 屬預期結果。** `ac_trace.py:2307` 明定成功的部分驗收回傳 3，故不判定為驗證失敗。
- **交接紀錄仍需隨修正更新。** `handoff-p4.md:3–8` 記載目前版本及完成狀態，後續修正應同步更新受審版本與驗證證據。

四項指定案例已有通過紀錄，但 B1 顯示尚有規格要求未被現有案例涵蓋。

## 四、未驗證項目與原因

本輪遵守嚴格唯讀限制，未執行下列會產生檔案、建置快取、測試資料或資料庫寫入的指令。

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | 包含 Go 建置分析與實際測試，會產生快取及測試資料 |
| `go vet ./...` | 可能寫入 Go 建置快取 |
| `go test -race -count=1 ./...` | 需要測試執行環境及 PostgreSQL 寫入 |
| `go build -o /tmp/sdlc-server ./cmd/server` | 會建立二進位檔案 |
| `ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2` | 會產生驗收報告、JUnit 與測試資料 |
| B1、S1、S2 的動態重現 | 需要建立測試資料、權杖或執行資料庫交易 |

`handoff-p4.md:96–102` 所載建置與全套測試成功結果列為階段執行者提供的證據，未列入本輪親自執行的結果。

P5 的 Playwright、Docker Compose 與全量 19 案例驗收依 `docs/plan/stage1-mvp-plan.md:97` 屬後續階段，本輪未執行。

## 五、試跑觀察

- macOS 系統 `/usr/bin/git` 在唯讀沙箱內嘗試建立 `/tmp/xcrun_db-*` 快取時遭拒。改用 `/Library/Developer/CommandLineTools/usr/bin/git` 後完成唯讀 Git 檢查，未要求提升權限。
- 本輪沒有修改檔案，沒有執行 Git 寫入操作。
- 第 5 輪仍存在第一層規格阻塞，不符合草案第 4.4 節的單次確認輪條件。

審查結論：需修正