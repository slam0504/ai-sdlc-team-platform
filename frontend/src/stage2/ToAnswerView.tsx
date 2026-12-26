import { useState } from 'react';
import type { GateDecision } from '../types/api';
import type { InlineGateItem, PendingQuestionSummary } from './api';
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
            <h2 className="s2-section-title">Pending Plan Questions ({pendingQuestions.length})</h2>
            <div className="s2-muted">Clarification items awaiting role input in {buId}</div>
          </div>
        </div>

        {loading && pendingQuestions.length === 0 ? (
          <div className="s2-muted">Loading pending questions...</div>
        ) : pendingQuestions.length === 0 ? (
          <div className="s2-muted">No open interview questions in this business unit.</div>
        ) : (
          <div className="card-list">
            {pendingQuestions.map((q) => (
              <article key={`${q.plan_id}-${q.question_id}`} className="s2-card-elevated">
                <div className="s2-section-header" style={{ marginBottom: 6 }}>
                  <div className="item-meta">
                    <span className="badge">{q.plan_layer}</span>
                    {q.target_role ? <span className="badge">Role: {q.target_role}</span> : null}
                    <strong>{q.plan_title}</strong>
                  </div>
                  <button
                    type="button"
                    className="btn btn-primary btn-sm"
                    data-testid={`s2-open-question-plan-${q.plan_id}-${q.question_id}`}
                    onClick={() => onOpenPlanById(q.plan_id)}
                  >
                    Answer in workbench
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
            <h2 className="s2-section-title">Inline Gate Approvals ({pendingGates.length})</h2>
            <div className="s2-muted">
              Sign off high-risk decisions directly with automatic If-Match and SoD checks
            </div>
          </div>
        </div>

        {loading && displayedGates.length === 0 ? (
          <div className="s2-muted">Loading pending gates...</div>
        ) : displayedGates.length === 0 ? (
          <div className="s2-muted">No pending gates in {buId}.</div>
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
