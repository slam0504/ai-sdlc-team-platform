# 紅燈證據（--red）

結論：通過

本報告記錄選定案例的測試在目前 HEAD 全部失敗（紅燈）；只有結論為通過時才附證據區塊。

## 執行資訊

- 指令：cd frontend && PLAYWRIGHT_JUNIT_OUTPUT_NAME={junit_dir}/playwright.xml npx playwright test e2e/uat-p2-diff-attachments.spec.ts
- 開始：2026-12-27T23:55:38.319+08:00
- 結束：2026-12-27T23:57:49.071+08:00
- 測試指令結束碼：1
- HEAD：95be17a86791c6d91fdc146f1c25bedf64d15ea8
- 規格：docs/acceptance/uat-p2-diff-attachments.md
- 規格雜湊：d121472560f57198baa8f761d4aad7d6cd18e7bd
- 核准紀錄版本：v1
- Python 版本：3.15.2
- 作業系統：Darwin
- ac_trace.py 路徑：/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py
- ac_trace.py 內容雜湊：2387219ccdf6e7a71a1372792325d8b18cc9857d
- ac_trace.py 所在 commit：70be87bbd5d0047bd0f3c848fa07a9c3092da3db
- ac_trace.py 位於受測工作目錄之外：是
- 執行型態：事後回放
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/ac-runs/95eb39ee

## 紅燈結果

- UATP2_S01_1｜uat-p2-diff-attachments.spec.ts::UATP2_S01_1_NodeRevisionHistoryAndFieldLevelDiff｜error｜Error｜Test timeout of 90000ms exceeded.
- UATP2_S01_2｜uat-p2-diff-attachments.spec.ts::UATP2_S01_2_RevisionHistoryBuAndGroupAclIsolation｜failure｜expect.toBe｜expect(received).toBe(expected) // Object.is equality
- UATP2_S02_1｜uat-p2-diff-attachments.spec.ts::UATP2_S02_1_HandoffPackageIncludesAuthorizedDiscussionNotes｜failure｜expect.toContainText｜expect(locator).toContainText(expected) failed
- UATP2_S02_2｜uat-p2-diff-attachments.spec.ts::UATP2_S02_2_HandoffNoCommentsCompatAndGroupAclIsolation｜failure｜expect.toContainText｜expect(locator).toContainText(expected) failed
- UATP2_S03_1｜uat-p2-diff-attachments.spec.ts::UATP2_S03_1_AttachmentSha256UploadAndGate1AutoBind｜failure｜expect.toBeVisible｜expect(locator).toBeVisible() failed
- UATP2_S03_2｜uat-p2-diff-attachments.spec.ts::UATP2_S03_2_AttachmentValidationAndReadonlyBoundary｜failure｜expect.toBe｜expect(received).toBe(expected) // Object.is equality

## 發現

- 無

## 證據區塊

```json ac-trace-evidence
{"mode": "red", "run_type": "事後回放", "head": "95be17a86791c6d91fdc146f1c25bedf64d15ea8", "spec_path": "docs/acceptance/uat-p2-diff-attachments.md", "spec_hash": "d121472560f57198baa8f761d4aad7d6cd18e7bd", "approval_version": "v1", "cases": {"UATP2_S01_1": [{"test": "uat-p2-diff-attachments.spec.ts::UATP2_S01_1_NodeRevisionHistoryAndFieldLevelDiff", "result": "error", "type": "Error", "message": "Test timeout of 90000ms exceeded."}], "UATP2_S01_2": [{"test": "uat-p2-diff-attachments.spec.ts::UATP2_S01_2_RevisionHistoryBuAndGroupAclIsolation", "result": "failure", "type": "expect.toBe", "message": "expect(received).toBe(expected) // Object.is equality"}], "UATP2_S02_1": [{"test": "uat-p2-diff-attachments.spec.ts::UATP2_S02_1_HandoffPackageIncludesAuthorizedDiscussionNotes", "result": "failure", "type": "expect.toContainText", "message": "expect(locator).toContainText(expected) failed"}], "UATP2_S02_2": [{"test": "uat-p2-diff-attachments.spec.ts::UATP2_S02_2_HandoffNoCommentsCompatAndGroupAclIsolation", "result": "failure", "type": "expect.toContainText", "message": "expect(locator).toContainText(expected) failed"}], "UATP2_S03_1": [{"test": "uat-p2-diff-attachments.spec.ts::UATP2_S03_1_AttachmentSha256UploadAndGate1AutoBind", "result": "failure", "type": "expect.toBeVisible", "message": "expect(locator).toBeVisible() failed"}], "UATP2_S03_2": [{"test": "uat-p2-diff-attachments.spec.ts::UATP2_S03_2_AttachmentValidationAndReadonlyBoundary", "result": "failure", "type": "expect.toBe", "message": "expect(received).toBe(expected) // Object.is equality"}]}, "tool": {"path": "/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py", "commit": "70be87bbd5d0047bd0f3c848fa07a9c3092da3db", "hash": "2387219ccdf6e7a71a1372792325d8b18cc9857d", "outside_worktree": true}, "external_tools": []}
```

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
