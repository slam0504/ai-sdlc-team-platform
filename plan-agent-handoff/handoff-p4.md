# Handoff: plan-agent-handoff-p4 (M4 Plan 層 MCP 工具與嚴格 ACL)

M4 第 2 輪依第 1 輪審查（[review-p4-r1.md](file:///Users/eason/playground/project/ai-sdlc-team-platform-records/plan-agent-handoff/review-p4-r1.md)）與整合者核定範圍修正 `agent_store_test.go` 斷言並補齊 `plan.read_changes` 差異欄位測試，已完成驗收並推送至遠端 `feat/plan-agent-handoff-p4-mcp-acl`（頂端 SHA：`5686b4bbcf83e65fcd7eaeeee3585b79823e154c`）。

## 目前狀態（階段識別）
- **Phase**: `plan-agent-handoff-p4`
- **Branch**: `feat/plan-agent-handoff-p4-mcp-acl`（已推送至 `origin/feat/plan-agent-handoff-p4-mcp-acl`）
- **Base Tag**: `plan-agent-handoff-base-v4`（`9fba12d1744f491d50b2b2e3ecd9e728a04b79de`）
- **Head SHA**: `5686b4bbcf83e65fcd7eaeeee3585b79823e154c`
- **Worktree**: `/Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M4-Plan-MCP---ACL-Builder-self-3c93f7c5`

## 變更摘要與已做的決定（關鍵決定理由）
- `backend/internal/domain/agent/profile.go`：
  - 保留既有 6 個工具名常數不變，僅新增 `ToolPlanReadSpec`（`plan.read_spec`）、`ToolPlanReadChanges`（`plan.read_changes`）、`ToolPlanStartBuild`（`plan.start_build`）與 `ToolPlanSubmitEvidence`（`plan.submit_evidence`），並擴充 `ValidToolNames()` 回傳完整 10 個受支援工具。
- `backend/internal/application/agentbridge/service.go`：
  - 於 `Service` 保留建構子傳入的 `events auditstore.EventStore`，並新增 `plans planstore.Repository`、`delegations plandelegation.Repository`、`snapshots plandelegation.SnapshotStore` 欄位。
  - 新增 `WithPlanDelegation(plans, delegations, snapshots)` setter 注入依賴，維持既有 `NewService(...)` 簽章相容性且未 import `application/plan`。
- `backend/internal/application/agentbridge/mcp_read_plan.go`：
  - 實作專用 `authorizePlanMCPTool(principal, toolName, buID, isWrite)`（未更動 `acl_authz.go`）：強制檢核 MCP PAT（`ViaMCP`、`IsAgent`、`OwnerUserID != ""`）、禁止 `platform_admin`（403）、`mcp:read`/`mcp:write` scope、禁止 `auditor` 寫入（403）與業務寫入角色、以及 `checkExactBUAccess`。
  - 實作 `loadAuthorizedPlanDelegation`：於交易與 `ExecuteIdempotent` 之前優先檢核 Plan 存在性、`Plan.CheckGroupAccess(principal.Groups)`（`VisibilityGroup ∈ Groups` 且 `SourceGroups ⊆ Groups`）與呼叫者 `OwnerUserID` 對應之有效委派（`delegated`/`building`/`delivered`/`stale`，明確排除 `revoked`）；任一失敗統一回傳 `errorsx.New(errorsx.CodeNotFound, "plan delegation not found or unauthorized")`，避免洩漏 Plan 是否存在或快取重放繞過。
  - `PlanReadSpec`：從凍結 `SpecSnapshot` 回傳 `{plan_id, bu_id, title, goal, delegation_id, delegation_status, snapshot_version, applied_node_ids, nodes}`。
  - `PlanReadChanges`：支援可選 `base_snapshot_version`（首次 v1 預設 `0` 且全量列於 `added_nodes`；`current > 1` 未指定時預設 `current - 1`），比對 `title`、`summary`、`lifecycle_state`、`version`、`rules`、`corner_cases`、`why_refs`、`gates` 產出 `added_nodes`、`modified_nodes`、`removed_node_ids`，並依 `stale` 狀態回報 `is_stale=true`。
  - `PlanStartBuild`（核准方案 A）：驗證 `checkOwnerSpoofing` 與 UUID `idempotency_key`，透過 `txkit.ExecuteIdempotent` 於交易內呼叫 `delegation.MarkBuilding(nodeID, now)`、`UpdateWithVersion`，並在狀態或 `StartedNodeIDs` 變更時透過 `EventStore.Append` 寫入 `PlanDelegationBuildStarted`（`actor_role='agent'`、`actor_via='mcp'`、`actor_owner_user_id`）。
  - `PlanSubmitEvidence`（核准方案 A）：驗證 40 字元小寫 hex `commit_sha`、非空 `pr_ref`、UUID `idempotency_key` 與 `checkOwnerSpoofing`，於交易內呼叫 `delegation.RecordNodeCompleted(nodeID, now)`（檢核 `node_id ∈ applied_node_ids`）、`UpdateWithVersion`，並寫入 `PlanDelegationNodeCompleted`；僅於全部 `applied_node_ids` 完成（`becameDelivered=true`）時推進為 `delivered` 並追加 `PlanDelegationDelivered` 事件。
- `backend/internal/adapters/mcp/server.go` & `backend/cmd/server/wire.go`：
  - 於 `NewServer` 註冊 `plan.read_spec`、`plan.read_changes`、`plan.start_build`、`plan.submit_evidence` 與對應 JSON Schema；`wire.go` 接線 `agentSvc.WithPlanDelegation(planRepo, planDelegationRepo, planDelegationRepo)`，未變動 `rejectAgentOnHumanControlPlane` 白名單。
- `backend/internal/adapters/postgres/agent_store_test.go`（第 2 輪由整合者核定納入 M4 允許修改清單）：
  - 原 `:73` 硬編碼斷言 `len(got2.EnabledTools) != 6` 與擴充後 `agent.ValidToolNames()`（10 個工具）衝突，依整合者核定改為 `!slices.Equal(got2.EnabledTools, p2.EnabledTools)`，保留完整工具清單持久化往返驗證。
- `backend/internal/application/agentbridge/mcp_read_plan_test.go` & `backend/internal/adapters/mcp/plan_tools_test.go`：
  - 綁定 `@bdd-scenario:PAH_UC3_1`、`@bdd-scenario:PAH_UC3_2`、`@bdd-scenario:PAH_UC4_1`、`@bdd-scenario:PAH_UC5_1`，涵蓋單元契約、PostgreSQL 整合端到端、hash chain 稽核驗證、負向 ACL 零洩漏與既有工具／`auditor` 讀取 `promise.read` 回歸。
  - 第 2 輪於 `mcp_read_plan_test.go` 新增 `TestPlanMCP_ReadChangesIndividualDiffFields`，分別單獨變動 `lifecycle_state`、`corner_cases`、`why_refs`、`gates`，驗證 `changed_fields` 精準回報。

## 已驗證項目（實測驗證結果）
- 第 2 輪驗收（含 Postgres 54329 實跑）：`PATH="/opt/homebrew/bin:$PATH" bash -c 'cd backend && go test -race ./internal/domain/agent/... ./internal/application/agentbridge/... ./internal/adapters/mcp/... ./internal/adapters/postgres/... ./cmd/server/... -count=1 && go vet ./internal/domain/agent/... ./internal/application/agentbridge/... ./internal/adapters/mcp/... ./internal/adapters/postgres/... ./cmd/server/...'`：PASS（exit 0，`domain/agent` 1.078s、`application/agentbridge` 1.306s、`adapters/mcp` 2.295s、`adapters/postgres` 7.262s、`cmd/server` 2.007s、`go vet` 全數通過）。
- 第 1 輪補充回歸（未變更涵蓋範圍）：`adapters/httpapi`（`-run "Test.*MCP|Test.*Agent|TestStage2Delegation"`）9.939s PASS、`adapters/agentbridge` 1.431s PASS。
- `gofmt -l`（第 2 輪變更檔 `agent_store_test.go`、`mcp_read_plan_test.go`）與 `git diff --check`：PASS（exit 0）。
- `git show -s --format=%B HEAD | git interpret-trailers --parse`：PASS（正確解析 `Refs: plan-agent-handoff-plan-v1`、`Phase: plan-agent-handoff-p4`）。

## 未驗證項目與原因
- `goal.start`／`taskrun.submit_evidence` 連動推進 `StateAdvancer` 與讀時對帳 `Reconciler` 實作屬 M5 範圍，本階段未實作。

## 下一步與驗證點
1. 進入 `plan-agent-handoff-p4` 第 2 輪唯讀審查（驗證 commit `5686b4bbcf83e65fcd7eaeeee3585b79823e154c`）。
2. 審查通過後由整合者合併回 `feat/plan-agent-handoff` 並執行整合驗證（`chore(verify)`）。
3. 啟動 M5（`StateAdvancer`、`Reconciler` 讀時對帳與故障恢復測試）。

## 環境設定（來源）
- **Go 工具鏈**：`/opt/homebrew/bin/go`。
- **資料庫連線**：本機 PostgreSQL 16 於 `127.0.0.1:54329` 啟動中。

## 相關連結
- **規劃書**：`plan-agent-handoff-plan-v1` — [plan-agent-handoff-plan.md](file:///Users/eason/playground/project/ai-sdlc-team-platform/docs/plan/plan-agent-handoff-plan.md)
- **前階段交接紀錄**：[handoff-p3.md](file:///Users/eason/playground/project/ai-sdlc-team-platform-records/plan-agent-handoff/handoff-p3.md)
- **M4 變更檔案**：
  - [profile.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M4-Plan-MCP---ACL-Builder-self-3c93f7c5/backend/internal/domain/agent/profile.go)
  - [service.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M4-Plan-MCP---ACL-Builder-self-3c93f7c5/backend/internal/application/agentbridge/service.go)
  - [mcp_read_plan.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M4-Plan-MCP---ACL-Builder-self-3c93f7c5/backend/internal/application/agentbridge/mcp_read_plan.go)
  - [mcp_read_plan_test.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M4-Plan-MCP---ACL-Builder-self-3c93f7c5/backend/internal/application/agentbridge/mcp_read_plan_test.go)
  - [server.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M4-Plan-MCP---ACL-Builder-self-3c93f7c5/backend/internal/adapters/mcp/server.go)
  - [plan_tools_test.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M4-Plan-MCP---ACL-Builder-self-3c93f7c5/backend/internal/adapters/mcp/plan_tools_test.go)
  - [agent_store_test.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M4-Plan-MCP---ACL-Builder-self-3c93f7c5/backend/internal/adapters/postgres/agent_store_test.go)
  - [wire.go](file:///Users/eason/.gemini/antigravity-cli/worktrees/03baee81-68ae-4ffe-a4be-2006685b6fc5/subagent-M4-Plan-MCP---ACL-Builder-self-3c93f7c5/backend/cmd/server/wire.go)
