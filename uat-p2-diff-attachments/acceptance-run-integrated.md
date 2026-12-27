# 完整驗收（--run）

## 結論與執行資訊

結論：通過

- 必驗案例 6 個（規格共 6 個案例，核准例外 0 個）：通過 6 個、未通過 0 個
- 指令：cd frontend && PLAYWRIGHT_JUNIT_OUTPUT_NAME={junit_dir}/playwright.xml npx playwright test e2e/uat-p2-diff-attachments.spec.ts
- 開始：2026-12-28T00:58:13.166+08:00
- 結束：2026-12-28T00:58:19.809+08:00
- 測試指令結束碼：0
- HEAD：f7909a7d80b32745e8fb2ee78b06e76cac5e806a
- 規格：docs/acceptance/uat-p2-diff-attachments.md
- 規格雜湊：d121472560f57198baa8f761d4aad7d6cd18e7bd
- 核准紀錄版本：v1
- Python 版本：3.15.2
- 作業系統：Darwin
- ac_trace.py 路徑：/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py
- ac_trace.py 內容雜湊：2387219ccdf6e7a71a1372792325d8b18cc9857d
- ac_trace.py 所在 commit：63384a4c08593fca7b2d1cfa2ec668ca74ebdeb1
- ac_trace.py 位於受測工作目錄之外：是
- 執行型態：事後回放
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform/.scratch/ac-runs/6b1b7c39

## 未通過案例

- 無

## 核准例外

- 無

## 逐案例證據表

實際資料模式只是測試自己宣告的內容，宣告與程式碼是否一致需由審查核對。

### 紅燈證據綁定

- 紅燈 commit 95be17a86791c6d91fdc146f1c25bedf64d15ea8 不是 HEAD 的祖先；經 squash commit f7909a7d80b32745e8fb2ee78b06e76cac5e806a（Phase uat-p2-diff-attachments-p1、Reviewed-SHA b8e9ca01746434c0e3a8443caf89cdca5ce62137）追溯，測試檔在 Reviewed-SHA 與 HEAD 相同

### 以 fake 通過

- UATP2_S01_1｜通過｜預期：在 `NodeDetailDrawer` 點擊 `data-testid="s2-drawer-history-toggle"` 展開 `data-testid="s2-drawer-history-panel"`，列出 v1 與 v2 歷程項目，並於 `data-testid="s2-revision-diff-2"` 清楚呈現 v1 舊值與 v2 新值之摘要／規範欄位級差異｜關鍵斷言：frontend/e2e/uat-p2-diff-attachments.spec.ts:170 // AC-ASSERT: UATP2_S01_1 Revising a node from v1 to v2 in NodeDetailDrawer and clicking s2-drawer-history-toggle expands s2-drawer-history-panel showing v1 and v2 items and field-level old/new diff inside s2-revision-diff-2｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/red-p1.md｜紅燈 commit 95be17a86791c6d91fdc146f1c25bedf64d15ea8｜規格雜湊 d121472560f57198baa8f761d4aad7d6cd18e7bd｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p2-diff-attachments.spec.ts::UATP2_S01_1_NodeRevisionHistoryAndFieldLevelDiff｜Error｜Test timeout of 90000ms exceeded.
    - 測試 uat-p2-diff-attachments.spec.ts::UATP2_S01_1_NodeRevisionHistoryAndFieldLevelDiff｜frontend/e2e/uat-p2-diff-attachments.spec.ts:171｜通過｜資料模式：fake
- UATP2_S01_2｜通過｜預期：僅具 `bu-beta` 權限之帳號呼叫 `GET /api/v1/business-units/bu-alpha/decision-nodes/{id}/revisions` 回傳 HTTP 403；無受限群組權限之同 BU 帳號存取受限群組節點歷程亦回傳 HTTP 403｜關鍵斷言：frontend/e2e/uat-p2-diff-attachments.spec.ts:231 // AC-ASSERT: UATP2_S01_2 Calling GET .../revisions across BUs (beta.builder@example.com) or without restricted visibility_group (dev.builder@example.com on grp-exec node) returns HTTP 403 while authorized owner receives HTTP 200｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/red-p1.md｜紅燈 commit 95be17a86791c6d91fdc146f1c25bedf64d15ea8｜規格雜湊 d121472560f57198baa8f761d4aad7d6cd18e7bd｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p2-diff-attachments.spec.ts::UATP2_S01_2_RevisionHistoryBuAndGroupAclIsolation｜expect.toBe｜expect(received).toBe(expected) // Object.is equality
    - 測試 uat-p2-diff-attachments.spec.ts::UATP2_S01_2_RevisionHistoryBuAndGroupAclIsolation｜frontend/e2e/uat-p2-diff-attachments.spec.ts:232｜通過｜資料模式：fake
- UATP2_S02_1｜通過｜預期：在節點新增會議討論留言後，於 Stage 1 `個人 Agent 銜接` 產生該節點交接包，`data-testid="handoff-work-brief"` 包含 `## Discussion Notes` 區段與留言內容及發言角色｜關鍵斷言：frontend/e2e/uat-p2-diff-attachments.spec.ts:290 // AC-ASSERT: UATP2_S02_1 Posting a discussion comment in NodeDetailDrawer and generating /goal handoff in AgentBridgeView renders ## Discussion Notes containing the comment body and author role in handoff-work-brief｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/red-p1.md｜紅燈 commit 95be17a86791c6d91fdc146f1c25bedf64d15ea8｜規格雜湊 d121472560f57198baa8f761d4aad7d6cd18e7bd｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p2-diff-attachments.spec.ts::UATP2_S02_1_HandoffPackageIncludesAuthorizedDiscussionNotes｜expect.toContainText｜expect(locator).toContainText(expected) failed
    - 測試 uat-p2-diff-attachments.spec.ts::UATP2_S02_1_HandoffPackageIncludesAuthorizedDiscussionNotes｜frontend/e2e/uat-p2-diff-attachments.spec.ts:291｜通過｜資料模式：fake
- UATP2_S02_2｜通過｜預期：無留言之節點產出 `/goal` 交接包不含多餘空白 `## Discussion Notes` 區段；在含 `grp-exec` 受限群組留言之節點上，僅具 `grp-alpha-core` 權限者產出之交接包絕不包含 `grp-exec` 留言內容｜關鍵斷言：frontend/e2e/uat-p2-diff-attachments.spec.ts:342 // AC-ASSERT: UATP2_S02_2 A node with zero comments produces /goal handoff without ## Discussion Notes, and a grp-exec restricted comment never leaks into a grp-alpha-core-only user's handoff-work-brief｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/red-p1.md｜紅燈 commit 95be17a86791c6d91fdc146f1c25bedf64d15ea8｜規格雜湊 d121472560f57198baa8f761d4aad7d6cd18e7bd｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p2-diff-attachments.spec.ts::UATP2_S02_2_HandoffNoCommentsCompatAndGroupAclIsolation｜expect.toContainText｜expect(locator).toContainText(expected) failed
    - 測試 uat-p2-diff-attachments.spec.ts::UATP2_S02_2_HandoffNoCommentsCompatAndGroupAclIsolation｜frontend/e2e/uat-p2-diff-attachments.spec.ts:343｜通過｜資料模式：fake
- UATP2_S03_1｜通過｜預期：於 `NodeDetailDrawer` 附件區（`s2-drawer-attachments-section`）選取 `.pdf` 檔案並填版次 `Rev.B` 送出，成功登記並顯示檔名、版次與 `sha256:` 雜湊（重整後持久化）；切換至 Stage 1 `關卡簽核箱` 選 `Gate1` 與該節點後，從 `data-testid="gate1-attachment-select"` 選取該圖說即自動填入 `spec_manifest` 並成功開立 `Gate1`｜關鍵斷言：frontend/e2e/uat-p2-diff-attachments.spec.ts:416 // AC-ASSERT: UATP2_S03_1 Uploading a .pdf drawing with Rev.B in NodeDetailDrawer computes SHA-256 via Web Crypto, persists across reload, and selecting it in gate1-attachment-select fills spec_manifest and opens Gate1｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/red-p1.md｜紅燈 commit 95be17a86791c6d91fdc146f1c25bedf64d15ea8｜規格雜湊 d121472560f57198baa8f761d4aad7d6cd18e7bd｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p2-diff-attachments.spec.ts::UATP2_S03_1_AttachmentSha256UploadAndGate1AutoBind｜expect.toBeVisible｜expect(locator).toBeVisible() failed
    - 測試 uat-p2-diff-attachments.spec.ts::UATP2_S03_1_AttachmentSha256UploadAndGate1AutoBind｜frontend/e2e/uat-p2-diff-attachments.spec.ts:417｜通過｜資料模式：fake
- UATP2_S03_2｜通過｜預期：呼叫 `POST .../attachments` 傳入非法 `sha256_digest` 或 `.exe` 副檔名回傳 HTTP 400；`audit.viewer` 開啟抽屜不顯示 `s2-attachment-submit-btn` 且直接呼叫 `POST .../attachments` 回傳 HTTP 403；跨 BU 存取回傳 HTTP 403｜關鍵斷言：frontend/e2e/uat-p2-diff-attachments.spec.ts:504 // AC-ASSERT: UATP2_S03_2 Invalid sha256_digest or disallowed extension (.exe) returns HTTP 400; audit.viewer hides s2-attachment-submit-btn in NodeDetailDrawer and receives HTTP 403 on POST .../attachments; cross-BU requests return HTTP 403｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/red-p1.md｜紅燈 commit 95be17a86791c6d91fdc146f1c25bedf64d15ea8｜規格雜湊 d121472560f57198baa8f761d4aad7d6cd18e7bd｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p2-diff-attachments.spec.ts::UATP2_S03_2_AttachmentValidationAndReadonlyBoundary｜expect.toBe｜expect(received).toBe(expected) // Object.is equality
    - 測試 uat-p2-diff-attachments.spec.ts::UATP2_S03_2_AttachmentValidationAndReadonlyBoundary｜frontend/e2e/uat-p2-diff-attachments.spec.ts:505｜通過｜資料模式：fake

### 以 sandbox／real 通過

- 無

### 未通過或核准例外（不計入通過）

- 無

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
