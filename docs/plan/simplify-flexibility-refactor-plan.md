# Milestones: simplify-flexibility-refactor
Plan-Audit-Status: reviewed

- 主題：`simplify-flexibility-refactor`
- 規劃書 Tag：`simplify-flexibility-refactor-plan-v1`
- 預審狀態：獨立 Codex Plan Audit Round 3 `審計結論：通過`
- 驗收規格（唯讀不變）：`docs/acceptance/stage1-mvp.md`（19 案例）與 `docs/acceptance/stage1-mvp.tests.md`
- 核准紀錄：`../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md`
- 持久化基線：`../ai-sdlc-team-platform-records/simplify-flexibility-refactor/baseline.md`

## 規劃總覽

- **任務目標**：不降低品質、架構原則與規格，精簡程式碼並提高彈性。
  1. 消除跨層重複樣板（Idempotency、If-Match、conflict 轉換、authz、DTO 搬運），拆分巨檔。
  2. 硬編碼規則改為宣告式或策略驅動，預設值與現行行為 100% 等價。
  3. 移除薄包裝，保留 Clean Architecture 與 `go-ddd-core`／`go-ddd-adapters`。
  4. 精簡測試與前端樣板，不減覆蓋。
  5. 以 Port／Policy Seam 落實延遲決策（Deferred Decision）。
- **實測基線（commit `0fcbc18`）**：
  - `PROD_LINES=14931`、`TEST_LINES=17636`、`TEST_COUNT=125`
  - `FE_SRC_LINES=3035`（TS/TSX）+ CSS 472 行、`FE_E2E_LINES=1291`
  - 重複符號：`ExecuteIdempotent=2`、`wrapConflictError=3`、`canonicalJSON=2`、`ifMatchPattern=4`、`handleWriteWithIdempotency=2`、`appendEvents=2`、`writeProblem=2`、`platformThinCalls=31`
- **巨檔**：`application/agentbridge/service.go`（1,986）、`adapters/httpapi/decision_handler.go`（1,306）、`application/gate/service.go`（1,044）、`application/decision/service.go`（793）、`adapters/postgres/eventstore.go`（628）、`frontend/src/components/AgentBridgeView.tsx`（670）。
- **7 里程碑 + 預審承接點**：
  - M1 保留 `decision.Service.ExecuteIdempotent` 薄委派過渡入口（呼叫 `txkit.ExecuteIdempotent`），直到 M3/M5 遷移完畢，避免編譯中斷。
  - M2 匯出 `collab.HasReadableBusinessRole`（原 `domain/collab/scope.go:100`）供 M5 `agentbridge` 複用。
  - M6 `testutil/memstores.go`（無 `application` 依賴）與 HTTP server harness 採外部測試邊界切開（例如獨立 `internal/adapters/httpapi/test_harness_test.go` 或 `internal/testutil/httptestkit`），避免 Go import cycle。
  - M2 golden 必先產自重構前既有實作並獨立提交；M6 保留原案例全部行為斷言，只抽共用 harness／helper。

## 介面契約與共用規範

### 依賴方向（Clean Architecture，單向）

`domain` ← `ports` ← `application` ← `adapters`／`cmd/server`。

- `domain` 只依賴標準函式庫與 `go-ddd-core/domain`。
- `application` 不得 import `adapters`。
- `adapters` 可 import `application`、`ports`、`domain`。

### 共用契約（跨里程碑）

| 契約 | 位置 | 負責 | 說明 |
|---|---|---|---|
| `txkit`：`ExecuteIdempotent[T]`、`WrapConflict`、`ParseIfMatchVersion`、`ParseIdempotencyUUID`、`AppendAggregateEvents`、`WithinTxValue`、`CanonicalJSON` | `application/txkit/` | M1 | 唯一新套件。M3／M4／M5 只能使用，不得改簽章。`txkit` 內不得提前 LockScope／Get。 |
| `TransitionRule`、`RiskEvaluator`、`EdgeSemantic`（`PropagatesStale`／`DownstreamIsSource`）、Gate binding spec、`collab.HasReadableBusinessRole` | `domain/decision`、`domain/gate`、`domain/collab` | M2 | 取代 26 key `expectedBindingKind` switch、`ComputeRiskTier` 硬編碼清單、散落的邊方向判斷。舊函式保留並委派到規則表。 |
| `AgentTemplateSpec` 註冊表 | `adapters/agentbridge/` | M2 | 取代 `renderer.go` 的 5-type switch。 |
| 策略抽換點 | `adapters/policy/` | M2 | 可替換介面，預設與現行等價。 |
| `ports/gate.TargetResolver`、`ports/agentbridge.TaskRunStore`（**介面**） | `ports/**` | M2 | 預設實作由 M5 提供。 |
| `ActionRule` 授權矩陣 | `adapters/authz/` | M3 | 宣告式表，`default_decision: deny` 不變。 |
| 既有 Seam | `ports/directory.Store`、`llmprovider.Provider`、`KnowledgeIndex` | — | 不改，只確認可抽換。 |

### 呼叫端承接責任

| 項目 | 承接者 |
|---|---|
| `EdgeSemantic`：SQL `ListDownstreamEdges`（`postgres/decision_repo.go`） | M4 |
| `EdgeSemantic`：`buildEdgeSummaries`（`agentbridge/service.go`）、`downstreamTargetForEdge`（M1 拆至 `decision/stale_propagator.go`） | M5 |
| `TransitionRule`：`httpapi/decision_handler.go` 的 `authorizeLowRiskTransition` | M3 |
| `TransitionRule`、`RiskEvaluator`：domain `aggregate.go`／`types.go` | M2 |
| Gate binding spec：`domain/gate`、`application/gate` 的 `isCompatibleGateTarget` | M2（spec）、M5（呼叫端） |
| `AgentTemplateSpec`：`adapters/agentbridge/renderer.go` | M2 |
| 刪除 platform 的 7 個薄轉發定義 | M6（M2／M3／M4／M5 先在自己檔案內移除呼叫） |

### 安全不變量（所有里程碑不得退讓）

- `default_decision: deny`。
- 8-Gate SoD：作者不得自審；agent、auditor、platform_admin 不得簽業務核准；`drop_paying_customer` 需兩簽且含 `seller`。
- Pre-Prompt SQL BU／group ACL 隔離。
- Event Store：append-only、`event_seq` 零跳號、SHA-256 雜湊鏈、防竄改觸發器。`computeEventHash` 為 18 欄位以 `|` 分隔，時間格式 `2006-01-02T15:04:05.000000Z`，payload 經 canonical JSON。
- `If-Match` 樂觀鎖衝突回 409 並含 `current_version`。
- **先驗權（authz／ACL）再查冪等**：嚴禁把 LockScope／Get 提前到授權或 ACL 之前（`TestP4_B1_MCPWriteIdempotencyReplayDeniedAfterGroupRevocation`）。
- Gate 鎖序 `directory_users < audit_chain_head < projections`，鎖齊後重新取樣 `now`。
- 嚴格 JSON：拒大小寫重複鍵、尾隨 token、未知欄位。
- 多角色否決：`platform_admin` 不得讀業務明文；`auditor+seller` 不得簽核或確認；agent PAT 不得讀審計事件、不得改非 Proposed 節點。
- PAT：明文僅顯示一次、DB 只存 SHA-256、綁 `owner_user_id`、撤銷與停用即時生效；前端不存 `sessionStorage`／`localStorage`。
- 保留全部 `data-testid` 與 race-isolation 語意。

## 階段拆解表（對應 M1–M7 與 `git-branch-workflow`）

| 階段 | 對應里程碑 | 階段分支 | 前置階段 | 共用檔案負責者 | 允許修改範圍 |
|---|---|---|---|---|---|
| **p1** | M1 | `feat/simplify-flexibility-refactor-p1-txkit-decision` | 無 | 整合者維護 base tag | `backend/internal/application/txkit/**`、`backend/internal/application/decision/**`、`backend/internal/testutil/memstores*.go` |
| **p2** | M2 | `feat/simplify-flexibility-refactor-p2-domain-rules` | p1 | 整合者於 p1 合併後更新 base tag | `backend/internal/domain/**`、`backend/internal/ports/gate/**`、`backend/internal/ports/agentbridge/ports.go`、`backend/internal/adapters/agentbridge/**`、`backend/internal/adapters/policy/**` |
| **p7a** | M7 Stage A | `feat/simplify-flexibility-refactor-p7a-frontend` | p1（與 p2 平行） | 同上 | `frontend/src/**`、`frontend/e2e/**` |
| **p3** | M3（高風險） | `feat/simplify-flexibility-refactor-p3-authz-httpapi` | p2 | 整合者於 p2 合併後更新 base tag | `backend/internal/adapters/authz/**`、`backend/internal/adapters/httpapi/**`（非既有斷言）、`backend/internal/adapters/mcp/**` |
| **p4** | M4（高風險） | `feat/simplify-flexibility-refactor-p4-postgres-split` | p2（與 p3 平行） | 同上 | `backend/internal/adapters/postgres/**`（非既有斷言） |
| **p5** | M5 | `feat/simplify-flexibility-refactor-p5-gate-agentbridge` | p2、p3（R2 調整：整合者決議於本階段統一 `WhyRef` JSON DTO） | 同上（`stale_propagator.go` 於 p1 拆出後僅 p5 改接；`decision_dto.go` 於 p3 合併後僅改接 `txkit.WhyRefDTO`） | `backend/internal/application/gate/**`、`backend/internal/application/agentbridge/**`、`backend/internal/application/decision/stale_propagator.go`、`backend/internal/application/txkit/whyref.go`、`backend/internal/application/txkit/whyref_test.go`、`backend/internal/adapters/httpapi/decision_dto.go`（僅改接 `txkit.WhyRefDTO`）、`backend/cmd/server/**` |
| **p6** | M6 | `feat/simplify-flexibility-refactor-p6-test-slim` | p3, p4, p5 | 整合者於 T2 全合併後更新 base tag | `backend/**/*_test.go`、`backend/internal/testutil/**`、`backend/internal/adapters/platform/runtime.go`（僅刪 7 個薄轉發）、`backend/internal/adapters/oidc/**`（僅換薄轉發呼叫） |
| **p7b** | M7 Stage B | `feat/simplify-flexibility-refactor-p7b-report` | p6, p7a | 整合者於 T3 合併後更新 base tag | `docs/simplify-flexibility-refactor-report.md` |

> **M5 R2 整合者邊界決議（對應 `review-p5-r1.md` 與 `audit-m5-r1.md`）**：
> 1. **WhyRef 單一 JSON DTO**：新增 `backend/internal/application/txkit/whyref.go`（`WhyRefDTO`、`ToDomainWhyRefs`、`FromDomainWhyRefs`）與等價單測，由 `application/agentbridge`（`type WhyRefInput = txkit.WhyRefDTO`）與 `adapters/httpapi/decision_dto.go`（`type whyRefDTO = txkit.WhyRefDTO`）共用；`domain/decision.WhyReference` 維持純淨零 JSON tag。
> 2. **Gate Bindings Port 邊界契約**：`domain/gate` 維持純淨型別化 `[]gate.BindingEntry`（不引入 `encoding/json`）；`ports/auditstore.GateDecisionView.Bindings` 維持 `map[string]any` 以相容 PostgreSQL JSONB、REST 回應、既有 `agentbridge/service_test.go` 與 M1 `memstores_test.go`，由 `application/gate/events_mapper.go` 集中負責唯一 Port 邊界轉換並補齊 round-trip 與無效型別拒絕單元測試。

## 完整驗證指令（`<驗證指令>`）

- 後端品質與競態：`bash scripts/verify-phase.sh`
- 單向依賴檢查：`! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/domain/... | grep -Eq '/internal/(adapters|application|ports)') && ! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/application/... | grep -q '/internal/adapters')`
- 前端驗收：`(cd frontend && npm run typecheck && npm run build && npm run test:e2e)`
- Docker Compose E2E（AC-6）：`(cd backend && go test -race -count=1 ./internal/e2e/...)`
- BDD 追蹤鏈與回歸：`PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --verify-chain ../ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md` 與 `--coverage-only` / `--run --regression`。
