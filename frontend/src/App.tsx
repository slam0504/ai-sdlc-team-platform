import { useCallback, useEffect, useRef, useState } from 'react';
import {
  apiClient,
  clearStoredSessionToken,
  getStoredSessionToken,
  isAbortError,
  registerUnauthorizedHandler,
  setStoredSessionToken,
} from './api/client';
import { AgentBridgeView } from './components/AgentBridgeView';
import { AuditChainView } from './components/AuditChainView';
import { CollabAIView } from './components/CollabAIView';
import { DecisionBoardView } from './components/DecisionBoardView';
import { GateInboxView } from './components/GateInboxView';
import { LoginView } from './components/LoginView';
import { ProblemAlert } from './components/ProblemAlert';
import type {
  BusinessUnit,
  DecisionNode,
  GateDecision,
  ImpactEdge,
  LoginResponse,
  UserInfo,
} from './types/api';

type TabKey = 'board' | 'gates' | 'collab' | 'agent' | 'audit';

export function App() {
  const [user, setUser] = useState<UserInfo | null>(null);
  const [bootstrapping, setBootstrapping] = useState(true);
  const [authError, setAuthError] = useState<unknown>(null);

  const [tab, setTab] = useState<TabKey>('board');
  const [businessUnits, setBusinessUnits] = useState<BusinessUnit[]>([]);
  const [activeBuId, setActiveBuId] = useState('');
  const [sessionEpoch, setSessionEpoch] = useState(0);

  const [nodes, setNodes] = useState<DecisionNode[]>([]);
  const [edges, setEdges] = useState<ImpactEdge[]>([]);
  const [gates, setGates] = useState<GateDecision[]>([]);
  const [buLoading, setBuLoading] = useState(false);
  const [buError, setBuError] = useState<unknown>(null);
  const [handoffTargetNodeId, setHandoffTargetNodeId] = useState('');

  const sessionEpochRef = useRef(0);
  const buEpochRef = useRef(0);
  const currentUserIdRef = useRef<string | null>(null);
  const currentBuIdRef = useRef('');
  const meAbortRef = useRef<AbortController | null>(null);
  const buListAbortRef = useRef<AbortController | null>(null);
  const buDataAbortRef = useRef<AbortController | null>(null);

  const abortAllRequests = useCallback(() => {
    meAbortRef.current?.abort();
    meAbortRef.current = null;
    buListAbortRef.current?.abort();
    buListAbortRef.current = null;
    buDataAbortRef.current?.abort();
    buDataAbortRef.current = null;
  }, []);

  const handleLogout = useCallback(() => {
    sessionEpochRef.current += 1;
    buEpochRef.current += 1;
    currentUserIdRef.current = null;
    currentBuIdRef.current = '';
    abortAllRequests();
    clearStoredSessionToken();
    setSessionEpoch(sessionEpochRef.current);
    setBootstrapping(false);
    setAuthError(null);
    setUser(null);
    setBusinessUnits([]);
    setActiveBuId('');
    setNodes([]);
    setEdges([]);
    setGates([]);
    setBuLoading(false);
    setBuError(null);
    setHandoffTargetNodeId('');
    setTab('board');
  }, [abortAllRequests]);

  useEffect(() => {
    registerUnauthorizedHandler(handleLogout);
    return () => {
      registerUnauthorizedHandler(null);
    };
  }, [handleLogout]);

  useEffect(() => {
    const controller = new AbortController();
    meAbortRef.current?.abort();
    meAbortRef.current = controller;
    const reqSession = sessionEpochRef.current;

    async function init() {
      try {
        const isCallback = window.location.pathname === '/auth/google/callback';
        const hasOAuthParams = window.location.search.includes('code=') || window.location.search.includes('error=');
        if (isCallback && hasOAuthParams) {
          const loginRes = await apiClient.completeGoogleCallback(window.location.search, controller.signal);
          if (controller.signal.aborted || sessionEpochRef.current !== reqSession) return;
          currentUserIdRef.current = loginRes.user.user_id;
          setStoredSessionToken(loginRes.access_token);
          setUser(loginRes.user);
          window.history.replaceState({}, '', '/');
          return;
        }

        const existingToken = getStoredSessionToken();
        if (existingToken) {
          const me = await apiClient.getMe(controller.signal);
          if (controller.signal.aborted || sessionEpochRef.current !== reqSession) return;
          currentUserIdRef.current = me.user_id;
          setUser(me);
        }
      } catch (err) {
        if (isAbortError(err) || controller.signal.aborted || sessionEpochRef.current !== reqSession) {
          return;
        }
        clearStoredSessionToken();
        setAuthError(err);
      } finally {
        if (!controller.signal.aborted && sessionEpochRef.current === reqSession) {
          setBootstrapping(false);
        }
      }
    }
    void init();
    return () => {
      controller.abort();
      if (meAbortRef.current === controller) {
        meAbortRef.current = null;
      }
    };
  }, []);

  const loadBusinessUnits = useCallback(async () => {
    if (!user) return;
    buListAbortRef.current?.abort();
    const controller = new AbortController();
    buListAbortRef.current = controller;
    const reqSession = sessionEpochRef.current;
    const reqUserId = user.user_id;

    try {
      const res = await apiClient.listBusinessUnits(controller.signal);
      if (
        controller.signal.aborted ||
        sessionEpochRef.current !== reqSession ||
        currentUserIdRef.current !== reqUserId
      ) {
        return;
      }
      const items = res.items || [];
      setBusinessUnits(items);
      setActiveBuId((prev) => {
        const resolved = prev && items.some((b) => b.bu_id === prev) ? prev : items[0]?.bu_id || user.bu_ids[0] || '';
        currentBuIdRef.current = resolved;
        return resolved;
      });
    } catch (err) {
      if (
        isAbortError(err) ||
        controller.signal.aborted ||
        sessionEpochRef.current !== reqSession ||
        currentUserIdRef.current !== reqUserId
      ) {
        return;
      }
      setBuError(err);
    } finally {
      if (buListAbortRef.current === controller) {
        buListAbortRef.current = null;
      }
    }
  }, [user]);

  useEffect(() => {
    if (user) {
      void loadBusinessUnits();
    }
    return () => {
      buListAbortRef.current?.abort();
    };
  }, [user, loadBusinessUnits]);

  const loadBuResources = useCallback(async () => {
    buDataAbortRef.current?.abort();
    buDataAbortRef.current = null;
    if (!user || !activeBuId) {
      setNodes([]);
      setEdges([]);
      setGates([]);
      setBuLoading(false);
      return;
    }

    buEpochRef.current += 1;
    const controller = new AbortController();
    buDataAbortRef.current = controller;
    const reqSession = sessionEpochRef.current;
    const reqBU = buEpochRef.current;
    const reqUserId = user.user_id;
    const reqBuId = activeBuId;

    setBuError(null);
    setBuLoading(true);
    try {
      const isAdmin = user.roles.includes('platform_admin');
      if (isAdmin) {
        const gateRes = await apiClient.listGates(reqBuId, controller.signal);
        if (
          controller.signal.aborted ||
          sessionEpochRef.current !== reqSession ||
          buEpochRef.current !== reqBU ||
          currentUserIdRef.current !== reqUserId ||
          currentBuIdRef.current !== reqBuId
        ) {
          return;
        }
        setNodes([]);
        setEdges([]);
        setGates(gateRes.items || []);
      } else {
        const [nodeRes, edgeRes, gateRes] = await Promise.all([
          apiClient.listDecisionNodes(reqBuId, controller.signal),
          apiClient.listImpactEdges(reqBuId, controller.signal),
          apiClient.listGates(reqBuId, controller.signal),
        ]);
        if (
          controller.signal.aborted ||
          sessionEpochRef.current !== reqSession ||
          buEpochRef.current !== reqBU ||
          currentUserIdRef.current !== reqUserId ||
          currentBuIdRef.current !== reqBuId
        ) {
          return;
        }
        setNodes(nodeRes.items || []);
        setEdges(edgeRes.items || []);
        setGates(gateRes.items || []);
      }
    } catch (err) {
      if (
        isAbortError(err) ||
        controller.signal.aborted ||
        sessionEpochRef.current !== reqSession ||
        buEpochRef.current !== reqBU ||
        currentUserIdRef.current !== reqUserId ||
        currentBuIdRef.current !== reqBuId
      ) {
        return;
      }
      setBuError(err);
    } finally {
      if (buDataAbortRef.current === controller) {
        buDataAbortRef.current = null;
      }
      if (
        !controller.signal.aborted &&
        sessionEpochRef.current === reqSession &&
        buEpochRef.current === reqBU &&
        currentUserIdRef.current === reqUserId &&
        currentBuIdRef.current === reqBuId
      ) {
        setBuLoading(false);
      }
    }
  }, [user, activeBuId]);

  useEffect(() => {
    void loadBuResources();
    return () => {
      buDataAbortRef.current?.abort();
    };
  }, [loadBuResources]);

  function handleSelectBU(nextBuId: string) {
    buEpochRef.current += 1;
    buDataAbortRef.current?.abort();
    buDataAbortRef.current = null;
    currentBuIdRef.current = nextBuId;
    setNodes([]);
    setEdges([]);
    setGates([]);
    setBuError(null);
    setActiveBuId(nextBuId);
  }

  function handleAuthenticated(login: LoginResponse) {
    sessionEpochRef.current += 1;
    buEpochRef.current += 1;
    currentUserIdRef.current = login.user.user_id;
    currentBuIdRef.current = '';
    abortAllRequests();
    setSessionEpoch(sessionEpochRef.current);
    setBootstrapping(false);
    setAuthError(null);
    setStoredSessionToken(login.access_token);
    setBusinessUnits([]);
    setActiveBuId('');
    setNodes([]);
    setEdges([]);
    setGates([]);
    setBuError(null);
    setHandoffTargetNodeId('');
    setTab('board');
    setUser(login.user);
  }

  function handleGoToHandoff(nodeId: string) {
    setHandoffTargetNodeId(nodeId);
    setTab('agent');
  }

  if (bootstrapping) {
    return (
      <div className="login-shell">
        <div className="panel">驗證連線狀態中...</div>
      </div>
    );
  }

  if (!user) {
    return <LoginView initialError={authError} onAuthenticated={handleAuthenticated} />;
  }

  return (
    <div className="app-shell">
      <header className="topbar">
        <div className="brand-group">
          <div className="brand-mark">SD</div>
          <div>
            <div className="brand-title">AI-SDLC 團隊協作控制面</div>
            <div className="brand-subtitle">Decision Graph · Dual-Loop Gates · ACL AI · MCP Bridge</div>
          </div>
        </div>

        <div className="topbar-controls">
          <div className="user-pill" data-testid="current-user-info">
            <strong>{user.display_name}</strong>
            <span className="mono">{user.user_id}</span>
            <span className="badge">{user.roles.join(', ')}</span>
            <span className="mono">BU: {user.bu_ids.join(', ') || 'none'}</span>
          </div>

          <select
            aria-label="切換事業部"
            data-testid="bu-selector"
            className="select"
            style={{ width: 'auto' }}
            value={activeBuId}
            onChange={(e) => handleSelectBU(e.target.value)}
          >
            {businessUnits.length === 0 ? (
              <option value="">無授權 BU</option>
            ) : (
              businessUnits.map((bu) => (
                <option key={bu.bu_id} value={bu.bu_id}>
                  {bu.bu_id} — {bu.name}
                </option>
              ))
            )}
          </select>

          <button
            type="button"
            className="btn btn-sm"
            data-testid="logout-btn"
            onClick={handleLogout}
          >
            登出
          </button>
        </div>
      </header>

      <nav className="nav-bar" aria-label="主要功能導覽">
        <button
          type="button"
          className={`nav-tab ${tab === 'board' ? 'active' : ''}`}
          data-testid="nav-board"
          onClick={() => setTab('board')}
        >
          決策圖譜與承諾
        </button>
        <button
          type="button"
          className={`nav-tab ${tab === 'gates' ? 'active' : ''}`}
          data-testid="nav-gates"
          onClick={() => setTab('gates')}
        >
          關卡簽核箱
        </button>
        <button
          type="button"
          className={`nav-tab ${tab === 'collab' ? 'active' : ''}`}
          data-testid="nav-collab"
          onClick={() => setTab('collab')}
        >
          共用 AI 協作
        </button>
        <button
          type="button"
          className={`nav-tab ${tab === 'agent' ? 'active' : ''}`}
          data-testid="nav-agent"
          onClick={() => setTab('agent')}
        >
          個人 Agent 銜接
        </button>
        <button
          type="button"
          className={`nav-tab ${tab === 'audit' ? 'active' : ''}`}
          data-testid="nav-audit"
          onClick={() => setTab('audit')}
        >
          稽核與雜湊鏈
        </button>
      </nav>

      <main className="main-container">
        <ProblemAlert error={buError} />

        {tab === 'board' ? (
          <DecisionBoardView
            key={`${user.user_id}:${activeBuId}:${sessionEpoch}`}
            buId={activeBuId}
            user={user}
            nodes={nodes}
            edges={edges}
            loading={buLoading}
            onRefresh={loadBuResources}
            onGoToHandoff={handleGoToHandoff}
          />
        ) : null}

        {tab === 'gates' ? (
          <GateInboxView
            key={`${user.user_id}:${activeBuId}:${sessionEpoch}`}
            buId={activeBuId}
            user={user}
            nodes={nodes}
            gates={gates}
            loading={buLoading}
            onRefresh={loadBuResources}
          />
        ) : null}

        {tab === 'collab' ? <CollabAIView key={`${user.user_id}:${sessionEpoch}`} /> : null}

        {tab === 'agent' ? (
          <AgentBridgeView
            key={`${user.user_id}:${sessionEpoch}`}
            buId={activeBuId}
            nodes={nodes}
            initialNodeId={handoffTargetNodeId}
          />
        ) : null}

        {tab === 'audit' ? (
          <AuditChainView key={`${user.user_id}:${activeBuId}:${sessionEpoch}`} buId={activeBuId} />
        ) : null}
      </main>
    </div>
  );
}
