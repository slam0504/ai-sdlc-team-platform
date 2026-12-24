import type { DecisionNode } from '../types/api';

interface NodeListProps {
  nodes: DecisionNode[];
  isSeller: boolean;
  loading: boolean;
  submitting: boolean;
  onRefresh: () => Promise<void>;
  onConfirmNode: (node: DecisionNode) => Promise<void>;
  onGoToHandoff: (nodeId: string) => void;
}

function stateBadgeClass(state: string): string {
  if (state === 'Active') return 'badge badge-ok';
  if (state === 'Stale' || state === 'LikelyOverturned') return 'badge badge-warn';
  if (state === 'Dropped' || state === 'Superseded') return 'badge badge-err';
  return 'badge';
}

export function NodeList({
  nodes,
  isSeller,
  loading,
  submitting,
  onRefresh,
  onConfirmNode,
  onGoToHandoff,
}: NodeListProps) {
  return (
    <section className="panel">
      <div className="panel-header">
        <h2 className="panel-title">決策節點清單（{nodes.length}）</h2>
        <button type="button" className="btn btn-sm" onClick={() => void onRefresh()} disabled={loading}>
          重新整理
        </button>
      </div>
      <div className="card-list" data-testid="node-list">
        {nodes.length === 0 ? (
          <div className="brand-subtitle">此事業部尚無決策節點。</div>
        ) : (
          nodes.map((node) => (
            <article key={node.node_id} className="item-card" data-testid={`node-card-${node.node_id}`}>
              <div className="item-meta">
                <span className="mono">{node.node_id}</span>
                <span className="badge">{node.node_type}</span>
                <span className={stateBadgeClass(node.lifecycle_state)}>{node.lifecycle_state}</span>
                <span className="badge">risk: {node.risk_tier}</span>
                <span className="mono">v{node.aggregate_version}</span>
                {node.visibility_group ? <span className="badge">{node.visibility_group}</span> : null}
              </div>
              <strong>{node.title}</strong>
              <div>{node.summary}</div>
              {node.stale_reason ? (
                <div className="alert alert-warn">Stale 原因：{node.stale_reason}</div>
              ) : null}
              {node.rules && node.rules.length > 0 ? (
                <div className="brand-subtitle">規則：{node.rules.join('；')}</div>
              ) : null}
              <div className="row-actions">
                {isSeller && node.risk_tier === 'low' && node.lifecycle_state === 'Proposed' ? (
                  <button
                    type="button"
                    className="btn btn-ok btn-sm"
                    data-testid={`confirm-node-${node.node_id}`}
                    disabled={submitting}
                    onClick={() => void onConfirmNode(node)}
                  >
                    確認生效
                  </button>
                ) : null}
                <button
                  type="button"
                  className="btn btn-sm"
                  data-testid={`handoff-node-${node.node_id}`}
                  onClick={() => onGoToHandoff(node.node_id)}
                >
                  前往交接包
                </button>
              </div>
            </article>
          ))
        )}
      </div>
    </section>
  );
}
