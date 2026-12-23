# 部分驗收（僅指定案例，非完整驗收）

本次只判定指定的案例，非完整驗收；不能用於 4.6／4.7 合併驗收。

## 結論與執行資訊

結論：通過

- 指定案例（4 個）：S1MVP_S05_1、S1MVP_S05_2、S1MVP_S06_1、S1MVP_S06_2
- 必驗案例 4 個（指定共 4 個案例，核准例外 0 個；規格共 19 個案例）：通過 4 個、未通過 0 個
- 指令：bash scripts/run-acceptance-tests.sh {junit_dir}
- 開始：2026-12-23T16:19:41.234+08:00
- 結束：2026-12-23T16:19:59.659+08:00
- 測試指令結束碼：0
- HEAD：a412488b845fbe8744bbfcfd087762b45364a053
- 規格：docs/acceptance/stage1-mvp.md
- 規格雜湊：460bb5bb1ae9951a887c8eacf29436fa33e394b2
- 核准紀錄版本：v1
- Python 版本：3.15.2
- 作業系統：Darwin
- ac_trace.py 路徑：/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py
- ac_trace.py 內容雜湊：2387219ccdf6e7a71a1372792325d8b18cc9857d
- ac_trace.py 所在 commit：b52b0ad4f05c39ead696d52f5f0808efad23b1ac
- ac_trace.py 位於受測工作目錄之外：是
- 執行型態：事後回放
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform-p4/.scratch/ac-runs/5e3976b9

## 未通過案例

- 無

## 核准例外

- 無

## 逐案例證據表

實際資料模式只是測試自己宣告的內容，宣告與程式碼是否一致需由審查核對。

### 紅燈證據綁定

- 紅燈 commit ab45453c6415b73fec81d85abc7cb91a1a0f17ed 是 HEAD 的祖先；測試檔 git diff --stat（紅燈 commit 到 HEAD）：
     .../internal/adapters/httpapi/p4_agent_mcp_test.go   | 20 +++++++++++++++++++-
     1 file changed, 19 insertions(+), 1 deletion(-)

### 以 fake 通過

- S1MVP_S05_1｜通過｜預期：依序儲存 `claude_code`、`codex`、`gemini_cli`、`cursor`、`custom_mcp` 後，查詢交接包回傳對應之設定格式（如 `.mcp.json`／`config.toml`／`settings.json`）與節點 Promise、Why、Rules、Corner Cases、`aggregate_version`、Gate 狀態｜關鍵斷言：backend/internal/adapters/httpapi/p4_agent_mcp_test.go:602 // AC-ASSERT: S1MVP_S05_1 更新 5 種支援 Agent 類型皆回傳 200｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p4.md｜紅燈 commit ab45453c6415b73fec81d85abc7cb91a1a0f17ed｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_1_SwitchFiveAgentTypesAndRenderHandoffPackage｜fail｜p4_agent_mcp_test.go:545: GET /api/v1/business-units status = 500, body={"type":"https://sdlc-control-plane.internal/problems/internal","title":"Internal Server…
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_1_SwitchFiveAgentTypesAndRenderHandoffPackage｜backend/internal/adapters/httpapi/p4_agent_mcp_test.go:508｜通過｜資料模式：fake
- S1MVP_S05_2｜通過｜預期：非法 `agent_type` 回傳 HTTP 422；跨 BU 請求無權限節點回傳 HTTP 403｜關鍵斷言：backend/internal/adapters/httpapi/p4_agent_mcp_test.go:744 // AC-ASSERT: S1MVP_S05_2 非法 agent_type 回傳 HTTP 422 application/problem+json｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p4.md｜紅燈 commit ab45453c6415b73fec81d85abc7cb91a1a0f17ed｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_2_InvalidAgentType422AndCrossBUHandoff403｜fail｜p4_agent_mcp_test.go:728: PUT invalid agent_type status = 500, want 422, body={"type":"https://sdlc-control-plane.internal/problems/internal","title":"Internal …
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_2_InvalidAgentType422AndCrossBUHandoff403｜backend/internal/adapters/httpapi/p4_agent_mcp_test.go:724｜通過｜資料模式：fake
- S1MVP_S06_1｜通過｜預期：唯讀工具回傳授權 BU 快照；`spec.propose` 建立 `Proposed` 節點並開立 `Gate1` `pending` 送審單，`events` 紀錄 `actor_role='agent'`、`actor_via='mcp'` 且 `actor_owner_user_id` 等於核發者｜關鍵斷言：backend/internal/adapters/httpapi/p4_agent_mcp_test.go:852 // AC-ASSERT: S1MVP_S06_1 spec.propose 建立 Proposed 節點與 Gate1 pending｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p4.md｜紅燈 commit ab45453c6415b73fec81d85abc7cb91a1a0f17ed｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_1_MCPReadToolsAndSpecProposeWithOwnerAttribution｜fail｜p4_agent_mcp_test.go:786: promise.read failed: status=200 body={"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"internal: not implemented"}],…
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_1_MCPReadToolsAndSpecProposeWithOwnerAttribution｜backend/internal/adapters/httpapi/p4_agent_mcp_test.go:776｜通過｜資料模式：fake
- S1MVP_S06_2｜通過｜預期：全數 fail-closed 拒絕回傳授權／前置條件錯誤，資料庫無任何非法狀態變更｜缺少關鍵斷言標記｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p4.md｜紅燈 commit ab45453c6415b73fec81d85abc7cb91a1a0f17ed｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_2_MCPFailClosedCrossBUApproveGateMissingGate2AndStaleEvidence｜fail｜p4_agent_mcp_test.go:1018: cross-BU promise.read invalid error or leak: {"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"internal: not implem…
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_2_MCPFailClosedCrossBUApproveGateMissingGate2AndStaleEvidence｜backend/internal/adapters/httpapi/p4_agent_mcp_test.go:898｜通過｜資料模式：fake

### 以 sandbox／real 通過

- 無

### 未通過或核准例外（不計入通過）

- 無

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
