import type { ImpactPreviewResponse, PlanDetail, PlanNodeDraft } from './api';

export type GateKind = 'drop_paying_customer' | 'promise_change' | 'Gate1';

const COMMERCIAL_TYPES = new Set(['promise', 'offer', 'segment']);
const ENGINEERING_TYPES = new Set(['spec', 'api', 'database', 'integration', 'build']);

/**
 * Mirrors backend/internal/application/plan/gate_mapping.go:104-114 precedence:
 * 1. active_paying_customers > 0 AND op == drop -> drop_paying_customer
 * 2. promise / offer / segment -> promise_change
 * 3. spec / api / database / integration / build -> Gate1 (even if active_paying_customers > 0)
 * 4. Other non-engineering node with active_paying_customers > 0 -> promise_change
 * 5. Otherwise low-risk -> null
 */
export function resolveDraftGateKind(draft: PlanNodeDraft): GateKind | null {
  if (draft.active_paying_customers > 0 && draft.operation === 'drop') {
    return 'drop_paying_customer';
  }
  if (COMMERCIAL_TYPES.has(draft.node_type)) {
    return 'promise_change';
  }
  if (ENGINEERING_TYPES.has(draft.node_type)) {
    return 'Gate1';
  }
  if (draft.active_paying_customers > 0) {
    return 'promise_change';
  }
  return null;
}

export async function computeSha256Digest(payload: string): Promise<string> {
  const bytes = new TextEncoder().encode(payload);
  const hashBuffer = await crypto.subtle.digest('SHA-256', bytes);
  const hex = Array.from(new Uint8Array(hashBuffer))
    .map((b) => b.toString(16).padStart(2, '0'))
    .join('');
  return `sha256:${hex}`;
}

export interface ExternalEvidenceInputs {
  specManifest: string;
  baseCommit: string;
  migrationPlanDigest: string;
}

export interface ComputedDraftDigests {
  impactGraphDigest: string;
  promiseDigestByDraftId: Record<string, string>;
}

export function buildPreviewKey(
  plan: PlanDetail | null,
  preview: ImpactPreviewResponse | null,
): string {
  if (!plan || !preview || preview.plan_id !== plan.plan_id) return '';
  return `${plan.plan_id}:${plan.version}:${preview.nodes.length}:${preview.edges.length}`;
}

export async function computePlanDigests(
  plan: PlanDetail,
  preview: ImpactPreviewResponse | null,
): Promise<ComputedDraftDigests | null> {
  if (!preview || preview.plan_id !== plan.plan_id) {
    return null;
  }
  const graphCanonical = JSON.stringify({
    plan_id: plan.plan_id,
    bu_id: plan.bu_id,
    version: plan.version,
    nodes: preview.nodes.map((n) => ({
      node_id: n.node_id,
      classification: n.classification,
      node_type: n.node_type,
      operation: n.operation,
    })),
    edges: preview.edges.map((e) => ({
      source_node_id: e.source_node_id,
      target_node_id: e.target_node_id,
      edge_type: e.edge_type,
      classification: e.classification,
    })),
  });
  const impactGraphDigest = await computeSha256Digest(graphCanonical);

  const promiseDigestByDraftId: Record<string, string> = {};
  await Promise.all(
    plan.node_drafts.map(async (d) => {
      const canonical = JSON.stringify({
        plan_id: plan.plan_id,
        version: plan.version,
        draft_id: d.id,
        node_type: d.node_type,
        title: d.title,
        summary: d.summary,
        operation: d.operation,
        active_paying_customers: d.active_paying_customers,
      });
      promiseDigestByDraftId[d.id] = await computeSha256Digest(canonical);
    }),
  );

  return { impactGraphDigest, promiseDigestByDraftId };
}

export interface GateEvidenceRequirements {
  needsGate1: boolean;
  needsDropMigration: boolean;
  needsPromiseChange: boolean;
  missingFields: string[];
}

export function evaluateEvidenceRequirements(
  drafts: PlanNodeDraft[],
  inputs: ExternalEvidenceInputs,
  digests: ComputedDraftDigests | null,
): GateEvidenceRequirements {
  let needsGate1 = false;
  let needsDropMigration = false;
  let needsPromiseChange = false;

  for (const d of drafts) {
    const kind = resolveDraftGateKind(d);
    if (kind === 'Gate1') needsGate1 = true;
    else if (kind === 'drop_paying_customer') needsDropMigration = true;
    else if (kind === 'promise_change') needsPromiseChange = true;
  }

  const missingFields: string[] = [];
  if (needsGate1) {
    if (!inputs.specManifest.trim()) missingFields.push('spec_manifest');
    if (!inputs.baseCommit.trim()) missingFields.push('base_commit');
  }
  if (needsDropMigration && !inputs.migrationPlanDigest.trim()) {
    missingFields.push('customer_migration_plan_digest');
  }
  if ((needsPromiseChange || needsDropMigration) && !digests?.impactGraphDigest) {
    missingFields.push('content_digests');
  }

  return { needsGate1, needsDropMigration, needsPromiseChange, missingFields };
}

export function buildVerifiedDraftBindings(
  plan: PlanDetail,
  inputs: ExternalEvidenceInputs,
  digests: ComputedDraftDigests,
): Record<string, Record<string, string | number>> {
  const out: Record<string, Record<string, string | number>> = {};
  for (const d of plan.node_drafts) {
    const kind = resolveDraftGateKind(d);
    if (!kind) continue;
    const whySnap = (d.why_context || `${plan.title}: ${plan.goal}`).trim();
    const promiseDigest = digests.promiseDigestByDraftId[d.id] || '';
    if (kind === 'drop_paying_customer') {
      out[d.id] = {
        promise_version_digest: promiseDigest,
        affected_paying_customer_count: d.active_paying_customers,
        customer_migration_plan_digest: inputs.migrationPlanDigest.trim(),
        why_context_snapshot: whySnap,
      };
    } else if (kind === 'promise_change') {
      out[d.id] = {
        promise_version_digest: promiseDigest,
        impact_graph_digest: digests.impactGraphDigest,
        why_context_snapshot: whySnap,
      };
    } else if (kind === 'Gate1') {
      out[d.id] = {
        spec_manifest: inputs.specManifest.trim(),
        base_commit: inputs.baseCommit.trim(),
      };
    }
  }
  return out;
}
