import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { ApiProblemError, apiClient } from '../api/client';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type { AgentTokenMeta } from '../types/api';
import { ProblemAlert } from './ProblemAlert';

type LoadStatus = 'loading' | 'loaded' | 'error';

function toApiProblemError(err: unknown): ApiProblemError {
  if (err instanceof ApiProblemError) return err;
  return new ApiProblemError({
    status: 0,
    title: '請求失敗',
    detail: err instanceof Error ? err.message : String(err),
  });
}

interface AgentTokenPanelProps {
  onError: (err: unknown) => void;
}

export function AgentTokenPanel({ onError }: AgentTokenPanelProps) {
  const [tokens, setTokens] = useState<AgentTokenMeta[]>([]);
  const [tokensLoadStatus, setTokensLoadStatus] = useState<LoadStatus>('loading');
  const [tokensError, setTokensError] = useState<ApiProblemError | null>(null);
  const [patName, setPatName] = useState('');
  const [scopeRead, setScopeRead] = useState(true);
  const [scopeWrite, setScopeWrite] = useState(false);
  // Plaintext PAT must live ONLY in React component state, never in storage or logs.
  const [oneTimePat, setOneTimePat] = useState<string | null>(null);
  const [copiedPat, setCopiedPat] = useState(false);

  const listAction = useAbortableAction();
  const mutateAction = useAbortableAction();

  const refreshTokens = useCallback(
    async (showLoading = false) => {
      if (showLoading) {
        setTokensLoadStatus('loading');
      }
      setTokensError(null);
      const res = await listAction.run(({ signal }) => apiClient.listAgentTokens(signal));
      if (res.ok) {
        setTokens(res.data.items || []);
        setTokensLoadStatus('loaded');
        setTokensError(null);
      } else if (!res.aborted) {
        setTokensError(toApiProblemError(res.error));
        setTokensLoadStatus('error');
      }
    },
    [listAction.run],
  );

  useEffect(() => {
    void refreshTokens(true);
    return () => {
      setOneTimePat(null);
    };
  }, [refreshTokens]);

  async function handleIssueToken(e: FormEvent) {
    e.preventDefault();
    listAction.abort();

    const scopes: string[] = [];
    if (scopeRead) scopes.push('mcp:read');
    if (scopeWrite) scopes.push('mcp:write');
    onError(null);
    setCopiedPat(false);

    const res = await mutateAction.run(async ({ signal, isCurrent }) => {
      const issued = await apiClient.issueAgentToken({ name: patName.trim(), scopes }, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      listAction.abort();
      setOneTimePat(issued.token);
      setPatName('');
      await refreshTokens(false);
    });
    if (!res.ok && !res.aborted) {
      onError(res.error);
    }
  }

  async function handleRevokeToken(tokenId: string) {
    listAction.abort();
    onError(null);
    const res = await mutateAction.run(async ({ signal, isCurrent }) => {
      await apiClient.revokeAgentToken(tokenId, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      listAction.abort();
      await refreshTokens(false);
    });
    if (!res.ok && !res.aborted) {
      onError(res.error);
    }
  }

  async function handleCopyPat() {
    if (!oneTimePat) return;
    try {
      await navigator.clipboard.writeText(oneTimePat);
      setCopiedPat(true);
    } catch {
      setCopiedPat(false);
    }
  }

  const tokenBusy = mutateAction.loading;

  return (
    <section className="panel">
      <div className="panel-header">
        <h2 className="panel-title">個人 Agent PAT 權杖管理</h2>
      </div>

      {oneTimePat ? (
        <div className="alert alert-warn form-stack" data-testid="pat-plaintext-banner" style={{ marginBottom: 14 }}>
          <strong>此明文權杖僅顯示一次，請立即複製保存</strong>
          <div className="mono" data-testid="pat-plaintext-value" style={{ wordBreak: 'break-all' }}>
            {oneTimePat}
          </div>
          <div className="row-actions">
            <button type="button" className="btn btn-sm" onClick={() => void handleCopyPat()}>
              {copiedPat ? '已複製' : '複製權杖'}
            </button>
            <button
              type="button"
              className="btn btn-sm"
              data-testid="pat-plaintext-close-btn"
              onClick={() => setOneTimePat(null)}
            >
              關閉提示
            </button>
          </div>
        </div>
      ) : null}

      <form className="form-stack" onSubmit={handleIssueToken}>
        <div className="field">
          <label className="field-label" htmlFor="pat-name-input">
            權杖名稱
          </label>
          <input
            id="pat-name-input"
            data-testid="pat-name-input"
            className="input"
            required
            placeholder="例：my-macbook-codex"
            value={patName}
            onChange={(e) => setPatName(e.target.value)}
          />
        </div>
        <div className="row-actions">
          <label className="checkbox-item">
            <input
              type="checkbox"
              data-testid="pat-scope-mcp-read"
              checked={scopeRead}
              onChange={(e) => setScopeRead(e.target.checked)}
            />
            <span className="mono">mcp:read</span>
          </label>
          <label className="checkbox-item">
            <input
              type="checkbox"
              data-testid="pat-scope-mcp-write"
              checked={scopeWrite}
              onChange={(e) => setScopeWrite(e.target.checked)}
            />
            <span className="mono">mcp:write</span>
          </label>
        </div>
        <button
          type="submit"
          className="btn btn-primary"
          data-testid="issue-pat-btn"
          disabled={tokenBusy}
        >
          核發個人權杖
        </button>
      </form>

      <div className="card-list" data-testid="pat-list" style={{ marginTop: 14 }}>
        {tokensLoadStatus === 'loading' ? (
          <div className="brand-subtitle">載入個人權杖清單中...</div>
        ) : tokensLoadStatus === 'error' ? (
          <div className="form-stack">
            <ProblemAlert error={tokensError} testId="agent-tokens-error" />
            <div>
              <button
                type="button"
                className="btn btn-sm"
                data-testid="retry-agent-tokens-btn"
                onClick={() => void refreshTokens(true)}
              >
                重新載入權杖
              </button>
            </div>
          </div>
        ) : tokens.length === 0 ? (
          <div className="brand-subtitle">尚未核發任何個人權杖。</div>
        ) : (
          tokens.map((tok) => (
            <div key={tok.token_id} className="item-card">
              <div className="item-meta">
                <strong>{tok.name}</strong>
                <span className="mono">{tok.token_id}</span>
                {tok.revoked_at ? (
                  <span className="badge badge-err">已撤銷</span>
                ) : (
                  <span className="badge badge-ok">有效</span>
                )}
              </div>
              <div className="brand-subtitle mono">
                scopes: {(tok.scopes || []).join(', ') || '(none)'}
              </div>
              {!tok.revoked_at ? (
                <div>
                  <button
                    type="button"
                    className="btn btn-danger btn-sm"
                    data-testid={`revoke-pat-${tok.token_id}`}
                    disabled={tokenBusy}
                    onClick={() => void handleRevokeToken(tok.token_id)}
                  >
                    立即撤銷
                  </button>
                </div>
              ) : null}
            </div>
          ))
        )}
      </div>
    </section>
  );
}
