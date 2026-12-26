import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import { isAbortError } from '../api/client';
import { ProblemAlert } from '../components/ProblemAlert';
import type { BusinessUnit, UserInfo } from '../types/api';
import {
  stage2Api,
  type OpsWeeklyReport,
  type PlanDetail,
  type WorkspaceOverviewResponse,
} from './api';
import { BuOverviewCards } from './BuOverviewCards';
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
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);

  const reqEpochRef = useRef(0);
  const abortRef = useRef<AbortController | null>(null);
  const buCardsEpochRef = useRef(0);
  const buCardsAbortRef = useRef<AbortController | null>(null);
  const planFetchAbortRef = useRef<AbortController | null>(null);
  const currentBuIdRef = useRef(activeBuId);
  currentBuIdRef.current = activeBuId;
  const currentUserIdRef = useRef(user.user_id);
  currentUserIdRef.current = user.user_id;
  const currentSessionEpochRef = useRef(sessionEpoch);
  currentSessionEpochRef.current = sessionEpoch;
  const activeKeyRef = useRef(`${user.user_id}:${activeBuId}:${sessionEpoch}`);
  activeKeyRef.current = `${user.user_id}:${activeBuId}:${sessionEpoch}`;
  const buIdsKey = businessUnits.map((b) => b.bu_id).join(',');

  const isPlatformAdmin = user.roles.includes('platform_admin');
  const canWrite = !isPlatformAdmin && !user.roles.includes('auditor');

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

  useEffect(() => {
    setOverview(null);
    setPlans([]);
    setReports([]);
    setActivePlan(null);
    setError(null);
    void loadStage2Data();
    return () => {
      reqEpochRef.current += 1;
      abortRef.current?.abort();
      abortRef.current = null;
      planFetchAbortRef.current?.abort();
      planFetchAbortRef.current = null;
    };
  }, [loadStage2Data]);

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
    await Promise.all([loadStage2Data(), loadAllBuOverviews(), onRefreshBuResources()]);
  }

  const pendingToAnswerCount =
    (overview?.to_answer.pending_questions.length ?? 0) +
    (overview?.to_answer.pending_gates.length ?? 0);

  return (
    <div className="s2-shell" data-testid="s2-workspace-shell">
      <aside className="s2-sidebar" aria-label="Workspace navigation">
        <div className="s2-brand">
          <div className="s2-brand-mark">AW</div>
          <div>
            <div className="s2-brand-name">AllWill Workspace</div>
            <div className="s2-brand-sub">AI-SDLC Decision Control</div>
          </div>
        </div>

        <nav className="s2-nav-group" aria-label="AllWill primary navigation">
          <button
            type="button"
            className="s2-nav-btn primary-cta"
            data-testid="s2-nav-new-plan"
            onClick={() => {
              setActivePlan(null);
              onSelectView('new-plan');
            }}
          >
            <span>New Plan</span>
          </button>
          <button
            type="button"
            className={`s2-nav-btn ${activeView === 'board' ? 'active' : ''}`}
            data-testid="s2-nav-projects"
            onClick={() => onSelectView('board')}
          >
            <span>Projects</span>
          </button>
          <button
            type="button"
            className={`s2-nav-btn ${activeView === 'to-answer' ? 'active' : ''}`}
            data-testid="s2-nav-to-answer"
            onClick={() => onSelectView('to-answer')}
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
            onClick={() => onSelectView('quick-chat')}
          >
            <span>Quick Chat</span>
          </button>
          <button
            type="button"
            className={`s2-nav-btn ${activeView === 'plans' ? 'active' : ''}`}
            data-testid="s2-nav-plans"
            onClick={() => onSelectView('plans')}
          >
            <span>Plans</span>
            {plans.length > 0 ? <span className="s2-count-pill">{plans.length}</span> : null}
          </button>
        </nav>

        <div className="s2-divider" />

        <nav className="s2-nav-group" aria-label="主要功能導覽">
          <div className="s2-nav-group-label">Control Plane</div>
          <button
            type="button"
            className={`s2-nav-btn ${activeView === 'board' ? 'active' : ''}`}
            data-testid="nav-board"
            onClick={() => onSelectView('board')}
          >
            決策圖譜與承諾
          </button>
          <button
            type="button"
            className={`s2-nav-btn ${activeView === 'gates' ? 'active' : ''}`}
            data-testid="nav-gates"
            onClick={() => onSelectView('gates')}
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
      </aside>

      <div className="s2-content-col">
        <header className="s2-topbar">
          <div className="user-pill" data-testid="current-user-info">
            <strong>{user.display_name}</strong>
            <span className="mono">{user.user_id}</span>
            <span className="badge">{user.roles.join(', ')}</span>
            <span className="mono">BU: {user.bu_ids.join(', ') || 'none'}</span>
          </div>

          <div className="topbar-controls">
            <select
              aria-label="切換事業部"
              data-testid="bu-selector"
              className="select"
              style={{ width: 'auto' }}
              value={activeBuId}
              onChange={(e) => onSelectBu(e.target.value)}
            >
              {businessUnits.length === 0 ? (
                <option value="">無授權 BU</option>
              ) : (
                businessUnits.map((item) => (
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
              onClick={onLogout}
            >
              登出
            </button>
          </div>
        </header>

        <main className="s2-main">
          <ProblemAlert error={error} />

          {activeView === 'board' ? (
            <>
              {!isPlatformAdmin ? (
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
                    loading={loading}
                    onStartNewPlan={() => {
                      setActivePlan(null);
                      onSelectView('new-plan');
                    }}
                  />
                  <OpsFeedbackPanel
                    key={`ops-panel:${activeBuId}:${sessionEpoch}`}
                    buId={activeBuId}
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
              ) : null}
              {stage1BoardSlot}
            </>
          ) : null}

          {activeView === 'new-plan' ? (
            <PlanWorkbench
              key={`${user.user_id}:${activeBuId}:${sessionEpoch}:${activePlan?.plan_id || 'new'}`}
              buId={activeBuId}
              user={user}
              initialPlan={activePlan}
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
            />
          ) : null}

          {activeView === 'plans' ? (
            <PlansListView
              key={`plans-list:${activeBuId}:${sessionEpoch}`}
              buId={activeBuId}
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
            <QuickChatView key={`quick-chat:${activeBuId}:${sessionEpoch}`} buId={activeBuId} />
          ) : null}

          {stage1TabSlot}
        </main>
      </div>
    </div>
  );
}
