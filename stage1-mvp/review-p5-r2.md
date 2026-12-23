# stage1-mvp-p5 第 2 輪審查紀錄

基準 SHA：45946951de832467899917faa0e05f07e04c559f
受審 SHA：a069d72d37ee48f396991e3c16d3c194df3898b5

**本輪需修正，共 2 項阻塞、2 項建議。** 上一輪 5 項阻塞均已有修正證據，全量 19 案驗收紀錄成立。本輪另發現兩個會使前端操作停滯的問題。

依工作流草案第 4.4 節進行完整差異審查，適用雙層阻塞判定。

## 一、問題清單

### [阻塞] B6 — 過期登入憑證使頁面永久停留在驗證畫面

**判定依據為第二層，符合重大三條件。**

- `frontend/src/App.tsx:89-115` 初始化時使用既有憑證呼叫 `/api/v1/me`。
- `frontend/src/api/client.ts:89-92` 收到 HTTP 401 時清除憑證並執行登出處理。
- `frontend/src/App.tsx:62-80` 登出時遞增 `sessionEpochRef` 並取消初始化請求，未將 `bootstrapping` 設為 `false`。
- `frontend/src/App.tsx:116-125` 初始化的錯誤處理及 `finally` 均因請求已取消或登入版本不同而跳過狀態更新。
- `frontend/src/App.tsx:315-324` 優先顯示驗證畫面，無法進入登入頁。
- `backend/cmd/server/main.go:237` 登入憑證有效期限為 24 小時，具有實際觸發條件。

以 Node.js 在記憶體內轉譯受審版本的 App 與 API client，模擬既有憑證及 `/api/v1/me` 回傳 401，實測輸出如下。

```text
/api/v1/me 401
{ token: null, bootstrapping: true, screen: '驗證連線狀態中...' }
```

測試程式 exit 0，成功重現異常狀態。此為元件狀態模擬，尚未以真實瀏覽器重現。

**重大三條件判定**

1. 登入狀態恢復屬核心身分驗證路徑。
2. 憑證過期後重新載入頁面，使用者無法直接重新登入。
3. 畫面持續顯示驗證中，未回報失敗。既有 Playwright 案例從登入頁開始，未涵蓋過期憑證恢復情境（`frontend/e2e/stage1-mvp.spec.ts:332-341`、`frontend/e2e/race-isolation.spec.ts:338-346,409-417`）。

**修正要求**：登出或初始化遭拒時，確保結束初始化狀態並回到可操作的登入頁。新增過期憑證及 401 回應的瀏覽器回歸測試，驗證無須再次重新整理即可登入。

### [阻塞] B7 — 產生交接包期間切換 BU，Agent 操作持續被停用

**判定依據為第二層，符合重大三條件。**

- `frontend/src/App.tsx:449-455` 的 `AgentBridgeView` 元件識別值未包含 BU，切換 BU 時會保留元件狀態。
- `frontend/src/components/AgentBridgeView.tsx:105-110` 切換 BU 時取消交接包請求並遞增請求版本，未解除 `busy`。
- `frontend/src/components/AgentBridgeView.tsx:218-239` 產生交接包時設定 `busy=true`，只有請求未取消且版本相符時才解除。
- `frontend/src/components/AgentBridgeView.tsx:344,417,447,486` 儲存偏好、建立與撤銷 PAT、產生交接包共用該狀態。
- `frontend/src/App.tsx:346-353` BU 選單在請求期間仍可操作。

以記憶體內元件狀態模擬延遲交接包請求，從 Alpha 切換至 Beta，實測輸出如下。

```text
before false
after [
  [ 'save-agent-profile-btn', true ],
  [ 'issue-pat-btn', true ],
  [ 'generate-handoff-btn', true ]
]
```

測試程式 exit 0，成功重現切換後按鈕持續停用。

**重大三條件判定**

1. 影響個人 Agent 交接及 PAT 權限管理。
2. 在交接包請求期間切換 BU，後續無法繼續操作，包含撤銷 PAT。
3. 取消請求時直接返回，未顯示錯誤。現有跨 BU 回歸測試只延遲決策節點查詢，未涵蓋交接包請求（`frontend/e2e/race-isolation.spec.ts:395-433`）。

**修正要求**：取消交接包請求時正確解除該操作的忙碌狀態，同時避免誤解除其他進行中的操作。新增跨 BU 延遲交接包測試，驗證舊資料不會顯示、新 BU 可重新產生交接包及管理 PAT。

### [建議] S3 — Compose 設定檢查失敗時可能輸出敏感環境變數

- `backend/internal/e2e/p5_docker_compose_regression_test.go:55-72,135-146` 部分設定檢查直接繼承宿主機環境，失敗時完整輸出 `cfgOut`。
- `docker-compose.yml:29,32-38,42` 設定包含資料庫連線字串、簽章金鑰、OIDC 與 LLM 憑證。

建議設定檢查也使用隔離環境，並限制錯誤訊息只輸出必要欄位。

本輪未觀察到實際敏感資料外洩，且觸發條件限於特定測試失敗路徑，因此列為建議。

### [建議] S4 — 切換決策節點後仍保留前一份交接包

- `frontend/src/components/AgentBridgeView.tsx:105-116` 僅在 BU 改變時清除交接包。
- `frontend/src/components/AgentBridgeView.tsx:467-474,493-507` 切換節點只更新 `selectedNodeId`，原交接包內容仍會顯示。
- `frontend/src/components/AgentBridgeView.tsx:142-149` 更換 Agent 偏好設定後也保留舊交接包。

建議節點或已儲存的 Agent 設定改變時，清除舊交接包或明確標示其來源，避免複製錯誤設定。

目前沒有證據顯示此行為直接造成越權或持久化資料損毀，列為建議。

## 二、上一輪問題複核

逐項重新讀取修正內容及驗收證據，未直接沿用上一輪判定。

| 項目 | 複核結果 | 證據 |
|---|---|---|
| B1 全量驗收 | 已修正 | `../ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p5.md:5-15,103-108`，19/19 通過，HEAD 相符 |
| B2 預設簽章金鑰 | 已修正 | `docker-compose.yml:32-33`、`backend/internal/e2e/p5_docker_compose_regression_test.go:50-129` |
| B3 預設對外開放 | 已修正 | `docker-compose.yml:63`、`backend/internal/e2e/p5_docker_compose_regression_test.go:131-158` |
| B4 外部資料庫污染 | 已修正 | `backend/internal/e2e/p5_docker_compose_test.go:47-105,134-148`，隔離環境變數並指定 `/dev/null` 作為環境檔 |
| B5 跨帳號及跨 BU 資料覆寫 | 原問題已修正 | `frontend/src/App.tsx:187-269,278-308`、`frontend/e2e/race-isolation.spec.ts:303-437` |
| S1 清理失敗未使測試失敗 | 已修正 | `backend/internal/e2e/p5_docker_compose_test.go:137-144`，改用 `t.Errorf` |
| S2 舊版建置產物 | 預設流程已修正 | `frontend/playwright.config.ts:5`、`frontend/e2e/global-setup.ts:8-17`，預設執行建置，仍保留明確跳過選項 |

B6、B7 為本輪另外辨識的狀態處理問題，不推翻上述原問題的修正結果。

## 三、驗證結果

### 3.1 本輪實際執行

| 檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，與指定受審版本相符 |
| `git rev-parse stage1-mvp-base-v6^{} origin/feat/stage1-mvp origin/feat/stage1-mvp-p5-web-docker` | exit 0，基準標籤、整合分支及階段分支本機追蹤參照相符 |
| `git diff --stat 45946951 HEAD` | exit 0，30 個檔案、7,175 行新增 |
| `git diff --check 45946951 HEAD` | exit 0 |
| `git diff --quiet HEAD` | exit 0，追蹤檔無工作目錄差異 |
| `git diff --quiet 45946951 HEAD -- docs/acceptance/stage1-mvp.md` | exit 0，核准規格未變更 |
| `git diff --quiet 7e25ed51 HEAD -- frontend/e2e/stage1-mvp.spec.ts docs/acceptance/stage1-mvp.tests.md` | exit 0 |
| `git log --format='%h %s %(trailers:only)' 45946951..HEAD` | exit 0，4 筆 commit 的 Refs、Phase 均符合 |
| `ac_trace.py --verify-chain` | exit 0，核准紀錄 v1 通過 |
| 核准紀錄 `git ls-files --error-unmatch`、`git diff --quiet HEAD`、`git log` | exit 0，已追蹤且與紀錄分支 HEAD 相符 |
| `cd frontend && node node_modules/typescript/bin/tsc --noEmit` | exit 0 |
| `gofmt -l backend/internal/e2e/p5*.go` | exit 0，無輸出 |
| Python 唯讀解析 JUnit XML 與資料來源紀錄 | exit 0，結果如下 |
| Node.js 記憶體內元件狀態模擬 | exit 0，重現 B6、B7 |

### 3.2 階段範圍及完成條件

`docs/plan/stage1-mvp-plan.md:97` 明定 P5 修改範圍、P4 前置條件、紅燈證據與全量 19 案驗收要求。

- 30 個變更檔案均落在允許範圍，測試清單僅新增兩列。證據為 `git diff --stat 45946951 HEAD` exit 0。
- 四筆 commit 均具有 `Refs: stage1-mvp-plan-v1` 及 `Phase: stage1-mvp-p5`。證據為上述 `git log` exit 0。
- 紅燈紀錄包含兩項 S07 案例的目標失敗，分別為 UI 元素未出現及 Compose 健康檢查未完成。證據為 `../ai-sdlc-team-platform-records/stage1-mvp/red-p5.md:28-29`。
- 紅燈後的 Docker 測試差異集中在環境隔離、Compose 呼叫與清理失敗處理。`git diff -U0 7e25ed51 HEAD -- backend/internal/e2e/p5_docker_compose_test.go` 未見移除原有核心驗收斷言。

### 3.3 驗收報告與交接紀錄

已讀取交接紀錄及對應原始測試結果。

| 原始檔案 | 測試數 | 失敗 | 錯誤 | 跳過 |
|---|---:|---:|---:|---:|
| `.scratch/ac-runs/97600e91/go-junit.xml` | 125 | 0 | 0 | 0 |
| `.scratch/ac-runs/97600e91/playwright-junit.xml` | 3 | 0 | 0 | 0 |

兩份 XML 實際包含 S07 兩個驗收案例、B2–B4 三項 Go 回歸測試與 B5 兩項 Playwright 回歸測試。

- `../ai-sdlc-team-platform-records/stage1-mvp/handoff-p5.md:68-88` 所列驗收數量與原始 XML 相符。
- `../ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p5.md:5-15` 記載完整驗收 19/19 通過、0 核准例外、測試指令 exit 0，綁定本輪受審版本。
- `.scratch/ac-runs/97600e91/data-sources.jsonl` 的兩項 S07 資料來源宣告與 `docs/acceptance/stage1-mvp.md:127-128` 一致。
- `frontend/e2e/stage1-mvp.spec.ts:196-269,352-430` 實際啟動 Go API、建立 PostgreSQL 測試 schema、建立跨 BU 資料，並檢查 ACL、PAT、Agent 設定及稽核鏈。
- `backend/internal/e2e/p5_docker_compose_test.go:137-152,185-300` 實際執行 Compose 建置、啟動、健康檢查、SPA、登入、身分及 MCP 路由驗證。

**交接紀錄所述的完整驗收結果有原始產物支持。** 該驗收尚未涵蓋本輪 B6、B7 的操作情境。

## 四、未驗證項目與原因

本輪嚴格遵守唯讀限制，以下指令未重新執行。

| 未執行項目 | 原因 |
|---|---|
| `npm run build` | 會寫入 `dist/` 等建置產物 |
| `npx playwright test` | 會建置前端、建立測試資料庫 schema、執行檔及測試結果 |
| `go vet ./...` | 可能寫入 Go 建置快取 |
| `go test -race -count=1 ./...` | 會建立測試產物、操作資料庫及 Docker |
| `bash scripts/verify-phase.sh` | 包含上述會寫入的 Go 驗證流程 |
| `docker compose up -d --build`、`docker compose down -v` | 會建立或刪除映像、容器及 volume |
| `ac_trace.py --run` | 會產生驗收目錄、報告並執行整合測試 |
| `git fetch origin` | 屬 Git 寫入操作，僅核對本機既有遠端追蹤參照 |

B6、B7 已用記憶體內模擬及原始碼控制流程交叉查證，尚未以真實 React DOM 與 Chromium 完成整合重現。

真實 Google OIDC 與外部 LLM 服務亦未驗證，與交接紀錄 `handoff-p5.md:95-97` 所列限制一致。

## 五、試跑觀察

1. 系統 `/usr/bin/git` 在唯讀環境嘗試建立 `xcrun` 快取時出現 `Operation not permitted`。改用 `/Library/Developer/CommandLineTools/usr/bin/git` 後，後續唯讀核對正常完成。
2. 既有全量驗收報告與 JUnit 原始結果可供獨立唯讀審查者交叉核對，仍須另外確認未涵蓋的非同步操作情境。
3. 本輪未修改任何檔案，未執行 Git 寫入操作。建議整合者待 B6、B7 修正並補齊回歸測試後，以最新階段分支 SHA 重新送審。

審查結論：需修正