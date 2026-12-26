import { useState } from 'react';
import type { WorkspaceOverviewResponse } from './api';

interface WorkspaceMapProps {
  overview: WorkspaceOverviewResponse | null;
  loading: boolean;
  onStartNewPlan: () => void;
}

export function WorkspaceMap({ overview, loading, onStartNewPlan }: WorkspaceMapProps) {
  const [viewMode, setViewMode] = useState<'map' | 'list'>('map');

  const seller = overview?.blocks.seller ?? {
    node_count: 0,
    active_count: 0,
    proposed_count: 0,
    stale_count: 0,
    pending_gates: 0,
  };
  const builder = overview?.blocks.builder ?? {
    node_count: 0,
    active_count: 0,
    proposed_count: 0,
    stale_count: 0,
    pending_gates: 0,
  };
  const ops = overview?.blocks.operations ?? {
    report_count: 0,
    open_feedback_count: 0,
    planned_feedback_count: 0,
    latest_report_title: '',
  };
  const nodes = overview?.map.nodes ?? [];
  const edges = overview?.map.edges ?? [];

  return (
    <section className="s2-card" data-testid="s2-workspace-map">
      <div className="s2-section-header">
        <div>
          <h2 className="s2-section-title">Workspace Architecture</h2>
          <div className="s2-muted">
            {overview
              ? `${overview.bu_id} · Group ${overview.visibility_group} · ${nodes.length} nodes · ${edges.length} edges`
              : loading
                ? 'Loading workspace overview...'
                : 'Select an authorized business unit'}
          </div>
        </div>
        <div className="row-actions">
          <div className="s2-segmented" role="group" aria-label="Workspace view mode">
            <button
              type="button"
              className={`s2-seg-btn ${viewMode === 'map' ? 'active' : ''}`}
              data-testid="s2-view-toggle-map"
              onClick={() => setViewMode('map')}
            >
              Map
            </button>
            <button
              type="button"
              className={`s2-seg-btn ${viewMode === 'list' ? 'active' : ''}`}
              data-testid="s2-view-toggle-list"
              onClick={() => setViewMode('list')}
            >
              List
            </button>
          </div>
          <button type="button" className="btn btn-primary btn-sm" onClick={onStartNewPlan}>
            New Plan
          </button>
        </div>
      </div>

      <div className="s2-blocks-grid">
        <div className="s2-block-card" data-testid="s2-block-seller">
          <div className="item-meta">
            <strong>Seller</strong>
            <span className="badge">Commercial & Promises</span>
          </div>
          <div className="s2-block-metrics">
            <span>Nodes <strong>{seller.node_count}</strong></span>
            <span>Active <strong>{seller.active_count}</strong></span>
            <span>Proposed <strong>{seller.proposed_count}</strong></span>
            <span>Pending gates <strong>{seller.pending_gates}</strong></span>
          </div>
        </div>

        <div className="s2-block-card" data-testid="s2-block-builder">
          <div className="item-meta">
            <strong>Builder</strong>
            <span className="badge">Specs & Engineering</span>
          </div>
          <div className="s2-block-metrics">
            <span>Nodes <strong>{builder.node_count}</strong></span>
            <span>Active <strong>{builder.active_count}</strong></span>
            <span>Proposed <strong>{builder.proposed_count}</strong></span>
            <span>Pending gates <strong>{builder.pending_gates}</strong></span>
          </div>
        </div>

        <div className="s2-block-card" data-testid="s2-block-operations">
          <div className="item-meta">
            <strong>Operations</strong>
            <span className="badge">Weekly Pulse</span>
          </div>
          <div className="s2-block-metrics">
            <span>Reports <strong>{ops.report_count}</strong></span>
            <span>Open feedback <strong>{ops.open_feedback_count}</strong></span>
            <span>Planned <strong>{ops.planned_feedback_count}</strong></span>
          </div>
          {ops.latest_report_title ? (
            <div className="s2-muted">{ops.latest_report_title}</div>
          ) : null}
        </div>
      </div>

      {viewMode === 'map' ? (
        <div className="s2-map-canvas" data-testid="s2-map-canvas">
          {nodes.length === 0 ? (
            <div className="s2-muted">No authorized decision nodes in this business unit yet.</div>
          ) : (
            (() => {
              const cardW = 194;
              const cardH = 60;
              const colGap = 230;
              const rowGap = 96;
              const nodePositions = new Map<string, { x: number; y: number }>();
              nodes.forEach((node, idx) => {
                const col = idx % 3;
                const row = Math.floor(idx / 3);
                nodePositions.set(node.node_id, {
                  x: 16 + col * colGap,
                  y: 16 + row * rowGap,
                });
              });
              const svgWidth = Math.max(690, Math.min(nodes.length, 3) * colGap + 24);
              const svgHeight = Math.max(140, Math.ceil(nodes.length / 3) * rowGap + 24);

              return (
                <svg
                  data-testid="s2-workspace-map-svg"
                  width={svgWidth}
                  height={svgHeight}
                  viewBox={`0 0 ${svgWidth} ${svgHeight}`}
                  style={{ display: 'block', width: '100%', height: 'auto' }}
                  role="img"
                  aria-label="Business Unit Decision Architecture Map"
                >
                  <defs>
                    <marker
                      id="s2-ws-edge-arrow"
                      viewBox="0 0 10 10"
                      refX="9"
                      refY="5"
                      markerWidth="6"
                      markerHeight="6"
                      orient="auto-start-reverse"
                    >
                      <path d="M 0 1 L 10 5 L 0 9 z" fill="#818CF8" />
                    </marker>
                  </defs>

                  <g className="s2-ws-edges">
                    {edges.map((edge, idx) => {
                      const src = nodePositions.get(edge.source_node_id);
                      const dst = nodePositions.get(edge.target_node_id);
                      if (!src || !dst) return null;
                      const x1 = src.x + cardW / 2;
                      const y1 = src.y + cardH / 2;
                      const x2 = dst.x + cardW / 2;
                      const y2 = dst.y + cardH / 2;
                      const mx = (x1 + x2) / 2;
                      const my = (y1 + y2) / 2;
                      const cx = x1 === x2 ? mx + 24 : mx;
                      const cy = y1 === y2 ? my - 22 : my;
                      return (
                        <g key={edge.edge_id || `${edge.source_node_id}-${edge.target_node_id}-${idx}`}>
                          <path
                            data-testid={`workspace-map-edge-${edge.edge_id || idx}`}
                            data-edge-type={edge.edge_type}
                            d={`M ${x1} ${y1} Q ${cx} ${cy} ${x2} ${y2}`}
                            fill="none"
                            stroke="#818CF8"
                            strokeWidth={1.6}
                            strokeOpacity={0.85}
                            markerEnd="url(#s2-ws-edge-arrow)"
                          />
                          <text
                            x={cx}
                            y={cy - 4}
                            fill="#C7D2FE"
                            fontSize={10}
                            textAnchor="middle"
                          >
                            {edge.edge_type}
                          </text>
                        </g>
                      );
                    })}
                  </g>

                  <g className="s2-ws-nodes">
                    {nodes.map((node) => {
                      const pos = nodePositions.get(node.node_id);
                      if (!pos) return null;
                      const stroke =
                        node.lifecycle_state === 'Active'
                          ? '#22C55E'
                          : node.lifecycle_state === 'Stale'
                            ? '#F59E0B'
                            : '#6366F1';
                      const shortTitle =
                        node.title.length > 24 ? `${node.title.slice(0, 23)}…` : node.title;
                      return (
                        <g key={node.node_id} transform={`translate(${pos.x}, ${pos.y})`}>
                          <rect
                            width={cardW}
                            height={cardH}
                            rx={6}
                            fill="#151821"
                            stroke={stroke}
                            strokeWidth={1.3}
                          />
                          <text x={10} y={22} fill="#EEF0F6" fontSize={12} fontWeight={600}>
                            {shortTitle}
                          </text>
                          <text x={10} y={42} fill="#949BB0" fontSize={10.5}>
                            {node.block} · {node.node_type} · {node.lifecycle_state}
                          </text>
                        </g>
                      );
                    })}
                  </g>
                </svg>
              );
            })()
          )}
        </div>
      ) : (
        <div style={{ marginTop: 14 }} data-testid="s2-map-list">
          <table className="data-table">
            <thead>
              <tr>
                <th>Block</th>
                <th>Type</th>
                <th>Title</th>
                <th>State</th>
                <th>Version</th>
              </tr>
            </thead>
            <tbody>
              {nodes.length === 0 ? (
                <tr>
                  <td colSpan={5} className="s2-muted">
                    No authorized nodes in this business unit.
                  </td>
                </tr>
              ) : (
                nodes.map((n) => (
                  <tr key={n.node_id}>
                    <td>{n.block}</td>
                    <td>
                      <span className="badge">{n.node_type}</span>
                    </td>
                    <td>{n.title}</td>
                    <td>{n.lifecycle_state}</td>
                    <td className="mono">v{n.version}</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
