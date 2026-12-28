import type { PlanDetail, WorkspacePlanSummaryItem } from './api';
import { humanizeDelegationStatus, humanizeLayer, humanizePlanStatus } from './humanize';

interface PlansListViewProps {
  buId: string;
  buName?: string;
  plans: PlanDetail[];
  planSummaries?: WorkspacePlanSummaryItem[];
  loading: boolean;
  onCreateNew: () => void;
  onOpenPlan: (plan: PlanDetail) => void;
}

export function PlansListView({
  buId,
  buName,
  plans,
  planSummaries = [],
  loading,
  onCreateNew,
  onOpenPlan,
}: PlansListViewProps) {
  const summaryByPlanId = new Map(planSummaries.map((s) => [s.plan_id, s]));
  return (
    <section className="s2-card" data-testid="s2-plans-list-view">
      <div className="s2-section-header">
        <div>
          <h2 className="s2-section-title">所有計畫 ({plans.length})</h2>
          <div className="s2-muted">
            {buName || buId || '目前事業部'} 內的討論釐清進度、草案與待審查狀態
          </div>
        </div>
        <button type="button" className="btn btn-primary btn-sm" onClick={onCreateNew}>
          New Plan
        </button>
      </div>

      {loading && plans.length === 0 ? (
        <div className="s2-muted">載入計畫清單中...</div>
      ) : plans.length === 0 ? (
        <div className="s2-muted">
          尚未建立任何計畫。請點擊「New Plan」或從「Projects」營運週報回饋直接啟動。
        </div>
      ) : (
        <div className="card-list">
          {plans.map((p) => {
            const pendingCount = p.questions.filter((q) => q.status === 'pending').length;
            const answeredCount = p.questions.filter((q) => q.status === 'answered').length;
            const skippedCount = p.questions.filter((q) => q.status === 'skipped').length;
            const resolvedCount = answeredCount + skippedCount;
            const rawPct =
              p.questions.length > 0
                ? Math.round((resolvedCount / p.questions.length) * 100)
                : p.status === 'applied' || p.status === 'ready'
                  ? 100
                  : 0;
            const pct = p.status === 'clarifying' && rawPct >= 100 ? 90 : rawPct;
            const summary = summaryByPlanId.get(p.plan_id);
            const pendingGateCount = summary?.pending_gate_count ?? 0;
            const delStatus = summary?.delegation_status ?? 'none';
            const delCompleted = summary?.delegation_completed_nodes ?? 0;
            const delTotal = summary?.delegation_total_nodes ?? 0;
            const delSyncDegraded = summary?.delegation_sync_degraded ?? false;
            const delBadgeCls =
              delStatus === 'delivered'
                ? 'badge s2-badge-new'
                : delStatus === 'stale'
                  ? 'badge s2-badge-stale'
                  : delStatus === 'revoked'
                    ? 'badge s2-badge-unchanged'
                    : 'badge';
            const statusCls =
              p.status === 'applied'
                ? 'badge s2-badge-new'
                : p.status === 'ready'
                  ? 'badge'
                  : 'badge s2-badge-stale';
            const dotCls =
              p.status === 'applied'
                ? 'active'
                : p.status === 'ready'
                  ? 'ready'
                  : 'warn';

            return (
              <article
                key={p.plan_id}
                className="s2-card-elevated"
                data-testid={`s2-plan-row-${p.plan_id}`}
              >
                <div className="s2-section-header" style={{ marginBottom: 8 }}>
                  <div style={{ minWidth: 0 }}>
                    <div className="s2-plan-title-row">
                      <span className={`s2-status-dot ${dotCls}`} aria-hidden="true" />
                      <span style={{ fontWeight: 600 }}>{p.title}</span>
                    </div>
                    <div className="s2-muted" style={{ marginTop: 2 }}>
                      {p.goal}
                    </div>
                  </div>
                  <button
                    type="button"
                    className="btn btn-sm"
                    data-testid={`s2-open-plan-${p.plan_id}`}
                    onClick={() => onOpenPlan(p)}
                  >
                    進入工作台
                  </button>
                </div>

                <div className="s2-progress-track" aria-hidden="true">
                  <div className="s2-progress-fill" style={{ width: `${pct}%` }} />
                </div>

                <div className="item-meta" style={{ marginTop: 8 }}>
                  <span className={statusCls}>{humanizePlanStatus(p.status)}</span>
                  <span className="badge">{humanizeLayer(p.layer)}</span>
                  <span className="s2-muted">
                    問卷進度：已答 {answeredCount}
                    {skippedCount > 0 ? ` · 已略過 ${skippedCount}` : ''} / 共 {p.questions.length}{' '}
                    題（
                    {pendingCount === 0 && p.status === 'clarifying'
                      ? '待確認推進'
                      : `尚餘 ${pendingCount} 題`}
                    ）
                  </span>
                  <span className="s2-muted">提案項目 {p.node_drafts.length} 筆</span>
                  <span
                    className={pendingGateCount > 0 ? 'badge s2-badge-stale' : 's2-muted'}
                    data-testid={`plan-pending-gates-${p.plan_id}`}
                  >
                    Pending gates: {pendingGateCount}
                  </span>
                  {delStatus && delStatus !== 'none' ? (
                    <span
                      className={delBadgeCls}
                      data-testid={`plan-delegation-status-${p.plan_id}`}
                    >
                      {humanizeDelegationStatus(delStatus, delCompleted, delTotal)}
                    </span>
                  ) : null}
                  {delSyncDegraded ? (
                    <span
                      className="badge s2-badge-stale"
                      data-testid={`plan-delegation-degraded-${p.plan_id}`}
                    >
                      同步異常
                    </span>
                  ) : null}
                </div>
              </article>
            );
          })}
        </div>
      )}
    </section>
  );
}
