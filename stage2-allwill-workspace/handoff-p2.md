# 交接紀錄：stage2-allwill-workspace-p2

- **一句話結論**：通過，已完成 M2 第 2 輪修正（解除 B1/B2 與兩項建議：訪談問題狀態/層級/答案一致性、原子批次寫入、`TargetRole` 對齊、`plan_groups`/`ops_feedback` 表與複合外鍵）並推送（最新 SHA：`0c459733b6d18555d25af4a7e075dd7b47827935`）。
- **關鍵事實（最多 5 行）**：
  1. 已新增 `backend/internal/domain/plan`（`types.go`、`aggregate.go`、`plan_test.go`），實作三層訪談聚合、嚴格子集合 Group ACL（`<@`）、受限群組發布禁止（`ErrRestrictedGroupPublishForbidden`）、多選/Other/跨角色接力、`NodeDraft` 語意驗證與 `ImpactPreview`（`New`/`Stale`/`Unchanged`）；第 2 輪修正強化 `normalizeQuestion` 拒收 `QuestionAnswered` 及非業務 `TargetRole`、`AddQuestions` 拒收過去層級問題、批次操作全驗證後原子套用，以及 `AdvanceLayerAt` 同步核對 `p.Answers` 有效答案。
  2. 已新增 `backend/internal/domain/opsfeedback`（`types.go`、`opsfeedback_test.go`），實作 `FeedbackItem`、`WeeklyReport` 不變條件（含跨 BU 項目隔離）與 `BuildPlanSeed()`。
  3. 已新增 `backend/migrations/002_stage2_allwill_workspace.up.sql`（純 DDL 全 `IF NOT EXISTS`，無種子 INSERT），對齊 `001_stage1_mvp.up.sql` 之 `business_units_projection(bu_id TEXT)` 建立 `plans`、`plan_groups`、`plan_questions`、`plan_answers`、`plan_node_drafts`、`ops_feedback_reports` 與 `ops_feedback`，並補齊 `(plan_id, question_id)` 與 `(report_id, bu_id)` 複合外鍵約束。
  4. 全部 M2 自動化驗收指令（`go vet ./internal/domain/...`、`go test -race -count=1 ./internal/domain/plan/... ./internal/domain/opsfeedback/... ./migrations/...`、`go list` Domain import 白名單、`wc -l <= 700`、`001` diff）於 SHA `0c459733b6d18555d25af4a7e075dd7b47827935` 皆 exit 0；所有目標檔案行數介於 183–662 行。
  5. 禁止修改檔案（`001_stage1_mvp.up.sql`、`migrations.go`、既有 `decision`/`gate`/`agent`/`collab`/`identity` domain）皆未更動，工作目錄乾淨。

- **目前狀態**：待審查（分支：`feat/stage2-allwill-workspace-p2`，最新 SHA：`0c459733b6d18555d25af4a7e075dd7b47827935`）
- **基準起點**：`1e8b49aaed33d0160eab8adc5792561c9eaedb50`
- **相關連結**：規劃書 `docs/plan/stage2-allwill-workspace-plan.md`（`stage2-allwill-workspace-plan-v1`）｜票單 `stage2-allwill-workspace-plan-v1` ｜審查／免審紀錄 待整合者派審

## 1. 已做的決定
- **BU FK 對齊 `business_units_projection(bu_id)`**：`001_stage1_mvp.up.sql` 中 BU 表實名為 `business_units_projection`（PK `bu_id TEXT`），故 `plans`、`ops_feedback_reports` 與 `ops_feedback_items` 的 `bu_id` 皆設為 `TEXT NOT NULL REFERENCES business_units_projection (bu_id) ON DELETE RESTRICT`。
- **`source_groups` 採 `TEXT[]` 與 GIN 索引**：對齊規劃書 `<@` 嚴格子集合語意，於 `plans` 採用 `source_groups TEXT[] NOT NULL DEFAULT '{}'` 搭配 GIN 索引；Domain `CheckGroupAccess` 採 exact token 比對（不 trim 空白填充群組名），對齊 `collab.NewACLScope`。
- **OpsFeedback 雙表結構與複合外鍵**：除 `ops_feedback_reports` 外同步建立 `ops_feedback`（`IF NOT EXISTS`），供 M4 獨立更新回饋項目狀態（`open` → `planned`）與關聯 `linked_plan_id`，並以 `(report_id, bu_id)` 複合外鍵約束同 BU 一致性；另補齊正規化 `plan_groups` 表（`relation IN ('visibility', 'source')`）及 `plan_answers(plan_id, question_id)` 複合外鍵。
- **`Plan` 使用 `ddd.RuleViolation` 哨兵錯誤**：`ErrRestrictedGroupPublishForbidden`（code `RESTRICTED_GROUP_PUBLISH_FORBIDDEN`）與 `ErrGroupAccessDenied`（code `PLAN_GROUP_ACCESS_DENIED`）定義為 `*ddd.RuleViolation`，兼具 `errors.Is` 與 `errors.As` 可測性，且完全不引入 `errorsx` 以符合 Domain 嚴格 import 限制。

## 2. 已驗證／未驗證
- **已驗證（第 2 輪，SHA `0c459733b6d18555d25af4a7e075dd7b47827935`）**：
  - `(cd backend && DATABASE_URL="postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable" go vet ./internal/domain/... && DATABASE_URL="postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable" go test -race -count=1 ./internal/domain/plan/... ./internal/domain/opsfeedback/... ./migrations/...)` → exit 0（`plan` 7 tests、`opsfeedback` 2 tests、`migrations` 4 tests，含 Postgres 雙次 `ApplyAll` 冪等驗證）
  - `(cd backend && go list -f '{{range .Imports}}{{println .}}{{end}}' ./internal/domain/plan/... ./internal/domain/opsfeedback/... | awk ...)` → exit 0（僅含 stdlib、`go-ddd-core/domain` 與同專案 `internal/domain/...`）
  - `find backend/internal/domain/plan backend/internal/domain/opsfeedback backend/migrations \( -name '*.go' -o -name '002_*.sql' \) | xargs wc -l` → exit 0（最大目標檔 662 行 ≤ 700）
  - `git diff --quiet -- backend/migrations/001_stage1_mvp.up.sql` → exit 0
  - `(cd backend && go test -race -count=1 ./internal/domain/...)` → exit 0（全 domain 套件通過）
- **未驗證**：
  - M3/M4/M5/M6 整合路徑（Repository SQL 實作、HTTP 403/409 映射與 E2E）→ 待後續里程碑實作後驗證。

## 3. 下一步
1. 整合者派獨立唯讀審查者複審 `feat/stage2-allwill-workspace-p2`（`0c459733b6d18555d25af4a7e075dd7b47827935`）。
2. 審查通過並整合至整合分支後，啟動 M3（`planai` Port/Adapter 與 `application/plan/service.go`）。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 本機測試 PostgreSQL 連線字串預設為 `DATABASE_URL=postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable`。
