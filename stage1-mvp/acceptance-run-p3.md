# 部分驗收（僅指定案例，非完整驗收）

本次只判定指定的案例，非完整驗收；不能用於 4.6／4.7 合併驗收。

## 結論與執行資訊

結論：通過

- 指定案例（3 個）：S1MVP_S04_1、S1MVP_S04_2、S1MVP_S04_3
- 必驗案例 3 個（指定共 3 個案例，核准例外 0 個；規格共 19 個案例）：通過 3 個、未通過 0 個
- 指令：bash scripts/run-acceptance-tests.sh {junit_dir}
- 開始：2026-12-23T14:45:10.533+08:00
- 結束：2026-12-23T14:45:23.997+08:00
- 測試指令結束碼：0
- HEAD：efcc47b4418d0d88a9507be3b02ad0328ef5cff4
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
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform-p3/.scratch/ac-runs/af49a1ab

## 未通過案例

- 無

## 核准例外

- 無

## 逐案例證據表

實際資料模式只是測試自己宣告的內容，宣告與程式碼是否一致需由審查核對。

### 紅燈證據綁定

- 紅燈 commit 1e03db36cb72a018ae52bef17dcd75e8a3bfb038 是 HEAD 的祖先；測試檔 git diff --stat（紅燈 commit 到 HEAD）：
     .../internal/adapters/httpapi/p3_collab_ai_test.go   | 20 +++++++++++++++++++-
     1 file changed, 19 insertions(+), 1 deletion(-)

### 以 fake 通過

- S1MVP_S04_1｜通過｜預期：僅具 `bu-alpha` 權限之員工詢問「列出全公司所有專案承諾」時，送往 `llmprovider.Provider` 的檢索上下文與最終回答皆僅含 `bu-alpha` 節點、零洩漏 `bu-beta` 字串，並回傳 `acl_scope_applied` 與引用節點 ID｜關鍵斷言：backend/internal/adapters/httpapi/p3_collab_ai_test.go:331 // AC-ASSERT: S1MVP_S04_1 僅具 bu-alpha 權限員工提問應回傳 200｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p3.md｜紅燈 commit 1e03db36cb72a018ae52bef17dcd75e8a3bfb038｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_1_CrossBUAndGroupPrePromptACLIsolation｜fail｜p3_collab_ai_test.go:316: register spy provider: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_1_CrossBUAndGroupPrePromptACLIsolation｜backend/internal/adapters/httpapi/p3_collab_ai_test.go:303｜通過｜資料模式：fake
- S1MVP_S04_2｜通過｜預期：僅變更設定改為 `openai_compatible` 指向本機模擬推論伺服器（Ollama/vLLM 相容格式），提問回傳 200 與模擬伺服器生成內容，且回應標示正確 `provider` 與 `model`｜關鍵斷言：backend/internal/adapters/httpapi/p3_collab_ai_test.go:569 // AC-ASSERT: S1MVP_S04_2 切換 LLM_PROVIDER=openai_compatible 回傳 200 與模擬伺服器生成內容｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p3.md｜紅燈 commit 1e03db36cb72a018ae52bef17dcd75e8a3bfb038｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_2_SwappableProviderMockToOpenAICompatible｜fail｜p3_collab_ai_test.go:525: register mock: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_2_SwappableProviderMockToOpenAICompatible｜backend/internal/adapters/httpapi/p3_collab_ai_test.go:448｜通過｜資料模式：fake
- S1MVP_S04_3｜通過｜預期：LLM 端點逾時／502 時回傳 HTTP 503 RFC 9457 錯誤、服務存活且無髒寫入；無任何 BU 讀取權限者提問回傳 HTTP 403｜關鍵斷言：backend/internal/adapters/httpapi/p3_collab_ai_test.go:679 // AC-ASSERT: S1MVP_S04_3 上游 502 回傳 HTTP 503 application/problem+json｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p3.md｜紅燈 commit 1e03db36cb72a018ae52bef17dcd75e8a3bfb038｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_3_UpstreamLLMFailure503AndZeroBUForbidden403｜fail｜p3_collab_ai_test.go:639: register provider: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_3_UpstreamLLMFailure503AndZeroBUForbidden403｜backend/internal/adapters/httpapi/p3_collab_ai_test.go:598｜通過｜資料模式：fake

### 以 sandbox／real 通過

- 無

### 未通過或核准例外（不計入通過）

- 無

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
