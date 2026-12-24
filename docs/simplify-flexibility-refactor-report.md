# 簡化與彈性重構對照與驗收報告（simplify-flexibility-refactor）

- **報告目標**：以重構前基準 `0fcbc18`（`main`）與整合後基準 `c79523820bc483aba740e58974a849d3e8ff5f4c`（tag `simplify-flexibility-refactor-base-v5`）為準，客觀彙整 M1–M7 階段的程式碼行數變化、巨檔拆分、重複符號消除、宣告式規則表／延遲決策介面（Seam）與 AC-1～AC-6 實測證據。
- **分支**：`feat/simplify-flexibility-refactor-p7b-report`
- **受測整合基準 SHA**：`c79523820bc483aba740e58974a849d3e8ff5f4c`
- **重構前 Baseline**：`0fcbc18`（詳見 [baseline.md](file:///Users/eason/playground/project/ai-sdlc-team-platform-records/simplify-flexibility-refactor/baseline.md)）
- **測試環境**：macOS Darwin（ARM64）、Go `1.26.0`、PostgreSQL 16（`127.0.0.1:54329`）、Docker Compose、Node.js / Vite `6.4.6` / Playwright

---

## 1. 結構與行數總量對照（嚴格區分拆檔、測試基礎設施與純生產碼）

> 說明：拆檔本身不會減少總行數（反而因檔頭 `package`/`import` 與介面定義略增）；真正減少重複邏輯來自 `txkit`、`httpapi` 共用入口、`testutil/httpharness` 與前端共用 hooks／E2E harness，而新增的宣告式規則表與 Seam 介面則屬於為後續彈性擴充投入的結構性行數。

### 1.1 後端非測試 `.go` 行數對照（與 `baseline.md` `PROD_LINES=14931` 對照）

| 統計口徑 | Baseline (`0fcbc18`) | M1–M5 後 / M6 前 (`4c51f4d`) | 最終 (`c795238` / M6+M7a) | 相對 Baseline 變化 | 說明 |
|---|---:|---:|---:|---:|---|
| (a) 純 runtime 生產碼（不含 `internal/testutil/**`） | 14,803 | 16,226 | 16,175 | +1,372 | 增加來自 M1 `txkit`（465 行）、M2/M3 宣告式規則表（`transition_rules.go`、`risk_policy.go`、`edge_semantics.go`、`binding_policy.go`、`policy_evaluator.go`、`template_registry.go`、`action_rules.go`）、M5 Seam 預設實作（`target_resolver.go`、`taskrun_store.go`）與多檔拆分標頭；M6 刪除 `platform/runtime.go` 7 個薄轉發淨減 51 行 |
| (b) `internal/testutil/**` 共用測試基礎設施（非測試 `.go`） | 128 | 751 | 2,125 | +1,997 | Baseline 僅 `datasource.go`（38）與 `pgtest.go`（90）；M1 新增 `memstores.go`（+623）；M6 新增 `httpharness/`（4 檔 1,202 行）、`memstores_extras.go`（155 行）並擴充 `memstores.go`（+17 行），M6 共 +1,374 行 |
| (c) 合計非測試 `.go` 行數（對應 `baseline.md` `PROD_LINES` 口徑） | **14,931** | **16,977** | **18,300** | **+3,369** | 以上 (a) + (b) 之精確加總；未將拆檔或 `testutil` 搬移混充為總量刪減 |

### 1.2 後端 `*_test.go` 行數與 `func Test*` 數量對照

| 指標 | Baseline (`0fcbc18`) | M1–M5 後 / M6 前 (`4c51f4d`) | 最終 (`c795238` / M6+M7a) | 階段變化拆解 |
|---|---:|---:|---:|---|
| 後端 `*_test.go` 總行數 | 17,636 | 21,872 | 20,096 | (a) M1–M5 新增 Golden／Equivalence／Seam／Security／WhyRef／Bindings 測試：+4,236 行；<br>(b) M6 遷移至 `testutil/httpharness` 與 `memstores`：由 21,872 減至 20,096（**-1,776 行**） |
| 後端 `func Test*` 數量 | 125 | 166 | 169 | M1–M5 新增 +41；M6 新增 +3（`http_harness_test.go`、`memstores_test.go` 補齊單元測試），**零刪除** |
| M6 整體 Go 檔淨變化 | — | 38,849（16,977 + 21,872） | 38,396（18,300 + 20,096） | `*_test.go` -1,776 + `testutil` 非測試 +1,374 + `runtime.go` -51 = **淨減 453 行** |

### 1.3 前端與 E2E 行數及 `data-testid` 保留統計

| 指標 | Baseline (`0fcbc18`) | 最終 (`c795238`) | 變化 | 說明 |
|---|---:|---:|---:|---|
| `frontend/src/**`（僅 `.ts`/`.tsx`，對應 `baseline.md` `FE_SRC_LINES=3035`） | 3,035 | 3,121 | +86 | 抽出共用 hooks（`useAbortableAction`、`useAuthSession`、`useBusinessUnitResources`，413 行）與 `constants/domain.ts`（72 行），並拆分 `AgentBridgeView`／`DecisionBoardView` 元件與 Props 介面 |
| `frontend/src/styles/workbench.css` | 472 | 447 | -25 | 收斂重複 CSS 規則 |
| `frontend/src/**`（含 `.css` 合計） | 3,507 | 3,568 | +61 | 上述兩項合計 |
| `frontend/e2e/**`（對應 `baseline.md` `FE_E2E_LINES=1291`） | 1,291 | 1,166 | -125 | 抽出共用 `helpers/test-server.ts`（309 行），刪除雙份重複 harness 後並含 R2 新增延遲重新載入回歸測試仍淨減 125 行 |
| 唯一 `data-testid` 屬性數量 | 58 | 58 | 0 遺失 | `comm -23` 比對 `0fcbc18` 與 `c795238` 輸出為空（100% 保留） |

---

## 2. 巨檔拆分前後對照表（Baseline 全部 `>400` 行檔案與 `platform/runtime.go`）

目前全後端非測試 `.go` 檔案最大行數：
- 含 `internal/testutil/**`：`backend/internal/testutil/memstores.go`（**640 行**，≤ 700）
- 不含 `internal/testutil/**`（純 runtime 生產碼）：`backend/internal/domain/gate/aggregate.go`（**487 行**，≤ 700）

### 2.1 後端檔案（13 份 `>400` 行巨檔 + `adapters/platform/runtime.go`）

| Baseline 檔案 | Baseline 行數 | 重構後行數與拆出檔案明細 | 拆分檔案數 | 目前最大單檔行數 |
|---|---:|---|---:|---:|
| `backend/internal/application/agentbridge/service.go` | 1,986 | `service.go`（79）、`acl_authz.go`（221）、`dto.go`（219）、`mappers.go`（192）、`mcp_read.go`（125）、`mcp_write_evidence.go`（242）、`mcp_write_gate.go`（267）、`mcp_write_goal.go`（160）、`mcp_write_spec.go`（237）、`profile_handoff.go`（221）、`taskrun_store.go`（175） | 11 | 267 |
| `backend/internal/adapters/httpapi/decision_handler.go` | 1,306 | `decision_handler.go`（66）、`decision_commands.go`（355）、`decision_queries.go`（150）、`decision_dto.go`（198）；並抽出全 `httpapi` 共用檔 `principal.go`（216）、`http_codec.go`（150）、`idempotency_http.go`（107）、`problem.go`（174） | 4（decision 專屬） | 355 |
| `backend/internal/application/gate/service.go` | 1,044 | `service.go`（132）、`lifecycle.go`（260）、`queries.go`（77）、`events_mapper.go`（173）、`sod_resolver.go`（128）、`target_resolver.go`（330） | 6 | 330 |
| `backend/internal/application/decision/service.go` | 793 | `service.go`（135）、`node_commands.go`（189）、`edge_commands.go`（99）、`queries.go`（94）、`events.go`（89）、`stale_propagator.go`（94） | 6 | 189 |
| `backend/internal/adapters/postgres/eventstore.go` | 628 | `eventstore.go`（331）、`hashchain.go`（182）、`idempotency_store.go`（126） | 3 | 331 |
| `backend/internal/domain/decision/aggregate.go` | 572 | `aggregate.go`（471）；另抽出宣告式規則檔 `transition_rules.go`（282）、`risk_policy.go`（59）、`edge_semantics.go`（66） | 1（+3 規則表檔） | 471 |
| `backend/internal/adapters/httpapi/gate_handler.go` | 520 | `gate_handler.go`（352）、`gate_dto.go`（157） | 2 | 352 |
| `backend/internal/domain/gate/aggregate.go` | 518 | `aggregate.go`（487）；另抽出宣告式規則檔 `binding_policy.go`（101）、`policy_evaluator.go`（85） | 1（+2 規則表檔） | 487 |
| `backend/internal/adapters/httpapi/auth_handler.go` | 450 | `auth_handler.go`（318）、`auth_middleware.go`（69）、`pkce_cookie.go`（76） | 3 | 318 |
| `backend/cmd/server/main.go` | 446 | `main.go`（85）、`config.go`（159）、`health_handler.go`（56）、`wire.go`（182） | 4 | 182 |
| `backend/internal/application/authsvc/service.go` | 441 | `service.go`（441）維持單一檔案（單一職責且 < 450 行） | 1 | 441 |
| `backend/internal/adapters/postgres/decision_repo.go` | 420 | `decision_repo.go`（252）、`bu_repo.go`（85）、`edge_repo.go`（124） | 3 | 252 |
| `backend/internal/adapters/postgres/auth_store.go` | 414 | `directory_store.go`（262）、`token_store.go`（165） | 2 | 262 |
| `backend/internal/adapters/platform/runtime.go` | 133 | `runtime.go`（82），刪除 7 個薄轉發函式，保留 6 個實質函式 | 1 | 82 |

### 2.2 前端檔案（Baseline 4 份 `>400` 行檔案）

| Baseline 檔案 | Baseline 行數 | 重構後行數與拆出檔案明細 | 拆分檔案數 | 目前最大單檔行數 |
|---|---:|---|---:|---:|
| `frontend/src/components/AgentBridgeView.tsx` | 670 | `AgentBridgeView.tsx`（42）、`AgentProfilePanel.tsx`（227）、`AgentTokenPanel.tsx`（237）、`HandoffPanel.tsx`（131） | 4 | 237 |
| `frontend/src/styles/workbench.css` | 472 | `workbench.css`（447） | 1 | 447 |
| `frontend/src/App.tsx` | 467 | `App.tsx`（188）；抽出 `hooks/useAbortableAction.ts`（97）、`hooks/useAuthSession.ts`（124）、`hooks/useBusinessUnitResources.ts`（192）、`constants/domain.ts`（72） | 1（+4 hooks/常數） | 188 |
| `frontend/src/components/DecisionBoardView.tsx` | 460 | `DecisionBoardView.tsx`（139）、`CreateNodeForm.tsx`（163）、`CreateEdgeForm.tsx`（99）、`NodeList.tsx`（86） | 4 | 163 |

---

## 3. 重複符號掃描前後對照表

掃描範圍：`backend/` 非測試 `.go` 檔（`platform.New*` 呼叫數同時涵蓋全 `backend/**/*.go`）。

| 目標符號 / 指標 | Baseline (`0fcbc18`) | 重構後 (`c795238`) | 收斂位置與說明 |
|---|---:|---:|---|
| `ExecuteIdempotent` | 2 | 2（均於 `txkit`） | 原散落於 `decision` 與 `gate` 之重複實作已刪除；現僅 `application/txkit/txkit.go` 保留 `IdempotentExecutor.ExecuteIdempotent` 與泛型函式 `ExecuteIdempotent[T any]`，供 `decision`、`gate`、`agentbridge` 共用 |
| `wrapConflictError` / `WrapConflict` | 3 | 1 | 統一為 `application/txkit/txkit.go` 的 `WrapConflict` |
| `canonicalJSON` / `CanonicalJSON` | 2 | 1 | 原 `txkit` 與 `postgres/eventstore.go` 雙份實作已收斂為 `txkit.CanonicalJSON` |
| `ifMatchPattern` | 4 | 2（同檔定義+引用） | 僅存於 `application/txkit/txkit.go:25,254` |
| `parseIfMatchVersion` / `ParseIfMatchVersion` | 1（+`httpapi` `parseWriteHeaders` 自解析） | 1 | 統一為 `txkit.ParseIfMatchVersion`，`httpapi/http_codec.go` 之 `parseWriteHeaders` 改為直接呼叫之 |
| `handleWriteWithIdempotency` | 2 | 0 | 原 `decision_handler.go` 與 `gate_handler.go` 雙份樣板已收斂為 `httpapi/idempotency_http.go` 的 `serveIdempotentWrite` |
| `appendNodeEvents\|appendGateEvents` / `AppendAggregateEvents` | 2 | 1 | 原 `decision` 與 `gate` 雙份事件寫入樣板收斂為 `txkit.AppendAggregateEvents` |
| `writeProblem\|WriteProblem` | 2 | 1 | 收斂為 `adapters/httpapi/problem.go` 的 `WriteProblem` |
| `platform.New(Logger\|TxManager\|HTTPClient\|HTTPServer\|HealthRegistry\|UUID\|MCPServer)` 呼叫總數 | 31 | **0** | 全部呼叫已改回標準依賴（`go-ddd-adapters`、`uuid.NewString()` 等），並自 `adapters/platform/runtime.go` 刪除該 7 個薄轉發函式 |
| `WhyRef` JSON DTO struct 定義數 | 2 | **1** | 統一為 `txkit.WhyRefDTO`（`application/txkit/whyref.go`）；`httpapi.whyRefDTO` 與 `agentbridge.WhyRefInput` 皆為型別別名（`= txkit.WhyRefDTO`）；`domain/decision.WhyReference` 維持零 JSON tag 純領域型別 |

---

## 4. 宣告式規則表與延遲決策介面（Ports / Policy Seams）總覽

| 類別 | 型別 / 介面名稱 | 檔案位置 | 取代／隔離內容與擴充機制 |
|---|---|---|---|
| Domain 規則表 | `TransitionRule` | `backend/internal/domain/decision/transition_rules.go` | 宣告式定義 6 種低風險轉換（`ActionConfirmLowRisk`、`ActionKeep`、`ActionUpdate`、`ActionDrop`、`ActionMarkStale`、`ActionMarkLikelyOverturned`）之來源狀態、目標狀態、允許角色、風險與 paying customer 條件及錯誤原文 |
| Domain Seam / 規則表 | `RiskEvaluator`、`DefaultHighRiskNodeTypes`、`NewTableRiskEvaluator` | `backend/internal/domain/decision/risk_policy.go` | 取代硬編碼 switch；支援透過 `ComputeRiskTierWith` 抽換風險分層評估器 |
| Domain 規則表 | `EdgeSemantic`、`AllEdgeSemantics`、`StalePropagatingEdges` | `backend/internal/domain/decision/edge_semantics.go` | 以 `PropagatesStale` 與 `DownstreamIsSource` 統一 `Supports`／`Implements`／`DependsOn`／`ValidatedBy`／`Contradicts` 語意，供 `decision/stale_propagator.go`、`agentbridge/mappers.go` 與 SQL `postgres/edge_repo.go` 共用單一真相 |
| Domain 規則表 / Seam | `BindingKindSpec`、`DefaultBindingKindSpecs`、`DefaultGateTargetTypes`、`DropPolicy` | `backend/internal/domain/gate/binding_policy.go`、`policy_evaluator.go` | 取代 26-key `ExpectedBindingKind` switch 與 `IsCompatibleGateTarget` 散落邏輯；`DropPolicy` 介面隔離低風險刪除與 `drop_paying_customer` 雙簽門檻，並由 `adapters/policy/loader.go` 的 `PolicyLoader` 支援 YAML 覆寫 |
| Adapter 註冊表 | `TemplateRegistry`、`AgentTemplateSpec`、`DefaultTemplateSpecs` | `backend/internal/adapters/agentbridge/template_registry.go` | 取代 `renderer.go` 的 5-type switch；新增 AgentType 僅需向 `TemplateRegistry.Register` 註冊規格 |
| Adapter 授權表 | `ActionRule`、`NewAuthorizerWithRules`、`DefaultActionRules` | `backend/internal/adapters/authz/action_rules.go`、`authorizer.go` | 以資料驅動規則表維持 `default_decision: deny`、`PlatformAdminAllowedGates`（旗標繼續後續檢查）、`AgentForbiddenGates` 與 `CustomCheck` 擴充點 |
| Application Seam（Port） | `ports/gate.TargetResolver` | `backend/internal/ports/gate/target_resolver.go`（預設實作：`application/gate/target_resolver.go`） | 隔離不同 `target_aggregate_type`（`decision_node`、`role_grant`、`task_run`、`erasure_request`）之開立驗證、SoD 排除作者解析與 drift 檢查 |
| Application Seam（Port） | `ports/agentbridge.TaskRunStore` | `backend/internal/ports/agentbridge/ports.go`（預設實作：`application/agentbridge/taskrun_store.go`） | 隔離 `task_run` 事件流查詢與生命週期寫入（`FindStartedTaskRun`、`LoadTaskRunAtVersion`、`AppendStarted`、`AppendEvidence`） |
| 既有 Seam（保持相容） | `directory.Store`、`llmprovider.Provider`、`auditstore.KnowledgeIndex` | `backend/internal/ports/directory/store.go`、`ports/llmprovider/provider.go`、`ports/auditstore/store.go` | 保留既有介面簽章零異動，維持可抽換目錄、LLM 供應商與 Pre-Prompt SQL ACL 檢索 |

---

## 5. AC-1 ～ AC-6 逐項實測驗證證據

以下所有指令均於 `/Users/eason/playground/project/ai-sdlc-team-platform-p7b`（整合基準 `c79523820bc483aba740e58974a849d3e8ff5f4c`）實際執行完成，未跳過或造假任何測試。

### AC-1：架構依賴、理論原則與後端品質關卡
1. **Clean Architecture 單向依賴檢查**（`exit 0`）：
   - `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/domain/... | grep -Eq '/internal/(adapters|application|ports)')` → `exit 0`（`domain` 僅依賴 Go stdlib 與 `github.com/slam0504/go-ddd-core/domain`）
   - `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/domain/... | grep -Eq 'net/http|pgx')` → `exit 0`
   - `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/application/... | grep -q '/internal/adapters')` → `exit 0`
2. **核心套件版本核對**（[go.mod](file:///Users/eason/playground/project/ai-sdlc-team-platform-p7b/backend/go.mod)）：
   - `github.com/slam0504/go-ddd-core v0.15.0`
   - `github.com/slam0504/go-ddd-adapters v0.14.0`
3. **統一後端品質關卡**（`bash scripts/verify-phase.sh`）：
   - 執行結果：`exit 0`（總耗時 42s）
   - 關鍵輸出：`=== gofmt check ===`（空輸出）→ `=== go vet ===`（通過）→ `=== go test -race ===`（涵蓋 `cmd/server`、`internal/adapters/{agentbridge,authz,httpapi,llm,mcp,oidc,policy,postgres}`、`internal/application/{agentbridge,collab,decision,gate,txkit}`、`internal/domain/{agent,collab,decision,gate}`、`internal/e2e`、`internal/testutil`、`internal/testutil/httpharness` 全數 `ok`）→ `=== phase verification passed ===`。

### AC-2：行數對照、700 行門檻與重複符號消除
1. **700 行門檻檢查**：
   - `find backend -name '*.go' ! -name '*_test.go' | xargs wc -l | awk '$2!="total" && $1>700 {print; bad=1} END{exit bad}'` → `exit 0`（0 檔超過 700 行；全後端非測試最大為 `testutil/memstores.go` 640 行，純 runtime 最大為 `domain/gate/aggregate.go` 487 行）。
2. **`adapters/platform/runtime.go` 函式檢核**：
   - `grep -n '^func ' backend/internal/adapters/platform/runtime.go` → `NewHMACJWTVerifier`、`SignHS256Token`、`NewHMACSessionSigner`、`(*hmacSessionSigner).SignSession`、`NewULID`、`NewULIDGenerator`、`DBHealthCheck`（完整保留規劃指定之 6 個實質函式與方法實作，7 個薄轉發已刪除且全 repo 呼叫次數為 `0`）。
3. **重複符號與行數掃描**：結果見第 1～3 節實測數據。

### AC-3：Domain／Application／Seam／Security 單元與等價測試
- 指令：`(cd backend && go test -race -count=1 ./internal/domain/... ./internal/application/... ./internal/adapters/policy/... ./internal/adapters/authz/... ./internal/adapters/agentbridge/...)`
- 結果：`exit 0`，涵蓋 `domain/{agent,collab,decision,gate}`、`application/{agentbridge,collab,decision,gate,txkit}`、`adapters/{policy,authz,agentbridge}` 全數通過（含 Golden 等價、`RiskEvaluator`/`DropPolicy`/`PolicyLoader`/`TemplateRegistry`/`ActionRule`/`TargetResolver`/`TaskRunStore` Seam 替換與 `WhyRefDTO`/Gate Bindings 邊界測試）。

### AC-4：BDD 驗收追蹤鏈與 19 案全量回歸
1. **簽章核准鏈檢驗**：
   - 指令：`PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --verify-chain /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md`
   - 結果：`exit 0`（`結論：通過`，`v1` 通過）。
2. **規格與測試覆蓋核對**：
   - 指令：`PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --coverage-only --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests .`
   - 結果：`exit 0`（`結論：通過`，規格 `docs/acceptance/stage1-mvp.md` 19 案與 `docs/acceptance/stage1-mvp.tests.md` 19 列完全吻合，規格雜湊 `460bb5bb1ae9951a887c8eacf29436fa33e394b2`，發現：無）。
3. **無 `SKIP_PLAYWRIGHT` 完整驗收執行與 JUnit 統計**：
   - 指令：`rm -rf .scratch/m7b-junit .scratch/tmp && mkdir -p .scratch/tmp .scratch/m7b-junit && TMPDIR="$PWD/.scratch/tmp" bash scripts/run-acceptance-tests.sh "$PWD/.scratch/m7b-junit" && rm -rf .scratch/tmp`
   - 結果：`exit 0`（耗時 31s）；XML 解析結果：
     - `.scratch/m7b-junit/go-junit.xml`：`total=169, failures=0, errors=0, skipped=0, s1mvp_count=18`
     - `.scratch/m7b-junit/playwright-junit.xml`：`total=8, failures=0, errors=0, skipped=0, s1mvp_count=1`
     - **合計 177 個 `<testcase>` 全數通過（0 失敗、0 錯誤、0 跳過）**。
4. **`ac_trace.py --run --regression` 完整回歸**：
   - 指令：`mkdir -p .scratch/tmp && PYTHONDONTWRITEBYTECODE=1 TMPDIR="$PWD/.scratch/tmp" python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --regression --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests . --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report .scratch/ac-trace-regression.md && rm -rf .scratch/tmp`
   - 結果：`exit 0`（耗時 30s）；報告保存於 `.scratch/ac-trace-regression.md`：`結論：通過`，`必驗案例 19 個（規格共 19 個案例，核准例外 0 個）：通過 19 個、未通過 0 個`（`S1MVP_S01_1`～`S1MVP_S07_2` 全綠）。

### AC-5：前端型別、建置、Playwright E2E 與 PAT 儲存邊界檢核
1. **完整建置與 E2E**：
   - 指令：`(cd frontend && npm ci && npm run typecheck && npm run build && npm run test:e2e)`
   - 結果：`exit 0`（耗時 14s）；`tsc --noEmit` 通過、Vite production build 通過（`47 modules transformed`）、Playwright **8 passed (9.9s)**（包含 `S1MVP_S07_1_WebControlPlaneE2E` 與 `race-isolation.spec.ts` 全數 7 案）。
2. **E2E 識別與共用 Harness 檢核**：
   - `grep -rq 'S1MVP_S07_1_WebControlPlaneE2E' frontend/e2e` → `exit 0`
   - `test -f frontend/e2e/helpers/test-server.ts` → `exit 0`
3. **`sessionStorage`／`localStorage` 實測比對說明**：
   - 指令：`grep -rnE 'sessionStorage|localStorage' frontend/src` 與 `git show 0fcbc18:frontend/src/api/client.ts` 比對。
   - 實測結果：僅命中 `frontend/src/api/client.ts:36,43,48`（`getStoredSessionToken`、`setStoredSessionToken`、`clearStoredSessionToken`），存取鍵為 `sdlc_web_session_jwt`。與重構前 `0fcbc18:frontend/src/api/client.ts` 第 34–54 行完全一致，為既有 `race-isolation.spec.ts` B6（過期 web session JWT 免重載恢復登入）所依賴的設計；而 Agent PAT 明文（`oneTimePat`）嚴格僅存於 React 元件記憶體 state（`AgentTokenPanel.tsx`），全專案絕不寫入 `sessionStorage` 或 `localStorage`。

### AC-6：本地 Docker Compose 真實入口端到端驗證
- 指令：`(cd backend && go test -v -race -count=1 ./internal/e2e/...)`
- 結果：`exit 0`（耗時 16.054s），4 項測試全數 `PASS`：
  - `TestP5_B2_ComposeProductionAndStagingFailFastWithoutSecrets`（`production` / `staging` 子測試皆過）
  - `TestP5_B3_ComposeDefaultPortBindsLoopbackOnly`
  - `TestP5_B4_DockerE2EEnvIsolatesHostDatabaseURL`
  - `TestS1MVP_S07_2_DockerComposeStackHealthAndRouting`（`docker compose up -d --build` 啟動 Postgres + API + Web Nginx 反向代理，驗證 `/healthz`、`/` SPA、`/api/v1/health`、`dev-login` + `/api/v1/me`、`/mcp` 未授權 fail-closed 401 及乾淨 teardown）。

---

## 6. 未驗證項目、審計建議落地與剩餘風險

### 6.1 未驗證項目
1. **實作層變異測試（Mutation Testing）**：本次重構未對重構後程式碼執行 mutation testing。
2. **原始紅燈證據重驗**：`ac_trace.py --run --regression` 僅執行規格 19/19 全量回歸並核對簽章鏈（`--verify-chain` 通過），不重驗階段一開發期之原始紅燈紀錄。
3. **跨平台與高併發壓測**：所有實測均於本機 macOS ARM64 與本地 Docker／PostgreSQL 16 執行，未涵蓋非 macOS ARM64 架構（如 Linux x86_64 CI Runner）或生產環境多節點壓測。

### 6.2 審計建議落地與剩餘風險（Domain / Architecture / Security Reminders）
1. **`ports/agentbridge.TaskRunStore` 交易原子性承接責任**：
   - 未來若以 PostgreSQL 或外部儲存實作替換 `application/agentbridge/taskrun_store.go`（`EventBackedTaskRunStore`），新實作**必須**承接呼叫端傳入之 `txCtx` 來執行事件寫入與冪等紀錄更新，以維持同一 DB transaction 的原子性（現有記憶體 seam test 僅能驗證介面契約，無法模擬真實外部 DB 交易回滾行為）。
2. **`httpharness.ActivateNodeViaGate` 測試前置佈建語意**：
   - 抽出至共用測試工具 `backend/internal/testutil/httpharness/seeds.go` 的 `ActivateNodeViaGate` 係承襲既有測試直接寫入啟用事件與 projection 之方式（作為後續情境之前置佈建）。使用該 helper 的測試案例本身不獨立驗證高風險節點的正式 Gate 簽核與啟用流程；正式簽核／SoD／啟用流程另由 `TestS1MVP_S03_2_HighRiskGateSoDAndDropPayingCustomerApproval` 等專門案例覆蓋。
3. **Gate Bindings Port 邊界型別轉換契約（`application/gate/events_mapper.go`）**：
   - `events_mapper.go` 為 `domain/gate`（純淨型別化 `[]gate.BindingEntry`，保持零 `encoding/json` 依賴）與 `ports/auditstore.GateDecisionView.Bindings`（`map[string]any`，相容 Postgres JSONB 與 REST 回應）之間唯一的集中 Port 邊界轉換，並已在 `events_mapper_test.go` 補齊 round-trip 與 fail-closed 型別測試。其中 `float64` 目前沿用既有 `int(v)` 轉型以相容 JSON 解碼行為，若未來 Port 層脫離 `map[string]any` 改採強型別 DTO，可於此單一檔案一次演進。
4. **Web Session JWT 與 Agent PAT 之瀏覽器儲存隔離（`frontend/src/api/client.ts`）**：
   - `client.ts` 保留 `sessionStorage` 存放 `sdlc_web_session_jwt`（為既有 `race-isolation.spec.ts` B6 所依賴之網頁登入會話機制），其餘所有元件與 Hook 均未使用 `sessionStorage`／`localStorage`，且 Agent PAT 明文嚴格僅存於 `AgentTokenPanel.tsx` React 元件記憶體 state（頁面刷新或卸載即銷毀）。
