本輪未發現符合雙層阻塞條件的問題；前輪兩項阻塞已有對應修正。結論依據為讀檔與唯讀檢查，未將交接紀錄的自測宣告視為本輪測試結果。本次為第 3 輪完整審查，並非 3C。

基準 SHA：194b346dba4524d8c3dad6d67334d3ba6ccfd978
受審 SHA：16bbc2ef5adeaa0224943b11188e9286841e2b56

以下路徑相對於目標工作目錄；`B`、`R` 分別代表上述版本。

**問題清單**

1. **[建議] 明訂付費下架新增的 owner 限制。**  
   `backend/internal/application/plan/apply.go:455`、`:534` 現在只允許原節點 owner 提出付費下架；非 owner 即使具有 seller 與正確 BU／Group 權限，也會遭拒。`backend/internal/application/plan/apply_test.go:426` 已將此行為固定為拒絕案例。

   這確實避免提案者漏列禁止自簽名單，但也縮小支援範圍。規劃書 `docs/plan/stage2-allwill-workspace-plan.md:56`、`:212` 定義雙簽與禁止自簽，未明訂 owner 前提。建議補上此限制的需求決定與契約說明。本輪未找到明確要求「非 owner 必須能成功提出下架」的契約，且實作會明確拒絕，因此不沿用前輪成功案例直接判為阻塞。

**修正與完成條件查證**

- **前輪併發問題已有對應防護。** `apply.go:207` 保存目標快照，`:216` 更新本交易自行修改的預期版本，`:243` 在 Plan 更新後重驗，`:266` 比對版本與付費客戶數。
  
  同時查核下游：`backend/internal/application/gate/lifecycle.go:105` 會寫入 Gate 事件；`backend/internal/adapters/postgres/eventstore.go:68` 取得全域事件鏈的 `FOR UPDATE` 鎖。因此，在沿用此 EventStore 的正式寫入路徑下，新增重驗位於事件鎖取得之後，不能再套用前輪「取得鎖後未重驗」的批評。此為靜態呼叫鏈判定，尚未以 PostgreSQL 實測。
- **Plan 狀態斷言已恢復。** `backend/internal/application/plan/apply_test.go:657` 明確要求版本衝突後 Plan 保持 `ready`；新增提交前漂移案例見 `:663`。
- **付費下架 Gate 已綁定原節點。** `apply.go:451`、`:461` 回傳既有節點，`:415` 使用該節點開 Gate；`backend/internal/application/gate/target_resolver.go:214` 將 owner 納入禁止自簽名單，`:242`、`:248` 檢查原節點版本與客戶數漂移。測試斷言見 `apply_test.go:381`、`:392`、`:405`。
- **其餘主要要求仍有實作與測試對應。** 型別核對、較高風險取值、Active 高風險隔離與端點 Group 檢查分別見 `apply.go:319`、`:377`、`:477`、`:298`；三組 Gate 映射與 bindings 見 `gate_mapping.go:104`、`:145`、`:187`；四項 ActionRule 與角色測試見 `backend/internal/adapters/authz/stage2_action_rules.go:5`、`stage2_action_rules_test.go:14`。以上為靜態查證。

**驗證結果**

Git 使用 `/Library/Developer/CommandLineTools/usr/bin/git`。

| 執行項目 | 實測結果 |
|---|---|
| `git rev-parse HEAD` | exit 0，等於 R |
| `git merge-base --is-ancestor B R` | exit 0 |
| `git diff --check B R` | exit 0，無輸出 |
| `git diff --name-status B R` | exit 0，僅新增規劃書 `:213–219` 允許的六檔 |
| `git diff --exit-code B R -- policy/gate-signoff-matrix.yaml backend/internal/application/plan/service.go backend/internal/domain/decision backend/internal/domain/gate backend/migrations` | exit 0，禁止修改範圍無差異 |
| 六檔 `gofmt -l` | exit 0，無輸出 |
| `python3 -B -c …` 內容及行數核對 | exit 0；六檔均與 R 相同，行數為 45、155、686、685、214、230，皆 ≤700 |
| 同一 Python 檢查的直接 import 核對 | exit 0；兩個 application 實作檔未直接依賴 adapters／pgx |
| `git rev-parse refs/remotes/origin/feat/stage2-allwill-workspace-p5` | exit 0，本機遠端追蹤參照等於 R |
| 審查前後 `git --no-optional-locks status --porcelain` | 均 exit 0，無輸出 |

交接紀錄 `handoff-p5.md:45–47` 的檔案行數與本輪核對一致；主要版本欄位亦已更新。遠端追蹤參照只證明本機快照，未即時查詢遠端。

**未驗證項目與原因**

- 未執行規劃書 `docs/plan/stage2-allwill-workspace-plan.md:228` 的 `go vet`、兩組 `go test -race -count=1`，也未執行交接所述擴大測試與 `go list`。這些指令可能建立快取、暫存目錄或測試產物，與嚴格唯讀限制衝突。
- 未執行 PostgreSQL 併發及原子交易測試。`apply_test.go:65` 的交易替身自行保存與恢復快照；`:671` 直接修改記憶體 projection，僅驗證重驗分支，不能證明真實資料庫的鎖定順序與交易隔離。
- 未執行 HTTP、瀏覽器與整合驗收；HTTP 整合另屬規劃書 `:231` 的 M6。
- `handoff-p5.md:52` 宣告的自測 exit 0 未由本輪重跑確認；完整遞迴依賴檢查亦未驗證。

**試跑觀察**

系統 Git 啟動器嘗試建立 `/tmp/xcrun_db-*` 快取而遭拒；改用實際 Git 執行檔後完成檢查。一次不存在的 Homebrew Git 路徑呼叫為 exit 127，後續已更正。未修改檔案或執行 Git 寫入操作。

審查結論：通過