# stage1-mvp-p5 第 4 輪審查紀錄

基準 SHA：45946951de832467899917faa0e05f07e04c559f
受審 SHA：8f97e09458c52ae8de8e329315190fdb87825b73

本輪依草案第 4.4 節執行完整審查。前一輪 B8 已修正，19/19 案例驗收報告與既有 JUnit 結果相符。本輪另發現一項可重現的個人權杖清單競態問題，判定需修正。

## 一、問題清單

### [阻塞] B9－延遲回傳的舊清單會覆蓋新核發的 PAT，導致撤銷入口消失

**判定為第二層阻塞，符合重大三條件。**

`frontend/src/components/AgentBridgeView.tsx` 的權杖清單載入與權杖核發使用兩套獨立的請求版本控制。

- `:77-82` 分別建立 `tokensLoadEpochRef` 與 `tokenEpochRef`。
- `:116-135` 初始清單請求僅檢查 `tokensLoadEpochRef`，通過後直接執行 `setTokens()`。
- `:216-245` 核發權杖後重新取得清單，但未取消或作廢先前的清單請求。
- `:506-510` 核發按鈕只受 `tokenBusy` 控制，初始清單尚未載入完成時仍可核發。
- `:533-559` 清單為空時顯示「尚未核發任何個人權杖」，撤銷按鈕也隨之消失。

**實測重現**

使用 Node.js 在記憶體中編譯受審版本的 `AgentBridgeView.tsx`，執行原始事件處理函式，以受控的 React hooks 與 API 回應模擬下列順序。

1. 開啟 Agent 頁面，延遲初始 PAT 清單的空陣列回應。
2. 核發新 PAT，讓核發後的清單請求先回傳新權杖。
3. 確認撤銷按鈕已出現。
4. 放行初始清單的舊回應。

實測命令 `cd frontend && node -e '…'` exit 0，輸出如下。

```text
disabled during initial GET false
revoke after issue true
revoke after delayed GET false 尚未核發任何個人權杖。 banner true
```

這項實測確認元件的狀態覆寫問題，尚未以真實瀏覽器及 PostgreSQL 重現。

**重大三條件核對**

| 條件 | 查證結果 |
|---|---|
| 常走的路或涉及權限 | PAT 核發與撤銷涉及 Agent 存取權限，且屬 `docs/acceptance/stage1-mvp.md:127` 核心流程。 |
| 照做會壞或做錯 | 實測新權杖的撤銷入口消失。後端已建立權杖紀錄，見 `backend/internal/application/authsvc/service.go:277-290`。 |
| 無報錯且既有自動化未涵蓋 | 舊回應成功寫入空清單，畫面顯示尚未核發。`frontend/e2e/stage1-mvp.spec.ts:392-416` 驗證正常核發與撤銷，`frontend/e2e/race-isolation.spec.ts:670-717` 驗證清單載入失敗與重試，兩者均未控制此回應順序。 |

**修正要求**

讓核發、撤銷及清單載入共用一致的清單更新順序控制，避免較早發出的請求覆蓋較新的權杖狀態。

補上 Playwright 回歸測試，延遲初始清單回應，在新權杖已顯示後放行舊回應，驗證新權杖仍存在、仍可撤銷，並透過真實 API 確認撤銷結果。

### [建議] S7－部分 Gate 選項必然遭後端拒絕

- `frontend/src/components/GateInboxView.tsx:6-15,179-193` 提供 `role_grant` 和 `data_erasure` 選項。
- `frontend/src/components/GateInboxView.tsx:104-112` 所有 Gate 均固定送出 `target_aggregate_type: 'decision_node'`。
- `backend/internal/application/gate/service.go:238-240,666-675` 明確要求 `role_grant` 使用 `role_grant`，`data_erasure` 使用 `erasure_request`。

建議在決策節點開立表單中排除不相容的 Gate 類型，或依類型提供對應目標。

後端已有明確拒絕機制，未發現權限繞過，亦不符合第二層第三項條件。

### [建議] S8－切換 Gate 類型後仍保留先前輸入的綁定內容，與交接紀錄不符

- `../ai-sdlc-team-platform-records/stage1-mvp/handoff-p5.md:19-20` 記載切換關卡時保持空字串。
- `frontend/src/components/GateInboxView.tsx:49,184-186,225-227` 初始值確實為空，但切換類型時只呼叫 `setGateId()`。
- `frontend/src/components/GateInboxView.tsx:116` 僅在成功開立後清空綁定內容。

建議切換類型時同步清空綁定內容，並補上操作測試。若保留輸入為刻意設計，應修正交接紀錄。

目前尚未取得錯誤綁定成功通過後端驗證的實測證據，因此列為建議。

## 二、前一輪修正查證

| 項目 | 結果 | 證據 |
|---|---|---|
| B8 偏好載入失敗造成設定覆寫 | 已修正 | `frontend/src/components/AgentBridgeView.tsx:91-135,173-197,431-435` 已分離載入，儲存前檢查偏好狀態並保留 `custom_config`。`frontend/e2e/race-isolation.spec.ts:581-717` 涵蓋兩種 500 情境及既有設定保留。 |
| S5 空 MCP 工具清單 | 已修正 | `frontend/src/components/AgentBridgeView.tsx:173-175,431-435` 同時限制事件處理函式與按鈕。`frontend/e2e/race-isolation.spec.ts:728-732` 驗證警示狀態。 |
| S6 Gate 示意值與簽核內容 | 主要問題已修正 | `frontend/src/components/GateInboxView.tsx:17-28,69-94,225-227,280-293` 已改用 placeholder、拒絕空白與空物件、呈現實際綁定內容。切換類型的紀錄差異另列 S8。 |

## 三、完成條件與交接紀錄核對

規劃依據為 `docs/plan/stage1-mvp-plan.md:97`，驗收依據為 `docs/acceptance/stage1-mvp.md:116-128`。

| 檢查項目 | 核對結果 |
|---|---|
| 基準與階段版本 | `git rev-parse stage1-mvp-base-v6^{} origin/feat/stage1-mvp origin/feat/stage1-mvp-p5-web-docker` exit 0，本機 tag 與遠端追蹤參照符合指定版本。 |
| 修改範圍 | `git diff --stat 45946951 8f97e094` exit 0，共 30 個檔案、7,649 行新增，檔案路徑均在 P5 授權範圍。 |
| Commit trailer | `git log --format='%h %s %(trailers:key=Refs,key=Phase)' 45946951..8f97e094` exit 0，六筆 commit 均具有正確的 `Refs` 與 `Phase`。 |
| 紅燈證據 | `../ai-sdlc-team-platform-records/stage1-mvp/red-p5.md:28-29,38` 記錄兩項入口案例失敗及事後回放版本。 |
| Web 真實入口 | `frontend/e2e/stage1-mvp.spec.ts:321-430` 涵蓋登入、建立節點、跨 BU 資料隔離、Agent 切換、PAT 核發與撤銷、稽核鏈及瀏覽器錯誤檢查。 |
| Docker 真實入口 | `backend/internal/e2e/p5_docker_compose_test.go:128-153,194-242,286-300` 包含獨立專案名稱、啟動、清理、SPA、資料庫與 seed、未授權 MCP 驗證。 |
| 完整驗收報告 | `../ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p5.md:5-14,103-108` 記載指定受審版本、19/19 通過及兩項 P5 案例結果。 |

規劃書列出的驗收證據齊備。B9 顯示現有驗收案例仍有未涵蓋的權杖管理情境。

## 四、驗證結果

### 本輪實際執行

| 命令或檢查 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，符合受審版本 |
| `git diff --check 45946951 8f97e094` | exit 0 |
| `git diff --quiet 8f97e094 --` | exit 0，追蹤中的工作目錄內容與受審版本一致 |
| `git diff --quiet 7e25ed51 8f97e094 -- frontend/e2e/stage1-mvp.spec.ts docs/acceptance/stage1-mvp.tests.md` | exit 0，兩個檔案與紅燈版本一致 |
| `cd frontend && node node_modules/typescript/bin/tsc --noEmit` | exit 0 |
| `gofmt -l backend` | exit 0，無輸出 |
| Node.js 讀取既有 JUnit XML 並統計測試節點 | exit 0，結果如下 |
| Node.js 記憶體內控制 PAT 清單回應順序 | exit 0，重現 B9 |

### 既有 JUnit 產物核對

讀取 `.scratch/ac-runs/828367b6/` 下的兩份 XML，實際統計如下。

| 檔案 | Suites | Tests | Failures | Errors | Skipped |
|---|---:|---:|---:|---:|---:|
| `go-junit.xml` | 17 | 125 | 0 | 0 | 0 |
| `playwright-junit.xml` | 2 | 6 | 0 | 0 | 0 |

統計結果與 `../ai-sdlc-team-platform-records/stage1-mvp/handoff-p5.md:111-113` 一致。這是既有產物核對，未重新執行整套測試。

## 五、未驗證項目與原因

依嚴格唯讀要求，以下會建立檔案、更新快取、寫入資料庫或改變容器狀態的指令均未執行。

- `npm run build`，會產生前端建置檔案。
- `npx playwright test`，會建立測試產物及測試資料庫 schema，且 `frontend/e2e/global-setup.ts:8-17` 預設會先執行建置。
- `bash scripts/verify-phase.sh`、`go vet ./...`、`go test -race -count=1 ./...`，涉及 Go 建置快取、測試資料庫及 Docker 整合測試。
- `docker compose up -d --build` 與 `docker compose down -v`，會改變容器、映像及 volume 狀態。
- `ac_trace.py --run`，會執行完整測試並寫入驗收產物。
- `git fetch origin`，會更新 Git 參照。本輪僅核對既有遠端追蹤參照，未獨立確認即時遠端狀態。

真實 Google OIDC 登入及外部 LLM 容器連線仍未驗證，與交接紀錄 `handoff-p5.md:121-124` 揭露範圍一致。

## 六、試跑觀察

1. macOS 執行 Git 唯讀命令時出現 `xcrun_db` 快取建立遭拒訊息，相關 Git 查詢及差異核對仍回傳 exit 0。未調升權限或變更檔案。
2. 本輪依一般第 4 輪處理，未套用單次確認輪 `3C` 的範圍限制，依據為 `git-branch-workflow-draft.md:146-155`。
3. 建議下一輪優先驗證 B9 的延遲回應情境，並重新執行完整 19 案例驗收。既有 19/19 通過紀錄無法排除此項已重現的競態問題。

審查結論：需修正