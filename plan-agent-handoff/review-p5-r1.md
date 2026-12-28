本輪需修正：發現故障恢復缺口、修改範圍不符，以及指定驗收尚未完整通過。

基準 SHA：c30b324b624d0eb5d75e6da283fc8c208a348046
受審 SHA：1f47f462482e207d80832f88684e3dca1c3712d4

以下程式路徑皆相對於指定工作目錄；交接紀錄為使用者指定的 `handoff-p5.md`。

**問題清單**

1. **[阻塞] 後續成功提交證據會永久掩蓋先前開工同步失敗。**  
   單節點委派中，若 `goal.start` 已成功，但委派推進失敗，程式會記錄 `sync_error`。故障解除後，若先提交 `taskrun.submit_evidence`、尚未讀取委派，`OnEvidenceSubmitted` 會直接完成該節點、轉成 `delivered`，並清除 `sync_error`；它沒有先補回遺漏的開工進度與事件。之後終態委派不再接受對帳，因此 `started_node_ids` 與 `PlanDelegationBuildStarted` 永久缺漏，且不再顯示同步異常。  
   證據：`backend/internal/application/plan/delegation_advancer.go:142`、`:146`、`:192`、`:360`、`:382`、`:634`；終態讀取略過對帳見 `backend/internal/application/plan/delegation_service.go:621`；單節點完成直接轉終態見 `backend/internal/domain/plan/delegation.go:212`。這違反 `docs/plan/plan-agent-handoff-plan.md:86`、`:91` 的開工紀錄與故障補回契約，屬第一層規格未達。  
   請補上此恢復路徑及自動化案例，確認在終態之前遺漏的開工進度與稽核事件均已補齊。此項為靜態程式路徑查證，未執行故障重現。

2. **[阻塞] `service.go` 超出 M5 明列的修改範圍。**  
   `docs/plan/plan-agent-handoff-plan.md:171` 列出的六個允許檔案不包含 `backend/internal/application/agentbridge/service.go`，但本輪新增了欄位與 setter，見該檔 `:32`、`:118`；指定範圍的 `git diff --name-status` 也列出此檔變更，exit 0。  
   這是接線所需的小幅修改，但本次提供的規劃書與交接紀錄未載明範圍擴充核准。依第一層越界修改規則，須補齊授權依據或調整實作範圍，審查者不能代為核准。

3. **[阻塞] 指定驗收仍有失敗，排除後通過不能視為完成。**  
   `docs/plan/plan-agent-handoff-plan.md:174` 要求完整執行相關 application 與 E2E 測試，沒有排除項目。交接紀錄 `handoff-p5.md:39` 使用 `-skip TestS2_S06_1_DockerComposeStage2MigrationAPIAndSPA`，`:46` 明載該測試曾因缺少 `@playwright/test` 失敗，`:50` 才安排整合後補驗。  
   本輪另確認 `frontend/node_modules` 不存在；該測試確實呼叫 Playwright，見 `backend/internal/e2e/stage2_docker_compose_test.go:179`、`:185`。這支持交接所述的環境缺漏，但不能證明完整驗收已通過，也不代表已確認產品回歸。請於環境備妥後取得指定完整指令的通過證據，並修正 `handoff-p5.md:3`「已完成驗收」的表述。

4. **[建議] 成功路徑測試應在讀取對帳之前驗證 hook 已完成寫入。**  
   E2E 在 `goal.start` 後先呼叫委派列表，再檢查狀態；提交證據後則先讀取 overview。這兩種讀取都會觸發對帳，因此狀態斷言可能由對帳補成預期結果，無法單獨證明寫入後的 hook 生效。  
   證據：`backend/internal/e2e/plan_delegation_flow_test.go:398`、`:419`、`:440`；讀取對帳見 `backend/internal/application/plan/delegation_service.go:487`、`:605`。建議先直接查詢資料庫狀態及事件，再驗證讀取結果，另補冪等重播不重複呼叫 hook 的案例。本輪未執行移除 hook 的變異測試。

**驗證結果**

本輪實際執行的唯讀檢查：

- `git merge-base --is-ancestor`（指定兩 SHA）：exit 0。
- `git rev-parse`：HEAD 與本機遠端追蹤分支皆對應受審版本，base tag 對應基準版本，exit 0。
- `git status --porcelain=v1`：exit 0，無輸出。
- `git diff --check`（指定兩 SHA）：exit 0，無輸出。
- 七個變更檔的 `gofmt -l`：exit 0，無輸出。
- `git show -s --format=%B`：exit 0，包含相符的 `Refs`、`Phase` trailer。
- `git diff --name-status`：exit 0；四個修改檔、三個新增檔，沒有修改既有測試。

靜態核對確認 hook 位於原冪等交易成功之後，錯誤只記警告；擁有者及節點過濾、快照時間截斷亦有實作。證據：`backend/internal/application/agentbridge/mcp_write_goal.go:157`、`mcp_write_evidence.go:219`；`backend/internal/application/plan/delegation_advancer.go:299`、`:340`、`:537`。

**未驗證項目與原因**

- 未執行 `go test -race`、`go vet`、Go build 或 MCP adapter 回歸：這些指令會產生建置／快取檔案，不符合本次嚴格唯讀限制。
- 未執行 PostgreSQL、故障注入或 Docker Compose E2E：測試會建立及刪除 schema、寫入資料、建立觸發器與啟動服務。證據：`backend/internal/testutil/pgtest.go:47`、`:66`、`:75`；`backend/internal/e2e/plan_delegation_flow_test.go:468`；`backend/internal/e2e/stage2_docker_compose_test.go:61`。
- 交接紀錄 `handoff-p5.md:39` 至 `:43` 的 PASS 為執行者記載，本輪未獨立重現。
- 未確認遠端即時頂端；本輪只核對本機遠端追蹤參照。

**試跑觀察**

系統 `git` 曾輸出無法建立 `/tmp/xcrun_db-*` 快取的訊息。改用 `/Library/Developer/CommandLineTools/usr/bin/git` 後，相關唯讀檢查成功且沒有該訊息；未要求放寬權限或修改檔案。

審查結論：需修正