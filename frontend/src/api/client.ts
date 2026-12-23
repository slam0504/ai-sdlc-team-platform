import type {
  AgentProfile,
  AgentTokenMeta,
  AgentType,
  AuditEventsResponse,
  BusinessUnit,
  CollabAskResponse,
  CollabProviderStatus,
  DecisionNode,
  GateDecision,
  HandoffPackage,
  ImpactEdge,
  IssuedAgentToken,
  LoginResponse,
  OutputFormat,
  ProblemDetails,
  UserInfo,
  VerifyChainResult,
} from '../types/api';

const SESSION_TOKEN_KEY = 'sdlc_web_session_jwt';

export class ApiProblemError extends Error {
  readonly problem: ProblemDetails;

  constructor(problem: ProblemDetails) {
    const label = problem.code ? `${problem.title || '錯誤'} (${problem.code})` : problem.title || `HTTP ${problem.status}`;
    super(problem.detail ? `${label}: ${problem.detail}` : label);
    this.name = 'ApiProblemError';
    this.problem = problem;
  }
}

export function getStoredSessionToken(): string | null {
  try {
    return window.sessionStorage.getItem(SESSION_TOKEN_KEY);
  } catch {
    return null;
  }
}

export function setStoredSessionToken(token: string): void {
  window.sessionStorage.setItem(SESSION_TOKEN_KEY, token);
}

export function clearStoredSessionToken(): void {
  try {
    window.sessionStorage.removeItem(SESSION_TOKEN_KEY);
  } catch {
    // ignore storage errors
  }
}

let unauthorizedHandler: (() => void) | null = null;

export function registerUnauthorizedHandler(handler: (() => void) | null): void {
  unauthorizedHandler = handler;
}

export function isAbortError(err: unknown): boolean {
  return (
    (err instanceof DOMException && err.name === 'AbortError') ||
    (err instanceof Error && err.name === 'AbortError')
  );
}

async function requestJSON<T>(path: string, init: RequestInit = {}): Promise<T> {
  if (init.signal?.aborted) {
    throw new DOMException('Aborted', 'AbortError');
  }
  const headers = new Headers(init.headers);
  if (init.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const token = getStoredSessionToken();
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
    unauthorizedHandler?.();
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

function writeHeaders(version: number): HeadersInit {
  return {
    'If-Match': `"${version}"`,
    'Idempotency-Key': crypto.randomUUID(),
  };
}

export const apiClient = {
  devLogin(email: string, signal?: AbortSignal): Promise<LoginResponse> {
    return requestJSON<LoginResponse>('/api/v1/auth/dev-login', {
      method: 'POST',
      body: JSON.stringify({ email }),
      signal,
    });
  },

  startGoogleLogin(signal?: AbortSignal): Promise<{ auth_url: string; state: string }> {
    return requestJSON<{ auth_url: string; state: string }>('/api/v1/auth/google/login?format=json', {
      method: 'GET',
      credentials: 'include',
      signal,
    });
  },

  completeGoogleCallback(search: string, signal?: AbortSignal): Promise<LoginResponse> {
    return requestJSON<LoginResponse>(`/api/v1/auth/google/callback${search}`, {
      method: 'GET',
      credentials: 'include',
      signal,
    });
  },

  getMe(signal?: AbortSignal): Promise<UserInfo> {
    return requestJSON<UserInfo>('/api/v1/me', { signal });
  },

  listBusinessUnits(signal?: AbortSignal): Promise<{ items: BusinessUnit[] }> {
    return requestJSON<{ items: BusinessUnit[] }>('/api/v1/business-units', { signal });
  },

  listDecisionNodes(buId: string, signal?: AbortSignal): Promise<{ items: DecisionNode[] }> {
    return requestJSON<{ items: DecisionNode[] }>(
      `/api/v1/business-units/${encodeURIComponent(buId)}/decision-nodes`,
      { signal },
    );
  },

  createDecisionNode(
    buId: string,
    payload: {
      node_type: string;
      title: string;
      summary: string;
      visibility_group?: string;
      rules?: string[];
      corner_cases?: string[];
    },
    signal?: AbortSignal,
  ): Promise<DecisionNode> {
    return requestJSON<DecisionNode>(`/api/v1/business-units/${encodeURIComponent(buId)}/decision-nodes`, {
      method: 'POST',
      headers: writeHeaders(0),
      body: JSON.stringify(payload),
      signal,
    });
  },

  confirmDecisionNode(
    buId: string,
    nodeId: string,
    version: number,
    confirmationNote: string,
    signal?: AbortSignal,
  ): Promise<DecisionNode> {
    return requestJSON<DecisionNode>(
      `/api/v1/business-units/${encodeURIComponent(buId)}/decision-nodes/${encodeURIComponent(nodeId)}/confirm`,
      {
        method: 'POST',
        headers: writeHeaders(version),
        body: JSON.stringify({
          risk_tier: 'low',
          target_lifecycle_state: 'Active',
          confirmation_note: confirmationNote,
        }),
        signal,
      },
    );
  },

  listImpactEdges(buId: string, signal?: AbortSignal): Promise<{ items: ImpactEdge[] }> {
    return requestJSON<{ items: ImpactEdge[] }>(
      `/api/v1/business-units/${encodeURIComponent(buId)}/impact-edges`,
      { signal },
    );
  },

  createImpactEdge(
    buId: string,
    payload: { source_node_id: string; target_node_id: string; edge_type: string },
    signal?: AbortSignal,
  ): Promise<ImpactEdge> {
    return requestJSON<ImpactEdge>(`/api/v1/business-units/${encodeURIComponent(buId)}/impact-edges`, {
      method: 'POST',
      headers: writeHeaders(0),
      body: JSON.stringify(payload),
      signal,
    });
  },

  listGates(buId: string, signal?: AbortSignal): Promise<{ items: GateDecision[] }> {
    return requestJSON<{ items: GateDecision[] }>(
      `/api/v1/business-units/${encodeURIComponent(buId)}/gates`,
      { signal },
    );
  },

  openGate(
    buId: string,
    payload: {
      gate_id: string;
      target_aggregate_type: string;
      target_aggregate_id: string;
      target_aggregate_version: number;
      bindings: Record<string, string | number>;
    },
    signal?: AbortSignal,
  ): Promise<GateDecision> {
    return requestJSON<GateDecision>(`/api/v1/business-units/${encodeURIComponent(buId)}/gates`, {
      method: 'POST',
      headers: writeHeaders(0),
      body: JSON.stringify(payload),
      signal,
    });
  },

  decideGate(
    buId: string,
    gateDecisionId: string,
    version: number,
    payload: {
      decision: 'approve' | 'reject';
      approver_role: string;
      note: string;
    },
    signal?: AbortSignal,
  ): Promise<GateDecision> {
    return requestJSON<GateDecision>(
      `/api/v1/business-units/${encodeURIComponent(buId)}/gates/${encodeURIComponent(gateDecisionId)}/decisions`,
      {
        method: 'POST',
        headers: writeHeaders(version),
        body: JSON.stringify(payload),
        signal,
      },
    );
  },

  getCollabProviders(signal?: AbortSignal): Promise<CollabProviderStatus> {
    return requestJSON<CollabProviderStatus>('/api/v1/collab/providers', { signal });
  },

  askCollab(
    payload: { question: string; bu_ids?: string[]; max_chunks?: number },
    signal?: AbortSignal,
  ): Promise<CollabAskResponse> {
    return requestJSON<CollabAskResponse>('/api/v1/collab/ask', {
      method: 'POST',
      body: JSON.stringify(payload),
      signal,
    });
  },

  getAgentProfile(signal?: AbortSignal): Promise<AgentProfile> {
    return requestJSON<AgentProfile>('/api/v1/me/agent-profile', { signal });
  },

  updateAgentProfile(
    payload: {
      agent_type: AgentType;
      workspace_path_template: string;
      output_format: OutputFormat;
      enabled_tools: string[];
      custom_config: Record<string, string>;
    },
    signal?: AbortSignal,
  ): Promise<AgentProfile> {
    return requestJSON<AgentProfile>('/api/v1/me/agent-profile', {
      method: 'PUT',
      body: JSON.stringify(payload),
      signal,
    });
  },

  listAgentTokens(signal?: AbortSignal): Promise<{ items: AgentTokenMeta[] }> {
    return requestJSON<{ items: AgentTokenMeta[] }>('/api/v1/me/tokens', { signal });
  },

  issueAgentToken(
    payload: { name: string; scopes: string[]; expires_in_hours?: number },
    signal?: AbortSignal,
  ): Promise<IssuedAgentToken> {
    return requestJSON<IssuedAgentToken>('/api/v1/me/tokens', {
      method: 'POST',
      body: JSON.stringify(payload),
      signal,
    });
  },

  revokeAgentToken(tokenId: string, signal?: AbortSignal): Promise<{ revoked: boolean; token_id: string }> {
    return requestJSON<{ revoked: boolean; token_id: string }>(
      `/api/v1/me/tokens/${encodeURIComponent(tokenId)}`,
      { method: 'DELETE', signal },
    );
  },

  getHandoffPackage(
    buId: string,
    nodeId: string,
    agentType?: AgentType,
    signal?: AbortSignal,
  ): Promise<HandoffPackage> {
    const query = agentType ? `?agent_type=${encodeURIComponent(agentType)}` : '';
    return requestJSON<HandoffPackage>(
      `/api/v1/business-units/${encodeURIComponent(buId)}/decision-nodes/${encodeURIComponent(nodeId)}/handoff${query}`,
      { signal },
    );
  },

  verifyAuditChain(signal?: AbortSignal): Promise<VerifyChainResult> {
    return requestJSON<VerifyChainResult>('/api/v1/audit/verify-chain', { signal });
  },

  listAuditEvents(buId?: string, limit = 100, signal?: AbortSignal): Promise<AuditEventsResponse> {
    const params = new URLSearchParams();
    if (buId) params.set('bu_id', buId);
    if (limit > 0) params.set('limit', String(limit));
    return requestJSON<AuditEventsResponse>(`/api/v1/audit/events?${params.toString()}`, { signal });
  },
};
