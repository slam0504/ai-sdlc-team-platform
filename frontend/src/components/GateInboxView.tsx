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

interface BindingFieldSpec {
  key: string;
  label: string;
  placeholder: string;
  kind?: 'string' | 'int';
}

const GATE_STRUCTURED_FIELDS: Record<string, BindingFieldSpec[]> = {
  Gate1: [
    { key: 'spec_manifest', label: '規格清單摘要 (spec_manifest)', placeholder: '例如：sha256:...' },
    { key: 'base_commit', label: '基準版次 (base_commit)', placeholder: '例如：40 碼 commit SHA' },
  ],
  Gate2: [
    { key: 'spec_manifest', label: '規格清單摘要 (spec_manifest)', placeholder: '例如：sha256:...' },
    { key: 'plan', label: '執行計畫摘要 (plan)', placeholder: '例如：sha256:...' },
    { key: 'base_commit', label: '基準版次 (base_commit)', placeholder: '例如：40 碼 commit SHA' },
    { key: 'risk_policy', label: '風險底線策略 (risk_policy)', placeholder: '例如：standard' },
    { key: 'permission_manifest', label: '工具權限清單 (permission_manifest)', placeholder: '例如：mcp:read' },
  ],
  TCA: [
    { key: 'gate2_approval', label: 'Gate2 核准參照 (gate2_approval)', placeholder: '例如：gate-dec-...' },
    { key: 'base_commit', label: '基準版次 (base_commit)', placeholder: '例如：40 碼 commit SHA' },
    { key: 'oracle_surface', label: '驗收測試面摘要 (oracle_surface)', placeholder: '例如：sha256:...' },
    { key: 'expected_red', label: '紅燈證據摘要 (expected_red)', placeholder: '例如：sha256:...' },
    { key: 'negative_control', label: '負向控制摘要 (negative_control)', placeholder: '例如：sha256:...' },
    { key: 'mutation', label: '變異測試摘要 (mutation)', placeholder: '例如：sha256:...' },
  ],
  Gate3: [
    { key: 'taskrun_snapshot', label: '執行快照 (taskrun_snapshot)', placeholder: '例如：sha256:...' },
    {
      key: 'implementation_evidence_set',
      label: '實作證據集 (implementation_evidence_set)',
      placeholder: '例如：sha256:...',
    },
    {
      key: 'required_check_manifest',
      label: '必要檢查清單 (required_check_manifest)',
      placeholder: '例如：sha256:...',
    },
    { key: 'review_section', label: '審查結論摘要 (review_section)', placeholder: '例如：sha256:...' },
    { key: 'oracle_surface', label: '驗收測試面摘要 (oracle_surface)', placeholder: '例如：sha256:...' },
  ],
  promise_change: [
    {
      key: 'promise_version_digest',
      label: '承諾版本摘要 (promise_version_digest)',
      placeholder: '例如：sha256:...',
    },
    {
      key: 'impact_graph_digest',
      label: '影響圖譜摘要 (impact_graph_digest)',
      placeholder: '例如：sha256:...',
    },
    {
      key: 'why_context_snapshot',
      label: 'Why 決策脈絡 (why_context_snapshot)',
      placeholder: '例如：sha256:...',
    },
  ],
  drop_paying_customer: [
    {
      key: 'promise_version_digest',
      label: '承諾版本摘要 (promise_version_digest)',
      placeholder: '例如：sha256:...',
    },
    {
      key: 'affected_paying_customer_count',
      label: '受影響付費客戶數 (affected_paying_customer_count)',
      placeholder: '例如：3',
      kind: 'int',
    },
    {
      key: 'customer_migration_plan_digest',
      label: '客戶遷移計畫摘要 (customer_migration_plan_digest)',
      placeholder: '例如：sha256:...',
    },
    {
      key: 'why_context_snapshot',
      label: 'Why 決策脈絡 (why_context_snapshot)',
      placeholder: '例如：sha256:...',
    },
  ],
};

const EXEC_FINANCIAL_FIELDS: BindingFieldSpec[] = [
  { key: 'contract_amount', label: '合約總價（選填）', placeholder: '例如：850000000' },
  { key: 'margin_pct', label: '預估毛利率（選填，底線 12%）', placeholder: '例如：14.5% 或 9.5%' },
  { key: 'schedule_days', label: '工期影響（選填）', placeholder: '例如：24個月 或 +15天' },
  { key: 'change_order_amount', label: '追加減帳金額（選填）', placeholder: '例如：25000000' },
];

const EXEC_SUMMARY_KEYS = new Set(EXEC_FINANCIAL_FIELDS.map((f) => f.key));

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

function parseMarginPercentage(raw: unknown): number | null {
  if (raw === undefined || raw === null) return null;
  const cleaned = String(raw).replace(/%/g, '').trim();
  if (!cleaned) return null;
  const num = Number.parseFloat(cleaned);
  return Number.isFinite(num) ? num : null;
}

function tryParseBindingsObject(rawText: string): Record<string, unknown> | null {
  const trimmed = rawText.trim();
  if (!trimmed) return null;
  try {
    const parsed: unknown = JSON.parse(trimmed);
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
  } catch {
    // Allow incomplete JSON while the user is actively editing the textarea.
  }
  return null;
}

function buildBindingsObjectFromStructured(
  gateId: string,
  values: Record<string, string>,
): Record<string, string | number> {
  const specs = [...(GATE_STRUCTURED_FIELDS[gateId] ?? []), ...EXEC_FINANCIAL_FIELDS];
  const specByKey = new Map(specs.map((s) => [s.key, s]));
  const obj: Record<string, string | number> = {};
  for (const spec of specs) {
    const raw = (values[spec.key] ?? '').trim();
    if (!raw) continue;
    if (spec.kind === 'int' && /^\d+$/.test(raw)) {
      obj[spec.key] = Number.parseInt(raw, 10);
    } else {
      obj[spec.key] = raw;
    }
  }
  for (const [k, rawVal] of Object.entries(values)) {
    if (specByKey.has(k)) continue;
    const raw = rawVal.trim();
    if (!raw) continue;
    obj[k] = raw;
  }
  return obj;
}

interface BindingsDraftState {
  structuredValues: Record<string, string>;
  bindingsText: string;
}

function mergeStructuredFieldIntoDraft(
  prev: BindingsDraftState,
  gateId: string,
  key: string,
  nextValue: string,
): BindingsDraftState {
  if (prev.bindingsText.trim().length > 0 && typeof parseBindingsJSON(prev.bindingsText) === 'string') {
    return prev;
  }

  const specs = [...(GATE_STRUCTURED_FIELDS[gateId] ?? []), ...EXEC_FINANCIAL_FIELDS];
  const spec = specs.find((s) => s.key === key);
  const parsedBase = tryParseBindingsObject(prev.bindingsText);

  if (parsedBase) {
    const merged: Record<string, unknown> = { ...parsedBase };
    const trimmed = nextValue.trim();
    if (!trimmed) {
      delete merged[key];
    } else if (spec?.kind === 'int' && /^\d+$/.test(trimmed)) {
      merged[key] = Number.parseInt(trimmed, 10);
    } else {
      merged[key] = trimmed;
    }

    const nextStructured: Record<string, string> = {};
    for (const [k, v] of Object.entries(merged)) {
      if (v === undefined || v === null) continue;
      nextStructured[k] = formatBindingValue(v);
    }
    if (nextValue !== '') {
      nextStructured[key] = nextValue;
    }

    const nextText = Object.keys(merged).length === 0 ? '' : JSON.stringify(merged, null, 2);
    return { structuredValues: nextStructured, bindingsText: nextText };
  }

  const nextStructured: Record<string, string> = { ...prev.structuredValues };
  if (nextValue === '') {
    delete nextStructured[key];
  } else {
    nextStructured[key] = nextValue;
  }
  const obj = buildBindingsObjectFromStructured(gateId, nextStructured);
  const nextText = Object.keys(obj).length === 0 ? '' : JSON.stringify(obj, null, 2);
  return { structuredValues: nextStructured, bindingsText: nextText };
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
  const [bindingsDraft, setBindingsDraft] = useState<BindingsDraftState>({
    structuredValues: {},
    bindingsText: '',
  });
  const [noteByGate, setNoteByGate] = useState<Record<string, string>>({});
  const [roleByGate, setRoleByGate] = useState<Record<string, string>>({});
  const [successMsg, setSuccessMsg] = useState('');
  const action = useAbortableAction();

  const { structuredValues, bindingsText } = bindingsDraft;
  const isBindingsJsonInvalid =
    bindingsText.trim().length > 0 && typeof parseBindingsJSON(bindingsText) === 'string';

  const isReadOnlyUser =
    user.roles.includes('auditor') ||
    user.roles.includes('platform_admin') ||
    Boolean(user.is_agent);

  const selectedNode = nodes.find((n) => n.node_id === targetNodeId) || nodes[0];
  const requiredFields = GATE_STRUCTURED_FIELDS[gateId] ?? [];

  function handleStructuredFieldChange(key: string, nextValue: string) {
    if (isBindingsJsonInvalid) return;
    setBindingsDraft((prev) => mergeStructuredFieldIntoDraft(prev, gateId, key, nextValue));
  }

  function handleResetInvalidBindingsJson() {
    setBindingsDraft((prev) => {
      const obj = buildBindingsObjectFromStructured(gateId, prev.structuredValues);
      const nextText = Object.keys(obj).length === 0 ? '' : JSON.stringify(obj, null, 2);
      return { structuredValues: prev.structuredValues, bindingsText: nextText };
    });
    action.setError(null);
  }

  function handleBindingsTextChange(nextText: string) {
    setBindingsDraft((prev) => {
      if (nextText.trim() === '') {
        return { structuredValues: {}, bindingsText: nextText };
      }
      const parsed = tryParseBindingsObject(nextText);
      if (!parsed) {
        return { ...prev, bindingsText: nextText };
      }
      const synced: Record<string, string> = {};
      for (const [k, v] of Object.entries(parsed)) {
        if (v === undefined || v === null) continue;
        synced[k] = formatBindingValue(v);
      }
      return { structuredValues: synced, bindingsText: nextText };
    });
  }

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
      setBindingsDraft({ structuredValues: {}, bindingsText: '' });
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
                    setBindingsDraft({ structuredValues: {}, bindingsText: '' });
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

              {isBindingsJsonInvalid ? (
                <div className="alert alert-warn form-stack" data-testid="gate-json-invalid-warning">
                  <div>
                    進階 JSON 格式有誤，已鎖定結構化欄位以避免覆蓋您的 JSON 草稿；請先修正 JSON，或點擊下方按鈕還原
                  </div>
                  <div>
                    <button
                      type="button"
                      className="btn btn-sm"
                      data-testid="gate-json-reset-btn"
                      onClick={handleResetInvalidBindingsJson}
                    >
                      捨棄無效 JSON 並還原為表單值
                    </button>
                  </div>
                </div>
              ) : null}

              {requiredFields.length > 0 ? (
                <div className="s2-card-elevated form-stack" style={{ padding: 12 }}>
                  <div className="field-label">關卡必要綁定欄位（免手寫 JSON）</div>
                  {requiredFields.map((spec) => (
                    <div key={spec.key} className="field">
                      <label className="field-label" htmlFor={`gate-field-${spec.key}`}>
                        {spec.label}
                      </label>
                      <input
                        id={`gate-field-${spec.key}`}
                        data-testid={`gate-field-${spec.key}`}
                        className="input"
                        placeholder={spec.placeholder}
                        disabled={isBindingsJsonInvalid}
                        value={structuredValues[spec.key] || ''}
                        onChange={(e) => handleStructuredFieldChange(spec.key, e.target.value)}
                      />
                    </div>
                  ))}
                </div>
              ) : null}

              <div className="s2-card-elevated form-stack" style={{ padding: 12 }}>
                <div className="field-label">總經理財務與工期評估欄位（選填）</div>
                {EXEC_FINANCIAL_FIELDS.map((spec) => (
                  <div key={spec.key} className="field">
                    <label className="field-label" htmlFor={`gate-field-${spec.key}`}>
                      {spec.label}
                    </label>
                    <input
                      id={`gate-field-${spec.key}`}
                      data-testid={`gate-field-${spec.key}`}
                      className="input"
                      placeholder={spec.placeholder}
                      disabled={isBindingsJsonInvalid}
                      value={structuredValues[spec.key] || ''}
                      onChange={(e) => handleStructuredFieldChange(spec.key, e.target.value)}
                    />
                  </div>
                ))}
              </div>

              <details
                className="s2-drawer-advanced"
                data-testid="gate-bindings-json-toggle"
              >
                <summary>進階：檢視或覆寫 Bindings JSON</summary>
                <div className="field" style={{ marginTop: 8 }}>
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
                    onChange={(e) => handleBindingsTextChange(e.target.value)}
                  />
                </div>
              </details>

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

                const bindings = g.bindings || {};
                const hasExecSummary = Object.entries(bindings).some(
                  ([k, v]) => EXEC_SUMMARY_KEYS.has(k) && String(v).trim() !== '',
                );
                const parsedMargin = parseMarginPercentage(bindings.margin_pct);
                const hasMarginWarning = parsedMargin !== null && parsedMargin < 12;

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

                    {hasExecSummary ? (
                      <div
                        className="s2-card-elevated form-stack"
                        style={{ padding: 10 }}
                        data-testid={`gate-exec-summary-${g.gate_decision_id}`}
                      >
                        <div className="item-meta">
                          <strong>總經理財務與工期決策摘要</strong>
                          {hasMarginWarning ? (
                            <span
                              className="badge badge-err"
                              data-testid={`gate-margin-warning-${g.gate_decision_id}`}
                            >
                              低於 12% 毛利紅線
                            </span>
                          ) : null}
                        </div>
                        <div className="s2-drawer-kv-grid">
                          {bindings.contract_amount !== undefined &&
                          String(bindings.contract_amount).trim() !== '' ? (
                            <div className="s2-drawer-kv">
                              <span className="s2-drawer-kv-label">合約總價</span>
                              <span className="s2-drawer-kv-value">
                                {formatBindingValue(bindings.contract_amount)}
                              </span>
                            </div>
                          ) : null}
                          {bindings.margin_pct !== undefined &&
                          String(bindings.margin_pct).trim() !== '' ? (
                            <div className="s2-drawer-kv">
                              <span className="s2-drawer-kv-label">預估毛利率</span>
                              <span className="s2-drawer-kv-value">
                                {formatBindingValue(bindings.margin_pct)}
                              </span>
                            </div>
                          ) : null}
                          {bindings.schedule_days !== undefined &&
                          String(bindings.schedule_days).trim() !== '' ? (
                            <div className="s2-drawer-kv">
                              <span className="s2-drawer-kv-label">工期影響</span>
                              <span className="s2-drawer-kv-value">
                                {formatBindingValue(bindings.schedule_days)}
                              </span>
                            </div>
                          ) : null}
                          {bindings.change_order_amount !== undefined &&
                          String(bindings.change_order_amount).trim() !== '' ? (
                            <div className="s2-drawer-kv">
                              <span className="s2-drawer-kv-label">追加減帳金額</span>
                              <span className="s2-drawer-kv-value">
                                {formatBindingValue(bindings.change_order_amount)}
                              </span>
                            </div>
                          ) : null}
                        </div>
                      </div>
                    ) : null}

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
