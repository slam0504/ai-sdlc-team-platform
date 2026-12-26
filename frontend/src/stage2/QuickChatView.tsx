import { useState, type FormEvent } from 'react';
import { apiClient } from '../api/client';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type { CollabAskResponse } from '../types/api';
import { humanizeNodeType } from './humanize';
import { HumanizedErrorBanner } from './InlineGateCard';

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
            向工作區 AI 提問現有客戶承諾、規格或近期決策；僅會搜尋您有權限檢視的業務脈絡
          </div>
        </div>
      </div>

      <HumanizedErrorBanner error={action.error} />

      <form className="form-stack" onSubmit={handleAsk}>
        <textarea
          className="textarea"
          data-testid="s2-quick-chat-input"
          placeholder="例如：目前企業版 SSO 的客戶承諾有哪些？近期有哪些決策受影響？"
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
            {action.loading ? '正在查詢脈絡...' : '送出提問'}
          </button>
        </div>
      </form>

      {reply ? (
        <div className="s2-card-elevated form-stack" data-testid="s2-quick-chat-answer">
          <div className="item-meta">
            <span className="badge s2-badge-new">已依授權範圍回答</span>
            <span className="s2-muted">
              授權事業群範圍：{reply.acl_scope_applied.permitted_bu_ids.length} 個工作區
            </span>
          </div>
          <div style={{ whiteSpace: 'pre-wrap' }}>{reply.answer}</div>
          {reply.citations && reply.citations.length > 0 ? (
            <div className="s2-muted">
              參考來源：
              {reply.citations
                .map((c) => `${c.title}（${humanizeNodeType(c.node_type)}）`)
                .join('、')}
            </div>
          ) : null}
        </div>
      ) : null}
    </section>
  );
}
