# stage1-mvp-p4 第 6 輪審查紀錄

基準 SHA：28d6e7c11f36b3b5a7e492d54a1d059e658bdd75
受審 SHA：df51c7d0fd29b5caee0de312cd38268253f15678

**本輪需修正。** 上輪三項問題均已有對應修正，但正式伺服器仍存在一項可繞過 Agent 讀取權限的缺陷，符合草案第 4.4 節第一層硬阻塞條件。

## 一、問題清單

### [阻塞] B1：一般 HTTP 決策節點端點可繞過 PAT scope 與群組權限

**判定依據**：`git-branch-workflow-draft.md:151–152`，安全／權限缺陷。

P4 新增的正式伺服器將既有 Decision Handler 掛載至接受 PAT 的認證中介層。該路徑允許 Agent 直接取得決策節點明文，未執行 P4 已實作的 `mcp:read` 與 `visibility_group` 檢查。

| 查證位置 | 實際行為 |
|---|---|
| `backend/cmd/server/main.go:317–326` | 正式掛載 Decision、Gate、Agent 與 MCP 路由，Decision 路由使用 `AuthMiddleware`。 |
| `backend/internal/adapters/httpapi/auth_handler.go:69–93` | 接受 Bearer 認證，驗證成功後將使用者身分傳給後續 handler。 |
| `backend/internal/application/authsvc/service.go:169–177,205–218` | PAT 可通過認證，身分包含 owner 的角色、BU、群組及 Token scopes。 |
| `backend/internal/adapters/httpapi/decision_handler.go:85–86,113–146` | 節點清單及單筆查詢只檢查 BU、owner 綁定與角色，未檢查 scopes 或節點群組。 |
| `backend/internal/adapters/httpapi/decision_handler.go:245–285` | 授權後直接查詢並回傳節點，未將使用者群組帶入查詢。 |
| `backend/internal/application/decision/service.go:282–325` | 單筆查詢直接回傳 repository 結果，清單未指定類型與狀態時直接回傳全部資料。 |
| `backend/internal/adapters/postgres/decision_repo.go:179–212` | SQL 僅以 BU、節點 ID 篩選，沒有群組條件。 |
| `backend/internal/adapters/httpapi/decision_handler.go:1208–1226` | 回應包含標題、摘要、Why、Rules、Corner Cases 等業務內容。 |

**對抗查證**

已確認現有測試具備可重現此問題的資料條件。

- `seed/mock_directory.yaml:56–66` 的 `usr-alpha-builder-2` 擁有 `bu-alpha`，群組只有 `grp-eng`、`grp-alpha-core`。
- `backend/internal/adapters/httpapi/p4_agent_mcp_regression_test.go:278–300` 在相同 BU 建立 `grp-exec` 限定節點，並驗證上述使用者的 PAT 無法透過 `promise.read` 讀取。
- `backend/internal/application/agentbridge/service.go:1542–1555` 明確要求使用者具備節點的有效群組。
- `backend/internal/domain/identity/types.go:182–190` 顯示 `OwnerHasRole` 與 `CanAccessBU` 分別只比對角色及 BU，沒有隱含群組檢查。

因此，同一把 PAT 即使遭 MCP 拒絕，依目前程式路徑仍可透過以下端點取得受限制的節點內容。

```http
GET /api/v1/business-units/bu-alpha/decision-nodes
GET /api/v1/business-units/bu-alpha/decision-nodes/{node_id}
```

空 scopes 或只有 `mcp:write` 的 PAT 也存在相同缺口。

以上為完整程式路徑的靜態查證，尚未透過實際 HTTP 請求重現。

**修正要求**

1. 在 P4 授權修改範圍內，確保正式伺服器的一般 Decision HTTP 路由無法繞過 Agent 的讀取權限。若既有契約要求開放 PAT，必須同時落實 scope 與群組檢查。
2. 使用正式伺服器組合方式新增回歸測試，涵蓋空 scopes、僅寫入權限、同 BU 不同群組，以及合法讀取。
3. 驗證清單與單筆查詢均不會洩漏未授權節點內容，並確認既有人類使用者的合法操作未受影響。

### [建議] S1：補足 S1MVP_S06_2 的關鍵斷言標記

`../ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p4.md:56` 明列 `缺少關鍵斷言標記`。

實際讀取測試後，確認已有跨 BU 拒絕、機密內容檢查、Stale 狀態確認及事件筆數比對，證據位於 `backend/internal/adapters/httpapi/p4_agent_mcp_test.go:1011–1030,1120–1153`。

因此不判定為假測試。建議依 `bdd-acceptance/SKILL.md:156` 補足 `AC-ASSERT` 追蹤資訊，並由整合者確認維持紅燈證據有效的處理方式。

## 二、前輪問題複核

| 前輪項目 | 本輪判定 | 查證證據 |
|---|---|---|
| R5 B1：`spec.propose` 未限制 Active Promise | 已修正 | `backend/internal/application/agentbridge/service.go:635–670` 取得鎖後重新讀取並限制 Active；`backend/internal/adapters/httpapi/p4_agent_mcp_regression_test.go:1556–1588` 驗證 Stale、Proposed 拒絕及四張資料表筆數不變，另有 Active 正向案例。 |
| R5 S1：Gate3 等待鎖期間 task_run 版本變動 | 已修正 | `backend/internal/application/agentbridge/service.go:1234–1261` 取得鎖後重新載入版本；`backend/internal/application/agentbridge/service_test.go:891–939` 模擬版本變動並檢查 conflict、Gate 數量及事件數量。 |
| R5 S2：Agent HTTP 讀取缺少 scope 檢查 | 原列三個端點已修正 | `backend/internal/application/agentbridge/service.go:1475–1500` 強制檢查 `mcp:read`；`backend/internal/adapters/httpapi/p4_agent_mcp_regression_test.go:1612–1655` 涵蓋三個端點的拒絕與成功案例。一般 Decision 路由另列本輪 B1。 |

以上為程式碼與測試內容複核，未自行重跑 Go 測試。

## 三、驗證結果

### 本輪獨立執行

| 檢查命令 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，符合受審版本 |
| `git rev-parse origin/feat/stage1-mvp-p4-agent-mcp` | exit 0，本機遠端追蹤參照符合受審版本 |
| `git merge-base --is-ancestor 28d6e7c df51c7d` | exit 0 |
| `git diff --name-status 28d6e7c df51c7d` | exit 0，新增 16 個檔案、修改 2 個檔案 |
| `git diff --check 28d6e7c df51c7d` | exit 0 |
| `git diff --quiet df51c7d -- backend docs` | exit 0，追蹤檔案與受審版本一致 |
| `git diff --quiet ab45453c df51c7d -- backend/internal/adapters/httpapi/p4_agent_mcp_test.go` | exit 0，紅燈測試檔未變更 |
| `git diff --numstat 28d6e7c df51c7d -- docs` | exit 0，測試清單新增 4 行、刪除 0 行 |
| `gofmt -l backend` | exit 0，無輸出 |
| `git log` 搭配 `%(trailers:key=Phase)`、`%(trailers:key=Refs)` | exit 0，8 筆 commit 均符合 `stage1-mvp-p4`、`stage1-mvp-plan-v1` |
| `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --verify-chain ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md` | exit 0，v1 逐版核對通過 |

### 完成條件與交接紀錄核對

- **修改範圍符合規劃。** 18 個變更檔案均落在 `docs/plan/stage1-mvp-plan.md:96` 授權範圍，包含 `backend/cmd/server/`。
- **紅燈證據存在。** `../ai-sdlc-team-platform-records/stage1-mvp/red-p4.md:1–16` 記錄紅燈測試指令 exit 1，紅燈證據判定通過。
- **四項指定案例已有通過紀錄。** `../ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p4.md:7–18,47–58` 記錄受審版本、4/4 通過、測試指令 exit 0，且附紅燈證據。
- **部分驗收 exit 3 符合工具定義。** `bdd-acceptance/SKILL.md:247–252` 與 `ac_trace.py:2307` 均明定指定案例全部通過時回傳 3，此處不列為驗證失敗。
- **交接紀錄所列版本與檢查結果可對照。** `../ai-sdlc-team-platform-records/stage1-mvp/handoff-p4.md:3–8,105–120` 的版本、紅燈檔案及 commit trailer 與本輪獨立檢查相符。

四項案例雖已有通過證據，仍不足以排除本輪 B1 的跨路由權限缺陷。

## 四、未驗證項目與原因

本輪依嚴格唯讀要求，未執行下列可能建立檔案、快取、測試資料或變更外部狀態的操作。

| 未執行項目 | 原因 |
|---|---|
| `go vet ./...` | Go 工具鏈可能寫入建置快取及工作目錄。 |
| `go test -race -count=1 ./...` | 需要建置測試執行檔，整合測試亦涉及 PostgreSQL 資料異動。 |
| `go build ./cmd/server` | 會建立建置產物。 |
| `bash scripts/verify-phase.sh` | `scripts/verify-phase.sh:14–18` 包含上述 vet 與 race test。 |
| `ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2` | 會執行測試並產生驗收結果及中間檔案。 |
| B1 的實際 HTTP 與資料庫重現 | 需啟動測試服務、建立限定群組節點及核發 PAT。 |
| `git fetch origin` | 會更新 Git 參照，本輪僅核對本機既有遠端追蹤參照。 |

交接紀錄 `handoff-p4.md:109–111` 記載建置、全套驗證及部分驗收結果，這些屬階段執行者提供的證據，未視為本輪獨立執行結果。

P5 的 Playwright、Docker Compose 與完整 19 案例驗收不屬本輪完成條件，依據為 `docs/plan/stage1-mvp-plan.md:67,96–97`。

## 五、試跑觀察

1. macOS 預設 `/usr/bin/git` 在唯讀沙箱內出現 `couldn't create cache file '/tmp/xcrun_db-…' (errno=Operation not permitted)`。改用 `/Library/Developer/CommandLineTools/usr/bin/git` 後，唯讀 Git 核對正常完成，未提升權限。
2. P4 回歸測試已涵蓋 MCP 與三個 Agent HTTP 端點，但本輪 B1 顯示正式伺服器組合後仍有其他入口可取得相同資料。建議後續驗收將同一身分、同一資料、不同路由的權限一致性納入回歸測試。
3. 本輪為一般第 6 輪，依草案第 4.4 節審查完整階段差異，未套用 `3C` 限縮範圍。全程未修改檔案、未執行 Git 寫入操作。

審查結論：需修正