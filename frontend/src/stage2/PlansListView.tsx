import type { PlanDetail, WorkspacePlanSummaryItem } from './api';

interface PlansListViewProps {
  buId: string;
  plans: PlanDetail[];
  planSummaries?: WorkspacePlanSummaryItem[];
  loading: boolean;
  onCreateNew: () => void;
  onOpenPlan: (plan: PlanDetail) => void;
}

export function PlansListView({
  buId,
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
          <h2 className="s2-section-title">Plans ({plans.length})</h2>
          <div className="s2-muted">
            Structured clarification plans in {buId || 'current BU'} with progress and pending decisions
          </div>
        </div>
        <button type="button" className="btn btn-primary btn-sm" onClick={onCreateNew}>
          New Plan
        </button>
      </div>

      {loading && plans.length === 0 ? (
        <div className="s2-muted">Loading plans...</div>
      ) : plans.length === 0 ? (
        <div className="s2-muted">No plans created yet. Start from New Plan or Operations feedback.</div>
      ) : (
        <div className="card-list">
          {plans.map((p) => {
            const pendingCount = p.questions.filter((q) => q.status !== 'answered').length;
            const answeredCount = p.questions.length - pendingCount;
            const pendingGateCount = summaryByPlanId.get(p.plan_id)?.pending_gate_count ?? 0;
            const statusCls =
              p.status === 'applied'
                ? 'badge s2-badge-new'
                : p.status === 'ready'
                  ? 'badge'
                  : 'badge s2-badge-stale';
            return (
              <article
                key={p.plan_id}
                className="s2-card-elevated"
                data-testid={`s2-plan-row-${p.plan_id}`}
              >
                <div className="s2-section-header" style={{ marginBottom: 6 }}>
                  <div>
                    <div style={{ fontWeight: 600 }}>{p.title}</div>
                    <div className="s2-muted">{p.goal}</div>
                  </div>
                  <button
                    type="button"
                    className="btn btn-sm"
                    data-testid={`s2-open-plan-${p.plan_id}`}
                    onClick={() => onOpenPlan(p)}
                  >
                    Open workbench
                  </button>
                </div>
                <div className="item-meta">
                  <span className={statusCls}>{p.status}</span>
                  <span className="badge">Layer: {p.layer}</span>
                  <span className="badge">{p.visibility_group}</span>
                  <span className="s2-muted">
                    Questions: {answeredCount}/{p.questions.length} answered ({pendingCount} open)
                  </span>
                  <span className="s2-muted">Drafts: {p.node_drafts.length}</span>
                  <span className="s2-muted" data-testid={`plan-pending-gates-${p.plan_id}`}>
                    Pending gates: {pendingGateCount}
                  </span>
                </div>
              </article>
            );
          })}
        </div>
      )}
    </section>
  );
}
