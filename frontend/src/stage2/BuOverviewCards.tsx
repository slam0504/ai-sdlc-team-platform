import type { BusinessUnit } from '../types/api';
import type { WorkspaceOverviewResponse } from './api';

interface BuOverviewCardsProps {
  businessUnits: BusinessUnit[];
  activeBuId: string;
  overviewsByBu: Record<string, WorkspaceOverviewResponse>;
  errorsByBu?: Record<string, string>;
  loading: boolean;
  onSelectBu: (buId: string) => void;
  onRetry?: () => void;
}

export function BuOverviewCards({
  businessUnits,
  activeBuId,
  overviewsByBu,
  errorsByBu,
  loading,
  onSelectBu,
  onRetry,
}: BuOverviewCardsProps) {
  if (businessUnits.length === 0) {
    return null;
  }

  return (
    <section className="s2-card" data-testid="workspace-bu-cards">
      <div className="s2-section-header">
        <div>
          <h2 className="s2-section-title">Authorized Business Units ({businessUnits.length})</h2>
          <div className="s2-muted">
            Select a business unit card to inspect its decision map, plans, and operations pulse
          </div>
        </div>
        {loading ? <span className="s2-muted">Refreshing BU summaries...</span> : null}
      </div>

      <div className="s2-bu-cards-grid">
        {businessUnits.map((bu) => {
          const ov = overviewsByBu[bu.bu_id];
          const errMsg = errorsByBu?.[bu.bu_id];
          const isActive = bu.bu_id === activeBuId;
          const seller = ov?.blocks.seller;
          const builder = ov?.blocks.builder;
          const ops = ov?.blocks.operations;

          return (
            <div
              key={bu.bu_id}
              role="button"
              tabIndex={0}
              className={`s2-bu-card ${isActive ? 'active' : ''}`}
              data-testid={`workspace-bu-card-${bu.bu_id}`}
              data-active={isActive ? 'true' : 'false'}
              onClick={() => onSelectBu(bu.bu_id)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault();
                  onSelectBu(bu.bu_id);
                }
              }}
            >
              <div className="s2-bu-card-header">
                <div>
                  <div className="s2-bu-card-title">{bu.name}</div>
                  <div className="s2-muted mono">{bu.bu_id}</div>
                </div>
                {isActive ? <span className="badge s2-badge-new">Active</span> : null}
              </div>

              {ov ? (
                <div className="s2-bu-card-metrics">
                  <div className="s2-bu-card-row" data-testid={`bu-card-seller-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Seller</span>
                    <span>
                      {seller
                        ? `${seller.node_count} nodes · ${seller.active_count} active · ${seller.pending_gates} gates`
                        : '—'}
                    </span>
                  </div>
                  <div className="s2-bu-card-row" data-testid={`bu-card-builder-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Builder</span>
                    <span>
                      {builder
                        ? `${builder.node_count} nodes · ${builder.active_count} active · ${builder.pending_gates} gates`
                        : '—'}
                    </span>
                  </div>
                  <div className="s2-bu-card-row" data-testid={`bu-card-operations-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Operations</span>
                    <span>
                      {ops
                        ? `${ops.report_count} reports · ${ops.open_feedback_count} open · ${ops.planned_feedback_count} planned`
                        : '—'}
                    </span>
                  </div>
                </div>
              ) : loading && !errMsg ? (
                <div className="s2-bu-card-metrics">
                  <div className="s2-bu-card-row" data-testid={`bu-card-seller-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Seller</span>
                    <span>Loading...</span>
                  </div>
                  <div className="s2-bu-card-row" data-testid={`bu-card-builder-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Builder</span>
                    <span>Loading...</span>
                  </div>
                  <div className="s2-bu-card-row" data-testid={`bu-card-operations-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Operations</span>
                    <span>Loading...</span>
                  </div>
                </div>
              ) : null}

              {errMsg || (!ov && !loading) ? (
                <div
                  className={ov ? 's2-bu-card-row' : 's2-bu-card-metrics'}
                  data-testid={`bu-card-error-${bu.bu_id}`}
                >
                  <div className="s2-muted" style={{ color: 'var(--err)' }}>
                    {ov
                      ? `Refresh failed: ${errMsg}`
                      : errMsg
                        ? `Failed to load: ${errMsg}`
                        : 'Failed to load'}
                  </div>
                  {onRetry ? (
                    <div>
                      <button
                        type="button"
                        className="btn btn-sm"
                        data-testid={`bu-card-retry-${bu.bu_id}`}
                        onClick={(e) => {
                          e.stopPropagation();
                          onRetry();
                        }}
                      >
                        Retry
                      </button>
                    </div>
                  ) : null}
                </div>
              ) : null}
            </div>
          );
        })}
      </div>
    </section>
  );
}
