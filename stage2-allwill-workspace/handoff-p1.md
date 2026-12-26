# 交接紀錄：stage2-allwill-workspace-p1

- **一句話結論**：通過，已完成 M1 第 2 輪審查與審計修正並推送（最新 SHA：`cbe93cbc172eef6a25b9a23701e45c90c1c86a55`）。
- **關鍵事實（最多 5 行）**：
  1. 已新增 `docs/acceptance/stage2-allwill-workspace.md`（11 案固定 ID，全部標為 `新增`，`ac_trace.py --diff` exit 0）、`docs/acceptance/stage2-allwill-workspace.tests.md`（11 案測試識別預先登記）與 `scripts/run-stage2-acceptance.sh`（支援 `STAGE2_SCOPE=backend|frontend|all` 與 `AC_RUN_DIR` 透傳，`chmod +x`、`bash -n` exit 0）。
  2. 已改寫 `backend/migrations/migrations.go` 為掃描嵌入式 `*.up.sql` 並依字典序執行，且新增 `backend/migrations/migrations_test.go` 驗證掃描排序、`001_stage1_mvp.up.sql` 可讀且與磁碟一致，以及對本機測試 Postgres 執行兩次 `ApplyAll` 冪等通過。
  3. 禁止修改檔案（`001_stage1_mvp.up.sql`、Stage 1 規格/清單/腳本、`gate-signoff-matrix.yaml`）均未更動，工作目錄乾淨。
  4. 全部 M1 自動化驗收指令於 commit `76a287416f9c0449b03693a1b8d6a0e1901308f7` 上重跑皆為 exit 0；僅有 M1 規劃書之「`ac_trace.py` 全量 `--run`」與「M2 `002_*.up.sql`」待後續里程碑與使用者核准紀錄就緒後驗證。
  5. 下一步：整合者送出 p1 獨立唯讀審查，並依 `docs/acceptance/stage2-allwill-workspace.md` 執行 `ac_trace.py --diff` 取得使用者對 Stage 2 `acceptance-approval-v1.md` 之核准。

- **目前狀態**：待審查（分支：`feat/stage2-allwill-workspace-p1`，最新 SHA：`cbe93cbc172eef6a25b9a23701e45c90c1c86a55`）
- **基準起點**：`stage2-allwill-workspace-base-v1`（`648dc21a8d8ccb7c3575eef8b850bafd43855`）
- **相關連結**：規劃書 `docs/plan/stage2-allwill-workspace-plan.md`（`stage2-allwill-workspace-plan-v1`）｜票單 `stage2-allwill-workspace-plan-v1` ｜審查／免審紀錄 待整合者派審

## 1. 已做的決定
- **`migrations.ListUpMigrations` 與 `applyFromFS` 抽離**：將掃描 `*.up.sql` 並以 `slices.Sort` 字典序排序的邏輯抽為 `ListUpMigrations(fsys fs.FS)`，搭配 `applyFromFS` 供測試以 `fstest.MapFS` 驗證多檔字典序與外鍵相依執行順序，同時維持 `ApplyAll(ctx, pool)` 公開簽章不變。
- **`scripts/run-stage2-acceptance.sh` 作用域隔離與 Fail-Closed**：`STAGE2_SCOPE=backend` 以 `go test -json -count=1 -run '^TestS2_' ./internal/e2e/...` 轉產 `go-junit.xml` 避免混入 Stage 1 Compose 測試；`STAGE2_SCOPE=frontend` 僅執行 `e2e/stage2-workspace.spec.ts`，且於缺少 `playwright.config.ts` 或 `node_modules` 時回傳非 0（不靜默跳過）。
- **測試清單命名對齊 JUnit reporter**：Go 測試對齊 `go-test-junit.py` 的 `<package>::TestS2_S...`（避免子測試斜線被略過），Playwright 測試對齊 `stage2-workspace.spec.ts::S2_S05_...`。

## 2. 已驗證／未驗證
- **已驗證**：
  - `grep -ohE 'S2_S[0-9]+_[0-9]+' docs/acceptance/stage2-allwill-workspace.md | sort -u | wc -l | awk '{exit ($1==11)?0:1}'` → exit 0（受測 SHA：`76a287416f9c0449b03693a1b8d6a0e1901308f7`）
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --diff --spec docs/acceptance/stage2-allwill-workspace.md` → exit 0（11 案全數新增，受測 SHA：`76a287416f9c0449b03693a1b8d6a0e1901308f7`）
  - `(cd backend && DATABASE_URL="postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable" go test -race -count=1 ./migrations/...)` → exit 0（4/4 測試通過，受測 SHA：`76a287416f9c0449b03693a1b8d6a0e1901308f7`）
  - `bash -n scripts/run-stage2-acceptance.sh` 與 `git diff --quiet -- backend/migrations/001_stage1_mvp.up.sql` → exit 0（受測 SHA：`76a287416f9c0449b03693a1b8d6a0e1901308f7`）
  - `gofmt -l backend` 無輸出與 `(cd backend && go vet ./...)` → exit 0
- **未驗證**：
  - `ac_trace.py --coverage-only` / `--red` / `--run` 與 `scripts/run-stage2-acceptance.sh` 實測執行 → M1 尚未實作 M6/M7 測試原始檔，且尚未取得使用者 `acceptance-approval-v1.md`。

## 3. 下一步
1. 整合者審查 `feat/stage2-allwill-workspace-p1`（`76a287416f9c0449b03693a1b8d6a0e1901308f7`）並合併至整合分支。
2. 整合者執行 `ac_trace.py --diff` 並送請使用者核准建立 `acceptance-approval-v1.md`，再推進 M2（Plan / OpsFeedback Domain 與 `002_stage2_allwill_workspace.up.sql`）。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 本機測試 PostgreSQL 連線位置預設為 `DATABASE_URL=postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable`（可由專案 `.env` 或測試環境變數覆寫）。

## 5. 第 2 輪修正紀錄（SHA：`cbe93cbc172eef6a25b9a23701e45c90c1c86a55`）
- **修正項目（對應 `review-p1-r1.md` 與 `audit-m1-r1.md`）**：
  1. `backend/migrations/migrations_test.go`：新增固定常數 `expectedStage1MigrationSHA256 = "3f01718f2ee4f51cfb8f04fda16ae19947a85514edc56246e5cee5125b74afdb"`，斷言 embedded 與磁碟 `001_stage1_mvp.up.sql` 之 SHA-256 皆嚴格等於該常數，並保留既有表名與內容相等檢查。
  2. `backend/migrations/migrations_test.go`：在 `TestApplyAll_IdempotentAndOrderedOnPostgres` 的 `orderedFS` 兩檔順序測試後，查詢 `information_schema.tables` 確認 `mig_order_parent` 與 `mig_order_child` 兩張表皆實際建立。
  3. `scripts/run-stage2-acceptance.sh`：入口將 `$1`（`JUNIT_DIR`）以 `mkdir -p "$JUNIT_DIR" && JUNIT_DIR="$(cd "$JUNIT_DIR" && pwd)"` 轉為絕對路徑；移除裸 `mktemp`，改於 `$REPO_ROOT/.scratch/tmp` 建立暫存檔並在 `EXIT` trap 清理該檔與空暫存目錄；明確拒絕 `STAGE2_SCOPE=frontend` 搭配 `SKIP_PLAYWRIGHT=1`（exit 2）。
- **第 2 輪實測結果（於 SHA `cbe93cbc172eef6a25b9a23701e45c90c1c86a55`）**：
  - `grep -ohE 'S2_S[0-9]+_[0-9]+' docs/acceptance/stage2-allwill-workspace.md | sort -u | wc -l | awk '{exit ($1==11)?0:1}'` → exit 0
  - `PYTHONDONTWRITEBYTECODE=1 python3 /Users/eason/playground/workflow/bdd-acceptance/tools/ac_trace.py --diff --spec docs/acceptance/stage2-allwill-workspace.md >/dev/null` → exit 0
  - `(cd backend && DATABASE_URL="postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable" go test -v -race -count=1 ./migrations/... && go vet ./migrations/...)` → exit 0（4/4 測試通過）
  - `bash -n scripts/run-stage2-acceptance.sh` 與 `git diff --quiet -- backend/migrations/001_stage1_mvp.up.sql` → exit 0
  - `STAGE2_SCOPE=frontend SKIP_PLAYWRIGHT=1 bash scripts/run-stage2-acceptance.sh ...` → exit 2；`STAGE2_SCOPE=backend` 產出 `go-junit.xml` 且工作目錄無殘留檔案（exit 0）。
