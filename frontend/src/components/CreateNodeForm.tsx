import { useState, type FormEvent } from 'react';
import { NODE_TYPES } from '../constants/domain';

export interface CreateNodePayload {
  node_type: string;
  title: string;
  summary: string;
  visibility_group?: string;
  rules: string[];
  corner_cases: string[];
}

interface CreateNodeFormProps {
  buId: string;
  submitting: boolean;
  onCreateNode: (payload: CreateNodePayload, onResetForm: () => void) => Promise<void>;
}

function splitLines(raw: string): string[] {
  return raw
    .split(/\r?\n/)
    .map((s) => s.trim())
    .filter(Boolean);
}

export function CreateNodeForm({ buId, submitting, onCreateNode }: CreateNodeFormProps) {
  const [nodeType, setNodeType] = useState('promise');
  const [title, setTitle] = useState('');
  const [summary, setSummary] = useState('');
  const [visibilityGroup, setVisibilityGroup] = useState('');
  const [rulesText, setRulesText] = useState('');
  const [cornerCasesText, setCornerCasesText] = useState('');

  function resetForm() {
    setTitle('');
    setSummary('');
    setRulesText('');
    setCornerCasesText('');
  }

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    if (!buId) return;
    await onCreateNode(
      {
        node_type: nodeType,
        title: title.trim(),
        summary: summary.trim(),
        visibility_group: visibilityGroup.trim() || undefined,
        rules: splitLines(rulesText),
        corner_cases: splitLines(cornerCasesText),
      },
      resetForm,
    );
  }

  return (
    <section className="panel">
      <div className="panel-header">
        <h2 className="panel-title">建立決策節點（{buId || '未選擇 BU'}）</h2>
      </div>
      <form className="form-stack" onSubmit={handleSubmit}>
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
  );
}
