# 交接紀錄：uat-p1-construction-pack-p1

- **一句話結論**：通過，完成 P1-1 產業範本、P1-2 Gate 財務決策卡與 P1-3 會議共視模式實作及 6/6 BDD 驗收，已推送至遠端（最新 SHA：`9d43ecb301e50d7057dce0c02e8754806f2e8ddd`）。
- **關鍵事實（最多 5 行）**：
  1. 紅燈 SHA：`61c4493a9064ad810a3b9e561b5340f131cbc9da`（`red-p1.md`，6/6 案例紅燈）；綠燈 SHA：`9d43ecb301e50d7057dce0c02e8754806f2e8ddd`（`acceptance-run-p1.md`，6/6 案例通過）。
  2. 新增 `backend/migrations/004_meeting_collab.up.sql`（`plans.domain_pack`、`bu_meeting_chat_messages`、`node_presence`），遵守 17 種 `NodeType` 與 `DefaultBindingKindSpecs` 不變。
  3. 實作 `construction_epc`／`software_saas` 三階段問卷、`GateInboxView` 結構化綁定與 12% 毛利紅線決策卡、共享 Quick Chat 及 `NodeDetailDrawer` 即時 Presence（跨 BU 與唯讀邊界回傳 403）。
  4. 全量回歸（`go vet ./...`、`go test ./...`、`npm run typecheck`、`npm run build`、`npm run test:e2e` 24/24 passed）皆通過，完整日誌存於 `test-full-p1.log`。
  5. 下一步由整合者呼叫獨立唯讀審查者審查受審 SHA `9d43ecb301e50d7057dce0c02e8754806f2e8ddd`。

- **目前狀態**：待審查（分支：`feat/uat-p1-construction-pack-p1`，最新 SHA：`9d43ecb301e50d7057dce0c02e8754806f2e8ddd`）
- **基準起點**：`uat-p1-construction-pack-p1-base`（`71d115ab8a303731e778faa93b1b08533de5e784`）
- **相關連結**：規格 `docs/acceptance/uat-p1-construction-pack.md` ｜ 核准 `acceptance-approval-v1.md` ｜ 紅燈 `red-p1.md` ｜ 綠燈 `acceptance-run-p1.md` ｜ 全量測試 `test-full-p1.log`

## 1. 已做的決定
- **Domain Pack 預設與相容**：`plans.domain_pack` 預設為 `software_saas`，後端 `ParseDomainPack("")` 映射至 `software_saas`，確保既有 SaaS 問卷 ID（`smb`/`ent`/`canary`/`runbook`/`api`/`database`）與 S2 測試零退化。
- **Gate Bindings 序列化**：前端 `GateInboxView` 將結構化欄位與財務／工期欄位（`contract_amount`, `margin_pct`, `schedule_days`, `change_order_amount`）序列化為 string 同步至折疊的 `gate-bindings-input`，遵守 `decodeBindingEntries` 與 `validateBindings` 契約。
- **Quick Chat 唯讀保護**：非唯讀角色呼叫 `POST .../meeting-chat` 寫入共享討論串；`auditor` 等唯讀角色呼叫 `POST .../meeting-chat` 或 `PUT .../presence` 一律回傳 403，且前端對唯讀角色保留 `/api/v1/collab/ask` 個人查詢以避免破壞既有 `S2_S05_1` 測試。

## 2. 已驗證／未驗證
- **已驗證**：
  - `ac_trace.py --red`（`red-p1.md`）→ 通過（6/6 案例紅燈，受測 SHA：`61c4493a9064ad810a3b9e561b5340f131cbc9da`）
  - `ac_trace.py --run`（`acceptance-run-p1.md`）→ 通過（6/6 案例綠燈，受測 SHA：`9d43ecb301e50d7057dce0c02e8754806f2e8ddd`）
  - 全量回歸（`go vet ./... && go test ./... && npm run typecheck && npm run build && npm run test:e2e`，24/24 E2E 全過）→ 通過（長輸出檔：`/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p1-construction-pack/test-full-p1.log`）
- **未驗證**：
  - 無（所有單元、Postgres 整合與 Playwright E2E 皆已實測）。

## 3. 變更檔案清單（27 檔）
- `backend/migrations/004_meeting_collab.up.sql`
- `backend/cmd/server/wire.go`
- `backend/internal/domain/plan/types.go`, `backend/internal/domain/plan/aggregate.go`
- `backend/internal/ports/planai/consultant.go`
- `backend/internal/application/plan/service.go`
- `backend/internal/adapters/postgres/plan_repo.go`
- `backend/internal/adapters/planai/mock.go`, `backend/internal/adapters/planai/mock_domain_pack_test.go`
- `backend/internal/adapters/httpapi/stage2_plan_handlers.go`
- `backend/internal/domain/meeting/types.go`
- `backend/internal/ports/meetingstore/store.go`
- `backend/internal/application/meeting/service.go`
- `backend/internal/adapters/postgres/meeting_repo.go`, `backend/internal/adapters/postgres/meeting_repo_test.go`
- `backend/internal/adapters/httpapi/stage2_meeting_handlers.go`, `backend/internal/adapters/httpapi/stage2_meeting_handlers_test.go`, `backend/internal/adapters/httpapi/stage2_routes.go`
- `frontend/src/stage2/api.ts`, `frontend/src/stage2/PlanCreateForm.tsx`, `frontend/src/stage2/PlanWorkbench.tsx`, `frontend/src/stage2/QuickChatView.tsx`, `frontend/src/stage2/NodeDetailDrawer.tsx`, `frontend/src/stage2/WorkspaceShell.tsx`
- `frontend/src/components/GateInboxView.tsx`
- `docs/acceptance/uat-p1-construction-pack.tests.md`, `frontend/e2e/uat-p1-construction-pack.spec.ts`

## 4. 下一步
1. 整合者依 `git-branch-workflow` 4.4 送交獨立唯讀審查者審查 `9d43ecb301e50d7057dce0c02e8754806f2e8ddd`。
2. 審查通過後依 4.5 / 4.6 合併與執行整合驗證。

## 5. 環境設定
- 測試 PostgreSQL 16：`TEST_DATABASE_URL=postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable`（未寫入機密）。
