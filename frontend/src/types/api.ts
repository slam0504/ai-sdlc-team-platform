export interface ProblemDetails {
  type?: string;
  title?: string;
  status: number;
  detail?: string;
  instance?: string;
  code?: string;
  aggregate_id?: string;
  expected_version?: number;
  current_version?: number;
  current_etag?: string;
}

export interface UserInfo {
  user_id: string;
  email: string;
  display_name: string;
  roles: string[];
  bu_ids: string[];
  groups: string[];
  is_agent?: boolean;
  owner_user_id?: string;
  token_id?: string;
}

export interface LoginResponse {
  access_token: string;
  token_type: string;
  expires_at: string;
  user: UserInfo;
}

export interface BusinessUnit {
  bu_id: string;
  name: string;
  description: string;
  visibility_group: string;
  created_at: string;
}

export interface DecisionNode {
  node_id: string;
  bu_id: string;
  node_type: string;
  lifecycle_state: string;
  risk_tier: string;
  aggregate_version: number;
  title: string;
  summary: string;
  owner_user_id: string;
  owner_role: string;
  active_paying_customers: number;
  visibility_group?: string;
  rules?: string[];
  corner_cases?: string[];
  stale_reason?: string;
  created_at: string;
  updated_at: string;
}

export interface ImpactEdge {
  edge_id: string;
  bu_id: string;
  source_node_id: string;
  target_node_id: string;
  edge_type: string;
  aggregate_version: number;
  is_active: boolean;
  updated_at: string;
}

export interface GateApprovalRecord {
  approver_user_id: string;
  approver_role: string;
  decision: 'approve' | 'reject';
  mfa_verified: boolean;
  note?: string;
  decided_at: string;
}

export interface GateDecision {
  gate_decision_id: string;
  bu_id: string;
  gate_id: string;
  state: string;
  target_aggregate_type: string;
  target_aggregate_id: string;
  target_aggregate_version: number;
  author_user_id: string;
  forbid_author_approval: boolean;
  min_approvers: number;
  required_roles: string[];
  mandatory_roles?: string[];
  approvals: GateApprovalRecord[];
  bindings?: Record<string, string | number>;
  expires_at: string;
  aggregate_version: number;
  created_at: string;
  updated_at: string;
}

export interface CollabProviderStatus {
  active_provider: string;
  default_model: string;
  registered_providers: string[];
  capabilities: {
    streaming: boolean;
    tool_calling: boolean;
    max_context: number;
  };
}

export interface CollabCitation {
  node_id: string;
  bu_id: string;
  node_type: string;
  title: string;
}

export interface CollabAskResponse {
  answer: string;
  provider: string;
  model: string;
  usage: {
    prompt_tokens: number;
    completion_tokens: number;
    latency_ms: number;
  };
  acl_scope_applied: {
    user_id: string;
    permitted_bu_ids: string[];
    permitted_groups: string[];
    requested_bu_ids: string[];
  };
  citations: CollabCitation[];
  answered_at: string;
}

export type AgentType = 'claude_code' | 'codex' | 'gemini_cli' | 'cursor' | 'custom_mcp';
export type OutputFormat = 'markdown' | 'json';

export interface AgentProfile {
  user_id: string;
  agent_type: AgentType;
  workspace_path_template: string;
  output_format: OutputFormat;
  enabled_tools: string[];
  custom_config: Record<string, string>;
  updated_at: string;
}

export interface AgentTokenMeta {
  token_id: string;
  owner_user_id: string;
  name: string;
  scopes?: string[];
  revoked_at?: string;
  expires_at: string;
  created_at: string;
}

export interface IssuedAgentToken extends AgentTokenMeta {
  token: string;
}

export interface HandoffPackage {
  agent_type: AgentType;
  config_file_name: string;
  config_snippet: string;
  command_template: string;
  bu_id: string;
  node_id: string;
  node_type: string;
  title: string;
  summary: string;
  lifecycle_state: string;
  aggregate_version: number;
  why_summaries: string[];
  rules: string[];
  corner_cases: string[];
  related_edges: Array<{
    direction: string;
    edge_type: string;
    peer_node_id: string;
    peer_title: string;
    peer_state: string;
  }>;
  gates: Array<{
    gate_decision_id: string;
    gate_id: string;
    state: string;
  }>;
  mcp_endpoint: string;
  output_format: OutputFormat;
  work_brief: string;
  generated_at: string;
}

export interface VerifyChainResult {
  valid: boolean;
  total_events: number;
  last_event_seq: number;
  last_hash: string;
  broken_at_seq?: number;
  failure_note?: string;
}

export interface AuditEventItem {
  event_seq: number;
  event_id: string;
  bu_id: string;
  aggregate_type: string;
  aggregate_id: string;
  aggregate_version: number;
  event_type: string;
  occurred_at: string;
  actor: {
    user_id: string;
    role: string;
    via: string;
    owner_user_id?: string;
  };
  prev_hash: string;
  hash: string;
}

export interface AuditEventsResponse {
  last_event_seq: number;
  last_hash: string;
  items: AuditEventItem[];
}

export type DelegationStatus =
  | 'none'
  | 'delegated'
  | 'building'
  | 'delivered'
  | 'stale'
  | 'revoked';

export type EligibilityReason =
  | 'plan_not_applied'
  | 'gate_pending'
  | 'gate_not_passed'
  | 'no_agent_profile'
  | 'no_active_pat'
  | 'role_forbidden';

export interface PlanDelegationRecord {
  delegation_id: string;
  plan_id: string;
  bu_id: string;
  owner_user_id: string;
  status: Exclude<DelegationStatus, 'none'>;
  snapshot_version: number;
  applied_node_ids: string[];
  started_node_ids: string[];
  completed_node_ids: string[];
  version: number;
  sync_error: string;
  sync_degraded: boolean;
  delegated_at: string;
  updated_at: string;
}

export interface PlanHandoffPackage {
  agent_type: AgentType;
  config_file_name: string;
  config_snippet: string;
  command_template: string;
  bu_id: string;
  plan_id: string;
  delegation_id: string;
  snapshot_version: number;
  title: string;
  goal: string;
  applied_node_ids: string[];
  mcp_endpoint: string;
  output_format: OutputFormat;
  work_brief: string;
  generated_at: string;
}

export interface DelegationEligibilityResponse {
  eligible: boolean;
  reasons: Array<EligibilityReason | string>;
  has_agent_profile: boolean;
  has_active_pat: boolean;
  existing_delegation: PlanDelegationRecord | null;
}

export interface DelegationWithHandoffResponse {
  delegation: PlanDelegationRecord;
  handoff: PlanHandoffPackage;
  refreshed: boolean;
}

export interface ListPlanDelegationsResponse {
  items: PlanDelegationRecord[];
  sync_degraded: boolean;
}
