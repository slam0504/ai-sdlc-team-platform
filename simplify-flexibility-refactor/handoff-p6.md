# Handoff: M6 (`p6`) — 後端測試樣板瘦身與刪除 `platform` 薄轉發

- **分支**：`feat/simplify-flexibility-refactor-p6-test-slim`
- **受審 HEAD SHA**：`f267769e54fd52e7554ef3af4588757f6c96be20`
- **基準 SHA**：`4c51f4d5ed044bb1ccd55f39288473aa27d1e633`（tag `simplify-flexibility-refactor-base-v4`）
- **遠端推送**：已推送至 `origin/feat/simplify-flexibility-refactor-p6-test-slim`
- **工作目錄狀態**：`git status --porcelain` 為空（乾淨）

## 測試行數與 `Test*` 數量對照

| 指標 | Baseline (`0fcbc18`) | M6 重構前 (`4c51f4d`) | M6 重構後 (`f267769`) | 變化（M6 前 → 後） |
|---|---:|---:|---:|---:|
| `backend` `*_test.go` 總行數 | 17,636 | 21,872 | 20,096 | -1,776 行 |
| `backend` `func Test*` 數量 | 125 | 166 | 169 | +3（零刪除） |

註：`*_test.go` 淨減 1,776 行（含新增 `memstores_test.go` +48 行與 `http_harness_test.go` +58 行）；`docs/acceptance/stage1-mvp.tests.md` 全部 18 個 Go `TestS1MVP_*` 函式名稱與所在檔案位置皆未更動。

## 精簡與重構明細

### 1. 抽出共用 HTTP 測試 Harness（`backend/internal/testutil/httpharness/`）
- 新增獨立子套件 `package httpharness`（與 `package testutil` 隔離，無循環依賴）：
  - `fake_oidc.go`（220 行）：`FakeOIDCIdentity`、`FakeOIDCServer`（RS256 ID Token、PKCE S256、JWKS、錯誤注入）
  - `requests.go`（266 行）：`HeaderPrincipalResolver`、`SpyIdempotencyStore`、`DoJSON`、`DoRaw`、`DoBearerJSON`、`DoBearerJSONAsync`、`DoMCP`、`MCPErrorText`、`DecodeMap`、`MustActor`、`SHA256Hex`
  - `http_harness.go`（443 行）：`ServerEnv`、`SetupServer`、`SetupAuthGateServer`、`SetupDecisionServer`、`SetupCollabServer`、`SetupAgentMCPServer`、`MountCollabWithEnv`、`TestJWTForUser`、`OIDCLogin`、`OIDCLoginRaw`、`LoginAs`、`MintPAT`
  - `seeds.go`（273 行）：`SeedNode`、`SeedActivePromise`、`OpenAndApproveGate`、`ActivateNodeViaGate`、`CountEvents`、`AssertGateExpiredOnlyOnce`、`WaitForPgLockBlockedByTx`
  - `http_harness_test.go`（58 行）：Harness smoke tests
- 遷移以下 9 份 `httpapi/*_test.go`（保留所有既有行為斷言與錯誤檢查）：
  - `p1_eventstore_test.go`（702 → 633 行）
  - `decision_regression_test.go`（1751 → 1709 行）
  - `security_invariants_test.go`（437 → 392 行）
  - `p2_auth_gate_test.go`（1156 → 736 行）
  - `p2_auth_gate_regression_test.go`（3668 → 3577 行）
  - `p3_collab_ai_test.go`（731 → 555 行）
  - `p3_collab_regression_test.go`（301 → 301 行）
  - `p4_agent_mcp_test.go`（1227 → 744 行）
  - `p4_agent_mcp_regression_test.go`（1656 → 1641 行）

### 2. Application 測試遷移至 M1 `testutil/memstores`
- 擴充 `backend/internal/testutil/memstores.go`（`MemEventStore.SeedEvents`）與 `backend/internal/testutil/memstores_extras.go`（`MemDirectoryStore`、`MemProfileStore`、`NoopKnowledgeIndex`），並於 `memstores_test.go` 補齊單元測試。
- 遷移以下測試移除手寫重複記憶體假件（`memTxManager` / `memEventStore` / `memDecisionRepo` / `memGateRepo` / `memIdemStore` / `stub*`）：
  - `backend/internal/application/decision/service_stale_test.go`（540 → 433 行）
  - `backend/internal/application/gate/service_test.go`（506 → 380 行）及 `seam_test.go`（153 → 127 行）
  - `backend/internal/application/agentbridge/service_test.go`（940 → 699 行）及 `seam_test.go`（310 → 303 行）

### 3. `adapters/platform/runtime.go` 刪 7 留 6 清單
- 遷移測試中殘餘呼叫至 `go-ddd-adapters`（`pgxdb.NewTxManager`、`httpclientstd.New`）或 `env.TxManager`（含 `oidc/client_test.go`、`mcp/handler_test.go`、`postgres/knowledge_index_test.go`、`httpapi/*_test.go`）。
- 確認 `grep -rnE 'platform\.New(Logger|TxManager|HTTPClient|HTTPServer|HealthRegistry|UUID|MCPServer)\b' backend` 為 0 筆後，從 `backend/internal/adapters/platform/runtime.go`（133 → 82 行）：
  - **已刪除 7 個薄轉發**：`NewLogger`、`NewTxManager`、`NewHTTPClient`、`NewHTTPServer`、`NewHealthRegistry`、`NewUUID`、`NewMCPServer`（及對應未使用 imports）。
  - **完整保留 6 個實質函式**：`NewHMACJWTVerifier`、`SignHS256Token`、`NewHMACSessionSigner`、`NewULID`、`NewULIDGenerator`、`DBHealthCheck`。

## 驗收與實測結果

- `gofmt -l backend`：空輸出（通過）
- `bash scripts/verify-phase.sh`：通過（`gofmt` + `go vet` + `go test -race ./...` 全綠）
- `(cd backend && go test -race -count=1 ./...)`：通過（含 `internal/e2e`、`internal/adapters/httpapi`、`internal/testutil/...` 等全數通過）
- `go list ./internal/testutil` 依賴檢查：無 `adapters/httpapi` 或 `application/*`（無循環依賴）
- `find backend -name '*.go' ! -name '*_test.go'` 700 行門檻：通過（0 檔超過 700 行）
- `ac_trace.py --coverage-only`：通過（19/19，規格雜湊 `460bb5bb1ae9951a887c8eacf29436fa33e394b2`）
- `ac_trace.py --verify-chain`：通過（v1）
- `bash scripts/run-acceptance-tests.sh "$PWD/.scratch/m6-junit"`（無 `SKIP_PLAYWRIGHT`）：通過，共 **177** 個 JUnit `<testcase>`（`go-junit.xml` 169 個 + `playwright-junit.xml` 8 個）
- `ac_trace.py --run --regression ... --report .scratch/ac-trace-regression.md`：**結論：通過**（必驗案例 19 個：通過 19 個、未通過 0 個；HEAD `f267769e54fd52e7554ef3af4588757f6c96be20`）
- 驗證紀錄檔：`.scratch/m6-r1-verify.log`、`.scratch/ac-trace-regression.md`、`.scratch/m6-junit/`
