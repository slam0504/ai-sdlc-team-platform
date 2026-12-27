import { test, expect } from '@playwright/test';
import crypto from 'node:crypto';
import { startTestEnvironment, type TestEnvironment } from './helpers/test-server';

let env: TestEnvironment | null = null;
let baseUrl = '';

async function createAndApplyPlanViaApi(
  apiBaseUrl: string,
  token: string,
  title: string,
  goal: string,
): Promise<{ planId: string; gateIds: string[] }> {
  const req = async <T>(method: string, path: string, ver: number | null, body?: unknown): Promise<T> => {
    const headers: Record<string, string> = { Authorization: `Bearer ${token}` };
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    if (ver !== null) {
      headers['If-Match'] = `"${ver}"`;
      headers['Idempotency-Key'] = crypto.randomUUID();
    }
    const res = await fetch(`${apiBaseUrl}${path}`, {
      method,
      headers,
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    if (!res.ok) throw new Error(`${method} ${path} failed: ${res.status} ${await res.text()}`);
    return (await res.json()) as T;
  };

  interface PlanApi {
    plan_id: string;
    version: number;
    questions: Array<{ id: string; layer: string; required: boolean; status: string; options: Array<{ id: string }> }>;
  }

  let plan = await req<PlanApi>('POST', '/api/v1/business-units/bu-alpha/plans', 0, { title, goal });
  for (const layer of ['business', 'product', 'technical']) {
    const q = plan.questions.find((item) => item.layer === layer && item.required && item.status !== 'answered');
    if (!q) throw new Error(`missing required question for ${layer}`);
    plan = await req<PlanApi>('POST', `/api/v1/business-units/bu-alpha/plans/${plan.plan_id}/answers`, plan.version, {
      question_id: q.id,
      selected_options: [q.options[0].id],
      answered_role: 'seller',
    });
  }

  const digest = (ch: string) => `sha256:${ch.repeat(64)}`;
  const applied = await req<{ opened_gates: Array<{ gate_decision_id: string }> }>(
    'POST',
    `/api/v1/business-units/bu-alpha/plans/${plan.plan_id}/apply`,
    plan.version,
    {
      default_bindings: {
        promise_version_digest: digest('1'),
        impact_graph_digest: digest('2'),
        why_context_snapshot: digest('3'),
        spec_manifest: digest('4'),
        base_commit: 'deadbeefdeadbeefdeadbeefdeadbeefdeadbeef',
      },
    },
  );
  return {
    planId: plan.plan_id,
    gateIds: applied.opened_gates.map((g) => g.gate_decision_id),
  };
}

test.beforeAll(async () => {
  env = await startTestEnvironment({
    schemaPrefix: 's2_p8b_iso',
    binaryPrefix: 's2-p8b-iso-server',
    seeds: [
      {
        buId: 'bu-alpha',
        title: 'ALPHA-ISO-SEED',
        summary: 'Alpha seed for plan gate isolation test',
        visibilityGroup: 'grp-alpha-core',
        rules: ['Isolation rule'],
        cornerCases: ['Two plans in same BU'],
      },
    ],
  });
  baseUrl = env.baseUrl;
});

test.afterAll(async () => {
  if (env) {
    await env.stop();
    env = null;
  }
});

test('S2_B2_TwoPlansPendingGateCountAndReopenIsolation', async ({ page }) => {
  if (!env) throw new Error('test environment not initialized');

  const consoleErrors: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (err) => pageErrors.push(err.message));

  const loginRes = await fetch(`${env.apiBaseUrl}/api/v1/auth/dev-login`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ email: 'eason.seller@example.com' }),
  });
  expect(loginRes.status).toBe(200);
  const { access_token: token } = (await loginRes.json()) as { access_token: string };

  const planA = await createAndApplyPlanViaApi(env.apiBaseUrl, token, 'Plan A Gate Isolation', 'Goal A');
  const planB = await createAndApplyPlanViaApi(env.apiBaseUrl, token, 'Plan B Gate Isolation', 'Goal B');
  expect(planA.gateIds.length).toBeGreaterThanOrEqual(1);
  expect(planB.gateIds.length).toBeGreaterThanOrEqual(1);

  await page.goto(baseUrl, { waitUntil: 'domcontentloaded' });
  await page.getByTestId('login-email-input').fill('eason.seller@example.com');
  await page.getByTestId('login-submit-btn').click();
  await expect(page.getByTestId('s2-workspace-shell')).toBeVisible({ timeout: 10_000 });

  // Verify Plans list displays per-plan pending gate counts
  await page.getByTestId('s2-nav-plans').click();
  await expect(page.getByTestId('s2-plans-list-view')).toBeVisible({ timeout: 10_000 });
  await expect(page.getByTestId(`plan-pending-gates-${planA.planId}`)).toContainText(
    `Pending gates: ${planA.gateIds.length}`,
  );
  await expect(page.getByTestId(`plan-pending-gates-${planB.planId}`)).toContainText(
    `Pending gates: ${planB.gateIds.length}`,
  );

  // Reopen Plan A -> must display ONLY Plan A's gates (never Plan B's gates)
  await page.getByTestId(`s2-open-plan-${planA.planId}`).click();
  await expect(page.getByTestId('s2-plan-workbench')).toBeVisible({ timeout: 10_000 });
  for (const gid of planA.gateIds) {
    await expect(page.getByTestId(`inline-gate-card-${gid}`)).toBeVisible({ timeout: 10_000 });
  }
  for (const gid of planB.gateIds) {
    await expect(page.getByTestId(`inline-gate-card-${gid}`)).toHaveCount(0);
  }

  // Full page reload -> reopen Plan B -> must display ONLY Plan B's gates (never Plan A's gates)
  await page.reload({ waitUntil: 'domcontentloaded' });
  await expect(page.getByTestId('s2-workspace-shell')).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('s2-nav-plans').click();
  await page.getByTestId(`s2-open-plan-${planB.planId}`).click();
  await expect(page.getByTestId('s2-plan-workbench')).toBeVisible({ timeout: 10_000 });
  for (const gid of planB.gateIds) {
    await expect(page.getByTestId(`inline-gate-card-${gid}`)).toBeVisible({ timeout: 10_000 });
  }
  for (const gid of planA.gateIds) {
    await expect(page.getByTestId(`inline-gate-card-${gid}`)).toHaveCount(0);
  }

  // Start a conversation-first Plan C via New Plan prompt and verify neither Plan A nor Plan B gates leak into it
  await page.getByTestId('s2-nav-new-plan').click();
  await expect(page.getByTestId('s2-plan-prompt-input')).toBeVisible({ timeout: 10_000 });
  await page
    .getByTestId('s2-plan-prompt-input')
    .fill('Plan C Conversational Isolation Check.\nVerify fresh plan has isolated inline gates and live sidebar state.');
  await expect(page.getByTestId('s2-derived-title-preview')).toContainText(
    'Plan C Conversational Isolation Check',
  );
  await page.getByTestId('s2-create-plan-btn').click();
  await expect(page.getByTestId('s2-plan-layers')).toContainText('Business', { timeout: 10_000 });
  await expect(page.getByTestId('s2-sidebar-active-plans')).toContainText(
    'Plan C Conversational Isolation Check',
    { timeout: 10_000 },
  );
  for (const gid of [...planA.gateIds, ...planB.gateIds]) {
    await expect(page.getByTestId(`inline-gate-card-${gid}`)).toHaveCount(0);
  }

  // Return to Plans list and confirm Plan A & Plan B pending gate counts remain intact
  await page.getByTestId('s2-nav-plans').click();
  await expect(page.getByTestId(`plan-pending-gates-${planA.planId}`)).toContainText(
    `Pending gates: ${planA.gateIds.length}`,
  );
  await expect(page.getByTestId(`plan-pending-gates-${planB.planId}`)).toContainText(
    `Pending gates: ${planB.gateIds.length}`,
  );

  expect(consoleErrors).toEqual([]);
  expect(pageErrors).toEqual([]);
});
