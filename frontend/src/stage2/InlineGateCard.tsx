import { useState } from 'react';
import { useAbortableAction } from '../hooks/useAbortableAction';
import { ProblemAlert } from '../components/ProblemAlert';
import type { GateDecision } from '../types/api';
import { stage2Api, type InlineGateItem } from './api';

interface InlineGateCardProps {
  buId: string;
  gate: InlineGateItem;
  onDecided: (updated: GateDecision) => Promise<void>;
}

export function InlineGateCard({ buId, gate, onDecided }: InlineGateCardProps) {
  const [note, setNote] = useState('');
  const [localState, setLocalState] = useState(gate.state);
  const action = useAbortableAction();

  const currentState = gate.state !== 'pending' ? gate.state : localState;
  const isPending = currentState === 'pending';
  const canApprove = isPending && gate.can_current_user_approve;

  const stateBadgeClass =
    currentState === 'active'
      ? 'badge s2-badge-new'
      : currentState === 'rejected' || currentState === 'expired'
        ? 'badge badge-err'
        : 'badge s2-badge-stale';

  async function handleDecision(decision: 'approve' | 'reject') {
    if (!canApprove) return;
    await action.run(async ({ signal, isCurrent }) => {
      const updated = await stage2Api.decideInlineGate(buId, gate, decision, note, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      setLocalState(updated.state);
      setNote('');
      await onDecided(updated);
    });
  }

  return (
    <article
      className="s2-inline-gate"
      data-testid={`inline-gate-card-${gate.gate_decision_id}`}
      data-gate-decision-id={gate.gate_decision_id}
    >
      <div className="item-meta">
        <span className="badge">{gate.gate_id}</span>
        <span className={stateBadgeClass} data-testid={`inline-gate-state-${gate.gate_decision_id}`}>
          {currentState}
        </span>
        <span className="mono">{gate.gate_decision_id}</span>
      </div>

      <div className="s2-muted">
        Target: <span className="mono">{gate.target_aggregate_id}</span> (v{gate.target_aggregate_version})
        {' · '}Author: <span className="mono">{gate.author_user_id}</span>
        {' · '}Approvals: <strong>{gate.approvals.length}/{gate.min_approvers}</strong>
      </div>

      {gate.missing_roles && gate.missing_roles.length > 0 && isPending ? (
        <div
          className="s2-muted"
          data-testid={`inline-gate-missing-roles-${gate.gate_decision_id}`}
        >
          Missing roles: <strong>{gate.missing_roles.join(', ')}</strong>
        </div>
      ) : null}

      {gate.sod_blocked_reason && isPending ? (
        <div
          className="s2-sod-notice"
          data-testid={`inline-gate-sod-blocked-${gate.gate_decision_id}`}
        >
          {gate.sod_blocked_reason}
        </div>
      ) : null}

      <ProblemAlert error={action.error} />

      {isPending ? (
        <div className="row-actions">
          <input
            className="input"
            style={{ flex: '1 1 140px' }}
            placeholder="Decision note (optional)"
            value={note}
            disabled={!canApprove || action.loading}
            onChange={(e) => setNote(e.target.value)}
          />
          <button
            type="button"
            className="btn btn-ok btn-sm"
            data-testid={`inline-gate-approve-${gate.gate_decision_id}`}
            disabled={!canApprove || action.loading}
            onClick={() => void handleDecision('approve')}
          >
            Approve
          </button>
          <button
            type="button"
            className="btn btn-danger btn-sm"
            data-testid={`inline-gate-reject-${gate.gate_decision_id}`}
            disabled={!canApprove || action.loading}
            onClick={() => void handleDecision('reject')}
          >
            Reject
          </button>
        </div>
      ) : null}
    </article>
  );
}
