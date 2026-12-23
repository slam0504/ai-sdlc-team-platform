# 部分驗收（僅指定案例，非完整驗收）

本次只判定指定的案例，非完整驗收；不能用於 4.6／4.7 合併驗收。

## 結論與執行資訊

結論：通過

- 指定案例（3 個）：S1MVP_S02_1、S1MVP_S02_2、S1MVP_S02_3
- 必驗案例 3 個（指定共 3 個案例，核准例外 0 個；規格共 19 個案例）：通過 3 個、未通過 0 個
- 指令：bash scripts/run-acceptance-tests.sh {junit_dir}
- 開始：2026-12-23T11:14:52.294+08:00
- 結束：2026-12-23T11:14:54.778+08:00
- 測試指令結束碼：0
- HEAD：c2ebca4001437c86b3b1a14593add6700319a1a3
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
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/ac-runs/3f1e9448

## 未通過案例

- 無

## 核准例外

- 無

## 逐案例證據表

實際資料模式只是測試自己宣告的內容，宣告與程式碼是否一致需由審查核對。

### 紅燈證據綁定

- 紅燈 commit 51787fa5ef06e043d66415c71868bfe21330f27a 是 HEAD 的祖先；測試檔 git diff --stat（紅燈 commit 到 HEAD）：
     .../adapters/httpapi/p1_eventstore_test.go         | 45 +++++++++++++++++++---
     1 file changed, 40 insertions(+), 5 deletions(-)

### 以 fake 通過

- S1MVP_S02_1｜通過｜預期：`events` 寫入 14 欄信封、`audit_chain_head.last_event_seq` 連續遞增無缺口、雜湊鏈檢驗通過；直接執行 SQL `UPDATE`/`DELETE` `events` 被 PostgreSQL trigger 拒絕｜關鍵斷言：backend/internal/adapters/httpapi/p1_eventstore_test.go:134 // AC-ASSERT: S1MVP_S02_1 建立節點回傳 201 且初始狀態為 Proposed、版本為 1｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p1.md｜紅燈 commit 51787fa5ef06e043d66415c71868bfe21330f27a｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_1_EventStoreHashChainAndImmutability｜fail｜TestS1MVP_S02_1_EventStoreHashChainAndImmutability failed
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_1_EventStoreHashChainAndImmutability｜backend/internal/adapters/httpapi/p1_eventstore_test.go:94｜通過｜資料模式：fake
- S1MVP_S02_2｜通過｜預期：過期 `If-Match` 回傳 HTTP 409 `application/problem+json` 含 `current_version` 且 `last_event_seq` 零跳號；同 `Idempotency-Key` 同荷載重送回放原回應、異荷載重送回傳 HTTP 422｜關鍵斷言：backend/internal/adapters/httpapi/p1_eventstore_test.go:370 // AC-ASSERT: S1MVP_S02_2 併發過期 If-Match 僅一筆成功且另一筆回傳 409 application/problem+json 含 current_version=2｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p1.md｜紅燈 commit 51787fa5ef06e043d66415c71868bfe21330f27a｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency｜fail｜TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency failed
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency｜backend/internal/adapters/httpapi/p1_eventstore_test.go:273｜通過｜資料模式：fake
- S1MVP_S02_3｜通過｜預期：回傳 HTTP 400 或 422 RFC 9457 錯誤，不新增任何 `events` 列｜關鍵斷言：backend/internal/adapters/httpapi/p1_eventstore_test.go:519 // AC-ASSERT: S1MVP_S02_3 缺少 If-Match 標頭回傳 400 RFC 9457｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p1.md｜紅燈 commit 51787fa5ef06e043d66415c71868bfe21330f27a｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection｜fail｜TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection failed
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection｜backend/internal/adapters/httpapi/p1_eventstore_test.go:479｜通過｜資料模式：fake

### 以 sandbox／real 通過

- 無

### 未通過或核准例外（不計入通過）

- 無

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
