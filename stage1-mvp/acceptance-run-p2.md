# 部分驗收（僅指定案例，非完整驗收）

本次只判定指定的案例，非完整驗收；不能用於 4.6／4.7 合併驗收。

## 結論與執行資訊

結論：通過

- 指定案例（7 個）：S1MVP_S01_1、S1MVP_S01_2、S1MVP_S01_3、S1MVP_S01_4、S1MVP_S03_1、S1MVP_S03_2、S1MVP_S03_3
- 必驗案例 7 個（指定共 7 個案例，核准例外 0 個；規格共 19 個案例）：通過 7 個、未通過 0 個
- 指令：bash scripts/run-acceptance-tests.sh {junit_dir}
- 開始：2026-12-23T12:52:45.726+08:00
- 結束：2026-12-23T12:52:54.009+08:00
- 測試指令結束碼：0
- HEAD：bd9c40668e92cc9a1649d369ff20e2a0d170b4a5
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
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform-p2/.scratch/ac-runs/be24c266

## 未通過案例

- 無

## 核准例外

- 無

## 逐案例證據表

實際資料模式只是測試自己宣告的內容，宣告與程式碼是否一致需由審查核對。

### 紅燈證據綁定

- 紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0 是 HEAD 的祖先；測試檔 git diff --stat（紅燈 commit 到 HEAD）：
     .../internal/adapters/httpapi/p2_auth_gate_test.go | 319 +++++++++++++++++----
     1 file changed, 265 insertions(+), 54 deletions(-)
- 紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0 是 HEAD 的祖先；測試檔 git diff --stat（紅燈 commit 到 HEAD）：
    無差異

### 以 fake 通過

- S1MVP_S01_1｜通過｜預期：回傳 200 與有效 Web Session JWT，`/api/v1/me` 回傳與 `mock_directory.yaml` 一致的角色、BU 清單與群組｜關鍵斷言：backend/internal/adapters/httpapi/p2_auth_gate_test.go:445 // AC-ASSERT: S1MVP_S01_1 目錄內有效 Gmail 完成 PKCE OIDC 登入回傳 200 與 Web Session JWT｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md｜紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_1_GmailOIDCLoginAndMockDirectorySession｜fail｜p2_auth_gate_test.go:429: load mock directory: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_1_GmailOIDCLoginAndMockDirectorySession｜backend/internal/adapters/httpapi/p2_auth_gate_test.go:427｜通過｜資料模式：fake
- S1MVP_S01_2｜通過｜預期：回傳 HTTP 403 RFC 9457 `application/problem+json`（`default_decision: deny`），不派發 Session｜關鍵斷言：backend/internal/adapters/httpapi/p2_auth_gate_test.go:506 // AC-ASSERT: S1MVP_S01_2 非目錄或停用 Gmail 回傳 403 application/problem+json 且不派發 Session｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md｜紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_2_UnknownOrDisabledGmailRejected403｜fail｜p2_auth_gate_test.go:483: load mock directory: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_2_UnknownOrDisabledGmailRejected403｜backend/internal/adapters/httpapi/p2_auth_gate_test.go:481｜通過｜資料模式：fake
- S1MVP_S01_3｜通過｜預期：建立回傳明文 `pat_...` 一次、DB 僅存 SHA-256 雜湊並綁定 `owner_user_id`；撤銷該 Token 或停用 owner 後再次攜帶該 Token 呼叫受保護端點立即回傳 HTTP 401｜關鍵斷言：backend/internal/adapters/httpapi/p2_auth_gate_test.go:543 // AC-ASSERT: S1MVP_S01_3 核發 PAT 回傳明文 pat_... 一次並綁定 owner_user_id｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md｜紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_3_AgentPATIssuanceHashingAndImmediateRevocation｜fail｜p2_auth_gate_test.go:527: load mock directory: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_3_AgentPATIssuanceHashingAndImmediateRevocation｜backend/internal/adapters/httpapi/p2_auth_gate_test.go:524｜通過｜資料模式：fake
- S1MVP_S01_4｜通過｜預期：登入回呼 fail-closed 回傳 HTTP 401 或 503，不派發 Session 且不崩潰｜關鍵斷言：backend/internal/adapters/httpapi/p2_auth_gate_test.go:669 // AC-ASSERT: S1MVP_S01_4 ID Token 簽章無效 fail-closed 回傳 401｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md｜紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_4_OIDCInvalidSignatureUnverifiedEmailAndJWKSFailure｜fail｜p2_auth_gate_test.go:615: load mock directory: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S01_4_OIDCInvalidSignatureUnverifiedEmailAndJWKSFailure｜backend/internal/adapters/httpapi/p2_auth_gate_test.go:653｜通過｜資料模式：fake
- S1MVP_S03_1｜通過｜預期：`POST .../confirm` 將節點轉為 `Active`；上游節點更新後，透過 `depends_on`/`implements` 相連之下游節點自動轉為 `Stale` 並寫入 `stale_reason`｜關鍵斷言：backend/internal/adapters/httpapi/p2_auth_gate_test.go:769 // AC-ASSERT: S1MVP_S03_1 seller 呼叫 POST .../confirm 將低風險草案轉為 Active｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md｜紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S03_1_LowRiskSellerConfirmAndUpstreamStalePropagation｜fail｜p2_auth_gate_test.go:679: load mock directory: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S03_1_LowRiskSellerConfirmAndUpstreamStalePropagation｜backend/internal/adapters/httpapi/p2_auth_gate_test.go:721｜通過｜資料模式：fake
- S1MVP_S03_2｜通過｜預期：作者自審、`agent`、`auditor`、`platform_admin` 嘗試業務簽核一律回傳 HTTP 403；`drop_paying_customer` 僅有 1 票或缺 `seller` 時維持 `pending`，補齊 2 位合規不同簽核人含 `seller` 後轉為 `active`｜關鍵斷言：backend/internal/adapters/httpapi/p2_auth_gate_test.go:880 // AC-ASSERT: S1MVP_S03_2 開立高風險 Gate1 送審單回傳 201 與 pending 狀態｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md｜紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S03_2_HighRiskGateSoDAndDropPayingCustomerApproval｜fail｜p2_auth_gate_test.go:779: load mock directory: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S03_2_HighRiskGateSoDAndDropPayingCustomerApproval｜backend/internal/adapters/httpapi/p2_auth_gate_test.go:828｜通過｜資料模式：fake
- S1MVP_S03_3｜通過｜預期：`active_paying_customers=0` 時 `builder`/`seller` 可經低風險轉移進入 `Dropped`；`active_paying_customers=1` 時回傳 HTTP 403/422 強制改走 `drop_paying_customer` Gate｜關鍵斷言：backend/internal/domain/gate/p2_drop_boundary_test.go:31 // AC-ASSERT: S1MVP_S03_3 active_paying_customers=0 允許 builder 與 seller 走低風險 Drop｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md｜紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate::TestS1MVP_S03_3_DropPayingCustomerBoundary｜fail｜p2_drop_boundary_test.go:33: EvaluateDropPolicy(0, builder) unexpected err: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate::TestS1MVP_S03_3_DropPayingCustomerBoundary｜backend/internal/domain/gate/p2_drop_boundary_test.go:16｜通過｜資料模式：fake

### 以 sandbox／real 通過

- 無

### 未通過或核准例外（不計入通過）

- 無

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
