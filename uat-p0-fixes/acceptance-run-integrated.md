# 完整驗收（--run）

## 結論與執行資訊

結論：通過

- 必驗案例 6 個（規格共 6 個案例，核准例外 0 個）：通過 6 個、未通過 0 個
- 指令：cd frontend && PLAYWRIGHT_JUNIT_OUTPUT_NAME={junit_dir}/playwright.xml npx playwright test e2e/uat-p0-fixes.spec.ts
- 開始：2026-12-27T18:36:38.950+08:00
- 結束：2026-12-27T18:36:49.923+08:00
- 測試指令結束碼：0
- HEAD：7e1910be75113e860c632571db353d77ab914dec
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
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform/.scratch/ac-runs/baaf0a59

## 未通過案例

- 無

## 核准例外

- 無

## 逐案例證據表

實際資料模式只是測試自己宣告的內容，宣告與程式碼是否一致需由審查核對。

### 紅燈證據綁定

- 紅燈 commit d4fe2c3c2b94f3aacf2b53fd196b7b9076d9f2ef 不是 HEAD 的祖先；經 squash commit 7e1910be75113e860c632571db353d77ab914dec（Phase uat-p0-fixes-p1、Reviewed-SHA ff98cd60d5c7dea48d94b70562614d47da1b541b）追溯，測試檔在 Reviewed-SHA 與 HEAD 相同

### 以 fake 通過

- UATP0_S01_1｜通過｜預期：使用者 A 登入中由使用者 B 新建 Plan、推進問卷或開立 Gate 後，使用者 A 不重整頁面，直接點擊 `Plans`、`To Answer` 或 `關卡簽核箱` 即可自動觸發重抓並顯示最新建立的 Plan、待答問題與關卡卡片｜關鍵斷言：frontend/e2e/uat-p0-fixes.spec.ts:140 // AC-ASSERT: UATP0_S01_1 User A logs in without reloading while User B creates a Plan and opens a Gate1; switching to Plans, To Answer, and Stage 1 Gate Inbox automatically refetches and displays the newly created Plan, pending question, and Gate1 card｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/red-p1.md｜紅燈 commit d4fe2c3c2b94f3aacf2b53fd196b7b9076d9f2ef｜規格雜湊 08f4fb9c92252df2d8b3ae27676d643bb92d9632｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p0-fixes.spec.ts::UATP0_S01_1_CrossTabAutoSyncWithoutReload｜expect.toBeVisible｜expect(locator).toBeVisible() failed
    - 測試 uat-p0-fixes.spec.ts::UATP0_S01_1_CrossTabAutoSyncWithoutReload｜frontend/e2e/uat-p0-fixes.spec.ts:141｜通過｜資料模式：fake
- UATP0_S01_2｜通過｜預期：使用者 A 與使用者 B 同時開啟同一節點的 `NodeDetailDrawer`，使用者 A 保留未送出留言草稿，使用者 B 送出新留言後，使用者 A 免關閉抽屜與免重整即可於 6 秒內自動看到 B 的新留言，且本地未送出輸入框文字不受影響｜關鍵斷言：frontend/e2e/uat-p0-fixes.spec.ts:226 // AC-ASSERT: UATP0_S01_2 While User A and User B both have the same NodeDetailDrawer open and User A has an unsent comment draft, User B submits a new comment and User A automatically sees it within 6 seconds without reloading while User A's draft input remains intact｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/red-p1.md｜紅燈 commit d4fe2c3c2b94f3aacf2b53fd196b7b9076d9f2ef｜規格雜湊 08f4fb9c92252df2d8b3ae27676d643bb92d9632｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p0-fixes.spec.ts::UATP0_S01_2_NodeDrawerLiveCommentPollingPreservesDraft｜expect.toContainText｜expect(locator).toContainText(expected) failed
    - 測試 uat-p0-fixes.spec.ts::UATP0_S01_2_NodeDrawerLiveCommentPollingPreservesDraft｜frontend/e2e/uat-p0-fixes.spec.ts:227｜通過｜資料模式：fake
- UATP0_S02_1｜通過｜預期：第二位成員送出修訂遭後端回傳 409 後，抽屜衝突提示呈現實體按鈕 `data-testid="s2-conflict-load-latest-btn"`；點擊後背景載入最新版節點並顯示 `data-testid="s2-conflict-diff-panel"` 並排對照（含第一位成員之最新摘要與本地草稿），本地編輯輸入框內容保持不變；再按 `儲存修訂` 時自動帶入最新 `If-Match` 版本並回傳 HTTP 200 成功儲存｜關鍵斷言：frontend/e2e/uat-p0-fixes.spec.ts:290 // AC-ASSERT: UATP0_S02_1 Concurrent revision triggers 409 conflict displaying s2-conflict-load-latest-btn; clicking it opens s2-conflict-diff-panel with remote latest vs local draft while preserving edit inputs, and clicking Save retries with updated If-Match returning HTTP 200｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/red-p1.md｜紅燈 commit d4fe2c3c2b94f3aacf2b53fd196b7b9076d9f2ef｜規格雜湊 08f4fb9c92252df2d8b3ae27676d643bb92d9632｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p0-fixes.spec.ts::UATP0_S02_1_ConflictLoadLatestDiffAndRetrySuccess｜expect.toBeVisible｜expect(locator).toBeVisible() failed
    - 測試 uat-p0-fixes.spec.ts::UATP0_S02_1_ConflictLoadLatestDiffAndRetrySuccess｜frontend/e2e/uat-p0-fixes.spec.ts:291｜通過｜資料模式：fake
- UATP0_S02_2｜通過｜預期：在 `s2-conflict-diff-panel` 顯示狀態下，點擊 `data-testid="s2-conflict-adopt-latest-btn"` 後，編輯表單欄位立即更新為遠端最新版內容並關閉衝突提示面板｜關鍵斷言：frontend/e2e/uat-p0-fixes.spec.ts:386 // AC-ASSERT: UATP0_S02_2 Clicking s2-conflict-adopt-latest-btn inside s2-conflict-diff-panel immediately overwrites edit form inputs with remote latest content and closes the conflict panel｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/red-p1.md｜紅燈 commit d4fe2c3c2b94f3aacf2b53fd196b7b9076d9f2ef｜規格雜湊 08f4fb9c92252df2d8b3ae27676d643bb92d9632｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p0-fixes.spec.ts::UATP0_S02_2_ConflictAdoptLatestOverwritesDraftAndClosesPanel｜expect.toBeVisible｜expect(locator).toBeVisible() failed
    - 測試 uat-p0-fixes.spec.ts::UATP0_S02_2_ConflictAdoptLatestOverwritesDraftAndClosesPanel｜frontend/e2e/uat-p0-fixes.spec.ts:387｜通過｜資料模式：fake
- UATP0_S03_1｜通過｜預期：`audit.viewer@example.com` 進入 Stage 1 `決策圖譜與承諾` 時，不顯示 `create-node-btn` 與建立關聯邊表單並顯示 `data-testid="board-readonly-notice"`；進入 `關卡簽核箱` 時，不顯示 `open-gate-btn` 並顯示 `data-testid="gate-readonly-notice"`，且關卡卡片之 `approve-gate-*` 與 `reject-gate-*` 按鈕皆為 `disabled` 並附原因提示｜關鍵斷言：frontend/e2e/uat-p0-fixes.spec.ts:464 // AC-ASSERT: UATP0_S03_1 Read-only auditor sees board-readonly-notice without create forms on Stage 1 Decision Board, and sees gate-readonly-notice without open-gate-btn plus disabled approve/reject buttons with notice on Stage 1 Gate Inbox｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/red-p1.md｜紅燈 commit d4fe2c3c2b94f3aacf2b53fd196b7b9076d9f2ef｜規格雜湊 08f4fb9c92252df2d8b3ae27676d643bb92d9632｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p0-fixes.spec.ts::UATP0_S03_1_AuditorReadOnlyStage1BoardAndGateInbox｜expect.toBeVisible｜expect(locator).toBeVisible() failed
    - 測試 uat-p0-fixes.spec.ts::UATP0_S03_1_AuditorReadOnlyStage1BoardAndGateInbox｜frontend/e2e/uat-p0-fixes.spec.ts:465｜通過｜資料模式：fake
- UATP0_S03_2｜通過｜預期：`Gate1` 作者（`dev.builder@example.com`）檢視自己開立的關卡時，`approve-gate-*`／`reject-gate-*` 按鈕為 `disabled` 且顯示 `data-testid="gate-authz-notice-*"`（含「職責分離」）；未授權角色（`eason.seller@example.com`）檢視 `Gate1` 時按鈕亦為 `disabled` 且顯示權限不足提示；具資格之非作者（`uria.buowner@example.com`）按鈕保持啟用並可核准成功｜關鍵斷言：frontend/e2e/uat-p0-fixes.spec.ts:511 // AC-ASSERT: UATP0_S03_2 Stage 1 Gate Inbox disables approve/reject with SoD notice for gate author, disables with role-insufficient notice for unauthorized seller, and enables approval to active state for eligible non-author bu_owner｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p0-fixes/red-p1.md｜紅燈 commit d4fe2c3c2b94f3aacf2b53fd196b7b9076d9f2ef｜規格雜湊 08f4fb9c92252df2d8b3ae27676d643bb92d9632｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p0-fixes.spec.ts::UATP0_S03_2_Stage1GateInboxSoDAndRoleAuthzGuardrails｜expect.toBeDisabled｜expect(locator).toBeDisabled() failed
    - 測試 uat-p0-fixes.spec.ts::UATP0_S03_2_Stage1GateInboxSoDAndRoleAuthzGuardrails｜frontend/e2e/uat-p0-fixes.spec.ts:512｜通過｜資料模式：fake

### 以 sandbox／real 通過

- 無

### 未通過或核准例外（不計入通過）

- 無

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
