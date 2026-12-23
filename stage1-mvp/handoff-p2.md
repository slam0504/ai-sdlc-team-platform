# 交接紀錄：stage1-mvp-p2-auth-gate

- **一句話結論**：已完成 `review-p2-r1.md` 全部 B1–B10 與 S1、S3、S4 修正；`bash scripts/verify-phase.sh` exit 0（含 `-race` 全數通過）、`ac_trace.py --run --cases` exit 3（7/7 P2 案例通過，JUnit 共 43 筆測試、0 失敗／錯誤／跳過），已推送至 `origin/feat/stage1-mvp-p2-auth-gate`（HEAD：`a88a1213d7a04ad395507ac3d62a240dfc58d0e3`，紅燈 SHA：`a9be35389fdab0da04990b5ed9e8b495110127b0`）。
- **關鍵事實（最多 5 行）**：
  1. B1–B4 安全與撤權修正：OIDC 固定驗證設定 `IssuerURL` 並檢核 Discovery 端點合法 URL；`NewAuthHandler` 改回傳 error 拒絕無密鑰正式環境且 HTTPS/production 強制 `Secure` Cookie；`DisableUser` 限同 BU 子集（`bu_owner`）並於同交易呼叫 `RevokeAllByOwner`；`UpsertUser` 採 `disabled OR EXCLUDED.disabled` 不還原已停用帳號。
  2. B5–B8 與 S1/S3 修正：`OpenGateTx` 依 `decision_node` 最新提案／修訂事件與 `OwnerUserID` 解析可信作者、比對目標版本與相容目標型別並驗證 `RequiredBindings`（含 `affected_paying_customer_count`）；`authorizer`/`gate` 全面封鎖含 `platform_admin` 多角色業務簽核；移除 STALE 32 層截斷（改以 `visited` 防循環與 1000 節點超限回錯回滾）；`MFAVerified` 由伺服器端驗證上下文寫入；`FindLatestActiveGate` 加上 `expires_at > NOW()`。
  3. B9/B10/S4 修正：`application/authsvc` 移除 `golang-jwt` 改注入 `ports/oidc.SessionTokenSigner`；`OpenGateCommand.Bindings` 與 `domain/gate` 改為 `[]gate.BindingEntry`（因 `ports/auditstore.GateDecisionView` 屬 P2 範圍外契約檔維持未改，由 `application/gate` 邊界轉換）；補齊 `p2_auth_gate_test.go` 5 項 AC-ASSERT、改 `t.Fatalf` 中止假目錄載入失敗，並新增 `oidc/client_test.go`、`p2_auth_gate_regression_test.go` 與 STALE 深度 34 層／交易回滾測試。
  4. Clean Architecture 與格式檢查：`gofmt -l backend` 空輸出、`grep -rn "golang-jwt\|internal/adapters" backend/internal/application backend/internal/domain` 無輸出、`go vet ./...` 通過。
  5. 下一步：整合者提交 `records` worktree（`acceptance-run-p2.md`、`handoff-p2.md`）並派發第 2 輪唯讀審查者審查 `a88a1213d7a04ad395507ac3d62a240dfc58d0e3`。

- **目前狀態**：待第 2 輪審查（分支：`feat/stage1-mvp-p2-auth-gate`，最新 SHA：`a88a1213d7a04ad395507ac3d62a240dfc58d0e3`）
- **基準起點**：`stage1-mvp-base-v3`（`0d2384fee1c0bcc14a00565e4d7f528d5b9f35fc`），並已同步整合分支契約更新 `92c715fcbdc62337a65131efcbf2161486dc0368`
- **相關連結**：規劃書 `stage1-mvp-plan-v1` ｜ 票單 `stage1-mvp-plan-v1` ｜ 紅燈證據 `red-p2.md` ｜ 第 1 輪審查 `review-p2-r1.md` ｜ 驗收報告 `acceptance-run-p2.md`

## 1. 本輪修正摘要（B1–B10、S1、S3、S4）
- **B1（`backend/internal/adapters/oidc/client.go`、`client_test.go`）**：`fetchDiscovery` 驗證 `doc.Issuer` 去除尾端 `/` 後嚴格等於 `c.cfg.IssuerURL` 且三個端點皆為合法 HTTP(S) URL；`ExchangeAndVerify` 一律以 `c.cfg.IssuerURL` 呼叫 `verifyIDToken`。
- **B2（`backend/internal/adapters/httpapi/auth_handler.go`）**：`NewAuthHandler` 回傳 `(*AuthHandler, error)`，僅當 `AllowInsecureDevDefaults && AppEnv != "production"` 才允許未提供密鑰之開發預設值，否則強制 `>= 32` bytes；PKCE Cookie 依 `CookieSecure || AppEnv=="production" || r.TLS != nil || X-Forwarded-Proto=="https"` 設定 `Secure`。
- **B3（`backend/internal/application/authsvc/service.go`、`adapters/authz/authorizer.go`）**：`DisableUser` 查詢目標帳號（無則 404），`platform_admin` 可跨 BU，僅具 `bu_owner` 須確認目標 `len(BUIDs) > 0` 且全為操作者 `BUIDs` 子集，否則回 403。
- **B4（`backend/internal/adapters/postgres/auth_store.go`、`application/authsvc/service.go`）**：`UpsertUser` 改為 `disabled = directory_users.disabled OR EXCLUDED.disabled` 且不覆寫 `revocation_epoch`；實作 `RevokeAllByOwner` 並由 `DisableUser` 於同一 `WithinTx` 內連同 `SetDisabled` 原子執行。
- **B5／B6（`backend/internal/application/gate/service.go`、`domain/gate/aggregate.go`、`adapters/httpapi/gate_handler.go`）**：`OpenGateTx` 針對 `decision_node` 強制檢查節點存在與 `TargetAggregateVersion == node.AggregateVersion`（不符 409），依節點最新提案／修訂事件（`DecisionNodeRevised`／`DecisionNodeProposed`）之有效作者及 `node.OwnerUserID` 決定 `AuthorUserID`；檢查 Gate 與目標型別相容性、`rule.RequiredBindings` 完整性及 `drop_paying_customer` 之 `affected_paying_customer_count == node.ActivePayingCustomers`（且 `> 0`）。
- **B7（`backend/internal/adapters/authz/authorizer.go`、`application/gate/service.go`、`domain/gate/aggregate.go`）**：非 `role_grant` Gate 只要完整角色集合含 `platform_admin`（或 `auditor`／`IsAgent`）一律回傳 403，不再因兼有其他業務角色而放行。
- **B8（`backend/internal/application/decision/service.go`、`service_stale_test.go`、`p2_auth_gate_regression_test.go`）**：移除 `depth >= 32` 截斷，以 `visited` 防循環走訪所有下游相依節點並設 1000 節點超限報錯回滾；補測 34 層線性鏈傳播與 PostgreSQL 下游寫入失敗原子回滾。
- **B9／S4（`backend/internal/adapters/httpapi/p2_auth_gate_test.go`）**：`LoadMockDirectory` 失敗改 `t.Fatalf`；強化 `S01_3` 第二枚 PAT 停用前 200 與 `/me/tokens` 無明文斷言、`S01_4` 無 session／token 斷言、`S03_1` `lifecycle_state == "Active"` 斷言、`S03_2` `Gate1` `pending` 斷言與兩位不同 `bu_owner` 缺 `seller` 仍 `pending` 後補 `seller` 轉 `active` 實證。
- **B10（`application/authsvc/service.go`、`application/gate/service.go`、`domain/gate/`）**：移除 `application/authsvc` 對 `golang-jwt/jwt/v5` 的依賴改為注入 `oidc.SessionTokenSigner`；`OpenGateCommand.Bindings` 與 `domain/gate` 全改為 `[]gate.BindingEntry`。（註：`ports/auditstore/store.go` 的 `GateDecisionView.Bindings` 屬 P2 允許清單外之共用契約檔未更動，於 `application/gate/service.go` 邊界進行型別轉換。）
- **S1／S3**：`DecideGateTx` 之 `MFAVerified` 由伺服器端 `Principal.MFAVerified` 寫入不採信請求偽造；`FindLatestActiveGate` 加上 `AND expires_at > NOW()`。

## 2. 已驗證／未驗證
- **已驗證**：
  - `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet ./...`、`go test -race -count=1 ./...` 全數通過，受測 SHA：`a88a1213d7a04ad395507ac3d62a240dfc58d0e3`）
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --run --cases S1MVP_S01_1 S1MVP_S01_2 S1MVP_S01_3 S1MVP_S01_4 S1MVP_S03_1 S1MVP_S03_2 S1MVP_S03_3 --spec docs/acceptance/stage1-mvp.md --approval /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-approval-v1.md --manifest docs/acceptance/stage1-mvp.tests.md --tests backend --red-evidence /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/red-p2.md --cmd "bash scripts/run-acceptance-tests.sh {junit_dir}" --report /Users/eason/playground/project/ai-sdlc-team-platform-records/stage1-mvp/acceptance-run-p2.md` → exit 3（7 案全過，測試指令 exit 0，JUnit 43 筆 0 失敗，受測 SHA：`a88a1213d7a04ad395507ac3d62a240dfc58d0e3`，執行目錄 `.scratch/ac-runs/9818b586`）
- **未驗證**：
  - 全量 19 案完整驗收（`--run` 不帶 `--cases`）→ P3–P5 尚未實作，留待後續階段整合完成後執行。

## 3. 下一步
1. 整合者於 `records` worktree 提交 `acceptance-run-p2.md` 與 `handoff-p2.md`。
2. 整合者依草案 4.4 派發第 2 輪唯讀審查者對 `a88a1213d7a04ad395507ac3d62a240dfc58d0e3` 進行審查。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- `TEST_DATABASE_URL`（選填）：本機測試 PostgreSQL 16 連線字串，預設由 `backend/internal/testutil/pgtest.go` 連線 `127.0.0.1:54329` 並為每個測試自動建立與清理獨立 schema。
- `MOCK_EMAIL_ALIASES`（選填）：`alias=canonical` 逗號分隔映射，供 `adapters/directory.ParseEmailAliases` 與 `postgres.WithEmailAliases` 映射真實測試信箱至假目錄帳號。
- `DEV_MOCK_LOGIN` / `APP_ENV`：`POST /api/v1/auth/dev-login` 僅在 `DEV_MOCK_LOGIN=true` 且 `APP_ENV != production` 時啟用。
