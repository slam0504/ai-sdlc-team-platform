# 部分驗收（僅指定案例，非完整驗收）

本次只判定指定的案例，非完整驗收；不能用於 4.6／4.7 合併驗收。

## 結論與執行資訊

結論：通過

- 指定案例（2 個）：S1MVP_S07_1、S1MVP_S07_2
- 必驗案例 2 個（指定共 2 個案例，核准例外 0 個；規格共 19 個案例）：通過 2 個、未通過 0 個
- 指令：bash scripts/run-acceptance-tests.sh {junit_dir} ./internal/e2e
- 開始：2026-12-23T16:44:25.883+08:00
- 結束：2026-12-23T16:44:51.597+08:00
- 測試指令結束碼：0
- HEAD：f5dabdff8f6e39676a5fe349c1c3114a5cd0095a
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
- 執行目錄：/Users/eason/playground/project/ai-sdlc-team-platform-p5/.scratch/ac-runs/f0b721b2

## 未通過案例

- 無

## 核准例外

- 無

## 逐案例證據表

實際資料模式只是測試自己宣告的內容，宣告與程式碼是否一致需由審查核對。

### 紅燈證據綁定

- 紅燈 commit 7e25ed517e40ae47a3fd68bdb271017cb7cd186b 是 HEAD 的祖先；測試檔 git diff --stat（紅燈 commit 到 HEAD）：
    無差異
- 紅燈 commit 7e25ed517e40ae47a3fd68bdb271017cb7cd186b 是 HEAD 的祖先；測試檔 git diff --stat（紅燈 commit 到 HEAD）：
    無差異

### 以 fake 通過

- S1MVP_S07_1｜通過｜預期：登入後於 UI 建立決策節點、在共用 AI 頁提問驗證僅顯示授權 BU 來源、在 Agent 設定頁切換 `codex`／`claude_code` 並產生個人 `pat_...` 與交接包、在稽核頁確認雜湊鏈驗證狀態為 `VALID`，零 console error｜關鍵斷言：frontend/e2e/stage1-mvp.spec.ts:304 // AC-ASSERT: S1MVP_S07_1 Real Chromium E2E verifies dev-login, decision node creation, cross-BU isolated Collab AI, agent profile switching (codex/claude_code), PAT issuance & revocation, handoff package without plaintext PAT, audit chain VALID, and zero console/page errors｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p5.md｜紅燈 commit 7e25ed517e40ae47a3fd68bdb271017cb7cd186b｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：stage1-mvp.spec.ts::S1MVP_S07_1_WebControlPlaneE2E｜expect.toBeVisible｜expect(locator).toBeVisible() failed
    - 測試 stage1-mvp.spec.ts::S1MVP_S07_1_WebControlPlaneE2E｜frontend/e2e/stage1-mvp.spec.ts:305｜通過｜資料模式：fake
- S1MVP_S07_2｜通過｜預期：`docker compose up -d --build` 後 `/healthz` 回傳 200、`GET http://localhost:<port>/` 載入 SPA、`/api/v1/health` 驗證 DB 連線與 seed 載入完成，測試結束自動清理容器與測試 volume｜關鍵斷言：backend/internal/e2e/p5_docker_compose_test.go:57 // AC-ASSERT: S1MVP_S07_2 Docker Compose builds and boots postgres + api + web, passes /healthz, serves React SPA at /, verifies DB & seed via /api/v1/health, verifies dev-login + /api/v1/me, verifies /mcp fails closed 401 without token, and tears down cleanly｜紅燈證據：/Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p5.md｜紅燈 commit 7e25ed517e40ae47a3fd68bdb271017cb7cd186b｜規格雜湊 460bb5bb1ae9951a887c8eacf29436fa33e394b2｜規格資料計畫：fake｜實際資料模式：fake
    - 紅燈失敗訊息：github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestS1MVP_S07_2_DockerComposeStackHealthAndRouting｜fail｜p5_docker_compose_test.go:132: stack did not become healthy at http://127.0.0.1:58546/healthz within 120s (Get "http://127.0.0.1:58546/healthz": dial tcp 127.0.…
    - 測試 github.com/slam0504/ai-sdlc-team-platform/backend/internal/e2e::TestS1MVP_S07_2_DockerComposeStackHealthAndRouting｜backend/internal/e2e/p5_docker_compose_test.go:58｜通過｜資料模式：fake

### 以 sandbox／real 通過

- 無

### 未通過或核准例外（不計入通過）

- 無

本報告只保證規格、測試清單、本次結果與紅燈證據之間的對照；測試是否真的驗證了預期行為，需由審查核對交付證據。
