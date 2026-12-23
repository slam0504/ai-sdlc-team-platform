# stage1-mvp-p4 第 4 輪審查紀錄

基準 SHA：28d6e7c11f36b3b5a7e492d54a1d059e658bdd75
受審 SHA：28c38e0b9117241622490e73486a1683c7eb4226

**本輪判定需修正，共 1 項阻塞、2 項建議。** 第 3 輪提出的兩項問題已有修正，但本輪發現 MCP 提交證據時未核對 TCA 核准的測試摘要。

依 `git-branch-workflow-draft.md:131–165` 審查完整階段差異。本輪為一般第 4 輪，未套用 `3C` 的限縮規則。

## 一、問題清單

### [阻塞] B1 — MCP 可提交與 TCA 核准內容不一致的測試摘要

判定依據為第一層安全與資料正確性缺陷。

TCA（獨立測試契約核准）要求鎖定受保護的 `oracle_surface` 摘要，但目前實作只確認核准單有效，沒有確認提交的摘要與核准內容一致。

| 位置 | 實際行為 |
|---|---|
| `policy/gate-signoff-matrix.yaml:86–102` | 明定 TCA 鎖定受保護的 `oracle_surface` 摘要，並要求綁定 `gate2_approval`、`base_commit` 等欄位。 |
| `backend/internal/application/agentbridge/service.go:930–933` | 僅檢查 `oracle_surface_digest` 是否符合 SHA-256 字串格式。 |
| `backend/internal/application/agentbridge/service.go:1036–1057` | 取得有效 TCA 後，直接將呼叫者提供的摘要寫入證據，並附上核准單 ID。 |
| `backend/internal/application/agentbridge/service.go:1068–1080` | 將上述資料寫入 `TaskRunEvidenceSubmitted` 事件。 |
| `backend/internal/application/agentbridge/service.go:1675–1686` | `findValidActiveGate` 僅檢查 Gate 類型、狀態、目標類型、版本及有效期，未比對綁定內容。 |
| `backend/internal/application/agentbridge/service.go:1263–1315` | Gate3 送審同樣只確認有效 TCA，未核對呼叫者提供的 `oracle_surface`。 |

**可重現條件（靜態程式路徑查證，未執行動態測試）**

1. 沿用 `backend/internal/adapters/httpapi/p4_agent_mcp_regression_test.go:788–813` 的合法 Gate2、TCA 與 TaskRun，TCA 核准摘要為 `sha256:` 加上 64 個 `a`。
2. 將同檔第 828 行提交的摘要改為 `sha256:` 加上 64 個 `b`，其他參數維持合法。
3. 新摘要符合格式檢查，現有程式路徑缺少與 TCA 綁定值的比較，因此可通過該項檢查並進入事件寫入流程。

現有回歸測試在第 798、828、854 行都使用相同摘要，無法辨識上述缺陷。

**修正要求**

- 提交證據與 Gate3 送審時，核對 TCA 綁定的 `oracle_surface`，缺漏或不一致時拒絕操作。
- TaskRun 路徑一併核對 TCA 的 `gate2_approval` 與啟動時保存的 `Gate2DecisionID`，其來源見 `service.go:849–858`。
- 補上摘要不一致、Gate2 綁定不一致的回歸測試，驗證明確拒絕原因、事件數與 Gate 數不變，並保留合法流程成功案例。

### [建議] S1 — TaskRun 租約到期後的操作規則尚未落實

`backend/internal/application/agentbridge/service.go:775–781、849–859` 設定租約期限並保存 `LeaseExpiresAt`，但提交證據與 Gate3 送審路徑未檢查此期限。

以 `rg -n 'LeaseExpiresAt' backend/internal/application/agentbridge/service.go` 查核，僅有第 189 行欄位宣告及第 858 行賦值。

目前驗收規格 `docs/acceptance/stage1-mvp.md:102–114` 未明定租約到期的處置，因此不直接判定違反完成條件。建議釐清租約是否限制後續寫入，並依決定補上邊界測試。

### [建議] S2 — 最近兩筆修正 commit 的 subject 未標明審查輪次

`git-branch-workflow-draft.md:157–158` 要求小修正的 commit subject 標明對應審查輪次。

`git log -2 --format='%h %s'` 實測輸出為：

```text
28c38e0 fix(p4): redact raw JSON parse errors in agent handler and unify PAT detection
9cf07cd fix(p4): harden PAT detection, redact error echoes, and expand cursor home path
```

兩筆 commit 的 `Phase` 與 `Refs` 均正確，交接紀錄也能追溯修正內容。建議後續修正 commit 補上輪次，無須為此改寫既有歷史。

## 二、前輪問題複核

| 第 3 輪問題 | 本輪判定 | 查證證據 |
|---|---|---|
| B1：重複 JSON 欄位名稱回顯明文 PAT | 已修正 | `backend/internal/adapters/httpapi/agent_handler.go:104–109` 改用固定錯誤訊息。`p4_agent_mcp_regression_test.go:717–775` 涵蓋重複巢狀欄位、未知頂層欄位、HTTP 400、錯誤碼、回應不含明文及資料庫不變。 |
| S1：Renderer 對 `compat_mode` 等正常文字誤判 | 已修正 | `backend/internal/adapters/agentbridge/renderer.go:46、96` 改用共用偵測函式。`renderer_test.go:186–205、215–254` 同時涵蓋正常文字與前綴夾帶 PAT 的拒絕情境。 |

以上為原始碼及測試斷言複核，本輪未重新執行 Go 測試。

## 三、完成條件與交接紀錄核對

| 檢查項目 | 結果與證據 |
|---|---|
| 分支版本 | `git rev-parse HEAD` 及 `git rev-parse origin/feat/stage1-mvp origin/feat/stage1-mvp-p4-agent-mcp` 輸出與指定版本、交接紀錄第 3–6 行一致。 |
| 修改範圍 | `git diff --stat 28d6e7c 28c38e0` 顯示 18 個檔案、增加 7,526 行、刪除 1 行。逐項對照 `docs/plan/stage1-mvp-plan.md:96`，均在授權範圍內。 |
| 紅燈證據 | `red-p4.md:3–14` 記錄紅燈結果及 commit。原始驗收測試檔與紅燈版本差異檢查 exit 0。 |
| 四項 BDD 案例 | `acceptance-run-p4.md:7–18、47–58` 記載指定案例 4/4 通過、測試指令 exit 0，報告 HEAD 與本輪一致。 |
| 驗收測試實質內容 | `backend/internal/adapters/httpapi/p4_agent_mcp_test.go:508、706、758、880` 有對應四案例；第 1071–1074、1087–1101、1129–1152、1183–1207 行包含權限拒絕、狀態與事件數斷言。 |
| Commit trailer | `git log --format='%h %s %(trailers:only,unfold)' 28d6e7c..HEAD` 顯示全部 6 筆 commit 均有正確的 `Refs` 及 `Phase`。 |

規劃書指定的四項驗收案例有通過紀錄，但尚未涵蓋 B1 的核准摘要不一致情境。

## 四、本輪實際驗證結果

| 指令或檢查 | 實測結果 |
|---|---|
| `git diff --check 28d6e7c HEAD` | exit 0 |
| `git diff --quiet HEAD` | exit 0，追蹤檔案與受審版本一致 |
| `git diff --quiet ab45453 HEAD -- backend/internal/adapters/httpapi/p4_agent_mcp_test.go` | exit 0，紅燈驗收測試檔未修改 |
| `gofmt -l backend` | exit 0，無輸出 |
| `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --verify-chain ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md` | exit 0，v1 核准鏈通過 |
| 完整差異、前輪修正、MCP 授權與 Gate 綁定程式路徑 | 靜態審查發現 B1，詳見第一節 |

## 五、未驗證項目與原因

本輪依嚴格唯讀限制，未執行下列可能建立建置快取、測試資料庫、暫存檔或驗收報告的指令。

| 未執行項目 | 既有證據 |
|---|---|
| `go build ./cmd/server` | `handoff-p4.md:92` 記載 exit 0 |
| `go vet ./...` | `handoff-p4.md:93` 記載通過 |
| `go test -race -count=1 ./...` | `handoff-p4.md:93` 記載通過 |
| `bash scripts/verify-phase.sh` | `handoff-p4.md:93` 記載 exit 0 |
| `ac_trace.py --run --cases S1MVP_S05_1 S1MVP_S05_2 S1MVP_S06_1 S1MVP_S06_2` | `handoff-p4.md:94` 記載部分驗收 exit 3，`acceptance-run-p4.md:7–15` 記載 4/4 通過 |
| B1 摘要不一致的動態回歸測試 | 現有測試未涵蓋，唯讀角色無法新增或修改測試執行 |
| Playwright、Docker Compose 與完整 19 案例驗收 | `docs/plan/stage1-mvp-plan.md:97` 列為 P5 範圍 |

未執行 `git fetch`，遠端版本核對以本機既有 remote-tracking refs 為準。

## 六、試跑觀察

- macOS 預設 Git 啟動時嘗試建立 `xcrun` 快取，遭唯讀環境拒絕。後續使用 `/Library/Developer/CommandLineTools/usr/bin/git` 執行唯讀核對，取得正常結果。
- `ac_trace.py --verify-chain` 實測通過，輸出亦明示測試是否真正驗證預期行為仍須由審查者核對。本輪 B1 即為目前四項驗收案例未涵蓋的資料一致性問題。
- 本輪未修改檔案，未執行任何 Git 寫入操作。

依草案第 4.4 節第一層硬阻塞規則，B1 修正並補齊回歸驗證後，須以最新提交版本重新送審。

審查結論：需修正