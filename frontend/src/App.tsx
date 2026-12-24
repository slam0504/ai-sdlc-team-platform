import { useRef, useState } from 'react';
import { AgentBridgeView } from './components/AgentBridgeView';
import { AuditChainView } from './components/AuditChainView';
import { CollabAIView } from './components/CollabAIView';
import { DecisionBoardView } from './components/DecisionBoardView';
import { GateInboxView } from './components/GateInboxView';
import { LoginView } from './components/LoginView';
import { ProblemAlert } from './components/ProblemAlert';
import { useAuthSession } from './hooks/useAuthSession';
import { useBusinessUnitResources } from './hooks/useBusinessUnitResources';

type TabKey = 'board' | 'gates' | 'collab' | 'agent' | 'audit';

export function App() {
  const [tab, setTab] = useState<TabKey>('board');
  const [handoffTargetNodeId, setHandoffTargetNodeId] = useState('');

  const onSessionResetRef = useRef<() => void>(() => {});
  const auth = useAuthSession(() => onSessionResetRef.current());
  const bu = useBusinessUnitResources({
    user: auth.user,
    sessionEpochRef: auth.sessionEpochRef,
    currentUserIdRef: auth.currentUserIdRef,
  });

  onSessionResetRef.current = () => {
    bu.resetAndAbort();
    setHandoffTargetNodeId('');
    setTab('board');
  };

  function handleGoToHandoff(nodeId: string) {
    setHandoffTargetNodeId(nodeId);
    setTab('agent');
  }

  if (auth.bootstrapping) {
    return (
      <div className="login-shell">
        <div className="panel">驗證連線狀態中...</div>
      </div>
    );
  }

  if (!auth.user) {
    return <LoginView initialError={auth.authError} onAuthenticated={auth.handleAuthenticated} />;
  }

  const { user, sessionEpoch } = auth;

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
            value={bu.activeBuId}
            onChange={(e) => bu.selectBu(e.target.value)}
          >
            {bu.businessUnits.length === 0 ? (
              <option value="">無授權 BU</option>
            ) : (
              bu.businessUnits.map((item) => (
                <option key={item.bu_id} value={item.bu_id}>
                  {item.bu_id} — {item.name}
                </option>
              ))
            )}
          </select>

          <button
            type="button"
            className="btn btn-sm"
            data-testid="logout-btn"
            onClick={auth.handleLogout}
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
        <ProblemAlert error={bu.buError} />

        {tab === 'board' ? (
          <DecisionBoardView
            key={`${user.user_id}:${bu.activeBuId}:${sessionEpoch}`}
            buId={bu.activeBuId}
            user={user}
            nodes={bu.nodes}
            edges={bu.edges}
            loading={bu.buLoading}
            onRefresh={bu.loadBuResources}
            onGoToHandoff={handleGoToHandoff}
          />
        ) : null}

        {tab === 'gates' ? (
          <GateInboxView
            key={`${user.user_id}:${bu.activeBuId}:${sessionEpoch}`}
            buId={bu.activeBuId}
            user={user}
            nodes={bu.nodes}
            gates={bu.gates}
            loading={bu.buLoading}
            onRefresh={bu.loadBuResources}
          />
        ) : null}

        {tab === 'collab' ? <CollabAIView key={`${user.user_id}:${sessionEpoch}`} /> : null}

        {tab === 'agent' ? (
          <AgentBridgeView
            key={`${user.user_id}:${sessionEpoch}`}
            buId={bu.activeBuId}
            nodes={bu.nodes}
            initialNodeId={handoffTargetNodeId}
          />
        ) : null}

        {tab === 'audit' ? (
          <AuditChainView key={`${user.user_id}:${bu.activeBuId}:${sessionEpoch}`} buId={bu.activeBuId} />
        ) : null}
      </main>
    </div>
  );
}
