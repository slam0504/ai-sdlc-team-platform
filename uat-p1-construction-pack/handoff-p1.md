# 交接紀錄：uat-p1-construction-pack-p1

- **一句話結論**：通過，完成 `review-p1-r2.md` 唯一剩餘阻塞項（無效 JSON 鎖定結構化欄位防靜默覆蓋）與對應 E2E 回歸測試，6/6 BDD 驗收與全量回歸（Go 全套件 + 26/26 Playwright E2E）皆通過並已推送至遠端（最新 SHA：`2be5542f1f955ca5794746be1baac37e7425fad6`）。
- **關鍵事實（最多 5 行）**：
  1. 紅燈 SHA：`61c4493a9064ad810a3b9e561b5340f131cbc9da`（`red-p1.md`，6/6 案例紅燈）；第 3 輪綠燈 SHA：`2be5542f1f955ca5794746be1baac37e7425fad6`（`acceptance-run-p1.md`，6/6 案例通過，紅燈測試檔零變動）。
  2. **R1 阻塞 1～2 已修正並保留**：共享會議問答收斂 `Principal` 至 `BUIDs=[buID]`、`Groups=[bu.VisibilityGroup]`（`meeting/service.go`）；`OpenAICompatibleConsultant.Generate` 驗證正規化 `DomainPack` 並寫入 `domain_pack` 與 `domain_guidance`（`planai/openai_compatible.go`）。
  3. **R2 唯一阻塞已修正（第 3 輪）**：`frontend/src/components/GateInboxView.tsx` 計算 `isBindingsJsonInvalid`；無效 JSON 時顯示 `data-testid="gate-json-invalid-warning"` 警示、鎖定所有結構化輸入欄位（`disabled={isBindingsJsonInvalid}`）並於 `handleStructuredFieldChange`／`mergeStructuredFieldIntoDraft` 早退防呆，絕不靜默轉回舊金額；提供 `data-testid="gate-json-reset-btn"`（「捨棄無效 JSON 並還原為表單值」）僅於使用者主動點擊後由 `structuredValues` 重建 `bindingsText`。
  4. **新增無效 JSON 鎖定回歸測試**：`frontend/e2e/gate-bindings-sync.spec.ts` 新增 `GateInboxView_InvalidJsonLocksStructuredFieldsAndBlocksSubmissionWithoutReverting`，實測驗證含尾逗號且金額為 `"30000000"` 之無效 JSON 會顯示警示、鎖定欄位、保留 `"30000000"` 草稿、直接送出被格式驗證擋下（0 次 POST）且可主動點擊還原。
  5. 全量回歸（`go vet ./... && go test -count=1 ./... && npm run typecheck && npm run build && npm run test:e2e`，26/26 E2E 全過）皆通過，完整日誌存於 `test-full-p1.log`。

- **目前狀態**：待複審（分支：`feat/uat-p1-construction-pack-p1`，最新 SHA：`2be5542f1f955ca5794746be1baac37e7425fad6`）
- **基準起點**：`uat-p1-construction-pack-p1-base`（`71d115ab8a303731e778faa93b1b08533de5e784`）
- **相關連結**：規格 `docs/acceptance/uat-p1-construction-pack.md` ｜ 核准 `acceptance-approval-v1.md` ｜ 紅燈 `red-p1.md` ｜ R1 審查 `review-p1-r1.md` ｜ R2 審查 `review-p1-r2.md` ｜ 綠燈 `acceptance-run-p1.md` ｜ 全量測試 `test-full-p1.log`

## 1. 已做的決定
- **共享會議問答 ACL 收斂**：於 `meeting.Service.PostChatMessage` 確認呼叫者具備 `buID` 與 `bu.VisibilityGroup` 後，以複本 `scopedPrincipal`（`BUIDs = []string{buID}`、`Groups = []string{visGroup}`）呼叫 `collabSvc.Ask`，確保個人進階群組（如 `grp-exec`）知識不會因回答標記為 `visGroup` 而外洩給同 BU 其他成員。
- **正式 AI Adapter `DomainPack` 傳遞**：於 `OpenAICompatibleConsultant.Generate` 透過 `plan.ParseDomainPack` fail-closed 驗證與正規化（空值預設 `software_saas`），並於 `buildConsultantUserPrompt` 傳入 `domain_pack` 與營造三層問卷／17 種 `NodeType` 指引（`domain_guidance`）。
- **Gate Bindings 單一協同狀態與無效 JSON 防護**：`GateInboxView` 以單一 `BindingsDraftState` 管理 `structuredValues` 與 `bindingsText`；當 `isBindingsJsonInvalid` 為 `true` 時鎖定結構化輸入欄位並顯示警示與「捨棄無效 JSON 並還原為表單值」按鈕，早退阻止結構化更新覆寫無效草稿，確保不會把未完成或格式錯誤的 JSON 轉回舊金額提交。
- **紅燈測試檔零異動**：遵循審查與工作流規範，不修改 `docs/acceptance/uat-p1-construction-pack.md`、`docs/acceptance/uat-p1-construction-pack.tests.md`、`frontend/e2e/uat-p1-construction-pack.spec.ts`，所有新回歸測試置於獨立檔案。

## 2. 已驗證／未驗證
- **已驗證**：
  - `ac_trace.py --red`（`red-p1.md`）→ 通過（6/6 案例紅燈，受測 SHA：`61c4493a9064ad810a3b9e561b5340f131cbc9da`）
  - `ac_trace.py --run`（`acceptance-run-p1.md`）→ 通過（6/6 案例綠燈，受測 SHA：`2be5542f1f955ca5794746be1baac37e7425fad6`）
  - 全量回歸（`go vet ./... && go test -count=1 ./... && npm run typecheck && npm run build && npm run test:e2e`，26/26 E2E 全過）→ 通過（長輸出檔：`/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p1-construction-pack/test-full-p1.log`）
  - 新增回歸測試皆已實測通過：`TestPostChatMessage_ScopesCollabPrincipalToBUVisibilityGroup`、`TestPostChatMessage_RejectsCallerMissingBUOrVisibilityGroup`、`TestMeetingCollab_SharedChatNeverLeaksRestrictedGroupKnowledge`、`TestOpenAICompatibleConsultant_DomainPackPayloadContract`、`GateInboxView_StructuredFieldsAndAdvancedJsonSyncWithoutOverwritingOverride`、`GateInboxView_InvalidJsonLocksStructuredFieldsAndBlocksSubmissionWithoutReverting`。
- **未驗證**：
  - 真實外部 LLM 服務（`PLAN_AI_PROVIDER=openai_compatible` 對接線上真實模型端點）的端到端輸出品質與格式遵循度（本輪僅透過 `httptest.NewServer` 驗證送出的真實 HTTP payload 契約；E2E 伺服器以 `LLM_PROVIDER=mock` / `PLAN_AI_PROVIDER=mock` 啟動）。
  - `review-p1-r1.md` 第 4 點建議（強化 `uat-p1-construction-pack.spec.ts` 共享答案與 Presence 斷言）：因本輪嚴格禁止修改紅燈測試檔 `uat-p1-construction-pack.spec.ts`，維持原測試檔零異動未修改。

## 3. 變更檔案清單（32 檔，相對於 `71d115ab8a303731e778faa93b1b08533de5e784`）
- `backend/migrations/004_meeting_collab.up.sql`
- `backend/cmd/server/wire.go`
- `backend/internal/domain/plan/types.go`, `backend/internal/domain/plan/aggregate.go`
- `backend/internal/ports/planai/consultant.go`
- `backend/internal/application/plan/service.go`
- `backend/internal/adapters/postgres/plan_repo.go`
- `backend/internal/adapters/planai/mock.go`, `backend/internal/adapters/planai/mock_domain_pack_test.go`, `backend/internal/adapters/planai/openai_compatible.go`, `backend/internal/adapters/planai/openai_compatible_test.go`
- `backend/internal/adapters/httpapi/stage2_plan_handlers.go`
- `backend/internal/domain/meeting/types.go`
- `backend/internal/ports/meetingstore/store.go`
- `backend/internal/application/meeting/service.go`, `backend/internal/application/meeting/service_test.go`
- `backend/internal/adapters/postgres/meeting_repo.go`, `backend/internal/adapters/postgres/meeting_repo_test.go`
- `backend/internal/adapters/httpapi/stage2_meeting_handlers.go`, `backend/internal/adapters/httpapi/stage2_meeting_handlers_test.go`, `backend/internal/adapters/httpapi/stage2_routes.go`
- `backend/internal/e2e/meeting_collab_test.go`
- `frontend/src/stage2/api.ts`, `frontend/src/stage2/PlanCreateForm.tsx`, `frontend/src/stage2/PlanWorkbench.tsx`, `frontend/src/stage2/QuickChatView.tsx`, `frontend/src/stage2/NodeDetailDrawer.tsx`, `frontend/src/stage2/WorkspaceShell.tsx`
- `frontend/src/components/GateInboxView.tsx`
- `docs/acceptance/uat-p1-construction-pack.tests.md`, `frontend/e2e/uat-p1-construction-pack.spec.ts`, `frontend/e2e/gate-bindings-sync.spec.ts`

## 4. 下一步
1. 整合者依 `git-branch-workflow` 4.4 送交獨立唯讀審查者複審 `2be5542f1f955ca5794746be1baac37e7425fad6`。
2. 審查通過後依 4.5 / 4.6 合併與執行整合驗證。

## 5. 環境設定
- 測試 PostgreSQL 16：`TEST_DATABASE_URL=postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable`（未寫入機密）。
