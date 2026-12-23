# 紅燈證據（--red）

結論：通過

本報告記錄選定案例的測試在目前 HEAD 全部失敗（紅燈）；只有結論為通過時才附證據區塊。

## 執行資訊

- 指令：bash scripts/run-acceptance-tests.sh {junit_dir} ./internal/adapters/httpapi
- 開始：2026-12-23T15:01:08.751+08:00
- 結束：2026-12-23T15:01:22.147+08:00
- 測試指令結束碼：1
- HEAD：ab45453c6415b73fec81d85abc7cb91a1a0f17ed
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
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform-p4/.scratch/ac-runs/fd1278a7

## 紅燈結果

- S1MVP_S05_1｜github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_1_SwitchFiveAgentTypesAndRenderHandoffPackage｜failure｜fail｜p4_agent_mcp_test.go:545: GET /api/v1/business-units status = 500, body={"type":"https://sdlc-control-plane.internal/problems/internal","title":"Internal Server Error","status":500,"detail":"internal server error","instance":"/api/v1/busine
- S1MVP_S05_2｜github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_2_InvalidAgentType422AndCrossBUHandoff403｜failure｜fail｜p4_agent_mcp_test.go:728: PUT invalid agent_type status = 500, want 422, body={"type":"https://sdlc-control-plane.internal/problems/internal","title":"Internal Server Error","status":500,"detail":"internal server error","instance":"/api/v1/
- S1MVP_S06_1｜github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_1_MCPReadToolsAndSpecProposeWithOwnerAttribution｜failure｜fail｜p4_agent_mcp_test.go:786: promise.read failed: status=200 body={"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"internal: not implemented"}],"isError":true}}
- S1MVP_S06_2｜github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_2_MCPFailClosedCrossBUApproveGateMissingGate2AndStaleEvidence｜failure｜fail｜p4_agent_mcp_test.go:1018: cross-BU promise.read invalid error or leak: {"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"internal: not implemented"}],"isError":true}}

## 發現

- 無

## 證據區塊

```json ac-trace-evidence
{"mode": "red", "run_type": "事後回放", "head": "ab45453c6415b73fec81d85abc7cb91a1a0f17ed", "spec_path": "docs/acceptance/stage1-mvp.md", "spec_hash": "460bb5bb1ae9951a887c8eacf29436fa33e394b2", "approval_version": "v1", "cases": {"S1MVP_S05_1": [{"test": "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_1_SwitchFiveAgentTypesAndRenderHandoffPackage", "result": "failure", "type": "fail", "message": "p4_agent_mcp_test.go:545: GET /api/v1/business-units status = 500, body={\"type\":\"https://sdlc-control-plane.internal/problems/internal\",\"title\":\"Internal Server Error\",\"status\":500,\"detail\":\"internal server error\",\"instance\":\"/api/v1/busine"}], "S1MVP_S05_2": [{"test": "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S05_2_InvalidAgentType422AndCrossBUHandoff403", "result": "failure", "type": "fail", "message": "p4_agent_mcp_test.go:728: PUT invalid agent_type status = 500, want 422, body={\"type\":\"https://sdlc-control-plane.internal/problems/internal\",\"title\":\"Internal Server Error\",\"status\":500,\"detail\":\"internal server error\",\"instance\":\"/api/v1/"}], "S1MVP_S06_1": [{"test": "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_1_MCPReadToolsAndSpecProposeWithOwnerAttribution", "result": "failure", "type": "fail", "message": "p4_agent_mcp_test.go:786: promise.read failed: status=200 body={\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"internal: not implemented\"}],\"isError\":true}}"}], "S1MVP_S06_2": [{"test": "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S06_2_MCPFailClosedCrossBUApproveGateMissingGate2AndStaleEvidence", "result": "failure", "type": "fail", "message": "p4_agent_mcp_test.go:1018: cross-BU promise.read invalid error or leak: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"internal: not implemented\"}],\"isError\":true}}"}]}, "tool": {"path": "/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py", "commit": "b52b0ad4f05c39ead696d52f5f0808efad23b1ac", "hash": "2387219ccdf6e7a71a1372792325d8b18cc9857d", "outside_worktree": true}, "external_tools": []}
```

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
