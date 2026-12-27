# 交接紀錄：uat-p2-diff-attachments-p1

- **一句話結論**：通過 — 完成 P2-1 版本歷程 Diff、P2-2 `/goal` 交接包納入 ACL 討論留言、P2-3 圖說 SHA-256 附件登記與 `Gate1` 綁定，並於 R5 修正 `review-p1-r4` 所指取消 `gate1-attachment-select` 選取後切換節點仍送出舊 `spec_manifest` 之阻塞項，6/6 BDD 驗收與全量回歸（含 37/37 E2E）通過並已推送（`b8e9ca01746434c0e3a8443caf89cdca5ce62137`）。
- **關鍵事實（最多 5 行）**：
  1. 分支 `feat/uat-p2-diff-attachments-p1` 頂端 SHA：`b8e9ca01746434c0e3a8443caf89cdca5ce62137`（R5 修正取消附件選取未同步清除自動帶入 `spec_manifest` 並附第 5 筆回歸測試）；紅燈 commit SHA：`95be17a86791c6d91fdc146f1c25bedf64d15ea8`（base tag `uat-p2-diff-attachments-p1-base`：`98c95030e19a9eab1e645beb7a5d6f9584ba0b47`）。
  2. 變更範圍（26 檔）：後端 `revisions` API、`agentbridge` optional `WithDiscussionStore`、`005_node_attachments.up.sql` + `attachment` 領域／倉儲／Handler、前端 `NodeDetailDrawer.tsx`、`GateInboxView.tsx`、`api.ts`、`node-drawer.css`、6 案例 E2E 測試與 `gate1-attachment-switch-race.spec.ts` 回歸測試（5 案例）；未動 `HandoffRenderer.Render`、`renderer_outputs.json`、既有遷移或規格檔。
  3. R5 阻塞項修正：`GateInboxView.tsx` 於 `gate1-attachment-select` 的 `onChange` 切回空白選項（`!digest`）時，先取 `prevDigest = autoBoundAttachmentDigestRef.current`，若非空則立即呼叫 `clearAutoBoundSpecManifestFromDraft(prevDigest)`（合法 JSON 直接清除 `spec_manifest`、無效 JSON 記錄至 `staleAutoBoundDigestRef`）再清空來源追蹤 ref；並於 `gate1-attachment-switch-race.spec.ts` 新增第 5 筆回歸測試驗證取消選取→切換節點→送出 `Gate1` 獲 HTTP 422 且不帶舊雜湊。
  4. 實測驗證：`ac_trace.py --red` 6/6 紅燈（`red-p1.md`）、`ac_trace.py --run` 6/6 通過（`acceptance-run-p1.md`，HEAD `b8e9ca01746434c0e3a8443caf89cdca5ce62137`）、全量後端 32 個 Go 測試套件與前端 `typecheck`/`build`/37 個 Playwright E2E（含 5 筆切換競態、無效 JSON 還原、語法修復與取消選取回歸）全數通過（`test-full-p1.log`）。
  5. 下一步：整合者依 4.4 送獨立唯讀審查者複審受審 SHA `b8e9ca01746434c0e3a8443caf89cdca5ce62137`，通過後執行 4.5 squash 合併與 4.6 整合驗證。

- **目前狀態**：待審查（分支：`feat/uat-p2-diff-attachments-p1`，最新 SHA：`b8e9ca01746434c0e3a8443caf89cdca5ce62137`）
- **基準起點**：`uat-p2-diff-attachments-p1-base`（`98c95030e19a9eab1e645beb7a5d6f9584ba0b47`）
- **相關連結**：規格 `docs/acceptance/uat-p2-diff-attachments.md` ｜ 核准 `acceptance-approval-v1.md` ｜ 紅燈 `red-p1.md` ｜ 驗收 `acceptance-run-p1.md` ｜ 票單 `uat-p2-diff-attachments-p1-base`

## 1. 變更檔清單（26 檔）
- `backend/migrations/005_node_attachments.up.sql`
- `backend/internal/domain/attachment/attachment.go`
- `backend/internal/domain/attachment/attachment_test.go`
- `backend/internal/ports/attachmentstore/store.go`
- `backend/internal/adapters/postgres/attachment_repo.go`
- `backend/internal/adapters/postgres/attachment_repo_test.go`
- `backend/internal/application/attachment/service.go`
- `backend/internal/application/decision/revisions.go`
- `backend/internal/application/decision/revisions_test.go`
- `backend/internal/application/agentbridge/service.go`
- `backend/internal/application/agentbridge/profile_handoff.go`
- `backend/internal/application/agentbridge/handoff_discussion_test.go`
- `backend/internal/adapters/httpapi/decision_handler.go`
- `backend/internal/adapters/httpapi/decision_queries.go`
- `backend/internal/adapters/httpapi/stage2_attachment_handlers.go`
- `backend/internal/adapters/httpapi/stage2_attachment_handlers_test.go`
- `backend/internal/adapters/httpapi/stage2_routes.go`
- `backend/cmd/server/wire.go`
- `backend/internal/testutil/httpharness/http_harness.go`
- `docs/acceptance/uat-p2-diff-attachments.tests.md`
- `frontend/e2e/gate1-attachment-switch-race.spec.ts`
- `frontend/e2e/uat-p2-diff-attachments.spec.ts`
- `frontend/src/stage2/api.ts`
- `frontend/src/stage2/node-drawer.css`
- `frontend/src/stage2/NodeDetailDrawer.tsx`
- `frontend/src/components/GateInboxView.tsx`

## 2. 已做的決定
- **版本歷程重建**：於 `appdecision.Service.ListNodeRevisions` 先檢查 BU 與 `visibility_group` Group ACL（跨 BU／缺群組回 403；不存在回 404），再經 `EventStore.ListAggregateEvents` 僅萃取 `DecisionNodeProposed` 與 `DecisionNodeRevised` 的 PascalCase payload，確保狀態轉換事件不干擾文字欄位對照；前端於 `version >= 2` 的卡片渲染 `s2-revision-diff-${rev.version}` 並以紅底刪除線／綠底對照標題、摘要與增減之業務規範／邊界情境。
- **`/goal` 討論留言整合**：於 `agentbridge.Service` 新增 optional `WithDiscussionStore` 注入 `discussionRepo`，完全保留 `HandoffRenderer.Render(...)` 簽章與 12 筆 golden 輸出不變；僅於 `len(comments) > 0` 時將依 `principal.Groups` 過濾後之留言附加至 `pkg.WorkBrief`（Markdown `## Discussion Notes` 或 JSON `discussion_notes`）並再次執行 `ContainsPlaintextPAT` 檢查。
- **圖說附件登記與授權規則**：沿用既有 `stage2ActionRules` 的 `node:comment_read`／`node:comment_write` 授權動作名檢查角色權限，搭配 `attachment.Service` 嚴格檢查 BU、`visibility_group`、副檔名白名單、禁路徑分隔符、`^sha256:[a-f0-9]{64}$` 與 50MB 上限，避免更動既有 6 規則測試；無效輸入回傳 400（`errorsx.CodeInvalidArgument`），唯讀角色／跨 BU／缺群組回傳 403。
- **Gate1 目標節點切換競態、無效 JSON 還原／語法修復與取消附件選取防護（R2–R5）**：`GateInboxView.tsx` 以 `attachmentsForNodeId`、`attachmentsLoading`、`attachmentRequestSeqRef` 與 `AbortController` 確保切換節點時立即隱藏舊節點附件選單且忽略過期回應；以 `autoBoundAttachmentNodeIdRef` 與 `autoBoundAttachmentDigestRef` 追蹤從附件選單自動帶入的 `spec_manifest`，於切換節點、離開 `Gate1` 或將 `gate1-attachment-select` 改回空白選項（`!digest`）時經 `clearAutoBoundSpecManifestFromDraft` 清除 `structuredValues.spec_manifest`（若 `bindingsText` 合法則同步清除 JSON 內欄位；若 `bindingsText` 無效則保留無效 JSON 草稿並將舊節點雜湊寫入 `staleAutoBoundDigestRef`）。後續使用者若僅修復 JSON 語法且 `spec_manifest` 仍等於 `staleAutoBoundDigestRef`，`handleBindingsTextChange` 會自動移除該失效 `spec_manifest` 並同步清除表單／JSON 草稿；若點擊「捨棄無效 JSON 並還原為表單值」或改選新節點附件則清空 `staleAutoBoundDigestRef`，且 `handleOpenGate` 另設送出前雙重防線阻擋殘留之失效雜湊。

## 3. 已驗證／未驗證
- **已驗證**：
  - `ac_trace.py --red`（6 案例 `UATP2_S01_1` ~ `UATP2_S03_2`）→ exit 0（受測 SHA：`95be17a86791c6d91fdc146f1c25bedf64d15ea8`；報告：`/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/red-p1.md`）
  - `ac_trace.py --run`（6 案例 `UATP2_S01_1` ~ `UATP2_S03_2`）→ exit 0，6/6 通過（受測 SHA：`b8e9ca01746434c0e3a8443caf89cdca5ce62137`；報告：`/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/acceptance-run-p1.md`）
  - `cd backend && go vet ./... && go test -count=1 ./...` → exit 0，32 個有測試的 Go 套件全數通過含 12 筆 `TestRenderer_GoldenEquivalence`（受測 SHA：`b8e9ca01746434c0e3a8443caf89cdca5ce62137`；長輸出：`/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log`）
  - `cd frontend && npm run typecheck && npm run build && npm run test:e2e` → exit 0，37/37 Playwright Chromium E2E 全數通過，含 `gate1-attachment-switch-race.spec.ts` 5 筆切換競態、無效 JSON 還原、語法修復與取消附件選取回歸測試（受測 SHA：`b8e9ca01746434c0e3a8443caf89cdca5ce62137`；長輸出：`/Users/eason/playground/project/ai-sdlc-team-platform-records/uat-p2-diff-attachments/test-full-p1.log`）
- **未驗證**：
  - 尚待獨立唯讀審查者依 `git-branch-workflow` 4.4 與 `bdd-acceptance` 9 進行 R5 覆審。

## 4. 下一步
1. 整合者將更新後之 `acceptance-run-p1.md`、`test-full-p1.log`、`handoff-p1.md` 提交至 `workflow-records` 分支，並呼叫 `./scripts/invoke-reviewer.sh` 審查 `b8e9ca01746434c0e3a8443caf89cdca5ce62137`。
2. 審查通過後依 4.5–4.6 執行 squash 合併至 `feat/uat-p2-diff-attachments` 與整合驗證。

## 5. 環境設定（嚴禁寫入密碼或 Token）
- 本機測試資料庫：`TEST_DATABASE_URL`（預設 `postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable`，由本機 Docker `sdlc-test-pg` PostgreSQL 16 提供）。
- Node／Go 工具鏈路徑：`/opt/homebrew/bin:/usr/local/go/bin:/usr/local/bin`。
