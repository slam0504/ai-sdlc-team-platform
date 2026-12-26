import type { FormEvent } from 'react';
import { ProblemAlert } from '../components/ProblemAlert';

interface PlanCreateFormProps {
  buId: string;
  title: string;
  goal: string;
  ideaNotes: string;
  loading: boolean;
  error: unknown;
  onTitleChange: (value: string) => void;
  onGoalChange: (value: string) => void;
  onIdeaNotesChange: (value: string) => void;
  onSubmit: (e: FormEvent) => void;
}

export function PlanCreateForm({
  buId,
  title,
  goal,
  ideaNotes,
  loading,
  error,
  onTitleChange,
  onGoalChange,
  onIdeaNotesChange,
  onSubmit,
}: PlanCreateFormProps) {
  return (
    <section className="s2-card" data-testid="s2-plan-workbench">
      <div className="s2-section-header">
        <div>
          <h2 className="s2-section-title">Start a New Plan</h2>
          <div className="s2-muted">
            Begin a three-tier Business → Product → Technical clarification interview for {buId}
          </div>
        </div>
      </div>
      <ProblemAlert error={error} />
      <form className="form-stack" onSubmit={onSubmit} style={{ maxWidth: 640 }}>
        <div className="field">
          <label className="field-label" htmlFor="s2-plan-title-input">
            Plan title
          </label>
          <input
            id="s2-plan-title-input"
            data-testid="s2-plan-title-input"
            className="input"
            placeholder="e.g. Enterprise SSO Pre-Flight Validation"
            value={title}
            onChange={(e) => onTitleChange(e.target.value)}
            required
          />
        </div>
        <div className="field">
          <label className="field-label" htmlFor="s2-plan-goal-input">
            Goal and outcome
          </label>
          <textarea
            id="s2-plan-goal-input"
            data-testid="s2-plan-goal-input"
            className="textarea"
            placeholder="Describe the customer commitment or operational problem to resolve"
            value={goal}
            onChange={(e) => onGoalChange(e.target.value)}
            required
          />
        </div>
        <div className="field" data-testid="plan-idea-notes">
          <label className="field-label" htmlFor="s2-plan-notes-input">
            Idea / Meeting Notes (optional)
          </label>
          <textarea
            id="s2-plan-notes-input"
            data-testid="plan-idea-notes-input"
            className="textarea"
            rows={3}
            placeholder="Paste rough ideas or meeting notes to feed into Business questions..."
            value={ideaNotes}
            onChange={(e) => onIdeaNotesChange(e.target.value)}
          />
        </div>
        {loading ? (
          <div className="s2-card-elevated" data-testid="plan-ai-progress">
            <div className="item-meta">
              <strong>AI Reading & Analysis</strong>
              <span className="badge">Analyzing...</span>
            </div>
            <div className="s2-muted">Analyzing idea & generating Business questions...</div>
          </div>
        ) : null}
        <div>
          <button
            type="submit"
            className="btn btn-primary"
            data-testid="s2-create-plan-btn"
            disabled={loading || !buId}
          >
            {loading ? 'Creating plan...' : 'Create plan'}
          </button>
        </div>
      </form>
    </section>
  );
}
