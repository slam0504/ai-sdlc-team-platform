import {
  ApiProblemError,
  apiClient,
  clearStoredSessionToken,
  getStoredSessionToken,
} from '../api/client';
import type {
  DecisionNode,
  DelegationEligibilityResponse,
  DelegationStatus,
  DelegationWithHandoffResponse,
  GateDecision,
  ListPlanDelegationsResponse,
  ProblemDetails,
} from '../types/api';

export interface WorkspaceBlockStats {
  node_count: number;
  active_count: number;
  proposed_count: number;
  stale_count: number;
  pending_gates: number;
}

export interface WorkspaceOpsStats {
  report_count: number;
  open_feedback_count: number;
  planned_feedback_count: number;
  latest_report_title: string;
}

export interface WorkspaceMapNode {
  node_id: string;
  node_type: string;
  title: string;
  summary: string;
  lifecycle_state: string;
  block: 'seller' | 'builder' | string;
  version: number;
  active_paying_customers: number;
  visibility_group: string;
}

export interface WorkspaceMapEdge {
  edge_id: string;
  source_node_id: string;
  target_node_id: string;
  edge_type: string;
}

export interface WorkspacePlanSummaryItem {
  plan_id: string;
  title: string;
  status: string;
  layer: string;
  visibility_group: string;
  version: number;
  etag: string;
  pending_questions: number;
  answered_questions: number;
  skipped_questions?: number;
  total_questions: number;
  draft_count: number;
  pending_gate_count: number;
  pending_gate_ids: string[];
  source_feedback_id?: string;
  delegation_status: DelegationStatus | string;
  delegation_sync_degraded: boolean;
  delegation_completed_nodes: number;
  delegation_total_nodes: number;
}

export interface PendingQuestionSummary {
  plan_id: string;
  plan_title: string;
  plan_layer: string;
  question_id: string;
  prompt: string;
  target_role?: string;
  required: boolean;
  allow_multi_select: boolean;
  allow_other: boolean;
}

export interface InlineGateItem extends GateDecision {
  plan_id?: string;
  etag: string;
  missing_roles: string[];
  can_current_user_approve: boolean;
  eligible_approver_role?: string;
  sod_blocked_reason?: string;
}

export interface WorkspaceOverviewResponse {
  bu_id: string;
  visibility_group: string;
  blocks: {
    seller: WorkspaceBlockStats;
    builder: WorkspaceBlockStats;
    operations: WorkspaceOpsStats;
  };
  map: {
    nodes: WorkspaceMapNode[];
    edges: WorkspaceMapEdge[];
  };
  plans_summary: {
    total: number;
    clarifying: number;
    ready: number;
    applied: number;
    pending_questions: number;
    pending_gates: number;
    items: WorkspacePlanSummaryItem[];
  };
  to_answer: {
    pending_questions: PendingQuestionSummary[];
    pending_gates: InlineGateItem[];
  };
}

export interface PlanOption {
  id: string;
  label: string;
  description?: string;
}

export interface PlanQuestion {
  id: string;
  layer: 'business' | 'product' | 'technical' | string;
  prompt: string;
  options: PlanOption[];
  allow_multi_select: boolean;
  allow_other: boolean;
  target_role?: string;
  required: boolean;
  status: 'pending' | 'answered' | 'skipped';
}

export interface PlanAnswer {
  question_id: string;
  selected_options: string[];
  other_text?: string;
  answered_by: string;
  answered_role: string;
  answered_at: string;
}

export interface PlanDraftEdge {
  target_node_id: string;
  edge_type: string;
}

export interface PlanNodeDraft {
  id: string;
  title: string;
  node_type: string;
  summary: string;
  why_context?: string;
  operation: string;
  target_node_id?: string;
  target_version?: number;
  active_paying_customers: number;
  impact_edges: PlanDraftEdge[];
}

export interface PlanDetail {
  plan_id: string;
  bu_id: string;
  title: string;
  goal: string;
  domain_pack?: 'software_saas' | 'construction_epc' | string;
  status: string;
  layer: string;
  visibility_group: string;
  source_groups: string[];
  source_feedback_id?: string;
  version: number;
  etag: string;
  created_by: string;
  updated_by: string;
  questions: PlanQuestion[];
  answers: PlanAnswer[];
  node_drafts: PlanNodeDraft[];
  created_at: string;
  updated_at: string;
}

export interface ImpactPreviewNode {
  draft_id?: string;
  node_id: string;
  title: string;
  node_type: string;
  summary: string;
  operation: string;
  classification: 'New' | 'Stale' | 'Unchanged' | string;
  reason?: string;
  active_paying_customers: number;
  current_version: number;
}

export interface ImpactPreviewEdge {
  source_node_id: string;
  target_node_id: string;
  edge_type: string;
  classification: string;
}

export interface ImpactPreviewResponse {
  plan_id: string;
  bu_id: string;
  nodes: ImpactPreviewNode[];
  edges: ImpactPreviewEdge[];
  summary: {
    new: number;
    stale: number;
    unchanged: number;
  };
}

export interface ApplyPlanResponse {
  plan: PlanDetail;
  applied_nodes: Array<{
    draft_id: string;
    risk_tier: string;
    low_risk_confirmed: boolean;
    target_node_id: string;
    gate?: GateDecision;
  }>;
  created_edges: Array<{
    edge_id: string;
    source_node_id: string;
    target_node_id: string;
    edge_type: string;
  }>;
  opened_gates: GateDecision[];
}

export interface OpsMetric {
  name: string;
  value: string;
  delta: string;
}

export interface OpsFeedbackItem {
  feedback_id: string;
  bu_id: string;
  week_start: string;
  source: string;
  category: string;
  severity: string;
  title: string;
  summary: string;
  metric_delta?: string;
  suggested_goal?: string;
  status: string;
  created_at: string;
}

export interface OpsWeeklyReport {
  report_id: string;
  bu_id: string;
  week_start: string;
  title: string;
  summary: string;
  metrics: OpsMetric[];
  items: OpsFeedbackItem[];
  created_at: string;
}

export interface OpsFeedbackResponse {
  bu_id: string;
  reports: OpsWeeklyReport[];
}

export interface NodeComment {
  comment_id: string;
  bu_id: string;
  node_id: string;
  author_user_id: string;
  author_role: string;
  body: string;
  created_at: string;
}

export interface ReviseDecisionNodePayload {
  title?: string;
  summary?: string;
  active_paying_customers?: number;
  rules?: string[];
  corner_cases?: string[];
}

export interface MeetingChatMessage {
  message_id: string;
  bu_id: string;
  visibility_group: string;
  author_user_id: string;
  author_display_name: string;
  author_role: string;
  question: string;
  answer: string;
  provider: string;
  created_at: string;
}

export interface PostMeetingChatResponse extends MeetingChatMessage {
  acl_scope_applied: {
    user_id: string;
    permitted_bu_ids: string[];
    permitted_groups: string[];
    requested_bu_ids: string[];
  };
  citations: Array<{
    node_id: string;
    bu_id: string;
    node_type: string;
    title: string;
  }>;
}

export interface NodePresenceItem {
  bu_id: string;
  node_id: string;
  user_id: string;
  display_name: string;
  role: string;
  mode: 'viewing' | 'editing' | string;
  updated_at: string;
}

export interface NodeRevision {
  version: number;
  event_type: string;
  actor_user_id: string;
  actor_role: string;
  occurred_at: string;
  title: string;
  summary: string;
  rules: string[];
  corner_cases: string[];
}

export interface NodeAttachment {
  attachment_id: string;
  bu_id: string;
  node_id: string;
  visibility_group: string;
  file_name: string;
  doc_revision: string;
  sha256_digest: string;
  mime_type: string;
  size_bytes: number;
  uploaded_by: string;
  uploader_role: string;
  created_at: string;
}

export interface RegisterNodeAttachmentPayload {
  file_name: string;
  doc_revision: string;
  sha256_digest: string;
  mime_type: string;
  size_bytes: number;
}

function formatIfMatchHeader(etagOrVersion: string | number): string {
  if (typeof etagOrVersion === 'number') {
    return `"${etagOrVersion}"`;
  }
  const trimmed = etagOrVersion.trim();
  if (trimmed.startsWith('"') && trimmed.endsWith('"')) {
    return trimmed;
  }
  return `"${trimmed}"`;
}

let stage2UnauthorizedHandler: (() => void) | null = null;

export function registerStage2UnauthorizedHandler(handler: (() => void) | null): void {
  stage2UnauthorizedHandler = handler;
}

interface Stage2RequestOptions extends RequestInit {
  ifMatch?: string;
  idempotent?: boolean;
}

function buUrl(buId: string, suffix: string): string {
  return `/api/v1/business-units/${encodeURIComponent(buId)}${suffix}`;
}

async function requestStage2<T>(path: string, options: Stage2RequestOptions = {}): Promise<T> {
  const { ifMatch, idempotent, ...init } = options;
  if (init.signal?.aborted) {
    throw new DOMException('Aborted', 'AbortError');
  }
  const headers = new Headers(init.headers);
  if (init.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  if (ifMatch !== undefined) {
    headers.set('If-Match', ifMatch);
  }
  if (idempotent || ifMatch !== undefined) {
    if (!headers.has('Idempotency-Key')) {
      headers.set('Idempotency-Key', crypto.randomUUID());
    }
  }
  const token = getStoredSessionToken();
  if (!token && !headers.has('Authorization')) {
    throw new DOMException('Aborted', 'AbortError');
  }
  if (token && !headers.has('Authorization')) {
    headers.set('Authorization', `Bearer ${token}`);
  }

  const res = await fetch(path, { ...init, headers });
  if (init.signal?.aborted) {
    throw new DOMException('Aborted', 'AbortError');
  }
  const text = await res.text();
  if (init.signal?.aborted) {
    throw new DOMException('Aborted', 'AbortError');
  }

  if (res.status === 401) {
    clearStoredSessionToken();
    stage2UnauthorizedHandler?.();
  }

  let parsed: unknown = null;
  if (text) {
    try {
      parsed = JSON.parse(text);
    } catch {
      parsed = null;
    }
  }

  if (!res.ok) {
    if (parsed && typeof parsed === 'object') {
      const p = parsed as Partial<ProblemDetails>;
      throw new ApiProblemError({
        status: typeof p.status === 'number' ? p.status : res.status,
        title: p.title || res.statusText || 'Request Failed',
        detail: p.detail || text || `HTTP ${res.status}`,
        code: p.code,
        type: p.type,
        instance: p.instance,
        aggregate_id: p.aggregate_id,
        expected_version: p.expected_version,
        current_version: p.current_version,
        current_etag: p.current_etag,
      });
    }
    throw new ApiProblemError({
      status: res.status,
      title: res.statusText || 'Request Failed',
      detail: text || `HTTP ${res.status}`,
    });
  }

  return (parsed ?? {}) as T;
}

export const stage2Api = {
  getWorkspaceOverview(buId: string, signal?: AbortSignal): Promise<WorkspaceOverviewResponse> {
    return requestStage2<WorkspaceOverviewResponse>(buUrl(buId, '/workspace/overview'), { signal });
  },

  listPlans(buId: string, signal?: AbortSignal): Promise<{ items: PlanDetail[] }> {
    return requestStage2<{ items: PlanDetail[] }>(buUrl(buId, '/plans'), { signal });
  },

  getPlan(buId: string, planId: string, signal?: AbortSignal): Promise<PlanDetail> {
    return requestStage2<PlanDetail>(buUrl(buId, `/plans/${encodeURIComponent(planId)}`), {
      signal,
    });
  },

  createPlan(
    buId: string,
    payload: {
      title: string;
      goal: string;
      domain_pack?: string;
      visibility_group?: string;
      source_groups?: string[];
      source_feedback_id?: string;
    },
    signal?: AbortSignal,
  ): Promise<PlanDetail> {
    return requestStage2<PlanDetail>(buUrl(buId, '/plans'), {
      method: 'POST',
      ifMatch: '"0"',
      idempotent: true,
      body: JSON.stringify(payload),
      signal,
    });
  },

  answerQuestion(
    buId: string,
    planId: string,
    etag: string,
    payload: {
      question_id: string;
      selected_options: string[];
      other_text?: string;
      answered_role?: string;
    },
    signal?: AbortSignal,
  ): Promise<PlanDetail> {
    return requestStage2<PlanDetail>(buUrl(buId, `/plans/${encodeURIComponent(planId)}/answers`), {
      method: 'POST',
      ifMatch: etag,
      idempotent: true,
      body: JSON.stringify(payload),
      signal,
    });
  },

  skipQuestion(
    buId: string,
    planId: string,
    questionId: string,
    etag: string,
    signal?: AbortSignal,
  ): Promise<PlanDetail> {
    return requestStage2<PlanDetail>(
      buUrl(
        buId,
        `/plans/${encodeURIComponent(planId)}/questions/${encodeURIComponent(questionId)}/skip`,
      ),
      {
        method: 'POST',
        ifMatch: etag,
        idempotent: true,
        body: JSON.stringify({}),
        signal,
      },
    );
  },

  advancePlanLayer(
    buId: string,
    planId: string,
    etag: string,
    signal?: AbortSignal,
  ): Promise<PlanDetail> {
    return requestStage2<PlanDetail>(
      buUrl(buId, `/plans/${encodeURIComponent(planId)}/advance-layer`),
      {
        method: 'POST',
        ifMatch: etag,
        idempotent: true,
        body: JSON.stringify({}),
        signal,
      },
    );
  },

  getImpactPreview(
    buId: string,
    planId: string,
    signal?: AbortSignal,
  ): Promise<ImpactPreviewResponse> {
    return requestStage2<ImpactPreviewResponse>(
      buUrl(buId, `/plans/${encodeURIComponent(planId)}/impact-preview`),
      { signal },
    );
  },

  applyPlan(
    buId: string,
    planId: string,
    etag: string,
    payload: {
      default_bindings?: Record<string, string | number>;
      draft_bindings?: Record<string, Record<string, string | number>>;
      confirmation_note?: string;
    },
    signal?: AbortSignal,
  ): Promise<ApplyPlanResponse> {
    return requestStage2<ApplyPlanResponse>(
      buUrl(buId, `/plans/${encodeURIComponent(planId)}/apply`),
      {
        method: 'POST',
        ifMatch: etag,
        idempotent: true,
        body: JSON.stringify(payload),
        signal,
      },
    );
  },

  listOpsFeedback(buId: string, signal?: AbortSignal): Promise<OpsFeedbackResponse> {
    return requestStage2<OpsFeedbackResponse>(buUrl(buId, '/ops/feedback'), { signal });
  },

  startPlanFromFeedback(
    buId: string,
    feedbackId: string,
    visibilityGroup?: string,
    signal?: AbortSignal,
  ): Promise<PlanDetail> {
    return requestStage2<PlanDetail>(
      buUrl(buId, `/ops/feedback/${encodeURIComponent(feedbackId)}/start-plan`),
      {
        method: 'POST',
        ifMatch: '"0"',
        idempotent: true,
        body: JSON.stringify(visibilityGroup ? { visibility_group: visibilityGroup } : {}),
        signal,
      },
    );
  },

  listInlineGates(
    buId: string,
    planId?: string,
    state = 'pending',
    signal?: AbortSignal,
  ): Promise<{ items: InlineGateItem[] }> {
    const params = new URLSearchParams();
    if (state) params.set('state', state);
    if (planId) params.set('plan_id', planId);
    const qs = params.toString();
    const query = qs ? `?${qs}` : '';
    return requestStage2<{ items: InlineGateItem[] }>(buUrl(buId, `/gates/inline${query}`), {
      signal,
    });
  },

  decideInlineGate(
    buId: string,
    gate: InlineGateItem,
    decision: 'approve' | 'reject',
    note: string,
    signal?: AbortSignal,
  ): Promise<GateDecision> {
    return apiClient.decideGate(
      buId,
      gate.gate_decision_id,
      gate.aggregate_version,
      {
        decision,
        approver_role: gate.eligible_approver_role || gate.required_roles[0] || '',
        note: note || `${decision} via inline gate`,
      },
      signal,
    );
  },

  getDecisionNode(buId: string, nodeId: string, signal?: AbortSignal): Promise<DecisionNode> {
    return requestStage2<DecisionNode>(
      buUrl(buId, `/decision-nodes/${encodeURIComponent(nodeId)}`),
      { signal },
    );
  },

  reviseDecisionNode(
    buId: string,
    nodeId: string,
    etagOrVersion: string | number,
    payload: ReviseDecisionNodePayload,
    signal?: AbortSignal,
  ): Promise<DecisionNode> {
    return requestStage2<DecisionNode>(
      buUrl(buId, `/decision-nodes/${encodeURIComponent(nodeId)}`),
      {
        method: 'PATCH',
        ifMatch: formatIfMatchHeader(etagOrVersion),
        idempotent: true,
        body: JSON.stringify(payload),
        signal,
      },
    );
  },

  listNodeComments(
    buId: string,
    nodeId: string,
    signal?: AbortSignal,
  ): Promise<{ items: NodeComment[] }> {
    return requestStage2<{ items: NodeComment[] }>(
      buUrl(buId, `/decision-nodes/${encodeURIComponent(nodeId)}/comments`),
      { signal },
    );
  },

  createNodeComment(
    buId: string,
    nodeId: string,
    body: string,
    signal?: AbortSignal,
  ): Promise<NodeComment> {
    return requestStage2<NodeComment>(
      buUrl(buId, `/decision-nodes/${encodeURIComponent(nodeId)}/comments`),
      {
        method: 'POST',
        idempotent: true,
        body: JSON.stringify({ body }),
        signal,
      },
    );
  },

  listMeetingChat(buId: string, signal?: AbortSignal): Promise<{ items: MeetingChatMessage[] }> {
    return requestStage2<{ items: MeetingChatMessage[] }>(buUrl(buId, '/meeting-chat'), {
      signal,
    });
  },

  postMeetingChat(
    buId: string,
    question: string,
    signal?: AbortSignal,
  ): Promise<PostMeetingChatResponse> {
    return requestStage2<PostMeetingChatResponse>(buUrl(buId, '/meeting-chat'), {
      method: 'POST',
      body: JSON.stringify({ question }),
      signal,
    });
  },

  listNodePresence(
    buId: string,
    nodeId: string,
    signal?: AbortSignal,
  ): Promise<{ items: NodePresenceItem[] }> {
    return requestStage2<{ items: NodePresenceItem[] }>(
      buUrl(buId, `/decision-nodes/${encodeURIComponent(nodeId)}/presence`),
      { signal },
    );
  },

  upsertNodePresence(
    buId: string,
    nodeId: string,
    mode: 'viewing' | 'editing',
    signal?: AbortSignal,
  ): Promise<{ items: NodePresenceItem[] }> {
    return requestStage2<{ items: NodePresenceItem[] }>(
      buUrl(buId, `/decision-nodes/${encodeURIComponent(nodeId)}/presence`),
      {
        method: 'PUT',
        body: JSON.stringify({ mode }),
        signal,
      },
    );
  },

  deleteNodePresence(buId: string, nodeId: string, signal?: AbortSignal): Promise<void> {
    return requestStage2<void>(
      buUrl(buId, `/decision-nodes/${encodeURIComponent(nodeId)}/presence`),
      {
        method: 'DELETE',
        signal,
      },
    );
  },

  listNodeRevisions(
    buId: string,
    nodeId: string,
    signal?: AbortSignal,
  ): Promise<{ items: NodeRevision[] }> {
    return requestStage2<{ items: NodeRevision[] }>(
      buUrl(buId, `/decision-nodes/${encodeURIComponent(nodeId)}/revisions`),
      { signal },
    );
  },

  listNodeAttachments(
    buId: string,
    nodeId: string,
    signal?: AbortSignal,
  ): Promise<{ items: NodeAttachment[] }> {
    return requestStage2<{ items: NodeAttachment[] }>(
      buUrl(buId, `/decision-nodes/${encodeURIComponent(nodeId)}/attachments`),
      { signal },
    );
  },

  registerNodeAttachment(
    buId: string,
    nodeId: string,
    payload: RegisterNodeAttachmentPayload,
    signal?: AbortSignal,
  ): Promise<NodeAttachment> {
    return requestStage2<NodeAttachment>(
      buUrl(buId, `/decision-nodes/${encodeURIComponent(nodeId)}/attachments`),
      {
        method: 'POST',
        body: JSON.stringify(payload),
        signal,
      },
    );
  },

  getDelegationEligibility(
    buId: string,
    planId: string,
    signal?: AbortSignal,
  ): Promise<DelegationEligibilityResponse> {
    return requestStage2<DelegationEligibilityResponse>(
      buUrl(buId, `/plans/${encodeURIComponent(planId)}/delegation-eligibility`),
      { signal },
    );
  },

  createPlanDelegation(
    buId: string,
    planId: string,
    signal?: AbortSignal,
  ): Promise<DelegationWithHandoffResponse> {
    return requestStage2<DelegationWithHandoffResponse>(
      buUrl(buId, `/plans/${encodeURIComponent(planId)}/delegations`),
      {
        method: 'POST',
        signal,
      },
    );
  },

  listPlanDelegations(
    buId: string,
    planId: string,
    signal?: AbortSignal,
  ): Promise<ListPlanDelegationsResponse> {
    return requestStage2<ListPlanDelegationsResponse>(
      buUrl(buId, `/plans/${encodeURIComponent(planId)}/delegations`),
      { signal },
    );
  },
};
