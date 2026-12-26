import { useState } from 'react';
import { ProblemAlert } from '../components/ProblemAlert';
import { useAbortableAction } from '../hooks/useAbortableAction';
import { stage2Api, type OpsWeeklyReport, type PlanDetail } from './api';

interface OpsFeedbackPanelProps {
  buId: string;
  reports: OpsWeeklyReport[];
  loading: boolean;
  canWrite: boolean;
  onPlanStarted: (plan: PlanDetail) => void;
}

export function OpsFeedbackPanel({
  buId,
  reports,
  loading,
  canWrite,
  onPlanStarted,
}: OpsFeedbackPanelProps) {
  const [startingId, setStartingId] = useState<string | null>(null);
  const action = useAbortableAction();

  async function handleStartPlan(feedbackId: string) {
    if (!buId || !canWrite) return;
    setStartingId(feedbackId);
    const res = await action.run(async ({ signal, isCurrent }) => {
      const created = await stage2Api.startPlanFromFeedback(buId, feedbackId, undefined, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return created;
    });
    setStartingId(null);
    if (res.ok && res.data.bu_id === buId) {
      onPlanStarted(res.data);
    }
  }

  return (
    <section className="s2-card" data-testid="s2-ops-feedback-panel">
      <div className="s2-section-header">
        <div>
          <h2 className="s2-section-title">Operations Weekly Feedback</h2>
          <div className="s2-muted">
            Turn live operational telemetry and customer friction directly into a clarified plan
          </div>
        </div>
      </div>

      <ProblemAlert error={action.error} />

      {loading && reports.length === 0 ? (
        <div className="s2-muted">Loading operations weekly reports...</div>
      ) : reports.length === 0 ? (
        <div className="s2-muted">No weekly operations reports for {buId || 'this BU'} yet.</div>
      ) : (
        <div className="form-stack">
          {reports.map((rep) => (
            <div
              key={rep.report_id}
              className="s2-card-elevated"
              data-testid={`s2-ops-report-${rep.report_id}`}
            >
              <div className="item-meta" style={{ marginBottom: 6 }}>
                <strong style={{ color: 'var(--ink)' }}>{rep.title}</strong>
                <span className="mono">{rep.report_id}</span>
              </div>
              <div className="s2-muted" style={{ marginBottom: 10 }}>
                {rep.summary}
              </div>

              {rep.metrics && rep.metrics.length > 0 ? (
                <div className="s2-metric-strip">
                  {rep.metrics.map((m) => (
                    <div key={m.name} className="s2-metric-chip">
                      <span className="s2-muted">{m.name}</span>
                      <strong>{m.value}</strong>
                      <span className="mono" style={{ color: '#FBBF24' }}>
                        {m.delta}
                      </span>
                    </div>
                  ))}
                </div>
              ) : null}

              <div className="s2-ops-grid">
                {rep.items.map((item) => {
                  const sevCls =
                    item.severity === 'critical' || item.severity === 'high'
                      ? 'badge badge-err'
                      : 'badge s2-badge-stale';
                  return (
                    <article key={item.feedback_id} className="s2-card" style={{ padding: 12 }}>
                      <div className="item-meta">
                        <span className={sevCls}>{item.severity}</span>
                        <span className="badge">{item.status}</span>
                        <span className="mono">{item.feedback_id}</span>
                      </div>
                      <div style={{ fontWeight: 600, marginTop: 6 }}>{item.title}</div>
                      <div className="s2-muted" style={{ marginTop: 4 }}>
                        {item.summary}
                      </div>
                      {item.metric_delta ? (
                        <div className="mono" style={{ marginTop: 6, color: '#FBBF24' }}>
                          Impact: {item.metric_delta}
                        </div>
                      ) : null}
                      <div className="row-actions" style={{ marginTop: 10 }}>
                        <button
                          type="button"
                          className="btn btn-primary btn-sm"
                          data-testid={`s2-start-plan-${item.feedback_id}`}
                          disabled={!canWrite || action.loading}
                          onClick={() => void handleStartPlan(item.feedback_id)}
                        >
                          {startingId === item.feedback_id
                            ? 'Starting plan...'
                            : 'Start plan from report'}
                        </button>
                      </div>
                    </article>
                  );
                })}
              </div>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
