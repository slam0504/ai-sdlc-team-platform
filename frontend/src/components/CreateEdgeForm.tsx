import { useState, type FormEvent } from 'react';
import { EDGE_TYPES } from '../constants/domain';
import type { DecisionNode } from '../types/api';

interface CreateEdgeFormProps {
  buId: string;
  nodes: DecisionNode[];
  submitting: boolean;
  onCreateEdge: (payload: { source_node_id: string; target_node_id: string; edge_type: string }) => Promise<void>;
}

export function CreateEdgeForm({ buId, nodes, submitting, onCreateEdge }: CreateEdgeFormProps) {
  const [edgeSource, setEdgeSource] = useState('');
  const [edgeTarget, setEdgeTarget] = useState('');
  const [edgeType, setEdgeType] = useState('implements');

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!buId || !edgeSource || !edgeTarget) return;
    await onCreateEdge({
      source_node_id: edgeSource,
      target_node_id: edgeTarget,
      edge_type: edgeType,
    });
  }

  return (
    <section className="panel">
      <div className="panel-header">
        <h2 className="panel-title">建立關聯邊（Impact Edge）</h2>
      </div>
      <form className="form-stack" onSubmit={handleSubmit}>
        <div className="field">
          <label className="field-label" htmlFor="edge-source-select">
            來源節點
          </label>
          <select
            id="edge-source-select"
            className="select"
            value={edgeSource}
            onChange={(e) => setEdgeSource(e.target.value)}
          >
            <option value="">選擇來源節點</option>
            {nodes.map((n) => (
              <option key={n.node_id} value={n.node_id}>
                {n.title} ({n.node_id})
              </option>
            ))}
          </select>
        </div>

        <div className="field">
          <label className="field-label" htmlFor="edge-type-select">
            關聯類型
          </label>
          <select
            id="edge-type-select"
            className="select"
            value={edgeType}
            onChange={(e) => setEdgeType(e.target.value)}
          >
            {EDGE_TYPES.map((t) => (
              <option key={t} value={t}>
                {t}
              </option>
            ))}
          </select>
        </div>

        <div className="field">
          <label className="field-label" htmlFor="edge-target-select">
            目標節點
          </label>
          <select
            id="edge-target-select"
            className="select"
            value={edgeTarget}
            onChange={(e) => setEdgeTarget(e.target.value)}
          >
            <option value="">選擇目標節點</option>
            {nodes.map((n) => (
              <option key={n.node_id} value={n.node_id}>
                {n.title} ({n.node_id})
              </option>
            ))}
          </select>
        </div>

        <button
          type="submit"
          className="btn"
          disabled={submitting || !edgeSource || !edgeTarget}
        >
          建立關聯邊
        </button>
      </form>
    </section>
  );
}
