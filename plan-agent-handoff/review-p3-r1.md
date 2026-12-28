本輪發現 4 項阻塞，需修正後重審。以下程式路徑均相對於指定工作目錄；行號以受審版本為準。

基準 SHA：227e6d8577526a94b8729a9fa8119d5d7db465d1
受審 SHA：49f5e645f8db381bdde8a3c7099367831625fdd6

**審查結論與問題清單**

依草案第 4.4 節雙層判定，以下涉及安全、狀態一致性或規格未達，列為第一層阻塞。均為讀檔查證結果，未宣稱已動態重現。

1. **[阻塞] 啟動指令未正確處理 shell 引號。**  
   `plan_handoff_renderer.go:151–161` 將 Plan 標題組入 prompt，再以 Go `%q` 產生 Claude、Codex、Gemini 啟動指令；Go 字串引號不能保證 shell 將內容視為純文字，可能造成非預期展開或命令執行。Plan 標題僅檢查非空，未排除此類內容（`backend/internal/domain/plan/aggregate.go:100–103`）。應沿用既有 `posixShellQuote`，並檢查 custom MCP 指令的動態參數。  
   證據：`backend/internal/adapters/agentbridge/plan_handoff_renderer.go:151–165`、`backend/internal/adapters/agentbridge/renderer.go:159–160`。

2. **[阻塞] 建立委派與 Reopen 沒有共同的一致性檢查。**  
   建立流程在交易前讀取 Plan、判定 Gate 並取得節點快照；進入交易後只查委派，未重驗 Plan 狀態或版本。因此建立請求讀到 `applied` 後，若 Reopen 先提交，後續仍能建立 `delegated` 委派，而 Reopen 當時查不到這筆尚未建立的紀錄，無法標記為 `stale`。應讓資格檢查與寫入共用可防止競態的交易／鎖定機制。  
   證據：`backend/internal/application/plan/delegation_service.go:263–302`、`:323–339`、`:494–507`；`backend/internal/application/plan/service.go:270–285`。規格要求見 `docs/plan/plan-agent-handoff-plan.md:88`。

3. **[阻塞] 交接包產生失敗時，委派已經提交，重試會遭 409。**  
   委派、快照與事件交易完成後，才呼叫 renderer。renderer 確實可能拒絕輸入，例如明文 PAT 檢查失敗；此時 API 回錯誤，但有效委派已保留，再次請求會走重複委派的 409 分支，無法取得交接包。刷新流程也有同樣問題。應在提交前完成必要的產生與驗證，或提供可恢復取得交接包的流程。  
   證據：`backend/internal/application/plan/delegation_service.go:329–335`、`:425–447`；既有拒絕案例見 `backend/internal/adapters/agentbridge/plan_handoff_renderer_test.go:153–163`。

4. **[阻塞] auditor 資格查詢回應與 BDD 不符，新測試反而固定了不同契約。**  
   `PAH_UC1_4` 明定 auditor 查詢資格或建立委派均回 403；目前資格查詢使用允許 auditor 的讀取授權，回 200 與 `role_forbidden`，HTTP 測試也明確要求 200。規劃書只明列禁止「建立」，但並未授權覆寫更具體的 BDD 查詢規則；本輪不能以測試通過代替規格符合。應依核定契約修正實作及測試；若要改契約，須先取得規格變更核定。  
   證據：`docs/bdd/plan-agent-handoff.feature:33–38`、`docs/plan/plan-agent-handoff-plan.md:58`、`backend/internal/adapters/httpapi/stage2_delegation_handlers.go:81`、`:186–192`、`backend/internal/adapters/httpapi/stage2_delegation_handlers_test.go:269–278`。

5. **[建議] 補上 Reopen 失敗時的交易回復測試。**  
   現有測試驗證成功標記 `stale`，但未驗證委派更新或事件寫入失敗時，Plan 與所有委派均回復。測試交易管理器目前只納入委派儲存庫與事件儲存庫，未納入 Plan 儲存庫。  
   證據：`backend/internal/application/plan/delegation_service_test.go:148–155`、`:488–514`。

**驗證結果**

本輪實際執行：

- `git merge-base --is-ancestor <基準> <受審>`：exit 0。
- `git diff --check <基準> <受審>`：exit 0，無輸出。
- 對全部 11 個變更檔執行 `gofmt -l`：exit 0，無未格式化檔案。
- 唯讀 Python 範圍檢查：exit 0；11 個變更檔均符合 M3 白名單，越界清單為空。
- 差異檢查確認既有 `Render(...)`、golden、migration 均未變更；3 個測試檔全部為新增，未修改或刪除既有測試。檢查程式 exit 0。
- commit trailer 解析：exit 0，取得正確的 `Refs: plan-agent-handoff-plan-v1`、`Phase: plan-agent-handoff-p3`。
- HEAD 與本機遠端追蹤分支均符合受審版本；審查前後 `git status --porcelain=v1` 均為空，exit 0。未連線確認遠端伺服器現況。

**未驗證項目與原因**

- 未執行規劃書 M3 的 `go test -race`，以及交接紀錄列出的 `cmd/server` 測試、各項 `go vet`。這些命令可能寫入編譯快取、暫存檔，測試亦可能修改資料庫，與本輪嚴格唯讀限制不符；屬未驗證，並非實測失敗。
- 交接紀錄宣告上述測試通過，但本輪未獨立重跑，不能列為本輪通過證據。來源：`/Users/eason/playground/project/ai-sdlc-team-platform-records/plan-agent-handoff/handoff-p3.md:35–40`。
- 未動態重現 shell 安全問題、並行 Reopen 或 renderer 失敗後的資料狀態。
- MCP、正式 Reconciler 與前端 E2E 留待 M4–M7，與交接紀錄的階段界線一致；不因這些後續功能尚未實作而阻塞 M3。來源：同交接紀錄 `:42–44`。

**試跑觀察**

初始 `/usr/bin/git` 出現建立 `/tmp/xcrun_db-*` 快取遭拒的訊息；後續改用已存在的 `/Library/Developer/CommandLineTools/usr/bin/git` 並關閉 login shell，唯讀核對正常完成。未提升權限、未修改檔案、未執行 git 寫入操作。

審查結論：需修正