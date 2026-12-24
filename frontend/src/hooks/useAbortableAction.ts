import { useCallback, useEffect, useRef, useState } from 'react';
import { isAbortError } from '../api/client';

export interface AbortableTaskContext {
  signal: AbortSignal;
  isCurrent: () => boolean;
}

export interface AbortableRunOptions {
  clearError?: boolean;
  keepLoadingOnSuccess?: boolean;
}

export type AbortableResult<T> =
  | { ok: true; data: T }
  | { ok: false; aborted: true }
  | { ok: false; aborted: false; error: unknown };

/**
 * Coordinates an AbortController + epoch counter for async actions so stale
 * responses from superseded calls or unmounted components never mutate state.
 */
export function useAbortableAction() {
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<unknown>(null);

  const abortRef = useRef<AbortController | null>(null);
  const epochRef = useRef(0);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      epochRef.current += 1;
      abortRef.current?.abort();
      abortRef.current = null;
    };
  }, []);

  const abort = useCallback(() => {
    epochRef.current += 1;
    abortRef.current?.abort();
    abortRef.current = null;
    if (mountedRef.current) {
      setLoading(false);
    }
  }, []);

  const run = useCallback(
    async <T>(
      task: (ctx: AbortableTaskContext) => Promise<T>,
      options: AbortableRunOptions = {},
    ): Promise<AbortableResult<T>> => {
      const { clearError = true, keepLoadingOnSuccess = false } = options;
      abortRef.current?.abort();
      const controller = new AbortController();
      abortRef.current = controller;
      epochRef.current += 1;
      const reqEpoch = epochRef.current;

      const isCurrent = () =>
        mountedRef.current && !controller.signal.aborted && epochRef.current === reqEpoch;

      if (clearError) {
        setError(null);
      }
      setLoading(true);

      let succeeded = false;
      try {
        const data = await task({ signal: controller.signal, isCurrent });
        if (!isCurrent()) {
          return { ok: false, aborted: true };
        }
        succeeded = true;
        return { ok: true, data };
      } catch (err) {
        if (isAbortError(err) || !isCurrent()) {
          return { ok: false, aborted: true };
        }
        setError(err);
        return { ok: false, aborted: false, error: err };
      } finally {
        if (abortRef.current === controller) {
          abortRef.current = null;
        }
        if (isCurrent() && !(succeeded && keepLoadingOnSuccess)) {
          setLoading(false);
        }
      }
    },
    [],
  );

  return { loading, error, setError, abort, run };
}
