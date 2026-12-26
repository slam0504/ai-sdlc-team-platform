本輪發現 3 項阻塞問題，涉及撤權後資料重播、版本比對與 Group 資料隔離。以下行號均以受審版本為準；缺陷依實際程式路徑判定，未宣稱已完成動態重現。

基準 SHA：fb98608efc78a9033e7479beccfb6b8208d45f84
受審 SHA：fb8e39f4bb5a9d7250ae3ca4f9b1e215785a755c

**問題清單**

1. **[阻塞] 建立 Plan 的冪等重播未重新檢查完整 Group ACL。**  
   `backend/internal/adapters/httpapi/stage2_plan_handlers.go:373` 的建立端點，在重播前僅檢查請求中明示的 `visibility_group`（`:379`）；沒有檢查預設群組或完整 `source_groups`。Ops 建立端點亦同：`backend/internal/adapters/httpapi/stage2_ops_handlers.go:130`、`:142`。快取命中後，`backend/internal/application/txkit/txkit.go:134` 直接回傳既有內容，不執行包含領域授權檢查的 callback。

   反例：使用者以省略 `visibility_group` 的請求建立 Plan，之後失去該 BU 預設群組、但保留 BU、商業角色及其他群組，再以原 key 重送，仍會取得原成功回應；撤除其中一個來源群組也有相同缺口。完整授權規則要求同時具備 visibility 與全部 source groups，見 `backend/internal/domain/plan/aggregate.go:187`。這違反 `docs/plan/stage2-allwill-workspace-plan.md:72` 與 `docs/acceptance/stage2-allwill-workspace.md:54`。現有撤權測試只涵蓋 answers，見 `backend/internal/e2e/stage2_workspace_test.go:425`、`:433`。

   修正須讓兩種建立操作在回傳快取前檢查完整授權，並補上撤除預設群組及來源群組後重播的測試。屬第一層權限缺陷。

2. **[阻塞] answers 接受 `If-Match: "0"`，跳過呼叫者版本比對。**  
   `backend/internal/adapters/httpapi/stage2_plan_handlers.go:410`、`:419` 將解析結果直接傳給 application；解析器允許零，見 `backend/internal/application/txkit/txkit.go:249`。但 `backend/internal/application/plan/service.go:219` 先取目前版本，僅在傳入版本大於零時比對（`:220`），最後使用目前版本更新（`:242`）。

   因此對已有版本的、仍可作答的 Plan，以新 key、合法答案及 `If-Match: "0"` 提交，可跳過原應拒絕的版本不符。資料庫仍有更新時的版本保護，但無法保證呼叫者提供的版本成立。這違反 `docs/plan/stage2-allwill-workspace-plan.md:72` 的版本不符回 409 契約。

   修正須確保 answers 的每個有效版本值都參與比對，並加入零版本、過期版本不寫入的測試。屬第一層規格未達。

3. **[阻塞] Workspace 待簽 Gate 未依目標節點的 Group ACL 過濾。**  
   `backend/internal/adapters/httpapi/stage2_gate_handlers.go:44` 只依 BU 與 state 取得 Gate；`:53` 的迴圈只排除部分 `role_grant`，隨即輸出完整 DTO。底層 `backend/internal/application/gate/queries.go:56` 也沒有呼叫者 Group 篩選。回應包含目標 ID、作者、簽核紀錄與 bindings，見 `backend/internal/adapters/httpapi/gate_dto.go:96`。

   同 BU、缺少受限節點群組的使用者，仍可從 `/gates/inline` 取得其 Gate；Workspace 又在 `backend/internal/adapters/httpapi/stage2_plan_handlers.go:186` 使用同一結果，於 `:241` 計入統計、於 `:316` 回傳待辦。這與 `docs/acceptance/stage2-allwill-workspace.md:33`「僅回傳授權 Group 內的統計與待辦」不符。既有 Gate 清單也未做 Group 過濾（`backend/internal/adapters/httpapi/gate_handler.go:164`），因此沿用它不足以滿足本階段契約。

   修正須依 Gate 目標資源的可讀權限過濾內容與數量，並補同 BU、不同 Group 的隔離測試。屬第一層權限缺陷。

4. **[建議] SoD 查詢失敗時，Inline Gate 仍可能標示可簽核。**  
   `backend/internal/adapters/httpapi/stage2_gate_handlers.go:126` 只處理查詢成功且使用者在排除名單的情況；查詢失敗後仍可能於 `:139` 回傳 `true`。建議改為不可簽核並揭露無法判定的原因。實際簽核會於 `backend/internal/application/gate/lifecycle.go:175` 遇錯停止，故目前證據支持的是提示不一致，未證明可繞過 SoD，不列阻塞。

**驗證結果**

- 以實際 Git binary 執行 `git status --porcelain`：exit 0、輸出空白；審查結束時亦相同。
- `git merge-base --is-ancestor <基準> <受審>`：exit 0；`git diff --check <基準> <受審>`：exit 0。
- 唯讀 Python 檢查：exit 0；7 個變更檔案恰好符合 `docs/plan/stage2-allwill-workspace-plan.md:242` 的允許清單，全部不超過 700 行，最大為 647 行。
- 對全部 7 個變更檔執行 `gofmt -l`：exit 0、無輸出。
- 測試標記檢查：9 個不同 BDD 案例，符合 M6 清單。
- 紅燈至綠燈 commit 的測試 diff，只有 `PlansSummary` 欄位拆分與 JSON tag 修正，未刪減斷言；`git diff 011fffc… fb8e39f… -- backend/internal/e2e`：exit 0。
- 留存紅燈 JUnit 解析結果為 9 tests、9 failures、0 skipped，與 `../ai-sdlc-team-platform-records/stage2-allwill-workspace/red-m6.md:28` 起的 404 紀錄相符。這是實作前證據，並非受審版本測試失敗。

**未驗證項目與原因**

- 未執行 `go vet ./...`、`go test -race -count=1 ./internal/adapters/httpapi/... ./internal/e2e/... ./cmd/server/...`：會建立建置快取或暫存產物；E2E 另會建置 binary、啟動服務及寫入資料庫，不符合本次嚴格唯讀限制。
- 未執行 `STAGE2_SCOPE=backend bash scripts/run-stage2-acceptance.sh .scratch/junit-m6`：腳本會建立目錄、暫存檔與 JUnit，且包含 Docker Compose 建置及資料卷操作，見 `scripts/run-stage2-acceptance.sh:9`、`:40` 與 `backend/internal/e2e/stage2_docker_compose_test.go:49`。
- 交接紀錄 `../ai-sdlc-team-platform-records/stage2-allwill-workspace/handoff-p6.md:45` 至 `:47` 宣告上述檢查成功；本輪未重跑，讀取到的 `.scratch` 留存結果為紅燈資料，故不將交接宣告列為獨立實測通過。
- 未動態重現上述反例，亦未驗證遠端推送狀態。

**試跑觀察**

初始 `/usr/bin/git` 出現無法建立 xcrun 暫存快取的訊息；後續直接使用 `/Library/Developer/CommandLineTools/usr/bin/git`，唯讀檢查正常完成。全程未修改檔案或執行 Git 寫入操作。

審查結論：需修正