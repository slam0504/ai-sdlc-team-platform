import { useCallback, useEffect, useState, type FormEvent } from 'react';
import { apiClient } from '../api/client';
import { ProblemAlert } from '../components/ProblemAlert';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type { CollabAskResponse, UserInfo } from '../types/api';
import {
  stage2Api,
  type ImpactPreviewResponse,
  type InlineGateItem,
  type PlanDetail,
  type PlanQuestion,
} from './api';
import {
  buildPreviewKey,
  buildVerifiedDraftBindings,
  computePlanDigests,
  evaluateEvidenceRequirements,
  type ComputedDraftDigests,
} from './gateEvidence';
import { InlineGateCard } from './InlineGateCard';
import { Mindmap } from './Mindmap';
import { PlanCreateForm } from './PlanCreateForm';

interface PlanWorkbenchProps {
  buId: string;
  user: UserInfo;
  initialPlan: PlanDetail | null;
  onPlanUpdated: (plan: PlanDetail) => void;
  onWorkspaceChanged: () => Promise<void>;
}

const LAYERS: Array<{ key: 'business' | 'product' | 'technical'; label: string; owner: string }> = [
  { key: 'business', label: 'Business', owner: 'Seller / BU Owner' },
  { key: 'product', label: 'Product', owner: 'Operations / Product' },
  { key: 'technical', label: 'Technical', owner: 'Builder / Engineering' },
];

export function PlanWorkbench({
  buId,
  user,
  initialPlan,
  onPlanUpdated,
  onWorkspaceChanged,
}: PlanWorkbenchProps) {
  const [plan, setPlan] = useState<PlanDetail | null>(initialPlan);
  const [title, setTitle] = useState('');
  const [goal, setGoal] = useState('');
  const [selectedByQ, setSelectedByQ] = useState<Record<string, string[]>>({});
  const [otherByQ, setOtherByQ] = useState<Record<string, string>>({});
  const [preview, setPreview] = useState<ImpactPreviewResponse | null>(null);
  const [previewForKey, setPreviewForKey] = useState('');
  const [inlineGates, setInlineGates] = useState<InlineGateItem[]>([]);
  const [appliedGateIds, setAppliedGateIds] = useState<string[]>([]);
  const [statusMessage, setStatusMessage] = useState('');
  const [ideaNotes, setIdeaNotes] = useState(initialPlan?.goal || '');
  const [aiAnalysis, setAiAnalysis] = useState<CollabAskResponse | null>(null);
  const [specManifest, setSpecManifest] = useState('');
  const [baseCommit, setBaseCommit] = useState('');
  const [migrationPlanDigest, setMigrationPlanDigest] = useState('');
  const [computedDigests, setComputedDigests] = useState<ComputedDraftDigests | null>(null);
  const [digestsForPreviewKey, setDigestsForPreviewKey] = useState('');

  const previewAction = useAbortableAction();
  const writeAction = useAbortableAction();
  const analyzeAction = useAbortableAction();

  useEffect(() => {
    setPlan(initialPlan);
  }, [initialPlan]);

  useEffect(() => {
    setIdeaNotes(initialPlan?.goal || '');
    setAiAnalysis(null);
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
          stage2Api.listInlineGates(buId, 'pending', signal),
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
    if (!buId || !title.trim() || !goal.trim()) return;
    setStatusMessage('');
    const trimmedNotes = ideaNotes.trim();
    const combinedGoal = trimmedNotes
      ? `${goal.trim()}\n\nNotes:\n${trimmedNotes}`
      : goal.trim();
    const res = await writeAction.run(async ({ signal, isCurrent }) => {
      const created = await stage2Api.createPlan(
        buId,
        { title: title.trim(), goal: combinedGoal },
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return created;
    });
    if (res.ok) {
      setPlan(res.data);
      setTitle('');
      setGoal('');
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
      writeAction.setError(new Error('Select at least one option or provide an Other response.'));
      return;
    }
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
      setStatusMessage(`Answer recorded. Current layer: ${res.data.layer} (${res.data.status}).`);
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
    const evidenceInputs = { specManifest, baseCommit, migrationPlanDigest };
    const reqs = evaluateEvidenceRequirements(plan.node_drafts, evidenceInputs, computedDigests);
    if (reqs.missingFields.length > 0) {
      writeAction.setError(
        new Error(`Missing required gate evidence: ${reqs.missingFields.join(', ')}`),
      );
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
          confirmation_note: `Applied plan ${plan.plan_id} via AllWill workbench`,
        },
        signal,
      );
      if (!isCurrent()) throw new DOMException('Aborted', 'AbortError');
      return applied;
    });
    if (res.ok) {
      setPlan(res.data.plan);
      setAppliedGateIds((res.data.opened_gates || []).map((g) => g.gate_decision_id));
      onPlanUpdated(res.data.plan);
      setStatusMessage(
        `Applied ${res.data.applied_nodes.length} nodes and opened ${res.data.opened_gates.length} gates.`,
      );
      await onWorkspaceChanged();
    }
  }

  if (!plan) {
    return (
      <PlanCreateForm
        buId={buId}
        title={title}
        goal={goal}
        ideaNotes={ideaNotes}
        loading={writeAction.loading}
        error={writeAction.error}
        onTitleChange={setTitle}
        onGoalChange={setGoal}
        onIdeaNotesChange={setIdeaNotes}
        onSubmit={handleCreatePlan}
      />
    );
  }

  const pendingQuestions = plan.questions.filter((q) => q.status !== 'answered');
  const answeredQuestions = plan.questions.filter((q) => q.status === 'answered');
  const layerOrder = ['business', 'product', 'technical'];
  const activeLayerIdx = layerOrder.indexOf(plan.layer);
  const evidenceInputs = { specManifest, baseCommit, migrationPlanDigest };
  const evidenceReqs = evaluateEvidenceRequirements(
    plan.node_drafts,
    evidenceInputs,
    computedDigests,
  );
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

  const visibleInlineGates =
    appliedGateIds.length > 0
      ? inlineGates.filter((g) => appliedGateIds.includes(g.gate_decision_id))
      : inlineGates;

  return (
    <div className="form-stack" data-testid="s2-plan-workbench">
      <div className="s2-card">
        <div className="s2-section-header" style={{ marginBottom: 4 }}>
          <div>
            <h2 className="s2-section-title">{plan.title}</h2>
            <div className="s2-muted">{plan.goal}</div>
          </div>
          <div className="row-actions">
            <span className="badge" data-testid="s2-plan-status">
              {plan.status}
            </span>
            <span className="mono">{plan.plan_id} · v{plan.version}</span>
            <span className="badge">{plan.visibility_group}</span>
          </div>
        </div>
        {statusMessage ? (
          <div className="alert alert-ok" style={{ marginTop: 10 }} data-testid="s2-apply-result">
            {statusMessage}
          </div>
        ) : null}
        <ProblemAlert error={writeAction.error || previewAction.error} />
      </div>

      <div className="s2-workbench-grid">
        {/* Column 1: Idea/Notes, AI Reading/Analysis Progress & Interview Layers */}
        <aside className="s2-card form-stack" data-testid="s2-plan-layers">
          <div className="form-stack" data-testid="plan-idea-notes">
            <div className="item-meta">
              <h3 className="s2-section-title">Idea / Notes</h3>
              <button
                type="button"
                className="btn btn-sm"
                data-testid="plan-analyze-notes-btn"
                disabled={analyzeAction.loading || !ideaNotes.trim() || !buId}
                onClick={() => void handleAnalyzeNotes()}
              >
                {analyzeAction.loading ? 'Analyzing...' : 'Analyze notes'}
              </button>
            </div>
            <div className="s2-muted">Original goal and working context notes</div>
            <textarea
              className="textarea"
              rows={3}
              data-testid="plan-idea-notes-input"
              placeholder="Capture idea nuances, customer quotes, or scope notes..."
              value={ideaNotes}
              onChange={(e) => setIdeaNotes(e.target.value)}
            />
          </div>

          <div className="s2-divider" />

          <div className="s2-card-elevated form-stack" data-testid="plan-ai-progress">
            <div className="item-meta">
              <strong>AI Reading & Analysis</strong>
              <span className="badge">
                {analyzeAction.loading
                  ? 'Reading notes & context...'
                  : previewAction.loading
                    ? 'Reading...'
                    : plan.status}
              </span>
            </div>
            {analyzeAction.loading ? (
              <div className="s2-muted">Reading notes & context...</div>
            ) : null}
            <ProblemAlert error={analyzeAction.error} />
            {aiAnalysis ? (
              <div className="s2-muted" data-testid="plan-ai-analysis-result">
                <div>
                  <strong>Context analysis</strong> ({aiAnalysis.provider} · {aiAnalysis.model})
                </div>
                <div style={{ whiteSpace: 'pre-wrap', marginTop: 4 }}>{aiAnalysis.answer}</div>
                {aiAnalysis.citations && aiAnalysis.citations.length > 0 ? (
                  <div style={{ marginTop: 4 }}>
                    Citations: {aiAnalysis.citations.map((c) => c.title).join(', ')}
                  </div>
                ) : null}
              </div>
            ) : null}
            <div className="s2-muted">
              Context groups: <span className="mono">{(plan.source_groups || []).join(', ') || plan.visibility_group}</span>
            </div>
            <div className="s2-muted">
              Analysis stage: <strong>{plan.layer}</strong> ({answeredQuestions.length}/{plan.questions.length} answered)
            </div>
            <div className="s2-muted">
              Drafts & graph: <strong>{plan.node_drafts.length}</strong> drafts ·{' '}
              <strong>{preview?.nodes.length ?? 0}</strong> nodes ·{' '}
              <strong>{preview?.edges.length ?? 0}</strong> edges
            </div>
          </div>

          <div className="s2-divider" />

          <h3 className="s2-section-title">Interview Layers</h3>
          {LAYERS.map((layer, idx) => {
            const isCurrent = plan.layer === layer.key && plan.status === 'clarifying';
            const isDone = plan.status !== 'clarifying' || idx < activeLayerIdx;
            const cls = `s2-layer-step ${isCurrent ? 'active' : ''} ${isDone ? 'done' : ''}`;
            return (
              <div key={layer.key} className={cls}>
                <div className="item-meta">
                  <strong>{layer.label}</strong>
                  <span className="mono">{layer.key}</span>
                </div>
                <div className="s2-muted">{layer.owner}</div>
                <div className="s2-muted">
                  {isDone ? 'Completed' : isCurrent ? 'Active layer' : 'Upcoming'}
                </div>
              </div>
            );
          })}
          {plan.source_feedback_id ? (
            <div className="s2-muted">
              Linked feedback: <span className="mono">{plan.source_feedback_id}</span>
            </div>
          ) : null}
        </aside>

        {/* Column 2: Active clarification questions */}
        <section className="s2-card form-stack">
          <div className="s2-section-header" style={{ marginBottom: 4 }}>
            <h3 className="s2-section-title">Clarify Questions ({pendingQuestions.length} open)</h3>
            <span className="s2-muted">Current role: {user.roles.join(', ')}</span>
          </div>

          {pendingQuestions.length === 0 ? (
            <div className="s2-card-elevated">
              <strong>All interview questions are answered.</strong>
              <div className="s2-muted" style={{ marginTop: 4 }}>
                Review the Decisions Impact graph on the right and apply the plan when ready.
              </div>
            </div>
          ) : (
            pendingQuestions.map((q) => {
              const chosen = selectedByQ[q.id] || [];
              return (
                <article
                  key={q.id}
                  className="s2-question-card"
                  data-testid={`s2-question-card-${q.id}`}
                  data-layer={q.layer}
                  data-question-id={q.id}
                >
                  <div className="item-meta">
                    <span className="badge">{q.layer}</span>
                    {q.target_role ? <span className="badge">Target: {q.target_role}</span> : null}
                    {q.required ? <span className="badge s2-badge-stale">Required</span> : null}
                  </div>
                  <div style={{ fontWeight: 600 }}>{q.prompt}</div>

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
                      placeholder="Other context or nuance (optional)"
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
                      Submit answer
                    </button>
                  </div>
                </article>
              );
            })
          )}

          {answeredQuestions.length > 0 ? (
            <div className="form-stack" style={{ marginTop: 8 }}>
              <div className="s2-muted">Answered ({answeredQuestions.length})</div>
              {answeredQuestions.map((q) => {
                const ans = plan.answers.find((a) => a.question_id === q.id);
                return (
                  <div key={q.id} className="s2-card-elevated">
                    <div className="item-meta">
                      <span className="badge s2-badge-new">{q.layer}</span>
                      <span>{q.prompt}</span>
                    </div>
                    {ans ? (
                      <div className="s2-muted" style={{ marginTop: 4 }}>
                        Selected: {ans.selected_options.join(', ') || 'none'}
                        {ans.other_text ? ` · Other: ${ans.other_text}` : ''}
                        {' · '}By {ans.answered_by} ({ans.answered_role})
                      </div>
                    ) : null}
                  </div>
                );
              })}
            </div>
          ) : null}
        </section>

        {/* Column 3: Decisions Impact Mindmap + Apply Plan + Inline Gate Cards */}
        <div className="form-stack">
          <Mindmap preview={preview} loading={previewAction.loading} />

          <section className="s2-card form-stack">
            <div className="s2-section-header" style={{ marginBottom: 4 }}>
              <h3 className="s2-section-title">Publish & Inline Gates</h3>
              {plan.status === 'ready' ? (
                <button
                  type="button"
                  className="btn btn-primary btn-sm"
                  data-testid="s2-apply-plan-btn"
                  disabled={!canApplyPlan}
                  onClick={() => void handleApplyPlan()}
                >
                  {writeAction.loading ? 'Applying...' : 'Apply plan'}
                </button>
              ) : null}
            </div>

            {plan.status === 'ready' ? (
              <div className="s2-card-elevated form-stack" data-testid="s2-gate-evidence-form">
                <strong>Gate Evidence & Content Digests</strong>
                {evidenceReqs.needsPromiseChange || evidenceReqs.needsDropMigration ? (
                  <div className="s2-muted mono" style={{ wordBreak: 'break-all' }}>
                    impact_graph_digest:{' '}
                    {computedDigests?.impactGraphDigest ||
                      (previewAction.error ? 'preview failed' : 'waiting for preview...')}
                  </div>
                ) : null}
                {evidenceReqs.needsGate1 ? (
                  <>
                    <div className="field">
                      <label className="field-label" htmlFor="evidence-spec-manifest">
                        Spec Manifest (Gate1 required)
                      </label>
                      <input
                        id="evidence-spec-manifest"
                        data-testid="evidence-spec-manifest"
                        className="input"
                        placeholder="e.g. specs/enterprise-sso-v1.yaml"
                        value={specManifest}
                        onChange={(e) => setSpecManifest(e.target.value)}
                      />
                    </div>
                    <div className="field">
                      <label className="field-label" htmlFor="evidence-base-commit">
                        Base Git Commit SHA (Gate1 required)
                      </label>
                      <input
                        id="evidence-base-commit"
                        data-testid="evidence-base-commit"
                        className="input"
                        placeholder="e.g. 40-char git commit SHA"
                        value={baseCommit}
                        onChange={(e) => setBaseCommit(e.target.value)}
                      />
                    </div>
                  </>
                ) : null}
                {evidenceReqs.needsDropMigration ? (
                  <div className="field">
                    <label className="field-label" htmlFor="evidence-migration-plan">
                      Customer Migration Plan Digest (Drop Paying Customer required)
                    </label>
                    <input
                      id="evidence-migration-plan"
                      data-testid="evidence-migration-plan"
                      className="input"
                      placeholder="e.g. sha256:<migration-plan-hash>"
                      value={migrationPlanDigest}
                      onChange={(e) => setMigrationPlanDigest(e.target.value)}
                    />
                  </div>
                ) : null}
                {evidenceReqs.missingFields.length > 0 ? (
                  <div className="s2-sod-notice" data-testid="s2-evidence-missing-notice">
                    Required evidence missing: {evidenceReqs.missingFields.join(', ')}
                  </div>
                ) : null}
              </div>
            ) : null}

            {plan.status === 'clarifying' ? (
              <div className="s2-muted">
                Complete required Business, Product, and Technical questions to unlock Apply plan.
              </div>
            ) : null}

            <div className="form-stack" data-testid="s2-plan-inline-gates">
              {visibleInlineGates.length === 0 ? (
                <div className="s2-muted">No pending inline gates for this business unit.</div>
              ) : (
                visibleInlineGates.map((gate) => (
                  <InlineGateCard
                    key={gate.gate_decision_id}
                    buId={buId}
                    gate={gate}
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
    </div>
  );
}
