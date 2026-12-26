import type { ImpactPreviewResponse, PlanDetail, PlanNodeDraft } from './api';

export type GateKind = 'drop_paying_customer' | 'promise_change' | 'Gate1';

const COMMERCIAL_TYPES = new Set(['promise', 'offer', 'segment']);
const ENGINEERING_TYPES = new Set(['spec', 'api', 'database', 'integration', 'build']);

const SHA256_K = new Uint32Array([
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
  0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
  0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
]);

function rotr(value: number, bits: number): number {
  return (value >>> bits) | (value << (32 - bits));
}

/**
 * Synchronous FIPS 180-4 SHA-256 digest helper formatted as `sha256:<hex>`.
 * Used when synchronous binding assembly must hash plain-language migration notes
 * or when Web Crypto is unavailable in insecure test contexts.
 */
export function computeSha256DigestSync(payload: string): string {
  const bytes = new TextEncoder().encode(payload);
  const bitLen = bytes.length * 8;
  const paddedLen = Math.ceil((bytes.length + 9) / 64) * 64;
  const padded = new Uint8Array(paddedLen);
  padded.set(bytes);
  padded[bytes.length] = 0x80;

  const view = new DataView(padded.buffer);
  const highBits = Math.floor(bitLen / 0x100000000);
  const lowBits = bitLen >>> 0;
  view.setUint32(paddedLen - 8, highBits, false);
  view.setUint32(paddedLen - 4, lowBits, false);

  const h = new Uint32Array([
    0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a,
    0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
  ]);
  const w = new Uint32Array(64);

  for (let offset = 0; offset < paddedLen; offset += 64) {
    for (let i = 0; i < 16; i += 1) {
      w[i] = view.getUint32(offset + i * 4, false);
    }
    for (let i = 16; i < 64; i += 1) {
      const s0 = rotr(w[i - 15], 7) ^ rotr(w[i - 15], 18) ^ (w[i - 15] >>> 3);
      const s1 = rotr(w[i - 2], 17) ^ rotr(w[i - 2], 19) ^ (w[i - 2] >>> 10);
      w[i] = (w[i - 16] + s0 + w[i - 7] + s1) >>> 0;
    }

    let a = h[0];
    let b = h[1];
    let c = h[2];
    let d = h[3];
    let e = h[4];
    let f = h[5];
    let g = h[6];
    let hh = h[7];

    for (let i = 0; i < 64; i += 1) {
      const S1 = rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25);
      const ch = (e & f) ^ (~e & g);
      const temp1 = (hh + S1 + ch + SHA256_K[i] + w[i]) >>> 0;
      const S0 = rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22);
      const maj = (a & b) ^ (a & c) ^ (b & c);
      const temp2 = (S0 + maj) >>> 0;

      hh = g;
      g = f;
      f = e;
      e = (d + temp1) >>> 0;
      d = c;
      c = b;
      b = a;
      a = (temp1 + temp2) >>> 0;
    }

    h[0] = (h[0] + a) >>> 0;
    h[1] = (h[1] + b) >>> 0;
    h[2] = (h[2] + c) >>> 0;
    h[3] = (h[3] + d) >>> 0;
    h[4] = (h[4] + e) >>> 0;
    h[5] = (h[5] + f) >>> 0;
    h[6] = (h[6] + g) >>> 0;
    h[7] = (h[7] + hh) >>> 0;
  }

  const hex = Array.from(h)
    .map((word) => word.toString(16).padStart(8, '0'))
    .join('');
  return `sha256:${hex}`;
}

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
  if (typeof crypto !== 'undefined' && crypto.subtle) {
    const bytes = new TextEncoder().encode(payload);
    const hashBuffer = await crypto.subtle.digest('SHA-256', bytes);
    const hex = Array.from(new Uint8Array(hashBuffer))
      .map((b) => b.toString(16).padStart(2, '0'))
      .join('');
    return `sha256:${hex}`;
  }
  return computeSha256DigestSync(payload);
}

export async function computeMigrationPlanDigest(migrationPlanText: string): Promise<string> {
  const trimmed = migrationPlanText.trim();
  if (!trimmed) return '';
  return computeSha256Digest(trimmed);
}

export interface ExternalEvidenceInputs {
  specManifest?: string;
  baseCommit?: string;
  migrationPlanText?: string;
  migrationPlanDigest?: string;
}

export interface ComputedDraftDigests {
  impactGraphDigest: string;
  promiseDigestByDraftId: Record<string, string>;
  migrationPlanDigest?: string;
}

export interface Gate1Defaults {
  specManifest: string;
  baseCommit: string;
}

/**
 * Derives deterministic Gate1 defaults so non-engineers do not have to enter
 * engineering git SHAs or spec manifest paths unless overriding in Advanced/Compliance.
 */
export function deriveGate1Defaults(
  plan: Pick<PlanDetail, 'plan_id' | 'bu_id' | 'version'>,
  digests?: Pick<ComputedDraftDigests, 'impactGraphDigest'> | null,
): Gate1Defaults {
  const rawDigest = digests?.impactGraphDigest?.replace(/^sha256:/, '') || '';
  const shortDigest = rawDigest ? rawDigest.slice(0, 12) : 'draft';
  return {
    specManifest: `plan:${plan.plan_id}:v${plan.version}:${shortDigest}`,
    baseCommit: `workspace:${plan.bu_id}:v${plan.version}`,
  };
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
  migrationPlanText?: string,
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

  const trimmedMigration = migrationPlanText?.trim();
  const migrationPlanDigest = trimmedMigration
    ? await computeSha256Digest(trimmedMigration)
    : undefined;

  return { impactGraphDigest, promiseDigestByDraftId, migrationPlanDigest };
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
  digests?: ComputedDraftDigests | null,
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
  const hasMigrationPlan = Boolean(
    inputs.migrationPlanText?.trim() ||
      inputs.migrationPlanDigest?.trim() ||
      digests?.migrationPlanDigest?.trim(),
  );
  if (needsDropMigration && !hasMigrationPlan) {
    missingFields.push('customer_migration_plan_digest');
  }

  return { needsGate1, needsDropMigration, needsPromiseChange, missingFields };
}

export function buildVerifiedDraftBindings(
  plan: PlanDetail,
  inputs: ExternalEvidenceInputs,
  digests: ComputedDraftDigests,
): Record<string, Record<string, string | number>> {
  const gate1Defaults = deriveGate1Defaults(plan, digests);
  const trimmedMigrationText = inputs.migrationPlanText?.trim() || '';
  const resolvedMigrationDigest =
    inputs.migrationPlanDigest?.trim() ||
    digests.migrationPlanDigest?.trim() ||
    (trimmedMigrationText ? computeSha256DigestSync(trimmedMigrationText) : '');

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
        customer_migration_plan_digest: resolvedMigrationDigest,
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
        spec_manifest: inputs.specManifest?.trim() || gate1Defaults.specManifest,
        base_commit: inputs.baseCommit?.trim() || gate1Defaults.baseCommit,
      };
    }
  }
  return out;
}
