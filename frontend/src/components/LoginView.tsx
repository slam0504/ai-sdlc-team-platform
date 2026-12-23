import { useEffect, useRef, useState, type FormEvent } from 'react';
import { apiClient, isAbortError } from '../api/client';
import type { LoginResponse } from '../types/api';
import { ProblemAlert } from './ProblemAlert';

const SEED_ACCOUNTS = [
  { email: 'dev.builder@example.com', label: 'Alex (Builder · bu-alpha)' },
  { email: 'eason.seller@example.com', label: 'Eason (Seller · bu-alpha)' },
  { email: 'uria.buowner@example.com', label: 'Uria (BU Owner · 全 BU)' },
  { email: 'audit.viewer@example.com', label: 'Riley (Auditor · 唯讀)' },
];

interface LoginViewProps {
  initialError?: unknown;
  onAuthenticated: (login: LoginResponse) => void;
}

export function LoginView({ initialError, onAuthenticated }: LoginViewProps) {
  const [email, setEmail] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(initialError ?? null);
  const authAbortRef = useRef<AbortController | null>(null);

  useEffect(() => {
    return () => {
      authAbortRef.current?.abort();
    };
  }, []);

  async function handleDevSubmit(e: FormEvent) {
    e.preventDefault();
    authAbortRef.current?.abort();
    const controller = new AbortController();
    authAbortRef.current = controller;

    setError(null);
    setLoading(true);
    try {
      const res = await apiClient.devLogin(email.trim(), controller.signal);
      if (controller.signal.aborted) return;
      onAuthenticated(res);
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted) return;
      setError(err);
    } finally {
      if (!controller.signal.aborted) {
        setLoading(false);
      }
    }
  }

  async function handleGoogleLogin() {
    authAbortRef.current?.abort();
    const controller = new AbortController();
    authAbortRef.current = controller;

    setError(null);
    setLoading(true);
    try {
      const res = await apiClient.startGoogleLogin(controller.signal);
      if (controller.signal.aborted) return;
      window.location.assign(res.auth_url);
    } catch (err) {
      if (isAbortError(err) || controller.signal.aborted) return;
      setError(err);
      setLoading(false);
    }
  }

  return (
    <div className="login-shell">
      <div className="login-card">
        <div className="brand-group">
          <div className="brand-mark">SD</div>
          <div>
            <div className="brand-title">AI-SDLC 團隊協作控制面</div>
            <div className="brand-subtitle">Stage 1 MVP · 決策治理與個人 Agent 橋接</div>
          </div>
        </div>

        <ProblemAlert error={error} testId="login-error-alert" />

        <div className="form-stack">
          <button
            type="button"
            className="btn"
            data-testid="google-oauth-btn"
            disabled={loading}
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
            disabled={loading}
          >
            {loading ? '登入中...' : '登入工作台'}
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
