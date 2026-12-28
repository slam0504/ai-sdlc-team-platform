Feature: Plan Agent Handoff (Plan 層級個人 Coding Agent 委派與拉取式執行閉環)
  作為具備寫入權限的業務單位成員（seller / builder / operations / bu_owner），
  我希望在 Plan 套用且所有關聯審查關卡通過後，於 PlanWorkbench 建立個人 Coding Agent 委派、
  產出無明文 PAT 的交接設定與啟動指令，並讓本機 Coding Agent 透過 /mcp 主動讀取規格與回報進度，
  使 Sidebar 與 Projects 卡片即時反映 delegated -> building -> delivered / stale 實作狀態。

  # ---------------------------------------------------------------------------
  # UC-1: 查詢委派資格（Eligibility）
  # ---------------------------------------------------------------------------

  @bdd-scenario:PAH_UC1_1
  Scenario: Plan 已套用且所有關聯 Gate 皆為通過態，具寫入角色且備妥 Agent Profile 與 PAT 時判定可委派
    Given 存在一筆狀態為 "applied" 的 Plan，其關聯的所有 Gate 狀態皆為 "active"
    And 呼叫者角色為 "builder" 且已設定個人 Agent Profile 與啟用中的 PAT
    When 查詢該 Plan 的委派資格（EvaluateEligibility）
    Then 回傳 eligible 為 true 且 reasons 為空集合

  @bdd-scenario:PAH_UC1_2
  Scenario: Plan 尚未套用（clarifying / ready / archived）時判定不可委派
    Given 存在一筆狀態為 "clarifying"、"ready" 或 "archived" 的 Plan
    When 查詢該 Plan 的委派資格（EvaluateEligibility）
    Then 回傳 eligible 為 false 且 reasons 包含 "plan_not_applied"

  @bdd-scenario:PAH_UC1_3
  Scenario: Plan 關聯 Gate 含 pending、rejected、expired、stale 或非 active 狀態時嚴格鎖定不可委派
    Given 存在一筆狀態為 "applied" 的 Plan
    And 該 Plan 關聯的完整 Gate 集合中包含 "pending"、"rejected"、"expired"、"stale"、"superseded" 或其他非 "active" 狀態
    When 查詢該 Plan 的委派資格（EvaluateEligibility）
    Then 含 "pending" 時回傳 eligible 為 false 且 reasons 包含 "gate_pending"
    And 含 "rejected"、"expired"、"stale"、"superseded" 或未知非 "active" 狀態時回傳 eligible 為 false 且 reasons 包含 "gate_not_passed"
    And 後續呼叫建立委派 API 時拒絕請求並回傳 HTTP 422

  @bdd-scenario:PAH_UC1_4
  Scenario: platform_admin 與 auditor 角色禁止查詢或建立委派
    Given 呼叫者角色為 "platform_admin" 或 "auditor"（或無業務寫入權限角色）
    When 查詢該 Plan 的委派資格或呼叫委派建立 API
    Then EvaluateEligibility 回傳 eligible 為 false 且 reasons 包含 "role_forbidden"
    And HTTP API 拒絕該請求並回傳 HTTP 403

  @bdd-scenario:PAH_UC1_5
  Scenario: 首次使用者未設定 Agent Profile 或無啟用中 PAT 時回報對應原因
    Given 存在一筆狀態為 "applied" 且關聯 Gate 皆通過的 Plan
    And 呼叫者為 "builder"，但尚未設定 Agent Profile 或無啟用中的 PAT
    When 查詢該 Plan 的委派資格（EvaluateEligibility）
    Then 回傳 eligible 為 false 且依缺漏項目包含 "no_agent_profile" 或 "no_active_pat"

  # ---------------------------------------------------------------------------
  # UC-2: 建立／刷新委派、交接包零明文 PAT 與狀態機不變條件
  # ---------------------------------------------------------------------------

  @bdd-scenario:PAH_UC2_1
  Scenario: 建立委派凍結 applied_node_ids 並產出 5 種模板零明文 PAT 交接包
    Given Plan 已通過資格檢查且套用產生一組或多組決策節點 ID
    When 使用者建立 PlanDelegation 並產生 5 種 Agent 模板之交接包（RenderPlanHandoff）
    Then 委派初始狀態為 "delegated"、SnapshotVersion 為 1、AppliedNodeIDs 經去重排序且非空
    And 寫入 PlanDelegated 不可變稽核事件
    And 5 種模板產出的設定片段與啟動指令僅含環境變數佔位符且絕不含 "pat_" 明文權杖

  @bdd-scenario:PAH_UC2_2
  Scenario: 同一 (plan_id, owner_user_id) 重複委派回傳 409，多擁有者可各自獨立委派
    Given 成員 A 已對 Plan P 建立一筆非終態委派
    When 成員 A 再次對 Plan P 建立新委派
    Then API 回傳 HTTP 409 衝突錯誤
    When 另一位具權限成員 B 對同一 Plan P 建立委派
    Then 成員 B 成功建立獨立的 PlanDelegation 紀錄

  @bdd-scenario:PAH_UC2_3
  Scenario: stale 委派刷新快照時遞增 SnapshotVersion 並清空舊節點進度，非 stale 狀態拒絕刷新
    Given 一筆已記錄部分 started_node_ids 與 completed_node_ids 後因 Plan Reopen 成為 "stale" 的委派
    When Plan 重新套用並通過 Gate 後執行 RefreshSnapshot 帶入新的 applied_node_ids
    Then SnapshotVersion 遞增 1、AppliedNodeIDs 替換為新節點集合
    And StartedNodeIDs 與 CompletedNodeIDs 完全清空
    And 委派狀態回到 "delegated" 並寫入 PlanDelegationRefreshed 稽核事件
    When 對處於 "delegated" 或 "building" 狀態的委派直接呼叫 RefreshSnapshot
    Then 拒絕刷新並回傳 RuleViolation，且 SnapshotVersion 與節點紀錄保持不變

  @bdd-scenario:PAH_UC2_4
  Scenario: 終態鎖定與非終態撤銷不變條件
    Given 一筆處於非終態（delegated / building / stale）的委派與一筆處於終態（delivered / revoked）的委派
    When 對非終態委派呼叫 Revoke
    Then 狀態轉為 "revoked" 並寫入 PlanDelegationRevoked 事件
    When 對終態（delivered 或 revoked）委派呼叫 MarkBuilding、RecordNodeCompleted、MarkStale、RefreshSnapshot 或 Revoke
    Then 一律拒絕轉移並回傳 RuleViolation，且不改動委派狀態與完成紀錄

  # ---------------------------------------------------------------------------
  # UC-3: Agent 以 PAT 讀取 plan.read_spec 與 plan.read_changes 及權限隔離
  # ---------------------------------------------------------------------------

  @bdd-scenario:PAH_UC3_1
  Scenario: 有效委派擁有者透過 /mcp 讀取 plan.read_spec 與 plan.read_changes
    Given 擁有者已對 Plan 建立委派且持有有效 PAT（mcp:read scope）
    When Agent 透過 /mcp 呼叫 "plan.read_spec" 與 "plan.read_changes"
    Then "plan.read_spec" 回傳凍結快照版本、applied_node_ids 與節點規格詳情
    And 首次委派無前版時 "plan.read_changes" 回報 base_snapshot_version 為 0 且所有節點列於 added_nodes
    And Plan Reopen 尚未重新套用時回報 is_stale 為 true；重新套用並刷新快照後比對新舊快照差異

  @bdd-scenario:PAH_UC3_2
  Scenario: /mcp Plan 工具嚴格執行擁有者、BU、Group ACL 與角色隔離，且維持 auditor 既有唯讀相容
    Given 系統存在不同 BU、受限 visibility_group/source_groups 與不同擁有者的 Plan 與 PAT
    When platform_admin 呼叫 /mcp、auditor 呼叫寫入型 MCP 工具、或 Agent 讀取非本人委派／已 revoked 委派／跨 BU／缺群組權限之 Plan
    Then platform_admin 一律遭拒（403），auditor 呼叫寫入型工具遭拒（403）且保留讀取 "promise.read" 唯讀相容
    And 非法讀取或越權寫入統一回傳授權或不存在錯誤，絕不洩漏 Plan 是否存在

  # ---------------------------------------------------------------------------
  # UC-4: 開工推進 building 與異常讀時對帳恢復
  # ---------------------------------------------------------------------------

  @bdd-scenario:PAH_UC4_1
  Scenario: plan.start_build 與 goal.start 將 delegated 委派推進至 building 並支援多節點冪等
    Given 一筆狀態為 "delegated" 且包含多個 applied_node_ids 的委派
    When Agent 透過 plan.start_build（不帶或帶 node_id）或 goal.start 啟動實作，並重複或接續啟動第二個節點
    Then 狀態推進為 "building"（重複／多節點開工冪等成功）並記錄 started_node_ids 與 PlanDelegationBuildStarted 事件
    And 若委派處於 "stale"、"delivered" 或 "revoked"，或傳入不屬於 applied_node_ids 的 node_id，則拒絕推進

  @bdd-scenario:PAH_UC4_2
  Scenario: 狀態推進寫入失敗時保留原 MCP 寫入並於讀時對帳自動恢復
    Given Agent 呼叫 goal.start 或 taskrun.submit_evidence 成功，但同步更新委派狀態時發生 DB 或樂觀鎖重試失敗
    When 寫入流程處理該推進異常
    Then 不回滾原 MCP 寫入以維持向下相容，並於委派記錄 sync_error
    When 故障解除後讀取委派或 workspace/overview
    Then 觸發讀時對帳依 TaskRun 事件自動補推狀態與稽核雜湊鏈並清除 sync_error；若對帳仍失敗則回報 sync_degraded 為 true

  # ---------------------------------------------------------------------------
  # UC-5: 多節點完成交付與 Reopen 標記 stale
  # ---------------------------------------------------------------------------

  @bdd-scenario:PAH_UC5_1
  Scenario: 多節點 applied_node_ids 僅在全部節點皆提交證據後轉為 delivered
    Given 一筆狀態為 "delegated" 或 "building" 的委派，其 applied_node_ids 包含 ["node-a", "node-b"]
    When 僅為 "node-a" 呼叫 RecordNodeCompleted（經由 plan.submit_evidence 或 taskrun.submit_evidence）
    Then becameDelivered 為 false，CompletedNodeIDs 包含 ["node-a"]，狀態推進或維持為 "building"
    When 接續為 "node-b" 呼叫 RecordNodeCompleted（且忽略重複提交同一節點）
    Then becameDelivered 為 true，CompletedNodeIDs 涵蓋全部 applied_node_ids，狀態推進為 "delivered"
    And 寫入 PlanDelegationNodeCompleted 與 PlanDelegationDelivered 不可變稽核事件

  @bdd-scenario:PAH_UC5_2
  Scenario: applied Plan 被補答 Reopen 退回 clarifying 時標記所有非終態委派為 stale
    Given 一個已委派的 applied Plan，同時存在 "delegated"、"building" 與 "delivered" 委派
    When 使用者補答問題觸發 Plan Reopen（applied -> clarifying）
    Then 非終態委派（delegated / building）狀態轉為 "stale"（不自動撤銷）並寫入 PlanDelegationMarkedStale 事件
    And 終態委派（delivered / revoked）維持原狀不變，且直接對終態委派呼叫 MarkStale 會回傳 RuleViolation

  # ---------------------------------------------------------------------------
  # UC-6: UI 委派卡片、首次引導與 Sidebar / Projects 即時狀態
  # ---------------------------------------------------------------------------

  @bdd-scenario:PAH_UC6_1
  Scenario: PlanWorkbench 顯示委派卡片、首次引導跳轉及 Sidebar 與 Projects 自動刷新實作狀態
    Given 使用者在 Stage 2 PlanWorkbench 檢視已套用 Plan
    When 關聯 Gate 未通過時顯示鎖定原因提示；首次未設定 Agent Profile 或 PAT 時顯示引導並一鍵跳轉至個人 Agent 銜接頁
    And 完成委派後複製無明文 PAT 啟動指令，且外部 MCP 推進委派為 building / delivered / stale
    Then 左側 Plans 清單與 Projects 卡片持續保留已委派 Plan 並於頁面保持開啟時自動刷新為對應狀態標籤
