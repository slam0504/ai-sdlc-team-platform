R2 修正與自驗完成，待獨立審查

# 交接紀錄：simplify-flexibility-refactor-p2-domain-rules

- **一句話結論**：R2 修正與自驗完成，待獨立審查（Commit 1 Golden SHA：`f686dd6c0d13c8ad4060f8750a7dea5a467ddacd`；R1 SHA：`0ee3a6cce6644ca0e68cc6c016a770cc340da967`；最新受審 HEAD SHA：`0ce111d3cf07cf41689c6251870d1961efe2ee07`），已推送至 `origin/feat/simplify-flexibility-refactor-p2-domain-rules`。
- **關鍵事實（最多 5 行）**：
  1. **Commit 1（獨立提交重構前 Golden，未變動）**：`f686dd6c0d13c8ad4060f8750a7dea5a467ddacd` 固化 4 份 golden JSON（`git diff f686dd6c` 對這 4 檔輸出為空）。
  2. **R2 還原 `domain/decision` 原版 `RuleViolation.Message`**：於 `TransitionRule` 補齊 `InvalidFromStateMessage`、`PayingCustomerMessage`、`HighRiskErrorMessage`、`RoleErrorMessage`，`ConfirmLowRisk`、`MarkStale`、`MarkStaleFromUpstream`、`TransitionLowRisk` 與 `dc36491:aggregate.go` 對外 `ProblemDetails.Detail` 原文 100% 等價（不再使用通用組合字串）。
  3. **R2 補齊訊息等價與區段筆數斷言**：`decision/golden_equivalence_test.go` 新增 `TestTransitionErrorMessages_BaselineEquivalence`（32 項關鍵狀態／角色／風險／paying customer／空 note 失敗訊息全數比對原文）並固定 `decision_rules.json`（34/168/168/96/2352）與 `edge_semantics.json`（6）筆數；`gate/golden_equivalence_test.go` 固定 `gate_bindings_drop.json`（28/544）筆數。
  4. **R2 清理舊失敗 JUnit 並完成完整 19 案驗收**：清除舊 `.scratch/junit`，完成 `frontend` `npm ci && npm run build`，在 `0ce111d3cf07cf41689c6251870d1961efe2ee07` 上重跑 `verify-phase.sh`（含 Postgres 16 與 Docker E2E）與不帶 `SKIP_PLAYWRIGHT=1` 的完整 `run-acceptance-tests.sh`；實測 Go 149 測試（含 18 個 `S1MVP_*`）＋ Playwright 7 測試（含 `S1MVP_S07_1_WebControlPlaneE2E`）共 19 案 0 failures / 0 errors / 0 skipped。
  5. **持久驗證紀錄與工作區狀態**：摘要寫入 `/Users/eason/playground/project/ai-sdlc-team-platform-p2/.scratch/m2-r2-verify.log`，`.scratch/junit` 與 `.scratch/tmp` 已清理，`git status --porcelain` 完全乾淨。

- **目前狀態**：R2 修正與自驗完成，待獨立審查（分支：`feat/simplify-flexibility-refactor-p2-domain-rules`，HEAD：`0ce111d3cf07cf41689c6251870d1961efe2ee07`）
- **基準起點**：`simplify-flexibility-refactor-base-v2`（`dc364914d3315b112e48b10d58f3fbfeaa30370a`）
- **相關連結**：規劃書 `simplify-flexibility-refactor-plan-v1` ｜ 切片規格 `/Users/eason/.gemini/antigravity-cli/brain/a20b368f-6a5c-468c-8f97-aa615a2cb659/scratch/teamwork-run/slice-m2.md` ｜ R2 驗證摘要 `/Users/eason/playground/project/ai-sdlc-team-platform-p2/.scratch/m2-r2-verify.log`

## 1. 本輪與 R1 完成項目與架構決定
- **Commit 1（`f686dd6c0d13c8ad4060f8750a7dea5a467ddacd`）**：
  - `backend/internal/domain/testdata/golden/decision_rules.json`：涵蓋 34 筆 `risk_tiers`、168 筆 `confirm_low_risk`、168 筆 `mark_stale`、96 筆 `mark_stale_from_upstream`、2,352 筆 `transition_low_risk`。
  - `backend/internal/domain/testdata/golden/edge_semantics.json`：涵蓋 6 筆（5 種 `EdgeType` + unknown）之 `IsValid` / `PropagatesStale` / `DownstreamIsSource`。
  - `backend/internal/domain/testdata/golden/gate_bindings_drop.json`：涵蓋 28 筆 `binding_kinds` 與 544 筆 `drop_policy`。
  - `backend/internal/adapters/agentbridge/testdata/golden/renderer_outputs.json`：涵蓋 12 組完整 `HandoffPackage` 輸出。
- **Commit 2（`0ee3a6cce6644ca0e68cc6c016a770cc340da967`）**：
  - Domain 宣告式規則表（`decision/{transition_rules,risk_policy,edge_semantics}.go`、`gate/{binding_policy,policy_evaluator}.go`、`collab/scope.go`）、Ports 延遲決策介面（`ports/gate/target_resolver.go`、`ports/agentbridge/ports.go`）與 Adapters 宣告式化（`adapters/agentbridge/template_registry.go`、`adapters/policy/loader.go`）。
- **Commit 3 / R2（`0ce111d3cf07cf41689c6251870d1961efe2ee07`）**：
  - `backend/internal/domain/decision/transition_rules.go`：`TransitionRule` 新增 `InvalidFromStateMessage`、`PayingCustomerMessage`、`HighRiskErrorMessage`、`RoleErrorMessage` 並於 `validateActionTransition` 回傳與 `dc36491:aggregate.go` 完全一致的錯誤碼與原始文字。
  - `backend/internal/domain/decision/aggregate.go`：`MarkStale` 直接取用 `rule.RoleErrorMessage` 與宣告式規則表保持單一來源。
  - `backend/internal/domain/decision/golden_equivalence_test.go`：補齊 `ConfirmLowRisk`（168）、`MarkStale`（168）、`MarkStaleFromUpstream`（96）、`TransitionLowRisk`（2352）、`Edges`（6）筆數斷言，以及 `TestTransitionErrorMessages_BaselineEquivalence`。
  - `backend/internal/domain/gate/golden_equivalence_test.go`：補齊 `BindingKinds`（28）、`DropPolicy`（544）筆數斷言。

## 2. 已驗證／未驗證
- **本輪 R2 已驗證**（綁定最新受測 SHA：`0ce111d3cf07cf41689c6251870d1961efe2ee07`，`git status --porcelain` 為空）：
  1. `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet`、全後端 `go test -race -count=1 ./...` 含 Postgres 16 與 `internal/e2e` Docker 測試全過）
  2. `(cd backend && go test -race -count=1 -run 'Golden|Equivalence|Swap|Extend' ./internal/domain/... ./internal/adapters/agentbridge/... ./internal/adapters/policy/...)` → exit 0
  3. `! (cd backend && go list -f '{{join .Imports "\n"}}' ./internal/domain/... | grep -Eq '/internal/(adapters|application|ports)')` → exit 0
  4. `git diff f686dd6c -- backend/internal/domain/testdata/golden backend/internal/adapters/agentbridge/testdata/golden` → exit 0，輸出為空
  5. `mkdir -p .scratch/tmp .scratch/junit && TMPDIR="$PWD/.scratch/tmp" bash scripts/run-acceptance-tests.sh .scratch/junit`（不帶 `SKIP_PLAYWRIGHT=1`，含 `frontend` Vite build 與 Playwright 7 tests）→ exit 0；JUnit 解析結果寫入 `/Users/eason/playground/project/ai-sdlc-team-platform-p2/.scratch/m2-r2-verify.log`：`go-junit.xml` tests=149 / failures=0 / errors=0 / skipped=0 / s1mvp_count=18；`playwright-junit.xml` tests=7 / failures=0 / errors=0 / skipped=0 / s1mvp_count=1（合計 19 案全綠），隨即清理 `.scratch/junit` 與 `.scratch/tmp`。
  6. `git status --porcelain` → 空輸出（工作區乾淨）。
- **本輪未跑項目（留待整合／最終驗收階段）**：
  - `ac_trace.py --verify-chain`／`--run --regression`（由整合者依流程執行）。

## 3. 下一步
1. 整合者於 `ai-sdlc-team-platform-records` 檢查並提交 `simplify-flexibility-refactor/handoff-p2.md`。
2. 整合者啟動獨立唯讀審查與 Auditor 審查 `feat/simplify-flexibility-refactor-p2-domain-rules`（`0ce111d3cf07cf41689c6251870d1961efe2ee07`）。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 測試 PostgreSQL 16：`127.0.0.1:54329`（`TEST_DATABASE_URL` 預設值）。
- 執行指令需帶入 `PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`。
