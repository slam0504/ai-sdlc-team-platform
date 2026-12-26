# 核准紀錄：Stage 2 AllWill 風格 AI-Native 決策工作空間 v1

- 版本：v1
- 規格路徑：docs/acceptance/stage2-allwill-workspace.md
- 規格 commit：1e8b49aaed33d0160eab8adc5792561c9eaedb50
- 規格雜湊：126e714b2d37805426afece3eff127559038c7db
- 核准日期：2026-12-26
- 使用者原話：「核准 stage2-allwill-workspace v1（1e8b49a）」
- 核准範圍：新增 11、修改 0、移除 0、未變 0；區段變動：開頭、案例展開檢查清單、人工例外申請、索取清單

## 接受的例外

| 案例 ID | 例外種類 | 剩餘風險 |
|---|---|---|

## 本版差異

- 摘要：新增 11、修改 0、移除 0、未變 0；區段變動：開頭、案例展開檢查清單、人工例外申請、索取清單

| 異動 | 項目 | 說明 | 來源 |
|---|---|---|---|
| 新增 | S2_S01_1 | 查詢 Workspace Map（Seller/Builder/Operations 統計、Map/List 切換資料）、Plans 進度與待決數、To Answer 與 Quick Chat | Stage 2 AllWill 工作空間需求 |
| 新增 | S2_S02_1 | Plan 三層訪談（Business→Product→Technical）、多選、Other、角色接力、結構化節點草稿與 Decisions Impact 預覽 | Stage 2 Plan/Clarify 與雙模式 AI 決策 |
| 新增 | S2_S02_2 | Group ACL 讀取隔離（非授權 Group 使用者查詢 Plan 或生成脈絡） | Stage 2 Group ACL 安全治理規範 |
| 新增 | S2_S02_3 | Group 跨角色接力 ACL（同授權 Group 不同角色接力作答，缺 Group 者遭拒） | Stage 2 Group ACL 安全治理規範 |
| 新增 | S2_S02_4 | 撤權後重播防護（ACL 檢核先於 `IdempotencyStore` 重播查詢） | Stage 2 Fail-Closed 安全治理規範 |
| 新增 | S2_S02_5 | 受限 Group 禁止發布（`visibility_group != bu.VisibilityGroup` 或 `source_groups` 含受限群組） | Stage 2 Group ACL 與 Stage 1 隔離邊界 |
| 新增 | S2_S03_1 | 高風險套用三組 Gate 映射（`promise_change` / `Gate1` / `drop_paying_customer`）、SoD 禁作者自簽、缺 binding Fail-Closed 與單一交易原子回滾 | Phase 1 盲點 1（8-Gate SoD）決策 |
| 新增 | S2_S04_1 | Operations 週報查詢、一鍵從回饋發起 Plan、跨 BU 403 與 `auditor` 權限邊界 | Phase 1 盲點 2（Operations Feedback Port）決策 |
| 新增 | S2_S05_1 | AllWill 深色 UI 端到端操作（Workspace 統計／Map-List、Plans、To Answer、Quick Chat、Plan 三欄訪談、Mindmap `New`/`Stale`/`Unchanged` 渲染與 Inline Gate 一鍵簽核） | Phase 1 盲點 3（AllWill UI/UX）決策 |
| 新增 | S2_S05_2 | 前端競態隔離（延遲回應期間切換 BU 或登出再以其他帳號登入，舊回應不覆寫當前狀態） | Stage 2 前端安全與競態不退化規範 |
| 新增 | S2_S06_1 | Docker Compose 套用 `002_stage2_allwill_workspace.up.sql`、Stage 2 API 與 SPA 入口端到端驗證 | 真實入口路徑（本地 Docker Compose 部署） |
| 區段新增 | 區段：開頭 | 不影響案例指紋 | `bdd-acceptance` 規格骨架 |
| 區段新增 | 區段：案例展開檢查清單 | 不影響案例指紋 | `bdd-acceptance` 規格骨架 |
| 區段新增 | 區段：人工例外申請 | 不影響案例指紋 | `bdd-acceptance` 規格骨架 |
| 區段新增 | 區段：索取清單 | 不影響案例指紋 | `bdd-acceptance` 規格骨架 |

## 指紋表

| 項目 | 指紋 | 狀態 | 核准於 |
|---|---|---|---|
| S2_S01_1 | 392f8413871e94c8d47aa654337cee5c3b4dbc0bf4a7254db8a3f35f279b6a15 | 有效 | v1 |
| S2_S02_1 | ae6f2198ab74b7aa60e7418a51678ae9b90fb893278128fd7ed5fe6c6be78945 | 有效 | v1 |
| S2_S02_2 | 53e199241bb50deb127f2608d340d509a1e8f1c2b45d07116f06eb84ff2627b2 | 有效 | v1 |
| S2_S02_3 | e68b721f3e88e6db154a247567bbe26a037e78cf4e826e3618cb67f81ca1dace | 有效 | v1 |
| S2_S02_4 | 290b60ca893189184d7f0ac7f19972f5cd75cf714c2352468995ea132bc6ca5f | 有效 | v1 |
| S2_S02_5 | 7fce8c2e87ad0651979f9cac0d1377da4e7e972b6eae3bc9dd63eaa0b843884e | 有效 | v1 |
| S2_S03_1 | 3db835e7dfe01821dec550375c491086b08c684b959959aa18c63e0af4a4934f | 有效 | v1 |
| S2_S04_1 | aa6895d38216aa59c7c8c9b1c250aa2273916d2e409d2badee56837fdbd6b0a0 | 有效 | v1 |
| S2_S05_1 | 301a0ad6caae95385a292c4c96d8233eeacd5ee18bdcb8aa42127f12e851443d | 有效 | v1 |
| S2_S05_2 | 0c09491329393981d5b662e63f60c31d87fa7e2f168749f22e3f4fde5a87d72d | 有效 | v1 |
| S2_S06_1 | 69acb73f3276b7ae1b8b179ec147d64d5683f09749308ca762e759610bb812ec | 有效 | v1 |
| 區段：開頭 | 5dfffa98f4ad0b9a5fefd95e0e548ab4d7afd41ecd28be3eadf6febf48fc8a55 | 有效 | v1 |
| 區段：案例展開檢查清單 | a84c61b551378fae155c3f512ec646da93b2ec423c5d629552cb6fe654855a50 | 有效 | v1 |
| 區段：人工例外申請 | ee5a7cd22f00fc36baa7315e1f84824c87342c8698b20e1d7b9b4d66ae417014 | 有效 | v1 |
| 區段：索取清單 | 08d703314c0213e6ed881f4e041c9612ac8e16ceefea3f1a8309b5625e8c901a | 有效 | v1 |
