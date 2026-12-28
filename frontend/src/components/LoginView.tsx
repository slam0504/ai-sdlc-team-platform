import { useEffect, useState, type FormEvent } from 'react';
import { apiClient } from '../api/client';
import { SEED_ACCOUNTS } from '../constants/domain';
import { useAbortableAction } from '../hooks/useAbortableAction';
import type { LoginResponse } from '../types/api';
import { GhostLinkLogo } from './GhostLinkLogo';
import { ProblemAlert } from './ProblemAlert';

interface LoginViewProps {
  initialError?: unknown;
  onAuthenticated: (login: LoginResponse) => void;
}

export function LoginView({ initialError, onAuthenticated }: LoginViewProps) {
  const [email, setEmail] = useState('');
  const authAction = useAbortableAction();

  useEffect(() => {
    if (initialError !== undefined) {
      authAction.setError(initialError);
    }
  }, [initialError, authAction.setError]);

  async function handleDevSubmit(e: FormEvent) {
    e.preventDefault();
    const res = await authAction.run(({ signal }) => apiClient.devLogin(email.trim(), signal));
    if (res.ok) {
      onAuthenticated(res.data);
    }
  }

  async function handleGoogleLogin() {
    const res = await authAction.run(
      ({ signal }) => apiClient.startGoogleLogin(signal),
      { keepLoadingOnSuccess: true },
    );
    if (res.ok) {
      window.location.assign(res.data.auth_url);
    }
  }

  return (
    <div className="login-shell">
      <div className="login-card">
        <div className="brand-group">
          <GhostLinkLogo size="lg" />
          <div>
            <div className="brand-title">GhostLink</div>
            <div className="brand-subtitle">神經網路協作節點 · Neural Sync Workspace</div>
          </div>
        </div>

        <ProblemAlert error={authAction.error} testId="login-error-alert" />

        <div className="form-stack">
          <button
            type="button"
            className="btn"
            data-testid="google-oauth-btn"
            disabled={authAction.loading}
            onClick={handleGoogleLogin}
          >
            使用 Google OAuth 登入
          </button>
        </div>

        <hr style={{ border: 0, borderTop: '1px solid var(--border)', margin: 0 }} />

        <form className="form-stack" onSubmit={handleDevSubmit}>
          <div className="field">
            <label className="field-label" htmlFor="login-email-input">
              本機開發假目錄登入信箱
            </label>
            <input
              id="login-email-input"
              data-testid="login-email-input"
              className="input"
              type="email"
              required
              placeholder="dev.builder@example.com"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
          </div>

          <button
            type="submit"
            className="btn btn-primary"
            data-testid="login-submit-btn"
            disabled={authAction.loading}
          >
            {authAction.loading ? '登入中...' : '登入工作台'}
          </button>
        </form>

        <div className="field">
          <div className="field-label">快速填入種子帳號</div>
          <div className="quick-accounts">
            {SEED_ACCOUNTS.map((acct) => (
              <button
                key={acct.email}
                type="button"
                className="btn btn-sm"
                data-testid={`quick-login-${acct.email}`}
                onClick={() => setEmail(acct.email)}
              >
                {acct.label}
              </button>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
}
