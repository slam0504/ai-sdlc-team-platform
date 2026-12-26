import { useState, type FormEvent } from 'react';
import { apiClient } from '../api/client';
import { ProblemAlert } from '../components/ProblemAlert';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type { CollabAskResponse } from '../types/api';

interface QuickChatViewProps {
  buId: string;
}

export function QuickChatView({ buId }: QuickChatViewProps) {
  const [question, setQuestion] = useState('');
  const [reply, setReply] = useState<CollabAskResponse | null>(null);
  const action = useAbortableAction();

  async function handleAsk(e: FormEvent) {
    e.preventDefault();
    const trimmed = question.trim();
    if (!trimmed) return;
    const res = await action.run(async ({ signal, isCurrent }) => {
      const data = await apiClient.askCollab(
        {
          question: trimmed,
          bu_ids: buId ? [buId] : undefined,
        },
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return data;
    });
    if (res.ok) {
      setReply(res.data);
    }
  }

  return (
    <section className="s2-card form-stack" data-testid="s2-quick-chat-view">
      <div className="s2-section-header" style={{ marginBottom: 4 }}>
        <div>
          <h2 className="s2-section-title">Quick Chat</h2>
          <div className="s2-muted">
            ACL-isolated workspace Q&A scoped to your authorized groups in {buId || 'current BU'}
          </div>
        </div>
      </div>

      <ProblemAlert error={action.error} />

      <form className="form-stack" onSubmit={handleAsk}>
        <textarea
          className="textarea"
          data-testid="s2-quick-chat-input"
          placeholder="Ask about active promises, technical specs, or recent impact decisions..."
          value={question}
          onChange={(e) => setQuestion(e.target.value)}
        />
        <div>
          <button
            type="submit"
            className="btn btn-primary btn-sm"
            data-testid="s2-quick-chat-submit"
            disabled={action.loading || !question.trim()}
          >
            {action.loading ? 'Asking...' : 'Ask'}
          </button>
        </div>
      </form>

      {reply ? (
        <div className="s2-card-elevated form-stack" data-testid="s2-quick-chat-answer">
          <div className="item-meta">
            <span className="badge">{reply.provider}</span>
            <span className="mono">{reply.model}</span>
            <span className="s2-muted">
              Scope BU: {reply.acl_scope_applied.permitted_bu_ids.join(', ')}
            </span>
          </div>
          <div style={{ whiteSpace: 'pre-wrap' }}>{reply.answer}</div>
          {reply.citations && reply.citations.length > 0 ? (
            <div className="s2-muted">
              Citations: {reply.citations.map((c) => `${c.title} (${c.node_type})`).join(', ')}
            </div>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
