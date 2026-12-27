# 紅燈證據（--red）

結論：通過

本報告記錄選定案例的測試在目前 HEAD 全部失敗（紅燈）；只有結論為通過時才附證據區塊。

## 執行資訊

- 指令：cd frontend && PLAYWRIGHT_JUNIT_OUTPUT_NAME={junit_dir}/playwright.xml npx playwright test e2e/uat-p1-construction-pack.spec.ts
- 開始：2026-12-27T22:37:05.191+08:00
- 結束：2026-12-27T22:39:35.070+08:00
- 測試指令結束碼：1
- HEAD：61c4493a9064ad810a3b9e561b5340f131cbc9da
- 規格：docs/acceptance/uat-p1-construction-pack.md
- 規格雜湊：5396fc99aabcf9209e279edf6db6b4265f5b7c82
- 核准紀錄版本：v1
- Python 版本：3.15.2
- 作業系統：Darwin
- ac_trace.py 路徑：/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py
- ac_trace.py 內容雜湊：2387219ccdf6e7a71a1372792325d8b18cc9857d
- ac_trace.py 所在 commit：d4d3b564e6a329065244dd87d438892330a3656e
- ac_trace.py 位於受測工作目錄之外：是
- 執行型態：事後回放
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/ac-runs/6610d178

## 紅燈結果

- UATP1_S01_1｜uat-p1-construction-pack.spec.ts::UATP1_S01_1_ConstructionDomainPackPlanAndThreeTierQuestions｜failure｜expect.toBeVisible｜expect(locator).toBeVisible() failed
- UATP1_S01_2｜uat-p1-construction-pack.spec.ts::UATP1_S01_2_DefaultSoftwareSaasDomainPackBackwardCompatibility｜failure｜expect.toBeVisible｜expect(locator).toBeVisible() failed
- UATP1_S02_1｜uat-p1-construction-pack.spec.ts::UATP1_S02_1_GateStructuredFormAndExecutiveDecisionCard｜failure｜expect.toBeHidden｜expect(locator).toBeHidden() failed
- UATP1_S02_2｜uat-p1-construction-pack.spec.ts::UATP1_S02_2_GateMarginRedlineWarningAndJsonToggleCompatibility｜error｜Error｜Test timeout of 90000ms exceeded.
- UATP1_S03_1｜uat-p1-construction-pack.spec.ts::UATP1_S03_1_SharedMeetingQuickChatAndCrossBuIsolation｜failure｜expect.toBeVisible｜expect(locator).toBeVisible() failed
- UATP1_S03_2｜uat-p1-construction-pack.spec.ts::UATP1_S03_2_NodeDrawerLivePresenceAndAuthzBoundaries｜failure｜expect.toBeVisible｜expect(locator).toBeVisible() failed

## 發現

- 無

## 證據區塊

```json ac-trace-evidence
{"mode": "red", "run_type": "事後回放", "head": "61c4493a9064ad810a3b9e561b5340f131cbc9da", "spec_path": "docs/acceptance/uat-p1-construction-pack.md", "spec_hash": "5396fc99aabcf9209e279edf6db6b4265f5b7c82", "approval_version": "v1", "cases": {"UATP1_S01_1": [{"test": "uat-p1-construction-pack.spec.ts::UATP1_S01_1_ConstructionDomainPackPlanAndThreeTierQuestions", "result": "failure", "type": "expect.toBeVisible", "message": "expect(locator).toBeVisible() failed"}], "UATP1_S01_2": [{"test": "uat-p1-construction-pack.spec.ts::UATP1_S01_2_DefaultSoftwareSaasDomainPackBackwardCompatibility", "result": "failure", "type": "expect.toBeVisible", "message": "expect(locator).toBeVisible() failed"}], "UATP1_S02_1": [{"test": "uat-p1-construction-pack.spec.ts::UATP1_S02_1_GateStructuredFormAndExecutiveDecisionCard", "result": "failure", "type": "expect.toBeHidden", "message": "expect(locator).toBeHidden() failed"}], "UATP1_S02_2": [{"test": "uat-p1-construction-pack.spec.ts::UATP1_S02_2_GateMarginRedlineWarningAndJsonToggleCompatibility", "result": "error", "type": "Error", "message": "Test timeout of 90000ms exceeded."}], "UATP1_S03_1": [{"test": "uat-p1-construction-pack.spec.ts::UATP1_S03_1_SharedMeetingQuickChatAndCrossBuIsolation", "result": "failure", "type": "expect.toBeVisible", "message": "expect(locator).toBeVisible() failed"}], "UATP1_S03_2": [{"test": "uat-p1-construction-pack.spec.ts::UATP1_S03_2_NodeDrawerLivePresenceAndAuthzBoundaries", "result": "failure", "type": "expect.toBeVisible", "message": "expect(locator).toBeVisible() failed"}]}, "tool": {"path": "/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py", "commit": "d4d3b564e6a329065244dd87d438892330a3656e", "hash": "2387219ccdf6e7a71a1372792325d8b18cc9857d", "outside_worktree": true}, "external_tools": []}
```

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
