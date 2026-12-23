# stage1-mvp-p5 第 3 輪審查紀錄

基準 SHA：45946951de832467899917faa0e05f07e04c559f
受審 SHA：a408a9a3c88b06780c45d361314abf90e4e039c9

本輪為一般第 3 輪審查，依草案第 4.4 節檢查完整變更。前兩輪阻塞項目已有修正證據，完整驗收報告亦符合 19/19 案例要求。本輪另發現一項可能覆寫既有使用者設定的資料正確性缺陷。

## 一、問題清單

### [阻塞] B8－Agent 偏好初始化失敗後仍允許儲存，可能覆寫既有設定

**判定為第一層硬阻塞，涉及既有資料損毀。**

- `frontend/src/components/AgentBridgeView.tsx:37-42` 初始化時使用 `claude_code`、預設工作目錄、Markdown 與全部 MCP 工具。
- `frontend/src/components/AgentBridgeView.tsx:79-96` 透過 `Promise.all` 同時讀取偏好及 PAT 清單。任一請求失敗，兩者的結果都不會套用，但 `finally` 仍將 `profileLoaded` 設為 `true`。
- `frontend/src/components/AgentBridgeView.tsx:134-155,359-366` 儲存按鈕僅檢查 `profileBusy`，允許送出上述預設值，且 `profile` 為空時會送出 `custom_config: {}`。
- `backend/internal/application/agentbridge/service.go:356-371`、`backend/internal/adapters/postgres/agent_store.go:99-108` 後端會將傳入的完整偏好寫回資料庫，包含覆寫 `custom_config`。

**可重現路徑**：使用者已有自訂設定，開啟 Agent 頁時 PAT 清單請求暫時回傳 500，偏好請求即使成功也不會套用。此時儲存偏好，原有設定與自訂欄位便可能遭預設值覆寫。

這項判定來自前後端程式路徑查證，尚未實際注入 HTTP 500 重現。

**修正要求**：偏好讀取成功前禁止儲存，分開處理偏好與 PAT 清單的載入結果，提供失敗重試。新增回歸測試，驗證單一請求失敗時既有偏好與 `custom_config` 均不會被意外覆寫。

### [建議] S5－取消全部 MCP 工具後儲存，後端會重新啟用全部工具

- `frontend/src/components/AgentBridgeView.tsx:130-132,146-164,342-365` 允許取消所有勾選並送出空陣列。
- `backend/internal/domain/agent/profile.go:43-46,82-85` 明確將空清單正規化為全部六項工具。
- `backend/internal/adapters/agentbridge/renderer.go:56-61` 產生交接包時亦使用相同預設。

建議禁止以空清單儲存，或明確告知使用者空清單代表恢復全部工具。現有證據不足以認定此設定能繞過 PAT scope 或後端授權，因此不列為權限阻塞。

### [建議] S6－高風險關卡預填示意值，簽核畫面未呈現實際綁定內容

- `frontend/src/components/GateInboxView.tsx:17-45,87-98` 預填 `sha256:spec-manifest`、全零 commit 等示意值，並允許直接提交。
- `backend/internal/domain/gate/aggregate.go:383-419` 檢查欄位、型別與非空值，未排除上述示意內容。
- `frontend/src/components/GateInboxView.tsx:248-309` 簽核卡片未呈現資源綁定內容，API 已提供該欄位，見 `backend/internal/adapters/httpapi/gate_handler.go:473,514`。

建議避免提交示意值，並在核准前呈現實際綁定內容。現行驗收規格著重簽核權限與職責分離，尚無足夠證據認定此項違反既定驗收條件。

## 二、前兩輪修正複核

| 項目 | 結果 | 查證依據 |
|---|---|---|
| B1 完整驗收 | 已修正 | `acceptance-run-p5.md:5-12,103-108`，19/19 通過，HEAD 相符 |
| B2 固定預設金鑰 | 已修正 | `docker-compose.yml:32-33`、`backend/internal/e2e/p5_docker_compose_regression_test.go:79-156` |
| B3 預設對外監聽 | 已修正 | `docker-compose.yml:62-63`、`backend/internal/e2e/p5_docker_compose_regression_test.go:160-187` |
| B4 Docker 測試資料庫隔離 | 已修正 | `backend/internal/e2e/p5_docker_compose_test.go:71-107,132-148` |
| B5 跨帳號及跨 BU 競態 | 已修正 | `frontend/src/App.tsx:62-82,189-257`、`frontend/src/api/client.ts:67-92`、`frontend/e2e/race-isolation.spec.ts:315-435` |
| B6 過期憑證卡住初始化 | 已修正 | `frontend/src/App.tsx:62-72,84-89`、`frontend/e2e/race-isolation.spec.ts:452-483` |
| B7 切換 BU 後忙碌狀態未解除 | 已修正 | `frontend/src/components/AgentBridgeView.tsx:55-67,100-121`、`frontend/e2e/race-isolation.spec.ts:540-578` |

另已核對 S1–S4 的修正：

- S1 清理失敗會使測試失敗，見 `backend/internal/e2e/p5_docker_compose_test.go:136-144`。
- S2 瀏覽器測試前自動建置，見 `frontend/e2e/global-setup.ts:9-17`。
- S3 Compose 回歸測試使用隔離環境並縮減錯誤輸出，見 `backend/internal/e2e/p5_docker_compose_regression_test.go:31-50,84-107,164-185`。
- S4 切換節點及成功儲存偏好後清除舊交接包，見 `frontend/src/components/AgentBridgeView.tsx:119-128,156-164,491-495`。

## 三、驗證結果

### 本輪親自執行

| 檢查項目 | 實測結果 |
|---|---|
| `git rev-parse` 核對 base tag、整合分支、階段分支及 HEAD | 四者分別符合指定基準與受審版本 |
| `git diff --stat 45946951 HEAD` | 30 個檔案，7,371 行新增，符合 `docs/plan/stage1-mvp-plan.md:97` 授權範圍 |
| `git diff --check 45946951 HEAD` | exit 0 |
| `git diff --quiet HEAD --` | exit 0，追蹤檔案與受審版本一致 |
| `git log` 核對五筆 commit trailer | 全部符合 `Refs: stage1-mvp-plan-v1`、`Phase: stage1-mvp-p5` |
| `git diff --quiet 7e25ed5 HEAD -- frontend/e2e/stage1-mvp.spec.ts docs/acceptance/stage1-mvp.tests.md` | exit 0 |
| `git diff --quiet a069d72 HEAD -- backend/internal/e2e/p5_docker_compose_test.go docker-compose.yml` | exit 0 |
| `gofmt -l backend` | exit 0，無輸出 |
| `cd frontend && node node_modules/typescript/bin/tsc --noEmit` | exit 0 |

另比對紅燈版本至受審版本的 Docker 測試差異，修改集中在執行環境隔離與清理失敗處理，未發現移除既有驗收斷言。

### 既有驗收證據複核

交接紀錄及報告位於 `../ai-sdlc-team-platform-records/stage1-mvp/`。

- `red-p5.md:9-15,26-29` 記錄兩項 S07 案例在紅燈版本確實失敗，測試命令 exit 1。
- `acceptance-run-p5.md:5-23,103-108` 記錄完整 19/19 通過、測試命令 exit 0、受審版本相符。
- 本輪以 Python `xml.etree.ElementTree` 直接解析 `.scratch/ac-runs/bd74b70b/` 的原始 JUnit 檔案，結果如下。

| 原始報告 | Suites | Tests | Failures | Errors | Skipped |
|---|---:|---:|---:|---:|---:|
| `go-junit.xml` | 17 | 125 | 0 | 0 | 0 |
| `playwright-junit.xml` | 2 | 5 | 0 | 0 | 0 |

實際解析出的測試名稱包含 S07_1、S07_2、B2–B7 對應回歸案例，與 `handoff-p5.md:94-101` 相符。

**完成條件判定**：`docs/plan/stage1-mvp-plan.md:97` 所列紅燈證據、兩項 S07 與完整 19 案例均有符合要求的既有證據。B8 屬額外發現的資料正確性缺陷，依草案第 4.4 節第一層規則仍須修正。

## 四、未驗證項目與原因

嚴格唯讀限制下，以下命令未重新執行：

| 命令／項目 | 原因 |
|---|---|
| `npm run build` | 會寫入前端建置產物 |
| `npx playwright test` | 會建置前端、建立測試資料庫 schema、寫入測試產物 |
| `bash scripts/verify-phase.sh` | 包含 Go 測試、建置快取與整合測試 |
| `go vet ./...`、`go test -race -count=1 ./...` | 涉及 Go 建置快取及測試環境寫入 |
| `docker compose up -d --build`、`docker compose down -v` | 會建立或移除容器、網路及資料卷 |
| `ac_trace.py --run` | 會重新執行驗收並產生報告 |
| B8 故障注入與資料庫前後比對 | 需要可寫入的測試環境 |

真實 Google OIDC 跳轉及外部模型服務亦未驗證，與 `handoff-p5.md:110-112` 揭露的範圍一致。

## 五、試跑觀察

- macOS 的 `/usr/bin/git` 在唯讀沙箱中出現 `xcrun_db` 快取建立遭拒警告。後續改用 `/Library/Developer/CommandLineTools/usr/bin/git` 完成核對，各項 Git 檢查均正常取得結果。
- 本輪未修改檔案、未執行 Git 寫入操作。
- B8 屬第一層硬阻塞，依草案第 4.4 節第 3 項，目前不符合進入單次確認輪 `3C` 的條件。

審查結論：需修正