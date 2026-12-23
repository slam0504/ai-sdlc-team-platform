import { useEffect, useRef, useState, type FormEvent } from 'react';
import { apiClient, isAbortError } from '../api/client';
import type { CollabAskResponse, CollabProviderStatus } from '../types/api';
import { ProblemAlert } from './ProblemAlert';

export function CollabAIView() {
  const [providerStatus, setProviderStatus] = useState<CollabProviderStatus | null>(null);
  const [question, setQuestion] = useState('');
  const [answer, setAnswer] = useState<CollabAskResponse | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);

  const askAbortRef = useRef<AbortController | null>(null);
  const askEpochRef = useRef(0);

  useEffect(() => {
    const controller = new AbortController();
    apiClient
      .getCollabProviders(controller.signal)
      .then((res) => {
        if (!controller.signal.aborted) setProviderStatus(res);
      })
      .catch((err) => {
        if (!isAbortError(err) && !controller.signal.aborted) setError(err);
      });
    return () => {
      controller.abort();
      askAbortRef.current?.abort();
    };
  }, []);

  async function handleAsk(e: FormEvent) {
    e.preventDefault();
    if (!question.trim()) return;
    askAbortRef.current?.abort();
    const controller = new AbortController();
    askAbortRef.current = controller;
    askEpochRef.current += 1;
    const reqEpoch = askEpochRef.current;

    setError(null);
    setLoading(true);
    try {
      const res = await apiClient.askCollab({ question: question.trim() }, controller.signal);
      if (controller.signal.aborted || askEpochRef.current !== reqEpoch) return;
      setAnswer(res);
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted || askEpochRef.current !== reqEpoch) return;
      setError(err);
    } finally {
      if (!controller.signal.aborted && askEpochRef.current === reqEpoch) {
        setLoading(false);
      }
    }
  }

  return (
    <div className="form-stack">
      <ProblemAlert error={error} />

      <section className="panel">
        <div className="panel-header">
          <h2 className="panel-title">共用 AI 協作閘道（Pre-Prompt ACL 隔離）</h2>
          <div data-testid="collab-provider-info" className="item-meta">
            {providerStatus ? (
              <>
                <span className="badge badge-ok">Provider: {providerStatus.active_provider}</span>
                <span className="badge mono">Model: {providerStatus.default_model}</span>
                <span className="brand-subtitle">
                  已註冊：{providerStatus.registered_providers.join(', ')}
                </span>
              </>
            ) : (
              <span className="brand-subtitle">載入模型設定中...</span>
            )}
          </div>
        </div>

        <form className="form-stack" onSubmit={handleAsk}>
          <div className="field">
            <label className="field-label" htmlFor="collab-question-input">
              知識庫提問（系統僅檢索您有權限的 BU 與群組）
            </label>
            <textarea
              id="collab-question-input"
              data-testid="collab-question-input"
              className="textarea"
              required
              placeholder="例如：列出全公司所有專案承諾"
              value={question}
              onChange={(e) => setQuestion(e.target.value)}
            />
          </div>
          <div>
            <button
              type="submit"
              className="btn btn-primary"
              data-testid="collab-ask-btn"
              disabled={loading}
            >
              {loading ? '查詢中...' : '送出提問'}
            </button>
          </div>
        </form>
      </section>

      {answer ? (
        <section className="panel form-stack">
          <div className="panel-header">
            <h3 className="panel-title">AI 回答結果</h3>
            <div className="item-meta">
              <span className="badge">{answer.provider}</span>
              <span className="badge mono">{answer.model}</span>
              <span className="mono">
                {answer.usage.prompt_tokens}+{answer.usage.completion_tokens} tok / {answer.usage.latency_ms} ms
              </span>
            </div>
          </div>

          <div
            data-testid="collab-answer"
            style={{ whiteSpace: 'pre-wrap', lineHeight: 1.65 }}
          >
            {answer.answer}
          </div>

          <div className="stat-box" data-testid="collab-acl-scope">
            <div className="stat-label">套用之權限範圍（acl_scope_applied）</div>
            <div className="stat-value mono" style={{ fontSize: 13 }}>
              BU：{answer.acl_scope_applied.permitted_bu_ids.join(', ') || '(none)'} ｜ 群組：
              {answer.acl_scope_applied.permitted_groups.join(', ') || '(none)'}
            </div>
          </div>

          <div className="field">
            <div className="field-label">引用來源節點（{answer.citations.length}）</div>
            <div className="card-list" data-testid="collab-citations">
              {answer.citations.length === 0 ? (
                <div className="brand-subtitle">本次回答未引用知識節點。</div>
              ) : (
                answer.citations.map((c) => (
                  <div key={c.node_id} className="item-card">
                    <div className="item-meta">
                      <span className="mono">{c.node_id}</span>
                      <span className="badge">{c.bu_id}</span>
                      <span className="badge">{c.node_type}</span>
                    </div>
                    <strong>{c.title}</strong>
                  </div>
                ))
              )}
            </div>
          </div>
        </section>
      ) : null}
    </div>
  );
}
