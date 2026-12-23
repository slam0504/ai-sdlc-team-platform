# 核准紀錄：第一階段團隊協作平台 MVP（本地 Docker 版） v1

- 版本：v1
- 規格路徑：docs/acceptance/stage1-mvp.md
- 規格 commit：6195c4387fe63111135e1191e1f5700923762cd9
- 規格雜湊：460bb5bb1ae9951a887c8eacf29436fa33e394b2
- 核准日期：2026-12-23
- 使用者原話：「核准 v1 規格（commit 6195c43）：docs/acceptance/stage1-mvp.md 全部 19 項案例與 4 個區段，無人工例外。」
- 核准範圍：新增 19、修改 0、移除 0、未變 0；區段變動：開頭、案例展開檢查清單、人工例外申請、索取清單

## 接受的例外

| 案例 ID | 例外種類 | 剩餘風險 |
|---|---|---|

## 本版差異

- 摘要：新增 19、修改 0、移除 0、未變 0；區段變動：開頭、案例展開檢查清單、人工例外申請、索取清單

| 異動 | 項目 | 說明 | 來源 |
|---|---|---|---|
| 新增 | S1MVP_S01_1 | 目錄內有效 Gmail 帳號完成 OIDC Code + PKCE 登入 | 使用者需求模組 4（Gmail 登入＋假目錄） |
| 新增 | S1MVP_S01_2 | 未列於假目錄或狀態為 `disabled` 的 Gmail 登入 | 藍圖 `default_decision: deny` |
| 新增 | S1MVP_S01_3 | 已登入員工核發並撤銷個人 Agent Auth Token（`pat_...`） | 使用者需求模組 4（派發 Auth Token）與即時撤權 |
| 新增 | S1MVP_S01_4 | OIDC ID Token 簽章無效、`email_verified=false` 或 JWKS 端點逾時／500 | 外部相依失敗 fail-closed |
| 新增 | S1MVP_S02_1 | 建立並更新 Decision Node 後驗證事件鏈與不可變觸發器 | 藍圖 `db/ddl/event_store.sql` |
| 新增 | S1MVP_S02_2 | 併發過期 `If-Match` 更新與 `Idempotency-Key` 重送行為 | 藍圖樂觀鎖與冪等契約 |
| 新增 | S1MVP_S02_3 | 缺少 `If-Match`、傳入 `If-Match: "*"`、非法 `node_type` 或嘗試復活終態節點 | 藍圖狀態機不變量 |
| 新增 | S1MVP_S03_1 | 低風險草案經 `seller` 確認生效，且上游節點變更觸發下游 `Stale` | 藍圖 Risk-Tiered Dual-Loop |
| 新增 | S1MVP_S03_2 | 高風險 Gate（`Gate1` 與 `drop_paying_customer`）簽核權限與 SoD | 藍圖 `policy/gate-signoff-matrix.yaml` |
| 新增 | S1MVP_S03_3 | 節點低風險 Drop 在 `active_paying_customers` 為 0 與 1 的邊界判定 | 藍圖付費客戶保護邊界（G3） |
| 新增 | S1MVP_S04_1 | 跨 BU 隔離之 Pre-Prompt ACL 檢索過濾 | 使用者需求模組 2（全局知識庫＋提問權限範圍） |
| 新增 | S1MVP_S04_2 | 透過設定抽換共用 AI Provider（`mock` → `openai_compatible`） | 使用者需求模組 2（可抽換介面） |
| 新增 | S1MVP_S04_3 | 上游地端／外部 LLM 逾時或回傳 502，以及零 BU 權限帳號提問 | 外部相依失敗與權限不足 |
| 新增 | S1MVP_S05_1 | 切換 5 種支援 Agent 類型並產出對應設定與 `/goal` 工作參數包 | 使用者需求模組 3（使用者自選 Agent） |
| 新增 | S1MVP_S05_2 | 送入非法 `agent_type` 或請求無權限 BU 之節點交接包 | 無效輸入與權限不足 |
| 新增 | S1MVP_S06_1 | 以個人 `pat_...` 呼叫 `promise.read`、`goal.get_snapshot` 與 `spec.propose` | 藍圖 `mcp/tools.json` |
| 新增 | S1MVP_S06_2 | Agent 跨 BU 讀取、企圖核准 Gate、無 `Gate2 active` 呼叫 `goal.start` 或於 `Stale` 節點呼叫 `taskrun.submit_evidence` | 藍圖 Agent 權限上限與關卡不變量 |
| 新增 | S1MVP_S07_1 | Playwright 瀏覽器端到端操作核心 Web 控制面流程 | 真實入口路徑（Web UI） |
| 新增 | S1MVP_S07_2 | 本地 `docker-compose.yml` 啟動、migration、seed 與代理路由驗證 | 真實入口路徑（本地 Docker 部署） |
| 區段新增 | 區段：開頭 | 不影響案例指紋 | `bdd-acceptance` 規格骨架 |
| 區段新增 | 區段：案例展開檢查清單 | 不影響案例指紋 | `bdd-acceptance` 規格骨架 |
| 區段新增 | 區段：人工例外申請 | 不影響案例指紋 | `bdd-acceptance` 規格骨架 |
| 區段新增 | 區段：索取清單 | 不影響案例指紋 | `bdd-acceptance` 規格骨架 |

## 指紋表

| 項目 | 指紋 | 狀態 | 核准於 |
|---|---|---|---|
| S1MVP_S01_1 | b741248b40fd4bab66c800a8709fcccda68f9a9dd94599e2b8c2a03936d83ada | 有效 | v1 |
| S1MVP_S01_2 | 2b09cd3aeea177728b18e4fea8323e324b9d790df84a3d3775123f193b979fe7 | 有效 | v1 |
| S1MVP_S01_3 | d552d219e354151c715c730050a94d12cb7baf586576cc4cd2acc70df990c239 | 有效 | v1 |
| S1MVP_S01_4 | 32ada79e180f4136825514692ca5714f918dcc6edd0713b9f87a647fd49dc9ac | 有效 | v1 |
| S1MVP_S02_1 | b25c6303e7907f8cc71cde40f010804d14fb96c1d724d25a2887e10a1ba53e74 | 有效 | v1 |
| S1MVP_S02_2 | 0bcdb8d617d1f14932dc02bbe06f8811edbee44931d6a9799d9ae6c970920d443 | 有效 | v1 |
| S1MVP_S02_3 | 4ec45a6df2f05405ba6c9f73276461ae2e21d73fa9af9545f3623fdca4a05039 | 有效 | v1 |
| S1MVP_S03_1 | 62a762b4c8752b5bc39cad47ed09dcf55b949213a4203ee839132dfcbcc74d2c | 有效 | v1 |
| S1MVP_S03_2 | 7a32b2407f16d17772a25c2f6d19406374de499624a0c1b180256d1401a4bcdd | 有效 | v1 |
| S1MVP_S03_3 | 4527028ab44ed2b963ed3ec7aec81eb9cc5d20cef97200c00b845c1b0f766601 | 有效 | v1 |
| S1MVP_S04_1 | 65eb9b3b7f609f959c29ff3b6f37063ac0087b0cd087fd70d835616d98f5bf8f | 有效 | v1 |
| S1MVP_S04_2 | e0b41367fcfc0e7cb48af44c80fb0884ca373e715930bdd07b979954f8847684 | 有效 | v1 |
| S1MVP_S04_3 | 556b6039bf726012651f62e78128f6ee22b31464382d86bd3aab996e4283642f | 有效 | v1 |
| S1MVP_S05_1 | 8295c44a4fc8e7ec3f3e2cb393471713be470fb347477d0e0f83ebbc9280e3e3 | 有效 | v1 |
| S1MVP_S05_2 | f8d821b58ab4e0427c45d8b83f0510969a642adafeae062bd25ff172f71057f4 | 有效 | v1 |
| S1MVP_S06_1 | 3f53b9aa5cfae61254a0ce6c04775c5eb39e2359d14da2c4085d84a5c3bcd912 | 有效 | v1 |
| S1MVP_S06_2 | d15b8e0711dc5a42d168540de86e047e991ca5460ae18644a5f8fc4fa32692dd | 有效 | v1 |
| S1MVP_S07_1 | 3c68ca50ba054e6c1e89869d4fcbb6bfdb8f3f91168fba3ef6916012dccb8ed8 | 有效 | v1 |
| S1MVP_S07_2 | e2e1fad1622cd321028df1df8d525f27112f51f56c9ccce8ba015a46f3c45b1a | 有效 | v1 |
| 區段：開頭 | da018d1660a9fccf0038123730d08a01c59521769a5a9b09078b5730492d3e05 | 有效 | v1 |
| 區段：案例展開檢查清單 | f61b8f604f86dcd66cd518055da86d56996ecac0cc121b268ea60bb1c3fa47db | 有效 | v1 |
| 區段：人工例外申請 | ee5a7cd22f00fc36baa7315e1f84824c87342c8698b20e1d7b9b4d66ae417014 | 有效 | v1 |
| 區段：索取清單 | 08d703314c0213e6ed881f4e041c9612ac8e16ceefea3f1a8309b5625e8c901a | 有效 | v1 |
