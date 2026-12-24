R1 實作與自驗完成，待獨立審查

# 交接紀錄：simplify-flexibility-refactor-p4-postgres-split

- **一句話結論**：R1 實作與自驗完成，待獨立審查（Commit 1 Golden SHA：`9f656e919ca92c056546ae8a9dad5afeedbe323e`；最新受審 HEAD SHA：`fe70a73b547d2ff808bbc4668bf312167b11bb0c`），已推送至 `origin/feat/simplify-flexibility-refactor-p4-postgres-split`。
- **關鍵事實（最多 5 行）**：
  1. **Commit 1（獨立提交重構前 Golden，未變動）**：`9f656e919ca92c056546ae8a9dad5afeedbe323e` 新增 `backend/internal/adapters/postgres/eventstore_hash_golden_test.go`，固化 4 組 18 欄事件信封（空 payload、巢狀 JSON、多鍵排序、unicode/HTML 與非 UTC 微秒）之 SHA-256 黃金雜湊常數。
  2. **Postgres 多職責檔拆解（全檔 ≤ 331 行，目標 ≤ 350 行）**：`eventstore.go`（331）拆出 `hashchain.go`（182）與 `idempotency_store.go`（126）；`auth_store.go` 拆為 `directory_store.go`（262）與 `token_store.go`（165），保留 `NewAuthStore` 與 `WithEmailAliases` 簽章；`decision_repo.go`（252）拆出 `bu_repo.go`（85）與 `edge_repo.go`（124），保留 `NewDecisionRepository` 簽章；`gate_repo.go`（324）之 `LockTargetForDecision` 鎖序與註解 100% 未動。
  3. **切換 `txkit.CanonicalJSON`、`EdgeSemantic` 與移除 `platform.New*`**：移除本地 `canonicalJSON` 改用 `txkit.CanonicalJSON`，移除 `platform.NewUUID()` 改用 `uuid.NewString()`（保留 `platform.NewULID`）；`edge_repo.go` `ListDownstreamEdges` 改由 `decision.StalePropagatingEdges()` 依 `DownstreamIsSource` 動態分組查詢並新增 `edge_semantic_repo_test.go` 針對真實 PostgreSQL 16 驗證全部 5 種 `EdgeType`。
  4. **全量驗收通過**：在最新 SHA `fe70a73b547d2ff808bbc4668bf312167b11bb0c` 上跑完 `frontend` `npm ci && npm run build`、`verify-phase.sh`（含 Postgres 16 與 Docker E2E）、`go test -race -count=1 ./internal/adapters/postgres/...` 及不帶 `SKIP_PLAYWRIGHT=1` 之 `run-acceptance-tests.sh`；實測 `go-junit.xml` 151 tests（18 `S1MVP_*`）＋ `playwright-junit.xml` 8 tests（1 `S1MVP_*`），合計 159 案 0 failures / 0 errors / 0 skipped。
  5. **驗證紀錄與工作區狀態**：JUnit XML 保留於 `/Users/eason/playground/project/ai-sdlc-team-platform-p4/.scratch/m4-junit/`，綁定 SHA 摘要寫入 `/Users/eason/playground/project/ai-sdlc-team-platform-p4/.scratch/m4-r1-verify.log`，`git status --porcelain` 完全乾淨。

- **目前狀態**：R1 實作與自驗完成，待獨立審查（分支：`feat/simplify-flexibility-refactor-p4-postgres-split`，HEAD：`fe70a73b547d2ff808bbc4668bf312167b11bb0c`）
- **基準起點**：`simplify-flexibility-refactor-base-v3`（`391eb58`）
- **相關連結**：規劃書 `simplify-flexibility-refactor-plan-v1` ｜ 切片規格 `/Users/eason/.gemini/antigravity-cli/brain/a20b368f-6a5c-468c-8f97-aa615a2cb659/scratch/teamwork-run/slice-m4.md` ｜ R1 驗證摘要 `/Users/eason/playground/project/ai-sdlc-team-platform-p4/.scratch/m4-r1-verify.log`

## 1. 本輪完成項目與架構決定
- **Commit 1（`9f656e919ca92c056546ae8a9dad5afeedbe323e`）**：
  - `backend/internal/adapters/postgres/eventstore_hash_golden_test.go`：鎖定 4 組 18 欄事件信封之 `computeEventHash` 與 `EventStore.Append` + `VerifyHashChain` 輸出雜湊，重構後零修改並持續通過。
- **Commit 2（`fe70a73b547d2ff808bbc4668bf312167b11bb0c`）**：
  - Event Store 拆檔：`eventstore.go`（331 行）、`hashchain.go`（182 行）、`idempotency_store.go`（126 行）；切換至 `txkit.CanonicalJSON` 並以 `uuid.NewString()` 取代 `platform.NewUUID()`。
  - Auth Store 拆檔：`auth_store.go` 拆為 `directory_store.go`（262 行）與 `token_store.go`（165 行），保留 `AuthStore`、`AuthStoreOption`、`WithEmailAliases`、`NewAuthStore` 既有簽章。
  - Decision Repo 拆檔與 `EdgeSemantic`：`decision_repo.go`（252 行）、`bu_repo.go`（85 行）、`edge_repo.go`（124 行）；`ListDownstreamEdges` 改由 `decision.StalePropagatingEdges()` 依 `DownstreamIsSource` 動態組出兩方向 `edge_type = ANY($3/$4)`，新增 `edge_semantic_repo_test.go` 於真實 Postgres 16 驗證全部 5 種 `EdgeType` 雙向、停用與跨 BU 過濾等價性。

## 2. 已驗證／未驗證
- **本輪 R1 已驗證**（綁定最新受測 SHA：`fe70a73b547d2ff808bbc4668bf312167b11bb0c`，`git status --porcelain` 為空）：
  1. `bash scripts/verify-phase.sh` → exit 0（`gofmt`、`go vet`、`go test -race -count=1 ./...` 含 Postgres 16 與 `internal/e2e`）。
  2. `(cd backend && go test -race -count=1 ./internal/adapters/postgres/...)` → exit 0。
  3. `find backend/internal/adapters/postgres -name '*.go' ! -name '*_test.go' | xargs wc -l | awk '$2!="total" && $1>700 {print; bad=1} END{exit bad}'` → exit 0（最大單檔 331 行）。
  4. `test "$(grep -rn 'func canonicalJSON' backend/internal/adapters/postgres --include='*.go' | grep -v _test.go | wc -l | tr -d ' ')" = "0"` → exit 0。
  5. `! grep -rnE 'platform\.New(Logger|TxManager|HTTPClient|HTTPServer|HealthRegistry|UUID|MCPServer)\b' backend/internal/adapters/postgres --include='*.go' --exclude='*_test.go'` → exit 0。
  6. `test -z "$(git diff --name-only simplify-flexibility-refactor-base-v3 -- backend/migrations)"` → exit 0。
  7. `cd frontend && npm ci && npm run build` 與 `run-acceptance-tests.sh`（不帶 `SKIP_PLAYWRIGHT=1`）→ exit 0（Go 151 tests + Playwright 8 tests，共 19 `S1MVP_*` 全過，0 failures / 0 errors / 0 skipped；JUnit 保存於 `.scratch/m4-junit/`）。
  8. `git status --porcelain` → 空輸出。
- **本輪未跑項目（留待整合／最終驗收階段）**：
  - `ac_trace.py --verify-chain`／`--run --regression`（由整合者依流程執行）。

## 3. 下一步
1. 整合者於 `ai-sdlc-team-platform-records` 檢查並提交 `simplify-flexibility-refactor/handoff-p4.md`。
2. 整合者啟動獨立唯讀審查與 Auditor 審查 `feat/simplify-flexibility-refactor-p4-postgres-split`（`fe70a73b547d2ff808bbc4668bf312167b11bb0c`）。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 測試 PostgreSQL 16：`127.0.0.1:54329`（`TEST_DATABASE_URL` 預設值）。
- 執行指令需帶入 `PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin`。
