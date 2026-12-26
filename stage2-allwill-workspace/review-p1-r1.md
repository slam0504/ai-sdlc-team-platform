基準 SHA：648dc21a8d8ccb7c3575eef8b38b850bafd43855
受審 SHA：76a287416f9c0449b03693a1b8d6a0e1901308f7

本輪需修正一項 M1 測試要求；目前 diff 沒有修改 001 migration，但新增測試未能驗證規劃指定的「001 位元不變」。

**問題清單**

1. **[阻塞] 001 位元不變的測試缺少固定基準。**  
   `backend/migrations/migrations_test.go:59–72` 比較同次建置的嵌入內容與目前磁碟檔，再檢查兩個表名。若修改 001 後重新建置，兩份內容會一起改變，這些斷言仍可通過，無法驗證 `docs/plan/stage2-allwill-workspace-plan.md:102` 指定的不變條件。  
   本輪以記憶體內反例查證：追加註解會改變原始位元，但仍滿足目前的內容相等與表名判斷，檢查 exit 0；沒有修改檔案，也沒有宣稱執行 Go 變異測試。請增加對固定基準雜湊或固定基準內容的比較，並保留現有掃描與可讀性檢查。此項屬第一層「規格／完成條件未達」。

2. **[建議] 暫存檔應明確建立在工作目錄內。**  
   `scripts/run-stage2-acceptance.sh:32–33` 使用裸 `mktemp`，位置取決於呼叫端環境；未設定 `TMPDIR` 時可能落在系統暫存目錄。建議腳本自行指定工作目錄內的暫存路徑，符合本次協作規則。

3. **[建議] frontend 範圍仍可靜默跳過全部測試。**  
   `scripts/run-stage2-acceptance.sh:43–55` 在 `STAGE2_SCOPE=frontend SKIP_PLAYWRIGHT=1` 時不執行測試，最後由第 61 行回傳初始值 0。建議移除這個繞過方式，或明確拒絕此組合。完整 `ac_trace` 驗收另有案例執行檢核，因此本項未列阻塞。

**驗證結果**

- 指定兩 SHA 的 `git diff --check`：exit 0。
- `git diff --name-status`：只有 M1 允許的五個檔案，符合規劃書第 103–108 行。
- 指定兩 SHA 間，對五個禁止修改檔案執行 `git diff --quiet`：exit 0，包含 001、Stage 1 規格／清單／腳本及 Gate policy。
- `ac_trace.py --diff --spec docs/acceptance/stage2-allwill-workspace.md`，搭配 `PYTHONDONTWRITEBYTECODE=1`：exit 0，解析為新增 11 案。
- 案例計數命令：exit 0，輸出 `unique_case_count=11`；另外以唯讀 Python assertion 確認規劃書、規格、測試清單的 ID 集合一致，全部標為新增。
- `bash -n scripts/run-stage2-acceptance.sh`：exit 0。
- 無參數執行驗收腳本：exit 2，正確輸出 usage，未進入建立目錄的流程。
- `gofmt -l backend/migrations/migrations.go backend/migrations/migrations_test.go`：exit 0，無輸出。
- `git merge-base --is-ancestor`：exit 0；HEAD 等於受審版本。結束時 `git diff --exit-code HEAD` 與 `git status --porcelain --untracked-files=all` 均無變更輸出。
- migration 實作確實篩選 `.up.sql`、排序並逐檔執行，錯誤包含檔名；PostgreSQL 測試使用具有外鍵相依的兩份 SQL，而非 mock 資料庫。證據：`backend/migrations/migrations.go:26–66`、`backend/migrations/migrations_test.go:102–118`。

**未驗證項目與原因**

- 未執行 `go test -race -count=1 ./migrations/...`：Go 測試會產生建置產物，且本測試會建立、套用及刪除 PostgreSQL schema，超出嚴格唯讀範圍。證據：`backend/migrations/migrations_test.go:157–181`。
- 未執行 `go vet ./...`：可能寫入 Go 建置快取。本輪僅完成格式與靜態讀檔檢查。
- 未完整執行驗收腳本：會建立 JUnit、暫存檔及其他測試產物；本工作目錄也沒有 `frontend/node_modules`。
- 未執行 Stage 2 `--coverage-only`、`--red`、`--run`、核准鏈核對與 Compose 驗收：目前沒有 Stage 2 核准紀錄，測試實作分配於 M6／M7。這些不是本輪已完成的驗收結果。依據：規劃書第 28、44–46 行及交接紀錄第 27–28 行。
- 交接紀錄第 24–26 行所載 PostgreSQL 4/4 通過與 vet 通過，屬執行者陳述，本輪未獨立重現；遠端已推送狀態也未重新查證。

**試跑觀察**

系統 Git 包裝層多次嘗試建立 `/tmp/xcrun_db-*` 快取，被唯讀環境拒絕，但上述 Git 查詢仍回傳 exit 0 並提供結果。第一次 Python heredoc 也因 shell 嘗試建立暫存檔而失敗，已改用不需 heredoc 的 `python3 -c` 完成檢查。未要求升權，未修改任何檔案或執行 Git 寫入。

審查結論：需修正