import { useEffect, useRef, useState } from 'react';
import { AgentBridgeView } from './components/AgentBridgeView';
import { AuditChainView } from './components/AuditChainView';
import { CollabAIView } from './components/CollabAIView';
import { DecisionBoardView } from './components/DecisionBoardView';
import { GateInboxView } from './components/GateInboxView';
import { LoginView } from './components/LoginView';
import { ProblemAlert } from './components/ProblemAlert';
import { useAuthSession } from './hooks/useAuthSession';
import { useBusinessUnitResources } from './hooks/useBusinessUnitResources';
import { registerStage2UnauthorizedHandler } from './stage2/api';
import { WorkspaceShell, type WorkspaceViewKey } from './stage2/WorkspaceShell';

export function App() {
  const [view, setView] = useState<WorkspaceViewKey>('board');
  const [handoffTargetNodeId, setHandoffTargetNodeId] = useState('');

  const onSessionResetRef = useRef<() => void>(() => {});
  const auth = useAuthSession(() => onSessionResetRef.current());
  useEffect(() => {
    registerStage2UnauthorizedHandler(auth.handleLogout);
    return () => {
      registerStage2UnauthorizedHandler(null);
    };
  }, [auth.handleLogout]);
  const bu = useBusinessUnitResources({
    user: auth.user,
    sessionEpochRef: auth.sessionEpochRef,
    currentUserIdRef: auth.currentUserIdRef,
  });

  onSessionResetRef.current = () => {
    bu.resetAndAbort();
    setHandoffTargetNodeId('');
    setView('board');
  };

  function handleGoToHandoff(nodeId: string) {
    setHandoffTargetNodeId(nodeId);
    setView('agent');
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

  const stage1BoardSlot = (
    <>
      <ProblemAlert error={bu.buError} />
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
    </>
  );

  const isStage1SecondaryTab =
    view === 'gates' || view === 'collab' || view === 'agent' || view === 'audit';

  const stage1TabSlot = (
    <>
      {isStage1SecondaryTab ? <ProblemAlert error={bu.buError} /> : null}

      {view === 'gates' ? (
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

      {view === 'collab' ? <CollabAIView key={`${user.user_id}:${sessionEpoch}`} /> : null}

      {view === 'agent' ? (
        <AgentBridgeView
          key={`${user.user_id}:${sessionEpoch}`}
          buId={bu.activeBuId}
          nodes={bu.nodes}
          initialNodeId={handoffTargetNodeId}
        />
      ) : null}

      {view === 'audit' ? (
        <AuditChainView key={`${user.user_id}:${bu.activeBuId}:${sessionEpoch}`} buId={bu.activeBuId} />
      ) : null}
    </>
  );

  return (
    <WorkspaceShell
      user={user}
      sessionEpoch={sessionEpoch}
      businessUnits={bu.businessUnits}
      activeBuId={bu.activeBuId}
      activeView={view}
      onSelectBu={bu.selectBu}
      onSelectView={setView}
      onLogout={auth.handleLogout}
      onRefreshBuResources={bu.loadBuResources}
      stage1BoardSlot={stage1BoardSlot}
      stage1TabSlot={stage1TabSlot}
    />
  );
}
