import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { isAbortError } from '../api/client';
import { GhostLinkLogo } from '../components/GhostLinkLogo';
import { ProblemAlert } from '../components/ProblemAlert';
import type { BusinessUnit, UserInfo } from '../types/api';
import {
  stage2Api,
  type OpsWeeklyReport,
  type PlanDetail,
  type WorkspaceOverviewResponse,
} from './api';
import { BuOverviewCards } from './BuOverviewCards';
import { humanizeDelegationStatus } from './humanize';
import { NodeDetailDrawer } from './NodeDetailDrawer';
import { OpsFeedbackPanel } from './OpsFeedbackPanel';
import { PlansListView } from './PlansListView';
import { PlanWorkbench } from './PlanWorkbench';
import { QuickChatView } from './QuickChatView';
import { ToAnswerView } from './ToAnswerView';
import { WorkspaceMap } from './WorkspaceMap';
import './stage2.css';

export type WorkspaceViewKey =
  | 'board'
  | 'new-plan'
  | 'plans'
  | 'to-answer'
  | 'quick-chat'
  | 'stage1-board'
  | 'gates'
  | 'collab'
  | 'agent'
  | 'audit';

interface WorkspaceShellProps {
  user: UserInfo;
  sessionEpoch: number;
  businessUnits: BusinessUnit[];
  activeBuId: string;
  activeView: WorkspaceViewKey;
  onSelectBu: (buId: string) => void;
  onSelectView: (view: WorkspaceViewKey) => void;
  onLogout: () => void;
  onRefreshBuResources: () => Promise<void>;
  stage1BoardSlot: ReactNode;
  stage1TabSlot: ReactNode;
}

const ACTIVE_DELEGATION_STATUSES = new Set([
  'delegated',
  'building',
  'delivered',
  'stale',
]);

const VIEW_TITLES: Record<WorkspaceViewKey, string> = {
  board: 'Projects 空間架構',
  'new-plan': 'Plan 對話工作台',
  plans: '所有計畫總覽',
  'to-answer': '待回答與審查',
  'quick-chat': '快速提問',
  'stage1-board': '進階治理 · 決策節點控制面板',
  gates: '進階治理 · 關卡簽核箱',
  collab: '進階治理 · 共用 AI 協作',
  agent: '進階治理 · Agent 銜接',
  audit: '進階治理 · 稽核雜湊鏈',
};

export function WorkspaceShell({
  user,
  sessionEpoch,
  businessUnits,
  activeBuId,
  activeView,
  onSelectBu,
  onSelectView,
  onLogout,
  onRefreshBuResources,
  stage1BoardSlot,
  stage1TabSlot,
}: WorkspaceShellProps) {
  const [overview, setOverview] = useState<WorkspaceOverviewResponse | null>(null);
  const [buOverviews, setBuOverviews] = useState<Record<string, WorkspaceOverviewResponse>>({});
  const [buOverviewErrors, setBuOverviewErrors] = useState<Record<string, string>>({});
  const [buCardsLoading, setBuCardsLoading] = useState(false);
  const [plans, setPlans] = useState<PlanDetail[]>([]);
  const [reports, setReports] = useState<OpsWeeklyReport[]>([]);
  const [activePlan, setActivePlan] = useState<PlanDetail | null>(null);
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);
  const [governanceOpen, setGovernanceOpen] = useState(false);
  const [delegationRefreshTick, setDelegationRefreshTick] = useState(0);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);

  const reqEpochRef = useRef(0);
  const abortRef = useRef<AbortController | null>(null);
  const pollAbortRef = useRef<AbortController | null>(null);
  const buCardsEpochRef = useRef(0);
  const buCardsAbortRef = useRef<AbortController | null>(null);
  const planFetchAbortRef = useRef<AbortController | null>(null);
  const currentBuIdRef = useRef(activeBuId);
  currentBuIdRef.current = activeBuId;
  const currentUserIdRef = useRef(user.user_id);
  currentUserIdRef.current = user.user_id;
  const currentSessionEpochRef = useRef(sessionEpoch);
  currentSessionEpochRef.current = sessionEpoch;
  const prevViewRef = useRef<WorkspaceViewKey>(activeView);
  const refreshCallbacksRef = useRef({
    loadStage2Data: async () => {},
    loadAllBuOverviews: async () => {},
    onRefreshBuResources,
  });
  refreshCallbacksRef.current.onRefreshBuResources = onRefreshBuResources;
  const activeKeyRef = useRef(`${user.user_id}:${activeBuId}:${sessionEpoch}`);
  activeKeyRef.current = `${user.user_id}:${activeBuId}:${sessionEpoch}`;
  const buIdsKey = businessUnits.map((b) => b.bu_id).join(',');

  const isPlatformAdmin = user.roles.includes('platform_admin');
  const canWrite = !isPlatformAdmin && !user.roles.includes('auditor');
  const isGovernanceView =
    activeView === 'stage1-board' ||
    activeView === 'gates' ||
    activeView === 'collab' ||
    activeView === 'agent' ||
    activeView === 'audit';

  useEffect(() => {
    if (isGovernanceView) {
      setGovernanceOpen(true);
    }
  }, [isGovernanceView]);

  const loadAllBuOverviews = useCallback(async () => {
    buCardsAbortRef.current?.abort();
    buCardsAbortRef.current = null;
    buCardsEpochRef.current += 1;
    const reqEpoch = buCardsEpochRef.current;
    const expectedUserId = user.user_id;
    const expectedSessionEpoch = sessionEpoch;

    if (isPlatformAdmin || businessUnits.length === 0) {
      setBuOverviews({});
      setBuOverviewErrors({});
      setBuCardsLoading(false);
      return;
    }

    const controller = new AbortController();
    buCardsAbortRef.current = controller;
    const isCurrent = () =>
      !controller.signal.aborted &&
      buCardsEpochRef.current === reqEpoch &&
      currentUserIdRef.current === expectedUserId &&
      currentSessionEpochRef.current === expectedSessionEpoch;

    setBuCardsLoading(true);
    try {
      const results = await Promise.allSettled(
        businessUnits.map(async (bu) => {
          const ov = await stage2Api.getWorkspaceOverview(bu.bu_id, controller.signal);
          return { buId: bu.bu_id, ov };
        }),
      );
      if (!isCurrent()) return;
      const next: Record<string, WorkspaceOverviewResponse> = {};
      const nextErrors: Record<string, string> = {};
      results.forEach((r, idx) => {
        const buId = businessUnits[idx].bu_id;
        if (r.status === 'fulfilled') {
          next[r.value.buId] = r.value.ov;
        } else if (!isAbortError(r.reason)) {
          nextErrors[buId] =
            r.reason instanceof Error && r.reason.message
              ? r.reason.message
              : 'Failed to load BU overview';
        }
      });
      setBuOverviews((prev) => ({ ...prev, ...next }));
      setBuOverviewErrors((prev) => {
        const updated = { ...prev };
        for (const buId of Object.keys(next)) {
          delete updated[buId];
        }
        return { ...updated, ...nextErrors };
      });
    } finally {
      if (buCardsAbortRef.current === controller) {
        buCardsAbortRef.current = null;
      }
      if (isCurrent()) {
        setBuCardsLoading(false);
      }
    }
  }, [buIdsKey, businessUnits, isPlatformAdmin, sessionEpoch, user.user_id]);

  refreshCallbacksRef.current.loadAllBuOverviews = loadAllBuOverviews;

  useEffect(() => {
    setBuOverviews({});
    setBuOverviewErrors({});
    void loadAllBuOverviews();
    return () => {
      buCardsEpochRef.current += 1;
      buCardsAbortRef.current?.abort();
      buCardsAbortRef.current = null;
    };
  }, [loadAllBuOverviews]);

  const loadStage2Data = useCallback(async () => {
    abortRef.current?.abort();
    abortRef.current = null;
    reqEpochRef.current += 1;
    const reqEpoch = reqEpochRef.current;
    const expectedKey = `${user.user_id}:${activeBuId}:${sessionEpoch}`;

    if (!activeBuId || isPlatformAdmin) {
      setOverview(null);
      setPlans([]);
      setReports([]);
      setLoading(false);
      setError(null);
      return;
    }

    const controller = new AbortController();
    abortRef.current = controller;
    const isCurrent = () =>
      !controller.signal.aborted &&
      reqEpochRef.current === reqEpoch &&
      activeKeyRef.current === expectedKey;

    setLoading(true);
    setError(null);
    try {
      const [ov, pl, fb] = await Promise.all([
        stage2Api.getWorkspaceOverview(activeBuId, controller.signal),
        stage2Api.listPlans(activeBuId, controller.signal),
        stage2Api.listOpsFeedback(activeBuId, controller.signal),
      ]);
      if (!isCurrent()) return;
      setOverview(ov);
      setBuOverviews((prev) => ({ ...prev, [activeBuId]: ov }));
      setBuOverviewErrors((prev) => {
        if (!(activeBuId in prev)) return prev;
        const nextErrs = { ...prev };
        delete nextErrs[activeBuId];
        return nextErrs;
      });
      setPlans(pl.items || []);
      setReports(fb.reports || []);
    } catch (err) {
      if (isAbortError(err) || !isCurrent()) return;
      setError(err);
    } finally {
      if (abortRef.current === controller) {
        abortRef.current = null;
      }
      if (isCurrent()) {
        setLoading(false);
      }
    }
  }, [activeBuId, isPlatformAdmin, sessionEpoch, user.user_id]);

  refreshCallbacksRef.current.loadStage2Data = loadStage2Data;

  const refreshForView = useCallback((targetView: WorkspaceViewKey) => {
    if (targetView === 'board') {
      void refreshCallbacksRef.current.loadStage2Data();
      void refreshCallbacksRef.current.loadAllBuOverviews();
    } else if (targetView === 'plans' || targetView === 'to-answer') {
      void refreshCallbacksRef.current.loadStage2Data();
    } else if (targetView === 'stage1-board' || targetView === 'gates') {
      void refreshCallbacksRef.current.onRefreshBuResources();
      void refreshCallbacksRef.current.loadStage2Data();
    }
  }, []);

  useEffect(() => {
    if (prevViewRef.current === activeView) return;
    prevViewRef.current = activeView;
    refreshForView(activeView);
  }, [activeView, refreshForView]);

  function handleSelectView(targetView: WorkspaceViewKey) {
    if (targetView === activeView) {
      refreshForView(targetView);
      return;
    }
    onSelectView(targetView);
  }

  useEffect(() => {
    setOverview(null);
    setPlans([]);
    setReports([]);
    setActivePlan(null);
    setSelectedNodeId(null);
    setError(null);
    void loadStage2Data();
    return () => {
      reqEpochRef.current += 1;
      abortRef.current?.abort();
      abortRef.current = null;
      pollAbortRef.current?.abort();
      pollAbortRef.current = null;
      planFetchAbortRef.current?.abort();
      planFetchAbortRef.current = null;
    };
  }, [loadStage2Data]);

  const silentRefreshDelegations = useCallback(async () => {
    if (!activeBuId || isPlatformAdmin) return;
    buCardsEpochRef.current += 1;
    const expectedBuCardsEpoch = buCardsEpochRef.current;
    buCardsAbortRef.current?.abort();
    buCardsAbortRef.current = null;
    pollAbortRef.current?.abort();
    const controller = new AbortController();
    pollAbortRef.current = controller;
    const expectedKey = `${user.user_id}:${activeBuId}:${sessionEpoch}`;
    const expectedReqEpoch = reqEpochRef.current;

    const isCurrent = () =>
      !controller.signal.aborted &&
      reqEpochRef.current === expectedReqEpoch &&
      activeKeyRef.current === expectedKey;

    try {
      const [ov, pl] = await Promise.all([
        stage2Api.getWorkspaceOverview(activeBuId, controller.signal),
        stage2Api.listPlans(activeBuId, controller.signal),
      ]);
      if (!isCurrent()) return;
      setOverview(ov);
      setBuOverviews((prev) => ({ ...prev, [activeBuId]: ov }));
      setPlans(pl.items || []);
      setDelegationRefreshTick((t) => t + 1);

      const otherBus = businessUnits.filter((b) => b.bu_id !== activeBuId);
      if (otherBus.length > 0) {
        const results = await Promise.allSettled(
          otherBus.map(async (bu) => ({
            buId: bu.bu_id,
            ov: await stage2Api.getWorkspaceOverview(bu.bu_id, controller.signal),
          })),
        );
        if (!isCurrent()) return;
        const next: Record<string, WorkspaceOverviewResponse> = {};
        for (const r of results) {
          if (r.status === 'fulfilled') {
            next[r.value.buId] = r.value.ov;
          }
        }
        if (Object.keys(next).length > 0) {
          setBuOverviews((prev) => ({ ...prev, ...next }));
        }
      }
    } catch (err) {
      if (isAbortError(err) || !isCurrent()) return;
    } finally {
      if (pollAbortRef.current === controller) {
        pollAbortRef.current = null;
      }
      if (isCurrent() && buCardsEpochRef.current === expectedBuCardsEpoch) {
        setBuCardsLoading(false);
      }
    }
  }, [activeBuId, businessUnits, isPlatformAdmin, sessionEpoch, user.user_id]);

  const hasInFlightDelegation =
    !isPlatformAdmin &&
    Boolean(activeBuId) &&
    ((overview?.plans_summary.items ?? []).some(
      (item) => item.delegation_status === 'delegated' || item.delegation_status === 'building',
    ) ||
      Object.values(buOverviews).some((ov) =>
        (ov.plans_summary?.items ?? []).some(
          (item) => item.delegation_status === 'delegated' || item.delegation_status === 'building',
        ),
      ));

  useEffect(() => {
    if (!hasInFlightDelegation) return;

    const triggerRefresh = () => {
      if (document.visibilityState === 'hidden') return;
      void silentRefreshDelegations();
    };

    const intervalId = window.setInterval(triggerRefresh, 15_000);
    const onFocus = () => {
      triggerRefresh();
    };
    const onVisibilityChange = () => {
      if (document.visibilityState === 'visible') {
        triggerRefresh();
      }
    };

    window.addEventListener('focus', onFocus);
    document.addEventListener('visibilitychange', onVisibilityChange);

    return () => {
      window.clearInterval(intervalId);
      window.removeEventListener('focus', onFocus);
      document.removeEventListener('visibilitychange', onVisibilityChange);
    };
  }, [hasInFlightDelegation, silentRefreshDelegations]);

  async function handleOpenPlanById(planId: string) {
    const reqBuId = activeBuId;
    const reqEpoch = sessionEpoch;
    const existing = plans.find((p) => p.plan_id === planId && p.bu_id === reqBuId);
    if (existing) {
      if (reqBuId !== currentBuIdRef.current || reqEpoch !== currentSessionEpochRef.current) {
        return;
      }
      setActivePlan(existing);
      onSelectView('new-plan');
      return;
    }
    if (!reqBuId) return;
    planFetchAbortRef.current?.abort();
    const controller = new AbortController();
    planFetchAbortRef.current = controller;
    try {
      const fetched = await stage2Api.getPlan(reqBuId, planId, controller.signal);
      if (
        controller.signal.aborted ||
        reqBuId !== currentBuIdRef.current ||
        fetched.bu_id !== currentBuIdRef.current ||
        reqEpoch !== currentSessionEpochRef.current
      ) {
        return;
      }
      setActivePlan(fetched);
      onSelectView('new-plan');
    } catch (err) {
      if (
        !isAbortError(err) &&
        reqBuId === currentBuIdRef.current &&
        reqEpoch === currentSessionEpochRef.current
      ) {
        setError(err);
      }
    } finally {
      if (planFetchAbortRef.current === controller) {
        planFetchAbortRef.current = null;
      }
    }
  }

  async function handleWorkspaceChanged() {
    setDelegationRefreshTick((t) => t + 1);
    await Promise.all([loadStage2Data(), loadAllBuOverviews(), onRefreshBuResources()]);
  }

  const activeBu = businessUnits.find((b) => b.bu_id === activeBuId);
  const summaryByPlanId = new Map(
    (overview?.plans_summary.items ?? []).map((item) => [item.plan_id, item]),
  );

  const activePlans = plans
    .filter((p) => {
      const summary = summaryByPlanId.get(p.plan_id);
      const pendingGates = summary?.pending_gate_count ?? 0;
      const delStatus = summary?.delegation_status ?? 'none';
      return (
        p.status !== 'applied' ||
        pendingGates > 0 ||
        ACTIVE_DELEGATION_STATUSES.has(delStatus)
      );
    })
    .sort((a, b) => {
      const rank = (p: PlanDetail) =>
        p.status === 'clarifying' ? 0 : p.status === 'ready' ? 1 : 2;
      return rank(a) - rank(b);
    });

  const pendingToAnswerCount =
    (overview?.to_answer.pending_questions.length ?? 0) +
    (overview?.to_answer.pending_gates.length ?? 0);

  return (
    <div className="s2-shell" data-testid="s2-workspace-shell">
      <aside className="s2-sidebar" aria-label="Workspace navigation">
        <div className="s2-brand">
          <GhostLinkLogo size="md" />
          <div>
            <div className="s2-brand-name">GhostLink</div>
            <div className="s2-brand-sub">神經網路協作節點</div>
          </div>
        </div>

        <nav className="s2-nav-group" aria-label="GhostLink primary navigation">
          <button
            type="button"
            className="s2-nav-btn primary-cta"
            data-testid="s2-nav-new-plan"
            onClick={() => {
              setActivePlan(null);
              onSelectView('new-plan');
            }}
          >
            <span>+ New Plan</span>
          </button>
          <button
            type="button"
            className={`s2-nav-btn ${activeView === 'board' ? 'active' : ''}`}
            data-testid="s2-nav-projects"
            onClick={() => handleSelectView('board')}
          >
            <span>Projects</span>
          </button>
          <button
            type="button"
            className={`s2-nav-btn ${activeView === 'to-answer' ? 'active' : ''}`}
            data-testid="s2-nav-to-answer"
            onClick={() => handleSelectView('to-answer')}
          >
            <span>To Answer</span>
            {pendingToAnswerCount > 0 ? (
              <span className="s2-count-pill">{pendingToAnswerCount}</span>
            ) : null}
          </button>
          <button
            type="button"
            className={`s2-nav-btn ${activeView === 'quick-chat' ? 'active' : ''}`}
            data-testid="s2-nav-quick-chat"
            onClick={() => handleSelectView('quick-chat')}
          >
            <span>Quick Chat</span>
          </button>
          <button
            type="button"
            className={`s2-nav-btn ${activeView === 'plans' ? 'active' : ''}`}
            data-testid="s2-nav-plans"
            onClick={() => handleSelectView('plans')}
          >
            <span>Plans</span>
            {plans.length > 0 ? <span className="s2-count-pill">{plans.length}</span> : null}
          </button>
        </nav>

        <div className="s2-divider" />

        {/* Live Active Plans List */}
        <section className="s2-sidebar-plans" aria-label="進行中計畫">
          <div className="s2-nav-group-label">進行中 Plans</div>
          <div className="s2-sidebar-plan-list" data-testid="s2-sidebar-active-plans">
            {isPlatformAdmin ? (
              <div className="s2-sidebar-empty">管理員帳號請使用下方進階治理工具</div>
            ) : loading && plans.length === 0 ? (
              <div className="s2-sidebar-empty">同步進行中計畫...</div>
            ) : activePlans.length === 0 ? (
              <div className="s2-sidebar-empty">目前沒有進行中的計畫</div>
            ) : (
              activePlans.map((p) => {
                const answered = p.questions.filter((q) => q.status === 'answered').length;
                const skipped = p.questions.filter((q) => q.status === 'skipped').length;
                const pending = p.questions.filter((q) => q.status === 'pending').length;
                const total = p.questions.length;
                const summary = summaryByPlanId.get(p.plan_id);
                const pendingGates = summary?.pending_gate_count ?? 0;
                const delStatus = summary?.delegation_status ?? 'none';
                const delCompleted = summary?.delegation_completed_nodes ?? 0;
                const delTotal = summary?.delegation_total_nodes ?? 0;
                const delSyncDegraded = summary?.delegation_sync_degraded ?? false;
                const hasDelegation = ACTIVE_DELEGATION_STATUSES.has(delStatus);
                const isSelected = activeView === 'new-plan' && activePlan?.plan_id === p.plan_id;
                const dotCls =
                  p.status === 'ready' || delStatus === 'delivered'
                    ? 'active'
                    : pendingGates > 0 || delStatus === 'stale' || delSyncDegraded
                      ? 'warn'
                      : 'ready';
                const statusLabel =
                  p.status === 'ready'
                    ? delStatus === 'stale'
                      ? '可發佈 · 已過期'
                      : '可發佈'
                    : pendingGates > 0
                      ? `待簽 ${pendingGates}`
                      : p.status === 'applied' && hasDelegation
                        ? humanizeDelegationStatus(delStatus, delCompleted, delTotal)
                        : delStatus === 'stale'
                          ? '已過期'
                          : total > 0
                            ? p.status === 'clarifying' && pending === 0
                              ? '待推進'
                              : skipped > 0
                                ? `${answered}答·${skipped}略/${total}`
                                : `${answered}/${total}`
                            : '進行中';

                return (
                  <button
                    key={p.plan_id}
                    type="button"
                    className={`s2-sidebar-plan-item ${isSelected ? 'active' : ''}`}
                    data-testid={`s2-sidebar-plan-${p.plan_id}`}
                    onClick={() => void handleOpenPlanById(p.plan_id)}
                  >
                    <span className={`s2-status-dot ${dotCls}`} aria-hidden="true" />
                    <span className="s2-sidebar-plan-title">{p.title}</span>
                    <span
                      className="s2-sidebar-plan-meta"
                      data-testid={`s2-sidebar-plan-status-${p.plan_id}`}
                    >
                      {statusLabel}
                    </span>
                  </button>
                );
              })
            )}
          </div>
        </section>

        {/* Bottom-left Collapsible Governance Section */}
        <div className="s2-governance-dock">
          <button
            type="button"
            className={`s2-governance-toggle ${governanceOpen ? 'open' : ''}`}
            data-testid="s2-nav-governance-toggle"
            aria-expanded={governanceOpen}
            onClick={() => setGovernanceOpen((prev) => !prev)}
          >
            <span>進階管理 (Governance)</span>
            <span className="s2-governance-chevron" aria-hidden="true">
              {governanceOpen ? '▾' : '▸'}
            </span>
          </button>

          {governanceOpen ? (
            <div className="s2-governance-panel">
              <nav className="s2-nav-group" aria-label="進階治理與合規控制">
                <button
                  type="button"
                  className={`s2-nav-btn ${activeView === 'stage1-board' ? 'active' : ''}`}
                  data-testid="nav-board"
                  onClick={() => handleSelectView('stage1-board')}
                >
                  決策圖譜與承諾
                </button>
                <button
                  type="button"
                  className={`s2-nav-btn ${activeView === 'gates' ? 'active' : ''}`}
                  data-testid="nav-gates"
                  onClick={() => handleSelectView('gates')}
                >
                  關卡簽核箱
                </button>
                <button
                  type="button"
                  className={`s2-nav-btn ${activeView === 'collab' ? 'active' : ''}`}
                  data-testid="nav-collab"
                  onClick={() => onSelectView('collab')}
                >
                  共用 AI 協作
                </button>
                <button
                  type="button"
                  className={`s2-nav-btn ${activeView === 'agent' ? 'active' : ''}`}
                  data-testid="nav-agent"
                  onClick={() => onSelectView('agent')}
                >
                  個人 Agent 銜接
                </button>
                <button
                  type="button"
                  className={`s2-nav-btn ${activeView === 'audit' ? 'active' : ''}`}
                  data-testid="nav-audit"
                  onClick={() => onSelectView('audit')}
                >
                  稽核與雜湊鏈
                </button>
              </nav>

              <div className="s2-governance-user-card" data-testid="current-user-info">
                <div className="s2-governance-user-title">{user.display_name}</div>
                <div className="mono s2-governance-user-meta">{user.user_id}</div>
                <div className="s2-governance-user-tags">
                  <span className="badge">{user.roles.join(', ')}</span>
                  <span className="mono">BU: {user.bu_ids.join(', ') || 'none'}</span>
                </div>
              </div>
            </div>
          ) : null}
        </div>
      </aside>

      <div className="s2-content-col">
        <header className="s2-topbar">
          <div className="s2-topbar-identity">
            <strong className="s2-topbar-title">
              {activeBu ? activeBu.name : 'GhostLink 工作區'}
            </strong>
            <span className="s2-topbar-sep" aria-hidden="true">
              /
            </span>
            <span className="s2-topbar-view">{VIEW_TITLES[activeView]}</span>
          </div>

          <div className="topbar-controls">
            <span className="s2-topbar-user" title={user.display_name}>
              <span className="s2-status-dot active" aria-hidden="true" />
              <span>{user.display_name}</span>
            </span>

            <select
              aria-label="切換事業部"
              data-testid="bu-selector"
              className="select"
              style={{ width: 'auto' }}
              value={activeBuId}
              onChange={(e) => onSelectBu(e.target.value)}
            >
              {businessUnits.length === 0 ? (
                <option value="">無授權事業部</option>
              ) : (
                businessUnits.map((item) => (
                  <option key={item.bu_id} value={item.bu_id}>
                    {item.name}
                  </option>
                ))
              )}
            </select>

            <button
              type="button"
              className="btn btn-sm"
              data-testid="logout-btn"
              onClick={() => {
                setSelectedNodeId(null);
                onLogout();
              }}
            >
              登出
            </button>
          </div>
        </header>

        <main className="s2-main">
          <ProblemAlert error={error} />

          {activeView === 'board' ? (
            isPlatformAdmin ? (
              <section className="s2-card">
                <div className="s2-section-header" style={{ marginBottom: 6 }}>
                  <div>
                    <h2 className="s2-section-title">系統平台治理帳號</h2>
                    <div className="s2-muted">
                      基於資料隔離規範，平台管理員不直接存取各事業部業務規劃內容；請從左側「進階管理 (Governance)」或點擊下方按鈕前往合規與稽核面板。
                    </div>
                  </div>
                  <button
                    type="button"
                    className="btn btn-primary btn-sm"
                    onClick={() => {
                      setGovernanceOpen(true);
                      onSelectView('audit');
                    }}
                  >
                    前往稽核與雜湊鏈
                  </button>
                </div>
              </section>
            ) : (
              <>
                <BuOverviewCards
                  key={`bu-cards:${user.user_id}:${sessionEpoch}`}
                  businessUnits={businessUnits}
                  activeBuId={activeBuId}
                  overviewsByBu={buOverviews}
                  errorsByBu={buOverviewErrors}
                  loading={buCardsLoading}
                  onSelectBu={onSelectBu}
                  onRetry={() => void loadAllBuOverviews()}
                />
                <WorkspaceMap
                  key={`ws-map:${activeBuId}:${sessionEpoch}`}
                  overview={overview}
                  buName={activeBu?.name}
                  loading={loading}
                  onStartNewPlan={() => {
                    setActivePlan(null);
                    onSelectView('new-plan');
                  }}
                  onSelectNode={(nodeId) => setSelectedNodeId(nodeId)}
                />
                <OpsFeedbackPanel
                  key={`ops-panel:${activeBuId}:${sessionEpoch}`}
                  buId={activeBuId}
                  buName={activeBu?.name}
                  reports={reports}
                  loading={loading}
                  canWrite={canWrite}
                  onPlanStarted={(created) => {
                    if (
                      created.bu_id !== currentBuIdRef.current ||
                      activeBuId !== currentBuIdRef.current ||
                      sessionEpoch !== currentSessionEpochRef.current
                    ) {
                      return;
                    }
                    setActivePlan(created);
                    onSelectView('new-plan');
                    void loadStage2Data();
                  }}
                />
              </>
            )
          ) : null}

          {activeView === 'stage1-board' ? (
            <div className="form-stack">
              <div className="s2-governance-banner">
                <strong>進階治理 · Stage 1 Control Plane</strong>
                <span className="s2-muted">
                  供合規檢視與工程管理使用之低階決策節點／關聯邊維護介面
                </span>
              </div>
              {stage1BoardSlot}
            </div>
          ) : null}

          {activeView === 'new-plan' ? (
            <PlanWorkbench
              key={`${user.user_id}:${activeBuId}:${sessionEpoch}:${activePlan?.plan_id || 'new'}`}
              buId={activeBuId}
              user={user}
              initialPlan={activePlan}
              delegationRefreshTick={delegationRefreshTick}
              onPlanUpdated={(updated) => {
                if (
                  updated.bu_id !== currentBuIdRef.current ||
                  sessionEpoch !== currentSessionEpochRef.current
                ) {
                  return;
                }
                setActivePlan(updated);
              }}
              onWorkspaceChanged={handleWorkspaceChanged}
              onNavigateToAgentSettings={() => onSelectView('agent')}
            />
          ) : null}

          {activeView === 'plans' ? (
            <PlansListView
              key={`plans-list:${activeBuId}:${sessionEpoch}`}
              buId={activeBuId}
              buName={activeBu?.name}
              plans={plans}
              planSummaries={overview?.plans_summary.items ?? []}
              loading={loading}
              onCreateNew={() => {
                setActivePlan(null);
                onSelectView('new-plan');
              }}
              onOpenPlan={(p) => {
                if (
                  p.bu_id !== currentBuIdRef.current ||
                  sessionEpoch !== currentSessionEpochRef.current
                ) {
                  return;
                }
                setActivePlan(p);
                onSelectView('new-plan');
              }}
            />
          ) : null}

          {activeView === 'to-answer' ? (
            <ToAnswerView
              key={`to-answer:${activeBuId}:${sessionEpoch}`}
              buId={activeBuId}
              pendingQuestions={overview?.to_answer.pending_questions ?? []}
              pendingGates={overview?.to_answer.pending_gates ?? []}
              loading={loading}
              onOpenPlanById={(planId) => void handleOpenPlanById(planId)}
              onGateDecided={handleWorkspaceChanged}
            />
          ) : null}

          {activeView === 'quick-chat' ? (
            <QuickChatView
              key={`quick-chat:${activeBuId}:${sessionEpoch}`}
              buId={activeBuId}
              user={user}
            />
          ) : null}

          {stage1TabSlot}
        </main>
      </div>

      {!isPlatformAdmin ? (
        <NodeDetailDrawer
          key={`${user.user_id}:${activeBuId}:${sessionEpoch}:${selectedNodeId || 'none'}`}
          buId={activeBuId}
          nodeId={selectedNodeId}
          user={user}
          onClose={() => setSelectedNodeId(null)}
          onNodeUpdated={handleWorkspaceChanged}
          onGateDecided={handleWorkspaceChanged}
        />
      ) : null}
    </div>
  );
}
