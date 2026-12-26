自測通過

- **狀態**：待審查
- **階段**：`stage2-allwill-workspace-p5`（M5: 高風險套用、Gate 映射與 SoD）
- **分支 / Worktree**：`feat/stage2-allwill-workspace-p5`（`/Users/eason/playground/project/ai-sdlc-team-platform-p5`）
- **基準 SHA**：`194b346dba4524d8c3dad6d67334d3ba6ccfd978`
- **受審 SHA**：`adde50b21f3529907fe766c57a7e779053d34c15`
- **歷史受審 SHA**：R1 `49de493954850600555840ac118abf39bf15d088`、R2 `b3d52101d799850a92630ca71faee87c24742d3f`、R3 `16bbc2ef5adeaa0224943b11188e9286841e2b56`
- **修改檔案**（嚴格於允許邊界內，全部 `≤ 700` 行）：
  - `backend/internal/application/plan/gate_mapping.go`（214 行）
  - `backend/internal/application/plan/gate_mapping_test.go`（230 行）
  - `backend/internal/application/plan/apply.go`（686 行）
  - `backend/internal/application/plan/apply_test.go`（685 行）
  - `backend/internal/adapters/authz/stage2_action_rules.go`（45 行）
  - `backend/internal/adapters/authz/stage2_action_rules_test.go`（155 行）
- **交付摘要**：
  1. `gate_mapping.go` 實作宣告式高風險 Gate 映射（`drop_paying_customer`、`promise_change`、`Gate1`）與 Fail-Closed 必要 bindings 驗證（含 `affected_paying_customer_count` 正整數與數量一致檢查）。
  2. `apply.go` 實作 `ApplyService.ApplyPlan`（`ApplyTxRunner` / `NodeApplier` / `GateOpener` 小型交易 port，零 adapter/pgx 依賴）：嚴格驗證 BU 與 Group 子集合 ACL、受限 Group 發布防線（`RESTRICTED_GROUP_PUBLISH_FORBIDDEN` 零寫入）、Plan `If-Match` 版本與 `ready` 狀態、目標既有節點版本漂移防護（Conflict 409），以及單一交易原子執行多節點寫入（低風險直確 `ConfirmLowRiskTx`、高風險建 `Proposed`）、影響邊建立、高風險 Gate 開立與 Plan 轉 `applied`。
  3. `stage2_action_rules.go` 註冊 `plan:read`、`plan:write`、`ops:feedback_read`、`ops:feedback_write`（全部 `AllowAgent: false`、`ForbidPlatformAdmin: true`，寫入類禁 `auditor`）。
- **自動化驗收結果**：
  - 全套驗收指令（`go vet`、`go test -race -count=1 ./internal/application/plan/... ./internal/adapters/authz/... ./internal/domain/...`、`go list` 依賴檢查、`wc -l ≤ 700`、`git diff --quiet -- policy/gate-signoff-matrix.yaml backend/internal/application/plan/service.go`）：**exit 0**。

---

### R2 修正紀錄（四項第一層安全阻塞全修）

- **最新受審 SHA**：`b3d52101d799850a92630ca71faee87c24742d3f`
- **更新檔案與行數**（全數 `≤ 700` 行）：
  - `backend/internal/application/plan/apply.go`（693 行）
  - `backend/internal/application/plan/apply_test.go`（684 行）
  - 其餘 4 檔維持不變：`gate_mapping.go`（214）、`gate_mapping_test.go`（230）、`stage2_action_rules.go`（45）、`stage2_action_rules_test.go`（155）
- **修正摘要**：
  1. **阻塞 1（型別一致與最大風險 Gate）**：交易內預檢核對 `d.NodeType == target.NodeType`（不符回傳 `TARGET_NODE_TYPE_MISMATCH` 零寫入），並以 `target.NodeType` 與 `max(target.ActivePayingCustomers, d.ActivePayingCustomers)` 決定 Gate 與風險等級。
  2. **阻塞 2（Active 節點高風險隔離）**：對既有非 `Proposed`（`Active`/`Stale`）節點執行高風險 `upsert`（含從 0 升格 >0 付費客戶）時，不再直接 `ReviseNodeTx` 改寫原節點，改以 `caller.UserID` 建立新 `Proposed` 提案節點、`depends_on` 關聯原節點並開立 pending Gate，原 `Active` 節點維持不變。
  3. **阻塞 3（高風險下架 SoD 防自簽）**：高風險 `drop`（含 `drop_paying_customer`）改以 `caller.UserID` 建立 `Proposed` 下架提案節點（`depends_on` 關聯原付費節點，原節點保持 `Active`）並對提案節點開立 Gate，確保提案者（即使非原節點作者）必遭 `forbid_author_approval` 拒絕，須其他 `seller`＋`bu_owner` 雙簽。
  4. **阻塞 4（交易內目標與邊端點 Group ACL）**：寫入前於交易內逐一查核所有 `d.TargetNodeID` 與外部 `e.TargetNodeID` 是否屬於 `caller.Groups` 且等於 `bu.VisibilityGroup`，任一未授權即 Fail-Closed 回傳 `CodeForbidden` 且零寫入。
- **R2 自動化驗收結果**：全套驗收指令（`gofmt`、`go vet`、`go test -race -count=1`、`go list`、`wc -l ≤ 700`、`git diff --quiet`）全部 **exit 0**。

---

### R3 修正紀錄（`drop_paying_customer` 原節點綁定、提交前重驗與回滾斷言恢復）

- **受審 SHA**：`16bbc2ef5adeaa0224943b11188e9286841e2b56`
- **更新檔案與行數**（全數 `≤ 700` 行）：
  - `backend/internal/application/plan/apply.go`（686 行）
  - `backend/internal/application/plan/apply_test.go`（685 行）
  - 其餘 4 檔維持不變：`gate_mapping.go`（214）、`gate_mapping_test.go`（230）、`stage2_action_rules.go`（45）、`stage2_action_rules_test.go`（155）
- **修正摘要**：
  1. **`drop_paying_customer` 綁定原付費節點＋SoD Fail-Closed**（解 `audit-m5-r2` B1）：付費客戶 `drop` 核對 `caller.UserID` 是否屬原節點 `OwnerUserID`（必納 `gate/target_resolver.go` `ResolveExcludedAuthors`）；符合時直接將 `drop_paying_customer` Gate 綁定至原節點（原節點保持 `Active` 未改、不建假提案、SoD 與 drift 偵測皆完整生效），不符時以 `DROP_PAYING_CUSTOMER_PROPOSER_MUST_BE_NODE_OWNER` Fail-Closed 拒絕且零寫入。
  2. **交易提交前重驗原目標版本與付費客戶數**（解 `review-p5-r2` B1）：`applyPlanTx` 於 `planRepo.UpdateWithVersion` 取得 Plan 更新鎖後、提交前執行 `verifyTargetsBeforeCommitTx`，逐一重讀所有涉及 `TargetNodeID` 之最新節點並複驗 `AggregateVersion` 與 `ActivePayingCustomers`，漂移即回傳 Conflict 409 並全筆回滾。
  3. **恢復既有回滾斷言與新增 3 條回歸測試**（解 `review-p5-r2` B2）：恢復 `TestApplyPlan_TargetVersionDriftConflictRollsBack` 之 `pAfter.Status != domain.StatusReady` 斷言，並補測 (a) 綁定原節點後異動 42→43 客戶觸發 drift 失效、(b) 非原節點 owner `seller` 發起付費下架 Fail-Closed 零寫入、(c) 預檢後提交前併發異動回傳 409 並整筆回滾。
- **R3 自動化驗收結果**：全套驗收指令（`go vet`、`go test -race -count=1 ./internal/application/plan/... ./internal/adapters/authz/... ./internal/domain/...`、`go list` 禁用 import、`wc -l ≤ 700`、`git diff --quiet`）全部 **exit 0**。

---

### R4 修正紀錄（付費下架同時建立 `Proposed` 提案節點與原節點 Gate 綁定）

- **受審 SHA**：`adde50b21f3529907fe766c57a7e779053d34c15`
- **更新檔案與行數**（全數 `≤ 700` 行）：
  - `backend/internal/application/plan/apply.go`（694 行）
  - `backend/internal/application/plan/apply_test.go`（692 行）
  - 其餘 4 檔維持不變：`gate_mapping.go`（214）、`gate_mapping_test.go`（230）、`stage2_action_rules.go`（45）、`stage2_action_rules_test.go`（155）
- **修正摘要**：
  1. **付費下架同時建 `Proposed` 提案節點 `P`＋綁定原付費節點 `A` 的 Gate**（解 `audit-m5-r3` B1）：`mutateDraftNodeTx` 通過 `caller.UserID == existing.OwnerUserID` 檢核後，呼叫 `createProposalForExistingTx` 以 `caller.UserID` 建立 `Proposed` 下架提案節點 `P` 及 `depends_on` 邊指向原付費節點 `A`（`A` 維持 `Active` 未改）；同時 `applySingleDraftTx` 將 `drop_paying_customer` pending Gate 直接綁定至 `A`（`TargetAggregateID = A.ID`、`TargetAggregateVersion = A.Version`），保留 `gate/target_resolver.go` 對 `A` 的版本／付費客戶數 drift 檢查與 SoD 禁自簽。
  2. **`AppliedDraftResult` 記錄雙資訊**：新增 `TargetNodeID` 欄位，於回傳的 `AppliedNodes` 同步記錄提案節點 `P`（`Node.LifecycleState = Proposed`）與 Gate 綁定目標 `A`（`TargetNodeID = A.ID`）。
  3. **測試更新**：更新 `TestApplyPlan_HighRiskGateMappingAndSoD` 付費下架與 drift 測試，同時斷言 (a) `A` 維持 `Active` 與 42 客戶數未變、(b) 新建 `Proposed` 提案節點 `P` 含 `depends_on` 邊指向 `A` 且 `AppliedNode.TargetNodeID == A.ID`、(c) `drop_paying_customer` Gate 綁定 `A`、禁作者自簽、雙簽生效及 `A` 異動 42→43 時 drift 拒絕。
- **R4 自動化驗收結果**：`go vet`、`go test -race -count=1 ./internal/application/plan/... ./internal/adapters/authz/... ./internal/domain/...`、`go list` 禁用 import、`wc -l ≤ 700`、`git diff --quiet -- policy/gate-signoff-matrix.yaml backend/internal/application/plan/service.go` 全部 **exit 0**。
