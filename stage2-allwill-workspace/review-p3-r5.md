本輪發現 1 項阻塞、1 項建議。第五輪已補齊直接引用節點的端點，但新增路徑會將既有失效節點誤標為 `Unchanged`。本次為一般第 5 輪，審查完整差異，非 3C 確認輪。

基準 SHA：b423e7fbe7d22ee689b58a7d52ddd37081ab6a6f
受審 SHA：6d8f8832418ff4392a2233ad69c007b68f17d785

**問題清單**

1. **[阻塞] 直接引用的既有失效節點被固定分類為 `Unchanged`。**  
   `backend/internal/application/plan/service.go:462`、`:463` 補入影響邊端點時，直接指定 `ImpactUnchanged`；`:450` 取得 snapshot 後未檢查其 `LifecycleState`。既有領域規則則明定，`stale` 或 `likely_overturned` 節點應分類為 `Stale`（`backend/internal/domain/plan/types.go:293`）。

   具體反例：一個新增草稿直接引用同 BU、同 Group、生命週期為 `stale` 的既有節點，且沒有其他更新草稿。此時沒有傳播起點（`service.go:484`），既有節點最後由上述補入路徑分類為 `Unchanged`，summary 因而得到 `New=1, Unchanged=1`，而非保留既有失效狀態。新測試使用的是 `active` 節點，未涵蓋此情況（`service_test.go:165`、`:454`）。

   這是 M3 三分類完成條件未達，依第一層判定需修正（`docs/plan/stage2-allwill-workspace-plan.md:154`）。請依 snapshot 狀態分類補入節點，並補上 `stale`、`likely_overturned` 的回歸案例。以上為讀檔反例推導，未動態執行。

2. **[建議] AI 回傳 ID 的作用範圍與資料庫主鍵不一致。**  
   Adapter 接受模型提供的題目 ID，僅檢查同次訪談內重複；草稿 ID 亦直接沿用（`backend/internal/adapters/planai/openai_compatible.go:157`、`:181`、`:293`）。Repository 將它們直接寫入全域主鍵欄位（`backend/internal/adapters/postgres/plan_repo.go:425`、`:467`；`backend/migrations/002_stage2_allwill_workspace.up.sql:52`、`:100`）。

   兩個 Plan 若取得相同的合法模型輸出，例如 `q1`、`d1`，第二個 Plan 便會遇到主鍵衝突。建議明確建立 Plan 範圍的 ID 映射，並保留草稿間引用的一致性。此問題會明確回報資料庫錯誤，不符合第二層「錯了不報錯」條件，因此列為建議。

**修正與完成條件核對**

以下是讀檔確認，不代表動態測試通過：

- 第五輪端點補齊確已實作；兄弟草稿 ID 解析仍保留，端點存在性斷言已加入（`service.go:460`、`:523`；`service_test.go:683`）。交接紀錄描述與程式一致，但尚未涵蓋上述失效節點反例（`../ai-sdlc-team-platform-records/stage2-allwill-workspace/handoff-p3.md:58`）。
- 初始 business 題目檢查、`FinalizeOnly` 與空草稿 Ready 保護仍存在（`service.go:114`、`:238`、`:261`）。
- AI Adapter 包含實際 HTTP 呼叫、非 2xx 拒絕、輸出驗證及禁止轉址路徑（`openai_compatible.go:100`、`:119`、`:148`、`:433`）。
- Repository 具有版本條件更新、交易內子表同步與 Repeatable Read 讀取（`plan_repo.go:173`、`:201`、`:349`、`:403`）。

**驗證結果**

Git 檢查改用 `/Library/Developer/CommandLineTools/usr/bin/git`。下列均為本次實測：

| 檢查 | 結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，符合受審版本 |
| `git merge-base --is-ancestor <基準> <受審>` | exit 0 |
| `git diff --check <基準> <受審>` | exit 0，無輸出 |
| `git diff --name-status <基準> <受審>` | exit 0，10 個新增檔案，未修改或刪除基準既有測試 |
| `git diff --exit-code <受審>`、`git status --porcelain` | exit 0，無輸出；結束前重查相同 |
| `gofmt -l` 全部變更檔案 | exit 0，無輸出 |
| `python3 -B -c` 唯讀檢查 | exit 0；全部符合 M3 允許範圍、內容逐檔符合受審 Git object，共 3,981 行，每檔 ≤ 700 行 |
| 同一 Python 檢查的正式 Application 直接 import 掃描 | exit 0，未含禁止依賴 |

範圍依據為 `docs/plan/stage2-allwill-workspace-plan.md:156`。本機遠端追蹤分支符合受審版本；未連線確認遠端即時狀態。

**未驗證項目與原因**

- 未執行 `go vet`、`go test -race -count=1`、`go list`：這些指令可能建立編譯快取或暫存檔，與嚴格唯讀限制衝突。文字 import 掃描不替代 `go list`。
- 未執行 PostgreSQL 測試：測試 helper 會建立 schema、套用 migration 及刪除 schema（`backend/internal/testutil/pgtest.go:47`、`:66`、`:75`）。
- 交接紀錄 `handoff-p3.md:23` 的測試 exit 0 是執行者提供的結果，本輪未獨立重現；上述反例亦未新增測試或動態執行。
- 外部 LLM 端點及 M4–M7 整合未驗證，交接紀錄已揭露（`handoff-p3.md:28`、`:29`）。

**試跑觀察**

系統 Git 嘗試建立 `/tmp/xcrun_db-*` 快取遭唯讀環境拒絕；改用 CommandLineTools Git 後檢查正常。此為環境限制，未判作產品測試失敗。全程未提權、未修改檔案、未執行 Git 寫入操作。

審查結論：需修正