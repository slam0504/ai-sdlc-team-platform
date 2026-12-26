import { useState } from 'react';
import type { GateDecision } from '../types/api';
import type { InlineGateItem, PendingQuestionSummary } from './api';
import { humanizeLayer, humanizeRole } from './humanize';
import { InlineGateCard } from './InlineGateCard';

interface ToAnswerViewProps {
  buId: string;
  pendingQuestions: PendingQuestionSummary[];
  pendingGates: InlineGateItem[];
  loading: boolean;
  onOpenPlanById: (planId: string) => void;
  onGateDecided: () => Promise<void>;
}

export function ToAnswerView({
  buId,
  pendingQuestions,
  pendingGates,
  loading,
  onOpenPlanById,
  onGateDecided,
}: ToAnswerViewProps) {
  const [recentDecided, setRecentDecided] = useState<InlineGateItem[]>([]);

  const displayedGates: InlineGateItem[] = [
    ...pendingGates,
    ...recentDecided.filter(
      (decided) => !pendingGates.some((p) => p.gate_decision_id === decided.gate_decision_id),
    ),
  ];

  async function handleGateDecided(original: InlineGateItem, updated: GateDecision) {
    setRecentDecided((prev) => [
      {
        ...original,
        ...updated,
        can_current_user_approve: false,
        missing_roles: [],
        sod_blocked_reason: undefined,
      },
      ...prev.filter((g) => g.gate_decision_id !== original.gate_decision_id),
    ]);
    await onGateDecided();
  }

  return (
    <div className="form-stack" data-testid="s2-to-answer-view">
      <section className="s2-card" data-testid="s2-to-answer-questions">
        <div className="s2-section-header">
          <div>
            <h2 className="s2-section-title">待回答釐清問題 ({pendingQuestions.length})</h2>
            <div className="s2-muted">等待團隊角色補充確認的規劃問題</div>
          </div>
        </div>

        {loading && pendingQuestions.length === 0 ? (
          <div className="s2-muted">正在載入待回答問題...</div>
        ) : pendingQuestions.length === 0 ? (
          <div className="s2-muted">目前沒有等待回答的問題。</div>
        ) : (
          <div className="card-list">
            {pendingQuestions.map((q) => (
              <article key={`${q.plan_id}-${q.question_id}`} className="s2-card-elevated">
                <div className="s2-section-header" style={{ marginBottom: 6 }}>
                  <div className="item-meta">
                    <span className="badge">{humanizeLayer(q.plan_layer)}</span>
                    {q.target_role ? (
                      <span className="badge">建議回答：{humanizeRole(q.target_role)}</span>
                    ) : null}
                    <strong>{q.plan_title}</strong>
                  </div>
                  <button
                    type="button"
                    className="btn btn-primary btn-sm"
                    data-testid={`s2-open-question-plan-${q.plan_id}-${q.question_id}`}
                    onClick={() => onOpenPlanById(q.plan_id)}
                  >
                    前往回答
                  </button>
                </div>
                <div>{q.prompt}</div>
              </article>
            ))}
          </div>
        )}
      </section>

      <section className="s2-card" data-testid="s2-to-answer-gates">
        <div className="s2-section-header">
          <div>
            <h2 className="s2-section-title">待審查簽核項目 ({pendingGates.length})</h2>
            <div className="s2-muted">
              高風險決策會依職責分離（SoD）規範交由其他角色審查簽核，確保提案者不自審
            </div>
          </div>
        </div>

        {loading && displayedGates.length === 0 ? (
          <div className="s2-muted">正在載入待審查項目...</div>
        ) : displayedGates.length === 0 ? (
          <div className="s2-muted">目前沒有待簽核的高風險項目。</div>
        ) : (
          <div className="card-list">
            {displayedGates.map((gate) => (
              <InlineGateCard
                key={gate.gate_decision_id}
                buId={buId}
                gate={gate}
                onDecided={(updated) => handleGateDecided(gate, updated)}
              />
            ))}
          </div>
        )}
      </section>
    </div>
  );
}
