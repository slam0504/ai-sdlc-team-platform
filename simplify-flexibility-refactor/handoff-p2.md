# 交接紀錄：simplify-flexibility-refactor-p2-domain-rules

- **一句話結論**：R1 實作與自驗完成，待獨立審查（Commit 1 Golden SHA：`f686dd6c0d13c8ad4060f8750a7dea5a467ddacd`；最新 HEAD SHA：`0ee3a6cce6644ca0e68cc6c016a770cc340da967`），已推送至 `origin/feat/simplify-flexibility-refactor-p2-domain-rules`。
- **關鍵事實（最多 5 行）**：
  1. **Commit 1（獨立提交重構前 Golden）**：於任何生產碼修改前，以現行未修改實作產出 4 個 golden JSON（`backend/internal/domain/testdata/golden/{decision_rules,edge_semantics,gate_bindings_drop}.json` 與 `backend/internal/adapters/agentbridge/testdata/golden/renderer_outputs.json`）並獨立提交 `f686dd6c0d13c8ad4060f8750a7dea5a467ddacd`。
  2. **Domain 宣告式規則表**：新增 `decision/{transition_rules,risk_policy,edge_semantics}.go`、`gate/binding_policy.go`、`gate/policy_evaluator.go` (`DropPolicy`) 與匯出 `collab.HasReadableBusinessRole(roles)`；重構 `decision/{types,aggregate}.go` 與 `gate/{types,aggregate}.go` 查表委派並保留既有函式簽章與行為（`p2_drop_boundary_test.go` 未修改）。
  3. **Ports 延遲決策介面**：新增 `backend/internal/ports/gate/target_resolver.go`（`TargetResolver`）與擴充 `backend/internal/ports/agentbridge/ports.go`（`TaskRunStore`，既有 3 個介面簽章未變）。
  4. **Adapters 宣告式化**：新增 `adapters/agentbridge/template_registry.go`（`AgentTemplateSpec` / `TemplateRegistry`）取代 `renderer.go` 5-type switch 並保留 `ContainsPlaintextPAT` 全域攔截；擴充 `adapters/policy/loader.go` 支援可選 `binding_types` / `allowed_target_types` 與 `PolicyLoader` 介面（無 `platform.New*` 薄轉發）。
  5. **全量自驗通過**：targeted `-race`、`Golden|Equivalence|Swap|Extend` 全綠、domain 零外層依賴、單檔行數最高 487 行（`<= 700`）、`bash scripts/verify-phase.sh`（exit 0，含 Postgres 16 與 Docker E2E）、`SKIP_PLAYWRIGHT=1 bash scripts/run-acceptance-tests.sh`（exit 0）、`git status --porcelain` 乾淨。

- **目前狀態**：R1 實作與自驗完成，待獨立審查（分支：`feat/simplify-flexibility-refactor-p2-domain-rules`，HEAD：`0ee3a6cce6644ca0e68cc6c016a770cc340da967`）
- **基準起點**：`simplify-flexibility-refactor-base-v2`（`dc364914d3315b112e48b10d58f3fbfeaa30370a`）
- **相關連結**：規劃書 `simplify-flexibility-refactor-plan-v1` ｜ 切片規格 `slice-m2.md`

## 1. 本輪完成項目與架構決定
- **Commit 1（`f686dd6c0d13c8ad4060f8750a7dea5a467ddacd`）**：
  - `backend/internal/domain/testdata/golden/decision_rules.json`：涵蓋 17 種 `NodeType` × `{0,1}` 風險分層、6 種 `LifecycleState` × 目標狀態 × 7 種角色之 `ConfirmLowRisk` / `MarkStale` / `MarkStaleFromUpstream` / `TransitionLowRisk` 合法／非法結果與錯誤碼。
  - `backend/internal/domain/testdata/golden/edge_semantics.json`：涵蓋 5 種 `EdgeType` + unknown 之 `IsValid` / `PropagatesStale` / `DownstreamIsSource`。
  - `backend/internal/domain/testdata/golden/gate_bindings_drop.json`：涵蓋 26 個 gate binding key + 未定義 key 之 `expectedBindingKind` 與 `NewGateDecision` 型別檢查，以及 `EvaluateDropPolicy` 全組合。
  - `backend/internal/adapters/agentbridge/testdata/golden/renderer_outputs.json`：涵蓋 5 種 `AgentType` × 2 種 `OutputFormat` + Cursor 引號路徑 + CustomMCP 子集工具共 12 組完整 `HandoffPackage` 輸出。
- **Commit 2（`0ee3a6cce6644ca0e68cc6c016a770cc340da967`）**：
  - `backend/internal/domain/decision/transition_rules.go`：宣告式 `TransitionRule` 表，匯出 `LookupLowRiskActionRule`、`DefaultActionForLowRiskTarget`、`DefaultTargetForLowRiskAction`、`AllowedFromStatesForLowRiskAction`、`AllTransitionRules` 供 M3 `httpapi` 使用。
  - `backend/internal/domain/decision/risk_policy.go`：`DefaultHighRiskNodeTypes`、`RiskEvaluator`、`RiskEvaluatorFunc`、`NewTableRiskEvaluator`、`DefaultRiskEvaluator`、`ComputeRiskTierWith`。
  - `backend/internal/domain/decision/edge_semantics.go`：`EdgeSemantic`、`Semantic()`、`DownstreamNode()`、`AllEdgeSemantics()`、`StalePropagatingEdges()` 供 M4/M5 共用。
  - `backend/internal/domain/gate/binding_policy.go` + `types.go`：`DefaultBindingKindSpecs`、`DefaultGateTargetTypes`、`PolicyRule.BindingKinds`、`PolicyRule.AllowedTargetTypes`、`ExpectedBindingKind`、`IsCompatibleGateTarget`。
  - `backend/internal/domain/gate/policy_evaluator.go`：`DropPolicy`、`DropPolicyFunc`、`NewDefaultDropPolicy`、`DefaultDropPolicy`、`EvaluateDropPolicyWith`。
  - `backend/internal/domain/collab/scope.go`：匯出 `HasReadableBusinessRole(roles []identity.Role) bool` 供 M5 `agentbridge` 共用。
  - `backend/internal/ports/gate/target_resolver.go`：定義 `TargetResolver`、`OpenTargetInput`、`TargetResolution`、`DriftCheckResult`。
  - `backend/internal/ports/agentbridge/ports.go`：新增 `TaskRunStore`、`TaskRunSnapshot`、`TaskRunStartInput`、`TaskRunEvidenceInput`。
  - `backend/internal/adapters/agentbridge/template_registry.go` + `renderer.go`：`AgentTemplateSpec`、`TemplateRegistry`、`NewDefaultTemplateRegistry`、`NewRendererWithRegistry`（5 種預設輸出與 golden 逐欄位等價，且 `ContainsPlaintextPAT` 對所有註冊模板生效）。
  - `backend/internal/adapters/policy/loader.go`：`PolicyLoader`、`FilePolicyLoader`、可選 `binding_types` 與 `allowed_target_types` 解析與 domain 預設值回退。
  - 新增等價與策略抽換／擴充單測：`domain/decision/golden_equivalence_test.go`、`domain/gate/golden_equivalence_test.go`、`adapters/agentbridge/golden_equivalence_test.go`、`adapters/policy/loader_test.go`。

## 2. 已驗證／未驗證
- **本輪 R1 已驗證**（受測 SHA：`0ee3a6cce6644ca0e68cc6c016a770cc340da967`，`git status --porcelain` 為空）：
  1. `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet`、全後端 `go test -race -count=1 ./...` 含 Postgres 16 與 `internal/e2e` Docker 測試全過）
  2. `(cd backend && go test -race -count=1 ./internal/domain/... ./internal/application/... ./internal/adapters/policy/... ./internal/adapters/authz/... ./internal/adapters/agentbridge/...)` → exit 0
  3. `(cd backend && go test -race -count=1 -run 'Golden|Equivalence|Swap|Extend' ./internal/domain/... ./internal/adapters/agentbridge/... ./internal/adapters/policy/...)` → exit 0
  4. `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/domain/... | grep -Eq '/internal/(adapters|application|ports)')` → exit 0
  5. `find backend/internal/domain/testdata/golden backend/internal/adapters/agentbridge/testdata/golden -type f | wc -l` → `4`（`>= 4`）
  6. `! grep -rnE 'platform\.New(Logger|TxManager|HTTPClient|HTTPServer|HealthRegistry|UUID|MCPServer)\b' backend/internal/adapters/agentbridge backend/internal/adapters/policy` → exit 0
  7. 檢查 `domain`、`adapters/agentbridge`、`adapters/policy` 所有非測試 `.go` 檔案行數均 `<= 700`（最高為 `gate/aggregate.go` 487 行、`decision/aggregate.go` 471 行）→ exit 0
  8. `mkdir -p .scratch/tmp .scratch/junit && TMPDIR="$PWD/.scratch/tmp" SKIP_PLAYWRIGHT=1 bash scripts/run-acceptance-tests.sh .scratch/junit && rm -rf .scratch/junit .scratch/tmp` → exit 0
- **本輪未跑項目（範圍外）**：
  - Playwright 前端 E2E（M2 未修改 `frontend/**`，使用 `SKIP_PLAYWRIGHT=1`）。
  - `ac_trace.py --verify-chain`／`--run --regression`（留待整合／最終驗收階段執行）。

## 3. 下一步
1. 整合者於 `ai-sdlc-team-platform-records` 提交 `simplify-flexibility-refactor/handoff-p2.md`。
2. 整合者啟動獨立唯讀審查者審查 `feat/simplify-flexibility-refactor-p2-domain-rules`（`0ee3a6cce6644ca0e68cc6c016a770cc340da967`）。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 測試 PostgreSQL 16：`127.0.0.1:54329`（`TEST_DATABASE_URL` 預設值）。
- 執行指令需帶入 `PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`。
