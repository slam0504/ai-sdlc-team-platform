import { useCallback, useEffect, useRef, useState, type RefObject } from 'react';
import { apiClient, isAbortError } from '../api/client';
import type { BusinessUnit, DecisionNode, GateDecision, ImpactEdge, UserInfo } from '../types/api';

interface UseBusinessUnitResourcesParams {
  user: UserInfo | null;
  sessionEpochRef: RefObject<number>;
  currentUserIdRef: RefObject<string | null>;
}

/**
 * Loads authorized business units and BU-scoped resources (nodes, edges, gates)
 * with dual session/BU epoch guards so delayed cross-BU or cross-account responses
 * cannot overwrite active state.
 */
export function useBusinessUnitResources({
  user,
  sessionEpochRef,
  currentUserIdRef,
}: UseBusinessUnitResourcesParams) {
  const [businessUnits, setBusinessUnits] = useState<BusinessUnit[]>([]);
  const [activeBuId, setActiveBuId] = useState('');
  const [nodes, setNodes] = useState<DecisionNode[]>([]);
  const [edges, setEdges] = useState<ImpactEdge[]>([]);
  const [gates, setGates] = useState<GateDecision[]>([]);
  const [buLoading, setBuLoading] = useState(false);
  const [buError, setBuError] = useState<unknown>(null);

  const buEpochRef = useRef(0);
  const currentBuIdRef = useRef('');
  const buListAbortRef = useRef<AbortController | null>(null);
  const buDataAbortRef = useRef<AbortController | null>(null);

  const resetAndAbort = useCallback(() => {
    buEpochRef.current += 1;
    currentBuIdRef.current = '';
    buListAbortRef.current?.abort();
    buListAbortRef.current = null;
    buDataAbortRef.current?.abort();
    buDataAbortRef.current = null;
    setBusinessUnits([]);
    setActiveBuId('');
    setNodes([]);
    setEdges([]);
    setGates([]);
    setBuLoading(false);
    setBuError(null);
  }, []);

  const loadBusinessUnits = useCallback(async () => {
    if (!user) return;
    buListAbortRef.current?.abort();
    const controller = new AbortController();
    buListAbortRef.current = controller;
    const reqSession = sessionEpochRef.current;
    const reqUserId = user.user_id;

    try {
      const res = await apiClient.listBusinessUnits(controller.signal);
      if (
        controller.signal.aborted ||
        sessionEpochRef.current !== reqSession ||
        currentUserIdRef.current !== reqUserId
      ) {
        return;
      }
      const items = res.items || [];
      setBusinessUnits(items);
      setActiveBuId((prev) => {
        const resolved =
          prev && items.some((b) => b.bu_id === prev) ? prev : items[0]?.bu_id || user.bu_ids[0] || '';
        currentBuIdRef.current = resolved;
        return resolved;
      });
    } catch (err) {
      if (
        isAbortError(err) ||
        controller.signal.aborted ||
        sessionEpochRef.current !== reqSession ||
        currentUserIdRef.current !== reqUserId
      ) {
        return;
      }
      setBuError(err);
    } finally {
      if (buListAbortRef.current === controller) {
        buListAbortRef.current = null;
      }
    }
  }, [user, sessionEpochRef, currentUserIdRef]);

  useEffect(() => {
    if (user) {
      void loadBusinessUnits();
    }
    return () => {
      buListAbortRef.current?.abort();
    };
  }, [user, loadBusinessUnits]);

  const loadBuResources = useCallback(async () => {
    buDataAbortRef.current?.abort();
    buDataAbortRef.current = null;
    if (!user || !activeBuId) {
      setNodes([]);
      setEdges([]);
      setGates([]);
      setBuLoading(false);
      return;
    }

    buEpochRef.current += 1;
    const controller = new AbortController();
    buDataAbortRef.current = controller;
    const reqSession = sessionEpochRef.current;
    const reqBU = buEpochRef.current;
    const reqUserId = user.user_id;
    const reqBuId = activeBuId;

    const isStillCurrent = () =>
      !controller.signal.aborted &&
      sessionEpochRef.current === reqSession &&
      buEpochRef.current === reqBU &&
      currentUserIdRef.current === reqUserId &&
      currentBuIdRef.current === reqBuId;

    setBuError(null);
    setBuLoading(true);
    try {
      const isAdmin = user.roles.includes('platform_admin');
      if (isAdmin) {
        const gateRes = await apiClient.listGates(reqBuId, controller.signal);
        if (!isStillCurrent()) return;
        setNodes([]);
        setEdges([]);
        setGates(gateRes.items || []);
      } else {
        const [nodeRes, edgeRes, gateRes] = await Promise.all([
          apiClient.listDecisionNodes(reqBuId, controller.signal),
          apiClient.listImpactEdges(reqBuId, controller.signal),
          apiClient.listGates(reqBuId, controller.signal),
        ]);
        if (!isStillCurrent()) return;
        setNodes(nodeRes.items || []);
        setEdges(edgeRes.items || []);
        setGates(gateRes.items || []);
      }
    } catch (err) {
      if (isAbortError(err) || !isStillCurrent()) return;
      setBuError(err);
    } finally {
      if (buDataAbortRef.current === controller) {
        buDataAbortRef.current = null;
      }
      if (isStillCurrent()) {
        setBuLoading(false);
      }
    }
  }, [user, activeBuId, sessionEpochRef, currentUserIdRef]);

  useEffect(() => {
    void loadBuResources();
    return () => {
      buDataAbortRef.current?.abort();
    };
  }, [loadBuResources]);

  const selectBu = useCallback((nextBuId: string) => {
    buEpochRef.current += 1;
    buDataAbortRef.current?.abort();
    buDataAbortRef.current = null;
    currentBuIdRef.current = nextBuId;
    setNodes([]);
    setEdges([]);
    setGates([]);
    setBuError(null);
    setActiveBuId(nextBuId);
  }, []);

  return {
    businessUnits,
    activeBuId,
    nodes,
    edges,
    gates,
    buLoading,
    buError,
    selectBu,
    loadBuResources,
    resetAndAbort,
  };
}
