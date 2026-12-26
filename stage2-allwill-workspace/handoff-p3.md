# 交接紀錄：stage2-allwill-workspace-p3

- **一句話結論**：自測通過，已完成 M3（Plan/Clarify Ports、雙模式 AI Adapters、PostgreSQL Repository 與 Application Service）第 6 輪審查阻塞修正並推送至 `feat/stage2-allwill-workspace-p3`（最新 SHA：`a6818578def38415c341944787d1d93d4d93731b`）。
- **關鍵事實（最多 5 行）**：
  1. 新增 `backend/internal/ports/planai`（`consultant.go`：`Consultant`、`Registry`、`GenerateRequest`/`GenerateResult`）與 `backend/internal/ports/planstore`（`store.go`：`Repository`、`DecisionSnapshotReader`、`VersionConflictError` 橋接至 `auditstore.ConcurrencyConflictError`）。
  2. 新增 `backend/internal/adapters/planai`（`mock.go`、`openai_compatible.go`、`registry.go`、`planai_test.go`）：`mock` 產出決定性三層問題（含多選、`AllowOther`、`TargetRole`）與低／高風險 `NodeDraft`（含 `ImpactEdges`）；`openai_compatible` 對逾時、非 2xx、轉址、壞 JSON 與語意不合法一律 Fail-Closed。
  3. 新增 `backend/internal/adapters/postgres/plan_repo.go` 與 `plan_repo_test.go`：單一交易內同步維護 `plans.visibility_group`/`source_groups` 與 `plan_groups`（`visibility`/`source`）、`plan_questions`/`plan_answers`/`plan_node_drafts`，支援 `WHERE plan_id=$1 AND bu_id=$2 AND version=$3` 樂觀鎖與本機 Postgres 實測。
  4. 新增 `backend/internal/application/plan/service.go` 與 `service_test.go`：實作 `CreatePlan`、`GetPlan`、`ListPlans`、`ListPendingQuestions`、`AnswerQuestion` 與 `PreviewImpact`（含 `New`/`Stale`/`Unchanged` 與跨 BU/跨 Group Fail-Closed 驗證），無任何 `internal/adapters`、`go-ddd-adapters`、`jackc/pgx` import。
  5. M3 全部自動化驗收指令（`go vet`、`go test -race -count=1`、`go list` import 檢查、`wc -l <= 700`）皆 exit 0，工作目錄乾淨且禁止修改檔案未更動。

- **目前狀態**：待審查（分支：`feat/stage2-allwill-workspace-p3`，最新 SHA：`a6818578def38415c341944787d1d93d4d93731b`）
- **基準起點**：`b423e7fbe7d22ee689b58a7d52ddd37081ab6a6f`
- **相關連結**：規劃書 `docs/plan/stage2-allwill-workspace-plan.md`（`stage2-allwill-workspace-plan-v1`）｜票單 `stage2-allwill-workspace-plan-v1` ｜審查／免審紀錄 待整合者派審

## 1. 已做的決定
- **樂觀鎖衝突錯誤橋接 `auditstore.ConcurrencyConflictError`**：`planstore.VersionConflictError.Unwrap()` 回傳 `*auditstore.ConcurrencyConflictError`，同時滿足 Repo/Application 明確型別檢查與 `httpapi/problem.go` 的 HTTP 409 RFC 9457 自動映射。
- **`PlanRepository` 同時實作 `DecisionSnapshotReader`**：於 `postgres/plan_repo.go` 直接以唯讀查詢實作 `GetBusinessUnitVisibilityGroup`、`ListDecisionNodes`（含繼承 BU `visibility_group`）與 `ListImpactEdges`，使 `application/plan` 層零依賴 `adapters` 或 `pgx`。
- **同層防禦與跨 BU/跨群組 Fail-Closed**：`Service` 於每次讀取、作答、預覽皆先驗 BU 成員與 `CheckGroupAccess(caller.Groups)`；`PreviewImpact` 除檢查 `plan.ValidateNodeDraft` 外，驗證 `TargetNodeID` 必屬同 BU 且通過 Group ACL、`ImpactEdges` 端點必為同 BU 授權節點或同 Plan 兄弟草稿，並沿 `decision.EdgeType.Semantic()` 傳播上游變更至下游 `Stale` 節點。
- **過期層可選題防誤推進**：`AnswerQuestion` 僅在「本次作答題目所屬層級 == Plan 當前層級」且該層必填題皆已作答時才推進下一層與呼叫 AI 生成下一層問題，避免補答早期層選填題時誤觸發後續層推進。

## 2. 已驗證／未驗證
- **已驗證（SHA `a6818578def38415c341944787d1d93d4d93731b` 對應最終檔案狀態執行）**：
  - `(cd backend && TEST_DATABASE_URL="postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable" go vet ./internal/ports/... ./internal/adapters/planai/... ./internal/adapters/postgres/... ./internal/application/plan/... && TEST_DATABASE_URL="postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable" go test -race -count=1 ./internal/adapters/planai/... ./internal/adapters/postgres/... ./internal/application/plan/...)` → exit 0（`adapters/planai` 1.306s、`adapters/postgres` 3.892s、`application/plan` 1.141s）
  - `go list` import 檢查（`./internal/application/plan/...` 無 `internal/adapters`、`go-ddd-adapters`、`jackc/pgx`）→ exit 0
  - `wc -l <= 700` 檢查（`service.go` 697 行、`service_test.go` 695 行，全部 ≤ 700）→ exit 0
  - `gofmt -l` 檢查 → exit 0、無輸出
- **未驗證**：
  - 實際外部 LLM 供應商端點連線（`openai_compatible` 僅經本地 `httptest.NewServer` stub 驗證契約與 Fail-Closed 行為）。
  - M4（OpsFeedback）、M5（`apply.go`/`gate_mapping.go`）、M6（HTTP handlers/E2E）與 M7（Frontend）整合路徑待後續里程碑驗證。

## 3. 下一步
1. 整合者派獨立唯讀審查者複審 `feat/stage2-allwill-workspace-p3`（`a6818578def38415c341944787d1d93d4d93731b`）。
2. 審查通過並合併至 `feat/stage2-allwill-workspace` 後，可平行展開 M4 與 M5。

## 4. 環境設定（嚴禁寫入密碼或 Token）
- 本機測試 PostgreSQL：`TEST_DATABASE_URL=postgres://sdlc:sdlc@127.0.0.1:54329/sdlc_test?sslmode=disable`。

## 5. R2 修正紀錄（SHA `d7cacad3f337e34aa8aa4d469f59f0527c4ccc2f`）
1. **阻塞 1（`PreviewImpact` 未授權節點與傳播邊過濾）**：於 `backend/internal/application/plan/service.go` 建立 `buildReadableNodeSet`，在 `propagateUpstreamChanges` 圖形遍歷前即過濾掉任一端點不在可讀節點集合的既有邊；於 `service_test.go` 補上跨群組下游節點反例（`node-exec-secret-spec --implements--> node-alpha-promise`），驗證 `preview.Nodes` 與 `preview.Edges` 均不含受限節點 ID。
2. **阻塞 2（`openai_compatible` 完整序列化訪談上下文）**：於 `backend/internal/adapters/planai/openai_compatible.go` 的 `buildConsultantUserPrompt` 完整序列化 `ExistingQuestions`、`ExistingAnswers`（含 `selected_options` 與 `other_text`）、`ExistingDrafts`、`ApprovedContext`（僅已授權內容）與 `SourceFeedbackID`；於 `planai_test.go` 驗證 `httptest.NewServer` 實收 request body 含上述欄位內容。
3. **阻塞 3（防 AI 回傳 0 題或錯層題目卡死訪談）**：於 `openai_compatible.go` 與 `service.go`（`CreatePlan` 及 `advanceAndGenerate` 處於 `clarifying` 層級推進時）強制要求回傳至少 1 題屬於目標層級（`business`／`product`／`technical`）的有效問題，否則 Fail-Closed 拒絕且不寫入／不推進 Plan；於 `planai_test.go` 與 `service_test.go` 補上「0 問題＋1 草稿」與錯層題目回歸測試。
4. **阻塞 4（PostgreSQL 一致快照讀取防 TOCTOU）**：於 `backend/internal/adapters/postgres/plan_repo.go` 新增 `withReadTx`，讓 `GetByID`、`ListByBU`、`ListPendingQuestions` 在 `pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}` 唯讀一致快照交易中讀取 `plans` 與子表（並於 `service.go` `AnswerQuestion` 先以唯讀快照讀取再樂觀鎖更新）；於 `plan_repo_test.go` 新增 `TestPlanRepository_ReadSnapshotConsistency_ConcurrentUpdate` 驗證併發更新下不出現撕裂快照。
5. **建議採納**：於 `service_test.go` 補驗撤權後呼叫 `AnswerQuestion`（含 clarifying 階段與 ready 階段）均回傳 `Forbidden` 且 Plan 狀態與版本未變；交接紀錄全面改用 `TEST_DATABASE_URL`。

## 6. R3 修正紀錄（SHA `c5c50f4627a366edfc14513368a24256eb20c927`）
1. **阻塞 A（`CreatePlan` 自訂題目統一檢核 `business` 層）**：於 `backend/internal/application/plan/service.go` 將 `ensureLayerQuestions(questions, domain.LayerBusiness)` 移至 `cmd.Questions` 與 AI 生成分支之後統一執行；於 `service_test.go` 新增自訂僅含 `product`/`technical` 題目遭拒絕且不落庫之回歸測試。
2. **阻塞 B（區分繼續訪談與 `FinalizeOnly` 契約）**：於 `backend/internal/ports/planai/consultant.go` 新增 `GenerateRequest.FinalizeOnly`；`service.go` 於 `technical -> ready` 傳入 `FinalizeOnly: true`；`openai_compatible.go` 序列化 `finalize_only` 並於 `FinalizeOnly==true` 允許 `questions: []` 且嚴格要求 `len(drafts)+len(req.ExistingDrafts) >= 1`；`mock.go` 同步遵循 `FinalizeOnly`；於 `planai_test.go` 與 `service_test.go` 補上本地 HTTP stub 驗證 `FinalizeOnly: true` 接受純草稿與拒絕空草稿之測試。
3. **阻塞 C（禁止儲存空草稿的 Ready Plan）**：於 `service.go` 儲存前驗證 `p.Status == domain.StatusReady && len(p.NodeDrafts) == 0` 一律回傳 `CodeUnavailable` 且不更新資料庫；於 `service_test.go` 新增 AI 全程只回傳問題、無草稿時不保存 `StatusReady` 之回歸測試。
4. **阻塞 D（修正 `invalid node_type semantic` 假綠測試）**：於 `backend/internal/adapters/planai/planai_test.go` 補上有效的 `business` 層題目並斷言錯誤訊息包含 `invalid node_type`，同時強化缺題與錯層案例之錯誤字串斷言。
5. **建議採納**：於 `backend/internal/adapters/postgres/plan_repo_test.go` 的併發一致快照測試以暖機讀取＋同步起跑通道（`ready`/`startCh`）與最少讀取次數（`readCount >= 20`）驗證一致快照。

## 7. R4 修正紀錄（SHA `7523075f8d34e1c34eeff5fe4b77b2402c43cd06`）
1. **阻塞（統一 `PreviewImpact` 影響邊的 `draftID → resolvedNodeID` 端點解析）**：於 `backend/internal/application/plan/service.go` 的 `collectPreviewEdges` 建立 `draftIDToNodeID`，將每筆草稿 `d.ID` 對映至 `draftNodeIdentifier(planID, i, d)`（若有 `TargetNodeID` 則為既有節點 ID，否則為草稿 ID），輸出草稿影響邊時先解析 `e.TargetNodeID`，避免回傳指向 `DraftID` 的懸空邊。
2. **回歸測試**：於 `backend/internal/application/plan/service_test.go` 補上混合草稿引用測試（草稿 A `ID=d-unchanged`, `TargetNodeID=node-alpha-spec` + 新草稿 B `ID=d-new`, 影響邊 `TargetNodeID=d-unchanged`），斷言預覽邊為 `d-new → node-alpha-spec` 且不含 `d-unchanged` 懸空端點（`service.go` 679 行、`service_test.go` 668 行）。
3. **交接措辭修正**：依 R3 建議縮小上述併發快照測試保證範圍的敘述。

## 8. R5 修正紀錄（SHA `6d8f8832418ff4392a2233ad69c007b68f17d785`）
1. **阻塞 1（補齊 `PreviewImpact` 邊直接引用的既有可讀節點）**：於 `backend/internal/application/plan/service.go` 的 `buildImpactPreview` 中，在 `collectPreviewEdges` 產出所有 `previewEdges` 後遍歷每條邊的 `SourceNodeID` 與 `TargetNodeID`，若端點不在既有 `nodeClassByID`（已加入 `previewNodes` 集合）且通過 `readableNodes`（Group ACL）與 `nodesByID`（BU 歸屬），即以 `domain.ImpactUnchanged` 補入 `previewNodes` 並登記至 `nodeClassByID`，消除懸空邊端點。
2. **回歸測試與端點完整性斷言**：於 `backend/internal/application/plan/service_test.go` 新增 `assertPreviewEdgeEndpointsPresent(t, preview)` 並套用於主流程測試（`TestService_ThreeTierInterview_MultiSelectOtherHandoff_And_GroupACL`）與 `TestService_PreviewImpact_NewStaleUnchanged_And_CrossBUFailClosed` 各預覽斷言，另補上新草稿直接引用 `node-alpha-promise` 驗證回傳 `New=1, Unchanged=1`（`service.go` 691 行、`service_test.go` 694 行，均 `<= 700`）。

## 9. R6 修正紀錄（SHA `a6818578def38415c341944787d1d93d4d93731b`）
1. **阻塞（區分直接引用既有節點的 `LifecycleState` 為 `ImpactStale` 或 `ImpactUnchanged`）**：於 `backend/internal/application/plan/service.go` 的 `buildImpactPreview` 補入 `previewEdges` 直接引用之既有端點時，若 `snap.LifecycleState` 為 `decision.StateStale` 或 `decision.StateLikelyOverturned`（對齊 `domain/plan/types.go:293`），改分類為 `domain.ImpactStale`（`reason: "existing node is stale or likely overturned"`），其餘才分類為 `domain.ImpactUnchanged`。
2. **回歸測試**：於 `backend/internal/application/plan/service_test.go` 的 `TestService_PreviewImpact_NewStaleUnchanged_And_CrossBUFailClosed` 新增僅由新草稿邊直接指向既有 `stale`（`node-alpha-stale`）與 `likely_overturned`（`node-alpha-overturned`）節點的測試，斷言兩節點皆分類為 `ImpactStale` 且 `Summary.Stale == 2`、`Summary.Unchanged == 0`（`service.go` 697 行、`service_test.go` 695 行，均 `<= 698`）。
