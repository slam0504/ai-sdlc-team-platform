# 紅燈證據（--red）

結論：通過

本報告記錄選定案例的測試在目前 HEAD 全部失敗（紅燈）；只有結論為通過時才附證據區塊。

## 執行資訊

- 指令：bash scripts/run-acceptance-tests.sh {junit_dir}
- 開始：2026-12-23T10:54:54.553+08:00
- 結束：2026-12-23T10:54:55.571+08:00
- 測試指令結束碼：1
- HEAD：51787fa5ef06e043d66415c71868bfe21330f27a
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
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform-p1/.scratch/ac-runs/6d636bab

## 紅燈結果

- S1MVP_S02_1｜github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_1_EventStoreHashChainAndImmutability｜failure｜fail｜TestS1MVP_S02_1_EventStoreHashChainAndImmutability failed
- S1MVP_S02_2｜github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency｜failure｜fail｜TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency failed
- S1MVP_S02_3｜github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection｜failure｜fail｜TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection failed

## 發現

- 無

## 證據區塊

```json ac-trace-evidence
{"mode": "red", "run_type": "事後回放", "head": "51787fa5ef06e043d66415c71868bfe21330f27a", "spec_path": "docs/acceptance/stage1-mvp.md", "spec_hash": "460bb5bb1ae9951a887c8eacf29436fa33e394b2", "approval_version": "v1", "cases": {"S1MVP_S02_1": [{"test": "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_1_EventStoreHashChainAndImmutability", "result": "failure", "type": "fail", "message": "TestS1MVP_S02_1_EventStoreHashChainAndImmutability failed"}], "S1MVP_S02_2": [{"test": "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency", "result": "failure", "type": "fail", "message": "TestS1MVP_S02_2_OptimisticLockConflict409AndIdempotency failed"}], "S1MVP_S02_3": [{"test": "github.com/slam0504/ai-sdlc-team-platform/backend/internal/adapters/httpapi::TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection", "result": "failure", "type": "fail", "message": "TestS1MVP_S02_3_InvalidHeadersNodeTypeAndTerminalResurrection failed"}]}, "tool": {"path": "/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py", "commit": "b52b0ad4f05c39ead696d52f5f0808efad23b1ac", "hash": "2387219ccdf6e7a71a1372792325d8b18cc9857d", "outside_worktree": true}, "external_tools": []}
```

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
