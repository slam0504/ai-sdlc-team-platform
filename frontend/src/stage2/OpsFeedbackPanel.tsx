import { useState } from 'react';
import { ProblemAlert } from '../components/ProblemAlert';
import { useAbortableAction } from '../hooks/useAbortableAction';
import { stage2Api, type OpsWeeklyReport, type PlanDetail } from './api';

interface OpsFeedbackPanelProps {
  buId: string;
  buName?: string;
  reports: OpsWeeklyReport[];
  loading: boolean;
  canWrite: boolean;
  onPlanStarted: (plan: PlanDetail) => void;
}

const SEVERITY_LABELS: Record<string, string> = {
  critical: '緊急優先',
  high: '高度優先',
  medium: '一般關注',
  low: '觀察追蹤',
};

const FEEDBACK_STATUS_LABELS: Record<string, string> = {
  open: '待處理',
  planned: '已納入計畫',
  resolved: '已結案',
};

export function OpsFeedbackPanel({
  buId,
  buName,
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
          <h2 className="s2-section-title">營運週報與市場回饋</h2>
          <div className="s2-muted">
            將第一線營運指標波動與客戶回饋，直接轉化為可追蹤的討論計畫
          </div>
        </div>
      </div>

      <ProblemAlert error={action.error} />

      {loading && reports.length === 0 ? (
        <div className="s2-muted">正在載入營運週報與市場脈動...</div>
      ) : reports.length === 0 ? (
        <div className="s2-muted">
          {buName || '目前事業部'} 尚未發佈營運週報。
        </div>
      ) : (
        <div className="form-stack">
          {reports.map((rep) => (
            <div
              key={rep.report_id}
              className="s2-card-elevated"
              data-testid={`s2-ops-report-${rep.report_id}`}
            >
              <div className="item-meta" style={{ marginBottom: 6 }}>
                <span className="s2-status-dot warn" aria-hidden="true" />
                <strong style={{ color: 'var(--ink)' }}>{rep.title}</strong>
                {rep.week_start ? (
                  <span className="s2-muted">週期：{rep.week_start}</span>
                ) : null}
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
                      <span style={{ color: '#FBBF24', fontWeight: 600 }}>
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
                        <span className={sevCls}>
                          {SEVERITY_LABELS[item.severity] || item.severity}
                        </span>
                        <span className="badge">
                          {FEEDBACK_STATUS_LABELS[item.status] || item.status}
                        </span>
                        {item.source ? <span className="s2-muted">{item.source}</span> : null}
                      </div>
                      <div style={{ fontWeight: 600, marginTop: 6 }}>{item.title}</div>
                      <div className="s2-muted" style={{ marginTop: 4 }}>
                        {item.summary}
                      </div>
                      {item.metric_delta ? (
                        <div style={{ marginTop: 6, color: '#FBBF24', fontSize: 12.5 }}>
                          指標影響：{item.metric_delta}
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
                            ? '正在建立計畫...'
                            : '從週報啟動計畫'}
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
