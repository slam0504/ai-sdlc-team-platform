# Milestones: Stage 2 AllWill 風格 AI-Native 決策工作空間

## 規劃總覽

**目標**：在 100% 維持 Stage 1 功能、Fail-Closed 治理、Clean Architecture、19 條 BDD、58 個 `data-testid` 與 `race-isolation.spec.ts` 的前提下，新增 AllWill 暗黑工作空間、三欄 Plan/Clarify 訪談（AI 雙模式 `mock` 與 `openai_compatible`）、內嵌 8-Gate Inline Gate 簽核、Operations Feedback Port（PostgreSQL 預設實作、種子週報、一鍵從回饋發起 Plan）。

**已實證前提**（本次唯讀查證）：
- `backend/migrations/migrations.go` 的 `ApplyAll` 寫死只讀 `001_stage1_mvp.up.sql`。M1 必須改成掃描 `*.up.sql` 並依字典序執行。002 必須全冪等（`IF NOT EXISTS`），且不得修改 001。
- `policy/gate-signoff-matrix.yaml` 已含 `Gate1`、`Gate2`、`TCA`、`Gate3`、`promise_change`、`drop_paying_customer`、`data_erasure`、`role_grant`，全部 `forbid_author_approval: true`。
- `scripts/` 已有 `go-test-junit.py`、`run-acceptance-tests.sh`、`verify-phase.sh`。Stage 2 新增 `run-stage2-acceptance.sh`。

**里程碑依賴鏈**：M1 → M2 → M3 → (M4 ‖ M5) → M6 → M7 → M8

| 里程碑 | 名稱 | Tier | 估算 |
|---|---|---|---|
| M1 | 驗收規格、案例清單與 migration loader | default | 0.8 pt |
| M2 | Plan 與 OpsFeedback Domain、002 migration | high | 1.2 pt |
| M3 | Plan/Clarify Port、雙模式 AI Adapter 與 Application | high | 1.8 pt |
| M4 | Operations Feedback Port、Postgres Adapter 與種子 | default | 1.2 pt |
| M5 | 高風險套用、Gate 映射與 SoD（獨立高風險） | high | 1.6 pt |
| M6 | HTTP 整合與後端 E2E（先紅後綠） | high | 2.0 pt |
| M7 | AllWill 前端工作空間（先紅後綠） | high | 2.0 pt |
| M8 | 全量驗收與 Stage 1 回歸 | default | 0.6 pt |

**揭露的驗證邊界**：
- `openai_compatible` Adapter 只經本地 stub server 做契約測試。實際外部 LLM 供應商的部署連線未驗證，最終報告須明確區分兩者。
- 新檔的實際目錄名是依既有 Clean Architecture 分層推定的假設，Builder 動手前須先確認。
- 需要使用者提供 Stage 2 核准紀錄 `/Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/acceptance-approval-v1.md`。缺它時 M6、M7、M8 的 ac_trace 命令無法通過。

## 介面契約與共用規範

**11 個固定案例 ID 與需求對照**

| 案例 ID | 驗證範圍 | 負責里程碑 |
|---|---|---|
| `S2_S01_1` | Workspace Map（Seller/Builder/Operations 統計、Map/List 切換）、Plans 進度與待決數、To Answer、Quick Chat | M6 |
| `S2_S02_1` | Plan 三層訪談（Business→Product→Technical）、多選、Other、角色接力、結構化節點草稿與 Decisions Impact 預覽（`New`／`Stale`／`Unchanged` 節點與影響邊） | M6 |
| `S2_S02_2` | Group ACL 讀取 | M6 |
| `S2_S02_3` | Group 接力 | M6 |
| `S2_S02_4` | 撤權後重播 | M6 |
| `S2_S02_5` | 受限 Group 禁止發布 | M6 |
| `S2_S03_1` | 高風險三組 Gate 映射與 SoD | M6 |
| `S2_S04_1` | Operations 週報、一鍵開 Plan、跨 BU 403 | M6 |
| `S2_S06_1` | Docker Compose 套用 002、Stage 2 API 與 SPA 基礎入口（M6 驗 HTTP 200 與 API；M8 補驗 M7 新版前端建置後端到端畫面） | M6 |
| `S2_S05_1` | AllWill 深色 UI（Workspace 統計／Map-List、Plans、To Answer、Quick Chat）、Plan 訪談（多選／Other／角色接力）、Mindmap 渲染 `New`／`Stale`／`Unchanged`、Inline Gate 一鍵簽核 | M7 |
| `S2_S05_2` | 競態隔離 | M7 |

M6 獨占 9 個案例，M7 獨占 2 個，合計 11 個。M1 以 `grep -ohE 'S2_S[0-9]+_[0-9]+'` 去重後斷言計數 ≥ 11。

**高風險 Gate 映射表**（對齊 `policy/gate-signoff-matrix.yaml` 與 `decision.DefaultHighRiskNodeTypes`）

| 節點型別／操作 | Gate ID | 必要角色與人數 | 必要 Bindings |
|---|---|---|---|
| `promise`、`offer`、`segment`；非工程型別因 `active_paying_customers > 0` 升格（非 drop） | `promise_change` | `seller` 或 `bu_owner`（min 1，禁作者自簽） | `promise_version_digest`、`impact_graph_digest`、`why_context_snapshot` |
| `spec`、`api`、`database`、`integration`、`build` | `Gate1` | `builder` 或 `bu_owner`（min 1，禁作者自簽） | `spec_manifest`、`base_commit` |
| `active_paying_customers > 0` 之下架／刪除（`drop`） | `drop_paying_customer` | `seller`（mandatory）加 `bu_owner`（min 2，禁作者自簽） | `promise_version_digest`、`affected_paying_customer_count`（int）、`customer_migration_plan_digest`、`why_context_snapshot` |

M5 與 M6 都必須有三組映射斷言：
1. `promise` 必開 `promise_change`，絕非 `Gate1`。`builder` 無法簽核，非作者的 `seller` 或 `bu_owner` 可簽核。
2. `spec`、`api`、`database`、`integration`、`build` 必開 `Gate1`，且帶 `spec_manifest` 與 `base_commit`。
3. 付費客戶節點下架必開 `drop_paying_customer`，雙簽且必含 `seller`。

**Decisions Impact 預覽與 ApplyPlan 交易原子性契約**
- `planai.Consultant` 除產生三層訪談問題外，亦產生結構化 `NodeDraft`（含 `title`、`node_type`、`summary`、`why_context`、`target_node_id`、`impact_edges[]`）。
- `plan.Service.PreviewImpact(ctx, buID, planID)` 依 Group ACL 讀取 BU 現有 `decision_nodes` 與 `impact_edges`，比對草稿後將每個影響節點分類為 `New`（尚無既有節點）、`Stale`（既有節點已變更或上游異動）、`Unchanged`（無差異），由 `GET /api/v1/business-units/{bu_id}/plans/{plan_id}/impact-preview` 回傳 `{nodes, edges, summary:{new, stale, unchanged}}`。
- `ApplyPlan` 將所有節點寫入、影響邊建立、高風險 Gate 建立與 Plan 狀態更新包在**單一資料庫交易**內：任一步驟失敗即全部回滾（不留部分節點或孤兒 Gate），失敗後重試不得產生重複副作用。

**架構規範**
- `internal/domain` 只依賴標準庫與 go-ddd-core/domain。`internal/application` 不得依賴 `internal/adapters`。
- 新 handler 一律掛在 `humanControlPlaneMux`（`wire.go`）。
- 新增 ActionRule：`plan:read`、`plan:write`、`ops:feedback_read`、`ops:feedback_write`。皆為 `AllowAgent:false`、`ForbidPlatformAdmin:true`，寫入類 `ForbiddenRoles:[auditor]`。
- 寫入端點沿用 `serveIdempotentWrite`：先驗權與 BU+Group ACL，再查 `IdempotencyStore` 重播，未命中才執行交易內 `If-Match` 版本比對（不符回 409）。
- Group ACL 與受限發布防線：每個 Plan 綁定單一 `visibility_group`（必屬 `caller.Groups`，預設 `bu.VisibilityGroup`）；每次新增上下文從實際採用來源累積 `source_groups`；讀取／接力／寫入皆驗證 `visibility_group = ANY(permitted_groups) AND source_groups <@ permitted_groups`；`ApplyPlan` 若 `visibility_group != bu.VisibilityGroup` 或 `source_groups` 含受限群組，一律 Fail-Closed 回 403 `RESTRICTED_GROUP_PUBLISH_FORBIDDEN`（不寫入 `decision_nodes`）。
- 開發種子週報唯一入口為 `wire.go` 於 `APP_ENV=development` 呼叫 `SeedOperationsFeedback`（`002` 僅含 DDL，不含展示種子）。
- 錯誤維持 RFC 9457，不破壞 `/api/v1/*` 與 `/mcp` 六工具。
- 新檔每個 ≤ 700 行。

**前端規範**
- 沿用 `useAuthSession`、`useBusinessUnitResources`、`useAbortableAction` 的 epoch/abort 守衛。
- PAT 只存 React state，不寫 storage。
- 避免重複 `gate-card-${id}`，維持 58 個既有 `data-testid`。
- 不引入重量級圖表框架，Mindmap 用 SVG 或 CSS 自繪。
- 改前端後必跑 `npm run build`。

**紅燈命令**（M6、M7 逐字使用，不合併互斥旗標）
- M6：
  `mkdir -p .scratch/tmp && PYTHONDONTWRITEBYTECODE=1 TMPDIR="$PWD/.scratch/tmp" python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --red S2_S01_1 S2_S02_1 S2_S02_2 S2_S02_3 S2_S02_4 S2_S02_5 S2_S03_1 S2_S04_1 S2_S06_1 --spec docs/acceptance/stage2-allwill-workspace.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/acceptance-approval-v1.md --manifest docs/acceptance/stage2-allwill-workspace.tests.md --tests . --cmd "STAGE2_SCOPE=backend bash scripts/run-stage2-acceptance.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/red-m6.md && rm -rf .scratch/tmp`
- M7：
  `mkdir -p .scratch/tmp && PYTHONDONTWRITEBYTECODE=1 TMPDIR="$PWD/.scratch/tmp" python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --red S2_S05_1 S2_S05_2 --spec docs/acceptance/stage2-allwill-workspace.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/acceptance-approval-v1.md --manifest docs/acceptance/stage2-allwill-workspace.tests.md --tests . --cmd "STAGE2_SCOPE=frontend bash scripts/run-stage2-acceptance.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/red-m7.md && rm -rf .scratch/tmp`

## 里程碑清單

### M1: 驗收規格、案例清單與 migration loader

- **目標**：建立 Stage 2 的 BDD 規格、測試對照表與驗收腳本，並把 migration loader 改為掃描式，讓 002 能被套用。
- **前置依賴**：無
- **子任務**：
  1. 撰寫 `docs/acceptance/stage2-allwill-workspace.md`，列 11 個案例 ID 與 Given/When/Then，對齊上方需求對照表。
  2. 撰寫 `docs/acceptance/stage2-allwill-workspace.tests.md`，列案例到測試檔與測試名稱的對照。
  3. 新增 `scripts/run-stage2-acceptance.sh`，支援 `STAGE2_SCOPE=backend|frontend`，輸出 JUnit 到傳入目錄。
  4. 改寫 `backend/migrations/migrations.go`：掃描 `*.up.sql`，依字典序執行，保留 001 行為不變。
  5. 新增 `backend/migrations/migrations_test.go`：驗證排序、冪等重跑、001 位元不變。
- **允許修改檔案**：
  - `docs/acceptance/stage2-allwill-workspace.md`
  - `docs/acceptance/stage2-allwill-workspace.tests.md`
  - `scripts/run-stage2-acceptance.sh`
  - `backend/migrations/migrations.go`
  - `backend/migrations/migrations_test.go`
- **禁止修改檔案**：
  - `backend/migrations/001_stage1_mvp.up.sql`
  - `docs/acceptance/stage1-mvp.md`
  - `docs/acceptance/stage1-mvp.tests.md`
  - `scripts/run-acceptance-tests.sh`
  - `policy/gate-signoff-matrix.yaml`
- **建議 Builder Tier**：`default`
- **自動化驗收指令**：
  `grep -ohE 'S2_S[0-9]+_[0-9]+' docs/acceptance/stage2-allwill-workspace.md | sort -u | wc -l | awk '{exit ($1>=11)?0:1}' && (cd backend && go test -race -count=1 ./migrations/...) && bash -n scripts/run-stage2-acceptance.sh && git diff --quiet -- backend/migrations/001_stage1_mvp.up.sql`
- **對應驗收標準**：AC-1（002 增量、不改 001）、AC-5（規格可追溯）

### M2: Plan 與 OpsFeedback Domain、002 migration

- **目標**：以 DDD 建立 Plan（含三層訪談、Group、接力、版本）與 OpsFeedback 的領域模型與不變條件，並提供全冪等的 002 migration。
- **前置依賴**：M1
- **子任務**：
  1. 新增 `backend/internal/domain/plan`：Plan 聚合、三層訪談狀態（Business→Product→Technical）、Question/Answer（多選與 Other）、`NodeDraft`／`ImpactClassification`（`New`／`Stale`／`Unchanged`）／`ImpactPreview` 值物件、Group 與角色接力、受限 Group 發布禁止的不變條件。
  2. 新增 `backend/internal/domain/opsfeedback`：週報、回饋項、一鍵開 Plan 的值物件。
  3. 新增 `backend/migrations/002_stage2_allwill_workspace.up.sql`：所有 DDL 使用 `IF NOT EXISTS`，含 plans、plan_questions、plan_groups、ops_feedback 與種子週報所需表。
  4. 撰寫 domain 單元測試，涵蓋狀態轉換與不變條件，且 domain 套件僅允許 import Go stdlib、`github.com/slam0504/go-ddd-core/domain` 與同專案 `internal/domain`。
- **允許修改檔案**：
  - `backend/internal/domain/plan`
  - `backend/internal/domain/opsfeedback`
  - `backend/migrations/002_stage2_allwill_workspace.up.sql`
- **禁止修改檔案**：
  - `backend/migrations/001_stage1_mvp.up.sql`
  - `backend/migrations/migrations.go`
  - `backend/internal/domain/decision`
  - `backend/internal/domain/gate`
  - `backend/internal/domain/agent`
  - `backend/internal/domain/collab`
  - `backend/internal/domain/identity`
- **建議 Builder Tier**：`high`
- **自動化驗收指令**：
  `(cd backend && go vet ./internal/domain/... && go test -race -count=1 ./internal/domain/plan/... ./internal/domain/opsfeedback/... ./migrations/... && go list -f '{{range .Imports}}{{println .}}{{end}}' ./internal/domain/plan/... ./internal/domain/opsfeedback/... | awk 'index($0,".")>0 && $0 !~ "^github\\.com/slam0504/go-ddd-core/domain(/|$)" && $0 !~ "^github\\.com/slam0504/ai-sdlc-team-platform/backend/internal/domain(/|$)" {print "FORBIDDEN_DOMAIN_IMPORT:", $0; exit 1}') && find backend/internal/domain/plan backend/internal/domain/opsfeedback backend/migrations \( -name '*.go' -o -name '002_*.sql' \) | xargs wc -l | awk '$2!="total" && $1>700 {print "FILE_TOO_LONG:", $0; exit 1}'`
- **對應驗收標準**：AC-1（架構合規、新檔 ≤ 700 行、002 增量）、AC-2

### M3: Plan/Clarify Port、雙模式 AI Adapter 與 Application

- **目標**：定義 Plan AI Port，實作 `mock` 與 `openai_compatible` 兩種 Adapter，並建立 Plan/Clarify 應用服務。
- **前置依賴**：M2
- **子任務**：
  1. 新增 `backend/internal/ports/planai`：產生訪談問題、整理答案與產出結構化 `NodeDraft`（含影響邊）的介面，不含供應商細節。
  2. 新增 `backend/internal/adapters/planai`：`mock`（決定性問題與結構化 `NodeDraft` 輸出）與 `openai_compatible`（HTTP 呼叫，可設 base URL 與金鑰環境變數）。
  3. `openai_compatible` 以本地 stub server 做契約測試，涵蓋成功、逾時、非 2xx、格式錯誤；任何失敗皆 Fail-Closed，不放行。
  4. 新增 `backend/internal/application/plan/service.go`：建立 Plan、三層訪談推進、多選與 Other、角色接力、Group ACL 讀取、撤權重播，以及 `PreviewImpact`（輸出節點、影響邊與 `New`／`Stale`／`Unchanged` 三分類，附單元測試）。
  5. 沿用 `collab.Service` 的 provider 解析與 `index.SearchPermitted` 模式，確保先查權限再取內容。
- **允許修改檔案**：
  - `backend/internal/ports/planai`
  - `backend/internal/ports/planstore`
  - `backend/internal/adapters/planai`
  - `backend/internal/adapters/postgres/plan_repo.go`
  - `backend/internal/adapters/postgres/plan_repo_test.go`
  - `backend/internal/application/plan/service.go`
  - `backend/internal/application/plan/service_test.go`
- **禁止修改檔案**：
  - `backend/internal/domain/plan`
  - `backend/internal/domain/opsfeedback`
  - `backend/internal/application/collab`
  - `backend/internal/application/plan/apply.go`
  - `backend/internal/application/plan/gate_mapping.go`
  - `backend/migrations`
- **建議 Builder Tier**：`high`
- **自動化驗收指令**：
  `(cd backend && go vet ./internal/ports/... ./internal/adapters/planai/... ./internal/application/plan/... && go test -race -count=1 ./internal/adapters/planai/... ./internal/application/plan/... && go list -f '{{range .Imports}}{{println .}}{{end}}' ./internal/application/plan/... | awk '/internal\/adapters|go-ddd-adapters|jackc\/pgx/ {print "FORBIDDEN_APP_IMPORT:", $0; exit 1}')`
- **對應驗收標準**：AC-2（Plan/Clarify、雙模式 AI、`-race`）、AC-1

### M4: Operations Feedback Port、Postgres Adapter 與種子

- **目標**：提供 Operations 週報的 Port、PostgreSQL 預設實作、種子週報，以及「一鍵從回饋發起 Plan」的應用服務與跨 BU 隔離。
- **前置依賴**：M3
- **子任務**：
  1. 新增 `backend/internal/ports/opsfeedback`：讀取週報、依回饋建立 Plan 的介面。
  2. 新增 `backend/internal/adapters/opsfeedback`：postgres 實作與冪等種子（重跑不重複）。
  3. 新增 `backend/internal/application/ops`：以 BU 範圍過濾，跨 BU 讀取一律回傳可映射為 403 的領域錯誤；並以記憶體 fake `opsfeedback` Port 撰寫可抽換性單元測試（不依賴 Postgres 即可替換實作）。
  4. 一鍵開 Plan 呼叫 Plan 應用服務，並帶入回饋來源引用。
- **允許修改檔案**：
  - `backend/internal/ports/opsfeedback`
  - `backend/internal/adapters/opsfeedback`
  - `backend/internal/application/ops`
- **禁止修改檔案**：
  - `backend/internal/application/plan`
  - `backend/internal/ports/planai`
  - `backend/internal/adapters/planai`
  - `backend/internal/domain/opsfeedback`
  - `backend/migrations`
- **建議 Builder Tier**：`default`
- **自動化驗收指令**：
  `(cd backend && go vet ./internal/ports/opsfeedback/... ./internal/adapters/opsfeedback/... ./internal/application/ops/... && go test -race -count=1 ./internal/adapters/opsfeedback/... ./internal/application/ops/... && go list -f '{{range .Imports}}{{println .}}{{end}}' ./internal/application/ops/... | awk '/internal\/adapters|go-ddd-adapters|jackc\/pgx/ {print "FORBIDDEN_APP_IMPORT:", $0; exit 1}')`
- **對應驗收標準**：AC-3（Port、Postgres、種子、跨 BU 403）、AC-1

### M5: 高風險套用、Gate 映射與 SoD（獨立高風險）

- **目標**：Plan 套用時依節點型別開出正確的 Gate，並落實職責分離與受限 Group 發布防線。這是獨立的高風險里程碑。
- **前置依賴**：M3（與 M4 平行）
- **子任務**：
  1. 新增 `backend/internal/application/plan/apply.go`：套用 Plan 時於單一資料庫交易內原子完成多節點寫入、影響邊建立、Gate 建立與 Plan 狀態更新（任一步失敗即全筆回滾）；呼叫 `decision.ComputeRiskTier`，低風險走 `ConfirmLowRiskTx`，高風險開 Gate。
  2. 新增 `backend/internal/application/plan/gate_mapping.go`：實作上方宣告式映射表，含各 Gate 的必要 bindings。
  3. 新增 `backend/internal/adapters/authz/stage2_action_rules.go`：註冊 `plan:read/write`、`ops:feedback_read/write` ActionRule。
  4. 測試三組映射斷言：
     - `promise` 開 `promise_change`，不是 `Gate1`；`builder` 簽核被拒，非作者的 `seller` 或 `bu_owner` 可簽。
     - `spec/api/database/integration/build` 開 `Gate1`，且帶 `spec_manifest` 與 `base_commit`。
     - 付費客戶下架開 `drop_paying_customer`，雙簽且必含 `seller`，`affected_paying_customer_count` 為 int。
  5. 測試作者自簽被拒、受限 Group 禁止發布、缺 binding 時 Fail-Closed，以及交易中途失敗時全筆回滾與重試無重複副作用。
- **允許修改檔案**：
  - `backend/internal/application/plan/apply.go`
  - `backend/internal/application/plan/apply_test.go`
  - `backend/internal/application/plan/gate_mapping.go`
  - `backend/internal/application/plan/gate_mapping_test.go`
  - `backend/internal/adapters/authz/stage2_action_rules.go`
  - `backend/internal/adapters/authz/stage2_action_rules_test.go`
- **禁止修改檔案**：
  - `backend/internal/application/plan/service.go`
  - `backend/internal/domain/decision`
  - `backend/internal/domain/gate`
  - `policy/gate-signoff-matrix.yaml`
  - `backend/migrations`
- **建議 Builder Tier**：`high`
- **自動化驗收指令**：
  `(cd backend && go vet ./internal/application/plan/... ./internal/adapters/authz/... && go test -race -count=1 -run 'Mapping|Apply|SoD|Restricted' ./internal/application/plan/... ./internal/adapters/authz/... && go test -race -count=1 ./internal/domain/...) && git diff --quiet -- policy/gate-signoff-matrix.yaml`
- **對應驗收標準**：AC-2、AC-1（Fail-Closed 與 SoD 不退化）

### M6: HTTP 整合與後端 E2E（先紅後綠）

- **目標**：把 Plan、Clarify、Ops、Inline Gate 端點接上 `humanControlPlaneMux`，並以後端 E2E 驗證 9 個案例。先取得紅燈證據，再實作到綠燈。
- **前置依賴**：M4、M5
- **子任務**：
  1. 先寫 `backend/internal/e2e/stage2_workspace_test.go` 與 `stage2_docker_compose_test.go`，執行下方紅燈命令並留存 `red-m6.md`，確認失敗原因是尚未實作而非測試錯誤。
  2. 新增 `backend/internal/adapters/httpapi/stage2_*_handlers.go` 與 `stage2_routes.go`，掛入 `backend/cmd/server/wire.go`（含 `GET /api/v1/business-units/{bu_id}/plans/{plan_id}/impact-preview` 預覽端點與開發模式種子 `SeedOperationsFeedback`）；寫入端點走 `serveIdempotentWrite`，錯誤維持 RFC 9457。
  3. 涵蓋案例：`S2_S01_1`、`S2_S02_1`~`S2_S02_5`、`S2_S03_1`、`S2_S04_1`、`S2_S06_1`。其中 `S2_S02_1` 必驗結構化節點草稿與 Impact 預覽 API 回傳 `New`／`Stale`／`Unchanged` 節點與影響邊；`S2_S06_1` 在 M6 驗證 Compose 002 migration、Stage 2 API 與 SPA 基礎入口 HTTP 200（新版畫面於 M7 實作、M8 補驗端到端）。
  4. `S2_S03_1` 含三組映射 HTTP 斷言（`promise_change`／`Gate1`／`drop_paying_customer`）與 SoD。
  5. `S2_S04_1` 含跨 BU 403；auditor 寫入白名單仍只有 `POST /api/v1/collab/ask`。
  6. 實作完成後重跑，轉為綠燈。
- **允許修改檔案**：
  - `backend/internal/adapters/httpapi/stage2_routes.go`
  - `backend/internal/adapters/httpapi/stage2_plan_handlers.go`
  - `backend/internal/adapters/httpapi/stage2_ops_handlers.go`
  - `backend/internal/adapters/httpapi/stage2_gate_handlers.go`
  - `backend/cmd/server/wire.go`
  - `backend/internal/e2e/stage2_workspace_test.go`
  - `backend/internal/e2e/stage2_docker_compose_test.go`
- **禁止修改檔案**：
  - `backend/internal/application/plan`
  - `backend/internal/application/ops`
  - `backend/internal/domain`
  - `backend/migrations`
  - `frontend/src`
- **建議 Builder Tier**：`high`
- **自動化驗收指令**：
  - 紅燈（實作前）：
    `mkdir -p .scratch/tmp && PYTHONDONTWRITEBYTECODE=1 TMPDIR="$PWD/.scratch/tmp" python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --red S2_S01_1 S2_S02_1 S2_S02_2 S2_S02_3 S2_S02_4 S2_S02_5 S2_S03_1 S2_S04_1 S2_S06_1 --spec docs/acceptance/stage2-allwill-workspace.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/acceptance-approval-v1.md --manifest docs/acceptance/stage2-allwill-workspace.tests.md --tests . --cmd "STAGE2_SCOPE=backend bash scripts/run-stage2-acceptance.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/red-m6.md && rm -rf .scratch/tmp`
  - 綠燈（實作後）：
    `mkdir -p .scratch/tmp .scratch/junit-m6 && (cd backend && go vet ./... && go test -race -count=1 ./internal/adapters/httpapi/... ./internal/e2e/...) && TMPDIR="$PWD/.scratch/tmp" STAGE2_SCOPE=backend bash scripts/run-stage2-acceptance.sh .scratch/junit-m6 && rm -rf .scratch/tmp`
- **對應驗收標準**：AC-2、AC-3、AC-6

### M7: AllWill 前端工作空間（先紅後綠）

- **目標**：實作深色 AllWill 工作空間 UI、Workspace Map、三欄 Plan/Clarify、Mindmap、Inline Gate 一鍵簽核，並驗證競態隔離，且不破壞 Stage 1 前端。
- **前置依賴**：M6
- **子任務**：
  1. 先寫 `frontend/e2e/stage2-workspace.spec.ts`（案例 `S2_S05_1`、`S2_S05_2`），其中 `S2_S05_1` 必含瀏覽器斷言：Workspace 統計／Map-List 切換、Plans、To Answer、Quick Chat、三欄訪談（多選／Other／角色接力）、Mindmap 渲染 `New`／`Stale`／`Unchanged` 影響節點與邊、Inline Gate 一鍵簽核；執行下方紅燈命令並留存 `red-m7.md`。
  2. 新增 `frontend/src/stage2/`：WorkspaceShell、WorkspaceMap、PlanWorkbench、Mindmap、InlineGateCard、ToAnswerView、QuickChatView、OpsFeedbackPanel、`api.ts`、`stage2.css`。
  3. 修改 `frontend/src/App.tsx` 接入入口，既有 `data-testid` 與 `.checkbox-grid` 不動。
  4. PAT 只存 React state；請求用 `useAbortableAction` 守衛，避免切換 BU 或登出後的舊回應覆寫狀態。
  5. 實作完成後重跑，轉為綠燈。
- **允許修改檔案**：
  - `frontend/src/stage2`
  - `frontend/src/App.tsx`
  - `frontend/e2e/stage2-workspace.spec.ts`
- **禁止修改檔案**：
  - `frontend/e2e/race-isolation.spec.ts`
  - `frontend/src/hooks`
  - `backend`
  - `docs/acceptance/stage2-allwill-workspace.md`
- **建議 Builder Tier**：`high`
- **自動化驗收指令**：
  - 紅燈（實作前）：
    `mkdir -p .scratch/tmp && PYTHONDONTWRITEBYTECODE=1 TMPDIR="$PWD/.scratch/tmp" python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --red S2_S05_1 S2_S05_2 --spec docs/acceptance/stage2-allwill-workspace.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/acceptance-approval-v1.md --manifest docs/acceptance/stage2-allwill-workspace.tests.md --tests . --cmd "STAGE2_SCOPE=frontend bash scripts/run-stage2-acceptance.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/red-m7.md && rm -rf .scratch/tmp`
  - 綠燈（實作後）：
    `(cd frontend && npm run typecheck && npm run build && npm run test:e2e)`
- **對應驗收標準**：AC-4（前端 typecheck/build/e2e 零破壞）

### M8: 全量驗收與 Stage 1 回歸

- **目標**：以 6 條獨立 `ac_trace.py` 命令加上後端與前端全量驗證，確認 Stage 2 完整且 Stage 1 零回歸。
- **前置依賴**：M7
- **子任務**：
  1. Stage 2：依序執行 `--verify-chain`、`--coverage-only`、`--run`（`--run` 帶 `--red-evidence red-m6.md` 與 `--red-evidence red-m7.md`）。
  2. Stage 1：依序執行 `--verify-chain`、`--coverage-only`、`--run --regression`（輸入為 `docs/acceptance/stage1-mvp.md`、`.tests.md`、approval `.../stage1-mvp/acceptance-approval-v1.md`，`--cmd "bash scripts/run-acceptance-tests.sh {junit_dir}"`）。
  3. 執行 `bash scripts/verify-phase.sh`（gofmt／vet／Go 測試）、全量 AC-1 架構依賴檢查（`go list` 驗證 Domain 僅依賴 stdlib 與 `go-ddd-core/domain`、Application 不依賴 adapters/pgx）、全部 Stage 2 新檔 `≤ 700` 行檢查、`go test -race ./internal/e2e/...`（含對 M7 建置後新版 SPA 的 Compose 端到端重跑）與前端三連（`typecheck`、`build`、`test:e2e`）。
  4. 產出最終報告，明確區分「`openai_compatible` 經本地 stub 契約測試通過」與「未驗證實際外部 LLM 供應商連線」。
- **允許修改檔案**：
  - `docs/acceptance/stage2-allwill-workspace.report.md`
- **禁止修改檔案**：
  - `backend`
  - `frontend`
  - `scripts`
  - `policy`
  - `docs/acceptance/stage2-allwill-workspace.md`
  - `docs/acceptance/stage2-allwill-workspace.tests.md`
- **建議 Builder Tier**：`default`
- **自動化驗收指令**：
  `mkdir -p .scratch/tmp && bash scripts/verify-phase.sh && (cd backend && go list -f '{{range .Imports}}{{println .}}{{end}}' ./internal/domain/plan/... ./internal/domain/opsfeedback/... | awk 'index($0,".")>0 && $0 !~ "^github\\.com/slam0504/go-ddd-core/domain(/|$)" && $0 !~ "^github\\.com/slam0504/ai-sdlc-team-platform/backend/internal/domain(/|$)" {print "FORBIDDEN_DOMAIN_IMPORT:", $0; exit 1}' && go list -f '{{range .Imports}}{{println .}}{{end}}' ./internal/application/plan/... ./internal/application/ops/... | awk '/internal\/adapters|go-ddd-adapters|jackc\/pgx/ {print "FORBIDDEN_APP_IMPORT:", $0; exit 1}') && (find backend/internal/domain/plan backend/internal/domain/opsfeedback backend/internal/ports/planai backend/internal/ports/planstore backend/internal/ports/opsfeedback backend/internal/adapters/planai backend/internal/adapters/opsfeedback backend/internal/application/plan backend/internal/application/ops frontend/src/stage2 -type f \( -name '*.go' -o -name '*.ts' -o -name '*.tsx' -o -name '*.css' \) && ls backend/migrations/002_*.sql backend/internal/adapters/postgres/plan_repo*.go backend/internal/adapters/authz/stage2_*.go backend/internal/adapters/httpapi/stage2_*.go backend/internal/e2e/stage2_*.go frontend/e2e/stage2-*.ts scripts/run-stage2-acceptance.sh) | xargs wc -l | awk '$2!="total" && $1>700 {print "FILE_TOO_LONG:", $0; exit 1}' && (cd frontend && npm run typecheck && npm run build && npm run test:e2e) && (cd backend && go test -race -count=1 ./internal/e2e/...) && PYTHONDONTWRITEBYTECODE=1 TMPDIR="$PWD/.scratch/tmp" python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --verify-chain /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/acceptance-approval-v1.md && PYTHONDONTWRITEBYTECODE=1 TMPDIR="$PWD/.scratch/tmp" python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --coverage-only --spec docs/acceptance/stage2-allwill-workspace.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/acceptance-approval-v1.md --manifest docs/acceptance/stage2-allwill-workspace.tests.md --tests . && PYTHONDONTWRITEBYTECODE=1 TMPDIR="$PWD/.scratch/tmp" python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --spec docs/acceptance/stage2-allwill-workspace.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/acceptance-approval-v1.md --manifest docs/acceptance/stage2-allwill-workspace.tests.md --tests . --cmd "bash scripts/run-stage2-acceptance.sh {junit_dir}" --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/red-m6.md --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/red-m7.md --report .scratch/stage2-ac-trace.md && PYTHONDONTWRITEBYTECODE=1 TMPDIR="$PWD/.scratch/tmp" python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --verify-chain /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md && PYTHONDONTWRITEBYTECODE=1 TMPDIR="$PWD/.scratch/tmp" python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --coverage-only --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests . && PYTHONDONTWRITEBYTECODE=1 TMPDIR="$PWD/.scratch/tmp" python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --regression --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests . --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report .scratch/ac-trace-regression.md && rm -rf .scratch/tmp`
- **對應驗收標準**：AC-1、AC-2、AC-3、AC-4、AC-5、AC-6

## 平行工作軌與風險控管

**平行工作軌**
- 軌 A：M1 → M2 → M3，序列執行，後面所有工作都依賴它。
- 軌 B：M3 完成後，M4（Ops）與 M5（高風險 Gate 映射）可平行，兩者檔案邊界不重疊。
- 軌 C：M6 → M7 → M8，序列執行。M7 需 M6 的 API 契約穩定。

**風險與對策**

| 風險 | 對策 |
|---|---|
| migration loader 改動影響 Stage 1 | M1 測試驗證 001 位元不變與冪等重跑；002 全用 `IF NOT EXISTS` |
| 高風險型別誤映射（例如 `promise` 開成 `Gate1`） | M5 與 M6 各自有三組映射斷言，對齊 `gate-signoff-matrix.yaml` |
| `openai_compatible` 在真實環境行為與 stub 不同 | 契約測試涵蓋失敗模式且 Fail-Closed；最終報告明列「未驗證外部供應商」 |
| 前端競態（切換 BU 或登出後舊回應覆寫） | 沿用 `useAbortableAction` epoch/abort；`S2_S05_2` 專測；既有 `race-isolation.spec.ts` 不得修改 |
| Stage 1 回歸 | M8 跑 Stage 1 `--run --regression`，並維持 58 個 `data-testid` 與 19 條 BDD |
| 缺 Stage 2 核准紀錄導致 ac_trace 無法執行 | 需使用者在 M6 前提供 `acceptance-approval-v1.md` |
| 新檔過長或架構依賴違規 | M2、M3、M4、M8 皆以 `go list` 自動化驗證 Domain／Application 依賴限制；M2 與 M8 以明確 `wc -l ≤ 700` 指令掃描全部 Stage 2 新檔（不依賴 `verify-phase.sh`，該腳本僅執行 gofmt／vet／Go 測試） |

**待使用者決定或提供**：Stage 2 核准紀錄路徑內容；若實際目錄名或 ac_trace 旗標與假設不符，由 Builder 動手前回報修正。

**限制說明**：本次 Write 與 ExitPlanMode 皆被停用，計畫檔未寫入，規劃書直接輸出於此。

Need-Clarification: no
