本輪未發現阻塞問題，保留 1 項建議。R6 已修正直接引用失效節點的分類；本次為完整差異審查，非 3C 確認輪。動態測試受嚴格唯讀限制，未獨立重跑。

基準 SHA：b423e7fbe7d22ee689b58a7d52ddd37081ab6a6f
受審 SHA：a6818578def38415c341944787d1d93d4d93731b

**問題清單**

1. **[建議] AI 回傳 ID 的作用範圍與資料庫全域主鍵不一致。**  
   Adapter 直接採用模型提供的題目與草稿 ID，重複檢查僅涵蓋單次訪談或回應（`backend/internal/adapters/planai/openai_compatible.go:157`、`:181`、`:293`）。Repository 將這些 ID 寫入全域主鍵（`backend/internal/adapters/postgres/plan_repo.go:425`、`:467`；`backend/migrations/002_stage2_allwill_workspace.up.sql:52`、`:100`）。

   兩個 Plan 若分別取得合法但相同的 `q1`、`d1`，第二次儲存會發生主鍵衝突。建議建立 Plan 範圍的 ID 映射，並同步轉換草稿間引用。此問題會明確回報資料庫錯誤，不符合第二層「錯了不報錯」條件，因此保留為建議。本項為讀檔推導，未動態重現。

**修正、完成條件與交接核對**

以下為讀檔確認：

- **R6 修正成立。** 補入直接引用的既有節點時，會依 snapshot 將 `stale`、`likely_overturned` 分類為 `Stale`，其餘為 `Unchanged`；與領域分類規則一致（`backend/internal/application/plan/service.go:446`、`:451`；`backend/internal/domain/plan/types.go:293`）。新增測試同時斷言兩個節點的分類、summary 與端點完整性（`backend/internal/application/plan/service_test.go:448`、`:459`、`:463`）。
- **先前的預覽修正仍保留。** 兄弟草稿 ID 會解析成實際節點 ID，直接引用端點會補入節點集合，傳播前會過濾不可讀端點（`service.go:466`、`:495`、`:529`、`:550`）。
- **訪談與異常拒絕路徑存在。** 初始 business 題目檢查、`FinalizeOnly` 與 Ready 不得為空草稿的保護均保留（`service.go:114`、`:238`、`:261`）。AI Adapter 有實際 HTTP 呼叫、非 2xx 拒絕、語意驗證及禁止轉址（`openai_compatible.go:100`、`:119`、`:148`、`:433`）。
- **Repository 具備版本條件更新、交易內同步與一致快照讀取。** 證據為 `backend/internal/adapters/postgres/plan_repo.go:173`、`:201`、`:349`、`:403`。
- **交接內容與本輪修正一致。** `../ai-sdlc-team-platform-records/stage2-allwill-workspace/handoff-p3.md:61` 所述狀態分類與測試斷言均可在程式找到；`:23` 的動態測試結果屬執行者回報，本輪未獨立重現。

**驗證結果**

Git 檢查使用 `/Library/Developer/CommandLineTools/usr/bin/git`，下列均為本次實測：

| 檢查 | 結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，符合受審版本 |
| `git merge-base --is-ancestor <基準> <受審>` | exit 0 |
| `git diff --check <基準> <受審>` | exit 0，無輸出 |
| `git diff --exit-code <受審>`、`git status --porcelain` | 各 exit 0，無輸出 |
| `gofmt -l` 全部 10 個變更檔案 | exit 0，無輸出 |
| `python3 -B -c` 唯讀範圍與內容檢查 | exit 0；10 個檔案均為新增、符合 M3 允許範圍，逐檔與受審 Git object 相同 |
| 同一 Python 檢查的行數與正式 Application import 掃描 | exit 0；共 3,988 行，每檔 ≤ 700；未含禁止的直接依賴 |

範圍依據為 `docs/plan/stage2-allwill-workspace-plan.md:156`。基準既有測試未遭修改或刪除；R6 相較前一版的測試變更保留既有斷言並新增案例。本機遠端追蹤分支符合受審版本，未連線確認遠端即時狀態。

**未驗證項目與原因**

- 未執行 `go vet`、`go test -race -count=1`、`go list`：可能建立編譯快取或暫存檔，與嚴格唯讀限制衝突。文字 import 掃描不替代 `go list`。
- 未執行 PostgreSQL 測試：helper 會建立 schema、套用 migration 並刪除 schema（`backend/internal/testutil/pgtest.go:47`、`:66`、`:75`）。
- 未執行外部 LLM 連線及 M4–M7 整合；交接已列為後續驗證範圍（`handoff-p3.md:28`、`:29`）。
- 本輪未新增測試、執行變異測試或重現上述 ID 衝突。

**試跑觀察**

系統 Git 嘗試建立 `/tmp/xcrun_db-*` 快取遭拒，改用 CommandLineTools Git 後檢查正常。一次 heredoc 指令也因 shell 無法建立暫存檔而未啟動，改用 `python3 -B -c` 完成相同唯讀檢查。這些是環境限制，未判作產品驗證失敗；全程未提權、未修改檔案或執行 Git 寫入。

審查結論：通過