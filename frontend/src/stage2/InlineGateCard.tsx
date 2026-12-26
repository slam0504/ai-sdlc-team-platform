import { useState } from 'react';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type { GateDecision } from '../types/api';
import { stage2Api, type InlineGateItem } from './api';
import {
  humanizeError,
  humanizeGateId,
  humanizeGateState,
  humanizeRoles,
  humanizeSodNotice,
} from './humanize';

export function HumanizedErrorBanner({
  error,
  testId = 'error-alert',
}: {
  error: unknown;
  testId?: string;
}) {
  if (!error) return null;
  const info = humanizeError(error);
  return (
    <div className="s2-drawer-alert-human" role="alert" data-testid={testId}>
      <strong>{info.title}</strong>
      <div>{info.message}</div>
      <div className="s2-muted" style={{ color: '#FECACA' }}>
        {info.nextStep}
      </div>
    </div>
  );
}

interface InlineGateCardProps {
  buId: string;
  gate: InlineGateItem;
  onDecided: (updated: GateDecision) => Promise<void>;
  onSelectTarget?: (nodeId: string) => void;
}

export function InlineGateCard({
  buId,
  gate,
  onDecided,
  onSelectTarget,
}: InlineGateCardProps) {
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

  const sodNotice = humanizeSodNotice(gate.sod_blocked_reason, gate.missing_roles);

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
      <div className="item-meta" style={{ justifyContent: 'space-between' }}>
        <div className="item-meta">
          <span className="badge">{humanizeGateId(gate.gate_id)}</span>
          <span className={stateBadgeClass} data-testid={`inline-gate-state-${gate.gate_decision_id}`}>
            {humanizeGateState(currentState)}
          </span>
        </div>
        {onSelectTarget && gate.target_aggregate_id ? (
          <button
            type="button"
            className="btn btn-sm"
            data-testid={`inline-gate-inspect-${gate.gate_decision_id}`}
            onClick={() => onSelectTarget(gate.target_aggregate_id)}
          >
            檢視節點與討論
          </button>
        ) : null}
      </div>

      <div className="s2-muted">
        審查進度：已獲 <strong>{gate.approvals.length}</strong> / {gate.min_approvers} 位成員核准
        {' · '}目標版本第 {gate.target_aggregate_version} 版
      </div>

      {gate.missing_roles && gate.missing_roles.length > 0 && isPending ? (
        <div
          className="s2-muted"
          data-testid={`inline-gate-missing-roles-${gate.gate_decision_id}`}
        >
          尚待審查角色：<strong>{humanizeRoles(gate.missing_roles)}</strong>
        </div>
      ) : null}

      {gate.sod_blocked_reason && isPending ? (
        <div
          className="s2-sod-notice"
          data-testid={`inline-gate-sod-blocked-${gate.gate_decision_id}`}
        >
          <div>
            <strong>{sodNotice.message}</strong>
          </div>
          <div>{sodNotice.nextStep}</div>
        </div>
      ) : null}

      <HumanizedErrorBanner error={action.error} />

      {isPending ? (
        <div className="row-actions">
          <input
            className="input"
            style={{ flex: '1 1 140px' }}
            placeholder="審查備註（選填）"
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
            核准通過
          </button>
          <button
            type="button"
            className="btn btn-danger btn-sm"
            data-testid={`inline-gate-reject-${gate.gate_decision_id}`}
            disabled={!canApprove || action.loading}
            onClick={() => void handleDecision('reject')}
          >
            退回調整
          </button>
        </div>
      ) : null}
    </article>
  );
}
