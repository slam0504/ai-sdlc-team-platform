import { useCallback, useEffect, useState } from 'react';
import { apiClient } from '../api/client';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type { DecisionNode, HandoffPackage } from '../types/api';

interface HandoffPanelProps {
  buId: string;
  nodes: DecisionNode[];
  initialNodeId?: string;
  resetSignal: number;
  onError: (err: unknown) => void;
}

export function HandoffPanel({
  buId,
  nodes,
  initialNodeId,
  resetSignal,
  onError,
}: HandoffPanelProps) {
  const [selectedNodeId, setSelectedNodeId] = useState(initialNodeId || '');
  const [handoff, setHandoff] = useState<HandoffPackage | null>(null);
  const handoffAction = useAbortableAction();

  const effectiveNodeId =
    (selectedNodeId && nodes.some((n) => n.node_id === selectedNodeId) ? selectedNodeId : '') ||
    nodes[0]?.node_id ||
    '';

  const cancelAndClearHandoff = useCallback(() => {
    handoffAction.abort();
    setHandoff(null);
  }, [handoffAction.abort]);

  useEffect(() => {
    cancelAndClearHandoff();
  }, [buId, effectiveNodeId, resetSignal, cancelAndClearHandoff]);

  useEffect(() => {
    if (initialNodeId) {
      setSelectedNodeId(initialNodeId);
      cancelAndClearHandoff();
    }
  }, [initialNodeId, cancelAndClearHandoff]);

  async function handleGenerateHandoff() {
    if (!buId || !effectiveNodeId) return;
    onError(null);
    const res = await handoffAction.run(({ signal }) =>
      apiClient.getHandoffPackage(buId, effectiveNodeId, undefined, signal),
    );
    if (res.ok) {
      setHandoff(res.data);
    } else if (!res.aborted) {
      onError(res.error);
    }
  }

  return (
    <section className="panel form-stack">
      <div className="panel-header">
        <h2 className="panel-title">/goal 工作參數交接包</h2>
      </div>

      <div className="row-actions">
        <select
          aria-label="選擇決策節點"
          data-testid="handoff-node-select"
          className="select"
          style={{ flex: '1 1 240px' }}
          value={effectiveNodeId}
          onChange={(e) => {
            setSelectedNodeId(e.target.value);
            cancelAndClearHandoff();
          }}
        >
          {nodes.length === 0 ? <option value="">尚無節點</option> : null}
          {nodes.map((n) => (
            <option key={n.node_id} value={n.node_id}>
              {n.title} ({n.node_id} · {n.lifecycle_state})
            </option>
          ))}
        </select>
        <button
          type="button"
          className="btn btn-primary"
          data-testid="generate-handoff-btn"
          disabled={handoffAction.loading || !effectiveNodeId}
          onClick={() => void handleGenerateHandoff()}
        >
          產生交接包
        </button>
      </div>

      {handoff ? (
        <div className="form-stack">
          <div className="item-meta">
            <span className="badge">{handoff.agent_type}</span>
            <span className="badge mono" data-testid="handoff-config-filename">
              {handoff.config_file_name}
            </span>
            <span className="mono">{handoff.mcp_endpoint}</span>
          </div>

          <div className="field">
            <div className="field-label">MCP 設定檔片段（僅含環境變數佔位符）</div>
            <pre className="code-block" data-testid="handoff-config-snippet">
              {handoff.config_snippet}
            </pre>
          </div>

          <div className="field">
            <div className="field-label">啟動指令範本</div>
            <pre className="code-block" data-testid="handoff-command-template">
              {handoff.command_template}
            </pre>
          </div>

          <div className="field">
            <div className="field-label">結構化工作簡報（Work Brief）</div>
            <pre className="code-block" data-testid="handoff-work-brief">
              {handoff.work_brief}
            </pre>
          </div>
        </div>
      ) : (
        <div className="brand-subtitle">選擇目標決策節點後點擊「產生交接包」，系統將依目前偏好格式輸出。</div>
      )}
    </section>
  );
}
