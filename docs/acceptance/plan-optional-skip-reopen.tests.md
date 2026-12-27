# 測試清單：Plan 選答題略過鎖定、`ready`/`applied` 補答退回重算與手動推進（POSR）

| 案例 ID | 測試識別 | 原始檔 |
|---|---|---|
| POSR_S01_1 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestPOSR_S01_1_OptionalQuestionSkipAndLockLifecycle | backend/internal/e2e/stage2_plan_optional_skip_reopen_test.go |
| POSR_S01_2 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestPOSR_S01_2_RequiredQuestionCannotSkip | backend/internal/e2e/stage2_plan_optional_skip_reopen_test.go |
| POSR_S02_1 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestPOSR_S02_1_ReadyReopenRegeneratesDraftsAndManualAdvance | backend/internal/e2e/stage2_plan_optional_skip_reopen_test.go |
| POSR_S03_1 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestPOSR_S03_1_AppliedReopenManualAdvanceAndReapplyUpsert | backend/internal/e2e/stage2_plan_optional_skip_reopen_test.go |
| POSR_S04_1 | github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestPOSR_S04_1_ETagConcurrencyConflictAndGroupACLGuards | backend/internal/e2e/stage2_plan_optional_skip_reopen_test.go |
| POSR_S05_1 | plan-optional-skip-reopen.spec.ts::POSR_S05_1_WorkbenchOptionalSkipLockReadyAppliedReopenAndManualAdvance | frontend/e2e/plan-optional-skip-reopen.spec.ts |
