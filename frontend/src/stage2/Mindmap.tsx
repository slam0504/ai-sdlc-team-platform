import { useState } from 'react';
import type { ImpactPreviewNode, ImpactPreviewResponse } from './api';

interface MindmapProps {
  preview: ImpactPreviewResponse | null;
  loading?: boolean;
}

function classificationStyle(cls: string): { stroke: string; fill: string; badge: string } {
  if (cls === 'New') {
    return { stroke: '#22C55E', fill: 'rgba(34, 197, 94, 0.14)', badge: 'badge s2-badge-new' };
  }
  if (cls === 'Stale') {
    return { stroke: '#F59E0B', fill: 'rgba(245, 158, 11, 0.14)', badge: 'badge s2-badge-stale' };
  }
  return { stroke: '#64748B', fill: 'rgba(100, 116, 139, 0.16)', badge: 'badge s2-badge-unchanged' };
}

function layoutNodes(nodes: ImpactPreviewNode[]) {
  const columns: Record<string, ImpactPreviewNode[]> = {
    New: [],
    Stale: [],
    Unchanged: [],
  };
  for (const n of nodes) {
    if (n.classification === 'New') columns.New.push(n);
    else if (n.classification === 'Stale') columns.Stale.push(n);
    else columns.Unchanged.push(n);
  }
  const colOrder: Array<'New' | 'Stale' | 'Unchanged'> = ['New', 'Stale', 'Unchanged'];
  const positions = new Map<string, { x: number; y: number; node: ImpactPreviewNode }>();
  const colWidth = 196;
  const rowHeight = 76;
  let maxRows = 1;

  colOrder.forEach((colKey, colIdx) => {
    const list = columns[colKey];
    if (list.length > maxRows) maxRows = list.length;
    list.forEach((node, rowIdx) => {
      positions.set(node.node_id, {
        x: 14 + colIdx * colWidth,
        y: 16 + rowIdx * rowHeight,
        node,
      });
    });
  });

  return {
    positions,
    width: Math.max(600, colOrder.length * colWidth + 16),
    height: Math.max(180, maxRows * rowHeight + 32),
  };
}

export function Mindmap({ preview, loading }: MindmapProps) {
  const [mode, setMode] = useState<'map' | 'list'>('map');

  if (loading && !preview) {
    return (
      <section className="s2-card" data-testid="s2-impact-mindmap">
        <div className="s2-muted">Loading impact preview...</div>
      </section>
    );
  }

  const nodes = preview?.nodes ?? [];
  const edges = preview?.edges ?? [];
  const summary = preview?.summary ?? { new: 0, stale: 0, unchanged: 0 };
  const layout = layoutNodes(nodes);

  return (
    <section className="s2-card" data-testid="s2-impact-mindmap">
      <div className="s2-section-header">
        <div>
          <h3 className="s2-section-title">Decisions Impact</h3>
          <div className="s2-muted">Live graph classification from /impact-preview</div>
        </div>
        <div className="s2-segmented" role="group" aria-label="Impact view mode">
          <button
            type="button"
            className={`s2-seg-btn ${mode === 'map' ? 'active' : ''}`}
            data-testid="s2-impact-view-map"
            onClick={() => setMode('map')}
          >
            Map
          </button>
          <button
            type="button"
            className={`s2-seg-btn ${mode === 'list' ? 'active' : ''}`}
            data-testid="s2-impact-view-list"
            onClick={() => setMode('list')}
          >
            List
          </button>
        </div>
      </div>

      <div className="row-actions" style={{ marginBottom: 12 }}>
        <span className="badge s2-badge-new" data-testid="s2-impact-summary-new">
          New: {summary.new}
        </span>
        <span className="badge s2-badge-stale" data-testid="s2-impact-summary-stale">
          Stale: {summary.stale}
        </span>
        <span className="badge s2-badge-unchanged" data-testid="s2-impact-summary-unchanged">
          Unchanged: {summary.unchanged}
        </span>
      </div>

      {nodes.length === 0 ? (
        <div className="s2-muted">Answer interview questions to generate decision drafts and impact edges.</div>
      ) : mode === 'map' ? (
        <div className="s2-map-canvas" style={{ marginTop: 0 }}>
          <svg
            data-testid="s2-impact-svg"
            width={layout.width}
            height={layout.height}
            viewBox={`0 0 ${layout.width} ${layout.height}`}
            style={{ display: 'block', width: '100%', height: 'auto' }}
            role="img"
            aria-label="Decisions Impact Mindmap"
          >
            {edges.map((edge, idx) => {
              const src = layout.positions.get(edge.source_node_id);
              const dst = layout.positions.get(edge.target_node_id);
              if (!src || !dst) return null;
              const sameCol = src.x === dst.x;
              const x1 = src.x + 172;
              const y1 = src.y + 28;
              const x2 = sameCol ? dst.x + 172 : dst.x;
              const y2 = dst.y + 28;
              const pathD = sameCol
                ? `M ${x1} ${y1} C ${x1 + 22} ${y1}, ${x2 + 22} ${y2}, ${x2} ${y2}`
                : `M ${x1} ${y1} C ${(x1 + x2) / 2} ${y1}, ${(x1 + x2) / 2} ${y2}, ${x2} ${y2}`;
              const stroke =
                edge.classification === 'New'
                  ? '#22C55E'
                  : edge.classification === 'Stale'
                    ? '#F59E0B'
                    : '#64748B';
              return (
                <g
                  key={`${edge.source_node_id}-${edge.target_node_id}-${idx}`}
                  data-testid={`mindmap-edge-${idx}`}
                  data-edge-type={edge.edge_type}
                  data-classification={edge.classification}
                >
                  <path
                    d={pathD}
                    fill="none"
                    stroke={stroke}
                    strokeWidth={1.6}
                    strokeDasharray={edge.classification === 'New' ? '4 3' : undefined}
                  />
                </g>
              );
            })}

            {Array.from(layout.positions.values()).map(({ x, y, node }) => {
              const st = classificationStyle(node.classification);
              const label = node.title.length > 22 ? `${node.title.slice(0, 21)}…` : node.title;
              return (
                <g
                  key={node.node_id}
                  transform={`translate(${x}, ${y})`}
                  data-testid={`s2-impact-node-${node.node_id}`}
                  data-classification={node.classification}
                >
                  <rect
                    width={172}
                    height={56}
                    rx={6}
                    fill={st.fill}
                    stroke={st.stroke}
                    strokeWidth={1.4}
                  />
                  <text x={10} y={20} fill="#EEF0F6" fontSize={11.5} fontWeight={600}>
                    {label}
                  </text>
                  <text x={10} y={38} fill="#949BB0" fontSize={10.5}>
                    {node.node_type} · {node.classification}
                  </text>
                </g>
              );
            })}
          </svg>
        </div>
      ) : (
        <div className="card-list" data-testid="s2-impact-list">
          {nodes.map((node) => {
            const st = classificationStyle(node.classification);
            return (
              <article
                key={node.node_id}
                className="s2-card-elevated"
                data-testid={`s2-impact-list-node-${node.node_id}`}
                data-classification={node.classification}
              >
                <div className="item-meta">
                  <span className={st.badge}>{node.classification}</span>
                  <span className="badge">{node.node_type}</span>
                  <span className="mono">{node.node_id}</span>
                </div>
                <div style={{ fontWeight: 600, marginTop: 4 }}>{node.title}</div>
                <div className="s2-muted">{node.summary}</div>
              </article>
            );
          })}
        </div>
      )}
    </section>
  );
}
