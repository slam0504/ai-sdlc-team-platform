import { useState } from 'react';
import type { WorkspaceMapNode, WorkspaceOverviewResponse } from './api';
import { humanizeEdgeType, humanizeLifecycleState, humanizeNodeType } from './humanize';
import { truncateByVisualWidth } from './svgText';

interface WorkspaceMapProps {
  overview: WorkspaceOverviewResponse | null;
  buName?: string;
  loading: boolean;
  onStartNewPlan: () => void;
  onSelectNode?: (nodeId: string) => void;
}

const NODE_STATE_COLOR: Record<string, string> = {
  Active: '#22C55E',
  Stale: '#F59E0B',
  LikelyOverturned: '#F59E0B',
  Proposed: '#22D3EE',
  Superseded: '#64748B',
  Dropped: '#64748B',
};

function shortLabel(text: string, maxVisualUnits: number): string {
  return truncateByVisualWidth(text, maxVisualUnits);
}

export function WorkspaceMap({
  overview,
  buName,
  loading,
  onStartNewPlan,
  onSelectNode,
}: WorkspaceMapProps) {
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

  const sellerNodes = nodes.filter((n) => n.block === 'seller');
  const builderNodes = nodes.filter((n) => n.block !== 'seller');

  return (
    <section className="s2-card" data-testid="s2-workspace-map">
      <div className="s2-section-header">
        <div>
          <h2 className="s2-section-title">
            {buName ? `${buName} · 空間架構畫布` : '空間架構畫布'}
          </h2>
          <div className="s2-muted">
            {overview
              ? `${nodes.length} 項決策節點 · ${edges.length} 條脈絡關聯 · 點擊節點即可檢視規格、討論與修訂`
              : loading
                ? '正在載入事業部空間架構...'
                : '請先選擇一個授權事業部'}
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
        <div className="s2-block-card seller" data-testid="s2-block-seller">
          <div className="item-meta">
            <span className="s2-status-dot ready" aria-hidden="true" />
            <strong style={{ color: 'var(--ink)' }}>Seller</strong>
            <span className="badge">商業定位與客戶承諾</span>
          </div>
          <div className="s2-block-metrics">
            <span>
              決策總數 <strong>{seller.node_count}</strong>
            </span>
            <span>
              已生效 <strong>{seller.active_count}</strong>
            </span>
            <span>
              提案中 <strong>{seller.proposed_count}</strong>
            </span>
            <span>
              待審查 <strong>{seller.pending_gates}</strong>
            </span>
          </div>
        </div>

        <div className="s2-block-card builder" data-testid="s2-block-builder">
          <div className="item-meta">
            <span className="s2-status-dot active" aria-hidden="true" />
            <strong style={{ color: 'var(--ink)' }}>Builder</strong>
            <span className="badge">產品方案與技術建置</span>
          </div>
          <div className="s2-block-metrics">
            <span>
              決策總數 <strong>{builder.node_count}</strong>
            </span>
            <span>
              已生效 <strong>{builder.active_count}</strong>
            </span>
            <span>
              提案中 <strong>{builder.proposed_count}</strong>
            </span>
            <span>
              待審查 <strong>{builder.pending_gates}</strong>
            </span>
          </div>
        </div>

        <div className="s2-block-card operations" data-testid="s2-block-operations">
          <div className="item-meta">
            <span className="s2-status-dot warn" aria-hidden="true" />
            <strong style={{ color: 'var(--ink)' }}>Operations</strong>
            <span className="badge">營運週報脈動</span>
          </div>
          <div className="s2-block-metrics">
            <span>
              週報數 <strong>{ops.report_count}</strong>
            </span>
            <span>
              待處理回饋 <strong>{ops.open_feedback_count}</strong>
            </span>
            <span>
              已規劃 <strong>{ops.planned_feedback_count}</strong>
            </span>
          </div>
          {ops.latest_report_title ? (
            <div className="s2-muted s2-truncate" title={ops.latest_report_title}>
              最新週報：{ops.latest_report_title}
            </div>
          ) : null}
        </div>
      </div>

      {viewMode === 'map' ? (
        <div className="s2-map-canvas" data-testid="s2-map-canvas">
          {nodes.length === 0 ? (
            <div className="s2-muted">
              此事業部目前尚無已授權的決策節點，請從「New Plan」或下方營運週報啟動第一個計畫。
            </div>
          ) : (
            (() => {
              const cols = 3;
              const padX = 20;
              const cardW = 248;
              const cardH = 74;
              const colGap = 276;
              const rowGap = 94;
              const zoneHeaderH = 30;
              const zonePadBottom = 18;

              const nodePositions = new Map<string, { x: number; y: number; node: WorkspaceMapNode }>();

              let cursorY = 18;
              const sellerZoneY = cursorY;
              const sellerRows = Math.max(1, Math.ceil(sellerNodes.length / cols));
              sellerNodes.forEach((node, idx) => {
                const col = idx % cols;
                const row = Math.floor(idx / cols);
                nodePositions.set(node.node_id, {
                  x: padX + col * colGap,
                  y: sellerZoneY + zoneHeaderH + row * rowGap,
                  node,
                });
              });
              cursorY =
                sellerZoneY +
                zoneHeaderH +
                (sellerNodes.length > 0 ? sellerRows * rowGap : 42) +
                zonePadBottom;

              const dividerY = cursorY;
              cursorY += 18;

              const builderZoneY = cursorY;
              const builderRows = Math.max(1, Math.ceil(builderNodes.length / cols));
              builderNodes.forEach((node, idx) => {
                const col = idx % cols;
                const row = Math.floor(idx / cols);
                nodePositions.set(node.node_id, {
                  x: padX + col * colGap,
                  y: builderZoneY + zoneHeaderH + row * rowGap,
                  node,
                });
              });
              cursorY =
                builderZoneY +
                zoneHeaderH +
                (builderNodes.length > 0 ? builderRows * rowGap : 42) +
                14;

              const svgWidth = padX * 2 + (cols - 1) * colGap + cardW;
              const svgHeight = Math.max(220, cursorY);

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
                      markerWidth="5.5"
                      markerHeight="5.5"
                      orient="auto-start-reverse"
                    >
                      <path d="M 0 1 L 10 5 L 0 9 z" fill="#22D3EE" />
                    </marker>
                    <clipPath id="s2-ws-card-clip">
                      <rect x="0" y="0" width={cardW - 10} height={cardH} rx={8} />
                    </clipPath>
                  </defs>

                  {/* Spatial Zone Headers */}
                  <g>
                    <text x={padX} y={sellerZoneY + 14} fill="#A5F3FC" fontSize={11.5} fontWeight={700}>
                      SELLER · 商業定位與客戶承諾 ({sellerNodes.length})
                    </text>
                    {sellerNodes.length === 0 ? (
                      <text x={padX} y={sellerZoneY + 44} fill="#64748B" fontSize={12}>
                        尚無商業層決策項目
                      </text>
                    ) : null}

                    <line
                      x1={padX}
                      y1={dividerY}
                      x2={svgWidth - padX}
                      y2={dividerY}
                      stroke="#262B38"
                      strokeDasharray="5 5"
                    />

                    <text x={padX} y={builderZoneY + 14} fill="#86EFAC" fontSize={11.5} fontWeight={700}>
                      BUILDER · 產品方案與技術建置 ({builderNodes.length})
                    </text>
                    {builderNodes.length === 0 ? (
                      <text x={padX} y={builderZoneY + 44} fill="#64748B" fontSize={12}>
                        尚無建置層決策項目
                      </text>
                    ) : null}
                  </g>

                  {/* Contextual Relationship Curves (internal edge_type hidden from main surface) */}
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
                      const cx = x1 === x2 ? mx + 28 : mx;
                      const cy = y1 === y2 ? my - 24 : my;
                      return (
                        <path
                          key={edge.edge_id || `${edge.source_node_id}-${edge.target_node_id}-${idx}`}
                          data-testid={`workspace-map-edge-${edge.edge_id || idx}`}
                          data-edge-type={edge.edge_type}
                          d={`M ${x1} ${y1} Q ${cx} ${cy} ${x2} ${y2}`}
                          fill="none"
                          stroke="#06B6D4"
                          strokeWidth={1.5}
                          strokeOpacity={0.55}
                          markerEnd="url(#s2-ws-edge-arrow)"
                        >
                          <title>{humanizeEdgeType(edge.edge_type)}</title>
                        </path>
                      );
                    })}
                  </g>

                  {/* Interactive Decision Node Cards */}
                  <g className="s2-ws-nodes">
                    {nodes.map((node) => {
                      const placed = nodePositions.get(node.node_id);
                      if (!placed) return null;
                      const dotColor = NODE_STATE_COLOR[node.lifecycle_state] || '#22D3EE';
                      const shortTitle = shortLabel(node.title, 28);
                      const subLabel = shortLabel(
                        `${humanizeNodeType(node.node_type)} · ${humanizeLifecycleState(node.lifecycle_state)}`,
                        36,
                      );

                      return (
                        <g
                          key={node.node_id}
                          className="s2-map-node-group"
                          data-testid={`s2-map-node-${node.node_id}`}
                          transform={`translate(${placed.x}, ${placed.y})`}
                          role="button"
                          tabIndex={0}
                          aria-label={`${node.title}（${humanizeLifecycleState(node.lifecycle_state)}）`}
                          onClick={() => onSelectNode?.(node.node_id)}
                          onKeyDown={(e) => {
                            if (e.key === 'Enter' || e.key === ' ') {
                              e.preventDefault();
                              onSelectNode?.(node.node_id);
                            }
                          }}
                        >
                          <title>{`${node.title}\n${node.summary}`}</title>
                          <rect
                            className="s2-map-node-rect"
                            width={cardW}
                            height={cardH}
                            rx={8}
                            fill="#151821"
                            stroke="#32394A"
                            strokeWidth={1.25}
                          />
                          <circle cx={16} cy={22} r={4.2} fill={dotColor} />
                          <text
                            x={27}
                            y={26}
                            fill="#EEF0F6"
                            fontSize={12.5}
                            fontWeight={600}
                            clipPath="url(#s2-ws-card-clip)"
                          >
                            {shortTitle}
                          </text>
                          <text
                            x={14}
                            y={48}
                            fill="#949BB0"
                            fontSize={10.8}
                            clipPath="url(#s2-ws-card-clip)"
                          >
                            {subLabel}
                          </text>
                          <text
                            x={cardW - 14}
                            y={64}
                            fill="#22D3EE"
                            fontSize={10}
                            textAnchor="end"
                            clipPath="url(#s2-ws-card-clip)"
                          >
                            檢視與討論 →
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
                <th>所屬區塊</th>
                <th>決策類型</th>
                <th>決策標題</th>
                <th>目前狀態</th>
                <th>版本</th>
                <th></th>
              </tr>
            </thead>
            <tbody>
              {nodes.length === 0 ? (
                <tr>
                  <td colSpan={6} className="s2-muted">
                    此事業部尚無已授權的決策節點。
                  </td>
                </tr>
              ) : (
                nodes.map((n) => (
                  <tr
                    key={n.node_id}
                    className={onSelectNode ? 's2-clickable-row' : undefined}
                    onClick={() => onSelectNode?.(n.node_id)}
                  >
                    <td>{n.block === 'seller' ? 'Seller 商業承諾' : 'Builder 建置規格'}</td>
                    <td>
                      <span className="badge">{humanizeNodeType(n.node_type)}</span>
                    </td>
                    <td>
                      <div style={{ fontWeight: 600 }}>{n.title}</div>
                      {n.summary ? (
                        <div className="s2-muted">{shortLabel(n.summary, 110)}</div>
                      ) : null}
                    </td>
                    <td>{humanizeLifecycleState(n.lifecycle_state)}</td>
                    <td>第 {n.version} 版</td>
                    <td>
                      <button
                        type="button"
                        className="btn btn-sm"
                        data-testid={`s2-list-node-${n.node_id}`}
                        onClick={(e) => {
                          e.stopPropagation();
                          onSelectNode?.(n.node_id);
                        }}
                      >
                        檢視詳情
                      </button>
                    </td>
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
