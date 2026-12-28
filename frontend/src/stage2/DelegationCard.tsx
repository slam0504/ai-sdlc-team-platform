import { useCallback, useEffect, useRef, useState } from 'react';
import { isAbortError } from '../api/client';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type {
  DelegationEligibilityResponse,
  PlanDelegationRecord,
  PlanHandoffPackage,
  UserInfo,
} from '../types/api';
import { stage2Api, type PlanDetail } from './api';
import {
  humanizeDelegationStatus,
  humanizeEligibilityReason,
} from './humanize';
import { HumanizedErrorBanner } from './InlineGateCard';

interface DelegationCardProps {
  buId: string;
  plan: PlanDetail;
  user: UserInfo;
  refreshTick?: number;
  onNavigateToAgentSettings?: () => void;
  onDelegationChanged?: () => Promise<void> | void;
}

function isDelegationNewer(a: PlanDelegationRecord, b: PlanDelegationRecord): boolean {
  if (a.updated_at !== b.updated_at) return a.updated_at > b.updated_at;
  if (a.delegated_at !== b.delegated_at) return a.delegated_at > b.delegated_at;
  return a.delegation_id > b.delegation_id;
}

function selectPrimaryDelegation(
  items: PlanDelegationRecord[],
  fallback: PlanDelegationRecord | null,
): PlanDelegationRecord | null {
  const candidates = items.length > 0 ? items : fallback ? [fallback] : [];
  let bestNonTerminal: PlanDelegationRecord | null = null;
  let bestDelivered: PlanDelegationRecord | null = null;
  let bestOther: PlanDelegationRecord | null = null;

  for (const d of candidates) {
    if (d.status !== 'delivered' && d.status !== 'revoked') {
      if (!bestNonTerminal || isDelegationNewer(d, bestNonTerminal)) {
        bestNonTerminal = d;
      }
      continue;
    }
    if (d.status === 'delivered') {
      if (!bestDelivered || isDelegationNewer(d, bestDelivered)) {
        bestDelivered = d;
      }
      continue;
    }
    if (!bestOther || isDelegationNewer(d, bestOther)) {
      bestOther = d;
    }
  }

  return bestNonTerminal || bestDelivered || bestOther;
}

function delegationBadgeClass(status: string): string {
  switch (status) {
    case 'delivered':
      return 'badge s2-badge-new';
    case 'stale':
      return 'badge s2-badge-stale';
    case 'revoked':
      return 'badge s2-badge-unchanged';
    default:
      return 'badge';
  }
}

/**
 * Displays Plan-level personal Coding Agent delegation status, onboarding guidance,
 * eligibility blockers, and plaintext-PAT-free MCP handoff configuration.
 */
export function DelegationCard({
  buId,
  plan,
  user,
  refreshTick = 0,
  onNavigateToAgentSettings,
  onDelegationChanged,
}: DelegationCardProps) {
  const [eligibility, setEligibility] = useState<DelegationEligibilityResponse | null>(null);
  const [delegations, setDelegations] = useState<PlanDelegationRecord[]>([]);
  const [listSyncDegraded, setListSyncDegraded] = useState(false);
  const [handoff, setHandoff] = useState<PlanHandoffPackage | null>(null);
  const [copiedCmd, setCopiedCmd] = useState(false);
  const [initialLoading, setInitialLoading] = useState(false);
  const [loadError, setLoadError] = useState<unknown>(null);

  const fetchAbortRef = useRef<AbortController | null>(null);
  const fetchEpochRef = useRef(0);
  const loadedPlanKeyRef = useRef('');
  const createAction = useAbortableAction();

  const planKey = `${user.user_id}:${buId}:${plan.plan_id}`;

  useEffect(() => {
    setHandoff(null);
    setCopiedCmd(false);
    setEligibility(null);
    setDelegations([]);
    setListSyncDegraded(false);
    setLoadError(null);
    loadedPlanKeyRef.current = '';
  }, [planKey]);

  const loadDelegationState = useCallback(
    async (silent: boolean) => {
      if (!buId || !plan.plan_id) return;
      fetchAbortRef.current?.abort();
      const controller = new AbortController();
      fetchAbortRef.current = controller;
      fetchEpochRef.current += 1;
      const reqEpoch = fetchEpochRef.current;
      const expectedKey = planKey;

      const isCurrent = () =>
        !controller.signal.aborted &&
        fetchEpochRef.current === reqEpoch &&
        loadedPlanKeyRef.current !== '__unmounted__' &&
        `${user.user_id}:${buId}:${plan.plan_id}` === expectedKey;

      if (!silent) {
        setInitialLoading(true);
        setLoadError(null);
      }

      try {
        const [eligRes, listRes] = await Promise.all([
          stage2Api.getDelegationEligibility(buId, plan.plan_id, controller.signal),
          stage2Api.listPlanDelegations(buId, plan.plan_id, controller.signal),
        ]);
        if (!isCurrent()) return;
        setEligibility(eligRes);
        setDelegations(listRes.items || []);
        setListSyncDegraded(Boolean(listRes.sync_degraded));
        loadedPlanKeyRef.current = expectedKey;
        if (!silent) {
          setLoadError(null);
        }
      } catch (err) {
        if (isAbortError(err) || !isCurrent()) return;
        if (!silent) {
          setLoadError(err);
        }
      } finally {
        if (fetchAbortRef.current === controller) {
          fetchAbortRef.current = null;
        }
        if (isCurrent() && !silent) {
          setInitialLoading(false);
        }
      }
    },
    [buId, plan.plan_id, planKey, user.user_id],
  );

  useEffect(() => {
    const isSamePlan = loadedPlanKeyRef.current === planKey;
    void loadDelegationState(isSamePlan);
    return () => {
      fetchAbortRef.current?.abort();
      fetchAbortRef.current = null;
    };
  }, [planKey, plan.status, plan.version, refreshTick, loadDelegationState]);

  useEffect(() => {
    return () => {
      loadedPlanKeyRef.current = '__unmounted__';
      fetchEpochRef.current += 1;
      fetchAbortRef.current?.abort();
      fetchAbortRef.current = null;
    };
  }, []);

  async function handleCreateOrRefreshDelegation() {
    if (!buId || !plan.plan_id) return;
    setCopiedCmd(false);
    const res = await createAction.run(async ({ signal, isCurrent }) => {
      const created = await stage2Api.createPlanDelegation(buId, plan.plan_id, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return created;
    });
    if (res.ok) {
      setHandoff(res.data.handoff);
      await loadDelegationState(true);
      await onDelegationChanged?.();
    }
  }

  async function handleCopyCommand() {
    if (!handoff?.command_template) return;
    try {
      await navigator.clipboard.writeText(handoff.command_template);
      setCopiedCmd(true);
    } catch {
      setCopiedCmd(false);
    }
  }

  const primaryDelegation = selectPrimaryDelegation(
    delegations,
    eligibility?.existing_delegation ?? null,
  );
  const hasPriorDelivered =
    delegations.some((d) => d.status === 'delivered') ||
    eligibility?.existing_delegation?.status === 'delivered';
  const hasAnyRecord = delegations.length > 0 || Boolean(eligibility?.existing_delegation);
  const showCoreContent = plan.status === 'applied' || hasAnyRecord;

  if (!showCoreContent) {
    return (
      <section className="s2-card form-stack" data-testid="s2-delegation-card">
        <div className="s2-section-header" style={{ marginBottom: 4 }}>
          <h3 className="s2-section-title">個人 Coding Agent 委派</h3>
          <span className="badge s2-badge-unchanged">尚未套用</span>
        </div>
        <div className="s2-muted" data-testid="s2-delegation-preapply-hint">
          計畫套用至決策圖譜並通過所有審查關卡後，即可委派給您的個人 Coding Agent 進行實作。
        </div>
      </section>
    );
  }

  const needsAgentSetup =
    eligibility !== null && (!eligibility.has_agent_profile || !eligibility.has_active_pat);
  const isActiveInFlight =
    primaryDelegation?.status === 'delegated' || primaryDelegation?.status === 'building';
  const isStale = primaryDelegation?.status === 'stale';
  const canCreateOrRefresh =
    Boolean(eligibility?.eligible) && !isActiveInFlight;
  const syncDegraded =
    listSyncDegraded ||
    Boolean(primaryDelegation?.sync_degraded) ||
    Boolean(primaryDelegation?.sync_error);

  const blockingReasons = (eligibility?.reasons ?? []).filter(
    (r) => !(needsAgentSetup && (r === 'no_agent_profile' || r === 'no_active_pat')),
  );

  return (
    <section className="s2-card form-stack" data-testid="s2-delegation-card">
      <div className="s2-section-header" style={{ marginBottom: 4 }}>
        <div>
          <h3 className="s2-section-title">個人 Coding Agent 委派</h3>
          <div className="s2-muted">
            產生無明文權杖之 MCP 交接設定，讓本機 Agent 主動拉取凍結規格並回報節點進度
          </div>
        </div>
        {primaryDelegation ? (
          <span
            className={delegationBadgeClass(primaryDelegation.status)}
            data-testid="s2-delegation-status"
            data-delegation-status={primaryDelegation.status}
          >
            {humanizeDelegationStatus(
              primaryDelegation.status,
              primaryDelegation.completed_node_ids.length,
              primaryDelegation.applied_node_ids.length,
            )}
          </span>
        ) : null}
      </div>

      <HumanizedErrorBanner error={createAction.error || loadError} />

      {initialLoading && !eligibility && !primaryDelegation ? (
        <div className="s2-muted">正在檢查委派資格與實作進度...</div>
      ) : null}

      {plan.status !== 'applied' &&
      hasPriorDelivered &&
      !eligibility?.reasons.includes('plan_not_applied') ? (
        <div className="s2-sod-notice" data-testid="s2-delegation-prior-delivered-notice">
          <strong>前版已交付（重開規劃中）</strong>：目前保留顯示上一版交付紀錄；新版規格完成釐清並重新套用通過審查後，即可再次建立新版委派。
        </div>
      ) : null}

      {syncDegraded ? (
        <div className="s2-sod-notice" data-testid="s2-delegation-sync-degraded">
          <strong>委派同步狀態異常</strong>：
          {primaryDelegation?.sync_error
            ? ` ${primaryDelegation.sync_error}`
            : ' 讀時對帳暫時無法完成，請稍後重新整理以自動恢復最新進度。'}
        </div>
      ) : null}

      {primaryDelegation ? (
        <div className="s2-card-elevated form-stack" data-testid="s2-delegation-summary">
          <div className="item-meta" style={{ justifyContent: 'space-between' }}>
            <div className="item-meta">
              <span className="badge mono">快照 v{primaryDelegation.snapshot_version}</span>
              <span className="s2-muted" data-testid="s2-delegation-progress">
                節點進度：{primaryDelegation.completed_node_ids.length} /{' '}
                {primaryDelegation.applied_node_ids.length} 已交付
              </span>
            </div>
            <span className="mono s2-muted">{primaryDelegation.delegation_id}</span>
          </div>
          {primaryDelegation.applied_node_ids.length > 0 ? (
            <div className="s2-muted mono" style={{ wordBreak: 'break-all' }}>
              範圍節點：{primaryDelegation.applied_node_ids.join(', ')}
            </div>
          ) : null}
        </div>
      ) : null}

      {plan.status === 'applied' && needsAgentSetup && eligibility ? (
        <div className="s2-human-callout" data-testid="s2-delegation-onboarding">
          <div>
            <strong>首次委派引導：請先完成個人 Agent 銜接設定</strong>
          </div>
          <div className="s2-muted">
            {!eligibility.has_agent_profile ? '・尚未設定個人 Coding Agent 偏好（類型與工作目錄範本）' : ''}
            {!eligibility.has_agent_profile && !eligibility.has_active_pat ? <br /> : null}
            {!eligibility.has_active_pat
              ? '・尚未核發啟用中的個人 PAT 權杖（建議勾選 mcp:read 與 mcp:write）'
              : ''}
          </div>
          {onNavigateToAgentSettings ? (
            <div className="row-actions" style={{ marginTop: 6 }}>
              <button
                type="button"
                className="btn btn-primary btn-sm"
                data-testid="s2-delegation-setup-btn"
                onClick={onNavigateToAgentSettings}
              >
                前往個人 Agent 銜接設定
              </button>
            </div>
          ) : null}
        </div>
      ) : null}

      {eligibility && !eligibility.eligible && blockingReasons.length > 0 ? (
        <div className="s2-sod-notice form-stack" data-testid="s2-delegation-reasons">
          {blockingReasons.map((reason) => (
            <div key={reason}>
              {humanizeEligibilityReason(reason, { hasPriorDelivered })}
            </div>
          ))}
        </div>
      ) : null}

      {canCreateOrRefresh ? (
        <div className="row-actions">
          <button
            type="button"
            className="btn btn-primary btn-sm"
            data-testid="s2-create-delegation-btn"
            disabled={createAction.loading}
            onClick={() => void handleCreateOrRefreshDelegation()}
          >
            {createAction.loading
              ? '正在產生委派交接包...'
              : isStale
                ? '重新同步規格並委派'
                : '委派給個人 Coding Agent'}
          </button>
        </div>
      ) : null}

      {handoff ? (
        <div className="form-stack" data-testid="s2-delegation-handoff">
          <div className="item-meta">
            <span className="badge">{handoff.agent_type}</span>
            <span className="badge mono" data-testid="s2-delegation-config-filename">
              {handoff.config_file_name}
            </span>
            <span className="mono s2-muted">{handoff.mcp_endpoint}</span>
          </div>

          <div className="field">
            <div className="field-label">MCP 設定檔片段（僅含環境變數佔位符）</div>
            <pre className="code-block" data-testid="s2-delegation-config-snippet">
              {handoff.config_snippet}
            </pre>
          </div>

          <div className="field">
            <div className="row-actions" style={{ justifyContent: 'space-between' }}>
              <div className="field-label">啟動指令範本</div>
              <button
                type="button"
                className="btn btn-sm"
                data-testid="s2-copy-delegation-cmd"
                onClick={() => void handleCopyCommand()}
              >
                {copiedCmd ? '已複製啟動指令' : '複製啟動指令'}
              </button>
            </div>
            <pre className="code-block" data-testid="s2-delegation-command-template">
              {handoff.command_template}
            </pre>
          </div>

          {handoff.work_brief ? (
            <details className="s2-drawer-advanced">
              <summary>檢視結構化工作簡報 (Work Brief)</summary>
              <div className="s2-drawer-advanced-body">
                <pre className="code-block" data-testid="s2-delegation-work-brief">
                  {handoff.work_brief}
                </pre>
              </div>
            </details>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
