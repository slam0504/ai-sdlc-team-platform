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
          <h2 className="s2-section-title">事業部空間總覽 ({businessUnits.length})</h2>
          <div className="s2-muted">
            切換事業部卡片以檢視商業承諾、建置規格與最新營運週報脈動
          </div>
        </div>
        {loading ? <span className="s2-muted">正在同步各事業部狀態...</span> : null}
      </div>

      <div className="s2-bu-cards-grid">
        {businessUnits.map((bu) => {
          const ov = overviewsByBu[bu.bu_id];
          const errMsg = errorsByBu?.[bu.bu_id];
          const isActive = bu.bu_id === activeBuId;
          const seller = ov?.blocks.seller;
          const builder = ov?.blocks.builder;
          const ops = ov?.blocks.operations;
          const pendingTotal =
            (seller?.pending_gates ?? 0) + (builder?.pending_gates ?? 0);
          const planItems = ov?.plans_summary?.items ?? [];
          const delegatedCount = planItems.filter((i) => i.delegation_status === 'delegated').length;
          const buildingCount = planItems.filter((i) => i.delegation_status === 'building').length;
          const deliveredCount = planItems.filter((i) => i.delegation_status === 'delivered').length;
          const staleCount = planItems.filter((i) => i.delegation_status === 'stale').length;
          const hasDegradedDelegation = planItems.some((i) => i.delegation_sync_degraded);
          const delegationParts: string[] = [];
          if (delegatedCount > 0) delegationParts.push(`已委派 ${delegatedCount}`);
          if (buildingCount > 0) delegationParts.push(`Agent 實作中 ${buildingCount}`);
          if (deliveredCount > 0) delegationParts.push(`已交付 ${deliveredCount}`);
          if (staleCount > 0) delegationParts.push(`已過期 ${staleCount}`);
          if (hasDegradedDelegation) delegationParts.push('同步異常');
          const delegationSummaryText =
            delegationParts.length > 0 ? delegationParts.join(' · ') : '尚無委派';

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
                <div className="s2-bu-card-heading">
                  <span
                    className={`s2-status-dot ${isActive ? 'active' : 'muted'}`}
                    aria-hidden="true"
                  />
                  <div>
                    <div className="s2-bu-card-title">{bu.name}</div>
                    {ov?.plans_summary ? (
                      <div className="s2-muted">
                        進行中計畫 {ov.plans_summary.clarifying + ov.plans_summary.ready} 項
                        {pendingTotal > 0 ? ` · ${pendingTotal} 項待審查` : ''}
                      </div>
                    ) : null}
                  </div>
                </div>
                {isActive ? <span className="badge s2-badge-new">目前工作區</span> : null}
              </div>

              {ov ? (
                <div className="s2-bu-card-metrics">
                  <div className="s2-bu-card-row" data-testid={`bu-card-seller-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Seller 商業承諾</span>
                    <span>
                      {seller
                        ? `${seller.node_count} 項 · ${seller.active_count} 已生效 · ${seller.pending_gates} 待審`
                        : '—'}
                    </span>
                  </div>
                  <div className="s2-bu-card-row" data-testid={`bu-card-builder-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Builder 建置規格</span>
                    <span>
                      {builder
                        ? `${builder.node_count} 項 · ${builder.active_count} 已生效 · ${builder.pending_gates} 待審`
                        : '—'}
                    </span>
                  </div>
                  <div className="s2-bu-card-row" data-testid={`bu-card-operations-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Operations 營運</span>
                    <span>
                      {ops
                        ? `${ops.report_count} 份週報 · ${ops.open_feedback_count} 待處理 · ${ops.planned_feedback_count} 已規劃`
                        : '—'}
                    </span>
                  </div>
                  <div className="s2-bu-card-row" data-testid={`bu-card-delegations-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Agent 委派</span>
                    <span>{delegationSummaryText}</span>
                  </div>
                  {ops?.latest_report_title ? (
                    <div className="s2-bu-card-pulse" title={ops.latest_report_title}>
                      <span className="s2-status-dot warn" aria-hidden="true" />
                      <span className="s2-truncate">{ops.latest_report_title}</span>
                    </div>
                  ) : null}
                </div>
              ) : loading && !errMsg ? (
                <div className="s2-bu-card-metrics">
                  <div className="s2-bu-card-row" data-testid={`bu-card-seller-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Seller 商業承諾</span>
                    <span>載入中...</span>
                  </div>
                  <div className="s2-bu-card-row" data-testid={`bu-card-builder-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Builder 建置規格</span>
                    <span>載入中...</span>
                  </div>
                  <div className="s2-bu-card-row" data-testid={`bu-card-operations-${bu.bu_id}`}>
                    <span className="s2-bu-card-label">Operations 營運</span>
                    <span>載入中...</span>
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
                      ? `重新整理失敗：${errMsg}`
                      : errMsg
                        ? `載入失敗：${errMsg}`
                        : '載入失敗'}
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
                        重試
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
