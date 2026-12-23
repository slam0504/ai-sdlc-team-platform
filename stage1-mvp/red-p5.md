# 紅燈證據（--red）

結論：通過

本報告記錄選定案例的測試在目前 HEAD 全部失敗（紅燈）；只有結論為通過時才附證據區塊。

## 執行資訊

- 指令：bash scripts/run-acceptance-tests.sh {junit_dir} ./internal/e2e
- 開始：2026-12-23T16:39:30.284+08:00
- 結束：2026-12-23T16:41:42.823+08:00
- 測試指令結束碼：1
- HEAD：7e25ed517e40ae47a3fd68bdb271017cb7cd186b
- 規格：docs/acceptance/stage1-mvp.md
- 規格雜湊：460bb5bb1ae9951a887c8eacf29436fa33e394b2
- 核准紀錄版本：v1
- Python 版本：3.15.2
- 作業系統：Darwin
- ac_trace.py 路徑：/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py
- ac_trace.py 內容雜湊：2387219ccdf6e7a71a1372792325d8b18cc9857d
- ac_trace.py 所在 commit：1aa1438b3a7ccee3f57a9d758a4f7856f65bccb7
- ac_trace.py 位於受測工作目錄之外：是
- 執行型態：事後回放
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform-p5/.scratch/ac-runs/209e7284

## 紅燈結果

- S1MVP_S07_1｜stage1-mvp.spec.ts::S1MVP_S07_1_WebControlPlaneE2E｜failure｜expect.toBeVisible｜expect(locator).toBeVisible() failed
- S1MVP_S07_2｜github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestS1MVP_S07_2_DockerComposeStackHealthAndRouting｜failure｜fail｜p5_docker_compose_test.go:132: stack did not become healthy at http://127.0.0.1:58546/healthz within 120s (Get "http://127.0.0.1:58546/healthz": dial tcp 127.0.0.1:58546: connect: connection refused)

## 發現

- 無

## 證據區塊

```json ac-trace-evidence
{"mode": "red", "run_type": "事後回放", "head": "7e25ed517e40ae47a3fd68bdb271017cb7cd186b", "spec_path": "docs/acceptance/stage1-mvp.md", "spec_hash": "460bb5bb1ae9951a887c8eacf29436fa33e394b2", "approval_version": "v1", "cases": {"S1MVP_S07_1": [{"test": "stage1-mvp.spec.ts::S1MVP_S07_1_WebControlPlaneE2E", "result": "failure", "type": "expect.toBeVisible", "message": "expect(locator).toBeVisible() failed"}], "S1MVP_S07_2": [{"test": "github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestS1MVP_S07_2_DockerComposeStackHealthAndRouting", "result": "failure", "type": "fail", "message": "p5_docker_compose_test.go:132: stack did not become healthy at http://127.0.0.1:58546/healthz within 120s (Get \"http://127.0.0.1:58546/healthz\": dial tcp 127.0.0.1:58546: connect: connection refused)"}]}, "tool": {"path": "/Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py", "commit": "1aa1438b3a7ccee3f57a9d758a4f7856f65bccb7", "hash": "2387219ccdf6e7a71a1372792325d8b18cc9857d", "outside_worktree": true}, "external_tools": []}
```

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
