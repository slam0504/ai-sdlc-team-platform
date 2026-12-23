import { ApiProblemError } from '../api/client';

interface ProblemAlertProps {
  error: unknown;
  testId?: string;
}

export function ProblemAlert({ error, testId }: ProblemAlertProps) {
  if (!error) return null;
  if (error instanceof ApiProblemError) {
    const p = error.problem;
    return (
      <div className="alert alert-err" role="alert" data-testid={testId || 'error-alert'}>
        <strong>{p.title || `HTTP ${p.status}`}</strong>
        {p.code ? <span className="mono"> [{p.code}]</span> : null}
        {p.detail ? <div>{p.detail}</div> : null}
      </div>
    );
  }
  const msg = error instanceof Error ? error.message : String(error);
  return (
    <div className="alert alert-err" role="alert" data-testid={testId || 'error-alert'}>
      {msg}
    </div>
  );
}
