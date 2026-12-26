本輪發現 2 項阻塞，三層訪談的完成條件仍未完整達成。以下缺陷由原始碼路徑確認，未進行執行期重現。

基準 SHA：b423e7fbe7d22ee689b58a7d52ddd37081ab6a6f
受審 SHA：d7cacad3f337e34aa8aa4d469f59f0527c4ccc2f

**問題清單**

1. **[阻塞] 自訂題目可繞過初始層級檢查，建立無法推進的 Plan。**

   `backend/internal/application/plan/service.go:102` 接受 `cmd.Questions`；只有題目為空、呼叫 AI 的分支才執行 `ensureLayerQuestions`（`:104`、`:112`）。若提供一題合法的 product 題目，領域建構子會接受它，卻仍固定將 Plan 初始化為 `clarifying/business`（`backend/internal/domain/plan/aggregate.go:123`、`:141`）。

   後續即使回答該 product 題目，`checkLayerAdvanceReady` 仍因題目不屬於目前 business 層而回傳 false（`backend/internal/application/plan/service.go:595`）。服務沒有其他公開的推進或補題入口，因此 Plan 會停在 business 層。

   應對最終採用的題目集合統一驗證至少包含 business 題目，並補上「自訂題目僅含 product／technical」的拒絕保存測試。此為第一層規格未達，依據：`docs/plan/stage2-allwill-workspace-plan.md:154`。

2. **[阻塞] 真實 AI 模式在訪談完成時仍強制要求新增題目，會拒絕正常的純草稿結果。**

   技術層完成後，領域物件轉為 `ready`，層級仍為 technical（`backend/internal/domain/plan/aggregate.go:367`）。Application 隨後仍呼叫 AI 整理最終草稿（`backend/internal/application/plan/service.go:246`、`:258`），但 `openai_compatible` 無條件要求回應含目標層題目（`backend/internal/adapters/planai/openai_compatible.go:177`）。

   因此，最後一次回答收到「`questions: []`＋合法 `node_drafts`」時，Adapter 會回錯，連帶使本次答案與 ready 狀態無法保存（`backend/internal/application/plan/service.go:234`、`:238`）。Application 自己的題目檢查已限定在 `clarifying`（`:266`），Mock 也會排除既有題目並允許回傳空題目（`backend/internal/adapters/planai/mock.go:163`），兩種模式行為不一致。

   應讓 Adapter 區分「需要下一層題目」與「完成訪談、整理草稿」，並補上真實 Adapter 經本地 HTTP stub 完成 technical → ready、最後回應只有草稿的測試。此為第一層三層訪談完成條件未達，依據：`docs/plan/stage2-allwill-workspace-plan.md:152`、`:154`。

3. **[建議] 一致快照回歸測試應控制讀寫交錯時機。**

   `backend/internal/adapters/postgres/plan_repo_test.go:328` 啟動並行讀者，但只有第一次寫入加入 `grp-exec`（`:381`）；後續更新均保留該群組。測試未保證讀者在第一次提交前已讀取 metadata，因此可能未碰到原始缺陷的關鍵交錯順序。建議加入可控制的同步點，並確認移除一致快照後測試必定失敗。

**前輪修正核對**

- 原有預覽連線洩漏路徑已加入兩端 ACL 過濾：`backend/internal/application/plan/service.go:471`；對應節點及連線反例斷言位於 `backend/internal/application/plan/service_test.go:414`。
- 訪談題目、答案、草稿及授權知識內容已序列化：`backend/internal/adapters/planai/openai_compatible.go:326`；HTTP request body 斷言位於 `backend/internal/adapters/planai/planai_test.go:199`。
- AI 生成初始題目與下一層題目的空集合檢查已加入：`backend/internal/application/plan/service.go:112`、`:266`；但仍有上述兩項缺口。
- 無既有交易的讀取路徑已使用 Repeatable Read 唯讀交易：`backend/internal/adapters/postgres/plan_repo.go:349`。若 context 已含交易，仍沿用該交易而不驗證隔離等級（`:357`）；本項修正的保證範圍應據此理解。

上述為讀檔核對結果，不代表相關測試已由本輪執行通過。

**驗證結果**

本輪以 `/Library/Developer/CommandLineTools/usr/bin/git` 實測：

- `git merge-base --is-ancestor <基準> <受審>`：exit 0。
- `git diff --check <基準> <受審>`：exit 0，無輸出。
- `git diff --name-status <基準> <受審>`：exit 0，全部為新增檔案，未修改或刪除既有測試。
- `git diff --exit-code <受審>`、`git status --porcelain`：均 exit 0、無輸出，工作目錄與受審版本一致。
- `gofmt -l` 檢查全部 10 個變更檔：exit 0，無輸出。
- `python3 -B -c` 唯讀範圍、行數與直接 import 檢查：exit 0；共 10 檔、3,771 行，最大檔案 665 行，範圍外檔案及禁止直接 import 均為空。允許範圍依據：`docs/plan/stage2-allwill-workspace-plan.md:156`。
- 本機遠端追蹤分支與受審版本一致；未連線確認遠端即時狀態。

**未驗證項目與原因**

- 未執行規劃書要求的 `go vet`、`go test -race -count=1`、`go list`：可能產生編譯快取或暫存檔，與嚴格唯讀限制衝突。靜態 import 檢查不替代 `go list`。
- 未執行 PostgreSQL 測試：helper 會建立 schema、套用 migration 及刪除 schema，見 `backend/internal/testutil/pgtest.go:47`、`:66`、`:75`。
- 交接紀錄 `../ai-sdlc-team-platform-records/stage2-allwill-workspace/handoff-p3.md:23` 所列測試 exit 0 為執行者紀錄，本輪未獨立重現。
- 外部 LLM 連線及 M4–M7 整合未驗證；交接紀錄同檔 `:27`、`:28` 已揭露。
- 上述兩個阻塞反例未動態執行；判定依據為列出的完整控制流程。

**試跑觀察**

初始系統 Git 嘗試建立 `/tmp/xcrun_db-*` 快取遭拒；改用 CommandLineTools Git 後檢查正常。Python heredoc 亦因 shell 嘗試建立暫存檔而遭拒（exit 1），改用 `python3 -B -c` 後完成（exit 0）。未要求提權、未修改檔案、未執行 git 寫入。

審查結論：需修正