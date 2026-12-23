# stage1-mvp-p4 第 1 輪審查紀錄

基準 SHA：374407caec19ab26be26feb25c7c745aeb429108
受審 SHA：2428d9f8e416beccc0c34aa860b0f32b7ab76e3f

**本輪判定需修正，共 4 項阻塞、3 項建議。** 四個指定 BDD 案例已有通過紀錄，但仍有權限、機密資料、送審資料正確性及修改範圍問題。

審查依據為 `git-branch-workflow-draft.md:131–165` 第 4.4 節。本輪為 R1，審查完整階段差異，未套用 3C 限縮規則。

## 一、問題清單

### [阻塞] B1 — 重送 MCP 寫入請求可略過最新的群組權限檢查

**判定依據：第一層，權限缺陷。**

交接紀錄 `handoff-p4.md:28` 表示所有寫入均先完成 BU／Group ACL 檢查，再進入冪等交易。實際執行順序與此敘述不符。

- `backend/internal/application/authsvc/service.go:195–217` 每次驗證 PAT 都會重新取得擁有者目前的群組。
- `backend/internal/application/agentbridge/service.go:624–640、795–814、944–945、1024–1026、1169–1170、1235–1237` 四個寫入工具均將節點群組檢查放在冪等交易的業務回呼內。
- `backend/internal/application/decision/service.go:166–184` 找到相同請求指紋的既有紀錄時，直接回傳先前的結果，略過業務回呼。
- `backend/internal/application/agentbridge/service.go:720–745` `spec.propose` 的既有結果包含關聯節點標題及狀態，會直接解碼並回傳。

因此，使用者保留 BU 與角色資格、但已失去節點可見群組時，以相同 PAT、冪等鍵及請求內容重送，仍可取得先前的受限資料。

**修正要求：** 在回傳既有結果前重新檢查目前的節點群組權限，保留原本成功請求的冪等語意。補上移除群組後重送四種寫入請求的回歸測試，確認拒絕存取且沒有新增事件。

### [阻塞] B2 — 個人 Agent 設定仍可儲存及回傳明文 PAT

**判定依據：第一層，安全缺陷。**

- `backend/internal/domain/agent/profile.go:60–69` 工作目錄範本只檢查控制字元及長度，未檢查明文 PAT。
- `backend/internal/domain/agent/profile.go:91–105、176–180` `custom_config` 的檢查只涵蓋特定前綴與空白分隔形式，未涵蓋等號等其他分隔形式。
- `backend/internal/application/agentbridge/service.go:348–363` 驗證通過後直接儲存並回傳設定。
- `backend/internal/adapters/postgres/agent_store.go:84–115` 工作目錄範本與自訂設定均直接寫入資料庫。
- `backend/internal/adapters/httpapi/agent_handler.go:111–122、192–202` 設定內容會出現在 API 回應。

例如自訂設定值 `token=pat_TEST_ONLY` 不符合現有三種攔截條件。這與 `handoff-p4.md:15、78` 宣稱不儲存或回顯明文 Token 的安全邊界不符。

**修正要求：** 統一檢查所有可儲存的自由文字設定欄位，涵蓋不同分隔形式，並以 API 與 PostgreSQL 回歸測試證明拒絕後資料未寫入、回應未洩漏原始值。

### [阻塞] B3 — Gate3 送審紀錄的目標識別資訊可被呼叫端覆寫

**判定依據：第一層，送審資料正確性缺陷。**

- `backend/internal/adapters/mcp/server.go:168–180` 直接接收呼叫端提供的 `Bindings`。
- `backend/internal/application/agentbridge/service.go:1180–1212` 已反查並驗證實際 TaskRun 及版本。
- `backend/internal/application/agentbridge/service.go:1264–1275` 先複製呼叫端的 bindings，只有欄位不存在時才補入 `requested_target_type` 和 `taskrun_id`。
- `backend/internal/application/agentbridge/service.go:1291–1303` 將上述 bindings 交給 Gate 服務。
- `backend/internal/domain/gate/aggregate.go:383–419` 僅檢查欄位格式、型別及必要欄位，沒有核對這兩個欄位是否符合實際送審目標。

因此，通過驗證的 TaskRun 與送審紀錄內的 TaskRun 識別碼可能不同，影響後續人工審核及稽核追溯。此問題不代表 Agent 可以直接核准 Gate。

**修正要求：** 將上述欄位保留給伺服器產生，拒絕衝突值，或強制使用已驗證的目標資訊。補上識別碼不一致及目標類型不一致的整合測試。

### [阻塞] B4 — 新增 `backend/cmd/server/main_test.go` 超出規劃書允許範圍

**判定依據：第一層，越界修改。**

- `docs/plan/stage1-mvp-plan.md:91、96` 明列 P4 允許修改的檔案與模組，其中 `backend/cmd/server/` 僅列出 `main.go`。
- `git diff --name-status 374407ca 2428d9f8` exit 0，實際包含 `A backend/cmd/server/main_test.go`。
- `handoff-p4.md:50` 也明列此新增檔案。

`backend/cmd/server/main_test.go:17–80、82–83` 包含正式環境設定防護及實際資料庫整合測試，具有驗證價值。本輪查閱的規劃書與交接紀錄未提供擴充允許範圍的核准依據。

**修正要求：** 由整合者確認並補齊測試檔的範圍授權，或將測試調整至已允許的範圍。應保留既有驗證意圖，避免因處理範圍問題而失去測試覆蓋。

---

### [建議] S1 — 未知的 `APP_ENV` 值會套用開發環境設定

`backend/cmd/server/main.go:71–75、94–110、121–127` 僅將 `production` 視為正式環境，其他值均可使用開發用預設密鑰，且未設定 `DEV_MOCK_LOGIN` 時會啟用模擬登入。

`backend/internal/adapters/httpapi/auth_handler.go:257–272` 與 `backend/internal/application/authsvc/service.go:114–123` 顯示模擬登入可以透過已登錄的電子郵件取得工作階段。

建議明確限制允許的環境名稱，未知值直接拒絕啟動。現有證據尚未顯示正式部署使用錯誤的環境名稱，因此本輪列為建議。

### [建議] S2 — Cursor 指令範本未處理路徑中的特殊字元

`backend/internal/adapters/agentbridge/renderer.go:50–54、181` 將工作目錄直接插入 `cursor %s` 指令。`backend/internal/domain/agent/profile.go:60–69` 允許包含空白及 shell 特殊字元的路徑。

含空白的合法工作目錄可能被拆成多個參數。建議依目標 shell 正確處理引號及特殊字元，或分開提供執行檔和參數。目前未查到伺服器會自動執行此字串。

### [建議] S3 — Gate 拒絕案例應核對實際拒絕原因

`backend/internal/adapters/httpapi/p4_agent_mcp_test.go:1077–1102、1131–1153` 已檢查 MCP 錯誤、排除 `not implemented`，並核對事件數量，但未確認錯誤確實源自預期的 Gate 或節點狀態。

`backend/internal/application/agentbridge/service.go:816–840、1027–1044` 顯示版本衝突、節點狀態、Gate2 及 TCA 都可能分別造成拒絕。

建議新增回歸測試核對具體錯誤代碼，避免其他前置條件提早拒絕而掩蓋應測規則。現有測試確實建立並確認 Stale 狀態，因此沒有足夠依據將其判為假測試。

## 二、驗證結果

### 本輪實際執行

| 檢查項目 | 實測結果 |
|---|---|
| `git rev-parse HEAD` 及本機遠端追蹤分支 | HEAD、P4 追蹤分支均符合指定受審版本，整合追蹤分支符合指定基準 |
| `git diff --stat 374407ca 2428d9f8` | 17 個檔案，新增 6,085 行 |
| `git diff --name-status 374407ca 2428d9f8` | exit 0，16 個新增檔案、1 個修改檔案，發現 B4 |
| `git diff --check 374407ca 2428d9f8` | exit 0，無輸出 |
| `git diff --quiet 2428d9f8 -- backend docs` | exit 0，受檢工作目錄內容與受審版本一致 |
| `gofmt -l backend` | exit 0，無未格式化檔案 |
| `git diff --quiet ab45453c 2428d9f8 -- backend/internal/adapters/httpapi/p4_agent_mcp_test.go` | exit 0，紅燈測試檔未變更 |
| `git log --format='%h %(trailers:key=Phase,key=Refs)' 374407ca..2428d9f8` | 兩筆 commit 均有 `Refs: stage1-mvp-plan-v1`、`Phase: stage1-mvp-p4` |
| `python3 -B ../../workflow/bdd-acceptance/tools/ac_trace.py --verify-chain ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md` | exit 0，v1 核准紀錄逐版核對通過 |

### 完成條件與既有驗收證據

| 完成條件 | 審查結果與證據 |
|---|---|
| 留存紅燈證據 | `red-p4.md:9–15、26–31` 記錄四個指定案例均失敗，紅燈測試檔差異檢查 exit 0 |
| S1MVP_S05_1 | 既有報告通過，測試位於 `backend/internal/adapters/httpapi/p4_agent_mcp_test.go:508` |
| S1MVP_S05_2 | 既有報告通過，測試位於同檔 `:706` |
| S1MVP_S06_1 | 既有報告通過，測試位於同檔 `:758` |
| S1MVP_S06_2 | 既有報告通過，測試位於同檔 `:880` |
| 測試清單 | `docs/acceptance/stage1-mvp.tests.md:18–21` 對應四個指定案例 |
| 階段修改範圍 | 未符合規劃書明列範圍，詳 B4 |

`acceptance-run-p4.md:7–18` 記錄指定案例 4/4 通過，測試指令 exit 0，HEAD 與本次受審版本相符。

另已核對 `ac_trace.py:2307`，部分驗收成功時會回傳 exit 3。因此 `handoff-p4.md:62` 記載的 exit 3 **不構成本輪驗證失敗**，也不能用來宣告完整 19 案例驗收通過。

## 三、未驗證項目與原因

本輪遵守嚴格唯讀限制，以下指令未重新執行。

| 未執行項目 | 原因 |
|---|---|
| `bash scripts/verify-phase.sh` | 包含 Go 分析、編譯及資料庫整合測試，可能寫入快取、暫存檔及測試資料 |
| `go vet ./...` | 可能建立或更新 Go 建置快取 |
| `go test -race -count=1 ./...` | 需要產生測試執行檔，且整合測試會操作 PostgreSQL |
| `go build -o /tmp/sdlc-server ./cmd/server` | 會寫入執行檔，且輸出位置不符合本次工作目錄限制 |
| `ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2` | 會建立驗收執行目錄、測試報告並執行資料庫測試 |
| `git fetch origin` | 會寫入 Git 追蹤參照及相關資料，本輪僅核對現有本機參照 |

`handoff-p4.md:60–62` 記載建置、階段驗證及部分驗收結果。這些屬於階段執行者提供的既有證據，本輪未獨立重跑。

B1–B3 為逐層追查實際程式碼所得的靜態審查發現，未執行動態重現。S07_1、S07_2 屬 P5 範圍，依 `docs/plan/stage1-mvp-plan.md:97` 不列入本輪完成條件。

## 四、試跑觀察

1. **規劃書與實際 base tag 有落差。** `docs/plan/stage1-mvp-plan.md:96` 指定 P4 使用 `stage1-mvp-base-v4`，`handoff-p4.md:6` 則記錄 v5。實測 `git rev-parse stage1-mvp-base-v4 stage1-mvp-base-v5` 分別取得 `8e04b74…` 與 `374407c…`，而 `git log -4 --oneline 374407ca` 顯示後者為 P3 整合驗證提交。本輪依使用者指定的基準進行，未將此命名落差另列為阻塞。
2. **macOS 唯讀環境的 Git 啟動問題。** 系統 Git 呼叫時出現 `couldn't create cache file '/tmp/xcrun_db-…'`。改用 `/Library/Developer/CommandLineTools/usr/bin/git` 執行唯讀檢查後取得正常結果，未要求提升權限或執行 Git 寫入。
3. **交接紀錄應修正安全描述。** `handoff-p4.md:15、28、34、78` 對明文 PAT、防止群組越權及 Gate3 綁定資訊的描述，仍須依 B1–B3 的修正結果更新。

本輪未修改任何檔案，未執行 Git 寫入。依草案第 4.4 節，修正後須以最新提交重新送審。

審查結論：需修正