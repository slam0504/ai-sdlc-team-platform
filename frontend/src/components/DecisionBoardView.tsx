import { useState } from 'react';
import { apiClient } from '../api/client';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type { DecisionNode, ImpactEdge, UserInfo } from '../types/api';
import { CreateEdgeForm } from './CreateEdgeForm';
import { CreateNodeForm, type CreateNodePayload } from './CreateNodeForm';
import { NodeList } from './NodeList';
import { ProblemAlert } from './ProblemAlert';

interface DecisionBoardViewProps {
  buId: string;
  user: UserInfo;
  nodes: DecisionNode[];
  edges: ImpactEdge[];
  loading: boolean;
  onRefresh: () => Promise<void>;
  onGoToHandoff: (nodeId: string) => void;
}

export function DecisionBoardView({
  buId,
  user,
  nodes,
  edges,
  loading,
  onRefresh,
  onGoToHandoff,
}: DecisionBoardViewProps) {
  const [successMsg, setSuccessMsg] = useState('');
  const action = useAbortableAction();

  const isReadOnlyUser =
    user.roles.includes('auditor') ||
    user.roles.includes('platform_admin') ||
    Boolean(user.is_agent);
  const isSeller = !isReadOnlyUser && user.roles.includes('seller');

  async function handleCreateNode(payload: CreateNodePayload, onResetForm: () => void) {
    if (!buId) return;
    setSuccessMsg('');
    await action.run(async ({ signal, isCurrent }) => {
      const created = await apiClient.createDecisionNode(buId, payload, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      onResetForm();
      setSuccessMsg(`已建立節點 ${created.node_id}（v${created.aggregate_version}）`);
      await onRefresh();
    });
  }

  async function handleConfirmNode(node: DecisionNode) {
    setSuccessMsg('');
    await action.run(async ({ signal, isCurrent }) => {
      const updated = await apiClient.confirmDecisionNode(
        buId,
        node.node_id,
        node.aggregate_version,
        'Web control plane seller confirmation',
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      setSuccessMsg(`節點 ${updated.node_id} 已確認生效（v${updated.aggregate_version}）`);
      await onRefresh();
    });
  }

  async function handleCreateEdge(payload: {
    source_node_id: string;
    target_node_id: string;
    edge_type: string;
  }) {
    if (!buId) return;
    setSuccessMsg('');
    await action.run(async ({ signal, isCurrent }) => {
      const created = await apiClient.createImpactEdge(buId, payload, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      setSuccessMsg(`已建立關聯邊 ${created.edge_id}（${created.edge_type}）`);
      await onRefresh();
    });
  }

  return (
    <div className="form-stack">
      <ProblemAlert error={action.error} />
      {successMsg ? <div className="alert alert-ok">{successMsg}</div> : null}

      <div className="grid-2">
        <div className="form-stack">
          {isReadOnlyUser ? (
            <section className="panel" data-testid="board-readonly-notice">
              <div className="panel-header">
                <h2 className="panel-title">唯讀檢視模式</h2>
              </div>
              <div className="alert alert-warn">
                目前登入角色（{user.roles.join(', ')}）僅具唯讀權限，不可建立決策節點、建立關聯邊或變更節點狀態。
              </div>
            </section>
          ) : (
            <>
              <CreateNodeForm buId={buId} submitting={action.loading} onCreateNode={handleCreateNode} />
              <CreateEdgeForm
                buId={buId}
                nodes={nodes}
                submitting={action.loading}
                onCreateEdge={handleCreateEdge}
              />
            </>
          )}
        </div>

        <div className="form-stack">
          <NodeList
            nodes={nodes}
            isSeller={isSeller}
            loading={loading}
            submitting={action.loading}
            onRefresh={onRefresh}
            onConfirmNode={handleConfirmNode}
            onGoToHandoff={onGoToHandoff}
          />

          <section className="panel">
            <div className="panel-header">
              <h2 className="panel-title">影響關聯邊（{edges.length}）</h2>
            </div>
            {edges.length === 0 ? (
              <div className="brand-subtitle">尚無關聯邊。</div>
            ) : (
              <table className="data-table">
                <thead>
                  <tr>
                    <th>Edge ID</th>
                    <th>來源</th>
                    <th>類型</th>
                    <th>目標</th>
                  </tr>
                </thead>
                <tbody>
                  {edges.map((edge) => (
                    <tr key={edge.edge_id}>
                      <td className="mono">{edge.edge_id}</td>
                      <td className="mono">{edge.source_node_id}</td>
                      <td>
                        <span className="badge">{edge.edge_type}</span>
                      </td>
                      <td className="mono">{edge.target_node_id}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </section>
        </div>
      </div>
    </div>
  );
}
