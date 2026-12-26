# 交接紀錄：stage2-allwill-workspace-p6（M6: HTTP 整合與後端 E2E）

## 1. 狀態與 SHA
- **結論**：已完成 M6 第 4 輪審查修正（解除 `audit-m6-r3` B1）、9 案後端 E2E 驗收通過並推送遠端分支。
- **分支**：`feat/stage2-allwill-workspace-p6`
- **Worktree**：`/Users/eason/playground/project/ai-sdlc-team-platform-p6`
- **基準 SHA**：`fb98608efc78a9033e7479beccfb6b8208d45f84`
- **最新 Commit SHA（R4 修正）**：`83a3253379a55c93f87cc77a0b45bb0bfe78b131`
- **歷次 Commit**：
  - 紅燈 Commit 1：`011fffc018851d598b871cf7951f9fcfe4fe468b`
  - R1 綠燈 Commit 2：`fb8e39f4bb5a9d7250ae3ca4f9b1e215785a755c`
  - R2 修正 Commit 3：`24f5f8c85c262c790d60016167826ce56b7fd7ff`
  - R3 修正 Commit 4：`f34d76329a388e6a5066ab76f0d627a814a51f7e`
  - R4 修正 Commit 5：`83a3253379a55c93f87cc77a0b45bb0bfe78b131`
- **紅燈證據路徑**：`/Users/eason/playground/project/ai-sdlc-team-platform-records/stage2-allwill-workspace/red-m6.md`（`結論：通過`，9 案皆因路由未實作回傳 404 紅燈，exit 0）

## 2. 變更檔案與行數（全數 ≤ 700 行）
- `backend/internal/adapters/httpapi/stage2_routes.go`（236 行）
- `backend/internal/adapters/httpapi/stage2_plan_handlers.go`（577 行）
- `backend/internal/adapters/httpapi/stage2_ops_handlers.go`（141 行）
- `backend/internal/adapters/httpapi/stage2_gate_handlers.go`（186 行）
- `backend/cmd/server/wire.go`（228 行）
- `backend/internal/e2e/stage2_workspace_test.go`（694 行）
- `backend/internal/e2e/stage2_docker_compose_test.go`（157 行）

## 3. Stage 2 HTTP API 契約（全數掛載於 `humanControlPlaneMux`，錯誤採 RFC 9457）
1. `GET /api/v1/business-units/{bu_id}/workspace/overview`
   - 回傳 `{bu_id, visibility_group, blocks:{seller, builder, operations}, map:{nodes, edges}, plans_summary:{total, clarifying, ready, applied, pending_questions, pending_gates, items}, to_answer:{pending_questions, pending_gates}}`（依 Group ACL 過濾）。
2. `GET /api/v1/business-units/{bu_id}/plans`
   - 回傳 `{items: [PlanResponse...]}`（依 Group ACL 過濾）。
3. `POST /api/v1/business-units/{bu_id}/plans`
   - 需 `If-Match: "0"`、`Idempotency-Key: <uuid>`；進入冪等指紋比對前先依既有冪等紀錄驗證完整 Plan Group ACL；未命中重播後嚴格驗證 `If-Match == "0"`（非零回 409 Conflict）；回傳 HTTP 201 + 建立結果的實際 `ETag` + `PlanResponse`。
4. `GET /api/v1/business-units/{bu_id}/plans/{plan_id}`
   - Group ACL 隔離；回傳 HTTP 200 + `ETag` + `PlanResponse`。
5. `POST /api/v1/business-units/{bu_id}/plans/{plan_id}/answers`
   - 需 `If-Match`、`Idempotency-Key`；Group ACL 先於 `IdempotencyStore` 檢核；回傳 HTTP 200 + 新 `ETag` + `PlanResponse`。
6. `GET /api/v1/business-units/{bu_id}/plans/{plan_id}/impact-preview`
   - Group ACL 隔離；回傳 `{plan_id, bu_id, nodes, edges, summary:{new, stale, unchanged}}`。
7. `POST /api/v1/business-units/{bu_id}/plans/{plan_id}/apply`
   - 需 `If-Match`、`Idempotency-Key`；Group ACL 與受限群組發布防線（403 `RESTRICTED_GROUP_PUBLISH_FORBIDDEN`）皆先於 `IdempotencyStore` 檢核；單一 Postgres 交易原子寫入節點、影響邊、高風險 Gate 與 Plan 狀態；回傳 `{plan, applied_nodes, created_edges, opened_gates}`。
8. `GET /api/v1/business-units/{bu_id}/ops/feedback`
   - 回傳 `{bu_id, reports:[{report_id, bu_id, week_start, title, summary, metrics, items, created_at}]}`（`APP_ENV=development` 於 `wire.go` 冪等呼叫 `SeedOperationsFeedback`）。
9. `POST /api/v1/business-units/{bu_id}/ops/feedback/{feedback_id}/start-plan`
   - 需 `If-Match: "0"`、`Idempotency-Key: <uuid>`，進入冪等指紋比對前先依既有冪等紀錄驗證完整 Plan Group ACL；沿用 `serveIdempotentWrite`，未命中重播後嚴格驗證 `If-Match == "0"`（非零回 409 Conflict）；透過 `reentrantTxManager` 於單一 Postgres 交易內建立 Plan、連結回饋並寫入冪等紀錄；回傳 HTTP 201 + 建立結果的實際 `ETag` + `PlanResponse`。
10. `GET /api/v1/business-units/{bu_id}/gates/inline`
    - 支援 `?state=`（預設 `pending`），回傳 `{items:[{...gateDecisionResponse, etag, missing_roles, can_current_user_approve, eligible_approver_role, sod_blocked_reason}]}`；實際簽核沿用 `POST /api/v1/business-units/{bu_id}/gates/{gate_decision_id}/decisions`。

## 4. R3 審查修正摘要
- **阻塞 1**：`backend/cmd/server/wire.go` 新增 `reentrantTxManager`（當 `pgxdb.TxFromContext(ctx)` 已有外層交易時直接加入，不另開獨立交易）並注入 `plan.Service` 與 `plan.ApplyService`；`S2_S04_1` 補上真實 Postgres trigger 驗證回饋連結失敗與冪等紀錄寫入失敗時內層 Plan 零殘留且同 key 重試成功。
- **阻塞 2**：`handleCreatePlan` 未命中重播後嚴格驗證 `expectedVer != 0` 回傳 HTTP 409 Conflict（RFC 9457）；`S2_S02_1` 補上 `If-Match: "99"` 呼叫 `POST /plans` 回 409 且零殘留斷言。
- **阻塞 3**：`stage2_routes.go` 新增 `checkExistingIdempotentPlanACL`，於 `handleCreatePlan` 與 `handleStartPlanFromFeedback` 進入冪等指紋比對前先查既有冪等紀錄並呼叫 `planSvc.GetPlan` 驗證完整 `visibility_group` + 全部 `source_groups`（含檢索自動累積群組），無權立回 403；`S2_S02_4` 補上自動累積 `grp-sales` → 撤權 → 同 key 修改 title 重送必回 403（非 `IDEMPOTENCY_PAYLOAD_MISMATCH`）之測試。
- **建議**：本交接文件更新為「回傳建立結果的實際 ETag」並將主受審 SHA 更新為 R3 SHA。

## 4. R4 審查修正摘要
- **B1 修正（`stage2_ops_handlers.go`）**：`handleStartPlanFromFeedback` 改用 `serveIdempotentWrite`（呼叫 `parseWriteHeaders(r)` 強制要求 `If-Match` 與 `Idempotency-Key`），進入冪等前保留 `checkExistingIdempotentPlanACL`，重播時執行 `verifyReplayedPlanACL`，未命中重播之 callback 內嚴格檢查 `if expectedVer != 0` 回傳 HTTP 409 Conflict（不建立 Plan、不連結回饋）。
- **測試補齊（`stage2_workspace_test.go` `S2_S04_1`）**：新增省略 `If-Match` 回傳 4xx 且零建立、`If-Match: "99"` 回傳 409 且零建立，以及 `If-Match: "0"` 建立後同 key 重播通過之斷言（檔案維持 694 行）。

## 5. 驗證結果（R4）
- `ac_trace.py --red S2_S01_1 ... S2_S06_1 --phase stage2-allwill-workspace-p6`：exit `0`（9 案皆 404 紅燈）。
- `go vet ./...`：exit `0`。
- `go test -race -count=1 ./internal/adapters/httpapi/... ./internal/e2e/... ./cmd/server/...`：exit `0`（Stage 1 全量與 Stage 2 九案全綠）。
- `STAGE2_SCOPE=backend bash scripts/run-stage2-acceptance.sh .scratch/junit-m6`：exit `0`。
- 行數檢查（`≤ 700`）：exit `0`（最大 `stage2_workspace_test.go` 694 行）。
