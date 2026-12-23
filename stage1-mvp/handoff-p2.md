# 交接紀錄：stage1-mvp-p2-auth-gate

- **一句話結論**：P2 實作與 BDD/TDD 雙向驗證完成待審查；`bash scripts/verify-phase.sh` exit 0（36 測試含 `-race` 全過）、`ac_trace.py --run --cases` exit 3（7/7 P2 案例通過），已推送至 `origin/feat/stage1-mvp-p2-auth-gate`（HEAD：`4d7165fd39e8839c1cbc1847d627b9379416d1ae`，紅燈 SHA：`a9be35389fdab0da04990b5ed9e8b495110127b0`）。
- **關鍵事實（最多 5 行）**：
  1. 實作範圍：OIDC PKCE S256 + RS256 JWKS fail-closed 驗證（`adapters/oidc/client.go`）、假目錄載入（`adapters/directory/seed_loader.go`）、`default_decision: deny` 授權器（`adapters/authz/authorizer.go`）、Web JWT `revocation_epoch` 與 `pat_...` SHA-256 即時撤銷（`application/authsvc/service.go`、`adapters/postgres/auth_store.go`、`adapters/httpapi/auth_handler.go`）、`GateDecision` 富聚合根與 SoD／雙迴圈邊界（`domain/gate/`、`application/gate/`、`adapters/postgres/gate_repo.go`、`adapters/httpapi/gate_handler.go`）、`ReviseNodeTx` 同交易下游 BFS `Stale` 傳播（`application/decision/service.go`）。
  2. Clean Architecture 與格式檢查：`gofmt -l backend` 空輸出、`grep -rn "internal/adapters" backend/internal/application backend/internal/domain` 為空、`go vet ./...` 通過。
  3. 階段測試驗證：`bash scripts/verify-phase.sh` 回傳 exit 0（`httpapi` 22、`postgres` 5、`application/decision` 1、`domain/decision` 4、`domain/gate` 4，合計 36 測試含 `-race` 全數通過）。
  4. 驗收追溯：`red-p2.md`（SHA `a9be35389fdab0da04990b5ed9e8b495110127b0`）7 案全紅（exit 0）；`acceptance-run-p2.md`（SHA `4d7165fd39e8839c1cbc1847d627b9379416d1ae`）7 案全過（exit 3，執行目錄 `.scratch/ac-runs/a1a3c444`）。
  5. 下一步：整合者提交 `records` worktree（`red-p2.md`、`acceptance-run-p2.md`、`handoff-p2.md`）並派發唯讀審查者審查 `4d7165fd39e8839c1cbc1847d627b9379416d1ae`。

- **目前狀態**：待審查（分支：`feat/stage1-mvp-p2-auth-gate`，最新 SHA：`4d7165fd39e8839c1cbc1847d627b9379416d1ae`）
- **基準起點**：`stage1-mvp-base-v3`（`0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc`）
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 紅燈證據 `red-p2.md` ｜ 驗收報告 `acceptance-run-p2.md`

## 1. 已做的決定
- **AuthZ 與 SoD 先於冪等**：`GateHandler.handleDecideGate` 於進入 `ExecuteIdempotent`（`LockScope -> Get -> Save`）前先行驗證 BU 存取、拒絕 `agent`/`auditor`/`platform_admin` 業務簽核及作者自審（含 Agent 的 `owner_user_id`），確保未授權請求回傳 403 且不觸碰 `idempotency_records`。
- **HTTP 冪等共用語意**：抽出 `serveIdempotentWrite` 供 `DecisionHandler` 與 `GateHandler` 共用嚴格標頭（`If-Match` / `Idempotency-Key`）、body 大小上限、JSON 大小寫重複鍵與 `DisallowUnknownFields` 檢查。
- **Web Session JWT 與 PAT 即時撤銷**：Web JWT 攜帶 `epoch` 對應 `directory_users.revocation_epoch`，停用帳號遞增 `revocation_epoch` 立即使所有舊 JWT 失效；`pat_...` 僅回傳明文一次，DB 僅存 SHA-256 雜湊，撤銷或 owner 停用後立即回傳 401。
- **同交易下游 STALE 傳播**：`DecisionNode.MarkStaleFromUpstream` 搭配 `application/decision.Service.propagateStaleTx` 以 visited 集合與最大深度 32 執行 BFS，沿 `depends_on`/`implements`/`supports` 在同一交易內將 `Active` 下游節點轉為 `Stale` 並寫入 `DecisionNodeMarkedStale`。
- **紅燈後測試微調**：移除 `TestS1MVP_S01_2_UnknownOrDisabledGmailRejected403` 的 `t.Run` 子測試包裝改為直接迴圈（保留兩項請求與全部斷言不變），避免 Go JUnit 產出未登記於 `stage1-mvp.tests.md` 的子測試名稱。

## 2. 已驗證／未驗證
- **已驗證**：
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 36 測試全過，受測 SHA：`4d7165fd39e8839c1cbc1847d627b9379416d1ae`）
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --red S1MVP_S01_1 S1MVP_S01_2 S1MVP_S01_3 S1MVP_S01_4 S1MVP_S03_1 S1MVP_S03_2 S1MVP_S03_3 --phase stage1-mvp-p2 ... --report .../red-p2.md` → exit 0（紅燈 SHA：`a9be35389fdab0da04990b5ed9e8b495110127b0`）
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S01_1 S1MVP_S01_2 S1MVP_S01_3 S1MVP_S01_4 S1MVP_S03_1 S1MVP_S03_2 S1MVP_S03_3 ... --report .../acceptance-run-p2.md` → exit 3（7 案全過，測試指令 exit 0，受測 SHA：`4d7165fd39e8839c1cbc1847d627b9379416d1ae`）
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P3–P5 尚未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交 `red-p2.md`、`acceptance-run-p2.md` 與 `handoff-p2.md`。
2. 整合者依草案 4.4 派發唯讀審查者對 `4d7165fd39e8839c1cbc1847d627b9379416d1ae` 進行 P2 獨立審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：本機測試 PostgreSQL 16 連線字串，預設由 `backend/internal/testutil/pgtest.go` 連線 `127.0.0.1:54329` 並為每個測試自動建立與清理獨立 schema。
- `MOCK_EMAIL_ALIASES`（選填）：`alias=canonical` 逗號分隔映射，供 `adapters/directory.ParseEmailAliases` 與 `postgres.WithEmailAliases` 映射真實測試信箱至假目錄帳號。
- `DEV_MOCK_LOGIN` / `APP_ENV`：`POST /api/v1/auth/dev-login` 僅在 `DEV_MOCK_LOGIN=true` 且 `APP_ENV != production` 時啟用。
