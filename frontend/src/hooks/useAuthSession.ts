import { useCallback, useEffect, useRef, useState } from 'react';
import {
  apiClient,
  clearStoredSessionToken,
  getStoredSessionToken,
  isAbortError,
  registerUnauthorizedHandler,
  setStoredSessionToken,
} from '../api/client';
import type { LoginResponse, UserInfo } from '../types/api';

/**
 * Manages authentication bootstrap, 401 unauthorized recovery, login/logout,
 * and session epoch isolation across account switches.
 */
export function useAuthSession(onSessionReset?: () => void) {
  const [user, setUser] = useState<UserInfo | null>(null);
  const [bootstrapping, setBootstrapping] = useState(true);
  const [authError, setAuthError] = useState<unknown>(null);
  const [sessionEpoch, setSessionEpoch] = useState(0);

  const sessionEpochRef = useRef(0);
  const currentUserIdRef = useRef<string | null>(null);
  const meAbortRef = useRef<AbortController | null>(null);
  const onSessionResetRef = useRef(onSessionReset);
  onSessionResetRef.current = onSessionReset;

  const handleLogout = useCallback(() => {
    sessionEpochRef.current += 1;
    currentUserIdRef.current = null;
    meAbortRef.current?.abort();
    meAbortRef.current = null;
    onSessionResetRef.current?.();
    clearStoredSessionToken();
    setSessionEpoch(sessionEpochRef.current);
    setBootstrapping(false);
    setAuthError(null);
    setUser(null);
  }, []);

  const handleAuthenticated = useCallback((login: LoginResponse) => {
    sessionEpochRef.current += 1;
    currentUserIdRef.current = login.user.user_id;
    meAbortRef.current?.abort();
    meAbortRef.current = null;
    onSessionResetRef.current?.();
    setSessionEpoch(sessionEpochRef.current);
    setBootstrapping(false);
    setAuthError(null);
    setStoredSessionToken(login.access_token);
    setUser(login.user);
  }, []);

  useEffect(() => {
    registerUnauthorizedHandler(handleLogout);
    return () => {
      registerUnauthorizedHandler(null);
    };
  }, [handleLogout]);

  useEffect(() => {
    const controller = new AbortController();
    meAbortRef.current?.abort();
    meAbortRef.current = controller;
    const reqSession = sessionEpochRef.current;

    async function init() {
      try {
        const isCallback = window.location.pathname === '/auth/google/callback';
        const hasOAuthParams =
          window.location.search.includes('code=') || window.location.search.includes('error=');
        if (isCallback && hasOAuthParams) {
          const loginRes = await apiClient.completeGoogleCallback(
            window.location.search,
            controller.signal,
          );
          if (controller.signal.aborted || sessionEpochRef.current !== reqSession) return;
          currentUserIdRef.current = loginRes.user.user_id;
          setStoredSessionToken(loginRes.access_token);
          setUser(loginRes.user);
          window.history.replaceState({}, '', '/');
          return;
        }

        const existingToken = getStoredSessionToken();
        if (existingToken) {
          const me = await apiClient.getMe(controller.signal);
          if (controller.signal.aborted || sessionEpochRef.current !== reqSession) return;
          currentUserIdRef.current = me.user_id;
          setUser(me);
        }
      } catch (err) {
        if (isAbortError(err) || controller.signal.aborted || sessionEpochRef.current !== reqSession) {
          return;
        }
        clearStoredSessionToken();
        setAuthError(err);
      } finally {
        if (!controller.signal.aborted && sessionEpochRef.current === reqSession) {
          setBootstrapping(false);
        }
      }
    }

    void init();
    return () => {
      controller.abort();
      if (meAbortRef.current === controller) {
        meAbortRef.current = null;
      }
    };
  }, []);

  return {
    user,
    bootstrapping,
    authError,
    sessionEpoch,
    sessionEpochRef,
    currentUserIdRef,
    handleLogout,
    handleAuthenticated,
  };
}
