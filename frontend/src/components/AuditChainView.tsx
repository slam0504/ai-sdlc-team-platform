import { useCallback, useEffect, useRef, useState } from 'react';
import { apiClient, isAbortError } from '../api/client';
import type { AuditEventItem, VerifyChainResult } from '../types/api';
import { ProblemAlert } from './ProblemAlert';

interface AuditChainViewProps {
  buId: string;
}

export function AuditChainView({ buId }: AuditChainViewProps) {
  const [chain, setChain] = useState<VerifyChainResult | null>(null);
  const [events, setEvents] = useState<AuditEventItem[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);

  const auditAbortRef = useRef<AbortController | null>(null);
  const auditEpochRef = useRef(0);

  const loadAudit = useCallback(async () => {
    auditAbortRef.current?.abort();
    const controller = new AbortController();
    auditAbortRef.current = controller;
    auditEpochRef.current += 1;
    const reqEpoch = auditEpochRef.current;

    setError(null);
    setLoading(true);
    try {
      const [verifyRes, eventsRes] = await Promise.all([
        apiClient.verifyAuditChain(controller.signal),
        apiClient.listAuditEvents(buId || undefined, 100, controller.signal),
      ]);
      if (controller.signal.aborted || auditEpochRef.current !== reqEpoch) return;
      setChain(verifyRes);
      setEvents(eventsRes.items || []);
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted || auditEpochRef.current !== reqEpoch) return;
      setError(err);
    } finally {
      if (!controller.signal.aborted && auditEpochRef.current === reqEpoch) {
        setLoading(false);
      }
    }
  }, [buId]);

  useEffect(() => {
    void loadAudit();
    return () => {
      auditAbortRef.current?.abort();
    };
  }, [loadAudit]);

  return (
    <div className="form-stack">
      <ProblemAlert error={error} />

      <section className="panel form-stack">
        <div className="panel-header">
          <h2 className="panel-title">Event Store SHA-256 雜湊鏈完整性驗證</h2>
          <button
            type="button"
            className="btn btn-primary"
            data-testid="verify-chain-btn"
            disabled={loading}
            onClick={() => void loadAudit()}
          >
            {loading ? '驗證中...' : '驗證雜湊鏈'}
          </button>
        </div>

        {chain ? (
          <div className="stat-grid">
            <div className="stat-box">
              <div className="stat-label">雜湊鏈狀態</div>
              <div className="stat-value">
                <span
                  data-testid="chain-status-badge"
                  className={chain.valid ? 'badge badge-ok' : 'badge badge-err'}
                >
                  {chain.valid ? 'VALID' : 'INVALID'}
                </span>
              </div>
            </div>
            <div className="stat-box">
              <div className="stat-label">事件總筆數（total_events）</div>
              <div className="stat-value mono" data-testid="chain-total-events">
                {chain.total_events}
              </div>
            </div>
            <div className="stat-box">
              <div className="stat-label">最新序號（last_event_seq）</div>
              <div className="stat-value mono" data-testid="chain-last-seq">
                {chain.last_event_seq}
              </div>
            </div>
            <div className="stat-box">
              <div className="stat-label">最新雜湊（last_hash）</div>
              <div className="stat-value mono" data-testid="chain-last-hash" style={{ fontSize: 11.5 }}>
                {chain.last_hash}
              </div>
            </div>
          </div>
        ) : null}
      </section>

      <section className="panel">
        <div className="panel-header">
          <h3 className="panel-title">稽核事件清單（{events.length}）</h3>
        </div>
        <div style={{ overflowX: 'auto' }}>
          <table className="data-table" data-testid="audit-events-table">
            <thead>
              <tr>
                <th>Seq</th>
                <th>Event Type</th>
                <th>Actor</th>
                <th>Role</th>
                <th>Via</th>
                <th>Owner</th>
                <th>Hash</th>
              </tr>
            </thead>
            <tbody>
              {events.length === 0 ? (
                <tr>
                  <td colSpan={7} className="brand-subtitle">
                    尚無稽核事件紀錄（或此角色無權讀取原始事件）。
                  </td>
                </tr>
              ) : (
                events.map((ev) => (
                  <tr key={ev.event_id}>
                    <td className="mono">{ev.event_seq}</td>
                    <td className="mono">{ev.event_type}</td>
                    <td className="mono">{ev.actor.user_id}</td>
                    <td>
                      <span className="badge">{ev.actor.role}</span>
                    </td>
                    <td>{ev.actor.via}</td>
                    <td className="mono">{ev.actor.owner_user_id || '-'}</td>
                    <td className="mono" style={{ maxWidth: 220, overflowWrap: 'anywhere' }}>
                      {ev.hash}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}
