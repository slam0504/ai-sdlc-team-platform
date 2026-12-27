# 紅燈證據（--red）

結論：通過

本報告記錄選定案例的測試在目前 HEAD 全部失敗（紅燈）；只有結論為通過時才附證據區塊。

## 執行資訊

- 指令：cd frontend && PLAYWRIGHT_JUNIT_OUTPUT_NAME={junit_dir}/playwright.xml npx playwright test e2e/uat-p0-fixes.spec.ts
- 開始：2026-12-27T18:14:35.512+08:00
- 結束：2026-12-27T18:15:44.341+08:00
- 測試指令結束碼：1
- HEAD：d4fe2c3c2b94f3aacf2b53fd196b7b9076d9f2ef
- 規格：docs/acceptance/uat-p0-fixes.md
- 規格雜湊：08f4fb9c92252df2d8b3ae27676d643bb92d9632
- 核准紀錄版本：v1
- Python 版本：3.15.2
- 作業系統：Darwin
- ac_trace.py 路徑：/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py
- ac_trace.py 內容雜湊：2387219ccdf6e7a71a1372792325d8b18cc9857d
- ac_trace.py 所在 commit：d4d3b564e6a329065244dd87d438892330a3656e
- ac_trace.py 位於受測工作目錄之外：是
- 執行型態：事後回放
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/ac-runs/71e2abf9

## 紅燈結果

- UATP0_S01_1｜uat-p0-fixes.spec.ts::UATP0_S01_1_CrossTabAutoSyncWithoutReload｜failure｜expect.toBeVisible｜expect(locator).toBeVisible() failed
- UATP0_S01_2｜uat-p0-fixes.spec.ts::UATP0_S01_2_NodeDrawerLiveCommentPollingPreservesDraft｜failure｜expect.toContainText｜expect(locator).toContainText(expected) failed
- UATP0_S02_1｜uat-p0-fixes.spec.ts::UATP0_S02_1_ConflictLoadLatestDiffAndRetrySuccess｜failure｜expect.toBeVisible｜expect(locator).toBeVisible() failed
- UATP0_S02_2｜uat-p0-fixes.spec.ts::UATP0_S02_2_ConflictAdoptLatestOverwritesDraftAndClosesPanel｜failure｜expect.toBeVisible｜expect(locator).toBeVisible() failed
- UATP0_S03_1｜uat-p0-fixes.spec.ts::UATP0_S03_1_AuditorReadOnlyStage1BoardAndGateInbox｜failure｜expect.toBeVisible｜expect(locator).toBeVisible() failed
- UATP0_S03_2｜uat-p0-fixes.spec.ts::UATP0_S03_2_Stage1GateInboxSoDAndRoleAuthzGuardrails｜failure｜expect.toBeDisabled｜expect(locator).toBeDisabled() failed

## 發現

- 無

## 證據區塊

```json ac-trace-evidence
{"mode": "red", "run_type": "事後回放", "head": "d4fe2c3c2b94f3aacf2b53fd196b7b9076d9f2ef", "spec_path": "docs/acceptance/uat-p0-fixes.md", "spec_hash": "08f4fb9c92252df2d8b3ae27676d643bb92d9632", "approval_version": "v1", "cases": {"UATP0_S01_1": [{"test": "uat-p0-fixes.spec.ts::UATP0_S01_1_CrossTabAutoSyncWithoutReload", "result": "failure", "type": "expect.toBeVisible", "message": "expect(locator).toBeVisible() failed"}], "UATP0_S01_2": [{"test": "uat-p0-fixes.spec.ts::UATP0_S01_2_NodeDrawerLiveCommentPollingPreservesDraft", "result": "failure", "type": "expect.toContainText", "message": "expect(locator).toContainText(expected) failed"}], "UATP0_S02_1": [{"test": "uat-p0-fixes.spec.ts::UATP0_S02_1_ConflictLoadLatestDiffAndRetrySuccess", "result": "failure", "type": "expect.toBeVisible", "message": "expect(locator).toBeVisible() failed"}], "UATP0_S02_2": [{"test": "uat-p0-fixes.spec.ts::UATP0_S02_2_ConflictAdoptLatestOverwritesDraftAndClosesPanel", "result": "failure", "type": "expect.toBeVisible", "message": "expect(locator).toBeVisible() failed"}], "UATP0_S03_1": [{"test": "uat-p0-fixes.spec.ts::UATP0_S03_1_AuditorReadOnlyStage1BoardAndGateInbox", "result": "failure", "type": "expect.toBeVisible", "message": "expect(locator).toBeVisible() failed"}], "UATP0_S03_2": [{"test": "uat-p0-fixes.spec.ts::UATP0_S03_2_Stage1GateInboxSoDAndRoleAuthzGuardrails", "result": "failure", "type": "expect.toBeDisabled", "message": "expect(locator).toBeDisabled() failed"}]}, "tool": {"path": "/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py", "commit": "d4d3b564e6a329065244dd87d438892330a3656e", "hash": "2387219ccdf6e7a71a1372792325d8b18cc9857d", "outside_worktree": true}, "external_tools": []}
```

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
