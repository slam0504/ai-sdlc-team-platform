import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { apiClient, isAbortError } from '../api/client';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type { CollabAskResponse, UserInfo } from '../types/api';
import { stage2Api, type MeetingChatMessage } from './api';
import { humanizeNodeType, humanizeRole } from './humanize';
import { HumanizedErrorBanner } from './InlineGateCard';

interface QuickChatViewProps {
  buId: string;
  user?: UserInfo;
}

export function QuickChatView({ buId, user }: QuickChatViewProps) {
  const [question, setQuestion] = useState('');
  const [reply, setReply] = useState<CollabAskResponse | null>(null);
  const [thread, setThread] = useState<MeetingChatMessage[]>([]);
  const action = useAbortableAction();
  const pollAbortRef = useRef<AbortController | null>(null);

  const isReadOnlyUser = Boolean(
    user &&
      (user.roles.includes('auditor') ||
        user.roles.includes('platform_admin') ||
        Boolean(user.is_agent)),
  );

  const fetchThread = useCallback(async () => {
    if (!buId) {
      setThread([]);
      return;
    }
    pollAbortRef.current?.abort();
    const controller = new AbortController();
    pollAbortRef.current = controller;
    try {
      const res = await stage2Api.listMeetingChat(buId, controller.signal);
      if (!controller.signal.aborted) {
        setThread(res.items || []);
      }
    } catch (err) {
      if (isAbortError(err)) return;
    } finally {
      if (pollAbortRef.current === controller) {
        pollAbortRef.current = null;
      }
    }
  }, [buId]);

  useEffect(() => {
    void fetchThread();
    if (!buId) return;
    const timerId = window.setInterval(() => {
      if (document.visibilityState === 'hidden') return;
      void fetchThread();
    }, 3000);
    const onVisibilityChange = () => {
      if (document.visibilityState === 'visible') {
        void fetchThread();
      }
    };
    document.addEventListener('visibilitychange', onVisibilityChange);
    return () => {
      window.clearInterval(timerId);
      document.removeEventListener('visibilitychange', onVisibilityChange);
      pollAbortRef.current?.abort();
      pollAbortRef.current = null;
    };
  }, [buId, fetchThread]);

  async function handleAsk(e: FormEvent) {
    e.preventDefault();
    const trimmed = question.trim();
    if (!trimmed) return;

    if (isReadOnlyUser || !buId) {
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
      return;
    }

    const res = await action.run(async ({ signal, isCurrent }) => {
      const data = await stage2Api.postMeetingChat(buId, trimmed, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return data;
    });
    if (res.ok) {
      const msg = res.data;
      setReply({
        answer: msg.answer,
        provider: msg.provider,
        model: '',
        usage: { prompt_tokens: 0, completion_tokens: 0, latency_ms: 0 },
        acl_scope_applied: msg.acl_scope_applied,
        citations: msg.citations || [],
        answered_at: msg.created_at,
      });
      setThread((prev) =>
        prev.some((m) => m.message_id === msg.message_id) ? prev : [...prev, msg],
      );
      setQuestion('');
    }
  }

  return (
    <section className="s2-card form-stack" data-testid="s2-quick-chat-view">
      <div className="s2-section-header" style={{ marginBottom: 4 }}>
        <div>
          <h2 className="s2-section-title">Quick Chat（會議共視討論串）</h2>
          <div className="s2-muted">
            向工作區 AI 提問現有承諾、規格或決策；授權團隊成員可即時同步看見共享問答紀錄
          </div>
        </div>
      </div>

      <HumanizedErrorBanner error={action.error} />

      <div className="s2-card-elevated form-stack" data-testid="s2-quick-chat-thread">
        <div className="item-meta">
          <strong>BU 共享會議問答串</strong>
          <span className="badge">{thread.length} 則紀錄</span>
        </div>
        {thread.length === 0 ? (
          <div className="s2-muted">目前尚無共享會議問答，歡迎發起第一個提問。</div>
        ) : (
          thread.map((item) => (
            <article
              key={item.message_id}
              className="s2-drawer-comment-item"
              data-testid={`s2-quick-chat-item-${item.message_id}`}
            >
              <div className="s2-drawer-comment-meta">
                <span>
                  <strong>{item.author_display_name}</strong>（{humanizeRole(item.author_role)}）
                </span>
                <span>{new Date(item.created_at).toLocaleString()}</span>
              </div>
              <div style={{ fontWeight: 600, marginTop: 4 }}>Q：{item.question}</div>
              <div style={{ whiteSpace: 'pre-wrap', marginTop: 4 }}>A：{item.answer}</div>
            </article>
          ))
        )}
      </div>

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
