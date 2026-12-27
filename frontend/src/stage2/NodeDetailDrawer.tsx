import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react';
import { ApiProblemError, isAbortError } from '../api/client';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type { DecisionNode, UserInfo } from '../types/api';
import {
  stage2Api,
  type InlineGateItem,
  type NodeAttachment,
  type NodeComment,
  type NodePresenceItem,
  type NodeRevision,
} from './api';
import {
  humanizeError,
  humanizeGateId,
  humanizeGateState,
  humanizeLifecycleState,
  humanizeNodeType,
  humanizeRiskTier,
  humanizeRole,
  humanizeRoles,
  humanizeSodNotice,
} from './humanize';
import './node-drawer.css';

export interface NodeDetailDrawerProps {
  buId: string;
  nodeId: string | null;
  user: UserInfo;
  onClose: () => void;
  onNodeUpdated?: (node: DecisionNode) => Promise<void> | void;
  onGateDecided?: () => Promise<void> | void;
}

function splitLines(text: string): string[] {
  return text
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
}

async function computeSha256Digest(file: File): Promise<string> {
  const buf = await file.arrayBuffer();
  const hashBuf = await crypto.subtle.digest('SHA-256', buf);
  const bytes = new Uint8Array(hashBuf);
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
  return `sha256:${hex}`;
}

function diffStringList(prevItems: string[], nextItems: string[]): { removed: string[]; added: string[] } {
  const prevSet = new Set(prevItems);
  const nextSet = new Set(nextItems);
  return {
    removed: prevItems.filter((item) => !nextSet.has(item)),
    added: nextItems.filter((item) => !prevSet.has(item)),
  };
}

function lifecycleBadgeClass(state: string): string {
  if (state === 'Active') return 'badge s2-badge-new';
  if (state === 'Stale' || state === 'LikelyOverturned') return 'badge s2-badge-stale';
  if (state === 'Dropped' || state === 'Superseded') return 'badge s2-badge-unchanged';
  return 'badge';
}

function isVersionConflictError(err: unknown): boolean {
  if (err instanceof ApiProblemError) {
    const code = (err.problem.code || '').toUpperCase();
    return (
      err.problem.status === 409 ||
      err.problem.status === 412 ||
      code === 'VERSION_CONFLICT' ||
      code === 'ETAG_MISMATCH'
    );
  }
  if (err && typeof err === 'object' && 'problem' in err) {
    const p = (err as { problem?: { status?: number; code?: string } }).problem;
    const code = (p?.code || '').toUpperCase();
    return (
      p?.status === 409 ||
      p?.status === 412 ||
      code === 'VERSION_CONFLICT' ||
      code === 'ETAG_MISMATCH'
    );
  }
  return false;
}

function HumanErrorBanner({ error }: { error: unknown }) {
  if (!error) return null;
  const info = humanizeError(error);
  return (
    <div className="s2-drawer-alert-human" role="alert">
      <strong>{info.title}</strong>
      <div>{info.message}</div>
      <div className="s2-muted" style={{ color: '#FECACA' }}>
        {info.nextStep}
      </div>
    </div>
  );
}

export function NodeDetailDrawer({
  buId,
  nodeId,
  user,
  onClose,
  onNodeUpdated,
  onGateDecided,
}: NodeDetailDrawerProps) {
  const [node, setNode] = useState<DecisionNode | null>(null);
  const [comments, setComments] = useState<NodeComment[]>([]);
  const [gates, setGates] = useState<InlineGateItem[]>([]);
  const [presenceList, setPresenceList] = useState<NodePresenceItem[]>([]);
  const [revisions, setRevisions] = useState<NodeRevision[]>([]);
  const [historyExpanded, setHistoryExpanded] = useState(false);
  const [attachments, setAttachments] = useState<NodeAttachment[]>([]);
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [docRevision, setDocRevision] = useState('');

  const [isEditing, setIsEditing] = useState(false);
  const [editTitle, setEditTitle] = useState('');
  const [editSummary, setEditSummary] = useState('');
  const [editRulesText, setEditRulesText] = useState('');
  const [editCornerCasesText, setEditCornerCasesText] = useState('');
  const [reviseStatus, setReviseStatus] = useState('');
  const [conflictLatestNode, setConflictLatestNode] = useState<DecisionNode | null>(null);

  const [commentBody, setCommentBody] = useState('');
  const [gateNotes, setGateNotes] = useState<Record<string, string>>({});

  const loadAction = useAbortableAction();
  const reviseAction = useAbortableAction();
  const conflictLoadAction = useAbortableAction();
  const commentAction = useAbortableAction();
  const gateAction = useAbortableAction();
  const historyAction = useAbortableAction();
  const attachmentAction = useAbortableAction();
  const attachmentFileInputRef = useRef<HTMLInputElement | null>(null);

  const isEditingRef = useRef(isEditing);
  isEditingRef.current = isEditing;
  const pollAbortRef = useRef<AbortController | null>(null);
  const pollEpochRef = useRef(0);

  const invalidateInFlightPoll = useCallback(() => {
    pollAbortRef.current?.abort();
    pollAbortRef.current = null;
    pollEpochRef.current += 1;
  }, []);

  const isReadOnlyUser =
    user.roles.includes('auditor') ||
    user.roles.includes('platform_admin') ||
    Boolean(user.is_agent);

  const isTerminalNode =
    node?.lifecycle_state === 'Superseded' || node?.lifecycle_state === 'Dropped';
  const canEditNode = !isReadOnlyUser && !isTerminalNode;

  const hydrateEditForm = useCallback((target: DecisionNode) => {
    setEditTitle(target.title);
    setEditSummary(target.summary);
    setEditRulesText((target.rules || []).join('\n'));
    setEditCornerCasesText((target.corner_cases || []).join('\n'));
  }, []);

  const sendPresenceHeartbeat = useCallback(
    async (mode: 'viewing' | 'editing') => {
      if (!buId || !nodeId || isReadOnlyUser) return;
      try {
        const res = await stage2Api.upsertNodePresence(buId, nodeId, mode);
        setPresenceList(res.items || []);
      } catch {
        // Presence heartbeat is best-effort
      }
    },
    [buId, nodeId, isReadOnlyUser],
  );

  const enterEditing = useCallback(
    (target: DecisionNode) => {
      // Abort and invalidate any in-flight poll before switching to edit mode so v2 cannot advance v1 aggregate_version
      invalidateInFlightPoll();
      hydrateEditForm(target);
      isEditingRef.current = true;
      setIsEditing(true);
      setConflictLatestNode(null);
      reviseAction.setError(null);
      conflictLoadAction.setError(null);
      void sendPresenceHeartbeat('editing');
    },
    [
      invalidateInFlightPoll,
      hydrateEditForm,
      reviseAction.setError,
      conflictLoadAction.setError,
      sendPresenceHeartbeat,
    ],
  );

  const exitEditing = useCallback(
    (notifyPresence = false) => {
      isEditingRef.current = false;
      setIsEditing(false);
      if (notifyPresence) {
        void sendPresenceHeartbeat('viewing');
      }
    },
    [sendPresenceHeartbeat],
  );

  const loadDetails = useCallback(async () => {
    if (!buId || !nodeId) return;
    invalidateInFlightPoll();
    const res = await loadAction.run(async ({ signal }) => {
      const [fetchedNode, commentsRes, gatesRes, presenceRes, attachmentsRes] = await Promise.all([
        stage2Api.getDecisionNode(buId, nodeId, signal),
        stage2Api.listNodeComments(buId, nodeId, signal),
        stage2Api.listInlineGates(buId, undefined, 'pending', signal),
        stage2Api.listNodePresence(buId, nodeId, signal).catch(() => ({ items: [] as NodePresenceItem[] })),
        stage2Api.listNodeAttachments(buId, nodeId, signal).catch(() => ({ items: [] as NodeAttachment[] })),
      ]);
      const matchingGates = (gatesRes.items || []).filter(
        (g) => g.target_aggregate_id === nodeId,
      );
      return {
        fetchedNode,
        comments: commentsRes.items || [],
        gates: matchingGates,
        presence: presenceRes.items || [],
        attachments: attachmentsRes.items || [],
      };
    });
    if (res.ok) {
      setComments(res.data.comments);
      setPresenceList(res.data.presence);
      setAttachments(res.data.attachments);
      if (!isEditingRef.current) {
        setNode(res.data.fetchedNode);
        setGates(res.data.gates);
        hydrateEditForm(res.data.fetchedNode);
      }
    }
  }, [buId, nodeId, invalidateInFlightPoll, loadAction.run, hydrateEditForm]);

  const silentPollDetails = useCallback(async () => {
    if (!buId || !nodeId || document.visibilityState === 'hidden') return;
    pollAbortRef.current?.abort();
    const controller = new AbortController();
    pollAbortRef.current = controller;
    pollEpochRef.current += 1;
    const epoch = pollEpochRef.current;
    const isCurrent = () => !controller.signal.aborted && pollEpochRef.current === epoch;

    try {
      if (isEditingRef.current) {
        // Keep node aggregate_version and edit* drafts untouched while user is editing
        const [commentsRes, presenceRes] = await Promise.all([
          stage2Api.listNodeComments(buId, nodeId, controller.signal),
          !isReadOnlyUser
            ? stage2Api.upsertNodePresence(buId, nodeId, 'editing', controller.signal)
            : stage2Api.listNodePresence(buId, nodeId, controller.signal),
        ]);
        if (!isCurrent()) return;
        setComments(commentsRes.items || []);
        setPresenceList(presenceRes.items || []);
      } else {
        const [commentsRes, fetchedNode, gatesRes, presenceRes] = await Promise.all([
          stage2Api.listNodeComments(buId, nodeId, controller.signal),
          stage2Api.getDecisionNode(buId, nodeId, controller.signal),
          stage2Api.listInlineGates(buId, undefined, 'pending', controller.signal),
          !isReadOnlyUser
            ? stage2Api.upsertNodePresence(buId, nodeId, 'viewing', controller.signal)
            : stage2Api.listNodePresence(buId, nodeId, controller.signal),
        ]);
        if (!isCurrent()) return;
        setComments(commentsRes.items || []);
        setPresenceList(presenceRes.items || []);
        // Re-check editing state and epoch before updating node/gates to prevent stale-draft 409 bypass
        if (isEditingRef.current || pollEpochRef.current !== epoch) {
          return;
        }
        setNode(fetchedNode);
        setGates((gatesRes.items || []).filter((g) => g.target_aggregate_id === nodeId));
      }
    } catch (err) {
      if (isAbortError(err)) return;
      // Silent background polling does not surface transient errors or clear user drafts
    } finally {
      if (pollAbortRef.current === controller) {
        pollAbortRef.current = null;
      }
    }
  }, [buId, nodeId, isReadOnlyUser]);

  useEffect(() => {
    if (!nodeId || !buId) {
      setNode(null);
      setComments([]);
      setGates([]);
      setPresenceList([]);
      setRevisions([]);
      setHistoryExpanded(false);
      setAttachments([]);
      setSelectedFile(null);
      setDocRevision('');
      exitEditing();
      setReviseStatus('');
      setConflictLatestNode(null);
      conflictLoadAction.setError(null);
      setCommentBody('');
      return;
    }
    setRevisions([]);
    setHistoryExpanded(false);
    setAttachments([]);
    setSelectedFile(null);
    setDocRevision('');
    exitEditing();
    setReviseStatus('');
    setConflictLatestNode(null);
    conflictLoadAction.setError(null);
    setCommentBody('');
    void loadDetails();
    if (!isReadOnlyUser) {
      void sendPresenceHeartbeat('viewing');
    }
    return () => {
      if (!isReadOnlyUser) {
        void stage2Api.deleteNodePresence(buId, nodeId).catch(() => {});
      }
    };
  }, [buId, nodeId, isReadOnlyUser, exitEditing, loadDetails, sendPresenceHeartbeat, conflictLoadAction.setError]);

  useEffect(() => {
    if (!nodeId || !buId) return;
    const timerId = window.setInterval(() => {
      void silentPollDetails();
    }, 3000);
    const handleVisibilityChange = () => {
      if (document.visibilityState === 'visible') {
        void silentPollDetails();
      }
    };
    document.addEventListener('visibilitychange', handleVisibilityChange);
    return () => {
      window.clearInterval(timerId);
      document.removeEventListener('visibilitychange', handleVisibilityChange);
      invalidateInFlightPoll();
    };
  }, [buId, nodeId, silentPollDetails, invalidateInFlightPoll]);

  useEffect(() => {
    if (!nodeId) return;
    function handleKeyDown(e: KeyboardEvent) {
      if (e.key === 'Escape') {
        onClose();
      }
    }
    window.addEventListener('keydown', handleKeyDown);
    return () => {
      window.removeEventListener('keydown', handleKeyDown);
    };
  }, [nodeId, onClose]);

  if (!nodeId) {
    return null;
  }

  async function handleSaveRevision(e: FormEvent) {
    e.preventDefault();
    if (!node || !buId || !canEditNode) return;
    const trimmedTitle = editTitle.trim();
    const trimmedSummary = editSummary.trim();
    if (!trimmedTitle || !trimmedSummary) {
      reviseAction.setError(new Error('決策標題與摘要不可為空。'));
      return;
    }
    invalidateInFlightPoll();
    setReviseStatus('');
    setConflictLatestNode(null);
    conflictLoadAction.setError(null);
    const res = await reviseAction.run(async ({ signal, isCurrent }) => {
      const updated = await stage2Api.reviseDecisionNode(
        buId,
        node.node_id,
        node.aggregate_version,
        {
          title: trimmedTitle,
          summary: trimmedSummary,
          rules: splitLines(editRulesText),
          corner_cases: splitLines(editCornerCasesText),
        },
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return updated;
    });
    if (res.ok) {
      setNode(res.data);
      hydrateEditForm(res.data);
      setConflictLatestNode(null);
      reviseAction.setError(null);
      conflictLoadAction.setError(null);
      exitEditing(true);
      setReviseStatus(`已儲存修訂內容（目前為第 ${res.data.aggregate_version} 版）。`);
      await onNodeUpdated?.(res.data);
      await loadDetails();
      if (historyExpanded && buId && nodeId) {
        const histRes = await historyAction.run(({ signal }) =>
          stage2Api.listNodeRevisions(buId, nodeId, signal),
        );
        if (histRes.ok) {
          setRevisions(histRes.data.items || []);
        }
      }
    }
  }

  async function handleToggleHistory() {
    if (!buId || !nodeId) return;
    if (historyExpanded) {
      setHistoryExpanded(false);
      return;
    }
    setHistoryExpanded(true);
    const res = await historyAction.run(({ signal }) =>
      stage2Api.listNodeRevisions(buId, nodeId, signal),
    );
    if (res.ok) {
      setRevisions(res.data.items || []);
    }
  }

  async function handleRegisterAttachment(e: FormEvent) {
    e.preventDefault();
    if (!buId || !nodeId || isReadOnlyUser || !selectedFile) return;
    const trimmedRev = docRevision.trim();
    if (!trimmedRev) {
      attachmentAction.setError(new Error('請填寫圖說版次（例如 Rev.B）。'));
      return;
    }
    invalidateInFlightPoll();
    const res = await attachmentAction.run(async ({ signal, isCurrent }) => {
      const digest = await computeSha256Digest(selectedFile);
      const created = await stage2Api.registerNodeAttachment(
        buId,
        nodeId,
        {
          file_name: selectedFile.name,
          doc_revision: trimmedRev,
          sha256_digest: digest,
          mime_type: selectedFile.type || 'application/octet-stream',
          size_bytes: selectedFile.size,
        },
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      const listRes = await stage2Api.listNodeAttachments(buId, nodeId, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return { created, items: listRes.items || [] };
    });
    if (res.ok) {
      setAttachments(res.data.items.length > 0 ? res.data.items : [res.data.created, ...attachments]);
      setSelectedFile(null);
      setDocRevision('');
      if (attachmentFileInputRef.current) {
        attachmentFileInputRef.current.value = '';
      }
    }
  }

  async function handleLoadLatestForConflict() {
    if (!buId || !node) return;
    invalidateInFlightPoll();
    const res = await conflictLoadAction.run(async ({ signal, isCurrent }) => {
      const latest = await stage2Api.getDecisionNode(buId, node.node_id, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return latest;
    });
    if (res.ok) {
      setNode(res.data);
      setConflictLatestNode(res.data);
      reviseAction.setError(null);
    }
  }

  function handleAdoptLatest() {
    if (!conflictLatestNode) return;
    setNode(conflictLatestNode);
    hydrateEditForm(conflictLatestNode);
    setConflictLatestNode(null);
    reviseAction.setError(null);
    conflictLoadAction.setError(null);
  }

  async function handleCreateComment(e: FormEvent) {
    e.preventDefault();
    if (!buId || !nodeId || isReadOnlyUser) return;
    const trimmed = commentBody.trim();
    if (!trimmed) return;
    invalidateInFlightPoll();
    const res = await commentAction.run(async ({ signal, isCurrent }) => {
      const created = await stage2Api.createNodeComment(buId, nodeId, trimmed, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      const listRes = await stage2Api.listNodeComments(buId, nodeId, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return { created, items: listRes.items || [] };
    });
    if (res.ok) {
      setComments(res.data.items.length > 0 ? res.data.items : [...comments, res.data.created]);
      setCommentBody('');
    }
  }

  async function handleDecideGate(gate: InlineGateItem, decision: 'approve' | 'reject') {
    if (!buId || !gate.can_current_user_approve) return;
    const note = (gateNotes[gate.gate_decision_id] || '').trim();
    const res = await gateAction.run(async ({ signal, isCurrent }) => {
      const updated = await stage2Api.decideInlineGate(buId, gate, decision, note, signal);
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return updated;
    });
    if (res.ok) {
      setGateNotes((prev) => ({ ...prev, [gate.gate_decision_id]: '' }));
      await onGateDecided?.();
      await loadDetails();
    }
  }

  return (
    <div
      className="s2-drawer-backdrop"
      role="presentation"
      onClick={(e) => {
        if (e.target === e.currentTarget) {
          onClose();
        }
      }}
    >
      <aside
        className="s2-drawer-panel"
        data-testid="s2-node-drawer"
        role="dialog"
        aria-modal="true"
        aria-label={node ? node.title : '決策節點詳情'}
      >
        <header className="s2-drawer-header">
          <div style={{ minWidth: 0 }}>
            {node ? (
              <div className="item-meta">
                <span className="badge">{humanizeNodeType(node.node_type)}</span>
                <span className={lifecycleBadgeClass(node.lifecycle_state)}>
                  {humanizeLifecycleState(node.lifecycle_state)}
                </span>
                <span className="badge">{humanizeRiskTier(node.risk_tier)}</span>
              </div>
            ) : (
              <div className="s2-muted">載入決策詳情中...</div>
            )}
            <h2 className="s2-drawer-title">{node ? node.title : '決策節點'}</h2>
          </div>
          <button
            type="button"
            className="btn btn-sm"
            data-testid="s2-node-drawer-close"
            onClick={onClose}
          >
            關閉
          </button>
        </header>

        <div className="s2-drawer-body">
          <div
            className="s2-card-elevated"
            style={{ padding: '8px 12px', display: 'flex', flexWrap: 'wrap', gap: 8, alignItems: 'center' }}
            data-testid="s2-drawer-presence-bar"
          >
            <span className="s2-muted" style={{ fontSize: 12 }}>
              目前在線共視：
            </span>
            {presenceList.length === 0 ? (
              <span className="s2-muted" style={{ fontSize: 12 }}>
                暫無其他檢視／編輯成員
              </span>
            ) : (
              presenceList.map((p) => (
                <span
                  key={p.user_id}
                  className={`badge ${p.mode === 'editing' ? 's2-badge-stale' : 's2-badge-new'}`}
                >
                  {p.display_name}（{humanizeRole(p.role)}）·{' '}
                  {p.mode === 'editing' ? '編輯中' : '檢視中'}
                </span>
              ))
            )}
          </div>

          <HumanErrorBanner error={loadAction.error} />

          {loadAction.loading && !node ? (
            <div className="s2-drawer-section">
              <div className="s2-muted">正在讀取最新決策內容與討論紀錄...</div>
            </div>
          ) : null}

          {node ? (
            <>
              {/* Humanized Decision Details + Inline Revise */}
              <section className="s2-drawer-section">
                <div className="s2-drawer-section-head">
                  <h3 className="s2-drawer-section-title">決策摘要與規範</h3>
                  <button
                    type="button"
                    className="btn btn-sm"
                    data-testid="s2-node-drawer-revise-btn"
                    disabled={!canEditNode || reviseAction.loading}
                    title={
                      isReadOnlyUser
                        ? '唯讀角色（如稽核員）無法修改決策內容'
                        : isTerminalNode
                          ? '已結案決策不可修改'
                          : '修訂此決策內容'
                    }
                    onClick={() => {
                      if (!isEditing) {
                        enterEditing(node);
                      } else {
                        exitEditing(true);
                        setConflictLatestNode(null);
                        reviseAction.setError(null);
                        conflictLoadAction.setError(null);
                      }
                    }}
                  >
                    {isEditing ? '取消修訂' : '修訂內容'}
                  </button>
                </div>

                {isReadOnlyUser ? (
                  <div className="s2-muted">
                    目前為唯讀檢視模式（{humanizeRoles(user.roles)}），不可修改決策內容或發表留言。
                  </div>
                ) : null}

                {reviseStatus ? <div className="alert alert-ok">{reviseStatus}</div> : null}
                <HumanErrorBanner error={reviseAction.error} />
                <HumanErrorBanner error={conflictLoadAction.error} />

                {isEditing && isVersionConflictError(reviseAction.error) && !conflictLatestNode ? (
                  <div className="s2-drawer-conflict-banner" data-testid="s2-conflict-banner">
                    <div className="s2-muted" style={{ color: '#FDE68A' }}>
                      偵測到版本衝突：您可以先載入遠端最新版，與目前草稿並排比對後再決定保留草稿重送或採用最新版。
                    </div>
                    <div className="row-actions">
                      <button
                        type="button"
                        className="btn btn-sm"
                        data-testid="s2-conflict-load-latest-btn"
                        disabled={conflictLoadAction.loading || reviseAction.loading}
                        onClick={() => void handleLoadLatestForConflict()}
                      >
                        {conflictLoadAction.loading ? '載入最新版中...' : '載入最新版並並排比對'}
                      </button>
                    </div>
                  </div>
                ) : null}

                {isEditing && conflictLatestNode ? (
                  <div className="s2-drawer-conflict-panel" data-testid="s2-conflict-diff-panel">
                    <div className="s2-drawer-section-head">
                      <strong>
                        版本衝突並排比對（遠端第 {conflictLatestNode.aggregate_version} 版 vs 我的草稿）
                      </strong>
                      <button
                        type="button"
                        className="btn btn-sm"
                        data-testid="s2-conflict-adopt-latest-btn"
                        disabled={reviseAction.loading}
                        onClick={handleAdoptLatest}
                      >
                        一鍵採用最新版
                      </button>
                    </div>
                    <div className="s2-muted">
                      您的編輯草稿已完整保留；可直接按「儲存修訂」以第 {conflictLatestNode.aggregate_version} 版送出，或點擊「一鍵採用最新版」。
                    </div>
                    <div className="s2-drawer-conflict-grid">
                      <div className="s2-drawer-conflict-col" data-testid="s2-conflict-remote-col">
                        <div className="s2-drawer-conflict-col-title">
                          遠端最新版（第 {conflictLatestNode.aggregate_version} 版）
                        </div>
                        <div className="s2-drawer-conflict-field">
                          <span className="s2-drawer-kv-label">標題</span>
                          <div>{conflictLatestNode.title}</div>
                        </div>
                        <div className="s2-drawer-conflict-field">
                          <span className="s2-drawer-kv-label">摘要</span>
                          <div>{conflictLatestNode.summary}</div>
                        </div>
                        <div className="s2-drawer-conflict-field">
                          <span className="s2-drawer-kv-label">業務規範</span>
                          <div className="s2-drawer-conflict-pre">
                            {(conflictLatestNode.rules || []).join('\n') || '（無）'}
                          </div>
                        </div>
                        <div className="s2-drawer-conflict-field">
                          <span className="s2-drawer-kv-label">邊界情境</span>
                          <div className="s2-drawer-conflict-pre">
                            {(conflictLatestNode.corner_cases || []).join('\n') || '（無）'}
                          </div>
                        </div>
                      </div>

                      <div className="s2-drawer-conflict-col" data-testid="s2-conflict-draft-col">
                        <div className="s2-drawer-conflict-col-title">我的草稿</div>
                        <div className="s2-drawer-conflict-field">
                          <span className="s2-drawer-kv-label">標題</span>
                          <div>{editTitle || '（空白）'}</div>
                        </div>
                        <div className="s2-drawer-conflict-field">
                          <span className="s2-drawer-kv-label">摘要</span>
                          <div>{editSummary || '（空白）'}</div>
                        </div>
                        <div className="s2-drawer-conflict-field">
                          <span className="s2-drawer-kv-label">業務規範</span>
                          <div className="s2-drawer-conflict-pre">{editRulesText || '（無）'}</div>
                        </div>
                        <div className="s2-drawer-conflict-field">
                          <span className="s2-drawer-kv-label">邊界情境</span>
                          <div className="s2-drawer-conflict-pre">
                            {editCornerCasesText || '（無）'}
                          </div>
                        </div>
                      </div>
                    </div>
                  </div>
                ) : null}

                {isEditing ? (
                  <form className="form-stack" onSubmit={(e) => void handleSaveRevision(e)}>
                    <div className="field">
                      <label className="field-label" htmlFor="s2-drawer-edit-title">
                        決策標題
                      </label>
                      <input
                        id="s2-drawer-edit-title"
                        className="input"
                        value={editTitle}
                        disabled={reviseAction.loading}
                        onChange={(e) => setEditTitle(e.target.value)}
                      />
                    </div>
                    <div className="field">
                      <label className="field-label" htmlFor="s2-drawer-edit-summary">
                        決策摘要說明
                      </label>
                      <textarea
                        id="s2-drawer-edit-summary"
                        className="textarea"
                        rows={3}
                        value={editSummary}
                        disabled={reviseAction.loading}
                        onChange={(e) => setEditSummary(e.target.value)}
                      />
                    </div>
                    <div className="field">
                      <label className="field-label" htmlFor="s2-drawer-edit-rules">
                        業務規範與承諾條件（每行一項）
                      </label>
                      <textarea
                        id="s2-drawer-edit-rules"
                        className="textarea"
                        rows={3}
                        value={editRulesText}
                        disabled={reviseAction.loading}
                        onChange={(e) => setEditRulesText(e.target.value)}
                      />
                    </div>
                    <div className="field">
                      <label className="field-label" htmlFor="s2-drawer-edit-cases">
                        邊界情境與注意事項（每行一項）
                      </label>
                      <textarea
                        id="s2-drawer-edit-cases"
                        className="textarea"
                        rows={2}
                        value={editCornerCasesText}
                        disabled={reviseAction.loading}
                        onChange={(e) => setEditCornerCasesText(e.target.value)}
                      />
                    </div>
                    <div className="row-actions">
                      <button
                        type="submit"
                        className="btn btn-primary btn-sm"
                        data-testid="s2-node-drawer-save-btn"
                        disabled={reviseAction.loading}
                      >
                        {reviseAction.loading ? '儲存中...' : '儲存修訂'}
                      </button>
                      <button
                        type="button"
                        className="btn btn-sm"
                        disabled={reviseAction.loading}
                        onClick={() => {
                          hydrateEditForm(node);
                          exitEditing(true);
                          setConflictLatestNode(null);
                          reviseAction.setError(null);
                          conflictLoadAction.setError(null);
                        }}
                      >
                        取消
                      </button>
                    </div>
                  </form>
                ) : (
                  <>
                    <div style={{ fontSize: '13.5px', lineHeight: 1.55 }}>{node.summary}</div>

                    {node.stale_reason ? (
                      <div className="s2-drawer-sod-handoff">
                        <strong>需重新檢視原因</strong>
                        <div>{node.stale_reason}</div>
                      </div>
                    ) : null}

                    <div className="s2-drawer-kv-grid">
                      <div className="s2-drawer-kv">
                        <span className="s2-drawer-kv-label">負責角色</span>
                        <span className="s2-drawer-kv-value">{humanizeRole(node.owner_role)}</span>
                      </div>
                      <div className="s2-drawer-kv">
                        <span className="s2-drawer-kv-label">受影響付費客戶</span>
                        <span className="s2-drawer-kv-value">
                          {node.active_paying_customers} 位
                        </span>
                      </div>
                      <div className="s2-drawer-kv">
                        <span className="s2-drawer-kv-label">目前版本</span>
                        <span className="s2-drawer-kv-value">
                          第 {node.aggregate_version} 版
                          <button
                            type="button"
                            className="btn btn-sm"
                            style={{ marginLeft: 8 }}
                            data-testid="s2-drawer-history-toggle"
                            onClick={() => void handleToggleHistory()}
                          >
                            {historyExpanded ? '收合版本歷程' : '版本歷程與 Diff'}
                          </button>
                        </span>
                      </div>
                    </div>

                    {historyExpanded ? (
                      <div className="s2-drawer-history-panel" data-testid="s2-drawer-history-panel">
                        <div className="s2-drawer-section-head">
                          <strong style={{ fontSize: 12.5 }}>版本修訂歷程與欄位級差異</strong>
                          <span className="badge">{revisions.length} 筆</span>
                        </div>
                        <HumanErrorBanner error={historyAction.error} />
                        {historyAction.loading && revisions.length === 0 ? (
                          <div className="s2-muted">載入版本歷程中...</div>
                        ) : revisions.length === 0 ? (
                          <div className="s2-muted">尚無版本修訂紀錄。</div>
                        ) : (
                          revisions.map((rev, idx) => {
                            const prevRev = idx > 0 ? revisions[idx - 1] : null;
                            const rulesDiff = prevRev
                              ? diffStringList(prevRev.rules || [], rev.rules || [])
                              : { removed: [], added: [] };
                            const cornerDiff = prevRev
                              ? diffStringList(prevRev.corner_cases || [], rev.corner_cases || [])
                              : { removed: [], added: [] };
                            const hasTitleDiff = prevRev !== null && prevRev.title !== rev.title;
                            const hasSummaryDiff = prevRev !== null && prevRev.summary !== rev.summary;
                            const hasRulesDiff =
                              rulesDiff.removed.length > 0 || rulesDiff.added.length > 0;
                            const hasCornerDiff =
                              cornerDiff.removed.length > 0 || cornerDiff.added.length > 0;

                            return (
                              <article key={`${rev.version}-${rev.event_type}`} className="s2-revision-card">
                                <div className="s2-drawer-comment-meta">
                                  <span>
                                    <strong>v{rev.version}</strong> · {rev.event_type} ·{' '}
                                    {humanizeRole(rev.actor_role)}{' '}
                                    <span className="mono">({rev.actor_user_id})</span>
                                  </span>
                                  <span>{new Date(rev.occurred_at).toLocaleString()}</span>
                                </div>
                                <div>
                                  <strong>{rev.title}</strong>
                                </div>
                                <div className="s2-muted">{rev.summary}</div>

                                {rev.version >= 2 && prevRev ? (
                                  <div
                                    className="s2-revision-diff"
                                    data-testid={`s2-revision-diff-${rev.version}`}
                                  >
                                    {hasTitleDiff ? (
                                      <div className="s2-diff-row">
                                        <span className="s2-drawer-kv-label">標題變更</span>
                                        <del className="s2-diff-old">{prevRev.title}</del>
                                        <ins className="s2-diff-new">{rev.title}</ins>
                                      </div>
                                    ) : null}
                                    {hasSummaryDiff ? (
                                      <div className="s2-diff-row">
                                        <span className="s2-drawer-kv-label">摘要變更</span>
                                        <del className="s2-diff-old">{prevRev.summary}</del>
                                        <ins className="s2-diff-new">{rev.summary}</ins>
                                      </div>
                                    ) : null}
                                    {hasRulesDiff ? (
                                      <div className="s2-diff-row">
                                        <span className="s2-drawer-kv-label">業務規範變更</span>
                                        {rulesDiff.removed.map((item, rIdx) => (
                                          <del key={`r-old-${rIdx}`} className="s2-diff-old">
                                            {item}
                                          </del>
                                        ))}
                                        {rulesDiff.added.map((item, aIdx) => (
                                          <ins key={`r-new-${aIdx}`} className="s2-diff-new">
                                            {item}
                                          </ins>
                                        ))}
                                      </div>
                                    ) : null}
                                    {hasCornerDiff ? (
                                      <div className="s2-diff-row">
                                        <span className="s2-drawer-kv-label">邊界情境變更</span>
                                        {cornerDiff.removed.map((item, rIdx) => (
                                          <del key={`c-old-${rIdx}`} className="s2-diff-old">
                                            {item}
                                          </del>
                                        ))}
                                        {cornerDiff.added.map((item, aIdx) => (
                                          <ins key={`c-new-${aIdx}`} className="s2-diff-new">
                                            {item}
                                          </ins>
                                        ))}
                                      </div>
                                    ) : null}
                                    {!hasTitleDiff && !hasSummaryDiff && !hasRulesDiff && !hasCornerDiff ? (
                                      <div className="s2-muted">此版本文字欄位與上一版相同。</div>
                                    ) : null}
                                  </div>
                                ) : null}
                              </article>
                            );
                          })
                        )}
                      </div>
                    ) : null}

                    {node.rules && node.rules.length > 0 ? (
                      <div>
                        <div className="s2-drawer-kv-label" style={{ marginBottom: 4 }}>
                          業務規範與承諾條件
                        </div>
                        <ul className="s2-drawer-list">
                          {node.rules.map((rule, idx) => (
                            <li key={`${idx}-${rule}`}>{rule}</li>
                          ))}
                        </ul>
                      </div>
                    ) : null}

                    {node.corner_cases && node.corner_cases.length > 0 ? (
                      <div>
                        <div className="s2-drawer-kv-label" style={{ marginBottom: 4 }}>
                          邊界情境與注意事項
                        </div>
                        <ul className="s2-drawer-list">
                          {node.corner_cases.map((item, idx) => (
                            <li key={`${idx}-${item}`}>{item}</li>
                          ))}
                        </ul>
                      </div>
                    ) : null}
                  </>
                )}

                <details className="s2-drawer-advanced">
                  <summary>進階／合規詳情</summary>
                  <div className="s2-drawer-advanced-body">
                    <div>
                      節點代碼：<span className="mono">{node.node_id}</span>
                    </div>
                    <div>
                      建立／負責帳號：<span className="mono">{node.owner_user_id}</span>
                    </div>
                    {node.visibility_group ? (
                      <div>
                        授權群組：<span className="mono">{node.visibility_group}</span>
                      </div>
                    ) : null}
                    <div>
                      最近更新：{new Date(node.updated_at).toLocaleString()}
                    </div>
                  </div>
                </details>
              </section>

              {/* Engineering Drawings / BIM Attachments */}
              <section className="s2-drawer-section" data-testid="s2-drawer-attachments-section">
                <div className="s2-drawer-section-head">
                  <h3 className="s2-drawer-section-title">工程圖說／BIM 附件（SHA-256）</h3>
                  <span className="badge">{attachments.length} 份</span>
                </div>

                <HumanErrorBanner error={attachmentAction.error} />

                <div className="s2-attachment-list">
                  {attachments.length === 0 ? (
                    <div className="s2-muted">尚無已登記之工程圖說或 BIM 附件。</div>
                  ) : (
                    attachments.map((att) => (
                      <article key={att.attachment_id} className="s2-attachment-item">
                        <div className="s2-drawer-comment-meta">
                          <span>
                            <strong>{att.file_name}</strong> ·{' '}
                            <span className="badge">{att.doc_revision}</span>
                          </span>
                          <span>{new Date(att.created_at).toLocaleString()}</span>
                        </div>
                        <div className="mono" style={{ fontSize: 11.5, wordBreak: 'break-all' }}>
                          {att.sha256_digest}
                        </div>
                        <div className="s2-muted" style={{ fontSize: 11.5 }}>
                          登記者：{humanizeRole(att.uploader_role)}（{att.uploaded_by}）·{' '}
                          {att.size_bytes} bytes
                        </div>
                      </article>
                    ))
                  )}
                </div>

                {!isReadOnlyUser ? (
                  <form className="form-stack" onSubmit={(e) => void handleRegisterAttachment(e)}>
                    <div className="field">
                      <label className="field-label" htmlFor="s2-attachment-file-input">
                        選擇圖說或模型檔案（於瀏覽器計算 SHA-256）
                      </label>
                      <input
                        ref={attachmentFileInputRef}
                        id="s2-attachment-file-input"
                        data-testid="s2-attachment-file-input"
                        type="file"
                        className="input"
                        accept=".pdf,.png,.jpg,.jpeg,.dxf,.dwg,.ifc,.rvt,.txt,.md"
                        disabled={attachmentAction.loading}
                        onChange={(e) => setSelectedFile(e.target.files?.[0] ?? null)}
                      />
                    </div>
                    <div className="row-actions">
                      <input
                        className="input"
                        style={{ flex: '1 1 160px' }}
                        data-testid="s2-attachment-rev-input"
                        placeholder="例如：Rev.B"
                        value={docRevision}
                        disabled={attachmentAction.loading}
                        onChange={(e) => setDocRevision(e.target.value)}
                      />
                      <button
                        type="submit"
                        className="btn btn-primary btn-sm"
                        data-testid="s2-attachment-submit-btn"
                        disabled={attachmentAction.loading || !selectedFile || !docRevision.trim()}
                      >
                        {attachmentAction.loading ? '計算並登記中...' : '登記圖說雜湊'}
                      </button>
                    </div>
                  </form>
                ) : null}
              </section>

              {/* Associated Inline Gates & SoD Handoff */}
              <section className="s2-drawer-section">
                <div className="s2-drawer-section-head">
                  <h3 className="s2-drawer-section-title">審查簽核狀態</h3>
                  <span className="badge">{gates.length} 筆待處理</span>
                </div>

                <HumanErrorBanner error={gateAction.error} />

                {gates.length === 0 ? (
                  <div className="s2-muted">目前沒有待簽核的高風險審查項目。</div>
                ) : (
                  gates.map((gate) => {
                    const sodNotice = humanizeSodNotice(
                      gate.sod_blocked_reason,
                      gate.missing_roles,
                    );
                    return (
                      <div
                        key={gate.gate_decision_id}
                        className="s2-drawer-gate-card"
                        data-testid={`s2-drawer-gate-${gate.gate_decision_id}`}
                      >
                        <div className="item-meta">
                          <span className="badge">{humanizeGateId(gate.gate_id)}</span>
                          <span className="badge s2-badge-stale">
                            {humanizeGateState(gate.state)}
                          </span>
                          <span className="s2-muted">
                            已核准 {gate.approvals.length}/{gate.min_approvers}
                          </span>
                        </div>

                        {gate.missing_roles && gate.missing_roles.length > 0 ? (
                          <div className="s2-muted">
                            尚待審查角色：<strong>{humanizeRoles(gate.missing_roles)}</strong>
                          </div>
                        ) : null}

                        {!gate.can_current_user_approve ? (
                          <div
                            className="s2-drawer-sod-handoff"
                            data-testid={`s2-drawer-gate-sod-${gate.gate_decision_id}`}
                          >
                            <strong>{sodNotice.message}</strong>
                            <div>{sodNotice.nextStep}</div>
                          </div>
                        ) : (
                          <div className="row-actions">
                            <input
                              className="input"
                              style={{ flex: '1 1 160px' }}
                              placeholder="審查備註（選填）"
                              value={gateNotes[gate.gate_decision_id] || ''}
                              disabled={gateAction.loading}
                              onChange={(e) =>
                                setGateNotes((prev) => ({
                                  ...prev,
                                  [gate.gate_decision_id]: e.target.value,
                                }))
                              }
                            />
                            <button
                              type="button"
                              className="btn btn-ok btn-sm"
                              data-testid={`s2-drawer-gate-approve-${gate.gate_decision_id}`}
                              disabled={gateAction.loading}
                              onClick={() => void handleDecideGate(gate, 'approve')}
                            >
                              核准
                            </button>
                            <button
                              type="button"
                              className="btn btn-danger btn-sm"
                              data-testid={`s2-drawer-gate-reject-${gate.gate_decision_id}`}
                              disabled={gateAction.loading}
                              onClick={() => void handleDecideGate(gate, 'reject')}
                            >
                              退回
                            </button>
                          </div>
                        )}
                      </div>
                    );
                  })
                )}
              </section>

              {/* Persistent Discussion Comments */}
              <section className="s2-drawer-section">
                <div className="s2-drawer-section-head">
                  <h3 className="s2-drawer-section-title">團隊討論留言</h3>
                  <span className="badge">{comments.length} 則</span>
                </div>

                <HumanErrorBanner error={commentAction.error} />

                <div className="s2-drawer-comments" data-testid="s2-node-comment-list">
                  {comments.length === 0 ? (
                    <div className="s2-muted">
                      尚無討論留言，歡迎團隊成員補充背景說明或審查意見。
                    </div>
                  ) : (
                    comments.map((c) => (
                      <article key={c.comment_id} className="s2-drawer-comment-item">
                        <div className="s2-drawer-comment-meta">
                          <span>
                            <strong>{humanizeRole(c.author_role)}</strong>{' '}
                            <span className="mono">({c.author_user_id})</span>
                          </span>
                          <span>{new Date(c.created_at).toLocaleString()}</span>
                        </div>
                        <div className="s2-drawer-comment-body">{c.body}</div>
                      </article>
                    ))
                  )}
                </div>

                <form className="form-stack" onSubmit={(e) => void handleCreateComment(e)}>
                  <textarea
                    className="textarea"
                    rows={2}
                    data-testid="s2-node-comment-input"
                    placeholder={
                      isReadOnlyUser
                        ? '唯讀角色無法發表留言'
                        : '輸入對此決策的想法、疑問或補充說明...'
                    }
                    value={commentBody}
                    disabled={isReadOnlyUser || commentAction.loading}
                    onChange={(e) => setCommentBody(e.target.value)}
                  />
                  <div className="row-actions">
                    <button
                      type="submit"
                      className="btn btn-primary btn-sm"
                      data-testid="s2-node-comment-submit"
                      disabled={isReadOnlyUser || commentAction.loading || !commentBody.trim()}
                    >
                      {commentAction.loading ? '送出中...' : '送出留言'}
                    </button>
                  </div>
                </form>
              </section>
            </>
          ) : null}
        </div>
      </aside>
    </div>
  );
}
