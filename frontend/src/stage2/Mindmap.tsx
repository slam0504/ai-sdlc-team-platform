import { useState, type KeyboardEvent } from 'react';
import type { ImpactPreviewEdge, ImpactPreviewNode, ImpactPreviewResponse } from './api';
import { humanizeEdgeType, humanizeNodeType } from './humanize';
import { truncateByVisualWidth } from './svgText';

interface MindmapProps {
  preview: ImpactPreviewResponse | null;
  loading?: boolean;
  onSelectNode?: (nodeId: string, node: ImpactPreviewNode) => void;
}

const CLASSIFICATION_META: Record<
  'New' | 'Stale' | 'Unchanged',
  {
    label: string;
    groupHeading: string;
    stroke: string;
    fill: string;
    badge: string;
  }
> = {
  New: {
    label: '新增',
    groupHeading: '新增項目 (New)',
    stroke: '#22C55E',
    fill: 'rgba(34, 197, 94, 0.14)',
    badge: 'badge s2-badge-new',
  },
  Stale: {
    label: '需重新檢視',
    groupHeading: '受影響需重審 (Stale)',
    stroke: '#F59E0B',
    fill: 'rgba(245, 158, 11, 0.14)',
    badge: 'badge s2-badge-stale',
  },
  Unchanged: {
    label: '維持不變',
    groupHeading: '既有脈絡 (Unchanged)',
    stroke: '#64748B',
    fill: 'rgba(100, 116, 139, 0.16)',
    badge: 'badge s2-badge-unchanged',
  },
};

function getClassificationMeta(cls: string) {
  if (cls === 'New') return CLASSIFICATION_META.New;
  if (cls === 'Stale') return CLASSIFICATION_META.Stale;
  return CLASSIFICATION_META.Unchanged;
}

function shortTypeLabel(nodeType: string): string {
  const full = humanizeNodeType(nodeType);
  const parenIdx = full.indexOf(' (');
  return parenIdx > 0 ? full.slice(0, parenIdx) : full;
}

function layoutNodes(nodes: ImpactPreviewNode[]) {
  const columns: Record<'New' | 'Stale' | 'Unchanged', ImpactPreviewNode[]> = {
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
  const rowHeight = 78;
  let maxRows = 1;

  colOrder.forEach((colKey, colIdx) => {
    const list = columns[colKey];
    if (list.length > maxRows) maxRows = list.length;
    list.forEach((node, rowIdx) => {
      positions.set(node.node_id, {
        x: 14 + colIdx * colWidth,
        y: 34 + rowIdx * rowHeight,
        node,
      });
    });
  });

  return {
    columns,
    colOrder,
    colWidth,
    positions,
    width: Math.max(600, colOrder.length * colWidth + 24),
    height: Math.max(200, maxRows * rowHeight + 48),
  };
}

function buildRelationHints(
  nodeId: string,
  edges: ImpactPreviewEdge[],
  nodeById: Map<string, ImpactPreviewNode>,
): string[] {
  const hints: string[] = [];
  for (const e of edges) {
    if (e.source_node_id === nodeId) {
      const target = nodeById.get(e.target_node_id);
      if (target) {
        hints.push(`${humanizeEdgeType(e.edge_type)} → ${target.title}`);
      }
    } else if (e.target_node_id === nodeId) {
      const source = nodeById.get(e.source_node_id);
      if (source) {
        hints.push(`來自「${source.title}」的${humanizeEdgeType(e.edge_type)}`);
      }
    }
  }
  return hints;
}

export function Mindmap({ preview, loading, onSelectNode }: MindmapProps) {
  const [mode, setMode] = useState<'map' | 'list'>('map');

  if (loading && !preview) {
    return (
      <section className="s2-card" data-testid="s2-impact-mindmap">
        <div className="s2-muted">正在比對規格樹與決策影響範圍...</div>
      </section>
    );
  }

  const nodes = preview?.nodes ?? [];
  const edges = preview?.edges ?? [];
  const summary = preview?.summary ?? { new: 0, stale: 0, unchanged: 0 };
  const layout = layoutNodes(nodes);
  const nodeById = new Map(nodes.map((n) => [n.node_id, n]));

  function handleNodeKeyDown(e: KeyboardEvent, node: ImpactPreviewNode) {
    if (!onSelectNode) return;
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      onSelectNode(node.node_id, node);
    }
  }

  return (
    <section className="s2-card" data-testid="s2-impact-mindmap">
      <div className="s2-section-header">
        <div>
          <h3 className="s2-section-title">規格樹與影響範圍</h3>
          <div className="s2-muted">
            {onSelectNode
              ? '點擊任一項目即可開啟討論留言、修訂內容或審查簽核'
              : '即時顯示本計畫預計新增與受影響的決策項目'}
          </div>
        </div>
        <div className="s2-segmented" role="group" aria-label="規格檢視模式">
          <button
            type="button"
            className={`s2-seg-btn ${mode === 'list' ? 'active' : ''}`}
            data-testid="s2-impact-view-list"
            onClick={() => setMode('list')}
          >
            File Tree / List
          </button>
          <button
            type="button"
            className={`s2-seg-btn ${mode === 'map' ? 'active' : ''}`}
            data-testid="s2-impact-view-map"
            onClick={() => setMode('map')}
          >
            Mindmap
          </button>
        </div>
      </div>

      <div className="row-actions" style={{ marginBottom: 12 }}>
        <span className="badge s2-badge-new" data-testid="s2-impact-summary-new">
          新增：{summary.new}
        </span>
        <span className="badge s2-badge-stale" data-testid="s2-impact-summary-stale">
          需重審：{summary.stale}
        </span>
        <span className="badge s2-badge-unchanged" data-testid="s2-impact-summary-unchanged">
          維持不變：{summary.unchanged}
        </span>
      </div>

      {nodes.length === 0 ? (
        <div className="s2-muted">完成左側釐清問卷後，系統會自動產生對應的規格草案與影響範圍。</div>
      ) : mode === 'map' ? (
        <div className="s2-map-canvas" style={{ marginTop: 0 }}>
          <svg
            data-testid="s2-impact-svg"
            width={layout.width}
            height={layout.height}
            viewBox={`0 0 ${layout.width} ${layout.height}`}
            style={{ display: 'block', width: '100%', height: 'auto' }}
            role="img"
            aria-label="規格與影響關聯圖"
          >
            <defs>
              <clipPath id="s2-mindmap-card-clip">
                <rect x="0" y="0" width={162} height={56} rx={6} />
              </clipPath>
            </defs>

            {layout.colOrder.map((colKey, colIdx) => (
              <text
                key={colKey}
                className="s2-mindmap-col-heading"
                data-testid={`s2-impact-col-heading-${colKey}`}
                x={14 + colIdx * layout.colWidth}
                y={18}
                fill="#949BB0"
                fontSize={11}
                fontWeight={600}
              >
                {CLASSIFICATION_META[colKey].groupHeading}
              </text>
            ))}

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
              const meta = getClassificationMeta(node.classification);
              const label = truncateByVisualWidth(node.title, 21);
              const subLabel = truncateByVisualWidth(
                `${shortTypeLabel(node.node_type)} · ${meta.label}`,
                24,
              );
              return (
                <g
                  key={node.node_id}
                  transform={`translate(${x}, ${y})`}
                  data-testid={`s2-impact-node-${node.node_id}`}
                  data-classification={node.classification}
                  role={onSelectNode ? 'button' : undefined}
                  tabIndex={onSelectNode ? 0 : undefined}
                  aria-label={onSelectNode ? `檢視 ${node.title}` : undefined}
                  style={{ cursor: onSelectNode ? 'pointer' : 'default' }}
                  onClick={() => onSelectNode?.(node.node_id, node)}
                  onKeyDown={(e) => handleNodeKeyDown(e, node)}
                >
                  <title>{node.title}</title>
                  <rect
                    width={172}
                    height={56}
                    rx={6}
                    fill={meta.fill}
                    stroke={meta.stroke}
                    strokeWidth={1.4}
                  />
                  <text
                    x={10}
                    y={20}
                    fill="#EEF0F6"
                    fontSize={11.5}
                    fontWeight={600}
                    clipPath="url(#s2-mindmap-card-clip)"
                  >
                    {label}
                  </text>
                  <text
                    x={10}
                    y={38}
                    fill="#949BB0"
                    fontSize={10.5}
                    clipPath="url(#s2-mindmap-card-clip)"
                  >
                    {subLabel}
                  </text>
                </g>
              );
            })}
          </svg>
        </div>
      ) : (
        <div className="form-stack" data-testid="s2-impact-list">
          {layout.colOrder.map((colKey) => {
            const groupNodes = layout.columns[colKey];
            if (groupNodes.length === 0) return null;
            const groupMeta = CLASSIFICATION_META[colKey];
            return (
              <div key={colKey} className="form-stack" style={{ gap: 8 }}>
                <div className="item-meta">
                  <span className={groupMeta.badge}>{groupMeta.groupHeading}</span>
                  <span className="s2-muted">{groupNodes.length} 項</span>
                </div>
                <div
                  className="card-list"
                  style={{
                    paddingLeft: 12,
                    borderLeft: `2px solid ${groupMeta.stroke}`,
                  }}
                >
                  {groupNodes.map((node) => {
                    const meta = getClassificationMeta(node.classification);
                    const relations = buildRelationHints(node.node_id, edges, nodeById);
                    return (
                      <article
                        key={node.node_id}
                        className="s2-card-elevated"
                        data-testid={`s2-impact-list-node-${node.node_id}`}
                        data-classification={node.classification}
                        role={onSelectNode ? 'button' : undefined}
                        tabIndex={onSelectNode ? 0 : undefined}
                        style={{ cursor: onSelectNode ? 'pointer' : 'default' }}
                        onClick={() => onSelectNode?.(node.node_id, node)}
                        onKeyDown={(e) => handleNodeKeyDown(e, node)}
                      >
                        <div className="item-meta">
                          <span className={meta.badge}>{meta.label}</span>
                          <span className="badge">{humanizeNodeType(node.node_type)}</span>
                          {node.active_paying_customers > 0 ? (
                            <span className="badge s2-badge-stale">
                              影響 {node.active_paying_customers} 位付費客戶
                            </span>
                          ) : null}
                        </div>
                        <div style={{ fontWeight: 600, marginTop: 6 }}>{node.title}</div>
                        <div className="s2-muted" style={{ marginTop: 2 }}>
                          {node.summary}
                        </div>
                        {relations.length > 0 ? (
                          <div className="s2-muted" style={{ marginTop: 6, fontSize: 12 }}>
                            關聯：{relations.slice(0, 2).join('；')}
                            {relations.length > 2 ? ` 等 ${relations.length} 項` : ''}
                          </div>
                        ) : null}
                      </article>
                    );
                  })}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}
