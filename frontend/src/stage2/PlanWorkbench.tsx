import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { apiClient } from '../api/client';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type { CollabAskResponse, UserInfo } from '../types/api';
import {
  stage2Api,
  type ImpactPreviewNode,
  type ImpactPreviewResponse,
  type InlineGateItem,
  type PlanDetail,
  type PlanQuestion,
} from './api';
import {
  buildPreviewKey,
  buildVerifiedDraftBindings,
  computePlanDigests,
  deriveGate1Defaults,
  evaluateEvidenceRequirements,
  type ComputedDraftDigests,
} from './gateEvidence';
import {
  humanizeLayer,
  humanizeLayerOwner,
  humanizeNodeType,
  humanizePlanStatus,
  humanizeRole,
  humanizeRoles,
} from './humanize';
import { HumanizedErrorBanner, InlineGateCard } from './InlineGateCard';
import { Mindmap } from './Mindmap';
import { NodeDetailDrawer } from './NodeDetailDrawer';
import { derivePlanTitleAndGoal, PlanCreateForm } from './PlanCreateForm';

interface PlanWorkbenchProps {
  buId: string;
  user: UserInfo;
  initialPlan: PlanDetail | null;
  onPlanUpdated: (plan: PlanDetail) => void;
  onWorkspaceChanged: () => Promise<void>;
  onSelectNode?: (nodeId: string) => void;
}

const LAYERS: Array<{ key: 'business' | 'product' | 'technical' }> = [
  { key: 'business' },
  { key: 'product' },
  { key: 'technical' },
];

type WorkbenchStep = 'plan' | 'clarify' | 'spec';

function resolveCurrentStep(plan: PlanDetail): WorkbenchStep {
  if (plan.status === 'ready' || plan.status === 'applied') return 'spec';
  return 'clarify';
}

function resolveOptionLabels(q: PlanQuestion, selectedIds: string[]): string {
  if (!selectedIds || selectedIds.length === 0) return '';
  const map = new Map(q.options.map((o) => [o.id, o.label]));
  return selectedIds.map((id) => map.get(id) || id).join('、');
}

export function PlanWorkbench({
  buId,
  user,
  initialPlan,
  onPlanUpdated,
  onWorkspaceChanged,
  onSelectNode,
}: PlanWorkbenchProps) {
  const [plan, setPlan] = useState<PlanDetail | null>(initialPlan);
  const [prompt, setPrompt] = useState('');
  const [domainPack, setDomainPack] = useState('software_saas');
  const [selectedByQ, setSelectedByQ] = useState<Record<string, string[]>>({});
  const [otherByQ, setOtherByQ] = useState<Record<string, string>>({});
  const [preview, setPreview] = useState<ImpactPreviewResponse | null>(null);
  const [previewForKey, setPreviewForKey] = useState('');
  const [inlineGates, setInlineGates] = useState<InlineGateItem[]>([]);
  const [statusMessage, setStatusMessage] = useState('');
  const [ideaNotes, setIdeaNotes] = useState(initialPlan?.goal || '');
  const [aiAnalysis, setAiAnalysis] = useState<CollabAskResponse | null>(null);

  // Plain-language customer migration explanation for drop_paying_customer
  const [migrationPlanText, setMigrationPlanText] = useState('');

  // Optional technical overrides collapsed inside "進階／合規詳情"
  const [specManifest, setSpecManifest] = useState('');
  const [baseCommit, setBaseCommit] = useState('');
  const [migrationPlanDigest, setMigrationPlanDigest] = useState('');

  const [computedDigests, setComputedDigests] = useState<ComputedDraftDigests | null>(null);
  const [digestsForPreviewKey, setDigestsForPreviewKey] = useState('');

  // Node detail drawer fallback (when parent does not pass onSelectNode) & draft preview
  const [drawerNodeId, setDrawerNodeId] = useState<string | null>(null);
  const [selectedDraftPreview, setSelectedDraftPreview] = useState<ImpactPreviewNode | null>(null);
  const [appliedNodeIdByDraftId, setAppliedNodeIdByDraftId] = useState<Record<string, string>>({});

  const previewAction = useAbortableAction();
  const writeAction = useAbortableAction();
  const analyzeAction = useAbortableAction();

  useEffect(() => {
    setPlan(initialPlan);
  }, [initialPlan]);

  useEffect(() => {
    setIdeaNotes(initialPlan?.goal || '');
    setAiAnalysis(null);
    setMigrationPlanText('');
    setSpecManifest('');
    setBaseCommit('');
    setMigrationPlanDigest('');
    setDrawerNodeId(null);
    setSelectedDraftPreview(null);
    setAppliedNodeIdByDraftId({});
  }, [initialPlan?.plan_id]);

  useEffect(() => {
    if (
      !plan ||
      !preview ||
      preview.plan_id !== plan.plan_id ||
      previewAction.loading ||
      previewAction.error
    ) {
      setComputedDigests(null);
      setDigestsForPreviewKey('');
      return;
    }
    const targetKey = buildPreviewKey(plan, preview);
    if (!targetKey || previewForKey !== targetKey) {
      setComputedDigests(null);
      setDigestsForPreviewKey('');
      return;
    }
    let cancelled = false;
    void computePlanDigests(plan, preview).then((digests) => {
      if (!cancelled) {
        setComputedDigests(digests);
        setDigestsForPreviewKey(digests ? targetKey : '');
      }
    });
    return () => {
      cancelled = true;
    };
  }, [plan, preview, previewForKey, previewAction.loading, previewAction.error]);

  const loadPreviewAndGates = useCallback(
    async (targetPlan: PlanDetail) => {
      if (!buId || !targetPlan.plan_id) return;
      setPreview(null);
      setPreviewForKey('');
      setComputedDigests(null);
      setDigestsForPreviewKey('');
      const res = await previewAction.run(async ({ signal }) => {
        const [pv, gt] = await Promise.all([
          stage2Api.getImpactPreview(buId, targetPlan.plan_id, signal),
          stage2Api.listInlineGates(buId, targetPlan.plan_id, 'pending', signal),
        ]);
        return { pv, gt };
      });
      if (res.ok) {
        setPreview(res.data.pv);
        setPreviewForKey(buildPreviewKey(targetPlan, res.data.pv));
        setInlineGates(res.data.gt.items || []);
      }
    },
    [buId, previewAction.run],
  );

  useEffect(() => {
    if (plan) {
      void loadPreviewAndGates(plan);
    } else {
      setPreview(null);
      setInlineGates([]);
    }
  }, [plan?.plan_id, plan?.version, loadPreviewAndGates]);

  async function handleCreatePlan(e: FormEvent) {
    e.preventDefault();
    const { title, goal } = derivePlanTitleAndGoal(prompt);
    if (!buId || !title || !goal) return;
    setStatusMessage('');
    const res = await writeAction.run(async ({ signal, isCurrent }) => {
      const created = await stage2Api.createPlan(
        buId,
        { title, goal, domain_pack: domainPack },
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return created;
    });
    if (res.ok) {
      setPlan(res.data);
      setIdeaNotes(res.data.goal);
      setPrompt('');
      onPlanUpdated(res.data);
      await onWorkspaceChanged();
    }
  }

  async function handleAnalyzeNotes() {
    const trimmed = ideaNotes.trim();
    if (!buId || !trimmed) return;
    const res = await analyzeAction.run(async ({ signal, isCurrent }) => {
      const data = await apiClient.askCollab(
        { question: trimmed, bu_ids: [buId] },
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return data;
    });
    if (res.ok) {
      setAiAnalysis(res.data);
    }
  }

  function toggleOption(q: PlanQuestion, optionId: string) {
    setSelectedByQ((prev) => {
      const current = prev[q.id] || [];
      if (!q.allow_multi_select) {
        return { ...prev, [q.id]: [optionId] };
      }
      if (current.includes(optionId)) {
        return { ...prev, [q.id]: current.filter((id) => id !== optionId) };
      }
      return { ...prev, [q.id]: [...current, optionId] };
    });
  }

  async function handleSubmitAnswer(q: PlanQuestion) {
    if (!plan || !buId) return;
    const selected = selectedByQ[q.id] || [];
    const otherText = (otherByQ[q.id] || '').trim();
    if (selected.length === 0 && !otherText) {
      writeAction.setError(new Error('請至少選擇一個選項，或在補充欄位輸入您的看法。'));
      return;
    }
    const prevStatus = plan.status;
    setStatusMessage('');
    const res = await writeAction.run(async ({ signal, isCurrent }) => {
      const updated = await stage2Api.answerQuestion(
        buId,
        plan.plan_id,
        plan.etag,
        {
          question_id: q.id,
          selected_options: selected,
          other_text: otherText || undefined,
          answered_role: user.roles[0] || '',
        },
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return updated;
    });
    if (res.ok) {
      setPlan(res.data);
      onPlanUpdated(res.data);
      const wasReopened =
        (prevStatus === 'ready' || prevStatus === 'applied') &&
        res.data.status === 'clarifying';
      setStatusMessage(
        wasReopened
          ? `已補答並將計畫退回至「${humanizeLayer(res.data.layer)}」重新檢視規格草案，確認後請點選「確認推進」`
          : res.data.status === 'ready'
            ? '已完成所有釐清問題！請檢視右側「規格樹與影響範圍」，確認無誤後即可套用計畫。'
            : `已記錄您的回答，目前進入「${humanizeLayer(res.data.layer)}」階段。`,
      );
      await onWorkspaceChanged();
    }
  }

  async function handleSkipQuestion(q: PlanQuestion) {
    if (!plan || !buId) return;
    setStatusMessage('');
    const res = await writeAction.run(async ({ signal, isCurrent }) => {
      const updated = await stage2Api.skipQuestion(
        buId,
        plan.plan_id,
        q.id,
        plan.etag,
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return updated;
    });
    if (res.ok) {
      setPlan(res.data);
      onPlanUpdated(res.data);
      setStatusMessage(
        `已略過選答題「${q.prompt}」（已鎖定），目前維持於「${humanizeLayer(res.data.layer)}」階段。`,
      );
      await onWorkspaceChanged();
    }
  }

  async function handleAdvancePlanLayer() {
    if (!plan || !buId) return;
    setStatusMessage('');
    const res = await writeAction.run(async ({ signal, isCurrent }) => {
      const updated = await stage2Api.advancePlanLayer(
        buId,
        plan.plan_id,
        plan.etag,
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return updated;
    });
    if (res.ok) {
      setPlan(res.data);
      onPlanUpdated(res.data);
      setStatusMessage(
        res.data.status === 'ready'
          ? '已完成釐清！計畫已進入規格確認狀態，請檢視右側「規格樹與影響範圍」後套用計畫。'
          : `已推進至「${humanizeLayer(res.data.layer)}」階段。`,
      );
      await onWorkspaceChanged();
    }
  }

  async function handleApplyPlan() {
    const expectedKey = buildPreviewKey(plan, preview);
    const digestsReadyForApply =
      Boolean(computedDigests) &&
      Boolean(expectedKey) &&
      previewForKey === expectedKey &&
      digestsForPreviewKey === expectedKey;
    if (
      !plan ||
      !buId ||
      !preview ||
      previewAction.loading ||
      previewAction.error ||
      preview.plan_id !== plan.plan_id ||
      !digestsReadyForApply ||
      !computedDigests
    ) {
      return;
    }
    const evidenceInputs = {
      specManifest,
      baseCommit,
      migrationPlanText,
      migrationPlanDigest,
    };
    const reqs = evaluateEvidenceRequirements(plan.node_drafts, evidenceInputs, computedDigests);
    if (reqs.missingFields.length > 0) {
      writeAction.setError(new Error('請先填寫「客戶遷移說明」後再套用計畫。'));
      return;
    }
    setStatusMessage('');
    const draftBindings = buildVerifiedDraftBindings(plan, evidenceInputs, computedDigests);
    const res = await writeAction.run(async ({ signal, isCurrent }) => {
      const applied = await stage2Api.applyPlan(
        buId,
        plan.plan_id,
        plan.etag,
        {
          draft_bindings: draftBindings,
          confirmation_note: `Applied plan ${plan.title} via AllWill workbench`,
        },
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return applied;
    });
    if (res.ok) {
      const mapping: Record<string, string> = {};
      for (const item of res.data.applied_nodes) {
        if (item.draft_id && item.target_node_id) {
          mapping[item.draft_id] = item.target_node_id;
        }
      }
      setAppliedNodeIdByDraftId((prev) => ({ ...prev, ...mapping }));
      setPlan(res.data.plan);
      onPlanUpdated(res.data.plan);
      const gateCount = res.data.opened_gates.length;
      setStatusMessage(
        gateCount > 0
          ? `已套用 ${res.data.applied_nodes.length} 項決策變更，並開啟 ${gateCount} 項待審查簽核項目。`
          : `已成功套用 ${res.data.applied_nodes.length} 項決策變更至工作區圖譜。`,
      );
      await onWorkspaceChanged();
    }
  }

  function handleSelectImpactNode(nodeId: string, node: ImpactPreviewNode) {
    const appliedTargetId = node.draft_id ? appliedNodeIdByDraftId[node.draft_id] : undefined;
    const resolvedId = appliedTargetId || nodeId;
    const isPersistedNode = Boolean(appliedTargetId) || node.current_version > 0 || !node.draft_id;

    if (isPersistedNode) {
      setSelectedDraftPreview(null);
      if (onSelectNode) {
        onSelectNode(resolvedId);
      } else {
        setDrawerNodeId(resolvedId);
      }
      return;
    }

    setSelectedDraftPreview(node);
  }

  if (!plan) {
    return (
      <PlanCreateForm
        buId={buId}
        prompt={prompt}
        domainPack={domainPack}
        loading={writeAction.loading}
        error={writeAction.error}
        onPromptChange={setPrompt}
        onDomainPackChange={setDomainPack}
        onSubmit={handleCreatePlan}
      />
    );
  }

  const pendingQuestions = plan.questions.filter((q) => q.status === 'pending');
  const answeredQuestions = plan.questions.filter((q) => q.status === 'answered');
  const skippedQuestions = plan.questions.filter((q) => q.status === 'skipped');
  const allCurrentLayerRequiredAnswered = plan.questions
    .filter((q) => q.layer === plan.layer && q.required === true)
    .every((q) => q.status === 'answered');
  const canAdvanceLayer =
    plan.status === 'clarifying' && allCurrentLayerRequiredAnswered;
  const layerOrder = ['business', 'product', 'technical'];
  const activeLayerIdx = layerOrder.indexOf(plan.layer);
  const currentStep = resolveCurrentStep(plan);

  const evidenceInputs = {
    specManifest,
    baseCommit,
    migrationPlanText,
    migrationPlanDigest,
  };
  const evidenceReqs = evaluateEvidenceRequirements(
    plan.node_drafts,
    evidenceInputs,
    computedDigests,
  );
  const gate1Defaults = deriveGate1Defaults(plan, computedDigests);
  const expectedPreviewKey = buildPreviewKey(plan, preview);
  const digestsReady =
    Boolean(computedDigests) &&
    Boolean(expectedPreviewKey) &&
    previewForKey === expectedPreviewKey &&
    digestsForPreviewKey === expectedPreviewKey;
  const canApplyPlan =
    plan.status === 'ready' &&
    !writeAction.loading &&
    preview !== null &&
    !previewAction.loading &&
    !previewAction.error &&
    preview.plan_id === plan.plan_id &&
    digestsReady &&
    evidenceReqs.missingFields.length === 0;

  const matchedDraft = selectedDraftPreview?.draft_id
    ? plan.node_drafts.find((d) => d.id === selectedDraftPreview.draft_id)
    : undefined;

  const aiActivityLabel = analyzeAction.loading
    ? '正在閱讀筆記與歷史決策...'
    : writeAction.loading
      ? '正在更新問卷與規格草案...'
      : previewAction.loading
        ? '正在比對工作區影響範圍...'
        : humanizePlanStatus(plan.status);

  const stepItems: Array<{ key: WorkbenchStep; title: string; subtitle: string; done: boolean }> = [
    { key: 'plan', title: '1. Plan', subtitle: '想法與脈絡整理', done: true },
    {
      key: 'clarify',
      title: '2. Clarify',
      subtitle: '商業 → 產品 → 技術釐清',
      done: plan.status === 'ready' || plan.status === 'applied',
    },
    {
      key: 'spec',
      title: '3. Spec',
      subtitle: '規格樹與發佈審查',
      done: plan.status === 'applied',
    },
  ];

  return (
    <div className="form-stack" data-testid="s2-plan-workbench">
      {/* Progressive Plan -> Clarify -> Spec Header */}
      <div className="s2-card form-stack">
        <div
          className="row-actions"
          data-testid="s2-plan-steps"
          style={{ justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}
        >
          <div className="row-actions" style={{ flexWrap: 'wrap', gap: 8 }}>
            {stepItems.map((step) => {
              const isActive = currentStep === step.key;
              const cls = `s2-layer-step ${isActive ? 'active' : ''} ${step.done ? 'done' : ''}`;
              return (
                <div
                  key={step.key}
                  className={cls}
                  data-testid={`s2-step-${step.key}`}
                  style={{ padding: '6px 12px', minWidth: 160 }}
                >
                  <div className="item-meta" style={{ gap: 8 }}>
                    <strong>{step.title}</strong>
                    <span className="s2-muted" style={{ fontSize: 11.5 }}>
                      {step.done ? '已完成' : isActive ? '進行中' : '待進行'}
                    </span>
                  </div>
                  <div className="s2-muted" style={{ fontSize: 11.5 }}>
                    {step.subtitle}
                  </div>
                </div>
              );
            })}
          </div>
          <span
            className={`badge ${plan.status === 'applied' ? 's2-badge-new' : plan.status === 'ready' ? 's2-badge-stale' : ''}`}
            data-testid="s2-plan-status"
            data-status={plan.status}
          >
            {humanizePlanStatus(plan.status)}
          </span>
        </div>

        <div>
          <h2 className="s2-section-title">{plan.title}</h2>
          <div className="s2-muted" style={{ marginTop: 4, whiteSpace: 'pre-wrap' }}>
            {plan.goal}
          </div>
        </div>

        {statusMessage ? (
          <div className="alert alert-ok" data-testid="s2-apply-result">
            {statusMessage}
          </div>
        ) : null}

        <HumanizedErrorBanner error={writeAction.error || previewAction.error} />
      </div>

      <div className="s2-workbench-grid">
        {/* Column 1 (Plan): Conversational Notes, Real-API AI Activity & Layer Progress */}
        <aside className="s2-card form-stack" data-testid="s2-plan-layers">
          <div className="form-stack" data-testid="plan-idea-notes">
            <div className="item-meta">
              <h3 className="s2-section-title">對話與脈絡筆記</h3>
              <button
                type="button"
                className="btn btn-sm"
                data-testid="plan-analyze-notes-btn"
                disabled={analyzeAction.loading || !ideaNotes.trim() || !buId}
                onClick={() => void handleAnalyzeNotes()}
              >
                {analyzeAction.loading ? 'AI 閱讀中...' : '請 AI 分析脈絡'}
              </button>
            </div>
            <div className="s2-muted">補充想法、客戶原話或會議重點，讓 AI 協助比對既有決策</div>
            <textarea
              className="textarea"
              rows={3}
              data-testid="plan-idea-notes-input"
              placeholder="補充客戶需求背景、限制條件或會議紀錄..."
              value={ideaNotes}
              onChange={(e) => setIdeaNotes(e.target.value)}
            />
          </div>

          <div className="s2-divider" />

          <div className="s2-card-elevated form-stack" data-testid="plan-ai-progress">
            <div className="item-meta">
              <strong>AI 即時閱讀與分析</strong>
              <span className="badge">{aiActivityLabel}</span>
            </div>
            {analyzeAction.loading ? (
              <div className="s2-muted">AI 正在閱讀您提供的筆記並搜尋授權工作區脈絡...</div>
            ) : null}
            <HumanizedErrorBanner error={analyzeAction.error} />
            {aiAnalysis ? (
              <div className="s2-muted" data-testid="plan-ai-analysis-result">
                <div>
                  <strong>AI 脈絡分析摘要</strong>
                </div>
                <div style={{ whiteSpace: 'pre-wrap', marginTop: 4, color: 'var(--ink)' }}>
                  {aiAnalysis.answer}
                </div>
                {aiAnalysis.citations && aiAnalysis.citations.length > 0 ? (
                  <div style={{ marginTop: 6 }}>
                    參考脈絡：
                    {aiAnalysis.citations
                      .map((c) => `${c.title}（${humanizeNodeType(c.node_type)}）`)
                      .join('、')}
                  </div>
                ) : null}
              </div>
            ) : null}
            <div className="s2-muted">
              目前釐清階段：<strong>{humanizeLayer(plan.layer)}</strong>（已答{' '}
              {answeredQuestions.length}
              {skippedQuestions.length > 0 ? ` · 已略過 ${skippedQuestions.length}` : ''} / 共{' '}
              {plan.questions.length} 題）
            </div>
            <div className="s2-muted">
              已整理 <strong>{plan.node_drafts.length}</strong> 項規格草案 · 影響{' '}
              <strong>{preview?.nodes.length ?? 0}</strong> 個決策項目
            </div>
          </div>

          <div className="s2-divider" />

          <h3 className="s2-section-title">三階段釐清進度</h3>
          {LAYERS.map((layer, idx) => {
            const isCurrent = plan.layer === layer.key && plan.status === 'clarifying';
            const isDone = plan.status !== 'clarifying' || idx < activeLayerIdx;
            const cls = `s2-layer-step ${isCurrent ? 'active' : ''} ${isDone ? 'done' : ''}`;
            return (
              <div key={layer.key} className={cls} data-layer={layer.key}>
                <div className="item-meta">
                  <strong>{humanizeLayer(layer.key)}</strong>
                  <span className="s2-muted" style={{ fontSize: 11.5 }}>
                    {isDone ? '已完成' : isCurrent ? '進行中' : '待進行'}
                  </span>
                </div>
                <div className="s2-muted">{humanizeLayerOwner(layer.key)}</div>
              </div>
            );
          })}

          {answeredQuestions.length > 0 ? (
            <>
              <div className="s2-divider" />
              <div className="form-stack" style={{ gap: 8 }}>
                <div className="s2-muted">對話紀錄（已確認 {answeredQuestions.length} 題）</div>
                {answeredQuestions.map((q) => {
                  const ans = plan.answers.find((a) => a.question_id === q.id);
                  const chosenLabels = ans
                    ? resolveOptionLabels(q, ans.selected_options)
                    : '';
                  return (
                    <div key={q.id} className="s2-card-elevated" style={{ padding: 10 }}>
                      <div style={{ fontSize: 12.5, fontWeight: 600 }}>{q.prompt}</div>
                      {ans ? (
                        <div className="s2-muted" style={{ marginTop: 4 }}>
                          回答：{chosenLabels || '未選固定選項'}
                          {ans.other_text ? `；補充：${ans.other_text}` : ''}
                          {' · '}由 {humanizeRole(ans.answered_role)} 回覆
                        </div>
                      ) : null}
                    </div>
                  );
                })}
              </div>
            </>
          ) : null}
        </aside>

        {/* Column 2 (Clarify): Focused Structured Questionnaire Cards */}
        <section className="s2-card form-stack">
          <div className="s2-section-header" style={{ marginBottom: 4 }}>
            <h3 className="s2-section-title">釐清問卷 ({pendingQuestions.length} 題待確認)</h3>
            <span className="s2-muted">目前身分：{humanizeRoles(user.roles)}</span>
          </div>

          {canAdvanceLayer ? (
            <div className="s2-human-callout">
              <div>
                <strong>
                  「{humanizeLayer(plan.layer)}」階段的必答題皆已確認完成。
                </strong>
              </div>
              <div className="s2-muted">
                {pendingQuestions.length > 0
                  ? '您可繼續回答或略過剩餘選答題，或直接點選下方按鈕推進階段。'
                  : '請檢視規格草案與討論紀錄，確認無誤後點選下方按鈕推進。'}
              </div>
              <div className="row-actions" style={{ marginTop: 4 }}>
                <button
                  type="button"
                  className="btn btn-primary btn-sm"
                  data-testid="s2-advance-layer-btn"
                  disabled={writeAction.loading}
                  onClick={() => void handleAdvancePlanLayer()}
                >
                  {plan.layer === 'technical'
                    ? '確認完成釐清（進入規格確認）'
                    : '確認推進至下一階段'}
                </button>
              </div>
            </div>
          ) : null}

          {pendingQuestions.length === 0 ? (
            <div className="s2-card-elevated form-stack">
              {plan.status === 'clarifying' ? (
                <>
                  <strong>目前沒有待確認的釐清問題。</strong>
                  <div className="s2-muted">
                    目前階段尚在釐清中，確認規格草案後請點選上方推進按鈕進入下一階段。
                  </div>
                </>
              ) : (
                <>
                  <strong>所有釐清問題皆已確認完成。</strong>
                  <div className="s2-muted">
                    請檢視右側「規格樹與影響範圍」確認新增與受影響的決策內容，準備好後即可套用計畫。
                  </div>
                </>
              )}
            </div>
          ) : (
            pendingQuestions.map((q) => {
              const chosen = selectedByQ[q.id] || [];
              const isReopenNoticeVisible =
                plan.status === 'ready' || plan.status === 'applied';
              return (
                <article
                  key={q.id}
                  className="s2-question-card"
                  data-testid={`s2-question-card-${q.id}`}
                  data-layer={q.layer}
                  data-question-id={q.id}
                >
                  <div className="item-meta">
                    <span className="badge">{humanizeLayer(q.layer)}</span>
                    {q.target_role ? (
                      <span className="badge">建議回答：{humanizeRole(q.target_role)}</span>
                    ) : null}
                    {q.required ? (
                      <span className="badge s2-badge-stale">必答</span>
                    ) : (
                      <span className="badge">選答</span>
                    )}
                  </div>
                  <div style={{ fontWeight: 600 }}>{q.prompt}</div>

                  {isReopenNoticeVisible ? (
                    <div className="s2-sod-notice">
                      補答此選答題會將計畫退回至對應階段並重算規格草案，須再次確認推進
                    </div>
                  ) : null}

                  {aiAnalysis?.citations && aiAnalysis.citations.length > 0 ? (
                    <div className="s2-muted" style={{ fontSize: 12 }}>
                      相關脈絡出處：
                      {aiAnalysis.citations
                        .slice(0, 2)
                        .map((c) => `${c.title}（${humanizeNodeType(c.node_type)}）`)
                        .join('、')}
                    </div>
                  ) : null}

                  <div className="form-stack" style={{ gap: 6 }}>
                    {q.options.map((opt) => (
                      <label key={opt.id} className="s2-option-row">
                        <input
                          type={q.allow_multi_select ? 'checkbox' : 'radio'}
                          name={`q-${q.id}`}
                          data-testid={`s2-q-opt-${q.id}-${opt.id}`}
                          checked={chosen.includes(opt.id)}
                          onChange={() => toggleOption(q, opt.id)}
                        />
                        <span>
                          <strong>{opt.label}</strong>
                          {opt.description ? (
                            <span className="s2-muted"> — {opt.description}</span>
                          ) : null}
                        </span>
                      </label>
                    ))}
                  </div>

                  {q.allow_other ? (
                    <input
                      className="input"
                      data-testid={`s2-q-other-${q.id}`}
                      placeholder="其他補充說明或背景細節（選填）"
                      value={otherByQ[q.id] || ''}
                      onChange={(e) =>
                        setOtherByQ((prev) => ({ ...prev, [q.id]: e.target.value }))
                      }
                    />
                  ) : null}

                  <div className="row-actions">
                    <button
                      type="button"
                      className="btn btn-primary btn-sm"
                      data-testid={`s2-q-submit-${q.id}`}
                      disabled={writeAction.loading}
                      onClick={() => void handleSubmitAnswer(q)}
                    >
                      確認送出回答
                    </button>
                    {!q.required && plan.status !== 'archived' ? (
                      <button
                        type="button"
                        className="btn btn-sm"
                        data-testid={`s2-q-skip-${q.id}`}
                        disabled={writeAction.loading}
                        onClick={() => void handleSkipQuestion(q)}
                      >
                        略過此題
                      </button>
                    ) : null}
                  </div>
                </article>
              );
            })
          )}

          {skippedQuestions.length > 0 ? (
            <div className="form-stack" style={{ marginTop: 8 }}>
              <div className="s2-divider" />
              <div className="s2-muted">
                已略過題目（{skippedQuestions.length} 題，已鎖定不可再作答）
              </div>
              {skippedQuestions.map((q) => (
                <article
                  key={q.id}
                  className="s2-card-elevated form-stack"
                  data-testid={`s2-question-skipped-${q.id}`}
                  data-layer={q.layer}
                  data-question-id={q.id}
                  style={{ gap: 6, opacity: 0.85 }}
                >
                  <div className="item-meta">
                    <span className="badge">{humanizeLayer(q.layer)}</span>
                    <span className="badge s2-badge-unchanged">已略過（已鎖定）</span>
                  </div>
                  <div style={{ fontWeight: 600 }}>{q.prompt}</div>
                  <div className="s2-muted">此選答題已略過並鎖定，不可再作答。</div>
                </article>
              ))}
            </div>
          ) : null}
        </section>

        {/* Column 3 (Spec / Impact): Mindmap/FileTree + Publish/Apply + Inline Gates */}
        <div className="form-stack">
          <Mindmap
            preview={preview}
            loading={previewAction.loading}
            onSelectNode={handleSelectImpactNode}
          />

          {selectedDraftPreview ? (
            <section className="s2-card form-stack" data-testid="s2-draft-preview-card">
              <div className="s2-section-header" style={{ marginBottom: 4 }}>
                <div className="item-meta">
                  <span className="badge s2-badge-new">草稿預覽</span>
                  <span className="badge">
                    {humanizeNodeType(selectedDraftPreview.node_type)}
                  </span>
                </div>
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() => setSelectedDraftPreview(null)}
                >
                  關閉預覽
                </button>
              </div>
              <div style={{ fontWeight: 600 }}>{selectedDraftPreview.title}</div>
              <div className="s2-muted">{selectedDraftPreview.summary}</div>
              {matchedDraft?.why_context ? (
                <div className="s2-muted">設計緣由：{matchedDraft.why_context}</div>
              ) : null}
              {selectedDraftPreview.active_paying_customers > 0 ? (
                <div className="s2-sod-notice">
                  此項目目前影響 {selectedDraftPreview.active_paying_customers} 位付費客戶。
                </div>
              ) : null}
              <div className="s2-muted">
                此項目為尚未發佈的規劃草稿；完成下方「套用並發佈計畫」後，即可開啟完整討論留言與修訂抽屜。
              </div>
            </section>
          ) : null}

          <section className="s2-card form-stack">
            <div className="s2-section-header" style={{ marginBottom: 4 }}>
              <div>
                <h3 className="s2-section-title">發佈確認與審查簽核</h3>
                <div className="s2-muted">
                  套用後將更新工作區決策圖譜，高風險變更會自動送交對應角色審查
                </div>
              </div>
              {plan.status === 'ready' ? (
                <button
                  type="button"
                  className="btn btn-primary btn-sm"
                  data-testid="s2-apply-plan-btn"
                  disabled={!canApplyPlan}
                  onClick={() => void handleApplyPlan()}
                >
                  {writeAction.loading ? '正在套用...' : '套用並發佈計畫'}
                </button>
              ) : null}
            </div>

            {plan.status === 'ready' ? (
              <div className="s2-card-elevated form-stack" data-testid="s2-gate-evidence-form">
                {evidenceReqs.needsDropMigration ? (
                  <div className="field">
                    <label className="field-label" htmlFor="s2-migration-plan-input">
                      客戶遷移說明（必填）
                    </label>
                    <div className="s2-muted" style={{ marginBottom: 4 }}>
                      本計畫包含下線或終止既有付費客戶正在使用的承諾，請說明團隊將如何協助客戶遷移與過渡：
                    </div>
                    <textarea
                      id="s2-migration-plan-input"
                      data-testid="s2-migration-plan-input"
                      className="textarea"
                      rows={3}
                      placeholder="例如：提前 30 天通知客戶、提供一鍵匯入替代方案與專人遷移協助..."
                      value={migrationPlanText}
                      onChange={(e) => setMigrationPlanText(e.target.value)}
                    />
                  </div>
                ) : (
                  <div className="s2-muted">
                    系統已自動備妥合規檢查與規格比對資訊，確認右側影響範圍後即可直接按「套用並發佈計畫」。
                  </div>
                )}

                {evidenceReqs.missingFields.length > 0 ? (
                  <div className="s2-sod-notice" data-testid="s2-evidence-missing-notice">
                    請先填寫「客戶遷移說明」，系統將自動產生合規查驗紀錄後再套用計畫。
                  </div>
                ) : null}

                <details
                  className="s2-drawer-advanced"
                  data-testid="s2-advanced-compliance-details"
                >
                  <summary>進階／合規詳情</summary>
                  <div className="s2-drawer-advanced-body form-stack">
                    <div className="s2-muted">
                      計畫識別碼：<span className="mono">{plan.plan_id}</span> · 版本 v{plan.version}
                    </div>
                    <div className="s2-muted">
                      群組邊界：<span className="mono">{plan.visibility_group}</span> · 來源群組：
                      <span className="mono">
                        {(plan.source_groups || []).join(', ') || plan.visibility_group}
                      </span>
                    </div>
                    {computedDigests?.impactGraphDigest ? (
                      <div className="s2-muted mono" style={{ wordBreak: 'break-all' }}>
                        impact_graph_digest: {computedDigests.impactGraphDigest}
                      </div>
                    ) : null}

                    {evidenceReqs.needsGate1 ? (
                      <>
                        <div className="field">
                          <label className="field-label" htmlFor="evidence-spec-manifest">
                            Spec Manifest（選填覆寫，預設自動推導）
                          </label>
                          <input
                            id="evidence-spec-manifest"
                            data-testid="evidence-spec-manifest"
                            className="input"
                            placeholder={gate1Defaults.specManifest}
                            value={specManifest}
                            onChange={(e) => setSpecManifest(e.target.value)}
                          />
                        </div>
                        <div className="field">
                          <label className="field-label" htmlFor="evidence-base-commit">
                            Base Git Commit SHA（選填覆寫，預設自動推導）
                          </label>
                          <input
                            id="evidence-base-commit"
                            data-testid="evidence-base-commit"
                            className="input"
                            placeholder={gate1Defaults.baseCommit}
                            value={baseCommit}
                            onChange={(e) => setBaseCommit(e.target.value)}
                          />
                        </div>
                      </>
                    ) : null}

                    {evidenceReqs.needsDropMigration ? (
                      <div className="field">
                        <label className="field-label" htmlFor="evidence-migration-plan">
                          Customer Migration Plan Digest（選填覆寫）
                        </label>
                        <input
                          id="evidence-migration-plan"
                          data-testid="evidence-migration-plan"
                          className="input"
                          placeholder="留空時將由上方「客戶遷移說明」自動計算 SHA-256"
                          value={migrationPlanDigest}
                          onChange={(e) => setMigrationPlanDigest(e.target.value)}
                        />
                      </div>
                    ) : null}
                  </div>
                </details>
              </div>
            ) : null}

            {plan.status === 'clarifying' ? (
              <div className="s2-muted">
                請先完成「商業 → 產品 → 技術」三階段的必填釐清問題，完成後即可發佈計畫。
              </div>
            ) : null}

            <div className="form-stack" data-testid="s2-plan-inline-gates">
              {inlineGates.length === 0 ? (
                <div className="s2-muted">目前沒有待簽核的審查項目。</div>
              ) : (
                inlineGates.map((gate) => (
                  <InlineGateCard
                    key={gate.gate_decision_id}
                    buId={buId}
                    gate={gate}
                    onSelectTarget={(targetNodeId) => {
                      setSelectedDraftPreview(null);
                      if (onSelectNode) {
                        onSelectNode(targetNodeId);
                      } else {
                        setDrawerNodeId(targetNodeId);
                      }
                    }}
                    onDecided={async () => {
                      await loadPreviewAndGates(plan);
                      await onWorkspaceChanged();
                    }}
                  />
                ))
              )}
            </div>
          </section>
        </div>
      </div>

      {!onSelectNode ? (
        <NodeDetailDrawer
          buId={buId}
          nodeId={drawerNodeId}
          user={user}
          onClose={() => setDrawerNodeId(null)}
          onNodeUpdated={async () => {
            await loadPreviewAndGates(plan);
            await onWorkspaceChanged();
          }}
          onGateDecided={async () => {
            await loadPreviewAndGates(plan);
            await onWorkspaceChanged();
          }}
        />
      ) : null}
    </div>
  );
}
