import { useEffect, useRef, useState, type FormEvent } from 'react';
import { apiClient, isAbortError } from '../api/client';
import type { DecisionNode, ImpactEdge, UserInfo } from '../types/api';
import { ProblemAlert } from './ProblemAlert';

const NODE_TYPES = [
  'promise',
  'goal',
  'plan',
  'plan_input',
  'strategy',
  'business_model',
  'segment',
  'offer',
  'channel',
  'assumption',
  'mechanism',
  'feature',
  'spec',
  'api',
  'database',
  'integration',
  'build',
];

const EDGE_TYPES = ['supports', 'implements', 'depends_on', 'validated_by', 'contradicts'];

interface DecisionBoardViewProps {
  buId: string;
  user: UserInfo;
  nodes: DecisionNode[];
  edges: ImpactEdge[];
  loading: boolean;
  onRefresh: () => Promise<void>;
  onGoToHandoff: (nodeId: string) => void;
}

function splitLines(raw: string): string[] {
  return raw
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean);
}

function stateBadgeClass(state: string): string {
  if (state === 'Active') return 'badge badge-ok';
  if (state === 'Stale' || state === 'LikelyOverturned') return 'badge badge-warn';
  if (state === 'Dropped' || state === 'Superseded') return 'badge badge-err';
  return 'badge';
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
  const [nodeType, setNodeType] = useState('promise');
  const [title, setTitle] = useState('');
  const [summary, setSummary] = useState('');
  const [visibilityGroup, setVisibilityGroup] = useState('');
  const [rulesText, setRulesText] = useState('');
  const [cornerCasesText, setCornerCasesText] = useState('');

  const [edgeSource, setEdgeSource] = useState('');
  const [edgeTarget, setEdgeTarget] = useState('');
  const [edgeType, setEdgeType] = useState('implements');

  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<unknown>(null);
  const [successMsg, setSuccessMsg] = useState('');
  const actionAbortRef = useRef<AbortController | null>(null);

  useEffect(() => {
    return () => {
      actionAbortRef.current?.abort();
    };
  }, []);

  const isSeller = user.roles.includes('seller');

  async function handleCreateNode(e: FormEvent) {
    e.preventDefault();
    if (!buId) return;
    actionAbortRef.current?.abort();
    const controller = new AbortController();
    actionAbortRef.current = controller;

    setError(null);
    setSuccessMsg('');
    setSubmitting(true);
    try {
      const created = await apiClient.createDecisionNode(
        buId,
        {
          node_type: nodeType,
          title: title.trim(),
          summary: summary.trim(),
          visibility_group: visibilityGroup.trim() || undefined,
          rules: splitLines(rulesText),
          corner_cases: splitLines(cornerCasesText),
        },
        controller.signal,
      );
      if (controller.signal.aborted) return;
      setTitle('');
      setSummary('');
      setRulesText('');
      setCornerCasesText('');
      setSuccessMsg(`已建立節點 ${created.node_id}（v${created.aggregate_version}）`);
      await onRefresh();
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted) return;
      setError(err);
    } finally {
      if (!controller.signal.aborted) {
        setSubmitting(false);
      }
    }
  }

  async function handleConfirmNode(node: DecisionNode) {
    actionAbortRef.current?.abort();
    const controller = new AbortController();
    actionAbortRef.current = controller;

    setError(null);
    setSuccessMsg('');
    setSubmitting(true);
    try {
      const updated = await apiClient.confirmDecisionNode(
        buId,
        node.node_id,
        node.aggregate_version,
        'Web control plane seller confirmation',
        controller.signal,
      );
      if (controller.signal.aborted) return;
      setSuccessMsg(`節點 ${updated.node_id} 已確認生效（v${updated.aggregate_version}）`);
      await onRefresh();
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted) return;
      setError(err);
    } finally {
      if (!controller.signal.aborted) {
        setSubmitting(false);
      }
    }
  }

  async function handleCreateEdge(e: FormEvent) {
    e.preventDefault();
    if (!buId || !edgeSource || !edgeTarget) return;
    actionAbortRef.current?.abort();
    const controller = new AbortController();
    actionAbortRef.current = controller;

    setError(null);
    setSuccessMsg('');
    setSubmitting(true);
    try {
      const created = await apiClient.createImpactEdge(
        buId,
        {
          source_node_id: edgeSource,
          target_node_id: edgeTarget,
          edge_type: edgeType,
        },
        controller.signal,
      );
      if (controller.signal.aborted) return;
      setSuccessMsg(`已建立關聯邊 ${created.edge_id}（${created.edge_type}）`);
      await onRefresh();
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted) return;
      setError(err);
    } finally {
      if (!controller.signal.aborted) {
        setSubmitting(false);
      }
    }
  }

  return (
    <div className="form-stack">
      <ProblemAlert error={error} />
      {successMsg ? <div className="alert alert-ok">{successMsg}</div> : null}

      <div className="grid-2">
        <div className="form-stack">
          <section className="panel">
            <div className="panel-header">
              <h2 className="panel-title">建立決策節點（{buId || '未選擇 BU'}）</h2>
            </div>
            <form className="form-stack" onSubmit={handleCreateNode}>
              <div className="field">
                <label className="field-label" htmlFor="node-type-select">
                  節點型別
                </label>
                <select
                  id="node-type-select"
                  data-testid="node-type-select"
                  className="select"
                  value={nodeType}
                  onChange={(e) => setNodeType(e.target.value)}
                >
                  {NODE_TYPES.map((t) => (
                    <option key={t} value={t}>
                      {t}
                    </option>
                  ))}
                </select>
              </div>

              <div className="field">
                <label className="field-label" htmlFor="node-title-input">
                  標題
                </label>
                <input
                  id="node-title-input"
                  data-testid="node-title-input"
                  className="input"
                  required
                  placeholder="例：E2E Alpha SLA Commitment"
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                />
              </div>

              <div className="field">
                <label className="field-label" htmlFor="node-summary-input">
                  摘要說明
                </label>
                <textarea
                  id="node-summary-input"
                  data-testid="node-summary-input"
                  className="textarea"
                  required
                  placeholder="描述承諾內容、技術決策或範圍"
                  value={summary}
                  onChange={(e) => setSummary(e.target.value)}
                />
              </div>

              <div className="field">
                <label className="field-label" htmlFor="node-visibility-input">
                  可見群組（選填，預設繼承 BU 群組）
                </label>
                <input
                  id="node-visibility-input"
                  data-testid="node-visibility-input"
                  className="input"
                  placeholder="grp-alpha-core"
                  value={visibilityGroup}
                  onChange={(e) => setVisibilityGroup(e.target.value)}
                />
              </div>

              <div className="field">
                <label className="field-label" htmlFor="node-rules-input">
                  規則（每行一項，選填）
                </label>
                <textarea
                  id="node-rules-input"
                  data-testid="node-rules-input"
                  className="textarea"
                  value={rulesText}
                  onChange={(e) => setRulesText(e.target.value)}
                />
              </div>

              <div className="field">
                <label className="field-label" htmlFor="node-corner-cases-input">
                  邊界條件 Corner Cases（每行一項，選填）
                </label>
                <textarea
                  id="node-corner-cases-input"
                  data-testid="node-corner-cases-input"
                  className="textarea"
                  value={cornerCasesText}
                  onChange={(e) => setCornerCasesText(e.target.value)}
                />
              </div>

              <button
                type="submit"
                className="btn btn-primary"
                data-testid="create-node-btn"
                disabled={submitting || !buId}
              >
                {submitting ? '送出中...' : '建立節點'}
              </button>
            </form>
          </section>

          <section className="panel">
            <div className="panel-header">
              <h2 className="panel-title">建立關聯邊（Impact Edge）</h2>
            </div>
            <form className="form-stack" onSubmit={handleCreateEdge}>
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
        </div>

        <div className="form-stack">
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
                          onClick={() => void handleConfirmNode(node)}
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
