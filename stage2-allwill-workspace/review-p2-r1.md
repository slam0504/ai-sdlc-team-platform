基準 SHA：1e8b49aaed33d0160eab8adc5792561c9eaedb50
受審 SHA：e3d51aadde55cddb5963631466de92a78b7597b1

本輪需修正：發現訪談完成條件可被繞過，以及 migration 與規劃書指定表結構不一致。以下依第 4.4 節第一層判定，並未將唯讀限制下未執行的測試當成程式測試失敗。

**問題清單**

1. **[阻塞] 必答問題可以沒有答案，Plan 仍進入 `ready`。**  
   `backend/internal/domain/plan/aggregate.go:500` 接受外部傳入的 `QuestionAnswered`；`NewPlan` 採用這些問題，卻於 `aggregate.go:150` 建立空的 `Answers`。`AdvanceLayerAt` 在 `aggregate.go:381` 只檢查問題的狀態，沒有核對答案是否存在。因此，建立三層必答問題時直接指定 `Status: QuestionAnswered`，便可連續推進到 `ready`，完全不經 `RecordAnswer`。另一條路徑是先通過 Business，再經 `aggregate.go:242` 新增 Business 必答問題；後續推進不會再檢查該層。這不符合規劃書 `docs/plan/stage2-allwill-workspace-plan.md:125` 的三層訪談不變條件。應限制新增問題的初始狀態與所屬階段，並在完成訪談前驗證必答問題確有有效答案，補上這兩條反例測試。以上為讀檔推導，未執行 Go 反例測試。

2. **[阻塞] 002 migration 未符合規劃書明列的資料表清單。**  
   `docs/plan/stage2-allwill-workspace-plan.md:127` 明列 `plan_groups`、`ops_feedback`；實際 migration 僅建立六張表，沒有這兩張表（`backend/migrations/002_stage2_allwill_workspace.up.sql:5`、`:37`、`:62`、`:82`、`:119`、`:136`）。交接紀錄 `handoff-p2.md:17`、`:18` 說明改用陣列與週報／項目雙表，但未列出規格變更的核准依據。這是完成條件與實作不一致，並非斷言替代設計功能不足。應由整合者補齊核准的規格調整依據，或依原規格補齊；不宜直接新增沒有用途的重複資料表。

3. **[建議] 批次操作失敗後會留下部分變更，版本卻未增加。**  
   `backend/internal/domain/plan/aggregate.go:226`、`:253` 均逐筆驗證後立即修改聚合。若第二筆無效或重複，方法回傳錯誤時，第一筆已加入，但尚未執行版本遞增。例如 `AddQuestions([新問題, 重複問題])`。建議先完整驗證，再一次套用。現階段沒有正式呼叫者可證明會持久化錯誤後的物件，因此列為建議。

4. **[建議] 問題目標角色的 Domain 驗證與 SQL 限制不一致。**  
   `backend/internal/domain/plan/aggregate.go:494` 使用接受七種角色的 `identity.ParseRole`（`backend/internal/domain/identity/types.go:24`），但 SQL 只接受四種業務角色（`backend/migrations/002_stage2_allwill_workspace.up.sql:52`）。因此，Domain 可成功建立 `TargetRole: "auditor"` 的問題，資料庫卻會拒絕。建議對齊兩層允許值並補測試；尚未實測 Repository 寫入路徑。

**驗證結果**

- 指定版本核對、祖先關係、工作目錄乾淨、六個變更檔案與受審 commit 內容逐位元相符：唯讀 Python 檢查 **exit 0**。
- 變更全部為新增檔案，均在 M2 允許範圍；禁止修改的 migration、loader 與既有 Domain 均無差異。依據：`git diff --name-status` 與唯讀範圍檢查 **exit 0**。
- `git diff --check`：**exit 0，無輸出**。
- 五個新增 Go 檔案的 `gofmt -l`：**exit 0，無輸出**。
- 原始碼 import 白名單檢查：**exit 0**；這是靜態檢查，未替代 `go list`。
- 六個新增檔案分別為 **183、315、588、486、317、164 行**，均不超過 700 行；檢查 **exit 0**。
- 001 在基準版本、受審版本及工作目錄的內容相同，SHA-256 符合既有測試常數；檢查 **exit 0**。
- 002 共 **15 個 SQL 敘述**，全部符合 `CREATE TABLE/INDEX IF NOT EXISTS`，無種子 INSERT；靜態檢查 **exit 0**。此結果不代表已實測 PostgreSQL 冪等性。
- 已讀取新增的兩份測試：有實際呼叫 Domain 並斷言結果，未使用 mock；確認有 Plan 5 個、OpsFeedback 2 個頂層測試宣告，**不是本輪測試通過數**。依據：`backend/internal/domain/plan/plan_test.go:67`、`backend/internal/domain/opsfeedback/opsfeedback_test.go:46`。

**未驗證項目與原因**

- 未執行 `go vet ./internal/domain/...`、`go list ...`、指定範圍的 `go test -race -count=1 ...` 及全 Domain 回歸：Go 工具可能產生建置暫存與快取檔，與本輪嚴格唯讀限制不符。
- 未執行 PostgreSQL migration 測試：測試會建立及刪除 schema（`backend/migrations/migrations_test.go:187`、`:211`），屬明確寫入操作。
- 交接紀錄 `handoff-p2.md:23`–`:27` 記載上述命令曾 exit 0；本輪僅確認其記載，沒有取得獨立原始執行輸出，不能視為本輪重跑結果。
- Repository、HTTP、E2E 與前端整合尚未驗證；交接紀錄 `handoff-p2.md:29` 已將其列為後續里程碑工作。

交接紀錄路徑為本次指定的 `/Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/handoff-p2.md`。

**試跑觀察**

系統 `git` 啟動時嘗試建立 xcrun 快取而遭拒，後續改直接呼叫已存在的 Command Line Tools Git，唯讀檢查正常。另一次 heredoc 因 shell 嘗試建立暫存檔而 exit 1，改用 `python3 -B -c` 後檢查 exit 0。未提升權限、未修改檔案，亦未執行任何 Git 寫入。

審查結論：需修正