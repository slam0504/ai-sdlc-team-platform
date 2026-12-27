# 完整驗收（--run）

## 結論與執行資訊

結論：通過

- 必驗案例 6 個（規格共 6 個案例，核准例外 0 個）：通過 6 個、未通過 0 個
- 指令：cd frontend && PLAYWRIGHT_JUNIT_OUTPUT_NAME={junit_dir}/playwright.xml npx playwright test e2e/uat-p1-construction-pack.spec.ts
- 開始：2026-12-27T23:17:30.224+08:00
- 結束：2026-12-27T23:17:46.410+08:00
- 測試指令結束碼：0
- HEAD：ab3c8c638246034f47bfc755e1f7be667ab8ae99
- 規格：docs/acceptance/uat-p1-construction-pack.md
- 規格雜湊：5396fc99aabcf9209e279edf6db6b4265f5b7c82
- 核准紀錄版本：v1
- Python 版本：3.15.2
- 作業系統：Darwin
- ac_trace.py 路徑：/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py
- ac_trace.py 內容雜湊：2387219ccdf6e7a71a1372792325d8b18cc9857d
- ac_trace.py 所在 commit：ae20763260f7bd6fc0e26621ad1f68cf27a97b9f
- ac_trace.py 位於受測工作目錄之外：是
- 執行型態：事後回放
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform/.scratch/ac-runs/12cca349

## 未通過案例

- 無

## 核准例外

- 無

## 逐案例證據表

實際資料模式只是測試自己宣告的內容，宣告與程式碼是否一致需由審查核對。

### 紅燈證據綁定

- 紅燈 commit 61c4493a9064ad810a3b9e561b5340f131cbc9da 不是 HEAD 的祖先；經 squash commit ab3c8c638246034f47bfc755e1f7be667ab8ae99（Phase uat-p1-construction-pack-p1、Reviewed-SHA 2be5542f1f955ca5794746be1baac37e7425fad6）追溯，測試檔在 Reviewed-SHA 與 HEAD 相同

### 以 fake 通過

- UATP1_S01_1｜通過｜預期：在 `+ New Plan` 選擇 `data-testid="s2-domain-pack-select"` 為 `construction_epc` 後建立 Plan，Business／Product／Technical 三層分別出現營造專屬選項（如 `turnkey_epc`、`permit_diaphragm`、`bim_clash`）而非 `smb`/`canary`/`api`，完成三層作答後可正常進入 `ready` 並呈現 Impact Mindmap｜關鍵斷言：frontend/e2e/uat-p1-construction-pack.spec.ts:79 // AC-ASSERT: UATP1_S01_1 Selecting construction_epc in s2-domain-pack-select creates a Plan with construction three-tier questionnaire options (turnkey_epc, permit_diaphragm, bim_clash) rather than SaaS options, reaches ready status, and renders the Impact Mindmap｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p1-construction-pack/red-p1.md｜紅燈 commit 61c4493a9064ad810a3b9e561b5340f131cbc9da｜規格雜湊 5396fc99aabcf9209e279edf6db6b4265f5b7c82｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p1-construction-pack.spec.ts::UATP1_S01_1_ConstructionDomainPackPlanAndThreeTierQuestions｜expect.toBeVisible｜expect(locator).toBeVisible() failed
    - 測試 uat-p1-construction-pack.spec.ts::UATP1_S01_1_ConstructionDomainPackPlanAndThreeTierQuestions｜frontend/e2e/uat-p1-construction-pack.spec.ts:80｜通過｜資料模式：fake
- UATP1_S01_2｜通過｜預期：未切換範本（預設 `software_saas`）建立 Plan 時，三階段問卷仍產出既有 `-q-biz-1`（`smb`/`ent`）、`-q-prod-1`（`canary`/`runbook`）、`-q-tech-1`（`api`/`database`）選項 ID，確保既有測試零退化｜關鍵斷言：frontend/e2e/uat-p1-construction-pack.spec.ts:168 // AC-ASSERT: UATP1_S01_2 Keeping default software_saas domain pack preserves legacy SaaS questionnaire option IDs (smb/ent, canary/runbook, api/database) across all three tiers｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p1-construction-pack/red-p1.md｜紅燈 commit 61c4493a9064ad810a3b9e561b5340f131cbc9da｜規格雜湊 5396fc99aabcf9209e279edf6db6b4265f5b7c82｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p1-construction-pack.spec.ts::UATP1_S01_2_DefaultSoftwareSaasDomainPackBackwardCompatibility｜expect.toBeVisible｜expect(locator).toBeVisible() failed
    - 測試 uat-p1-construction-pack.spec.ts::UATP1_S01_2_DefaultSoftwareSaasDomainPackBackwardCompatibility｜frontend/e2e/uat-p1-construction-pack.spec.ts:169｜通過｜資料模式：fake
- UATP1_S02_1｜通過｜預期：在 Stage 1 `關卡簽核箱` 選擇 `promise_change` 後，無須展開 JSON 框，直接填寫結構化欄位（承諾摘要、影響摘要、Why 脈絡、合約總價 `850000000`、預估毛利率 `14.5%`、工期影響 `24個月`）並點擊 `開立關卡` 回傳 HTTP 201；關卡卡片呈現 `data-testid="gate-exec-summary-*"` 顯示合約總價、毛利率與工期｜關鍵斷言：frontend/e2e/uat-p1-construction-pack.spec.ts:229 // AC-ASSERT: UATP1_S02_1 Opening promise_change and Gate1 via structured GateInboxView fields without expanding raw JSON succeeds with HTTP 201 and displays gate-exec-summary without margin warning for 14.5%｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p1-construction-pack/red-p1.md｜紅燈 commit 61c4493a9064ad810a3b9e561b5340f131cbc9da｜規格雜湊 5396fc99aabcf9209e279edf6db6b4265f5b7c82｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p1-construction-pack.spec.ts::UATP1_S02_1_GateStructuredFormAndExecutiveDecisionCard｜expect.toBeHidden｜expect(locator).toBeHidden() failed
    - 測試 uat-p1-construction-pack.spec.ts::UATP1_S02_1_GateStructuredFormAndExecutiveDecisionCard｜frontend/e2e/uat-p1-construction-pack.spec.ts:230｜通過｜資料模式：fake
- UATP1_S02_2｜通過｜預期：開立 Gate 時填入預估毛利率 `9.5%`（低於 12% 底線），決策卡顯示 `data-testid="gate-margin-warning-*"` 紅線警示；同時展開 `data-testid="gate-bindings-json-toggle"` 後仍可存取 `data-testid="gate-bindings-input"` 直接檢視或覆寫 JSON｜關鍵斷言：frontend/e2e/uat-p1-construction-pack.spec.ts:297 // AC-ASSERT: UATP1_S02_2 Entering 9.5% margin displays gate-margin-warning with 12% redline notice, and expanding gate-bindings-json-toggle exposes synced gate-bindings-input for backward-compatible manual JSON editing｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p1-construction-pack/red-p1.md｜紅燈 commit 61c4493a9064ad810a3b9e561b5340f131cbc9da｜規格雜湊 5396fc99aabcf9209e279edf6db6b4265f5b7c82｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p1-construction-pack.spec.ts::UATP1_S02_2_GateMarginRedlineWarningAndJsonToggleCompatibility｜Error｜Test timeout of 90000ms exceeded.
    - 測試 uat-p1-construction-pack.spec.ts::UATP1_S02_2_GateMarginRedlineWarningAndJsonToggleCompatibility｜frontend/e2e/uat-p1-construction-pack.spec.ts:298｜通過｜資料模式：fake
- UATP1_S03_1｜通過｜預期：使用者 A 與使用者 B 同時開啟 `Quick Chat`，A 送出提問後，回答同時寫入所屬 BU 共享會議討論串；B 免重整於輪詢週期內在 `data-testid="s2-quick-chat-thread"` 自動看到 A 的提問與 AI 回答；跨 BU 帳號呼叫 `GET/POST .../meeting-chat` 一律回傳 HTTP 403｜關鍵斷言：frontend/e2e/uat-p1-construction-pack.spec.ts:360 // AC-ASSERT: UATP1_S03_1 User A posts in Quick Chat and User B automatically sees the shared question and AI answer in s2-quick-chat-thread without reload; cross-BU and auditor writes to meeting-chat return HTTP 403｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p1-construction-pack/red-p1.md｜紅燈 commit 61c4493a9064ad810a3b9e561b5340f131cbc9da｜規格雜湊 5396fc99aabcf9209e279edf6db6b4265f5b7c82｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p1-construction-pack.spec.ts::UATP1_S03_1_SharedMeetingQuickChatAndCrossBuIsolation｜expect.toBeVisible｜expect(locator).toBeVisible() failed
    - 測試 uat-p1-construction-pack.spec.ts::UATP1_S03_1_SharedMeetingQuickChatAndCrossBuIsolation｜frontend/e2e/uat-p1-construction-pack.spec.ts:361｜通過｜資料模式：fake
- UATP1_S03_2｜通過｜預期：使用者 A 與使用者 B 同時開啟同一節點的 `NodeDetailDrawer`，A 點擊「修訂內容」進入編輯後，B 免重整於 6 秒內在 `data-testid="s2-drawer-presence-bar"` 看到 A 的「編輯中」標記；A 取消編輯後狀態回退；唯讀稽核員送出 `editing` 或跨 BU 存取 Presence 回傳 HTTP 403｜關鍵斷言：frontend/e2e/uat-p1-construction-pack.spec.ts:459 // AC-ASSERT: UATP1_S03_2 Entering and exiting revision mode in NodeDetailDrawer updates User B's s2-drawer-presence-bar in real time without reload; auditor editing and cross-BU presence calls return HTTP 403｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p1-construction-pack/red-p1.md｜紅燈 commit 61c4493a9064ad810a3b9e561b5340f131cbc9da｜規格雜湊 5396fc99aabcf9209e279edf6db6b4265f5b7c82｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：uat-p1-construction-pack.spec.ts::UATP1_S03_2_NodeDrawerLivePresenceAndAuthzBoundaries｜expect.toBeVisible｜expect(locator).toBeVisible() failed
    - 測試 uat-p1-construction-pack.spec.ts::UATP1_S03_2_NodeDrawerLivePresenceAndAuthzBoundaries｜frontend/e2e/uat-p1-construction-pack.spec.ts:460｜通過｜資料模式：fake

### 以 sandbox／real 通過

- 無

### 未通過或核准例外（不計入通過）

- 無

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
