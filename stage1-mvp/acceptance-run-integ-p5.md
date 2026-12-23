# 完整驗收（--run）

## 結論與執行資訊

結論：通過

- 必驗案例 19 個（規格共 19 個案例，核准例外 0 個）：通過 19 個、未通過 0 個
- 指令：bash scripts/run-acceptance-tests.sh {junit_dir}
- 開始：2026-12-23T17:42:39.958+08:00
- 結束：2026-12-23T17:43:09.418+08:00
- 測試指令結束碼：0
- HEAD：ac6f372ff11b0fe3f13fcdb5a2b12ab0b495603e
- 規格：docs/acceptance/stage1-mvp.md
- 規格雜湊：460bb5bb1ae9951a887c8eacf29436fa33e394b2
- 核准紀錄版本：v1
- Python 版本：3.15.2
- 作業系統：Darwin
- ac_trace.py 路徑：/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py
- ac_trace.py 內容雜湊：2387219ccdf6e7a71a1372792325d8b18cc9857d
- ac_trace.py 所在 commit：d4d3b564e6a329065244dd87d438892330a3656e
- ac_trace.py 位於受測工作目錄之外：是
- 執行型態：事後回放
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform/.scratch/ac-runs/415e5c22

## 未通過案例

- 無

## 核准例外

- 無

## 逐案例證據表

實際資料模式只是測試自己宣告的內容，宣告與程式碼是否一致需由審查核對。

### 紅燈證據綁定

- 紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0 不是 HEAD 的祖先；經 squash commit 8a7174fe282fb25e02b92a2c141a23268a1f361c（Phase stage1-mvp-p2、Reviewed-SHA 9ca236bed0dd58217669e5e7bb570425fd132d73）追溯，測試檔在 Reviewed-SHA 與 HEAD 相同
- 紅燈 commit 51787fa5ef06e043d66415c71868bfe21330f27a 不是 HEAD 的祖先；經 squash commit 10327333fbf7b4f635ac45a27966f1de40a5b5c3（Phase stage1-mvp-p1、Reviewed-SHA cddc7f317c6615b6c3a935757480ac621b244da7）追溯，測試檔在 Reviewed-SHA 與 HEAD 相同
- 紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0 不是 HEAD 的祖先；經 squash commit 8a7174fe282fb25e02b92a2c141a23268a1f361c（Phase stage1-mvp-p2、Reviewed-SHA 9ca236bed0dd58217669e5e7bb570425fd132d73）追溯，測試檔在 Reviewed-SHA 與 HEAD 相同
- 紅燈 commit 1e03db36cb72a018ae52bef17dcd75e8a3bfb038 不是 HEAD 的祖先；經 squash commit 2724aa35e17bb0875cf22dad25b3e7fd41b78904（Phase stage1-mvp-p3、Reviewed-SHA efcc47b4418d0d88a9507be3b02ad0328ef5cff4）追溯，測試檔在 Reviewed-SHA 與 HEAD 相同
- 紅燈 commit ab45453c6415b73fec81d85abc7cb91a1a0f17ed 不是 HEAD 的祖先；經 squash commit c1ba6770a51bf930e400714cc159bf87098b9575（Phase stage1-mvp-p4、Reviewed-SHA a412488b845fbe8744bbfcfd087762b45364a053）追溯，測試檔在 Reviewed-SHA 與 HEAD 相同
- 紅燈 commit 7e25ed517e40ae47a3fd68bdb271017cb7cd186b 不是 HEAD 的祖先；經 squash commit ac6f372ff11b0fe3f13fcdb5a2b12ab0b495603e（Phase stage1-mvp-p5、Reviewed-SHA 6cadafaa47affcb6d77cab2005b9a0f0cc2c76aa）追溯，測試檔在 Reviewed-SHA 與 HEAD 相同
- 紅燈 commit 7e25ed517e40ae47a3fd68bdb271017cb7cd186b 不是 HEAD 的祖先；經 squash commit ac6f372ff11b0fe3f13fcdb5a2b12ab0b495603e（Phase stage1-mvp-p5、Reviewed-SHA 6cadafaa47affcb6d77cab2005b9a0f0cc2c76aa）追溯，測試檔在 Reviewed-SHA 與 HEAD 相同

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
- S1MVP_S02_1｜通過｜預期：`events` 寫入 14 欄信封、`audit_chain_head.last_event_seq` 連續遞增無缺口、雜湊鏈檢驗通過；直接執行 SQL `UPDATE`/`DELETE` `events` 被 PostgreSQL trigger 拒絕｜關鍵斷言：backend/internal/adapters/httpapi/p1_eventstore_test.go:134 // AC-ASSERT: S1MVP_S02_1 建立節點回傳 201 且初始狀態為 Proposed、版本為 1｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p1.md｜紅燈 commit 51787fa5ef06e043d66415c71868bfe21330f27a｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_1_EventStoreHashChainAndImmutability｜fail｜TestS1MVP_S02_1_EventStoreHashChainAndImmutability failed
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_1_EventStoreHashChainAndImmutability｜backend/internal/adapters/httpapi/p1_eventstore_test.go:94｜通過｜資料模式：fake
- S1MVP_S02_2｜通過｜預期：過期 `If-Match` 回傳 HTTP 409 `application/problem+json` 含 `current_version` 且 `last_event_seq` 零跳號；同 `Idempotency-Key` 同荷載重送回放原回應、異荷載重送回傳 HTTP 422｜關鍵斷言：backend/internal/adapters/httpapi/p1_eventstore_test.go:370 // AC-ASSERT: S1MVP_S02_2 併發過期 If-Match 僅一筆成功且另一筆回傳 409 application/problem+json 含 current_version=2｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p1.md｜紅燈 commit 51787fa5ef06e043d66415c71868bfe21330f27a｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency｜fail｜TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency failed
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency｜backend/internal/adapters/httpapi/p1_eventstore_test.go:273｜通過｜資料模式：fake
- S1MVP_S02_3｜通過｜預期：回傳 HTTP 400 或 422 RFC 9457 錯誤，不新增任何 `events` 列｜關鍵斷言：backend/internal/adapters/httpapi/p1_eventstore_test.go:519 // AC-ASSERT: S1MVP_S02_3 缺少 If-Match 標頭回傳 400 RFC 9457｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p1.md｜紅燈 commit 51787fa5ef06e043d66415c71868bfe21330f27a｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection｜fail｜TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection failed
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection｜backend/internal/adapters/httpapi/p1_eventstore_test.go:479｜通過｜資料模式：fake
- S1MVP_S03_1｜通過｜預期：`POST .../confirm` 將節點轉為 `Active`；上游節點更新後，透過 `depends_on`/`implements` 相連之下游節點自動轉為 `Stale` 並寫入 `stale_reason`｜關鍵斷言：backend/internal/adapters/httpapi/p2_auth_gate_test.go:769 // AC-ASSERT: S1MVP_S03_1 seller 呼叫 POST .../confirm 將低風險草案轉為 Active｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md｜紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S03_1_LowRiskSellerConfirmAndUpstreamStalePropagation｜fail｜p2_auth_gate_test.go:679: load mock directory: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S03_1_LowRiskSellerConfirmAndUpstreamStalePropagation｜backend/internal/adapters/httpapi/p2_auth_gate_test.go:721｜通過｜資料模式：fake
- S1MVP_S03_2｜通過｜預期：作者自審、`agent`、`auditor`、`platform_admin` 嘗試業務簽核一律回傳 HTTP 403；`drop_paying_customer` 僅有 1 票或缺 `seller` 時維持 `pending`，補齊 2 位合規不同簽核人含 `seller` 後轉為 `active`｜關鍵斷言：backend/internal/adapters/httpapi/p2_auth_gate_test.go:880 // AC-ASSERT: S1MVP_S03_2 開立高風險 Gate1 送審單回傳 201 與 pending 狀態｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md｜紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S03_2_HighRiskGateSoDAndDropPayingCustomerApproval｜fail｜p2_auth_gate_test.go:779: load mock directory: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S03_2_HighRiskGateSoDAndDropPayingCustomerApproval｜backend/internal/adapters/httpapi/p2_auth_gate_test.go:828｜通過｜資料模式：fake
- S1MVP_S03_3｜通過｜預期：`active_paying_customers=0` 時 `builder`/`seller` 可經低風險轉移進入 `Dropped`；`active_paying_customers=1` 時回傳 HTTP 403/422 強制改走 `drop_paying_customer` Gate｜關鍵斷言：backend/internal/domain/gate/p2_drop_boundary_test.go:31 // AC-ASSERT: S1MVP_S03_3 active_paying_customers=0 允許 builder 與 seller 走低風險 Drop｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md｜紅燈 commit a9be35389fdab0da04990b5ed9e8b495110127b0｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate::TestS1MVP_S03_3_DropPayingCustomerBoundary｜fail｜p2_drop_boundary_test.go:33: EvaluateDropPolicy(0, builder) unexpected err: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/domain/gate::TestS1MVP_S03_3_DropPayingCustomerBoundary｜backend/internal/domain/gate/p2_drop_boundary_test.go:16｜通過｜資料模式：fake
- S1MVP_S04_1｜通過｜預期：僅具 `bu-alpha` 權限之員工詢問「列出全公司所有專案承諾」時，送往 `llmprovider.Provider` 的檢索上下文與最終回答皆僅含 `bu-alpha` 節點、零洩漏 `bu-beta` 字串，並回傳 `acl_scope_applied` 與引用節點 ID｜關鍵斷言：backend/internal/adapters/httpapi/p3_collab_ai_test.go:331 // AC-ASSERT: S1MVP_S04_1 僅具 bu-alpha 權限員工提問應回傳 200｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p3.md｜紅燈 commit 1e03db36cb72a018ae52bef17dcd75e8a3bfb038｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_1_CrossBUAndGroupPrePromptACLIsolation｜fail｜p3_collab_ai_test.go:316: register spy provider: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_1_CrossBUAndGroupPrePromptACLIsolation｜backend/internal/adapters/httpapi/p3_collab_ai_test.go:303｜通過｜資料模式：fake
- S1MVP_S04_2｜通過｜預期：僅變更設定改為 `openai_compatible` 指向本機模擬推論伺服器（Ollama/vLLM 相容格式），提問回傳 200 與模擬伺服器生成內容，且回應標示正確 `provider` 與 `model`｜關鍵斷言：backend/internal/adapters/httpapi/p3_collab_ai_test.go:569 // AC-ASSERT: S1MVP_S04_2 切換 LLM_PROVIDER=openai_compatible 回傳 200 與模擬伺服器生成內容｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p3.md｜紅燈 commit 1e03db36cb72a018ae52bef17dcd75e8a3bfb038｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_2_SwappableProviderMockToOpenAICompatible｜fail｜p3_collab_ai_test.go:525: register mock: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_2_SwappableProviderMockToOpenAICompatible｜backend/internal/adapters/httpapi/p3_collab_ai_test.go:448｜通過｜資料模式：fake
- S1MVP_S04_3｜通過｜預期：LLM 端點逾時／502 時回傳 HTTP 503 RFC 9457 錯誤、服務存活且無髒寫入；無任何 BU 讀取權限者提問回傳 HTTP 403｜關鍵斷言：backend/internal/adapters/httpapi/p3_collab_ai_test.go:679 // AC-ASSERT: S1MVP_S04_3 上游 502 回傳 HTTP 503 application/problem+json｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p3.md｜紅燈 commit 1e03db36cb72a018ae52bef17dcd75e8a3bfb038｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_3_UpstreamLLMFailure503AndZeroBUForbidden403｜fail｜p3_collab_ai_test.go:639: register provider: not implemented
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S04_3_UpstreamLLMFailure503AndZeroBUForbidden403｜backend/internal/adapters/httpapi/p3_collab_ai_test.go:598｜通過｜資料模式：fake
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
- S1MVP_S07_1｜通過｜預期：登入後於 UI 建立決策節點、在共用 AI 頁提問驗證僅顯示授權 BU 來源、在 Agent 設定頁切換 `codex`／`claude_code` 並產生個人 `pat_...` 與交接包、在稽核頁確認雜湊鏈驗證狀態為 `VALID`，零 console error｜關鍵斷言：frontend/e2e/stage1-mvp.spec.ts:304 // AC-ASSERT: S1MVP_S07_1 Real Chromium E2E verifies dev-login, decision node creation, cross-BU isolated Collab AI, agent profile switching (codex/claude_code), PAT issuance & revocation, handoff package without plaintext PAT, audit chain VALID, and zero console/page errors｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p5.md｜紅燈 commit 7e25ed517e40ae47a3fd68bdb271017cb7cd186b｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：stage1-mvp.spec.ts::S1MVP_S07_1_WebControlPlaneE2E｜expect.toBeVisible｜expect(locator).toBeVisible() failed
    - 測試 stage1-mvp.spec.ts::S1MVP_S07_1_WebControlPlaneE2E｜frontend/e2e/stage1-mvp.spec.ts:305｜通過｜資料模式：fake
- S1MVP_S07_2｜通過｜預期：`docker compose up -d --build` 後 `/healthz` 回傳 200、`GET http://localhost:<port>/` 載入 SPA、`/api/v1/health` 驗證 DB 連線與 seed 載入完成，測試結束自動清理容器與測試 volume｜關鍵斷言：backend/internal/e2e/p5_docker_compose_test.go:111 // AC-ASSERT: S1MVP_S07_2 Docker Compose builds and boots postgres + api + web, passes /healthz, serves React SPA at /, verifies DB & seed via /api/v1/health, verifies dev-login + /api/v1/me, verifies /mcp fails closed 401 without token, and tears down cleanly｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p5.md｜紅燈 commit 7e25ed517e40ae47a3fd68bdb271017cb7cd186b｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestS1MVP_S07_2_DockerComposeStackHealthAndRouting｜fail｜p5_docker_compose_test.go:132: stack did not become healthy at http://127.0.0.1:58546/healthz within 120s (Get "http://127.0.0.1:58546/healthz": dial tcp 127.0.…
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestS1MVP_S07_2_DockerComposeStackHealthAndRouting｜backend/internal/e2e/p5_docker_compose_test.go:112｜通過｜資料模式：fake

### 以 sandbox／real 通過

- 無

### 未通過或核准例外（不計入通過）

- 無

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
