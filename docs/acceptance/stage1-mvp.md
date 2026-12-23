# 驗收規格：第一階段團隊協作平台 MVP（本地 Docker 版）

- 主題：驗證四大模組（控制面與事件儲存、可抽換共用 AI 與群組 ACL、個人 AI Agent 設定與 MCP 參數交接、Gmail OAuth 與假目錄 Token 派發）於本地 Docker 環境端到端運作
- ID 前綴：S1MVP

## 案例展開檢查清單

| 項目 | 是否適用 | 對應情境或不適用原因 |
|---|---|---|
| 正常流程 | 適用 | S1MVP_S01_1、S1MVP_S01_3、S1MVP_S02_1、S1MVP_S03_1、S1MVP_S04_1、S1MVP_S04_2、S1MVP_S05_1、S1MVP_S06_1 |
| 輸入邊界值 | 適用 | S1MVP_S02_2（併發版本衝突與冪等重送邊界）、S1MVP_S03_3（`active_paying_customers` 為 0 與 1 的風險分流邊界） |
| 無效輸入 | 適用 | S1MVP_S02_3（缺 `If-Match`、`*`、非法型別與復活終態）、S1MVP_S05_2（非法 `agent_type`） |
| 權限不足 | 適用 | S1MVP_S01_2（未登錄或停用 Gmail）、S1MVP_S03_2（SoD 自審與禁止角色簽核）、S1MVP_S04_1、S1MVP_S04_3（跨 BU ACL）、S1MVP_S05_2（跨 BU 交接包）、S1MVP_S06_2（Agent 越權與缺 Gate） |
| 外部相依失敗 | 適用 | S1MVP_S01_4（OIDC/JWKS 簽章無效或端點失敗）、S1MVP_S04_3（共用 LLM 上游逾時或 5xx） |
| 重複或併發操作 | 適用 | S1MVP_S02_2（併發寫入 409 零跳號、`Idempotency-Key` 重送回放與荷載衝突 422） |
| 狀態轉換 | 適用 | S1MVP_S02_3（終態不可復活）、S1MVP_S03_1（`Proposed → Active` 與 `Active → Stale`）、S1MVP_S03_2（Gate `pending → active`）、S1MVP_S03_3（`Stale → Dropped`） |
| 真實入口路徑 | 適用 | S1MVP_S07_1（Playwright 瀏覽器端到端操作 Web UI 與 API）、S1MVP_S07_2（Docker Compose 啟動、健康檢查與路由端到端驗證） |

## 人工例外申請

無。

## 索取清單

無。

## S1MVP_S01 Gmail OAuth 登入、假目錄權限與 Auth Token 派發撤銷

```gherkin
Scenario: 員工以 Gmail OIDC 登入對照假目錄並派發／撤銷個人 Agent Auth Token
  Given 系統載入 seed/mock_directory.yaml 假目錄並連線至 OIDC Issuer
  When 員工以 Gmail 完成 Authorization Code + PKCE 登入並管理個人 Agent Auth Token
  Then 目錄內有效帳號取得對應角色與 BU 權限之 Session，非目錄或失效 OIDC 遭拒，撤銷 Token 或停用帳號後立即失效
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S1MVP_S01_1 | 目錄內有效 Gmail 帳號完成 OIDC Code + PKCE 登入 | 回傳 200 與有效 Web Session JWT，`/api/v1/me` 回傳與 `mock_directory.yaml` 一致的角色、BU 清單與群組 | 正常 | 新增 | integration | fake（本機 httptest 啟動 fake OIDC/JWKS server 簽發真實 RS256 ID Token） |
| S1MVP_S01_2 | 未列於假目錄或狀態為 `disabled` 的 Gmail 登入 | 回傳 HTTP 403 RFC 9457 `application/problem+json`（`default_decision: deny`），不派發 Session | 權限 | 新增 | integration | fake（同上，回傳未登記或已停用之 email claim） |
| S1MVP_S01_3 | 已登入員工核發並撤銷個人 Agent Auth Token（`pat_...`） | 建立回傳明文 `pat_...` 一次、DB 僅存 SHA-256 雜湊並綁定 `owner_user_id`；撤銷該 Token 或停用 owner 後再次攜帶該 Token 呼叫受保護端點立即回傳 HTTP 401 | 正常 | 新增 | API | fake（本機測試 PostgreSQL schema + HTTP API） |
| S1MVP_S01_4 | OIDC ID Token 簽章無效、`email_verified=false` 或 JWKS 端點逾時／500 | 登入回呼 fail-closed 回傳 HTTP 401 或 503，不派發 Session 且不崩潰 | 錯誤 | 新增 | integration | fake（本機 fake OIDC server 注入竄改簽章、未驗證 email 與 500 故障） |

## S1MVP_S02 集中式事件儲存、樂觀鎖併發與雜湊鏈完整性

```gherkin
Scenario: 所有寫入經由 PostgreSQL append-only Event Store 落地並受樂觀鎖與雜湊鏈保護
  Given PostgreSQL 16 已套用 Event Store 與投影 migration
  When 多個請求寫入或併發修改同一 Decision Node
  Then 合法寫入嚴格遞增 event_seq 並串接 SHA-256 雜湊鏈，版本衝突回傳 409 且零跳號，歷史事件不可被 SQL 修改或刪除
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S1MVP_S02_1 | 建立並更新 Decision Node 後驗證事件鏈與不可變觸發器 | `events` 寫入 14 欄信封、`audit_chain_head.last_event_seq` 連續遞增無缺口、雜湊鏈檢驗通過；直接執行 SQL `UPDATE`/`DELETE` `events` 被 PostgreSQL trigger 拒絕 | 正常 | 新增 | integration | fake（本機測試 PostgreSQL 16 獨立 schema） |
| S1MVP_S02_2 | 併發過期 `If-Match` 更新與 `Idempotency-Key` 重送行為 | 過期 `If-Match` 回傳 HTTP 409 `application/problem+json` 含 `current_version` 且 `last_event_seq` 零跳號；同 `Idempotency-Key` 同荷載重送回放原回應、異荷載重送回傳 HTTP 422 | 邊界 | 新增 | API | fake（本機測試 PostgreSQL 16 + 併發 goroutine HTTP 請求） |
| S1MVP_S02_3 | 缺少 `If-Match`、傳入 `If-Match: "*"`、非法 `node_type` 或嘗試復活終態節點 | 回傳 HTTP 400 或 422 RFC 9457 錯誤，不新增任何 `events` 列 | 錯誤 | 新增 | API | fake（本機測試 PostgreSQL 16 + HTTP API） |

## S1MVP_S03 雙迴圈風險分級、高風險 Gate 職責分離與 STALE 傳播

```gherkin
Scenario: 依風險分級執行低風險 Seller 快速確認或高風險 Gate 職責分離簽核，並於上游變動時傳播 STALE
  Given BU 內存在決策節點、Impact Edge 與 policy/gate-signoff-matrix.yaml 規則
  When 執行低風險確認、上游修訂或高風險 Gate 簽核
  Then 低風險草案直接生效並傳播下游 STALE，高風險 Gate 強制檢查角色與禁止自審
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S1MVP_S03_1 | 低風險草案經 `seller` 確認生效，且上游節點變更觸發下游 `Stale` | `POST .../confirm` 將節點轉為 `Active`；上游節點更新後，透過 `depends_on`/`implements` 相連之下游節點自動轉為 `Stale` 並寫入 `stale_reason` | 正常 | 新增 | API | fake（本機測試 PostgreSQL 16 + 種子 BU 與節點） |
| S1MVP_S03_2 | 高風險 Gate（`Gate1` 與 `drop_paying_customer`）簽核權限與 SoD | 作者自審、`agent`、`auditor`、`platform_admin` 嘗試業務簽核一律回傳 HTTP 403；`drop_paying_customer` 僅有 1 票或缺 `seller` 時維持 `pending`，補齊 2 位合規不同簽核人含 `seller` 後轉為 `active` | 權限 | 新增 | API | fake（本機測試 PostgreSQL 16 + 多角色 mock JWT） |
| S1MVP_S03_3 | 節點低風險 Drop 在 `active_paying_customers` 為 0 與 1 的邊界判定 | `active_paying_customers=0` 時 `builder`/`seller` 可經低風險轉移進入 `Dropped`；`active_paying_customers=1` 時回傳 HTTP 403/422 強制改走 `drop_paying_customer` Gate | 邊界 | 新增 | unit | fake（直接傳入領域狀態機與節點結構） |

## S1MVP_S04 可抽換共用 AI Agent 介面與跨 BU 群組權限過濾

```gherkin
Scenario: 共用 AI Agent 透過可抽換介面回答全公司知識庫問題，並嚴格於送入模型前套用提問者 BU／群組 ACL
  Given 知識庫同時存有 bu-alpha（機密規格）與 bu-beta（機密規格）節點
  When 不同權限的員工提問，或系統切換 LLM_PROVIDER 設定
  Then 送入 LLM Provider 的上下文絕不含提問者無權限之 BU／群組資料，切換 Provider 無須改碼，外部模型故障時安全降級回傳 503
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S1MVP_S04_1 | 跨 BU 隔離之 Pre-Prompt ACL 檢索過濾 | 僅具 `bu-alpha` 權限之員工詢問「列出全公司所有專案承諾」時，送往 `llmprovider.Provider` 的檢索上下文與最終回答皆僅含 `bu-alpha` 節點、零洩漏 `bu-beta` 字串，並回傳 `acl_scope_applied` 與引用節點 ID | 權限 | 新增 | integration | fake（本機測試 PostgreSQL 16 + Spy `llmprovider.Provider` 記錄送出之完整 prompt context） |
| S1MVP_S04_2 | 透過設定抽換共用 AI Provider（`mock` → `openai_compatible`） | 僅變更設定改為 `openai_compatible` 指向本機模擬推論伺服器（Ollama/vLLM 相容格式），提問回傳 200 與模擬伺服器生成內容，且回應標示正確 `provider` 與 `model` | 正常 | 新增 | integration | fake（本機 httptest 啟動 OpenAI `/v1/chat/completions` 相容模擬伺服器） |
| S1MVP_S04_3 | 上游地端／外部 LLM 逾時或回傳 502，以及零 BU 權限帳號提問 | LLM 端點逾時／502 時回傳 HTTP 503 RFC 9457 錯誤、服務存活且無髒寫入；無任何 BU 讀取權限者提問回傳 HTTP 403 | 錯誤 | 新增 | integration | fake（本機 httptest 模擬逾時與 502 故障端點） |

## S1MVP_S05 員工個人 AI Agent 設定檔與工作資料參數交接

```gherkin
Scenario: 員工自行選擇本機使用的 AI Agent 類型並取得對應格式之工作參數交接包
  Given 已登入員工擁有目標 BU 之讀取權限
  When 員工更新個人 Agent 類型設定並請求特定決策節點的工作參數交接包
  Then 系統持久化該員工偏好並依選定 Agent 類型輸出對應 MCP 設定片段與結構化工作參數
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S1MVP_S05_1 | 切換 5 種支援 Agent 類型並產出對應設定與 `/goal` 工作參數包 | 依序儲存 `claude_code`、`codex`、`gemini_cli`、`cursor`、`custom_mcp` 後，查詢交接包回傳對應之設定格式（如 `.mcp.json`／`config.toml`／`settings.json`）與節點 Promise、Why、Rules、Corner Cases、`aggregate_version`、Gate 狀態 | 正常 | 新增 | API | fake（本機測試 PostgreSQL 16 + HTTP API） |
| S1MVP_S05_2 | 送入非法 `agent_type` 或請求無權限 BU 之節點交接包 | 非法 `agent_type` 回傳 HTTP 422；跨 BU 請求無權限節點回傳 HTTP 403 | 錯誤 | 新增 | API | fake（本機測試 PostgreSQL 16 + HTTP API） |

## S1MVP_S06 個人 Agent MCP 端點權限上限與關卡執行

```gherkin
Scenario: 員工本機 Agent 以個人 Auth Token 透過 /mcp 讀寫並受 owner 權限上限與 Gate 規則約束
  Given 員工已核發綁定 owner_user_id 之個人 Agent Auth Token
  When 本機 Agent 透過 Streamable HTTP 呼叫 /mcp 唯讀與寫入工具
  Then 合法讀取與 spec.propose 留下具 owner_user_id 之事件並開立 pending Gate1，越權／缺 Gate／STALE 寫入皆 fail-closed 拒絕
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S1MVP_S06_1 | 以個人 `pat_...` 呼叫 `promise.read`、`goal.get_snapshot` 與 `spec.propose` | 唯讀工具回傳授權 BU 快照；`spec.propose` 建立 `Proposed` 節點並開立 `Gate1` `pending` 送審單，`events` 紀錄 `actor_role='agent'`、`actor_via='mcp'` 且 `actor_owner_user_id` 等於核發者 | 正常 | 新增 | API | fake（本機測試 PostgreSQL 16 + HTTP `/mcp` JSON-RPC 請求） |
| S1MVP_S06_2 | Agent 跨 BU 讀取、企圖核准 Gate、無 `Gate2 active` 呼叫 `goal.start` 或於 `Stale` 節點呼叫 `taskrun.submit_evidence` | 全數 fail-closed 拒絕回傳授權／前置條件錯誤，資料庫無任何非法狀態變更 | 權限 | 新增 | API | fake（本機測試 PostgreSQL 16 + HTTP `/mcp` JSON-RPC 請求） |

## S1MVP_S07 Web 控制面與本地 Docker 真實入口端到端驗證

```gherkin
Scenario: 透過真實瀏覽器與本地 Docker Compose 啟動整套系統並走完跨模組核心操作
  Given 系統經由 docker-compose.yml 啟動 PostgreSQL、Go API 與 React Web 前端
  When 使用者於瀏覽器操作看板、共用 AI 協作、個人 Agent 設定與稽核檢視
  Then 所有頁面與代理路由正常回應，端到端資料一致且雜湊鏈驗證通過
```

| 案例 ID | 描述 | 預期結果 | 類型 | 行為狀態 | 自動化手段 | 資料計畫 |
|---|---|---|---|---|---|---|
| S1MVP_S07_1 | Playwright 瀏覽器端到端操作核心 Web 控制面流程 | 登入後於 UI 建立決策節點、在共用 AI 頁提問驗證僅顯示授權 BU 來源、在 Agent 設定頁切換 `codex`／`claude_code` 並產生個人 `pat_...` 與交接包、在稽核頁確認雜湊鏈驗證狀態為 `VALID`，零 console error | 入口 | 新增 | 瀏覽器自動化 | fake（本機啟動真實 Go API + PostgreSQL 16 + Vite/Nginx 前端 + Playwright Chromium，使用 mock provider 與 dev/fake OIDC 登入） |
| S1MVP_S07_2 | 本地 `docker-compose.yml` 啟動、migration、seed 與代理路由驗證 | `docker compose up -d --build` 後 `/healthz` 回傳 200、`GET http://localhost:<port>/` 載入 SPA、`/api/v1/health` 驗證 DB 連線與 seed 載入完成，測試結束自動清理容器與測試 volume | 入口 | 新增 | integration | fake（本機 Docker Compose 以獨立測試 project name 與暫時 port 啟動並於 teardown 清除） |
