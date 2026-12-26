自測通過

# 交接紀錄：stage2-allwill-workspace-p4

- **一句話結論**：自測通過，已完成 M4 R2 修正（原子保留種子回饋狀態、`planServiceCreator` 真實串接轉接器與回歸測試）並推送至 `feat/stage2-allwill-workspace-p4`（最新 SHA：`7290fcf99423a4a0acd01ce7f03d787d7410dec2`）。
- **關鍵事實（最多 5 行）**：
  1. 原子保留回饋狀態（解除 `review-p4-r1` 阻塞）：`postgres_repo.go` 的 `UpsertWeeklyReport` 於 `ON CONFLICT (feedback_id) DO UPDATE` 原子保留 `status = ops_feedback.status` 與 `linked_plan_id = ops_feedback.linked_plan_id`；`seed.go` 移除先讀後覆寫狀態合併，改僅檢查週報撞週。
  2. 真實 `plan.Service` 轉接器（解除 `audit-m4-r1` 阻塞）：新增 `backend/internal/application/ops/plan_adapter.go`（`NewPlanServiceCreator(*planapp.Service)`），將 `opsfeedback.CreatePlanInput` 映射為 `planapp.CreatePlanCommand` 並傳遞 `SourceFeedbackID`、`WhyContext` 與 `VisibilityGroup`。
  3. 補齊回歸與串接測試：`postgres_repo_test.go` 新增可控交錯／併發種子保留測試並強化 `RepeatableRead` 快照一致性檢查（全數檢查寫入錯誤）；`service_test.go` 新增 `MarkFeedbackLinkedToPlan` 失敗測試與注入真實 `*planapp.Service` 的 `TestService_IntegrationWithPlanService`。
  4. M6 共同交易前提：`StartPlanFromFeedback` 內先呼叫 `plan.Service.CreatePlan` 再呼叫 `MarkFeedbackLinkedToPlan`，兩者均透過 `pgxdb.TxFromContext` 加入外層 `serveIdempotentWrite`／`txMgr.WithinTx` 共用交易；無外層交易時後者失敗不會自動回退已提交的 Plan，M6 接線須於 `serveIdempotentWrite` 共用交易內執行並驗證連結失敗時整筆回退。
  5. M4 全部自動化驗收指令（`go vet`、`go test -race -count=1`、`go list` import 檢查、`wc -l <= 700`）皆 exit 0，工作目錄乾淨，禁止修改檔案未更動。

- **目前狀態**：待審查（分支：`feat/stage2-allwill-workspace-p4`，最新 SHA：`7290fcf99423a4a0acd01ce7f03d787d7410dec2`）
- **基準起點**：`194b346dba4524d8c3dad6d67334d3ba6ccfd978`
- **相關連結**：規劃書 `docs/plan/stage2-allwill-workspace-plan.md`（`stage2-allwill-workspace-plan-v1`）｜票單 `stage2-allwill-workspace-plan-v1` ｜審查／免審紀錄 待整合者派審

## 1. 已做的決定
- **`PlanCreator` 小介面與 `planServiceCreator` 轉接器**：`ports/opsfeedback` 定義 `PlanCreator.CreatePlan(ctx, CreatePlanInput) (*plan.Plan, error)` 解耦 `application/ops` 核心編排與具體 Plan 實作；`application/ops/plan_adapter.go` 提供 `NewPlanServiceCreator(*plan.Service)` 作為正式轉接器（將 `SourceFeedbackID`、`WhyContext` 與 `VisibilityGroup` 映射至 `plan.CreatePlanCommand`），供 M6 在 `wire.go` 注入。
- **複合外鍵與 SQL 原子狀態保留策略**：`postgres_repo.go` 依 `002_stage2_allwill_workspace.up.sql` 的 `(report_id, bu_id)` 複合外鍵在單一交易內以 `ON CONFLICT (report_id)` 與 `ON CONFLICT (feedback_id)` 帶 `bu_id` 條件原子 upsert（`RowsAffected == 0` 時報跨 BU 衝突而不覆寫），並於衝突更新時固定保留 `status = ops_feedback.status` 與 `linked_plan_id = ops_feedback.linked_plan_id`；`SeedOperationsFeedback` 不再先讀後寫狀態，避免交錯或併發寫入將 `planned` 覆寫回 `open`。
- **共同交易前提（M6 `serveIdempotentWrite`）**：`ops.Service.StartPlanFromFeedback` 依序呼叫 `s.plans.CreatePlan` 與 `s.repo.MarkFeedbackLinkedToPlan`。`plan.Service.CreatePlan` 與 `opsfeedback.PostgresRepository` 皆以 `pgxdb.TxFromContext` 參與外層交易；若於無外層交易環境單獨呼叫且連結失敗，Plan 建立已先行提交不會自動回退。M6 串接 HTTP POST 寫入端點時必須透過 `serveIdempotentWrite`（`txMgr.WithinTx`）包裝共用交易，並於整合測試驗證連結失敗時整筆交易回退 Plan 建立。
- **Fail-Closed 權限與深度防禦**：`ops.Service` 先驗證 BU 成員資格、`ForbidPlatformAdmin`、`!IsAgent` 與寫入角色（禁止 `auditor`），再查詢或寫入；讀取後另做回傳 `BUID` 一致性斷言，`PlanCreator` 失敗時不呼叫 `MarkFeedbackLinkedToPlan`。

## 2. 已驗證／未驗證
- **已驗證（R2 SHA `7290fcf99423a4a0acd01ce7f03d787d7410dec2`）**：
  - `(cd backend && TEST_DATABASE_URL="postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable" go vet ./internal/ports/opsfeedback/... ./internal/adapters/opsfeedback/... ./internal/application/ops/... && TEST_DATABASE_URL="postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable" go test -race -count=1 ./internal/adapters/opsfeedback/... ./internal/application/ops/... && go list -f '{{range .Imports}}{{println .}}{{end}}' ./internal/application/ops/... | awk '/internal\/adapters|go-ddd-adapters|jackc\/pgx/ {print "FORBIDDEN_APP_IMPORT:", $0; exit 1}') && find backend/internal/ports/opsfeedback backend/internal/adapters/opsfeedback backend/internal/application/ops -name '*.go' | xargs wc -l | awk '$2!="total" && $1>700 {print "FILE_TOO_LONG:", $0; exit 1}'` → exit 0（`adapters/opsfeedback` 2.350s、`application/ops` 1.089s）
  - `gofmt -l` → exit 0、無輸出；單檔行數最大 637 行（`<= 700`）；`go list` `Imports` 與 `TestImports` 皆無 `internal/adapters`、`go-ddd-adapters`、`jackc/pgx`
- **已驗證（R1 SHA `0ca2118bcf87f6a0afddb64f6cbf7f7fa3b41f8a`）**：同上 M4 自動化驗收指令 exit 0。
- **未驗證**：
  - 與 M5/M6 `wire.go`、`humanControlPlaneMux` HTTP 路由（含 `serveIdempotentWrite` 共用交易回退驗證）及 `S2_S04_1` E2E 端到端串接（屬 M6 範圍）。

## 3. 下一步
1. 整合者派獨立唯讀審查者複審 `feat/stage2-allwill-workspace-p4`（`7290fcf99423a4a0acd01ce7f03d787d7410dec2`）。
2. 審查通過並合併後，M6 於 `backend/cmd/server/wire.go` 接線 `ops.Service`、注入 `ops.NewPlanServiceCreator(planSvc)`、於 `serveIdempotentWrite` 共用交易下掛載 HTTP 路由，並在 `APP_ENV=development` 呼叫 `SeedOperationsFeedback`。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 本機測試 PostgreSQL：`TEST_DATABASE_URL=postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable`。
