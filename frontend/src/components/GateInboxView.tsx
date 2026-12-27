import { useState, type FormEvent } from 'react';
import { apiClient } from '../api/client';
import {
  DEFAULT_GATE_BINDINGS_PLACEHOLDER,
  GATE_BINDINGS_PLACEHOLDERS,
  GATE_IDS,
} from '../constants/domain';
import { useAbortableAction } from '../hooks/useAbortableAction';
import { humanizeRoles } from '../stage2/humanize';
import type { DecisionNode, GateDecision, UserInfo } from '../types/api';
import { ProblemAlert } from './ProblemAlert';

function bindingsPlaceholderForGate(gateId: string): string {
  return GATE_BINDINGS_PLACEHOLDERS[gateId] ?? DEFAULT_GATE_BINDINGS_PLACEHOLDER;
}

function formatBindingValue(val: unknown): string {
  if (typeof val === 'object' && val !== null) {
    return JSON.stringify(val);
  }
  return String(val);
}

function parseBindingsJSON(rawText: string): Record<string, string | number> | string {
  const trimmed = rawText.trim();
  if (!trimmed) {
    return '請填入實際的不可變資源綁定 Bindings（不可為空白）。';
  }
  let parsedRaw: unknown;
  try {
    parsedRaw = JSON.parse(trimmed);
  } catch {
    return 'Bindings 格式錯誤：請輸入合法的 JSON 物件（例如 {"key": "value"}）。';
  }
  if (!parsedRaw || typeof parsedRaw !== 'object' || Array.isArray(parsedRaw)) {
    return 'Bindings 必須為 JSON 物件（不可為陣列或純量值）。';
  }
  const parsed = parsedRaw as Record<string, string | number>;
  if (Object.keys(parsed).length === 0) {
    return 'Bindings 不可為空物件，請填入實際資源綁定鍵值。';
  }
  return parsed;
}

interface GateInboxViewProps {
  buId: string;
  user: UserInfo;
  nodes: DecisionNode[];
  gates: GateDecision[];
  loading: boolean;
  onRefresh: () => Promise<void>;
}

export function GateInboxView({ buId, user, nodes, gates, loading, onRefresh }: GateInboxViewProps) {
  const [gateId, setGateId] = useState('Gate1');
  const [targetNodeId, setTargetNodeId] = useState('');
  const [bindingsText, setBindingsText] = useState('');
  const [noteByGate, setNoteByGate] = useState<Record<string, string>>({});
  const [roleByGate, setRoleByGate] = useState<Record<string, string>>({});
  const [successMsg, setSuccessMsg] = useState('');
  const action = useAbortableAction();

  const isReadOnlyUser =
    user.roles.includes('auditor') ||
    user.roles.includes('platform_admin') ||
    Boolean(user.is_agent);

  const selectedNode = nodes.find((n) => n.node_id === targetNodeId) || nodes[0];

  function getGateAuthzBlockReason(g: GateDecision): string | null {
    if (isReadOnlyUser) {
      return `目前為唯讀檢視模式（${humanizeRoles(user.roles)}），無權簽核或拒絕關卡。`;
    }
    if (g.forbid_author_approval && g.author_user_id === user.user_id) {
      return `依職責分離（SoD）規範，提案作者不可自行核准或拒絕自己開立的關卡（需由 ${humanizeRoles(g.required_roles)} 其他成員簽核）。`;
    }
    if (!g.required_roles.some((r) => user.roles.includes(r))) {
      return `角色權限不足：此關卡需由 ${humanizeRoles(g.required_roles)} 簽核，您目前角色為 ${humanizeRoles(user.roles)}。`;
    }
    return null;
  }

  async function handleOpenGate(e: FormEvent) {
    e.preventDefault();
    if (isReadOnlyUser || !buId || !selectedNode) return;

    const parsedBindings = parseBindingsJSON(bindingsText);
    if (typeof parsedBindings === 'string') {
      setSuccessMsg('');
      action.setError(new Error(parsedBindings));
      return;
    }

    setSuccessMsg('');
    await action.run(async ({ signal, isCurrent }) => {
      const created = await apiClient.openGate(
        buId,
        {
          gate_id: gateId,
          target_aggregate_type: 'decision_node',
          target_aggregate_id: selectedNode.node_id,
          target_aggregate_version: selectedNode.aggregate_version,
          bindings: parsedBindings,
        },
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      setBindingsText('');
      setSuccessMsg(`已開立關卡 ${created.gate_decision_id}（${created.gate_id}）`);
      await onRefresh();
    });
  }

  async function handleDecide(g: GateDecision, decision: 'approve' | 'reject') {
    if (getGateAuthzBlockReason(g)) return;
    setSuccessMsg('');
    const eligible = g.required_roles.find((r) => user.roles.includes(r)) || user.roles[0] || '';
    const chosenRole = roleByGate[g.gate_decision_id] || eligible;

    await action.run(async ({ signal, isCurrent }) => {
      const updated = await apiClient.decideGate(
        buId,
        g.gate_decision_id,
        g.aggregate_version,
        {
          decision,
          approver_role: chosenRole,
          note: noteByGate[g.gate_decision_id] || `${decision} via Web UI`,
        },
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      setSuccessMsg(`關卡 ${updated.gate_decision_id} 狀態已更新為 ${updated.state}`);
      await onRefresh();
    });
  }

  return (
    <div className="form-stack">
      <ProblemAlert error={action.error} />
      {successMsg ? <div className="alert alert-ok">{successMsg}</div> : null}

      <div className="grid-2">
        <section className="panel">
          <div className="panel-header">
            <h2 className="panel-title">開立高風險關卡（Gate）</h2>
          </div>
          {isReadOnlyUser ? (
            <div className="alert alert-warn" data-testid="gate-readonly-notice">
              目前為唯讀檢視模式（{humanizeRoles(user.roles)}），不可開立高風險關卡或執行簽核。
            </div>
          ) : (
            <form className="form-stack" onSubmit={handleOpenGate}>
              <div className="field">
                <label className="field-label" htmlFor="gate-id-select">
                  關卡類型
                </label>
                <select
                  id="gate-id-select"
                  data-testid="gate-id-select"
                  className="select"
                  value={gateId}
                  onChange={(e) => {
                    setGateId(e.target.value);
                    setBindingsText('');
                    action.setError(null);
                  }}
                >
                  {GATE_IDS.map((g) => (
                    <option key={g} value={g}>
                      {g}
                    </option>
                  ))}
                </select>
              </div>

              <div className="field">
                <label className="field-label" htmlFor="gate-target-node-select">
                  目標決策節點
                </label>
                <select
                  id="gate-target-node-select"
                  data-testid="gate-target-node-select"
                  className="select"
                  value={selectedNode?.node_id || ''}
                  onChange={(e) => setTargetNodeId(e.target.value)}
                >
                  {nodes.length === 0 ? <option value="">無可用節點</option> : null}
                  {nodes.map((n) => (
                    <option key={n.node_id} value={n.node_id}>
                      {n.title} ({n.node_id} · v{n.aggregate_version})
                    </option>
                  ))}
                </select>
              </div>

              <div className="field">
                <label className="field-label" htmlFor="gate-bindings-input">
                  不可變資源綁定 Bindings（JSON）
                </label>
                <textarea
                  id="gate-bindings-input"
                  data-testid="gate-bindings-input"
                  className="textarea mono"
                  rows={6}
                  placeholder={bindingsPlaceholderForGate(gateId)}
                  value={bindingsText}
                  onChange={(e) => setBindingsText(e.target.value)}
                />
              </div>

              <button
                type="submit"
                className="btn btn-primary"
                data-testid="open-gate-btn"
                disabled={action.loading || !selectedNode}
              >
                開立關卡
              </button>
            </form>
          )}
        </section>

        <section className="panel">
          <div className="panel-header">
            <h2 className="panel-title">關卡簽核箱（{gates.length}）</h2>
            <button type="button" className="btn btn-sm" onClick={() => void onRefresh()} disabled={loading}>
              重新整理
            </button>
          </div>
          <div className="card-list" data-testid="gate-list">
            {gates.length === 0 ? (
              <div className="brand-subtitle">此事業部尚無關卡紀錄。</div>
            ) : (
              gates.map((g) => {
                const eligibleRoles = g.required_roles.filter((r) => user.roles.includes(r));
                const activeRole = roleByGate[g.gate_decision_id] || eligibleRoles[0] || user.roles[0] || '';
                const badgeCls =
                  g.state === 'active'
                    ? 'badge badge-ok'
                    : g.state === 'rejected' || g.state === 'expired'
                      ? 'badge badge-err'
                      : 'badge badge-warn';

                return (
                  <article key={g.gate_decision_id} className="item-card" data-testid={`gate-card-${g.gate_decision_id}`}>
                    <div className="item-meta">
                      <span className="mono">{g.gate_decision_id}</span>
                      <span className="badge">{g.gate_id}</span>
                      <span className={badgeCls}>{g.state}</span>
                      <span className="mono">
                        {g.target_aggregate_id} (v{g.target_aggregate_version})
                      </span>
                    </div>
                    <div className="brand-subtitle">
                      提案人：<span className="mono">{g.author_user_id}</span> ｜ 核准進度：
                      <strong>
                        {g.approvals.length}/{g.min_approvers}
                      </strong>{' '}
                      ｜ 到期時間：{new Date(g.expires_at).toLocaleString('zh-TW')}
                    </div>
                    {g.bindings && Object.keys(g.bindings).length > 0 ? (
                      <div className="field" data-testid={`gate-bindings-${g.gate_decision_id}`}>
                        <div className="field-label">不可變資源綁定（Bindings）</div>
                        <pre className="code-block">
                          {Object.entries(g.bindings)
                            .map(([k, v]) => `${k}: ${formatBindingValue(v)}`)
                            .join('\n')}
                        </pre>
                      </div>
                    ) : (
                      <div className="brand-subtitle" data-testid={`gate-bindings-${g.gate_decision_id}`}>
                        無資源綁定資料
                      </div>
                    )}
                    {g.state === 'pending' ? (() => {
                      const blockReason = getGateAuthzBlockReason(g);
                      const isBlocked = blockReason !== null;
                      return (
                        <div className="form-stack">
                          {blockReason ? (
                            <div
                              className="alert alert-warn"
                              data-testid={`gate-authz-notice-${g.gate_decision_id}`}
                            >
                              {blockReason}
                            </div>
                          ) : null}
                          <div className="row-actions">
                            <select
                              aria-label="簽核角色"
                              className="select"
                              style={{ width: 'auto' }}
                              disabled={action.loading || isBlocked}
                              value={activeRole}
                              onChange={(e) =>
                                setRoleByGate((prev) => ({
                                  ...prev,
                                  [g.gate_decision_id]: e.target.value,
                                }))
                              }
                            >
                              {(eligibleRoles.length > 0 ? eligibleRoles : user.roles).map((r) => (
                                <option key={r} value={r}>
                                  {r}
                                </option>
                              ))}
                            </select>
                            <input
                              className="input"
                              style={{ flex: '1 1 160px' }}
                              placeholder="簽核備註"
                              disabled={action.loading || isBlocked}
                              value={noteByGate[g.gate_decision_id] || ''}
                              onChange={(e) =>
                                setNoteByGate((prev) => ({
                                  ...prev,
                                  [g.gate_decision_id]: e.target.value,
                                }))
                              }
                            />
                            <button
                              type="button"
                              className="btn btn-ok btn-sm"
                              data-testid={`approve-gate-${g.gate_decision_id}`}
                              disabled={action.loading || isBlocked}
                              onClick={() => void handleDecide(g, 'approve')}
                            >
                              核准
                            </button>
                            <button
                              type="button"
                              className="btn btn-danger btn-sm"
                              data-testid={`reject-gate-${g.gate_decision_id}`}
                              disabled={action.loading || isBlocked}
                              onClick={() => void handleDecide(g, 'reject')}
                            >
                              拒絕
                            </button>
                          </div>
                        </div>
                      );
                    })() : null}
                  </article>
                );
              })
            )}
          </div>
        </section>
      </div>
    </div>
  );
}
